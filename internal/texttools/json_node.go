package texttools

import (
	"encoding/json"
	"strings"
)

// JSONNodeRemovalRange returns a child container and the separator needed to
// remove it without rewriting the remaining JSON. header is a zero-based line.
func JSONNodeRemovalRange(src string, header int) (start, end int, ok bool) {
	if header < 0 || !json.Valid([]byte(src)) {
		return 0, 0, false
	}
	lineStart := 0
	for range header {
		next := strings.IndexByte(src[lineStart:], '\n')
		if next < 0 {
			return 0, 0, false
		}
		lineStart += next + 1
	}
	lineEnd := len(src)
	if next := strings.IndexByte(src[lineStart:], '\n'); next >= 0 {
		lineEnd = lineStart + next
	}
	skipSpace := func(pos int) int {
		for pos < len(src) && strings.ContainsRune(" \t\r\n", rune(src[pos])) {
			pos++
		}
		return pos
	}
	dec := json.NewDecoder(strings.NewReader(src))
	dec.UseNumber()
	chosen := false
	var visit func(int, bool) bool
	visit = func(memberStart int, child bool) bool {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		delim, container := tok.(json.Delim)
		if !container {
			return false
		}
		open := int(dec.InputOffset()) - 1
		target := !chosen && open >= lineStart && open < lineEnd
		if target {
			chosen = true
			if !child {
				return false
			}
		}
		for dec.More() {
			pos := skipSpace(int(dec.InputOffset()))
			if src[pos] == ',' {
				pos = skipSpace(pos + 1)
			}
			if delim == '{' {
				if _, err := dec.Token(); err != nil {
					return false
				}
			}
			if visit(pos, true) {
				return true
			}
		}
		if _, err := dec.Token(); err != nil {
			return false
		}
		if !target {
			return false
		}
		// Only multiline containers have fold markers; skip inline siblings.
		if int(dec.InputOffset()) <= lineEnd {
			chosen = false
			return false
		}
		start, end = memberStart, int(dec.InputOffset())
		if next := skipSpace(end); next < len(src) && src[next] == ',' {
			end = skipSpace(next + 1)
		} else {
			previous := start - 1
			for previous >= 0 && strings.ContainsRune(" \t\r\n", rune(src[previous])) {
				previous--
			}
			if previous >= 0 && src[previous] == ',' {
				start = previous
			}
		}
		return true
	}
	ok = visit(skipSpace(0), false)
	return start, end, ok
}
