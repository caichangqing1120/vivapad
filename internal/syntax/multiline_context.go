package syntax

import (
	"path/filepath"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/vivaui/viva/components"
)

func resolveModernLexer(mode string) chroma.Lexer {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ".tsx":
		if l := lexers.Get("TSX"); l != nil {
			return l
		}
		return lexers.Get("TypeScript")
	case ".jsx":
		if l := lexers.Get("JSX"); l != nil {
			return l
		}
		return lexers.Get("JavaScript")
	case ".kt", ".kts":
		return lexers.Get("Kotlin")
	case ".vue":
		if l := lexers.Get("Vue"); l != nil {
			return l
		}
		return lexers.Get("HTML")
	case ".dockerfile":
		return lexers.Get("Docker")
	case ".proto":
		return lexers.Get("Protocol Buffer")
	case ".tf", ".hcl":
		if l := lexers.Get("Terraform"); l != nil {
			return l
		}
		return lexers.Get("HCL")
	case ".graphql", ".gql":
		return lexers.Get("GraphQL")
	case ".nginx":
		return lexers.Get("Nginx configuration file")
	case ".scss":
		return lexers.Get("SCSS")
	case ".less":
		return lexers.Get("LessCss")
	case ".dart":
		return lexers.Get("Dart")
	case ".scala":
		return lexers.Get("Scala")
	case ".zig":
		return lexers.Get("Zig")
	}
	return nil
}

type multilineKind uint8

const (
	mlNone multilineKind = iota
	mlBlockComment
	mlBacktick
	mlTripleDouble
	mlTripleSingle
	mlSQLSingle
	mlHTMLComment
	mlHTMLScript
	mlHTMLScriptTS
	mlHTMLStyle
	mlMarkdownFence
)

type multilineState struct {
	kind      multilineKind
	fenceChar byte
	fenceLen  uint8
	innerMode string
}

// MultilineHighlighter maintains lazy per-line lexical state across multi-line
// comments, template literals, docstrings, HTML script/style blocks, and
// Markdown fenced code blocks while styling only visible viewport lines.
type MultilineHighlighter struct {
	mode string
	*lineHighlighter[multilineState]
}

// SupportsMultilineContext reports whether mode benefits from stateful
// cross-line lexical highlighting (excluding modes that already have bespoke
// Scintilla-compatible highlighters like .go and .json5).
func SupportsMultilineContext(mode string) bool {
	switch normalizeModeKey(mode) {
	case ".js", ".mjs", ".cjs", ".jsx",
		".ts", ".mts", ".cts", ".tsx",
		".py", ".pyw",
		".sql", ".tsql",
		".java", ".kt", ".kts", ".scala", ".dart",
		".rs", ".c", ".cpp", ".cc", ".cxx", ".h", ".hpp", ".cs", ".swift", ".m",
		".css", ".scss", ".less", ".php",
		".proto", ".tf", ".hcl", ".toml",
		".html", ".htm", ".xml", ".svg", ".vue",
		".md", ".markdown":
		return true
	}
	return false
}

// NewMultilineHighlighter creates a stateful per-document multiline highlighter
// backed by shared Chroma token caches.
func NewMultilineHighlighter(mode string, shared *Highlighter) *MultilineHighlighter {
	norm := normalizeModeKey(mode)
	scan := makeMultilineScanner(norm)
	h := newLineHighlighter(scan)
	h.paint = func(_ string, index int, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
		if len(line) > components.CodeEditorMaxHighlightedLine {
			return dst
		}
		state, ok := h.stateAt(index)
		if !ok {
			return shared.Highlight(norm, line, dst)
		}
		_, out := paintMultilineLine(norm, scan, shared, state, line, dst)
		return out
	}
	return &MultilineHighlighter{mode: norm, lineHighlighter: h}
}

// paintMultilineLine advances the cross-line state through line and paints line
// from state, matching the visible viewport highlighter exactly.
func paintMultilineLine(norm string, scan scanLine[multilineState], shared *Highlighter, state multilineState, line string, dst []components.CodeEditorRun) (multilineState, []components.CodeEditorRun) {
	next := scan(line, state, nil)
	if len(line) > components.CodeEditorMaxHighlightedLine {
		return next, dst
	}
	switch norm {
	case ".md", ".markdown":
		if state.kind == mlMarkdownFence && next.kind == mlMarkdownFence {
			if state.innerMode != "" {
				return next, shared.Highlight(state.innerMode, line, dst)
			}
			if len(line) > 0 {
				if col, ok := tokenColor(chroma.LiteralString); ok {
					dst = append(dst, components.CodeEditorRun{Start: 0, End: len(line), Color: col})
				}
			}
			return next, dst
		}
		return next, shared.Highlight(".md", line, dst)
	case ".html", ".htm", ".vue":
		if state.kind == mlHTMLScript && next.kind == mlHTMLScript {
			return next, shared.Highlight(".js", line, dst)
		}
		if state.kind == mlHTMLScriptTS && next.kind == mlHTMLScriptTS {
			return next, shared.Highlight(".ts", line, dst)
		}
		if state.kind == mlHTMLStyle && next.kind == mlHTMLStyle {
			return next, shared.Highlight(".css", line, dst)
		}
	}
	prefix := stateOpenPrefix(state)
	suffix := stateCloseSuffix(next)
	return next, shared.highlightContext(norm, line, prefix, suffix, dst)
}

// Mode returns the normalized mode bound to this highlighter.
func (m *MultilineHighlighter) Mode() string {
	if m == nil {
		return ""
	}
	return m.mode
}

func stateOpenPrefix(s multilineState) string {
	switch s.kind {
	case mlBlockComment:
		return "/* "
	case mlBacktick:
		return "`"
	case mlTripleDouble:
		return `"""`
	case mlTripleSingle:
		return `'''`
	case mlSQLSingle:
		return "'"
	case mlHTMLComment:
		return "<!-- "
	}
	return ""
}

func stateCloseSuffix(s multilineState) string {
	switch s.kind {
	case mlBlockComment:
		return " */"
	case mlBacktick:
		return "`"
	case mlTripleDouble:
		return `"""`
	case mlTripleSingle:
		return `'''`
	case mlSQLSingle:
		return "'"
	case mlHTMLComment:
		return " -->"
	}
	return ""
}

func normalizeModeKey(mode string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case ".mjs", ".cjs":
		return ".js"
	case ".mts", ".cts":
		return ".ts"
	case ".pyw":
		return ".py"
	case ".cc", ".cxx", ".hpp":
		return ".cpp"
	case ".htm":
		return ".html"
	case ".kts":
		return ".kt"
	case ".hcl":
		return ".tf"
	case ".markdown":
		return ".md"
	}
	return m
}

// InferModeFromFilename resolves syntax modes for extensionless filenames and
// modern web/cloud extensions without mutating the frozen legacy catalog.
func InferModeFromFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." {
		return ""
	}
	lowerBase := strings.ToLower(base)
	switch {
	case lowerBase == "dockerfile" || lowerBase == "containerfile" || strings.HasPrefix(lowerBase, "dockerfile."):
		return ".dockerfile"
	case lowerBase == "makefile" || lowerBase == "gnumakefile" || lowerBase == "justfile":
		return ".mk"
	case lowerBase == "cmakelists.txt":
		return ".cmake"
	case lowerBase == "nginx.conf":
		return ".nginx"
	case lowerBase == ".env" || strings.HasPrefix(lowerBase, ".env."):
		return ".ini"
	case lowerBase == ".gitignore" || lowerBase == ".dockerignore":
		return ".ini"
	}
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".jsonl", ".ndjson":
		return ".json"
	case ".jsonc":
		return ".json5"
	case ".yml":
		return ".yaml"
	case ".mjs", ".cjs":
		return ".js"
	case ".mts", ".cts":
		return ".ts"
	case ".kts":
		return ".kt"
	case ".hcl":
		return ".tf"
	case ".gql":
		return ".graphql"
	case ".htm":
		return ".html"
	case ".markdown":
		return ".md"
	}
	return ext
}

// ModernModeDisplayLabel returns human-readable labels for modern syntax modes
// outside the legacy Notepad++ catalog.
func ModernModeDisplayLabel(mode string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ".tsx":
		return "TypeScript JSX (TSX)", true
	case ".jsx":
		return "JavaScript JSX", true
	case ".kt", ".kts":
		return "Kotlin", true
	case ".vue":
		return "Vue", true
	case ".dockerfile":
		return "Dockerfile", true
	case ".proto":
		return "Protocol Buffers", true
	case ".tf", ".hcl":
		return "Terraform / HCL", true
	case ".graphql", ".gql":
		return "GraphQL", true
	case ".nginx":
		return "Nginx", true
	case ".scss":
		return "SCSS", true
	case ".less":
		return "Less", true
	case ".dart":
		return "Dart", true
	case ".scala":
		return "Scala", true
	case ".zig":
		return "Zig", true
	}
	return "", false
}

// NormalizeFenceLanguage maps Markdown code-fence info strings to syntax modes.
func NormalizeFenceLanguage(info string) string {
	fields := strings.Fields(strings.TrimSpace(info))
	if len(fields) == 0 {
		return ""
	}
	tag := strings.ToLower(strings.Trim(fields[0], "{}"))
	switch tag {
	case "go", "golang":
		return ".go"
	case "js", "javascript", "node", "mjs", "cjs":
		return ".js"
	case "jsx":
		return ".jsx"
	case "ts", "typescript":
		return ".ts"
	case "tsx":
		return ".tsx"
	case "py", "python", "python3":
		return ".py"
	case "json":
		return ".json"
	case "json5", "jsonc":
		return ".json5"
	case "sql", "mysql", "postgres", "postgresql", "sqlite":
		return ".sql"
	case "sh", "bash", "zsh", "shell", "console":
		return ".sh"
	case "yaml", "yml":
		return ".yaml"
	case "toml":
		return ".toml"
	case "xml", "svg":
		return ".xml"
	case "html", "htm":
		return ".html"
	case "vue":
		return ".vue"
	case "css":
		return ".css"
	case "scss":
		return ".scss"
	case "rs", "rust":
		return ".rs"
	case "java":
		return ".java"
	case "kt", "kotlin":
		return ".kt"
	case "c":
		return ".c"
	case "cpp", "c++", "cc", "cxx":
		return ".cpp"
	case "cs", "csharp", "c#":
		return ".cs"
	case "swift":
		return ".swift"
	case "rb", "ruby":
		return ".rb"
	case "php":
		return ".php"
	case "lua":
		return ".lua"
	case "ps1", "pwsh", "powershell":
		return ".ps1"
	case "diff", "patch":
		return ".diff"
	case "dockerfile", "docker":
		return ".dockerfile"
	case "proto", "protobuf":
		return ".proto"
	case "tf", "hcl", "terraform":
		return ".tf"
	case "graphql", "gql":
		return ".graphql"
	case "ini", "conf":
		return ".ini"
	case "makefile", "make":
		return ".mk"
	case "md", "markdown":
		return ".md"
	}
	return ""
}

func makeMultilineScanner(norm string) scanLine[multilineState] {
	switch norm {
	case ".py", ".toml":
		return scanPythonOrTOMLLine
	case ".sql", ".tsql":
		return scanSQLLine
	case ".html", ".xml", ".svg", ".vue":
		allowEmbedded := norm == ".html" || norm == ".vue"
		return func(line string, state multilineState, _ func(int, int, chroma.TokenType)) multilineState {
			return scanMarkupLine(line, state, allowEmbedded)
		}
	case ".md":
		return scanMarkdownFenceLine
	default:
		slashSlash := norm != ".css"
		hashComment := norm == ".php" || norm == ".tf"
		backtick := norm == ".js" || norm == ".jsx" || norm == ".ts" || norm == ".tsx" || norm == ".proto"
		tripleDouble := norm == ".kt" || norm == ".java" || norm == ".swift" || norm == ".scala" || norm == ".dart" || norm == ".tf"
		return func(line string, state multilineState, _ func(int, int, chroma.TokenType)) multilineState {
			return scanCFamilyLine(line, state, slashSlash, hashComment, backtick, tripleDouble)
		}
	}
}

func scanCFamilyLine(line string, state multilineState, slashSlash, hashComment, backtick, tripleDouble bool) multilineState {
	for len(line) > 0 {
		switch state.kind {
		case mlBlockComment:
			end := strings.Index(line, "*/")
			if end < 0 {
				return state
			}
			line = line[end+2:]
			state.kind = mlNone
		case mlBacktick:
			closed := false
			for len(line) > 0 {
				b := line[0]
				line = line[1:]
				if b == '\\' && len(line) > 0 {
					line = line[1:]
					continue
				}
				if b == '`' {
					state.kind = mlNone
					closed = true
					break
				}
			}
			if !closed {
				return state
			}
		case mlTripleDouble:
			closed := false
			for len(line) > 0 {
				if strings.HasPrefix(line, `"""`) {
					line = line[3:]
					state.kind = mlNone
					closed = true
					break
				}
				if line[0] == '\\' && len(line) > 1 {
					line = line[2:]
					continue
				}
				line = line[1:]
			}
			if !closed {
				return state
			}
		default:
			idx := strings.IndexAny(line, `/'"`+"`#")
			if idx < 0 {
				return state
			}
			line = line[idx:]
			switch {
			case strings.HasPrefix(line, "/*"):
				line = line[2:]
				state.kind = mlBlockComment
			case slashSlash && strings.HasPrefix(line, "//"):
				return state
			case hashComment && line[0] == '#':
				return state
			case tripleDouble && strings.HasPrefix(line, `"""`):
				line = line[3:]
				state.kind = mlTripleDouble
			case backtick && line[0] == '`':
				line = line[1:]
				state.kind = mlBacktick
			case line[0] == '"' || line[0] == '\'':
				quote := line[0]
				line = line[1:]
				for len(line) > 0 {
					b := line[0]
					line = line[1:]
					if b == '\\' && len(line) > 0 {
						line = line[1:]
						continue
					}
					if b == quote {
						break
					}
				}
			default:
				line = line[1:]
			}
		}
	}
	return state
}

func scanPythonOrTOMLLine(line string, state multilineState, _ func(int, int, chroma.TokenType)) multilineState {
	for len(line) > 0 {
		switch state.kind {
		case mlTripleDouble, mlTripleSingle:
			delim := `"""`
			if state.kind == mlTripleSingle {
				delim = `'''`
			}
			closed := false
			for len(line) > 0 {
				if strings.HasPrefix(line, delim) {
					line = line[3:]
					state.kind = mlNone
					closed = true
					break
				}
				if line[0] == '\\' && len(line) > 1 {
					line = line[2:]
					continue
				}
				line = line[1:]
			}
			if !closed {
				return state
			}
		default:
			idx := strings.IndexAny(line, `#'"`)
			if idx < 0 {
				return state
			}
			line = line[idx:]
			switch {
			case line[0] == '#':
				return state
			case strings.HasPrefix(line, `"""`):
				line = line[3:]
				state.kind = mlTripleDouble
			case strings.HasPrefix(line, `'''`):
				line = line[3:]
				state.kind = mlTripleSingle
			default:
				quote := line[0]
				line = line[1:]
				for len(line) > 0 {
					b := line[0]
					line = line[1:]
					if b == '\\' && len(line) > 0 {
						line = line[1:]
						continue
					}
					if b == quote {
						break
					}
				}
			}
		}
	}
	return state
}

func scanSQLLine(line string, state multilineState, _ func(int, int, chroma.TokenType)) multilineState {
	for len(line) > 0 {
		switch state.kind {
		case mlBlockComment:
			end := strings.Index(line, "*/")
			if end < 0 {
				return state
			}
			line = line[end+2:]
			state.kind = mlNone
		case mlSQLSingle:
			closed := false
			for len(line) > 0 {
				idx := strings.IndexByte(line, '\'')
				if idx < 0 {
					return state
				}
				line = line[idx+1:]
				if strings.HasPrefix(line, "'") {
					line = line[1:]
					continue
				}
				state.kind = mlNone
				closed = true
				break
			}
			if !closed {
				return state
			}
		default:
			idx := strings.IndexAny(line, "/-'\"")
			if idx < 0 {
				return state
			}
			line = line[idx:]
			switch {
			case strings.HasPrefix(line, "--"):
				return state
			case strings.HasPrefix(line, "/*"):
				line = line[2:]
				state.kind = mlBlockComment
			case line[0] == '\'':
				line = line[1:]
				state.kind = mlSQLSingle
			case line[0] == '"':
				line = line[1:]
				for len(line) > 0 {
					b := line[0]
					line = line[1:]
					if b == '"' {
						if strings.HasPrefix(line, `"`) {
							line = line[1:]
							continue
						}
						break
					}
				}
			default:
				line = line[1:]
			}
		}
	}
	return state
}

func scanMarkupLine(line string, state multilineState, allowEmbedded bool) multilineState {
	for len(line) > 0 {
		switch state.kind {
		case mlHTMLComment:
			end := strings.Index(line, "-->")
			if end < 0 {
				return state
			}
			line = line[end+3:]
			state.kind = mlNone
		case mlHTMLScript, mlHTMLScriptTS:
			lower := strings.ToLower(line)
			end := strings.Index(lower, "</script")
			if end < 0 {
				return state
			}
			gt := strings.IndexByte(line[end:], '>')
			if gt < 0 {
				state.kind = mlNone
				return state
			}
			line = line[end+gt+1:]
			state.kind = mlNone
		case mlHTMLStyle:
			lower := strings.ToLower(line)
			end := strings.Index(lower, "</style")
			if end < 0 {
				return state
			}
			gt := strings.IndexByte(line[end:], '>')
			if gt < 0 {
				state.kind = mlNone
				return state
			}
			line = line[end+gt+1:]
			state.kind = mlNone
		default:
			idx := strings.IndexByte(line, '<')
			if idx < 0 {
				return state
			}
			line = line[idx:]
			if strings.HasPrefix(line, "<!--") {
				line = line[4:]
				state.kind = mlHTMLComment
				continue
			}
			if allowEmbedded {
				lower := strings.ToLower(line)
				if strings.HasPrefix(lower, "<script") && (len(lower) == 7 || lower[7] == '>' || lower[7] == ' ' || lower[7] == '\t') {
					gt := strings.IndexByte(line, '>')
					if gt >= 0 && (gt == 0 || line[gt-1] != '/') {
						tagHeader := lower[:gt+1]
						rest := line[gt+1:]
						if strings.Contains(tagHeader, `lang="ts"`) || strings.Contains(tagHeader, `lang='ts'`) || strings.Contains(tagHeader, "typescript") {
							state.kind = mlHTMLScriptTS
						} else {
							state.kind = mlHTMLScript
						}
						line = rest
						continue
					}
				}
				if strings.HasPrefix(lower, "<style") && (len(lower) == 6 || lower[6] == '>' || lower[6] == ' ' || lower[6] == '\t') {
					gt := strings.IndexByte(line, '>')
					if gt >= 0 && (gt == 0 || line[gt-1] != '/') {
						state.kind = mlHTMLStyle
						line = line[gt+1:]
						continue
					}
				}
			}
			line = line[1:]
		}
	}
	return state
}

func scanMarkdownFenceLine(line string, state multilineState, _ func(int, int, chroma.TokenType)) multilineState {
	trimmed := strings.TrimLeft(line, " \t")
	indent := len(line) - len(trimmed)
	if indent > 3 {
		return state
	}
	if state.kind == mlMarkdownFence {
		ch := state.fenceChar
		n := 0
		for n < len(trimmed) && trimmed[n] == ch {
			n++
		}
		if n >= int(state.fenceLen) && strings.TrimSpace(trimmed[n:]) == "" {
			return multilineState{}
		}
		return state
	}
	if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
		ch := trimmed[0]
		n := 0
		for n < len(trimmed) && trimmed[n] == ch {
			n++
		}
		if n >= 3 && n <= 255 {
			info := trimmed[n:]
			if ch == '`' && strings.IndexByte(info, '`') >= 0 {
				return state
			}
			return multilineState{
				kind:      mlMarkdownFence,
				fenceChar: ch,
				fenceLen:  uint8(n),
				innerMode: NormalizeFenceLanguage(info),
			}
		}
	}
	return state
}
