package main

import (
	"time"

	"vivapad/internal/document"
	"vivapad/internal/editorconfig"
	"vivapad/internal/markdown"
	"vivapad/internal/outline"
)

type overviewRulerCache struct {
	revision   uint64
	lineStarts []int
	totalLines int
}

type markdownASTCache struct {
	revision uint64
	blocks   []markdown.Block
}

type outlineSessionCache struct {
	revision   uint64
	baseRev    uint64
	size       int64
	mode       string
	nodes      []outline.Node
	err        error
	totalNodes int
	maxDepth   int
	hasStats   bool
	flatQuery  string
	flatGen    uint64
	flat       []outline.FlatNode
	hasFlat    bool
	pathRev    uint64
	pathMode   string
	pathExpr   string
	pathRes    outline.QueryResult
	pathErr    error
	hasPath    bool
}

type statusSelectionCache struct {
	revision  uint64
	start     int
	end       int
	chineseUI bool
	summary   string
	valid     bool
}

// docSession aggregates per-document auxiliary caches and lightweight UI state
// under a single map entry so releaseDocument cleans them all in one delete.
type docSession struct {
	largeOpenDuration          time.Duration
	detectedLang               detectedLangEntry
	hasDetectedLang            bool
	gbkProbe                   gbkProbeEntry
	hasGBKProbe                bool
	editorConfig               editorconfig.Properties
	hasEditorConfig            bool
	dismissedSmartPill         string
	smartPill                  smartPillSessionCache
	stickyScroll               stickyScrollSessionCache
	scratchTitle               scratchTitleCacheEntry
	hasScratchTitle            bool
	docText                    docTextCacheEntry
	hasDocText                 bool
	logTimeline                logTimelineCacheEntry
	hasLogTimeline             bool
	overviewRuler              overviewRulerCache
	hasOverviewRuler           bool
	markdownAST                markdownASTCache
	hasMarkdownAST             bool
	outline                    outlineSessionCache
	hasOutline                 bool
	fileROFrame                uint64
	fileROPath                 string
	fileROVal                  bool
	statusSel                  statusSelectionCache
	pendingFollowBottom        bool
	largeUnlockBannerShown     bool
	largeUnlockBannerDismissed bool
	largeOverlayReplacePrompt  bool
	largeOverlayReplaceOne     bool
}

func (state *model) docSession(doc *document.Document) *docSession {
	if doc == nil || state.sessions == nil {
		return nil
	}
	return state.sessions[doc]
}

func (state *model) ensureDocSession(doc *document.Document) *docSession {
	if doc == nil {
		return nil
	}
	if state.sessions == nil {
		state.sessions = make(map[*document.Document]*docSession)
	}
	if s := state.sessions[doc]; s != nil {
		return s
	}
	s := &docSession{}
	state.sessions[doc] = s
	return s
}

func (state *model) deleteDocSession(doc *document.Document) {
	delete(state.sessions, doc)
}
