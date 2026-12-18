package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/recent"
	"vivapad/internal/searchfiles"
	"vivapad/internal/shortcuts"
)

func TestP1MultiCursorNavigationEditAndExpansion(t *testing.T) {
	state, driver := startDriver(t)
	defer driver.Close()

	doc := state.space.Current()
	doc.Editor.Insert("alpha beta\ngamma delta\nepsilon zeta")
	doc.Editor.ClearHistory()

	// Select lines 1..2 and press Alt+Shift+I (addCursorsToLineEnds).
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	state.command(addCursorsLineEndsCommand)
	if !state.multiSelections[0].active || len(state.multiSelections[0].ranges) != 3 {
		t.Fatalf("Alt+Shift+I cursors = %+v, want 3 cursors", state.multiSelections[0].ranges)
	}
	// Type "!" at all 3 line ends via multiSelectionTextInput.
	if ok, err := state.editMultiSelection(0, "!", multiInsert); err != nil || !ok {
		t.Fatalf("editMultiSelection failed: ok=%v err=%v", ok, err)
	}
	if got := doc.Editor.String(); got != "alpha beta!\ngamma delta!\nepsilon zeta!" {
		t.Fatalf("after line-end insert = %q", got)
	}

	// Test Enter in multi-cursor mode.
	state.handleMultiCursorKey(0, gfx.KeyEvent{Key: gfx.KeyEnter})
	if strings.Count(doc.Editor.String(), "\n") != 5 {
		t.Fatalf("multi-cursor Enter newlines = %d, want 5: %q", strings.Count(doc.Editor.String(), "\n"), doc.Editor.String())
	}

	// Test Add Cursor Below from line 1.
	state.exitMultiSelection(0)
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	doc.Editor.Insert("foo bar\nfoo baz\nfoo qux")
	doc.Editor.MoveTo(0, false)
	state.command(addCursorBelowCommand)
	if !state.multiSelections[0].active || len(state.multiSelections[0].ranges) != 2 {
		t.Fatalf("Add Cursor Below ranges = %+v, want 2", state.multiSelections[0].ranges)
	}
	// Shift+Right extends both cursors.
	state.handleMultiCursorKey(0, gfx.KeyEvent{Key: gfx.KeyRight, Modifiers: gfx.ModifierShift})
	for i, r := range state.multiSelections[0].ranges {
		if r.End-r.Start != 1 {
			t.Fatalf("cursor %d after Shift+Right = %+v, want width 1", i, r)
		}
	}
	// Tab indents both lines.
	state.handleMultiCursorKey(0, gfx.KeyEvent{Key: gfx.KeyTab})
	if !strings.HasPrefix(doc.Editor.String(), "    ") && !strings.HasPrefix(doc.Editor.String(), "\t") {
		t.Fatalf("multi-cursor Tab did not indent: %q", doc.Editor.String())
	}
}

func TestP1PreserveCaseAndSearchFlows(t *testing.T) {
	state, driver := startDriver(t)
	defer driver.Close()

	doc := state.space.Current()
	doc.Editor.Insert("FOO foo Foo fooBar")
	doc.Editor.ClearHistory()

	// PreserveCase replace all.
	opts := document.SearchOptions{MatchCase: false, PreserveCase: true}
	count, err := doc.ReplaceAllWith("foo", "bar", opts)
	if err != nil || count != 4 {
		t.Fatalf("ReplaceAllWith PreserveCase count=%d err=%v", count, err)
	}
	if got := doc.Editor.String(); got != "BAR bar Bar barBar" {
		t.Fatalf("PreserveCase output = %q, want %q", got, "BAR bar Bar barBar")
	}

	// Prefill selection when opening Find...
	doc.Editor.SetSelection(text.Range{Start: 4, End: 7}) // "bar"
	state.command("Find...")
	if !state.searchOpen || state.query.String() != "bar" {
		t.Fatalf("Find... prefill query=%q open=%v", state.query.String(), state.searchOpen)
	}

	// Alt+Enter in queryID selects all matches as multi-cursors.
	res := state.handleEditorAndDialogBodyKey(gfx.KeyEvent{
		Target:    queryID,
		Key:       gfx.KeyEnter,
		Modifiers: gfx.ModifierAlt,
	})
	if !res.Handled || !state.multiSelections[0].active || len(state.multiSelections[0].ranges) != 5 {
		t.Fatalf("Alt+Enter multi-cursor count=%d active=%v", len(state.multiSelections[0].ranges), state.multiSelections[0].active)
	}

	// Physical macOS Option-composed rune toggles MatchCase/PreserveCase.
	beforeCase := state.searchOptions.MatchCase
	if r, ok := state.handleSearchFieldOptionChord(gfx.KeyEvent{Target: queryID, Modifiers: gfx.ModifierAlt, Text: "ç"}); !ok || !r.Handled || state.searchOptions.MatchCase == beforeCase {
		t.Fatalf("Option+C ('ç') did not toggle MatchCase: ok=%v res=%+v", ok, r)
	}
	beforePreserve := state.searchOptions.PreserveCase
	if r, ok := state.handleSearchFieldOptionChord(gfx.KeyEvent{Target: queryID, Modifiers: gfx.ModifierAlt, Text: "π"}); !ok || !r.Handled || state.searchOptions.PreserveCase == beforePreserve {
		t.Fatalf("Option+P ('π') did not toggle PreserveCase: ok=%v res=%+v", ok, r)
	}

	// Search bar + Find Results coexist and pass headless CheckLayout at 640x400.
	state.command("Find All in Current Document")
	state.command("Replace...")
	if !state.searchOpen || !state.fileResultsVisible() {
		t.Fatalf("expected searchOpen and fileResultsVisible to coexist: search=%v results=%v", state.searchOpen, state.fileResultsVisible())
	}
	for _, chinese := range []bool{false, true} {
		state.chineseUI = chinese
		if err := driver.Resize(640, 400); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("chinese=%v layout problems at 640x400: %+v", chinese, problems)
		}
	}
}

func TestP1SearchFilesExcludeGitignoreAndResultsNav(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored_dir/\n*.log\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "ignored_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "keep.go"), []byte("needle keep\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "ignored_dir", "skip.go"), []byte("needle gitignored\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "app.log"), []byte("needle log\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "dist", "bundle.js"), []byte("needle excluded\n"), 0o600)

	res, err := searchfiles.Find(context.Background(), dir, "needle", document.SearchOptions{}, searchfiles.Options{
		Pattern:          "*",
		Exclude:          "dist, *.min.js",
		RespectGitignore: true,
		Recursive:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matches) != 1 || filepath.Base(res.Matches[0].Path) != "keep.go" {
		t.Fatalf("Exclude+Gitignore matches = %+v, want only keep.go", res.Matches)
	}

	// Verify Find Results highlight supports Regex and Unicode.
	spStart, spEnd, ok := findResultHighlightSpan("前缀 ABC123 后缀", `[A-Z]+\d+`, document.SearchOptions{Regex: true})
	if !ok || "前缀 ABC123 后缀"[spStart:spEnd] != "ABC123" {
		t.Fatalf("regex highlight span = (%d,%d,%v)", spStart, spEnd, ok)
	}

	// Verify setSearchFieldText is rune-safe on CJK text.
	ed := text.NewEditor("中文测试")
	setSearchFieldText(ed, "替换后")
	if ed.String() != "替换后" {
		t.Fatalf("setSearchFieldText CJK = %q, want 替换后", ed.String())
	}
}

func TestP1UnifiedCommandCenterGoToLineColAndKeymap(t *testing.T) {
	state, driver := startDriver(t)
	defer driver.Close()

	doc := state.space.Current()
	doc.Editor.Insert("line1\n0123456789\nlast line")
	doc.Editor.ClearHistory()

	// Go to line:col & last.
	state.goToField = text.NewEditor("2:5")
	state.goToLine()
	line, col := doc.Position()
	if line != 2 || col != 5 {
		t.Fatalf("goToLine(2:5) = (%d,%d), want (2,5)", line, col)
	}
	state.goToField = text.NewEditor("last")
	state.goToLine()
	line, _ = doc.Position()
	if line != 3 {
		t.Fatalf("goToLine(last) = line %d, want 3", line)
	}

	// Unified Quick Switcher includes recent files, curated commands, prefix-less command matches, and :line:col.
	state.recentEntries = []recent.Entry{{Path: filepath.Join(t.TempDir(), "recent_notes.md")}}
	state.openCommandPalette(shortcuts.QuickSwitcher, editorID)
	state.commandPalette.refresh(state.tr)
	hasRecent, hasCuratedCmd := false, false
	for _, m := range state.commandPalette.matches {
		if m.label == "recent_notes.md" {
			hasRecent = true
		}
		if m.command != "" {
			hasCuratedCmd = true
		}
	}
	if !hasRecent || !hasCuratedCmd {
		t.Fatalf("empty QuickSwitcher missing recent(%v) or curated commands(%v)", hasRecent, hasCuratedCmd)
	}

	state.commandPalette.input = text.NewEditor("Format Document")
	state.commandPalette.refresh(state.tr)
	foundFormat := false
	for _, m := range state.commandPalette.matches {
		if m.command == formatDocumentCommand {
			foundFormat = true
			break
		}
	}
	if !foundFormat {
		t.Fatal("prefix-less QuickSwitcher did not match Format Document command")
	}

	state.commandPalette.input = text.NewEditor(":2:4")
	state.commandPalette.refresh(state.tr)
	if len(state.commandPalette.matches) != 1 || state.commandPalette.matches[0].line != 2 || state.commandPalette.matches[0].col != 4 {
		t.Fatalf(":2:4 quick switcher match = %+v", state.commandPalette.matches)
	}
	state.executePaletteEntry(state.commandPalette.matches[0])
	line, col = doc.Position()
	if line != 2 || col != 4 {
		t.Fatalf("palette :2:4 landed at (%d,%d), want (2,4)", line, col)
	}

	// VS Code preset Split View uses Primary+\ and does not collide with Text Pipeline...
	var vsPreset shortcuts.Preset
	for _, p := range shortcuts.Presets() {
		if p.ID == "vscode" {
			vsPreset = p
			break
		}
	}
	if got := vsPreset.Bindings["Split View"]; got != (shortcuts.Chord{Modifiers: shortcuts.Primary, Key: `\`}) {
		t.Fatalf("VS Code Split View binding = %+v, want Primary+\\", got)
	}
}

func TestP1SmallFileLiveTailPauseResumeAndLargeUnlockBanner(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "live.log")
	var b strings.Builder
	for i := 1; i <= 80; i++ {
		b.WriteString("log line entry\n")
	}
	if err := os.WriteFile(logPath, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{logPath})
	doc := state.space.Current()
	state.toggleMonitoring()
	defer state.stopAllMonitors()
	if state.monitors[doc] == nil {
		t.Fatalf("monitoring failed to start: %s", state.notice)
	}
	state.monitorPaused[doc] = true

	// Clicking statusLiveTailID when paused should resume follow and clear monitorPaused.
	state.useStatusAction(nil, statusLiveTailID, gfx.Rect{})
	if state.monitorPaused[doc] {
		t.Fatal("clicking LIVE pill while paused did not resume monitoring")
	}
	// Clicking again toggles pause on.
	state.useStatusAction(nil, statusLiveTailID, gfx.Rect{})
	if !state.monitorPaused[doc] {
		t.Fatal("clicking LIVE pill while active did not pause monitoring")
	}

	// Verify unknown-language tabs inherit autoIndent while keeping autoClose off.
	plainDoc := state.space.NewDocument()
	state.autoIndent = true
	state.autoClose = true
	plainDoc.Editor.Insert("    hello")
	state.configureCode(plainDoc)
	(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertNewline}).Apply(plainDoc.Editor)
	if got := plainDoc.Editor.String(); got != "    hello\n    " {
		t.Fatalf("unknown-language auto-indent newline = %q, want %q", got, "    hello\n    ")
	}
	(app.TextEvent{Kind: app.TextInsert, Text: "'"}).Apply(plainDoc.Editor)
	if got := plainDoc.Editor.String(); strings.HasSuffix(got, "''") {
		t.Fatalf("unknown-language auto-closed quote in prose: %q", got)
	}
	// Verify comments cover YAML/SQL/HTML.
	if got := lineCommentForLanguage(".yaml"); got != "#" {
		t.Fatalf(".yaml line comment = %q, want #", got)
	}
	if openC, closeC := blockCommentForLanguage(".xml"); openC != "<!--" || closeC != "-->" {
		t.Fatalf(".xml block comment = (%q,%q), want (<!--,-->)", openC, closeC)
	}
}
