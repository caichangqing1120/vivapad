package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

var replaceLivePreviewID = tree.ID(page, "replace-live-preview")

type searchEngineCache struct {
	doc              *document.Document
	editor           *text.Editor
	value            string
	revision         uint64
	query            string
	replacement      string
	selStart         int
	options          document.SearchOptions
	light            bool
	large            bool
	engine           string
	err              error
	previewBefore    string
	previewAfter     string
	previewOK        bool
	replaceCollapsed bool
}

func (state *model) searchReplaceCollapsed() bool {
	return state.searchEngineCache.replaceCollapsed
}

func (state *model) setSearchReplaceCollapsed(collapsed bool) {
	state.searchEngineCache.replaceCollapsed = collapsed
}

func (state *model) searchHasLiteralReplacePreview() bool {
	if state.searchReplaceCollapsed() || state.searchOptions.Regex || state.query.String() == "" || state.replacement.String() == "" {
		return false
	}
	doc := state.space.Current()
	return doc != nil && doc.LargeFile() == nil && !doc.Lightweight()
}

func (state *model) handleSearchFieldOptionChord(event gfx.KeyEvent) (gfx.EventResult, bool) {
	inInlineSearch := state.searchOpen && (event.Target == queryID || event.Target == replacementID)
	inFilesDialog := state.filesDialogOpen && state.filesDialogField(event.Target)
	if (!inInlineSearch && !inFilesDialog) || event.Modifiers != gfx.ModifierAlt || event.Release {
		return gfx.EventResult{}, false
	}
	r, ok := normalizedAltRune(event)
	if !ok {
		return gfx.EventResult{}, false
	}
	switch r {
	case 'c':
		state.searchOptions.MatchCase = !state.searchOptions.MatchCase
		if inInlineSearch {
			state.livePreviewFindMatch()
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case 'w':
		state.searchOptions.WholeWord = !state.searchOptions.WholeWord
		if inInlineSearch {
			state.livePreviewFindMatch()
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case 'r':
		state.searchOptions.Regex = !state.searchOptions.Regex
		if inInlineSearch {
			state.livePreviewFindMatch()
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case 'p':
		state.searchOptions.PreserveCase = !state.searchOptions.PreserveCase
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case 'l':
		if inInlineSearch {
			state.setSearchInSelection(!state.searchInSelection)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	return gfx.EventResult{}, false
}

const searchReplaceRowHeight float32 = 28

func (state *model) searchPanelHeight() float32 {
	base := searchHeight
	if state.searchReplaceCollapsed() {
		base -= searchReplaceRowHeight
	}
	if state.searchOptions.Regex || strings.HasPrefix(state.notice, "error parsing regexp:") || strings.HasPrefix(state.notice, "PCRE syntax is not supported") || state.notice == document.ErrPCREUnavailable.Error() {
		return base + 56
	}
	if state.searchHasLiteralReplacePreview() {
		return base + 28
	}
	return base
}

// The editor's immutable text snapshot and LF revision form the document
// version, including edits, Undo/Redo and provisional IME text. Also include
// source identity and file mode so tab switches and reloads invalidate it.
func (state *model) searchEngineInfo() (string, error) {
	state.refreshSearchEngineCache()
	return state.searchEngineCache.engine, state.searchEngineCache.err
}

func (state *model) refreshSearchEngineCache() {
	doc := state.space.Current()
	value, query, repl := doc.Editor.String(), state.query.String(), state.replacement.String()
	selStart := doc.Editor.Selection().Start
	revision, _ := doc.Editor.LFLabelRevision()
	light, large := doc.Lightweight(), doc.LargeFile() != nil
	previous := &state.searchEngineCache
	if previous.doc == doc && previous.editor == doc.Editor && previous.value == value && previous.revision == revision &&
		previous.query == query && previous.replacement == repl && previous.selStart == selStart &&
		previous.options == state.searchOptions && previous.light == light && previous.large == large {
		return
	}
	var engine string
	var err error
	if state.searchOptions.Regex {
		engine, err = doc.SearchEngine(query, state.searchOptions)
	}
	var pBefore, pAfter string
	var pOK bool
	if err == nil && query != "" && !large && !light && (state.searchOptions.Regex || repl != "") {
		pBefore, pAfter, pOK, _ = doc.PreviewReplacement(query, repl, state.searchOptions)
	}
	state.searchEngineCache = searchEngineCache{
		doc: doc, editor: doc.Editor, value: value, revision: revision,
		query: query, replacement: repl, selStart: selStart, options: state.searchOptions,
		light: light, large: large, engine: engine, err: err,
		previewBefore: pBefore, previewAfter: pAfter, previewOK: pOK,
		replaceCollapsed: previous.replaceCollapsed,
	}
}

func formatPreviewSnippet(s string, maxRunes int) string {
	escaped := strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", "⇥").Replace(s)
	if utf8.RuneCountInString(escaped) <= maxRunes {
		return escaped
	}
	var b strings.Builder
	count := 0
	for _, r := range escaped {
		if count >= maxRunes-1 {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String() + "…"
}

func (state *model) paintSearchGuidance(canvas *gfx.Canvas, width, y float32) {
	palette := state.palette()
	message := state.notice
	if state.searchOptions.Regex {
		hint := state.preferenceText(`Templates: $1 \1 ${name} \U \L \E \u \l`)
		presetReserve := state.paintRegexPresetButton(canvas, width, y)
		badgeReserve := float32(0)
		if state.query.String() != "" {
			engine, err := state.searchEngineInfo()
			if err != nil && !strings.HasPrefix(message, "PCRE syntax is not supported") {
				message = err.Error()
			}
			if engine != "" {
				surface := state.settingsColors()
				badgeW := max(float32(52), canvas.TextWidthWeight(engine, 10, gfx.WeightSemibold)+18)
				badgeX := max(12, width-16-presetReserve-badgeW)
				bounds := gfx.Rect{X: badgeX, Y: y + 88, Width: badgeW, Height: 19}
				canvas.Rounded(bounds, 9.5, surface.accentSoft)
				canvas.LabelCenter(engine, bounds, gfx.TextStyle{Size: 10, Weight: gfx.WeightSemibold, Color: surface.accent})
				badgeHint := engine
				if engine == "RE2 Only" {
					badgeHint = state.preferenceText("Document too large; RE2 only")
					hint = badgeHint + "   |   " + hint
				}
				canvas.HitWithOptions(searchEngineBadgeID, bounds, engine, gfx.HitOptions{SkipFocus: true, Hint: badgeHint})
				badgeReserve = badgeW + 8
			}
		}
		bounds := gfx.Rect{X: 12, Y: y + 88, Width: max(60, width-24-presetReserve-badgeReserve), Height: 19}
		state.interfaceLabel(canvas, hint, bounds, palette.muted, 11)
		canvas.HitWithOptions(replacementHintID, bounds, hint, gfx.HitOptions{SkipFocus: true, Hint: hint})
	}
	hasRegexError := strings.HasPrefix(message, "error parsing regexp:") || message == document.ErrPCREUnavailable.Error() || strings.HasPrefix(message, "PCRE syntax is not supported")
	if hasRegexError {
		message = state.statusMessage(message)
		bounds := gfx.Rect{X: 12, Y: y + 110, Width: width - 24, Height: 34}
		fontSize := state.interfaceSize(11)
		for index, line := range canvas.WrapLines(nil, message, fontSize, gfx.WeightRegular, bounds.Width, 2) {
			smallLabel(canvas, line, gfx.Rect{X: bounds.X, Y: bounds.Y + float32(index)*19, Width: bounds.Width, Height: 19}, palette.danger, fontSize)
		}
		canvas.HitWithOptions(searchErrorHintID, bounds, message, gfx.HitOptions{SkipFocus: true, Hint: message})
		return
	}

	if state.query.String() != "" && (state.searchOptions.Regex || state.searchHasLiteralReplacePreview()) {
		state.refreshSearchEngineCache()
		if state.searchEngineCache.previewOK {
			beforeStr := formatPreviewSnippet(state.searchEngineCache.previewBefore, 28)
			afterStr := formatPreviewSnippet(state.searchEngineCache.previewAfter, 32)
			previewText := fmt.Sprintf(`Preview: %q → %q`, beforeStr, afterStr)
			if state.chineseUI {
				previewText = fmt.Sprintf(`替换预览：%q → %q`, beforeStr, afterStr)
			}
			previewY := y + 89
			if state.searchOptions.Regex {
				previewY = y + 111
			}
			bounds := gfx.Rect{X: 12, Y: previewY, Width: max(60, width-24), Height: 20}
			surface := state.settingsColors()
			state.interfaceLabel(canvas, previewText, bounds, surface.accent, 11)
			canvas.HitWithOptions(replaceLivePreviewID, bounds, previewText, gfx.HitOptions{SkipFocus: true, Hint: previewText})
		}
	}
}
