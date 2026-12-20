package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/texttools"
)

var (
	editorContextScope     = tree.ID(page, "editor-context-menu")
	editorContextItems     = tree.Sub(page, tree.Name("editor-context-items"))
	editorContextDismissID = tree.ID(page, "editor-context-dismiss")
)

var editorContextCommands = [...]string{
	"Undo", "Redo", "Cut", "Copy", "Paste", "Delete", "Select All",
	"Select and Find Next", highlightTokenAutoCommand, "Replace...", "Duplicate Line", formatDocumentCommand, compareClipboardCommand,
	copyMarkdownSnippetCommand,
}

type editorContextMenu struct {
	state      components.ContextMenuState
	point      gfx.Point
	pane       int
	doc        *document.Document
	jsonNode   text.Range
	jsonSource string
}

func (state *model) openEditorContextMenu(event gfx.PointerEvent) gfx.EventResult {
	pane := paneForTarget(event.Target)
	if pane < 0 {
		pane = foldPaneForTarget(event.Target)
	}
	state.activatePane(pane)
	state.closeAllMenus()
	state.wordCompletion = nil
	state.editorContext = editorContextMenu{
		state: components.ContextMenuState(false).Open(),
		point: gfx.Point{X: event.X, Y: event.Y},
		pane:  pane,
		doc:   state.paneDocument(pane),
	}
	state.prepareJSONNodeSelection(event)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
}

func (state *model) editorContextSelection() (selected, rectangular, multiple bool) {
	doc := state.editorContext.doc
	selected = doc.Editor.Selection().Start != doc.Editor.Selection().End
	if doc.LargeFile() != nil {
		view := state.largeView(doc, state.editorContext.pane)
		selected = view.selectAll || view.anchor != view.caret
	} else if ranges := state.multiSelections[state.editorContext.pane]; ranges.active && ranges.doc == doc && ranges.value == doc.Editor.String() {
		multiple = true
		selected = false
		for _, selection := range ranges.ranges {
			selected = selected || selection.Start != selection.End
		}
	} else if rectangle := state.rectangles[state.editorContext.pane]; rectangle.active && rectangle.doc == doc && rectangle.value == doc.Editor.String() {
		rectangular = true
		value, err := doc.RectangleText(state.rectangleForPane(state.editorContext.pane))
		selected = err == nil && value != ""
	}
	return selected, rectangular, multiple
}

func (state *model) editorContextQuery(rectangular, multiple bool) string {
	if rectangular || multiple {
		return ""
	}
	doc := state.editorContext.doc
	if doc.LargeFile() != nil {
		value, _, _ := largeSelectedSearchTarget(state.largeView(doc, state.editorContext.pane), false)
		if len(value) > selectedFindLimit*4 || strings.ContainsAny(value, "\r\n") || utf8.RuneCountInString(value) > selectedFindLimit {
			return ""
		}
		return value
	}
	selection := doc.Editor.Selection()
	if selection.End <= selection.Start || selection.End-selection.Start > selectedFindLimit {
		return ""
	}
	value := doc.Editor.String()
	return value[doc.Editor.ByteOffset(selection.Start):doc.Editor.ByteOffset(selection.End)]
}

func (state *model) editorContextEnabled(command string, readonly, selected, rectangular, multiple bool, query string) bool {
	doc := state.editorContext.doc
	switch command {
	case "Undo":
		if doc.OverlayEditing() {
			if doc.OverlaySaving() {
				return false
			}
			_, ok := doc.Overlay().HistoryStart(false)
			return !readonly && ok
		}
		return !readonly && doc.CanUndo()
	case "Redo":
		if doc.OverlayEditing() {
			if doc.OverlaySaving() {
				return false
			}
			_, ok := doc.Overlay().HistoryStart(true)
			return !readonly && ok
		}
		return !readonly && doc.CanRedo()
	case "Cut":
		return !readonly && selected
	case "Delete":
		return !readonly && selected && !rectangular
	case "Copy":
		return selected
	case "Paste":
		return !readonly && !rectangular
	case "Select All":
		return doc.LargeFile() != nil || doc.Editor.RuneCount() != 0
	case "Select and Find Next":
		return query != ""
	case highlightTokenAutoCommand:
		if rectangular || multiple {
			return false
		}
		if doc.LargeFile() != nil {
			target, _, _ := largeSelectedSearchTarget(state.largeView(doc, state.editorContext.pane), true)
			return target != "" && !strings.ContainsAny(target, "\r\n")
		}
		target, _ := doc.SelectedSearchTarget(true)
		return target != ""
	case "Replace...":
		if doc.LargeFile() != nil {
			writable, _ := state.largeReplaceWritable(doc)
			return writable
		}
		return !readonly && !rectangular && !multiple
	case "Duplicate Line":
		return !readonly && !rectangular && !multiple && doc.Editor.RuneCount() != 0
	case formatDocumentCommand:
		return !readonly && !rectangular && !multiple && state.canFormatDocument(doc)
	case compareClipboardCommand:
		return canCompareDocument(doc)
	case copyMarkdownSnippetCommand:
		return doc != nil && (doc.LargeFile() != nil || (doc.Editor != nil && doc.Editor.RuneCount() != 0))
	}
	return false
}

func (state *model) editorContextLabel(command string) string {
	if command == "Select and Find Next" {
		return state.tr("Find Next for Selection", "查找下一处选中文本")
	}
	return state.preferenceText(command)
}

func (state *model) paintEditorContextMenu(canvas *gfx.Canvas, size gfx.Size) {
	context := &state.editorContext
	if !context.state.IsOpen() {
		return
	}
	if context.doc == nil || state.paneDocument(context.pane) != context.doc || state.editorDialogOpen() {
		context.state = context.state.Close()
		return
	}
	selected, rectangular, multiple := state.editorContextSelection()
	query := state.editorContextQuery(rectangular, multiple)
	readonly := state.isReadOnly(context.doc)
	smartCommand, smartLabel := state.editorSmartSelectionAction(context.doc, readonly, selected, rectangular, multiple)
	extraItems := 0
	separators := 2
	menuWidth := float32(236)
	redactEnabled := state.redactionEnabled()
	if redactEnabled {
		extraItems++
		separators++
		menuWidth = 270
	}
	if smartCommand != "" {
		extraItems++
		separators++
		menuWidth = 270
	}
	if context.jsonNode.Start != context.jsonNode.End {
		extraItems += 2
		separators++
		menuWidth = 270
	}
	rowHeight := float32(25)
	if size.Height < 460 {
		rowHeight = 22
	}
	menu := components.BeginContextMenu(canvas, state.uiTheme(), gfx.Rect{
		X: context.point.X, Y: context.point.Y,
		Width: menuWidth, Height: float32(len(editorContextCommands)+extraItems)*rowHeight + float32(separators)*9 + 8,
	}, components.ContextMenuOptions{
		Layer: 6, Scope: editorContextScope, DismissID: editorContextDismissID,
		Viewport: gfx.Rect{Width: size.Width, Height: size.Height}, RowHeight: rowHeight,
	})
	action := ""
	for index, command := range editorContextCommands {
		if index == 2 || index == 7 {
			menu.AddSeparator()
		}
		id := editorContextItems.At(index)
		enabled := state.editorContextEnabled(command, readonly, selected, rectangular, multiple, query)
		icon, _ := menuCommandIcon(command)
		shortcut := ""
		if binding := state.shortcuts.Binding(command); !binding.Empty() {
			shortcut = formatShortcut(binding)
		}
		menu.AddItem(components.ContextMenuItem{
			ID:       id,
			Label:    state.editorContextLabel(command),
			Icon:     icon,
			Shortcut: shortcut,
			Disabled: !enabled,
		})
		if enabled && canvas.Clicked(id) {
			action = command
		}
	}
	nextExtra := len(editorContextCommands)
	if redactEnabled {
		menu.AddSeparator()
		redactID := editorContextItems.At(nextExtra)
		nextExtra++
		redactEnabledItem := context.doc != nil && context.doc.Editor != nil && context.doc.Editor.RuneCount() > 0 &&
			context.doc.LargeFile() == nil && !context.doc.Lightweight()
		menu.AddItem(components.ContextMenuItem{
			ID: redactID, Label: state.editorContextLabel(copyRedactedCommand), Icon: lockIcon, Disabled: !redactEnabledItem,
		})
		if redactEnabledItem && canvas.Clicked(redactID) {
			action = copyRedactedCommand
		}
	}
	if smartCommand != "" {
		menu.AddSeparator()
		smartID := editorContextItems.At(nextExtra)
		nextExtra++
		menu.AddItem(components.ContextMenuItem{ID: smartID, Label: smartLabel, Icon: sparklesIcon})
		if canvas.Clicked(smartID) {
			action = smartCommand
		}
	}
	if context.jsonNode.Start != context.jsonNode.End {
		id := editorContextItems.At(nextExtra)
		nextExtra++
		menu.AddItem(components.ContextMenuItem{ID: id, Label: state.tr("Select Entire JSON Node", "选中整个 JSON 节点")})
		if canvas.Clicked(id) {
			action = "Select Entire JSON Node"
		}
		deleteID := editorContextItems.At(nextExtra)
		menu.AddItem(components.ContextMenuItem{ID: deleteID, Label: state.tr("Delete Entire JSON Node", "删除整个 JSON 节点"), Disabled: readonly})
		if !readonly && canvas.Clicked(deleteID) {
			action = "Delete Entire JSON Node"
		}
	}
	menu.End()
	if action != "" {
		context.state = context.state.Dismiss()
		state.activatePane(context.pane)
		if action == "Select Entire JSON Node" || action == "Delete Entire JSON Node" {
			if state.selectContextJSONNode() && action == "Delete Entire JSON Node" {
				state.command("Delete")
			}
			return
		}
		if action == "Replace..." {
			if selected && (query == "" || strings.ContainsAny(query, "\r\n")) {
				state.query = text.NewEditor("")
			} else if query != "" {
				state.query = text.NewEditor(query)
				state.searchOptions.Regex = false
			}
		}
		if action == copyMarkdownSnippetCommand {
			if idx := state.documentIndex(context.doc); idx >= 0 {
				state.space.Select(idx)
				state.showInActivePane(context.doc)
			}
			state.copyMarkdownSnippet()
			return
		}
		state.command(action)
		if action == "Replace..." {
			if selected && (query == "" || strings.ContainsAny(query, "\r\n")) {
				state.notice = state.tr("Selection cannot be prefilled; enter search text", "选区无法填入查找框，请手动输入查找内容")
			}
			state.searchFocusPending = true
			state.invalidator.Invalidate()
		}
	} else if canvas.Clicked(editorContextDismissID) {
		context.state = context.state.OutsidePress()
	}
}

func (state *model) editorSmartSelectionAction(doc *document.Document, readonly, selected, rectangular, multiple bool) (string, string) {
	if doc == nil {
		return "", ""
	}
	if state.canEnableOverlay(doc) {
		return enableLargeEditCommand, state.tr("Enable Large File Editing", "启用大文件编辑")
	}
	if doc.LargeFile() != nil || readonly || !selected || rectangular || multiple {
		return "", ""
	}
	sel := doc.Editor.Selection()
	if sel.End <= sel.Start || sel.End-sel.Start > 8192 {
		return "", ""
	}
	textVal := doc.Editor.String()[doc.Editor.ByteOffset(sel.Start):doc.Editor.ByteOffset(sel.End)]
	trimmed := strings.TrimSpace(textVal)
	if trimmed == "" {
		return "", ""
	}
	if converted, err := texttools.ConvertTimestamp(trimmed, nil); err == nil && converted != "" {
		return timestampCommand, state.tr("Timestamp → ", "时间戳 → ") + converted
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if formatted, err := texttools.FormatJSON(trimmed, "  "); err == nil && strings.Contains(formatted, "\n") {
			return "Format JSON (2 Spaces)", state.tr("Format Selected JSON", "格式化选中 JSON")
		}
	}
	if strings.Count(trimmed, ".") == 2 {
		if _, err := texttools.DecodeJWT(trimmed); err == nil {
			return "Decode JWT", state.tr("Decode Selected JWT", "解码选中 JWT")
		}
	}
	return "", ""
}
