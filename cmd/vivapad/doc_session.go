package main

import (
	"time"

	"vivapad/internal/document"
	"vivapad/internal/editorconfig"
)

// docSession aggregates per-document auxiliary caches and lightweight UI state
// under a single map entry so releaseDocument cleans them all in one delete.
type docSession struct {
	largeOpenDuration   time.Duration
	detectedLang        detectedLangEntry
	hasDetectedLang     bool
	gbkProbe            gbkProbeEntry
	hasGBKProbe         bool
	editorConfig        editorconfig.Properties
	hasEditorConfig     bool
	dismissedSmartPill  string
	smartPill           smartPillSessionCache
	stickyScroll        stickyScrollSessionCache
	scratchTitle        scratchTitleCacheEntry
	hasScratchTitle     bool
	docText             docTextCacheEntry
	hasDocText          bool
	logTimeline                logTimelineCacheEntry
	hasLogTimeline             bool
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
