package preferences

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func writeSettingsJSONWithUnknown(t *testing.T, path string) {
	t.Helper()
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]json.RawMessage
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	disk["future_flag"] = json.RawMessage(`{"nested":true}`)
	disk["future_scalar"] = json.RawMessage(`7`)
	encoded, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertUnknownFields(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]json.RawMessage
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if string(disk["future_flag"]) == "" || string(disk["future_scalar"]) == "" {
		t.Fatalf("unknown fields dropped: %s", raw)
	}
}

func TestSaveLeavesNoLockFileInSyncDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "iCloud", "VivaPad")
	path := filepath.Join(dir, "settings.json")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	base, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.Wrap = true
	if err := SaveMerged(path, base, current); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".lock") {
			t.Fatalf("lock file left in sync directory: %s", entry.Name())
		}
	}
}

func TestUnknownFieldsSurviveSaveAndMergedSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettingsJSONWithUnknown(t, path)
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Wrap = true
	if err := Save(path, loaded); err != nil {
		t.Fatal(err)
	}
	assertUnknownFields(t, path)

	base, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.ShowEOL = true
	if err := SaveMerged(path, base, current); err != nil {
		t.Fatal(err)
	}
	assertUnknownFields(t, path)
	reloaded, err := Load(path)
	if err != nil || !reloaded.Wrap || !reloaded.ShowEOL {
		t.Fatalf("merged reload = %+v, %v", reloaded, err)
	}
}

func TestFutureVersionIsRejectedWithoutOverwriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	future := `{"version":99,"font_size":13,"future":"keep-me"}`
	if err := os.WriteFile(path, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("future version loaded")
	}
	if err := Save(path, Default()); err == nil {
		t.Fatal("future version overwritten by Save")
	}
	if err := SaveMerged(path, Default(), Default()); err == nil {
		t.Fatal("future version overwritten by SaveMerged")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != future {
		t.Fatalf("future settings changed: %q, %v", raw, err)
	}
}

func TestSaveWritesIndentedStableJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	state := Default()
	state.Theme = ModernDark
	state.Wrap = true
	if err := Save(path, state); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "\n  \"version\": 13") || !strings.Contains(text, "\n  \"theme\": \"modern-dark\"") {
		t.Fatalf("settings are not indented for diffs: %s", text)
	}
	if !json.Valid(raw) {
		t.Fatalf("settings are not valid JSON: %s", text)
	}
}

func TestSaveAcceptsSymlinkedSyncDirectoryWithoutChmod(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	target := t.TempDir()
	if err := os.Chmod(target, 0755); err != nil {
		t.Fatal(err)
	}
	linkParent := t.TempDir()
	link := filepath.Join(linkParent, "icloud-sync")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	path := filepath.Join(link, "settings.json")
	state := Default()
	state.Wrap = true
	if err := Save(path, state); err != nil {
		t.Fatalf("Save through symlinked directory: %v", err)
	}
	info, err := os.Stat(filepath.Join(target, "settings.json"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("settings not written to sync target: %v", err)
	}
	dirInfo, err := os.Stat(target)
	if err != nil || dirInfo.Mode().Perm() != 0755 {
		t.Fatalf("sync target directory mode changed: %+v, %v", dirInfo, err)
	}
	loaded, err := Load(path)
	if err != nil || !loaded.Wrap {
		t.Fatalf("Load through symlink = %+v, %v", loaded, err)
	}
	// A symlinked settings file itself is still rejected.
	fileLink := filepath.Join(linkParent, "linked-settings.json")
	if err := os.Symlink(filepath.Join(target, "settings.json"), fileLink); err == nil {
		if _, err := Load(fileLink); err == nil {
			t.Fatal("symlinked settings file accepted")
		}
	}
}

func applySettingsField(state *State, field string) {
	switch field {
	case "wrap":
		state.Wrap = true
	case "show_whitespace":
		state.ShowWhitespace = true
	case "show_eol":
		state.ShowEOL = true
	case "show_controls":
		state.ShowControls = false
	case "auto_indent":
		state.AutoIndent = false
	case "auto_close":
		state.AutoClose = false
	}
}

func TestMultiProcessSettingFieldMerge(t *testing.T) {
	dir := os.Getenv("VIVAPAD_PREFS_DIR")
	if dir != "" {
		path := filepath.Join(dir, "settings.json")
		base, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		current := base
		applySettingsField(&current, os.Getenv("VIVAPAD_PREFS_FIELD"))
		if err := SaveMerged(path, base, current); err != nil {
			t.Fatal(err)
		}
		return
	}

	dir = t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	fields := []string{"wrap", "show_whitespace", "show_eol", "show_controls", "auto_indent", "auto_close"}
	var wg sync.WaitGroup
	errs := make(chan error, len(fields))
	for _, field := range fields {
		wg.Add(1)
		go func(field string) {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestMultiProcessSettingFieldMerge$")
			cmd.Env = append(os.Environ(),
				"VIVAPAD_PREFS_DIR="+dir,
				"VIVAPAD_PREFS_FIELD="+field,
			)
			if output, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Errorf("%s: %v: %s", field, err, output)
			}
		}(field)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	merged, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !merged.Wrap || !merged.ShowWhitespace || !merged.ShowEOL {
		t.Fatalf("enabled fields lost: %+v", merged)
	}
	if merged.ShowControls || merged.AutoIndent || merged.AutoClose {
		t.Fatalf("disabled fields lost: %+v", merged)
	}
}

func TestStabilitySettingsSizeAfterIndentation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	raw, err := json.Marshal(diskState{Version: version, State: Default()})
	if err != nil {
		t.Fatal(err)
	}
	raw = append([]byte("{\"future\":\""+strings.Repeat("Q", maxSize-len(raw)-100)+"\","), raw[1:]...)
	if e := os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Load(p)
	if e != nil {
		t.Fatal(e)
	}
	base := s
	s.Wrap = !s.Wrap
	if e = SaveMerged(p, base, s); e != nil {
		t.Fatal(e)
	}
	loaded, e := Load(p)
	if e != nil || loaded.Wrap != s.Wrap || len(loaded.extra["future"]) == 0 {
		t.Fatalf("settings unreadable: %v", e)
	}
	s.PipelineHistory = []string{strings.Repeat("X", 512)}
	if err := Save(p, s); err == nil {
		t.Fatal("oversized configuration accepted")
	}
	if _, err := Load(p); err != nil {
		t.Fatal("old configuration lost", err)
	}
}
