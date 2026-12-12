package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/update"
	"vivapad/internal/buildinfo"
	"vivapad/internal/preferences"
	"vivapad/internal/updater"
)

func TestM6PreferencesDriver(t *testing.T) {
	state := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
	state.systemLanguages = func() []string { return []string{"en-US"} }
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	state.fontSize = 18
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesGeneralID)
	clickID(t, driver, interfaceLanguageScope.At(1))
	if !state.chineseUI {
		t.Fatal("explicit Simplified Chinese did not override the system language")
	}
	clickID(t, driver, interfaceSizeScope.At(2))
	clickID(t, driver, tabNumbersID)
	clickID(t, driver, preferencesAboutID)
	clickID(t, driver, autoCheckUpdatesID)
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || stored.Language != "zh-CN" || stored.UITextSize != "large" || !stored.ShowTabNumbers || !stored.AutoCheckUpdates || stored.FontSize != 18 {
		t.Fatalf("settings = %+v, %v", stored, err)
	}
	clickID(t, driver, preferencesGeneralID)
	clickID(t, driver, resetPreferencesID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || !state.preferencesOpen || !state.showTabNumbers {
		t.Fatalf("reset cancellation failed: %v", err)
	}
	clickID(t, driver, resetPreferencesID)
	clickID(t, driver, confirmResetPreferencesID)
	if state.showTabNumbers || state.autoCheckUpdates || state.language != "system" || state.uiTextSize != "medium" || state.chineseUI {
		t.Fatal("reset did not restore defaults")
	}
	clickID(t, driver, preferencesCloseID)
	state.command("New")
	state.command("New")
	if _, err := driver.ShortcutChord(primary(), '1'); err != nil || state.space.Active != 0 {
		t.Fatalf("first tab shortcut = %d, %v", state.space.Active, err)
	}
	if _, err := driver.ShortcutChord(primary(), '9'); err != nil || state.space.Active != 0 {
		t.Fatalf("out-of-range shortcut changed tab: %v", err)
	}
	clickID(t, driver, menuScope.At(12))
	clickID(t, driver, menuItemScope.At(slices.Index(menuCommands[12], checkUpdatesCommand)))
	clickID(t, driver, copyDiagnosticsID)
	clipboard := driver.Clipboard()
	if !strings.Contains(clipboard, "Version: "+buildinfo.Version) || !strings.Contains(clipboard, "Viva:") || state.updates.copiedUntil.IsZero() {
		t.Fatalf("diagnostics = %q", clipboard)
	}
}

func TestM6SplitTabNumbersFollowVisibleOrder(t *testing.T) {
	state, driver := startDriver(t)
	state.space.Current().Name = "left"
	state.command("New")
	state.space.Current().Name = "right first"
	state.command("Split View")
	state.command("New")
	state.space.Current().Name = "right second"
	state.showTabNumbers = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primary(), '1'); err != nil || state.activePane != 1 || state.space.Current().Name != "right first" {
		t.Fatalf("right tab 1 selected %s in pane %d: %v", state.space.Current().Name, state.activePane, err)
	}
	if _, err := driver.ShortcutChord(primary(), '2'); err != nil || state.activePane != 1 || state.space.Current().Name != "right second" {
		t.Fatalf("right tab 2 selected %s in pane %d: %v", state.space.Current().Name, state.activePane, err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.Role == gfx.RoleTab && hit.Label == "2  right second" && hit.Selected {
			return
		}
	}
	t.Fatal("right tab number and shortcut do not agree")
}

func TestM6SystemLanguageUsesPreferencesInOrder(t *testing.T) {
	state := newModel()
	state.systemLanguages = func() []string { return []string{"fr-FR", "zh-CN", "en"} }
	state.resolveInterfaceLanguage()
	if !state.chineseUI {
		t.Fatal("first supported system language was not selected")
	}
	state.language = "en"
	state.resolveInterfaceLanguage()
	if state.chineseUI {
		t.Fatal("explicit English did not override system language")
	}
}

func TestM6InstallDriverHonorsDirtyGate(t *testing.T) {
	for _, mode := range []string{"cancel", "managed", "save", "discard"} {
		t.Run(mode, func(t *testing.T) {
			state, driver := startDriver(t)
			doc := state.space.Current()
			path := filepath.Join(t.TempDir(), "saved.txt")
			if err := doc.Save(path); err != nil {
				t.Fatal(err)
			}
			doc.Editor.Insert("unsaved")
			calls, quits := 0, 0
			state.updates.engine = testM6Updater{install: func(quit func()) error {
				calls++
				if mode == "managed" {
					return update.ErrManagedExternally
				}
				quit()
				return nil
			}}
			state.updates.prepared = &updater.Prepared{}
			config := newConfig(state)
			state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }
			state.openUpdatePreferences()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, installUpdateID)
			if calls != 0 || quits != 0 || state.pendingClose < 0 || !doc.Dirty() {
				t.Fatal("installer bypassed dirty document gate")
			}
			switch mode {
			case "cancel":
				clickID(t, driver, cancelCloseID)
				if calls != 0 || quits != 0 || !doc.Dirty() || !state.preferencesOpen {
					t.Fatal("cancel mutated the document or ran the installer")
				}
			case "managed":
				clickID(t, driver, discardID)
				if calls != 1 || quits != 0 || !doc.Dirty() || !errors.Is(state.updates.err, update.ErrManagedExternally) || !state.preferencesOpen {
					t.Fatal("managed installation lost the draft or failed to report")
				}
			case "save":
				clickID(t, driver, saveCloseID)
				if calls != 1 || quits != 1 || doc.Dirty() {
					t.Fatal("save did not finish before install and quit")
				}
			case "discard":
				clickID(t, driver, discardID)
				if calls != 1 || quits != 1 {
					t.Fatal("confirmed discard did not install and quit")
				}
			}
		})
	}
}

func TestM6UpdateCheckCanBeCanceledInDarkDriver(t *testing.T) {
	state, driver := startDriver(t)
	finished := make(chan struct{})
	state.updates.engine = testM6Updater{check: func(ctx context.Context) (*updater.Candidate, error) {
		defer close(finished)
		<-ctx.Done()
		return nil, nil
	}}
	state.themeChoice = preferences.ModernDark
	state.openUpdatePreferences()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(940, 620); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("About & Updates layout: %+v", problems)
	}
	clickID(t, driver, checkUpdateID)
	clickID(t, driver, cancelUpdateID)
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("Cancel did not stop the check")
	}
	deadline := time.Now().Add(3 * time.Second)
	for state.updates.operation != nil && time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if !errors.Is(state.updates.err, context.Canceled) || state.updates.checked {
		t.Fatalf("canceled check accepted a result: %v", state.updates.err)
	}
}

func TestAutomaticUpdateSettingPersistsAndResetStopsSchedule(t *testing.T) {
	state := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	state.openUpdatePreferences()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, updateAutoID)
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || !stored.AutoUpdate || state.updates.schedule == nil || state.updates.schedule.delay != 5*time.Second {
		t.Fatalf("automatic update setting = %+v, schedule=%+v, err=%v", stored, state.updates.schedule, err)
	}
	state.resetPreferences()
	if state.autoUpdate || state.updates.schedule != nil {
		t.Fatal("reset left automatic updates running")
	}
}

func TestUpdateChannelChoicePersistsAndClearsOldDownload(t *testing.T) {
	state := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	state.openUpdatePreferences()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("channel settings layout: %+v", problems)
	}
	if state.updateChannel != defaultUpdateChannel() {
		t.Fatalf("default channel = %q", state.updateChannel)
	}
	state.updates.prepared = &updater.Prepared{}
	state.updates.candidate = &updater.Candidate{}
	state.autoUpdate = true
	state.startAutomaticUpdates(time.Hour)
	t.Cleanup(state.closeUpdates)
	choice := "beta"
	index := 1
	if state.updateChannel == "beta" {
		choice, index = "stable", 0
	}
	clickID(t, driver, updateChannelScope.At(index))
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || stored.UpdateChannel != choice || state.updateChannel != choice || state.updates.prepared != nil || state.updates.candidate != nil || state.updates.schedule == nil || state.updates.schedule.delay != 5*time.Second {
		t.Fatalf("selected channel = %q, stored=%+v, update=%+v, err=%v", state.updateChannel, stored, state.updates, err)
	}
	state.resetPreferences()
	if state.updateChannel != defaultUpdateChannel() {
		t.Fatal("reset did not restore the installed build's channel")
	}
}

func TestDowngradeRequiresSecondConfirmationBeforeDirtyGate(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("unsaved")
	installs, quits := 0, 0
	state.updates.engine = testM6Updater{install: func(quit func()) error { installs++; quit(); return nil }}
	state.updates.prepared = &updater.Prepared{}
	state.updates.downgrade = true
	config := newConfig(state)
	state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }
	state.openUpdatePreferences()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, installUpdateID)
	if !state.updates.downgradePrompt || state.pendingClose >= 0 || installs != 0 || quits != 0 {
		t.Fatal("downgrade bypassed the explicit warning")
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("downgrade warning layout: %+v", problems)
	}
	clickID(t, driver, downgradeCancelID)
	if state.updates.downgradePrompt || installs != 0 || !doc.Dirty() {
		t.Fatal("canceling downgrade lost the draft")
	}
	clickID(t, driver, installUpdateID)
	clickID(t, driver, downgradeContinueID)
	if installs != 0 || quits != 0 || state.pendingClose < 0 || !doc.Dirty() {
		t.Fatal("downgrade bypassed the unsaved document gate")
	}
	clickID(t, driver, cancelCloseID)
	if installs != 0 || quits != 0 || !doc.Dirty() {
		t.Fatal("canceling close installed a downgrade")
	}
}

func TestAutomaticUpdateChecksThenDownloadsHourlyWithoutInstalling(t *testing.T) {
	state := newModel()
	checks, downloads, installs := 0, 0, 0
	state.updates.engine = testM6Updater{
		check: func(context.Context) (*updater.Candidate, error) {
			checks++
			return &updater.Candidate{}, nil
		},
		prepare: func(context.Context, *updater.Candidate, func(updater.Progress)) (*updater.Prepared, error) {
			downloads++
			return &updater.Prepared{}, nil
		},
		install: func(func()) error { installs++; return nil },
	}
	state.autoUpdate = true
	state.startAutomaticUpdates(5 * time.Second)
	if state.updates.schedule == nil || state.updates.schedule.delay != 5*time.Second {
		t.Fatal("first check was not scheduled five seconds after launch")
	}
	state.updates.schedule.due.Store(true)
	state.consumeScheduledUpdate()
	if state.updates.schedule.delay != time.Hour {
		t.Fatal("subsequent check was not scheduled hourly")
	}
	waitUpdateResult(t, state)
	waitUpdateResult(t, state)
	if checks != 1 || downloads != 1 || installs != 0 || state.updates.prepared == nil || !state.updates.autoPrompt {
		t.Fatalf("automatic update: checks=%d downloads=%d installs=%d prompt=%v", checks, downloads, installs, state.updates.autoPrompt)
	}
	state.updates.schedule.due.Store(true)
	state.consumeScheduledUpdate()
	waitUpdateResult(t, state)
	if checks != 2 || downloads != 1 || state.updates.prepared == nil || !state.updates.autoPrompt {
		t.Fatal("hourly check discarded or redownloaded an update awaiting confirmation")
	}
	state.closeUpdates()
}

func TestAutomaticInstallPromptsToSaveDirtyDocument(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	if err := doc.Save(filepath.Join(t.TempDir(), "draft.txt")); err != nil {
		t.Fatal(err)
	}
	doc.Editor.Insert("unsaved")
	installs, quits := 0, 0
	state.updates.engine = testM6Updater{install: func(quit func()) error {
		installs++
		quit()
		return nil
	}}
	state.updates.prepared = &updater.Prepared{}
	state.updates.autoPrompt = true
	config := newConfig(state)
	state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, autoInstallID)
	if installs != 0 || quits != 0 || state.pendingClose < 0 || !doc.Dirty() {
		t.Fatal("automatic installation bypassed the unsaved document prompt")
	}
	clickID(t, driver, cancelCloseID)
	if installs != 0 || quits != 0 || !doc.Dirty() || !state.preferencesOpen {
		t.Fatal("cancel did not preserve the draft and prepared update")
	}
}

func TestAutomaticUpdatePromptFitsAndLaterKeepsDownload(t *testing.T) {
	state, driver := startDriver(t)
	state.updates.prepared = &updater.Prepared{}
	state.updates.autoPrompt = true
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("automatic update prompt layout: %+v", problems)
	}
	clickID(t, driver, autoLaterID)
	if state.updates.autoPrompt || state.updates.prepared == nil {
		t.Fatal("Later discarded the prepared update")
	}
}

func TestAutomaticUpdateDisabledOrIndependentDoesNotCheck(t *testing.T) {
	state := newModel()
	state.startAutomaticUpdates(5 * time.Second)
	if state.updates.schedule != nil {
		t.Fatal("automatic update started without opting in")
	}
	state.autoUpdate, state.independentWindow = true, true
	state.startAutomaticUpdates(5 * time.Second)
	if state.updates.schedule != nil {
		t.Fatal("independent window scheduled a duplicate update")
	}
	state.independentWindow = false
	state.startAutomaticUpdates(5 * time.Second)
	state.autoUpdate = false
	state.stopAutomaticUpdates()
	if state.updates.schedule != nil {
		t.Fatal("disabling automatic updates left a timer running")
	}
}

func TestAutomaticUpdateWithoutCandidateKeepsHourlySchedule(t *testing.T) {
	state := newModel()
	checks := 0
	state.updates.engine = testM6Updater{check: func(context.Context) (*updater.Candidate, error) {
		checks++
		return nil, nil
	}}
	state.autoUpdate = true
	state.startAutomaticUpdates(5 * time.Second)
	state.updates.schedule.due.Store(true)
	state.consumeScheduledUpdate()
	waitUpdateResult(t, state)
	if checks != 1 || state.updates.schedule.delay != time.Hour || state.updates.autoPrompt || state.updates.prepared != nil {
		t.Fatal("up-to-date check interrupted the hourly schedule")
	}
	state.closeUpdates()
}

func TestAutomaticUpdateTimerWakesNativeDriver(t *testing.T) {
	state, driver := startDriver(t)
	var checks atomic.Int32
	state.updates.engine = testM6Updater{check: func(context.Context) (*updater.Candidate, error) {
		checks.Add(1)
		return nil, nil
	}}
	state.autoUpdate = true
	state.startAutomaticUpdates(10 * time.Millisecond)
	t.Cleanup(state.closeUpdates)
	deadline := time.Now().Add(2 * time.Second)
	for !state.updates.checked && time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if checks.Load() != 1 || !state.updates.checked || state.updates.schedule.delay != time.Hour {
		t.Fatalf("timer did not wake the automatic update check: checks=%d checked=%v", checks.Load(), state.updates.checked)
	}
}

func TestUpdateDownloadProgressDoesNotOverlapStatusText(t *testing.T) {
	for _, tc := range []struct {
		name      string
		chinese   bool
		textSize  string
		width     int
		height    int
		statusSub string
	}{
		{"en-medium-regular", false, "medium", 940, 620, "Downloading"},
		{"zh-medium-regular", true, "medium", 940, 620, "正在下载"},
		{"zh-large-compact", true, "large", 640, 400, "正在下载"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := startDriver(t)
			state.chineseUI = tc.chinese
			state.uiTextSize = tc.textSize
			state.updates.operation = &updateOperation{
				download: true,
				cancel:   func() {},
				progress: updater.Progress{Done: 2 << 20, Total: 10 << 20, Full: true},
			}
			state.openUpdatePreferences()
			if err := driver.Resize(tc.width, tc.height); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("download layout problems: %+v", problems)
			}
			var statusHit, progressHit, cancelHit gfx.Hit
			for _, hit := range snap.Hits {
				switch hit.ID {
				case updateStatusID:
					statusHit = hit
				case updateProgressID:
					progressHit = hit
				case cancelUpdateID:
					cancelHit = hit
				}
			}
			if statusHit.Bounds.Height == 0 || progressHit.Bounds.Height == 0 || cancelHit.Bounds.Height == 0 {
				t.Fatalf("missing hits: status=%+v progress=%+v cancel=%+v", statusHit.Bounds, progressHit.Bounds, cancelHit.Bounds)
			}
			if statusHit.Bounds.Y+statusHit.Bounds.Height > progressHit.Bounds.Y {
				t.Fatalf("status hit %+v overlaps progress hit %+v", statusHit.Bounds, progressHit.Bounds)
			}
			if progressHit.Bounds.Y+progressHit.Bounds.Height > cancelHit.Bounds.Y {
				t.Fatalf("progress hit %+v overlaps cancel button %+v", progressHit.Bounds, cancelHit.Bounds)
			}
			var statusText, progressText gfx.Text
			for _, item := range snap.Texts {
				if strings.Contains(item.Value, tc.statusSub) {
					statusText = item
				}
				if item.Value == "2.0 MiB / 10.0 MiB" {
					progressText = item
				}
			}
			if statusText.Value == "" || progressText.Value == "" {
				t.Fatalf("missing rendered text: status=%q progress=%q", statusText.Value, progressText.Value)
			}
			if statusText.Bounds.Y+statusText.Bounds.Height > progressText.Bounds.Y {
				t.Fatalf("status text %+v overlaps progress text %+v", statusText.Bounds, progressText.Bounds)
			}
		})
	}
}

func TestUpdateInstallPreservesTemporaryAndUnsavedDraftsWithoutPrompt(t *testing.T) {
	for _, trigger := range []string{"preferences", "auto-prompt"} {
		t.Run(trigger, func(t *testing.T) {
			root := t.TempDir()
			sessionPath := filepath.Join(root, "settings", "session.json")
			savedPath := filepath.Join(root, "notes.txt")
			if err := os.WriteFile(savedPath, []byte("disk baseline"), 0600); err != nil {
				t.Fatal(err)
			}

			state := newStartupModel(nil, sessionPath)
			// Verify default preferences: RestorePreviousSession=true, sub-options=false.
			if !state.restorePreviousSession || state.restoreUnsavedChanges || state.restoreTemporaryFiles {
				t.Fatalf("unexpected defaults: session=%v unsaved=%v temp=%v", state.restorePreviousSession, state.restoreUnsavedChanges, state.restoreTemporaryFiles)
			}

			tempDoc := state.space.Current()
			tempDoc.Editor.Insert("12412312312")
			tempDoc.Editor.SetSelection(text.Range{Start: 2, End: 6})
			state.command("Pin Tab")

			if err := state.space.Open(savedPath); err != nil {
				t.Fatal(err)
			}
			backedDoc := state.space.Current()
			backedDoc.Editor.Insert("unsaved edit ")

			calls, quits := 0, 0
			state.updates.engine = testM6Updater{install: func(quit func()) error {
				calls++
				quit()
				return nil
			}}
			state.updates.prepared = &updater.Prepared{}

			config := newConfig(state)
			state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }

			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			driver := session.Driver()

			if trigger == "preferences" {
				state.openUpdatePreferences()
			} else {
				state.chineseUI = true
				state.updates.autoPrompt = true
			}
			if err := driver.Resize(940, 620); err != nil {
				t.Fatal(err)
			}
			if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
				t.Fatalf("update UI layout problems: %+v", problems)
			}
			if trigger == "auto-prompt" {
				if shotDir := os.Getenv("VIVAPAD_UPDATE_SHOT_DIR"); shotDir != "" {
					if err := session.Screenshot(filepath.Join(shotDir, "auto-update-zh-940x620.png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
						t.Fatal(err)
					}
				}
				if err := driver.Resize(640, 400); err != nil {
					t.Fatal(err)
				}
				if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
					t.Fatalf("compact auto-update prompt layout problems: %+v", problems)
				}
				if shotDir := os.Getenv("VIVAPAD_UPDATE_SHOT_DIR"); shotDir != "" {
					if err := session.Screenshot(filepath.Join(shotDir, "auto-update-zh-640x400.png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
						t.Fatal(err)
					}
					state.chineseUI = false
					state.invalidator.Invalidate()
					if err := driver.Resize(940, 620); err != nil {
						t.Fatal(err)
					}
					if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
						t.Fatalf("en auto-update prompt layout problems: %+v", problems)
					}
					if err := session.Screenshot(filepath.Join(shotDir, "auto-update-en-940x620.png")); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
						t.Fatal(err)
					}
				}
				clickID(t, driver, autoInstallID)
			} else {
				clickID(t, driver, installUpdateID)
			}

			if calls != 1 || quits != 1 || state.pendingClose >= 0 {
				t.Fatalf("update restart unexpectedly prompted or failed: calls=%d quits=%d pending=%d notice=%q", calls, quits, state.pendingClose, state.notice)
			}
			if disk, err := os.ReadFile(savedPath); err != nil || string(disk) != "disk baseline" {
				t.Fatalf("update restart unexpectedly wrote to disk file: %q, %v", disk, err)
			}
			if _, err := os.Stat(state.recoveryPath); !os.IsNotExist(err) {
				t.Fatalf("update restart left recovery file behind: %v", err)
			}

			reopened := newStartupModel(nil, sessionPath)
			if len(reopened.space.Documents) != 2 {
				t.Fatalf("restored tab count = %d, want 2", len(reopened.space.Documents))
			}
			r0, r1 := reopened.space.Documents[0], reopened.space.Documents[1]
			if r0.Path != "" || r0.Name != "new 1" || r0.Editor.String() != "12412312312" || !r0.Dirty() || r0.Editor.Selection() != (text.Range{Start: 2, End: 6}) || !reopened.isPinned(r0) {
				t.Fatalf("restored temp tab mismatch: path=%q name=%q text=%q dirty=%v sel=%+v pinned=%v", r0.Path, r0.Name, r0.Editor.String(), r0.Dirty(), r0.Editor.Selection(), reopened.isPinned(r0))
			}
			if r1.Path != backedDoc.Path || r1.Editor.String() != "unsaved edit disk baseline" || !r1.Dirty() {
				t.Fatalf("restored backed tab mismatch: path=%q want=%q text=%q dirty=%v", r1.Path, backedDoc.Path, r1.Editor.String(), r1.Dirty())
			}
			if reopened.space.Current() != r1 {
				t.Fatalf("active tab after restart = %q, want %q", reopened.space.Current().Name, r1.Name)
			}
		})
	}
}

func TestUpdateInstallDraftEdgeCases(t *testing.T) {
	t.Run("failed install keeps drafts open without writing session drafts", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		doc := state.space.Current()
		doc.Editor.Insert("draft survives failed install")

		calls, quits := 0, 0
		state.updates.engine = testM6Updater{install: func(quit func()) error {
			calls++
			return update.ErrManagedExternally
		}}
		state.updates.prepared = &updater.Prepared{}
		config := newConfig(state)
		state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }

		driver, err := app.NewDriver(config, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer driver.Close()

		state.openUpdatePreferences()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, installUpdateID)

		if calls != 1 || quits != 0 || state.pendingClose >= 0 || !doc.Dirty() || doc.Editor.String() != "draft survives failed install" || !state.preferencesOpen || !errors.Is(state.updates.err, update.ErrManagedExternally) {
			t.Fatalf("failed install mutated state: calls=%d quits=%d pending=%d dirty=%v prefs=%v err=%v", calls, quits, state.pendingClose, doc.Dirty(), state.preferencesOpen, state.updates.err)
		}
		if _, err := os.Stat(state.sessionDraftsPath); !os.IsNotExist(err) {
			t.Fatalf("failed install created session-drafts.json: %v", err)
		}
	})

	t.Run("downgrade still prompts dirty gate even with session restore enabled", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		state.restorePreviousSession = true
		state.restoreTemporaryFiles = true
		doc := state.space.Current()
		doc.Editor.Insert("unsaved before downgrade")

		calls, quits := 0, 0
		state.updates.engine = testM6Updater{install: func(quit func()) error {
			calls++
			quit()
			return nil
		}}
		state.updates.prepared = &updater.Prepared{}
		state.updates.downgrade = true
		config := newConfig(state)
		state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }

		driver, err := app.NewDriver(config, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer driver.Close()

		state.openUpdatePreferences()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, installUpdateID)
		clickID(t, driver, downgradeContinueID)
		if calls != 0 || quits != 0 || state.pendingClose < 0 || !doc.Dirty() {
			t.Fatalf("downgrade bypassed dirty gate: calls=%d quits=%d pending=%d", calls, quits, state.pendingClose)
		}
		clickID(t, driver, cancelCloseID)
		if calls != 0 || quits != 0 || !doc.Dirty() {
			t.Fatal("canceling downgrade close altered draft")
		}
	})

	t.Run("restore previous session disabled still prompts dirty gate", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		state.restorePreviousSession = false
		doc := state.space.Current()
		doc.Editor.Insert("unsaved with session disabled")

		calls, quits := 0, 0
		state.updates.engine = testM6Updater{install: func(quit func()) error {
			calls++
			quit()
			return nil
		}}
		state.updates.prepared = &updater.Prepared{}
		config := newConfig(state)
		state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }

		driver, err := app.NewDriver(config, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer driver.Close()

		state.openUpdatePreferences()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, installUpdateID)
		if calls != 0 || quits != 0 || state.pendingClose < 0 || !doc.Dirty() {
			t.Fatalf("update bypassed dirty gate with session restore disabled: calls=%d quits=%d pending=%d", calls, quits, state.pendingClose)
		}
	})

	t.Run("32 MiB draft overflow prompts before install and discard allows small drafts to persist", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		small := state.space.Current()
		small.Editor.Insert("keep small draft across update")
		huge := state.space.NewDocument()
		huge.Editor.Insert(strings.Repeat("<", 6<<20))

		calls, quits := 0, 0
		state.updates.engine = testM6Updater{install: func(quit func()) error {
			calls++
			quit()
			return nil
		}}
		state.updates.prepared = &updater.Prepared{}
		config := newConfig(state)
		state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }

		driver, err := app.NewDriver(config, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer driver.Close()

		state.openUpdatePreferences()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, installUpdateID)
		if calls != 0 || quits != 0 || state.pendingClose != state.documentIndex(huge) {
			t.Fatalf("overflow during update did not prompt largest tab first: calls=%d quits=%d pending=%d huge=%d", calls, quits, state.pendingClose, state.documentIndex(huge))
		}
		clickID(t, driver, discardID)
		if calls != 1 || quits != 1 || state.pendingClose >= 0 {
			t.Fatalf("discarding overflowing tab did not finish update install: calls=%d quits=%d pending=%d notice=%q", calls, quits, state.pendingClose, state.notice)
		}
		reopened := newStartupModel(nil, sessionPath)
		if len(reopened.space.Documents) != 1 || reopened.space.Current().Editor.String() != "keep small draft across update" {
			t.Fatalf("small draft was not preserved after discarding overflow tab: count=%d text=%q", len(reopened.space.Documents), reopened.space.Current().Editor.String())
		}
	})

	t.Run("draft persistence failure aborts quit and keeps document open", func(t *testing.T) {
		root := t.TempDir()
		sessionPath := filepath.Join(root, "settings", "session.json")
		state := newStartupModel(nil, sessionPath)
		doc := state.space.Current()
		doc.Editor.Insert("must not vanish on save error")
		// Block session-drafts.json write by placing a directory at its path.
		if err := os.MkdirAll(state.sessionDraftsPath, 0700); err != nil {
			t.Fatal(err)
		}

		calls, quits := 0, 0
		state.updates.engine = testM6Updater{install: func(quit func()) error {
			calls++
			quit()
			return nil
		}}
		state.updates.prepared = &updater.Prepared{}
		config := newConfig(state)
		state.closeWindow = func() { config.OnCloseRequest(func() { quits++ }) }

		driver, err := app.NewDriver(config, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer driver.Close()

		state.openUpdatePreferences()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, installUpdateID)
		if calls != 1 || quits != 0 || !doc.Dirty() || !strings.Contains(state.notice, "Session drafts not saved:") {
			t.Fatalf("draft write failure did not block quit safely: calls=%d quits=%d dirty=%v notice=%q", calls, quits, doc.Dirty(), state.notice)
		}
	})
}

func TestResetAndApplyPreferencesCleanUpdateStateAndStagingDir(t *testing.T) {
	t.Run("resetPreferences removes prepared staging directory and restores Check action", func(t *testing.T) {
		state := newStartupModel(nil, filepath.Join(t.TempDir(), "settings", "session.json"))
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()

		stagingDir := filepath.Join(t.TempDir(), "staging-beta-payload")
		if err := os.MkdirAll(stagingDir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stagingDir, "vivapad"), []byte("staged"), 0700); err != nil {
			t.Fatal(err)
		}

		state.openUpdatePreferences()
		state.updateChannel = "beta"
		state.updates.engine = testM6Updater{}
		state.updates.candidate = updater.NewCandidateForTest("0.1.0-beta.5", "", 0, 12<<20, "## English\n- Beta notes\n", "")
		state.updates.prepared = updater.NewPreparedForTest(stagingDir)
		state.updates.checked = true
		state.updates.downgrade = true
		state.updates.downgradeApproved = true
		state.updates.autoPrompt = true

		if err := driver.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, preferencesGeneralID)
		clickID(t, driver, resetPreferencesID)
		clickID(t, driver, confirmResetPreferencesID)

		if _, err := os.Stat(stagingDir); !os.IsNotExist(err) {
			t.Fatalf("resetPreferences leaked prepared staging directory: stat err=%v", err)
		}
		p := &state.updates
		if p.prepared != nil || p.candidate != nil || p.engine != nil || p.checked || p.err != nil || p.downgrade || p.downgradePrompt || p.downgradeApproved || p.autoPrompt {
			t.Fatalf("resetPreferences left stale update state: %+v", state.updates)
		}

		// Also verify downgradePrompt is cleared when resetPreferences runs directly.
		p.downgradePrompt = true
		state.resetPreferences()
		if p.downgradePrompt {
			t.Fatal("resetPreferences did not clear downgradePrompt")
		}

		clickID(t, driver, preferencesAboutID)
		snap := driver.Snapshot()
		if problems := headless.CheckLayout(snap); len(problems) != 0 {
			t.Fatalf("About & Updates after reset layout problems: %+v", problems)
		}
		btnID, _, _, _ := state.resolveUpdateAction()
		if btnID != checkUpdateID {
			t.Fatalf("update action button after reset = %v, want checkUpdateID (%v)", btnID, checkUpdateID)
		}
	})

	t.Run("resetPreferences cancels and abandons in-flight foreground Prepare without polluting state", func(t *testing.T) {
		state := newStartupModel(nil, filepath.Join(t.TempDir(), "settings", "session.json"))
		inFlightStaging := filepath.Join(t.TempDir(), "staging-inflight")
		if err := os.MkdirAll(inFlightStaging, 0700); err != nil {
			t.Fatal(err)
		}
		started := make(chan struct{})
		finished := make(chan struct{})
		state.updates.candidate = updater.NewCandidateForTest("1.1.5", "", 0, 10<<20, "", "")
		state.updates.engine = testM6Updater{
			prepare: func(ctx context.Context, _ *updater.Candidate, _ func(updater.Progress)) (*updater.Prepared, error) {
				close(started)
				<-ctx.Done()
				defer close(finished)
				return updater.NewPreparedForTest(inFlightStaging), nil
			},
		}

		// Foreground manual download (automatic == false).
		state.startUpdate(true)
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("foreground Prepare did not start")
		}

		state.resetPreferences()
		select {
		case <-finished:
		case <-time.After(2 * time.Second):
			t.Fatal("resetPreferences did not cancel in-flight foreground Prepare")
		}
		// Give the worker goroutine a moment to finish its post-Prepare abandoned cleanup.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(inFlightStaging); os.IsNotExist(err) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if _, err := os.Stat(inFlightStaging); !os.IsNotExist(err) {
			t.Fatalf("abandoned foreground Prepare leaked staging directory: %v", err)
		}
		state.consumeUpdate()
		if state.updates.operation != nil || state.updates.prepared != nil || state.updates.candidate != nil || state.updates.err != nil {
			t.Fatalf("abandoned foreground task polluted post-reset update state: %+v", state.updates)
		}
	})

	t.Run("applyPreferences channel or source change cleans prepared staging directory", func(t *testing.T) {
		state := newStartupModel(nil, filepath.Join(t.TempDir(), "settings", "session.json"))
		stagingDir := filepath.Join(t.TempDir(), "staging-apply-prefs")
		if err := os.MkdirAll(stagingDir, 0700); err != nil {
			t.Fatal(err)
		}
		state.updateChannel = "beta"
		state.updates.engine = testM6Updater{}
		state.updates.candidate = updater.NewCandidateForTest("0.1.0-beta.5", "", 0, 10<<20, "", "")
		state.updates.prepared = updater.NewPreparedForTest(stagingDir)
		state.updates.checked = true
		state.updates.downgrade = true
		state.updates.downgradeApproved = true

		next := state.currentPreferences()
		next.UpdateChannel = "stable"
		state.applyPreferences(next)

		if _, err := os.Stat(stagingDir); !os.IsNotExist(err) {
			t.Fatalf("applyPreferences channel change leaked staging directory: %v", err)
		}
		if state.updates.prepared != nil || state.updates.candidate != nil || state.updates.engine != nil || state.updates.checked || state.updates.downgrade || state.updates.downgradeApproved {
			t.Fatalf("applyPreferences channel change left stale update state: %+v", state.updates)
		}
	})

	t.Run("selectNumberedTab closes hamburger root menu, overflow menu, and submenus", func(t *testing.T) {
		state, driver := startDriver(t)
		state.command("New")
		state.menuOpen = 0
		state.menuOverflowOpen = true
		state.winAppMenuOpen = true
		state.winAppMenuHadChild = true
		state.hashMenuOpen = true
		state.pendingMenuFocus = menuScope.At(0)
		state.menuHoverGeo().hoverOpenedTopMenu = 0
		if _, err := driver.ShortcutChord(primary(), '1'); err != nil {
			t.Fatal(err)
		}
		if state.menuOpen != -1 || state.menuOverflowOpen || state.winAppMenuOpen || state.winAppMenuHadChild || state.hashMenuOpen || !state.pendingMenuFocus.IsZero() || state.menuHoverGeo().hoverOpenedTopMenu != -1 {
			t.Fatalf("selectNumberedTab left menu flags open: menuOpen=%d overflow=%v appMenu=%v hadChild=%v hash=%v pendingFocus=%v hoverTop=%d",
				state.menuOpen, state.menuOverflowOpen, state.winAppMenuOpen, state.winAppMenuHadChild, state.hashMenuOpen, state.pendingMenuFocus, state.menuHoverGeo().hoverOpenedTopMenu)
		}
	})

	t.Run("resetPreferences restores default header scheme A and closes open menus and tab picker", func(t *testing.T) {
		state, _ := startDriver(t)
		state.preferencesPath = filepath.Join(t.TempDir(), "settings.json")
		state.winHeaderScheme = "B"
		state.menuOpen = 2
		state.menuOverflowOpen = true
		state.winAppMenuOpen = true
		state.winAppMenuHadChild = true
		state.tabPicker.open = true
		state.pendingMenuFocus = menuScope.At(2)
		state.menuHoverGeo().hoverOpenedTopMenu = 2

		state.resetPreferences()

		if state.winHeaderScheme != "A" {
			t.Fatalf("winHeaderScheme after resetPreferences = %q, want A", state.winHeaderScheme)
		}
		if state.menuOpen != -1 || state.menuOverflowOpen || state.winAppMenuOpen || state.winAppMenuHadChild || state.tabPicker.open || !state.pendingMenuFocus.IsZero() || state.menuHoverGeo().hoverOpenedTopMenu != -1 {
			t.Fatalf("resetPreferences left stale menu/picker state: menuOpen=%d overflow=%v appMenu=%v hadChild=%v picker=%v",
				state.menuOpen, state.menuOverflowOpen, state.winAppMenuOpen, state.winAppMenuHadChild, state.tabPicker.open)
		}
	})
}

func waitUpdateResult(t *testing.T, state *model) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if job := state.updates.operation; job != nil {
			job.mutex.Lock()
			ready := job.result != nil
			job.mutex.Unlock()
			if ready {
				state.consumeUpdate()
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("automatic update operation did not finish")
}

type testM6Updater struct {
	check   func(context.Context) (*updater.Candidate, error)
	prepare func(context.Context, *updater.Candidate, func(updater.Progress)) (*updater.Prepared, error)
	install func(func()) error
}

func (service testM6Updater) Check(ctx context.Context) (*updater.Candidate, error) {
	return service.check(ctx)
}
func (service testM6Updater) Prepare(ctx context.Context, candidate *updater.Candidate, progress func(updater.Progress)) (*updater.Prepared, error) {
	if service.prepare != nil {
		return service.prepare(ctx, candidate, progress)
	}
	return nil, nil
}
func (service testM6Updater) Install(_ *updater.Prepared, quit func()) error {
	return service.install(quit)
}
