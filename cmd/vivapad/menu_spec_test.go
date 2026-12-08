package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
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
		{"Hash", menuIndexTools, hashToolsMenu, menuIndexHash},
		{"Extensions & Ecosystem", menuIndexTools, ecosystemSubmenuCommand, menuIndexEcosystem},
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
