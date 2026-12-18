package document

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

// applyPreserveCase adapts replacement casing to mirror matched text:
// ALL UPPER -> UPPER, all lower -> lower, Title Case -> Capitalized,
// camelCase -> lowerFirst (preserving internal caps).
func applyPreserveCase(matched, replacement string) string {
	if matched == "" || replacement == "" {
		return replacement
	}
	var letters, uppers, lowers int
	var firstLetter rune
	hasLaterUpper := false
	for _, r := range matched {
		if !unicode.IsLetter(r) {
			continue
		}
		if letters == 0 {
			firstLetter = r
		} else if unicode.IsUpper(r) {
			hasLaterUpper = true
		}
		letters++
		if unicode.IsUpper(r) {
			uppers++
		} else if unicode.IsLower(r) {
			lowers++
		}
	}
	if letters == 0 {
		return replacement
	}
	if uppers == letters && (letters > 1 || utf8.RuneCountInString(replacement) == 1) {
		return strings.ToUpper(replacement)
	}
	if lowers == letters {
		return strings.ToLower(replacement)
	}
	if unicode.IsUpper(firstLetter) && !hasLaterUpper {
		r, size := utf8.DecodeRuneInString(replacement)
		return string(unicode.ToUpper(r)) + strings.ToLower(replacement[size:])
	}
	if unicode.IsUpper(firstLetter) {
		r, size := utf8.DecodeRuneInString(replacement)
		return string(unicode.ToUpper(r)) + replacement[size:]
	}
	if unicode.IsLower(firstLetter) {
		r, size := utf8.DecodeRuneInString(replacement)
		return string(unicode.ToLower(r)) + replacement[size:]
	}
	return replacement
}

func (doc *Document) ReplaceCurrentWith(query, replacement string, options SearchOptions) (bool, error) {
	replaced, _, err := doc.ReplaceCurrentWithEdit(query, replacement, options)
	return replaced, err
}

func (doc *Document) ReplaceCurrentWithEdit(query, replacement string, options SearchOptions) (bool, ReplacementEdit, error) {
	if doc.large != nil {
		return false, ReplacementEdit{}, ErrLargeFileReadOnly
	}
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return false, ReplacementEdit{}, err
	}
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return false, ReplacementEdit{}, err
	}
	ctx, cancel := uiSearchContext(expression)
	defer cancel()
	value := doc.Editor.String()
	if err := checkSearchEngine(value, expression); err != nil {
		return false, ReplacementEdit{}, err
	}
	selection := doc.Editor.Selection()
	if selection.Start == selection.End {
		return false, ReplacementEdit{}, nil
	}
	selStart, selEnd := min(selection.Start, selection.End), max(selection.Start, selection.End)
	from, to := byteAtRune(value, selStart), byteAtRune(value, selEnd)
	if !options.Regex {
		var matched bool
		scanLiteralRegion(value, query, from, to, options, func(match text.Span) literalMatchDecision {
			matched = match.Start == from && match.End == to
			return literalStop
		})
		if !matched {
			return false, ReplacementEdit{}, nil
		}
		if err := ctx.Err(); err != nil {
			return false, ReplacementEdit{}, searchError(err)
		}
		insert := replacement
		if options.PreserveCase {
			insert = applyPreserveCase(value[from:to], insert)
		}
		doc.Editor.Insert(insert)
		return true, ReplacementEdit{Start: from, End: to, Text: insert}, nil
	}
	matches, err := searchMatchesContext(ctx, value, expression, options)
	if err != nil {
		return false, ReplacementEdit{}, err
	}
	replacement = normalizeReplacementTemplate(replacement)
	for _, match := range matches {
		if match[0] == from && match[1] == to {
			insert := expression.engine.Expand(value, match, replacement)
			if options.PreserveCase {
				insert = applyPreserveCase(value[from:to], insert)
			}
			doc.Editor.Insert(insert)
			return true, ReplacementEdit{Start: from, End: to, Text: insert}, nil
		}
	}
	return false, ReplacementEdit{}, nil
}

func (doc *Document) ReplaceAllWith(query, replacement string, options SearchOptions) (int, error) {
	count, _, err := doc.ReplaceAllWithEdits(query, replacement, options)
	return count, err
}

func (doc *Document) ReplaceAllWithEdits(query, replacement string, options SearchOptions) (int, []ReplacementEdit, error) {
	return doc.replaceAllWithEdits(query, replacement, options, false)
}

// ReplaceAllInSelectionWith replaces only matches entirely inside the current
// selection. Assertions still see the original document around the selection.
func (doc *Document) ReplaceAllInSelectionWith(query, replacement string, options SearchOptions) (int, error) {
	count, _, err := doc.ReplaceAllInSelectionWithEdits(query, replacement, options)
	return count, err
}

// ReplaceAllInSelectionWithEdits also reports original document byte offsets.
// All selected replacements form one undo unit, just like ReplaceAllWithEdits.
func (doc *Document) ReplaceAllInSelectionWithEdits(query, replacement string, options SearchOptions) (int, []ReplacementEdit, error) {
	return doc.replaceAllWithEdits(query, replacement, options, true)
}

func (doc *Document) replaceAllWithEdits(query, replacement string, options SearchOptions, inSelection bool) (int, []ReplacementEdit, error) {
	if doc.large != nil {
		return 0, nil, ErrLargeFileReadOnly
	}
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return 0, nil, err
	}
	value := doc.Editor.String()
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return 0, nil, err
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return 0, nil, err
	}
	ctx, cancel := uiSearchContext(expression)
	defer cancel()
	edits, err := replacementEditsWithExpression(ctx, value, query, replacement, options, expression)
	if err != nil {
		return 0, nil, err
	}
	if inSelection {
		selection := doc.Editor.Selection()
		selStart, selEnd := min(selection.Start, selection.End), max(selection.Start, selection.End)
		from, to := doc.Editor.ByteOffset(selStart), doc.Editor.ByteOffset(selEnd)
		selected := edits[:0]
		for _, edit := range edits {
			if edit.Start >= from && edit.End <= to {
				selected = append(selected, edit)
			}
		}
		edits = selected
	}
	if err := doc.applyTargetEdits(edits); err != nil {
		return 0, nil, err
	}
	return len(edits), edits, nil
}

// ReplaceAllInByteRangeWithEdits replaces only matches fully inside [fromByte, toByte].
func (doc *Document) ReplaceAllInByteRangeWithEdits(query, replacement string, options SearchOptions, fromByte, toByte int) (int, []ReplacementEdit, error) {
	if doc.large != nil {
		return 0, nil, ErrLargeFileReadOnly
	}
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return 0, nil, err
	}
	value := doc.Editor.String()
	fromByte = min(max(0, fromByte), len(value))
	toByte = min(max(fromByte, toByte), len(value))
	if fromByte >= toByte {
		return 0, nil, nil
	}
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return 0, nil, err
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return 0, nil, err
	}
	ctx, cancel := uiSearchContext(expression)
	defer cancel()
	edits, err := replacementEditsWithExpression(ctx, value, query, replacement, options, expression)
	if err != nil {
		return 0, nil, err
	}
	selected := edits[:0]
	for _, edit := range edits {
		if edit.Start >= fromByte && edit.End <= toByte {
			selected = append(selected, edit)
		}
	}
	edits = selected
	if err := doc.applyTargetEdits(edits); err != nil {
		return 0, nil, err
	}
	return len(edits), edits, nil
}

// ReplacementEditsInText computes replacement targets against an immutable UTF-8 snapshot.
func ReplacementEditsInText(value, query, replacement string, options SearchOptions) ([]ReplacementEdit, error) {
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return nil, err
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return nil, err
	}
	ctx, cancel := uiSearchContext(expression)
	defer cancel()
	return replacementEditsWithExpression(ctx, value, query, replacement, options, expression)
}

func replacementEditsInTextContext(ctx context.Context, value, query, replacement string, options SearchOptions) ([]ReplacementEdit, error) {
	if err := ctx.Err(); err != nil {
		return nil, searchError(err)
	}
	expression, err := compileSearchWithTimeout(query, options, searchUITimeout)
	if err != nil || expression == nil {
		return nil, err
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return nil, err
	}
	return replacementEditsWithExpression(ctx, value, query, replacement, options, expression)
}

func replacementEditsWithExpression(ctx context.Context, value, query, replacement string, options SearchOptions, expression *searchExpression) ([]ReplacementEdit, error) {
	if err := ctx.Err(); err != nil {
		return nil, searchError(err)
	}
	if expression == nil {
		return nil, nil
	}
	if !options.Regex && options.WholeWord {
		edits := make([]ReplacementEdit, 0)
		visitLiteralMatches(value, query, options, func(match text.Span) bool {
			insert := replacement
			if options.PreserveCase {
				insert = applyPreserveCase(value[match.Start:match.End], insert)
			}
			edits = append(edits, ReplacementEdit{Start: match.Start, End: match.End, Text: insert})
			return true
		})
		if err := ctx.Err(); err != nil {
			return nil, searchError(err)
		}
		return edits, nil
	}
	matches, err := searchMatchesContext(ctx, value, expression, options)
	if err != nil {
		return nil, err
	}
	if options.Regex {
		replacement = normalizeReplacementTemplate(replacement)
	}
	edits := make([]ReplacementEdit, 0, len(matches))
	for _, match := range matches {
		if match[0] == match[1] {
			continue
		}
		insert := replacement
		if options.Regex {
			insert = expression.engine.Expand(value, match, replacement)
		}
		if options.PreserveCase {
			insert = applyPreserveCase(value[match[0]:match[1]], insert)
		}
		edits = append(edits, ReplacementEdit{Start: match[0], End: match[1], Text: insert})
	}
	return edits, nil
}

// PreviewReplacement computes a bounded single-match replacement preview at or
// after the current selection start without mutating the document.
func (doc *Document) PreviewReplacement(query, replacement string, options SearchOptions) (before, after string, ok bool, err error) {
	if doc == nil || doc.large != nil || doc.Lightweight() || query == "" || doc.Editor == nil {
		return "", "", false, nil
	}
	value := doc.Editor.String()
	if value == "" || len(value) > 512*1024 {
		return "", "", false, nil
	}
	if err := doc.checkDocumentSearch(query, options); err != nil {
		return "", "", false, err
	}
	expression, err := compileSearchWithTimeout(query, options, 40*time.Millisecond)
	if err != nil || expression == nil {
		return "", "", false, err
	}
	if err := checkSearchEngine(value, expression); err != nil {
		return "", "", false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	anchor := byteAtRune(value, doc.Editor.Selection().Start)

	if !options.Regex {
		var picked text.Span
		found := false
		scanLiteralRegion(value, query, anchor, len(value), options, func(match text.Span) literalMatchDecision {
			picked = match
			found = true
			return literalStop
		})
		if !found && anchor > 0 {
			scanLiteralRegion(value, query, 0, anchor, options, func(match text.Span) literalMatchDecision {
				picked = match
				found = true
				return literalStop
			})
		}
		if !found || ctx.Err() != nil {
			return "", "", false, nil
		}
		matched := value[picked.Start:picked.End]
		out := replacement
		if options.PreserveCase {
			out = applyPreserveCase(matched, out)
		}
		return matched, out, true, nil
	}

	matches, err := searchMatchesContext(ctx, value, expression, options)
	if err != nil || len(matches) == 0 {
		return "", "", false, err
	}
	picked := matches[0]
	for _, match := range matches {
		if match[0] >= anchor {
			picked = match
			break
		}
	}
	norm := normalizeReplacementTemplate(replacement)
	expanded := expression.engine.Expand(value, picked, norm)
	matched := value[picked[0]:picked[1]]
	if options.PreserveCase {
		expanded = applyPreserveCase(matched, expanded)
	}
	return matched, expanded, true, nil
}
