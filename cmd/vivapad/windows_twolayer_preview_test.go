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
		canvas.PushLayer(5)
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

	newBenchmarkState := func(t *testing.T, scheme string, theme preferences.Theme) *model {
		t.Helper()
		dir := t.TempDir()
		goFile := filepath.Join(dir, "vivapad_v1.go")
		if err := os.WriteFile(goFile, []byte(win11ShowcaseGoSource()), 0o600); err != nil {
			t.Fatal(err)
		}
		state := newStartupModel([]string{goFile}, filepath.Join(dir, "session.json"))
		state.winHeaderScheme = scheme
		state.chineseUI = true
		state.language = "zh-CN"
		state.resolveInterfaceLanguage()
		state.themeChoice = theme
		state.onboarding.tipDismissed = true
		state.pinned[state.space.Current()] = true

		sqlTab := state.space.NewDocument()
		sqlTab.Editor.Insert("SELECT trace_id, latency_ms FROM gateway_logs WHERE status = 500 ORDER BY ts DESC;")
		state.space.Select(0)
		state.showInActivePane(state.space.Documents[0])
		return state
	}

	renderDailyScene := func(t *testing.T, scheme string, theme preferences.Theme, filename string) {
		t.Helper()
		state := newBenchmarkState(t, scheme, theme)
		session, err := headless.Open(newWin11PreviewConfig(state), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if err := session.Resize(1280, 800); err != nil {
			t.Fatal(err)
		}
		if err := session.Driver().Pump(); err != nil {
			t.Fatal(err)
		}
		saveAndVerify(t, session, filename)
	}

	renderToolsHashMenuScene := func(t *testing.T, scheme string, filename string) {
		t.Helper()
		state := newBenchmarkState(t, scheme, preferences.ModernDark)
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

		if scheme == "A" {
			clickID(t, driver, winAppMenuButtonID)
			moveToHitCenter(t, driver, menuScope.At(menuIndexTools))
		} else {
			clickID(t, driver, menuScope.At(menuIndexTools))
		}
		hashIdx := slices.Index(menuCommands[menuIndexTools], hashToolsMenu)
		if hashIdx < 0 {
			t.Fatal("Tools menu missing Hash entry")
		}
		moveToHitCenter(t, driver, menuItemScope.At(hashIdx))
		moveToHitCenter(t, driver, productivityScope.At(2)) // SHA-256
		if !state.hashMenuOpen || state.hashAlgorithm != hashops.SHA256 {
			t.Fatalf("scheme %s expected Tools -> Hash -> SHA-256 flyout open, got open=%t alg=%v", scheme, state.hashMenuOpen, state.hashAlgorithm)
		}
		moveToHitCenter(t, driver, hashScope.At(0))
		saveAndVerify(t, session, filename)
	}

	// 1 & 2. Windows 11 Classic Light Apple-to-Apple comparison (Scheme A vs Scheme B).
	renderDailyScene(t, "A", preferences.ClassicLight, "compare_A_light.png")
	renderDailyScene(t, "B", preferences.ClassicLight, "compare_B_light.png")

	// 3 & 4. Windows 11 Modern Dark Apple-to-Apple comparison (Scheme A vs Scheme B).
	renderDailyScene(t, "A", preferences.ModernDark, "compare_A_dark.png")
	renderDailyScene(t, "B", preferences.ModernDark, "compare_B_dark.png")

	// 5 & 6. Windows 11 Modern Dark Tools -> Hash -> SHA-256 Menu Cascade comparison (Scheme A vs Scheme B).
	renderToolsHashMenuScene(t, "A", "compare_A_dark_menu.png")
	renderToolsHashMenuScene(t, "B", "compare_B_dark_menu.png")
}
