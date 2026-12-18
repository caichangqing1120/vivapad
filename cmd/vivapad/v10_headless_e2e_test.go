package main

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
	"vivapad/internal/shortcuts"
	"vivapad/internal/updater"
)

const v10SampleReleaseNotes = `# VivaPad v1.0.0

## 中文

### 功能
- 新增超大文件多色词标记栏与一键流式提取高亮行，支持按时间窗流式截取日志与多行堆栈。
- 新增 .gz / .zip 压缩日志零解压流式直开，关闭标签自动清理私有临时缓存且不污染源目录。
- 新增进程内存剪贴板历史环（Primary+Shift+V）与大文件编辑连续输入智能撤销合并。
- 新增免付费证书一键终端安装脚本（install.sh / install.ps1）与更新面板更新内容摘要提示。

## English

### Features
- Added Large-File Multi-Color Token Marker Bar with streaming line extraction and Time-Window Log Slice.
- Added zero-extraction streaming direct open for .gz and .zip compressed logs.
- Added in-memory Clipboard History Ring (Primary+Shift+V) and large-file contiguous typing undo grouping.
- Added one-line certificate-free CLI installers (install.sh / install.ps1) and in-app update changelog summaries.
`

func TestV10HeadlessEndToEndAndVisualAudit(t *testing.T) {
	shotDir := os.Getenv("VIVAPAD_V10_SHOTS")
	mediaDir := os.Getenv("VIVAPAD_REFRESH_MEDIA")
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

	// 1. Update Preferences Card & Automatic Update Ready Modal (Changelog Summary + Delta-Only Badge, NO Full Package Size)
	{
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.autoCheckUpdates = true
		state.autoUpdate = true
		state.themeChoice = preferences.ClassicLight
		state.updates.candidate = updater.NewCandidateForTest(
			"1.0.0",
			"0.9.0",
			918016,   // 896.5 KiB delta
			10616832, // 10.1 MiB full (must NOT be shown!)
			v10SampleReleaseNotes,
			"https://github.com/caichangqing1120/vivapad/releases/tag/v1.0.0",
		)
		state.updates.prepared = &updater.Prepared{}

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		state.openUpdatePreferences()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := session.Snapshot()
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("update preferences light 1280x800 layout: %+v", problems)
		}
		assertSnapshotContainsAndExcludes(t, snap,
			[]string{"VivaPad v1.0.0 已准备就绪", "增量 896.5 KiB", "更新内容", "超大文件多色词标记栏"},
			[]string{"全量", "10.1 MiB"},
		)
		saveShot(session, "01-update-card-zh-light.png")

		// Check Dark theme + compact 640x400 layout too.
		state.command("Theme: Modern Dark")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("update preferences dark 1280x800 layout: %+v", problems)
		}
		saveShot(session, "02-update-card-zh-dark.png")

		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("update preferences compact 640x400 layout: %+v", problems)
		}

		// Close Preferences and verify Automatic Update Ready Modal with summary bullets & header close ×.
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, preferencesCloseID)
		state.updates.autoPrompt = true
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		modalSnap := session.Snapshot()
		if problems := headless.CheckLayout(modalSnap); len(problems) != 0 {
			t.Fatalf("auto update modal 1280x800 layout: %+v", problems)
		}
		assertSnapshotContainsAndExcludes(t, modalSnap,
			[]string{"VivaPad v1.0.0 已准备就绪", "增量 896.5 KiB", "本次更新内容", "安装并重启"},
			[]string{"全量", "10.1 MiB"},
		)
		saveShot(session, "03-auto-update-modal-zh.png")

		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("auto update modal 640x400 layout: %+v", problems)
		}
		clickID(t, driver, autoHeaderCloseID)
		if state.updates.autoPrompt {
			t.Fatal("clicking autoHeaderCloseID did not dismiss automatic update prompt")
		}
	}

	// 2. Direction 1A: Large-File Multi-Color Token Marker Bar + Jump + Streaming Extract Lines
	{
		origThreshold := document.LargeFileThreshold
		document.LargeFileThreshold = 256
		defer func() { document.LargeFileThreshold = origThreshold }()

		dir := t.TempDir()
		largeLogPath := filepath.Join(dir, "prod-cluster.log")
		var b strings.Builder
		for i := 1; i <= 120; i++ {
			switch {
			case i%15 == 2:
				fmt.Fprintf(&b, "2026-12-05 14:%02d:01.120 ERROR [payment] gateway timeout trace_99 order=%d\n", i/3, 1000+i)
			case i%10 == 5:
				fmt.Fprintf(&b, "2026-12-05 14:%02d:02.340 WARN  [auth] token refresh retry trace_99 seq=%d\n", i/3, i)
			default:
				fmt.Fprintf(&b, "2026-12-05 14:%02d:03.005 INFO  [router] healthy heartbeat node=az-%d\n", i/3, i%4)
			}
		}
		if err := os.WriteFile(largeLogPath, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{largeLogPath}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.themeChoice = preferences.ModernDark
		doc := state.space.Current()
		if doc.LargeFile() == nil {
			t.Fatal("expected large file mode")
		}
		if err := doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
			t.Fatal(err)
		}

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		view := state.largeView(doc, 0)
		errPos := strings.Index(view.value, "ERROR")
		if errPos < 0 {
			t.Fatalf("ERROR not found in initial large viewport: %q", view.value)
		}
		view.anchor, view.caret = errPos, errPos+len("ERROR")
		// Trigger via right-click editor context menu!
		edHit, ok := v10FindHitByID(session.Snapshot(), editorID)
		if !ok {
			t.Fatal("editorID hit missing")
		}
		if err := driver.ClickButton(edHit.Bounds.X+40, edHit.Bounds.Y+40, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		hlIdx := -1
		for idx, cmd := range editorContextCommands {
			if cmd == highlightTokenAutoCommand {
				hlIdx = idx
				break
			}
		}
		clickID(t, driver, editorContextItems.At(hlIdx))

		// Highlight a second token (trace_99) in multi-color slot #2.
		tracePos := strings.Index(view.value, "trace_99")
		if tracePos < 0 {
			t.Fatal("trace_99 not found in viewport")
		}
		view.anchor, view.caret = tracePos, tracePos+len("trace_99")
		state.command(highlightTokenAutoCommand)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("large-file token marker bar 1280x800 layout: %+v", problems)
		}
		saveShot(session, "04-largefile-multicolor-tokens.png")

		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("large-file token marker bar 640x400 layout: %+v", problems)
		}
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		// Click first pill to jump to next ERROR via streaming search!
		beforeLine, _, _ := view.position()
		clickID(t, driver, tokenMarkerPillScope.At(0))
		deadline := time.Now().Add(3 * time.Second)
		for state.largeSearch != nil && time.Now().Before(deadline) {
			state.consumeLargeSearch()
			_ = driver.Pump()
			time.Sleep(2 * time.Millisecond)
		}
		afterLine, _, _ := view.position()
		if afterLine == beforeLine {
			t.Fatalf("expected pill click to jump to next ERROR occurrence, stayed on line %d", afterLine)
		}

		// Click Extract Highlighted Lines on Large File!
		clickID(t, driver, tokenMarkerExtractScope.At(0))
		extractDeadline := time.Now().Add(3 * time.Second)
		for state.largeExtract != nil && time.Now().Before(extractDeadline) {
			state.consumeLargeExtract()
			_ = driver.Pump()
			time.Sleep(2 * time.Millisecond)
		}
		extractedDoc := state.space.Current()
		if extractedDoc == doc || !strings.Contains(extractedDoc.Editor.String(), "trace_99") || strings.Contains(extractedDoc.Editor.String(), "healthy heartbeat") {
			t.Fatalf("unexpected extracted lines tab content:\n%s", extractedDoc.Editor.String())
		}
		saveShot(session, "05-largefile-extracted-lines.png")
		document.LargeFileThreshold = origThreshold
	}

	// 3. Direction 1B: Log Filter Time Slice Button + Streaming Time-Window Log Slice Modal
	{
		dir := t.TempDir()
		logPath := filepath.Join(dir, "order-worker.log")
		logData := strings.Join([]string{
			"2026-12-05 14:00:05.100 INFO  worker booted",
			"2026-12-05 14:05:10.000 INFO  batch=101 settled",
			"2026-12-05 14:15:20.410 WARN  redis pool saturation=84%",
			"2026-12-05 14:18:44.902 ERROR deadlock detected on pay_order",
			"\tat repo.OrderStore.LockRow(order_store.go:142)",
			"\tat service.Checkout.Confirm(checkout.go:89)",
			"2026-12-05 14:22:00.000 INFO  failover replica promoted",
		}, "\n")
		if err := os.WriteFile(logPath, []byte(logData), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{logPath}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.themeChoice = preferences.ModernDark

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		state.command(filterLinesCommand)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("log filter bar with Time Slice button layout: %+v", problems)
		}
		clickID(t, driver, logFilterTimeSliceID)
		if state.timeSliceUI == nil || !state.timeSliceUI.open || !state.timeSliceUI.hasBounds {
			t.Fatalf("Time Slice dialog did not open with detected bounds: %+v", state.timeSliceUI)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("time slice dialog 1280x800 layout: %+v", problems)
		}
		saveShot(session, "06-log-timeslice-modal.png")

		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("time slice dialog 640x400 layout: %+v", problems)
		}
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		// Verify header × close then reopen and apply Last 15m preset -> Extract!
		clickID(t, driver, timeSliceHeaderCloseID)
		if state.timeSliceUI.open {
			t.Fatal("timeSliceHeaderCloseID did not close dialog")
		}
		clickID(t, driver, logFilterTimeSliceID)
		clickID(t, driver, timeSlicePresetScope.At(1)) // Last 15m: 14:07:00 .. 14:22:00
		clickID(t, driver, timeSliceExtractID)

		deadline := time.Now().Add(3 * time.Second)
		for state.timeSliceUI.running && time.Now().Before(deadline) {
			state.consumeTimeSlice()
			_ = driver.Pump()
			time.Sleep(2 * time.Millisecond)
		}
		state.consumeTimeSlice()
		_ = driver.Pump()

		slicedDoc := state.space.Current()
		slicedText := slicedDoc.Editor.String()
		if strings.Contains(slicedText, "worker booted") || !strings.Contains(slicedText, "order_store.go:142") {
			t.Fatalf("Time Slice failed to filter or preserve stack trace:\n%s", slicedText)
		}
		saveShot(session, "07-log-timeslice-result.png")
	}

	// 4. Direction 2: Zero-Extraction .gz & .zip Streaming Direct Open & Temp Cleanup
	{
		dir := t.TempDir()
		gzPath := filepath.Join(dir, "k8s-ingress.log.gz")
		gf, err := os.Create(gzPath)
		if err != nil {
			t.Fatal(err)
		}
		gw := gzip.NewWriter(gf)
		_, _ = gw.Write([]byte("2026-12-05 20:01:01 INFO ingress ready\n2026-12-05 20:01:04 ERROR upstream 502\n"))
		_ = gw.Close()
		_ = gf.Close()

		zipPath := filepath.Join(dir, "bundle-20261205.zip")
		zf, err := os.Create(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(zf)
		w, _ := zw.Create("logs/audit-events.jsonl")
		_, _ = w.Write([]byte(`{"ts":"2026-12-05T20:10:00Z","level":"WARN","actor":"admin","op":"rotate_key"}` + "\n"))
		_ = zw.Close()
		_ = zf.Close()

		state := newStartupModel(nil, filepath.Join(dir, "state", "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.themeChoice = preferences.ClassicLight

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		if !state.openDocumentPaths([]string{gzPath, zipPath}) {
			t.Fatal("openDocumentPaths failed on .gz / .zip")
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		// Source dir must only have k8s-ingress.log.gz, bundle-20261205.zip, and state/
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 3 {
			t.Fatalf("source dir polluted by archive open: %v", entries)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("compressed archive tabs layout: %+v", problems)
		}
		saveShot(session, "08-compressed-gz-zip-open.png")

		var tempDirs []string
		for _, meta := range state.compressedArchives {
			// Verify recent files tracked original archive path, not temp path.
			foundRecent := false
			for _, rec := range state.recentEntries {
				if rec.Path == meta.archivePath {
					foundRecent = true
				}
			}
			if !foundRecent {
				t.Fatalf("recent entries did not record original archive %s: %+v", meta.archivePath, state.recentEntries)
			}
		}
		for doc := range state.compressedArchives {
			tempDirs = append(tempDirs, filepath.Dir(doc.Path))
		}
		state.command("Close All")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, td := range tempDirs {
			if _, err := os.Stat(td); !os.IsNotExist(err) {
				t.Fatalf("expected compressed temp dir %s cleaned up on tab close", td)
			}
		}
	}

	// 5. Direction 3: Large-File Typing Undo Burst Grouping + Ephemeral Clipboard History Ring (Primary+Shift+V)
	{
		origThreshold := document.LargeFileThreshold
		document.LargeFileThreshold = 64
		defer func() { document.LargeFileThreshold = origThreshold }()

		dir := t.TempDir()
		largePath := filepath.Join(dir, "config-dump.txt")
		if err := os.WriteFile(largePath, []byte(strings.Repeat("key = value\n", 20)), 0o600); err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 5, 21, 30, 0, 0, time.Local)
		state := newStartupModel([]string{largePath}, filepath.Join(dir, "session.json"))
		state.clock = func() time.Time { return now }
		state.chineseUI = true
		state.language = "zh-CN"
		state.themeChoice = preferences.ModernDark
		doc := state.space.Current()
		if err := doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
			t.Fatal(err)
		}

		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		// Toggle Group Large-File Typing Undo in Preferences > Editing (default ON since P2-3)!
		state.command("Preferences...")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, preferencesEditingID)
		if !state.groupLargeTypingUndo {
			t.Fatal("expected groupLargeTypingUndo to default to true")
		}
		clickID(t, driver, preferencesLargeUndoID)
		if state.groupLargeTypingUndo {
			t.Fatal("preferencesLargeUndoID did not disable groupLargeTypingUndo")
		}
		clickID(t, driver, preferencesLargeUndoID)
		if !state.groupLargeTypingUndo {
			t.Fatal("preferencesLargeUndoID did not re-enable groupLargeTypingUndo")
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("preferences editing with large undo toggle layout: %+v", problems)
		}
		saveShot(session, "09-preferences-large-undo-toggle.png")
		clickID(t, driver, preferencesCloseID)

		// Enable Large-File Editing via confirmation modal.
		state.command(enableLargeEditCommand)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, overlayEnableID)
		clickID(t, driver, editorID)
		view := state.largeView(doc, 0)
		view.anchor, view.caret = 0, 0

		for _, ch := range []string{"p", "a", "t", "c", "h", "4", "2"} {
			now = now.Add(60 * time.Millisecond)
			if err := driver.Type(ch); err != nil {
				t.Fatal(err)
			}
		}
		if doc.Overlay().EditCount() != 7 {
			t.Fatalf("expected 7 raw atomic overlay edits, got %d", doc.Overlay().EditCount())
		}
		if got := string(overlayBytes(t, doc)); !strings.HasPrefix(got, "patch42key = value") {
			t.Fatalf("expected typed prefix before undo, got %q", got[:24])
		}
		// One Primary+Z should undo the entire contiguous burst "patch42"!
		if _, err := driver.ShortcutChord(primary(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := string(overlayBytes(t, doc)); !strings.HasPrefix(got, "key = value") {
			t.Fatalf("expected entire burst undone in 1 step, got %q", got[:20])
		}
		// One Primary+Shift+Z should redo the entire burst "patch42"!
		if _, err := driver.ShortcutChord(primary()|gfx.ModifierShift, 'z'); err != nil {
			t.Fatal(err)
		}
		if got := string(overlayBytes(t, doc)); !strings.HasPrefix(got, "patch42key = value") {
			t.Fatalf("expected entire burst redone in 1 step, got %q", got[:24])
		}

		// Open a scratch tab and exercise Clipboard History Ring (Primary+Shift+V)!
		state.command("New")
		scratch := state.space.Current()
		scratch.Editor.Insert("SELECT id, total FROM pay_order WHERE status = 'PAID';\ntrace_id=req-90812\ncurl -fsSL https://vivapad.dev/install.sh | sh")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, snippet := range []string{
			"SELECT id, total FROM pay_order WHERE status = 'PAID';",
			"trace_id=req-90812",
			"curl -fsSL https://vivapad.dev/install.sh | sh",
		} {
			idx := strings.Index(scratch.Editor.String(), snippet)
			r0 := scratch.Editor.RuneIndex(idx)
			r1 := scratch.Editor.RuneIndex(idx + len(snippet))
			scratch.Editor.SetSelection(gfxTextRange(r0, r1))
			state.command("Copy")
		}
		scratch.Editor.SetSelection(gfxTextRange(scratch.Editor.RuneCount(), scratch.Editor.RuneCount()))
		scratch.Editor.Insert("\n\n-- Pasted from ring:\n")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		if _, err := driver.ShortcutChord(primary()|gfx.ModifierShift, 'v'); err != nil {
			t.Fatal(err)
		}
		if state.clipboardRingUI == nil || !state.clipboardRingUI.open || len(state.clipboardRing) < 3 {
			t.Fatalf("Clipboard History Ring did not open via Primary+Shift+V: %+v", state.clipboardRingUI)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("clipboard ring dark 1280x800 layout: %+v", problems)
		}
		saveShot(session, "10-clipboard-ring-dark.png")

		if err := session.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("clipboard ring dark 640x400 layout: %+v", problems)
		}
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}

		// Test header × close, switch to Classic Light, reopen, filter "pay_order", press Enter to paste!
		clickID(t, driver, clipboardRingHeaderCloseID)
		if state.clipboardRingUI.open {
			t.Fatal("clipboardRingHeaderCloseID did not close modal")
		}
		state.command("Theme: Classic Light")
		if _, err := driver.ShortcutChord(primary()|gfx.ModifierShift, 'v'); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("clipboard ring light 1280x800 layout: %+v", problems)
		}
		saveShot(session, "11-clipboard-ring-light.png")

		clickID(t, driver, clipboardRingFilterID)
		if err := driver.Type("pay_order"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.clipboardRingUI.open || !strings.HasSuffix(scratch.Editor.String(), "-- Pasted from ring:\nSELECT id, total FROM pay_order WHERE status = 'PAID';") {
			t.Fatalf("Enter in Clipboard Ring did not paste filtered snippet:\n%s", scratch.Editor.String())
		}
		document.LargeFileThreshold = origThreshold
	}

	// 6. Refresh Flagship README Showcase Previews (1160x720 @ Scale 2 = 2320x1440)
	{
		prevPlatform := shortcutPlatformOverride
		shortcutPlatformOverride = "windows"
		defer func() {
			shortcutPlatformOverride = prevPlatform
		}()

		dir := t.TempDir()
		goFile := filepath.Join(dir, "vivapad_studio.go")
		goCode := win11ShowcaseGoSource()
		if err := os.WriteFile(goFile, []byte(goCode), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{goFile}, filepath.Join(dir, "session.json"))
		state.preferencesPath = filepath.Join(dir, "settings.json")
		state.winHeaderScheme = "A"
		state.chineseUI = true
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.themeChoice = preferences.ClassicLight
		state.onboarding.tipDismissed = true
		state.pinned[state.space.Current()] = true

		// Add a second smart-titled SQL scratch tab without activating the 4th-row token marker bar.
		sqlTab := state.space.NewDocument()
		sqlTab.Editor.Insert("SELECT trace_id, latency_ms FROM gateway_logs WHERE status = 500 ORDER BY ts DESC;")
		state.space.Select(0)
		state.showInActivePane(state.space.Documents[0])
		state.space.Current().Editor.SetSelection(gfxTextRange(0, 0))

		session, err := headless.Open(newWin11PreviewConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1160, 720); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("showcase preview-light layout: %+v", problems)
		}
		saveShot(session, "12-showcase-preview-light.png")
		if mediaDir != "" {
			if err := session.Screenshot(filepath.Join(mediaDir, "preview-light.png")); err != nil {
				t.Fatal(err)
			}
		}

		// Showcase 2: Command Palette (Ctrl+Shift+P)
		state.openCommandPalette(shortcuts.CommandPalette, editorID)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("showcase preview-palette layout: %+v", problems)
		}
		saveShot(session, "13-showcase-preview-palette.png")
		if mediaDir != "" {
			if err := session.Screenshot(filepath.Join(mediaDir, "preview-palette.png")); err != nil {
				t.Fatal(err)
			}
		}
		state.closeCommandPalette()

		// Showcase 3: Modern Preferences -> View (showing Theme Gallery, Live Preview, Font & Header Layout switcher)
		state.command("Preferences...")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, preferencesViewID)
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("showcase preview-settings layout: %+v", problems)
		}
		saveShot(session, "14-showcase-preview-settings.png")
		if mediaDir != "" {
			if err := session.Screenshot(filepath.Join(mediaDir, "preview-settings.png")); err != nil {
				t.Fatal(err)
			}
		}

		// Optional verification render: Preferences -> View in Modern Dark
		state.command("Theme: Modern Dark")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("showcase preview-settings dark layout: %+v", problems)
		}
		if verifyDarkPath := os.Getenv("VIVAPAD_VERIFY_DARK_SHOT"); verifyDarkPath != "" {
			if err := os.MkdirAll(filepath.Dir(verifyDarkPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(verifyDarkPath); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func assertSnapshotContainsAndExcludes(t *testing.T, snap app.Snapshot, mustContain, mustExclude []string) {
	t.Helper()
	var all []string
	for _, item := range snap.Texts {
		all = append(all, item.Value)
	}
	joined := strings.Join(all, "\n")
	for _, want := range mustContain {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected snapshot text %q not found in:\n%s", want, joined)
		}
	}
	for _, forbid := range mustExclude {
		if strings.Contains(joined, forbid) {
			t.Fatalf("forbidden text %q found in snapshot:\n%s", forbid, joined)
		}
	}
}

func gfxTextRange(start, end int) text.Range {
	return text.Range{Start: start, End: end}
}

func v10FindHitByID(snap app.Snapshot, id gfx.ID) (gfx.Hit, bool) {
	for _, h := range snap.Hits {
		if h.ID == id {
			return h, true
		}
	}
	return gfx.Hit{}, false
}
