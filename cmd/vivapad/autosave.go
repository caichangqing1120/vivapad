package main

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

const defaultAutoSaveDelayMs = 1500

type autoSaveState struct {
	mode       string
	delayMs    int
	revisions  map[*document.Document]uint64
	lastEditAt map[*document.Document]time.Time
	wakeAt     time.Time
}

var (
	autoSaveModeScope  = tree.Sub(page, tree.Name("preferences-auto-save"))
	autoSaveDelayScope = tree.Sub(page, tree.Name("preferences-auto-save-delay"))
)

func (a *autoSaveState) normalizedMode() string {
	switch a.mode {
	case "afterDelay", "onFocusChange":
		return a.mode
	default:
		return "off"
	}
}

func (a *autoSaveState) delayDuration() time.Duration {
	ms := a.delayMs
	if ms < 500 || ms > 30000 {
		ms = defaultAutoSaveDelayMs
	}
	return time.Duration(ms) * time.Millisecond
}

func (state *model) autoSaveEligible(doc *document.Document) bool {
	if doc == nil || doc.Path == "" || !doc.Dirty() {
		return false
	}
	if state.isReadOnly(doc) || doc.LargeFile() != nil {
		return false
	}
	if state.externalChanges[doc] != "" || state.pendingClose >= 0 || state.pendingReload >= 0 {
		return false
	}
	if doc.Editor != nil && doc.Editor.CompositionActive() {
		return false
	}
	return !state.isPrivateDataPath(doc.Path)
}

func (state *model) tryAutoSaveDocument(doc *document.Document) bool {
	if !state.autoSaveEligible(doc) {
		return false
	}
	if err := doc.Save(doc.Path); err != nil {
		state.notice = state.tr("Auto-save skipped: ", "自动保存已跳过：") + err.Error()
		return false
	}
	state.recordLocalHistory(doc, "autosave")
	state.applyEditorConfigForDoc(doc)
	state.stopMonitorAfterPathChange(doc)
	state.rememberRecent(doc)
	state.gitStatus.invalidate()
	state.notice = state.tr("Auto-saved ", "已自动保存 ") + filepath.Base(doc.Path)
	return true
}

func (state *model) flushQuickNote(doc *document.Document) {
	if state.isQuickNote(doc) && doc.Dirty() {
		state.tryAutoSaveDocument(doc)
	}
}

func (state *model) autoSaveOnDeactivate() {
	all := state.autoSave.normalizedMode() == "onFocusChange"
	savedAny := false
	for _, doc := range state.space.Documents {
		if (all || state.isQuickNote(doc)) && state.tryAutoSaveDocument(doc) {
			savedAny = true
		}
	}
	if savedAny {
		state.invalidator.Invalidate()
	}
}

func (state *model) tickAutoSave() {
	all := state.autoSave.normalizedMode() == "afterDelay"
	if !all && state.notesDir == "" {
		return
	}
	now := time.Now()
	defaultDelay := state.autoSave.delayDuration()
	if state.autoSave.revisions == nil {
		state.autoSave.revisions = make(map[*document.Document]uint64)
		state.autoSave.lastEditAt = make(map[*document.Document]time.Time)
	}
	var nextDeadline time.Time
	recordDeadline := func(at time.Time) {
		if nextDeadline.IsZero() || at.Before(nextDeadline) {
			nextDeadline = at
		}
	}
	for _, doc := range state.space.Documents {
		note := state.isQuickNote(doc)
		if (!all && !note) || !state.autoSaveEligible(doc) {
			delete(state.autoSave.revisions, doc)
			delete(state.autoSave.lastEditAt, doc)
			continue
		}
		delay := defaultDelay
		if note {
			delay = 500 * time.Millisecond
		}
		rev := uint64(0)
		if doc.Editor != nil {
			editRev := doc.Editor.TrackEdits()
			lfRev, _ := doc.Editor.LFLabelRevision()
			rev = editRev ^ (lfRev * 0x9e3779b97f4a7c15)
		}
		prevRev, seen := state.autoSave.revisions[doc]
		if !seen || prevRev != rev {
			state.autoSave.revisions[doc] = rev
			state.autoSave.lastEditAt[doc] = now
			recordDeadline(now.Add(delay))
			continue
		}
		if now.Sub(state.autoSave.lastEditAt[doc]) >= delay {
			state.tryAutoSaveDocument(doc)
			delete(state.autoSave.revisions, doc)
			delete(state.autoSave.lastEditAt, doc)
		} else {
			recordDeadline(state.autoSave.lastEditAt[doc].Add(delay))
		}
	}
	if !nextDeadline.IsZero() && (!now.Before(state.autoSave.wakeAt) || nextDeadline.Before(state.autoSave.wakeAt)) {
		// OnWake runs the maintenance pass, including this check, on the window thread.
		wait := max(time.Millisecond, nextDeadline.Sub(now))
		state.autoSave.wakeAt = nextDeadline
		time.AfterFunc(wait, state.invalidator.Invalidate)
	}
}

func (state *model) paintAutoSavePreferenceRow(canvas *gfx.Canvas, row gfx.Rect) {
	modes := []string{"off", "afterDelay", "onFocusChange"}
	labels := []string{
		state.tr("Off", "关闭"),
		state.tr("After Delay", "延迟保存"),
		state.tr("On Blur", "失焦保存"),
	}
	selected := slices.Index(modes, state.autoSave.normalizedMode())
	if index := state.settingsSegments(canvas, row, state.tr("Auto Save", "自动保存"), autoSaveModeScope, labels, labels, selected); index >= 0 {
		state.autoSave.mode = modes[index]
		if state.autoSave.mode == "afterDelay" && state.autoSave.delayMs == 0 {
			state.autoSave.delayMs = defaultAutoSaveDelayMs
		}
		state.saveGeneralPreferences()
	}
}

func (state *model) paintAutoSaveDelayRow(canvas *gfx.Canvas, row gfx.Rect) {
	delays := []int{500, 1500, 3000, 5000}
	labels := []string{"0.5s", "1.5s", "3s", "5s"}
	cur := state.autoSave.delayMs
	if cur == 0 {
		cur = defaultAutoSaveDelayMs
	}
	selected := slices.Index(delays, cur)
	if index := state.settingsSegments(canvas, row, state.tr("Auto Save delay", "自动保存延迟"), autoSaveDelayScope, labels, labels, selected); index >= 0 {
		state.autoSave.delayMs = delays[index]
		if state.autoSave.normalizedMode() == "off" {
			state.autoSave.mode = "afterDelay"
		}
		state.saveGeneralPreferences()
	}
}
