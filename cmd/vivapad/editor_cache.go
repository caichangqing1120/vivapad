package main

import (
	"fmt"
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

const (
	// asyncHighlightThresholdBytes switches in-memory documents to non-blocking
	// checkpointed AsyncLineHighlighter so keypress paint stays well under 16 ms.
	asyncHighlightThresholdBytes = 1 << 20
	// asyncFoldThresholdBytes moves full-file fold region scanning off the Paint thread.
	asyncFoldThresholdBytes = 512 << 10
	// plainASCIICacheThresholdBytes extends the plain-ASCII representation skip
	// fast-path to medium-to-large in-memory files.
	plainASCIICacheThresholdBytes = 256 << 10
)

var (
	statusLargeModeID       = tree.ID(page, "status-large-mode")
	largeModeEnableEditID   = tree.ID(page, "large-mode-enable-edit")
	largeModeToggleWrapID   = tree.ID(page, "large-mode-toggle-wrap")
	largeModePopupDismissID = tree.ID(page, "large-mode-popup-dismiss")
)

type docTextCacheEntry struct {
	revision uint64
	value    string
}

const (
	asyncFoldDebounce = 120 * time.Millisecond
	asyncFoldMaxBytes = 8 << 20
)

type asyncFoldEntry struct {
	mu             sync.Mutex
	doneRev        uint64
	doneMode       string
	hasDone        bool
	intersectRev   uint64
	intersectCount int
	wantRev        uint64
	wantMode       string
	wantText       string
	hasWant        bool
	running        bool
	closed         bool
	regions        []syntax.FoldRegion
	foldEditor     *text.Editor
	foldCursor     uint64
	foldPrevLen    int
	foldPrevMode   string
	foldTracked    bool
}

// cachedDocText returns doc.Editor.String() cached by doc.Editor.TrackEdits()
// so multiple subsystems painting the same frame never re-materialize a multi-MB string.
func (state *model) cachedDocText(doc *document.Document) string {
	if doc == nil || doc.Editor == nil {
		return ""
	}
	rev := doc.Editor.TrackEdits()
	if s := state.docSession(doc); s != nil && s.hasDocText && s.docText.revision == rev {
		return s.docText.value
	}
	value := doc.Editor.String()
	s := state.ensureDocSession(doc)
	s.docText = docTextCacheEntry{revision: rev, value: value}
	s.hasDocText = true
	return value
}

func (state *model) dropDocPerfCaches(doc *document.Document) {
	if s := state.docSession(doc); s != nil {
		s.docText = docTextCacheEntry{}
		s.hasDocText = false
	}
	if entry := state.asyncFoldCache[doc]; entry != nil {
		entry.mu.Lock()
		entry.closed = true
		entry.wantText = ""
		entry.hasWant = false
		entry.mu.Unlock()
	}
	delete(state.asyncFoldCache, doc)
}

func (state *model) asyncFoldRegions(doc *document.Document, mode, value string) []syntax.FoldRegion {
	if doc == nil || doc.Editor == nil {
		return nil
	}
	if len(value) > asyncFoldMaxBytes {
		if entry := state.asyncFoldCache[doc]; entry != nil {
			entry.mu.Lock()
			entry.wantText = ""
			entry.hasWant = false
			entry.regions = nil
			entry.hasDone = false
			entry.foldTracked = false
			entry.mu.Unlock()
		}
		delete(state.folded, doc)
		return nil
	}
	rev := doc.Editor.TrackEdits()
	if state.asyncFoldCache == nil {
		state.asyncFoldCache = make(map[*document.Document]*asyncFoldEntry)
	}
	entry := state.asyncFoldCache[doc]
	if entry == nil {
		entry = &asyncFoldEntry{}
		state.asyncFoldCache[doc] = entry
	}
	entry.mu.Lock()
	existing := entry.regions
	if doc != nil && doc.Editor != nil {
		if len(state.folded[doc]) > 0 {
			if entry.foldTracked && entry.foldEditor == doc.Editor && entry.foldPrevMode == mode {
				edits, next, complete := doc.Editor.LineEditsSince(entry.foldCursor, nil)
				entry.foldCursor = next
				if len(edits) > 0 || !complete {
					migrated := migrateFoldedHeaders(state.folded[doc], existing, edits, complete, entry.foldPrevLen)
					if len(migrated) == 0 {
						delete(state.folded, doc)
						entry.foldTracked = false
					} else {
						state.folded[doc] = migrated
					}
				}
				entry.foldPrevLen = len(value)
			} else {
				if entry.foldTracked && entry.foldPrevMode != mode {
					delete(state.folded, doc)
					entry.foldTracked = false
				}
				if len(state.folded[doc]) > 0 {
					entry.foldEditor = doc.Editor
					entry.foldCursor = doc.Editor.TrackLineEdits()
					entry.foldPrevLen = len(value)
					entry.foldPrevMode = mode
					entry.foldTracked = true
				}
			}
		} else {
			entry.foldTracked = false
			entry.foldPrevMode = mode
		}
	}
	if entry.hasDone && entry.doneRev == rev && entry.doneMode == mode {
		regions := entry.regions
		foldedCount := len(state.folded[doc])
		needIntersect := foldedCount > 0 && (entry.intersectRev != rev || entry.intersectCount != foldedCount)
		entry.intersectRev = rev
		entry.mu.Unlock()
		if needIntersect {
			kept := intersectFoldedWithRegions(state.folded[doc], regions)
			if len(kept) == 0 {
				delete(state.folded, doc)
			} else {
				state.folded[doc] = kept
			}
			entry.mu.Lock()
			entry.intersectCount = len(state.folded[doc])
			entry.mu.Unlock()
		}
		return regions
	}
	if !entry.hasWant || entry.wantRev != rev || entry.wantMode != mode {
		entry.wantRev = rev
		entry.wantMode = mode
		entry.wantText = value
		entry.hasWant = true
	}
	if !entry.running && !entry.closed {
		entry.running = true
		delay := time.Duration(0)
		if entry.hasDone {
			delay = asyncFoldDebounce
		}
		inv := &state.invalidator
		crashguard.Go(func() {
			for {
				if delay > 0 {
					time.Sleep(delay)
				}
				entry.mu.Lock()
				if entry.closed || !entry.hasWant || (entry.hasDone && entry.wantRev == entry.doneRev && entry.wantMode == entry.doneMode) {
					entry.wantText = ""
					entry.hasWant = false
					entry.running = false
					entry.mu.Unlock()
					return
				}
				targetRev := entry.wantRev
				targetMode := entry.wantMode
				snapshot := entry.wantText
				entry.wantText = ""
				entry.hasWant = false
				entry.mu.Unlock()

				computed := syntax.FoldRegions(targetMode, snapshot)

				entry.mu.Lock()
				if entry.closed {
					entry.running = false
					entry.mu.Unlock()
					return
				}
				stale := entry.hasWant && (entry.wantRev != targetRev || entry.wantMode != targetMode)
				if !stale {
					entry.regions = computed
					entry.doneRev = targetRev
					entry.doneMode = targetMode
					entry.hasDone = true
					entry.intersectCount = -1
				}
				more := entry.hasWant && (entry.wantRev != targetRev || entry.wantMode != targetMode)
				if !more {
					entry.running = false
				}
				entry.mu.Unlock()
				if !stale {
					inv.Invalidate()
				}
				if !more {
					return
				}
				delay = asyncFoldDebounce
			}
		})
	}
	entry.mu.Unlock()
	return existing
}

func (state *model) paintLargeModePopup(canvas *gfx.Canvas, size gfx.Size) {
	if state.statusPopup.kind != statusLargeModeID {
		return
	}
	doc := state.space.Current()
	if doc == nil || (!doc.Lightweight() && doc.LargeFile() == nil) || state.editorCommandFocusBlocked() || state.distractionFree || state.postIt.active {
		state.statusPopup = statusPopup{}
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	canvas.PushLayer(7)
	defer canvas.PopLayer()

	canvas.HitWithOptions(largeModePopupDismissID, gfx.Rect{Width: size.Width, Height: size.Height},
		state.tr("Close large mode details", "关闭大文件模式说明"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(largeModePopupDismissID) {
		state.statusPopup = statusPopup{}
		return
	}
	canvas.PushLayer(8)
	defer canvas.PopLayer()

	w := min(float32(340), size.Width-16)
	h := float32(214)
	anchor := state.statusPopup.anchor
	x := min(max(8, anchor.X+anchor.Width-w), max(8, size.Width-w-8))
	y := max(8, size.Height-statusHeight-h-6)
	box := gfx.Rect{X: x, Y: y, Width: w, Height: h}
	canvas.Elevate(box, 10, gfx.ShadowLG)
	canvas.RoundedBorder(box, 10, 1, surface.border, surface.canvas)

	tier := state.tr("Large Mode · 16–64 MiB (In-Memory)", "大文件模式 · 16–64 MiB（轻量编辑）")
	if doc.LargeFile() != nil {
		sz := doc.LargeFile().Progress().Size
		sizeLabel := fmt.Sprintf("%.1f MiB", float64(sz)/(1024*1024))
		if sz < 1024*1024 {
			sizeLabel = fmt.Sprintf("%.1f KiB", float64(sz)/1024)
		}
		if doc.OverlayEditing() {
			tier = fmt.Sprintf(state.tr("Large Mode · %s (Overlay Edit)", "大文件模式 · %s（覆盖层可编辑）"), sizeLabel)
		} else {
			tier = fmt.Sprintf(state.tr("Large Mode · %s (Paged Stream)", "大文件模式 · %s（流式分页只读）"), sizeLabel)
		}
	}
	canvas.Label(tier, gfx.Rect{X: x + 14, Y: y + 12, Width: w - 28, Height: 22}, gfx.TextStyle{
		Size: state.interfaceSize(12.5), Weight: gfx.WeightSemibold, Color: palette.text,
	})

	rows := []struct {
		ok   bool
		text string
	}{
		{true, state.tr("✓ Async viewport syntax & rainbow CSV", "✓ 异步视口语法高亮与彩虹 CSV")},
		{true, state.tr("✓ Viewport soft word wrap (logical line scroll)", "✓ 视口软换行（按逻辑行滚动，选区精确）")},
		{true, state.tr("✓ Parallel literal & line-scoped PCRE regex", "✓ 多核并行搜索与按行 PCRE 正则")},
		{false, state.tr("• Multiline PCRE regex falls back to RE2", "• 跨行 PCRE 正则自动回退 RE2（防回溯卡死）")},
	}
	if doc.LargeFile() != nil {
		rows = append(rows, struct {
			ok   bool
			text string
		}{false, state.tr("• Multi-cursor disabled in paged stream mode", "• 流式分页模式下暂不启用多光标编辑")})
	} else {
		rows = append(rows, struct {
			ok   bool
			text string
		}{false, state.tr("• Code folding refreshes asynchronously", "• 代码折叠在后台增量刷新，不阻塞输入")})
	}
	ry := y + 40
	for _, r := range rows {
		col := palette.muted
		if r.ok {
			col = palette.text
		}
		canvas.Label(canvas.FitLine(r.text, 11.5, gfx.WeightRegular, w-28),
			gfx.Rect{X: x + 14, Y: ry, Width: w - 28, Height: 22},
			gfx.TextStyle{Size: 11.5, Color: col})
		ry += 22
	}

	btnY := y + h - 42
	wrapLabel := state.tr("Wrap: Off", "软换行：关")
	if state.wrap {
		wrapLabel = state.tr("Wrap: On", "软换行：开")
	}
	if state.paintDialogButton(canvas, largeModeToggleWrapID, gfx.Rect{X: x + 14, Y: btnY, Width: 110, Height: 28}, wrapLabel, false, false) {
		state.command("Word Wrap")
		state.statusPopup = statusPopup{}
	}
	if doc.LargeFile() != nil && state.canEnableOverlay(doc) {
		if state.paintDialogButton(canvas, largeModeEnableEditID, gfx.Rect{X: x + 132, Y: btnY, Width: w - 146, Height: 28},
			state.tr("Enable Overlay Edit", "启用大文件编辑"), true, false) {
			state.statusPopup = statusPopup{}
			state.requestOverlayEdit()
		}
	}
}
