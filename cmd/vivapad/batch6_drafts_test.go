package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/drafttrash"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/preferences"
	"vivapad/internal/shortcuts"
)

func TestDraftAutoArchivePreferenceUndoAndBoundary(t *testing.T) {
	if preferences.Default().CloseUnsavedDraftToTrash {
		t.Fatal("CloseUnsavedDraftToTrash must default to false")
	}
	state, driver := startDriver(t)
	if state.closeUnsavedDraftToTrash {
		t.Fatal("auto archive preference default must be false")
	}
	state.draftTrashPath = filepath.Join(t.TempDir(), "draft_trash.json")
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	state.clock = func() time.Time { return base }

	doc := state.space.NewDocument()
	doc.Editor.Insert("scratch draft body")
	state.showInActivePane(doc)
	state.closeTab(state.documentIndex(doc))
	if state.pendingClose < 0 || state.draftTrashCount() != 0 {
		t.Fatalf("default close should prompt: pending=%d drafts=%d", state.pendingClose, state.draftTrashCount())
	}
	state.cancelClose()
	if state.documentIndex(doc) < 0 {
		t.Fatal("cancel closed the draft tab")
	}

	state.closeUnsavedDraftToTrash = true
	state.closeTab(state.documentIndex(doc))
	if state.pendingClose >= 0 {
		t.Fatal("auto archive showed the confirmation dialog")
	}
	if state.documentIndex(doc) >= 0 {
		t.Fatal("auto archive did not close the draft tab")
	}
	if state.draftTrashCount() != 1 {
		t.Fatalf("draft trash count = %d, want 1", state.draftTrashCount())
	}
	if state.toast.actionLabel == "" || state.toastAction == nil {
		t.Fatalf("auto archive toast missing undo action: %+v", state.toast)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, toastActionID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.draftTrashCount() != 0 {
		t.Fatalf("undo did not pop draft from trash: %d", state.draftTrashCount())
	}
	if got := state.space.Current().Editor.String(); got != "scratch draft body" {
		t.Fatalf("undo restored content = %q", got)
	}

	// Batch close also archives without prompts.
	batch := newModel()
	batch.draftTrashPath = filepath.Join(t.TempDir(), "draft_trash.json")
	batch.clock = func() time.Time { return base }
	batch.closeUnsavedDraftToTrash = true
	first := batch.space.NewDocument()
	first.Editor.Insert("batch one")
	batch.showInActivePane(first)
	second := batch.space.NewDocument()
	second.Editor.Insert("batch two")
	batch.showInActivePane(second)
	batch.startBatchClose(nil)
	if batch.pendingClose >= 0 || batch.batchActive {
		t.Fatalf("batch close prompted: pending=%d active=%v", batch.pendingClose, batch.batchActive)
	}
	if batch.draftTrashCount() != 2 {
		t.Fatalf("batch archive count = %d, want 2", batch.draftTrashCount())
	}

	// Exact 7-day retention boundary.
	batch.clock = func() time.Time { return base.Add(drafttrash.Retention) }
	if got := batch.draftTrashCount(); got != 2 {
		t.Fatalf("count at exactly 7 days = %d, want 2", got)
	}
	batch.clock = func() time.Time { return base.Add(drafttrash.Retention + time.Second) }
	if got := batch.draftTrashCount(); got != 0 {
		t.Fatalf("count past 7 days = %d, want 0", got)
	}
}

func TestDraftAutoArchiveTruncationBoundaryAndFullContentRestore(t *testing.T) {
	state, _ := startDriver(t)
	state.draftTrashPath = filepath.Join(t.TempDir(), "draft_trash.json")
	state.draftTrashStore = nil
	state.closeUnsavedDraftToTrash = true
	base := time.Now().UTC().Add(-time.Hour)
	state.clock = func() time.Time { return base }

	// Over-limit drafts keep the confirmation flow instead of silently truncating.
	huge := strings.Repeat("huge draft line\n", drafttrash.MaxEntryBytes/16+64)
	if len(huge) <= drafttrash.MaxEntryBytes {
		t.Fatalf("test draft size %d must exceed %d", len(huge), drafttrash.MaxEntryBytes)
	}
	over := state.space.NewDocument()
	over.Editor.Insert(huge)
	state.showInActivePane(over)
	state.closeTab(state.documentIndex(over))
	if state.pendingClose < 0 {
		t.Fatal("over-limit draft closed without confirmation")
	}
	if state.documentIndex(over) < 0 {
		t.Fatal("over-limit draft tab was closed before confirmation")
	}
	if state.draftTrashCount() != 0 {
		t.Fatalf("over-limit draft was auto archived: count=%d", state.draftTrashCount())
	}
	state.cancelClose()
	if state.documentIndex(over) < 0 || over.Editor.String() != huge {
		t.Fatalf("canceling over-limit close lost the full draft: present=%v len=%d want=%d", state.documentIndex(over) >= 0, len(over.Editor.String()), len(huge))
	}

	// Full drafts within the limit archive without prompting, and Undo plus
	// restart recovery restore the complete content byte for byte.
	head := "full draft start\n"
	tail := "\nfull draft tail marker"
	body := head + strings.Repeat("a", drafttrash.MaxEntryBytes-len(head)-len(tail)) + tail
	if len(body) != drafttrash.MaxEntryBytes {
		t.Fatalf("body size = %d, want %d", len(body), drafttrash.MaxEntryBytes)
	}
	doc := state.space.NewDocument()
	doc.Editor.Insert(body)
	state.showInActivePane(doc)
	state.closeTab(state.documentIndex(doc))
	if state.pendingClose >= 0 {
		t.Fatal("within-limit draft prompted for confirmation")
	}
	if state.documentIndex(doc) >= 0 {
		t.Fatal("within-limit draft was not archived")
	}
	if state.draftTrashCount() != 1 {
		t.Fatalf("draft trash count = %d, want 1", state.draftTrashCount())
	}
	if state.toastAction == nil {
		t.Fatal("archive toast missing undo action")
	}
	state.toastAction()
	if got := state.space.Current().Editor.String(); got != body {
		t.Fatalf("undo restored content len=%d, want %d (tail intact=%v)", len(got), len(body), strings.HasSuffix(got, tail))
	}
	if state.draftTrashCount() != 0 {
		t.Fatalf("undo did not pop archived draft: %d", state.draftTrashCount())
	}
	// Archive again, then simulate an app restart loading the same trash file.
	state.closeTab(state.documentIndex(state.space.Current()))
	if state.draftTrashCount() != 1 {
		t.Fatalf("re-archive count = %d, want 1", state.draftTrashCount())
	}
	restarted := newModel()
	restarted.draftTrashPath = state.draftTrashPath
	restarted.clock = state.clock
	if !restarted.restoreLatestClosedDraft() {
		t.Fatal("restart restore did not find archived draft")
	}
	if got := restarted.space.Current().Editor.String(); got != body {
		t.Fatalf("restart restored content len=%d, want %d (tail intact=%v)", len(got), len(body), strings.HasSuffix(got, tail))
	}
}

func TestDraftRenameAliasContextMenuPersistence(t *testing.T) {
	state, driver := startDriver(t)
	state.draftTrashPath = filepath.Join(t.TempDir(), "draft_trash.json")
	doc := state.space.Current()
	doc.Editor.Insert("SELECT 1;\n")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.openTabContextMenu(gfx.PointerEvent{X: 120, Y: 60, Target: tabScope.At(state.tabHitIndex(doc))}, doc, -1)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), tabContextItems.At(16)) {
		t.Fatal("tab context menu missing Rename Draft (Temporary Alias)")
	}
	clickID(t, driver, tabContextItems.At(16))
	if state.renameDoc != doc {
		t.Fatalf("rename draft did not target pathless draft: %v", state.renameDoc)
	}
	state.renameField = text.NewEditor("Payroll Check")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renameApplyID)
	if doc.Name != "Payroll Check" || doc.Path != "" {
		t.Fatalf("alias rename changed draft identity: name=%q path=%q", doc.Name, doc.Path)
	}
	if got := state.tabDisplayName(doc, 0); !strings.Contains(got, "Payroll Check") {
		t.Fatalf("tab display name = %q, want alias", got)
	}
	snap, ok := state.sessionDraftSnapshot(doc, 0)
	if !ok || snap.Name != "Payroll Check" || snap.Path != "" {
		t.Fatalf("session draft snapshot lost alias: %+v ok=%v", snap, ok)
	}

	state.closeUnsavedDraftToTrash = true
	state.closeTab(state.documentIndex(doc))
	entries := state.ensureDraftTrash().Entries(state.nowTime())
	if len(entries) != 1 || entries[0].OrigName != "Payroll Check" {
		t.Fatalf("draft trash entries = %+v, want alias OrigName", entries)
	}
	if !state.restoreLatestClosedDraft() {
		t.Fatal("restore latest draft failed")
	}
	restored := state.space.Current()
	if restored.Name != "Payroll Check" || restored.Path != "" {
		t.Fatalf("restored draft lost alias/pathless identity: name=%q path=%q", restored.Name, restored.Path)
	}
}

func TestQuickSwitchSearchesScratchDraftTrashAndPinnedClipboard(t *testing.T) {
	state, driver := startDriver(t)
	state.draftTrashPath = filepath.Join(t.TempDir(), "draft_trash.json")
	state.draftTrashStore = nil
	store, err := drafttrash.NewStore(state.draftTrashPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Record("new 9", ".txt", "orphan draft keyword zeta", time.Now()); err != nil || !ok {
		t.Fatalf("seed draft trash = (%v, %v)", ok, err)
	}

	scratch := state.space.Current()
	scratch.Editor.Insert("active scratch payload omega")
	state.recordClipboardHistory("pinned clipboard token sigma")
	state.clipboardRing[0].pinned = true
	if state.commandPalette != nil {
		t.Fatal("unexpected command palette during cold start")
	}

	openQuick := func() {
		state.openCommandPalette(shortcuts.QuickSwitcher, editorID)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	openQuick()
	if state.draftTrashStore == nil {
		t.Fatal("Quick Switcher did not lazy-load the 7-day draft trash")
	}
	if err := driver.Type("omega"); err != nil {
		t.Fatal(err)
	}
	foundScratch := false
	for _, m := range state.commandPalette.matches {
		if m.doc == scratch {
			foundScratch = true
		}
	}
	if !foundScratch {
		t.Fatalf("Quick Switcher did not match active scratch content: %+v", state.commandPalette.matches)
	}
	state.closeCommandPalette()

	openQuick()
	if err := driver.Type("zeta"); err != nil {
		t.Fatal(err)
	}
	foundDraft := false
	for _, m := range state.commandPalette.matches {
		if m.draftEntry != nil {
			foundDraft = true
		}
	}
	if !foundDraft {
		t.Fatalf("Quick Switcher did not match draft trash entry: %+v", state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.draftTrashCount() != 0 || !strings.Contains(state.space.Current().Editor.String(), "zeta") {
		t.Fatalf("selecting draft entry did not restore it: count=%d content=%q", state.draftTrashCount(), state.space.Current().Editor.String())
	}

	openQuick()
	if err := driver.Type("sigma"); err != nil {
		t.Fatal(err)
	}
	foundClip := false
	for _, m := range state.commandPalette.matches {
		if m.clipboardEntry != nil {
			foundClip = true
		}
	}
	if !foundClip {
		t.Fatalf("Quick Switcher did not match pinned clipboard: %+v", state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.space.Current().Editor.String(); got != "pinned clipboard token sigma" {
		t.Fatalf("pinned clipboard quick switch content = %q", got)
	}
}

func TestLaunchpadNewFromClipboardAutoParse(t *testing.T) {
	state, driver := startDriver(t)
	driver.SetClipboard(`{"hello":"world","n":1}`)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !snapshotHasHit(driver.Snapshot(), emptyLaunchClipboardID) {
		t.Fatal("empty launchpad missing New from Clipboard tile")
	}
	clickID(t, driver, emptyLaunchClipboardID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	if got := doc.Editor.String(); !strings.Contains(got, "\n") || !strings.Contains(got, `"hello": "world"`) {
		t.Fatalf("clipboard JSON not pretty-printed: %q", got)
	}
	if state.languages[doc] != ".json" {
		t.Fatalf("clipboard JSON language = %q, want .json", state.languages[doc])
	}

	driver.SetClipboard("{\"a\":1}\n{\"a\":2}\n")
	state.openCommandPalette(shortcuts.CommandPalette, editorID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("auto-parse"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range state.commandPalette.matches {
		if m.command == newFromClipboardCommand {
			found = true
		}
	}
	if !found {
		t.Fatalf("command palette missing New from Clipboard entry: %+v", state.commandPalette.matches)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if lang := state.languages[state.space.Current()]; lang != ".jsonl" {
		t.Fatalf("clipboard JSON Lines language = %q, want .jsonl", lang)
	}

	driver.SetClipboard("")
	state.newFromClipboardAutoParse()
	if state.toast.kind != toastWarning {
		t.Fatalf("empty clipboard should warn: toast=%+v", state.toast)
	}
}

type fakeHotkeyHandle struct{ spec globalhotkey.Spec }

func (h fakeHotkeyHandle) Close() error            { return nil }
func (h fakeHotkeyHandle) Spec() globalhotkey.Spec { return h.spec }

func TestLaunchPreferencesDraftTrashAndGlobalHotkey(t *testing.T) {
	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	driver, err := app.NewDriver(newConfig(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if state.closeUnsavedDraftToTrash || !state.globalHotkeyEnabled || state.globalHotkeyShortcut != globalhotkey.DefaultShortcut {
		t.Fatalf("unexpected preference defaults: draft=%v hkEnabled=%v hk=%q", state.closeUnsavedDraftToTrash, state.globalHotkeyEnabled, state.globalHotkeyShortcut)
	}
	state.command("Preferences...")
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesSessionID)
	clickID(t, driver, closeUnsavedDraftTrashID)
	if !state.closeUnsavedDraftToTrash {
		t.Fatal("draft trash toggle did not enable auto archive")
	}
	if stored, err := preferences.Load(state.preferencesPath); err != nil || !stored.CloseUnsavedDraftToTrash {
		t.Fatalf("persisted draft trash pref = %+v, %v", stored, err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("session preferences layout problems: %+v", problems)
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("session preferences compact layout problems: %+v", problems)
	}
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	origRegister := registerGlobalHotkey
	t.Cleanup(func() { registerGlobalHotkey = origRegister })
	var registered string
	registerGlobalHotkey = func(raw string, onTrigger func()) (globalhotkey.Handle, error) {
		registered = raw
		spec, err := globalhotkey.Parse(raw)
		if err != nil {
			return nil, err
		}
		return fakeHotkeyHandle{spec: spec}, nil
	}
	state.globalHotkeyAction = func() {}

	clickID(t, driver, preferencesGeneralID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, globalHotkeyEnabledID)
	if state.globalHotkeyEnabled {
		t.Fatal("global hotkey toggle did not disable")
	}
	if stored, err := preferences.Load(state.preferencesPath); err != nil || stored.GlobalHotkeyEnabled {
		t.Fatalf("persisted hotkey disabled = %+v, %v", stored, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, globalHotkeyEnabledID)
	if !state.globalHotkeyEnabled {
		t.Fatal("global hotkey toggle did not re-enable")
	}

	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, globalHotkeyInputID)
	if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("Ctrl+Shift+K"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, globalHotkeyApplyID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.globalHotkeyShortcut != "Ctrl+Shift+K" {
		t.Fatalf("hotkey shortcut = %q, want Ctrl+Shift+K", state.globalHotkeyShortcut)
	}
	if stored, err := preferences.Load(state.preferencesPath); err != nil || stored.GlobalHotkeyShortcut != "Ctrl+Shift+K" {
		t.Fatalf("persisted hotkey shortcut = %+v, %v", stored, err)
	}
	supported, _, _ := globalhotkey.PlatformStatus()
	if supported {
		if registered != "Ctrl+Shift+K" {
			t.Fatalf("registered hotkey = %q, want Ctrl+Shift+K", registered)
		}
	} else if !strings.Contains(strings.ToLower(state.globalHotkeyStatus), "unavailable") {
		t.Fatalf("unsupported platform status is not honest: %q", state.globalHotkeyStatus)
	}

	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, globalHotkeyInputID)
	if _, err := driver.ShortcutChord(primary(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("K"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, globalHotkeyApplyID)
	if state.globalHotkeyShortcut != "Ctrl+Shift+K" || !strings.Contains(strings.ToLower(state.preferencesNotice), "invalid") {
		t.Fatalf("invalid hotkey accepted or bad notice: shortcut=%q notice=%q", state.globalHotkeyShortcut, state.preferencesNotice)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("general preferences layout problems: %+v", problems)
	}
	if err := driver.Resize(640, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("general preferences compact layout problems: %+v", problems)
	}
}
