package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/macro"
	"vivapad/internal/syntax"
)

var commentCommands = [...]string{
	"Toggle Single Line Comment", "Single Line Comment", "Single Line Uncomment",
	"Block Comment", "Block Uncomment",
}

func lineCommentForLanguage(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if spec, ok := syntax.LanguageByMode(lang); ok && spec.LineComment != "" {
		return spec.LineComment
	}
	switch lang {
	case ".go", ".c", ".cpp", ".cc", ".cxx", ".h", ".hpp", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".mts", ".tsx",
		".java", ".rs", ".cs", ".kt", ".kts", ".swift", ".dart", ".scala", ".php", ".jsonc", ".json5", ".scss", ".less", ".proto", ".groovy":
		return "//"
	case ".py", ".sh", ".bash", ".zsh", ".yaml", ".yml", ".toml", ".rb", ".pl", ".r", ".ps1", ".dockerfile", ".makefile", ".mk", ".tf", ".hcl", ".nginx", ".conf", ".cfg", ".env":
		return "#"
	case ".sql", ".lua", ".hs", ".elm", ".vhd", ".vhdl":
		return "--"
	case ".ini", ".asm", ".lisp", ".clj", ".scm":
		return ";"
	case ".tex", ".erl", ".m":
		return "%"
	}
	return ""
}

func blockCommentForLanguage(language string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case ".go", ".c", ".cpp", ".cc", ".cxx", ".h", ".hpp", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".mts", ".tsx",
		".java", ".rs", ".cs", ".kt", ".kts", ".swift", ".dart", ".scala", ".php", ".css", ".scss", ".less", ".sql", ".jsonc", ".json5", ".proto":
		return "/*", "*/"
	case ".html", ".htm", ".xml", ".xhtml", ".svg", ".md", ".markdown", ".vue":
		return "<!--", "-->"
	case ".lua":
		return "--[[", "]]"
	case ".hs":
		return "{-", "-}"
	}
	return "", ""
}

func commentStep(command, language string) (macro.Step, bool) {
	action := ""
	switch command {
	case "Toggle Single Line Comment":
		action = "line-toggle"
	case "Single Line Comment":
		action = "line-add"
	case "Single Line Uncomment":
		action = "line-remove"
	case "Block Comment":
		action = "block-add"
	case "Block Uncomment":
		action = "block-remove"
	}
	if action == "" {
		return macro.Step{}, false
	}
	start, end := blockCommentForLanguage(language)
	step := macro.Step{Kind: macro.CommentStep, Comment: action, LinePrefix: lineCommentForLanguage(language), BlockStart: start, BlockEnd: end}
	return step, step.LinePrefix != "" || start != ""
}

func (state *model) applyCommentCommand(doc *document.Document, command string) {
	mode := state.languageFor(doc)
	step, ok := commentStep(command, mode)
	if definition := state.udlForMode(mode); definition != nil {
		step.LinePrefix, step.BlockStart, step.BlockEnd = definition.LineComment, definition.BlockStart, definition.BlockEnd
		ok = step.Comment != "" && (step.LinePrefix != "" || step.BlockStart != "")
	}
	if !ok {
		state.notice = "No comment for this language"
		return
	}
	changed := false
	state.editWithBookmarkAnchor(doc, func() { changed = macro.ApplyComment(doc, step) })
	if changed {
		state.notice = command
		state.recordMacro(doc, step)
	} else {
		state.notice = "No comment changes"
	}
}

func (state *model) paintCommentMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: commentScope, Commands: commentCommands[:], MaxWidth: 235, AnchorY: menuHeight + 4 + 18*18,
	})
}
