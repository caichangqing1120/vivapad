package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/session"
	"vivapad/internal/syntax"
)

type functionSymbolCache struct {
	value   string
	mode    string
	symbols []syntax.Symbol
	err     error
}

func (state *model) restoreFunctionDock(stored session.State) {
	state.functionListVisible = stored.FunctionListVisible
	state.documentListVisible = stored.DocumentListVisible
	state.activeLeftDock = stored.ActiveLeftDock
	state.activeLeftDock = state.activeDock()
}

var leftDockFallbackOrder = [...]string{
	"workspace",
	"functions",
	"documents",
	"characters",
	"projects",
	"outline",
	"archive",
}

func (state *model) leftDockVisible(mode string) bool {
	switch mode {
	case "workspace":
		return state.folderVisible
	case "functions":
		return state.functionListVisible
	case "documents":
		return state.documentListVisible
	case "characters":
		return state.characterVisible
	case "projects":
		return state.projects.visible
	case "outline":
		return state.outlineVisible
	case "archive":
		return state.archiveExplorer.visible
	default:
		return false
	}
}

func (state *model) setLeftDockVisible(mode string, visible bool) {
	switch mode {
	case "workspace":
		state.folderVisible = visible
		if !visible {
			state.stopFolderWatching()
		}
	case "functions":
		state.functionListVisible = visible
		if visible {
			state.functionFilterFocus = true
		}
	case "documents":
		state.documentListVisible = visible
		if visible {
			state.documentListFocusRequested = true
		}
	case "characters":
		state.characterVisible = visible
		if !visible {
			state.characterTable = nil
		}
	case "projects":
		state.projects.visible = visible
	case "outline":
		state.outlineVisible = visible
		if visible {
			state.outlineFilterFocus = true
		}
	case "archive":
		state.archiveExplorer.visible = visible
		if visible {
			state.archiveExplorer.filterFocus = true
		}
	}
	if visible {
		state.activeLeftDock = mode
	} else {
		state.activeLeftDock = state.activeDock()
	}
}

func (state *model) toggleLeftDock(mode string) {
	state.setLeftDockVisible(mode, !state.leftDockVisible(mode))
}

func (state *model) closeLeftDock(mode string) {
	state.setLeftDockVisible(mode, false)
}

func (state *model) activeDock() string {
	if state.activeLeftDock != "" && state.leftDockVisible(state.activeLeftDock) {
		return state.activeLeftDock
	}
	for _, mode := range leftDockFallbackOrder {
		if state.leftDockVisible(mode) {
			return mode
		}
	}
	return ""
}

func (state *model) symbolsFor(doc *document.Document) functionSymbolCache {
	value, mode := doc.Editor.String(), state.languageFor(doc)
	if cached, ok := state.functionSymbols[doc]; ok && cached.value == value && cached.mode == mode {
		return cached
	}
	symbols, err := syntax.Symbols(mode, doc.Name, value)
	result := functionSymbolCache{value: value, mode: mode, symbols: symbols, err: err}
	state.functionSymbols[doc] = result
	return result
}

func (state *model) scrollFunctionList(event gfx.ScrollEvent) gfx.EventResult {
	step := 1
	if event.StepY(22) < 0 {
		step = -1
	}
	state.functionOffset = min(max(0, state.functionOffset+step), max(0, len(state.functionMatches)-state.functionPageRows))
	if len(state.functionMatches) != 0 {
		state.functionSelected = min(max(state.functionSelected, state.functionOffset), state.functionOffset+state.functionPageRows-1)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) goToFunction(doc *document.Document, symbol syntax.Symbol) bool {
	cached := state.symbolsFor(doc)
	if cached.value != doc.Editor.String() || symbol.ByteOffset < 0 || symbol.ByteOffset >= len(cached.value) {
		state.notice = "Function List result is stale"
		return false
	}
	name := symbol.Name
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		name = name[dot+1:]
	}
	if !strings.HasPrefix(cached.value[symbol.ByteOffset:], name) {
		state.notice = "Function List result is stale"
		return false
	}
	doc.Editor.MoveTo(doc.Editor.RuneIndex(symbol.ByteOffset), false)
	state.codeEditor().Reveal(symbol.ByteOffset)
	state.invalidator.Invalidate()
	return true
}

func (state *model) functionQuery() string {
	return strings.ToLower(strings.TrimSpace(state.functionFilter.String()))
}

const functionRowIndexMask = 1<<31 - 1 // gfx.Index uses 31 bits for row identities.

func (state *model) functionListKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	switch event.Key {
	case gfx.KeyDown, gfx.KeyUp, gfx.KeyEnter, gfx.KeyEscape:
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
	}
	switch event.Key {
	case gfx.KeyDown:
		if len(state.functionMatches) != 0 {
			state.functionSelected = min(len(state.functionMatches)-1, state.functionSelected+1)
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyUp:
		if len(state.functionMatches) != 0 {
			state.functionSelected = max(0, state.functionSelected-1)
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyEnter:
		if state.functionSelected >= 0 && state.functionSelected < len(state.functionMatches) {
			doc := state.space.Current()
			if state.splitEnabled {
				doc = state.paneDocument(state.activePane)
			}
			if state.functionPaintDoc != doc || state.functionPaintValue != doc.Editor.String() || state.functionPaintMode != state.languageFor(doc) || state.functionLastQuery != state.functionQuery() {
				state.notice = "Function List result changed; select it again"
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			cached := state.symbolsFor(doc)
			index := state.functionMatches[state.functionSelected]
			if index < 0 || index >= len(cached.symbols) {
				state.notice = "Function List result changed; select it again"
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			state.goToFunction(doc, cached.symbols[index])
		}
		focus := editorID
		if state.splitEnabled && state.activePane == 1 {
			focus = rightEditorID
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
	case gfx.KeyEscape:
		if state.functionFilter.String() != "" {
			state.functionFilter = text.NewEditor("")
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		focus := editorID
		if state.splitEnabled && state.activePane == 1 {
			focus = rightEditorID
		}
		return gfx.EventResult{Handled: true, Focus: focus}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) paintLeftDockChrome(canvas *gfx.Canvas, bounds gfx.Rect, title string, rightReserve float32, closeID gfx.ID, closeLabel, mode string) bool {
	palette := state.palette()
	canvas.Fill(bounds, palette.dock)
	canvas.Fill(gfx.Rect{X: bounds.Width - 1, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
	canvas.Fill(gfx.Rect{X: 0, Y: bounds.Y + 32, Width: bounds.Width, Height: 1}, palette.border)
	state.interfaceLabel(canvas, title, gfx.Rect{X: 9, Y: bounds.Y + 3, Width: max(20, bounds.Width-39-rightReserve), Height: 27}, palette.text, 11)
	closeBounds := gfx.Rect{X: bounds.Width - 25, Y: bounds.Y + 7, Width: 18, Height: 18}
	if canvas.Hovered() == closeID {
		canvas.Rounded(closeBounds, 5, palette.hover)
	}
	canvas.DrawIcon(closeIcon, closeBounds.Inset(gfx.All(3)), palette.muted)
	if hitButton(canvas, closeID, closeBounds, closeLabel) {
		state.closeLeftDock(mode)
		return true
	}
	return false
}

func (state *model) paintLeftDockFilter(canvas *gfx.Canvas, bounds gfx.Rect, id gfx.ID, label, placeholder, value string, focus *bool) {
	palette := state.palette()
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 26, 11, 6
	theme.Border, theme.Ring = palette.border, palette.accent
	components.PaintInput(canvas, theme, bounds, components.InputSnapshot{
		ID:              id,
		Label:           label,
		Placeholder:     placeholder,
		Value:           value,
		PlatformEditing: canvas.Focused() == id,
	})
	if focus != nil && *focus {
		canvas.RequestFocus(id)
		*focus = false
	}
}

func (state *model) paintLeftDockTabs(canvas *gfx.Canvas, bounds gfx.Rect) {
	palette := state.palette()
	canvas.Fill(bounds, palette.tabs)
	canvas.Fill(gfx.Rect{X: bounds.Width - 1, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
	canvas.Fill(gfx.Rect{Y: bounds.Y + bounds.Height - 1, Width: bounds.Width, Height: 1}, palette.border)
	type dockTabSpec struct {
		mode, label, short string
		icon               gfx.Icon
		id                 gfx.ID
	}
	specs := [...]dockTabSpec{
		{"documents", "Documents", "Files", fileIcon, leftDockDocumentsID},
		{"workspace", "Workspace", "Folder", folderIcon, leftDockWorkspaceID},
		{"functions", "Functions", "Funcs", codeIcon, leftDockFunctionsID},
		{"characters", "Characters", "Chars", infoIcon, leftDockCharactersID},
		{"projects", "Projects", "Projects", windowIcon, leftDockProjectsID},
		{"outline", "Outline", "Outline", outlineTreeIcon, leftDockOutlineID},
		{"archive", state.tr("Archive", "归档"), state.tr("Archive", "归档"), openIcon, leftDockArchiveID},
	}
	var tabs [len(specs)]dockTabSpec
	count := 0
	for _, spec := range specs {
		if state.leftDockVisible(spec.mode) {
			tabs[count] = spec
			count++
		}
	}
	if count == 0 {
		return
	}
	tabW := bounds.Width / float32(count)
	iconOnly := tabW < 58
	for index, tab := range tabs[:count] {
		item := gfx.Rect{X: float32(index) * tabW, Y: bounds.Y, Width: tabW, Height: bounds.Height - 1}
		selected := state.activeDock() == tab.mode
		if selected {
			canvas.Fill(item, palette.popup)
			canvas.Fill(gfx.Rect{X: item.X, Y: item.Y + item.Height - 2, Width: item.Width, Height: 2}, palette.accent)
		} else if canvas.Hovered() == tab.id {
			canvas.Fill(item, palette.hover)
		}
		fullLabel := state.preferenceText(tab.label)
		if iconOnly {
			ink := palette.muted
			if selected {
				ink = palette.accent
			}
			iconSize := float32(15)
			iconRect := gfx.Rect{
				X:      item.X + (item.Width-iconSize)/2,
				Y:      item.Y + (item.Height-iconSize)/2,
				Width:  iconSize,
				Height: iconSize,
			}
			canvas.DrawIcon(tab.icon, iconRect, ink)
			canvas.HitWithOptions(tab.id, item, fullLabel, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected, Hint: fullLabel})
			if canvas.Hovered() == tab.id {
				state.paintToolbarTooltip(canvas, item, fullLabel, bounds.Width+200)
			}
		} else {
			label := tab.label
			if item.Width < 75 {
				label = tab.short
			}
			size := state.interfaceSize(11)
			label = canvas.FitLine(state.preferenceText(label), size, gfx.WeightRegular, item.Width-8)
			canvas.LabelCenter(label, item, gfx.TextStyle{Size: size, Color: palette.text})
			canvas.HitWithOptions(tab.id, item, fullLabel, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected})
		}
		if canvas.Clicked(tab.id) {
			state.activeLeftDock = tab.mode
			state.functionFilterFocus = tab.mode == "functions"
			state.outlineFilterFocus = tab.mode == "outline"
			state.archiveExplorer.filterFocus = tab.mode == "archive"
			state.documentListFocusRequested = tab.mode == "documents"
		}
	}
}

func (state *model) paintFunctionPanel(canvas *gfx.Canvas, bounds gfx.Rect) {
	palette := state.palette()
	state.paintLeftDockChrome(canvas, bounds, state.preferenceText("Function List"), 0, functionCloseID, state.tr("Close Function List", "关闭函数列表"), "functions")
	state.paintLeftDockFilter(canvas, gfx.Rect{X: 8, Y: bounds.Y + 39, Width: bounds.Width - 17, Height: 26},
		functionFilterID, state.tr("Filter functions", "过滤函数"), state.tr("Filter", "过滤"), state.functionFilter.String(), &state.functionFilterFocus)
	rowArea := gfx.Rect{X: 1, Y: bounds.Y + 72, Width: bounds.Width - 2, Height: max(0, bounds.Height-72)}
	canvas.HitWithOptions(functionPanelID, rowArea, state.tr("Function List results", "函数列表结果"), gfx.HitOptions{Role: gfx.RoleGroup})
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	cached := state.symbolsFor(doc)
	query := state.functionQuery()
	stale := state.functionPaintDoc != doc || state.functionPaintValue != cached.value || state.functionPaintMode != cached.mode || state.functionLastQuery != query
	if stale {
		// A held press must not identify a different symbol after repaint.
		state.functionRowIDBase = (state.functionRowIDBase + len(state.functionMatches)) & functionRowIndexMask
	}
	if state.functionPaintDoc != doc || state.functionPaintMode != cached.mode || state.functionLastQuery != query {
		state.functionSelected, state.functionOffset = 0, 0
	}
	state.functionMatches = state.functionMatches[:0]
	for index, symbol := range cached.symbols {
		if query == "" || strings.Contains(strings.ToLower(symbol.Name), query) {
			state.functionMatches = append(state.functionMatches, index)
		}
	}
	state.functionPageRows = max(1, int(rowArea.Height/23))
	if len(state.functionMatches) == 0 {
		state.functionSelected, state.functionOffset = -1, 0
	} else {
		state.functionSelected = min(max(0, state.functionSelected), len(state.functionMatches)-1)
		if state.functionSelected < state.functionOffset {
			state.functionOffset = state.functionSelected
		} else if state.functionSelected >= state.functionOffset+state.functionPageRows {
			state.functionOffset = state.functionSelected - state.functionPageRows + 1
		}
		state.functionOffset = min(max(0, state.functionOffset), max(0, len(state.functionMatches)-state.functionPageRows))
	}
	canvas.Clip(rowArea)
	selected := -1
	for position := state.functionOffset; position < len(state.functionMatches) && position-state.functionOffset < state.functionPageRows; position++ {
		symbol := cached.symbols[state.functionMatches[position]]
		item := gfx.Rect{X: 4, Y: rowArea.Y + float32(position-state.functionOffset)*23, Width: rowArea.Width - 7, Height: 23}
		id := functionSymbolScope.At((state.functionRowIDBase + position) & functionRowIndexMask)
		if position == state.functionSelected {
			canvas.Rounded(item, 5, palette.selectedRow)
			canvas.Rounded(gfx.Rect{X: item.X + 2, Y: item.Y + 4, Width: 2, Height: item.Height - 8}, 1, palette.accent)
		} else if canvas.Hovered() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		state.interfaceLabel(canvas, symbol.Name, gfx.Rect{X: item.X + 10, Y: item.Y, Width: item.Width - 17, Height: item.Height}, palette.text, 11)
		canvas.HitWithOptions(id, item, symbol.Name, gfx.HitOptions{Role: gfx.RoleButton, Hint: symbol.Kind + state.tr(" on line ", " 第 ") + strconv.Itoa(symbol.Line) + state.tr("", " 行")})
		if canvas.Clicked(id) {
			selected = position
		}
	}
	if len(state.functionMatches) == 0 {
		message := state.tr("No symbols", "无符号")
		if query != "" {
			message = state.tr("No matches", "无匹配结果")
		} else if cached.err != nil {
			message = state.tr("Symbols unavailable", "符号不可用")
		}
		smallLabel(canvas, message, gfx.Rect{X: 12, Y: rowArea.Y + 8, Width: rowArea.Width - 24, Height: 24}, palette.muted, 11)
	}
	canvas.Unclip()
	state.functionPaintDoc, state.functionPaintValue, state.functionPaintMode, state.functionLastQuery = doc, cached.value, cached.mode, query
	if selected >= 0 && !stale {
		state.functionSelected = selected
		if state.goToFunction(doc, cached.symbols[state.functionMatches[selected]]) {
			state.focusEditorOnTabClick(canvas)
		}
	}
}
