package document

import (
	"context"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

func (doc *Document) FindIncremental(query string, matchCase, backward, advance bool) (bool, bool) {
	expression, err := compileSearchWithTimeout(query, SearchOptions{MatchCase: matchCase}, searchUITimeout)
	if err != nil || expression == nil {
		return false, false
	}
	value := doc.Editor.String()
	selection := doc.Editor.Selection()
	position := selection.Start
	if backward {
		position = selection.End
		if advance {
			position--
		}
	} else if advance {
		position++
	}
	boundary := doc.Editor.ByteOffset(position)
	var first, last, chosen [2]int
	found, chosenInDirection := false, false
	complete := walkIncrementalMatches(value, expression, func(start, end int) {
		if !found {
			first = [2]int{start, end}
		}
		last, found = [2]int{start, end}, true
		if backward {
			if end <= boundary {
				chosen, chosenInDirection = last, true
			}
		} else if !chosenInDirection && start >= boundary {
			chosen, chosenInDirection = last, true
		}
	})
	if !complete || !found {
		return false, false
	}
	wrapped := !chosenInDirection
	if wrapped {
		if backward {
			chosen = last
		} else {
			chosen = first
		}
	}
	doc.selectSearchMatch(chosen[0], chosen[1], backward)
	return true, wrapped
}

func (doc *Document) IncrementalMatches(query string, matchCase bool) []text.Span {
	expression, err := compileSearchWithTimeout(query, SearchOptions{MatchCase: matchCase}, searchUITimeout)
	if err != nil || expression == nil {
		return nil
	}
	value := doc.Editor.String()
	var spans []text.Span
	complete := walkIncrementalMatches(value, expression, func(start, end int) {
		spans = append(spans, text.Span{Start: start, End: end})
	})
	if !complete {
		return nil
	}
	return spans
}

// Incremental search is always literal (RE2) and allows overlapping results.
// Keep the cursor scan: FindAll would suppress overlaps like "ana" in "banana".
func walkIncrementalMatches(value string, expression *searchExpression, visit func(start, end int)) bool {
	ctx, cancel := context.WithTimeout(context.Background(), searchUITimeout)
	defer cancel()
	for offset := 0; offset < len(value); {
		if ctx.Err() != nil {
			return false
		}
		match := expression.FindStringIndex(value[offset:])
		if match == nil {
			break
		}
		start, end := offset+match[0], offset+match[1]
		visit(start, end)
		_, width := utf8.DecodeRuneInString(value[start:])
		offset = start + max(1, width)
	}
	return ctx.Err() == nil
}
