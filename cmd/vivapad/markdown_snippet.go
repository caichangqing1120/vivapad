package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"vivapad/internal/document"
)

const copyMarkdownSnippetCommand = "Copy as Markdown Snippet"

func (state *model) markdownSnippetPath(doc *document.Document) string {
	if doc == nil {
		return ""
	}
	if doc.Path == "" {
		return doc.Name
	}
	clean := filepath.Clean(doc.Path)
	for _, root := range state.folderRoots {
		if rel, err := filepath.Rel(root, clean); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(doc.Path)
}

func markdownFenceLanguage(lang, name string) string {
	if lang == "" {
		lang = strings.ToLower(filepath.Ext(name))
	}
	switch strings.ToLower(strings.TrimPrefix(lang, ".")) {
	case "go":
		return "go"
	case "py", "python":
		return "python"
	case "js", "javascript", "mjs", "cjs":
		return "javascript"
	case "ts", "typescript":
		return "typescript"
	case "jsx":
		return "jsx"
	case "tsx":
		return "tsx"
	case "md", "markdown":
		return "markdown"
	case "json", "json5", "jsonc":
		return "json"
	case "jsonl", "ndjson":
		return "jsonl"
	case "yml", "yaml":
		return "yaml"
	case "xml", "html", "htm":
		if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(lang, ".")), "html") || strings.HasPrefix(strings.ToLower(strings.TrimPrefix(lang, ".")), "htm") {
			return "html"
		}
		return "xml"
	case "css", "scss":
		return strings.ToLower(strings.TrimPrefix(lang, "."))
	case "sh", "bash", "shell", "zsh":
		return "bash"
	case "c", "h":
		return "c"
	case "cpp", "cxx", "cc", "hpp":
		return "cpp"
	case "cs":
		return "csharp"
	case "java":
		return "java"
	case "rs", "rust":
		return "rust"
	case "rb", "ruby":
		return "ruby"
	case "kt", "kotlin":
		return "kotlin"
	case "sql":
		return "sql"
	case "php":
		return "php"
	case "swift":
		return "swift"
	case "log", "out", "err":
		return "log"
	case "csv":
		return "csv"
	case "tsv":
		return "tsv"
	case "ini", "toml", "conf", "cfg", "properties", "env":
		return "ini"
	}
	return "text"
}

func (state *model) copyMarkdownSnippet() {
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	if doc == nil {
		return
	}
	var code string
	startLine, endLine := 1, 1
	if doc.LargeFile() != nil {
		view := state.largeView(doc, state.activePane)
		if view == nil {
			return
		}
		if view.rangeActive && view.rangeAnchor != view.rangeCaret && !view.selectAll {
			lo, hi := min(view.rangeAnchor, view.rangeCaret), max(view.rangeAnchor, view.rangeCaret)
			var ok bool
			code, ok = state.largeByteSpan(doc, lo, hi)
			if !ok {
				return
			}
			var err error
			if overlay := doc.Overlay(); overlay != nil {
				startLine, _, err = overlay.LineAtOffset(lo)
			} else {
				startLine, err = doc.LargeFile().LineNumberAtOffset(context.Background(), lo)
			}
			if err != nil {
				state.notice = err.Error()
				return
			}
		} else {
			code = view.selectedText()
			start, _ := view.selection()
			row := strings.Count(view.value[:start], "\n")
			if row < len(view.lines) {
				startLine = view.lines[row].Number
			}
		}
		if code == "" {
			state.notice = state.tr("Select text in the large file view first", "请先在大文件视图中选择文本")
			state.showToastKind(state.notice, toastWarning)
			return
		}
		code = strings.ReplaceAll(strings.ReplaceAll(code, "\r\n", "\n"), "\r", "\n")
		endLine = startLine + strings.Count(strings.TrimSuffix(code, "\n"), "\n")
	} else if doc.Editor != nil {
		raw := state.cachedDocText(doc)
		sel := doc.Editor.Selection()
		if sel.Start == sel.End {
			caretByte := doc.Editor.ByteOffset(doc.Editor.Caret())
			if caretByte < 0 {
				caretByte = 0
			} else if caretByte > len(raw) {
				caretByte = len(raw)
			}
			lineStart := strings.LastIndexByte(raw[:caretByte], '\n') + 1
			lineEnd := len(raw)
			if nl := strings.IndexByte(raw[caretByte:], '\n'); nl >= 0 {
				lineEnd = caretByte + nl
			}
			code = strings.TrimSuffix(raw[lineStart:lineEnd], "\r")
			startLine = strings.Count(raw[:lineStart], "\n") + 1
			endLine = startLine
		} else {
			start, end := min(sel.Start, sel.End), max(sel.Start, sel.End)
			b0, b1 := doc.Editor.ByteOffset(start), doc.Editor.ByteOffset(end)
			if b0 < 0 || b1 > len(raw) || b0 >= b1 {
				return
			}
			code = raw[b0:b1]
			startLine = strings.Count(raw[:b0], "\n") + 1
			endLine = strings.Count(raw[:b1], "\n") + 1
			if b1 > b0 && raw[b1-1] == '\n' && endLine > startLine {
				endLine--
			}
		}
	}
	if strings.TrimSpace(code) == "" {
		state.notice = state.tr("Nothing to copy as a Markdown snippet", "没有可复制的 Markdown 片段")
		state.showToastKind(state.notice, toastWarning)
		return
	}
	label := state.markdownSnippetPath(doc)
	lang := markdownFenceLanguage(state.languageFor(doc), doc.Name)
	fence := "```"
	if strings.Contains(code, "```") {
		fence = "````"
	}
	snippet := fmt.Sprintf("**%s** (L%d-L%d)\n\n%s%s\n%s\n%s\n", label, startLine, endLine, fence, lang, code, fence)
	if err := app.SetClipboardText(snippet); err != nil {
		state.notice = state.tr("Copy failed: ", "复制失败：") + err.Error()
		return
	}
	msg := state.tr("Copied Markdown snippet", "已复制 Markdown 代码片段")
	state.notice = msg
	state.showToast(msg)
}
