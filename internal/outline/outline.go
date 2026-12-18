package outline

import (
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const maxOutlineNodes = 5000

// Node describes one structural item in a JSON or XML document outline.
type Node struct {
	Label     string
	Kind      string
	Path      string
	Line      int
	Offset    int
	EndOffset int
	Depth     int
	Children  []Node
}

// CountStats returns total node count and maximum 1-based tree depth.
func CountStats(nodes []Node) (total, maxDepth int) {
	var walk func(items []Node, depth int)
	walk = func(items []Node, depth int) {
		for _, n := range items {
			total++
			if depth > maxDepth {
				maxDepth = depth
			}
			if len(n.Children) > 0 {
				walk(n.Children, depth+1)
			}
		}
	}
	walk(nodes, 1)
	return total, maxDepth
}

// ExpandMap sets every container path in nodes to expanded (true) or collapsed (false).
func ExpandMap(nodes []Node, expanded bool) map[string]bool {
	out := make(map[string]bool)
	var walk func(items []Node)
	walk = func(items []Node) {
		for _, n := range items {
			if len(n.Children) > 0 {
				out[n.Path] = expanded
				walk(n.Children)
			}
		}
	}
	walk(nodes)
	return out
}

// ExtractSubtree returns the source slice covered by node when valid bounds exist.
func ExtractSubtree(src string, node Node) string {
	if node.Offset < 0 || node.Offset >= len(src) {
		return ""
	}
	end := node.EndOffset
	if end <= node.Offset || end > len(src) {
		end = len(src)
	}
	return strings.TrimSpace(src[node.Offset:end])
}

// FlatNode is a visible flattened row derived from hierarchical outline nodes.
type FlatNode struct {
	Node        Node
	HasChildren bool
	Expanded    bool
}

// Supports reports whether the mode or content is supported by the structural outline.
func Supports(mode, src string) bool {
	lower := strings.ToLower(strings.TrimSpace(mode))
	switch lower {
	case ".json", ".json5", ".jsonc", ".xml", ".xhtml", ".svg", ".plist", ".csproj", ".config", ".yaml", ".yml", ".md", ".markdown":
		return true
	}
	trimmed := strings.TrimSpace(src)
	return strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "<")
}

// Parse builds a structural tree outline with JSONPath/XPath/Heading paths and 1-based line numbers.
func Parse(mode, src string) ([]Node, error) {
	lower := strings.ToLower(strings.TrimSpace(mode))
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return nil, nil
	}
	switch lower {
	case ".json", ".json5", ".jsonc":
		return parseJSONOutline(src)
	case ".yaml", ".yml":
		return parseYAMLOutline(src)
	case ".xml", ".xhtml", ".svg", ".plist", ".csproj", ".config":
		return parseXMLOutline(src)
	case ".md", ".markdown":
		return parseMarkdownOutline(src), nil
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return parseJSONOutline(src)
	}
	if strings.HasPrefix(trimmed, "<") {
		return parseXMLOutline(src)
	}
	return nil, nil
}

func parseMarkdownFence(trimmed string) (ch byte, n int, rest string, ok bool) {
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	ch = trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	return ch, n, strings.TrimSpace(trimmed[n:]), true
}

func parseMarkdownOutline(src string) []Node {
	var roots []Node
	type stackItem struct {
		level int
		path  []int
	}
	var stack []stackItem
	getSlice := func(path []int) *[]Node {
		cur := &roots
		for _, idx := range path {
			cur = &(*cur)[idx].Children
		}
		return cur
	}
	getNode := func(path []int) *Node {
		cur := &roots
		var node *Node
		for _, idx := range path {
			node = &(*cur)[idx]
			cur = &node.Children
		}
		return node
	}
	inFence := false
	var fenceChar byte
	fenceLen := 0
	nodeCount := 0
	offset := 0
	lineNo := 0
	for offset <= len(src) {
		lineNo++
		end := strings.IndexByte(src[offset:], '\n')
		var raw string
		nextOffset := len(src) + 1
		if end >= 0 {
			raw = src[offset : offset+end]
			nextOffset = offset + end + 1
		} else {
			raw = src[offset:]
		}
		trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if ch, n, rest, ok := parseMarkdownFence(trimmed); ok {
			if !inFence {
				if ch == '~' || !strings.ContainsRune(rest, '`') {
					inFence = true
					fenceChar = ch
					fenceLen = n
				}
			} else if ch == fenceChar && n >= fenceLen && rest == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
		} else if !inFence && strings.HasPrefix(trimmed, "#") {
			level := 0
			for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
				level++
			}
			if level > 0 && (level == len(trimmed) || trimmed[level] == ' ' || trimmed[level] == '\t') {
				title := strings.TrimSpace(strings.TrimRight(trimmed[level:], "# \t"))
				if title != "" {
					for len(stack) > 0 && stack[len(stack)-1].level >= level {
						closed := stack[len(stack)-1]
						stack = stack[:len(stack)-1]
						if n := getNode(closed.path); n != nil {
							n.EndOffset = offset
						}
					}
					if nodeCount >= maxOutlineNodes {
						break
					}
					var parentPath []int
					if len(stack) > 0 {
						parentPath = stack[len(stack)-1].path
					}
					target := getSlice(parentPath)
					idx := len(*target)
					nodePath := fmt.Sprintf("H%d:%d:%s", level, lineNo, title)
					*target = append(*target, Node{
						Label:     fmt.Sprintf("%s %s", strings.Repeat("#", level), title),
						Kind:      fmt.Sprintf("h%d", level),
						Path:      nodePath,
						Line:      lineNo,
						Offset:    offset,
						EndOffset: len(src),
						Depth:     len(parentPath),
					})
					nodeCount++
					newPath := append(append([]int(nil), parentPath...), idx)
					stack = append(stack, stackItem{level: level, path: newPath})
				}
			}
		}
		if end < 0 {
			break
		}
		offset = nextOffset
	}
	return roots
}

// Flatten turns hierarchical nodes into a filtered display slice.
// When query is non-empty, matching nodes and their ancestors are automatically expanded.
func Flatten(nodes []Node, expanded map[string]bool, query string) []FlatNode {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []FlatNode
	var walk func(items []Node) bool
	walk = func(items []Node) bool {
		anyMatched := false
		for _, n := range items {
			hasKids := len(n.Children) > 0
			selfMatches := q == "" || strings.Contains(strings.ToLower(n.Label), q) || strings.Contains(strings.ToLower(n.Path), q)
			var childRows []FlatNode
			var childMatched bool
			if hasKids {
				before := len(out)
				_ = before
				sub, ok := flattenSubtree(n.Children, expanded, q)
				childRows = sub
				childMatched = ok
			}
			if q != "" && !selfMatches && !childMatched {
				continue
			}
			anyMatched = true
			isExp := false
			if hasKids {
				if q != "" {
					isExp = true
				} else if exp, ok := expanded[n.Path]; ok {
					isExp = exp
				} else {
					isExp = n.Depth < 1
				}
			}
			out = append(out, FlatNode{Node: n, HasChildren: hasKids, Expanded: isExp})
			if hasKids && isExp {
				out = append(out, childRows...)
			}
		}
		return anyMatched
	}
	walk(nodes)
	return out
}

func flattenSubtree(items []Node, expanded map[string]bool, q string) ([]FlatNode, bool) {
	var out []FlatNode
	anyMatched := false
	for _, n := range items {
		hasKids := len(n.Children) > 0
		selfMatches := q == "" || strings.Contains(strings.ToLower(n.Label), q) || strings.Contains(strings.ToLower(n.Path), q)
		var childRows []FlatNode
		var childMatched bool
		if hasKids {
			childRows, childMatched = flattenSubtree(n.Children, expanded, q)
		}
		if q != "" && !selfMatches && !childMatched {
			continue
		}
		anyMatched = true
		isExp := false
		if hasKids {
			if q != "" {
				isExp = true
			} else if exp, ok := expanded[n.Path]; ok {
				isExp = exp
			} else {
				isExp = n.Depth < 1
			}
		}
		out = append(out, FlatNode{Node: n, HasChildren: hasKids, Expanded: isExp})
		if hasKids && isExp {
			out = append(out, childRows...)
		}
	}
	return out, anyMatched
}

type jsonParser struct {
	src   string
	pos   int
	line  int
	count int
}

func parseJSONOutline(src string) ([]Node, error) {
	p := &jsonParser{src: src, line: 1}
	p.skipWS()
	if p.pos >= len(p.src) {
		return nil, nil
	}
	root, ok, err := p.parseValue("$", "$", 0)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return []Node{root}, nil
}

func (p *jsonParser) skipWS() {
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == '\n' {
			p.line++
			p.pos++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			p.pos++
			continue
		}
		break
	}
}

func (p *jsonParser) parseString() (string, int, int, error) {
	if p.pos >= len(p.src) || p.src[p.pos] != '"' {
		return "", p.pos, p.line, fmt.Errorf("line %d: expected string", p.line)
	}
	startPos, startLine := p.pos, p.line
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == '"' {
			p.pos++
			return b.String(), startPos, startLine, nil
		}
		if ch == '\\' {
			p.pos++
			if p.pos >= len(p.src) {
				break
			}
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case '"', '\\', '/':
				b.WriteByte(esc)
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				if p.pos+4 <= len(p.src) {
					if v, err := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 32); err == nil {
						b.WriteRune(rune(v))
						p.pos += 4
					}
				}
			default:
				b.WriteByte(esc)
			}
			continue
		}
		if ch == '\n' {
			p.line++
		}
		b.WriteByte(ch)
		p.pos++
	}
	return b.String(), startPos, startLine, fmt.Errorf("line %d: unterminated string", startLine)
}

func jsonChildPath(parent, key string) string {
	simple := key != ""
	for _, r := range key {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$') {
			simple = false
			break
		}
	}
	if simple {
		return parent + "." + key
	}
	escaped := strings.ReplaceAll(key, `'`, `\'`)
	return parent + `['` + escaped + `']`
}

func (p *jsonParser) parseValue(label, path string, depth int) (Node, bool, error) {
	p.skipWS()
	if p.pos >= len(p.src) {
		return Node{}, false, fmt.Errorf("line %d: unexpected EOF", p.line)
	}
	startOffset, startLine := p.pos, p.line
	ch := p.src[p.pos]
	switch ch {
	case '{':
		p.pos++
		p.count++
		node := Node{Label: label + " {}", Kind: "object", Path: path, Line: startLine, Offset: startOffset, Depth: depth}
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			return node, true, nil
		}
		for p.pos < len(p.src) {
			p.skipWS()
			if p.count >= maxOutlineNodes {
				return node, true, nil
			}
			key, kOff, kLine, err := p.parseString()
			if err != nil {
				return node, true, err
			}
			p.skipWS()
			if p.pos >= len(p.src) || p.src[p.pos] != ':' {
				return node, true, fmt.Errorf("line %d: expected ':'", p.line)
			}
			p.pos++
			child, ok, err := p.parseValue(key, jsonChildPath(path, key), depth+1)
			if ok {
				child.Offset = kOff
				child.Line = kLine
				node.Children = append(node.Children, child)
			}
			if err != nil {
				return node, true, err
			}
			p.skipWS()
			if p.pos < len(p.src) && p.src[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.pos < len(p.src) && p.src[p.pos] == '}' {
				p.pos++
				node.EndOffset = p.pos
				node.Label = fmt.Sprintf("%s {%d}", label, len(node.Children))
				return node, true, nil
			}
			return node, true, fmt.Errorf("line %d: expected ',' or '}'", p.line)
		}
		return node, true, nil
	case '[':
		p.pos++
		p.count++
		node := Node{Label: label + " []", Kind: "array", Path: path, Line: startLine, Offset: startOffset, Depth: depth}
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == ']' {
			p.pos++
			return node, true, nil
		}
		for idx := 0; p.pos < len(p.src); idx++ {
			p.skipWS()
			if p.count >= maxOutlineNodes {
				return node, true, nil
			}
			itemLabel := "[" + strconv.Itoa(idx) + "]"
			child, ok, err := p.parseValue(itemLabel, path+itemLabel, depth+1)
			if ok {
				node.Children = append(node.Children, child)
			}
			if err != nil {
				return node, true, err
			}
			p.skipWS()
			if p.pos < len(p.src) && p.src[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.pos < len(p.src) && p.src[p.pos] == ']' {
				p.pos++
				node.EndOffset = p.pos
				node.Label = fmt.Sprintf("%s [%d]", label, len(node.Children))
				return node, true, nil
			}
			return node, true, fmt.Errorf("line %d: expected ',' or ']'", p.line)
		}
		return node, true, nil
	case '"':
		s, _, _, err := p.parseString()
		if err != nil {
			return Node{}, false, err
		}
		p.count++
		preview := s
		if len(preview) > 36 {
			preview = preview[:36] + "…"
		}
		return Node{Label: fmt.Sprintf("%s: %q", label, preview), Kind: "string", Path: path, Line: startLine, Offset: startOffset, EndOffset: p.pos, Depth: depth}, true, nil
	default:
		valStart := p.pos
		for p.pos < len(p.src) {
			c := p.src[p.pos]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				break
			}
			p.pos++
		}
		raw := p.src[valStart:p.pos]
		if raw == "" {
			return Node{}, false, fmt.Errorf("line %d: unexpected character %q", startLine, p.src[p.pos])
		}
		p.count++
		kind := "number"
		if raw == "true" || raw == "false" {
			kind = "boolean"
		} else if raw == "null" {
			kind = "null"
		}
		return Node{Label: label + ": " + raw, Kind: kind, Path: path, Line: startLine, Offset: startOffset, EndOffset: p.pos, Depth: depth}, true, nil
	}
}

func computeLineStarts(src string) []int {
	starts := []int{0}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func lineForOffset(starts []int, off int) (line int, lineOffset int) {
	if off < 0 {
		off = 0
	}
	idx := sort.SearchInts(starts, off+1) - 1
	if idx < 0 {
		idx = 0
	}
	return idx + 1, starts[idx]
}

func parseXMLOutline(src string) ([]Node, error) {
	starts := computeLineStarts(src)
	dec := xml.NewDecoder(strings.NewReader(src))
	dec.Strict = false
	type stackFrame struct {
		node        Node
		childCounts map[string]int
	}
	var stack []stackFrame
	var roots []Node
	count := 0

	for count < maxOutlineNodes {
		offBefore := int(dec.InputOffset())
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(roots) > 0 || len(stack) > 0 {
				break
			}
			return nil, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			count++
			tagPos := offBefore
			if rel := strings.IndexByte(src[offBefore:], '<'); rel >= 0 {
				tagPos = offBefore + rel
			}
			line, _ := lineForOffset(starts, tagPos)
			name := el.Name.Local
			var path string
			if len(stack) == 0 {
				path = "/" + name
			} else {
				top := &stack[len(stack)-1]
				if top.childCounts == nil {
					top.childCounts = make(map[string]int)
				}
				top.childCounts[name]++
				path = fmt.Sprintf("%s/%s[%d]", top.node.Path, name, top.childCounts[name])
			}
			label := "<" + name + ">"
			if len(el.Attr) > 0 {
				for _, attr := range el.Attr {
					if attr.Name.Local == "id" || attr.Name.Local == "name" {
						label = fmt.Sprintf("<%s %s=%q>", name, attr.Name.Local, attr.Value)
						break
					}
				}
			}
			stack = append(stack, stackFrame{
				node: Node{
					Label:  label,
					Kind:   "element",
					Path:   path,
					Line:   line,
					Offset: tagPos,
					Depth:  len(stack),
				},
			})
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			done := stack[len(stack)-1].node
			done.EndOffset = int(dec.InputOffset())
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				roots = append(roots, done)
			} else {
				parent := &stack[len(stack)-1].node
				parent.Children = append(parent.Children, done)
			}
		}
	}
	for len(stack) > 0 {
		done := stack[len(stack)-1].node
		stack = stack[:len(stack)-1]
		if len(stack) == 0 {
			roots = append(roots, done)
		} else {
			parent := &stack[len(stack)-1].node
			parent.Children = append(parent.Children, done)
		}
	}
	return roots, nil
}
