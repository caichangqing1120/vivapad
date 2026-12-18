package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/macro"
	"vivapad/internal/runcommand"
	"vivapad/internal/shortcuts"
)

func collectMenuSpecCommands(spec menuBarSpec) (commands map[string]bool, labels []string) {
	commands = make(map[string]bool)
	var walk func(items []menuSpecItem)
	walk = func(items []menuSpecItem) {
		for _, item := range items {
			if item.Kind == menuItemSeparator {
				continue
			}
			if item.Command != "" {
				commands[item.Command] = true
			}
			if item.Label != "" {
				labels = append(labels, item.Label)
			}
			if len(item.Children) > 0 {
				walk(item.Children)
			}
		}
	}
	walk(spec.AppMenu)
	for _, section := range spec.Menus {
		labels = append(labels, section.Title)
		walk(section.Items)
	}
	return commands, labels
}

func collectInWindowMenuCommands(table [16][]string) map[string]bool {
	commands := make(map[string]bool)
	for _, list := range table {
		for _, cmd := range list {
			if cmd != "" {
				commands[cmd] = true
			}
		}
	}
	return commands
}

func TestUnifiedMenuSpecSyncAcrossPlatforms(t *testing.T) {
	state := newModel()
	state.chineseUI = false

	darwinSpec := state.buildUnifiedMenuSpec(menuTargetDarwin)
	inWindowSpec := state.buildUnifiedMenuSpec(menuTargetInWindow)
	inWindowTable := defaultMenuCommands(runtime.GOOS)
	inWindowLabels := defaultMenuLabels()

	// 1. Top-level menu titles must be identical and never use "?".
	wantTitles := []string{"File", "Edit", "Selection", "Search", "View", "Tools", "Help"}
	for name, spec := range map[string]menuBarSpec{"darwin": darwinSpec, "inWindow": inWindowSpec} {
		var got []string
		for _, sec := range spec.Menus {
			got = append(got, sec.Title)
		}
		if !slices.Equal(got, wantTitles) {
			t.Fatalf("%s top-level titles = %v, want %v", name, got, wantTitles)
		}
	}
	var barTitles []string
	for _, idx := range topMenuBarOrder {
		barTitles = append(barTitles, inWindowLabels[idx])
	}
	if !slices.Equal(barTitles, wantTitles) {
		t.Fatalf("in-window menu bar titles = %v, want %v", barTitles, wantTitles)
	}

	// 2. macOS Application menu must host Preferences...; in-window hosts it under Settings.
	darwinAppHasPrefs := slices.ContainsFunc(darwinSpec.AppMenu, func(it menuSpecItem) bool {
		return it.Command == "Preferences..."
	})
	if !darwinAppHasPrefs {
		t.Fatal("macOS AppMenu must contain Preferences...")
	}

	darwinCmds, darwinLabels := collectMenuSpecCommands(darwinSpec)
	inWindowSpecCmds, inWindowSpecLabels := collectMenuSpecCommands(inWindowSpec)
	inWindowTableCmds := collectInWindowMenuCommands(inWindowTable)

	// 3. Core flagship commands must be 100% synced between macOS native and in-window menus.
	flagship := []string{
		mergeLogsCommand,
		sharePackCommand,
		"Monitoring (tail -f)",
		"Multi-select All",
		"Multi-select Next",
		"Undo Latest Multi-Select",
		"Skip Current Multi-Select",
		"Preferences...",
		readOnlyCurrentCommand,
		hashToolsMenu,
		ecosystemSubmenuCommand,
		formatDocumentCommand,
		textPipelineCommand,
		csvTableCommand,
		filterLinesCommand,
		timeSliceCommand,
		extractRegexMatchesCommand,
		snippetsCommand,
		clipboardRingCommand,
		closedDraftsCommand,
		extensionsCommand,
		localHistoryCommand,
		outlinePanelCommand,
		archiveExplorerCommand,
		markdownPreviewCommand,
		markdownPreviewOnlyCommand,
		"Column Editor...",
		"Begin/End Select",
		"Begin/End Select in Column Mode",
	}
	for _, cmd := range flagship {
		if !darwinCmds[cmd] {
			t.Errorf("macOS unified menu spec missing flagship command %q", cmd)
		}
		if !inWindowSpecCmds[cmd] {
			t.Errorf("in-window unified menu spec missing flagship command %q", cmd)
		}
		if !inWindowTableCmds[cmd] {
			t.Errorf("in-window menuCommands table missing flagship command %q", cmd)
		}
	}

	// 4. Forbidden legacy strings must never appear in menu labels or commands.
	for _, forbidden := range []string{"Read-Only in Notepad++", "?"} {
		if darwinCmds[forbidden] || inWindowSpecCmds[forbidden] || inWindowTableCmds[forbidden] {
			t.Errorf("forbidden command %q still present in menus", forbidden)
		}
		if slices.Contains(darwinLabels, forbidden) || slices.Contains(inWindowSpecLabels, forbidden) || slices.Contains(inWindowLabels[:], forbidden) {
			t.Errorf("forbidden label %q still present in menus", forbidden)
		}
	}
}

func TestMenuTrimmingEliminatesDuplicates(t *testing.T) {
	state := newModel()
	darwinSpec := state.buildUnifiedMenuSpec(menuTargetDarwin)
	table := defaultMenuCommands(runtime.GOOS)

	// Edit must not duplicate Selection/Multi-select/Column items.
	selectionOwned := []string{
		"Multi-select All",
		"Multi-select Next",
		"Undo Latest Multi-Select",
		"Skip Current Multi-Select",
		"Column Editor...",
		"Begin/End Select",
		"Begin/End Select in Column Mode",
		columnModeHelpCommand,
	}
	for _, cmd := range selectionOwned {
		if slices.Contains(table[menuIndexEdit], cmd) {
			t.Errorf("in-window Edit menu still duplicates Selection item %q", cmd)
		}
		if !slices.Contains(table[menuIndexSelection], cmd) {
			t.Errorf("in-window Selection menu missing %q", cmd)
		}
	}
	var darwinEdit, darwinSelection, darwinTools menuSpecSection
	for _, sec := range darwinSpec.Menus {
		switch sec.MenuIndex {
		case menuIndexEdit:
			darwinEdit = sec
		case menuIndexSelection:
			darwinSelection = sec
		case menuIndexTools:
			darwinTools = sec
		}
	}
	editCmds, _ := collectMenuSpecCommands(menuBarSpec{Menus: []menuSpecSection{darwinEdit}})
	selCmds, _ := collectMenuSpecCommands(menuBarSpec{Menus: []menuSpecSection{darwinSelection}})
	for _, cmd := range selectionOwned {
		if editCmds[cmd] {
			t.Errorf("macOS Edit menu still duplicates Selection item %q", cmd)
		}
		if !selCmds[cmd] {
			t.Errorf("macOS Selection menu missing %q", cmd)
		}
	}

	// Tools top-level must not expose 4 bare hashes or duplicate Preferences beside Settings.
	forbiddenToolsTop := []string{"MD5", "SHA-1", "SHA-256", "SHA-512", "Preferences...", extensionsCommand, sharePackCommand}
	for _, cmd := range forbiddenToolsTop {
		if slices.Contains(table[menuIndexTools], cmd) {
			t.Errorf("in-window Tools top-level still contains ungrouped/duplicate %q", cmd)
		}
		for _, item := range darwinTools.Items {
			if item.Command == cmd {
				t.Errorf("macOS Tools top-level still contains ungrouped/duplicate %q", cmd)
			}
		}
	}
}

func TestInWindowSubmenuBackNavigationClickAndKeyboard(t *testing.T) {
	submenus := []struct {
		name         string
		parentMenu   int
		bridgeCmd    string
		submenuIndex int
	}{
		{"Encoding", menuIndexFile, encodingSubmenuCommand, menuIndexEncoding},
		{"Language", menuIndexView, languageSubmenuCommand, menuIndexLanguage},
		{"Window & Tabs", menuIndexView, windowSubmenuCommand, menuIndexWindow},
		{"Settings", menuIndexTools, settingsSubmenuCommand, menuIndexSettings},
		{"Macro", menuIndexTools, macroSubmenuCommand, menuIndexMacro},
		{"Run", menuIndexTools, runSubmenuCommand, menuIndexRun},
	}

	for _, langCase := range []struct {
		name      string
		chinese   bool
		wantLabel string
	}{
		{"English", false, "← Back"},
		{"Chinese", true, "← 返回"},
	} {
		t.Run(langCase.name, func(t *testing.T) {
			state := newModel()
			state.chineseUI = langCase.chinese
			session, err := headless.Open(newConfig(state), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if err := session.Resize(1280, 800); err != nil {
				t.Fatal(err)
			}
			driver := session.Driver()

			openSubmenu := func(t *testing.T, parent int, bridge string, wantSub int) {
				t.Helper()
				if state.menuOpen != parent {
					if state.menuOpen >= 0 {
						if err := driver.Key(gfx.KeyEscape, 0); err != nil {
							t.Fatal(err)
						}
					}
					clickID(t, driver, menuScope.At(parent))
				}
				if state.menuOpen != parent {
					t.Fatalf("expected parent menu %d open, got %d", parent, state.menuOpen)
				}
				idx := slices.Index(menuCommands[parent], bridge)
				if idx < 0 {
					t.Fatalf("parent menu %d missing bridge command %q", parent, bridge)
				}
				clickID(t, driver, menuItemScope.At(idx))
				if state.menuOpen != wantSub {
					t.Fatalf("clicking %q opened menu %d, want %d", bridge, state.menuOpen, wantSub)
				}
			}

			for _, sub := range submenus {
				t.Run(sub.name, func(t *testing.T) {
					// 1. Clickable top Back item renders with localized label and clean layout.
					openSubmenu(t, sub.parentMenu, sub.bridgeCmd, sub.submenuIndex)
					snap := session.Snapshot()
					var backHit *gfx.Hit
					for i := range snap.Hits {
						if snap.Hits[i].ID == menuBackID {
							backHit = &snap.Hits[i]
							break
						}
					}
					if backHit == nil {
						t.Fatalf("submenu %s missing top back hit %v", sub.name, menuBackID)
					}
					if backHit.Label != langCase.wantLabel {
						t.Fatalf("submenu %s back label = %q, want %q", sub.name, backHit.Label, langCase.wantLabel)
					}
					if problems := headless.CheckLayout(snap); len(problems) != 0 {
						t.Fatalf("submenu %s layout problems: %+v", sub.name, problems)
					}
					clickID(t, driver, menuBackID)
					if state.menuOpen != sub.parentMenu {
						t.Fatalf("clicking Back in %s led to menu %d, want parent %d", sub.name, state.menuOpen, sub.parentMenu)
					}

					// 2. Keyboard Left returns to parent menu.
					openSubmenu(t, sub.parentMenu, sub.bridgeCmd, sub.submenuIndex)
					if err := driver.Key(gfx.KeyLeft, 0); err != nil {
						t.Fatal(err)
					}
					if state.menuOpen != sub.parentMenu {
						t.Fatalf("KeyLeft in %s led to menu %d, want parent %d", sub.name, state.menuOpen, sub.parentMenu)
					}

					// 3. Keyboard Backspace returns to parent menu.
					openSubmenu(t, sub.parentMenu, sub.bridgeCmd, sub.submenuIndex)
					if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
						t.Fatal(err)
					}
					if state.menuOpen != sub.parentMenu {
						t.Fatalf("KeyBackspace in %s led to menu %d, want parent %d", sub.name, state.menuOpen, sub.parentMenu)
					}

					// Dismiss menu before next subcase.
					if err := driver.Key(gfx.KeyEscape, 0); err != nil {
						t.Fatal(err)
					}
				})
			}

			// Language filter input must keep Backspace for editing filter text instead of jumping back.
			openSubmenu(t, menuIndexView, languageSubmenuCommand, menuIndexLanguage)
			clickID(t, driver, languageFilterID)
			if err := driver.Type("go"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if state.menuOpen != menuIndexLanguage {
				t.Fatalf("KeyBackspace in language filter unexpectedly left Language submenu: menuOpen=%d", state.menuOpen)
			}
			if err := driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}

			// Hash and Extensions & Ecosystem open as side flyout submenus beside Tools
			// while retaining direct menuIndexHash / menuIndexEcosystem Back fallback.
			for _, flyoutCmd := range []string{hashToolsMenu, ecosystemSubmenuCommand} {
				clickID(t, driver, menuScope.At(menuIndexTools))
				clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], flyoutCmd)))
				if state.menuOpen != menuIndexTools || state.productivityMenu != flyoutCmd {
					t.Fatalf("clicking %q got menuOpen=%d productivityMenu=%q, want Tools flyout", flyoutCmd, state.menuOpen, state.productivityMenu)
				}
				if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
					t.Fatalf("Tools flyout %s layout problems: %+v", flyoutCmd, problems)
				}
				if err := driver.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
				if err := driver.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
			}
			for _, legacyIdx := range []int{menuIndexHash, menuIndexEcosystem} {
				state.selectTopMenu(legacyIdx)
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
					t.Fatalf("legacy fallback menu %d layout problems: %+v", legacyIdx, problems)
				}
				clickID(t, driver, menuBackID)
				if state.menuOpen != menuIndexTools {
					t.Fatalf("legacy fallback Back from %d led to %d, want %d", legacyIdx, state.menuOpen, menuIndexTools)
				}
				if err := driver.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestCaptureUnifiedMenuScreenshotsWhenRequested(t *testing.T) {
	dir := os.Getenv("VIVAPAD_MENU_SHOTS")
	if dir == "" {
		t.Skip("set VIVAPAD_MENU_SHOTS to capture menu visual audit screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	capture := func(name string, chinese bool, open func(*model, *headless.Session)) {
		state := newModel()
		state.chineseUI = chinese
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		open(state, session)
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s layout problems: %+v", name, problems)
		}
		if err := session.Screenshot(filepath.Join(dir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}
	capture("01-tools-zh", true, func(_ *model, s *headless.Session) {
		clickID(t, s.Driver(), menuScope.At(menuIndexTools))
	})
	capture("02-selection-en", false, func(_ *model, s *headless.Session) {
		clickID(t, s.Driver(), menuScope.At(menuIndexSelection))
	})
	capture("03-encoding-back-zh", true, func(_ *model, s *headless.Session) {
		clickID(t, s.Driver(), menuScope.At(menuIndexFile))
		clickID(t, s.Driver(), menuItemScope.At(slices.Index(menuCommands[menuIndexFile], encodingSubmenuCommand)))
	})
	capture("04-language-back-en", false, func(_ *model, s *headless.Session) {
		clickID(t, s.Driver(), menuScope.At(menuIndexView))
		clickID(t, s.Driver(), menuItemScope.At(slices.Index(menuCommands[menuIndexView], languageSubmenuCommand)))
	})
}

func TestUnifiedMenuSpecRestoresGlobalReadOnlyAndFullSettingsParity(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}

	darwinCmds, _ := collectMenuSpecCommands(state.buildUnifiedMenuSpec(menuTargetDarwin))
	inWindowCmds, _ := collectMenuSpecCommands(state.buildUnifiedMenuSpec(menuTargetInWindow))
	tableCmds := collectInWindowMenuCommands(defaultMenuCommands(runtime.GOOS))

	required := []string{
		"Read-Only on Current Document",
		"Read-Only for All Documents",
		"Clear Read-Only for All Documents",
		"Date Time Format...",
		"Change History: Margin",
		"Change History: Indicator",
		"Change History: Both",
		"Change History: Off",
	}
	for _, cmd := range required {
		if !darwinCmds[cmd] {
			t.Errorf("macOS unified menu spec missing %q", cmd)
		}
		if !inWindowCmds[cmd] {
			t.Errorf("in-window unified menu spec missing %q", cmd)
		}
		if !tableCmds[cmd] {
			t.Errorf("in-window menuCommands table missing %q", cmd)
		}
	}

	// Verify Command Palette reaches both global read-only commands and executes them end-to-end.
	docA := state.space.Current()
	docB := state.space.NewDocument()
	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	state.commandPalette.input = text.NewEditor("Read-Only for All Documents")
	state.commandPalette.needsRefresh = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.commandPalette.matches) == 0 || state.commandPalette.matches[0].command != "Read-Only for All Documents" {
		t.Fatalf("Command Palette missing Read-Only for All Documents: %+v", state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.isReadOnly(docA) || !state.isReadOnly(docB) {
		t.Fatal("Command Palette Read-Only for All Documents did not mark open docs read-only")
	}

	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	state.commandPalette.input = text.NewEditor("取消所有文档只读")
	state.commandPalette.needsRefresh = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.commandPalette.matches) == 0 || state.commandPalette.matches[0].command != "Clear Read-Only for All Documents" {
		t.Fatalf("Command Palette missing Clear Read-Only for All Documents: %+v", state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.isReadOnly(docA) || state.isReadOnly(docB) {
		t.Fatal("Command Palette Clear Read-Only for All Documents did not clear read-only state")
	}
}

func TestMenuSubmenuOffsetsWheelTargetsLanguageFilterResetAndLayering(t *testing.T) {
	state := newModel()
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	shotDir := os.Getenv("VIVAPAD_REDTEAM_SHOT_DIR")
	maybeShot := func(name string) {
		t.Helper()
		if shotDir == "" {
			return
		}
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, name)); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
			t.Fatalf("screenshot %s: %v", name, err)
		}
	}
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.space.Current().Editor.Insert("package main\n\nfunc main() {\n\tprintln(\"VivaPad RedTeam Audit\")\n}\n")
	state.namedMacros = []macro.Named{{Name: "DemoMacro", Steps: []macro.Step{{Kind: macro.TextStep, Text: "x"}}}}
	for i := range 24 {
		state.namedRuns = append(state.namedRuns, runcommand.Named{Name: "RunItem", Template: "echo"})
		_ = i
	}

	findHit := func(id gfx.ID) (gfx.Hit, bool) {
		for _, h := range driver.Snapshot().Hits {
			if h.ID == id {
				return h, true
			}
		}
		return gfx.Hit{}, false
	}

	// 1. Selection -> Multi-select All aligns with parent row at 1280x800 instead of dropping to bottom.
	clickID(t, driver, menuScope.At(menuIndexSelection))
	multiAllIdx := slices.Index(menuCommands[menuIndexSelection], "Multi-select All")
	parentHit, ok := findHit(menuItemScope.At(multiAllIdx))
	if !ok {
		t.Fatal("missing Multi-select All parent row")
	}
	clickID(t, driver, menuItemScope.At(multiAllIdx))
	childPanel, ok := findHit(multiSelectAllScope.At(len(multiSelectModes)))
	if !ok {
		t.Fatal("missing Multi-select All submenu panel")
	}
	if childPanel.Bounds.Y != parentHit.Bounds.Y {
		t.Fatalf("Multi-select All submenu Y = %v, want aligned with parent row Y = %v", childPanel.Bounds.Y, parentHit.Bounds.Y)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Multi-select All layout problems: %+v", problems)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// 2. Tools -> Macro -> Saved Macros includes 26px Back-row offset and aligns with parent row.
	clickID(t, driver, menuScope.At(menuIndexTools))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], macroSubmenuCommand)))
	savedIdx := slices.Index(menuCommands[menuIndexMacro], "Saved Macros")
	savedParentHit, ok := findHit(menuItemScope.At(savedIdx))
	if !ok {
		t.Fatal("missing Saved Macros parent row")
	}
	clickID(t, driver, menuItemScope.At(savedIdx))
	savedPanelHit, ok := findHit(savedMacroPanelID)
	if !ok {
		t.Fatal("missing Saved Macros submenu panel")
	}
	if savedPanelHit.Bounds.Y != savedParentHit.Bounds.Y {
		t.Fatalf("Saved Macros submenu Y = %v, want aligned with parent row Y = %v", savedPanelHit.Bounds.Y, savedParentHit.Bounds.Y)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Saved Macros submenu layout problems: %+v", problems)
	}
	maybeShot("03a-submenu-saved-macros-aligned.png")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// 3. View -> Window & Tabs -> Sort By includes 26px Back-row offset and aligns with Sort By row.
	clickID(t, driver, menuScope.At(menuIndexView))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexView], windowSubmenuCommand)))
	sortParentHit, ok := findHit(menuItemScope.At(0))
	if !ok {
		t.Fatal("missing Sort By parent row")
	}
	clickID(t, driver, menuItemScope.At(0))
	sortPanelHit, ok := findHit(windowSortPanelID)
	if !ok {
		t.Fatal("missing Sort By submenu panel")
	}
	if sortPanelHit.Bounds.Y != sortParentHit.Bounds.Y {
		t.Fatalf("Window Sort By submenu Y = %v, want aligned with parent row Y = %v", sortPanelHit.Bounds.Y, sortParentHit.Bounds.Y)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("Window Sort By submenu layout problems: %+v", problems)
	}
	maybeShot("03b-submenu-window-sort-by-aligned.png")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// 4. View -> Language wheel over menuBackID / languageFilterID / udlManagerID + filter reset on Back & Escape.
	if err := driver.Resize(1280, 420); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(menuIndexView))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexView], languageSubmenuCommand)))
	for _, hoverTarget := range []gfx.ID{menuBackID, languageFilterID, udlManagerID} {
		state.languageOffset = 0
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h, ok := findHit(hoverTarget)
		if !ok {
			t.Fatalf("Language submenu missing target %v", hoverTarget)
		}
		if err := driver.Scroll(gfx.ScrollEvent{X: h.Bounds.X + 10, Y: h.Bounds.Y + 6, DeltaY: 120}); err != nil {
			t.Fatal(err)
		}
		if state.languageOffset == 0 {
			t.Fatalf("wheel over %v in Language submenu did not scroll languageOffset", hoverTarget)
		}
	}
	// Filter to 1 item ("rust"), wheel must clamp to filtered count (0 max offset), and Back clears filter & offset.
	clickID(t, driver, languageFilterID)
	if err := driver.Type("rust"); err != nil {
		t.Fatal(err)
	}
	hFilter, _ := findHit(languageFilterID)
	if err := driver.Scroll(gfx.ScrollEvent{X: hFilter.Bounds.X + 10, Y: hFilter.Bounds.Y + 6, DeltaY: 240}); err != nil {
		t.Fatal(err)
	}
	maxWant := max(0, state.languageSubmenuItemCount()-state.languageVisible)
	if state.languageOffset > maxWant {
		t.Fatalf("filtered Language wheel offset = %d, exceeded filtered max %d", state.languageOffset, maxWant)
	}
	clickID(t, driver, menuBackID)
	if state.menuOpen != menuIndexView || state.ensureLanguageFilter().String() != "" || state.languageOffset != 0 {
		t.Fatalf("Back from Language did not clear filter/offset: filter=%q offset=%d", state.ensureLanguageFilter().String(), state.languageOffset)
	}
	// Re-enter Language, type filter, press Escape -> clears filter and offset.
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexView], languageSubmenuCommand)))
	clickID(t, driver, languageFilterID)
	if err := driver.Type("python"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.menuOpen != -1 || state.ensureLanguageFilter().String() != "" || state.languageOffset != 0 {
		t.Fatalf("Escape from Language did not clear filter/offset: menu=%d filter=%q offset=%d", state.menuOpen, state.ensureLanguageFilter().String(), state.languageOffset)
	}

	// 5. Tools -> Run wheel over menuBackID and runOpenID scrolls runMenuOffset.
	clickID(t, driver, menuScope.At(menuIndexTools))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], runSubmenuCommand)))
	for _, hoverTarget := range []gfx.ID{menuBackID, runOpenID} {
		state.runMenuOffset = 0
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h, ok := findHit(hoverTarget)
		if !ok {
			t.Fatalf("Run submenu missing target %v", hoverTarget)
		}
		if err := driver.Scroll(gfx.ScrollEvent{X: h.Bounds.X + 10, Y: h.Bounds.Y + 6, DeltaY: 120}); err != nil {
			t.Fatal(err)
		}
		if state.runMenuOffset == 0 {
			t.Fatalf("wheel over %v in Run submenu did not scroll runMenuOffset", hoverTarget)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// 6. All top-level dropdown menus (including View and Tools + nested submenus) render on Layer >= 8/9
	// strictly above modeless floating panels (Find in Files on Layer 2, Byte Range on Layer 3).
	if err := driver.Resize(960, 760); err != nil {
		t.Fatal(err)
	}
	state.command("Find in Files...")
	state.filesRoot = text.NewEditor(".")
	state.query = text.NewEditor("VivaPad")
	clickID(t, driver, menuScope.At(menuIndexView))
	hViewPanel, ok := findHit(viewMenuPanelID)
	if !ok || hViewPanel.Layer < 8 {
		t.Fatalf("View menu panel layer = %d (found=%t), want >= 8 above Find in Files", hViewPanel.Layer, ok)
	}
	maybeShot("01a-find-in-files-under-view-menu.png")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(menuIndexTools))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[menuIndexTools], structuredToolsMenu)))
	hItem, ok := findHit(menuItemScope.At(0))
	if !ok || hItem.Layer < 8 {
		t.Fatalf("dropdown menu hit layer = %d (found=%t), want >= 8 above floating windows", hItem.Layer, ok)
	}
	hProd, ok := findHit(productivityScope.At(0))
	if !ok || hProd.Layer < 9 {
		t.Fatalf("productivity child submenu hit layer = %d (found=%t), want >= 9 above floating windows", hProd.Layer, ok)
	}
	maybeShot("01b-find-in-files-under-tools-json-menu.png")
}
