package main

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
	"vivapad/internal/recent"
)

type uiPreviewSceneMeta struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Theme          string `json:"theme"`
	File           string `json:"file"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	DistinctColors int    `json:"distinct_colors"`
	LayoutIssues   int    `json:"layout_issues"`
	ElapsedMs      int64  `json:"elapsed_ms"`
	Status         string `json:"status"`
}

type uiPreviewManifest struct {
	GeneratedAt string               `json:"generated_at"`
	Scenes      []uiPreviewSceneMeta `json:"scenes"`
}

func analyzePreviewPNG(path string) (width, height, distinctColors int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return 0, 0, 0, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	seen := make(map[uint32]struct{}, 256)
	stepX := max(1, w/160)
	stepY := max(1, h/100)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			// Quantize to 5 bits per channel to count real visual palette richness.
			key := ((r >> 11) << 10) | ((g >> 11) << 5) | (bl >> 11)
			seen[key] = struct{}{}
		}
	}
	return w, h, len(seen), nil
}

func TestGenerateUIPreviewSuite(t *testing.T) {
	outDir := os.Getenv("VIVAPAD_UI_PREVIEW_DIR")
	if outDir == "" {
		t.Skip("set VIVAPAD_UI_PREVIEW_DIR to run automated UI visual preview verification")
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		t.Fatal(err)
	}

	var scenes []uiPreviewSceneMeta
	captureScene := func(id, title, themeLabel, filename string, setup func(t *testing.T) (*model, *headless.Session)) {
		t.Helper()
		start := time.Now()
		_, session := setup(t)
		defer session.Close()

		problems := headless.CheckLayout(session.Snapshot())
		outPath := filepath.Join(outDir, filename)
		if err := session.Screenshot(outPath); err != nil {
			t.Fatalf("screenshot %s failed: %v", id, err)
		}
		w, h, colors, err := analyzePreviewPNG(outPath)
		if err != nil {
			t.Fatalf("decode %s PNG failed: %v", id, err)
		}
		status := "pass"
		if len(problems) > 0 || w < 1280 || h < 800 || colors < 16 {
			status = "fail"
		}
		meta := uiPreviewSceneMeta{
			ID:             id,
			Title:          title,
			Theme:          themeLabel,
			File:           filename,
			Width:          w,
			Height:         h,
			DistinctColors: colors,
			LayoutIssues:   len(problems),
			ElapsedMs:      time.Since(start).Milliseconds(),
			Status:         status,
		}
		scenes = append(scenes, meta)
		if len(problems) > 0 {
			t.Fatalf("scene %s layout issues: %+v", id, problems)
		}
		if w < 1280 || h < 800 || colors < 16 {
			t.Fatalf("scene %s visual sanity check failed: %dx%d colors=%d", id, w, h, colors)
		}
	}

	// 1 & 2: Empty-State Precision Atelier Launchpad (Light & Dark)
	for _, tc := range []struct {
		id, title, themeName, file string
		theme                      preferences.Theme
	}{
		{"launchpad-light", "Empty Launchpad & Recent Files", "Classic Light", "01-empty-launchpad-light.png", preferences.ClassicLight},
		{"launchpad-dark", "Empty Launchpad & Recent Files", "Modern Dark", "02-empty-launchpad-dark.png", preferences.ModernDark},
	} {
		captureScene(tc.id, tc.title, tc.themeName, tc.file, func(t *testing.T) (*model, *headless.Session) {
			dir := t.TempDir()
			state := newStartupModel(nil, filepath.Join(dir, "session.json"))
			state.chineseUI = true
			state.themeChoice = tc.theme
			state.recentEntries = []recent.Entry{
				{Path: "/workspace/vivapad/cmd/vivapad/main.go"},
				{Path: "/workspace/vivapad/docs/architecture.md"},
				{Path: "/workspace/vivapad/configs/production.yaml"},
			}
			session, err := headless.Open(newConfig(state), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Resize(1280, 800); err != nil {
				session.Close()
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := session.Driver().Pump(); err != nil {
				session.Close()
				t.Fatal(err)
			}
			return state, session
		})
	}

	// 3: Preferences Appearance Theme Gallery (Light)
	captureScene("prefs-appearance-light", "Preferences Visual Theme Gallery", "Classic Light", "03-preferences-appearance-light.png", func(t *testing.T) (*model, *headless.Session) {
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.themeChoice = preferences.ClassicLight
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.command("Preferences...")
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		clickID(t, session.Driver(), preferencesViewID)
		return state, session
	})

	// 4: Preferences About & Updates Hero (Dark)
	captureScene("prefs-about-dark", "Preferences About & Updates Hero", "Modern Dark", "04-preferences-about-dark.png", func(t *testing.T) (*model, *headless.Session) {
		dir := t.TempDir()
		state := newStartupModel(nil, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.themeChoice = preferences.ModernDark
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.command("Preferences...")
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		clickID(t, session.Driver(), preferencesAboutID)
		return state, session
	})

	// 5: Search Bar + Regex Presets Popover + Status Bar Git Branch Pill (Dark)
	captureScene("search-presets-git-dark", "Search Presets, Selection Stats & Git Pill", "Modern Dark", "05-search-presets-git-dark.png", func(t *testing.T) (*model, *headless.Session) {
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/feat/v0.7\n"), 0600); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(repo, "server.log")
		if err := os.WriteFile(file, []byte("2026-12-05T10:00:00Z INFO gateway host=10.2.3.4 ok\n2026-12-05T10:00:05Z WARN gateway host=192.168.1.9 slow\n"), 0600); err != nil {
			t.Fatal(err)
		}
		state := newStartupModel([]string{file}, filepath.Join(repo, "session.json"))
		state.chineseUI = true
		state.themeChoice = preferences.ModernDark
		doc := state.space.Current()
		doc.Editor.SetSelection(text.Range{Start: 0, End: 20})
		state.searchOpen = true
		state.searchOptions.Regex = true
		setSearchFieldText(state.query, `\b(?:\d{1,3}\.){3}\d{1,3}\b`)

		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		clickID(t, session.Driver(), regexPresetBtnID)
		return state, session
	})

	// 6: CSV Table Mode + Inline Formula Bar (Light)
	captureScene("csv-formula-bar-light", "CSV Table Mode & Formula Bar", "Classic Light", "06-csv-formula-bar-light.png", func(t *testing.T) (*model, *headless.Session) {
		dir := t.TempDir()
		csvPath := filepath.Join(dir, "cluster-metrics.csv")
		csvData := strings.Join([]string{
			"service,region,p99_ms,qps,status,owner",
			"api-gateway,cn-hangzhou,14.2,12840,healthy,platform",
			"auth-token,cn-hangzhou,8.9,9420,healthy,security",
			"billing-core,cn-shanghai,27.5,3150,healthy,commerce",
			"search-index,cn-beijing,42.8,5680,degraded,discovery",
		}, "\n")
		if err := os.WriteFile(csvPath, []byte(csvData), 0600); err != nil {
			t.Fatal(err)
		}
		state := newStartupModel([]string{csvPath}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.themeChoice = preferences.ClassicLight
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.command(csvTableCommand)
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		clickID(t, session.Driver(), csvCellScope.At(2))
		return state, session
	})

	// 7: Markdown Live Preview + Bidirectional Sync + HTML Export (Dark)
	captureScene("markdown-sync-preview-dark", "Markdown Preview Sync & HTML Export", "Modern Dark", "07-markdown-sync-preview-dark.png", func(t *testing.T) (*model, *headless.Session) {
		dir := t.TempDir()
		mdPath := filepath.Join(dir, "RELEASE_PLAN.md")
		mdContent := strings.Join([]string{
			"# VivaPad v0.7.0",
			"",
			"Lightweight cross-platform editor engineered in Go.",
			"",
			"## Highlights",
			"- Single-instance CLI IPC across macOS, Linux & Windows",
			"- Modular Tab Overflow Picker & Workspace Filter/CRUD",
			"- Document Map highlight & bookmark tracks",
			"",
			"> Clean modular architecture with zero bloat.",
			"",
			"```go",
			"func renderPreview() { syncScroll(true) }",
			"```",
			"",
			"| Platform | Architecture | Package |",
			"| -------- | ------------ | ------- |",
			"| macOS | arm64 / amd64 | .app / .zip |",
			"| Windows | amd64 | .exe / .zip |",
			"| Linux | amd64 | .deb / .tar.gz |",
		}, "\n")
		if err := os.WriteFile(mdPath, []byte(mdContent), 0600); err != nil {
			t.Fatal(err)
		}
		state := newStartupModel([]string{mdPath}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.themeChoice = preferences.ModernDark
		state.command(markdownPreviewCommand)
		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		return state, session
	})

	// 8: Workspace Filter & CRUD + Document Map Markers + Tab Overflow Picker (Light)
	captureScene("workspace-docmap-tabs-light", "Workspace Filter, DocMap Markers & Tab Picker", "Classic Light", "08-workspace-docmap-tabs-light.png", func(t *testing.T) (*model, *headless.Session) {
		dir := t.TempDir()
		srcDir := filepath.Join(dir, "cmd", "vivapad")
		if err := os.MkdirAll(srcDir, 0755); err != nil {
			t.Fatal(err)
		}
		var code strings.Builder
		for i := 1; i <= 50; i++ {
			if i == 12 || i == 34 {
				fmt.Fprintf(&code, "func handleRequest%d() error { return syncMarker() }\n", i)
			} else {
				fmt.Fprintf(&code, "func step%d() int { return %d }\n", i, i)
			}
		}
		mainGo := filepath.Join(srcDir, "main.go")
		if err := os.WriteFile(mainGo, []byte(code.String()), 0600); err != nil {
			t.Fatal(err)
		}
		pickerGo := filepath.Join(srcDir, "tab_picker.go")
		if err := os.WriteFile(pickerGo, []byte("package main\n"), 0600); err != nil {
			t.Fatal(err)
		}
		state := newStartupModel([]string{mainGo, pickerGo}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.themeChoice = preferences.ClassicLight
		for i := 1; i <= 8; i++ {
			extra := state.space.NewDocument()
			extra.Name = fmt.Sprintf("module_%02d.go", i)
		}
		state.space.Select(0)
		state.showInActivePane(state.space.Current())

		doc := state.space.Current()
		doc.GoToLine(8)
		state.command("Toggle Bookmark")
		doc.GoToLine(40)
		state.command("Toggle Bookmark")
		doc.GoToLine(12)

		state.documentMapVisible = true
		state.searchOpen = true
		state.query.Insert("syncMarker")
		if err := state.addFolderRoot(dir); err != nil {
			t.Fatal(err)
		}
		state.setFolderExpanded(state.folderRoots[0], true)
		state.setFolderExpanded(filepath.Join(state.folderRoots[0], "cmd"), true)
		state.setFolderExpanded(filepath.Join(state.folderRoots[0], "cmd", "vivapad"), true)

		session, err := headless.Open(newConfig(state), nil, headless.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Resize(1280, 800); err != nil {
			session.Close()
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := session.Driver().Pump(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		clickID(t, session.Driver(), tabPickerBtnID)
		return state, session
	})

	manifest := uiPreviewManifest{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Scenes:      scenes,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
