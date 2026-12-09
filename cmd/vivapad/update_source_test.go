package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/buildinfo"
	"vivapad/internal/preferences"
	"vivapad/internal/updater"
)

func TestUpdateSourceDefaultsToGitHubAndPersistsSwitch(t *testing.T) {
	origChannel, origFeed, origKey, origBetaKey := buildinfo.Channel, buildinfo.FeedURL, buildinfo.PublicKey, buildinfo.BetaPublicKey
	t.Cleanup(func() {
		buildinfo.Channel, buildinfo.FeedURL, buildinfo.PublicKey, buildinfo.BetaPublicKey = origChannel, origFeed, origKey, origBetaKey
	})
	buildinfo.Channel = "stable"
	buildinfo.FeedURL = buildinfo.StableFeedURL
	buildinfo.PublicKey = buildinfo.StablePublicKey
	buildinfo.BetaPublicKey = buildinfo.StablePublicKey

	sessionPath := filepath.Join(t.TempDir(), "settings", "session.json")
	state := newStartupModel(nil, sessionPath)
	// Even under Simplified Chinese locale, default download source must uniformly be GitHub.
	state.systemLanguages = func() []string { return []string{"zh-CN"} }
	state.resolveInterfaceLanguage()
	if state.updateSource != buildinfo.SourceGitHub {
		t.Fatalf("default updateSource = %q, want %q", state.updateSource, buildinfo.SourceGitHub)
	}

	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	state.openUpdatePreferences()
	if err := driver.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	if problems := headless.CheckLayout(snap); len(problems) != 0 {
		t.Fatalf("initial layout problems: %+v", problems)
	}
	assertSegmentChecked(t, snap, updateSourceScope.At(0), true)
	assertSegmentChecked(t, snap, updateSourceScope.At(1), false)

	// Prepare stale state and auto-update timer to verify switching download source resets both and rebuilds engine.
	state.updates.prepared = &updater.Prepared{}
	state.updates.candidate = updater.NewCandidateForTest("1.1.4", "1.1.3", 512<<10, 12<<20, "", "")
	state.autoUpdate = true
	state.startAutomaticUpdates(time.Hour)
	t.Cleanup(state.closeUpdates)

	// Switch to CNB.
	clickID(t, driver, updateSourceScope.At(1))
	if state.updateSource != buildinfo.SourceCNB {
		t.Fatalf("updateSource after clicking CNB = %q, want cnb", state.updateSource)
	}
	stored, err := preferences.Load(state.preferencesPath)
	if err != nil || stored.UpdateSource != buildinfo.SourceCNB {
		t.Fatalf("persisted UpdateSource = %+v, err=%v", stored, err)
	}
	if state.updates.prepared != nil {
		t.Fatal("switching update source did not clear prepared download")
	}
	if state.updates.schedule == nil || state.updates.schedule.delay != 5*time.Second {
		t.Fatalf("switching update source did not reset automatic update timer: %+v", state.updates.schedule)
	}
	realEngine, ok := state.updates.engine.(*updater.Engine)
	if !ok || !slices.Equal(realEngine.SourceNames(), []string{updater.SourceCNB, updater.SourceGitHub}) {
		t.Fatalf("rebuilt engine sources = %v (ok=%v), want [cnb github]", realEngineSafeNames(state.updates.engine), ok)
	}
	assertSegmentChecked(t, driver.Snapshot(), updateSourceScope.At(1), true)

	// Reloading model from disk preserves CNB selection.
	reopened := newStartupModel(nil, sessionPath)
	if reopened.updateSource != buildinfo.SourceCNB {
		t.Fatalf("reopened updateSource = %q, want cnb", reopened.updateSource)
	}

	// Switch back to GitHub.
	clickID(t, driver, updateSourceScope.At(0))
	if state.updateSource != buildinfo.SourceGitHub {
		t.Fatalf("updateSource after clicking GitHub = %q, want github", state.updateSource)
	}
	stored, err = preferences.Load(state.preferencesPath)
	if err != nil || stored.UpdateSource != buildinfo.SourceGitHub {
		t.Fatalf("persisted UpdateSource after switching back = %+v, err=%v", stored, err)
	}
	realEngine, ok = state.updates.engine.(*updater.Engine)
	if !ok || !slices.Equal(realEngine.SourceNames(), []string{updater.SourceGitHub, updater.SourceCNB}) {
		t.Fatalf("rebuilt engine sources = %v (ok=%v), want [github cnb]", realEngineSafeNames(state.updates.engine), ok)
	}

	// Switch to CNB and verify Reset Preferences restores default GitHub.
	clickID(t, driver, updateSourceScope.At(1))
	state.resetPreferences()
	if state.updateSource != buildinfo.SourceGitHub {
		t.Fatalf("updateSource after resetPreferences = %q, want github", state.updateSource)
	}
}

func TestUpdateSourceLayoutAcrossSizesStatesAndScreenshots(t *testing.T) {
	sampleNotes := `## 中文
- 新增 CNB 国内下载源与 GitHub 双源互备自动回退机制
- 支持增量补丁与全量安装包双向无缝切换重试
- 优化关于与软件更新卡片多行排版表现

## English
- Added selectable GitHub and CNB download sources with automatic bidirectional fallback
- Enabled seamless retry across mirrors for both delta patches and full packages
- Refined About & Updates layout across regular and compact viewports
`
	candidate := updater.NewCandidateForTest(
		"1.1.4",
		"1.1.3",
		1640<<10,
		14<<20,
		sampleNotes,
		"https://github.com/caichangqing1120/vivapad/releases/tag/v1.1.4",
	)

	shotDir := os.Getenv("VIVAPAD_UPDATE_SHOT_DIR")

	type viewCase struct {
		name     string
		width    int
		height   int
		chinese  bool
		textSize string
		dark     bool
		source   string
		mode     string // "idle", "candidate", "downloading"
		shotName string
	}

	cases := []viewCase{
		{"en-1280x800-idle-github", 1280, 800, false, "medium", false, buildinfo.SourceGitHub, "idle", "about-en-1280x800-github.png"},
		{"zh-1280x800-candidate-cnb-dark", 1280, 800, true, "medium", true, buildinfo.SourceCNB, "candidate", "about-zh-1280x800-cnb-whatsnew.png"},
		{"zh-800x600-idle-cnb", 800, 600, true, "medium", false, buildinfo.SourceCNB, "idle", "about-zh-800x600-cnb.png"},
		{"en-800x600-candidate-github", 800, 600, false, "medium", false, buildinfo.SourceGitHub, "candidate", "about-en-800x600-whatsnew.png"},
		{"zh-800x600-downloading-large", 800, 600, true, "large", true, buildinfo.SourceCNB, "downloading", "about-zh-800x600-downloading.png"},
		{"en-1280x800-downloading-large", 1280, 800, false, "large", false, buildinfo.SourceGitHub, "downloading", ""},
		{"zh-640x400-compact-candidate", 640, 400, true, "medium", false, buildinfo.SourceCNB, "candidate", ""},
		{"en-640x400-compact-large-idle", 640, 400, false, "large", true, buildinfo.SourceGitHub, "idle", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := newStartupModel(nil, filepath.Join(t.TempDir(), "session.json"))
			state.chineseUI = tc.chinese
			if tc.chinese {
				state.language = "zh-CN"
			} else {
				state.language = "en"
			}
			state.uiTextSize = tc.textSize
			if tc.dark {
				state.themeChoice = preferences.ModernDark
			} else {
				state.themeChoice = preferences.ClassicLight
			}
			state.updateSource = tc.source

			switch tc.mode {
			case "idle":
				state.updates.checked = true
			case "candidate":
				state.updates.checked = true
				state.updates.candidate = candidate
			case "downloading":
				state.updates.operation = &updateOperation{
					download: true,
					cancel:   func() {},
					progress: updater.Progress{Done: 5 << 20, Total: 14 << 20, Full: true},
				}
			}

			session, err := headless.Open(newConfig(state), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			driver := session.Driver()

			state.openUpdatePreferences()
			if err := driver.Resize(tc.width, tc.height); err != nil {
				t.Fatal(err)
			}
			snap := driver.Snapshot()
			if problems := headless.CheckLayout(snap); len(problems) != 0 {
				t.Fatalf("%s layout problems: %+v", tc.name, problems)
			}

			// Verify toggle rows and status area do not overlap vertically.
			chanHit := mustFindHit(t, snap, updateChannelScope.At(0))
			srcHit := mustFindHit(t, snap, updateSourceScope.At(0))
			startupHit := mustFindHit(t, snap, autoCheckUpdatesID)
			autoHit := mustFindHit(t, snap, updateAutoID)
			statusHit := mustFindHit(t, snap, updateStatusID)

			if chanHit.Bounds.Y+chanHit.Bounds.Height > srcHit.Bounds.Y+0.5 {
				t.Fatalf("channel hit %+v overlaps source hit %+v", chanHit.Bounds, srcHit.Bounds)
			}
			if srcHit.Bounds.Y+srcHit.Bounds.Height > startupHit.Bounds.Y+0.5 {
				t.Fatalf("source hit %+v overlaps startup toggle %+v", srcHit.Bounds, startupHit.Bounds)
			}
			if startupHit.Bounds.Y+startupHit.Bounds.Height > autoHit.Bounds.Y+0.5 {
				t.Fatalf("startup toggle %+v overlaps auto-update toggle %+v", startupHit.Bounds, autoHit.Bounds)
			}
			if autoHit.Bounds.Y+autoHit.Bounds.Height > statusHit.Bounds.Y+0.5 {
				t.Fatalf("auto-update toggle %+v overlaps status area %+v", autoHit.Bounds, statusHit.Bounds)
			}

			if shotDir != "" && tc.shotName != "" {
				outPath := filepath.Join(shotDir, tc.shotName)
				if err := session.Screenshot(outPath); err != nil && !strings.Contains(err.Error(), "no offscreen renderer") {
					t.Fatalf("screenshot %s: %v", outPath, err)
				}
			}
		})
	}
}

func assertSegmentChecked(t *testing.T, snap app.Snapshot, id gfx.ID, want bool) {
	t.Helper()
	hit := mustFindHit(t, snap, id)
	if hit.Checked != want {
		t.Fatalf("hit %q checked = %v, want %v", hit.Label, hit.Checked, want)
	}
}

func mustFindHit(t *testing.T, snap app.Snapshot, id gfx.ID) gfx.Hit {
	t.Helper()
	for _, hit := range snap.Hits {
		if hit.ID == id {
			return hit
		}
	}
	t.Fatalf("missing expected hit target %v", id)
	return gfx.Hit{}
}

func realEngineSafeNames(svc updateService) []string {
	if eng, ok := svc.(*updater.Engine); ok {
		return eng.SourceNames()
	}
	return nil
}
