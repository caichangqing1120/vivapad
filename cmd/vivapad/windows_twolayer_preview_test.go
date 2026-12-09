package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/hashops"
	"vivapad/internal/preferences"
)

var (
	win11MinimizeGlyph = gfx.Icon{
		ViewBox: 10,
		Stroke:  1.1,
		Cap:     gfx.CapSquare,
		Join:    gfx.JoinMiter,
		Commands: []gfx.PathCommand{
			gfx.MoveTo(0, 5),
			gfx.LineTo(10, 5),
		},
	}
	win11MaximizeGlyph = gfx.Icon{
		ViewBox: 10,
		Stroke:  1.1,
		Cap:     gfx.CapSquare,
		Join:    gfx.JoinMiter,
		Commands: []gfx.PathCommand{
			gfx.MoveTo(0.5, 0.5),
			gfx.LineTo(9.5, 0.5),
			gfx.LineTo(9.5, 9.5),
			gfx.LineTo(0.5, 9.5),
			gfx.ClosePath(),
		},
	}
	win11CloseGlyph = gfx.Icon{
		ViewBox: 10,
		Stroke:  1.15,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			gfx.MoveTo(0.5, 0.5),
			gfx.LineTo(9.5, 9.5),
			gfx.MoveTo(9.5, 0.5),
			gfx.LineTo(0.5, 9.5),
		},
	}
)

func newWin11PreviewConfig(state *model) app.Config {
	const slotW = app.WindowControlWidth // 46px per Windows 11 caption button (3 * 46 = 138px)
	state.testTitlebarInsets = &[2]float32{0, 3 * slotW}
	cfg := newConfig(state)
	cfg.WindowMode = app.WindowFrameless
	basePaint := cfg.Paint
	cfg.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		basePaint(canvas, size)
		fg := state.windowControlsStyle().Foreground
		fg.Alpha = 0.86
		cy := menuHeight / 2
		startX := size.Width - 3*slotW
		glyphs := [3]gfx.Icon{win11MinimizeGlyph, win11MaximizeGlyph, win11CloseGlyph}
		canvas.PushLayer(6)
		for i, glyph := range glyphs {
			cx := startX + float32(i)*slotW + slotW/2
			canvas.DrawIcon(glyph, gfx.Rect{X: cx - 5, Y: cy - 5, Width: 10, Height: 10}, fg)
		}
		canvas.PopLayer()
	}
	return cfg
}

func win11ShowcaseGoSource() string {
	return strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"context\"",
		"\t\"fmt\"",
		"\t\"time\"",
		")",
		"",
		"// VivaPad v1.0 — Native Go + Viva cross-platform code & large-file studio",
		"type PipelineConfig struct {",
		"\tDirectOpenArchives []string      // .gz / .zip zero-extraction stream",
		"\tMaxLargeViewport   int           // 512 MiB+ sub-millisecond paged open",
		"\tSliceWindow        time.Duration // streaming log time-window slice",
		"}",
		"",
		"func RunWorkbench(ctx context.Context, cfg PipelineConfig) error {",
		"\tstatus := \"READY\"",
		"\tfmt.Printf(\"[VivaPad v1.0] status=%s archives=%v window=%s\\n\",",
		"\t\tstatus, cfg.DirectOpenArchives, cfg.SliceWindow)",
		"\treturn ctx.Err()",
		"}",
	}, "\n") + "\n"
}

func TestCaptureWindows11TwoLayerHeaderPreviews(t *testing.T) {
	outDir := os.Getenv("VIVAPAD_WIN11_TWOLAYER_SHOTS")
	if outDir == "" {
		t.Skip("set VIVAPAD_WIN11_TWOLAYER_SHOTS to render Windows 11 2-layer header Retina previews")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	prevPlatform := shortcutPlatformOverride
	shortcutPlatformOverride = "windows"
	t.Cleanup(func() {
		shortcutPlatformOverride = prevPlatform
	})

	saveAndVerify := func(t *testing.T, session *headless.Session, filename string) {
		t.Helper()
		if problems := headless.CheckLayout(session.Snapshot()); len(problems) != 0 {
			t.Fatalf("%s CheckLayout failed: %+v", filename, problems)
		}
		outPath := filepath.Join(outDir, filename)
		if err := session.Screenshot(outPath); err != nil {
			t.Fatalf("screenshot %s: %v", filename, err)
		}
		w, h, colors, err := analyzePreviewPNG(outPath)
		if err != nil {
			t.Fatalf("decode %s: %v", filename, err)
		}
		if w != 2560 || h != 1600 || colors < 16 {
			t.Fatalf("%s unexpected dimensions or palette richness: %dx%d colors=%d", filename, w, h, colors)
		}
	}

	// 1 & 2. Windows 11 Classic Light: clean 2-layer 70px studio header & multi-color token markers Before/After comparison.
	{
		dir := t.TempDir()
		goFile := filepath.Join(dir, "vivapad_v1.go")
		goCode := win11ShowcaseGoSource()
		if err := os.WriteFile(goFile, []byte(goCode), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{goFile}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.themeChoice = preferences.ClassicLight
		state.pinned[state.space.Current()] = true

		sqlTab := state.space.NewDocument()
		sqlTab.Editor.Insert("SELECT trace_id, latency_ms FROM gateway_logs WHERE status = 500 ORDER BY ts DESC;")
		state.space.Select(0)
		state.showInActivePane(state.space.Documents[0])

		session, err := headless.Open(newWin11PreviewConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		saveAndVerify(t, session, "win11_2layer_light_clean.png")

		// Light up READY (1) & PipelineConfig (2) multi-color token markers for direct 1:1 comparison.
		mainDoc := state.space.Current()
		idxStatus := strings.Index(goCode, "READY")
		mainDoc.Editor.SetSelection(gfxTextRange(mainDoc.Editor.RuneIndex(idxStatus), mainDoc.Editor.RuneIndex(idxStatus+len("READY"))))
		state.command(highlightTokenAutoCommand)
		idxCfg := strings.Index(goCode, "PipelineConfig")
		mainDoc.Editor.SetSelection(gfxTextRange(mainDoc.Editor.RuneIndex(idxCfg), mainDoc.Editor.RuneIndex(idxCfg+len("PipelineConfig"))))
		state.command(highlightTokenAutoCommand)
		mainDoc.Editor.SetSelection(gfxTextRange(0, 0))
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		saveAndVerify(t, session, "win11_2layer_light_tokens.png")
	}

	// 3. Windows 11 Modern Dark: 2-layer header + Tools -> Hash -> SHA-256 dual-level flyout submenu.
	{
		dir := t.TempDir()
		goFile := filepath.Join(dir, "vivapad_v1.go")
		yamlFile := filepath.Join(dir, "pipeline.yaml")
		if err := os.WriteFile(goFile, []byte(win11ShowcaseGoSource()), 0o600); err != nil {
			t.Fatal(err)
		}
		yamlCode := strings.Join([]string{
			"studio:",
			"  headerLayers: 2",
			"  titlebarHeight: 36",
			"  tabStripHeight: 34",
			"  platform: windows-11",
			"pipeline:",
			"  directArchiveStream: true",
			"  largeFileViewportMiB: 512",
			"  checksumVerify: sha256",
		}, "\n") + "\n"
		if err := os.WriteFile(yamlFile, []byte(yamlCode), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{goFile, yamlFile}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.themeChoice = preferences.ModernDark
		state.pinned[state.space.Documents[0]] = true
		state.space.Select(0)
		state.showInActivePane(state.space.Documents[0])

		session, err := headless.Open(newWin11PreviewConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		clickID(t, driver, menuScope.At(menuIndexTools))
		hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
		if hashIdx < 0 {
			t.Fatal("Tools menu missing Hash entry")
		}
		moveToHitCenter(t, driver, menuItemScope.At(hashIdx))
		moveToHitCenter(t, driver, productivityScope.At(2)) // SHA-256
		if !state.hashMenuOpen || state.hashAlgorithm != hashops.SHA256 {
			t.Fatalf("expected Tools -> Hash -> SHA-256 flyout open, got open=%t alg=%v", state.hashMenuOpen, state.hashAlgorithm)
		}
		moveToHitCenter(t, driver, hashScope.At(0))
		saveAndVerify(t, session, "win11_2layer_dark_flyout.png")
	}

	// 4. Windows 11 Modern Dark: Left/Right Split View + trailing Quick-Edit Action Dock.
	{
		dir := t.TempDir()
		goFile := filepath.Join(dir, "vivapad_v1.go")
		workerFile := filepath.Join(dir, "stream_worker.go")
		yamlFile := filepath.Join(dir, "pipeline.yaml")
		if err := os.WriteFile(goFile, []byte(win11ShowcaseGoSource()), 0o600); err != nil {
			t.Fatal(err)
		}
		workerCode := strings.Join([]string{
			"package main",
			"",
			"import \"time\"",
			"",
			"type ChunkMetrics struct {",
			"\tThroughputMiB float64",
			"\tLatencyP99    time.Duration",
			"\tZeroCopy      bool",
			"}",
		}, "\n") + "\n"
		if err := os.WriteFile(workerFile, []byte(workerCode), 0o600); err != nil {
			t.Fatal(err)
		}
		yamlCode := strings.Join([]string{
			"# VivaPad Studio — Split Comparison & Live Config",
			"workbench:",
			"  chrome:",
			"    mode: two-layer-studio",
			"    topRowPx: 36",
			"    tabDockRowPx: 34",
			"    totalTopPx: 70",
			"  streaming:",
			"    zeroExtractionArchives: [\".gz\", \".zip\", \".tar.gz\"]",
			"    mmapWindowBytes: 262144",
			"    tailFollowIntervalMs: 120",
			"  diagnostics:",
			"    layoutAudit: strict-zero-overlap",
			"    crossPlatform: [\"windows\", \"linux\", \"darwin\"]",
		}, "\n") + "\n"
		if err := os.WriteFile(yamlFile, []byte(yamlCode), 0o600); err != nil {
			t.Fatal(err)
		}

		state := newStartupModel([]string{goFile, workerFile, yamlFile}, filepath.Join(dir, "session.json"))
		state.chineseUI = true
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.themeChoice = preferences.ModernDark
		state.pinned[state.space.Documents[0]] = true

		// Enable Split View: Pane 0 holds vivapad_v1.go (pinned) + stream_worker.go; Pane 1 holds pipeline.yaml + SQL scratch tab.
		state.command("Split View")
		state.paneOwner[state.space.Documents[0]] = 0
		state.paneOwner[state.space.Documents[1]] = 0
		state.paneOwner[state.space.Documents[2]] = 1
		state.paneDocs[0] = state.space.Documents[0]
		state.paneDocs[1] = state.space.Documents[2]
		state.activePane = 1
		sqlScratch := state.space.NewDocument()
		state.paneOwner[sqlScratch] = 1
		sqlScratch.Editor.Insert("SELECT service, p99_ms FROM stream_metrics WHERE zero_copy = true;")
		state.space.Select(2)
		state.paneDocs[1] = state.space.Documents[2]

		session, err := headless.Open(newWin11PreviewConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		driver := session.Driver()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		saveAndVerify(t, session, "win11_2layer_dark_split.png")
	}
}
