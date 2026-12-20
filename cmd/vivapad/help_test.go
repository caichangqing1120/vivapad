package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/macro"
)

func TestDebugInfoUsesOnlyBuildAndPlatformFields(t *testing.T) {
	const revision = "1234567890abcdef1234567890abcdef12345678"
	info := &debug.BuildInfo{
		GoVersion: "go1.26.11",
		Path:      "/private/home/app",
		Main:      debug.Module{Path: "/private/module", Version: "v1.2.3"},
		Deps: []*debug.Module{{Path: "github.com/vivaui/viva", Version: "v0.6.5", Replace: &debug.Module{
			Path: "/private/viva", Version: "v0.6.5-0.20260101000000-123456789abc",
		}}},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: "true"},
			{Key: "-ldflags", Value: "should-stay-private"}, {Key: "vcs.time", Value: "2030-01-01"}},
	}
	want := "VivaPad\nBuild: v1.2.3\nRevision: " + revision + " (modified)\nPlatform: linux/arm64\nGo: go1.26.11\nViva: v0.6.5-0.20260101000000-123456789abc"
	if got := helpBuildDetails(info, "linux", "arm64").report(); got != want {
		t.Fatalf("debug report = %q, want %q", got, want)
	}
	info.Main.Version, info.GoVersion = "(devel)", "/private/toolchain"
	info.Settings[0].Value = "/private/not-a-revision"
	info.Deps[0].Replace.Version = ""
	got := helpBuildDetails(info, "darwin", "arm64").report()
	if strings.Contains(got, "private") || !strings.Contains(got, "Build: Development build") || !strings.Contains(got, "Viva: Local build") {
		t.Fatalf("unavailable metadata report = %q", got)
	}
}

func TestHelpDialogsCopyExplicitlyAndRestoreFocus(t *testing.T) {
	for _, layout := range []struct {
		label         string
		width, height int
		overflow      bool
	}{{"desktop", 1280, 800, false}, {"compact", 640, 400, true}} {
		t.Run(layout.label, func(t *testing.T) {
			state, driver := startDriver(t)
			doc := state.space.Current()
			doc.Editor.Insert("do not include this document")
			before, selection := doc.Editor.String(), doc.Editor.Selection()
			driver.SetClipboard("prior clipboard")
			if err := driver.Resize(layout.width, layout.height); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, editorID)
			openHelpMenu := func() {
				if slices.ContainsFunc(driver.Snapshot().Hits, func(hit gfx.Hit) bool { return hit.ID == menuScope.At(12) || hit.ID == winAppMenuButtonID }) {
					clickID(t, driver, menuScope.At(12))
					return
				}
				clickID(t, driver, menuOverflowID)
				clickID(t, driver, hiddenMenuScope.At(12))
			}
			openHelp := func(index int) {
				openHelpMenu()
				clickID(t, driver, menuItemScope.At(index))
			}
			openHelp(0)
			if driver.Clipboard() != "prior clipboard" {
				t.Fatal("opening About changed the clipboard")
			}
			clickID(t, driver, helpCloseID)
			requireEditorCommandFocus(t, driver, editorID)
			openHelp(1)
			if driver.Clipboard() != "prior clipboard" {
				t.Fatal("opening Debug Info changed the clipboard")
			}
			clickID(t, driver, helpCopyID)
			got := driver.Clipboard()
			if !strings.HasPrefix(got, "VivaPad\nBuild:") || strings.Contains(got, before) || !strings.Contains(got, "\nPlatform:") {
				t.Fatalf("clipboard diagnostic = %q", got)
			}
			if err := driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			requireEditorCommandFocus(t, driver, editorID)
			if state.space.Current() != doc || !doc.Dirty() || doc.Editor.String() != before || doc.Editor.Selection() != selection {
				t.Fatal("help dialog changed the document")
			}
		})
	}
}

func TestHelpProjectPageOpensOnlyTheOfficialRepository(t *testing.T) {
	const target = "https://github.com/caichangqing1120/vivapad"
	for _, layout := range []struct {
		name          string
		width, height int
		overflow      bool
	}{{"desktop", 1280, 800, false}, {"compact", 640, 400, true}} {
		t.Run(layout.name, func(t *testing.T) {
			state, driver := startDriver(t)
			doc := state.space.Current()
			doc.Editor.Insert("private draft")
			contents, selection, canUndo := doc.Editor.String(), doc.Editor.Selection(), doc.Editor.CanUndo()
			driver.SetClipboard("private clipboard")
			if err := driver.Resize(layout.width, layout.height); err != nil {
				t.Fatal(err)
			}
			index := slices.Index(menuCommands[12], "Project Page")
			if index < 0 {
				t.Fatal("Help menu does not offer Project Page")
			}
			if slices.ContainsFunc(driver.Snapshot().Hits, func(hit gfx.Hit) bool { return hit.ID == menuScope.At(12) || hit.ID == winAppMenuButtonID }) {
				clickID(t, driver, menuScope.At(12))
			} else {
				clickID(t, driver, menuOverflowID)
				clickID(t, driver, hiddenMenuScope.At(12))
			}
			if _, opened := driver.LastOpenedURL(); opened {
				t.Fatal("opening the menu launched a URL")
			}
			clickID(t, driver, menuItemScope.At(index))
			if got, opened := driver.LastOpenedURL(); !opened || got != target {
				t.Fatalf("opened URL = %q, %t; want %q", got, opened, target)
			}
			if state.space.Current() != doc || doc.Editor.String() != contents || doc.Editor.Selection() != selection || doc.Editor.CanUndo() != canUndo || !doc.Dirty() {
				t.Fatal("opening Project Page changed the editor")
			}
			if driver.Clipboard() != "private clipboard" {
				t.Fatal("opening Project Page changed the clipboard")
			}
		})
	}
}

func TestHelpLinksReportBrowserFailure(t *testing.T) {
	for _, test := range []struct{ command, notice string }{
		{"Project Page", "Could not open the project page"},
		{"User Guide", "Could not open the user guide"},
		{"Command Line Arguments...", "Could not open command-line help"},
		{"Column Mode Help", "Could not open the column selection guide"},
	} {
		t.Run(test.command, func(t *testing.T) {
			state, _ := startDriver(t)
			state.openHelpLink(test.command, func(string) error { return errors.New("no default browser") })
			if state.notice != test.notice {
				t.Fatalf("failure notice = %q, want %q", state.notice, test.notice)
			}
		})
	}
}

func TestEditMenuOpensColumnModeHelpWithoutChangingTheDocument(t *testing.T) {
	const target = "https://github.com/caichangqing1120/vivapad/blob/main/README.md#3-smooth-migration--sharing"
	for _, layout := range []struct {
		name          string
		width, height int
	}{{"desktop", 1280, 800}, {"compact", 640, 400}} {
		t.Run(layout.name, func(t *testing.T) {
			state, driver := startDriver(t)
			doc := state.space.Current()
			doc.Editor.Insert("private draft")
			doc.Editor.MoveTo(0, false)
			doc.Editor.MoveTo(7, true)
			selection := doc.Editor.Selection()
			undo, redo := doc.Editor.CanUndo(), doc.Editor.CanRedo()
			steps := []macro.Step{{Kind: macro.TextStep, Text: "previous input"}}
			state.macroRecording, state.macroSource, state.macroSteps = true, doc, slices.Clone(steps)
			driver.SetClipboard("private clipboard")
			if err := driver.Resize(layout.width, layout.height); err != nil {
				t.Fatal(err)
			}
			index := slices.Index(menuCommands[menuIndexSelection], "Column Mode Help")
			if index < 0 {
				t.Fatal("Selection menu does not offer Column Mode Help")
			}
			clickID(t, driver, menuScope.At(menuIndexSelection))
			if _, opened := driver.LastOpenedURL(); opened {
				t.Fatal("opening the Selection menu launched a browser")
			}
			clickID(t, driver, menuItemScope.At(index))
			if got, opened := driver.LastOpenedURL(); !opened || got != target {
				t.Fatalf("opened URL = %q, %t; want %q", got, opened, target)
			}
			if state.space.Current() != doc || doc.Editor.String() != "private draft" || doc.Editor.Selection() != selection ||
				doc.Editor.CanUndo() != undo || doc.Editor.CanRedo() != redo || !doc.Dirty() || driver.Clipboard() != "private clipboard" {
				t.Fatal("opening Column Mode Help changed the editor or clipboard")
			}
			if !state.macroRecording || state.macroSource != doc || !slices.Equal(state.macroSteps, steps) {
				t.Fatal("opening Column Mode Help changed the macro recording")
			}
		})
	}
}

func TestHelpOpensPublishedInstructions(t *testing.T) {
	for _, layout := range []struct {
		name          string
		width, height int
	}{{"desktop", 1280, 800}, {"compact", 640, 400}} {
		t.Run(layout.name, func(t *testing.T) {
			state, driver := startDriver(t)
			doc := state.space.Current()
			doc.Editor.Insert("unsaved draft")
			before := doc.Editor.Selection()
			driver.SetClipboard("private clipboard")
			if err := driver.Resize(layout.width, layout.height); err != nil {
				t.Fatal(err)
			}
			previousURL, previouslyOpened := "", false
			for _, item := range []struct{ label, target string }{
				{"User Guide", "https://github.com/caichangqing1120/vivapad/blob/main/README.md#what-it-is-built-for"},
				{"Command Line Arguments...", "https://github.com/caichangqing1120/vivapad/blob/main/README.md#cli-vp"},
			} {
				index := slices.Index(menuCommands[12], item.label)
				if index < 0 {
					t.Fatalf("Help menu does not offer %s", item.label)
				}
				if slices.ContainsFunc(driver.Snapshot().Hits, func(hit gfx.Hit) bool { return hit.ID == menuScope.At(12) || hit.ID == winAppMenuButtonID }) {
					clickID(t, driver, menuScope.At(12))
				} else {
					clickID(t, driver, menuOverflowID)
					clickID(t, driver, hiddenMenuScope.At(12))
				}
				if got, opened := driver.LastOpenedURL(); got != previousURL || opened != previouslyOpened {
					t.Fatal("opening Help launched a browser")
				}
				clickID(t, driver, menuItemScope.At(index))
				if got, opened := driver.LastOpenedURL(); !opened || got != item.target {
					t.Fatalf("opened URL = %q, %t; want %q", got, opened, item.target)
				}
				previousURL, previouslyOpened = item.target, true
			}
			if state.space.Current() != doc || doc.Editor.String() != "unsaved draft" || doc.Editor.Selection() != before || !doc.Editor.CanUndo() || !doc.Dirty() {
				t.Fatal("opening Help links changed the editor")
			}
			if driver.Clipboard() != "private clipboard" {
				t.Fatal("opening Help links changed the clipboard")
			}
		})
	}
}

func TestHelpLinksResolveToRealReadmeAnchors(t *testing.T) {
	const blobPrefix = projectPageURL + "/blob/main/"
	repoRoot := filepath.Join("..", "..")
	anchorsByFile := make(map[string]map[string]bool)

	loadAnchors := func(relPath string) map[string]bool {
		t.Helper()
		if cached, ok := anchorsByFile[relPath]; ok {
			return cached
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
		if err != nil {
			t.Fatalf("read %s: %v", relPath, err)
		}
		anchors := markdownHeadingAnchors(string(data))
		anchorsByFile[relPath] = anchors
		return anchors
	}

	for _, link := range []struct{ name, url string }{
		{"userGuideURL", userGuideURL},
		{"commandLineHelpURL", commandLineHelpURL},
		{"columnModeHelpURL", columnModeHelpURL},
	} {
		rest, ok := strings.CutPrefix(link.url, blobPrefix)
		if !ok {
			t.Fatalf("%s = %q does not target %s", link.name, link.url, blobPrefix)
		}
		relPath, anchor, hasAnchor := strings.Cut(rest, "#")
		if relPath == "" || !hasAnchor || anchor == "" {
			t.Fatalf("%s = %q must include a file path and non-empty #anchor", link.name, link.url)
		}
		anchors := loadAnchors(relPath)
		if !anchors[anchor] {
			t.Fatalf("%s anchor #%s does not exist in %s (found: %v)", link.name, anchor, relPath, sortedKeys(anchors))
		}
	}

	// Verify both English and Chinese README self-anchors stay aligned with the same GitHub slug rules.
	for _, check := range []struct {
		file   string
		anchor string
	}{
		{"README.md", "installation"},
		{"README.md", "what-it-is-built-for"},
		{"README.md", "cli-vp"},
		{"README.zh-CN.md", "安装"},
		{"README.zh-CN.md", "核心场景"},
		{"README.zh-CN.md", "vp-命令行"},
	} {
		anchors := loadAnchors(check.file)
		if !anchors[check.anchor] {
			t.Fatalf("expected anchor #%s in %s (found: %v)", check.anchor, check.file, sortedKeys(anchors))
		}
	}
}

var (
	mdHeadingRe    = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.+?)\s*#*\s*$`)
	mdInlineLinkRe = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

func markdownHeadingAnchors(content string) map[string]bool {
	anchors := make(map[string]bool)
	counts := make(map[string]int)
	var fenceChar byte
	var fenceLen int

	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimLeft(rawLine, " ")
		if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == ch {
				n++
			}
			if fenceChar == 0 {
				fenceChar, fenceLen = ch, n
				continue
			}
			if ch == fenceChar && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				fenceChar, fenceLen = 0, 0
				continue
			}
		}
		if fenceChar != 0 {
			continue
		}
		match := mdHeadingRe.FindStringSubmatch(rawLine)
		if match == nil {
			continue
		}
		base := githubHeadingSlug(match[1])
		if base == "" {
			continue
		}
		slug := base
		if n := counts[base]; n > 0 {
			slug = base + "-" + strconv.Itoa(n)
		}
		counts[base]++
		anchors[slug] = true
	}
	return anchors
}

func githubHeadingSlug(heading string) string {
	text := mdInlineLinkRe.ReplaceAllString(heading, "$1")
	text = strings.ReplaceAll(text, "`", "")
	text = strings.ToLower(strings.TrimSpace(text))
	var b strings.Builder
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
