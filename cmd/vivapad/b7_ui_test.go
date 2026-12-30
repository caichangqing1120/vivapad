package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/extension"
	"vivapad/internal/preferences"
	"vivapad/internal/workbench"
)

func openHeadlessState(t *testing.T, state *model, width, height int) (*headless.Session, *app.Driver) {
	t.Helper()
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if err := session.Resize(width, height); err != nil {
		t.Fatal(err)
	}
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	return session, session.Driver()
}

func hitByID(driver *app.Driver, id gfx.ID) (gfx.Hit, bool) {
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func clickHitLabelInScope(t *testing.T, driver *app.Driver, scope gfx.Scope, label string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID.Scope() == scope && hit.Label == label {
			if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("missing hit label %q in scope %v", label, scope)
}

func TestCSVHalfScreenExportDropdownAndColumnMenu(t *testing.T) {
	for _, theme := range []string{"Theme: Classic Light", "Theme: Modern Dark"} {
		t.Run(theme, func(t *testing.T) {
			state := newModel()
			state.command(theme)
			doc := state.space.Current()
			doc.Name = "scores.csv"
			doc.Editor.Insert("name,score\nBob,80\nAlice,95\nCarol,85\n")
			state.languages[doc] = ".csv"
			state.command(csvTableCommand)
			_, driver := openHeadlessState(t, state, 720, 800)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("CSV 720x800 layout: %+v", problems)
			}
			// Export buttons are collapsed into one dropdown button.
			if _, ok := hitByID(driver, csvExportMenuID); !ok {
				t.Fatal("missing Export dropdown button")
			}
			if _, ok := hitByID(driver, csvExportMDID); ok {
				t.Fatal("export items should be hidden until dropdown opens")
			}
			clickID(t, driver, csvExportMenuID)
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("CSV export menu layout: %+v", problems)
			}
			clickID(t, driver, csvExportMDID)
			if len(state.space.Documents) != 2 || !strings.Contains(state.space.Current().Editor.String(), "| Alice | 95 |") {
				t.Fatalf("CSV export dropdown Markdown failed: docs=%d", len(state.space.Documents))
			}
			state.space.Select(state.documentIndex(doc))
			state.showInActivePane(doc)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}

			// Column header right-click menu: copy column, sort, stats.
			st := state.ensureCSVTable(doc)
			header, ok := hitByID(driver, csvColScope.At(1))
			if !ok {
				t.Fatal("missing score column header hit")
			}
			if err := driver.ClickButton(header.Bounds.X+header.Bounds.Width/2, header.Bounds.Y+header.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if !st.colMenuOpen {
				t.Fatal("secondary click did not open column menu")
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("CSV column menu layout: %+v", problems)
			}
			driver.SetClipboard("")
			clickID(t, driver, csvColMenuCopyID)
			if got := driver.Clipboard(); got != "80\n95\n85" {
				t.Fatalf("copy column clipboard = %q, want 80\\n95\\n85", got)
			}

			header, _ = hitByID(driver, csvColScope.At(1))
			if err := driver.ClickButton(header.Bounds.X+header.Bounds.Width/2, header.Bounds.Y+header.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, csvColMenuSortID)
			if st.sortCol != 1 || !st.sortAsc || st.table.Rows[st.filtered[0]][0] != "Bob" {
				t.Fatalf("column menu sort state = sortCol:%d asc:%v first:%q", st.sortCol, st.sortAsc, st.table.Rows[st.filtered[0]][0])
			}

			header, _ = hitByID(driver, csvColScope.At(1))
			if err := driver.ClickButton(header.Bounds.X+header.Bounds.Width/2, header.Bounds.Y+header.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			docsBefore := len(state.space.Documents)
			clickID(t, driver, csvColMenuStatsID)
			statsDeadline := time.Now().Add(3 * time.Second)
			for len(state.space.Documents) == docsBefore && time.Now().Before(statsDeadline) {
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Millisecond)
			}
			if len(state.space.Documents) != docsBefore+1 || !strings.Contains(strings.ToLower(state.space.Current().Name), "stats") {
				t.Fatalf("column stats menu did not open report tab: docs=%d name=%q", len(state.space.Documents), state.space.Current().Name)
			}
			// Scroll table in compact width and keep layout clean.
			if err := driver.Scroll(gfx.ScrollEvent{X: 200, Y: 400, DeltaY: 60}); err != nil {
				t.Fatal(err)
			}
			if err := driver.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("CSV 1280x800 layout: %+v", problems)
			}
		})
	}
}

func TestCompareHalfScreenOptionsDropdownAndActions(t *testing.T) {
	state := newModel()
	state.command("Theme: Classic Light")
	left := state.space.Current()
	left.Name = "left.txt"
	left.Editor.Insert("alpha\nbeta\n")
	right := state.space.NewDocument()
	right.Name = "right.txt"
	right.Editor.Insert("alpha\ngamma\n")
	third := state.space.NewDocument()
	third.Name = "third.txt"
	third.Editor.Insert("alpha\nbeta\n")
	state.splitEnabled = true
	state.paneDocs = [2]*document.Document{left, right}
	state.paneOwner[left], state.paneOwner[right] = 0, 1
	state.activePane = 1
	state.space.Select(state.documentIndex(right))
	state.command(compareSplitCommand)
	_, driver := openHeadlessState(t, state, 720, 800)
	if state.comparison == nil {
		t.Fatalf("compare did not start: %q", state.notice)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compare 720x800 layout: %+v", problems)
	}
	if _, ok := hitByID(driver, compareSpaceID); ok {
		t.Fatal("rule toggles should be collapsed behind Options until opened")
	}
	clickID(t, driver, compareOptionsID)
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compare options menu layout: %+v", problems)
	}
	for _, id := range []gfx.ID{compareSpaceID, compareCaseID, compareEOLID, compareSemanticID, compareFoldUnchangedID, compareSwapID, compareCopyUnifiedID, compareTargetID} {
		if _, ok := hitByID(driver, id); !ok {
			t.Fatalf("compare options menu missing %v", id)
		}
	}
	clickID(t, driver, compareSpaceID)
	if !state.comparison.options.IgnoreWhitespace {
		t.Fatal("compare options Space toggle failed")
	}
	clickID(t, driver, compareCaseID)
	if !state.comparison.options.IgnoreCase {
		t.Fatal("compare options Case toggle failed")
	}
	// Copy Unified Diff action.
	driver.SetClipboard("")
	clickID(t, driver, compareCopyUnifiedID)
	clip := driver.Clipboard()
	if !strings.Contains(clip, "--- left.txt") || !strings.Contains(clip, "+++ right.txt") || !strings.Contains(clip, "@@") {
		t.Fatalf("unified diff clipboard = %q", clip)
	}
	if state.comparison.optionsOpen {
		t.Fatal("action item should close options menu")
	}
	// Swap sides.
	clickID(t, driver, compareOptionsID)
	clickID(t, driver, compareSwapID)
	if state.comparison.docs[0] != right || state.comparison.docs[1] != left || state.paneDocs[0] != right || state.paneDocs[1] != left {
		t.Fatalf("swap sides failed: docs=%v/%v panes=%v/%v", state.comparison.docs[0].Name, state.comparison.docs[1].Name, state.paneDocs[0].Name, state.paneDocs[1].Name)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compare after swap layout: %+v", problems)
	}
	// Choose compare target from open documents.
	clickID(t, driver, compareOptionsID)
	clickID(t, driver, compareTargetID)
	if !state.comparison.targetPickerOpen {
		t.Fatal("choose target did not open target picker")
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compare target picker layout: %+v", problems)
	}
	clickHitLabelInScope(t, driver, compareTargetScope, "third.txt")
	if state.comparison.docs[1] != third {
		t.Fatalf("compare target not updated: %q", state.comparison.docs[1].Name)
	}
	// Dark theme and desktop width stay clean.
	state.command("Theme: Modern Dark")
	state.invalidator.Invalidate()
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("compare dark 1280x800 layout: %+v", problems)
	}
}

func TestMarkdownPreviewRelativeLinksAndAnchors(t *testing.T) {
	dir := t.TempDir()
	linked := filepath.Join(dir, "linked.md")
	if err := os.WriteFile(linked, []byte("# Linked\n\nLinked body\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var md strings.Builder
	md.WriteString("# Top\n\n[Jump](#later-heading)\n\n[Open linked](./linked.md)\n\n")
	for i := 0; i < 40; i++ {
		md.WriteString("Paragraph line with enough text to wrap and create vertical scroll distance in the preview pane.\n\n")
	}
	md.WriteString("## Later Heading\n\nTail content.\n")
	main := filepath.Join(dir, "main.md")
	if err := os.WriteFile(main, []byte(md.String()), 0600); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"Theme: Classic Light", "Theme: Modern Dark"} {
		t.Run(theme, func(t *testing.T) {
			state := newStartupModel([]string{main}, filepath.Join(t.TempDir(), "session.json"))
			state.command(theme)
			doc := state.space.Current()
			state.command(markdownPreviewCommand)
			_, driver := openHeadlessState(t, state, 720, 800)
			if !state.shouldShowMarkdownPreview(doc) {
				t.Fatal("markdown preview did not open")
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("markdown 720x800 layout: %+v", problems)
			}
			// Click forward in-page anchor link.
			clickHitLabelInScope(t, driver, markdownLinkScope, "Jump")
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.markdownScrollY <= 0 || !strings.Contains(state.notice, "Jumped to heading") {
				t.Fatalf("anchor jump failed: scrollY=%v notice=%q", state.markdownScrollY, state.notice)
			}
			// Scroll back to top and click the relative file link.
			state.markdownScrollY = 0
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			clickHitLabelInScope(t, driver, markdownLinkScope, "Open linked")
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if len(state.space.Documents) != 2 || state.space.Current().Name != "linked.md" || !strings.Contains(state.space.Current().Editor.String(), "Linked body") {
				t.Fatalf("relative markdown link did not open file: docs=%d current=%q", len(state.space.Documents), state.space.Current().Name)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("markdown linked file layout: %+v", problems)
			}
		})
	}
}

func TestFindBarCompactHalfScreenControlsAndLayout(t *testing.T) {
	state := newModel()
	state.space.Current().Editor.Insert("alpha beta alpha\n")
	state.command("Replace...")
	_, driver := openHeadlessState(t, state, 720, 800)
	for _, theme := range []string{"Theme: Classic Light", "Theme: Modern Dark"} {
		state.command(theme)
		for _, size := range [][2]int{{720, 800}, {860, 600}, {1280, 800}} {
			if err := driver.Resize(size[0], size[1]); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("find bar %s %dx%d layout: %+v", theme, size[0], size[1], problems)
			}
			for _, id := range []gfx.ID{findNextID, findPreviousID, findAllCurrentID, findAllOpenID, replaceID, replaceAllID, replaceOpenID} {
				hit, ok := hitByID(driver, id)
				if !ok {
					t.Fatalf("find bar missing %v at %dx%d", id, size[0], size[1])
				}
				if size[0] <= 860 && id != findAllCurrentID && id != findAllOpenID && hit.Bounds.Width > 32 {
					t.Fatalf("compact find action %v width = %v at %d, want icon-sized <= 32", id, hit.Bounds.Width, size[0])
				}
			}
		}
	}
	if err := driver.Resize(720, 800); err != nil {
		t.Fatal(err)
	}
	state.query = text.NewEditor("alpha")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, findNextID)
	if state.space.Current().Editor.Selection().Start == state.space.Current().Editor.Selection().End {
		t.Fatal("compact Next button did not select a match")
	}
}

func TestMenuAndSharePackP3InformationArchitecture(t *testing.T) {
	state, _ := startDriver(t)
	viewCmds := state.menuCommandsFor(menuIndexView)
	if !slices.Contains(viewCmds, structureOutlineCommand) {
		t.Fatal("View menu missing unified Structure Outline entry")
	}
	if slices.Contains(viewCmds, "Function List") || slices.Contains(viewCmds, outlinePanelCommand) {
		t.Fatal("View menu still contains duplicate Function List / Outline Panel entries")
	}
	if slices.Contains(viewCmds, compareMenu) {
		t.Fatal("View menu still duplicates Compare submenu")
	}
	if !slices.Contains(state.menuCommandsFor(menuIndexTools), compareMenu) {
		t.Fatal("Tools menu lost Compare submenu")
	}
	if slices.Contains(state.menuCommandsFor(menuIndexTools), extractRegexMatchesCommand) {
		t.Fatal("Tools menu still contains orphan Extract Regex Matches")
	}
	if slices.Contains(state.menuCommandsFor(menuIndexSettings), styleConfiguratorCommand) {
		t.Fatal("Settings menu still contains Style Configurator entry")
	}
	specCommands, _ := collectMenuSpecCommands(state.buildUnifiedMenuSpec(menuTargetInWindow))
	if !specCommands[structureOutlineCommand] || specCommands["Function List"] || specCommands[outlinePanelCommand] || specCommands[extractRegexMatchesCommand] || specCommands[styleConfiguratorCommand] {
		t.Fatalf("unified menu spec mismatch: %+v", specCommands)
	}
	// Legacy command IDs remain compatible.
	state.command("Function List")
	if !state.functionListVisible {
		t.Fatal("legacy Function List command stopped working")
	}
	state.command("Function List")
	state.command(outlinePanelCommand)
	if !state.outlineVisible {
		t.Fatal("legacy Outline Panel command stopped working")
	}
	state.command(outlinePanelCommand)
	// Unified entry routes by language.
	goDoc := state.space.Current()
	goDoc.Name = "main.go"
	goDoc.Editor.Insert("package main\nfunc main() {}\n")
	state.languages[goDoc] = ".go"
	state.command(structureOutlineCommand)
	if !state.functionListVisible {
		t.Fatal("unified Structure Outline did not open code symbols for Go")
	}
	state.command(structureOutlineCommand)
	jsonDoc := state.space.NewDocument()
	jsonDoc.Name = "data.json"
	jsonDoc.Editor.Insert(`{"a":{"b":1}}`)
	state.showInActivePane(jsonDoc)
	state.languages[jsonDoc] = ".json"
	state.command(structureOutlineCommand)
	if !state.outlineVisible {
		t.Fatal("unified Structure Outline did not open tree outline for JSON")
	}
	// Legacy orphan commands still dispatch internally.
	state.query = text.NewEditor("user=(\\w+)")
	jsonDoc.Editor.Insert("\nuser=alice\n")
	docsBefore := len(state.space.Documents)
	state.command(extractRegexMatchesCommand)
	if len(state.space.Documents) != docsBefore+1 {
		t.Fatal("legacy Extract Regex Matches dispatch broke")
	}
	state.command(styleConfiguratorCommand)
	if state.m5 == nil || state.m5.kind != styleConfiguratorCommand {
		t.Fatal("legacy Style Configurator command broke")
	}
	state.closeM5Dialog()

	// Command palette has a single unified outline entry and no removed entries.
	state.openCommandPalette("", editorID)
	var paletteCmds []string
	for _, entry := range state.commandPalette.commandEntries {
		paletteCmds = append(paletteCmds, entry.command)
	}
	state.closeCommandPalette()
	for _, removed := range []string{"Function List", outlinePanelCommand, extractRegexMatchesCommand, styleConfiguratorCommand} {
		if slices.Contains(paletteCmds, removed) {
			t.Fatalf("command palette still contains removed entry %q", removed)
		}
	}
	if !slices.Contains(paletteCmds, structureOutlineCommand) {
		t.Fatal("command palette missing unified Structure Outline entry")
	}

	// Share Pack dialog is pure import/export; sync controls live in Preferences.
	state2 := newModel()
	state2.openSharePackDialog()
	_, driver := openHeadlessState(t, state2, 720, 800)
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("share pack 720x800 layout: %+v", problems)
	}
	if _, ok := hitByID(driver, shareSyncChooseID); ok {
		t.Fatal("Share Pack dialog still paints sync folder controls")
	}
	if _, ok := hitByID(driver, shareInstallLangID); ok {
		t.Fatal("Share Pack dialog still paints language pack controls")
	}
	for _, id := range []gfx.ID{shareToggleThemesID, shareToggleRulesID, shareToggleSnipID, shareExportFileID, shareCopyJSONID, shareImportFileID, shareDoneID} {
		if _, ok := hitByID(driver, id); !ok {
			t.Fatalf("Share Pack dialog missing pure pack control %v", id)
		}
	}
	clickID(t, driver, shareToggleSnipID)
	if state2.sharePackUI.includeSnips {
		t.Fatal("Share Pack snippet toggle stopped working")
	}
	clickID(t, driver, shareDoneID)
	if state2.sharePackUI.open {
		t.Fatal("Share Pack dialog did not close")
	}
}

func TestExtensionDecorationCleanupOnCloseAndDocSessionWorkbenchCoverage(t *testing.T) {
	// docSession helpers cover nil / ensure / delete branches.
	state := newModel()
	if state.docSession(nil) != nil || state.ensureDocSession(nil) != nil {
		t.Fatal("nil document docSession helpers should return nil")
	}
	state.sessions = nil
	if state.docSession(state.space.Current()) != nil {
		t.Fatal("nil sessions map should return nil session")
	}
	doc := state.space.Current()
	sess := state.ensureDocSession(doc)
	if sess == nil || state.docSession(doc) != sess {
		t.Fatal("ensureDocSession did not register session")
	}
	state.deleteDocSession(doc)
	if state.docSession(doc) != nil {
		t.Fatal("deleteDocSession did not remove session")
	}

	// documentDecorationKey stable identifiers.
	if documentDecorationKey(nil) != "" {
		t.Fatal("nil document decoration key should be empty")
	}
	if got := documentDecorationKey(doc); !strings.HasPrefix(got, "doc:") {
		t.Fatalf("untitled decoration key = %q, want doc: prefix", got)
	}
	pathDoc := &document.Document{Path: filepath.Join(t.TempDir(), "a.go")}
	if got := documentDecorationKey(pathDoc); got != documentDecorationKey(pathDoc) || got == "" {
		t.Fatalf("path decoration key = %q", got)
	}
	keyBefore := documentDecorationKey(pathDoc)
	pathDoc.Path = filepath.Join(t.TempDir(), "renamed.go")
	if got := documentDecorationKey(pathDoc); got != keyBefore {
		t.Fatalf("decoration key changed after path rename: %q -> %q", keyBefore, got)
	}

	// Extension decorations are cleared when the target tab closes, for both
	// untitled and saved documents.
	state = newModel()
	untitled := state.space.Current()
	untitled.Name = "dup.txt"
	state.ensureWorkbench().SetDecorations(documentDecorationKey(untitled), "ext:demo", []workbench.LineDecoration{{Line: 1, Badge: "X", Color: "#ef4444"}})
	if len(state.ensureWorkbench().Decorations(documentDecorationKey(untitled))) != 1 {
		t.Fatal("decoration not registered")
	}
	state.releaseDocument(untitled)
	if got := state.ensureWorkbench().Decorations(documentDecorationKey(untitled)); len(got) != 0 {
		t.Fatalf("untitled document decorations leaked after release: %+v", got)
	}

	saved := state.space.NewDocument()
	saved.Name = "saved.go"
	saved.Path = filepath.Join(t.TempDir(), "saved.go")
	state.ensureWorkbench().SetDecorations(documentDecorationKey(saved), "ext:demo", []workbench.LineDecoration{{Line: 2, Badge: "Y", Color: "#22c55e"}})
	state.releaseDocument(saved)
	if got := state.ensureWorkbench().Decorations(documentDecorationKey(saved)); len(got) != 0 {
		t.Fatalf("saved document decorations leaked after release: %+v", got)
	}

	// Simulate an extension result that emits decorations, then close the tab.
	state = newModel()
	extDoc := state.space.Current()
	extDoc.Editor.Insert("hello")
	es := state.ensureExtensions()
	replyCh := make(chan extRunReply, 1)
	replyCh <- extRunReply{result: extension.InvokeResult{
		V: 1, Type: "result", ID: "x", Status: "ok",
		Decorations: []extension.Decoration{{Line: 1, Badge: "HOT", Color: "#ef4444"}},
	}}
	es.job = &extRunJob{
		doc: extDoc, snapshotDoc: "hello", docEOL: "\n", cancel: func() {}, reply: replyCh,
		ext: extension.LoadedExtension{Manifest: extension.Manifest{ID: "com.demo"}},
		cmd: extension.CommandSpec{ID: "decorate", Permissions: []string{"read_document"}},
	}
	state.consumeExtensionResult()
	if got := state.ensureWorkbench().Decorations(documentDecorationKey(extDoc)); len(got) != 1 {
		t.Fatalf("extension decorations = %+v, want 1", got)
	}
	state.releaseDocument(extDoc)
	if got := state.ensureWorkbench().Decorations(documentDecorationKey(extDoc)); len(got) != 0 {
		t.Fatalf("extension decorations leaked after close: %+v", got)
	}

	// Workbench host coverage: context error paths and executeWorkbenchCommand gates.
	state = newModel()
	ctx := state.newCommandContext()
	empty := new(model)
	emptyCtx := empty.newCommandContext()
	if emptyCtx.ActiveDocument().HasDocument || emptyCtx.ActiveText() != "" || emptyCtx.ActiveSelection() != "" || emptyCtx.ActiveLanguage() != "" || emptyCtx.ActiveFilePath() != "" {
		t.Fatal("empty model command context should return zero values")
	}
	if err := emptyCtx.ReplaceActiveText("x"); err == nil {
		t.Fatal("ReplaceActiveText without document should error")
	}
	// Large file context paths.
	threshold := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = threshold })
	largePath := filepath.Join(t.TempDir(), "large.log")
	if err := os.WriteFile(largePath, []byte(strings.Repeat("line\n", 200)), 0600); err != nil {
		t.Fatal(err)
	}
	large, err := document.OpenLarge(largePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = large.LargeFile().Close() })
	state.space.Documents = append(state.space.Documents, large)
	state.space.Select(len(state.space.Documents) - 1)
	ctx = state.newCommandContext()
	if !ctx.IsLargeFile() || ctx.ActiveText() != "" || ctx.ActiveSelection() != "" {
		t.Fatalf("large file context should hide text/selection: large=%v text=%q sel=%q", ctx.IsLargeFile(), ctx.ActiveText(), ctx.ActiveSelection())
	}
	if err := ctx.ReplaceActiveText("x"); err == nil {
		t.Fatal("ReplaceActiveText on large file should error")
	}
	state.space.Select(0)
	state.readOnly[state.space.Current()] = true
	if !ctx.IsReadOnly() {
		t.Fatal("IsReadOnly did not reflect read-only map")
	}
	if err := ctx.ReplaceActiveText("x"); err == nil {
		t.Fatal("ReplaceActiveText on read-only should error")
	}
	// executeWorkbenchCommand records dispatch telemetry and gate notices.
	status := state.executeWorkbenchCommand(cmdIDCSVStats)
	if status != workbench.GateAllowed || state.workbenchHost.dispatchCount == 0 || state.workbenchHost.lastDispatchedID != cmdIDCSVStats {
		t.Fatalf("executeWorkbenchCommand telemetry = status:%v host:%+v", status, state.workbenchHost)
	}
	// ensureWorkbench is idempotent.
	if state.ensureWorkbench() != state.ensureWorkbench() {
		t.Fatal("ensureWorkbench created a second registry")
	}
	_ = preferences.DefaultRedaction()
}

func TestHalfScreenVisualShotsWhenRequested(t *testing.T) {
	output := os.Getenv("VIVAPAD_B7_SHOTS")
	if output == "" {
		t.Skip("set VIVAPAD_B7_SHOTS to capture half-screen visual shots")
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	shot := func(session *headless.Session, name string) {
		t.Helper()
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout: %+v", name, problems)
		}
		if err := session.Screenshot(filepath.Join(output, name)); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}
	open := func(state *model, w, h int) *headless.Session {
		t.Helper()
		session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { session.Close() })
		if err := session.Resize(w, h); err != nil {
			t.Fatal(err)
		}
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		return session
	}

	for _, theme := range []string{"Theme: Classic Light", "Theme: Modern Dark"} {
		tag := "light"
		if strings.Contains(theme, "Dark") {
			tag = "dark"
		}
		// CSV export dropdown + column menu at half-screen and desktop.
		state := newModel()
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.command(theme)
		doc := state.space.Current()
		doc.Name = "scores.csv"
		doc.Editor.Insert("name,score\nBob,80\nAlice,95\nCarol,85\n")
		state.languages[doc] = ".csv"
		state.command(csvTableCommand)
		session := open(state, 800, 600)
		drv := session.Driver()
		clickID(t, drv, csvExportMenuID)
		shot(session, "csv-export-"+tag+"-800x600.png")
		clickID(t, drv, csvExportMenuID)
		header, _ := hitByID(drv, csvColScope.At(1))
		if err := drv.ClickButton(header.Bounds.X+header.Bounds.Width/2, header.Bounds.Y+header.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		shot(session, "csv-column-menu-"+tag+"-800x600.png")
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		shot(session, "csv-column-menu-"+tag+"-1280x800.png")

		// Compare options menu.
		state = newModel()
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.command(theme)
		left := state.space.Current()
		left.Name = "left.txt"
		left.Editor.Insert("alpha\nbeta\n")
		right := state.space.NewDocument()
		right.Name = "right.txt"
		right.Editor.Insert("alpha\ngamma\n")
		state.splitEnabled = true
		state.paneDocs = [2]*document.Document{left, right}
		state.paneOwner[left], state.paneOwner[right] = 0, 1
		state.activePane = 1
		state.space.Select(state.documentIndex(right))
		state.command(compareSplitCommand)
		session = open(state, 800, 600)
		drv = session.Driver()
		clickID(t, drv, compareOptionsID)
		shot(session, "compare-options-"+tag+"-800x600.png")
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		shot(session, "compare-options-"+tag+"-1280x800.png")

		// Compact find bar.
		state = newModel()
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.command(theme)
		state.space.Current().Editor.Insert("alpha beta alpha\n")
		state.command("Replace...")
		session = open(state, 800, 600)
		shot(session, "find-compact-"+tag+"-800x600.png")
		if err := session.Resize(720, 600); err != nil {
			t.Fatal(err)
		}
		shot(session, "find-compact-"+tag+"-720x600.png")
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		shot(session, "find-compact-"+tag+"-1280x800.png")

		// Markdown preview links/anchors.
		dirMD := t.TempDir()
		mdPath := filepath.Join(dirMD, "guide.md")
		var md strings.Builder
		md.WriteString("# Guide\n\n[Jump](#later-heading)\n\n")
		for i := 0; i < 24; i++ {
			md.WriteString("Paragraph text for markdown preview scroll review.\n\n")
		}
		md.WriteString("## Later Heading\n\nTail.\n")
		_ = os.WriteFile(mdPath, []byte(md.String()), 0600)
		state = newStartupModel([]string{mdPath}, filepath.Join(dirMD, "session.json"))
		state.command(theme)
		state.command(markdownPreviewCommand)
		session = open(state, 800, 600)
		shot(session, "markdown-preview-"+tag+"-800x600.png")

		// Preferences Privacy / Styles / Sync pages.
		dir := t.TempDir()
		state = newStartupModel(nil, filepath.Join(dir, "session.json"))
		state.preferencesPath = filepath.Join(dir, "settings.json")
		state.command(theme)
		state.command("Preferences...")
		session = open(state, 800, 600)
		drv = session.Driver()
		for _, page := range []struct {
			id   gfx.ID
			name string
		}{{preferencesRedactionID, "privacy"}, {preferencesStylesID, "styles"}, {preferencesSyncID, "sync"}, {preferencesSessionID, "session"}} {
			clickID(t, drv, page.id)
			shot(session, "preferences-"+page.name+"-"+tag+"-800x600.png")
		}
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		for _, page := range []struct {
			id   gfx.ID
			name string
		}{{preferencesRedactionID, "privacy"}, {preferencesStylesID, "styles"}, {preferencesSyncID, "sync"}, {preferencesSessionID, "session"}} {
			clickID(t, drv, page.id)
			shot(session, "preferences-"+page.name+"-"+tag+"-1280x800.png")
		}

		// Share Pack pure import/export dialog.
		state = newModel()
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.command(theme)
		state.openSharePackDialog()
		session = open(state, 800, 600)
		shot(session, "share-pack-"+tag+"-800x600.png")

		// Standalone log timeline panel.
		state = newModel()
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.command(theme)
		logDoc := state.space.Current()
		logDoc.Name = "service.log"
		logDoc.Editor.Insert("2026-12-05T07:10:00Z INFO start\n2026-12-05T07:10:05Z WARN slow request\n2026-12-05T07:10:09Z ERROR timeout\n2026-12-05T07:10:12Z INFO done\n")
		logDoc.Editor.ClearHistory()
		state.command(logTimelineCommand)
		session = open(state, 800, 600)
		shot(session, "log-timeline-"+tag+"-800x600.png")
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		shot(session, "log-timeline-"+tag+"-1280x800.png")

		// JSON inspector diff with the previous line.
		state = newModel()
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.command(theme)
		jsonDoc := state.space.Current()
		jsonDoc.Name = "events.log"
		jsonDoc.Editor.Insert(
			"2026-12-05T07:10:00Z ERROR {\"service\":\"auth\",\"traceId\":\"tr-1\",\"status\":\"ok\"}\n" +
				"2026-12-05T07:10:01Z ERROR {\"service\":\"billing\",\"traceId\":\"tr-2\",\"code\":502,\"status\":\"error\"}\n")
		jsonDoc.Editor.ClearHistory()
		session = open(state, 800, 600)
		drv = session.Driver()
		state.openLogFilter()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		if err := drv.Type("ERROR"); err != nil {
			t.Fatal(err)
		}
		if err := drv.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		waitLogFilterDone(t, state, drv.Pump)
		state.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, logFilterRowScope.At(1))
		state.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, drv, logJSONDiffID)
		state.invalidator.Invalidate()
		if err := drv.Pump(); err != nil {
			t.Fatal(err)
		}
		if !state.logFilter.jsonDiffOpen {
			t.Fatal("JSON diff panel did not open")
		}
		shot(session, "json-diff-"+tag+"-800x600.png")
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		shot(session, "json-diff-"+tag+"-1280x800.png")
	}
}

func TestWorkbenchHostCoverageBranches(t *testing.T) {
	// Empty model context covers nil-state guards.
	var nilCtx modelCommandContext
	if nilCtx.ActiveDocument().HasDocument || nilCtx.ActiveText() != "" || nilCtx.ActiveSelection() != "" ||
		nilCtx.ActiveLanguage() != "" || nilCtx.ActiveFilePath() != "" || nilCtx.IsReadOnly() || nilCtx.IsLargeFile() {
		t.Fatal("nil context should return zero values")
	}
	if err := nilCtx.ReplaceActiveText("x"); err == nil {
		t.Fatal("nil context ReplaceActiveText should error")
	}
	if nilCtx.ExecuteCommand("New") {
		t.Fatal("nil context ExecuteCommand should return false")
	}

	state := newModel()
	doc := state.space.Current()
	doc.Name = "sample.go"
	doc.Path = "/tmp/sample.go"
	state.languages[doc] = ".go"
	doc.Editor.Insert("hello world")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 5})
	ctx := state.newCommandContext()
	if ctx.ActiveLanguage() != ".go" || ctx.ActiveFilePath() != "/tmp/sample.go" {
		t.Fatalf("ActiveLanguage/ActiveFilePath = %q/%q", ctx.ActiveLanguage(), ctx.ActiveFilePath())
	}
	if got := ctx.ActiveSelection(); got != "hello" {
		t.Fatalf("ActiveSelection = %q", got)
	}
	if key := documentDecorationKey(doc); key == "" || !strings.HasPrefix(key, "doc:") {
		t.Fatalf("documentDecorationKey = %q", key)
	}
	// Gate notice paths via executeWorkbenchCommand.
	reg := state.ensureWorkbench()
	if err := reg.RegisterCommand(workbench.Command{
		ID: "test.workbench.mutate", Label: "Test Workbench Mutate", Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.SupportsLargeFile,
		Run: func(ctx workbench.CommandContext) { ctx.Invalidate() },
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterCommand(workbench.Command{
		ID: "test.workbench.nolarge", Label: "Test Workbench NoLarge", Flags: workbench.CancelsIME,
		Run: func(ctx workbench.CommandContext) { ctx.Invalidate() },
	}); err != nil {
		t.Fatal(err)
	}
	state.readOnly[doc] = true
	state.notice = ""
	status := state.executeWorkbenchCommand("test.workbench.mutate")
	if status != workbench.GateReadOnly || state.notice != "Read-only document" {
		t.Fatalf("read-only executeWorkbenchCommand = status:%v notice:%q", status, state.notice)
	}
	delete(state.readOnly, doc)
	threshold := document.LargeFileThreshold
	document.LargeFileThreshold = 128
	t.Cleanup(func() { document.LargeFileThreshold = threshold })
	largePath := filepath.Join(t.TempDir(), "large.log")
	if err := os.WriteFile(largePath, []byte(strings.Repeat("line\n", 200)), 0600); err != nil {
		t.Fatal(err)
	}
	large, err := document.OpenLarge(largePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = large.LargeFile().Close() })
	state.space.Documents = append(state.space.Documents, large)
	state.space.Select(len(state.space.Documents) - 1)
	state.notice = ""
	status = state.executeWorkbenchCommand("test.workbench.nolarge")
	if status != workbench.GateLargeFileUnsupported || state.notice != document.ErrLargeFileReadOnly.Error() {
		t.Fatalf("large executeWorkbenchCommand = status:%v notice:%q", status, state.notice)
	}
	state.space.Select(0)
	// activateScratchpadFromHotkey selects an existing empty scratch tab.
	scratch := state.space.NewDocument()
	state.showInActivePane(scratch)
	before := len(state.space.Documents)
	state.activateScratchpadFromHotkey()
	if len(state.space.Documents) != before || state.space.Current() != scratch {
		t.Fatalf("scratchpad hotkey did not select empty scratch tab: docs=%d current=%q", len(state.space.Documents), state.space.Current().Name)
	}
	// activateScratchpadFromHotkey opens a fresh scratch tab when none is empty.
	scratch.Editor.Insert("non-empty")
	state.activateScratchpadFromHotkey()
	if len(state.space.Documents) != before+1 {
		t.Fatalf("scratchpad hotkey did not open a fresh tab: %d -> %d", before, len(state.space.Documents))
	}
}
