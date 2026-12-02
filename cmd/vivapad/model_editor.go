package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/syntax"
)

func (state *model) codeEditor() *components.CodeEditor {
	return state.codeEditorForPane(state.activePane)
}

func (state *model) languageFor(doc *document.Document) string {
	if language, selected := state.languages[doc]; selected && (!strings.HasPrefix(language, "udl:") || state.udlForMode(language) != nil) {
		return language
	}
	extension := strings.ToLower(filepath.Ext(doc.Name))
	for _, definition := range state.udls {
		if slices.Contains(definition.Extensions, strings.TrimPrefix(extension, ".")) {
			return definition.Mode()
		}
	}
	return extension
}

func (state *model) configureCode(doc *document.Document) {
	mode := state.languageFor(doc)
	options, known := codeOptions(mode)
	if definition := state.udlForMode(mode); definition != nil {
		options, known = text.CodeOptions{LineComment: definition.LineComment}, true
	}
	if !known {
		options = text.CodeOptions{TabWidth: 4, HardTabs: true}
	} else {
		options.AutoIndent, options.AutoClose = state.autoIndent, state.autoClose
	}
	options.TabWidth = state.tabWidth
	switch state.indentMode {
	case "tabs":
		options.HardTabs = true
	case "spaces":
		options.HardTabs = false
	}
	doc.Editor.SetCode(options)
}

func codeOptions(language string) (text.CodeOptions, bool) {
	options := text.CodeOptions{TabWidth: 4, AutoIndent: true, AutoClose: true}
	if spec, ok := syntax.LanguageByMode(language); ok && spec.Lexer != "" {
		options.IndentAfter, options.LineComment = spec.IndentAfter, spec.LineComment
		return options, true
	}
	switch strings.ToLower(language) {
	case ".go", ".c", ".cpp", ".h", ".js", ".ts", ".java", ".rs":
		options.IndentAfter, options.LineComment = "{[(", "//"
	case ".py", ".sh", ".yaml", ".yml", ".toml":
		options.IndentAfter, options.LineComment = ":", "#"
	case ".json":
		options.IndentAfter = "{[("
	default:
		return text.CodeOptions{}, false
	}
	return options, true
}

func languageExtension(name string) (string, bool) {
	if spec, ok := syntax.LanguageByLabel(name); ok {
		return spec.Mode, true
	}
	return "", false
}
