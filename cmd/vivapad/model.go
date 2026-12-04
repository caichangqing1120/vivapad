package main

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/datetime"
	"vivapad/internal/document"
	"vivapad/internal/external"
	"vivapad/internal/foldertree"
	"vivapad/internal/hashops"
	"vivapad/internal/macro"
	"vivapad/internal/preferences"
	"vivapad/internal/printing"
	"vivapad/internal/recent"
	"vivapad/internal/recovery"
	"vivapad/internal/runcommand"
	"vivapad/internal/searchfiles"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
	"vivapad/internal/websearch"
	"vivapad/internal/workspace"
)

var (
	tree                       = gfx.Tree{}
	page                       = tree.Feature("vivapad")
	menuScope                  = tree.Sub(page, tree.Name("menus"))
	menuItemScope              = tree.Sub(page, tree.Name("menu-items"))
	fileMenuPanelID            = tree.ID(page, "file-menu-panel")
	fileMenuPreviousID         = tree.ID(page, "file-menu-previous")
	fileMenuNextID             = tree.ID(page, "file-menu-next")
	viewMenuPanelID            = tree.ID(page, "view-menu-panel")
	viewMenuPreviousID         = tree.ID(page, "view-menu-previous")
	viewMenuNextID             = tree.ID(page, "view-menu-next")
	editMenuPanelID            = tree.ID(page, "edit-menu-panel")
	editMenuPreviousID         = tree.ID(page, "edit-menu-previous")
	editMenuNextID             = tree.ID(page, "edit-menu-next")
	searchMenuPanelID          = tree.ID(page, "search-menu-panel")
	searchMenuPreviousID       = tree.ID(page, "search-menu-previous")
	searchMenuNextID           = tree.ID(page, "search-menu-next")
	hiddenMenuScope            = tree.Sub(page, tree.Name("hidden-menus"))
	menuOverflowID             = tree.ID(page, "menu-overflow")
	fullscreenRestoreID        = tree.ID(page, "fullscreen-restore")
	postItRestoreID            = tree.ID(page, "post-it-restore")
	windowSortScope            = tree.Sub(page, tree.Name("window-sort"))
	windowSortPanelID          = tree.ID(page, "window-sort-panel")
	windowRecentScope          = tree.Sub(page, tree.Name("window-recent"))
	windowRecentPanelID        = tree.ID(page, "window-recent-panel")
	windowRecentPreviousID     = tree.ID(page, "window-recent-previous")
	windowRecentNextID         = tree.ID(page, "window-recent-next")
	windowsPanelID             = tree.ID(page, "windows-panel")
	windowsRowScope            = tree.Sub(page, tree.Name("windows-rows"))
	windowsHeaderScope         = tree.Sub(page, tree.Name("windows-headers"))
	windowsSortNameID          = windowsHeaderScope.At(0)
	windowsActivateID          = tree.ID(page, "windows-activate")
	windowsSaveID              = tree.ID(page, "windows-save")
	windowsCloseID             = tree.ID(page, "windows-close")
	windowsSortTabsID          = tree.ID(page, "windows-sort-tabs")
	windowsOKID                = tree.ID(page, "windows-ok")
	windowsPreviousID          = tree.ID(page, "windows-previous")
	windowsNextID              = tree.ID(page, "windows-next")
	leftFoldScope              = tree.Sub(page, tree.Name("left-fold-markers"))
	rightFoldScope             = tree.Sub(page, tree.Name("right-fold-markers"))
	leftFoldBadgeScope         = tree.Sub(page, tree.Name("left-fold-badges"))
	rightFoldBadgeScope        = tree.Sub(page, tree.Name("right-fold-badges"))
	hideLineScope              = tree.Sub(page, tree.Name("left-hidden-line-markers"))
	rightHideLineScope         = tree.Sub(page, tree.Name("right-hidden-line-markers"))
	foldLevelScope             = tree.Sub(page, tree.Name("fold-levels"))
	documentMapID              = tree.ID(page, "document-map")
	documentMapCloseID         = tree.ID(page, "document-map-close")
	functionPanelID            = tree.ID(page, "function-list-panel")
	functionFilterID           = tree.ID(page, "function-list-filter")
	functionCloseID            = tree.ID(page, "function-list-close")
	functionSymbolScope        = tree.Sub(page, tree.Name("function-list-symbols"))
	leftDockWorkspaceID        = tree.ID(page, "left-dock-workspace")
	leftDockFunctionsID        = tree.ID(page, "left-dock-functions")
	leftDockDocumentsID        = tree.ID(page, "left-dock-documents")
	leftDockCharactersID       = tree.ID(page, "left-dock-characters")
	characterPanelID           = tree.ID(page, "character-panel")
	characterCloseID           = tree.ID(page, "character-close")
	characterPrevID            = tree.ID(page, "character-previous")
	characterNextID            = tree.ID(page, "character-next")
	characterHTMLID            = tree.ID(page, "character-html")
	characterCellScope         = tree.Sub(page, tree.Name("character-cells"))
	documentListPanelID        = tree.ID(page, "document-list-panel")
	documentListCloseID        = tree.ID(page, "document-list-close")
	documentListRowScope       = tree.Sub(page, tree.Name("document-list-rows"))
	documentListRowCloseScope  = tree.Sub(page, tree.Name("document-list-row-close"))
	documentListPreviousID     = tree.ID(page, "document-list-previous")
	documentListNextID         = tree.ID(page, "document-list-next")
	summaryCloseID             = tree.ID(page, "summary-close")
	summaryRowScope            = tree.Sub(page, tree.Name("summary-rows"))
	helpDialogID               = tree.ID(page, "help-dialog")
	helpCloseID                = tree.ID(page, "help-close")
	helpCopyID                 = tree.ID(page, "help-copy")
	helpRowScope               = tree.Sub(page, tree.Name("help-rows"))
	languagePanelID            = tree.ID(page, "language-panel")
	languagePrevID             = tree.ID(page, "language-previous")
	languageNextID             = tree.ID(page, "language-next")
	charsetScope               = tree.Sub(page, tree.Name("character-sets"))
	charsetPanelID             = tree.ID(page, "character-sets-panel")
	charsetPrevID              = tree.ID(page, "character-sets-previous")
	charsetNextID              = tree.ID(page, "character-sets-next")
	savedMacroScope            = tree.Sub(page, tree.Name("saved-macros"))
	savedMacroPanelID          = tree.ID(page, "saved-macros-panel")
	savedMacroPrevID           = tree.ID(page, "saved-macros-previous")
	savedMacroNextID           = tree.ID(page, "saved-macros-next")
	macroNameID                = tree.ID(page, "macro-name")
	macroSaveID                = tree.ID(page, "macro-save")
	macroRunID                 = tree.ID(page, "macro-run")
	macroCancelID              = tree.ID(page, "macro-cancel")
	macroCountID               = tree.ID(page, "macro-count")
	macroSourceID              = tree.ID(page, "macro-source")
	macroCountModeID           = tree.ID(page, "macro-count-mode")
	macroEOFModeID             = tree.ID(page, "macro-eof-mode")
	macroSourceScope           = tree.Sub(page, tree.Name("macro-sources"))
	runOpenID                  = tree.ID(page, "run-open")
	runMenuPanelID             = tree.ID(page, "run-menu-panel")
	runMenuPreviousID          = tree.ID(page, "run-menu-previous")
	runMenuNextID              = tree.ID(page, "run-menu-next")
	runNamedScope              = tree.Sub(page, tree.Name("run-named-commands"))
	runDialogInputID           = tree.ID(page, "run-dialog-input")
	runDialogNameID            = tree.ID(page, "run-dialog-name")
	runDialogBrowseID          = tree.ID(page, "run-dialog-browse")
	runDialogVariablesID       = tree.ID(page, "run-dialog-variables")
	runDialogExecuteID         = tree.ID(page, "run-dialog-execute")
	runDialogSaveID            = tree.ID(page, "run-dialog-save")
	runDialogCancelID          = tree.ID(page, "run-dialog-cancel")
	runVariableScope           = tree.Sub(page, tree.Name("run-variables"))
	preferencesEditingID       = tree.ID(page, "preferences-editing")
	preferencesViewID          = tree.ID(page, "preferences-view")
	preferencesPrintID         = tree.ID(page, "preferences-print")
	preferencesPrintBandsID    = tree.ID(page, "preferences-print-bands")
	preferencesPrintFontsID    = tree.ID(page, "preferences-print-fonts")
	preferencesSymbolsID       = tree.ID(page, "preferences-symbols")
	printFontSizeDecreaseScope = tree.Sub(page, tree.Name("print-font-size-decrease"))
	printFontSizeIncreaseScope = tree.Sub(page, tree.Name("print-font-size-increase"))
	printFontBoldScope         = tree.Sub(page, tree.Name("print-font-bold"))
	printFontItalicScope       = tree.Sub(page, tree.Name("print-font-italic"))
	printColorScope            = tree.Sub(page, tree.Name("print-color-mode"))
	printLineNumbersID         = tree.ID(page, "print-line-numbers")
	printFormFeedID            = tree.ID(page, "print-form-feed")
	printMarginDecrementScope  = tree.Sub(page, tree.Name("print-margin-decrement"))
	printMarginIncrementScope  = tree.Sub(page, tree.Name("print-margin-increment"))
	printBandFieldScope        = tree.Sub(page, tree.Name("print-band-fields"))
	printVariableButtonID      = tree.ID(page, "print-variable-button")
	printVariableScope         = tree.Sub(page, tree.Name("print-variables"))
	printInsertVariableID      = tree.ID(page, "print-insert-variable")
	preferencesTabScope        = tree.Sub(page, tree.Name("preferences-tab-width"))
	preferencesIndentScope     = tree.Sub(page, tree.Name("preferences-indent-mode"))
	preferencesAutoIndentID    = tree.ID(page, "preferences-auto-indent")
	preferencesPairBracketsID  = tree.ID(page, "preferences-pair-brackets")
	preferencesLineNumbersID   = tree.ID(page, "preferences-line-numbers")
	preferencesWrapID          = tree.ID(page, "preferences-word-wrap")
	preferencesWhitespaceID    = tree.ID(page, "preferences-whitespace")
	preferencesEOLID           = tree.ID(page, "preferences-eol")
	preferencesIndentGuideID   = tree.ID(page, "preferences-indent-guide")
	preferencesZoomSyncID      = tree.ID(page, "preferences-zoom-sync")
	preferencesNPCModeScope    = tree.Sub(page, tree.Name("preferences-npc-mode"))
	preferencesNPCIncludeID    = tree.ID(page, "preferences-npc-include-controls")
	preferencesCloseID         = tree.ID(page, "preferences-close")
	columnTextModeID           = tree.ID(page, "column-text-mode")
	columnNumberModeID         = tree.ID(page, "column-number-mode")
	columnTextID               = tree.ID(page, "column-text")
	columnInitialID            = tree.ID(page, "column-initial")
	columnIncrementID          = tree.ID(page, "column-increment")
	columnRepeatID             = tree.ID(page, "column-repeat")
	columnBaseScope            = tree.Sub(page, tree.Name("column-base"))
	columnLeadingScope         = tree.Sub(page, tree.Name("column-leading"))
	columnUppercaseID          = tree.ID(page, "column-uppercase")
	columnApplyID              = tree.ID(page, "column-apply")
	columnCancelID             = tree.ID(page, "column-cancel")
	byteRangeModeScope         = tree.Sub(page, tree.Name("byte-range-modes"))
	byteRangeStartID           = tree.ID(page, "byte-range-start")
	byteRangeEndID             = tree.ID(page, "byte-range-end")
	byteRangeUpID              = tree.ID(page, "byte-range-up")
	byteRangeDownID            = tree.ID(page, "byte-range-down")
	byteRangeCustomID          = byteRangeModeScope.At(2)
	byteRangeWrapID            = tree.ID(page, "byte-range-wrap")
	byteRangeFindID            = tree.ID(page, "byte-range-find")
	byteRangeCloseID           = tree.ID(page, "byte-range-close")
	byteRangePanelID           = tree.ID(page, "byte-range-panel")
	saveSessionWorkspaceID     = tree.ID(page, "save-session-workspace")
	saveSessionConfirmID       = tree.ID(page, "save-session-confirm")
	saveSessionCancelID        = tree.ID(page, "save-session-cancel")
	macroSourcePrevID          = tree.ID(page, "macro-sources-previous")
	macroSourceNextID          = tree.ID(page, "macro-sources-next")
	tabScope                   = tree.Sub(page, tree.Name("tabs"))
	tabCloseScope              = tree.Sub(page, tree.Name("tab-close"))
	tabPinScope                = tree.Sub(page, tree.Name("tab-pin"))
	leftTabScope               = tree.Sub(page, tree.Name("left-tabs"))
	rightTabScope              = tree.Sub(page, tree.Name("right-tabs"))
	leftCloseScope             = tree.Sub(page, tree.Name("left-tab-close"))
	rightCloseScope            = tree.Sub(page, tree.Name("right-tab-close"))
	leftPinScope               = tree.Sub(page, tree.Name("left-tab-pin"))
	rightPinScope              = tree.Sub(page, tree.Name("right-tab-pin"))
	leftTabsBackID             = tree.ID(page, "left-tabs-back")
	leftTabsNextID             = tree.ID(page, "left-tabs-next")
	rightTabsBackID            = tree.ID(page, "right-tabs-back")
	rightTabsNextID            = tree.ID(page, "right-tabs-next")
	tabLeftID                  = tree.ID(page, "tabs-left")
	tabRightID                 = tree.ID(page, "tabs-right")
	tabBarID                   = tree.ID(page, "tab-bar")
	tabNewID                   = tree.ID(page, "tab-new")
	resultScope                = tree.Sub(page, tree.Name("file-results"))
	recentScope                = tree.Sub(page, tree.Name("recent-files"))
	lineScope                  = tree.Sub(page, tree.Name("line-operations"))
	insertDateScope            = tree.Sub(page, tree.Name("insert-date-time"))
	linePanelID                = tree.ID(page, "line-operations-panel")
	linePrevID                 = tree.ID(page, "line-operations-previous")
	lineNextID                 = tree.ID(page, "line-operations-next")
	caseScope                  = tree.Sub(page, tree.Name("convert-case"))
	commentScope               = tree.Sub(page, tree.Name("comment-uncomment"))
	eolScope                   = tree.Sub(page, tree.Name("eol-conversion"))
	symbolScope                = tree.Sub(page, tree.Name("show-symbol"))
	viewTabScope               = tree.Sub(page, tree.Name("view-tab-commands"))
	namedBrowserScope          = tree.Sub(page, tree.Name("named-browser-commands"))
	viewTabPanelID             = tree.ID(page, "view-tab-panel")
	viewTabPreviousID          = tree.ID(page, "view-tab-previous")
	viewTabNextID              = tree.ID(page, "view-tab-next")
	hashScope                  = tree.Sub(page, tree.Name("hash-tools"))
	sessionScope               = tree.Sub(page, tree.Name("session-menu"))
	bookmarkScope              = tree.Sub(page, tree.Name("bookmark-menu"))
	changeHistoryScope         = tree.Sub(page, tree.Name("change-history-menu"))
	markJumpScope              = tree.Sub(page, tree.Name("mark-jump-menu"))
	styleMenuScope             = tree.Sub(page, tree.Name("style-menu"))
	closeMultipleScope         = tree.Sub(page, tree.Name("close-multiple-menu"))
	containingFolderScope      = tree.Sub(page, tree.Name("containing-folder-menu"))
	autoCompletionScope        = tree.Sub(page, tree.Name("auto-completion-menu"))
	selectedSearchScope        = tree.Sub(page, tree.Name("selected-search-menu"))
	wordCompletionScope        = tree.Sub(page, tree.Name("word-completion"))
	calltipLabelID             = tree.ID(page, "calltip-label")
	calltipArgumentID          = tree.ID(page, "calltip-argument")
	calltipPreviousID          = tree.ID(page, "calltip-previous")
	calltipNextID              = tree.ID(page, "calltip-next")
	blankScope                 = tree.Sub(page, tree.Name("blank-operations"))
	copyPathsScope             = tree.Sub(page, tree.Name("copy-paths"))
	pasteSpecialScope          = tree.Sub(page, tree.Name("paste-special"))
	onSelectionScope           = tree.Sub(page, tree.Name("on-selection"))
	webSearchEngineScope       = tree.Sub(page, tree.Name("web-search-engines"))
	webSearchDialogID          = tree.ID(page, "web-search-dialog")
	webSearchTemplateID        = tree.ID(page, "web-search-template")
	webSearchSaveID            = tree.ID(page, "web-search-save")
	webSearchCancelID          = tree.ID(page, "web-search-cancel")
	multiSelectAllScope        = tree.Sub(page, tree.Name("multi-select-all"))
	multiSelectNextScope       = tree.Sub(page, tree.Name("multi-select-next"))
	readOnlyScope              = tree.Sub(page, tree.Name("read-only"))
	folderRowScope             = tree.Sub(page, tree.Name("folder-rows"))
	folderPanelID              = tree.ID(page, "folder-panel")
	folderAddID                = tree.ID(page, "folder-add")
	folderRefreshID            = tree.ID(page, "folder-refresh")
	folderCloseID              = tree.ID(page, "folder-close")
	recentClearID              = tree.ID(page, "recent-clear")
	recentRestoreID            = tree.ID(page, "recent-restore")

	newID                = tree.ID(page, "new")
	openID               = tree.ID(page, "open")
	saveID               = tree.ID(page, "save")
	undoID               = tree.ID(page, "undo")
	redoID               = tree.ID(page, "redo")
	cutID                = tree.ID(page, "cut")
	copyID               = tree.ID(page, "copy")
	pasteID              = tree.ID(page, "paste")
	searchID             = tree.ID(page, "search")
	editorID             = tree.ID(page, "editor")
	scrollbarID          = tree.ID(page, "editor-scrollbar")
	horizontalBarID      = tree.ID(page, "editor-horizontal-scrollbar")
	rightEditorID        = tree.ID(page, "right-editor")
	rightScrollbarID     = tree.ID(page, "right-scrollbar")
	rightHorizontalID    = tree.ID(page, "right-horizontal-scrollbar")
	leftPaneID           = tree.ID(page, "left-pane")
	rightPaneID          = tree.ID(page, "right-pane")
	splitterID           = tree.ID(page, "editor-splitter")
	queryID              = tree.ID(page, "query")
	markPanelID          = tree.ID(page, "mark-panel")
	markBookmarkID       = tree.ID(page, "mark-bookmark")
	markPurgeID          = tree.ID(page, "mark-purge")
	markInSelectionID    = tree.ID(page, "mark-in-selection")
	markWrapID           = tree.ID(page, "mark-wrap")
	markDotAllID         = tree.ID(page, "mark-dot-all")
	markModeScope        = tree.Sub(page, tree.Name("mark-mode"))
	markAllID            = tree.ID(page, "mark-all")
	markClearID          = tree.ID(page, "mark-clear")
	markCopyID           = tree.ID(page, "mark-copy")
	markCloseID          = tree.ID(page, "mark-close")
	incrementQueryID     = tree.ID(page, "increment-query")
	incrementPreviousID  = tree.ID(page, "increment-previous")
	incrementNextID      = tree.ID(page, "increment-next")
	incrementMatchCaseID = tree.ID(page, "increment-match-case")
	incrementHighlightID = tree.ID(page, "increment-highlight")
	incrementCountID     = tree.ID(page, "increment-count")
	incrementCloseID     = tree.ID(page, "increment-close")
	replacementID        = tree.ID(page, "replacement")
	findNextID           = tree.ID(page, "find-next")
	findPreviousID       = tree.ID(page, "find-previous")
	findAllCurrentID     = tree.ID(page, "find-all-current")
	replaceID            = tree.ID(page, "replace")
	replaceAllID         = tree.ID(page, "replace-all")
	searchInSelectionID  = tree.ID(page, "search-in-selection")
	searchEngineBadgeID  = tree.ID(page, "search-engine-badge")
	replacementHintID    = tree.ID(page, "replacement-hint")
	searchErrorHintID    = tree.ID(page, "search-error-hint")
	replaceOpenID        = tree.ID(page, "replace-open")
	searchCloseID        = tree.ID(page, "search-close")
	matchCaseID          = tree.ID(page, "match-case")
	wholeWordID          = tree.ID(page, "whole-word")
	regexID              = tree.ID(page, "regex")
	goToFieldID          = tree.ID(page, "go-to-field")
	goToButtonID         = tree.ID(page, "go-to-button")
	goToCloseID          = tree.ID(page, "go-to-close")
	filesRootID          = tree.ID(page, "files-root")
	filesPatternID       = tree.ID(page, "files-pattern")
	filesBrowseID        = tree.ID(page, "files-browse")
	filesSearchID        = tree.ID(page, "files-search")
	filesCancelID        = tree.ID(page, "files-cancel")
	replacePreviewID     = tree.ID(page, "replace-preview")
	replaceConfirmID     = tree.ID(page, "replace-confirm")
	replaceCancelID      = tree.ID(page, "replace-cancel")
	replaceBackdropID    = tree.ID(page, "replace-backdrop")
	filesRecursiveID     = tree.ID(page, "files-recursive")
	filesUnicodeID       = tree.ID(page, "files-unicode")
	filesGB18030ID       = tree.ID(page, "files-gb18030")
	filesWindowsID       = tree.ID(page, "files-windows-1252")
	filesBackdropID      = tree.ID(page, "files-backdrop")
	resultsPaneID        = tree.ID(page, "results-pane")
	resultsCloseID       = tree.ID(page, "results-close")
	menuDismissID        = tree.ID(page, "menu-dismiss")
	dialogBackdropID     = tree.ID(page, "dialog-backdrop")
	discardID            = tree.ID(page, "discard")
	cancelCloseID        = tree.ID(page, "cancel-close")
	saveCloseID          = tree.ID(page, "save-close")
	reloadConfirmID      = tree.ID(page, "reload-confirm")
	reloadCancelID       = tree.ID(page, "reload-cancel")
	renameFieldID        = tree.ID(page, "rename-field")
	renameApplyID        = tree.ID(page, "rename-apply")
	renameConfirmID      = tree.ID(page, "rename-confirm")
	renameCancelID       = tree.ID(page, "rename-cancel")
	trashConfirmID       = tree.ID(page, "trash-confirm")
	trashCancelID        = tree.ID(page, "trash-cancel")
	dateTimeFieldID      = tree.ID(page, "date-time-format-field")
	dateTimeReverseID    = tree.ID(page, "date-time-reverse")
	dateTimeApplyID      = tree.ID(page, "date-time-apply")
	dateTimeCancelID     = tree.ID(page, "date-time-cancel")
	hashInputID          = tree.ID(page, "hash-text-input")
	hashResultID         = tree.ID(page, "hash-result")
	hashEachLineID       = tree.ID(page, "hash-each-line")
	hashBrowseID         = tree.ID(page, "hash-browse-files")
	hashCopyID           = tree.ID(page, "hash-copy")
	hashCloseID          = tree.ID(page, "hash-close")
)

type lightweightPlainCacheEntry struct {
	editor   *text.Editor
	revision uint64
	plain    bool
}

type model struct {
	m5                            *m5Dialog
	hexView                       *hexDialog
	hexOffer                      *hexOffer
	batchConvert                  *batchConvertDialog
	nppImport                     *nppImportDialog
	commandPalette                *commandPalette
	editorContext                 editorContextMenu
	toast                         toastState
	styles                        preferences.Styles
	editorStyle                   *editorStyleCache
	udlPath                       string
	udls                          []syntax.UDL
	udlHighlights                 map[*document.Document]udlHighlightCache
	projectsPath                  string
	projects                      projectPanel
	externalWatcher               *externalWatcher
	externalBindings              map[*document.Document]externalBinding
	externalChanges               map[*document.Document]string
	externalWatchFailed           bool
	launchWindow                  func(...string) error
	independentWindow             bool
	shortcuts                     *shortcuts.Registry
	mapper                        *shortcutMapper
	statusPopup                   statusPopup
	invalidator                   app.Invalidator
	largeViews                    map[*document.Document][2]*largeView
	largeDragDoc                  *document.Document
	largeDrag, largeDragPane      int
	largeSearch                   *largeSearchJob
	largeEnd                      *largeEndJob
	largeCopy                     *largeCopyJob
	largeNoticeDoc                *document.Document
	largeNoticeText               string
	largeReplace                  *largeReplaceRequest
	largeReplaceConfirmOpen       bool
	overlayEnableDoc              *document.Document
	largeSave                     *overlaySaveJob
	overlayJournals               map[*document.Document]*overlayJournal
	overlaySessionRequired        bool
	largeRecovery                 []largeRecoveryCandidate
	largeResultRevision           uint64
	space                         *workspace.Workspace
	editors                       map[*document.Document]*components.CodeEditor
	secondEditors                 map[*document.Document]*components.CodeEditor
	eolLabels                     [2][]string
	paneDocs                      [2]*document.Document
	paneOwner                     map[*document.Document]int
	paneTabOffset                 [2]int
	paneTabVisible                [2]int
	paneTabIndex                  [2]int
	paneTabAnchor                 [2]*document.Document
	paneTabScratch                [2][]*document.Document
	splitEnabled                  bool
	focusViewRequested            bool
	focusViewArmed                bool
	activePane                    int
	compositionOwner              compositionOwner
	compositionGeneration         uint64
	provisional                   provisionalComposition
	legacyRecovery                map[*document.Document]*recovery.Tab // nil tab means clean before preedit
	compositionFallback           map[*text.Editor]bool
	requestLinuxComposition       bool
	splitRatio                    float32
	splitDragging                 bool
	splitWidth                    float32
	languages                     map[*document.Document]string
	syntax                        syntax.Highlighter
	goHighlighters                map[*document.Document]*syntax.GoHighlighter
	json5Highlighters             map[*document.Document]*syntax.JSON5Highlighter
	innoHighlighters              map[*document.Document]*syntax.InnoHighlighter
	asn1Highlighters              map[*document.Document]*syntax.ASN1Highlighter
	kixHighlighters               map[*document.Document]*syntax.KixHighlighter
	csoundHighlighters            map[*document.Document]*syntax.CSoundHighlighter
	rebolHighlighters             map[*document.Document]*syntax.REBOLHighlighter
	avsHighlighters               map[*document.Document]*syntax.AviSynthHighlighter
	freeBasicHighlighters         map[*document.Document]*syntax.FreeBasicHighlighter
	oscriptHighlighters           map[*document.Document]*syntax.OScriptHighlighter
	pureBasicHighlighters         map[*document.Document]*syntax.PureBasicHighlighter
	gui4CliHighlighters           map[*document.Document]*syntax.Gui4CliHighlighter
	txt2tagsHighlighters          map[*document.Document]*syntax.Txt2tagsHighlighter
	hollywoodHighlighters         map[*document.Document]*syntax.HollywoodHighlighter
	visualPrologHighlighters      map[*document.Document]*syntax.VisualPrologHighlighter
	escriptHighlighters           map[*document.Document]*syntax.ESCRIPTHighlighter
	baanHighlighters              map[*document.Document]*syntax.BaanCHighlighter
	serverPageHighlighters        map[*document.Document]*syntax.ServerPageHighlighter
	resourceHighlighters          map[*document.Document]*syntax.ResourceHighlighter
	ansiBackgrounds               map[*document.Document]*syntax.ANSIBackground
	query                         *text.Editor
	incrementQuery                *text.Editor
	incrementOpen                 bool
	incrementMatchCase            bool
	incrementHighlight            bool
	incrementCount                bool
	incrementStatus               string
	incrementMatches              []text.Span
	incrementFocusPending         bool
	incrementReturnFocusRequested bool
	incrementReturnFocusArmed     bool
	incrementDocument             *document.Document
	incrementValue                string
	replacement                   *text.Editor
	goToField                     *text.Editor
	filesRoot                     *text.Editor
	filesPattern                  *text.Editor
	searchOptions                 document.SearchOptions
	searchInSelection             bool
	searchEngineCache             searchEngineCache
	marks                         searchMarkCache
	markedDocument                *document.Document
	markedValue                   string
	markedSpans                   []text.Span
	markedTracking                indicatorTracker
	styledMarks                   map[*document.Document]*styleMarkState
	markDialogOpen                bool
	markFocusPending              bool
	markBookmarkLine              bool
	markPurge                     bool
	markInSelection               bool
	markWrap                      bool
	markMode                      string
	markDotAll                    bool
	bookmarks                     map[*document.Document]*bookmarkState
	folded                        map[*document.Document]map[int]bool
	foldCache                     map[*document.Document]foldCache
	hiddenLines                   map[*document.Document][]hiddenLineRange
	hiddenValue                   map[*document.Document]string
	readOnly                      map[*document.Document]bool
	pinned                        map[*document.Document]bool
	tabColors                     map[*document.Document]uint8
	folderRoots                   []string
	folderVisible                 bool
	documentMapVisible            bool
	documentMapDragging           bool
	documentMapContent            gfx.Rect
	documentMapViewHeight         float32
	syncVertical                  bool
	syncHorizontal                bool
	syncNeedsCapture              bool
	syncScrollOffsetY             float32
	syncScrollOffsetX             float32
	syncScrollSeenY               [2]float32
	syncScrollSeenX               [2]float32
	syncScrollDocs                [2]*document.Document
	summaryOpen                   bool
	helpMode                      uint8
	helpDetails                   buildDetails
	helpCopyStatus                string
	summary                       documentSummary
	monitors                      map[*document.Document]*fileMonitor
	closeWindow                   func()
	requestFullscreen             func(bool) error
	fullscreen                    bool
	distractionFree               bool
	distractionFreeEntering       bool
	requestAlwaysOnTop            func(bool) error
	alwaysOnTop                   bool
	requestDecoration             func(bool, func(error)) error
	postIt                        postItMode
	functionListVisible           bool
	documentListVisible           bool
	documentListRows              []documentListRow
	documentListRowIDs            [2]map[*document.Document]int
	documentListNextRowID         int
	documentListOffset            int
	documentListVisibleRows       int
	documentListAnchor            *document.Document
	documentListAnchorPane        int
	documentListFocusRequested    bool
	activeLeftDock                string
	characterVisible              bool
	characterHTML                 bool
	characterOffset               int
	characterPageRows             int
	characterTable                *characterTable
	functionFilter                *text.Editor
	functionFilterFocus           bool
	functionSymbols               map[*document.Document]functionSymbolCache
	functionMatches               []int
	functionRowIDBase             int
	functionOffset                int
	functionSelected              int
	functionPageRows              int
	functionLastQuery             string
	functionPaintDoc              *document.Document
	functionPaintValue            string
	functionPaintMode             string
	folderExpanded                map[string]bool
	folderCache                   map[string][]foldertree.Entry
	folderRowsSnapshot            []folderRow
	folderSelected                string
	folderOffset                  int
	folderRowHits                 []folderRowHit
	folderNextRowID               int
	folderFocusPath               string
	folderWatcher                 *foldertree.Watcher
	folderWatching                map[string]os.FileInfo
	folderWatchUnavailable        bool
	revealPath                    func(string) error
	openConsole                   func(external.ConsoleKind, string) error
	launchSelectedFile            func(string) error
	revealSelectedPath            func(string) error
	trashPath                     func(string) error
	pendingTrash                  *trashRequest
	readOnlyDragDoc               *document.Document
	readOnlyDragPane              int
	selectAnchors                 [2]selectAnchor
	rectangles                    [2]rectangleSelection
	multiSelections               [2]multiSelectionState
	multiSelectOptions            document.SearchOptions
	multiSelectionHistory         [2][]multiSelectionTransition
	multiSelectionHistoryIndex    [2]int
	rectangleHistory              [2][]rectangleTransition
	rectangleHistoryIndex         [2]int
	altEditorGesture              altEditorGesture
	searchOpen                    bool
	searchFocusPending            bool
	goToOpen                      bool
	filesDialogOpen               bool
	filesReplaceMode              bool
	filesRecursive                bool
	filesEncoding                 document.Encoding
	filesSearching                bool
	filesMessage                  string
	filesApplying                 bool
	replaceConfirmOpen            bool
	replacePlan                   *searchfiles.ReplacePlan
	resultsOpen                   bool
	fileResults                   searchfiles.Result
	resultRowIDs                  []gfx.ID
	resultNextRowID               int
	resultDocument                *document.Document
	resultDocuments               []*document.Document
	resultOpenDocuments           bool
	resultQuery                   string
	resultOffset                  int
	resultSelected                int
	resultVisible                 int
	resultScrolled                bool
	resultFocusRequested          bool
	resultFocusArmed              bool
	resultFocusMode               bool
	resultReturnToEditor          bool
	searchCancel                  context.CancelFunc
	searchReplies                 fileSearchMailbox
	menuOpen                      int
	fileMenuOffset                int
	fileMenuVisible               int
	printJob                      func(printing.Job) (int, error)
	menuOverflowOpen              bool
	menuFirstHidden               int
	windowSortMenuOpen            bool
	windowRecentOffset            int
	windowRecentVisible           int
	windowsDialogOpen             bool
	windowsDialogPane             int
	windowsRows                   []*document.Document
	windowsRowIDs                 map[*document.Document]gfx.ID
	windowsNextRowID              int
	windowsSelected               map[*document.Document]bool
	windowsFocused                *document.Document
	windowsOffset                 int
	windowsVisible                int
	windowsSort                   windowSortCommand
	windowsHasSort                bool
	windowsMessage                string
	languageOffset                int
	languageVisible               int
	recentOpen                    bool
	charsetMenuOpen               bool
	charsetOffset                 int
	charsetVisible                int
	savedMacroMenuOpen            bool
	savedMacroOffset              int
	savedMacroVisible             int
	lineMenuOpen                  bool
	insertDateOpen                bool
	hashMenuOpen                  bool
	productivityMenu              string
	comparison                    *compareView
	symbolMenuOpen                bool
	viewTabMenuOpen               bool
	namedBrowserMenuOpen          bool
	openNamedBrowser              func(external.NamedBrowser, string) error
	postBrowserResult             func(func())
	namedBrowserRequest           uint64
	foldMenuOpen                  bool
	foldMenuUnfold                bool
	viewTabOffset                 int
	viewTabVisible                int
	viewMenuOffset                int
	viewMenuVisible               int
	editMenuOffset                int
	editMenuVisible               int
	searchMenuOffset              int
	searchMenuVisible             int
	hashMenuIndex                 int
	hashAlgorithm                 hashops.Algorithm
	hashDialogOpen                bool
	hashMode                      hashDialogMode
	hashInput                     *text.Editor
	hashInputLayout               components.TextareaLayout
	hashResultLayout              components.TextareaLayout
	hashResult                    string
	hashTextKey                   hashTextKey
	hashError                     string
	hashEachLine                  bool
	hashFocus                     bool
	lineMenuOffset                int
	lineMenuVisible               int
	caseMenuOpen                  bool
	commentMenuOpen               bool
	eolMenuOpen                   bool
	sessionMenuOpen               bool
	bookmarkMenuOpen              bool
	changeHistoryMenuOpen         bool
	markJumpMenuOpen              bool
	markJumpPrevious              bool
	styleMenuMode                 string
	closeMultipleMenuOpen         bool
	containingMenuOpen            bool
	autoMenuOpen                  bool
	selectedSearchMenuOpen        bool
	wordCompletion                *wordCompletionState
	calltip                       *calltipState
	wordFocusPending              bool
	blankMenuOpen                 bool
	copyPathsMenuOpen             bool
	pasteSpecialOpen              bool
	onSelectionMenuOpen           bool
	multiAllMenuOpen              bool
	multiNextMenuOpen             bool
	menuPointerShift              bool
	readOnlyMenuOpen              bool
	dateTimeDialogOpen            bool
	webSearch                     websearch.Config
	webSearchOpen                 bool
	webSearchChoice               string
	webSearchDraft                *text.Editor
	webSearchError                string
	webSearchErrorTemplate        string
	dateTimeFocus                 bool
	dateTimeDraft                 *text.Editor
	dateTimeDraftReverse          bool
	dateTimeError                 string
	dateTimeFormat                string
	dateTimeReverse               bool
	clock                         func() time.Time
	recentPath                    string
	recentEntries                 []recent.Entry
	closedPath                    string
	closedHistory                 []recent.Entry
	pendingSystemDocuments        []string
	pendingClose                  int
	batchActive                   bool
	batchQueue                    []closeTarget
	batchKeep                     *document.Document
	batchClosed                   int
	pendingReload                 int
	renameDoc                     *document.Document
	renameSource                  *document.Document
	renameField                   *text.Editor
	renamePlan                    *document.RenamePlan
	renameFocus                   bool
	notice                        string
	noChangeNoticeDoc             *document.Document
	noChangeNoticeRevision        uint64
	showLineNumbers               bool
	changeHistoryView             string
	showWhitespace                bool
	showEOL                       bool
	showIndentGuides              bool
	showWrapSymbol                bool
	showNonPrinting               bool
	showControls                  bool
	npcMode                       string
	npcIncludeControls            bool
	representations               []components.CodeRepresentation
	representationsReady          bool
	lightweightPlainCache         map[*document.Document]lightweightPlainCacheEntry
	fontSize                      int
	subFontSize                   int
	zoomSync                      bool
	wrap                          bool
	tabWidth                      int
	indentMode                    string
	autoIndent                    bool
	autoClose                     bool
	preferencesPath               string
	themeChoice                   preferences.Theme
	nativeThemeChoice             preferences.Theme
	renderTheme                   syntax.Theme
	stopAppearanceWatch           func()
	themeMenuOpen                 bool
	printSettings                 printing.Settings
	preferencesOpen               bool
	preferencesPage               int
	language                      string
	uiTextSize                    string
	showTabNumbers                bool
	restorePreviousSession        bool
	restoreUnsavedChanges         bool
	restoreTemporaryFiles         bool
	autoCheckUpdates              bool
	autoUpdate                    bool
	updateChannel                 string
	chineseUI                     bool
	systemLanguages               func() []string
	resetPreferencesPending       bool
	preferencesNotice             string
	updates                       updateUI
	printFields                   [6]*text.Editor
	printFieldSelected            int
	printVariableIndex            int
	printVariableOpen             bool
	columnDialogOpen              bool
	columnFocus                   bool
	columnNumber                  bool
	columnText                    *text.Editor
	columnInitial                 *text.Editor
	columnIncrement               *text.Editor
	columnRepeat                  *text.Editor
	columnBase                    int
	columnUppercase               bool
	columnLeading                 document.ColumnLeading
	columnError                   string
	byteRangeOpen                 bool
	byteRangeInitialized          bool
	byteRangeMode                 int
	byteRangeStart                *text.Editor
	byteRangeEnd                  *text.Editor
	byteRangeUp                   bool
	byteRangeWrap                 bool
	byteRangeError                string
	byteRangeFocus                bool
	saveSessionOptionsOpen        bool
	saveSessionIncludeWorkspace   bool
	saveSessionError              string
	saveSessionPicker             func(app.SaveFileOptions, app.SaveFileCheckbox) (app.SaveFileSelection, error)
	authorizeSave                 func(string, []byte, []byte) error
	launchAdministrator           func(string) error
	tabOffset                     int
	tabActive                     int
	tabVisible                    int
	tabHitIndices                 map[*document.Document]int
	tabNextHitIndex               int
	allowClose                    func()
	sessionPath                   string
	sessionDraftsPath             string
	unrestoredDrafts              bool
	removeRecovery                func(string) error
	preserveDraftsBackup          func(string) (string, error)
	closingDocs                   []*document.Document
	closingTabSettings            map[*document.Document]sessionTabSettings
	closingActive                 *document.Document
	closingPaneDocs               [2]*document.Document
	closingOwners                 map[*document.Document]int
	closingSplit                  bool
	closingActivePane             int
	closingDivider                float32
	recoveryPath                  string
	recoveryWriter                *recovery.Writer
	lastRecovery                  recovery.State
	closingAccepted               bool
	macroPath                     string
	macroLast                     []macro.Step
	namedMacroPath                string
	namedMacros                   []macro.Named
	macroSaveOpen                 bool
	macroRunOpen                  bool
	macroSourceOpen               bool
	macroDialogFocus              bool
	macroDialogError              string
	macroName                     *text.Editor
	macroCount                    *text.Editor
	macroRunIndex                 int
	macroUntilEOF                 bool
	macroSourceOffset             int
	macroSourceVisible            int
	macroSteps                    []macro.Step
	macroRecording                bool
	macroSource                   *document.Document
	macroTextBytes                int
	runPath                       string
	namedRuns                     []runcommand.Named
	runLauncher                   func(runcommand.Prepared) error
	runLast                       string
	runDialogOpen                 bool
	runSaveMode                   bool
	runVariablesOpen              bool
	runDialogFocus                bool
	runDialogError                string
	runInput                      *text.Editor
	runName                       *text.Editor
	runMenuOffset                 int
	runMenuVisible                int

	// changeView caches the change-margin decorations per document.
	changeView map[*document.Document]*changeViewCache
}

func newModel() *model {
	workingDirectory, _ := os.Getwd()
	space := workspace.New()
	var openConsole func(external.ConsoleKind, string) error
	if runtime.GOOS == "windows" {
		openConsole = external.OpenConsole
	}
	state := &model{
		udlHighlights:    make(map[*document.Document]udlHighlightCache),
		projects:         projectPanel{selected: -1},
		externalBindings: make(map[*document.Document]externalBinding),
		externalChanges:  make(map[*document.Document]string),
		launchWindow:     launchVivaPadWindow,
		changeView:       newChangeViewCache(),
		space:            space, editors: make(map[*document.Document]*components.CodeEditor),
		secondEditors: make(map[*document.Document]*components.CodeEditor), paneDocs: [2]*document.Document{space.Current()}, splitRatio: 0.5,
		paneOwner:      map[*document.Document]int{space.Current(): 0},
		languages:      make(map[*document.Document]string),
		bookmarks:      make(map[*document.Document]*bookmarkState),
		folded:         make(map[*document.Document]map[int]bool),
		foldCache:      make(map[*document.Document]foldCache),
		hiddenLines:    make(map[*document.Document][]hiddenLineRange),
		hiddenValue:    make(map[*document.Document]string),
		readOnly:       make(map[*document.Document]bool),
		pinned:         make(map[*document.Document]bool),
		tabColors:      make(map[*document.Document]uint8),
		folderExpanded: make(map[string]bool), folderCache: make(map[string][]foldertree.Entry),
		folderWatching:  make(map[string]os.FileInfo),
		functionSymbols: make(map[*document.Document]functionSymbolCache),
		functionFilter:  text.NewEditor(""), functionSelected: -1,
		revealPath:         external.Reveal,
		openNamedBrowser:   external.OpenFileInNamedBrowser,
		openConsole:        openConsole,
		launchSelectedFile: external.LaunchEditor,
		revealSelectedPath: external.RevealSelection,
		trashPath:          external.Trash,
		runLauncher:        runcommand.Launch,
		query:              text.NewEditor(""), incrementQuery: text.NewEditor(""), incrementCount: true,
		replacement: text.NewEditor(""), goToField: text.NewEditor(""),
		filesRoot: text.NewEditor(workingDirectory), filesPattern: text.NewEditor("*"),
		filesRecursive: true,
		menuOpen:       -1, pendingClose: -1, pendingReload: -1, resultSelected: -1, showLineNumbers: true, changeHistoryView: "margin", showIndentGuides: true, showControls: true, markWrap: true, markMode: "normal", fontSize: 13, subFontSize: 13,
		tabWidth: 4, indentMode: "language", autoIndent: true, autoClose: true, npcMode: "abbreviation",
		printSettings:  printing.DefaultSettings(),
		dateTimeFormat: datetime.DefaultFormat, clock: time.Now,
		language: "system", uiTextSize: "medium", restorePreviousSession: true, updateChannel: defaultUpdateChannel(),
		lastRecovery: recovery.State{Active: -1},
	}
	state.shortcuts, _ = shortcuts.Load("", state.shortcutCatalog())
	return state
}
