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
	"vivapad/internal/editorconfig"
	"vivapad/internal/foldertree"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/hashops"
	"vivapad/internal/localhistory"
	"vivapad/internal/logfilter"
	"vivapad/internal/macro"
	"vivapad/internal/outline"
	"vivapad/internal/preferences"
	"vivapad/internal/printing"
	"vivapad/internal/recent"
	"vivapad/internal/recovery"
	"vivapad/internal/runcommand"
	"vivapad/internal/searchfiles"
	"vivapad/internal/shortcuts"
	"vivapad/internal/syntax"
	"vivapad/internal/themeimport"
	"vivapad/internal/websearch"
	"vivapad/internal/wheelsmooth"
	"vivapad/internal/workbench"
)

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
	largeOpenDuration         map[*document.Document]time.Duration
	compressedArchives        map[*document.Document]*compressedDocMeta
	largeTypingRuns           map[*document.Document]*largeTypingTracker
	groupLargeTypingUndo      bool
}

type modelSyntaxThemeState struct {
	styles             preferences.Styles
	editorStyle        *editorStyleCache
	udlPath            string
	udls               []syntax.UDL
	languageFilter     *text.Editor
	showMoreLanguages  bool
	syntax             syntax.Highlighter
	lineHighlighters   map[*document.Document]syntax.LineHighlighter
	asyncHighlighters  map[*document.Document]*syntax.AsyncLineHighlighter
	ansiBackgrounds    map[*document.Document]*syntax.ANSIBackground
	incrementHighlight bool
	styledMarks        map[*document.Document]*styleMarkState
	nextAutoTokenStyle int
	languageOffset     int
	languageVisible    int
	styleMenuMode      string
	themeChoice        preferences.Theme
	nativeThemeChoice  preferences.Theme
	renderTheme        syntax.Theme
	themeMenuOpen      bool
	systemLanguages    func() []string
	customThemes       []themeimport.Theme
	activeCustomTheme  *themeimport.Theme
}

type modelSearchReplaceState struct {
	resultCustomHeight            float32
	resultResizing                bool
	resultResizeStartY            float32
	resultResizeStartH            float32
	outlineFilter                 *text.Editor
	outlineFilterFocus            bool
	markdownScrollY               float32
	markdownMaxScroll             float32
	pipelineUI                    *pipelineUIState
	replaceExcluded               map[string]bool
	liveSearchDoc                 *document.Document
	liveSearchMark                text.Span
	markdownPreviewOpen           bool
	markdownSync                  markdownPreviewSyncState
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
	resultQuery                   string
	resultOffset                  int
	resultVisible                 int
	resultScrolled                bool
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

type modelMenuOverlayState struct {
	lastMenuHover         gfx.ID
	editorContext         editorContextMenu
	tabContext            tabContextMenu
	statusPopup           statusPopup
	fileMenuOffset        int
	fileMenuVisible       int
	menuOverflowOpen      bool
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

type modelMacroRunState struct {
	shortcuts          *shortcuts.Registry
	mapper             *shortcutMapper
	prefMapper         *shortcutMapper
	savedMacroOffset   int
	savedMacroVisible  int
	macroPath          string
	macroLast          []macro.Step
	namedMacroPath     string
	namedMacros        []macro.Named
	macroSaveOpen      bool
	macroRunOpen       bool
	macroSourceOpen    bool
	macroDialogFocus   bool
	macroDialogError   string
	macroName          *text.Editor
	macroCount         *text.Editor
	macroRunIndex      int
	macroUntilEOF      bool
	macroSourceOffset  int
	macroSourceVisible int
	macroSteps         []macro.Step
	macroRecording     bool
	macroSource        *document.Document
	macroTextBytes     int
	runPath            string
	namedRuns          []runcommand.Named
	runLast            string
	runDialogOpen      bool
	runSaveMode        bool
	runVariablesOpen   bool
	runDialogFocus     bool
	runDialogError     string
	runInput           *text.Editor
	runName            *text.Editor
	globalHotkeyHandle globalhotkey.Handle
}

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
	outlineSelectedPath        string
	outlineSelectedLine        int
	outlineOffset              int
	outlinePageRows            int
	outlineCacheDoc            *document.Document
	outlineCacheLen            int
	outlineCacheHash           uint64
	outlineCacheMode           string
	outlineNodes               []outline.Node
	outlineErr                 error
	outlineFlat                []outline.FlatNode
	outlineCopyFn              func(string) error
	paneTabOffset              [2]int
	paneTabVisible             [2]int
	paneTabIndex               [2]int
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
	folderWatcher              *foldertree.Watcher
	folderWatchUnavailable     bool
	readOnlyDragPane           int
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
	closingActivePane          int
	openFolderFn               func(string) error
	activeKeymapPreset         string
}

type modelDialogUIState struct {
	m5                         *m5Dialog
	batchConvert               *batchConvertDialog
	nppImport                  *nppImportDialog
	commandPalette             *commandPalette
	paletteMRU                 []string
	toast                      toastState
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
	autoSave                    autoSaveState
	gitStatus                   gitStatusState
	saveSessionIncludeWorkspace bool
	saveSessionError            string
	saveSessionPicker           func(app.SaveFileOptions, app.SaveFileCheckbox) (app.SaveFileSelection, error)
	authorizeSave               func(string, []byte, []byte) error
	launchAdministrator         func(string) error
	sessionPath                 string
	removeRecovery              func(string) error
	recoveryPath                string
	recoveryWriter              *recovery.Writer
}

type modelEditorAuxState struct {
	independentWindow       bool
	invalidator             app.Invalidator
	application             *app.Application
	eolLabels               [2][]string
	focusViewRequested      bool
	focusViewArmed          bool
	compositionOwner        compositionOwner
	compositionGeneration   uint64
	provisional             provisionalComposition
	compositionFallback     map[*text.Editor]bool
	requestLinuxComposition bool
	detectedLangs           map[*document.Document]detectedLangEntry
	gbkProbeCache           map[*document.Document]gbkProbeEntry
	editorConfigs           map[*document.Document]editorconfig.Properties
	dismissedSmartPill      map[*document.Document]string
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
	postIt                  postItMode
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
	readOnlyDragDoc         *document.Document
	selectAnchors           [2]selectAnchor
	rectangles              [2]rectangleSelection
	multiSelections         [2]multiSelectionState
	altEditorGesture        altEditorGesture
	filesEncoding           document.Encoding
	filesMessage            string
	filesApplying           bool
	scratchTitleCache       map[*document.Document]scratchTitleCacheEntry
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
	docTextCache            map[*document.Document]docTextCacheEntry
	asyncFoldCache          map[*document.Document]*asyncFoldEntry
	wb                      *workbench.Registry
	editorLineHeight        float32
	logTimelineMode         bool
	logTimelineCache        map[*document.Document]logTimelineCacheEntry
	savedLogRuleSets        []logfilter.RuleSet
	logMergeUI              *logMergeDialogState
	mergedTempFiles         []string
	liveStreams             map[string]*document.Document
	streamDocs              map[*document.Document]bool
	pendingFollowBottom     map[*document.Document]bool
	csvStatsPending         chan string
	csvStatsTitle           string
	sharePackUI             sharePackDialogState
}
