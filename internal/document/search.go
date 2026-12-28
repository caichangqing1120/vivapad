package document

import (
	"cmp"
	"context"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"vivapad/internal/regexengine"
)

type SearchOptions struct {
	MatchCase    bool
	WholeWord    bool
	Regex        bool
	PreserveCase bool
}

type ReplacementEdit struct {
	Start, End int
	Text       string
}

// searchExpression keeps the bounded RE2 scanner used by result previews. Full
// searches and every PCRE operation use the shared regexengine implementation.
// Bounded previews and overlapping literal scans need RE2 cursor APIs that
// regexengine does not expose. PCRE never uses those suffix-based shortcuts.
type searchExpression struct {
	*regexp.Regexp
	engine *regexengine.Regexp
}

func compileSearch(query string, options SearchOptions) (*searchExpression, error) {
	return compileSearchWithTimeout(query, options, 0)
}

func compileSearchWithTimeout(query string, options SearchOptions, timeout time.Duration) (*searchExpression, error) {
	if query == "" {
		return nil, nil
	}
	pattern := query
	if options.Regex {
		pattern = normalizeSearchPattern(pattern)
	} else {
		pattern = regexp.QuoteMeta(pattern)
	}
	engine, err := regexengine.Compile(pattern, regexengine.Options{CaseInsensitive: !options.MatchCase, Timeout: timeout})
	if err != nil {
		// Locate error fragments in the original query, so rewritten EOLs do
		// not shift the column shown to the user.
		return nil, searchCompileError(query, err)
	}
	expression := &searchExpression{engine: engine}
	if engine.Engine() == regexengine.EngineRE2 {
		if !options.MatchCase {
			pattern = "(?i)" + pattern
		}
		expression.Regexp, _ = regexp.Compile(pattern)
	}
	return expression, nil
}

func searchMatchesContext(ctx context.Context, value string, expression *searchExpression, options SearchOptions) ([][]int, error) {
	if expression == nil {
		return nil, nil
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return nil, err
	}
	all, err := expression.engine.FindAll(ctx, value)
	if err != nil {
		return nil, searchError(err)
	}
	filtered := all[:0]
	for _, match := range all {
		start, end := match[0], match[1]
		if start == end {
			continue
		}
		if !options.WholeWord || searchWholeWord(value, start, end) {
			filtered = append(filtered, match)
		}
	}
	return filtered, nil
}

type selectionCharacterClass uint8

const (
	selectionOther selectionCharacterClass = iota
	selectionWord
	selectionPunctuation
)

// Scintilla treats UTF-8 marks and all numeric categories as word characters.
func multiSelectionClass(r rune) selectionCharacterClass {
	switch {
	case r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
		return selectionWord
	case unicode.IsPunct(r) || unicode.IsSymbol(r):
		return selectionPunctuation
	default:
		return selectionOther
	}
}

func searchWholeWord(value string, start, end int) bool {
	match := value[start:end]
	first, _ := utf8.DecodeRuneInString(match)
	last, _ := utf8.DecodeLastRuneInString(match)
	firstClass, lastClass := multiSelectionClass(first), multiSelectionClass(last)
	if firstClass == selectionOther || lastClass == selectionOther {
		return false
	}
	before, beforeWidth := utf8.DecodeLastRuneInString(value[:start])
	after, afterWidth := utf8.DecodeRuneInString(value[end:])
	return (beforeWidth == 0 || multiSelectionClass(before) != firstClass) &&
		(afterWidth == 0 || multiSelectionClass(after) != lastClass)
}

func (doc *Document) MultiSelectionWordAtCaret() (text.Range, bool) {
	value := doc.Editor.String()
	caret := doc.Editor.Caret()
	start, end := caret, caret
	offset := doc.Editor.ByteOffset(caret)
	for left := offset; left > 0; {
		r, width := utf8.DecodeLastRuneInString(value[:left])
		if multiSelectionClass(r) != selectionWord {
			break
		}
		left -= width
		start--
	}
	for right := offset; right < len(value); {
		r, width := utf8.DecodeRuneInString(value[right:])
		if multiSelectionClass(r) != selectionWord {
			break
		}
		right += width
		end++
	}
	return text.Range{Start: start, End: end}, start < end
}

// NextLiteralSelection finds the next non-overlapping occurrence of the
// current selection, wrapping to the first available occurrence if needed.
func (doc *Document) NextLiteralSelection(current text.Range, occupied []text.Range, options SearchOptions) (text.Range, bool) {
	value := doc.Editor.String()
	from, to := doc.Editor.ByteOffset(current.Start), doc.Editor.ByteOffset(current.End)
	if from >= to {
		return text.Range{}, false
	}
	var found text.Range
	visit := func(match text.Span) literalMatchDecision {
		candidate := text.Range{Start: doc.Editor.RuneIndex(match.Start), End: doc.Editor.RuneIndex(match.End)}
		for _, selection := range occupied {
			if selection.Start != selection.End && candidate.Start < selection.End && candidate.End > selection.Start {
				return literalReject
			}
		}
		found = candidate
		return literalStop
	}
	query := value[from:to]
	if scanLiteralRegion(value, query, to, len(value), options, visit) {
		scanLiteralRegion(value, query, 0, from, options, visit)
	}
	return found, found.End != 0
}

// AppendLiteralSelections adds unoccupied matches after the current selection,
// then wraps to those before it. The existing selection order is preserved.
func (doc *Document) AppendLiteralSelections(current text.Range, selections []text.Range, options SearchOptions) []text.Range {
	value := doc.Editor.String()
	from, to := doc.Editor.ByteOffset(current.Start), doc.Editor.ByteOffset(current.End)
	if from >= to {
		return selections
	}
	occupied := make([]text.Span, 0, len(selections))
	for _, selection := range selections {
		if selection.Start != selection.End {
			occupied = append(occupied, text.Span{Start: doc.Editor.ByteOffset(selection.Start), End: doc.Editor.ByteOffset(selection.End)})
		}
	}
	slices.SortFunc(occupied, func(a, b text.Span) int { return cmp.Compare(a.Start, b.Start) })
	query := value[from:to]
	for _, region := range [...]text.Span{{Start: to, End: len(value)}, {End: from}} {
		remaining := occupied
		scanLiteralRegion(value, query, region.Start, region.End, options, func(match text.Span) literalMatchDecision {
			for len(remaining) > 0 && remaining[0].End <= match.Start {
				remaining = remaining[1:]
			}
			if len(remaining) > 0 && remaining[0].Start < match.End {
				return literalReject
			}
			selections = append(selections, text.Range{Start: doc.Editor.RuneIndex(match.Start), End: doc.Editor.RuneIndex(match.End)})
			return literalAccept
		})
	}
	return selections
}

func scanLiteralRegion(value, query string, start, end int, options SearchOptions, visit func(text.Span) literalMatchDecision) bool {
	return scanLiteralMatches(value[start:end], query, options.MatchCase, func(match text.Span) literalMatchDecision {
		match.Start += start
		match.End += start
		if options.WholeWord && !searchWholeWord(value, match.Start, match.End) {
			return literalReject
		}
		return visit(match)
	})
}

func byteAtRune(value string, offset int) int {
	if offset <= 0 {
		return 0
	}
	for index := range value {
		if offset == 0 {
			return index
		}
		offset--
	}
	return len(value)
}

func (doc *Document) FindWith(query string, options SearchOptions, backward bool) (bool, error) {
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return false, err
	}
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return false, err
	}
	ctx, cancel := uiSearchContext(expression)
	defer cancel()
	value := doc.Editor.String()
	selection := doc.Editor.Selection()
	start := doc.Editor.Caret()
	if selection.Start != selection.End {
		if backward {
			start = selection.Start
		} else {
			start = selection.End
		}
	}
	byteStart := byteAtRune(value, start)
	var match text.Span
	if options.Regex {
		matches, err := searchMatchesContext(ctx, value, expression, options)
		if err != nil {
			return false, err
		}
		match = findRegexSpan(matches, byteStart, backward)
	} else {
		match = findLiteralSpan(value, query, options, byteStart, backward)
	}
	if err := ctx.Err(); err != nil {
		return false, searchError(err)
	}
	if match.End == 0 {
		return false, nil
	}
	from := utf8.RuneCountInString(value[:match.Start])
	to := from + utf8.RuneCountInString(value[match.Start:match.End])
	if backward {
		doc.Editor.SetSelection(text.Range{Start: to, End: from})
	} else {
		doc.Editor.SetSelection(text.Range{Start: from, End: to})
	}
	return true, nil
}

func findRegexSpan(matches [][]int, byteStart int, backward bool) text.Span {
	chosen := -1
	if backward {
		for index, match := range matches {
			if match[1] <= byteStart {
				chosen = index
			}
		}
		if chosen < 0 && len(matches) != 0 {
			chosen = len(matches) - 1
		}
	} else {
		for index, match := range matches {
			if match[0] >= byteStart {
				chosen = index
				break
			}
		}
		if chosen < 0 && len(matches) != 0 {
			chosen = 0
		}
	}
	if chosen < 0 {
		return text.Span{}
	}
	match := matches[chosen]
	return text.Span{Start: match[0], End: match[1]}
}

func findLiteralSpan(value, query string, options SearchOptions, byteStart int, backward bool) text.Span {
	var chosen text.Span
	visit := func(match text.Span) literalMatchDecision {
		chosen = match
		if backward {
			// A later overlapping hit can still be closer to the caret.
			return literalReject
		}
		return literalStop
	}
	start, end := byteStart, len(value)
	if backward {
		start, end = 0, byteStart
	}
	scanLiteralRegion(value, query, start, end, options, visit)
	if chosen.End == 0 && (start != 0 || end != len(value)) {
		scanLiteralRegion(value, query, 0, len(value), options, visit)
	}
	return chosen
}

func visitLiteralMatches(value, query string, options SearchOptions, visit func(text.Span) bool) {
	scanLiteralMatches(value, query, options.MatchCase, func(match text.Span) literalMatchDecision {
		if options.WholeWord && !searchWholeWord(value, match.Start, match.End) {
			return literalReject
		}
		if !visit(match) {
			return literalStop
		}
		return literalAccept
	})
}

type literalMatchDecision uint8

const (
	literalAccept literalMatchDecision = iota
	literalReject
	literalStop
)

func scanLiteralMatches(value, query string, matchCase bool, visit func(text.Span) literalMatchDecision) bool {
	if query == "" || value == "" {
		return true
	}
	if matchCase {
		for offset := 0; offset < len(value); {
			index := strings.Index(value[offset:], query)
			if index < 0 {
				break
			}
			start := offset + index
			end := start + len(query)
			switch visit(text.Span{Start: start, End: end}) {
			case literalStop:
				return false
			case literalReject:
				// A rejected hit may overlap the next valid one. Switch to
				// the prefix table rather than rechecking the same long runs.
				_, width := utf8.DecodeRuneInString(value[start:])
				resume := start + width
				return scanRuneLiteralMatches(value[resume:], query, matchCase, func(match text.Span) literalMatchDecision {
					match.Start += resume
					match.End += resume
					return visit(match)
				})
			default:
				offset = end
			}
		}
		return true
	}
	return scanRuneLiteralMatches(value, query, matchCase, visit)
}

func scanRuneLiteralMatches(value, query string, matchCase bool, visit func(text.Span) literalMatchDecision) bool {
	pattern := []rune(query)
	prefix := make([]int, len(pattern))
	if !matchCase {
		for index, r := range pattern {
			pattern[index] = simpleFoldKey(r)
		}
	}
	// The prefix table keeps matching linear even when the
	// document repeatedly contains almost the entire search term.
	for index, length := 1, 0; index < len(pattern); index++ {
		for length > 0 && pattern[index] != pattern[length] {
			length = prefix[length-1]
		}
		if pattern[index] == pattern[length] {
			length++
		}
		prefix[index] = length
	}
	start, length := 0, 0
	fallback := func() {
		next := prefix[length-1]
		for skip := length - next; skip > 0; skip-- {
			_, width := utf8.DecodeRuneInString(value[start:])
			start += width
		}
		length = next
	}
	for index, r := range value {
		key := r
		if !matchCase {
			key = simpleFoldKey(r)
		}
		for length > 0 && key != pattern[length] {
			fallback()
		}
		if key == pattern[length] {
			if length == 0 {
				start = index
			}
			length++
		}
		if length == len(pattern) {
			width := utf8.RuneLen(r)
			if r == utf8.RuneError {
				_, width = utf8.DecodeRuneInString(value[index:])
			}
			end := index + width
			switch visit(text.Span{Start: start, End: end}) {
			case literalStop:
				return false
			case literalReject:
				fallback()
			default:
				length = 0
			}
		}
	}
	return true
}

func simpleFoldKey(r rune) rune {
	if r < utf8.RuneSelf {
		if 'a' <= r && r <= 'z' {
			return r - ('a' - 'A')
		}
		return r
	}
	key := r
	for folded := unicode.SimpleFold(r); folded != r; folded = unicode.SimpleFold(folded) {
		key = min(key, folded)
	}
	return key
}

// MatchesWith collects highlight spans with the UI's short search deadline.
func (doc *Document) MatchesWith(query string, options SearchOptions) ([]text.Span, error) {
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return nil, err
	}
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return nil, err
	}
	ctx, cancel := uiSearchContext(expression)
	defer cancel()
	value := doc.Editor.String()
	if !options.Regex && options.WholeWord {
		spans := make([]text.Span, 0)
		visitLiteralMatches(value, query, options, func(match text.Span) bool {
			spans = append(spans, match)
			return ctx.Err() == nil
		})
		if err := ctx.Err(); err != nil {
			return nil, searchError(err)
		}
		return spans, nil
	}
	return searchSpansContext(ctx, value, expression, options)
}

// searchSpans preserves the internal full-search reference used by the existing
// limited-search parity tests. Production callers use the error-returning form.
func searchSpans(value string, expression *searchExpression, options SearchOptions) []text.Span {
	spans, _ := searchSpansContext(context.Background(), value, expression, options)
	return spans
}

func searchSpansContext(ctx context.Context, value string, expression *searchExpression, options SearchOptions) ([]text.Span, error) {
	matches, err := searchMatchesContext(ctx, value, expression, options)
	if err != nil {
		return nil, err
	}
	spans := make([]text.Span, 0, len(matches))
	for _, match := range matches {
		spans = append(spans, text.Span{Start: match[0], End: match[1]})
	}
	return spans, nil
}

// MatchesWithLimit collects up to limit matches and reports whether more exist.
// Literal searches and regexes safe to bound stop at the first extra match.
// Other regexes retain the full matching path so zero-width and context-
// sensitive anchors keep their existing semantics.
func (doc *Document) MatchesWithLimit(query string, options SearchOptions, limit int) ([]text.Span, bool, error) {
	return doc.MatchesWithLimitContext(context.Background(), query, options, limit)
}

// MatchesWithLimitContext also checks cancellation while scanning rejected
// literal candidates, which is important for directory searches with no hits.
func (doc *Document) MatchesWithLimitContext(ctx context.Context, query string, options SearchOptions, limit int) ([]text.Span, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, searchError(err)
	}
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return nil, false, err
	}
	return MatchesInTextWithLimit(ctx, doc.Editor.String(), query, options, limit)
}

// MatchesInTextWithLimit searches one text snapshot so callers can build previews
// and byte offsets from the same value.
func MatchesInTextWithLimit(ctx context.Context, value, query string, options SearchOptions, limit int) ([]text.Span, bool, error) {
	return matchesInText(ctx, value, query, options, limit, nil)
}

// MatchesInTextPage counts all matches but only keeps the requested window.
// Skipped hits still participate in non-overlap and word-boundary decisions.
func MatchesInTextPage(ctx context.Context, value, query string, options SearchOptions, skip, limit int) ([]text.Span, int, error) {
	total := 0
	keep := func() bool {
		index := total
		total++
		return index >= skip && index-skip < limit
	}
	spans, _, err := matchesInText(ctx, value, query, options, limit, keep)
	if err != nil {
		return nil, 0, err
	}
	return spans, total, nil
}

func matchesInText(ctx context.Context, value, query string, options SearchOptions, limit int, keep func() bool) ([]text.Span, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, searchError(err)
	}
	if limit < 0 {
		limit = 0
	}
	if !options.Regex {
		if query == "" {
			return nil, false, nil
		}
		spans := make([]text.Span, 0, min(limit, 64))
		inspected := 0
		var canceled error
		finished := scanLiteralMatches(value, query, options.MatchCase, func(match text.Span) literalMatchDecision {
			inspected++
			if inspected%1024 == 0 {
				if err := ctx.Err(); err != nil {
					canceled = err
					return literalStop
				}
			}
			if match.Start == match.End {
				return literalReject
			}
			if options.WholeWord && !searchWholeWord(value, match.Start, match.End) {
				return literalReject
			}
			if keep != nil && !keep() {
				return literalAccept
			}
			if len(spans) == limit {
				return literalStop
			}
			spans = append(spans, match)
			return literalAccept
		})
		if canceled == nil {
			canceled = ctx.Err()
		}
		if canceled != nil {
			return nil, false, searchError(canceled)
		}
		return spans, !finished, nil
	}
	timeout := time.Duration(0)
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, false, searchError(context.DeadlineExceeded)
		}
		if remaining < searchUITimeout {
			timeout = remaining
		}
	}
	expression, err := compileSearchWithTimeout(query, options, timeout)
	if err != nil || expression == nil {
		return nil, false, searchError(err)
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return nil, false, err
	}
	if expression.engine.Engine() == regexengine.EnginePCRE {
		matches, err := expression.engine.FindLimit(ctx, value, limit+1, func(start, end int) bool {
			if start == end {
				return false
			}
			return (!options.WholeWord || searchWholeWord(value, start, end)) && (keep == nil || keep())
		})
		if err != nil {
			return nil, false, searchError(err)
		}
		truncated := len(matches) > limit
		count := min(len(matches), limit)
		spans := make([]text.Span, 0, count)
		for _, match := range matches[:count] {
			spans = append(spans, text.Span{Start: match[0], End: match[1]})
		}
		return spans, truncated, nil
	}
	var resumed *regexp.Regexp
	if options.Regex {
		if keep == nil && !options.WholeWord && regexAlwaysConsumes(expression.Regexp) {
			matches := expression.FindAllStringIndex(value, limit+1)
			if err := ctx.Err(); err != nil {
				return nil, false, searchError(err)
			}
			truncated := len(matches) > limit
			spans := make([]text.Span, 0, min(len(matches), limit))
			for index, match := range matches {
				if index == limit {
					break
				}
				spans = append(spans, text.Span{Start: match[0], End: match[1]})
			}
			return spans, truncated, nil
		}
		if !options.WholeWord || !regexCanResumeOnSuffix(expression.Regexp) {
			resumed = compileResumedRegex(expression.Regexp)
			if resumed == nil {
				// A pattern at Go's compilation limits may not fit the wrapper.
				spans, err := searchSpansContext(ctx, value, expression, options)
				if err != nil {
					return nil, false, err
				}
				if canceled := ctx.Err(); canceled != nil {
					return nil, false, searchError(canceled)
				}
				if keep != nil {
					page := spans[:0]
					for _, span := range spans {
						if keep() {
							page = append(page, span)
						}
					}
					return page, false, nil
				}
				return spans[:min(len(spans), limit)], len(spans) > limit, nil
			}
		}
	}
	spans := make([]text.Span, 0, min(limit, 64))
	inspected := 0
	collect := func(start, end int) (literalMatchDecision, error) {
		inspected++
		if inspected%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return literalStop, err
			}
		}
		if start == end {
			return literalReject, nil
		}
		if options.WholeWord && !searchWholeWord(value, start, end) {
			return literalReject, nil
		}
		if keep != nil && !keep() {
			return literalAccept, nil
		}
		if len(spans) == limit {
			return literalStop, nil
		}
		spans = append(spans, text.Span{Start: start, End: end})
		return literalAccept, nil
	}
	if !options.Regex && options.WholeWord {
		var canceled error
		finished := scanLiteralMatches(value, query, options.MatchCase, func(match text.Span) literalMatchDecision {
			var decision literalMatchDecision
			decision, canceled = collect(match.Start, match.End)
			return decision
		})
		if canceled == nil {
			canceled = ctx.Err()
		}
		if canceled != nil {
			return nil, false, searchError(canceled)
		}
		return spans, !finished, nil
	}
	for pos := 0; pos < len(value); {
		if resumed != nil {
			start, end, found := resumedRegexMatch(value, pos, expression.Regexp, resumed)
			if !found {
				break
			}
			decision, err := collect(start, end)
			if err != nil {
				return nil, false, searchError(err)
			}
			if decision == literalStop {
				return spans, true, nil
			}
			pos = end
			if start == end {
				if pos == len(value) {
					break
				}
				_, width := utf8.DecodeRuneInString(value[pos:])
				pos += width
			}
			continue
		}
		if options.Regex {
			const batchSize = 256
			matches := expression.FindAllStringIndex(value[pos:], batchSize)
			if len(matches) == 0 {
				break
			}
			origin := pos
			for _, match := range matches {
				decision, err := collect(origin+match[0], origin+match[1])
				if err != nil {
					return nil, false, searchError(err)
				}
				if decision == literalStop {
					return spans, true, nil
				}
			}
			pos = origin + matches[len(matches)-1][1]
			continue
		}
		match := expression.FindStringIndex(value[pos:])
		if match == nil {
			break
		}
		start, end := pos+match[0], pos+match[1]
		pos = end
		decision, err := collect(start, end)
		if err != nil {
			return nil, false, searchError(err)
		}
		if decision == literalStop {
			return spans, true, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, false, searchError(err)
	}
	return spans, false, nil
}

func compileResumedRegex(expression *regexp.Regexp) *regexp.Regexp {
	parsed, err := syntax.Parse(expression.String(), syntax.Perl)
	if err != nil {
		return nil
	}
	// Consume the previous rune, then find the earliest match. The single
	// prefix rune preserves line and word context without creating a new \A
	// position for the user's expression. Reprint the syntax so a trailing
	// \Q in the original pattern cannot swallow the wrapper's parenthesis.
	resumed, _ := regexp.Compile(`\A(?s:..*?)(` + parsed.String() + `)`)
	return resumed
}

func resumedRegexMatch(value string, pos int, initial, resumed *regexp.Regexp) (int, int, bool) {
	if pos == 0 {
		match := initial.FindStringIndex(value)
		if match == nil {
			return 0, 0, false
		}
		return match[0], match[1], true
	}
	_, width := utf8.DecodeLastRuneInString(value[:pos])
	origin := pos - width
	match := resumed.FindStringSubmatchIndex(value[origin:])
	if match == nil {
		return 0, 0, false
	}
	return origin + match[2], origin + match[3], true
}

// A minimum positive width proves that FindAll's first limit+1 raw matches
// are also its first limit+1 nonempty results. Unknown syntax stays on the
// original full search path.
func regexAlwaysConsumes(expression *regexp.Regexp) bool {
	parsed, err := syntax.Parse(expression.String(), syntax.Perl)
	if err != nil {
		return false
	}
	var consumes func(*syntax.Regexp) bool
	consumes = func(node *syntax.Regexp) bool {
		switch node.Op {
		case syntax.OpLiteral:
			return len(node.Rune) > 0
		case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
			return true
		case syntax.OpCapture, syntax.OpPlus:
			return len(node.Sub) == 1 && consumes(node.Sub[0])
		case syntax.OpRepeat:
			return node.Min > 0 && len(node.Sub) == 1 && consumes(node.Sub[0])
		case syntax.OpConcat:
			for _, child := range node.Sub {
				if consumes(child) {
					return true
				}
			}
		case syntax.OpAlternate:
			if len(node.Sub) == 0 {
				return false
			}
			for _, child := range node.Sub {
				if !consumes(child) {
					return false
				}
			}
			return true
		}
		return false
	}
	return consumes(parsed)
}

// A suffix is equivalent to a search from that byte offset in the original
// input only when the regex never inspects its surrounding text.
func regexCanResumeOnSuffix(expression *regexp.Regexp) bool {
	if !regexAlwaysConsumes(expression) {
		return false
	}
	parsed, err := syntax.Parse(expression.String(), syntax.Perl)
	if err != nil {
		return false
	}
	var independent func(*syntax.Regexp) bool
	independent = func(node *syntax.Regexp) bool {
		switch node.Op {
		case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
			syntax.OpWordBoundary, syntax.OpNoWordBoundary:
			return false
		}
		for _, child := range node.Sub {
			if !independent(child) {
				return false
			}
		}
		return true
	}
	return independent(parsed)
}

// FirstMatchInText returns the first byte span matching query in value using
// options (including Regex, MatchCase, and WholeWord), bounded for UI previews.
func FirstMatchInText(value, query string, options SearchOptions) (text.Span, bool) {
	if value == "" || query == "" {
		return text.Span{}, false
	}
	if !options.Regex {
		var picked text.Span
		found := false
		scanLiteralRegion(value, query, 0, len(value), options, func(match text.Span) literalMatchDecision {
			if match.End > match.Start {
				picked = match
				found = true
				return literalStop
			}
			return literalAccept
		})
		return picked, found
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	spans, _, err := MatchesInTextWithLimit(ctx, value, query, options, 1)
	if err != nil || len(spans) == 0 {
		return text.Span{}, false
	}
	return spans[0], true
}
