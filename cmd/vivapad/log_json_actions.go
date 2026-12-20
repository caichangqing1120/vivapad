package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"vivapad/internal/crashguard"
	"vivapad/internal/logfilter"
)

const (
	maxJSONTrackDocs        = 32
	maxJSONTrackResults     = 200
	maxJSONTrackOccurrences = 5000
)

type logJSONTrackJob struct {
	value  string
	cancel context.CancelFunc
	reply  chan logJSONTrackReply
}

type logJSONTrackReply struct {
	lines       []string
	occurrences int
	docs        int
	truncated   bool
	err         error
}

func (state *model) logFilterInspectLine(lf *logFilterState) string {
	if lf == nil {
		return ""
	}
	if lf.selected >= 0 && lf.selected < len(lf.result.Matches) {
		return lf.result.Matches[lf.selected].Text
	}
	doc := lf.doc
	if doc == nil || doc.Editor == nil || doc.LargeFile() != nil {
		return ""
	}
	raw := state.cachedDocText(doc)
	caretByte := doc.Editor.ByteOffset(doc.Editor.Caret())
	if caretByte < 0 {
		caretByte = 0
	} else if caretByte > len(raw) {
		caretByte = len(raw)
	}
	lineStart := strings.LastIndexByte(raw[:caretByte], '\n') + 1
	lineEnd := len(raw)
	if nl := strings.IndexByte(raw[caretByte:], '\n'); nl >= 0 {
		lineEnd = caretByte + nl
	}
	return strings.TrimSuffix(raw[lineStart:lineEnd], "\r")
}

func (state *model) logFilterMatchText() string {
	lf := state.logFilter
	if lf == nil || len(lf.result.Matches) == 0 {
		return ""
	}
	lines := make([]string, 0, len(lf.result.Matches))
	for _, match := range lf.result.Matches {
		lines = append(lines, match.Text)
	}
	return strings.Join(lines, "\n")
}

func (state *model) relayLogFilterToPipeline() {
	body := state.logFilterMatchText()
	if strings.TrimSpace(body) == "" {
		state.notice = state.tr("Run the log filter first to relay results", "请先运行日志过滤再接力到管道")
		state.invalidator.Invalidate()
		return
	}
	lf := state.logFilter
	doc := state.newDocumentFromContent(body+"\n", "filtered.log")
	if lf != nil && lf.doc != nil {
		if lang := state.languageFor(lf.doc); lang != "" {
			state.languages[doc] = lang
		}
	}
	state.configureCode(doc)
	ui := state.ensurePipelineUI()
	ui.open = true
	ui.focusPend = true
	state.activeBottomDock = "pipeline"
	state.syncPipelinePreview(doc)
	msg := state.tr("Sent filtered lines to Text Pipeline", "已将过滤结果送入流式文本管道")
	state.notice = msg
	state.showToast(msg)
	state.invalidator.Invalidate()
}

func (state *model) relayLogFilterToNDJSON() {
	lf := state.logFilter
	if lf == nil || len(lf.result.Matches) == 0 || strings.TrimSpace(state.logFilterMatchText()) == "" {
		state.notice = state.tr("Run the log filter first to relay results", "请先运行日志过滤再接力到 NDJSON 表格")
		state.invalidator.Invalidate()
		return
	}
	objects := make([]string, 0, len(lf.result.Matches))
	skipped := 0
	for _, match := range lf.result.Matches {
		if obj, ok := logfilter.ExtractJSONObject(match.Text); ok {
			objects = append(objects, obj)
		} else {
			skipped++
		}
	}
	if len(objects) == 0 {
		state.notice = state.tr("No JSON objects found in filtered lines", "过滤结果中没有可转换的 JSON 对象")
		state.showToastKind(state.notice, toastWarning)
		state.invalidator.Invalidate()
		return
	}
	body := strings.Join(objects, "\n")
	doc := state.newDocumentFromContent(body+"\n", "filtered.ndjson")
	state.languages[doc] = ".jsonl"
	state.configureCode(doc)
	st := state.ensureCSVTable(doc)
	st.open = true
	msg := state.tr("Opened filtered lines in NDJSON Table view", "已将过滤结果打开为 NDJSON 表格视图")
	if skipped > 0 {
		msg += fmt.Sprintf(state.tr(" (skipped %d non-JSON line(s))", "（已跳过 %d 行非 JSON 内容）"), skipped)
	}
	state.notice = msg
	state.showToast(msg)
	state.invalidator.Invalidate()
}

func (state *model) cancelLogJSONTrack() {
	lf := state.logFilter
	if lf == nil {
		return
	}
	if lf.trackJob != nil {
		if lf.trackJob.cancel != nil {
			lf.trackJob.cancel()
		}
		lf.trackJob = nil
	}
	lf.trackRunning = false
}

func sanitizeTrackName(value string) string {
	var b strings.Builder
	for _, r := range value {
		if b.Len() >= 24 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "id"
	}
	return b.String()
}

func (state *model) logJSONTrackValue(lf *logFilterState) string {
	if lf == nil {
		return ""
	}
	if lf.jsonSelectedField >= 0 && lf.jsonSelectedField < len(lf.inspectFields) {
		return strings.Trim(lf.inspectFields[lf.jsonSelectedField].Value, `"`)
	}
	for _, field := range lf.inspectFields {
		key := strings.ToLower(field.Key)
		if key == "id" || strings.HasSuffix(key, "id") {
			return strings.Trim(field.Value, `"`)
		}
	}
	return ""
}

func (state *model) startLogJSONTrack(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		state.notice = state.tr("Select a JSON field to track", "请先选择要追踪的 JSON 字段")
		state.showToastKind(state.notice, toastWarning)
		state.invalidator.Invalidate()
		return
	}
	lf := state.ensureLogFilter()
	state.cancelLogJSONTrack()
	docs := state.space.Documents
	docsTruncated := len(docs) > maxJSONTrackDocs
	if docsTruncated {
		docs = docs[:maxJSONTrackDocs]
	}
	type docSnapshot struct {
		name string
		text string
	}
	snaps := make([]docSnapshot, 0, len(docs))
	for _, doc := range docs {
		if doc == nil || doc.LargeFile() != nil || doc.Editor == nil {
			continue
		}
		snaps = append(snaps, docSnapshot{name: doc.Name, text: doc.Editor.String()})
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &logJSONTrackJob{value: value, cancel: cancel, reply: make(chan logJSONTrackReply, 1)}
	lf.trackJob = job
	lf.trackRunning = true
	lf.trackValue = value
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		var reply logJSONTrackReply
		reply.truncated = docsTruncated
		total := 0
		for _, snap := range snaps {
			if ctx.Err() != nil {
				reply.err = ctx.Err()
				break
			}
			reply.docs++
			if !strings.Contains(snap.text, value) {
				continue
			}
			remaining := snap.text
			lineNo := 1
			for len(remaining) > 0 {
				if ctx.Err() != nil {
					reply.err = ctx.Err()
					break
				}
				line := remaining
				if nl := strings.IndexByte(line, '\n'); nl >= 0 {
					line, remaining = line[:nl], line[nl+1:]
				} else {
					remaining = ""
				}
				line = strings.TrimSuffix(line, "\r")
				if strings.Contains(line, value) {
					total += strings.Count(line, value)
					if len(reply.lines) < maxJSONTrackResults {
						trimmed := strings.TrimSpace(line)
						if utf8.RuneCountInString(trimmed) > 240 {
							runes := []rune(trimmed)
							trimmed = string(runes[:239]) + "…"
						}
						reply.lines = append(reply.lines, fmt.Sprintf("%s:%d: %s", snap.name, lineNo, trimmed))
					} else {
						reply.truncated = true
					}
					if total >= maxJSONTrackOccurrences {
						reply.truncated = true
						break
					}
				}
				lineNo++
			}
		}
		reply.occurrences = total
		if ctx.Err() != nil {
			reply.err = ctx.Err()
		}
		job.reply <- reply
		wake()
	})
	state.notice = fmt.Sprintf(state.tr("Tracking %q across open tabs…", "正在跨已打开标签追踪 %q…"), value)
	state.invalidator.Invalidate()
}

func (state *model) consumeLogJSONTrack() {
	lf := state.logFilter
	if lf == nil || lf.trackJob == nil {
		return
	}
	select {
	case reply := <-lf.trackJob.reply:
		job := lf.trackJob
		lf.trackJob = nil
		lf.trackRunning = false
		if job.cancel != nil {
			job.cancel()
		}
		if errors.Is(reply.err, context.Canceled) {
			return
		}
		if reply.err != nil {
			state.notice = state.tr("Track failed: ", "跨标签追踪失败：") + reply.err.Error()
			state.showToastKind(state.notice, toastError)
			state.invalidator.Invalidate()
			return
		}
		value := lf.trackValue
		if reply.occurrences == 0 {
			if state.chineseUI {
				state.notice = fmt.Sprintf("在 %d 个已打开标签中未找到 %q", reply.docs, value)
			} else {
				state.notice = fmt.Sprintf("No matches for %q in %d open tab(s)", value, reply.docs)
			}
			state.showToast(state.notice)
			state.invalidator.Invalidate()
			return
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Track %q — %d occurrence(s) across %d open tab(s)\n", value, reply.occurrences, reply.docs)
		if reply.truncated {
			b.WriteString(state.tr("(results capped)\n", "（结果已达上限）\n"))
		}
		b.WriteString("\n")
		b.WriteString(strings.Join(reply.lines, "\n"))
		b.WriteString("\n")
		doc := state.newDocumentFromContent(b.String(), "track-"+sanitizeTrackName(value)+".txt")
		doc.Editor.MoveTo(0, false)
		state.configureCode(doc)
		var msg string
		if state.chineseUI {
			msg = fmt.Sprintf("已追踪 %q：跨 %d 个已打开标签共 %d 处", value, reply.docs, reply.occurrences)
		} else {
			msg = fmt.Sprintf("Tracked %q: %d occurrence(s) across %d open tab(s)", value, reply.occurrences, reply.docs)
		}
		if reply.truncated {
			msg += state.tr(" (capped)", "（已达上限）")
		}
		state.notice = msg
		state.showToast(msg)
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) logFilterPreviousLine(lf *logFilterState) string {
	if lf == nil || lf.doc == nil || lf.doc.Editor == nil || lf.doc.LargeFile() != nil {
		return ""
	}
	raw := state.cachedDocText(lf.doc)
	lineNum := 0
	if lf.selected >= 0 && lf.selected < len(lf.result.Matches) {
		lineNum = lf.result.Matches[lf.selected].Line
	} else {
		caretByte := lf.doc.Editor.ByteOffset(lf.doc.Editor.Caret())
		if caretByte < 0 {
			caretByte = 0
		} else if caretByte > len(raw) {
			caretByte = len(raw)
		}
		lineNum = strings.Count(raw[:caretByte], "\n") + 1
	}
	if lineNum <= 1 {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	idx := lineNum - 2
	if idx < 0 || idx >= len(lines) {
		return ""
	}
	return lines[idx]
}

func (state *model) diffLogJSONWithPrevious() {
	lf := state.ensureLogFilter()
	line := state.logFilterInspectLine(lf)
	if strings.TrimSpace(line) == "" {
		state.notice = state.tr("No JSON line selected to compare", "没有可对比的日志行")
		state.showToastKind(state.notice, toastWarning)
		state.invalidator.Invalidate()
		return
	}
	prev := ""
	if lf.selected > 0 && lf.selected < len(lf.result.Matches) {
		prev = lf.result.Matches[lf.selected-1].Text
	} else {
		prev = state.logFilterPreviousLine(lf)
	}
	if strings.TrimSpace(prev) == "" {
		state.notice = state.tr("No previous line to compare", "没有上一条日志可对比")
		state.showToastKind(state.notice, toastWarning)
		state.invalidator.Invalidate()
		return
	}
	prevNorm := strings.TrimSuffix(strings.ReplaceAll(prev, "\r\n", "\n"), "\r")
	currNorm := strings.TrimSuffix(strings.ReplaceAll(line, "\r\n", "\n"), "\r")
	if _, pretty, ok := logfilter.ParseJSONLine(prevNorm); ok && pretty != "" {
		prevNorm = pretty
	}
	if _, pretty, ok := logfilter.ParseJSONLine(currNorm); ok && pretty != "" {
		currNorm = pretty
	}
	rows, _, _ := buildLocalHistoryDiffRows(prevNorm, currNorm)
	lf.jsonDiffRows = rows
	lf.jsonDiffOpen = true
	lf.jsonDiffOffset = 0
	lf.jsonSelectedField = -1
	state.notice = state.tr("Diff with previous line", "与上一条对比")
	state.invalidator.Invalidate()
}
