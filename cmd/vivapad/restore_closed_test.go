package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/recent"
)

func TestRestoreRecentClosedLegacyFileAcrossRestart(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "chinese.txt")
	sessionPath := filepath.Join(root, "settings", "session.json")
	if err := os.WriteFile(path, []byte{0xd6, 0xd0}, 0600); err != nil {
		t.Fatal(err)
	}
	state := newStartupModel(nil, sessionPath)
	if err := state.space.OpenWithEncoding(path, document.GB18030); err != nil {
		t.Fatal(err)
	}
	state.showInActivePane(state.space.Current())
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickID(t, driver, tabCloseScope.At(state.tabHitIndex(state.space.Documents[0])))
	if len(state.closedHistory) != 1 || state.closedHistory[0].Encoding != document.GB18030 {
		t.Fatalf("closed legacy history = %+v", state.closedHistory)
	}
	restarted := newStartupModel(nil, sessionPath)
	if len(restarted.closedHistory) != 1 {
		t.Fatalf("restarted closed history = %+v", restarted.closedHistory)
	}
	restarted.command("Restore Recent Closed File")
	if got := restarted.space.Current(); got.Editor.String() != "中" || got.Encoding() != document.GB18030 || len(restarted.closedHistory) != 0 {
		t.Fatalf("restored legacy file = %+v history=%+v", got, restarted.closedHistory)
	}
}

func TestRestoreAfterDiscardReadsSavedDiskEncodingOnly(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "utf8.txt")
	if err := os.WriteFile(path, []byte("中文"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	doc := state.space.Current()
	doc.SetEncoding(document.GB18030)
	doc.Editor.Insert(" local")
	clickID(t, driver, tabCloseScope.At(state.tabHitIndex(state.space.Documents[0])))
	clickID(t, driver, discardID)
	if len(state.closedHistory) != 1 || state.closedHistory[0].Encoding != document.UTF8 {
		t.Fatalf("discarded encoding was remembered: %+v", state.closedHistory)
	}
	state.command("Restore Recent Closed File")
	if got := state.space.Current(); got.Editor.String() != "中文" || got.Encoding() != document.UTF8 || got.Dirty() {
		t.Fatalf("discard restore = %+v", got)
	}
}

func TestMissingRecentlyClosedFileKeepsCurrentTabAndHistory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "missing.txt")
	if err := os.WriteFile(path, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickID(t, driver, tabCloseScope.At(state.tabHitIndex(state.space.Documents[0])))
	current := state.space.Current()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	state.command("Restore Recent Closed File")
	if state.space.Current() != current || len(state.closedHistory) != 1 || !strings.Contains(state.notice, "missing.txt") {
		t.Fatalf("missing restore changed state: current=%+v history=%+v notice=%q", state.space.Current(), state.closedHistory, state.notice)
	}
}

func TestBatchCloseOrderAndRecentSubmenuRestoreShortcut(t *testing.T) {
	root := t.TempDir()
	paths := []string{filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state := newModelWithFiles(paths)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickID(t, driver, menuScope.At(0))
	clickID(t, driver, menuItemScope.At(11))
	if len(state.closedHistory) != 2 || filepath.Base(state.closedHistory[0].Path) != "second.txt" {
		t.Fatalf("batch close order = %+v", state.closedHistory)
	}
	clickID(t, driver, menuScope.At(0))
	clickID(t, driver, menuItemScope.At(10))
	clickID(t, driver, recentRestoreID)
	if filepath.Base(state.space.Current().Path) != "second.txt" || len(state.closedHistory) != 1 {
		t.Fatalf("submenu restore = %+v history=%+v", state.space.Current(), state.closedHistory)
	}
	if handled, err := driver.ShortcutChord(primary()|gfx.ModifierShift, 't'); err != nil || !handled {
		t.Fatalf("restore shortcut handled=%v, %v", handled, err)
	}
	if filepath.Base(state.space.Current().Path) != "first.txt" || len(state.closedHistory) != 0 {
		t.Fatalf("shortcut restore = %+v history=%+v", state.space.Current(), state.closedHistory)
	}
}

func TestRecentClosedMenuReturnsFocusToActivePane(t *testing.T) {
	for _, name := range []string{"restored", "missing"} {
		t.Run(name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "closed.txt")
			disk := []byte{0xd6, 0xd0, '\r', '\n'}
			if name == "restored" {
				if err := os.WriteFile(path, disk, 0600); err != nil {
					t.Fatal(err)
				}
			}
			state := newModel()
			left, right := state.space.Current(), state.space.NewDocument()
			left.Editor.Insert("left draft")
			right.Editor.Insert("right draft")
			state.paneOwner[left], state.paneOwner[right] = 0, 1
			state.paneDocs = [2]*document.Document{left, right}
			state.splitEnabled, state.activePane = true, 1
			state.closedHistory = []recent.Entry{{Path: path, Encoding: document.GB18030}}
			driver, err := app.NewDriver(newConfig(state), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(640, 400); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, rightEditorID)
			clickID(t, driver, menuScope.At(0))
			clickID(t, driver, menuItemScope.At(10))
			clickID(t, driver, recentRestoreID)

			doc := state.space.Current()
			if state.paneDocument(0) != left || state.paneDocument(1) != doc {
				t.Fatal("restore did not keep pane ownership")
			}
			if name == "restored" {
				if doc.Path != path || doc.Editor.String() != "\u4e2d\n" || doc.SavedEncoding() != document.GB18030 || len(state.closedHistory) != 0 {
					t.Fatalf("wrong restored tab %q or history %+v", doc.Path, state.closedHistory)
				}
			} else if doc != right || len(state.closedHistory) != 1 || !strings.Contains(state.notice, "Cannot restore") {
				t.Fatal("a missing restore changed the active tab or consumed history")
			}
			if got := driver.Snapshot().Focused; got != rightEditorID {
				t.Errorf("focus after restore = %v, want right editor", got)
			}
			before := doc.Editor.String()
			caret := doc.Editor.ByteOffset(doc.Editor.Caret())
			if err := driver.Type("x"); err != nil {
				t.Fatal(err)
			}
			if doc.Editor.String() != before[:caret]+"x"+before[caret:] || left.Editor.String() != "left draft" {
				t.Fatal("first key after restore did not edit only the active pane")
			}
			if name == "restored" {
				if right.Editor.String() != "right draft" {
					t.Fatal("restore changed the previous draft")
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != string(disk) {
					t.Fatalf("first key changed saved bytes: %x, %v", data, err)
				}
			}
		})
	}
}

func TestClosedHistoryRemovalSurvivesRestart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		restore bool
	}{
		{name: "restore recent closed file", restore: true},
		{name: "ordinary reopen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			first := filepath.Join(root, "first.txt")
			second := filepath.Join(root, "second.txt")
			for _, path := range []string{first, second} {
				if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
					t.Fatal(err)
				}
			}
			sessionPath := filepath.Join(root, "settings", "session.json")
			state := newStartupModel(nil, sessionPath)
			for _, path := range []string{first, second} {
				if err := state.space.OpenRecorded(path, document.UTF8); err != nil {
					t.Fatal(err)
				}
				state.recordClosed(state.space.Current())
			}
			if len(state.closedHistory) != 2 || state.closedHistory[0].Path != second {
				t.Fatalf("closed history fixture = %+v", state.closedHistory)
			}

			restarted := newStartupModel(nil, sessionPath)
			if len(restarted.closedHistory) != 2 {
				t.Fatalf("restarted closed history = %+v", restarted.closedHistory)
			}
			if tc.restore {
				restarted.command("Restore Recent Closed File")
				if got := restarted.space.Current(); got.Path != second || len(restarted.closedHistory) != 1 || restarted.closedHistory[0].Path != first {
					t.Fatalf("restore state = %q history=%+v", got.Path, restarted.closedHistory)
				}
			} else {
				if !restarted.openDocumentPaths([]string{first}) {
					t.Fatal("ordinary reopen failed")
				}
				if len(restarted.closedHistory) != 1 || restarted.closedHistory[0].Path != second {
					t.Fatalf("reopen left closed history = %+v", restarted.closedHistory)
				}
			}

			final := newStartupModel(nil, sessionPath)
			want := second
			if tc.restore {
				want = first
			}
			if len(final.closedHistory) != 1 || final.closedHistory[0].Path != want {
				t.Fatalf("restarted closed history = %+v, want only %q", final.closedHistory, want)
			}
		})
	}
}

func TestStaleWindowClosedHistoryDoesNotResurrectRemovedEntry(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, second, third := filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt"), filepath.Join(root, "third.txt")
	for _, path := range []string{first, second, third} {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sessionPath := filepath.Join(root, "settings", "session.json")
	seed := newStartupModel(nil, sessionPath)
	for _, path := range []string{first, second} {
		if err := seed.space.OpenRecorded(path, document.UTF8); err != nil {
			t.Fatal(err)
		}
		seed.recordClosed(seed.space.Current())
	}
	restorer := newStartupModel(nil, sessionPath)
	stale := newStartupModel(nil, sessionPath)
	if len(restorer.closedHistory) != 2 || len(stale.closedHistory) != 2 {
		t.Fatalf("closed history fixture = %+v / %+v", restorer.closedHistory, stale.closedHistory)
	}
	restorer.command("Restore Recent Closed File")
	if restorer.space.Current().Path != second {
		t.Fatalf("restored path = %q", restorer.space.Current().Path)
	}
	// The stale window still holds second locally and records a new close.
	if err := stale.space.OpenRecorded(third, document.UTF8); err != nil {
		t.Fatal(err)
	}
	stale.recordClosed(stale.space.Current())
	stored, err := recent.Load(stale.closedPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || stored[0].Path != third || stored[1].Path != first {
		t.Fatalf("closed history after stale close = %+v", stored)
	}
	restarted := newStartupModel(nil, sessionPath)
	if len(restarted.closedHistory) != 2 || restarted.closedHistory[0].Path != third || restarted.closedHistory[1].Path != first {
		t.Fatalf("restarted closed history = %+v", restarted.closedHistory)
	}
}

func TestClearRecentFilesAlsoClearsClosedHistory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "closed.txt")
	sessionPath := filepath.Join(root, "settings", "session.json")
	if err := os.WriteFile(path, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newStartupModel([]string{path}, sessionPath)
	state.closeTab(0)
	if len(state.closedHistory) != 1 {
		t.Fatal("closed history not recorded")
	}
	state.clearRecent()
	if len(state.closedHistory) != 0 || len(newStartupModel(nil, sessionPath).closedHistory) != 0 {
		t.Fatal("Clear Recent Files left closed-file history")
	}
	if _, err := recent.Load(filepath.Join(filepath.Dir(sessionPath), "closed.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("closed history failed to clear: %v", err)
	}
}

func TestOrdinaryReopenRemovesPathFromClosedHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reopen.txt")
	if err := os.WriteFile(path, []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModelWithFiles([]string{path})
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickID(t, driver, tabCloseScope.At(state.tabHitIndex(state.space.Documents[0])))
	if len(state.closedHistory) != 1 {
		t.Fatal("close was not recorded")
	}
	if err := driver.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, openID)
	if len(state.closedHistory) != 0 {
		t.Fatalf("reopened file still appears closed: %+v", state.closedHistory)
	}
	current := state.space.Current()
	state.command("Restore Recent Closed File")
	if state.space.Current() != current || !strings.Contains(state.notice, "No recently closed") {
		t.Fatalf("restore after ordinary reopen = current:%+v notice:%q", state.space.Current(), state.notice)
	}
}
