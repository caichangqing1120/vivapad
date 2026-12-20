package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/logfilter"
)

const exportLogRuleSetCommand = "Export Log Filter Rule Set..."
const importLogRuleSetCommand = "Import Log Filter Rule Set..."
const logTimelineCommand = "Log Timeline"

func (state *model) toggleLogTimeline() {
	state.logTimelineVisible = !state.logTimelineVisible
	if state.logTimelineVisible {
		state.logTimelineMode = true
	}
	state.invalidator.Invalidate()
}

var (
	timelineModeToggleID = tree.ID(page, "docmap-timeline-toggle")
	timelineBucketScope  = tree.Sub(page, tree.Name("timeline-bucket"))
	ruleSetPillScope     = tree.Sub(page, tree.Name("log-ruleset-pill"))
	ruleSetSaveID        = tree.ID(page, "log-ruleset-save")
	ruleSetImportID      = tree.ID(page, "log-ruleset-import")
	ruleSetExportID      = tree.ID(page, "log-ruleset-export")
)

type logTimelineCacheEntry struct {
	rev      uint64
	baseRev  uint64
	size     int64
	timeline logfilter.Timeline
}

type timelineBrushState struct {
	doc      *document.Document
	plotRect gfx.Rect
	buckets  int
	dragging bool
	dragged  bool
	startIdx int
	endIdx   int
}

func (b *timelineBrushState) bucketAtY(y float32) int {
	if b.buckets <= 0 || b.plotRect.Height <= 0 {
		return 0
	}
	rel := (y - b.plotRect.Y) / b.plotRect.Height
	idx := int(rel * float32(b.buckets))
	return min(max(0, idx), b.buckets-1)
}

func (state *model) logTimelineFor(doc *document.Document) (logfilter.Timeline, bool) {
	if doc == nil {
		return logfilter.Timeline{}, false
	}
	if doc.LargeFile() != nil {
		snap := captureDocumentSnapshot(doc)
		if s := state.docSession(doc); s != nil && s.hasLogTimeline &&
			s.logTimeline.rev == snap.revision && s.logTimeline.baseRev == snap.baseRevision && s.logTimeline.size == snap.size {
			return s.logTimeline.timeline, true
		}
		tl := logfilter.BuildTimelineReaderAt(snap.reader(), snap.size, 48)
		s := state.ensureDocSession(doc)
		s.logTimeline = logTimelineCacheEntry{rev: snap.revision, baseRev: snap.baseRevision, size: snap.size, timeline: tl}
		s.hasLogTimeline = true
		return tl, true
	}
	if doc.Editor == nil {
		return logfilter.Timeline{}, false
	}
	rev := doc.Editor.TrackEdits()
	if s := state.docSession(doc); s != nil && s.hasLogTimeline && s.logTimeline.rev == rev {
		return s.logTimeline.timeline, true
	}
	val := state.cachedDocText(doc)
	tl := logfilter.BuildTimelineString(val, 48)
	s := state.ensureDocSession(doc)
	s.logTimeline = logTimelineCacheEntry{rev: rev, size: int64(len(val)), timeline: tl}
	s.hasLogTimeline = true
	return tl, true
}

// paintLogTimeline renders a severity-colored density histogram inside the Document Map panel
// for log files. Clicking any bucket jumps to its timestamp/line offset in the editor.
func (state *model) paintLogTimeline(canvas *gfx.Canvas, bounds gfx.Rect, doc *document.Document) {
	palette := state.palette()
	tl, ok := state.logTimelineFor(doc)
	if !ok {
		return
	}

	// Format & time span header inside content region.
	metaY := bounds.Y + 4
	formatText := tl.FormatName
	if tl.Sampled {
		formatText += state.tr(" · sampled", " · 采样")
	}
	canvas.Label(canvas.FitLine(formatText, 9.5, gfx.WeightMedium, bounds.Width-12),
		gfx.Rect{X: bounds.X + 6, Y: metaY, Width: bounds.Width - 12, Height: 14},
		gfx.TextStyle{Size: 9.5, Weight: gfx.WeightMedium, Color: palette.muted})
	metaY += 14
	if tl.HasTime {
		span := fmt.Sprintf("%s → %s", tl.MinTime.Format("15:04:05"), tl.MaxTime.Format("15:04:05"))
		canvas.Label(canvas.FitLine(span, 9, gfx.WeightRegular, bounds.Width-12),
			gfx.Rect{X: bounds.X + 6, Y: metaY, Width: bounds.Width - 12, Height: 13},
			gfx.TextStyle{Size: 9, Mono: true, Color: palette.muted})
		metaY += 14
	}
	// Severity legend dots
	legendY := metaY
	errCol := gfx.RGB24(0xef4444)
	warnCol := gfx.RGB24(0xf59e0b)
	infoCol := gfx.RGB24(0x3b82f6)
	dbgCol := gfx.RGB24(0x64748b)
	lx := bounds.X + 6
	for _, item := range []struct {
		lbl string
		col gfx.Color
	}{{"E", errCol}, {"W", warnCol}, {"I", infoCol}, {"D", dbgCol}} {
		if lx+22 > bounds.X+bounds.Width-4 {
			break
		}
		canvas.Rounded(gfx.Rect{X: lx, Y: legendY + 3, Width: 6, Height: 6}, 3, item.col)
		canvas.Label(item.lbl, gfx.Rect{X: lx + 8, Y: legendY, Width: 12, Height: 12},
			gfx.TextStyle{Size: 8.5, Color: palette.muted})
		lx += 22
	}
	metaY += 16
	canvas.Fill(gfx.Rect{X: bounds.X + 4, Y: metaY, Width: bounds.Width - 8, Height: 1}, palette.chromeLine)
	metaY += 4

	plotH := bounds.Y + bounds.Height - metaY - 34
	if plotH < 24 || len(tl.Buckets) == 0 {
		return
	}
	barAreaW := max(16, bounds.Width-14)
	barH := plotH / float32(len(tl.Buckets))
	maxCnt := max(1, tl.MaxCount)
	hoveredIdx := -1
	state.timelineBrush.doc = doc
	state.timelineBrush.plotRect = gfx.Rect{X: bounds.X + 4, Y: metaY, Width: bounds.Width - 8, Height: plotH}
	state.timelineBrush.buckets = len(tl.Buckets)
	brushActive := state.timelineBrush.dragging && state.timelineBrush.dragged && state.timelineBrush.doc == doc
	brushLo, brushHi := 0, -1
	if brushActive {
		brushLo = min(state.timelineBrush.startIdx, state.timelineBrush.endIdx)
		brushHi = max(state.timelineBrush.startIdx, state.timelineBrush.endIdx)
	}

	for i, b := range tl.Buckets {
		by := metaY + float32(i)*barH
		rowRect := gfx.Rect{X: bounds.X + 4, Y: by, Width: bounds.Width - 8, Height: max(2, barH)}
		id := timelineBucketScope.At(i)
		if brushActive && i >= brushLo && i <= brushHi {
			canvas.Fill(rowRect, gfx.RGBA(99, 102, 241, 0.24))
		} else if canvas.Hovered() == id {
			hoveredIdx = i
			canvas.Fill(rowRect, palette.hover)
		}
		total := b.Total()
		if total > 0 {
			drawH := max(1.5, barH-1)
			cx := bounds.X + 7
			segs := []struct {
				cnt int
				col gfx.Color
			}{
				{b.Error, errCol},
				{b.Warn, warnCol},
				{b.Info, infoCol},
				{b.Debug + b.Other, dbgCol},
			}
			for _, seg := range segs {
				if seg.cnt <= 0 {
					continue
				}
				sw := barAreaW * (float32(seg.cnt) / float32(maxCnt))
				if sw < 1.5 {
					sw = 1.5
				}
				if cx+sw > bounds.X+7+barAreaW {
					sw = max(0, bounds.X+7+barAreaW-cx)
				}
				if sw > 0 {
					canvas.Fill(gfx.Rect{X: cx, Y: by + 0.5, Width: sw, Height: drawH}, seg.col)
					cx += sw
				}
			}
		}
		hint := fmt.Sprintf("E:%d W:%d I:%d", b.Error, b.Warn, b.Info)
		if b.HasTime {
			hint = b.StartTime.Format("15:04:05") + " · " + hint
		}
		canvas.HitWithOptions(id, rowRect, hint, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Hint: hint})
		if !brushActive && canvas.Clicked(id) {
			state.jumpToTimelineBucket(doc, b)
		}
	}
	if brushActive && brushLo >= 0 && brushHi < len(tl.Buckets) {
		topY := metaY + float32(brushLo)*barH
		botY := metaY + float32(brushHi+1)*barH
		canvas.Fill(gfx.Rect{X: bounds.X + 4, Y: topY, Width: bounds.Width - 8, Height: 1.5}, palette.accent)
		canvas.Fill(gfx.Rect{X: bounds.X + 4, Y: max(topY, botY-1.5), Width: bounds.Width - 8, Height: 1.5}, palette.accent)
	}

	// Footer readout for active drag brush, hovered bucket, or total errors.
	footerY := bounds.Y + bounds.Height - 31
	footerText := ""
	footerCol := palette.muted
	if brushActive && brushLo >= 0 && brushHi < len(tl.Buckets) {
		b0, b1 := tl.Buckets[brushLo], tl.Buckets[brushHi]
		footerCol = palette.accent
		if b0.HasTime && b1.HasTime {
			footerText = fmt.Sprintf("%s→%s", b0.StartTime.Format("15:04:05"), b1.EndTime.Format("15:04:05"))
		} else {
			footerText = fmt.Sprintf("L%d→L%d", max(1, b0.StartLine), max(b0.StartLine+1, b1.StartLine))
		}
	} else if hoveredIdx >= 0 && hoveredIdx < len(tl.Buckets) {
		hb := tl.Buckets[hoveredIdx]
		if hb.HasTime {
			footerText = fmt.Sprintf("%s E:%d W:%d", hb.StartTime.Format("15:04:05"), hb.Error, hb.Warn)
		} else {
			footerText = fmt.Sprintf("L%d E:%d W:%d", max(1, hb.StartLine), hb.Error, hb.Warn)
		}
	} else {
		totE, totW := 0, 0
		for _, b := range tl.Buckets {
			totE += b.Error
			totW += b.Warn
		}
		footerText = fmt.Sprintf("ERR %d · WARN %d", totE, totW)
	}
	canvas.Label(canvas.FitLine(footerText, 9.5, gfx.WeightMedium, bounds.Width-12),
		gfx.Rect{X: bounds.X + 6, Y: footerY, Width: bounds.Width - 12, Height: 14},
		gfx.TextStyle{Size: 9.5, Mono: true, Color: footerCol})
	brushHint := state.tr("Drag to slice window", "拖拽框选时间段截取")
	canvas.Label(canvas.FitLine(brushHint, 8.5, gfx.WeightRegular, bounds.Width-12),
		gfx.Rect{X: bounds.X + 6, Y: footerY + 14, Width: bounds.Width - 12, Height: 13},
		gfx.TextStyle{Size: 8.5, Color: palette.muted})
}

func (state *model) handleTimelineBrushPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	b := &state.timelineBrush
	if b.dragging {
		switch event.Kind {
		case gfx.PointerMove:
			idx := b.bucketAtY(event.Y)
			if idx != b.endIdx {
				b.endIdx = idx
				if b.endIdx != b.startIdx {
					b.dragged = true
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			if b.dragged {
				return gfx.EventResult{Handled: true}, true
			}
		case gfx.PointerUp:
			wasDragged := b.dragged
			lo, hi := min(b.startIdx, b.endIdx), max(b.startIdx, b.endIdx)
			doc := b.doc
			b.dragging, b.dragged = false, false
			if wasDragged && hi > lo && doc != nil {
				state.sliceTimelineBucketRange(doc, lo, hi)
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		return gfx.EventResult{}, false
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary &&
		event.Target.Scope() == timelineBucketScope && b.doc != nil && b.buckets > 0 {
		idx := b.bucketAtY(event.Y)
		b.dragging = true
		b.dragged = false
		b.startIdx, b.endIdx = idx, idx
	}
	return gfx.EventResult{}, false
}

func (state *model) sliceTimelineBucketRange(doc *document.Document, lo, hi int) {
	tl, ok := state.logTimelineFor(doc)
	if !ok || lo < 0 || hi >= len(tl.Buckets) || lo > hi {
		return
	}
	b0, b1 := tl.Buckets[lo], tl.Buckets[hi]
	if b0.HasTime && b1.HasTime {
		from := b0.StartTime
		to := b1.EndTime
		if hi+1 < len(tl.Buckets) && tl.Buckets[hi+1].HasTime && tl.Buckets[hi+1].StartTime.After(to) {
			to = tl.Buckets[hi+1].StartTime
		} else if hi == len(tl.Buckets)-1 && tl.MaxTime.After(to) {
			to = tl.MaxTime
		}
		if to.Before(from) {
			from, to = to, from
		}
		ui := state.ensureTimeSliceUI()
		state.cancelTimeSliceJob()
		ui.doc = doc
		ui.open = false
		ui.running = true
		var ref time.Time
		if bounds, has := state.detectDocumentTimeBounds(doc); has {
			ref = bounds.First
		}
		opts := logfilter.TimeSliceOptions{
			From:      from,
			To:        to,
			Reference: ref,
			MaxLines:  logfilter.DefaultSliceMaxLines,
			MaxBytes:  logfilter.DefaultSliceMaxBytes,
		}
		snap := captureDocumentSnapshot(doc)
		ctx, cancel := context.WithCancel(context.Background())
		job := &timeSliceJob{doc: doc, cancel: cancel, reply: make(chan timeSliceReply, 1)}
		ui.job = job
		wake := state.invalidator.Invalidate
		crashguard.Go(func() {
			var reply timeSliceReply
			if snap.file != nil {
				reply.result, reply.err = logfilter.SliceTimeWindowReadAt(ctx, snap.reader(), snap.size, opts)
			} else {
				reply.result, reply.err = logfilter.SliceTimeWindow(ctx, strings.NewReader(snap.value), opts)
			}
			job.reply <- reply
			wake()
		})
		state.invalidator.Invalidate()
		return
	}

	// Fallback for un-timestamped logs: slice byte range across [lo .. hi] with
	// UTF-8 and line-boundary trimming, reading through Overlay-aware documentSnapshot.
	startOff := max(int64(0), b0.StartOffset)
	var endOff int64
	if doc.LargeFile() != nil {
		snap := captureDocumentSnapshot(doc)
		total := snap.size
		endOff = total
		if hi+1 < len(tl.Buckets) {
			endOff = min(total, tl.Buckets[hi+1].StartOffset)
		}
		span := min(endOff-startOff, int64(logfilter.DefaultSliceMaxBytes))
		if span <= 0 {
			return
		}
		buf := make([]byte, span)
		n, err := snap.reader().ReadAt(buf, startOff)
		if err != nil && !errors.Is(err, io.EOF) {
			state.notice = state.tr("Log slice failed: ", "日志截取失败：") + err.Error()
			return
		}
		if n <= 0 {
			return
		}
		state.openSlicedLogText(doc, trimLogSliceBoundaries(string(buf[:n]), startOff > 0, startOff+int64(n) < total))
		return
	}
	if doc.Editor != nil {
		raw := state.cachedDocText(doc)
		total := int64(len(raw))
		endOff = total
		if hi+1 < len(tl.Buckets) {
			endOff = min(endOff, tl.Buckets[hi+1].StartOffset)
		}
		if endOff <= startOff {
			return
		}
		span := min(endOff-startOff, int64(logfilter.DefaultSliceMaxBytes))
		state.openSlicedLogText(doc, trimLogSliceBoundaries(raw[startOff:startOff+span], startOff > 0, startOff+span < total))
	}
}

func trimLogSliceBoundaries(s string, trimHead, trimTail bool) string {
	if s == "" {
		return ""
	}
	if trimHead {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 && nl+1 < len(s) {
			s = s[nl+1:]
		} else {
			for len(s) > 0 && !utf8.ValidString(s[:min(len(s), 4)]) {
				s = s[1:]
			}
		}
	}
	if trimTail {
		if nl := strings.LastIndexByte(s, '\n'); nl > 0 {
			s = s[:nl+1]
		} else {
			for len(s) > 0 && !utf8.ValidString(s[max(0, len(s)-4):]) {
				s = s[:len(s)-1]
			}
		}
	}
	return s
}

func (state *model) openSlicedLogText(srcDoc *document.Document, textBody string) {
	if strings.TrimSpace(textBody) == "" {
		return
	}
	created := state.space.NewDocument()
	created.Editor.Insert(textBody)
	created.Editor.MoveTo(0, false)
	created.Editor.ClearHistory()
	if lang := state.languageFor(srcDoc); lang != "" {
		state.assignKnownSyntaxLanguage(created, lang)
	}
	state.showInActivePane(created)
	lines := strings.Count(textBody, "\n") + 1
	msg := fmt.Sprintf(state.tr("Extracted %d brushed log line(s)", "已截取框选区间 %d 行日志"), lines)
	state.notice = msg
	state.showToast(msg)
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) jumpToTimelineBucket(doc *document.Document, b logfilter.TimelineBucket) {
	if doc == nil {
		return
	}
	if lf := doc.LargeFile(); lf != nil {
		prog := lf.Progress()
		target := 1
		if prog.Size > 0 && prog.Lines > 1 {
			ratio := float64(b.StartOffset) / float64(prog.Size)
			target = max(1, min(prog.Lines, int(ratio*float64(prog.Lines))+1))
		}
		v := state.largeView(doc, state.activePane)
		v.top = target
		v.fraction = 0
		state.invalidator.Invalidate()
		return
	}
	line := max(1, b.StartLine)
	raw := state.cachedDocText(doc)
	curLine := 1
	bytePos := 0
	for i := 0; i < len(raw) && curLine < line; i++ {
		if raw[i] == '\n' {
			curLine++
			bytePos = i + 1
		}
	}
	runePos := utf8.RuneCountInString(raw[:bytePos])
	doc.Editor.SetSelection(text.Range{Start: runePos, End: runePos})
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

// Saved & Shareable Filter Rule Sets (P2-2)

func (state *model) logRuleSetsPath() string {
	if state == nil || state.sessionPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(state.sessionPath), "log-rulesets.json")
}

func (state *model) loadSavedLogRuleSets() {
	if p := state.logRuleSetsPath(); p != "" {
		if sets, err := logfilter.LoadRuleSets(p); err == nil {
			state.savedLogRuleSets = sets
		}
	}
}

func (state *model) allLogRuleSets() []logfilter.RuleSet {
	out := logfilter.BuiltinRuleSets()
	for _, saved := range state.savedLogRuleSets {
		replaced := false
		for i := range out {
			if strings.EqualFold(out[i].Name, saved.Name) {
				out[i] = saved
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, saved)
		}
	}
	return out
}

func (state *model) applyLogRuleSet(rs logfilter.RuleSet) {
	lf := state.ensureLogFilter()
	lf.open = true
	state.activeBottomDock = "logfilter"
	lf.levelMask = rs.LevelMask
	lf.invert = false
	lf.regex = rs.Regex
	lf.matchCase = rs.MatchCase
	lf.query.SetSelection(text.Range{Start: 0, End: lf.query.RuneCount()})
	lf.query.Insert(rs.Include)
	if lf.excludeQuery != nil {
		lf.excludeQuery.SetSelection(text.Range{Start: 0, End: lf.excludeQuery.RuneCount()})
		lf.excludeQuery.Insert(rs.Exclude)
	}
	if rs.Invert && rs.Include != "" {
		lf.query.SetSelection(text.Range{Start: 0, End: lf.query.RuneCount()})
		lf.query.Insert(rs.Include)
		if lf.excludeQuery != nil {
			lf.excludeQuery.SetSelection(text.Range{Start: 0, End: lf.excludeQuery.RuneCount()})
			lf.excludeQuery.Insert(rs.Exclude)
		}
		lf.invert = true
	} else if rs.Include == "" && rs.Exclude != "" {
		lf.query.SetSelection(text.Range{Start: 0, End: lf.query.RuneCount()})
		lf.query.Insert(rs.Exclude)
		if lf.excludeQuery != nil {
			lf.excludeQuery.SetSelection(text.Range{Start: 0, End: lf.excludeQuery.RuneCount()})
			lf.excludeQuery.Insert("")
		}
		lf.invert = true
	}
	// Also apply highlight tokens onto the active document (up to tokenStyleCount).
	doc := state.space.Current()
	if doc != nil && len(rs.Highlights) > 0 {
		for i, tok := range rs.Highlights {
			if i >= tokenStyleCount || strings.TrimSpace(tok) == "" {
				break
			}
			if doc.LargeFile() != nil {
				if state.largeStyledTokens == nil {
					state.largeStyledTokens = make(map[*document.Document][tokenStyleCount]string)
				}
				arr := state.largeStyledTokens[doc]
				arr[i] = tok
				state.largeStyledTokens[doc] = arr
			} else {
				state.styleTokenText(doc, i, tok)
			}
		}
	}
	state.runLogFilter()
	state.showToast(fmt.Sprintf(state.tr("Applied rule set: %s", "已应用日志规则集：%s"), rs.Name))
}

func (state *model) styleTokenText(doc *document.Document, style int, token string) {
	if doc == nil || doc.Editor == nil || token == "" || style < 0 || style >= tokenStyleCount {
		return
	}
	raw := state.cachedDocText(doc)
	var spans []text.Span
	pos := 0
	for len(spans) < 500 {
		idx := strings.Index(raw[pos:], token)
		if idx < 0 {
			break
		}
		s := pos + idx
		e := s + len(token)
		spans = append(spans, text.Span{Start: s, End: e})
		pos = e
	}
	if state.styledMarks == nil {
		state.styledMarks = make(map[*document.Document]*styleMarkState)
	}
	st := state.styledMarks[doc]
	if st == nil {
		st = &styleMarkState{}
		state.styledMarks[doc] = st
	}
	st.styles[style] = spans
	st.labels[style] = token
}

func (state *model) saveCurrentLogRuleSet(name string) {
	lf := state.ensureLogFilter()
	q := strings.TrimSpace(lf.query.String())
	ex := ""
	if lf.excludeQuery != nil {
		ex = strings.TrimSpace(lf.excludeQuery.String())
	}
	if q == "" && ex == "" && lf.levelMask == 0 {
		return
	}
	if strings.TrimSpace(name) == "" {
		name = q
		if name == "" && ex != "" {
			name = "NOT " + ex
		}
		if name == "" && lf.levelMask != 0 {
			var lvls []string
			if lf.levelMask&logfilter.LevelBitError != 0 {
				lvls = append(lvls, "ERROR")
			}
			if lf.levelMask&logfilter.LevelBitWarn != 0 {
				lvls = append(lvls, "WARN")
			}
			if lf.levelMask&logfilter.LevelBitInfo != 0 {
				lvls = append(lvls, "INFO")
			}
			if lf.levelMask&logfilter.LevelBitDebug != 0 {
				lvls = append(lvls, "DEBUG")
			}
			name = strings.Join(lvls, "+")
		}
		if len(name) > 22 {
			name = name[:22]
		}
	}
	rs := logfilter.RuleSet{Name: name, Regex: lf.regex, MatchCase: lf.matchCase, LevelMask: lf.levelMask, Invert: lf.invert}
	if lf.invert {
		if ex != "" {
			rs.Include = q
			rs.Exclude = ex
		} else {
			rs.Exclude = q
		}
	} else {
		rs.Include = q
		rs.Exclude = ex
	}
	replaced := false
	for i := range state.savedLogRuleSets {
		if strings.EqualFold(state.savedLogRuleSets[i].Name, rs.Name) {
			state.savedLogRuleSets[i] = rs
			replaced = true
			break
		}
	}
	if !replaced {
		state.savedLogRuleSets = append(state.savedLogRuleSets, rs)
	}
	if p := state.logRuleSetsPath(); p != "" {
		if err := logfilter.SaveRuleSets(p, state.savedLogRuleSets); err != nil {
			state.notice = state.tr("Rule set not saved: ", "规则集保存失败：") + err.Error()
			state.showToastKind(state.notice, toastError)
			return
		}
	}
	state.showToast(fmt.Sprintf(state.tr("Saved rule set: %s", "已保存规则集：%s"), rs.Name))
}

func (state *model) exportLogRuleSetToFile(path string) error {
	lf := state.ensureLogFilter()
	rs := logfilter.RuleSet{
		Name:      "VivaPad Filter",
		Regex:     lf.regex,
		MatchCase: lf.matchCase,
		LevelMask: lf.levelMask,
		Invert:    lf.invert,
	}
	q := strings.TrimSpace(lf.query.String())
	ex := ""
	if lf.excludeQuery != nil {
		ex = strings.TrimSpace(lf.excludeQuery.String())
	}
	if lf.invert {
		if ex != "" {
			rs.Include = q
			rs.Exclude = ex
		} else {
			rs.Exclude = q
		}
	} else {
		rs.Include = q
		rs.Exclude = ex
	}
	if rs.Include == "" && rs.Exclude == "" && rs.LevelMask == 0 && len(state.savedLogRuleSets) > 0 {
		rs = state.savedLogRuleSets[len(state.savedLogRuleSets)-1]
	}
	data, err := logfilter.ExportRuleSetJSON(rs)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (state *model) importLogRuleSetsFromFile(path string) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	imported, err := logfilter.ImportRuleSetJSON(raw)
	if err != nil {
		return 0, err
	}
	for _, rs := range imported {
		replaced := false
		for i := range state.savedLogRuleSets {
			if strings.EqualFold(state.savedLogRuleSets[i].Name, rs.Name) {
				state.savedLogRuleSets[i] = rs
				replaced = true
				break
			}
		}
		if !replaced {
			state.savedLogRuleSets = append(state.savedLogRuleSets, rs)
		}
	}
	if p := state.logRuleSetsPath(); p != "" {
		_ = logfilter.SaveRuleSets(p, state.savedLogRuleSets)
	}
	return len(imported), nil
}

func (state *model) requestImportLogRuleSet() {
	paths, err := state.openFilesNative(app.OpenFileOptions{
		Title:         state.tr("Import Log Filter Rule Set (.json)", "导入日志过滤规则集（.json）"),
		AllowMultiple: false,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	n, err := state.importLogRuleSetsFromFile(paths[0])
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.showToast(fmt.Sprintf(state.tr("Imported %d rule set(s)", "已导入 %d 套日志过滤规则集"), n))
}

func (state *model) requestExportLogRuleSet() {
	path, err := state.saveFileNative(app.SaveFileOptions{
		Title:         state.tr("Export Log Filter Rule Set (.json)", "导出日志过滤规则集（.json）"),
		SuggestedName: "vivapad-log-ruleset.json",
	})
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	if err := state.exportLogRuleSetToFile(path); err != nil {
		state.notice = err.Error()
		return
	}
	state.showToast(state.tr("Rule set exported — share directly in chat!", "规则集已导出，可直接发群里共享"))
}

func (state *model) paintLogRuleSetPopup(canvas *gfx.Canvas, viewportW float32, anchor gfx.Rect) {
	lf := state.logFilter
	if lf == nil || !lf.ruleSetMenuOpen {
		return
	}
	sets := state.allLogRuleSets()
	palette := state.palette()
	const rowH = float32(25)
	const maxVisible = 10
	shown := min(len(sets), maxVisible)
	panelW := min(float32(256), max(float32(180), viewportW-16))
	panelH := float32(shown)*rowH + 1 + 2*rowH + 10
	x := min(max(8, anchor.X+anchor.Width-panelW), max(8, viewportW-panelW-8))
	y := max(float32(12), anchor.Y-panelH-4)
	panel := gfx.Rect{X: x, Y: y, Width: panelW, Height: panelH}

	canvas.SetEscapeTarget(logFilterRuleSetDismissID)
	canvas.PushLayer(7)
	canvas.HitWithOptions(logFilterRuleSetDismissID, gfx.Rect{Width: viewportW, Height: max(anchor.Y+anchor.Height+200, 1200)},
		state.tr("Close rule sets menu", "关闭规则集菜单"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(8)
	state.paintElevatedSurface(canvas, panel, 8)
	curY := panel.Y + 4
	chosen := -1
	for i := range shown {
		rs := sets[i]
		row := gfx.Rect{X: panel.X + 4, Y: curY, Width: panel.Width - 8, Height: rowH}
		id := ruleSetPillScope.At(i)
		if canvas.Hovered() == id {
			canvas.Rounded(row, 5, palette.hover)
		}
		smallLabel(canvas, canvas.FitLine(rs.Name, 11, gfx.WeightMedium, row.Width-16), gfx.Rect{X: row.X + 8, Y: row.Y, Width: row.Width - 16, Height: row.Height}, palette.text, 11)
		canvas.HitWithOptions(id, row, rs.Name, gfx.HitOptions{Role: gfx.RoleMenuItem, SkipFocus: true, Hint: rs.Include})
		if canvas.Clicked(id) {
			chosen = i
		}
		curY += rowH
	}
	canvas.Fill(gfx.Rect{X: panel.X + 10, Y: curY + 1, Width: panel.Width - 20, Height: 1}, palette.chromeLine)
	curY += 3

	impRow := gfx.Rect{X: panel.X + 4, Y: curY, Width: panel.Width - 8, Height: rowH}
	if canvas.Hovered() == ruleSetImportID {
		canvas.Rounded(impRow, 5, palette.hover)
	}
	impLabel := state.tr("Import Rule Set (.json)…", "导入规则集（.json）…")
	smallLabel(canvas, canvas.FitLine(impLabel, 11, gfx.WeightRegular, impRow.Width-16), gfx.Rect{X: impRow.X + 8, Y: impRow.Y, Width: impRow.Width - 16, Height: impRow.Height}, palette.accent, 11)
	clickedImport := hitButton(canvas, ruleSetImportID, impRow, impLabel)
	curY += rowH

	expRow := gfx.Rect{X: panel.X + 4, Y: curY, Width: panel.Width - 8, Height: rowH}
	if canvas.Hovered() == ruleSetExportID {
		canvas.Rounded(expRow, 5, palette.hover)
	}
	expLabel := state.tr("Export Current Rule Set (.json)…", "导出当前规则集（.json）…")
	smallLabel(canvas, canvas.FitLine(expLabel, 11, gfx.WeightRegular, expRow.Width-16), gfx.Rect{X: expRow.X + 8, Y: expRow.Y, Width: expRow.Width - 16, Height: expRow.Height}, palette.text, 11)
	clickedExport := hitButton(canvas, ruleSetExportID, expRow, expLabel)

	canvas.PopLayer()
	canvas.PopLayer()

	switch {
	case chosen >= 0:
		lf.ruleSetMenuOpen = false
		state.applyLogRuleSet(sets[chosen])
	case clickedImport:
		lf.ruleSetMenuOpen = false
		canvas.AfterPaint(state.requestImportLogRuleSet)
	case clickedExport:
		lf.ruleSetMenuOpen = false
		canvas.AfterPaint(state.requestExportLogRuleSet)
	case canvas.Clicked(logFilterRuleSetDismissID):
		lf.ruleSetMenuOpen = false
	}
}
