package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/preferences"
)

func enableTestRedaction(state *model, rules preferences.RedactionRules) {
	state.redaction = preferences.RedactionConfig{Enabled: true, Rules: rules}
}

func TestSmartRedactDisabledPerformsZeroScanAndRegistersNoEntries(t *testing.T) {
	state, driver := startDriver(t)
	doc := state.space.Current()
	doc.Editor.Insert("mail alice@example.com token abc123")
	doc.Editor.ClearHistory()

	if state.redaction.Enabled {
		t.Fatal("smart redaction must default to disabled")
	}
	scans := 0
	origDetect := detectSensitiveFn
	detectSensitiveFn = func(input string, rules document.RedactRules) (document.RedactResult, error) {
		scans++
		return origDetect(input, rules)
	}
	t.Cleanup(func() { detectSensitiveFn = origDetect })

	// Disabled: command does nothing and never scans.
	state.command(smartRedactCommand)
	state.command(copyRedactedCommand)
	if scans != 0 {
		t.Fatalf("disabled redaction scanned %d times, want 0", scans)
	}
	if doc.Editor.String() != "mail alice@example.com token abc123" {
		t.Fatalf("disabled redaction changed document: %q", doc.Editor.String())
	}

	// No menu, palette, or context-menu entries are registered while disabled.
	if slices.Contains(state.menuCommandsFor(menuIndexEdit), smartRedactCommand) {
		t.Fatal("disabled redaction registered Edit menu entry")
	}
	specCommands, _ := collectMenuSpecCommands(state.buildUnifiedMenuSpec(menuTargetInWindow))
	if specCommands[smartRedactCommand] {
		t.Fatal("disabled redaction registered unified menu entry")
	}
	state.openCommandPalette("", editorID)
	for _, entry := range state.commandPalette.commandEntries {
		if entry.command == smartRedactCommand || entry.command == copyRedactedCommand {
			t.Fatalf("disabled redaction registered palette entry %q", entry.command)
		}
	}
	state.closeCommandPalette()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	if _, ok := contextMenuHit(driver, "Copy Redacted Text"); ok {
		t.Fatal("disabled redaction registered context menu entry")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
}

func TestSmartRedactPreferencesToggleEnablesMenuPaletteAndContextEntries(t *testing.T) {
	dir := t.TempDir()
	state := newStartupModel(nil, filepath.Join(dir, "session.json"))
	state.preferencesPath = filepath.Join(dir, "settings.json")
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	state.command("Preferences...")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, preferencesRedactionID)
	if state.preferencesPage != preferencesRedactionPage {
		t.Fatalf("redaction nav page = %d, want %d", state.preferencesPage, preferencesRedactionPage)
	}
	clickID(t, driver, preferencesRedactionEnabledID)
	if !state.redaction.Enabled {
		t.Fatal("enable toggle did not enable smart redaction")
	}
	clickID(t, driver, preferencesRedactionRuleScope.At(2)) // IP
	clickID(t, driver, preferencesRedactionRuleScope.At(3)) // Email
	clickID(t, driver, preferencesRedactionRuleScope.At(4)) // Phone
	if !state.redaction.Rules.IP || !state.redaction.Rules.Email || !state.redaction.Rules.Phone {
		t.Fatalf("rule toggles = %+v", state.redaction.Rules)
	}
	clickID(t, driver, preferencesCloseID)
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || !stored.Redaction.Enabled || !stored.Redaction.Rules.Email || !stored.Redaction.Rules.IP || !stored.Redaction.Rules.Phone {
		t.Fatalf("persisted redaction = %+v, %v", stored.Redaction, err)
	}

	if !slices.Contains(state.menuCommandsFor(menuIndexEdit), smartRedactCommand) {
		t.Fatal("enabled redaction missing Edit menu entry")
	}
	specCommands, _ := collectMenuSpecCommands(state.buildUnifiedMenuSpec(menuTargetInWindow))
	if !specCommands[smartRedactCommand] {
		t.Fatal("enabled redaction missing unified menu entry")
	}
	state.openCommandPalette("", editorID)
	foundPalette := false
	for _, entry := range state.commandPalette.commandEntries {
		if entry.command == smartRedactCommand {
			foundPalette = true
		}
	}
	state.closeCommandPalette()
	if !foundPalette {
		t.Fatal("enabled redaction missing command palette entry")
	}
	doc := state.space.Current()
	doc.Editor.Insert("user@example.com")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickEditor(t, driver, editorID)
	if hit, ok := contextMenuHit(driver, "Copy Redacted Text"); !ok || hit.Disabled {
		t.Fatalf("enabled redaction missing context menu copy item: %+v", hit)
	}
}

func TestSmartRedactCopyRedactedDoesNotTouchReadOnlyDocumentOrUndo(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.txt")
	original := "authorization: Bearer abcDEF123456 and mail alice@example.com"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	state := newStartupModel([]string{path}, filepath.Join(dir, "session.json"))
	state.preferencesPath = filepath.Join(dir, "settings.json")
	enableTestRedaction(state, preferences.RedactionRules{BearerJWT: true, Email: true})
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()
	if err := session.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	doc := state.space.Current()
	doc.Editor.ClearHistory()
	selection := text.Range{Start: 0, End: doc.Editor.RuneCount()}
	doc.Editor.SetSelection(selection)
	state.readOnly[doc] = true
	if doc.Dirty() || doc.Editor.CanUndo() {
		t.Fatal("fixture should be clean with empty undo history")
	}
	driver.SetClipboard("previous")

	rightClickEditor(t, driver, editorID)
	clickContextMenu(t, driver, "Copy Redacted Text")

	clip := driver.Clipboard()
	if clip == original || strings.Contains(clip, "abcDEF123456") || strings.Contains(clip, "alice@example.com") {
		t.Fatalf("clipboard was not redacted: %q", clip)
	}
	if !strings.Contains(clip, "████") {
		t.Fatalf("clipboard missing mask: %q", clip)
	}
	if doc.Editor.String() != original {
		t.Fatalf("copy redacted modified document: %q", doc.Editor.String())
	}
	if doc.Editor.Selection() != selection {
		t.Fatalf("copy redacted changed selection: %v -> %v", selection, doc.Editor.Selection())
	}
	if doc.Dirty() || doc.Editor.CanUndo() {
		t.Fatalf("copy redacted changed dirty=%v undo=%v", doc.Dirty(), doc.Editor.CanUndo())
	}
	if state.notice == "" || strings.Contains(state.notice, "abcDEF123456") || strings.Contains(state.notice, "alice@example.com") {
		t.Fatalf("copy redacted notice leaked secret or empty: %q", state.notice)
	}

	// Direct command dispatch also preserves macro recording.
	state.macroRecording = true
	state.command(copyRedactedCommand)
	if !state.macroRecording {
		t.Fatal("copy redacted canceled macro recording")
	}
	state.macroRecording = false
}

func TestSmartRedactOneClickSelectionUndoCountsAndStaleRejection(t *testing.T) {
	state, _ := startDriver(t)
	enableTestRedaction(state, preferences.RedactionRules{Email: true, IP: true})
	doc := state.space.Current()
	original := "猫 alice@example.com 10.0.0.1 尾 bob@example.com"
	doc.Editor.Insert(original)
	doc.Editor.ClearHistory()

	state.command(smartRedactCommand)
	got := doc.Editor.String()
	if strings.Contains(got, "alice@example.com") || strings.Contains(got, "10.0.0.1") || strings.Contains(got, "bob@example.com") {
		t.Fatalf("one-click redaction leaked secrets: %q", got)
	}
	if !strings.HasPrefix(got, "猫 ") || !strings.Contains(got, " 尾 ") {
		t.Fatalf("one-click redaction damaged CJK context: %q", got)
	}
	toast := state.toast.message
	if strings.Contains(toast, "alice@example.com") || strings.Contains(toast, "10.0.0.1") || strings.Contains(toast, "bob@example.com") {
		t.Fatalf("toast leaked secret: %q", toast)
	}
	if !strings.Contains(toast, "email: 2") || !strings.Contains(toast, "IP: 1") {
		t.Fatalf("toast counts = %q, want email: 2 and IP: 1", toast)
	}
	if !doc.Editor.Undo() || doc.Editor.String() != original || doc.Editor.CanUndo() {
		t.Fatalf("one-click redaction was not a single undo step: %q", doc.Editor.String())
	}

	// Selection-only redaction leaves text outside the selection intact.
	doc.Editor.Insert("x")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 0})
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	doc.Editor.Insert(original)
	doc.Editor.ClearHistory()
	firstEmailStart := strings.Index(original, "alice@example.com")
	firstEmailEnd := firstEmailStart + len("alice@example.com")
	startRunes := len([]rune(original[:firstEmailStart]))
	endRunes := len([]rune(original[:firstEmailEnd]))
	doc.Editor.SetSelection(text.Range{Start: startRunes, End: endRunes})
	state.command(smartRedactCommand)
	got = doc.Editor.String()
	if strings.Contains(got, "alice@example.com") || !strings.Contains(got, "bob@example.com") || !strings.Contains(got, "10.0.0.1") {
		t.Fatalf("selection redaction scope wrong: %q", got)
	}

	// Read-only guard.
	state.readOnly[doc] = true
	before := doc.Editor.String()
	state.command(smartRedactCommand)
	if doc.Editor.String() != before || state.notice != "Read-only document" {
		t.Fatalf("read-only guard failed: notice=%q", state.notice)
	}
	delete(state.readOnly, doc)

	// Stale revision rejection: mutate document while detection is in flight.
	origDetect := detectSensitiveFn
	detectSensitiveFn = func(input string, rules document.RedactRules) (document.RedactResult, error) {
		res, err := origDetect(input, rules)
		doc.Editor.Insert("late-edit ")
		return res, err
	}
	t.Cleanup(func() { detectSensitiveFn = origDetect })
	doc.Editor.SetSelection(text.Range{Start: 0, End: 0})
	doc.Editor.Insert("mail alice@example.com ")
	doc.Editor.ClearHistory()
	state.command(smartRedactCommand)
	detectSensitiveFn = origDetect
	if strings.Contains(state.notice, "Redacted") {
		t.Fatalf("stale result was applied: notice=%q", state.notice)
	}
	if !strings.Contains(doc.Editor.String(), "alice@example.com") || !strings.Contains(doc.Editor.String(), "late-edit ") {
		t.Fatalf("stale result mutated document: %q", doc.Editor.String())
	}
	if !strings.Contains(state.notice, "Document changed") {
		t.Fatalf("stale rejection notice = %q", state.notice)
	}
}

func TestPipelineRedactStageFollowsPreferencesInPanel(t *testing.T) {
	state := newModel()
	doc := state.space.Current()
	doc.Editor.Insert("contact alice@example.com host 10.0.0.5\n")
	ui := state.ensurePipelineUI()
	ui.open = true
	ui.query = text.NewEditor("redact")
	state.activeBottomDock = "pipeline"

	state.syncPipelinePreviewNow(doc)
	if ui.errText == "" || !strings.Contains(ui.errText, "enabled") {
		t.Fatalf("disabled pipeline redact error = %q", ui.errText)
	}

	enableTestRedaction(state, preferences.RedactionRules{Email: true, IP: true})
	state.syncPipelinePreviewNow(doc)
	if ui.errText != "" {
		t.Fatalf("enabled pipeline redact error = %q", ui.errText)
	}
	if strings.Contains(ui.result.Output, "alice@example.com") || strings.Contains(ui.result.Output, "10.0.0.5") {
		t.Fatalf("pipeline redact leaked secrets: %q", ui.result.Output)
	}

	enableTestRedaction(state, preferences.RedactionRules{})
	state.syncPipelinePreviewNow(doc)
	if ui.errText == "" || !strings.Contains(ui.errText, "at least one") {
		t.Fatalf("no-rule pipeline redact error = %q", ui.errText)
	}
}

func TestSmartRedactQuotedCredentialFieldsCopyAndOneClickFullOutput(t *testing.T) {
	state, _ := startDriver(t)
	enableTestRedaction(state, preferences.RedactionRules{CredentialAssignments: true})
	doc := state.space.Current()
	input := `{"api_key":"demo-value"}` + "\n" + `api_key="demo\"tail"` + "\n"
	want := `{"api_key":` + strings.Repeat("█", len(`"demo-value"`)) + "}\n" +
		`api_key=` + strings.Repeat("█", len(`"demo\"tail"`)) + "\n"
	doc.Editor.Insert(input)
	doc.Editor.ClearHistory()

	var clipboard string
	origWrite := writeRedactedClipboard
	writeRedactedClipboard = func(value string) error {
		clipboard = value
		return nil
	}
	t.Cleanup(func() { writeRedactedClipboard = origWrite })

	state.command(copyRedactedCommand)
	if clipboard != want {
		t.Fatalf("copy redacted clipboard = %q, want %q", clipboard, want)
	}
	if doc.Editor.String() != input {
		t.Fatalf("copy redacted modified the document: %q", doc.Editor.String())
	}

	state.command(smartRedactCommand)
	if got := doc.Editor.String(); got != want {
		t.Fatalf("one-click redacted document = %q, want %q", got, want)
	}
}
