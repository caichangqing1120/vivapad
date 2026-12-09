package preferences

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGeneralSettingsMigrationAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"version":2,"font_size":17,"sub_font_size":15,"tab_width":8,"indent_mode":"tabs","wrap":true,"theme":"modern-dark"}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if state.Language != "system" || state.UITextSize != "medium" || state.HeaderLayout != "" || state.ShowTabNumbers || !state.RestorePreviousSession || state.RestoreUnsavedChanges || state.RestoreTemporaryFiles || state.AutoCheckUpdates || state.AutoUpdate || state.UpdateChannel != "" || state.FontSize != 17 || state.SubFontSize != 15 || !state.Wrap || state.Theme != ModernDark {
		t.Fatalf("unexpected migration: %+v", state)
	}
	state.Language, state.UITextSize, state.ShowTabNumbers, state.AutoCheckUpdates = "zh-CN", "large", true, true
	state.RestorePreviousSession, state.RestoreUnsavedChanges, state.RestoreTemporaryFiles = true, true, true
	state.AutoUpdate = true
	state.UpdateChannel = "beta"
	if err := Save(path, state); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Language != "zh-CN" || got.UITextSize != "large" || !got.ShowTabNumbers || !got.RestorePreviousSession || !got.RestoreUnsavedChanges || !got.RestoreTemporaryFiles || !got.AutoCheckUpdates || !got.AutoUpdate || got.UpdateChannel != "beta" || got.FontSize != 17 {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	state.RestorePreviousSession = false
	if err := Save(path, state); err == nil {
		t.Fatal("saved session sub-options with restore previous session disabled")
	}
	state.RestoreUnsavedChanges, state.RestoreTemporaryFiles = false, false
	if err := Save(path, state); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got.RestorePreviousSession || got.RestoreUnsavedChanges || got.RestoreTemporaryFiles {
		t.Fatalf("disabled session round trip = %+v, %v", got, err)
	}
	state.Language = "unknown"
	if err := Save(path, state); err == nil {
		t.Fatal("saved an invalid language")
	}
	state.Language, state.UpdateChannel = "en", "untrusted"
	if err := Save(path, state); err == nil {
		t.Fatal("saved an invalid update channel")
	}
	state.UpdateChannel = "stable"
	for _, validSource := range []string{"", "github", "cnb"} {
		state.UpdateSource = validSource
		if err := Save(path, state); err != nil {
			t.Fatalf("Save(UpdateSource=%q) failed: %v", validSource, err)
		}
		if loaded, err := Load(path); err != nil || loaded.UpdateSource != validSource {
			t.Fatalf("Load(UpdateSource=%q) = %+v, %v", validSource, loaded, err)
		}
	}
	state.UpdateSource = "untrusted-mirror"
	if err := Save(path, state); err == nil {
		t.Fatal("saved an invalid update source")
	}
	state.UpdateSource = "github"
	if def := Default(); def.HeaderLayout != "" {
		t.Fatalf("Default().HeaderLayout = %q, want empty", def.HeaderLayout)
	}
	for _, validLayout := range []string{"", "compact", "minimal"} {
		state.HeaderLayout = validLayout
		if err := Save(path, state); err != nil {
			t.Fatalf("Save(HeaderLayout=%q) failed: %v", validLayout, err)
		}
		if loaded, err := Load(path); err != nil || loaded.HeaderLayout != validLayout {
			t.Fatalf("Load(HeaderLayout=%q) = %+v, %v", validLayout, loaded, err)
		}
	}
	state.HeaderLayout = "legacy-four-layer"
	if err := Save(path, state); err == nil {
		t.Fatal("saved an invalid header layout")
	}
}
