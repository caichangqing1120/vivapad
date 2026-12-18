package main

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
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
	state.syncMultiSelection(state.activePane, doc)
	if (step.Comment == "line-toggle" || step.Comment == "line-add" || step.Comment == "line-remove") &&
		step.LinePrefix != "" && state.multiSelections[state.activePane].active && state.multiSelections[state.activePane].doc == doc {
		state.editWithBookmarkAnchor(doc, func() { changed = state.commentMultiSelection(state.activePane, doc, step) })
	} else {
		state.editWithBookmarkAnchor(doc, func() { changed = macro.ApplyComment(doc, step) })
	}
	if changed {
		state.notice = command
		state.recordMacro(doc, step)
	} else {
		state.notice = "No comment changes"
	}
}

func (state *model) commentMultiSelection(pane int, doc *document.Document, step macro.Step) bool {
	state.syncMultiSelection(pane, doc)
	selected := state.multiSelections[pane]
	if !selected.active || selected.doc != doc || doc == nil || doc.Editor == nil || step.LinePrefix == "" {
		return false
	}
	before := doc.Editor.String()
	seen := make(map[int]bool, len(selected.ranges))
	var lineStarts []int
	for _, sel := range selected.ranges {
		r0, r1 := min(sel.Start, sel.End), max(sel.Start, sel.End)
		b0, b1 := doc.Editor.ByteOffset(r0), doc.Editor.ByteOffset(r1)
		if b1 > b0 && b1 <= len(before) && before[b1-1] == '\n' {
			b1--
		}
		pos := strings.LastIndexByte(before[:b0], '\n') + 1
		for {
			if !seen[pos] {
				seen[pos] = true
				lineStarts = append(lineStarts, pos)
			}
			nl := strings.IndexByte(before[pos:], '\n')
			if nl < 0 || pos+nl >= b1 {
				break
			}
			pos += nl + 1
		}
	}
	if len(lineStarts) == 0 {
		return false
	}
	slices.Sort(lineStarts)
	prefix := step.LinePrefix
	allCommented := true
	for _, ls := range lineStarts {
		end := len(before)
		if nl := strings.IndexByte(before[ls:], '\n'); nl >= 0 {
			end = ls + nl
		}
		trimmed := strings.TrimLeft(before[ls:end], " \t")
		if trimmed == "" || !strings.HasPrefix(trimmed, prefix) {
			allCommented = false
			break
		}
	}
	remove := step.Comment == "line-remove" || (step.Comment == "line-toggle" && allCommented)
	var changes []text.Replacement
	for _, ls := range lineStarts {
		end := len(before)
		if nl := strings.IndexByte(before[ls:], '\n'); nl >= 0 {
			end = ls + nl
		}
		indentBytes := 0
		for ls+indentBytes < end && (before[ls+indentBytes] == ' ' || before[ls+indentBytes] == '\t') {
			indentBytes++
		}
		if remove {
			rest := before[ls+indentBytes : end]
			if !strings.HasPrefix(rest, prefix) {
				continue
			}
			delBytes := len(prefix)
			if len(rest) > delBytes && rest[delBytes] == ' ' {
				delBytes++
			}
			rStart := doc.Editor.RuneIndex(ls + indentBytes)
			rEnd := doc.Editor.RuneIndex(ls + indentBytes + delBytes)
			changes = append(changes, text.Replacement{Range: text.Range{Start: rStart, End: rEnd}, Text: ""})
		} else {
			rStart := doc.Editor.RuneIndex(ls + indentBytes)
			changes = append(changes, text.Replacement{Range: text.Range{Start: rStart, End: rStart}, Text: prefix + " "})
		}
	}
	if len(changes) == 0 {
		return false
	}
	if err := doc.Editor.ReplaceRangesWith(changes, text.ReplaceRangesOptions{}); err != nil {
		return false
	}
	state.multiSelections[pane] = multiSelectionState{}
	return true
}

func (state *model) paintCommentMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: commentScope, Commands: commentCommands[:], MaxWidth: 235, AnchorY: menuHeight + 4 + 18*18,
	})
}
