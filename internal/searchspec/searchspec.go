package searchspec

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Options configures literal or regular expression search matching.
type Options struct {
	MatchCase bool
	WholeWord bool
	Regex     bool
}

// Span is a half-open [Start, End) byte range within a searched buffer or string.
type Span struct {
	Start int
	End   int
}

// CharClass classifies a rune for Scintilla/Unicode whole-word boundary matching.
type CharClass uint8

const (
	ClassOther CharClass = iota
	ClassWord
	ClassPunctuation
)

// ClassifyRune classifies r using the same Scintilla/Unicode whole-word rules
// as internal/document: '_' and Unicode Letter/Number/Mark runes are word
// characters, Unicode Punct/Symbol runes are punctuation, and all other runes
// (whitespace, controls, etc.) are ClassOther.
func ClassifyRune(r rune) CharClass {
	switch {
	case r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
		return ClassWord
	case unicode.IsPunct(r) || unicode.IsSymbol(r):
		return ClassPunctuation
	default:
		return ClassOther
	}
}

// IsWordRune reports whether r belongs to the Unicode word character class.
func IsWordRune(r rune) bool {
	return ClassifyRune(r) == ClassWord
}

// IsWholeWordString reports whether value[start:end] satisfies Unicode whole-word
// boundaries within value.
func IsWholeWordString(value string, start, end int) bool {
	if start < 0 || end > len(value) || start >= end {
		return false
	}
	match := value[start:end]
	first, _ := utf8.DecodeRuneInString(match)
	last, _ := utf8.DecodeLastRuneInString(match)
	firstClass, lastClass := ClassifyRune(first), ClassifyRune(last)
	if firstClass == ClassOther || lastClass == ClassOther {
		return false
	}
	before, beforeWidth := utf8.DecodeLastRuneInString(value[:start])
	after, afterWidth := utf8.DecodeRuneInString(value[end:])
	return (beforeWidth == 0 || ClassifyRune(before) != firstClass) &&
		(afterWidth == 0 || ClassifyRune(after) != lastClass)
}

// IsWholeWordBytes reports whether buf[start:end] satisfies Unicode whole-word
// boundaries within buf.
func IsWholeWordBytes(buf []byte, start, end int) bool {
	return IsWholeWordBytesWithContext(buf, start, end, 0, false, 0, false)
}

// IsWholeWordBytesWithContext reports whether buf[start:end] satisfies Unicode
// whole-word boundaries within buf, using prevRune/nextRune as boundary context
// when start == 0 or end == len(buf) across chunk edges.
func IsWholeWordBytesWithContext(buf []byte, start, end int, prevRune rune, hasPrev bool, nextRune rune, hasNext bool) bool {
	if start < 0 || end > len(buf) || start >= end {
		return false
	}
	match := buf[start:end]
	first, _ := utf8.DecodeRune(match)
	last, _ := utf8.DecodeLastRune(match)
	firstClass, lastClass := ClassifyRune(first), ClassifyRune(last)
	if firstClass == ClassOther || lastClass == ClassOther {
		return false
	}
	if start > 0 {
		before, beforeWidth := utf8.DecodeLastRune(buf[:start])
		if beforeWidth > 0 && ClassifyRune(before) == firstClass {
			return false
		}
	} else if hasPrev && ClassifyRune(prevRune) == firstClass {
		return false
	}
	if end < len(buf) {
		after, afterWidth := utf8.DecodeRune(buf[end:])
		if afterWidth > 0 && ClassifyRune(after) == lastClass {
			return false
		}
	} else if hasNext && ClassifyRune(nextRune) == lastClass {
		return false
	}
	return true
}

// Validate checks that query and opts form a valid search specification.
func Validate(query string, opts Options) error {
	if query == "" {
		return nil
	}
	if !utf8.ValidString(query) {
		return fmt.Errorf("searchspec: query is not valid UTF-8")
	}
	if opts.Regex {
		if _, err := CompileRegexp(query, opts); err != nil {
			return err
		}
	}
	return nil
}

// BuildPattern converts query and opts into a Go RE2 pattern string.
// Regex mode enables multiline line anchors (?m) by default so ^ and $ match
// line boundaries while \A and \z remain true file-level anchors.
// Whole-word filtering is deliberately NOT encoded with ASCII \b so that
// callers enforce Unicode whole-word boundaries via IsWholeWord* helpers.
func BuildPattern(query string, opts Options) string {
	if query == "" {
		return ""
	}
	pattern := query
	if !opts.Regex {
		pattern = regexp.QuoteMeta(pattern)
	} else {
		pattern = `(?m)` + pattern
	}
	if !opts.MatchCase {
		pattern = `(?i)` + pattern
	}
	return pattern
}

// InspectFileAnchors reports whether expr contains file-level start (\A or (?-m)^)
// or file-level end (\z or (?-m)$) anchors when parsed with Perl RE2 syntax.
func InspectFileAnchors(expr *regexp.Regexp) (hasBeginText, hasEndText bool) {
	if expr == nil {
		return false, false
	}
	parsed, err := syntax.Parse(expr.String(), syntax.Perl)
	if err != nil {
		return false, false
	}
	var walk func(*syntax.Regexp)
	walk = func(node *syntax.Regexp) {
		switch node.Op {
		case syntax.OpBeginText:
			hasBeginText = true
		case syntax.OpEndText:
			hasEndText = true
		}
		for _, child := range node.Sub {
			walk(child)
		}
	}
	walk(parsed)
	return hasBeginText, hasEndText
}

// CompileRegexp compiles query and opts into an RE2 regexp without ASCII \b
// injection. Empty queries return (nil, nil).
func CompileRegexp(query string, opts Options) (*regexp.Regexp, error) {
	if query == "" {
		return nil, nil
	}
	return regexp.Compile(BuildPattern(query, opts))
}

// ExtractRequiredLiteral extracts the longest fixed case-sensitive literal
// substring required by a regex pattern for fast bytes.Index prefiltering.
func ExtractRequiredLiteral(pattern string) string {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ""
	}
	parsed = parsed.Simplify()
	return longestRequiredLiteral(parsed)
}

func longestRequiredLiteral(re *syntax.Regexp) string {
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return ""
		}
		return string(re.Rune)
	case syntax.OpCapture:
		if len(re.Sub) == 1 {
			return longestRequiredLiteral(re.Sub[0])
		}
	case syntax.OpConcat:
		best := ""
		var run strings.Builder
		flush := func() {
			if run.Len() > len(best) {
				best = run.String()
			}
			run.Reset()
		}
		for _, sub := range re.Sub {
			if sub.Op == syntax.OpLiteral && sub.Flags&syntax.FoldCase == 0 {
				run.WriteString(string(sub.Rune))
				continue
			}
			flush()
			if cand := longestRequiredLiteral(sub); len(cand) > len(best) {
				best = cand
			}
		}
		flush()
		return best
	case syntax.OpPlus:
		if len(re.Sub) == 1 {
			return longestRequiredLiteral(re.Sub[0])
		}
	}
	return ""
}

// RegexAlwaysConsumes reports whether every match of expr consumes at least one
// rune (never produces a zero-width match).
func RegexAlwaysConsumes(expr *regexp.Regexp) bool {
	if expr == nil {
		return false
	}
	parsed, err := syntax.Parse(expr.String(), syntax.Perl)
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

// RegexCanResumeOnSuffix reports whether searching expr on a sliced suffix
// buf[pos:] produces identical matches to searching from offset pos in buf.
func RegexCanResumeOnSuffix(expr *regexp.Regexp) bool {
	if !RegexAlwaysConsumes(expr) {
		return false
	}
	parsed, err := syntax.Parse(expr.String(), syntax.Perl)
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

// SimpleFoldKey returns the canonical representative rune for Unicode simple
// case-folding equivalence classes.
func SimpleFoldKey(r rune) rune {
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

// FindAllString finds all non-empty matches of query in value honoring
// MatchCase, Regex, and Unicode WholeWord semantics.
func FindAllString(value, query string, opts Options) ([]Span, error) {
	if query == "" || value == "" {
		return nil, Validate(query, opts)
	}
	re, err := CompileRegexp(query, opts)
	if err != nil || re == nil {
		return nil, err
	}
	if !opts.Regex && opts.WholeWord {
		var spans []Span
		for pos := 0; pos < len(value); {
			loc := re.FindStringIndex(value[pos:])
			if loc == nil {
				break
			}
			start, end := pos+loc[0], pos+loc[1]
			if start == end {
				_, w := utf8.DecodeRuneInString(value[start:])
				pos = start + max(1, w)
				continue
			}
			if !IsWholeWordString(value, start, end) {
				_, w := utf8.DecodeRuneInString(value[start:])
				pos = start + max(1, w)
				continue
			}
			spans = append(spans, Span{Start: start, End: end})
			pos = end
		}
		return spans, nil
	}
	raw := re.FindAllStringIndex(value, -1)
	if len(raw) == 0 {
		return nil, nil
	}
	spans := make([]Span, 0, len(raw))
	for _, loc := range raw {
		start, end := loc[0], loc[1]
		if start == end {
			continue
		}
		if opts.WholeWord && !IsWholeWordString(value, start, end) {
			continue
		}
		spans = append(spans, Span{Start: start, End: end})
	}
	return spans, nil
}
