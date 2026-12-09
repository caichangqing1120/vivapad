package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"vivapad/internal/logfilter"
	"vivapad/internal/sharepack"
	"vivapad/internal/snippets"
	"vivapad/internal/themeimport"
)

func TestSharePackImportPreservesDamagedConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		pack sharepack.Pack
	}{
		{"themes", "custom-themes.json", sharepack.Pack{Themes: []themeimport.Theme{{Name: "Team"}}}},
		{"rules", "log-rulesets.json", sharepack.Pack{LogRuleSets: []logfilter.RuleSet{{Name: "Team"}}}},
		{"snippets", "snippets.json", sharepack.Pack{Snippets: []snippets.Snippet{{Name: "Team", Prefix: "team"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			state := new(model)
			state.sessionPath = filepath.Join(dir, "session.json")
			path := filepath.Join(dir, tc.path)
			const original = `{"incomplete": "existing user data` // A partially written file must survive.
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			sum, err := state.applyImportedSharePack(tc.pack)
			raw, readErr := os.ReadFile(path)
			if err == nil || sum != (sharepack.Summary{}) || readErr != nil || string(raw) != original {
				t.Fatalf("import summary = %+v, err = %v, original bytes preserved = %t, read err = %v",
					sum, err, string(raw) == original, readErr)
			}
		})
	}
}

func TestSharePackImportReportsUnreadableSnippets(t *testing.T) {
	state := new(model)
	state.sessionPath = filepath.Join(t.TempDir(), "session.json")
	if err := os.Mkdir(state.snippetsStorePath(), 0700); err != nil {
		t.Fatal(err)
	}
	pack := sharepack.Pack{Snippets: []snippets.Snippet{{Name: "Team", Prefix: "team"}}}
	sum, err := state.applyImportedSharePack(pack)
	if err == nil || sum.Snippets != 0 {
		t.Fatalf("directory at snippets path: summary = %+v, err = %v", sum, err)
	}
}

func TestSharePackImportReportsOnlyPersistedCategories(t *testing.T) {
	state := new(model)
	state.sessionPath = filepath.Join(t.TempDir(), "session.json")
	state.ensureSnippetsUI()
	if err := os.Mkdir(state.snippetsStorePath()+".tmp", 0700); err != nil {
		t.Fatal(err)
	}
	pack := sharepack.Pack{
		Themes:      []themeimport.Theme{{Name: "Team"}},
		LogRuleSets: []logfilter.RuleSet{{Name: "Team"}},
		Snippets:    []snippets.Snippet{{Name: "Team", Prefix: "team", Body: "hello"}},
	}
	sum, err := state.applyImportedSharePack(pack)
	if err == nil || sum != (sharepack.Summary{Themes: 1, LogRuleSets: 1}) {
		t.Fatalf("import summary = %+v, err = %v, want themes and rules only with error", sum, err)
	}
	if len(state.customThemes) != 1 || len(state.savedLogRuleSets) != 1 ||
		slices.ContainsFunc(state.snippetsUI.items, func(s snippets.Snippet) bool { return s.Prefix == "team" }) {
		t.Fatal("in-memory collections must match persisted categories")
	}
}

func TestSharePackImportCreatesMissingSnippetsStoreAndRefreshesCache(t *testing.T) {
	state := new(model)
	state.sessionPath = filepath.Join(t.TempDir(), "session.json")
	state.ensureSnippetsUI()
	item := snippets.Snippet{Name: "Team", Prefix: "team", Body: "hello"}
	sum, err := state.applyImportedSharePack(sharepack.Pack{Snippets: []snippets.Snippet{item}})
	if err != nil || sum.Snippets != 1 {
		t.Fatalf("import summary = %+v, err = %v", sum, err)
	}
	items, err := snippets.Load(state.snippetsStorePath())
	if err != nil || !slices.Contains(items, item) || !slices.Contains(state.ensureSnippetsUI().items, item) {
		t.Fatalf("snippet absent from disk or the existing cache, load err = %v", err)
	}
}
