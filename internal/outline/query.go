package outline

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// QueryResult captures the evaluated values for a JSON/YAML path expression.
type QueryResult struct {
	Matches   []any
	Count     int
	Formatted string
}

type pathStep struct {
	recursive bool
	key       string
	wildcard  bool
	hasIndex  bool
	index     int
	hasSlice  bool
	start     int
	hasStart  bool
	end       int
	hasEnd    bool
	union     []int
}

// IsPathQuery reports whether q uses JSONPath / JQ-style path syntax ($... or .key).
func IsPathQuery(q string) bool {
	s := strings.TrimSpace(q)
	return strings.HasPrefix(s, "$") || strings.HasPrefix(s, ".")
}

// Query evaluates a JSONPath / JQ-lite expression against JSON or YAML content.
func Query(src, lang, expr string) (QueryResult, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return QueryResult{}, errors.New("empty path expression")
	}
	steps, err := parsePathExpr(trimmed)
	if err != nil {
		return QueryResult{}, err
	}
	root, err := decodeStructuredValue(src, lang)
	if err != nil {
		return QueryResult{}, err
	}
	matches := evalPathSteps([]any{root}, steps)
	var encoded any
	switch len(matches) {
	case 0:
		encoded = []any{}
	case 1:
		encoded = matches[0]
	default:
		encoded = matches
	}
	raw, err := json.MarshalIndent(encoded, "", "  ")
	if err != nil {
		return QueryResult{}, err
	}
	return QueryResult{
		Matches:   matches,
		Count:     len(matches),
		Formatted: string(raw) + "\n",
	}, nil
}

func decodeStructuredValue(src, lang string) (any, error) {
	mode := strings.ToLower(strings.TrimSpace(lang))
	if mode == ".json" || mode == ".json5" || mode == "json" || mode == "json5" ||
		(strings.HasPrefix(strings.TrimSpace(src), "{") || strings.HasPrefix(strings.TrimSpace(src), "[")) {
		dec := json.NewDecoder(strings.NewReader(src))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err == nil {
			var extra any
			if err := dec.Decode(&extra); errors.Is(err, io.EOF) {
				return v, nil
			}
		}
		if mode == ".json" || mode == "json" {
			return nil, errors.New("invalid JSON document")
		}
	}
	return parseYAMLDocumentValue(src)
}

func parsePathExpr(expr string) ([]pathStep, error) {
	s := strings.TrimSpace(expr)
	if s == "$" || s == "." {
		return nil, nil
	}
	if strings.HasPrefix(s, "$") {
		s = s[1:]
	} else if !strings.HasPrefix(s, ".") && !strings.HasPrefix(s, "[") {
		return nil, fmt.Errorf("expression must start with $ or .: %q", expr)
	}

	var steps []pathStep
	for len(s) > 0 {
		if strings.HasPrefix(s, "..") {
			s = s[2:]
			if len(s) == 0 {
				return nil, errors.New("unexpected trailing '..'")
			}
			if s[0] == '*' {
				steps = append(steps, pathStep{recursive: true, wildcard: true})
				s = s[1:]
				continue
			}
			if s[0] == '[' {
				step, rest, err := parseBracketStep(s)
				if err != nil {
					return nil, err
				}
				step.recursive = true
				steps = append(steps, step)
				s = rest
				continue
			}
			key, rest := readPathIdent(s)
			if key == "" {
				return nil, fmt.Errorf("expected key after '..' near %q", s)
			}
			steps = append(steps, pathStep{recursive: true, key: key})
			s = rest
			continue
		}
		if s[0] == '.' {
			s = s[1:]
			if len(s) == 0 {
				return nil, errors.New("unexpected trailing '.'")
			}
			if s[0] == '*' {
				steps = append(steps, pathStep{wildcard: true})
				s = s[1:]
				continue
			}
			if s[0] == '[' {
				continue
			}
			key, rest := readPathIdent(s)
			if key == "" {
				return nil, fmt.Errorf("expected key near %q", s)
			}
			steps = append(steps, pathStep{key: key})
			s = rest
			continue
		}
		if s[0] == '[' {
			step, rest, err := parseBracketStep(s)
			if err != nil {
				return nil, err
			}
			steps = append(steps, step)
			s = rest
			continue
		}
		return nil, fmt.Errorf("unexpected token near %q", s)
	}
	return steps, nil
}

func readPathIdent(s string) (string, string) {
	i := 0
	for i < len(s) && s[i] != '.' && s[i] != '[' && s[i] != ']' {
		i++
	}
	return strings.TrimSpace(s[:i]), s[i:]
}

func parseBracketStep(s string) (pathStep, string, error) {
	end := strings.IndexByte(s, ']')
	if end < 0 {
		return pathStep{}, "", errors.New("unclosed '[' in path")
	}
	inner := strings.TrimSpace(s[1:end])
	rest := s[end+1:]
	if inner == "" {
		return pathStep{}, "", errors.New("empty '[]' selector")
	}
	if inner == "*" {
		return pathStep{wildcard: true}, rest, nil
	}
	if len(inner) >= 2 && ((inner[0] == '\'' && inner[len(inner)-1] == '\'') || (inner[0] == '"' && inner[len(inner)-1] == '"')) {
		return pathStep{key: inner[1 : len(inner)-1]}, rest, nil
	}
	if strings.Contains(inner, ":") {
		parts := strings.Split(inner, ":")
		if len(parts) != 2 {
			return pathStep{}, "", fmt.Errorf("invalid slice [%s]", inner)
		}
		step := pathStep{hasSlice: true}
		if p := strings.TrimSpace(parts[0]); p != "" {
			v, err := strconv.Atoi(p)
			if err != nil {
				return pathStep{}, "", fmt.Errorf("invalid slice start %q", p)
			}
			step.start, step.hasStart = v, true
		}
		if p := strings.TrimSpace(parts[1]); p != "" {
			v, err := strconv.Atoi(p)
			if err != nil {
				return pathStep{}, "", fmt.Errorf("invalid slice end %q", p)
			}
			step.end, step.hasEnd = v, true
		}
		return step, rest, nil
	}
	if strings.Contains(inner, ",") {
		parts := strings.Split(inner, ",")
		union := make([]int, 0, len(parts))
		for _, p := range parts {
			v, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil {
				return pathStep{}, "", fmt.Errorf("invalid index %q", p)
			}
			union = append(union, v)
		}
		return pathStep{union: union}, rest, nil
	}
	idx, err := strconv.Atoi(inner)
	if err != nil {
		return pathStep{}, "", fmt.Errorf("invalid selector [%s]", inner)
	}
	return pathStep{hasIndex: true, index: idx}, rest, nil
}

func evalPathSteps(current []any, steps []pathStep) []any {
	cur := current
	for _, step := range steps {
		next := make([]any, 0, len(cur))
		for _, node := range cur {
			if step.recursive {
				candidates := collectDescendants(node)
				plain := step
				plain.recursive = false
				for _, cand := range candidates {
					next = append(next, applyStep(cand, plain)...)
				}
			} else {
				next = append(next, applyStep(node, step)...)
			}
		}
		cur = next
	}
	return cur
}

func collectDescendants(node any) []any {
	out := []any{node}
	switch v := node.(type) {
	case map[string]any:
		for _, child := range v {
			out = append(out, collectDescendants(child)...)
		}
	case []any:
		for _, child := range v {
			out = append(out, collectDescendants(child)...)
		}
	}
	return out
}

func applyStep(node any, step pathStep) []any {
	switch v := node.(type) {
	case map[string]any:
		if step.wildcard {
			out := make([]any, 0, len(v))
			for _, val := range v {
				out = append(out, val)
			}
			return out
		}
		if step.key != "" {
			if val, ok := v[step.key]; ok {
				return []any{val}
			}
		}
	case []any:
		if step.wildcard {
			return append([]any(nil), v...)
		}
		if step.hasIndex {
			idx := resolveIndex(step.index, len(v))
			if idx >= 0 && idx < len(v) {
				return []any{v[idx]}
			}
		}
		if step.hasSlice {
			s, e := 0, len(v)
			if step.hasStart {
				s = clampIndex(resolveIndex(step.start, len(v)), len(v))
			}
			if step.hasEnd {
				e = clampIndex(resolveIndex(step.end, len(v)), len(v))
			}
			if s < e {
				return append([]any(nil), v[s:e]...)
			}
		}
		if len(step.union) > 0 {
			out := make([]any, 0, len(step.union))
			for _, raw := range step.union {
				idx := resolveIndex(raw, len(v))
				if idx >= 0 && idx < len(v) {
					out = append(out, v[idx])
				}
			}
			return out
		}
	}
	return nil
}

func resolveIndex(idx, n int) int {
	if idx < 0 {
		return n + idx
	}
	return idx
}

func clampIndex(idx, n int) int {
	if idx < 0 {
		return 0
	}
	if idx > n {
		return n
	}
	return idx
}

type yamlLine struct {
	indent int
	text   string
}

// parseYAMLDocumentValue parses a practical YAML subset into JSON-compatible map/slice/scalar values.
func parseYAMLDocumentValue(src string) (any, error) {
	rawLines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	lines := make([]yamlLine, 0, len(rawLines))
	for _, raw := range rawLines {
		trimmedRight := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(trimmedRight)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}
		indent := 0
		for indent < len(trimmedRight) && trimmedRight[indent] == ' ' {
			indent++
		}
		content := stripYAMLComment(trimmed)
		if content == "" {
			continue
		}
		lines = append(lines, yamlLine{indent: indent, text: content})
	}
	if len(lines) == 0 {
		return map[string]any{}, nil
	}
	val, _, err := parseYAMLBlock(lines, 0, lines[0].indent)
	return val, err
}

func parseYAMLBlock(lines []yamlLine, idx, baseIndent int) (any, int, error) {
	if idx >= len(lines) {
		return nil, idx, nil
	}
	if strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-" {
		var seq []any
		for idx < len(lines) && lines[idx].indent == baseIndent && (strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-") {
			rest := strings.TrimSpace(strings.TrimPrefix(lines[idx].text, "-"))
			if rest == "" {
				idx++
				if idx < len(lines) && lines[idx].indent > baseIndent {
					sub, nextIdx, err := parseYAMLBlock(lines, idx, lines[idx].indent)
					if err != nil {
						return nil, nextIdx, err
					}
					seq = append(seq, sub)
					idx = nextIdx
				} else {
					seq = append(seq, nil)
				}
				continue
			}
			if colon := splitYAMLKeyValue(rest); colon > 0 {
				itemMap := make(map[string]any)
				key := strings.Trim(strings.TrimSpace(rest[:colon]), `"'`)
				valPart := strings.TrimSpace(rest[colon+1:])
				if valPart != "" {
					itemMap[key] = parseYAMLScalar(valPart)
					idx++
				} else {
					idx++
					if idx < len(lines) && lines[idx].indent > baseIndent {
						sub, nextIdx, err := parseYAMLBlock(lines, idx, lines[idx].indent)
						if err != nil {
							return nil, nextIdx, err
						}
						itemMap[key] = sub
						idx = nextIdx
					} else {
						itemMap[key] = nil
					}
				}
				// Merge sibling mapping keys indented under the "- " item.
				itemIndent := baseIndent + 2
				for idx < len(lines) && lines[idx].indent >= itemIndent && !strings.HasPrefix(lines[idx].text, "- ") {
					subMapRaw, nextIdx, err := parseYAMLBlock(lines, idx, lines[idx].indent)
					if err != nil {
						return nil, nextIdx, err
					}
					if m, ok := subMapRaw.(map[string]any); ok {
						for mk, mv := range m {
							itemMap[mk] = mv
						}
					}
					idx = nextIdx
				}
				seq = append(seq, itemMap)
				continue
			}
			seq = append(seq, parseYAMLScalar(rest))
			idx++
		}
		return seq, idx, nil
	}

	m := make(map[string]any)
	for idx < len(lines) && lines[idx].indent == baseIndent {
		if strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-" {
			break
		}
		colon := splitYAMLKeyValue(lines[idx].text)
		if colon <= 0 {
			idx++
			continue
		}
		key := strings.Trim(strings.TrimSpace(lines[idx].text[:colon]), `"'`)
		valPart := strings.TrimSpace(lines[idx].text[colon+1:])
		idx++
		if valPart != "" {
			m[key] = parseYAMLScalar(valPart)
			continue
		}
		if idx < len(lines) && (lines[idx].indent > baseIndent || (lines[idx].indent == baseIndent && (strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-"))) {
			sub, nextIdx, err := parseYAMLBlock(lines, idx, lines[idx].indent)
			if err != nil {
				return nil, nextIdx, err
			}
			m[key] = sub
			idx = nextIdx
		} else {
			m[key] = nil
		}
	}
	return m, idx, nil
}

func splitYAMLKeyValue(line string) int {
	inSingle, inDouble := false, false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == ':' && !inSingle && !inDouble {
			if i+1 == len(line) || line[i+1] == ' ' || line[i+1] == '\t' {
				return i
			}
		}
	}
	return -1
}

func parseYAMLScalar(raw string) any {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	switch strings.ToLower(s) {
	case "true", "yes":
		return true
	case "false", "no":
		return false
	case "null", "~":
		return nil
	}
	if iv, err := strconv.ParseInt(s, 10, 64); err == nil {
		return iv
	}
	if fv, err := strconv.ParseFloat(s, 64); err == nil {
		return fv
	}
	if strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err == nil {
			return v
		}
	}
	return s
}
