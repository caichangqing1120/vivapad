package main

import (
	"errors"
	"path/filepath"

	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/recovery"
	"vivapad/internal/session"
)

func (state *model) overflowSessionDraftIndex() (int, bool) {
	if state.independentWindow || state.sessionPath == "" || !state.restorePreviousSession {
		return -1, false
	}
	_, drafts := state.buildSessionCloseState()
	if len(drafts.Tabs) == 0 {
		return -1, false
	}
	if err := session.CheckDraftsSize(drafts); !errors.Is(err, session.ErrDraftsTooLarge) {
		return -1, false
	}
	bestIndex, bestSize := -1, -1
	for index, doc := range state.space.Documents {
		if doc.Dirty() && !state.updates.approved[doc] && state.willStoreInSession(doc) {
			size := len(doc.Editor.String())
			if size > bestSize {
				bestIndex, bestSize = index, size
			}
		}
	}
	if bestIndex >= 0 {
		return bestIndex, true
	}
	return -1, false
}

func (state *model) canPreserveUpdateDrafts() bool {
	return !state.independentWindow && state.sessionPath != "" && state.restorePreviousSession && !state.updates.downgrade
}

func (state *model) willStoreInSession(doc *document.Document) bool {
	if doc == nil || state.independentWindow || state.sessionPath == "" {
		return false
	}
	if !state.restorePreviousSession {
		return false
	}
	// Lightweight documents use the separate light-recovery journal; the JSON
	// draft record is capped at 32 MiB and would reject them anyway.
	if doc.Lightweight() || doc.LargeFile() != nil {
		return false
	}
	if state.updates.restarting {
		if state.updates.downgrade || state.updates.approved[doc] {
			return false
		}
		if doc.DiskPath() != "" {
			return true
		}
		return doc.Dirty()
	}
	if doc.DiskPath() != "" {
		if !doc.Dirty() {
			return true
		}
		return state.restoreUnsavedChanges
	}
	if !doc.Dirty() {
		return false
	}
	return state.restoreTemporaryFiles
}

func (state *model) sessionDraftSnapshot(doc *document.Document, tabIndex int) (session.DraftTab, bool) {
	// See willStoreInSession: lightweight drafts are recovered by the light
	// checkpoint journal, not by the capped session-draft record.
	if doc.Lightweight() || doc.LargeFile() != nil {
		return session.DraftTab{}, false
	}
	pane := 0
	if state.closingSplit {
		pane = state.closingOwners[doc]
	}
	fromRecovery := func(tab *recovery.Tab) (session.DraftTab, bool) {
		if tab == nil {
			return session.DraftTab{}, false
		}
		return session.DraftTab{
			Index:            tabIndex,
			Path:             tab.Path,
			Name:             tab.Name,
			Content:          tab.Content,
			Encoding:         tab.Encoding,
			DiskEncoding:     tab.DiskEncoding,
			Language:         tab.Language,
			LanguageSelected: tab.LanguageSelected,
			FoldedHeaders:    append([]int(nil), tab.FoldedHeaders...),
			LineEnding:       tab.LineEnding,
			LineEndings:      tab.LineEndings,
			DiskDigest:       tab.DiskDigest,
			SelectionStart:   tab.SelectionStart,
			SelectionEnd:     tab.SelectionEnd,
			Pane:             pane,
			ReadOnly:         tab.ReadOnly,
			Pinned:           tab.Pinned,
			RTL:              doc.RTL,
			TabColor:         tab.TabColor,
		}, true
	}
	if state.provisional.doc == doc {
		return fromRecovery(state.provisional.recoveryTab)
	}
	if tab, tracked := state.legacyRecovery[doc]; tracked {
		if _, composing := doc.Editor.Composition(); composing {
			return fromRecovery(tab)
		}
		delete(state.legacyRecovery, doc)
	}
	if !doc.Dirty() {
		return session.DraftTab{}, false
	}
	selection := doc.Editor.Selection()
	if doc.Editor.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	mode, selected := state.languages[doc]
	return session.DraftTab{
		Index:            tabIndex,
		Path:             doc.DiskPath(),
		Name:             doc.Name,
		Content:          doc.Editor.String(),
		Encoding:         doc.Encoding(),
		DiskEncoding:     doc.SavedEncoding(),
		Language:         mode,
		LanguageSelected: selected,
		FoldedHeaders:    state.foldHeaders(doc),
		LineEnding:       doc.LineEnding(),
		LineEndings:      doc.EOLSequence(),
		DiskDigest:       doc.DiskDigest(),
		SelectionStart:   selection.Start,
		SelectionEnd:     selection.End,
		Pane:             pane,
		ReadOnly:         state.readOnly[doc],
		Pinned:           state.isPinned(doc),
		RTL:              doc.RTL,
		TabColor:         state.tabColors[doc],
	}, true
}

func (state *model) restoreSessionDrafts(explicitActive *document.Document, storedPaths []string) {
	if state.sessionDraftsPath == "" {
		return
	}
	drafts, err := session.LoadDrafts(state.sessionDraftsPath)
	if err != nil {
		state.unrestoredDrafts = true
		state.notice = "Session drafts not restored: " + err.Error()
		return
	}
	if len(drafts.Tabs) == 0 && !drafts.Split {
		return
	}
	tempSlots := make(map[int]bool, len(drafts.Tabs))
	for _, tab := range drafts.Tabs {
		if tab.Path == "" {
			tempSlots[tab.Index] = true
		}
	}
	pathSlot := make(map[string]int, len(storedPaths))
	nextSlot := 0
	for _, path := range storedPaths {
		for tempSlots[nextSlot] {
			nextSlot++
		}
		pathSlot[path] = nextSlot
		nextSlot++
	}
	docSlot := make(map[*document.Document]int, len(state.space.Documents)+len(drafts.Tabs))
	for _, doc := range state.space.Documents {
		if slot, ok := pathSlot[doc.Path]; ok {
			docSlot[doc] = slot
		}
	}
	restoredDocs := make([]*document.Document, len(drafts.Tabs))
	var restoreWarning string
	var historyErr error
	for index, tab := range drafts.Tabs {
		var doc *document.Document
		if tab.Path != "" {
			for _, existing := range state.space.Documents {
				if existing.Path == tab.Path {
					if !existing.Dirty() && existing.DiskDigest() == tab.DiskDigest && existing.SavedEncoding() == tab.DiskEncoding {
						doc = existing
					}
					break
				}
			}
			if doc == nil {
				encoding := document.UTF8
				if tab.DiskEncoding.IsLegacy() {
					encoding = tab.DiskEncoding
				}
				if err := state.space.OpenRecorded(tab.Path, encoding); err == nil {
					candidate := state.space.Current()
					if candidate.Path == tab.Path && !candidate.Dirty() &&
						candidate.DiskDigest() == tab.DiskDigest && candidate.SavedEncoding() == tab.DiskEncoding {
						doc = candidate
					}
				}
			}
		}
		if doc == nil {
			name := tab.Name
			if tab.Path != "" {
				name = "Recovered " + filepath.Base(tab.Path)
			}
			wasSoleBlank := state.space.IsSoleBlankUntitled()
			doc = document.New(name)
			state.space.AddRecovered(doc)
			docSlot[doc] = tab.Index
			if explicitActive == nil && !wasSoleBlank {
				last := len(state.space.Documents) - 1
				insertAt := last
				for pos := 0; pos < last; pos++ {
					if slot, ok := docSlot[state.space.Documents[pos]]; ok && slot > tab.Index {
						insertAt = pos
						break
					}
				}
				if insertAt < last {
					copy(state.space.Documents[insertAt+1:last+1], state.space.Documents[insertAt:last])
					state.space.Documents[insertAt] = doc
				}
			}
		}
		doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
		doc.Editor.Insert(tab.Content)
		doc.Editor.SetSelection(text.Range{Start: tab.SelectionStart, End: tab.SelectionEnd})
		if tab.Path == "" {
			if err := doc.ClearChangeHistory(); err != nil && historyErr == nil {
				historyErr = err
			}
		} else {
			doc.Editor.BreakUndoGroup()
		}
		doc.SetEncoding(tab.Encoding)
		if err := doc.RestoreLineEndings(tab.LineEnding, tab.LineEndings); err != nil && restoreWarning == "" {
			restoreWarning = "Session draft EOL unavailable: " + err.Error()
		}
		if tab.LanguageSelected {
			state.languages[doc] = tab.Language
			state.configureCode(doc)
		}
		doc.MarkRecovered()
		if err := state.applyFoldHeaders(doc, tab.FoldedHeaders); err != nil && restoreWarning == "" {
			restoreWarning = "Session draft fold unavailable: " + err.Error()
		}
		state.readOnly[doc] = tab.ReadOnly
		state.pinned[doc] = tab.Pinned
		doc.RTL = tab.RTL
		if tab.TabColor > 0 {
			state.tabColors[doc] = tab.TabColor
		}
		state.paneOwner[doc] = tab.Pane
		if _, err := doc.ChangeHistory(); err != nil && historyErr == nil {
			historyErr = err
		}
		restoredDocs[index] = doc
	}
	if drafts.Split {
		state.splitEnabled, state.activePane, state.splitRatio = true, drafts.ActivePane, drafts.Divider
		if explicitActive != nil && state.paneDocs[0] == explicitActive && state.paneOwner[explicitActive] == 1 {
			state.paneDocs[0] = nil
		}
		if drafts.LeftActive >= 0 && restoredDocs[drafts.LeftActive] != nil {
			state.paneDocs[0] = restoredDocs[drafts.LeftActive]
		}
		if drafts.RightActive >= 0 && restoredDocs[drafts.RightActive] != nil {
			state.paneDocs[1] = restoredDocs[drafts.RightActive]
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
				blank := state.space.NewDocument()
				state.paneOwner[blank], state.paneDocs[pane] = pane, blank
			}
		}
		if explicitActive == nil {
			if index := state.documentIndex(state.paneDocs[state.activePane]); index >= 0 {
				state.space.Select(index)
			}
		}
	} else if explicitActive == nil {
		if drafts.Active >= 0 && restoredDocs[drafts.Active] != nil {
			state.paneDocs[0] = restoredDocs[drafts.Active]
		} else if state.documentIndex(state.paneDocs[0]) < 0 {
			state.paneDocs[0] = state.space.Current()
		}
		if index := state.documentIndex(state.paneDocs[0]); index >= 0 {
			state.space.Select(index)
		}
	}
	if explicitActive != nil {
		pane := 0
		if state.splitEnabled {
			pane = state.paneOwner[explicitActive]
			state.focusViewRequested, state.focusViewArmed = true, true
		}
		state.activePane, state.paneDocs[pane] = pane, explicitActive
		if index := state.documentIndex(explicitActive); index >= 0 {
			state.space.Select(index)
		}
	}
	if restoreWarning != "" {
		state.notice = restoreWarning
	}
	if historyErr != nil {
		if state.notice != "" {
			state.notice += "; "
		}
		state.notice += historyErr.Error()
	}
}
