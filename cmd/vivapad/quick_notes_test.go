package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/singleinstance"
)

func TestQuickNotesHeadless(t *testing.T) {
	for _, tc := range []struct {
		theme         string
		zh            bool
		width, height int
	}{{"Classic Light", false, 1280, 800}, {"Modern Dark", true, 820, 560}} {
		t.Run(tc.theme, func(t *testing.T) {
			state := newModel()
			state.storage.StateDir = t.TempDir()
			state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
			state.command("Theme: " + tc.theme)
			state.chineseUI = tc.zh
			session, err := headless.Open(newConfig(state), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			driver := session.Driver()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(session.Resize(tc.width, tc.height))
			capture := func(name string) {
				t.Helper()
				if issues := headless.CheckLayout(session.Snapshot()); len(issues) != 0 {
					t.Fatalf("%s: %+v", name, issues)
				}
				if dir := os.Getenv("VIVAPAD_NOTE_SHOTS"); dir != "" {
					must(session.Screenshot(filepath.Join(dir, tc.theme+"-"+name+".png")))
				}
			}
			clickID(t, driver, menuScope.At(menuIndexFile))
			capture("menu")
			idx := slices.Index(menuCommands[menuIndexFile], "Quick Notes...")
			if idx < 0 {
				t.Fatal("missing File > Quick Notes")
			}
			clickID(t, driver, menuItemScope.At(idx))
			capture("empty")
			must(driver.Type("计算"))
			must(driver.Key(gfx.KeyEnter, 0))
			must(driver.Type("15+455 = 470"))
			note := state.space.Current()
			if note.Name != "计算.txt" || note.Editor.String() != "15+455 = 470" {
				t.Fatalf("note=%q content=%q notice=%s", note.Name, note.Editor.String(), state.notice)
			}
			timeout := time.After(4 * time.Second)
			for note.Dirty() {
				select {
				case <-driver.Wakes():
					must(driver.Pump())
				case <-timeout:
					t.Fatal("idle note never saved")
				}
			}
			if data, err := os.ReadFile(note.Path); err != nil || string(data) != "15+455 = 470" {
				t.Fatalf("idle save: %q %v", data, err)
			}
			for _, name := range []string{"Books", "Coffee", "Garden", "Ideas", "Inbox", "Meeting", "Packing", "Recipes", "Travel", "Work"} {
				must(os.WriteFile(filepath.Join(filepath.Dir(note.Path), name+".txt"), nil, 0600))
			}
			state.command("Quick Notes...")
			must(driver.Pump())
			capture("list")
			hit, ok := hitByID(driver, paletteRowScope.At(state.commandPalette.matches[2].position))
			if !ok {
				t.Fatal("missing note row")
			}
			must(driver.Scroll(gfx.ScrollEvent{X: hit.Bounds.X + 30, Y: hit.Bounds.Y + 10, DeltaY: 120}))
			if state.commandPalette.offset == 0 {
				t.Fatal("notes did not scroll")
			}
			must(driver.Type("Travel"))
			clickID(t, driver, paletteRowScope.At(state.commandPalette.matches[0].position))
			must(driver.Type("Train at 9"))
			if state.space.Current().Name != "Travel.txt" || len(state.space.Documents) != 2 {
				t.Fatalf("expected two note tabs: %v", state.notice)
			}
			capture("tabs")
			state.command("Close")
			if state.pendingClose >= 0 || state.space.Current() != note {
				t.Fatal("immediate close prompted or lost other tab")
			}
			if data, err := os.ReadFile(filepath.Join(filepath.Dir(note.Path), "Travel.txt")); err != nil || string(data) != "Train at 9" {
				t.Fatalf("close: %q %v", data, err)
			}
		})
	}
}

func chooseQuickNote(t *testing.T, state *model, name string) {
	t.Helper()
	state.command(quickNotesCommand)
	p := state.commandPalette
	if p == nil {
		t.Fatal(state.notice)
	}
	p.input.Insert(name)
	p.refresh(state.tr)
	if len(p.matches) == 0 {
		t.Fatal("no quick note choices")
	}
	state.executePaletteEntry(p.matches[0])
	if !state.isQuickNote(state.space.Current()) {
		t.Fatalf("not a note: %s", state.notice)
	}
}

func TestQuickNotePersistenceAndIsolation(t *testing.T) {
	root := t.TempDir()
	sessionPath := filepath.Join(root, "session.json")
	state := newStartupModel(nil, sessionPath)
	state.restorePreviousSession = false
	ordinary := filepath.Join(root, "ordinary.txt")
	if err := os.WriteFile(ordinary, []byte("disk"), 0600); err != nil {
		t.Fatal(err)
	}
	state.openDocumentPaths([]string{ordinary})
	regular := state.space.Current()
	regular.Editor.Insert("local")
	chooseQuickNote(t, state, "Ideas")
	note := state.space.Current()
	note.Editor.Insert("first")
	state.activateScratchpadFromHotkey()
	if state.space.Current() != note {
		t.Fatal("hotkey replaced the active note")
	}
	state.autoSaveOnDeactivate()
	if note.Dirty() || !regular.Dirty() {
		t.Fatal("blur save leaked into ordinary files or missed a note")
	}
	if data, err := os.ReadFile(ordinary); err != nil || string(data) != "disk" {
		t.Fatalf("unexpected save: %q %v", data, err)
	}
	chooseQuickNote(t, state, "Ideas")
	if state.space.Current() != note || len(state.space.Documents) != 2 {
		t.Fatal("duplicate note tab")
	}
	note.Editor.Insert(" second")
	state.command("Close Other Tabs")
	if state.pendingClose < 0 {
		t.Fatal("ordinary file should still prompt")
	}
	state.finishClose(true)
	allowed := false
	state.handleCloseRequest(func() { allowed = true })
	if !allowed || note.Dirty() {
		t.Fatalf("close failed: %s", state.notice)
	}
	state.handleClosed()
	reopened := newStartupModel(nil, sessionPath)
	defer reopened.handleClosed()
	chooseQuickNote(t, reopened, "Ideas")
	if got := reopened.space.Current().Editor.String(); got != "first second" {
		t.Fatalf("restart restored %q", got)
	}
	chooseQuickNote(t, reopened, "")
	a := reopened.space.Current()
	a.Editor.Insert("A")
	chooseQuickNote(t, reopened, "")
	b := reopened.space.Current()
	b.Editor.Insert("B")
	reopened.command("Close All")
	if reopened.pendingClose >= 0 || a == b {
		t.Fatal("batch close failed or reused a name")
	}
	for path, want := range map[string]string{a.Path: "A", b.Path: "B"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("batch save: %q %v", data, err)
		}
	}
}

func TestQuickNoteConflictsAndUnsafeNames(t *testing.T) {
	state := newModel()
	defer state.handleClosed()
	state.storage.StateDir = t.TempDir()
	chooseQuickNote(t, state, "Keep")
	note := state.space.Current()
	for _, name := range []string{"", "../escape", "a/b", "a\\b", "C:drive", "a\nb", ".", ".."} {
		if validNoteName(name) {
			t.Fatalf("accepted %q", name)
		}
	}
	note.Editor.Insert("mine")
	if err := os.WriteFile(note.Path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	state.createQuickNote("Keep")
	state.autoSaveOnDeactivate()
	state.hideNotesToTray()
	if !note.Dirty() || state.noteTray != nil {
		t.Fatal("conflict must leave edits visible")
	}
	state.restorePreviousSession = true
	state.restoreUnsavedChanges = true
	state.sessionPath = filepath.Join(state.storage.StateDir, "session.json")
	state.handleCloseRequest(func() { t.Fatal("unsaved note was silently closed") })
	if state.pendingClose < 0 {
		t.Fatal("expected save prompt")
	}
	if data, err := os.ReadFile(note.Path); err != nil || string(data) != "external" {
		t.Fatalf("clobbered external edit: %q %v", data, err)
	}
}

func TestQuickNoteRefusesRedirectedDirectory(t *testing.T) {
	state := newModel()
	defer state.handleClosed()
	state.storage.StateDir = t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(state.storage.StateDir, "notes")); err != nil {
		t.Skip(err)
	}
	state.command(quickNotesCommand)
	if state.commandPalette != nil || state.notice == "" {
		t.Fatal("accepted linked notes directory")
	}
	state.createQuickNote("escape")
	if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
		t.Fatalf("outside directory: %v %v", files, err)
	}
}

// Drive Viva's actual Window.Hide/Show and StatusItem lifecycle without a desktop.
type noteTrayHost struct {
	app.Host
	app.WindowControl
	app.StatusItemControl
	closeWindow         func()
	click               func(app.StatusClick)
	unavailable, hidden bool
}

func (h *noteTrayHost) OpenWindow(_ app.Config, _ *gfx.Canvas, closed func()) (app.WindowControl, error) {
	h.closeWindow = closed
	return h, nil
}
func (h *noteTrayHost) AddStatusItem(c app.StatusItemConfig) (app.StatusItemControl, error) {
	if h.unavailable {
		return nil, app.ErrNoStatusArea
	}
	h.click = c.OnClick
	return h, nil
}
func (h *noteTrayHost) Close()  { h.closeWindow() }
func (h *noteTrayHost) Hide()   { h.hidden = true }
func (h *noteTrayHost) Show()   { h.hidden = false }
func (h *noteTrayHost) Remove() { h.click = nil }

func TestQuickNoteTrayLifecycle(t *testing.T) {
	host := &noteTrayHost{unavailable: true}
	app.UseApplicationRunner(func(start func(app.Host) error) error { return start(host) })
	defer app.UseApplicationRunner(nil)
	err := app.RunApplication(func(application *app.Application) error {
		state := newModel()
		defer state.handleClosed()
		state.storage.StateDir = t.TempDir()
		cfg := newConfig(state)
		window, err := application.OpenWindow(cfg, nil)
		if err != nil {
			return err
		}
		defer window.Close()
		state.application, state.noteWindow, state.noteIcon = application, window, cfg.Icon
		chooseQuickNote(t, state, "Tasks")
		note := state.space.Current()
		note.Editor.Insert("remember")
		state.hideNotesToTray()
		if host.hidden || state.noteTray != nil || state.notice == "" {
			t.Fatal("window hidden without status area")
		}
		host.unavailable = false
		for i := range 2 {
			note.Editor.Insert("!")
			state.command(quickNotesCommand)
			p := state.commandPalette
			p.refresh(state.tr)
			if p.matches[1].command != notesTrayCommand {
				t.Fatal("missing tray action")
			}
			state.executePaletteEntry(p.matches[1])
			if !host.hidden || host.click == nil || note.Dirty() {
				t.Fatalf("failed to hide: %s", state.notice)
			}
			if i == 0 {
				host.click(app.StatusClick{})
			} else {
				state.applyIncomingLaunchRequest(singleinstance.LaunchRequest{})
			}
			if host.hidden || host.click != nil || state.noteTray != nil || state.space.Current() != note {
				t.Fatal("tray restore lost note or leaked icon")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
