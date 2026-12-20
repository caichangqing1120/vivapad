package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"vivapad/internal/crashguard"

	"vivapad/internal/buildinfo"
	"vivapad/internal/document"
	"vivapad/internal/updater"
)

const checkUpdatesCommand = "Check for Updates..."

var (
	copyUpdateCommandID = tree.ID(page, "copy-update-command")
	copyDiagnosticsID   = tree.ID(page, "copy-diagnostics")
	checkUpdateID       = tree.ID(page, "check-update")
	downloadUpdateID    = tree.ID(page, "download-update")
	cancelUpdateID      = tree.ID(page, "cancel-update")
	installUpdateID     = tree.ID(page, "install-update")
	updateProgressID    = tree.ID(page, "update-progress")
	updateProjectID     = tree.ID(page, "update-project")
	updateIssuesID      = tree.ID(page, "update-issues")
	updateStatusID      = tree.ID(page, "update-status")
	updateAutoID        = tree.ID(page, "update-auto")
	updateChannelScope  = tree.Sub(page, tree.Name("update-channel"))
	updateSourceScope   = tree.Sub(page, tree.Name("update-source"))
	downgradeContinueID = tree.ID(page, "update-downgrade-continue")
	downgradeCancelID   = tree.ID(page, "update-downgrade-cancel")
	autoInstallID       = tree.ID(page, "auto-update-install")
	autoLaterID         = tree.ID(page, "auto-update-later")
	autoHeaderCloseID   = tree.ID(page, "auto-update-header-close")
	autoNotesLinkID     = tree.ID(page, "auto-update-notes-link")
	updateNotesID       = tree.ID(page, "update-notes-summary")
	updateNotesLinkID   = tree.ID(page, "update-notes-link")
	updateBuildScope    = tree.Sub(page, tree.Name("update-build-info"))
)

type updateService interface {
	Check(context.Context) (*updater.Candidate, error)
	Prepare(context.Context, *updater.Candidate, func(updater.Progress)) (*updater.Prepared, error)
	Install(*updater.Prepared, func()) error
}

type updateUI struct {
	engine            updateService
	candidate         *updater.Candidate
	prepared          *updater.Prepared
	operation         *updateOperation
	err               error
	checked           bool
	copiedUntil       time.Time
	buildRows         []string
	restarting        bool
	approved          map[*document.Document]bool
	schedule          *updateSchedule
	autoPrompt        bool
	downgrade         bool
	downgradePrompt   bool
	downgradeApproved bool
}

func defaultUpdateChannel() string {
	if buildinfo.Channel == "beta" {
		return "beta"
	}
	return "stable"
}

func defaultUpdateSource() string {
	return buildinfo.SourceGitHub
}

type updateSchedule struct {
	timer           *time.Timer
	due             atomic.Bool
	delay           time.Duration
	coalesceInitial bool
}

type updateResult struct {
	candidate *updater.Candidate
	prepared  *updater.Prepared
	err       error
}

type updateOperation struct {
	cancel                     context.CancelFunc
	download, quiet, automatic bool
	canceled                   bool
	mutex                      sync.Mutex
	progress                   updater.Progress
	result                     *updateResult
	abandoned                  bool
}

func (state *model) openUpdatePreferences() {
	state.preferencesOpen, state.preferencesPage = true, preferencesAboutPage
	state.preferencesNotice = ""
	state.openPrintPreferenceFields()
	state.syncAdminSaveCacheDraft()
	state.invalidator.Invalidate()
}

func (state *model) startUpdateAtLaunch() {
	state.beginUpdate(false, true, false)
}

func (state *model) startUpdate(download bool) {
	state.updates.autoPrompt = false
	state.beginUpdate(download, false, false)
}

func (state *model) resetUpdateChannelOrSourceState() {
	state.closeUpdates()
	panel := &state.updates
	panel.engine = nil
	panel.candidate = nil
	panel.checked = false
	panel.err = nil
	panel.downgrade = false
	panel.downgradePrompt = false
	panel.downgradeApproved = false
}

func (state *model) selectUpdateChannel(channel string) {
	if channel == state.updateChannel || channel != "stable" && channel != "beta" {
		return
	}
	state.resetUpdateChannelOrSourceState()
	state.updateChannel = channel
	state.saveGeneralPreferences()
	if state.autoUpdate {
		state.updates.autoPrompt = false
		state.beginUpdate(false, false, true)
		state.startAutomaticUpdates(5 * time.Second)
		if state.updates.schedule != nil {
			state.updates.schedule.coalesceInitial = true
		}
	} else {
		state.startUpdate(false)
	}
}

func (state *model) selectUpdateSource(source string) {
	current := state.updateSource
	if current == "" {
		current = defaultUpdateSource()
	}
	if source == current || (source != buildinfo.SourceGitHub && source != buildinfo.SourceCNB) {
		return
	}
	state.resetUpdateChannelOrSourceState()
	state.updateSource = source
	state.saveGeneralPreferences()
	if state.autoUpdate {
		state.updates.autoPrompt = false
		state.beginUpdate(false, false, true)
		state.startAutomaticUpdates(5 * time.Second)
		if state.updates.schedule != nil {
			state.updates.schedule.coalesceInitial = true
		}
	} else {
		state.startUpdate(false)
	}
}

func (state *model) startAutomaticUpdates(delay time.Duration) {
	if !state.autoUpdate || state.independentWindow || state.closingAccepted {
		return
	}
	if current := state.updates.schedule; current != nil {
		current.timer.Stop()
	}
	schedule := &updateSchedule{delay: delay}
	schedule.timer = time.AfterFunc(delay, func() {
		schedule.due.Store(true)
		state.invalidator.Invalidate()
	})
	state.updates.schedule = schedule
}

func (state *model) stopAutomaticUpdates() {
	panel := &state.updates
	if schedule := panel.schedule; schedule != nil {
		schedule.timer.Stop()
		panel.schedule = nil
	}
	panel.autoPrompt = false
	if job := panel.operation; job != nil && job.automatic {
		job.canceled = true
		job.cancel()
	}
}

func (state *model) consumeScheduledUpdate() {
	schedule := state.updates.schedule
	if schedule == nil || !schedule.due.Swap(false) || !state.autoUpdate {
		return
	}
	coalesce := schedule.coalesceInitial
	state.startAutomaticUpdates(time.Hour)
	panel := &state.updates
	if panel.restarting {
		return
	}
	if panel.operation != nil {
		if !panel.operation.download {
			panel.operation.automatic = true
		}
		return
	}
	if coalesce {
		if panel.candidate != nil && panel.prepared == nil && panel.err == nil {
			state.beginUpdate(true, true, true)
			return
		}
		if panel.checked || panel.prepared != nil {
			return
		}
	}
	state.beginUpdate(false, true, true)
}

func (state *model) beginUpdate(download, quiet, automatic bool) {
	panel := &state.updates
	if panel.operation != nil || panel.restarting || (download && (panel.candidate == nil || panel.prepared != nil)) {
		return
	}
	if panel.engine == nil {
		cacheDir := state.storageLayout().RuntimeDir
		if cacheDir == "" && state.preferencesPath != "" {
			cacheDir = filepath.Dir(state.preferencesPath)
		}
		source := state.updateSource
		if source == "" {
			source = defaultUpdateSource()
		}
		buildEndpoints, publicKey := buildinfo.UpdateEndpoints(state.updateChannel, source)
		endpoints := make([]updater.SourceEndpoint, 0, len(buildEndpoints))
		for _, ep := range buildEndpoints {
			endpoints = append(endpoints, updater.SourceEndpoint{
				Name:                  ep.Source,
				FeedURL:               ep.FeedURL,
				ReleaseDownloadPrefix: ep.ReleaseDownloadPrefix,
			})
		}
		engine, err := updater.NewForChannelWithSource(cacheDir, buildinfo.Version, buildinfo.Channel, state.updateChannel, publicKey, endpoints, nil)
		if err != nil {
			if !quiet {
				panel.err = err
			}
			return
		}
		panel.engine = engine
	}
	panel.err = nil
	if !download && (!automatic || panel.prepared == nil) {
		panel.prepared.Close()
		panel.candidate, panel.prepared, panel.checked = nil, nil, false
		panel.autoPrompt = false
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &updateOperation{cancel: cancel, download: download, quiet: quiet, automatic: automatic}
	panel.operation = job
	engine, candidate := panel.engine, panel.candidate
	crashguard.Go(func() {
		var result updateResult
		if download {
			result.prepared, result.err = engine.Prepare(ctx, candidate, func(progress updater.Progress) {
				job.mutex.Lock()
				job.progress = progress
				job.mutex.Unlock()
				state.invalidator.Invalidate()
			})
		} else {
			result.candidate, result.err = engine.Check(ctx)
		}
		if ctx.Err() != nil {
			result.prepared.Close()
			result = updateResult{err: ctx.Err()}
		}
		job.mutex.Lock()
		if job.abandoned {
			result.prepared.Close()
		} else {
			job.result = &result
		}
		job.mutex.Unlock()
		state.invalidator.Invalidate()
	})
}

func (state *model) consumeUpdate() {
	panel := &state.updates
	job := panel.operation
	if job == nil {
		return
	}
	job.mutex.Lock()
	result := job.result
	job.mutex.Unlock()
	if result == nil {
		return
	}
	job.cancel()
	panel.operation = nil
	if job.canceled {
		result.prepared.Close()
		panel.err = context.Canceled
		return
	}
	if job.automatic && !job.download && panel.prepared != nil {
		if result.err != nil || result.candidate == nil || panel.candidate != nil && result.candidate.Version() == panel.candidate.Version() {
			return
		}
		panel.prepared.Close()
		panel.prepared, panel.autoPrompt = nil, false
	}
	panel.err = result.err
	if job.download {
		panel.prepared = result.prepared
		if job.automatic && state.autoUpdate && result.err == nil && result.prepared != nil {
			panel.autoPrompt = true
			if state.canPreserveUpdateDrafts() {
				state.notice = state.tr("Update ready; open tabs and drafts will be restored after restarting", "更新已准备就绪；重启后将恢复打开的标签与草稿")
			} else {
				state.notice = state.tr("Update ready; save your documents before restarting", "更新已准备就绪；重启前请保存文档")
			}
		}
		return
	}
	panel.candidate, panel.checked = result.candidate, result.err == nil
	panel.downgrade = result.candidate != nil && result.candidate.IsDowngrade()
	if job.automatic && state.autoUpdate && result.candidate != nil {
		state.beginUpdate(true, true, true)
	} else if job.quiet && result.candidate != nil {
		state.notice = fmt.Sprintf(state.tr("VivaPad %s is available (Help > Check for Updates)", "VivaPad %s 可用（帮助 > 检查更新）"), result.candidate.Version())
	}
}

func (state *model) closeUpdates() {
	state.stopAutomaticUpdates()
	panel := &state.updates
	if job := panel.operation; job != nil {
		job.cancel()
		job.mutex.Lock()
		job.abandoned = true
		if job.result != nil {
			job.result.prepared.Close()
		}
		job.mutex.Unlock()
		panel.operation = nil
	}
	panel.prepared.Close()
	panel.prepared = nil
	panel.downgradePrompt = false
	panel.downgradeApproved = false
}

func (state *model) requestUpdateInstall() {
	panel := &state.updates
	if panel.prepared == nil || panel.engine == nil || state.closeWindow == nil || state.pendingClose >= 0 || panel.restarting || state.overlayModal() {
		return
	}
	if panel.downgrade && !panel.downgradeApproved {
		panel.downgradePrompt = true
		state.invalidator.Invalidate()
		return
	}
	panel.downgradeApproved, panel.downgradePrompt = false, false
	panel.autoPrompt = false
	panel.restarting = true
	panel.approved = make(map[*document.Document]bool)
	state.closePreferences()
	state.closeWindow()
	if panel.restarting && state.allowClose == nil && !state.closingAccepted {
		panel.restarting, panel.approved = false, nil
		state.openUpdatePreferences()
	}
}

func (state *model) finishUpdateInstall(allow func()) {
	panel := &state.updates
	persisted := true
	err := panel.engine.Install(panel.prepared, func() {
		if !state.persistSession() {
			persisted = false
			return
		}
		allow()
	})
	panel.restarting, panel.approved = false, nil
	if err != nil {
		state.clearCloseSnapshot()
		panel.err = err
		state.openUpdatePreferences()
		return
	}
	if !persisted {
		state.clearCloseSnapshot()
		state.invalidator.Invalidate()
	}
}

func shortVersionBadge() string {
	v := strings.TrimPrefix(buildinfo.Version, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" || (v == "0.1.0" && buildinfo.Channel == "development") {
		return "dev"
	}
	parts := strings.Split(v, ".")
	if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
		return "v" + parts[0] + "." + parts[1]
	}
	return "v" + v
}

func diagnosticRows() []string {
	info, _ := debug.ReadBuildInfo()
	details := helpBuildDetails(info, runtime.GOOS, runtime.GOARCH)
	commit := buildinfo.Commit
	if commit == "unknown" {
		commit = details.revision
	}
	return []string{"Version: " + buildinfo.Version + " (" + buildinfo.Channel + ")", "Platform: " + details.platform, "Build Commit: " + commit, "Go: " + runtime.Version(), "Viva: " + details.viva}
}

func (state *model) formatPlatformDisplay() string {
	osLabel := runtime.GOOS
	switch osLabel {
	case "darwin":
		osLabel = "macOS"
	case "windows":
		osLabel = "Windows"
	case "linux":
		osLabel = "Linux"
	}
	return osLabel + " · " + runtime.GOARCH
}

func (state *model) formatBuildCommitDisplay() string {
	info, _ := debug.ReadBuildInfo()
	details := helpBuildDetails(info, runtime.GOOS, runtime.GOARCH)
	commit := buildinfo.Commit
	if commit == "" || commit == "unknown" {
		commit = details.revision
	}
	if commit == "" || commit == "unknown" || commit == "Unavailable" {
		return state.tr("Development", "开发构建")
	}
	if len(commit) > 10 {
		commit = commit[:10]
	}
	return commit
}
