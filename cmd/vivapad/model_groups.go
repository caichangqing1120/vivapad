package main

import (
	"context"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"sync/atomic"
	"time"
	"vivapad/internal/document"
	"vivapad/internal/drafttrash"
	"vivapad/internal/foldertree"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/hashops"
	"vivapad/internal/localhistory"
	"vivapad/internal/logfilter"
	"vivapad/internal/macro"
	"vivapad/internal/outline"
	"vivapad/internal/preferences"
	"vivapad/internal/printing"
	"vivapad/internal/privatejson"
	"vivapad/internal/recent"
	"vivapad/internal/recovery"
	"vivapad/internal/runcommand"
	"vivapad/internal/searchfiles"
	"vivapad/internal/sharepack"
	"vivapad/internal/shortcuts"
	"vivapad/internal/singleinstance"
	"vivapad/internal/syntax"
	"vivapad/internal/themeimport"
	"vivapad/internal/websearch"
	"vivapad/internal/wheelsmooth"
	"vivapad/internal/workbench"
)

// model_groups.go partitions model fields into 9 domain-grouped embedded structs
// to establish incremental controller ownership boundaries without breaking
// existing promoted field references across cmd/vivapad.
//
// Gradual Decoupling & Migration Conventions:
//  1. Freeze promoted fields: do NOT add new flat fields directly onto model or
//     these embedded groups when a field belongs to a single controller. Encapsulate
//     controller-private state inside a named sub-struct (see workbenchHostState /
//     workbenchHostMeta below).
//  2. Respect document-keyed map invariants: every map[*document.Document]T
//     reachable from model MUST be cleaned in model.releaseDocument(doc) and is
//     continuously enforced by TestAllDocumentKeyedMapsCleanedOnRelease.
//  3. Migrate one controller at a time: extract methods to operate on narrow
//     contracts (e.g. workbench.CommandContext) before un-embedding group fields.

// modelLargeFileState belongs to the Large File & Overlay Controller
// (large_file.go, large_input.go, large_search.go, large_overlay.go, hex_dialog.go).
// Document-keyed maps (cleaned on releaseDocument):
// largeViews, overlayJournals, largeStyledTokens, compressedArchives, largeTypingRuns.
type modelLargeFileState struct {
	hexView                   *hexDialog
	hexOffer                  *hexOffer
	largeViews                map[*document.Document][2]*largeView
	largeDragDoc              *document.Document
	largeDrag, largeDragPane  int
	largeSearch               *largeSearchJob
	largeEnd                  *largeEndJob
	largeCopy                 *largeCopyJob
	largeNoticeDoc            *document.Document
	largeNoticeText           string
	largeReplace              *largeReplaceRequest
	largeReplaceConfirmOpen   bool
	overlayEnableDoc          *document.Document
	largeSave                 *overlaySaveJob
	overlayJournals           map[*document.Document]*overlayJournal
	overlaySessionRequired    bool
	largeRecovery             []largeRecoveryCandidate
	largeResultRevision       uint64
	largeResultOverlayVersion uint64
	largeResultOverlay        bool
	saveLargeFilePicker       func(app.SaveFileOptions) (string, error)
	largeStyledTokens         map[*document.Document][tokenStyleCount]string
	compressedArchives        map[*document.Document]*compressedDocMeta
	largeTypingRuns           map[*document.Document]*largeTypingTracker
	groupLargeTypingUndo      bool
	largeExtract              *largeExtractJob
}

// modelSyntaxThemeState belongs to the Syntax Highlighting, UDL & Theme Controller
// (syntax*.go, theme*.go, style_configurator.go, udl*.go).
// Document-keyed maps (cleaned on releaseDocument):
// lineHighlighters, asyncHighlighters, ansiBackgrounds, styledMarks.
type modelSyntaxThemeState struct {
	styles               preferences.Styles
	editorStyle          *editorStyleCache
	udlPath              string
	udls                 []syntax.UDL
	languageFilter       *text.Editor
	showMoreLanguages    bool
	syntax               syntax.Highlighter
	lineHighlighters     map[*document.Document]syntax.LineHighlighter
	asyncHighlighters    map[*document.Document]*syntax.AsyncLineHighlighter
	ansiBackgrounds      map[*document.Document]*syntax.ANSIBackground
	incrementHighlight   bool
	styledMarks          map[*document.Document]*styleMarkState
	nextAutoTokenStyle   int
	languageOffset       int
	languageVisible      int
	styleMenuMode        string
	themeChoice          preferences.Theme
	nativeThemeChoice    preferences.Theme
	nativeAppearanceMode string
	preferredLightTheme  string
	preferredDarkTheme   string
	renderTheme          syntax.Theme
	themeMenuOpen        bool
	systemLanguages      func() []string
	customThemes         []themeimport.Theme
	activeCustomTheme    *themeimport.Theme
}

// modelSearchReplaceState belongs to the Search, Replace, Results, Log Filter,
// Outline & Markdown Preview Controller (model_search.go, search*.go, results*.go,
// log_timeline.go, outline*.go, markdown*.go, hash*.go, web_search.go).
// Migration note: new search/filter sub-panels should attach to dedicated sub-structs
// (like logFilter, timeSliceUI, pipelineUI, searchAssist) rather than flat fields.
type modelSearchReplaceState struct {
	markdownPreviewState
	resultCustomHeight            float32
	resultResizing                bool
	resultResizeStartY            float32
	resultResizeStartH            float32
	outlineFilter                 *text.Editor
	outlineFilterFocus            bool
	pipelineUI                    *pipelineUIState
	pipelineHistory               []string
	replaceExcluded               map[string]bool
	liveSearchDoc                 *document.Document
	liveSearchMark                text.Span
	searchSelectionScope          searchSelectionBounds
	incrementOpen                 bool
	incrementMatchCase            bool
	incrementStatus               string
	incrementMatches              []text.Span
	incrementFocusPending         bool
	incrementReturnFocusRequested bool
	incrementReturnFocusArmed     bool
	incrementDocument             *document.Document
	incrementValue                string
	searchOptions                 document.SearchOptions
	searchInSelection             bool
	searchEngineCache             searchEngineCache
	marks                         searchMarkCache
	markedDocument                *document.Document
	markedValue                   string
	markedSpans                   []text.Span
	markedTracking                indicatorTracker
	markDialogOpen                bool
	markFocusPending              bool
	markBookmarkLine              bool
	markPurge                     bool
	markInSelection               bool
	markDotAll                    bool
	functionFilterFocus           bool
	functionLastQuery             string
	searchOpen                    bool
	searchFocusPending            bool
	goToOpen                      bool
	filesReplaceMode              bool
	filesSearching                bool
	replaceConfirmOpen            bool
	replacePlan                   *searchfiles.ReplacePlan
	resultsOpen                   bool
	fileResults                   searchfiles.Result
	logFilter                     *logFilterState
	timeSliceUI                   *timeSliceUIState
	resultRowIDs                  []gfx.ID
	resultNextRowID               int
	resultDocument                *document.Document
	resultDocuments               []*document.Document
	resultOpenDocuments           bool
	openResults                   *openSearchSummary
	resultQuery                   string
	resultOffset                  int
	resultVisible                 int
	resultScrolled                bool
	resultBar                     components.ScrollAreaGeometry
	resultBarGrabY                float32
	resultBarDragging             bool
	resultGroupByFile             bool
	resultCollapsedGroups         map[string]bool
	resultFilter                  *text.Editor
	resultLastFilter              string
	resultCopyFn                  func(string) error
	resultFocusRequested          bool
	resultFocusArmed              bool
	resultFocusMode               bool
	resultReturnToEditor          bool
	searchCancel                  context.CancelFunc
	searchReplies                 fileSearchMailbox
	openSearch                    *openSearchJob
	postBrowserResult             func(func())
	searchMenuOffset              int
	searchMenuVisible             int
	hashResultLayout              components.TextareaLayout
	hashResult                    string
	bookmarkMenuOpen              bool
	markJumpMenuOpen              bool
	markJumpPrevious              bool
	selectedSearchMenuOpen        bool
	webSearch                     websearch.Config
	webSearchOpen                 bool
	webSearchChoice               string
	webSearchDraft                *text.Editor
	webSearchError                string
	webSearchErrorTemplate        string
	preferencesSearch             *text.Editor
	searchAssist                  searchAssistState
	columnIncrement               *text.Editor
}

// modelMenuOverlayState belongs to the Menu Bar, Submenu Popups & Context Menu
// Controller (menu*.go, context_menu*.go, status_popup.go).
// Migration note: submenu open flags are reset centrally via closeAllMenuSubmenus().
type modelMenuOverlayState struct {
	lastMenuHover         gfx.ID
	pendingMenuFocus      gfx.ID
	editorContext         editorContextMenu
	tabContext            tabContextMenu
	folderContext         folderContextMenu
	statusPopup           statusPopup
	fileMenuOffset        int
	fileMenuVisible       int
	menuOverflowOpen      bool
	winHeaderScheme       string
	winAppMenuOpen        bool
	winAppMenuHadChild    bool
	menuFirstHidden       int
	windowSortMenuOpen    bool
	nativeMenuBar         bool
	charsetMenuOpen       bool
	savedMacroMenuOpen    bool
	lineMenuOpen          bool
	hashMenuOpen          bool
	productivityMenu      string
	symbolMenuOpen        bool
	viewTabMenuOpen       bool
	namedBrowserMenuOpen  bool
	foldMenuOpen          bool
	foldMenuUnfold        bool
	viewMenuOffset        int
	viewMenuVisible       int
	editMenuOffset        int
	editMenuVisible       int
	settingsMenuOffset    int
	settingsMenuVisible   int
	toolsMenuOffset       int
	toolsMenuVisible      int
	hashMenuIndex         int
	lineMenuOffset        int
	lineMenuVisible       int
	caseMenuOpen          bool
	commentMenuOpen       bool
	eolMenuOpen           bool
	sessionMenuOpen       bool
	changeHistoryMenuOpen bool
	closeMultipleMenuOpen bool
	containingMenuOpen    bool
	autoMenuOpen          bool
	blankMenuOpen         bool
	copyPathsMenuOpen     bool
	onSelectionMenuOpen   bool
	multiAllMenuOpen      bool
	multiNextMenuOpen     bool
	menuPointerShift      bool
	readOnlyMenuOpen      bool
	runMenuOffset         int
	runMenuVisible        int
}

// modelMacroRunState belongs to the Macro Recording/Playback, Shortcut Mapper &
// External Run Controller (macro.go, shortcuts*.go, run_command*.go, global_hotkey*.go).
// Migration note: macro-safe command eligibility is transitioning to declarative
// workbench.MacroSafe flags queried in model_commands.go.
type modelMacroRunState struct {
	shortcuts             *shortcuts.Registry
	mapper                *shortcutMapper
	prefMapper            *shortcutMapper
	savedMacroOffset      int
	savedMacroVisible     int
	macroPath             string
	macroLast             []macro.Step
	namedMacroPath        string
	namedMacros           []macro.Named
	macroSaveOpen         bool
	macroRunOpen          bool
	macroSourceOpen       bool
	macroDialogFocus      bool
	macroDialogError      string
	macroName             *text.Editor
	macroCount            *text.Editor
	macroRunIndex         int
	macroUntilEOF         bool
	macroSourceOffset     int
	macroSourceVisible    int
	macroSteps            []macro.Step
	macroRecording        bool
	macroSource           *document.Document
	macroTextBytes        int
	runPath               string
	namedRuns             []runcommand.Named
	runLast               string
	runDialogOpen         bool
	runSaveMode           bool
	runVariablesOpen      bool
	runDialogFocus        bool
	runDialogError        string
	runInput              *text.Editor
	runName               *text.Editor
	globalHotkeyHandle    globalhotkey.Handle
	hotkeyErr             error
	hotkeyAttempted       bool
	hotkeyRegister        func(string, func()) (globalhotkey.Handle, error)
	globalHotkeyEnabled   bool
	globalHotkeyShortcut  string
	globalHotkeyDraft     *text.Editor
	globalHotkeyStatus    string
	globalHotkeyAction    func()
	launchServer          *singleinstance.Server
	launchWaiters         []*launchWaiter
	waitCloseWindowOnDone bool
}

// modelTabDockState belongs to the Tab Bar, Split Pane, Side/Bottom Docks &
// CSV/NDJSON Virtual Table Controller (model_tabs.go, split*.go, folder*.go,
// document_map.go, document_list*.go, csv_table.go, tab_picker.go).
// Document-keyed maps (cleaned on releaseDocument):
// documentListRowIDs, csvTables, tabHitIndices, closingTabSettings.
type modelTabDockState struct {
	tabDragDoc                 *document.Document
	tabDragPane                int
	tabDragStartX, tabDragX    float32
	tabDragStartY, tabDragY    float32
	tabDropSplitZone           int
	tabCloseLockedWidth        float32
	tabDragging                bool
	tabDragTarget              int
	leftDockCustomWidth        float32
	leftDockResizing           bool
	leftDockResizeStartX       float32
	leftDockResizeStartW       float32
	projectsPath               string
	outlineExpanded            map[string]bool
	outlineExpandedGen         uint64
	outlineSelectedPath        string
	outlineSelectedLine        int
	outlineOffset              int
	outlinePageRows            int
	outlineQueryScroll         int
	outlineQueryVisible        int
	outlineQueryTotal          int
	outlineCacheDoc            *document.Document
	outlineCacheLen            int
	outlineCacheHash           uint64
	outlineCacheMode           string
	outlineNodes               []outline.Node
	outlineErr                 error
	outlineFlat                []outline.FlatNode
	outlineCopyFn              func(string) error
	overviewRulerBounds        [2]gfx.Rect
	overviewRulerDragging      bool
	overviewRulerDragPane      int
	paneTabOffset              [2]int
	paneTabVisible             [2]int
	paneTabIndex               [2]int
	paneTabBounds              [2]gfx.Rect
	paneTabAnchor              [2]*document.Document
	paneTabScratch             [2][]*document.Document
	splitEnabled               bool
	splitHorizontal            bool
	activePane                 int
	splitDragging              bool
	splitWidth                 float32
	splitHeight                float32
	activeBottomDock           string
	outlineVisible             bool
	archiveExplorer            archiveExplorerState
	folderVisible              bool
	documentMapVisible         bool
	documentMapDragging        bool
	documentMapContent         gfx.Rect
	timelineBrush              timelineBrushState
	documentMapViewHeight      float32
	functionListVisible        bool
	documentListVisible        bool
	documentListRows           []documentListRow
	documentListRowIDs         [2]map[*document.Document]int
	documentListNextRowID      int
	documentListOffset         int
	documentListVisibleRows    int
	documentListAnchor         *document.Document
	documentListAnchorPane     int
	documentListFocusRequested bool
	activeLeftDock             string
	characterTable             *characterTable
	folderRowsSnapshot         []folderRow
	folderSelected             string
	folderOffset               int
	folderRowHits              []folderRowHit
	folderNextRowID            int
	folderOps                  folderWorkspaceOps
	folderFocusPath            string
	folderWatchRefreshPending  bool
	folderWatchDirty           bool
	folderWatchDeadline        time.Time
	folderWatcher              *foldertree.Watcher
	folderWatchUnavailable     bool
	selectionDragPane          int
	csvTables                  map[*document.Document]*csvTableState
	csvResizeDoc               *document.Document
	csvResizeCol               int
	csvResizeStartX            float32
	csvResizeStartW            float32
	windowsDialogPane          int
	viewTabOffset              int
	viewTabVisible             int
	showTabNumbers             bool
	tabOffset                  int
	tabActive                  int
	tabVisible                 int
	tabHitIndices              map[*document.Document]int
	tabNextHitIndex            int
	tabPicker                  tabOverflowPickerState
	closingTabSettings         map[*document.Document]sessionTabSettings
	closingPaneDocs            [2]*document.Document
	closingSplit               bool
	closingSplitHorizontal     bool
	closingActivePane          int
	openFolderFn               func(string) error
	activeKeymapPreset         string
}

// modelDialogUIState belongs to the Modal Dialogs, Command Palette, Preferences,
// Productivity Overlays & Onboarding Controller (model_dialogs.go, model_prefs.go,
// command_palette.go, modal_stack.go, extensions_ui.go, feedback_dialog.go,
// onboarding.go, local_history*.go, draft_trash*.go, clipboard_ring*.go, snippets*.go).
// Migration note: new dialogs must register in modal_stack.go and keep state in a
// dedicated struct field (like feedback, onboarding, commandPalette).
type modelDialogUIState struct {
	m5                         *m5Dialog
	batchConvert               *batchConvertDialog
	nppImport                  *nppImportDialog
	commandPalette             *commandPalette
	paletteMRU                 []string
	toast                      toastState
	toastAction                func()
	summaryOpen                bool
	helpMode                   uint8
	helpDetails                buildDetails
	helpCopyStatus             string
	summary                    documentSummary
	pendingTrash               *trashRequest
	multiSelectionHistory      [2][]multiSelectionTransition
	multiSelectionHistoryIndex [2]int
	rectangleHistory           [2][]rectangleTransition
	rectangleHistoryIndex      [2]int
	filesDialogOpen            bool
	localHistoryStore          *localhistory.Store
	localHistoryUI             *localHistoryUIState
	draftTrashStore            *drafttrash.Store
	draftTrashUI               *draftTrashUIState
	clipboardRing              []clipboardRingEntry
	clipboardRingUI            *clipboardRingUIState
	snippetsUI                 *snippetsUIState
	extensions                 *extensionUIState
	printJob                   func(printing.Job) (int, error)
	windowsDialogOpen          bool
	recentOpen                 bool
	insertDateOpen             bool
	hashAlgorithm              hashops.Algorithm
	hashDialogOpen             bool
	hashMode                   hashDialogMode
	hashInput                  *text.Editor
	hashInputLayout            components.TextareaLayout
	hashTextKey                hashTextKey
	hashError                  string
	hashEachLine               bool
	hashFocus                  bool
	wordFocusPending           bool
	pasteSpecialOpen           bool
	dateTimeDialogOpen         bool
	dateTimeFocus              bool
	dateTimeDraft              *text.Editor
	dateTimeDraftReverse       bool
	dateTimeError              string
	dateTimeReverse            bool
	closedHistory              []recent.Entry
	draftTrashPath             string
	pendingSystemDocuments     []string
	batchActive                bool
	batchQueue                 []closeTarget
	batchKeep                  *document.Document
	batchClosed                int
	renameDoc                  *document.Document
	renameSource               *document.Document
	renameField                *text.Editor
	renamePlan                 *document.RenamePlan
	renameFocus                bool
	showNonPrinting            bool
	preferencesPath            string
	preferencesOpen            bool
	preferencesPage            int
	preferencesScrollY         float32
	preferencesMaxScroll       float32
	prefsCustomWidth           float32
	prefsCustomHeight          float32
	prefsResizeMode            int
	prefsResizeStartX          float32
	prefsResizeStartY          float32
	prefsResizeStartW          float32
	prefsResizeStartH          float32
	autoCheckUpdates           bool
	autoUpdate                 bool
	resetPreferencesPending    bool
	preferencesNotice          string
	redaction                  preferences.RedactionConfig
	prefStyleFields            [7]*text.Editor
	prefStyleTheme             preferences.Theme
	prefStyleLoaded            bool
	updates                    updateUI
	printFields                [6]*text.Editor
	printFieldSelected         int
	printVariableIndex         int
	printVariableOpen          bool
	columnDialogOpen           bool
	columnFocus                bool
	columnNumber               bool
	columnText                 *text.Editor
	columnInitial              *text.Editor
	columnRepeat               *text.Editor
	columnBase                 int
	columnUppercase            bool
	columnLeading              document.ColumnLeading
	columnError                string
	byteRangeOpen              bool
	saveSessionOptionsOpen     bool
	sessionDraftsPath          string
	unrestoredDrafts           bool
	preserveDraftsBackup       func(string) (string, error)
	crashBanner                crashBannerState
	crashDirOverride           string
	unregisterCrashHook        func()
	workerPanicNotice          atomic.Pointer[string]
	openURLFn                  func(string) error
	feedback                   feedbackDialogState
	activeCustomPalette        *themePalette
	onboarding                 onboardingState
}

// modelSessionSyncState belongs to the File I/O, External Watcher, Session
// Persistence & Crash Recovery Controller (model_session.go, model_file_ops.go,
// external_watch.go, recovery*.go, git_status.go, auto_save.go).
// Document-keyed maps (cleaned on releaseDocument):
// monitorPaused, legacyRecovery, monitors.
type modelSessionSyncState struct {
	monitorPaused               map[*document.Document]bool
	externalWatcher             *externalWatcher
	externalWatchFailed         bool
	legacyRecovery              map[*document.Document]*recovery.Tab // nil tab means clean before preedit
	openFilesPicker             func(app.OpenFileOptions) ([]string, error)
	nativePickerActive          bool
	saveHTMLPicker              func(app.SaveFileOptions) (string, error)
	monitors                    map[*document.Document]*fileMonitor
	windowRecentOffset          int
	windowRecentVisible         int
	recentPath                  string
	recentEntries               []recent.Entry
	closedPath                  string
	stopAppearanceWatch         func()
	restoreUnsavedChanges       bool
	closeUnsavedDraftToTrash    bool
	autoSave                    autoSaveState
	gitStatus                   gitStatusState
	saveSessionIncludeWorkspace bool
	saveSessionError            string
	saveSessionPicker           func(app.SaveFileOptions, app.SaveFileCheckbox) (app.SaveFileSelection, error)
	authorizeSave               func(string, []byte, []byte) error
	launchAdministrator         func(string) error
	sessionPath                 string
	storage                     sharepack.Paths
	localStatePath              string
	preferencesBase             preferences.State
	removeRecovery              func(string) error
	recoveryPath                string
	recoveryWriter              *recovery.Writer
	// Lightweight (16-64 MiB) documents use a separate append-only checkpoint
	// journal; see light_recovery.go.
	lightRecovery map[*document.Document]*lightRecoveryEntry
	// lightRecoveryWakeAt is the deadline of the pending debounce/max-interval
	// wake that drives the next lightweight checkpoint.
	lightRecoveryWakeAt time.Time
	// windowRecoveryRoot is this window's private recovery directory. The main
	// window uses the session directory; an independent window uses
	// <session dir>/window-recovery/<id> and never touches the main records.
	windowRecoveryRoot string
	windowRecoveryLock *privatejson.FileLock
}

// workbenchHostMeta holds command-dispatch and context bookkeeping owned
// exclusively by workbench_host.go (accessed via state.workbenchHost).
// Other controllers must interact via ensureWorkbench()/command() rather than
// mutating these fields directly.
type workbenchHostMeta struct {
	lastDispatchedID string
	lastGateStatus   workbench.GateStatus
	lastDocState     workbench.DocumentState
	dispatchCount    uint64
}

// workbenchHostState isolates the workbench registry and host-internal dispatch
// metadata. Embedded in modelEditorAuxState so legacy read-only callers of
// state.wb (model_tabs.go, view_editor.go) remain source-compatible without
// cross-repo churn while host-only state stays encapsulated under workbenchHost.
type workbenchHostState struct {
	wb            *workbench.Registry
	workbenchHost workbenchHostMeta
}

// modelEditorAuxState belongs to the Editor Auxiliaries, Viewport/IME Composition,
// Compare View, Workbench Host & Streaming Integrations Controller
// (model_editor.go, view_editor.go, compare_view.go, workbench_host.go,
// log_merge.go, stdin_stream.go, share_pack_ui.go, word_completion.go, calltip.go).
// Document-keyed maps (cleaned on releaseDocument):
// windowsRowIDs, windowsSelected, lightweightPlainCache, closingOwners,
// asyncFoldCache, streamDocs.
type modelEditorAuxState struct {
	independentWindow       bool
	invalidator             app.Invalidator
	delivery                app.Delivery
	application             *app.Application
	eolLabels               [2][]string
	focusViewRequested      bool
	focusViewArmed          bool
	compositionOwner        compositionOwner
	compositionGeneration   uint64
	provisional             provisionalComposition
	compositionFallback     map[*text.Editor]bool
	requestLinuxComposition bool
	dismissedDecodeText     string
	syncVertical            bool
	syncHorizontal          bool
	syncNeedsCapture        bool
	syncScrollOffsetY       float32
	syncScrollOffsetX       float32
	syncScrollSeenY         [2]float32
	syncScrollSeenX         [2]float32
	syncScrollDocs          [2]*document.Document
	closeWindow             func()
	requestFullscreen       func(bool) error
	fullscreen              bool
	distractionFree         bool
	distractionFreeEntering bool
	requestAlwaysOnTop      func(bool) error
	alwaysOnTop             bool
	requestDecoration       func(bool, func(error)) error
	customTitlebar          bool
	testTitlebarInsets      *[2]float32
	fontLigatures           bool
	smoothWheel             bool
	forceSmoothWheel        bool
	wheelSmooth             [2]wheelsmooth.Smoother
	wheelSmoothModifiers    [2]gfx.Modifiers
	wheelZoomDelta          [2]float32
	postIt                  postItMode
	notesDir                string
	noteWindow              *app.Window
	noteIcon                app.WindowIcon
	noteTray                *app.StatusItem
	characterVisible        bool
	characterHTML           bool
	characterOffset         int
	characterPageRows       int
	functionMatches         []int
	functionRowIDBase       int
	functionOffset          int
	functionPageRows        int
	functionPaintDoc        *document.Document
	functionPaintValue      string
	functionPaintMode       string
	selectionDragDoc        *document.Document
	selectAnchors           [2]selectAnchor
	rectangles              [2]rectangleSelection
	multiSelections         [2]multiSelectionState
	altEditorGesture        altEditorGesture
	filesEncoding           document.Encoding
	filesMessage            string
	filesApplying           bool
	windowsRows             []*document.Document
	windowsRowIDs           map[*document.Document]gfx.ID
	windowsNextRowID        int
	windowsSelected         map[*document.Document]bool
	windowsFocused          *document.Document
	windowsOffset           int
	windowsVisible          int
	windowsSort             windowSortCommand
	windowsHasSort          bool
	windowsMessage          string
	charsetOffset           int
	charsetVisible          int
	comparison              *compareView
	namedBrowserRequest     uint64
	wordCompletion          *wordCompletionState
	calltip                 *calltipState
	notice                  string
	noChangeNoticeDoc       *document.Document
	noChangeNoticeRevision  uint64
	showWhitespace          bool
	showEOL                 bool
	showWrapSymbol          bool
	npcIncludeControls      bool
	representations         []components.CodeRepresentation
	representationsReady    bool
	lightweightPlainCache   map[*document.Document]lightweightPlainCacheEntry
	zoomSync                bool
	wrap                    bool
	restoreTemporaryFiles   bool
	editorFontFamily        string
	byteRangeInitialized    bool
	byteRangeMode           int
	byteRangeStart          *text.Editor
	byteRangeEnd            *text.Editor
	byteRangeUp             bool
	byteRangeWrap           bool
	byteRangeError          string
	byteRangeFocus          bool
	allowClose              func()
	closingDocs             []*document.Document
	closingActive           *document.Document
	closingOwners           map[*document.Document]int
	closingDivider          float32
	closingAccepted         bool
	recoveredDocCount       int
	asyncFoldCache          map[*document.Document]*asyncFoldEntry
	workbenchHostState
	editorLineHeight   float32
	logTimelineMode    bool
	logTimelineVisible bool
	savedLogRuleSets   []logfilter.RuleSet
	logMergeUI         *logMergeDialogState
	mergedTempFiles    []string
	liveStreams        map[string]*document.Document
	streamDocs         map[*document.Document]bool
	csvStats           *csvStatsJob
	sharePackUI        sharePackDialogState
	paintFrame         uint64
}
