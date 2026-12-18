package csvtable

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrNDJSONReadOnlyLine  = errors.New("NDJSON row is not a valid JSON object")
	ErrNDJSONDuplicateKeys = errors.New("NDJSON row contains duplicate keys; refusing ambiguous edit")
	ErrNDJSONRowOutOfRange = errors.New("NDJSON row out of range")
)

type jsonObjectProp struct {
	key      string
	keyStart int
	keyEnd   int
	valStart int
	valEnd   int
	valRaw   string
	valKind  byte // '"', 'n' (number), 'b' (bool), '0' (null), '{', '['
}

// UpdateNDJSONLine updates a single field on the targetRow-th (0-based) non-empty
// JSON object line of src while preserving raw key order, untouched fields, extra keys,
// whitespace, and original LF/CRLF line endings. Rejects non-object, corrupt, or
// duplicate-key lines with an explicit error and validates json.Valid on the result.
func UpdateNDJSONLine(src string, targetRow int, key, newValue string) (string, error) {
	if targetRow < 0 || key == "" {
		return "", ErrNDJSONRowOutOfRange
	}
	pos := 0
	rowIdx := 0
	for pos <= len(src) {
		lineEnd := len(src)
		nlLen := 0
		if idx := strings.IndexByte(src[pos:], '\n'); idx >= 0 {
			lineEnd = pos + idx
			nlLen = 1
		}
		rawLine := src[pos:lineEnd]
		hasCR := strings.HasSuffix(rawLine, "\r")
		body := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimSpace(body)
		if trimmed != "" {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && obj != nil {
				if rowIdx == targetRow {
					updatedBody, err := patchJSONObjectLine(body, key, newValue)
					if err != nil {
						return "", err
					}
					if !json.Valid([]byte(strings.TrimSpace(updatedBody))) {
						return "", ErrNDJSONReadOnlyLine
					}
					if hasCR {
						updatedBody += "\r"
					}
					return src[:pos] + updatedBody + src[lineEnd:], nil
				}
				rowIdx++
			}
		}
		if nlLen == 0 {
			break
		}
		pos = lineEnd + nlLen
	}
	return "", ErrNDJSONRowOutOfRange
}

func patchJSONObjectLine(line, key, newValue string) (string, error) {
	openIdx := strings.IndexByte(line, '{')
	closeIdx := strings.LastIndexByte(line, '}')
	if openIdx < 0 || closeIdx <= openIdx || !json.Valid([]byte(strings.TrimSpace(line))) {
		return "", ErrNDJSONReadOnlyLine
	}
	props, err := scanTopLevelObjectProps(line, openIdx, closeIdx)
	if err != nil {
		return "", err
	}
	seen := make(map[string]bool, len(props))
	targetIdx := -1
	for i, p := range props {
		if seen[p.key] {
			return "", ErrNDJSONDuplicateKeys
		}
		seen[p.key] = true
		if p.key == key {
			targetIdx = i
		}
	}
	if targetIdx >= 0 {
		p := props[targetIdx]
		encoded := encodeReplacementJSONValue(p.valKind, newValue)
		return line[:p.valStart] + encoded + line[p.valEnd:], nil
	}
	// Key absent on this row: append before closing brace, preserving raw formatting of existing keys.
	keyBytes, err := json.Marshal(key)
	if err != nil {
		return "", err
	}
	valEncoded := encodeReplacementJSONValue(0, newValue)
	sep := ""
	if len(props) > 0 {
		sep = ","
	}
	return line[:closeIdx] + sep + string(keyBytes) + ":" + valEncoded + line[closeIdx:], nil
}

func encodeReplacementJSONValue(origKind byte, newValue string) string {
	trimmed := strings.TrimSpace(newValue)
	switch origKind {
	case '"':
		b, _ := json.Marshal(newValue)
		return string(b)
	case 'n':
		if trimmed == "null" {
			return "null"
		}
		if isValidJSONNumber(trimmed) {
			return trimmed
		}
		b, _ := json.Marshal(newValue)
		return string(b)
	case 'b':
		if trimmed == "true" || trimmed == "false" || trimmed == "null" {
			return trimmed
		}
		b, _ := json.Marshal(newValue)
		return string(b)
	case '{', '[':
		if len(trimmed) >= 2 && (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid([]byte(trimmed)) {
			return trimmed
		}
		b, _ := json.Marshal(newValue)
		return string(b)
	case '0':
		if trimmed == "" || trimmed == "null" {
			return "null"
		}
		if trimmed == "true" || trimmed == "false" {
			return trimmed
		}
		if isValidJSONNumber(trimmed) {
			return trimmed
		}
		b, _ := json.Marshal(newValue)
		return string(b)
	default:
		if trimmed == "null" || trimmed == "true" || trimmed == "false" {
			return trimmed
		}
		if isValidJSONNumber(trimmed) {
			return trimmed
		}
		b, _ := json.Marshal(newValue)
		return string(b)
	}
}

// isValidJSONNumber validates RFC 8259 JSON number grammar without requiring
// the magnitude to fit in float64 (so values like 1e400 stay numeric).
func isValidJSONNumber(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '-' {
		i++
		if i >= len(s) {
			return false
		}
	}
	if s[i] == '0' {
		i++
	} else if s[i] >= '1' && s[i] <= '9' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	} else {
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s)
}

func scanTopLevelObjectProps(s string, openIdx, closeIdx int) ([]jsonObjectProp, error) {
	var props []jsonObjectProp
	i := openIdx + 1
	skipWS := func() {
		for i < closeIdx && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
			i++
		}
	}
	skipString := func() (int, int, error) {
		if i >= closeIdx || s[i] != '"' {
			return 0, 0, ErrNDJSONReadOnlyLine
		}
		start := i
		i++
		for i < closeIdx {
			if s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == '"' {
				i++
				return start, i, nil
			}
			i++
		}
		return 0, 0, ErrNDJSONReadOnlyLine
	}
	skipValue := func() (int, int, byte, error) {
		skipWS()
		if i >= closeIdx {
			return 0, 0, 0, ErrNDJSONReadOnlyLine
		}
		start := i
		switch s[i] {
		case '"':
			_, end, err := skipString()
			return start, end, '"', err
		case '{', '[':
			kind := s[i]
			depth := 0
			for i < closeIdx {
				switch s[i] {
				case '"':
					if _, _, err := skipString(); err != nil {
						return 0, 0, 0, err
					}
					continue
				case '{', '[':
					depth++
				case '}', ']':
					depth--
					if depth == 0 {
						i++
						return start, i, kind, nil
					}
				}
				i++
			}
			return 0, 0, 0, ErrNDJSONReadOnlyLine
		default:
			for i < closeIdx && s[i] != ',' && s[i] != '}' && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' {
				i++
			}
			raw := s[start:i]
			var kind byte = 'n'
			switch {
			case raw == "true" || raw == "false":
				kind = 'b'
			case raw == "null":
				kind = '0'
			}
			return start, i, kind, nil
		}
	}

	skipWS()
	for i < closeIdx {
		kStart, kEnd, err := skipString()
		if err != nil {
			return nil, err
		}
		var keyStr string
		if err := json.Unmarshal([]byte(s[kStart:kEnd]), &keyStr); err != nil {
			return nil, fmt.Errorf("invalid key: %w", err)
		}
		skipWS()
		if i >= closeIdx || s[i] != ':' {
			return nil, ErrNDJSONReadOnlyLine
		}
		i++
		vStart, vEnd, vKind, err := skipValue()
		if err != nil {
			return nil, err
		}
		props = append(props, jsonObjectProp{
			key:      keyStr,
			keyStart: kStart,
			keyEnd:   kEnd,
			valStart: vStart,
			valEnd:   vEnd,
			valRaw:   s[vStart:vEnd],
			valKind:  vKind,
		})
		skipWS()
		if i < closeIdx {
			if s[i] == ',' {
				i++
				skipWS()
				continue
			}
			return nil, ErrNDJSONReadOnlyLine
		}
	}
	return props, nil
}
