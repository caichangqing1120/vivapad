package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/globalhotkey"
)

type fakeGlobalHotkeyHandle struct {
	closed bool
}

func (h *fakeGlobalHotkeyHandle) Close() error {
	h.closed = true
	return nil
}

func (h *fakeGlobalHotkeyHandle) Spec() globalhotkey.Spec {
	return globalhotkey.Spec{Ctrl: true, Alt: true, Key: "SPACE"}
}

func snapshotText(snap app.Snapshot) string {
	var b strings.Builder
	for _, label := range snap.Texts {
		b.WriteString(label.Value)
		b.WriteByte('\n')
	}
	return b.String()
}

func TestGlobalHotkeyRegistrationFailureIsRecordedAndShown(t *testing.T) {
	state := newModel()
	state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
	conflict := errors.New("RegisterHotKey failed: shortcut Ctrl+Alt+Space is already in use")
	state.hotkeyRegister = func(raw string, onTrigger func()) (globalhotkey.Handle, error) {
		if raw != globalhotkey.DefaultShortcut {
			t.Fatalf("registered %q, want %q", raw, globalhotkey.DefaultShortcut)
		}
		return nil, conflict
	}
	if err := state.registerGlobalHotkey(func() {}); !errors.Is(err, conflict) {
		t.Fatalf("registerGlobalHotkey error = %v, want %v", err, conflict)
	}
	if !state.hotkeyAttempted || !errors.Is(state.hotkeyErr, conflict) || state.globalHotkeyHandle != nil {
		t.Fatalf("recorded state = attempted %t err %v handle %v", state.hotkeyAttempted, state.hotkeyErr, state.globalHotkeyHandle)
	}
	status, failed := state.globalHotkeyStatusText()
	if !failed || !strings.Contains(status, globalhotkey.DefaultShortcut) || !strings.Contains(strings.ToLower(status), "already in use") {
		t.Fatalf("status = %q failed=%t", status, failed)
	}
	if strings.Contains(status, "Supported via") || strings.Contains(status, "registered and active") {
		t.Fatalf("platform support masked the failed registration: %q", status)
	}

	for _, dark := range []bool{false, true} {
		state.chineseUI = false
		if dark {
			state.command("Theme: Modern Dark")
		} else {
			state.command("Theme: Classic Light")
		}
		state.openOnboardingDialog()
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		driver := session.Driver()
		for _, size := range [][2]int{{1280, 800}, {640, 400}} {
			if err := driver.Resize(size[0], size[1]); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("dark=%t onboarding %dx%d layout: %+v", dark, size[0], size[1], problems)
			}
			shown := strings.Join(strings.Fields(snapshotText(snap)), " ")
			if !strings.Contains(strings.ToLower(shown), "registration failed") || !strings.Contains(strings.ToLower(shown), "already in use") {
				t.Fatalf("dark=%t %dx%d onboarding did not show the registration failure: %q", dark, size[0], size[1], shown)
			}
		}

		// The Shortcuts preferences page is the settings entry point for the
		// hotkey; it must expose the same real registration outcome.
		state.onboarding.open = false
		state.command("Preferences...")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, preferencesShortcutsID)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		snap := driver.Snapshot()
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("dark=%t shortcuts preferences layout: %+v", dark, problems)
		}
		if shown := strings.Join(strings.Fields(snapshotText(snap)), " "); !strings.Contains(strings.ToLower(shown), "already in use") {
			t.Fatalf("dark=%t shortcuts preferences did not show the hotkey failure: %q", dark, shown)
		}
		session.Close()
	}
}

func TestGlobalHotkeyRegistrationSuccessIsShownAsActive(t *testing.T) {
	state := newModel()
	handle := &fakeGlobalHotkeyHandle{}
	state.hotkeyRegister = func(raw string, onTrigger func()) (globalhotkey.Handle, error) {
		return handle, nil
	}
	if err := state.registerGlobalHotkey(func() {}); err != nil {
		t.Fatal(err)
	}
	if state.globalHotkeyHandle != handle || state.hotkeyErr != nil {
		t.Fatalf("recorded state = handle %v err %v", state.globalHotkeyHandle, state.hotkeyErr)
	}
	status, failed := state.globalHotkeyStatusText()
	if failed || !strings.Contains(status, "registered and active") {
		t.Fatalf("status = %q failed=%t", status, failed)
	}
}
