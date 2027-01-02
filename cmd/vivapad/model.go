package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"os"
	"runtime"
	"time"
	"vivapad/internal/datetime"
	"vivapad/internal/document"
	"vivapad/internal/external"
	"vivapad/internal/foldertree"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/preferences"
	"vivapad/internal/printing"
	"vivapad/internal/recovery"
	"vivapad/internal/runcommand"
	"vivapad/internal/shortcuts"
	"vivapad/internal/workspace"
)

var (
	tree                         = gfx.Tree{}
	page                         = tree.Feature("vivapad")
	menuScope                    = tree.Sub(page, tree.Name("menus"))
	menuItemScope                = tree.Sub(page, tree.Name("menu-items"))
	fileMenuPanelID              = tree.ID(page, "file-menu-panel")
	fileMenuPreviousID           = tree.ID(page, "file-menu-previous")
	fileMenuNextID               = tree.ID(page, "file-menu-next")
	viewMenuPanelID              = tree.ID(page, "view-menu-panel")
	viewMenuPreviousID           = tree.ID(page, "view-menu-previous")
	viewMenuNextID               = tree.ID(page, "view-menu-next")
	editMenuPanelID              = tree.ID(page, "edit-menu-panel")
	editMenuPreviousID           = tree.ID(page, "edit-menu-previous")
	editMenuNextID               = tree.ID(page, "edit-menu-next")
	searchMenuPanelID            = tree.ID(page, "search-menu-panel")
	searchMenuPreviousID         = tree.ID(page, "search-menu-previous")
	searchMenuNextID             = tree.ID(page, "search-menu-next")
	settingsMenuPanelID          = tree.ID(page, "settings-menu-panel")
	settingsMenuPreviousID       = tree.ID(page, "settings-menu-previous")
	settingsMenuNextID           = tree.ID(page, "settings-menu-next")
	toolsMenuPanelID             = tree.ID(page, "tools-menu-panel")
	toolsMenuPreviousID          = tree.ID(page, "tools-menu-previous")
	toolsMenuNextID              = tree.ID(page, "tools-menu-next")
	hiddenMenuScope              = tree.Sub(page, tree.Name("hidden-menus"))
	menuOverflowID               = tree.ID(page, "menu-overflow")
	fullscreenRestoreID          = tree.ID(page, "fullscreen-restore")
	postItRestoreID              = tree.ID(page, "post-it-restore")
	windowSortScope              = tree.Sub(page, tree.Name("window-sort"))
	windowSortPanelID            = tree.ID(page, "window-sort-panel")
	windowRecentScope            = tree.Sub(page, tree.Name("window-recent"))
	windowRecentPanelID          = tree.ID(page, "window-recent-panel")
	windowRecentPreviousID       = tree.ID(page, "window-recent-previous")
	windowRecentNextID           = tree.ID(page, "window-recent-next")
	windowsPanelID               = tree.ID(page, "windows-panel")
	windowsRowScope              = tree.Sub(page, tree.Name("windows-rows"))
	windowsHeaderScope           = tree.Sub(page, tree.Name("windows-headers"))
	windowsSortNameID            = windowsHeaderScope.At(0)
	windowsActivateID            = tree.ID(page, "windows-activate")
	windowsSaveID                = tree.ID(page, "windows-save")
	windowsCloseID               = tree.ID(page, "windows-close")
	windowsSortTabsID            = tree.ID(page, "windows-sort-tabs")
	windowsOKID                  = tree.ID(page, "windows-ok")
	windowsPreviousID            = tree.ID(page, "windows-previous")
	windowsNextID                = tree.ID(page, "windows-next")
	leftFoldScope                = tree.Sub(page, tree.Name("left-fold-markers"))
	rightFoldScope               = tree.Sub(page, tree.Name("right-fold-markers"))
	leftFoldBadgeScope           = tree.Sub(page, tree.Name("left-fold-badges"))
	rightFoldBadgeScope          = tree.Sub(page, tree.Name("right-fold-badges"))
	hideLineScope                = tree.Sub(page, tree.Name("left-hidden-line-markers"))
	rightHideLineScope           = tree.Sub(page, tree.Name("right-hidden-line-markers"))
	foldLevelScope               = tree.Sub(page, tree.Name("fold-levels"))
	documentMapID                = tree.ID(page, "document-map")
	documentMapCloseID           = tree.ID(page, "document-map-close")
	functionPanelID              = tree.ID(page, "function-list-panel")
	functionFilterID             = tree.ID(page, "function-list-filter")
	functionCloseID              = tree.ID(page, "function-list-close")
	functionSymbolScope          = tree.Sub(page, tree.Name("function-list-symbols"))
	leftDockWorkspaceID          = tree.ID(page, "left-dock-workspace")
	leftDockFunctionsID          = tree.ID(page, "left-dock-functions")
	leftDockDocumentsID          = tree.ID(page, "left-dock-documents")
	leftDockCharactersID         = tree.ID(page, "left-dock-characters")
	leftDockOutlineID            = tree.ID(page, "left-dock-outline")
	outlinePanelID               = tree.ID(page, "outline-panel")
	outlineCloseID               = tree.ID(page, "outline-close")
	outlineFilterID              = tree.ID(page, "outline-filter")
	outlineCopyPathID            = tree.ID(page, "outline-copy-path")
	outlineRowScope              = tree.Sub(page, tree.Name("outline-rows"))
	outlineToggleScope           = tree.Sub(page, tree.Name("outline-toggle"))
	markdownPreviewID            = tree.ID(page, "markdown-preview")
	markdownPreviewCloseID       = tree.ID(page, "markdown-preview-close")
	characterPanelID             = tree.ID(page, "character-panel")
	characterCloseID             = tree.ID(page, "character-close")
	characterPrevID              = tree.ID(page, "character-previous")
	characterNextID              = tree.ID(page, "character-next")
	characterHTMLID              = tree.ID(page, "character-html")
	characterCellScope           = tree.Sub(page, tree.Name("character-cells"))
	documentListPanelID          = tree.ID(page, "document-list-panel")
	documentListCloseID          = tree.ID(page, "document-list-close")
	documentListRowScope         = tree.Sub(page, tree.Name("document-list-rows"))
	documentListRowCloseScope    = tree.Sub(page, tree.Name("document-list-row-close"))
	documentListPreviousID       = tree.ID(page, "document-list-previous")
	documentListNextID           = tree.ID(page, "document-list-next")
	summaryCloseID               = tree.ID(page, "summary-close")
	summaryRowScope              = tree.Sub(page, tree.Name("summary-rows"))
	helpDialogID                 = tree.ID(page, "help-dialog")
	helpCloseID                  = tree.ID(page, "help-close")
	helpCopyID                   = tree.ID(page, "help-copy")
	helpRowScope                 = tree.Sub(page, tree.Name("help-rows"))
	languagePanelID              = tree.ID(page, "language-panel")
	languagePrevID               = tree.ID(page, "language-previous")
	languageNextID               = tree.ID(page, "language-next")
	charsetScope                 = tree.Sub(page, tree.Name("character-sets"))
	charsetPanelID               = tree.ID(page, "character-sets-panel")
	charsetPrevID                = tree.ID(page, "character-sets-previous")
	charsetNextID                = tree.ID(page, "character-sets-next")
	savedMacroScope              = tree.Sub(page, tree.Name("saved-macros"))
	savedMacroPanelID            = tree.ID(page, "saved-macros-panel")
	savedMacroPrevID             = tree.ID(page, "saved-macros-previous")
	savedMacroNextID             = tree.ID(page, "saved-macros-next")
	macroNameID                  = tree.ID(page, "macro-name")
	macroSaveID                  = tree.ID(page, "macro-save")
	macroRunID                   = tree.ID(page, "macro-run")
	macroCancelID                = tree.ID(page, "macro-cancel")
	macroCountID                 = tree.ID(page, "macro-count")
	macroSourceID                = tree.ID(page, "macro-source")
	macroCountModeID             = tree.ID(page, "macro-count-mode")
	macroEOFModeID               = tree.ID(page, "macro-eof-mode")
	macroSourceScope             = tree.Sub(page, tree.Name("macro-sources"))
	runOpenID                    = tree.ID(page, "run-open")
	runMenuPanelID               = tree.ID(page, "run-menu-panel")
	runMenuPreviousID            = tree.ID(page, "run-menu-previous")
	runMenuNextID                = tree.ID(page, "run-menu-next")
	runNamedScope                = tree.Sub(page, tree.Name("run-named-commands"))
	runDialogInputID             = tree.ID(page, "run-dialog-input")
	runDialogNameID              = tree.ID(page, "run-dialog-name")
	runDialogBrowseID            = tree.ID(page, "run-dialog-browse")
	runDialogVariablesID         = tree.ID(page, "run-dialog-variables")
	runDialogExecuteID           = tree.ID(page, "run-dialog-execute")
	runDialogSaveID              = tree.ID(page, "run-dialog-save")
	runDialogCancelID            = tree.ID(page, "run-dialog-cancel")
	runVariableScope             = tree.Sub(page, tree.Name("run-variables"))
	preferencesEditingID         = tree.ID(page, "preferences-editing")
	preferencesViewID            = tree.ID(page, "preferences-view")
	preferencesPrintID           = tree.ID(page, "preferences-print")
	preferencesPrintBandsID      = tree.ID(page, "preferences-print-bands")
	preferencesPrintFontsID      = tree.ID(page, "preferences-print-fonts")
	preferencesSymbolsID         = tree.ID(page, "preferences-symbols")
	printFontSizeDecreaseScope   = tree.Sub(page, tree.Name("print-font-size-decrease"))
	printFontSizeIncreaseScope   = tree.Sub(page, tree.Name("print-font-size-increase"))
	printFontBoldScope           = tree.Sub(page, tree.Name("print-font-bold"))
	printFontItalicScope         = tree.Sub(page, tree.Name("print-font-italic"))
	printColorScope              = tree.Sub(page, tree.Name("print-color-mode"))
	printLineNumbersID           = tree.ID(page, "print-line-numbers")
	printFormFeedID              = tree.ID(page, "print-form-feed")
	printMarginDecrementScope    = tree.Sub(page, tree.Name("print-margin-decrement"))
	printMarginIncrementScope    = tree.Sub(page, tree.Name("print-margin-increment"))
	printBandFieldScope          = tree.Sub(page, tree.Name("print-band-fields"))
	printVariableButtonID        = tree.ID(page, "print-variable-button")
	printVariableScope           = tree.Sub(page, tree.Name("print-variables"))
	printInsertVariableID        = tree.ID(page, "print-insert-variable")
	preferencesTabScope          = tree.Sub(page, tree.Name("preferences-tab-width"))
	preferencesIndentScope       = tree.Sub(page, tree.Name("preferences-indent-mode"))
	preferencesAutoIndentID      = tree.ID(page, "preferences-auto-indent")
	preferencesPairBracketsID    = tree.ID(page, "preferences-pair-brackets")
	preferencesLineNumbersID     = tree.ID(page, "preferences-line-numbers")
	preferencesWrapID            = tree.ID(page, "preferences-word-wrap")
	preferencesWhitespaceID      = tree.ID(page, "preferences-whitespace")
	preferencesEOLID             = tree.ID(page, "preferences-eol")
	preferencesIndentGuideID     = tree.ID(page, "preferences-indent-guide")
	preferencesZoomSyncID        = tree.ID(page, "preferences-zoom-sync")
	preferencesHeaderLayoutScope = tree.Sub(page, tree.Name("preferences-header-layout"))
	preferencesNPCModeScope      = tree.Sub(page, tree.Name("preferences-npc-mode"))
	preferencesNPCIncludeID      = tree.ID(page, "preferences-npc-include-controls")
	preferencesSearchID          = tree.ID(page, "preferences-search")
	preferencesCloseID           = tree.ID(page, "preferences-close")
	columnTextModeID             = tree.ID(page, "column-text-mode")
	columnNumberModeID           = tree.ID(page, "column-number-mode")
	columnTextID                 = tree.ID(page, "column-text")
	columnInitialID              = tree.ID(page, "column-initial")
	columnIncrementID            = tree.ID(page, "column-increment")
	columnRepeatID               = tree.ID(page, "column-repeat")
	columnBaseScope              = tree.Sub(page, tree.Name("column-base"))
	columnLeadingScope           = tree.Sub(page, tree.Name("column-leading"))
	columnUppercaseID            = tree.ID(page, "column-uppercase")
	columnApplyID                = tree.ID(page, "column-apply")
	columnCancelID               = tree.ID(page, "column-cancel")
	byteRangeModeScope           = tree.Sub(page, tree.Name("byte-range-modes"))
	byteRangeStartID             = tree.ID(page, "byte-range-start")
	byteRangeEndID               = tree.ID(page, "byte-range-end")
	byteRangeUpID                = tree.ID(page, "byte-range-up")
	byteRangeDownID              = tree.ID(page, "byte-range-down")
	byteRangeCustomID            = byteRangeModeScope.At(2)
	byteRangeWrapID              = tree.ID(page, "byte-range-wrap")
	byteRangeFindID              = tree.ID(page, "byte-range-find")
	byteRangeCloseID             = tree.ID(page, "byte-range-close")
	byteRangePanelID             = tree.ID(page, "byte-range-panel")
	saveSessionWorkspaceID       = tree.ID(page, "save-session-workspace")
	saveSessionConfirmID         = tree.ID(page, "save-session-confirm")
	saveSessionCancelID          = tree.ID(page, "save-session-cancel")
	macroSourcePrevID            = tree.ID(page, "macro-sources-previous")
	macroSourceNextID            = tree.ID(page, "macro-sources-next")
	tabScope                     = tree.Sub(page, tree.Name("tabs"))
	tabCloseScope                = tree.Sub(page, tree.Name("tab-close"))
	tabPinScope                  = tree.Sub(page, tree.Name("tab-pin"))
	leftTabScope                 = tree.Sub(page, tree.Name("left-tabs"))
	rightTabScope                = tree.Sub(page, tree.Name("right-tabs"))
	leftCloseScope               = tree.Sub(page, tree.Name("left-tab-close"))
	rightCloseScope              = tree.Sub(page, tree.Name("right-tab-close"))
	leftPinScope                 = tree.Sub(page, tree.Name("left-tab-pin"))
	rightPinScope                = tree.Sub(page, tree.Name("right-tab-pin"))
	leftTabsBackID               = tree.ID(page, "left-tabs-back")
	leftTabsNextID               = tree.ID(page, "left-tabs-next")
	rightTabsBackID              = tree.ID(page, "right-tabs-back")
	rightTabsNextID              = tree.ID(page, "right-tabs-next")
	tabLeftID                    = tree.ID(page, "tabs-left")
	tabRightID                   = tree.ID(page, "tabs-right")
	tabBarID                     = tree.ID(page, "tab-bar")
	tabNewID                     = tree.ID(page, "tab-new")
	resultScope                  = tree.Sub(page, tree.Name("file-results"))
	recentScope                  = tree.Sub(page, tree.Name("recent-files"))
	lineScope                    = tree.Sub(page, tree.Name("line-operations"))
	insertDateScope              = tree.Sub(page, tree.Name("insert-date-time"))
	linePanelID                  = tree.ID(page, "line-operations-panel")
	linePrevID                   = tree.ID(page, "line-operations-previous")
	lineNextID                   = tree.ID(page, "line-operations-next")
	caseScope                    = tree.Sub(page, tree.Name("convert-case"))
	commentScope                 = tree.Sub(page, tree.Name("comment-uncomment"))
	eolScope                     = tree.Sub(page, tree.Name("eol-conversion"))
	symbolScope                  = tree.Sub(page, tree.Name("show-symbol"))
	viewTabScope                 = tree.Sub(page, tree.Name("view-tab-commands"))
	namedBrowserScope            = tree.Sub(page, tree.Name("named-browser-commands"))
	viewTabPanelID               = tree.ID(page, "view-tab-panel")
	viewTabPreviousID            = tree.ID(page, "view-tab-previous")
	viewTabNextID                = tree.ID(page, "view-tab-next")
	hashScope                    = tree.Sub(page, tree.Name("hash-tools"))
	sessionScope                 = tree.Sub(page, tree.Name("session-menu"))
	bookmarkScope                = tree.Sub(page, tree.Name("bookmark-menu"))
	changeHistoryScope           = tree.Sub(page, tree.Name("change-history-menu"))
	markJumpScope                = tree.Sub(page, tree.Name("mark-jump-menu"))
	styleMenuScope               = tree.Sub(page, tree.Name("style-menu"))
	closeMultipleScope           = tree.Sub(page, tree.Name("close-multiple-menu"))
	containingFolderScope        = tree.Sub(page, tree.Name("containing-folder-menu"))
	autoCompletionScope          = tree.Sub(page, tree.Name("auto-completion-menu"))
	selectedSearchScope          = tree.Sub(page, tree.Name("selected-search-menu"))
	wordCompletionScope          = tree.Sub(page, tree.Name("word-completion"))
	calltipLabelID               = tree.ID(page, "calltip-label")
	calltipArgumentID            = tree.ID(page, "calltip-argument")
	calltipPreviousID            = tree.ID(page, "calltip-previous")
	calltipNextID                = tree.ID(page, "calltip-next")
	blankScope                   = tree.Sub(page, tree.Name("blank-operations"))
	copyPathsScope               = tree.Sub(page, tree.Name("copy-paths"))
	pasteSpecialScope            = tree.Sub(page, tree.Name("paste-special"))
	onSelectionScope             = tree.Sub(page, tree.Name("on-selection"))
	webSearchEngineScope         = tree.Sub(page, tree.Name("web-search-engines"))
	webSearchDialogID            = tree.ID(page, "web-search-dialog")
	webSearchTemplateID          = tree.ID(page, "web-search-template")
	webSearchSaveID              = tree.ID(page, "web-search-save")
	webSearchCancelID            = tree.ID(page, "web-search-cancel")
	multiSelectAllScope          = tree.Sub(page, tree.Name("multi-select-all"))
	multiSelectNextScope         = tree.Sub(page, tree.Name("multi-select-next"))
	readOnlyScope                = tree.Sub(page, tree.Name("read-only"))
	folderRowScope               = tree.Sub(page, tree.Name("folder-rows"))
	folderPanelID                = tree.ID(page, "folder-panel")
	folderAddID                  = tree.ID(page, "folder-add")
	folderRefreshID              = tree.ID(page, "folder-refresh")
	folderCloseID                = tree.ID(page, "folder-close")
	recentClearID                = tree.ID(page, "recent-clear")
	recentRestoreID              = tree.ID(page, "recent-restore")

	newID                  = tree.ID(page, "new")
	openID                 = tree.ID(page, "open")
	saveID                 = tree.ID(page, "save")
	undoID                 = tree.ID(page, "undo")
	redoID                 = tree.ID(page, "redo")
	cutID                  = tree.ID(page, "cut")
	copyID                 = tree.ID(page, "copy")
	pasteID                = tree.ID(page, "paste")
	searchID               = tree.ID(page, "search")
	toolbarCommandCenterID = tree.ID(page, "toolbar-command-center")
	toolbarSidebarID       = tree.ID(page, "toolbar-sidebar")
	toolbarSplitID         = tree.ID(page, "toolbar-split")
	toolbarWrapID          = tree.ID(page, "toolbar-wrap")
	leftDockSplitterID     = tree.ID(page, "left-dock-splitter")
	resultsSplitterID      = tree.ID(page, "results-splitter")
	comparePrevID          = tree.ID(page, "compare-prev")
	compareNextID          = tree.ID(page, "compare-next")
	compareCloseID         = tree.ID(page, "compare-close")
	compareSpaceID         = tree.ID(page, "compare-opt-space")
	compareCaseID          = tree.ID(page, "compare-opt-case")
	compareEOLID           = tree.ID(page, "compare-opt-eol")
	compareApplyRightID    = tree.ID(page, "compare-apply-right")
	compareApplyLeftID     = tree.ID(page, "compare-apply-left")
	tabContextScope        = tree.ID(page, "tab-context-menu")
	tabContextItems        = tree.Sub(page, tree.Name("tab-context-items"))
	tabContextDismissID    = tree.ID(page, "tab-context-dismiss")
	largeFollowResumeID    = tree.ID(page, "large-follow-resume")
	editorID               = tree.ID(page, "editor")
	scrollbarID            = tree.ID(page, "editor-scrollbar")
	horizontalBarID        = tree.ID(page, "editor-horizontal-scrollbar")
	rightEditorID          = tree.ID(page, "right-editor")
	rightScrollbarID       = tree.ID(page, "right-scrollbar")
	rightHorizontalID      = tree.ID(page, "right-horizontal-scrollbar")
	leftPaneID             = tree.ID(page, "left-pane")
	rightPaneID            = tree.ID(page, "right-pane")
	splitterID             = tree.ID(page, "editor-splitter")
	queryID                = tree.ID(page, "query")
	markPanelID            = tree.ID(page, "mark-panel")
	markBookmarkID         = tree.ID(page, "mark-bookmark")
	markPurgeID            = tree.ID(page, "mark-purge")
	markInSelectionID      = tree.ID(page, "mark-in-selection")
	markWrapID             = tree.ID(page, "mark-wrap")
	markDotAllID           = tree.ID(page, "mark-dot-all")
	markModeScope          = tree.Sub(page, tree.Name("mark-mode"))
	markAllID              = tree.ID(page, "mark-all")
	markClearID            = tree.ID(page, "mark-clear")
	markCopyID             = tree.ID(page, "mark-copy")
	markCloseID            = tree.ID(page, "mark-close")
	incrementQueryID       = tree.ID(page, "increment-query")
	incrementPreviousID    = tree.ID(page, "increment-previous")
	incrementNextID        = tree.ID(page, "increment-next")
	incrementMatchCaseID   = tree.ID(page, "increment-match-case")
	incrementHighlightID   = tree.ID(page, "increment-highlight")
	incrementCountID       = tree.ID(page, "increment-count")
	incrementCloseID       = tree.ID(page, "increment-close")
	replacementID          = tree.ID(page, "replacement")
	findNextID             = tree.ID(page, "find-next")
	findPreviousID         = tree.ID(page, "find-previous")
	findAllCurrentID       = tree.ID(page, "find-all-current")
	replaceID              = tree.ID(page, "replace")
	replaceAllID           = tree.ID(page, "replace-all")
	searchInSelectionID    = tree.ID(page, "search-in-selection")
	searchEngineBadgeID    = tree.ID(page, "search-engine-badge")
	replacementHintID      = tree.ID(page, "replacement-hint")
	searchErrorHintID      = tree.ID(page, "search-error-hint")
	replaceOpenID          = tree.ID(page, "replace-open")
	searchCloseID          = tree.ID(page, "search-close")
	matchCaseID            = tree.ID(page, "match-case")
	wholeWordID            = tree.ID(page, "whole-word")
	regexID                = tree.ID(page, "regex")
	preserveCaseID         = tree.ID(page, "preserve-case")
	goToFieldID            = tree.ID(page, "go-to-field")
	goToButtonID           = tree.ID(page, "go-to-button")
	goToCloseID            = tree.ID(page, "go-to-close")
	filesRootID            = tree.ID(page, "files-root")
	filesPatternID         = tree.ID(page, "files-pattern")
	filesExcludeID         = tree.ID(page, "files-exclude")
	filesGitignoreID       = tree.ID(page, "files-gitignore")
	filesBrowseID          = tree.ID(page, "files-browse")
	filesSearchID          = tree.ID(page, "files-search")
	filesCancelID          = tree.ID(page, "files-cancel")
	replacePreviewID       = tree.ID(page, "replace-preview")
	replaceConfirmID       = tree.ID(page, "replace-confirm")
	replaceCancelID        = tree.ID(page, "replace-cancel")
	replaceBackdropID      = tree.ID(page, "replace-backdrop")
	replaceConfirmListID   = tree.ID(page, "replace-confirm-list")
	filesRecursiveID       = tree.ID(page, "files-recursive")
	filesUnicodeID         = tree.ID(page, "files-unicode")
	filesGB18030ID         = tree.ID(page, "files-gb18030")
	filesWindowsID         = tree.ID(page, "files-windows-1252")
	filesBackdropID        = tree.ID(page, "files-backdrop")
	resultsPaneID          = tree.ID(page, "results-pane")
	resultsCloseID         = tree.ID(page, "results-close")
	menuDismissID          = tree.ID(page, "menu-dismiss")
	dialogBackdropID       = tree.ID(page, "dialog-backdrop")
	discardID              = tree.ID(page, "discard")
	cancelCloseID          = tree.ID(page, "cancel-close")
	saveCloseID            = tree.ID(page, "save-close")
	reloadConfirmID        = tree.ID(page, "reload-confirm")
	reloadCancelID         = tree.ID(page, "reload-cancel")
	renameFieldID          = tree.ID(page, "rename-field")
	renameApplyID          = tree.ID(page, "rename-apply")
	renameConfirmID        = tree.ID(page, "rename-confirm")
	renameCancelID         = tree.ID(page, "rename-cancel")
	trashConfirmID         = tree.ID(page, "trash-confirm")
	trashCancelID          = tree.ID(page, "trash-cancel")
	dateTimeFieldID        = tree.ID(page, "date-time-format-field")
	dateTimeReverseID      = tree.ID(page, "date-time-reverse")
	dateTimeApplyID        = tree.ID(page, "date-time-apply")
	dateTimeCancelID       = tree.ID(page, "date-time-cancel")
	hashInputID            = tree.ID(page, "hash-text-input")
	hashResultID           = tree.ID(page, "hash-result")
	hashEachLineID         = tree.ID(page, "hash-each-line")
	hashBrowseID           = tree.ID(page, "hash-browse-files")
	hashCopyID             = tree.ID(page, "hash-copy")
	hashCloseID            = tree.ID(page, "hash-close")
)

type lightweightPlainCacheEntry struct {
	editor   *text.Editor
	revision uint64
	plain    bool
	controls bool
}

type model struct {
	// Domain-grouped embedded sub-structs (P1-2 modularization).
	modelLargeFileState
	modelSyntaxThemeState
	modelSearchReplaceState
	modelMenuOverlayState
	modelMacroRunState
	modelTabDockState
	modelDialogUIState
	modelSessionSyncState
	modelEditorAuxState
	modelDocCacheState

	// Direct core/literal-initialized fields.
	startupIcon            func() app.WindowIcon
	sessions               map[*document.Document]*docSession
	udlHighlights          map[*document.Document]udlHighlightCache
	projects               projectPanel
	externalBindings       map[*document.Document]externalBinding
	externalChanges        map[*document.Document]string
	launchWindow           func(...string) error
	space                  *workspace.Workspace
	editors                map[*document.Document]*components.CodeEditor
	secondEditors          map[*document.Document]*components.CodeEditor
	paneDocs               [2]*document.Document
	paneOwner              map[*document.Document]int
	splitRatio             float32
	languages              map[*document.Document]string
	query                  *text.Editor
	incrementQuery         *text.Editor
	incrementCount         bool
	replacement            *text.Editor
	goToField              *text.Editor
	filesRoot              *text.Editor
	filesPattern           *text.Editor
	filesExclude           *text.Editor
	filesRespectGitignore  bool
	markWrap               bool
	markMode               string
	bookmarks              map[*document.Document]*bookmarkState
	folded                 map[*document.Document]map[int]bool
	foldCache              map[*document.Document]foldCache
	hiddenLines            map[*document.Document][]hiddenLineRange
	hiddenValue            map[*document.Document]string
	readOnly               map[*document.Document]bool
	pinned                 map[*document.Document]bool
	tabColors              map[*document.Document]uint8
	folderRoots            []string
	functionFilter         *text.Editor
	functionSymbols        map[*document.Document]functionSymbolCache
	functionSelected       int
	folderExpanded         map[string]bool
	folderCache            map[string][]foldertree.Entry
	folderWatching         map[string]os.FileInfo
	revealPath             func(string) error
	openConsole            func(external.ConsoleKind, string) error
	launchSelectedFile     func(string) error
	revealSelectedPath     func(string) error
	trashPath              func(string) error
	multiSelectOptions     document.SearchOptions
	filesRecursive         bool
	resultSelected         int
	menuOpen               int
	openNamedBrowser       func(external.NamedBrowser, string) error
	dateTimeFormat         string
	clock                  func() time.Time
	pendingClose           int
	pendingReload          int
	showLineNumbers        bool
	stickyScroll           bool
	changeHistoryView      string
	showIndentGuides       bool
	showControls           bool
	npcMode                string
	fontSize               int
	subFontSize            int
	tabWidth               int
	indentMode             string
	autoIndent             bool
	autoClose              bool
	printSettings          printing.Settings
	language               string
	uiTextSize             string
	restorePreviousSession bool
	adminSaveCacheMinutes  int
	adminSaveCacheDraft    *text.Editor
	rainbowCSV             bool
	autoDetectLanguage     bool
	editorConfigEnabled    bool
	updateChannel          string
	updateSource           string
	chineseUI              bool
	lastRecovery           recovery.State
	runLauncher            func(runcommand.Prepared) error
	changeView             map[*document.Document]*changeViewCache
}

func newModel() *model {
	workingDirectory, _ := os.Getwd()
	space := workspace.New()
	var openConsole func(external.ConsoleKind, string) error
	if runtime.GOOS == "windows" {
		openConsole = external.OpenConsole
	}
	state := &model{
		sessions:         make(map[*document.Document]*docSession),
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
		filesRoot: text.NewEditor(workingDirectory), filesPattern: text.NewEditor("*"), filesExclude: text.NewEditor(""),
		filesRecursive: true, filesRespectGitignore: true,
		menuOpen: -1, pendingClose: -1, pendingReload: -1, resultSelected: -1, showLineNumbers: true, stickyScroll: true, changeHistoryView: "margin", showIndentGuides: true, showControls: true, markWrap: true, markMode: "normal", fontSize: 13, subFontSize: 13,
		tabWidth: 4, indentMode: "language", autoIndent: true, autoClose: true, npcMode: "abbreviation",
		printSettings:  printing.DefaultSettings(),
		dateTimeFormat: datetime.DefaultFormat, clock: time.Now,
		language: "system", uiTextSize: "medium", restorePreviousSession: true, adminSaveCacheMinutes: 10, adminSaveCacheDraft: text.NewEditor("10"), updateChannel: defaultUpdateChannel(), updateSource: defaultUpdateSource(),
		rainbowCSV: true, autoDetectLanguage: true, editorConfigEnabled: true,
		lastRecovery: recovery.State{Active: -1},
	}
	state.globalHotkeyEnabled = true
	state.globalHotkeyShortcut = globalhotkey.DefaultShortcut
	state.globalHotkeyDraft = text.NewEditor(globalhotkey.DefaultShortcut)
	state.winHeaderScheme = "A"
	state.redaction = preferences.DefaultRedaction()
	state.markdownSplit.ratio = 0.5
	state.fontLigatures = true
	state.smoothWheel = true
	state.groupLargeTypingUndo = true
	state.logTimelineMode = true
	state.shortcuts, _ = shortcuts.Load("", state.shortcutCatalog())
	return state
}
