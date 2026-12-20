package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/shortcuts"
	"vivapad/internal/workbench"
)

func TestWorkbenchHostCanonicalIDsAndLegacyLabels(t *testing.T) {
	state := newModel()
	reg := state.ensureWorkbench()

	expected := []struct {
		id    string
		label string
	}{
		{cmdIDHelpFeedback, feedbackHelpCommand},
		{cmdIDHelpOnboarding, onboardingCommand},
		{cmdIDThemeImportVSCode, importVSCodeThemeCommand},
		{cmdIDThemeNordicMist, nordicMistThemeCommand},
		{cmdIDThemeSolarizedAtelier, solarizedThemeCommand},
		{cmdIDThemeTokyoTwilight, tokyoTwilightCommand},
		{cmdIDThemeCatppuccinSlate, catppuccinSlateCommand},
		{cmdIDKeymapNotepadPP, "Keymap: Notepad++"},
		{cmdIDKeymapVSCode, "Keymap: VS Code"},
		{cmdIDKeymapSublime, "Keymap: Sublime Text"},
		{cmdIDKeymapJetBrains, "Keymap: JetBrains"},
		{cmdIDLogMerge, mergeLogsCommand},
		{cmdIDLogRuleSetImport, importLogRuleSetCommand},
		{cmdIDLogRuleSetExport, exportLogRuleSetCommand},
		{cmdIDCSVStats, csvStreamStatsCommand},
		{cmdIDNDJSONTable, ndjsonTableCommand},
		{cmdIDEcosystemSharePack, sharePackCommand},
		{cmdIDEcosystemInstallLang, installLangPackCommand},
	}

	for _, tc := range expected {
		byID, ok := reg.Spec(tc.id)
		if !ok {
			t.Fatalf("missing canonical command spec %q", tc.id)
		}
		byLabel, ok := reg.Spec(tc.label)
		if !ok {
			t.Fatalf("missing legacy label lookup %q for %q", tc.label, tc.id)
		}
		if byID.ID != tc.id || byLabel.ID != tc.id {
			t.Fatalf("resolved ID mismatch: byID=%q byLabel=%q want=%q", byID.ID, byLabel.ID, tc.id)
		}
		if !byID.Flags.HasAll(workbench.CancelsIME | workbench.SupportsLargeFile) {
			t.Fatalf("feature %q missing expected CancelsIME|SupportsLargeFile flags: %v", tc.id, byID.Flags)
		}
		if byID.TitleEN == "" || byID.TitleZH == "" || byID.Category == "" || byID.Source == "" {
			t.Fatalf("feature %q has incomplete metadata: %+v", tc.id, byID)
		}
	}

	// Canonical ID dispatch works identically to legacy menu label dispatch.
	state.command(cmdIDHelpFeedback)
	if !state.feedback.open {
		t.Fatal("expected help.feedback canonical ID to open feedback dialog")
	}
	if state.workbenchHost.lastDispatchedID != cmdIDHelpFeedback || !state.workbenchHost.lastGateStatus.Allowed() {
		t.Fatalf("unexpected workbenchHost telemetry after help.feedback: %+v", state.workbenchHost)
	}
	state.closeFeedbackDialog()

	// Legacy label routes to the exact same canonical command.
	state.command(feedbackHelpCommand)
	if !state.feedback.open || state.workbenchHost.lastDispatchedID != cmdIDHelpFeedback {
		t.Fatalf("expected legacy %q to open feedback dialog via %q", feedbackHelpCommand, cmdIDHelpFeedback)
	}
	state.closeFeedbackDialog()

	// Canonical ID for CSV stats runs and creates report tab.
	doc := state.space.Current()
	doc.Name = "metrics.csv"
	doc.Editor.Insert("service,latency\nauth,12\nbilling,45\n")
	state.command(cmdIDCSVStats)
	// Stats are computed on a cancellable worker and consumed on a wake, so
	// drain the pending job before asserting the report tab.
	deadline := time.Now().Add(3 * time.Second)
	for state.csvStats != nil && time.Now().Before(deadline) {
		state.handleWake()
		time.Sleep(time.Millisecond)
	}
	if len(state.space.Documents) != 2 || !strings.Contains(state.space.Current().Editor.String(), "CSV Column Stats") {
		t.Fatalf("expected csv.stats to open stats tab, docs=%d content=%q", len(state.space.Documents), state.space.Current().Editor.String())
	}
}

func TestWorkbenchCoreSpecConsistency(t *testing.T) {
	state := newModel()
	reg := state.ensureWorkbench()

	for _, spec := range coreCommandSpecs() {
		got, ok := reg.Spec(spec.ID)
		if !ok {
			t.Fatalf("core spec %q not registered", spec.ID)
		}
		if got.Label != spec.Label {
			t.Fatalf("core spec %q label=%q want=%q", spec.ID, got.Label, spec.Label)
		}
		if _, ok := reg.Spec(spec.Label); !ok {
			t.Fatalf("core spec label %q did not resolve", spec.Label)
		}
		for _, alias := range spec.Aliases {
			id, ok := reg.ResolveID(alias)
			if !ok || id != spec.ID {
				t.Fatalf("alias %q resolved to (%q, %v), want %q", alias, id, ok, spec.ID)
			}
		}

		// Guard against drift between declarative MutatesText and legacy textMutation().
		if got.Flags.Has(workbench.MutatesText) != state.textMutation(spec.Label) {
			t.Errorf("core spec %q (%q): Flags.MutatesText=%v != textMutation=%v",
				spec.ID, spec.Label, got.Flags.Has(workbench.MutatesText), state.textMutation(spec.Label))
		}
		// Guard against drift between declarative MacroSafe and macroMenuSupported/calltip/columnHelp.
		wantMacroSafe := spec.Label == columnModeHelpCommand || macroMenuSupported(spec.Label) || isCalltipCommand(spec.Label)
		if got.Flags.Has(workbench.MacroSafe) != wantMacroSafe {
			t.Errorf("core spec %q (%q): Flags.MacroSafe=%v != wantMacroSafe=%v",
				spec.ID, spec.Label, got.Flags.Has(workbench.MacroSafe), wantMacroSafe)
		}
	}
}

func TestWorkbenchCommandContextContract(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Name = "sample.go"
	doc.Path = "/tmp/sample.go"
	state.languages[doc] = ".go"
	doc.Editor.Insert("package main\nfunc main() {}\n")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 7})

	ctx := state.newCommandContext()
	ds := ctx.ActiveDocument()
	if !ds.HasDocument || ds.Name != "sample.go" || ds.Path != "/tmp/sample.go" || ds.Language != ".go" || !ds.IsWritable() {
		t.Fatalf("unexpected ActiveDocument snapshot: %+v", ds)
	}
	if ctx.ActiveSelection() != "package" {
		t.Fatalf("ActiveSelection() = %q, want %q", ctx.ActiveSelection(), "package")
	}
	if ctx.IsReadOnly() || ctx.IsLargeFile() {
		t.Fatalf("expected writable non-large doc, got ro=%v large=%v", ctx.IsReadOnly(), ctx.IsLargeFile())
	}

	if err := ctx.ReplaceActiveText("package replaced\n"); err != nil {
		t.Fatalf("ReplaceActiveText failed: %v", err)
	}
	if ctx.ActiveText() != "package replaced\n" {
		t.Fatalf("ActiveText() after replace = %q", ctx.ActiveText())
	}

	// Read-only blocks ReplaceActiveText.
	state.readOnly[doc] = true
	if !ctx.IsReadOnly() || ctx.ActiveDocument().IsWritable() {
		t.Fatal("expected read-only document state")
	}
	if err := ctx.ReplaceActiveText("blocked"); err == nil {
		t.Fatal("expected ReplaceActiveText to fail on read-only document")
	}
	state.readOnly[doc] = false

	// Toast, Notice, ScratchTab, ExecuteCommand.
	ctx.ShowToast("hello toast")
	if state.toast.message != "hello toast" {
		t.Fatalf("ShowToast did not populate toast: %q", state.toast.message)
	}
	ctx.ShowNotice("hello notice")
	if state.notice != "hello notice" {
		t.Fatalf("ShowNotice did not populate notice: %q", state.notice)
	}
	ctx.OpenScratchTab("scratch.md", "# Title\n", ".md")
	if len(state.space.Documents) != 2 || state.space.Current().Name != "scratch.md" {
		t.Fatalf("OpenScratchTab failed: docs=%d active=%q", len(state.space.Documents), state.space.Current().Name)
	}
	if ctx.ExecuteCommand("   ") {
		t.Fatal("ExecuteCommand should reject blank command")
	}
	if !ctx.ExecuteCommand(cmdIDThemeNordicMist) {
		t.Fatal("ExecuteCommand(theme.nordic_mist) should return true")
	}
}

func TestWorkbenchDeclarativeGatesInModelCommands(t *testing.T) {
	state := newModel()
	reg := state.ensureWorkbench()

	mutRan := 0
	roSafeRan := 0
	noLargeRan := 0
	preserveIMERan := 0
	macroSafeRan := 0

	if err := reg.RegisterCommand(workbench.Command{
		ID:    "test.mutating",
		Label: "Test Mutating Action",
		Flags: workbench.MutatesText | workbench.RequiresWritable | workbench.CancelsIME | workbench.SupportsLargeFile,
		Run:   func(ctx workbench.CommandContext) { mutRan++; ctx.Invalidate() },
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterCommand(workbench.Command{
		ID:    "test.readonly_safe",
		Flags: workbench.CancelsIME | workbench.SupportsLargeFile | workbench.RestoresFocus,
		Run:   func(ctx workbench.CommandContext) { roSafeRan++; ctx.Invalidate() },
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterCommand(workbench.Command{
		ID:    "test.no_large",
		Flags: workbench.CancelsIME, // SupportsLargeFile intentionally omitted
		Run:   func(ctx workbench.CommandContext) { noLargeRan++; ctx.Invalidate() },
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterCommand(workbench.Command{
		ID:    "test.preserve_ime",
		Flags: workbench.SupportsLargeFile, // CancelsIME intentionally omitted
		Run:   func(ctx workbench.CommandContext) { preserveIMERan++ },
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterCommand(workbench.Command{
		ID:    "test.macro_safe",
		Flags: workbench.SupportsLargeFile | workbench.MacroSafe,
		Run:   func(ctx workbench.CommandContext) { macroSafeRan++ },
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Read-only gate via declarative RequiresWritable/MutatesText.
	doc := state.space.Current()
	state.readOnly[doc] = true
	state.command("test.mutating")
	if mutRan != 0 || state.notice != "Read-only document" || state.workbenchHost.lastGateStatus != workbench.GateReadOnly {
		t.Fatalf("read-only gate failed: mutRan=%d notice=%q gate=%v", mutRan, state.notice, state.workbenchHost.lastGateStatus)
	}
	if state.newCommandContext().ExecuteCommand("test.mutating") {
		t.Fatal("ExecuteCommand should return false when blocked by ReadOnly gate")
	}

	// Read-only safe command with RestoresFocus still executes and requests focus.
	state.focusViewRequested = false
	state.command("test.readonly_safe")
	if roSafeRan != 1 || !state.focusViewRequested {
		t.Fatalf("expected readonly_safe to run and restore focus: ran=%d focus=%v", roSafeRan, state.focusViewRequested)
	}
	state.readOnly[doc] = false

	// 2. MacroSafe gate during macro recording.
	state.macroRecording = true
	state.command("test.macro_safe")
	if macroSafeRan != 1 || !state.macroRecording {
		t.Fatalf("MacroSafe command should preserve macro recording: ran=%d recording=%v", macroSafeRan, state.macroRecording)
	}
	state.command("test.readonly_safe")
	if state.macroRecording {
		t.Fatal("non-MacroSafe command should cancel macro recording")
	}

	// 3. IME cancellation controlled declaratively by CancelsIME.
	if doc.Editor.EnableTentativeComposition() {
		if !doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionUpdate, Text: "ni"}) {
			t.Fatal("failed to start tentative IME composition")
		}
		state.compositionOwner.editor = doc.Editor
		state.command("test.preserve_ime")
		if preserveIMERan != 1 || !doc.Editor.CompositionActive() {
			t.Fatalf("command without CancelsIME should preserve IME: ran=%d active=%v", preserveIMERan, doc.Editor.CompositionActive())
		}
		state.command("test.readonly_safe")
		if doc.Editor.CompositionActive() {
			t.Fatal("command with CancelsIME should cancel live composition")
		}
	}

	// 4. Large-file gate controlled declaratively by SupportsLargeFile.
	tmpPath := filepath.Join(t.TempDir(), "big.log")
	if err := os.WriteFile(tmpPath, []byte("2026-12-08T10:00:00Z INFO hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	largeDoc, err := document.OpenLarge(tmpPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = largeDoc.LargeFile().Close() })
	state.space.Documents = append(state.space.Documents, largeDoc)
	state.space.Select(len(state.space.Documents) - 1)

	// Custom workbench command without SupportsLargeFile is blocked.
	state.notice = ""
	state.command("test.no_large")
	if noLargeRan != 0 || state.notice != document.ErrLargeFileReadOnly.Error() || state.workbenchHost.lastGateStatus != workbench.GateLargeFileUnsupported {
		t.Fatalf("large-file gate failed for test.no_large: ran=%d notice=%q gate=%v", noLargeRan, state.notice, state.workbenchHost.lastGateStatus)
	}

	// Core Rename... / doc.rename / File Read-Only Attribute alias blocked declaratively via SupportsLargeFile=false.
	for _, blocked := range []string{"Rename...", "doc.rename", "Read-Only Attribute in Windows", "File Read-Only Attribute"} {
		state.notice = ""
		state.command(blocked)
		if state.notice != document.ErrLargeFileReadOnly.Error() {
			t.Fatalf("expected large-file rejection for %q, got notice=%q", blocked, state.notice)
		}
	}

	// Workbench command WITH SupportsLargeFile succeeds on LargeFile.
	state.command(cmdIDLogMerge)
	if state.logMergeUI == nil || !state.logMergeUI.open {
		t.Fatal("expected log.merge (SupportsLargeFile) to open on LargeFile document")
	}
	state.closeLogMergeDialog()
}

func TestWorkbenchFixedCommandFlagsAndNDJSONTableFocus(t *testing.T) {
	state, driver := startDriver(t)
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	reg := state.ensureWorkbench()

	// 1. edit.undo_large_burst must enforce MutatesText | RequiresWritable on read-only regular docs.
	burstSpec, ok := reg.Spec("edit.undo_large_burst")
	if !ok || !burstSpec.Flags.HasAll(workbench.MutatesText|workbench.RequiresWritable|workbench.CancelsIME|workbench.SupportsLargeFile) {
		t.Fatalf("unexpected edit.undo_large_burst flags: %+v", burstSpec)
	}
	if !state.textMutation(undoLargeBurstCommand) {
		t.Fatal("expected textMutation(undoLargeBurstCommand) == true")
	}

	doc := state.space.Current()
	doc.Editor.ClearHistory()
	doc.Editor.Insert("protected line")
	if !doc.CanUndo() {
		t.Fatal("expected undo history on regular document")
	}
	state.readOnly[doc] = true
	state.notice = ""
	state.command(undoLargeBurstCommand)
	if doc.Editor.String() != "protected line" {
		t.Fatalf("read-only document mutated by %q: %q", undoLargeBurstCommand, doc.Editor.String())
	}
	if state.notice != "Read-only document" || state.workbenchHost.lastGateStatus != workbench.GateReadOnly {
		t.Fatalf("expected GateReadOnly for %q, got notice=%q status=%v", undoLargeBurstCommand, state.notice, state.workbenchHost.lastGateStatus)
	}
	state.readOnly[doc] = false
	state.command(undoLargeBurstCommand)
	if doc.Editor.String() != "" {
		t.Fatalf("writable document should undo via %q, got %q", undoLargeBurstCommand, doc.Editor.String())
	}

	// 2. edit.complete.function must enforce MutatesText | RequiresWritable and reject LargeFile.
	fnSpec, ok := reg.Spec("edit.complete.function")
	if !ok || !fnSpec.Flags.HasAll(workbench.MutatesText|workbench.RequiresWritable) || fnSpec.Flags.Has(workbench.SupportsLargeFile) {
		t.Fatalf("unexpected edit.complete.function flags: %+v", fnSpec)
	}
	if !state.textMutation(functionCompletionCommand) {
		t.Fatal("expected textMutation(functionCompletionCommand) == true")
	}
	state.languages[doc] = ".go"
	doc.Editor.Insert("app")
	state.readOnly[doc] = true
	state.notice = ""
	state.command(functionCompletionCommand)
	if state.wordCompletion != nil || state.notice != "Read-only document" || state.workbenchHost.lastGateStatus != workbench.GateReadOnly {
		t.Fatalf("expected GateReadOnly for %q, got popup=%+v notice=%q status=%v",
			functionCompletionCommand, state.wordCompletion, state.notice, state.workbenchHost.lastGateStatus)
	}
	state.readOnly[doc] = false

	tmpLarge := filepath.Join(t.TempDir(), "large.go")
	if err := os.WriteFile(tmpLarge, []byte("package main\nfunc main() { app }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	largeDoc, err := document.OpenLarge(tmpLarge)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = largeDoc.LargeFile().Close() })
	state.space.Documents = append(state.space.Documents, largeDoc)
	state.space.Select(len(state.space.Documents) - 1)
	state.notice = ""
	state.command(functionCompletionCommand)
	if state.notice != document.ErrLargeFileReadOnly.Error() || state.workbenchHost.lastGateStatus != workbench.GateLargeFileUnsupported {
		t.Fatalf("expected GateLargeFileUnsupported for %q on LargeFile, got notice=%q status=%v",
			functionCompletionCommand, state.notice, state.workbenchHost.lastGateStatus)
	}

	// 3. cmdIDNDJSONTable must use dialogFlags (no RestoresFocus) so frame 2 never steals focus from csvTableFilterID.
	ndjsonSpec, ok := reg.Spec(cmdIDNDJSONTable)
	if !ok || ndjsonSpec.Flags.Has(workbench.RestoresFocus) {
		t.Fatalf("cmdIDNDJSONTable must omit RestoresFocus, got flags=%v", ndjsonSpec.Flags)
	}
	ndDoc := state.space.NewDocument()
	ndDoc.Name = "events.ndjson"
	ndDoc.Editor.Insert("{\"id\":1,\"service\":\"auth\"}\n{\"id\":2,\"service\":\"billing\"}\n")
	state.showInActivePane(ndDoc)
	state.focusViewRequested, state.focusViewArmed = false, false

	state.command(cmdIDNDJSONTable)
	if !state.isCSVTableActive(ndDoc) {
		t.Fatal("expected cmdIDNDJSONTable to activate table view")
	}
	if state.focusViewRequested {
		t.Fatal("opening cmdIDNDJSONTable must not schedule editor RestoresFocus")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
		t.Fatalf("NDJSON table layout problems: %+v", problems)
	}
	clickID(t, driver, csvTableFilterID)
	for frame := 1; frame <= 3; frame++ {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if got := driver.Snapshot().Focused; got != csvTableFilterID {
			t.Fatalf("frame %d after focusing csvTableFilterID: focus stolen to %v", frame, got)
		}
	}
}

func TestShortcutReboundPrimaryYDispatchesOutsideEditorFocus(t *testing.T) {
	state, _ := startDriver(t)
	if err := state.shortcuts.Register(state.shortcutCatalog()); err != nil {
		t.Fatalf("Register catalog: %v", err)
	}

	nonEditorEvent := gfx.KeyEvent{
		Target:    resultsPaneID,
		Modifiers: primary(),
		Key:       gfx.KeyUnknown,
		Text:      "y",
	}

	// Default Primary+Y is Redo (nativeEditShortcut): outside editor focus it must pass through unhandled.
	if res := state.dispatchShortcut(nonEditorEvent); res.Handled {
		t.Fatalf("default Primary+Y (Redo) should pass through on non-editor target, got %+v", res)
	}

	// Rebind Primary+Y to a non-native global command ("New") and verify non-editor focus does NOT kill it.
	if err := state.shortcuts.ReplaceConflict("New", shortcuts.Chord{Modifiers: shortcuts.Primary, Key: "Y"}); err != nil {
		t.Fatalf("ReplaceConflict(New, Primary+Y): %v", err)
	}
	beforeDocs := len(state.space.Documents)
	res := state.dispatchShortcut(nonEditorEvent)
	if !res.Handled || len(state.space.Documents) != beforeDocs+1 {
		t.Fatalf("rebound Primary+Y -> New on non-editor target was suppressed: res=%+v docs=%d->%d",
			res, beforeDocs, len(state.space.Documents))
	}

	// Explicit unbinding (command == "") while original == "Redo" still passes through unhandled outside editor.
	if err := state.shortcuts.Set("New", shortcuts.Chord{}); err != nil {
		t.Fatalf("clear New binding: %v", err)
	}
	// Restore Redo optional alias? Wait: clearing New frees Primary+Y so Redo optional alias reclaims it;
	// either way non-editor target must pass through unhandled.
	if res := state.dispatchShortcut(nonEditorEvent); res.Handled {
		t.Fatalf("freed Primary+Y on non-editor target should pass through, got %+v", res)
	}
}
