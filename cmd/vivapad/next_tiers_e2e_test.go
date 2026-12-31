package main

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
)

func saveNextTierShot(t *testing.T, session *headless.Session, filename string) {
	t.Helper()
	shotDir := os.Getenv("VIVAPAD_P0_P3_SHOTS")
	if shotDir == "" {
		return
	}
	if err := os.MkdirAll(shotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(shotDir, filename)); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
		t.Fatal(err)
	}
}

func assertZeroLayoutProblems(t *testing.T, session *headless.Session, label string) {
	t.Helper()
	if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
		t.Fatalf("%s layout problems: %+v", label, problems)
	}
}

func TestNextTiersEmptyUntitledClearedCloseAndLocalizedModalE2E(t *testing.T) {
	root := t.TempDir()
	hostsPath := filepath.Join(root, "hosts")
	if err := os.WriteFile(hostsPath, []byte("127.0.0.1 localhost\n::1 localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Monokai")
	if err := state.space.Open(hostsPath); err != nil {
		t.Fatal(err)
	}
	hostsDoc := state.space.Current()
	state.pinned[hostsDoc] = true

	// Advance untitled counter to match "new 3" / "未命名 3".
	tmp2 := state.space.NewDocument()
	_ = state.space.Close(state.documentIndex(tmp2), true)
	untitled := state.space.NewDocument()
	if untitled.Name != "new 3" {
		t.Fatalf("expected untitled doc name 'new 3', got %q", untitled.Name)
	}
	state.showInActivePane(untitled)

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	assertZeroLayoutProblems(t, session, "initial untitled Monokai")

	// 1. Type whitespace-only so title stays "未命名 3" while buffer is non-empty & dirty,
	//    and verify the close dialog localizes "new 3" -> "未命名 3".
	clickID(t, driver, editorID)
	if err := driver.Type("   "); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !untitled.Dirty() {
		t.Fatal("expected whitespace-edited untitled tab to be dirty before clearing")
	}
	clickID(t, driver, tabCloseScope.At(state.tabHitIndex(untitled)))
	if state.pendingClose < 0 {
		t.Fatal("expected close confirmation for non-empty untitled tab")
	}
	assertZeroLayoutProblems(t, session, "localized close modal zh-CN")
	foundLocalizedPrompt := false
	for _, txt := range session.Snapshot().Texts {
		if strings.Contains(txt.Value, "保存对 new 3") {
			t.Fatalf("close modal leaked raw English tab name in Chinese UI: %q", txt.Value)
		}
		if strings.Contains(txt.Value, "保存对 未命名 3 的修改？") {
			foundLocalizedPrompt = true
		}
	}
	if !foundLocalizedPrompt {
		t.Fatalf("expected '保存对 未命名 3 的修改？' in close modal, texts=%+v", session.Snapshot().Texts)
	}
	saveNextTierShot(t, session, "22-untitled-nonempty-close-dialog-zh.png")
	clickID(t, driver, cancelCloseID)

	// 2. Type real content, then delete everything back to empty (without Undo).
	untitled.Editor.SetSelection(text.Range{Start: 0, End: untitled.Editor.RuneCount()})
	untitled.Editor.Insert("draft line 1\ndraft line 2")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !untitled.Dirty() || len(state.changeMarginLines(untitled)) == 0 {
		t.Fatal("expected non-empty untitled tab to be dirty with change margin")
	}

	untitled.Editor.SetSelection(text.Range{Start: 0, End: untitled.Editor.RuneCount()})
	untitled.Editor.DeleteBackward()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if untitled.Dirty() {
		t.Fatal("emptied untitled tab must NOT remain dirty")
	}
	if bars := state.changeMarginLines(untitled); len(bars) != 0 {
		t.Fatalf("emptied untitled tab must NOT show orphan change-history bars: %+v", bars)
	}
	assertZeroLayoutProblems(t, session, "emptied untitled clean state")
	saveNextTierShot(t, session, "23-untitled-emptied-clean-zh.png")

	// 3. Undo before closing still restores text + dirty + change bar, then Redo clears again.
	state.command("Undo")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !untitled.Dirty() || untitled.Editor.String() != "draft line 1\ndraft line 2" || len(state.changeMarginLines(untitled)) == 0 {
		t.Fatalf("Undo after clearing untitled failed: dirty=%v text=%q", untitled.Dirty(), untitled.Editor.String())
	}
	state.command("Redo")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if untitled.Dirty() || untitled.Editor.String() != "" {
		t.Fatalf("Redo back to empty failed: dirty=%v text=%q", untitled.Dirty(), untitled.Editor.String())
	}

	// 4. Closing the emptied untitled tab via tab close button closes immediately with ZERO modal!
	closeBtnID := tabCloseScope.At(state.tabHitIndex(untitled))
	clickID(t, driver, closeBtnID)
	if state.pendingClose >= 0 {
		t.Fatalf("closing emptied untitled tab unexpectedly opened confirm dialog (pendingClose=%d)", state.pendingClose)
	}
	if state.documentIndex(untitled) >= 0 || len(state.space.Documents) != 1 || state.space.Current() != hostsDoc {
		t.Fatalf("emptied untitled tab did not close cleanly: docs=%d current=%q", len(state.space.Documents), state.space.Current().Name)
	}
}

func writeTestDiagTarGz(t *testing.T, archivePath string) {
	t.Helper()
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	files := []struct {
		name string
		body string
	}{
		{"logs/api.log", "2026-12-06T10:00:01Z INFO [api] listening on :8080\n2026-12-06T10:00:03Z ERROR [api] upstream timeout\n"},
		{"logs/worker.log", "2026-12-06T10:00:02Z WARN [worker] queue lag 120ms\n2026-12-06T10:00:04Z INFO [worker] retry succeeded\n"},
		{"config/settings.yaml", "server:\n  port: 8080\n  retries: 3\n"},
	}
	for _, item := range files {
		hdr := &tar.Header{
			Name:    item.name,
			Mode:    0o644,
			Size:    int64(len(item.body)),
			ModTime: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(item.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestNextTiersArchiveExplorerAndMultiLogMergeE2E(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "diag-bundle.tar.gz")
	writeTestDiagTarGz(t, archivePath)

	state := newModel()
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Modern Dark")

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	if !state.openDocumentPaths([]string{archivePath}) {
		t.Fatalf("failed to open compressed archive: notice=%q", state.notice)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.archiveExplorer.visible || state.activeLeftDock != "archive" {
		t.Fatalf("expected Archive Explorer dock to auto-open for multi-entry bundle: visible=%v active=%q", state.archiveExplorer.visible, state.activeLeftDock)
	}
	assertZeroLayoutProblems(t, session, "Archive Explorer 1280x800")
	saveNextTierShot(t, session, "24-archive-explorer-dark.png")

	if err := session.Resize(800, 600); err != nil {
		t.Fatal(err)
	}
	assertZeroLayoutProblems(t, session, "Archive Explorer 800x600")
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	// Click row 2 (config/settings.yaml) to switch active entry without blind cycling.
	clickID(t, driver, archiveRowScope.At(2))
	if got := state.space.Current().Editor.String(); !strings.Contains(got, "port: 8080") {
		t.Fatalf("expected clicking archive row 2 to open settings.yaml, got %q", got)
	}

	// Click Merge Selected Logs (api.log + worker.log were auto-seeded).
	clickID(t, driver, archiveMergeBtnID)
	deadline := time.Now().Add(5 * time.Second)
	for state.archiveExplorer.mergeJob != nil && time.Now().Before(deadline) {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	mergedText := state.space.Current().Editor.String()
	if strings.Contains(mergedText, "settings.yaml") {
		t.Fatalf("non-log config entry settings.yaml should not be auto-selected for log merge:\n%s", mergedText)
	}
	idx1 := strings.Index(mergedText, "10:00:01Z")
	idx2 := strings.Index(mergedText, "10:00:02Z")
	idx3 := strings.Index(mergedText, "10:00:03Z")
	idx4 := strings.Index(mergedText, "10:00:04Z")
	if idx1 < 0 || idx2 <= idx1 || idx3 <= idx2 || idx4 <= idx3 {
		t.Fatalf("merged log timeline did not interleave chronologically:\n%s", mergedText)
	}
	assertZeroLayoutProblems(t, session, "Merged Archive Logs 1280x800")
	saveNextTierShot(t, session, "25-archive-merged-logs-dark.png")
}

func TestNextTiersTimelineDragBrushSliceE2E(t *testing.T) {
	var b strings.Builder
	base := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	for i := 0; i < 120; i++ {
		ts := base.Add(time.Duration(i) * 10 * time.Second).Format(time.RFC3339)
		level := "INFO"
		if i >= 30 && i <= 60 && i%5 == 0 {
			level = "ERROR"
		} else if i%7 == 0 {
			level = "WARN"
		}
		b.WriteString(ts + " " + level + " request seq=" + strings.Repeat("x", 6) + "\n")
	}
	logPath := filepath.Join(t.TempDir(), "service.log")
	if err := os.WriteFile(logPath, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Modern Dark")
	if err := state.space.Open(logPath); err != nil {
		t.Fatal(err)
	}
	state.showInActivePane(state.space.Current())
	state.documentMapVisible = true

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if !state.logTimelineMode {
		clickID(t, driver, timelineModeToggleID)
	} else if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertZeroLayoutProblems(t, session, "Timeline initial")

	// Find bucket 8 and bucket 24 hit bounds for drag-brush slicing.
	var bStart, bEnd gfx.Rect
	foundStart, foundEnd := false, false
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == timelineBucketScope.At(8) {
			bStart, foundStart = hit.Bounds, true
		}
		if hit.ID == timelineBucketScope.At(24) {
			bEnd, foundEnd = hit.Bounds, true
		}
	}
	if !foundStart || !foundEnd {
		t.Fatalf("timeline bucket hits not found: start=%v end=%v", foundStart, foundEnd)
	}

	cx := bStart.X + bStart.Width/2
	sy := bStart.Y + bStart.Height/2
	ey := bEnd.Y + bEnd.Height/2

	// Simulate brush start + move directly on the config pointer handler so we can inspect the active brush visual!
	cfg := newConfig(state)
	cfg.OnPointer(gfx.PointerEvent{
		Kind:   gfx.PointerDown,
		Button: gfx.PointerButtonPrimary,
		Target: timelineBucketScope.At(8),
		X:      cx,
		Y:      sy,
	})
	cfg.OnPointer(gfx.PointerEvent{
		Kind:   gfx.PointerMove,
		Button: gfx.PointerButtonPrimary,
		Target: timelineBucketScope.At(24),
		X:      cx,
		Y:      ey,
	})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.timelineBrush.dragging || !state.timelineBrush.dragged {
		t.Fatalf("expected active timeline brush state, got %+v", state.timelineBrush)
	}
	assertZeroLayoutProblems(t, session, "Timeline active brush")
	saveNextTierShot(t, session, "26-timeline-brush-active-dark.png")

	docCountBefore := len(state.space.Documents)
	cfg.OnPointer(gfx.PointerEvent{
		Kind:   gfx.PointerUp,
		Button: gfx.PointerButtonPrimary,
		Target: timelineBucketScope.At(24),
		X:      cx,
		Y:      ey,
	})
	deadline := time.Now().Add(3 * time.Second)
	for len(state.space.Documents) == docCountBefore && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		state.handleWake()
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.space.Documents) != docCountBefore+1 {
		t.Fatalf("expected brushed slice to open a new tab, docs=%d want %d (notice=%q)", len(state.space.Documents), docCountBefore+1, state.notice)
	}
	sliced := state.space.Current().Editor.String()
	if sliced == "" || len(sliced) >= len(b.String()) {
		t.Fatalf("expected non-empty subset of log lines, got len=%d (full=%d)", len(sliced), len(b.String()))
	}
}

func TestNextTiersOutlineJSONPathAndLargeFileE2E(t *testing.T) {
	state := newModel()
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Modern Dark")

	var copied string
	state.outlineCopyFn = func(s string) error {
		copied = s
		return nil
	}

	jsonPath := filepath.Join(t.TempDir(), "trace.json")
	jsonBody := "{\n  \"http.status\": 502,\n  \"k8s-pod\": {\n    \"node.name\": \"worker-01\",\n    \"restarts\": 3\n  }\n}\n"
	if err := os.WriteFile(jsonPath, []byte(jsonBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := state.space.Open(jsonPath); err != nil {
		t.Fatal(err)
	}
	state.showInActivePane(state.space.Current())
	state.toggleOutlinePanel()

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	// Select row 1 ("http.status"; row 0 is root "$") so inline quick-copy icon appears on the selected row.
	clickID(t, driver, outlineRowScope.At(1))
	assertZeroLayoutProblems(t, session, "Outline inline copy")
	saveNextTierShot(t, session, "27-outline-inline-copy-dark.png")

	clickID(t, driver, outlineRowCopyScope.At(1))
	if copied != "$['http.status']" {
		t.Fatalf("inline row quick-copy = %q, want $['http.status']", copied)
	}

	// Verify LargeFile JSON supports streaming Outline + Copy Subtree + row jump!
	oldLarge := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = oldLarge })

	largeJSONPath := filepath.Join(t.TempDir(), "huge-trace.json")
	largeJSON := "{\n  \"service.name\": \"gateway\",\n  \"http.status\": 504,\n  \"payload\": {\n    \"detail\": \"" + strings.Repeat("a", 200) + "\"\n  }\n}\n"
	if err := os.WriteFile(largeJSONPath, []byte(largeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := state.space.Open(largeJSONPath); err != nil {
		t.Fatal(err)
	}
	largeDoc := state.space.Current()
	if largeDoc.LargeFile() == nil {
		t.Fatal("expected huge-trace.json to open as LargeFile")
	}
	state.showInActivePane(largeDoc)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// ParseJSONStream emits top-level properties directly (0: service.name, 1: http.status, 2: payload).
	clickID(t, driver, outlineRowScope.At(2))
	if state.outlineSelectedPath != "$.payload" {
		t.Fatalf("LargeFile outline selected path = %q, want $.payload", state.outlineSelectedPath)
	}
	copied = ""
	clickID(t, driver, outlineCopySubtreeID)
	if !strings.Contains(copied, "\"detail\":") {
		t.Fatalf("LargeFile Copy Subtree failed, got %q", copied)
	}
}

func TestNextTiersCompare2HunkActionsAndCeilingE2E(t *testing.T) {
	oldClip := writeCompareClipboard
	var copiedPatch string
	writeCompareClipboard = func(s string) error {
		copiedPatch = s
		return nil
	}
	t.Cleanup(func() { writeCompareClipboard = oldClip })

	state := newModel()
	state.language = "zh-CN"
	state.resolveInterfaceLanguage()
	state.command("Theme: Modern Dark")

	leftDoc := state.space.Current()
	leftDoc.Name = "config-prod.yaml"
	leftDoc.Editor.Insert("host: api.internal\nport: 8080\ntimeout: 5s\nretries: 2\n")

	rightDoc := state.space.NewDocument()
	rightDoc.Name = "config-staging.yaml"
	rightDoc.Editor.Insert("host: api.internal\nport: 9090\ntimeout: 5s\nretries: 5\n")

	state.splitEnabled = true
	state.paneDocs = [2]*document.Document{leftDoc, rightDoc}
	state.paneOwner[leftDoc] = 0
	state.paneOwner[rightDoc] = 1
	state.activePane = 0
	state.space.Select(0)
	state.command(compareSplitCommand)

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	assertZeroLayoutProblems(t, session, "Compare 2.0 dual bridge 1280x800")
	saveNextTierShot(t, session, "28-compare-2-dual-bridge-dark.png")

	// 1. Copy unified hunk patch.
	clickID(t, driver, compareCopyHunkID)
	if !strings.Contains(copiedPatch, "@@") || !strings.Contains(copiedPatch, "-port: 8080") || !strings.Contains(copiedPatch, "+port: 9090") {
		t.Fatalf("unexpected unified hunk patch:\n%s", copiedPatch)
	}

	// 2. Dual bridge: click left-arrow on hunk 0 to pull right ("port: 9090") into leftDoc!
	clickID(t, driver, compareBridgeApplyLeftScp.At(0))
	if !strings.Contains(leftDoc.Editor.String(), "port: 9090") || !strings.Contains(leftDoc.Editor.String(), "retries: 2") {
		t.Fatalf("left-arrow bridge apply failed:\n%s", leftDoc.Editor.String())
	}

	// Undo restores leftDoc so both hunks are active again, then test Apply All atomic undo!
	leftDoc.Editor.Undo()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	beforeRight := rightDoc.Editor.String()
	clickID(t, driver, compareApplyAllID)
	if rightDoc.Editor.String() != leftDoc.Editor.String() {
		t.Fatalf("Apply All did not synchronize target document:\ngot:  %q\nwant: %q", rightDoc.Editor.String(), leftDoc.Editor.String())
	}
	// Single Undo restores ALL hunks atomically!
	if !rightDoc.Editor.Undo() || rightDoc.Editor.String() != beforeRight {
		t.Fatalf("Apply All was not a single undoable group:\ngot:  %q\nwant: %q", rightDoc.Editor.String(), beforeRight)
	}

	// 3. Verify Compare ceiling accepts Lightweight (> LightweightThreshold, < LargeFileThreshold) documents!
	oldLight := document.LightweightThreshold
	document.LightweightThreshold = 64
	t.Cleanup(func() { document.LightweightThreshold = oldLight })
	lightPath := filepath.Join(t.TempDir(), "medium.log")
	if err := os.WriteFile(lightPath, []byte(strings.Repeat("line-data\n", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	lightDoc, err := document.Open(lightPath)
	if err != nil {
		t.Fatal(err)
	}
	defer lightDoc.Close()
	if !lightDoc.Lightweight() {
		t.Fatal("expected medium.log to open in Lightweight mode")
	}
	if !canCompareDocument(lightDoc) {
		t.Fatal("Compare 2.0 must accept Lightweight documents below LargeFileThreshold (64 MiB)")
	}
}

func TestNextTiersSmoothWheelAndLigaturesE2E(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "preferences.json")
	state := newModel()
	state.preferencesPath = prefsPath

	if !state.fontLigatures || !state.smoothWheel {
		t.Fatalf("expected fontLigatures and smoothWheel enabled by default: lig=%v wheel=%v", state.fontLigatures, state.smoothWheel)
	}

	// Toggle off both preferences and verify disk persistence.
	state.command(fontLigaturesCommand)
	state.command(smoothWheelCommand)
	if state.fontLigatures || state.smoothWheel {
		t.Fatalf("expected toggles to turn off: lig=%v wheel=%v", state.fontLigatures, state.smoothWheel)
	}
	loaded, err := preferences.Load(prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.FontLigaturesDisabled || !loaded.SmoothScrollDisabled {
		t.Fatalf("preferences did not persist disabled flags: %+v", loaded)
	}
	// Toggle back on.
	state.command(fontLigaturesCommand)
	state.command(smoothWheelCommand)

	// Verify pure-ASCII Lightweight document skips ShapedBidi for < 8 ms fast grid rendering,
	// while normal code documents use ShapedBidi when fontLigatures is enabled.
	codeDoc := state.space.Current()
	codeDoc.Editor.Insert("if a != b && c >= d {}\n")
	if shaped, _ := state.editorPresentation(codeDoc, codeDoc.Editor.String()); !shaped {
		t.Fatal("expected normal code doc with fontLigatures=true to enable ShapedBidi")
	}
	state.fontLigatures = false
	if shaped, _ := state.editorPresentation(codeDoc, codeDoc.Editor.String()); shaped {
		t.Fatal("expected pure-ASCII doc with fontLigatures=false to disable ShapedBidi")
	}
	state.fontLigatures = true

	oldLight := document.LightweightThreshold
	document.LightweightThreshold = 64
	t.Cleanup(func() { document.LightweightThreshold = oldLight })
	asciiLightPath := filepath.Join(t.TempDir(), "ascii.log")
	if err := os.WriteFile(asciiLightPath, []byte(strings.Repeat("2026-12-06 INFO fast ascii row\n", 40)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := state.space.Open(asciiLightPath); err != nil {
		t.Fatal(err)
	}
	lightDoc := state.space.Current()
	state.showInActivePane(lightDoc)
	if shaped, _ := state.editorPresentation(lightDoc, state.cachedDocText(lightDoc)); shaped {
		t.Fatal("expected pure-ASCII Lightweight document to bypass ShapedBidi for fast grid rendering")
	}

	// Verify smooth wheel damping interpolates across multiple frames when active!
	var lines strings.Builder
	for i := 0; i < 300; i++ {
		lines.WriteString("line content for smooth wheel damping verification\n")
	}
	scrollDoc := state.space.NewDocument()
	scrollDoc.Editor.Insert(lines.String())
	scrollDoc.Editor.MoveTo(0, false)
	state.showInActivePane(scrollDoc)
	state.forceSmoothWheel = true

	session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1024, 700); err != nil {
		t.Fatal(err)
	}

	cfg := newConfig(state)
	ed := state.codeEditorForPane(0)
	res := cfg.OnScroll(gfx.ScrollEvent{
		Target: editorID,
		DeltaY: 120,
	})
	if !res.Handled || !res.Repaint || !state.wheelSmooth[0].Active() {
		t.Fatalf("expected discrete wheel event to arm smoother: res=%+v active=%v", res, state.wheelSmooth[0].Active())
	}
	initialScrollY := ed.ScrollY()
	if initialScrollY <= 0 {
		t.Fatalf("expected immediate Frame-0 scroll response > 0, got %v", initialScrollY)
	}
	clockNow := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	state.clock = func() time.Time {
		clockNow = clockNow.Add(16 * time.Millisecond)
		return clockNow
	}
	prevY := initialScrollY
	progressedFrames := 0
	for step := 0; step < 25 && state.wheelSmooth[0].Active(); step++ {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		curY := ed.ScrollY()
		if curY > prevY {
			progressedFrames++
			prevY = curY
		}
	}
	finalScrollY := ed.ScrollY()
	if state.wheelSmooth[0].Active() {
		t.Fatal("expected smooth wheel decay to settle to idle after frame progression")
	}
	if progressedFrames < 3 || finalScrollY <= initialScrollY || finalScrollY > initialScrollY*3 {
		t.Fatalf("expected multi-frame smooth decay (%d frames) beyond Frame-0 (%v) without runaway rounding, got final=%v", progressedFrames, initialScrollY, finalScrollY)
	}
}
