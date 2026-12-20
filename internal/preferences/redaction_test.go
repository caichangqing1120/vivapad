package preferences

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRedactionDefaultsDisabledAndRoundTrip(t *testing.T) {
	def := Default()
	if def.Redaction.Enabled {
		t.Fatal("smart redaction must default to disabled")
	}
	if !def.Redaction.Rules.BearerJWT || !def.Redaction.Rules.CredentialAssignments ||
		def.Redaction.Rules.IP || def.Redaction.Rules.Email || def.Redaction.Rules.Phone {
		t.Fatalf("default redaction rules = %+v", def.Redaction.Rules)
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	state := Default()
	state.Redaction = RedactionConfig{
		Enabled: true,
		Rules:   RedactionRules{BearerJWT: false, CredentialAssignments: true, IP: true, Email: true, Phone: true},
	}
	if err := Save(path, state); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"redaction": {`, `"enabled": true`, `"bearer_jwt": false`, `"credential_assignments": true`, `"ip": true`, `"email": true`, `"phone": true`} {
		if !contains(string(raw), want) {
			t.Fatalf("saved JSON missing %q: %s", want, raw)
		}
	}
	loaded, err := Load(path)
	if err != nil || loaded.Redaction != state.Redaction {
		t.Fatalf("redaction round trip = %+v, %v; want %+v", loaded.Redaction, err, state.Redaction)
	}
}

func TestRedactionLegacyMigrationDefaultsDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"version":12,"restore_previous_session":true,"admin_save_cache_minutes":10,"font_size":13,"sub_font_size":13,"tab_width":4,"line_numbers":true,"auto_indent":true,"auto_close":true,"indent_mode":"language","print_settings":{"line_numbers":true,"color_mode":1}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Redaction != DefaultRedaction() || loaded.Redaction.Enabled {
		t.Fatalf("v12 redaction migration = %+v, want %+v", loaded.Redaction, DefaultRedaction())
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
