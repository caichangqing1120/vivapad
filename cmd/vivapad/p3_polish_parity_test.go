package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/outline"
	"vivapad/internal/session"
)

func TestP3ToolbarContextActionsAndLeftDockIconDegradation(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Name = "server.log"
	doc.Editor.Insert("2026-01-01 ERROR failed\n")
	state.configureCode(doc)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	// Cut/Copy/Paste removed from main toolbar; Compare, Pipeline, and Log context toggle surfaced.
	for _, removed := range []gfx.ID{cutID, copyID, pasteID} {
		if snapshotHasHit(snap, removed) {
			t.Fatalf("main toolbar should not render low-freq button %v", removed)
		}
	}
	for _, want := range []gfx.ID{toolbarCompareID, toolbarPipelineID, toolbarContextModeID} {
		if !snapshotHasHit(snap, want) {
			t.Fatalf("main toolbar missing expected button %v", want)
		}
	}
	// Clicking toolbarContextModeID on .log opens Log Workbench.
	clickID(t, driver, toolbarContextModeID)
	if state.logFilter == nil || !state.logFilter.open {
		t.Fatal("toolbarContextModeID on .log did not open Log Workbench")
	}
	// Open 5 left dock tabs so each tab narrows below 58px -> icon-only degradation without layout errors.
	state.setLeftDockVisible("workspace", true)
	state.setLeftDockVisible("functions", true)
	state.setLeftDockVisible("documents", true)
	state.setLeftDockVisible("outline", true)
	state.setLeftDockVisible("characters", true)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("narrow left dock icon-only layout issues: %+v", problems)
	}
}

func TestP3FolderContextMenuRevealAndCollapse(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	fileA := filepath.Join(sub, "app.go")
	if err := os.WriteFile(fileA, []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := state.addFolderRoot(dir); err != nil {
		t.Fatal(err)
	}
	if !state.openDocumentPaths([]string{fileA}) {
		t.Fatal("failed to open app.go")
	}
	state.folderCollapseAll()
	if len(state.folderExpanded) != 0 {
		t.Fatal("folderCollapseAll did not clear expanded map")
	}
	if !state.folderRevealActiveFile() {
		t.Fatal("folderRevealActiveFile failed for file inside workspace")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Open Folder Context Menu on root row and verify layout + Find in Folder action.
	if len(state.folderRowHits) == 0 {
		t.Fatal("expected folderRowHits to be populated")
	}
	rootHit := state.folderRowHits[0]
	state.openFolderContextMenu(gfx.PointerEvent{X: 80, Y: 140, Target: rootHit.id}, rootHit)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.folderContext.state.IsOpen() {
		t.Fatal("folder context menu did not open")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("folder context menu layout problems: %+v", problems)
	}
	clickID(t, driver, folderContextItems.At(0)) // Find in Folder...
	if !state.filesDialogOpen || state.filesRoot.String() != rootHit.path {
		t.Fatalf("Find in Folder failed: open=%v root=%q want=%q", state.filesDialogOpen, state.filesRoot.String(), rootHit.path)
	}
}

func TestP3PreferencesViewShortcutsAndSessionParity(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.preferencesPath = filepath.Join(t.TempDir(), "prefs.json")
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// View page: curated theme chip + font size stepper + ligatures toggle.
	clickID(t, driver, preferencesViewID)
	beforeSize := state.fontSize
	clickID(t, driver, preferencesFontIncID)
	if state.fontSize != beforeSize+1 {
		t.Fatalf("fontSize after + = %d, want %d", state.fontSize, beforeSize+1)
	}
	clickID(t, driver, preferencesPortableScope.At(0))
	if state.activeCustomTheme == nil {
		t.Fatal("clicking curated theme chip in Preferences View did not apply custom theme")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Preferences View layout issues: %+v", problems)
	}

	// Shortcuts page: Keymap Preset selector.
	clickID(t, driver, preferencesShortcutsID)
	clickID(t, driver, preferencesKeymapPresetScope.At(1)) // VS Code
	if state.activeKeymapPreset != "vscode" {
		t.Fatalf("activeKeymapPreset = %q, want vscode", state.activeKeymapPreset)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Preferences Shortcuts layout issues: %+v", problems)
	}

	// Session page: Auto Save delay preset.
	clickID(t, driver, preferencesSessionID)
	clickID(t, driver, autoSaveDelayScope.At(2)) // 3s
	if state.autoSave.delayMs != 3000 || state.autoSave.mode != "afterDelay" {
		t.Fatalf("Auto Save delay preset failed: mode=%q delay=%d", state.autoSave.mode, state.autoSave.delayMs)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Preferences Session layout issues: %+v", problems)
	}
}

func TestP3SplitTabsStatusIndentZoomAndTabContextColors(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	d1 := state.space.Current()
	d1.Name = "main.go"
	d1.Editor.Insert("package main\n")
	d2 := state.space.NewDocument()
	d2.Name = "util.go"
	d2.Editor.Insert("package main\n")
	state.toggleSplit()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Split pane "+" button creates a new tab in pane 1.
	beforeDocs := len(state.space.Documents)
	clickID(t, driver, rightTabNewID)
	if len(state.space.Documents) != beforeDocs+1 || state.activePane != 1 {
		t.Fatalf("rightTabNewID failed: docs=%d activePane=%d", len(state.space.Documents), state.activePane)
	}

	// Session ViewState Horizontal persistence round-trip.
	state.splitHorizontal = true
	vs := session.ViewState{Split: true, Horizontal: true, ActivePane: 0, Divider: 0.45}
	state.splitHorizontal = false
	state.applySessionView(vs)
	if !state.splitHorizontal {
		t.Fatal("applySessionView did not restore splitHorizontal=true")
	}

	// Tab context menu color swatch sets tab color cleanly.
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 80}, d1, 0)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabContextColorScope.At(2)) // Color 3
	if state.tabColors[d1] != 3 {
		t.Fatalf("tab color swatch did not set color 3: got %d", state.tabColors[d1])
	}

	// Status bar Indentation popup + Zoom % reset pill.
	state.command("Zoom In")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), statusIndentID) || !snapshotHasHit(driver.Snapshot(), statusZoomID) {
		t.Fatal("expected statusIndentID and statusZoomID in status bar")
	}
	clickID(t, driver, statusZoomID)
	if state.paneFontSize(state.activePane) != 13 {
		t.Fatalf("clicking statusZoomID did not reset font size to 13, got %d", state.paneFontSize(state.activePane))
	}
	clickID(t, driver, statusIndentID)
	if state.statusPopup.kind != statusIndentID {
		t.Fatalf("clicking statusIndentID did not open indentation popup: kind=%v", state.statusPopup.kind)
	}
	clickID(t, driver, statusChoiceScope.At(3)) // Tab Width: 2
	if state.tabWidth != 2 {
		t.Fatalf("expected tabWidth=2 from status indent popup, got %d", state.tabWidth)
	}
}

func TestP3LongTailMarkdownOutlineHexAndSnippets(t *testing.T) {
	// 1. Outline parses Markdown headings hierarchically.
	md := "# Intro\n\nText\n\n## Install\n\n### macOS\n\n## Usage\n"
	nodes, err := outline.Parse(".md", md)
	if err != nil || len(nodes) != 1 || len(nodes[0].Children) != 2 || len(nodes[0].Children[0].Children) != 1 {
		t.Fatalf("Markdown outline hierarchy unexpected: err=%v nodes=%+v", err, nodes)
	}

	// 2. Markdown preview external link opens via openURLFn + code block copy.
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	openedURL := ""
	state.openURLFn = func(u string) error {
		openedURL = u
		return nil
	}
	doc := state.space.Current()
	doc.Name = "guide.md"
	doc.Editor.Insert("# Guide\n\nVisit [VivaPad](https://example.com/vivapad)\n\n```go\nfmt.Println(\"hi\")\n```\n")
	state.configureCode(doc)
	state.markdownPreviewOpen = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, markdownLinkScope.At(0))
	if openedURL != "https://example.com/vivapad" {
		t.Fatalf("markdown external link did not call openURLFn: got %q", openedURL)
	}
	clickID(t, driver, markdownCodeCopyScope.At(0))
	if !strings.Contains(driver.Clipboard(), `fmt.Println("hi")`) {
		t.Fatalf("markdown code copy button did not copy block: %q", driver.Clipboard())
	}

	// 3. Hex View Primary+C copies selected bytes.
	binPath := filepath.Join(t.TempDir(), "sample.bin")
	if err := os.WriteFile(binPath, []byte{0xDE, 0xAD, 0xBE, 0xEF}, 0o600); err != nil {
		t.Fatal(err)
	}
	state.openHexViewPath(binPath)
	state.hexView.selAnchor = 0
	state.hexView.cursor = 2
	state.hexView.hasSel = true
	state.hexKey(gfx.KeyEvent{Target: hexGridID, Modifiers: primary(), Text: "c"}, true)
	if driver.Clipboard() != "DE AD BE" {
		t.Fatalf("hex Primary+C copied %q, want %q", driver.Clipboard(), "DE AD BE")
	}
	state.discardHexView()

	// 4. Snippets multiline CodeEditor body + language selector + Up/Down nav.
	state.sessionPath = filepath.Join(t.TempDir(), "session.json")
	state.openSnippetsDialog()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.snippetsUI.filtered) < 2 {
		t.Fatal("expected builtin snippets")
	}
	state.handleSnippetsKey(gfx.KeyEvent{Key: gfx.KeyDown, Target: snippetsFilterID})
	if state.snippetsUI.selected != 1 {
		t.Fatalf("snippets KeyDown expected selected=1, got %d", state.snippetsUI.selected)
	}
	clickID(t, driver, snippetsNewBtnID)
	if !state.snippetsUI.creating {
		t.Fatal("snippetsNewBtnID did not open create form")
	}
	clickID(t, driver, snippetsLangID)
	if state.snippetsUI.newLang == "" {
		t.Fatal("snippetsLangID did not cycle language")
	}
	state.snippetsUI.newName = text.NewEditor("Multi Line")
	state.snippetsUI.newBody = text.NewEditor("line1\nline2\n")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), snippetsBodyID) {
		t.Fatal("expected multiline CodeEditor snippetsBodyID hit")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("snippets multiline form layout issues: %+v", problems)
	}
	state.closeSnippetsDialog()
}
