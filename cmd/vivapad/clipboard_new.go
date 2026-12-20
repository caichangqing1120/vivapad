package main

import (
	"encoding/json"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/drafttrash"
	"vivapad/internal/texttools"
)

const newFromClipboardCommand = "New from Clipboard (Auto-Parse)"

func (state *model) restoreDraftFromTrashEntry(entry drafttrash.Entry) {
	popped, found, err := state.ensureDraftTrash().Pop(entry.ID)
	if err != nil {
		state.notice = state.tr("Cannot restore closed draft: ", "无法恢复草稿：") + err.Error()
		state.invalidator.Invalidate()
		return
	}
	if !found {
		popped = entry
	}
	state.restoreDraftIntoEditor(popped)
	msg := state.tr("Restored draft: ", "已恢复草稿：") + popped.Title
	state.notice = msg
	state.showToast(msg)
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) openClipboardEntryInNewTab(content string) {
	if strings.TrimSpace(content) == "" {
		return
	}
	doc := state.newDocumentFromContent(content, "")
	state.configureCode(doc)
	state.notice = state.tr("Opened pinned clipboard snippet in new tab", "已在新标签页打开置顶剪贴板片段")
	state.showToast(state.notice)
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) newDocumentFromContent(content, name string) *document.Document {
	var doc *document.Document
	if state.space.IsSoleBlankUntitled() && state.space.Current() != nil && state.space.Current().Editor.RuneCount() == 0 && !state.space.Current().Dirty() {
		doc = state.space.Current()
	} else {
		doc = state.space.NewDocument()
	}
	doc.Editor.Insert(content)
	doc.Editor.MoveTo(0, false)
	doc.Editor.ClearHistory()
	if name != "" {
		doc.Name = name
	}
	state.showInActivePane(doc)
	return doc
}

func clipboardAutoParse(raw string) (formatted, language string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
		if pretty, err := texttools.FormatJSON(trimmed, "  "); err == nil {
			return pretty, ".json"
		}
		return "", ".json"
	}
	if looksLikeJSONLines(trimmed) {
		return "", ".jsonl"
	}
	if strings.HasPrefix(trimmed, "<") && strings.Contains(trimmed, ">") {
		if pretty, err := texttools.FormatXML(trimmed, "  "); err == nil {
			return pretty, ".xml"
		}
		return "", ".xml"
	}
	return "", ""
}

func (state *model) newFromClipboardAutoParse() {
	raw, err := app.ClipboardText()
	if err != nil || strings.TrimSpace(raw) == "" {
		state.notice = state.tr("Clipboard is empty or unavailable", "剪贴板为空或不可用")
		state.showToastKind(state.notice, toastWarning)
		state.invalidator.Invalidate()
		return
	}
	doc := state.newDocumentFromContent(raw, "clipboard")
	formatted, language := clipboardAutoParse(raw)
	if formatted != "" && formatted != raw {
		doc.Editor.SetSelection(text.Range{Start: 0, End: doc.Editor.RuneCount()})
		doc.Editor.Insert(formatted)
		doc.Editor.MoveTo(0, false)
		doc.Editor.ClearHistory()
	}
	if language != "" {
		state.languages[doc] = language
	}
	state.configureCode(doc)
	msg := state.tr("Created new tab from clipboard", "已从剪贴板新建标签页")
	if language != "" {
		msg = state.tr("Created new tab from clipboard (auto-parsed)", "已从剪贴板新建并自动解析")
	}
	state.notice = msg
	state.showToast(msg)
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}
