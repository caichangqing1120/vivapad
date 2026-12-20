package shortcuts

import (
	"path/filepath"
	"strings"
	"testing"
)

func fullPresetTestCatalog() []Command {
	catalog := Defaults()
	for _, id := range []string{"Word Wrap", "Split View"} {
		catalog = append(catalog, Command{ID: id, Name: id})
	}
	return catalog
}

func TestPresetsApplyWithoutErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shortcuts.json")
	reg, err := Load(path, fullPresetTestCatalog())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, p := range Presets() {
		for cmdID, chord := range p.Bindings {
			if en, _, reserved := ReservedBuiltinConflict(chord); reserved {
				t.Fatalf("preset %s binds %q to reserved built-in chord %+v (%s)", p.ID, cmdID, chord, en)
			}
		}
		applied, _, err := reg.ApplyPreset(p.ID)
		if err != nil {
			t.Fatalf("ApplyPreset(%s): %v", p.ID, err)
		}
		if p.ID != "notepad++" && applied != len(p.Bindings) {
			t.Fatalf("preset %s applied %d bindings, want %d (some binding was silently skipped)", p.ID, applied, len(p.Bindings))
		}
		for cmdID, want := range p.Bindings {
			if got := reg.Binding(cmdID); got != want {
				t.Fatalf("preset %s: Binding(%q) = %+v, want %+v", p.ID, cmdID, got, want)
			}
			if owner := reg.Lookup(want); owner != cmdID {
				t.Fatalf("preset %s: Lookup(%+v) = %q, want %q", p.ID, want, owner, cmdID)
			}
		}
	}
	if _, _, err := reg.ApplyPreset("vscode"); err != nil {
		t.Fatal(err)
	}
	if got := reg.Binding(MultiSelectNext); got != (Chord{Primary, "D"}) {
		t.Fatalf("vscode MultiSelectNext = %+v, want Primary+D", got)
	}
	if _, _, err := reg.ApplyPreset("notepad++"); err != nil {
		t.Fatal(err)
	}
	if got := reg.Binding("Duplicate Line"); got != (Chord{Primary, "D"}) {
		t.Fatalf("notepad++ Duplicate Line = %+v, want Primary+D", got)
	}
}

func TestJetBrainsPresetRebindsPrimaryYWithoutBreakingRedo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shortcuts.json")
	reg, err := Load(path, fullPresetTestCatalog())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Default bindings keep both Primary+Shift+Z and Primary+Y mapped to Redo.
	if got := reg.Lookup(Chord{Primary | Shift, "Z"}); got != "Redo" {
		t.Fatalf("default Primary+Shift+Z = %q, want Redo", got)
	}
	if got := reg.Lookup(Chord{Primary, "Y"}); got != "Redo" {
		t.Fatalf("default Primary+Y = %q, want Redo", got)
	}
	if !reg.IsFixed("Redo") {
		t.Fatal("Redo must remain Fixed so Primary+Shift+Z cannot be cleared or overridden")
	}

	// Applying JetBrains must assign Primary+Y to Delete Line while keeping Redo on Primary+Shift+Z.
	if _, cleared, err := reg.ApplyPreset("jetbrains"); err != nil {
		t.Fatalf("ApplyPreset(jetbrains): %v", err)
	} else {
		for _, id := range cleared {
			if id == "Redo" {
				t.Fatalf("Redo should not be reported as cleared: %v", cleared)
			}
		}
	}
	if got := reg.Binding("Delete Line"); got != (Chord{Primary, "Y"}) {
		t.Fatalf("jetbrains Delete Line = %+v, want Primary+Y", got)
	}
	if got := reg.Lookup(Chord{Primary, "Y"}); got != "Delete Line" {
		t.Fatalf("jetbrains Lookup(Primary+Y) = %q, want Delete Line", got)
	}
	if got := reg.Binding("Redo"); got != (Chord{Primary | Shift, "Z"}) {
		t.Fatalf("jetbrains Redo = %+v, want Primary+Shift+Z", got)
	}
	if got := reg.Lookup(Chord{Primary | Shift, "Z"}); got != "Redo" {
		t.Fatalf("jetbrains Lookup(Primary+Shift+Z) = %q, want Redo", got)
	}
	if err := reg.Set("Redo", Chord{}); err == nil {
		t.Fatal("Fixed Redo command must not be clearable")
	}
	if err := reg.ReplaceConflict("New", Chord{Primary | Shift, "Z"}); err == nil {
		t.Fatal("Fixed Redo Primary+Shift+Z chord must not be stealable")
	}

	// Switching back to Notepad++ restores Primary+Y as Redo optional alias.
	if _, _, err := reg.ApplyPreset("notepad++"); err != nil {
		t.Fatalf("ApplyPreset(notepad++): %v", err)
	}
	if got := reg.Lookup(Chord{Primary, "Y"}); got != "Redo" {
		t.Fatalf("restored default Primary+Y = %q, want Redo", got)
	}
	if got := reg.Lookup(Chord{Primary | Shift, "Z"}); got != "Redo" {
		t.Fatalf("restored default Primary+Shift+Z = %q, want Redo", got)
	}
}

func TestVSCodePresetGoToLineAndSplitViewNoReservedConflict(t *testing.T) {
	preset, ok := PresetByID("vscode")
	if !ok {
		t.Fatal("missing vscode preset")
	}
	if !strings.Contains(preset.DescriptionEN, "Primary+G") || !strings.Contains(preset.DescriptionZH, "Primary+G") {
		t.Fatalf("vscode description should mention Primary+G: EN=%q ZH=%q", preset.DescriptionEN, preset.DescriptionZH)
	}
	if got := preset.Bindings["Go to Line..."]; got != (Chord{Primary, "G"}) {
		t.Fatalf("vscode Go to Line... binding = %+v, want Primary+G to match description", got)
	}
	splitChord := preset.Bindings["Split View"]
	if splitChord == (Chord{Primary, "2"}) {
		t.Fatal("vscode Split View must not collide with built-in Primary+2 tab switch")
	}
	if en, _, reserved := ReservedBuiltinConflict(splitChord); reserved {
		t.Fatalf("vscode Split View chord %+v collides with built-in %q", splitChord, en)
	}

	reg, err := Load(filepath.Join(t.TempDir(), "shortcuts.json"), fullPresetTestCatalog())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, _, err := reg.ApplyPreset("vscode"); err != nil {
		t.Fatalf("ApplyPreset(vscode): %v", err)
	}
	if got := reg.Binding("Go to Line..."); got != (Chord{Primary, "G"}) {
		t.Fatalf("applied vscode Go to Line... = %+v, want Primary+G", got)
	}
	if got := reg.Binding("Split View"); got != splitChord || reg.Lookup(splitChord) != "Split View" {
		t.Fatalf("applied vscode Split View = %+v (lookup=%q), want %+v", got, reg.Lookup(splitChord), splitChord)
	}
	if owner := reg.Lookup(Chord{Primary, "2"}); owner != "" {
		t.Fatalf("Primary+2 must stay free for built-in tab switch, got %q", owner)
	}
}

func TestVSCodePresetTextPipelineShortcutNoConflict(t *testing.T) {
	preset, ok := PresetByID("vscode")
	if !ok {
		t.Fatal("missing vscode preset")
	}
	want := Chord{Primary | Shift, `\`}
	if got := preset.Bindings["Text Pipeline..."]; got != want {
		t.Fatalf("vscode Text Pipeline... binding = %+v, want %+v", got, want)
	}
	reg, err := Load(filepath.Join(t.TempDir(), "shortcuts.json"), fullPresetTestCatalog())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if conflicts := reg.DetectPresetConflicts(preset); len(conflicts) != 0 {
		t.Fatalf("vscode preset conflicts = %+v", conflicts)
	}
	if _, _, err := reg.ApplyPreset("vscode"); err != nil {
		t.Fatalf("ApplyPreset(vscode): %v", err)
	}
	if got := reg.Binding("Text Pipeline..."); got != want {
		t.Fatalf("applied vscode Text Pipeline... = %+v, want %+v", got, want)
	}
	if owner := reg.Lookup(Chord{Primary, `\`}); owner != "Split View" {
		t.Fatalf("Primary+\\ owner = %q, want Split View", owner)
	}
	if owner := reg.Lookup(want); owner != "Text Pipeline..." {
		t.Fatalf("Primary+Shift+\\ owner = %q, want Text Pipeline...", owner)
	}
}
