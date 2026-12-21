package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/recovery"
)

type recoveryRestoreOutcome uint8

const (
	recoveryMissing recoveryRestoreOutcome = iota
	recoveryLoaded
	recoveryLoadFailed
)

func (state *model) restoreRecovery(explicitActive *document.Document) {
	state.restoreRecoveryWithStatus(explicitActive)
}

func (state *model) restoreRecoveryWithStatus(explicitActive *document.Document) recoveryRestoreOutcome {
	if state.recoveryPath == "" {
		return recoveryMissing
	}
	stored, exists, err := recovery.LoadExisting(state.recoveryPath)
	if !exists {
		return recoveryMissing
	}
	if err != nil {
		state.notice = "Recovery unavailable: " + err.Error()
		return recoveryLoadFailed
	}
	if len(stored.Tabs) == 0 && !stored.Split {
		return recoveryLoaded
	}
	state.lastRecovery = stored
	var recoveredActive *document.Document
	var restoreWarning string
	var historyErr error
	for index, tab := range stored.Tabs {
		doc := state.recoveryDocumentForTab(tab)
		warning, err := state.applyRecoveryTab(doc, tab)
		if warning != "" && restoreWarning == "" {
			restoreWarning = warning
		}
		if err != nil && historyErr == nil {
			historyErr = err
		}
		if index == stored.Active {
			recoveredActive = doc
		}
	}
	if stored.Split {
		state.splitEnabled, state.activePane, state.splitRatio = true, stored.ActivePane, stored.Divider
		if explicitActive != nil && state.paneDocs[0] == explicitActive && state.paneOwner[explicitActive] == 1 {
			// Startup placed the argument on the left before recovery found its owner.
			state.paneDocs[0] = nil
		}
		if recoveredActive != nil {
			state.paneDocs[stored.Tabs[stored.Active].Pane] = recoveredActive
		}
		for pane := range state.paneDocs {
			if state.documentIndex(state.paneDocs[pane]) >= 0 {
				continue
			}
			for _, doc := range state.space.Documents {
				if state.paneOwner[doc] == pane {
					state.paneDocs[pane] = doc
					break
				}
			}
			if state.documentIndex(state.paneDocs[pane]) < 0 {
				if recoveredActive == nil {
					state.paneDocs[pane] = state.space.Current()
					continue
				}
				// The recovered tab may have replaced the startup blank tab.
				// Keep the missing pane independent of the other pane's draft.
				blank := state.space.NewDocument()
				state.paneOwner[blank], state.paneDocs[pane] = pane, blank
			}
		}
	} else if recoveredActive != nil {
		state.splitEnabled, state.activePane = false, 0
		state.paneDocs = [2]*document.Document{recoveredActive}
		if explicitActive == nil {
			state.focusViewRequested, state.focusViewArmed = true, true
		}
	}
	selected := recoveredActive
	if stored.Split {
		selected = state.paneDocs[state.activePane]
	}
	if explicitActive != nil {
		pane := 0
		if state.splitEnabled {
			pane = state.paneOwner[explicitActive]
			state.focusViewRequested, state.focusViewArmed = true, true
		}
		state.activePane, state.paneDocs[pane] = pane, explicitActive
		selected = explicitActive
	}
	if index := state.documentIndex(selected); index >= 0 {
		state.space.Select(index)
	}
	if len(stored.Tabs) != 0 {
		state.notice = fmt.Sprintf("Recovered %d unsaved document(s)", len(stored.Tabs))
		if restoreWarning != "" {
			state.notice = restoreWarning + "; " + state.notice
		}
	}
	if historyErr != nil {
		state.notice += "; " + historyErr.Error()
	}
	return recoveryLoaded
}

// recoveryDocumentForTab finds the clean tab that already holds the recorded
// bytes, or creates a recovered document. It preserves the exact decoding a tab
// opened with a different decoder must not be reused for.
func (state *model) recoveryDocumentForTab(tab recovery.Tab) *document.Document {
	if tab.Path != "" {
		encoding := document.UTF8
		if tab.DiskEncoding.IsLegacy() {
			encoding = tab.DiskEncoding
		}
		if err := state.space.OpenRecorded(tab.Path, encoding); err == nil {
			candidate := state.space.Current()
			// Matching bytes can decode differently in a tab already open.
			if candidate.Path == tab.Path && !candidate.Dirty() &&
				candidate.DiskDigest() == tab.DiskDigest && candidate.SavedEncoding() == tab.DiskEncoding {
				return candidate
			}
		}
	}
	name := tab.Name
	if tab.Path != "" {
		name = "Recovered " + filepath.Base(tab.Path)
	}
	doc := document.New(name)
	state.space.AddRecovered(doc)
	return doc
}

// applyRecoveryTab installs one recorded tab into an already-resolved document.
// The restore edits are real undoable edits on the document's bound source; the
// returned historyErr is reported once by the caller.
func (state *model) applyRecoveryTab(doc *document.Document, tab recovery.Tab) (warning string, historyErr error) {
	doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
	doc.Editor.Insert(tab.Content)
	doc.Editor.SetSelection(text.Range{Start: tab.SelectionStart, End: tab.SelectionEnd})
	// A caret already at the end does not separate recovery from the next keystroke.
	doc.Editor.BreakUndoGroup()
	doc.SetEncoding(tab.Encoding)
	if err := doc.RestoreLineEndings(tab.LineEnding, tab.LineEndings); err != nil {
		warning = "Recovery EOL unavailable: " + err.Error()
	}
	if tab.LanguageSelected {
		state.languages[doc] = tab.Language
		state.configureCode(doc)
	}
	doc.MarkRecovered()
	state.recoveredDocCount++
	if err := state.applyFoldHeaders(doc, tab.FoldedHeaders); err != nil && warning == "" {
		warning = "Recovery fold unavailable: " + err.Error()
	}
	state.readOnly[doc] = tab.ReadOnly
	state.pinned[doc] = tab.Pinned
	if tab.TabColor > 0 {
		state.tabColors[doc] = tab.TabColor
	}
	state.paneOwner[doc] = tab.Pane
	// Consume the restore edits once and keep the explicit unavailable error.
	_, historyErr = doc.ChangeHistory()
	return warning, historyErr
}

// restoreDetachedRecovery restores tabs recorded by another window into plain
// tabs of this one. Pane layout is intentionally not replayed: the crashed
// window's split belongs to that window, not to the survivor.
func (state *model) restoreDetachedRecovery(stored recovery.State) int {
	restored := 0
	for _, tab := range stored.Tabs {
		doc := state.recoveryDocumentForTab(tab)
		state.applyRecoveryTab(doc, tab)
		if !state.splitEnabled {
			state.paneOwner[doc] = 0
		}
		restored++
	}
	if !state.splitEnabled && (state.paneDocs[0] == nil || state.documentIndex(state.paneDocs[0]) < 0) {
		state.paneDocs[0] = state.space.Current()
	}
	return restored
}

func (state *model) recoveryTab(doc *document.Document) recovery.Tab {
	selection := doc.Editor.Selection()
	if doc.Editor.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	mode, selected := state.languages[doc]
	return recovery.Tab{
		Path: doc.DiskPath(), Name: doc.Name, Content: state.cachedDocText(doc),
		Language: mode, LanguageSelected: selected, FoldedHeaders: state.foldHeaders(doc),
		Encoding: doc.Encoding(), DiskEncoding: doc.SavedEncoding(), LineEnding: doc.LineEnding(), LineEndings: doc.EOLSequence(), DiskDigest: doc.DiskDigest(),
		SelectionStart: selection.Start, SelectionEnd: selection.End,
		Pane: state.paneOwner[doc], ReadOnly: state.readOnly[doc], Pinned: state.isPinned(doc), TabColor: state.tabColors[doc],
	}
}

func (state *model) currentRecovery() recovery.State {
	result := recovery.State{Active: -1}
	if state.splitEnabled {
		result.Split, result.ActivePane, result.Divider = true, state.activePane, state.splitRatio
	}
	for _, doc := range state.space.Documents {
		if tab, ok := state.recoverySnapshot(doc); ok {
			if !result.Split {
				// The live owner still determines where this tab goes if split view returns.
				tab.Pane = 0
			}
			result.Tabs = append(result.Tabs, tab)
			if result.Active == -1 || doc == state.space.Current() {
				result.Active = len(result.Tabs) - 1
			}
		}
	}
	return result
}

func (state *model) recoverySnapshot(doc *document.Document) (recovery.Tab, bool) {
	// Lightweight (16-64 MiB) documents exceed this record's size budget; their
	// unsaved edits are checkpointed by light_recovery.go instead.
	if doc.Lightweight() || doc.LargeFile() != nil || (state.isLiveStreamDoc(doc) && state.isReadOnly(doc)) {
		return recovery.Tab{}, false
	}
	// Text, selection and EOL labels must all come from the same side of preedit.
	if state.provisional.doc == doc {
		if tab := state.provisional.recoveryTab; tab != nil {
			return *tab, true
		}
		return recovery.Tab{}, false
	}
	if tab, tracked := state.legacyRecovery[doc]; tracked {
		if _, composing := doc.Editor.Composition(); composing {
			if tab != nil {
				return *tab, true
			}
			return recovery.Tab{}, false
		}
		// Editor commands can settle a legacy mark outside the native event handler.
		delete(state.legacyRecovery, doc)
	}
	if !doc.Dirty() {
		return recovery.Tab{}, false
	}
	return state.recoveryTab(doc), true
}

func recoveryEqual(first, second recovery.State) bool {
	if first.Active != second.Active || first.Split != second.Split || first.ActivePane != second.ActivePane || first.Divider != second.Divider || len(first.Tabs) != len(second.Tabs) {
		return false
	}
	for index, tab := range first.Tabs {
		other := second.Tabs[index]
		if tab.Path != other.Path || tab.Name != other.Name || tab.Content != other.Content || tab.Encoding != other.Encoding ||
			tab.Language != other.Language || tab.LanguageSelected != other.LanguageSelected || !slices.Equal(tab.FoldedHeaders, other.FoldedHeaders) ||
			tab.DiskEncoding != other.DiskEncoding || tab.LineEnding != other.LineEnding || tab.LineEndings != other.LineEndings ||
			tab.DiskDigest != other.DiskDigest || tab.SelectionStart != other.SelectionStart || tab.SelectionEnd != other.SelectionEnd ||
			tab.Pane != other.Pane || tab.ReadOnly != other.ReadOnly || tab.Pinned != other.Pinned || tab.TabColor != other.TabColor {
			return false
		}
	}
	return true
}

func (state *model) snapshotRecovery() {
	state.queueRecovery(false)
	state.checkpointLightRecovery()
}

func (state *model) queueRecovery(retry bool) {
	if state.recoveryWriter == nil || state.closingAccepted {
		return
	}
	current := state.currentRecovery()
	if recoveryEqual(current, state.lastRecovery) {
		if retry {
			state.recoveryWriter.RetryFailed()
		}
		return
	}
	state.lastRecovery = current
	state.recoveryWriter.Submit(current)
}

func (state *model) observeRecoveryError() {
	if state.recoveryWriter == nil {
		return
	}
	err, finished := state.recoveryWriter.Status()
	if err != nil {
		state.notice = "Recovery failed: " + err.Error()
	} else if finished && (strings.HasPrefix(state.notice, "Recovery failed: ") ||
		strings.HasPrefix(state.notice, "Recovery unavailable: ")) {
		state.notice = ""
	}
}
