package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

func TestLargeInputJournalCrashDriver(t *testing.T) {
	if root := os.Getenv("VIVAPAD_INPUT_CRASH_ROOT"); root != "" {
		document.LargeFileThreshold = 1
		state := newStartupModel([]string{filepath.Join(root, "base.txt")}, filepath.Join(root, "config", "session.json"))
		state.groupLargeTypingUndo = false
		doc := state.space.Current()
		if err := doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := state.enableOverlayJournal(doc); err != nil {
			t.Fatal(err)
		}
		driver, err := app.NewDriver(newConfig(state), nil)
		if err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, editorID)
		view := state.largeView(doc, 0)
		view.anchor, view.caret = 0, 0
		for _, value := range []string{"A", "猫", "🙂"} {
			if err = driver.Type(value); err != nil {
				t.Fatal(err)
			}
		}
		want := "A猫🙂base\n"
		switch os.Getenv("VIVAPAD_INPUT_CRASH_ACTION") {
		case "undo":
			if _, err = driver.ShortcutChord(primary(), 'z'); err != nil {
				t.Fatal(err)
			}
			want = "A猫base\n"
		case "redo":
			if _, err = driver.ShortcutChord(primary(), 'z'); err != nil {
				t.Fatal(err)
			}
			if _, err = driver.ShortcutChord(primary()|gfx.ModifierShift, 'z'); err != nil {
				t.Fatal(err)
			}
		}
		if got := string(overlayBytes(t, doc)); got != want {
			t.Fatalf("before crash %q want %q", got, want)
		}
		inputEmptyEditor(t, doc)
		if err = state.overlayJournals[doc].flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "want"), []byte(want), 0600); err != nil {
			t.Fatal(err)
		}
		// Deliberately skip Driver.Close, document Close and journal shutdown.
		os.Exit(0)
	}
	for _, action := range []string{"typing", "undo", "redo"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "base.txt"), []byte("base\n"), 0600); err != nil {
				t.Fatal(err)
			}
			child := exec.Command(os.Args[0], "-test.run=^TestLargeInputJournalCrashDriver$")
			child.Env = append(os.Environ(), "VIVAPAD_INPUT_CRASH_ROOT="+root, "VIVAPAD_INPUT_CRASH_ACTION="+action)
			if output, err := child.CombinedOutput(); err != nil {
				t.Fatalf("crash child: %v\n%s", err, output)
			}
			state := newStartupModel(nil, filepath.Join(root, "config", "session.json"))
			defer state.shutdownOverlayJournals()
			if len(state.largeRecovery) != 1 {
				t.Fatalf("recovery candidates %d: %s", len(state.largeRecovery), state.notice)
			}
			state.acceptLargeRecovery()
			doc := state.space.Current()
			defer doc.Close()
			want, err := os.ReadFile(filepath.Join(root, "want"))
			if err != nil {
				t.Fatal(err)
			}
			if !doc.OverlayEditing() || !bytes.Equal(overlayBytes(t, doc), want) {
				t.Fatalf("recovered %q want %q: %s", overlayBytes(t, doc), want, state.notice)
			}
			state.historyLarge(doc, false)
			undoWant := "A猫base\n"
			if action == "undo" {
				undoWant = "Abase\n"
			}
			if got := string(overlayBytes(t, doc)); got != undoWant {
				t.Fatalf("recovered undo %q want %q", got, undoWant)
			}
			state.historyLarge(doc, true)
			if !bytes.Equal(overlayBytes(t, doc), want) {
				t.Fatal("recovered redo diverged")
			}
			inputEmptyEditor(t, doc)
		})
	}
}
