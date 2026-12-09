package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/update"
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

func TestAutoUpdateSourceAndChannelSwitchCoalescesCheckAndChainsDownload(t *testing.T) {
	origChannel, origFeed, origKey, origBetaKey := buildinfo.Channel, buildinfo.FeedURL, buildinfo.PublicKey, buildinfo.BetaPublicKey
	t.Cleanup(func() {
		buildinfo.Channel, buildinfo.FeedURL, buildinfo.PublicKey, buildinfo.BetaPublicKey = origChannel, origFeed, origKey, origBetaKey
	})
	buildinfo.Channel = "stable"
	buildinfo.FeedURL = buildinfo.StableFeedURL
	buildinfo.PublicKey = buildinfo.StablePublicKey
	buildinfo.BetaPublicKey = buildinfo.StablePublicKey

	t.Run("fast check under 5s chains directly into auto-download and 5s timer never clears candidate", func(t *testing.T) {
		state := newStartupModel(nil, filepath.Join(t.TempDir(), "settings", "session.json"))
		state.autoUpdate = true
		t.Cleanup(state.closeUpdates)

		state.selectUpdateSource(buildinfo.SourceCNB)
		job := state.updates.operation
		if job == nil || !job.automatic || job.quiet || job.download {
			t.Fatalf("expected foreground automatic Check on source switch, got %+v", job)
		}
		if state.updates.schedule == nil || state.updates.schedule.delay != 5*time.Second || !state.updates.schedule.coalesceInitial {
			t.Fatalf("expected 5s coalesced schedule on source switch, got %+v", state.updates.schedule)
		}

		// Abandon the live network goroutine cleanly and simulate Check completing at T=0.5s with v1.1.5.
		job.mutex.Lock()
		job.abandoned = true
		job.mutex.Unlock()
		job.cancel()

		checks, downloads := 0, 0
		cand := updater.NewCandidateForTest("1.1.5", "1.1.4", 512<<10, 12<<20, "## 中文\n- 双源无缝自动更新\n", "")
		stagingDir := filepath.Join(t.TempDir(), "staging-fast")
		if err := os.MkdirAll(stagingDir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(stagingDir) })
		state.updates.engine = testM6Updater{
			check: func(context.Context) (*updater.Candidate, error) {
				checks++
				return cand, nil
			},
			prepare: func(context.Context, *updater.Candidate, func(updater.Progress)) (*updater.Prepared, error) {
				downloads++
				return updater.NewPreparedForTest(stagingDir), nil
			},
		}
		state.updates.operation = &updateOperation{
			cancel:    func() {},
			automatic: job.automatic,
			quiet:     job.quiet,
			result:    &updateResult{candidate: cand},
		}

		state.consumeUpdate()
		// Must immediately chain into automatic Prepare download!
		waitUpdateResult(t, state)
		if downloads != 1 || state.updates.candidate != cand || state.updates.prepared == nil || !state.updates.autoPrompt {
			t.Fatalf("fast Check did not chain auto-download: downloads=%d cand=%v prepared=%v prompt=%v",
				downloads, state.updates.candidate, state.updates.prepared, state.updates.autoPrompt)
		}

		// When the 5s timer fires later, it must NOT clear candidate or re-run Check.
		state.updates.schedule.due.Store(true)
		state.consumeScheduledUpdate()
		if state.updates.schedule.delay != time.Hour {
			t.Fatalf("schedule after 5s firing = %s, want 1h", state.updates.schedule.delay)
		}
		if state.updates.operation != nil || checks != 0 || state.updates.candidate != cand || state.updates.prepared == nil {
			t.Fatalf("5s coalesced timer caused redundant check or cleared candidate: op=%v checks=%d cand=%v prepared=%v",
				state.updates.operation, checks, state.updates.candidate, state.updates.prepared)
		}
	})

	t.Run("slow primary timeout fallback over 5s still triggers automatic download on completion", func(t *testing.T) {
		state := newStartupModel(nil, filepath.Join(t.TempDir(), "settings", "session.json"))
		state.autoUpdate = true
		t.Cleanup(state.closeUpdates)

		state.selectUpdateChannel("beta")
		liveJob := state.updates.operation
		if liveJob == nil || !liveJob.automatic || liveJob.download {
			t.Fatalf("expected automatic Check job on channel switch, got %+v", liveJob)
		}
		liveJob.mutex.Lock()
		liveJob.abandoned = true
		liveJob.mutex.Unlock()
		liveJob.cancel()

		simJob := &updateOperation{
			cancel:    func() {},
			automatic: liveJob.automatic,
			quiet:     liveJob.quiet,
		}
		state.updates.operation = simJob

		// At T=5s, Check is still waiting on the primary source 12s timeout.
		state.updates.schedule.due.Store(true)
		state.consumeScheduledUpdate()
		if state.updates.schedule.delay != time.Hour || state.updates.operation != simJob || !simJob.automatic {
			t.Fatalf("5s firing during slow Check broke schedule or job: schedule=%+v op=%+v", state.updates.schedule, state.updates.operation)
		}

		// At T=12.5s, fallback source succeeds with Beta candidate -> must still chain automatic download!
		downloads := 0
		cand := updater.NewCandidateForTest("0.1.0-beta.5", "", 0, 14<<20, "", "")
		stagingDir := filepath.Join(t.TempDir(), "staging-slow")
		if err := os.MkdirAll(stagingDir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(stagingDir) })
		state.updates.engine = testM6Updater{
			prepare: func(context.Context, *updater.Candidate, func(updater.Progress)) (*updater.Prepared, error) {
				downloads++
				return updater.NewPreparedForTest(stagingDir), nil
			},
		}
		simJob.result = &updateResult{candidate: cand}

		state.consumeUpdate()
		waitUpdateResult(t, state)
		if downloads != 1 || state.updates.prepared == nil || !state.updates.autoPrompt {
			t.Fatalf("12.5s fallback Check lost automatic download: downloads=%d prepared=%v prompt=%v",
				downloads, state.updates.prepared, state.updates.autoPrompt)
		}
	})
}

func TestUpdateStatusDistinguishesSignatureFromMixedMultiSourceErrors(t *testing.T) {
	state := newStartupModel(nil, filepath.Join(t.TempDir(), "settings", "session.json"))
	session, err := headless.Open(newConfig(state), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	driver := session.Driver()

	mixedErr := &updater.MultiSourceError{
		Stage: "check",
		Attempts: []updater.SourceAttemptError{
			{Source: updater.SourceCNB, Err: fmt.Errorf("cnb mirror skew: %w", update.ErrSignature)},
			{Source: updater.SourceGitHub, Err: context.DeadlineExceeded},
		},
	}
	bothSigErr := &updater.MultiSourceError{
		Stage: "check",
		Attempts: []updater.SourceAttemptError{
			{Source: updater.SourceCNB, Err: update.ErrSignature},
			{Source: updater.SourceGitHub, Err: update.ErrSignature},
		},
	}

	state.chineseUI = true
	state.language = "zh-CN"
	state.updates.err = bothSigErr
	if got := state.updateStatus(); got != "更新签名验证失败" {
		t.Fatalf("both-signature zh status = %q, want 更新签名验证失败", got)
	}

	state.updates.err = mixedErr
	gotMixedZH := state.updateStatus()
	if gotMixedZH == "更新签名验证失败" || !strings.HasPrefix(gotMixedZH, "更新失败：") || !strings.Contains(gotMixedZH, "cnb") || !strings.Contains(gotMixedZH, "github") {
		t.Fatalf("mixed error zh status = %q; must not misreport as pure signature rejection", gotMixedZH)
	}

	state.chineseUI = false
	state.language = "en"
	gotMixedEN := state.updateStatus()
	if gotMixedEN == "Update signature rejected" || !strings.HasPrefix(gotMixedEN, "Update failed: ") || !strings.Contains(gotMixedEN, "cnb") || !strings.Contains(gotMixedEN, "github") {
		t.Fatalf("mixed error en status = %q; must not misreport as pure signature rejection", gotMixedEN)
	}

	state.openUpdatePreferences()
	for _, size := range [][2]int{{940, 620}, {640, 400}} {
		if err := driver.Resize(size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		if problems := headless.CheckLayout(driver.Snapshot()); len(problems) != 0 {
			t.Fatalf("mixed error status layout (%dx%d) problems: %+v", size[0], size[1], problems)
		}
	}
}
