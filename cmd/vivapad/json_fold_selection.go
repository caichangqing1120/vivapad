package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/texttools"
)

func foldPaneForTarget(target gfx.ID) int {
	switch target.Scope() {
	case leftFoldScope, leftFoldBadgeScope:
		return 0
	case rightFoldScope, rightFoldBadgeScope:
		return 1
	}
	return -1
}

func (state *model) prepareJSONNodeSelection(event gfx.PointerEvent) {
	context := &state.editorContext
	doc := context.doc
	if doc.LargeFile() != nil || state.languageFor(doc) != ".json" {
		return
	}
	value := state.cachedDocText(doc)
	header := -1
	if foldPaneForTarget(event.Target) >= 0 {
		header, _ = event.Target.Name().Index()
	} else if offset, ok := state.codeEditorForPane(context.pane).OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok {
		header = strings.Count(value[:offset], "\n")
	}
	if !state.folded[doc][header] {
		return
	}
	start, end, ok := texttools.JSONNodeRemovalRange(value, header)
	if !ok {
		return
	}
	context.jsonNode = text.Range{Start: doc.Editor.RuneIndex(start), End: doc.Editor.RuneIndex(end)}
	context.jsonSource = value
}

func (state *model) selectContextJSONNode() bool {
	context := &state.editorContext
	current := context.doc.Editor.String() == context.jsonSource
	if !current {
		state.notice = state.tr("Document changed; select the node again", "文档已更改，请重新选择节点")
	} else {
		state.multiSelections[context.pane] = multiSelectionState{}
		state.rectangles[context.pane] = rectangleSelection{}
		context.doc.Editor.SetSelection(context.jsonNode)
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
	return current
}
