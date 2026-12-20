package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
)

func TestPreferencesP3CategoriesMatchSearchKeywords(t *testing.T) {
	wants := map[int][]string{
		preferencesRedactionPage: {"redact", "smart redaction", "privacy", "jwt", "脱敏", "隐私", "敏感"},
		preferencesStylesPage:    {"style", "token", "keyword", "comment", "配色", "样式", "关键字"},
		preferencesSyncPage:      {"sync", "folder", "share pack", "同步", "目录", "分享"},
	}
	cats := preferencesCategories()
	for page, queries := range wants {
		var cat preferencesCategory
		found := false
		for _, c := range cats {
			if c.page == page {
				cat, found = c, true
				break
			}
		}
		if !found {
			t.Fatalf("missing preferences category for page %d", page)
		}
		for _, q := range queries {
			if !cat.matches(q) {
				t.Errorf("page %d category did not match search query %q", page, q)
			}
		}
	}
	// P3 settings terms are also searchable from existing pages.
	for _, tc := range []struct {
		page  int
		query string
	}{
		{preferencesGeneralPage, "sync"},
		{preferencesGeneralPage, "同步"},
		{preferencesViewPage, "style"},
		{preferencesViewPage, "配色"},
	} {
		matched := false
		for _, cat := range cats {
			if cat.page == tc.page && cat.matches(tc.query) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("page %d did not match query %q", tc.page, tc.query)
		}
	}
}

func TestPreferencesP3PagesHeadlessLayoutAndPersistence(t *testing.T) {
	themes := []preferences.Theme{preferences.ClassicLight, preferences.ModernDark}
	sizes := [][2]int{{640, 400}, {720, 800}, {860, 640}, {1280, 800}}
	for _, theme := range themes {
		for _, lang := range []string{"en", "zh-CN"} {
			t.Run(fmt.Sprintf("%s/%s", theme, lang), func(t *testing.T) {
				dir := t.TempDir()
				state := newStartupModel(nil, filepath.Join(dir, "session.json"))
				state.preferencesPath = filepath.Join(dir, "settings.json")
				state.themeChoice = theme
				state.language = lang
				state.uiTextSize = "large"
				state.resolveInterfaceLanguage()
				session, err := headless.Open(newConfig(state), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				state.command("Preferences...")
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				for _, size := range sizes {
					if err := session.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					for _, pageID := range []gfx.ID{preferencesRedactionID, preferencesStylesID, preferencesSyncID} {
						clickID(t, driver, pageID)
						checkPreferencesLayout(t, driver, state.preferencesPage)
					}
				}
			})
		}
	}
}

func TestPreferencesP3PagesEditAndPersistRedactionStylesSync(t *testing.T) {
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

	// Redaction page: toggle enable + rules and persist.
	clickID(t, driver, preferencesRedactionID)
	clickID(t, driver, preferencesRedactionEnabledID)
	clickID(t, driver, preferencesRedactionRuleScope.At(3))
	clickID(t, driver, preferencesRedactionRuleScope.At(4))
	if !state.redaction.Enabled || !state.redaction.Rules.Email || !state.redaction.Rules.Phone {
		t.Fatalf("redaction toggles = %+v", state.redaction)
	}
	checkPreferencesLayout(t, driver, state.preferencesPage)

	// Styles page: edit a token color, verify live style + persistence, then reset.
	clickID(t, driver, preferencesStylesID)
	checkPreferencesLayout(t, driver, state.preferencesPage)
	clickID(t, driver, preferencesStyleColorScope.At(0))
	if err := driver.Type("#112233"); err != nil {
		t.Fatal(err)
	}
	if got := state.styles.For(state.concreteStyleTheme())[0]; got != "#112233" {
		t.Fatalf("style color after typing = %q, want #112233", got)
	}
	checkPreferencesLayout(t, driver, state.preferencesPage)
	clickID(t, driver, preferencesStyleResetID)
	if got := state.styles.For(state.concreteStyleTheme())[0]; got != "" {
		t.Fatalf("style color after reset = %q, want empty", got)
	}
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || !stored.Redaction.Enabled || !stored.Redaction.Rules.Email || !stored.Redaction.Rules.Phone {
		t.Fatalf("persisted settings = %+v, %v", stored.Redaction, err)
	}
	if got := stored.Styles.For(state.concreteStyleTheme())[0]; got != "" {
		t.Fatalf("persisted style color after reset = %q", got)
	}

	// Sync page: controls exist and reset reports status.
	clickID(t, driver, preferencesSyncID)
	checkPreferencesLayout(t, driver, state.preferencesPage)
	clickID(t, driver, preferencesSyncResetID)
	if state.preferencesNotice == "" {
		t.Fatal("sync reset produced no preferences notice")
	}

	// Search input narrows to P3 categories.
	state.preferencesPage = preferencesGeneralPage
	state.ensurePreferencesSearch()
	state.preferencesSearch = text.NewEditor("redact")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.preferencesPage != preferencesRedactionPage {
		t.Fatalf("search for redact selected page %d, want %d", state.preferencesPage, preferencesRedactionPage)
	}
	checkPreferencesLayout(t, driver, state.preferencesPage)
}
