package shortcuts

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPlatformBindings(t *testing.T) {
	chord := Chord{Primary | Alt | Shift, "F8"}
	for platform, want := range map[string]string{"darwin": "⌥⇧⌘F8", "windows": "Ctrl+Alt+Shift+F8", "linux": "Ctrl+Alt+Shift+F8"} {
		if got := chord.Format(platform); got != want {
			t.Errorf("%s: %q, want %q", platform, got, want)
		}
	}
}

func TestMultiSelectionDefaultsDoNotConflict(t *testing.T) {
	registry, err := Load("", Defaults())
	if err != nil {
		t.Fatal(err)
	}
	for binding, want := range map[Chord]string{
		{Primary, "D"}: "Duplicate Line", {Primary | Shift, "D"}: "Multi-select Next",
		{Primary | Shift, "L"}: "Multi-select All", {Primary | Shift, "J"}: "Skip Current Multi-Select",
		{0, "Escape"}: "Exit Multi-Selection",
	} {
		if got := registry.Lookup(binding); got != want {
			t.Errorf("%+v: %q, want %q", binding, got, want)
		}
		if err := registry.Conflict(want, binding); err != nil {
			t.Error(err)
		}
	}
	if err := registry.Set("Undo Latest Multi-Select", Chord{0, "F9"}); err != nil {
		t.Fatal(err)
	}
}

func TestMultiSelectionDefaultsYieldToExistingBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shortcuts.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"bindings":{"New":{"modifiers":5,"key":"D"},"Open...":{"modifiers":1,"key":"J"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := Load(path, Defaults())
	if err != nil {
		t.Fatal(err)
	}
	binding := Chord{Primary | Shift, "D"}
	if registry.Lookup(binding) != "New" || registry.Lookup(Chord{Primary, "J"}) != "Open..." || !registry.Binding(MultiSelectNext).Empty() {
		t.Fatal("a new default displaced an existing shortcut")
	}
	if err := registry.Reset("New"); err != nil || registry.Lookup(binding) != MultiSelectNext {
		t.Fatalf("freeing the default did not restore it: %v", err)
	}
}

func TestPaletteDefaultsAndLegacyOverrides(t *testing.T) {
	registry, err := Load("", Defaults())
	if err != nil {
		t.Fatal(err)
	}
	for binding, command := range map[Chord]string{
		{Primary | Shift, "P"}: CommandPalette,
		{Primary, "P"}:         QuickSwitcher,
		{Primary | Alt, "P"}:   "Playback Macro",
	} {
		if got := registry.Lookup(binding); got != command || registry.Binding(command) != binding {
			t.Fatalf("binding %+v = %q; want %q", binding, got, command)
		}
	}
	path := filepath.Join(t.TempDir(), "shortcuts.json")
	if err := save(path, map[string]Chord{"Playback Macro": {Primary | Shift, "P"}, "New": {Primary, "P"}}); err != nil {
		t.Fatal(err)
	}
	registry, err = Load(path, Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if registry.Lookup(Chord{Primary | Shift, "P"}) != "Playback Macro" || registry.Lookup(Chord{Primary, "P"}) != "New" {
		t.Fatal("the new defaults displaced a saved binding")
	}
	for _, command := range []string{CommandPalette, QuickSwitcher} {
		if !registry.Binding(command).Empty() {
			t.Fatalf("%s should be unassigned when its default chord is taken", command)
		}
	}
	remap := Chord{0, "F9"}
	if err := registry.Set(CommandPalette, remap); err != nil || registry.Lookup(remap) != CommandPalette {
		t.Fatalf("palette could not be remapped: %v", err)
	}
}

func TestOverrideConflictPersistenceAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "shortcuts.json")
	catalog := append(Defaults(), Command{ID: "macro:Build", Name: "Macro: Build"})
	registry, err := Load(path, catalog)
	if err != nil {
		t.Fatal(err)
	}
	binding := Chord{Primary, "N"}
	var conflict *ConflictError
	if err := registry.Set("macro:Build", binding); !errors.As(err, &conflict) || conflict.Command != "New" {
		t.Fatalf("expected New conflict, got %v", err)
	}
	if err := registry.Set("New", Chord{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Set("macro:Build", binding); err != nil {
		t.Fatal(err)
	}
	registry, err = Load(path, catalog)
	if err != nil || registry.Lookup(binding) != "macro:Build" || !registry.Binding("New").Empty() {
		t.Fatalf("override did not survive reopen: %v", err)
	}
	if err := registry.Reset("New"); !errors.As(err, &conflict) || conflict.Command != "Macro: Build" {
		t.Fatalf("reset must not overwrite a binding: %v", err)
	}
	if err := registry.ResetAll(); err != nil {
		t.Fatal(err)
	}
	registry, err = Load(path, catalog)
	if err != nil || registry.Lookup(binding) != "New" {
		t.Fatalf("reset not persisted: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("shortcut file permissions: %v", info.Mode())
	}
}

func TestBadStorageReturnsDefaults(t *testing.T) {
	for _, contents := range []string{`{`, `{"version":99}`, `{"version":1,"bindings":{"New":{"key":"bogus"}}}`, `{"version":1,"bindings":{"New":{"modifiers":1,"key":"S"}}}`} {
		path := filepath.Join(t.TempDir(), "shortcuts.json")
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		registry, err := Load(path, Defaults())
		if err == nil || registry.Lookup(Chord{Primary, "N"}) != "New" {
			t.Fatalf("bad storage %s did not fall back: %v", contents, err)
		}
	}
}

func TestFailedWriteLeavesBindingsUnchanged(t *testing.T) {
	path := t.TempDir()
	registry, err := Load(path, Defaults())
	if err == nil {
		t.Fatal("directory cannot be loaded as a file")
	}
	if err := registry.Set("New", Chord{Primary, "J"}); err == nil || registry.Binding("New") != (Chord{Primary, "N"}) {
		t.Fatalf("failed write changed active binding: %v", err)
	}
}

func TestNativeEditingChordsRemainReserved(t *testing.T) {
	registry, err := Load("", Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Set("Copy", Chord{}); err == nil {
		t.Fatal("native Copy must not appear unassigned")
	}
	var conflict *ConflictError
	if err := registry.Set("New", Chord{Primary, "C"}); !errors.As(err, &conflict) || conflict.Command != "Copy" {
		t.Fatalf("native Copy must conflict: %v", err)
	}
}

func TestSystemConflictDetectionPerPlatform(t *testing.T) {
	if sys, ok := SystemConflictFor("darwin", Chord{Primary, "H"}); !ok || sys.English == "" || sys.Chinese == "" {
		t.Fatalf("expected macOS Primary+H system conflict, got ok=%t sys=%+v", ok, sys)
	}
	if sys, ok := SystemConflictFor("windows", Chord{Alt, "F4"}); !ok || sys.English == "" || sys.Chinese == "" {
		t.Fatalf("expected Windows Alt+F4 system conflict, got ok=%t sys=%+v", ok, sys)
	}
	if sys, ok := SystemConflictFor("linux", Chord{Control | Alt, "T"}); !ok || sys.English == "" || sys.Chinese == "" {
		t.Fatalf("expected Linux Ctrl+Alt+T system conflict, got ok=%t sys=%+v", ok, sys)
	}
	if _, ok := SystemConflictFor("darwin", Chord{0, "F9"}); ok {
		t.Fatal("unexpected macOS system conflict for F9")
	}
}

func TestReservedTabShortcutsAndReplaceConflict(t *testing.T) {
	registry, err := Load("", Defaults())
	if err != nil {
		t.Fatal(err)
	}
	var conflict *ConflictError
	if err := registry.Conflict("New", Chord{Primary, "1"}); !errors.As(err, &conflict) || conflict.CommandID != "" || !strings.Contains(conflict.Command, "Tab 1") {
		t.Fatalf("expected built-in Tab 1 conflict, got %v", err)
	}
	if err := registry.ReplaceConflict("New", Chord{Primary, "1"}); !errors.As(err, &conflict) {
		t.Fatalf("ReplaceConflict must reject built-in Tab 1 chord, got %v", err)
	}
	if err := registry.ReplaceConflict("New", Chord{Primary, "C"}); err == nil {
		t.Fatal("ReplaceConflict must reject fixed native Copy chord")
	}
	if err := registry.ReplaceConflict("New", Chord{Primary, "S"}); err != nil {
		t.Fatalf("ReplaceConflict failed on non-fixed Save chord: %v", err)
	}
	if got := registry.Lookup(Chord{Primary, "S"}); got != "New" {
		t.Fatalf("expected Primary+S to belong to New, got %q", got)
	}
	if !registry.Binding("Save").Empty() {
		t.Fatalf("expected Save binding to be cleared after override, got %+v", registry.Binding("Save"))
	}
}

func TestLegacyReadOnlyCommandIDMigration(t *testing.T) {
	catalog := append(Defaults(), Command{ID: "Read-Only on Current Document", Name: "Read-Only on Current Document"})
	customChord := Chord{Primary | Alt, "O"}

	// 1. Legacy "Read-Only in Notepad++" in shortcuts.json migrates seamlessly on Load.
	path := filepath.Join(t.TempDir(), "shortcuts.json")
	raw := `{"version":1,"bindings":{"Read-Only in Notepad++":{"modifiers":3,"key":"O"}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := Load(path, catalog)
	if err != nil {
		t.Fatalf("Load legacy shortcuts.json: %v", err)
	}
	if got := reg.Binding("Read-Only on Current Document"); got != customChord {
		t.Fatalf("migrated Binding(Read-Only on Current Document) = %+v, want %+v", got, customChord)
	}
	if owner := reg.Lookup(customChord); owner != "Read-Only on Current Document" {
		t.Fatalf("migrated Lookup(%+v) = %q, want Read-Only on Current Document", customChord, owner)
	}
	overrides := reg.Overrides()
	if _, legacyPresent := overrides["Read-Only in Notepad++"]; legacyPresent {
		t.Fatalf("legacy ID still present in overrides: %+v", overrides)
	}

	// 1b. Two-phase Load(Defaults()) followed by Register(menuCatalog) also activates migrated binding.
	twoPhaseReg, err := Load(path, Defaults())
	if err != nil {
		t.Fatalf("two-phase Load: %v", err)
	}
	if err := twoPhaseReg.Register([]Command{{ID: "Read-Only on Current Document"}}); err != nil {
		t.Fatalf("two-phase Register: %v", err)
	}
	if got := twoPhaseReg.Binding("Read-Only on Current Document"); got != customChord {
		t.Fatalf("two-phase migrated Binding = %+v, want %+v", got, customChord)
	}

	// 2. If both old and new IDs exist in storage, new ID wins without conflict.
	bothPath := filepath.Join(t.TempDir(), "shortcuts-both.json")
	bothRaw := `{"version":1,"bindings":{"Read-Only in Notepad++":{"modifiers":3,"key":"O"},"Read-Only on Current Document":{"modifiers":3,"key":"M"}}}`
	if err := os.WriteFile(bothPath, []byte(bothRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	bothReg, err := Load(bothPath, catalog)
	if err != nil {
		t.Fatalf("Load with both legacy and modern IDs: %v", err)
	}
	if got := bothReg.Binding("Read-Only on Current Document"); got != (Chord{Primary | Alt, "M"}) {
		t.Fatalf("expected modern ID binding Primary+Alt+M to take precedence, got %+v", got)
	}

	// 3. ReplaceOverrides (share-pack / backup import) also migrates legacy ID without mutating caller map.
	imported := map[string]Chord{"Read-Only in Notepad++": {Primary | Shift, "M"}}
	if err := reg.ReplaceOverrides(imported); err != nil {
		t.Fatalf("ReplaceOverrides with legacy ID: %v", err)
	}
	if _, stillHasOld := imported["Read-Only in Notepad++"]; !stillHasOld {
		t.Fatal("ReplaceOverrides mutated caller map")
	}
	if got := reg.Binding("Read-Only on Current Document"); got != (Chord{Primary | Shift, "M"}) {
		t.Fatalf("ReplaceOverrides migrated binding = %+v, want Primary+Shift+M", got)
	}
}

func TestDeterministicOptionalDefaultsAndAliasesOrder(t *testing.T) {
	sharedOptVsAlias := Chord{Primary, "Y"}
	sharedTwoOptDefaults := Chord{Primary | Alt, "M"}
	sharedTwoOptAliases := Chord{Primary | Alt, "K"}

	// Intentionally place AAA_Alias lexicographically before ZZZ_OptDefault to prove
	// Pass 2 (OptionalDefault) always runs before Pass 3 (OptionalAliases), and within
	// each pass sorted command IDs deterministically break ties across map iterations.
	catalog := []Command{
		{ID: "AAA_Alias", OptionalAliases: []Chord{sharedOptVsAlias}},
		{ID: "ZZZ_OptDefault", Default: sharedOptVsAlias, OptionalDefault: true},
		{ID: "OptDef_B", Default: sharedTwoOptDefaults, OptionalDefault: true},
		{ID: "OptDef_A", Default: sharedTwoOptDefaults, OptionalDefault: true},
		{ID: "Alias_B", Default: Chord{Primary, "1"}, OptionalAliases: []Chord{sharedTwoOptAliases}},
		{ID: "Alias_A", Default: Chord{Primary, "2"}, OptionalAliases: []Chord{sharedTwoOptAliases}},
	}

	for iter := 0; iter < 64; iter++ {
		reg, err := Load("", catalog)
		if err != nil {
			t.Fatalf("iter %d Load failed: %v", iter, err)
		}
		if got := reg.Lookup(sharedOptVsAlias); got != "ZZZ_OptDefault" {
			t.Fatalf("iter %d: OptionalDefault must win over OptionalAliases regardless of ID order, got %q", iter, got)
		}
		if got := reg.Lookup(sharedTwoOptDefaults); got != "OptDef_A" {
			t.Fatalf("iter %d: lexicographically earlier OptionalDefault must win deterministically, got %q", iter, got)
		}
		if got := reg.Lookup(sharedTwoOptAliases); got != "Alias_A" {
			t.Fatalf("iter %d: lexicographically earlier OptionalAliases must win deterministically, got %q", iter, got)
		}
	}
}
