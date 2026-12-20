package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/extension"
	"vivapad/internal/logfilter"
	"vivapad/internal/sharepack"
	"vivapad/internal/shortcuts"
	"vivapad/internal/singleinstance"
	"vivapad/internal/syntax"
	"vivapad/internal/workbench"
)

func TestV20FourStepP0ToP3HeadlessE2E(t *testing.T) {
	shotDir := os.Getenv("VIVAPAD_V20_SHOTS")
	saveShot := func(session *headless.Session, name string) {
		t.Helper()
		if shotDir == "" {
			return
		}
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, name)); err != nil {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}
	checkDualViewport := func(t *testing.T, session *headless.Session, label string) {
		t.Helper()
		for _, vp := range []struct{ w, h int }{{1280, 800}, {640, 400}} {
			if err := session.Resize(vp.w, vp.h); err != nil {
				t.Fatalf("%s resize %vx%v: %v", label, vp.w, vp.h, err)
			}
			if err := session.Driver().Pump(); err != nil {
				t.Fatalf("%s pump %vx%v: %v", label, vp.w, vp.h, err)
			}
			if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
				t.Fatalf("%s layout (%vx%v): %+v", label, vp.w, vp.h, problems)
			}
		}
		_ = session.Resize(1280, 800)
		_ = session.Driver().Pump()
	}

	// =========================================================================
	// Scene 01 (P0-1): Crashguard panic -> emergency snapshot -> relaunch banner
	// =========================================================================
	t.Run("P0_CrashGuardBannerAndRestore", func(t *testing.T) {
		dir := t.TempDir()
		sessionPath := filepath.Join(dir, "session.json")
		var exitCode atomic.Int32
		prevExit := crashguard.SetExitFunc(func(code int) { exitCode.Store(int32(code)) })
		t.Cleanup(func() { crashguard.SetExitFunc(prevExit) })

		st1 := newStartupModelMode(nil, sessionPath, false)
		if st1.recoveryWriter != nil {
			_ = st1.recoveryWriter.Wait()
		}
		want := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\t// Unsaved incident notes recovered after crash\n\tfmt.Println(\"trace_id=9f8a7b6c\")\n}\n"
		st1.space.Current().Name = "incident.go"
		st1.space.Current().Editor.Insert(want)
		cfg1 := wrapConfigWithCrashGuard(newConfig(st1))
		cfg1.OnWake = func() { panic("synthetic crashguard e2e test") }
		cfg1 = wrapConfigWithCrashGuard(cfg1)
		cfg1.OnWake()
		if exitCode.Load() != 2 {
			t.Fatalf("exitCode = %d, want 2", exitCode.Load())
		}
		if st1.unregisterCrashHook != nil {
			st1.unregisterCrashHook()
		}

		st2 := newStartupModelMode(nil, sessionPath, false)
		t.Cleanup(func() {
			if st2.unregisterCrashHook != nil {
				st2.unregisterCrashHook()
			}
		})
		st2.chineseUI = true
		st2.language = "zh-CN"
		if got := st2.space.Current().Editor.String(); got != want {
			t.Fatalf("recovered text mismatch: %q", got)
		}
		if !st2.crashBanner.visible {
			t.Fatal("expected crash recovery banner on relaunch")
		}
		session, err := headless.Open(newConfig(st2), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		checkDualViewport(t, session, "crash-banner-light")
		saveShot(session, "01-p0-crash-banner-light.png")

		st2.command("Theme: Modern Dark")
		checkDualViewport(t, session, "crash-banner-dark")
		saveShot(session, "02-p0-crash-banner-dark.png")

		var openedDir string
		st2.openFolderFn = func(d string) error { openedDir = d; return nil }
		clickID(t, session.Driver(), crashBannerFolderID)
		if !strings.HasSuffix(openedDir, "crashes") {
			t.Fatalf("openedDir = %q", openedDir)
		}
		clickID(t, session.Driver(), crashBannerDismissID)
		if st2.crashBanner.visible {
			t.Fatal("banner should dismiss on X click")
		}
	})

	// =========================================================================
	// Scene 02 (P0-4 + P0-5): Slim 7 menus, semantic colors, harmonious token pills, Feedback dialog, curated palette
	// =========================================================================
	t.Run("P0_SlimMenusTokensPaletteAndFeedback", func(t *testing.T) {
		dir := t.TempDir()
		goPath := filepath.Join(dir, "router.go")
		code := strings.Join([]string{
			"package router",
			"",
			"import (",
			"\t\"context\"",
			"\t\"net/http\"",
			"\t\"time\"",
			")",
			"",
			"const DefaultTimeout = 5 * time.Second",
			"",
			"type OrderService struct {",
			"\tBaseURL string",
			"\tClient  *http.Client",
			"}",
			"",
			"// FetchOrder retrieves an order with bounded latency.",
			"func (s *OrderService) FetchOrder(ctx context.Context, orderID string) error {",
			"\tctx, cancel := context.WithTimeout(ctx, DefaultTimeout)",
			"\tdefer cancel()",
			"\treq, err := http.NewRequestWithContext(ctx, http.MethodGet, s.BaseURL+\"/\"+orderID, nil)",
			"\tif err != nil {",
			"\t\treturn err",
			"\t}",
			"\tresp, err := s.Client.Do(req)",
			"\tif err != nil {",
			"\t\treturn err",
			"\t}",
			"\treturn resp.Body.Close()",
			"}",
		}, "\n")
		if err := os.WriteFile(goPath, []byte(code), 0o600); err != nil {
			t.Fatal(err)
		}
		state := newStartupModel([]string{goPath}, filepath.Join(dir, "session.json"))
		t.Cleanup(func() {
			if state.unregisterCrashHook != nil {
				state.unregisterCrashHook()
			}
		})
		state.chineseUI = true
		state.language = "zh-CN"
		doc := state.space.Current()
		state.styleTokenText(doc, 0, "OrderService")
		state.styleTokenText(doc, 1, "DefaultTimeout")
		state.styleTokenText(doc, 2, "context")

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		checkDualViewport(t, session, "slim-menu-main")

		// Verify exactly 7 top-level menu buttons exist (directly or via Scheme A app-menu root card).
		openedAppMenu := false
		if snapshotHasHit(session.Snapshot(), winAppMenuButtonID) {
			clickID(t, drv, winAppMenuButtonID)
			openedAppMenu = true
		}
		topMenus := 0
		for _, h := range session.Snapshot().Hits {
			if h.ID.Scope() == menuScope {
				topMenus++
			}
		}
		if topMenus != 7 {
			t.Fatalf("top-level menus = %d, want 7", topMenus)
		}
		if openedAppMenu {
			clickID(t, drv, winAppMenuButtonID)
		}
		saveShot(session, "03-p0-slim7-menus-semantic-colors-light.png")

		// Click Selection menu (index 13)
		clickID(t, drv, menuScope.At(13))
		if state.menuOpen != 13 {
			t.Fatalf("expected Selection menu open, got %d", state.menuOpen)
		}
		_ = drv.Key(gfx.KeyEscape, 0)

		// Open Command Palette empty state and verify curated top item is high-frequency (not Preferences)
		pressPaletteShortcut(t, drv, gfx.ModifierShift)
		_ = drv.Pump()
		if len(state.commandPalette.matches) == 0 || state.commandPalette.matches[0].command == "Preferences..." {
			t.Fatalf("expected curated high-frequency command first, got %+v", state.commandPalette.matches[0])
		}
		saveShot(session, "04-p0-curated-palette-light.png")
		_ = drv.Key(gfx.KeyEscape, 0)

		// Open Help -> Feedback... dialog and verify diagnostics exclude local code & paths
		state.command(feedbackHelpCommand)
		checkDualViewport(t, session, "feedback-dialog-light")
		if strings.Contains(state.feedback.diagnostics, "OrderService") || strings.Contains(state.feedback.diagnostics, goPath) {
			t.Fatalf("diagnostics leaked user content/path: %s", state.feedback.diagnostics)
		}
		saveShot(session, "05-p0-feedback-dialog-light.png")
		clickID(t, drv, feedbackCloseID)
		if state.feedback.open {
			t.Fatal("feedback dialog did not close on header X")
		}

		// Verify obscure languages collapsed in View -> Language until More Languages clicked
		clickID(t, drv, menuScope.At(5))
		_ = drv.Pump()
		if state.showMoreLanguages {
			t.Fatal("obscure languages should start collapsed")
		}
		_ = drv.Key(gfx.KeyEscape, 0)
	})

	// =========================================================================
	// Scene 03 (P1-1 + P1-3 + P1-4 + P1-5): Large Mode popup, soft wrap, Onboarding, Curated Theme, VS Code import, Smart Paste
	// =========================================================================
	t.Run("P1_LargeModeOnboardingThemesAndSmartPaste", func(t *testing.T) {
		dir := t.TempDir()
		oldThr := document.LargeFileThreshold
		document.LargeFileThreshold = 256
		t.Cleanup(func() { document.LargeFileThreshold = oldThr })

		bigLog := filepath.Join(dir, "gateway.log")
		var lb strings.Builder
		lb.WriteString("2026-12-06T08:00:00Z ERROR service=checkout trace=tr-9981 upstream payment gateway timed out after 3000ms endpoint=https://pay.internal.example/v2/charge retry_budget=exhausted region=ap-southeast-1 host=pod-checkout-7f9c8b\n")
		lb.WriteString("2026-12-06T08:00:01Z WARN service=checkout trace=tr-9981 fallback queue activated queue_depth=128 consumer_lag_ms=420 circuit_state=half_open next_probe_in=5s\n")
		for i := 0; i < 40; i++ {
			lb.WriteString("2026-12-06T08:00:02Z INFO service=api token=abc-abc request completed latency_ms=12 status=200\n")
		}
		if err := os.WriteFile(bigLog, []byte(lb.String()), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{bigLog}, filepath.Join(dir, "session.json"))
		t.Cleanup(func() {
			if doc := state.space.Current(); doc != nil && doc.LargeFile() != nil {
				_ = doc.LargeFile().Close()
			}
			if state.unregisterCrashHook != nil {
				state.unregisterCrashHook()
			}
		})
		state.chineseUI = true
		state.language = "zh-CN"

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)
		_ = drv.Pump()

		// Click status bar Large Mode badge -> opens transparent capability popup
		clickID(t, drv, statusLargeModeID)
		_ = drv.Pump()
		if state.statusPopup.kind != statusLargeModeID {
			t.Fatalf("expected Large Mode popup open, got %v", state.statusPopup.kind)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("large mode popup layout: %+v", problems)
		}
		saveShot(session, "06-p1-large-mode-popup-light.png")

		// Toggle soft wrap ON right inside popup and verify sub-row gutter alignment visually!
		wasWrap := state.wrap
		clickID(t, drv, largeModeToggleWrapID)
		if state.wrap == wasWrap || !state.wrap {
			t.Fatal("Large Mode popup failed to toggle Word Wrap ON")
		}
		checkDualViewport(t, session, "large-file-soft-wrap-on")
		lv := state.largeView(state.space.Current(), 0)
		if len(lv.lineRowCounts) < 2 || lv.lineRowCounts[0] < 2 {
			t.Fatalf("expected long ERROR line 1 to wrap into >= 2 visual sub-rows, got %v", lv.lineRowCounts)
		}
		saveShot(session, "13-p1-large-file-soft-wrap-on-light.png")

		// Open Quick Setup Guide (Onboarding) -> pick VS Code keymap + Tokyo Twilight curated theme
		state.command(onboardingCommand)
		checkDualViewport(t, session, "onboarding-light")
		clickID(t, drv, onboardingKeymapScope.At(1)) // VS Code
		if got := state.shortcuts.Binding(shortcuts.MultiSelectNext); got != (shortcuts.Chord{Modifiers: shortcuts.Primary, Key: "D"}) {
			t.Fatalf("VS Code preset binding mismatch: %+v", got)
		}
		clickID(t, drv, onboardingThemeScope.At(5)) // Tokyo Twilight
		if state.activeCustomTheme == nil || state.activeCustomTheme.Name != "Tokyo Twilight" {
			t.Fatalf("expected Tokyo Twilight active, got %+v", state.activeCustomTheme)
		}
		checkDualViewport(t, session, "onboarding-tokyo-twilight")
		saveShot(session, "07-p1-onboarding-tokyo-twilight.png")
		clickID(t, drv, onboardingDoneID)
		if state.onboarding.open {
			t.Fatal("onboarding did not close on Start Editing")
		}

		// Smart Paste on empty scratch tab (Base64 + compact XML)
		document.LargeFileThreshold = oldThr
		doc := state.space.NewDocument()
		doc.Editor.Insert(`<order id="42"><item sku="VP-1">VivaPad</item></order>`)
		state.showInActivePane(doc)
		_ = drv.Pump()
		pill, ok := state.detectSmartPill(doc, doc.Editor.String())
		if !ok || pill.kind != "xml-paste" {
			t.Fatalf("expected xml-paste smart pill, got ok=%v pill=%+v", ok, pill)
		}
	})

	// =========================================================================
	// Scene 04 (P2-2 + P2-3 + P2-4): Multi-file Time Merge (.log + .gz), Timeline Histogram, NDJSON table, HLL stats, Streaming Stdin
	// =========================================================================
	t.Run("P2_LogMergeTimelineNDJSONAndStdinStream", func(t *testing.T) {
		dir := t.TempDir()
		podA := filepath.Join(dir, "api-pod-a.log")
		podB := filepath.Join(dir, "worker-pod-b.log.gz")
		_ = os.WriteFile(podA, []byte(strings.Join([]string{
			"2026-12-06T08:00:01Z INFO listening addr=:8080",
			"2026-12-06T08:00:03Z ERROR db connection timeout trace=t-100",
			"  at pgxpool.Acquire (pool.go:142)",
			"  at handler.CreateOrder (order.go:88)",
			"2026-12-06T08:00:06Z WARN circuit breaker half-open",
			"2026-12-06T08:00:09Z INFO recovered latency=11ms",
		}, "\n")+"\n"), 0o600)
		var gzBuf bytes.Buffer
		gw := gzip.NewWriter(&gzBuf)
		_, _ = gw.Write([]byte(strings.Join([]string{
			"2026-12-06T08:00:02Z INFO consuming queue=orders",
			"2026-12-06T08:00:04Z WARN retry job=42 attempt=1",
			"2026-12-06T08:00:05Z ERROR downstream 503 trace=t-100",
			"2026-12-06T08:00:08Z DEBUG heartbeat ok",
		}, "\n") + "\n"))
		_ = gw.Close()
		_ = os.WriteFile(podB, gzBuf.Bytes(), 0o600)

		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		t.Cleanup(func() {
			state.cleanupMergedLogTemps()
			if state.unregisterCrashHook != nil {
				state.unregisterCrashHook()
			}
		})
		state.chineseUI = true
		state.language = "zh-CN"
		state.applyPortableThemeByName("Catppuccin Slate")

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		_ = session.Resize(1280, 800)

		// Open Merge Logs dialog, add plain + .gz files, inspect layout & screenshot
		state.command(mergeLogsCommand)
		state.addLogMergePaths([]string{podA, podB})
		checkDualViewport(t, session, "log-merge-dialog")
		saveShot(session, "08-p2-log-merge-dialog-dark.png")

		// Click Merge Timeline button and wait for async k-way merge
		clickID(t, drv, mergeRunID)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			_ = drv.Pump()
			if state.logMergeUI == nil || !state.logMergeUI.busy {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		mergedText := state.space.Current().Editor.String()
		if !strings.Contains(mergedText, "│   at pgxpool.Acquire") || !strings.Contains(mergedText, "downstream 503") {
			t.Fatalf("merged timeline missing expected stack trace / gzip entries:\n%s", mergedText)
		}
		if !state.documentMapVisible || !state.logTimelineMode {
			t.Fatal("expected Log Timeline density histogram automatically visible after merge")
		}
		// Apply built-in shareable filter rule set and screenshot timeline + filter panel!
		state.applyLogRuleSet(logfilter.BuiltinRuleSets()[0])
		time.Sleep(40 * time.Millisecond)
		_ = drv.Pump()
		checkDualViewport(t, session, "merged-log-timeline")
		saveShot(session, "09-p2-merged-timeline-histogram-dark.png")

		// Click a timeline bucket and verify toggle button works
		clickID(t, drv, timelineBucketScope.At(0))
		clickID(t, drv, timelineModeToggleID)
		if state.logTimelineMode {
			t.Fatal("expected timeline toggle to switch to minimap")
		}

		// NDJSON Table View + HLL CSV Stats
		ndDoc := state.space.NewDocument()
		ndDoc.Name = "events.ndjson"
		ndDoc.Editor.Insert(strings.Join([]string{
			`{"ts":"08:00:01Z","service":"gateway","status":200,"latency_ms":12}`,
			`{"ts":"08:00:02Z","service":"billing","status":503,"latency_ms":480}`,
			`{"ts":"08:00:03Z","service":"orders","status":201,"latency_ms":34}`,
		}, "\n"))
		state.showInActivePane(ndDoc)
		state.command(ndjsonTableCommand)
		_ = drv.Pump()
		if !state.isCSVTableActive(ndDoc) {
			t.Fatal("expected NDJSON table view active")
		}
		state.command("Theme: Classic Light")
		state.documentMapVisible = false
		if state.logFilter != nil {
			state.logFilter.open = false
		}
		checkDualViewport(t, session, "ndjson-table-light")
		saveShot(session, "10-p2-ndjson-table-light.png")

		// Streaming CSV Column Stats (HLL)
		csvDoc := state.space.NewDocument()
		csvDoc.Name = "orders.csv"
		csvDoc.Editor.Insert("id,region,amount\n1,us-east,12.5\n2,eu-west,40.0\n3,us-east,\n4,ap-south,89.9\n")
		state.showInActivePane(csvDoc)
		state.command(csvStreamStatsCommand)
		// Streaming stats run on a cancellable worker; drain the pending job
		// before asserting the report tab.
		statsDeadline := time.Now().Add(3 * time.Second)
		for state.csvStats != nil && time.Now().Before(statsDeadline) {
			state.handleWake()
			time.Sleep(time.Millisecond)
		}
		if !strings.Contains(state.space.Current().Editor.String(), "HLL") {
			t.Fatalf("expected HLL stats markdown tab, got %q", state.space.Current().Editor.String())
		}

		// Live Streaming Stdin (kubectl logs -f | vp -) via IPC LaunchRequest
		state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{StreamID: "s1", StreamKind: "start", StreamTitle: "kubectl (live)", HasStdin: true})
		state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{StreamID: "s1", StreamKind: "chunk", Stdin: "line-1 ok\n", HasStdin: true})
		state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{StreamID: "s1", StreamKind: "chunk", Stdin: "line-2 err\n", HasStdin: true})
		state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{StreamID: "s1", StreamKind: "end", HasStdin: true})
		if got := state.space.Current().Editor.String(); got != "line-1 ok\nline-2 err\n" {
			t.Fatalf("live stdin stream text = %q", got)
		}
	})

	// =========================================================================
	// Scene 05 (P3): Share Pack & Config Sync dialog, Chroma XML pack, API v1 examples
	// =========================================================================
	t.Run("P3_SharePackLangPackAndExtensionV1", func(t *testing.T) {
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		t.Cleanup(func() {
			_, _ = syntax.LoadLanguagePacks("")
			if state.unregisterCrashHook != nil {
				state.unregisterCrashHook()
			}
		})
		state.chineseUI = true
		state.language = "zh-CN"

		// Install external pure-Go Chroma XML language pack
		xmlPath := filepath.Join(dir, "opsdsl.xml")
		_ = os.WriteFile(xmlPath, []byte(`<lexer><config><name>OpsDSL</name><alias>opsdsl</alias><filename>*.odsl</filename></config><rules><state name="root"><rule pattern="\b(check|alert)\b"><token type="Keyword"/></rule><rule pattern="."><token type="Text"/></rule></state></rules></lexer>`), 0o600)
		if _, err := syntax.InstallLanguagePack(xmlPath, state.langPacksDir()); err != nil {
			t.Fatalf("InstallLanguagePack: %v", err)
		}

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()

		state.command(sharePackCommand)
		checkDualViewport(t, session, "share-pack-light")
		saveShot(session, "11-p3-share-pack-sync-light.png")

		// Toggle Snippets off and back on via real driver clicks
		clickID(t, drv, shareToggleSnipID)
		if state.sharePackUI.includeSnips {
			t.Fatal("expected includeSnips toggled false")
		}
		clickID(t, drv, shareToggleSnipID)
		if !state.sharePackUI.includeSnips {
			t.Fatal("expected includeSnips toggled true")
		}

		// Round-trip save & import share pack
		packFile := filepath.Join(dir, "group.vivapad-pack.json")
		if err := sharepack.SaveFile(packFile, state.buildSharePack()); err != nil {
			t.Fatalf("SaveFile: %v", err)
		}
		sum, err := state.importSharePackFromFile(packFile)
		if err != nil || sum.Themes == 0 || sum.LogRuleSets == 0 {
			t.Fatalf("importSharePackFromFile: err=%v sum=%+v", err, sum)
		}

		state.command("Theme: Modern Dark")
		checkDualViewport(t, session, "share-pack-dark")
		saveShot(session, "12-p3-share-pack-sync-dark.png")

		clickID(t, drv, shareCloseID)
		if state.sharePackUI.open {
			t.Fatal("share pack dialog did not close on header X")
		}

		// Verify all 3 official API v1 extension examples present and runnable
		for _, id := range []string{"json-stats", "log-error-summary", "env-masker"} {
			if !slices.Contains(extension.OfficialExampleSpecs(), id) {
				t.Fatalf("missing official example %s", id)
			}
		}
	})

	// =========================================================================
	// Scene 06: Empty Launchpad "30s Quick Setup" pill, UTF-8 Stdin Chunking & Extension Gutter Decorations
	// =========================================================================
	t.Run("P1_P3_LaunchpadPillStdinUTF8AndExtensionDecorations", func(t *testing.T) {
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		t.Cleanup(func() {
			if state.unregisterCrashHook != nil {
				state.unregisterCrashHook()
			}
		})
		state.chineseUI = true
		state.language = "zh-CN"

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		drv := session.Driver()
		checkDualViewport(t, session, "empty-launchpad-quick-setup")
		saveShot(session, "14-p1-empty-launchpad-quick-setup-light.png")

		// Real click on non-intrusive "30s 上手" pill on empty launchpad opens Quick Setup Guide
		clickID(t, drv, emptyLaunchQuickSetupID)
		if !state.onboarding.open {
			t.Fatal("clicking empty launchpad Quick Setup pill did not open onboarding")
		}
		clickID(t, drv, onboardingCloseID)

		// Verify multibyte UTF-8 / Emoji stream chunking across tiny 8-byte boundaries + tab-close cleanup
		rawMultibyte := "第一行：分布式链路追踪 🚀 正常\n第二行：连接池超时 🔥 告警\n"
		var reassembled strings.Builder
		streamUTF8Chunks(strings.NewReader(rawMultibyte), 8, func(chunk string) bool {
			if strings.ContainsRune(chunk, '\uFFFD') {
				t.Fatalf("UTF-8 rune corrupted in chunk %q", chunk)
			}
			reassembled.WriteString(chunk)
			return true
		})
		if reassembled.String() != rawMultibyte {
			t.Fatalf("UTF-8 stream mismatch: got %q, want %q", reassembled.String(), rawMultibyte)
		}

		state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{StreamID: "utf8-s", StreamKind: "start", StreamTitle: "stream-utf8 (live)", HasStdin: true})
		state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{StreamID: "utf8-s", StreamKind: "chunk", Stdin: rawMultibyte, HasStdin: true})
		if len(state.liveStreams) != 1 {
			t.Fatalf("expected 1 active live stream, got %d", len(state.liveStreams))
		}
		state.closeTab(state.space.Active)
		if len(state.liveStreams) != 0 {
			t.Fatalf("closing live stream tab leaked liveStreams map: %+v", state.liveStreams)
		}

		// Render Extension API v1 LineDecorations onto editor gutter markers in dark theme
		state.command("Theme: Modern Dark")
		decDoc := state.space.Current()
		decDoc.Name = "service_health.go"
		decDoc.Editor.Insert(strings.Join([]string{
			"package health",
			"",
			"func CheckDatabase(dsn string) error {",
			"\t// Extension marker: slow query hotspot",
			"\treturn pingWithTimeout(dsn, 250)",
			"}",
			"",
			"func CheckCache(addr string) error {",
			"\t// Extension marker: healthy",
			"\treturn pingCache(addr)",
			"}",
		}, "\n") + "\n")
		state.languages[decDoc] = ".go"
		state.ensureWorkbench().SetDecorations(documentDecorationKey(decDoc), "ext:log-error-summary", []workbench.LineDecoration{
			{Line: 4, Badge: "HOT", Color: "#ef4444", Hover: "p99 > 250ms"},
			{Line: 9, Badge: "OK", Color: "#22c55e", Hover: "healthy"},
		})
		checkDualViewport(t, session, "extension-gutter-decorations-dark")
		saveShot(session, "15-p3-extension-gutter-decorations-dark.png")
	})
}
