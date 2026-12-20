package main

import (
	"runtime"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/macro"
	"vivapad/internal/recovery"
)

// compositionOwner is the single app-owned native editor target. It is tracked
// separately from the editor's own capability so focus changes can cancel the
// previous live tentative before a new surface consumes events.
type compositionOwner struct {
	editor *text.Editor
	target gfx.ID
}

// provisionalComposition captures the preedit's rollback metadata and the
// selection anchor that existed before the first update. Full-document string
// snapshots are captured only when select-anchor tracking or macro recording
// needs exact text diffs, keeping normal CJK preedit updates free of redundant
// whole-document copies.
type provisionalComposition struct {
	doc             *document.Document
	base            string
	ordinaryBase    string
	hasBase         bool
	ordinaryChanged bool
	baseRuneCount   int
	baseRev         uint64
	anchor          int
	ordinaryStart   int
	recoveryTab     *recovery.Tab
}

// documentTextInput resolves one of VivaPad's two document editor surfaces. It
// requests tentative composition for this document; other fields remain legacy.
func (state *model) documentTextInput(pane int) *app.TextInput {
	if pane < 0 || pane > 1 || state.markdownPreviewOnlyActive() {
		return nil
	}
	doc := state.paneDocument(pane)
	if doc == nil || doc.Editor == nil {
		state.cancelCompositionOwner()
		return nil
	}
	if doc.LargeFile() != nil {
		return state.largeTextInput(doc, pane)
	}
	target := editorID
	if pane == 1 {
		target = rightEditorID
	}
	if state.isReadOnly(doc) {
		state.cancelDocumentComposition(doc)
		state.reconcileCompositionOwner(target, nil)
		return nil
	}
	state.reconcileCompositionOwner(target, doc.Editor)
	enabled := state.enableDocumentComposition(doc)
	var input *app.TextInput
	switch {
	case state.rectangles[pane].active && state.rectangles[pane].doc == doc:
		input = state.rectangleTextInput(pane)
	case state.multiSelections[pane].active && state.multiSelections[pane].doc == doc:
		input = state.multiSelectionTextInput(pane)
	default:
		input = state.macroTextInput(doc)
	}
	if input == nil {
		return nil
	}
	if handle := input.OnEvent; handle != nil {
		input.OnEvent = func(event app.TextEvent) (app.TextState, error) {
			if event.CompositionPhase == text.CompositionNone && event.Kind == app.TextCommandEvent &&
				event.Command == app.TextUndo && doc.Editor.TentativeCompositionActive() {
				// Undo consumes the preedit before a later command reaches committed history.
				state.cancelDocumentComposition(doc)
				return app.TextStateOf(doc.Editor), nil
			}
			if !state.rectangles[pane].active && !state.multiSelections[pane].active && state.moveShapedTextCommand(pane, doc, event) {
				return app.TextStateOf(doc.Editor), nil
			}
			if event.Kind != app.TextSetMarked || event.CompositionPhase != text.CompositionNone {
				return handle(event)
			}
			if _, composing := doc.Editor.Composition(); composing {
				return handle(event)
			}
			var tab *recovery.Tab
			if !doc.Lightweight() && doc.Dirty() {
				before := state.recoveryTab(doc)
				tab = &before
			}
			next, err := handle(event)
			if _, composing := doc.Editor.Composition(); composing {
				if state.legacyRecovery == nil {
					state.legacyRecovery = make(map[*document.Document]*recovery.Tab)
				}
				state.legacyRecovery[doc] = tab
			}
			return next, err
		}
	}
	if !enabled {
		input.State = app.TextStateOf(doc.Editor)
	}
	return input
}

// resolveTextInput is the provider body for every native text field. The
// wrapper in newConfig reconciles ownership after it so a dialog or non-editor
// target cancels a live document composition exactly once.
func (state *model) resolveTextInput(context app.TextInputContext) *app.TextInput {
	if state.overlayModal() || state.nppImport != nil {
		if pane := paneForTarget(context.ID); pane >= 0 && (context.ID == editorID || context.ID == rightEditorID) {
			if doc := state.paneDocument(pane); doc != nil && doc.LargeFile() != nil {
				return state.largeTextInput(doc, pane)
			}
		}
		if state.overlayModal() {
			return nil
		}
	}
	if modal := state.activeBlockingModal(); modal != nil {
		if modal.inputTarget == nil || !modal.inputTarget(state, context.ID) {
			return nil
		}
	}
	if palette := state.commandPalette; palette != nil {
		if context.ID == paletteInputID {
			return &app.TextInput{Editor: palette.input}
		}
		return nil
	}
	if dialog := state.hexView; dialog != nil {
		return state.hexTextInput(context.ID)
	}
	if dialog := state.nppImport; dialog != nil {
		return dialog.textInput(context.ID)
	}
	if dialog := state.batchConvert; dialog != nil {
		return dialog.textInput(context.ID)
	}
	if state.m5 != nil {
		return state.m5TextInput(context.ID)
	}
	if state.mapper != nil {
		if context.ID == mapperSearchID && !state.mapper.capturing {
			return &app.TextInput{Editor: state.mapper.search}
		}
		return nil
	}
	if state.saveSessionOptionsOpen {
		return nil
	}
	if state.byteRangeOpen {
		if state.byteRangeMode == 2 && context.ID == byteRangeStartID {
			return &app.TextInput{Editor: state.byteRangeStart}
		}
		if state.byteRangeMode == 2 && context.ID == byteRangeEndID {
			return &app.TextInput{Editor: state.byteRangeEnd}
		}
	}
	if state.columnDialogOpen {
		switch context.ID {
		case columnTextID:
			return &app.TextInput{Editor: state.columnText}
		case columnInitialID:
			return &app.TextInput{Editor: state.columnInitial}
		case columnIncrementID:
			return &app.TextInput{Editor: state.columnIncrement}
		case columnRepeatID:
			return &app.TextInput{Editor: state.columnRepeat}
		}
		return nil
	}
	if state.preferencesOpen {
		if context.ID == preferencesSearchID {
			state.ensurePreferencesSearch()
			editor := state.preferencesSearch
			return &app.TextInput{State: app.TextStateOf(editor), OnEvent: func(event app.TextEvent) (app.TextState, error) {
				if event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertNewline || event.Command == app.TextInsertLineBreak) {
					return app.TextStateOf(editor), nil
				}
				event.Apply(editor)
				state.preferencesScrollY = 0
				return app.TextStateOf(editor), nil
			}}
		}
		if state.adminSaveCacheField(context.ID) && state.adminSaveCacheDraft != nil {
			editor := state.adminSaveCacheDraft
			return &app.TextInput{State: app.TextStateOf(editor), OnEvent: func(event app.TextEvent) (app.TextState, error) {
				if event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertNewline || event.Command == app.TextInsertLineBreak) {
					return app.TextStateOf(editor), nil
				}
				event.Apply(editor)
				return app.TextStateOf(editor), nil
			}}
		}
		if state.globalHotkeyField(context.ID) && state.globalHotkeyDraft != nil {
			editor := state.globalHotkeyDraft
			return &app.TextInput{State: app.TextStateOf(editor), OnEvent: func(event app.TextEvent) (app.TextState, error) {
				if event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertNewline || event.Command == app.TextInsertLineBreak) {
					return app.TextStateOf(editor), nil
				}
				event.Apply(editor)
				return app.TextStateOf(editor), nil
			}}
		}
		if state.preferencesPage == preferencesShortcutsPage && context.ID == prefMapperSearchID {
			return &app.TextInput{Editor: state.ensurePrefMapper().search}
		}
		if input := state.prefStyleTextInput(context.ID); input != nil {
			return input
		}
		return state.printPreferenceTextInput(context.ID)
	}
	if state.runDialogOpen {
		if !state.runSaveMode && context.ID == runDialogInputID {
			return &app.TextInput{Editor: state.runInput}
		}
		if state.runSaveMode && context.ID == runDialogNameID {
			return &app.TextInput{Editor: state.runName}
		}
		return nil
	}
	if state.timeSliceUI != nil && state.timeSliceUI.open {
		if ed := state.timeSliceField(context.ID); ed != nil {
			return &app.TextInput{Editor: ed}
		}
		return nil
	}
	if state.draftTrashUI != nil && state.draftTrashUI.open {
		if context.ID == draftTrashFilterID {
			if state.draftTrashUI.filter == nil {
				state.draftTrashUI.filter = text.NewEditor("")
			}
			return &app.TextInput{Editor: state.draftTrashUI.filter}
		}
		return nil
	}
	if state.clipboardRingUI != nil && state.clipboardRingUI.open {
		if context.ID == clipboardRingFilterID {
			return &app.TextInput{Editor: state.ensureClipboardRingUI().filter}
		}
		return nil
	}
	if state.summaryOpen || state.helpMode != noHelp {
		return nil
	}
	if state.webSearchOpen {
		if context.ID == webSearchTemplateID && state.webSearchChoice == "custom" {
			return &app.TextInput{Editor: state.webSearchDraft}
		}
		return nil
	}
	if ed := state.snippetFieldTarget(context.ID); ed != nil {
		return &app.TextInput{Editor: ed}
	}
	if state.windowsDialogOpen {
		return nil
	}
	if state.macroSaveOpen || state.macroRunOpen {
		if state.macroSaveOpen && context.ID == macroNameID {
			return &app.TextInput{Editor: state.macroName}
		}
		if state.macroRunOpen && context.ID == macroCountID {
			return &app.TextInput{Editor: state.macroCount}
		}
		return nil
	}
	if state.hashDialogOpen {
		if state.hashMode == hashFromText && context.ID == hashInputID {
			return &app.TextInput{Editor: state.hashInput}
		}
		return nil
	}
	if state.dateTimeDialogOpen {
		if context.ID == dateTimeFieldID {
			return &app.TextInput{Editor: state.dateTimeDraft}
		}
		return nil
	}
	if state.renameDoc != nil {
		if context.ID == renameFieldID {
			return &app.TextInput{Editor: state.renameField}
		}
		return nil
	}
	if state.renamePlan != nil || state.pendingTrash != nil {
		return nil
	}
	if state.pendingClose >= 0 || state.pendingReload >= 0 || state.replaceConfirmOpen || state.largeReplaceConfirmOpen {
		return nil
	}
	if input := state.statusLanguageTextInput(context.ID); input != nil {
		return input
	}
	if state.tabPicker.open {
		if context.ID == tabPickerInputID {
			return &app.TextInput{Editor: state.ensureTabPickerQuery(), NavigationKeys: true}
		}
		return nil
	}
	if state.functionListVisible && state.activeDock() == "functions" && context.ID == functionFilterID {
		return &app.TextInput{Editor: state.functionFilter}
	}
	state.syncWinAppMenuState()
	if state.menuOpen == 5 && context.ID == languageFilterID {
		return &app.TextInput{Editor: state.ensureLanguageFilter()}
	}
	if state.menuOpen >= 0 || state.menuOverflowOpen || state.winAppMenuOpen {
		return nil
	}
	if state.pipelineVisible() && context.ID == pipelineQueryID {
		return &app.TextInput{Editor: state.ensurePipelineUI().query}
	}
	if state.fileResultsVisible() && context.ID == resultsFilterID {
		return &app.TextInput{Editor: state.ensureResultsFilter()}
	}
	if state.outlineVisible && state.activeDock() == "outline" && context.ID == outlineFilterID {
		return &app.TextInput{Editor: state.ensureOutlineFilter()}
	}
	if state.archiveExplorer.visible && state.activeDock() == "archive" && context.ID == archiveFilterID {
		return &app.TextInput{Editor: state.ensureArchiveFilter()}
	}
	if state.folderVisible && state.activeDock() == "workspace" {
		if context.ID == folderFilterInputID {
			return &app.TextInput{Editor: state.ensureFolderFilter()}
		}
		if context.ID == folderCrudInputID && state.folderOps.mode != folderOpNone && state.folderOps.mode != folderOpDeleteConfirm {
			return &app.TextInput{Editor: state.ensureFolderNameEditor()}
		}
	}
	switch context.ID {
	case editorID:
		return state.documentTextInput(0)
	case rightEditorID:
		return state.documentTextInput(1)
	case queryID:
		return &app.TextInput{State: app.TextStateOf(state.query), OnEvent: func(event app.TextEvent) (app.TextState, error) {
			previous := state.query.String()
			event.Apply(state.query)
			if state.query.String() != previous {
				state.cancelLargeSearch()
				if doc := state.space.Current(); doc.LargeFile() != nil {
					view := state.largeView(doc, state.activePane)
					view.hit = largefile.Match{}
					view.selectHit = false
				}
				if state.largeNoticeDoc != nil {
					if state.notice == state.largeNoticeText {
						state.notice = ""
					}
					state.clearLargeSearchNotice()
				}
				if state.searchOpen && !state.filesDialogOpen {
					state.livePreviewFindMatch()
				}
			}
			return app.TextStateOf(state.query), nil
		}}
	case incrementQueryID:
		return state.incrementalTextInput()
	case replacementID:
		return &app.TextInput{Editor: state.replacement}
	case goToFieldID:
		return &app.TextInput{Editor: state.goToField}
	case filesRootID:
		return &app.TextInput{Editor: state.filesRoot}
	case filesPatternID:
		return &app.TextInput{Editor: state.filesPattern}
	case filesExcludeID:
		return &app.TextInput{Editor: state.filesExclude}
	case logFilterQueryID:
		return &app.TextInput{Editor: state.ensureLogFilter().query}
	case logFilterExcludeID:
		return &app.TextInput{Editor: state.ensureLogFilter().excludeQuery}
	case timeSliceStartID:
		return &app.TextInput{Editor: state.ensureTimeSliceUI().startField}
	case timeSliceEndID:
		return &app.TextInput{Editor: state.ensureTimeSliceUI().endField}
	case csvTableFilterID:
		doc := state.activeCSVTableDoc()
		return &app.TextInput{Editor: state.ensureCSVTable(doc).filter}
	case csvCellInputID:
		doc := state.activeCSVTableDoc()
		return &app.TextInput{Editor: state.ensureCSVTable(doc).cellEditor}
	}
	return nil
}

// reconcileTextOwner tracks (editor,target). A document target resolves its
// pane editor; any other target uses the input's editor or cancels ownership.
func (state *model) reconcileTextOwner(target gfx.ID, input *app.TextInput) {
	var largeDoc *document.Document
	largePane := paneForTarget(target)
	if input != nil && largePane >= 0 && (target == editorID || target == rightEditorID) {
		if doc := state.paneDocument(largePane); doc != nil && doc.LargeFile() != nil {
			largeDoc = doc
		}
	}
	state.cancelLargeCompositionsExcept(largeDoc, largePane)
	if input == nil {
		state.reconcileCompositionOwner(target, nil)
		return
	}
	editor := input.Editor
	if target == editorID || target == rightEditorID {
		if pane := paneForTarget(target); pane >= 0 {
			if doc := state.paneDocument(pane); doc != nil && doc.LargeFile() == nil {
				editor = doc.Editor
			}
		}
	}
	state.reconcileCompositionOwner(target, editor)
}

func (state *model) reconcileCompositionOwner(target gfx.ID, editor *text.Editor) {
	if state.compositionOwner.editor == editor && state.compositionOwner.target == target {
		return
	}
	state.cancelLegacyPreeditAcrossPanes(target)
	state.cancelCompositionOwner()
	state.compositionOwner = compositionOwner{editor: editor, target: target}
}

func (state *model) cancelLegacyPreeditAcrossPanes(target gfx.ID) {
	owner := state.compositionOwner
	from, to := paneForTarget(owner.target), paneForTarget(target)
	if owner.editor == nil || from < 0 || to < 0 || from == to {
		return
	}
	for doc := range state.legacyRecovery {
		if doc.Editor == owner.editor {
			state.cancelLegacyDocumentPreedit(doc)
			return
		}
	}
}

func (state *model) cancelLegacyDocumentPreedit(doc *document.Document) {
	if doc == nil || doc.Editor == nil || state.provisional.doc == doc {
		return
	}
	if mark, composing := doc.Editor.Composition(); composing {
		hasAnchor := state.hasSelectAnchor(doc)
		before := ""
		if hasAnchor {
			before = doc.Editor.String()
		}
		canceled := false
		state.editWithBookmarkAnchor(doc, func() { canceled = doc.Editor.CancelComposition() })
		if !canceled {
			return
		}
		if hasAnchor {
			state.relocateSelectAnchors(doc, before, doc.Editor.String(), mark.Start)
		}
		for index := range state.rectangles {
			if selection := &state.rectangles[index]; selection.doc == doc {
				selection.composing = false
			}
		}
	}
	delete(state.legacyRecovery, doc)
}

// A native file command can run after menu focus has detached the editor's
// input provider. Settle the document directly before interacting with disk.
func (state *model) cancelFileCommandComposition(doc *document.Document) {
	state.cancelLargeComposition(doc)
	state.cancelDocumentComposition(doc)
	state.cancelLegacyDocumentPreedit(doc)
}

func (state *model) cancelCompositionOwner() {
	owner := state.compositionOwner
	state.cancelLiveComposition()
	state.provisional = provisionalComposition{}
	state.compositionOwner = compositionOwner{}
	if owner.editor != nil || owner.target != (gfx.ID{}) {
		state.compositionGeneration++
	}
}

func (state *model) cancelLiveComposition() {
	for doc := range state.largeViews {
		state.cancelLargeComposition(doc)
	}
	if state.provisional.doc != nil {
		state.cancelDocumentComposition(state.provisional.doc)
		return
	}
	if state.compositionOwner.editor != nil {
		state.cancelEditorComposition(state.compositionOwner.editor)
	}
}

// A shared editor's selection can change during the pointer dispatch, so
// cancel any preedit that cannot follow the pointer before it reaches the pane.
func (state *model) pointerCompositionAway(target gfx.ID) {
	// Even a click in the same large pane cancels before changing its caret.
	state.cancelLargeCompositionsExcept(nil, -1)
	if state.compositionOwner.editor == nil || state.compositionOwner.target == target {
		return
	}
	state.cancelLegacyPreeditAcrossPanes(target)
	state.cancelCompositionOwner()
}

func (state *model) enableDocumentComposition(doc *document.Document) bool {
	if (runtime.GOOS != "darwin" && !state.requestLinuxComposition) || doc == nil || doc.Editor == nil {
		return false
	}
	if doc.Editor.TentativeCompositionEnabled() {
		return true
	}
	if state.compositionFallback == nil {
		state.compositionFallback = make(map[*text.Editor]bool)
	}
	if state.compositionFallback[doc.Editor] {
		return false
	}
	if !doc.Editor.EnableTentativeComposition() {
		state.compositionFallback[doc.Editor] = true
		if state.notice == "" {
			state.notice = "Input method composition is unavailable for this document; using legacy input"
		}
		return false
	}
	return true
}

func (state *model) cancelDocumentComposition(doc *document.Document) bool {
	if doc == nil || doc.Editor == nil {
		return false
	}
	return state.cancelEditorComposition(doc.Editor)
}

func (state *model) cancelEditorComposition(editor *text.Editor) bool {
	if editor == nil || !editor.TentativeCompositionEnabled() {
		if editor != nil && state.provisional.doc != nil && state.provisional.doc.Editor == editor {
			state.provisional = provisionalComposition{}
		}
		return false
	}
	if _, composing := editor.Composition(); !composing {
		if state.provisional.doc != nil && state.provisional.doc.Editor == editor {
			state.provisional = provisionalComposition{}
		}
		return false
	}
	if !editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionCancel}) {
		return false
	}
	if state.provisional.doc != nil && state.provisional.doc.Editor == editor {
		state.provisional = provisionalComposition{}
	}
	return true
}

func (state *model) releaseDocumentComposition(doc *document.Document) {
	delete(state.legacyRecovery, doc)
	if doc == nil || doc.Editor == nil {
		return
	}
	state.cancelDocumentComposition(doc)
	if _, composing := doc.Editor.Composition(); composing {
		// A cancel refused by a stale boundary leaves the mark for the retired
		// editor; do not commit it or fabricate a successful capability.
		doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionCancel})
	}
	doc.Editor.DisableTentativeComposition()
	if state.provisional.doc == doc {
		state.provisional = provisionalComposition{}
	}
	if state.compositionOwner.editor == doc.Editor {
		state.compositionOwner = compositionOwner{}
	}
	if state.compositionFallback != nil {
		delete(state.compositionFallback, doc.Editor)
	}
}

// applyDocumentComposition applies one tagged event. A false return is a
// rejected event: the editor and the app's provisional frame are untouched.
func (state *model) applyDocumentComposition(doc *document.Document, event app.TextEvent) app.TextState {
	next, _ := state.applyDocumentCompositionEvent(doc, event)
	return next
}

func (state *model) hasSelectAnchor(doc *document.Document) bool {
	for pane := range state.selectAnchors {
		if state.selectAnchors[pane].doc == doc {
			return true
		}
	}
	return false
}

func (state *model) needsCompositionSnapshot(doc *document.Document) bool {
	return state.macroRecording || state.hasSelectAnchor(doc)
}

func (state *model) applyDocumentCompositionEvent(doc *document.Document, event app.TextEvent) (app.TextState, bool) {
	if doc == nil || doc.Editor == nil {
		return app.TextState{}, false
	}
	if event.CompositionPhase == text.CompositionNone || !doc.Editor.TentativeCompositionEnabled() {
		return app.TextStateOf(doc.Editor), false
	}
	_, composing := doc.Editor.Composition()
	switch event.CompositionPhase {
	case text.CompositionUpdate, text.CompositionResult:
	case text.CompositionCommit, text.CompositionCancel:
		if !composing {
			return app.TextStateOf(doc.Editor), false
		}
	case text.CompositionEmptyCommit:
		if !composing && !event.HasReplacement && !event.HasReplacementUTF16 {
			return app.TextStateOf(doc.Editor), false
		}
	default:
		return app.TextStateOf(doc.Editor), false
	}

	isFirstUpdate := event.CompositionPhase == text.CompositionUpdate && state.provisional.doc != doc
	var (
		base            string
		hasBase         bool
		anchor          int
		ordinaryStart   int
		beforeRuneCount int
		beforeRev       uint64
		recoveryTab     *recovery.Tab
	)
	if isFirstUpdate {
		anchor = doc.Editor.Selection().Start
		beforeRuneCount = doc.Editor.RuneCount()
		beforeRev = doc.Editor.TrackEdits()
		ordinaryStart = anchor
		if event.HasReplacement || event.HasReplacementUTF16 {
			ordinaryStart = compositionReplacementStartEditor(doc.Editor, event)
		}
		if !doc.Lightweight() && doc.Dirty() {
			tab := state.recoveryTab(doc)
			recoveryTab = &tab
		}
		if state.needsCompositionSnapshot(doc) {
			base = doc.Editor.String()
			hasBase = true
		}
	}
	handled := doc.Editor.ApplyComposition(text.CompositionEvent{
		Phase:               event.CompositionPhase,
		Text:                event.Text,
		Selected:            text.Range{Start: event.MarkedSelection.Start, End: event.MarkedSelection.End},
		Replacement:         text.Range{Start: event.Replacement.Start, End: event.Replacement.End},
		HasReplacement:      event.HasReplacement,
		ReplacementUTF16:    event.ReplacementUTF16,
		HasReplacementUTF16: event.HasReplacementUTF16,
	})
	if !handled {
		return app.TextStateOf(doc.Editor), false
	}
	next := app.TextStateOf(doc.Editor)
	if event.CompositionPhase == text.CompositionUpdate {
		if marked, active := doc.Editor.Composition(); active {
			if isFirstUpdate {
				afterRuneCount := doc.Editor.RuneCount()
				markedRunes := max(0, marked.End-marked.Start)
				ordinaryChanged := afterRuneCount-markedRunes != beforeRuneCount
				ordinaryBase := base
				if hasBase && ordinaryChanged && marked.Start >= 0 && marked.Start <= marked.End && marked.End <= afterRuneCount {
					startByte := doc.Editor.ByteOffset(marked.Start)
					endByte := doc.Editor.ByteOffset(marked.End)
					if startByte >= 0 && startByte <= endByte && endByte <= len(next.Value) {
						ordinaryBase = next.Value[:startByte] + next.Value[endByte:]
					}
				}
				state.provisional = provisionalComposition{
					doc:             doc,
					base:            base,
					ordinaryBase:    ordinaryBase,
					hasBase:         hasBase,
					ordinaryChanged: ordinaryChanged,
					baseRuneCount:   beforeRuneCount,
					baseRev:         beforeRev,
					anchor:          anchor,
					ordinaryStart:   ordinaryStart,
					recoveryTab:     recoveryTab,
				}
			}
			return next, true
		}
	}
	if state.provisional.doc == doc {
		state.provisional = provisionalComposition{}
	}
	return next, true
}

func compositionReplacementStartEditor(editor *text.Editor, event app.TextEvent) int {
	if event.HasReplacementUTF16 {
		units := event.ReplacementUTF16.Start
		index := editor.UTF16ToRuneIndex(units)
		if units < 0 || editor.RuneIndexToUTF16(index) != units {
			return editor.RuneCount()
		}
		return index
	}
	return min(max(min(event.Replacement.Start, event.Replacement.End), 0), editor.RuneCount())
}

func compositionReplacementStart(base string, event app.TextEvent) int {
	if event.HasReplacementUTF16 {
		units := event.ReplacementUTF16.Start
		if units < 0 {
			return utf8.RuneCountInString(base)
		}
		consumed, index := 0, 0
		for _, r := range base {
			if consumed == units {
				return index
			}
			width := 1
			if r > 0xFFFF {
				width = 2
			}
			if consumed+width > units {
				return utf8.RuneCountInString(base)
			}
			consumed += width
			index++
		}
		return index
	}
	start := min(event.Replacement.Start, event.Replacement.End)
	if start <= 0 {
		return 0
	}
	return min(start, utf8.RuneCountInString(base))
}

// compositionTerminalRejected reports whether a terminal tagged event must be
// refused before the rectangle path rolls back its live tentative for the
// per-row edit. A rejected terminal mutates nothing in the editor, so cancelling
// first would destroy a live preedit for an event that the editor itself never
// applied. The text and raw UTF-16 checks mirror the editor's public rejection
// contract; the negative rune range is malformed producer input that the native
// bridge never emits and that the rectangle path cannot resolve, so it is
// refused instead of being clamped by the editor's normalizing result path.
func compositionTerminalRejected(event app.TextEvent) bool {
	switch event.CompositionPhase {
	case text.CompositionCommit, text.CompositionCancel, text.CompositionEmptyCommit:
		return false
	case text.CompositionResult:
	default:
		return true
	}
	if !utf8.ValidString(event.Text) {
		return true
	}
	if event.HasReplacementUTF16 {
		return event.ReplacementUTF16.Start < 0 || event.ReplacementUTF16.Length < 0
	}
	if event.HasReplacement {
		return event.Replacement.Start < 0 || event.Replacement.End < 0
	}
	return false
}

// applyMacroComposition owns the normal document composition path used by the
// macro editor and by multi-selection fallback. Provisional updates leave
// bookmarks, select anchors, completion and macro recording alone; one terminal
// event applies their net effect exactly once.
func (state *model) applyMacroComposition(doc *document.Document, event app.TextEvent) (app.TextState, bool) {
	if doc == nil || doc.Editor == nil {
		return app.TextState{}, false
	}
	if state.isReadOnly(doc) {
		state.cancelDocumentComposition(doc)
		return app.TextStateOf(doc.Editor), false
	}
	hasProvisional := state.provisional.doc == doc
	sel := doc.Editor.Selection()
	selectedDirect := !hasProvisional && sel.Start != sel.End
	needsSnap := state.needsCompositionSnapshot(doc)
	var frame provisionalComposition
	if hasProvisional {
		frame = state.provisional
		if needsSnap && !frame.hasBase {
			frame.base = doc.Editor.CommittedString()
			frame.ordinaryBase = frame.base
			frame.hasBase = true
		}
	} else {
		frame = provisionalComposition{
			anchor:        sel.Start,
			ordinaryStart: sel.Start,
			baseRuneCount: doc.Editor.RuneCount(),
			baseRev:       doc.Editor.TrackEdits(),
		}
		if needsSnap && event.CompositionPhase != text.CompositionUpdate {
			frame.base = doc.Editor.String()
			frame.ordinaryBase = frame.base
			frame.hasBase = true
		}
	}
	committed := ""
	if state.macroRecording {
		switch event.CompositionPhase {
		case text.CompositionResult:
			committed = event.Text
		case text.CompositionCommit:
			if composition, wasComposing := doc.Editor.Composition(); wasComposing && composition.Start >= 0 && composition.Start < composition.End && composition.End <= doc.Editor.RuneCount() {
				startByte := doc.Editor.ByteOffset(composition.Start)
				endByte := doc.Editor.ByteOffset(composition.End)
				cur := doc.Editor.String()
				if startByte >= 0 && startByte <= endByte && endByte <= len(cur) {
					committed = cur[startByte:endByte]
				}
			}
		}
	}
	next, handled := state.applyDocumentCompositionEvent(doc, event)
	if !handled {
		return next, false
	}
	if event.CompositionPhase == text.CompositionUpdate && doc.Editor.CompositionActive() {
		return next, true
	}
	after := next.Value
	textChanged := false
	if frame.hasBase {
		textChanged = after != frame.base
	} else {
		textChanged = doc.Editor.RuneCount() != frame.baseRuneCount || doc.Editor.TrackEdits() != frame.baseRev
	}
	if textChanged || frame.ordinaryChanged {
		state.bookmarkLines(doc)
		if state.hasSelectAnchor(doc) && frame.hasBase {
			if event.CompositionPhase == text.CompositionResult && (event.HasReplacement || event.HasReplacementUTF16) {
				if frame.ordinaryChanged {
					state.relocateSelectAnchors(doc, frame.base, frame.ordinaryBase, frame.ordinaryStart)
					state.relocateSelectAnchors(doc, frame.ordinaryBase, after, compositionReplacementStart(frame.ordinaryBase, event))
				} else {
					state.relocateSelectAnchors(doc, frame.base, after, compositionReplacementStart(frame.base, event))
				}
			} else {
				state.relocateSelectAnchors(doc, frame.base, after, frame.anchor)
			}
		}
		if state.wordCompletion != nil && state.wordCompletion.doc == doc {
			state.updateWordCompletionAfterInput(doc)
		}
	}
	explicitChange := event.HasReplacement && event.Replacement.Start != event.Replacement.End ||
		event.HasReplacementUTF16 && event.ReplacementUTF16.Length != 0
	if state.macroRecording && (frame.ordinaryChanged ||
		selectedDirect && (textChanged || event.CompositionPhase == text.CompositionResult && event.Text != "") ||
		(event.HasReplacement || event.HasReplacementUTF16) && (textChanged || event.Text != "" || explicitChange) ||
		(event.CompositionPhase == text.CompositionUpdate || event.CompositionPhase == text.CompositionCancel ||
			event.CompositionPhase == text.CompositionEmptyCommit) && textChanged) {
		state.cancelMacroUnsupported("composition replacement")
	}
	if event.CompositionPhase == text.CompositionUpdate || event.CompositionPhase == text.CompositionCancel {
		return next, true
	}
	if state.macroRecording && committed != "" {
		state.recordMacro(doc, macro.Step{Kind: macro.TextStep, TextKind: app.TextInsert, Text: committed})
	}
	return next, true
}
