package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/snippets"
)

var snippetClipboardRead = app.ClipboardText

const snippetsCommand = "Insert Snippet..."

var (
	snippetsPanelID      = tree.ID(page, "snippets-panel")
	snippetsFilterID     = tree.ID(page, "snippets-filter")
	snippetsListID       = tree.ID(page, "snippets-list")
	snippetsInsertID     = tree.ID(page, "snippets-insert")
	snippetsNewBtnID     = tree.ID(page, "snippets-new")
	snippetsEditID       = tree.ID(page, "snippets-edit")
	snippetsDeleteID     = tree.ID(page, "snippets-delete")
	snippetsCloseID      = tree.ID(page, "snippets-close")
	snippetsNameID       = tree.ID(page, "snippets-name")
	snippetsPrefixID     = tree.ID(page, "snippets-prefix")
	snippetsLangID       = tree.ID(page, "snippets-lang")
	snippetsBodyID       = tree.ID(page, "snippets-body")
	snippetsBodyScrollID = tree.ID(page, "snippets-body-scroll")
	snippetsBodyHorizID  = tree.ID(page, "snippets-body-horiz")
	snippetsSaveNewID    = tree.ID(page, "snippets-save-new")
	snippetsCancelNewID  = tree.ID(page, "snippets-cancel-new")
	snippetsRowScope     = tree.Sub(page, tree.Name("snippets-rows"))
)

var snippetLanguageChoices = []string{"", ".go", ".js", ".ts", ".py", ".json", ".sql", ".sh", ".md", ".xml", ".yaml"}

type snippetsUIState struct {
	open           bool
	loaded         bool
	items          []snippets.Snippet
	filtered       []int
	selected       int
	offset         int
	visible        int
	creating       bool
	editingIdx     int
	filter         *text.Editor
	newName        *text.Editor
	newPrefix      *text.Editor
	newLang        string
	newBody        *text.Editor
	bodyEditor     components.CodeEditor
	filterFocus    bool
	lastFilter     string
	lastChinese    bool
	clipboardCache string
}

func (state *model) snippetsStorePath() string {
	if state.sessionPath != "" {
		return filepath.Join(filepath.Dir(state.sessionPath), "snippets.json")
	}
	if state.preferencesPath != "" {
		return filepath.Join(filepath.Dir(state.preferencesPath), "snippets.json")
	}
	return ""
}

func (state *model) ensureSnippetsUI() *snippetsUIState {
	ui := state.snippetsUI
	if ui == nil {
		ui = &snippetsUIState{
			editingIdx: -1,
			filter:     text.NewEditor(""),
			newName:    text.NewEditor(""),
			newPrefix:  text.NewEditor(""),
			newBody:    text.NewEditor(""),
		}
		state.snippetsUI = ui
	}
	if !ui.loaded {
		items, _ := snippets.Load(state.snippetsStorePath())
		ui.items = items
		ui.loaded = true
	}
	return ui
}

func (state *model) snippetDisplayName(s snippets.Snippet) string {
	if !state.chineseUI || !s.Builtin {
		return s.Name
	}
	switch s.ID {
	case "builtin-go-err":
		return "Go 错误检查 (if err != nil)"
	case "builtin-json-api":
		return "JSON 接口标准响应体"
	case "builtin-sql-group":
		return "SQL 分组聚合查询"
	case "builtin-md-note":
		return "Markdown 日记头模板"
	case "builtin-bash-strict":
		return "Bash 严格模式脚本头"
	case "builtin-curl-json":
		return "cURL JSON POST 请求"
	case "builtin-docker-go":
		return "Dockerfile Go 多阶段构建"
	case "builtin-log-entry":
		return "带时间戳调试日志行"
	default:
		return s.Name
	}
}

func (state *model) openSnippetsDialog() {
	ui := state.ensureSnippetsUI()
	items, err := snippets.Load(state.snippetsStorePath())
	if err != nil {
		state.notice = state.tr("Snippets load failed: ", "代码片段加载失败：") + err.Error()
		state.showToastKind(state.notice, toastError)
		if !ui.loaded {
			ui.items = items
		}
	} else {
		ui.items = items
	}
	ui.loaded = true
	ui.open = true
	ui.creating = false
	ui.editingIdx = -1
	ui.filterFocus = true
	ui.lastFilter = "\x00"
	state.syncSnippetsFilter(ui)
	state.invalidator.Invalidate()
}

func (state *model) closeSnippetsDialog() {
	if state.snippetsUI != nil {
		state.snippetsUI.open = false
		state.snippetsUI.creating = false
		state.snippetsUI.editingIdx = -1
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) syncSnippetsFilter(ui *snippetsUIState) {
	q := ""
	if ui.filter != nil {
		q = strings.ToLower(strings.TrimSpace(ui.filter.String()))
	}
	if q == ui.lastFilter && ui.lastChinese == state.chineseUI && len(ui.filtered) > 0 {
		return
	}
	ui.lastFilter = q
	ui.lastChinese = state.chineseUI
	ui.filtered = ui.filtered[:0]
	for i, s := range ui.items {
		disp := state.snippetDisplayName(s)
		if q == "" || strings.Contains(strings.ToLower(s.Name), q) ||
			strings.Contains(strings.ToLower(disp), q) ||
			strings.Contains(strings.ToLower(s.Prefix), q) ||
			strings.Contains(strings.ToLower(s.Language), q) {
			ui.filtered = append(ui.filtered, i)
		}
	}
	if len(ui.filtered) == 0 {
		ui.selected = -1
	} else if ui.selected < 0 || ui.selected >= len(ui.filtered) {
		ui.selected = 0
	}
	ui.offset = 0
}

func (state *model) activeSnippetDoc() *document.Document {
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	return doc
}

func (state *model) snippetVarsForDoc(doc *document.Document, preview, needClipboard bool) snippets.Vars {
	vars := snippets.Vars{Now: time.Now()}
	if doc != nil {
		vars.Filename = doc.Name
		if doc.Editor != nil {
			sel := doc.Editor.Selection()
			if sel.Start != sel.End {
				s := doc.Editor.String()
				a, b := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
				if a >= 0 && b <= len(s) && a <= b {
					vars.Selection = s[a:b]
				}
			}
		}
	}
	if !preview && needClipboard && snippetClipboardRead != nil {
		if clip, err := snippetClipboardRead(); err == nil {
			vars.Clipboard = clip
		}
	}
	return vars
}

func (state *model) insertSelectedSnippet() {
	ui := state.snippetsUI
	if ui == nil {
		return
	}
	state.syncSnippetsFilter(ui)
	if ui.selected < 0 || ui.selected >= len(ui.filtered) {
		return
	}
	doc := state.activeSnippetDoc()
	if doc == nil || doc.Editor == nil || doc.LargeFile() != nil || state.isReadOnly(doc) {
		state.notice = state.tr("Active document is read-only or unavailable", "当前文档只读或不可编辑")
		return
	}
	s := ui.items[ui.filtered[ui.selected]]
	expanded, relCaret := snippets.Expand(s.Body, state.snippetVarsForDoc(doc, false, strings.Contains(s.Body, "${CLIPBOARD}")))
	sel := doc.Editor.Selection()
	start := doc.Editor.ByteOffset(sel.Start)
	end := doc.Editor.ByteOffset(sel.End)
	batch, err := doc.PrepareTargetEdits([]document.ReplacementEdit{{Start: start, End: end, Text: expanded}})
	if err != nil {
		state.notice = err.Error()
		return
	}
	if err := batch.Apply(); err != nil {
		state.notice = err.Error()
		return
	}
	targetByte := min(start+relCaret, len(doc.Editor.String()))
	doc.Editor.MoveTo(doc.Editor.RuneIndex(targetByte), false)
	state.codeEditor().Reveal(targetByte)
	state.notice = fmt.Sprintf(state.tr("Inserted snippet: %s", "已插入代码片段：%s"), state.snippetDisplayName(s))
	state.showToast(state.notice)
	state.closeSnippetsDialog()
}

func isSnippetTriggerByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func (state *model) tryExpandSnippetAtCaret(doc *document.Document, pane int) bool {
	if doc == nil || doc.Editor == nil || doc.LargeFile() != nil || doc.Lightweight() || state.isReadOnly(doc) || state.macroRecording || doc.Editor.CompositionActive() {
		return false
	}
	if pane >= 0 && pane < len(state.multiSelections) && (state.multiSelections[pane].active || state.rectangles[pane].active || state.rectangles[pane].pending) {
		return false
	}
	sel := doc.Editor.Selection()
	if sel.Start != sel.End {
		return false
	}
	src := doc.Editor.String()
	caretByte := doc.Editor.ByteOffset(sel.End)
	if caretByte <= 0 || caretByte > len(src) {
		return false
	}
	tokStart := caretByte
	for tokStart > 0 && isSnippetTriggerByte(src[tokStart-1]) {
		tokStart--
	}
	if caretByte-tokStart < 2 {
		return false
	}
	if tokStart > 0 {
		prev := src[tokStart-1]
		if prev != ' ' && prev != '\t' && prev != '\n' && prev != '\r' {
			return false
		}
	}
	prefix := src[tokStart:caretByte]
	ui := state.ensureSnippetsUI()
	lang := strings.ToLower(state.languageFor(doc))
	ext := strings.ToLower(filepath.Ext(doc.Name))
	matchedIdx := -1
	for i, s := range ui.items {
		if s.Prefix == prefix && s.Language != "" && (strings.EqualFold(s.Language, lang) || strings.EqualFold(s.Language, ext)) {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		for i, s := range ui.items {
			if s.Prefix == prefix && s.Language == "" {
				matchedIdx = i
				break
			}
		}
	}
	if matchedIdx < 0 {
		return false
	}
	s := ui.items[matchedIdx]
	lineStart := tokStart
	for lineStart > 0 && src[lineStart-1] != '\n' && src[lineStart-1] != '\r' {
		lineStart--
	}
	indent := ""
	if tokStart > lineStart {
		allWS := true
		for i := lineStart; i < tokStart; i++ {
			if src[i] != ' ' && src[i] != '\t' {
				allWS = false
				break
			}
		}
		if allWS {
			indent = src[lineStart:tokStart]
		}
	}
	body := strings.ReplaceAll(s.Body, "\r\n", "\n")
	if indent != "" && strings.Contains(body, "\n") {
		lines := strings.Split(body, "\n")
		for i := 1; i < len(lines); i++ {
			if lines[i] != "" || (i < len(lines)-1 && strings.Contains(lines[i], "$0")) {
				lines[i] = indent + lines[i]
			}
		}
		body = strings.Join(lines, "\n")
	}
	expanded, relCaret := snippets.Expand(body, state.snippetVarsForDoc(doc, false, strings.Contains(body, "${CLIPBOARD}")))
	batch, err := doc.PrepareTargetEdits([]document.ReplacementEdit{{Start: tokStart, End: caretByte, Text: expanded}})
	if err != nil {
		return false
	}
	if err := batch.Apply(); err != nil {
		return false
	}
	targetByte := min(tokStart+relCaret, len(doc.Editor.String()))
	doc.Editor.MoveTo(doc.Editor.RuneIndex(targetByte), false)
	state.codeEditorForPane(pane).Reveal(targetByte)
	state.notice = fmt.Sprintf(state.tr("Expanded snippet: %s", "已展开代码片段：%s"), state.snippetDisplayName(s))
	state.showToast(state.notice)
	return true
}

func (state *model) handleSnippetsKey(event gfx.KeyEvent) gfx.EventResult {
	ui := state.snippetsUI
	if ui == nil || !ui.open {
		return gfx.EventResult{Handled: true}
	}
	if event.Key == gfx.KeyEscape {
		if !event.Release {
			if ui.creating {
				ui.creating = false
				ui.editingIdx = -1
			} else {
				state.closeSnippetsDialog()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{Handled: true}
	}
	if !ui.creating {
		if event.Key == gfx.KeyUp || event.Key == gfx.KeyDown || event.Key == gfx.KeyEnter {
			if event.Release {
				return gfx.EventResult{Handled: true}
			}
			if event.Key == gfx.KeyEnter {
				if ui.selected >= 0 && ui.selected < len(ui.filtered) {
					state.insertSelectedSnippet()
					return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
				}
				return gfx.EventResult{Handled: true}
			}
			if len(ui.filtered) > 0 {
				step := 1
				if event.Key == gfx.KeyUp {
					step = -1
				}
				ui.selected = (ui.selected + step + len(ui.filtered)) % len(ui.filtered)
				if ui.selected < ui.offset {
					ui.offset = ui.selected
				} else if ui.visible > 0 && ui.selected >= ui.offset+ui.visible {
					ui.offset = ui.selected - ui.visible + 1
				}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if state.snippetFieldTarget(event.Target) != nil {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) snippetFieldTarget(id gfx.ID) *text.Editor {
	if state.snippetsUI == nil || !state.snippetsUI.open {
		return nil
	}
	switch id {
	case snippetsFilterID:
		return state.snippetsUI.filter
	case snippetsNameID:
		return state.snippetsUI.newName
	case snippetsPrefixID:
		return state.snippetsUI.newPrefix
	case snippetsBodyID:
		return state.snippetsUI.newBody
	}
	return nil
}

func (state *model) paintSnippetsDialog(canvas *gfx.Canvas, size gfx.Size) {
	ui := state.snippetsUI
	if ui == nil || !ui.open {
		return
	}
	state.syncSnippetsFilter(ui)
	palette := state.palette()
	surface := state.settingsColors()
	width, height := min(float32(820), max(0, size.Width-28)), min(float32(520), max(0, size.Height-36))
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       snippetsPanelID,
		EscapeID:      snippetsCloseID,
		HeaderCloseID: snippetsCloseID,
		BackdropLabel: state.tr("Snippets", "代码片段库"),
		Title:         state.tr("Code Snippets & Templates", "代码片段与模板库"),
		Subtitle:      state.tr("Type prefix + Tab in editor to expand · Supports ${DATE}, ${FILENAME}, ${SELECTION}, $0", "编辑器内输入触发词按 Tab 快速展开 · 支持 ${DATE}、${FILENAME}、${SELECTION} 与 $0 光标落点"),
		Icon:          sparklesIcon,
		Width:         width,
		Height:        height,
		TrapFocus:     true,
		OnClose:       state.closeSnippetsDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	width, height = shell.Width, shell.Height

	bodyTop := y + 54
	bodyH := max(120, height-68)
	leftW := min(float32(272), max(180, width*0.35))
	leftX := x + 16

	// Left filter + New button
	newBtnW := state.settingsButtonWidth(canvas, state.tr("New", "新建"))
	newBtnRect := gfx.Rect{X: leftX + leftW - newBtnW, Y: bodyTop, Width: newBtnW, Height: 28}
	filterRect := gfx.Rect{X: leftX, Y: bodyTop, Width: leftW - newBtnW - 6, Height: 28}
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 28, state.interfaceSize(11), 7
	theme.Border, theme.Ring = surface.border, surface.accent
	theme.Background, theme.Foreground = surface.card, palette.text
	components.PaintInput(canvas, theme, filterRect, components.InputSnapshot{
		ID: snippetsFilterID, Label: state.tr("Filter snippets", "搜索片段"), Placeholder: state.tr("Search name or prefix…", "搜索名称或触发词…"), Value: ui.filter.String(), PlatformEditing: canvas.Focused() == snippetsFilterID,
	})
	if ui.filterFocus {
		canvas.RequestFocus(snippetsFilterID)
		ui.filterFocus = false
	}
	if state.settingsButton(canvas, snippetsNewBtnID, newBtnRect, state.tr("New", "新建"), false) {
		if ui.creating && ui.editingIdx < 0 {
			ui.creating = false
		} else {
			ui.creating = true
			ui.editingIdx = -1
			ui.newLang = ""
			ui.newName, ui.newPrefix, ui.newBody = text.NewEditor(""), text.NewEditor(""), text.NewEditor("")
		}
	}

	listBox := gfx.Rect{X: leftX, Y: bodyTop + 36, Width: leftW, Height: max(60, bodyH-36)}
	canvas.RoundedBorder(listBox, 10, 1, surface.border, surface.card)
	canvas.HitWithOptions(snippetsListID, listBox, state.tr("Snippet list", "代码片段列表"), gfx.HitOptions{Role: gfx.RoleGroup})

	if len(ui.filtered) == 0 {
		state.interfaceLabel(canvas, state.tr("No matching snippets", "未找到匹配的代码片段"), listBox.Inset(gfx.All(12)), palette.muted, 11)
	} else {
		rowH := float32(44)
		ui.visible = max(1, int((listBox.Height-8)/rowH))
		ui.offset = min(ui.offset, max(0, len(ui.filtered)-ui.visible))
		canvas.Clip(listBox.Inset(gfx.All(4)))
		for i := 0; i < ui.visible && ui.offset+i < len(ui.filtered); i++ {
			idx := ui.offset + i
			s := ui.items[ui.filtered[idx]]
			id := snippetsRowScope.At(idx)
			row := gfx.Rect{X: listBox.X + 4, Y: listBox.Y + 4 + float32(i)*rowH, Width: listBox.Width - 8, Height: rowH - 2}
			selected := idx == ui.selected && !ui.creating
			if selected {
				canvas.RoundedBorder(row, 7, 1, surface.accentBorder, surface.accentSoft)
			} else if canvas.Hovered() == id {
				canvas.Rounded(row, 7, surface.tile)
			}
			prefixW := float32(0)
			if s.Prefix != "" {
				pw := min(float32(78), canvas.TextWidthWeight(s.Prefix, 10, gfx.WeightMedium)+12)
				pRect := gfx.Rect{X: row.X + row.Width - pw - 8, Y: row.Y + 11, Width: pw, Height: 20}
				canvas.Rounded(pRect, 5, surface.tile)
				canvas.LabelCenter(canvas.FitLine(s.Prefix, 10, gfx.WeightMedium, pw-6), pRect, gfx.TextStyle{Size: 10, Color: surface.accent, Mono: true})
				prefixW = pw + 12
			}
			dispName := state.snippetDisplayName(s)
			state.settingsLabel(canvas, dispName, gfx.Rect{X: row.X + 10, Y: row.Y + 5, Width: max(20, row.Width-16-prefixW), Height: 17}, palette.text, 12, gfx.WeightMedium)
			langLabel := s.Language
			if langLabel == "" {
				langLabel = state.tr("All languages", "通用模板")
			}
			if !s.Builtin {
				langLabel += " · " + state.tr("Custom", "自定义")
			}
			state.interfaceLabel(canvas, langLabel, gfx.Rect{X: row.X + 10, Y: row.Y + 23, Width: max(20, row.Width-16-prefixW), Height: 14}, palette.muted, 10)
			canvas.HitWithOptions(id, row, dispName, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected})
			if canvas.Clicked(id) {
				ui.selected = idx
				ui.creating = false
				ui.editingIdx = -1
			}
		}
		canvas.Unclip()
	}

	// Right column: Create form or Live Variable-Expanded Preview
	rightX := leftX + leftW + 12
	rightW := max(140, width-32-leftW-12)
	rightBox := gfx.Rect{X: rightX, Y: bodyTop, Width: rightW, Height: bodyH}
	canvas.RoundedBorder(rightBox, 10, 1, surface.border, surface.card)

	if ui.creating {
		formTitle := state.tr("Create Custom Snippet", "新建自定义代码片段")
		if ui.editingIdx >= 0 {
			formTitle = state.tr("Edit Custom Snippet", "编辑自定义代码片段")
		}
		state.settingsLabel(canvas, formTitle, gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 12, Width: rightBox.Width - 28, Height: 20}, palette.text, 13.5, gfx.WeightSemibold)
		state.interfaceLabel(canvas, state.tr("Name", "片段名称"), gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 42, Width: 120, Height: 16}, palette.muted, 11)
		components.PaintInput(canvas, theme, gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 60, Width: rightBox.Width - 28, Height: 28}, components.InputSnapshot{
			ID: snippetsNameID, Label: state.tr("Snippet name", "片段名称"), Placeholder: state.tr("e.g. HTTP Error Guard", "例如：接口错误处理"), Value: ui.newName.String(), PlatformEditing: canvas.Focused() == snippetsNameID,
		})
		halfFieldW := max(60, (rightBox.Width-36)/2)
		state.interfaceLabel(canvas, state.tr("Prefix", "触发词"), gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 96, Width: halfFieldW, Height: 16}, palette.muted, 11)
		components.PaintInput(canvas, theme, gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 114, Width: halfFieldW, Height: 28}, components.InputSnapshot{
			ID: snippetsPrefixID, Label: state.tr("Snippet prefix", "触发词"), Placeholder: state.tr("e.g. herr", "例如：herr"), Value: ui.newPrefix.String(), PlatformEditing: canvas.Focused() == snippetsPrefixID,
		})
		langX := rightBox.X + 14 + halfFieldW + 8
		state.interfaceLabel(canvas, state.tr("Language", "适用语言"), gfx.Rect{X: langX, Y: rightBox.Y + 96, Width: halfFieldW, Height: 16}, palette.muted, 11)
		langDisp := ui.newLang
		if langDisp == "" {
			langDisp = state.tr("All languages", "全部语言")
		}
		if state.settingsButton(canvas, snippetsLangID, gfx.Rect{X: langX, Y: rightBox.Y + 114, Width: halfFieldW, Height: 28}, langDisp+" ▾", false) {
			cur := 0
			for i, opt := range snippetLanguageChoices {
				if opt == ui.newLang {
					cur = i
					break
				}
			}
			ui.newLang = snippetLanguageChoices[(cur+1)%len(snippetLanguageChoices)]
		}
		state.interfaceLabel(canvas, state.tr("Body (multiline · ${DATE}, ${SELECTION}, $0)", "多行模板正文（支持 ${DATE}、${SELECTION}、$0）"), gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 150, Width: rightBox.Width - 28, Height: 16}, palette.muted, 11)
		bodyRect := gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 168, Width: rightBox.Width - 28, Height: max(76, rightBox.Height-226)}
		canvas.RoundedBorder(bodyRect, 6, 1, surface.border, palette.editorBackground)
		edTheme := state.editorTheme()
		edTheme.Border = palette.muted
		edTheme.Metrics.RadiusControl, edTheme.Metrics.FontSizeM = 5, 12
		bodyVal := ui.newBody.String()
		bodySel := ui.newBody.Selection()
		bodyComp, bodyComposing := ui.newBody.Composition()
		bodySnap := components.CodeEditorSnapshot{
			ID:                    snippetsBodyID,
			Label:                 state.tr("Snippet body", "片段内容"),
			Value:                 bodyVal,
			ShowCaret:             bodySel.Start == bodySel.End,
			Caret:                 ui.newBody.ByteOffset(ui.newBody.Caret()),
			CaretColor:            palette.accent,
			SelectionStart:        ui.newBody.ByteOffset(bodySel.Start),
			SelectionEnd:          ui.newBody.ByteOffset(bodySel.End),
			FontSize:              12,
			TabWidth:              state.tabWidth,
			Wrap:                  true,
			LineNumbers:           true,
			MonoFace:              state.editorMonoFace(),
			ScrollbarID:           snippetsBodyScrollID,
			HorizontalScrollbarID: snippetsBodyHorizID,
			Language:              ui.newLang,
			Highlight:             state.syntax.Highlight,
		}
		if bodyComposing {
			bodySnap.CompositionStart = ui.newBody.ByteOffset(bodyComp.Start)
			bodySnap.CompositionEnd = ui.newBody.ByteOffset(bodyComp.End)
		}
		if ui.newLang != "" {
			state.renderTheme.ApplyColors(ui.newLang, &bodySnap, nil)
		}
		ui.bodyEditor.Paint(canvas, edTheme, bodyRect.Inset(gfx.All(1)), bodySnap)
		saveLabel := state.tr("Save Snippet", "保存片段")
		cancelLabel := state.tr("Cancel", "取消")
		saveW := state.settingsButtonWidth(canvas, saveLabel)
		cancelW := state.settingsButtonWidth(canvas, cancelLabel)
		saveRect := gfx.Rect{X: rightBox.X + rightBox.Width - 14 - saveW, Y: rightBox.Y + rightBox.Height - 40, Width: saveW, Height: 28}
		cancelRect := gfx.Rect{X: saveRect.X - 8 - cancelW, Y: saveRect.Y, Width: cancelW, Height: 28}
		if state.settingsButton(canvas, snippetsCancelNewID, cancelRect, cancelLabel, false) {
			ui.creating = false
			ui.editingIdx = -1
		}
		if state.settingsButton(canvas, snippetsSaveNewID, saveRect, saveLabel, true) {
			name := strings.TrimSpace(ui.newName.String())
			body := ui.newBody.String()
			if name == "" || strings.TrimSpace(body) == "" {
				state.notice = state.tr("Name and body are required", "请填写片段名称和内容")
			} else {
				prevItems := slices.Clone(ui.items)
				nextItems := slices.Clone(ui.items)
				if ui.editingIdx >= 0 && ui.editingIdx < len(nextItems) && !nextItems[ui.editingIdx].Builtin {
					nextItems[ui.editingIdx].Name = name
					nextItems[ui.editingIdx].Prefix = strings.TrimSpace(ui.newPrefix.String())
					nextItems[ui.editingIdx].Language = ui.newLang
					nextItems[ui.editingIdx].Body = body
				} else {
					created := snippets.Snippet{
						ID:       fmt.Sprintf("custom-%d", time.Now().UnixNano()),
						Name:     name,
						Prefix:   strings.TrimSpace(ui.newPrefix.String()),
						Language: ui.newLang,
						Body:     body,
					}
					nextItems = append([]snippets.Snippet{created}, nextItems...)
				}
				if err := snippets.Save(state.snippetsStorePath(), nextItems); err != nil {
					ui.items = prevItems
					state.notice = state.tr("Snippets not saved: ", "代码片段保存失败：") + err.Error()
					state.showToastKind(state.notice, toastError)
				} else {
					ui.items = nextItems
					ui.newLang = ""
					ui.newName, ui.newPrefix, ui.newBody = text.NewEditor(""), text.NewEditor(""), text.NewEditor("")
					wasEdit := ui.editingIdx >= 0
					ui.creating = false
					ui.editingIdx = -1
					ui.lastFilter = "\x00"
					state.syncSnippetsFilter(ui)
					if !wasEdit {
						ui.selected = 0
					}
				}
			}
		}
	} else if ui.selected >= 0 && ui.selected < len(ui.filtered) {
		s := ui.items[ui.filtered[ui.selected]]
		state.settingsLabel(canvas, state.snippetDisplayName(s), gfx.Rect{X: rightBox.X + 16, Y: rightBox.Y + 14, Width: rightBox.Width - 32, Height: 20}, palette.text, 14, gfx.WeightSemibold)
		expanded, _ := snippets.Expand(s.Body, state.snippetVarsForDoc(state.activeSnippetDoc(), true, false))
		previewArea := gfx.Rect{X: rightBox.X + 14, Y: rightBox.Y + 44, Width: rightBox.Width - 28, Height: max(60, rightBox.Height-102)}
		canvas.RoundedBorder(previewArea, 8, 1, surface.border, palette.editorBackground)
		canvas.Clip(previewArea.Inset(gfx.All(8)))
		lines := strings.Split(strings.ReplaceAll(expanded, "\r\n", "\n"), "\n")
		maxLines := min(len(lines), max(1, int((previewArea.Height-14)/17)))
		for i := 0; i < maxLines; i++ {
			lr := gfx.Rect{X: previewArea.X + 10, Y: previewArea.Y + 8 + float32(i)*17, Width: previewArea.Width - 20, Height: 17}
			canvas.Label(canvas.FitLine(lines[i], 11.5, gfx.WeightRegular, lr.Width), lr, gfx.TextStyle{Size: 11.5, Color: palette.editorForeground, Mono: true})
		}
		canvas.Unclip()

		insLabel := state.tr("Insert Snippet", "插入片段")
		insW := state.settingsButtonWidth(canvas, insLabel)
		insRect := gfx.Rect{X: rightBox.X + rightBox.Width - 14 - insW, Y: rightBox.Y + rightBox.Height - 40, Width: insW, Height: 28}
		btnCursorX := insRect.X - 8
		if !s.Builtin {
			delLabel := state.tr("Delete", "删除")
			delW := state.settingsButtonWidth(canvas, delLabel)
			delRect := gfx.Rect{X: btnCursorX - delW, Y: insRect.Y, Width: delW, Height: 28}
			btnCursorX = delRect.X - 8
			if state.settingsButton(canvas, snippetsDeleteID, delRect, delLabel, false) {
				targetIdx := ui.filtered[ui.selected]
				nextItems := slices.Clone(ui.items)
				nextItems = append(nextItems[:targetIdx], nextItems[targetIdx+1:]...)
				if err := snippets.Save(state.snippetsStorePath(), nextItems); err != nil {
					state.notice = state.tr("Snippets not saved: ", "代码片段保存失败：") + err.Error()
					state.showToastKind(state.notice, toastError)
				} else {
					ui.items = nextItems
					ui.lastFilter = "\x00"
					state.syncSnippetsFilter(ui)
				}
			}
		}
		editLabel := state.tr("Edit", "编辑")
		if s.Builtin {
			editLabel = state.tr("Customize", "克隆编辑")
		}
		editW := state.settingsButtonWidth(canvas, editLabel)
		editRect := gfx.Rect{X: btnCursorX - editW, Y: insRect.Y, Width: editW, Height: 28}
		if state.settingsButton(canvas, snippetsEditID, editRect, editLabel, false) {
			ui.creating = true
			if s.Builtin {
				ui.editingIdx = -1
				ui.newName = text.NewEditor(state.snippetDisplayName(s) + state.tr(" (Custom)", "（自定义）"))
			} else {
				ui.editingIdx = ui.filtered[ui.selected]
				ui.newName = text.NewEditor(s.Name)
			}
			ui.newLang = s.Language
			ui.newPrefix = text.NewEditor(s.Prefix)
			ui.newBody = text.NewEditor(s.Body)
		}
		if state.settingsButton(canvas, snippetsInsertID, insRect, insLabel, true) {
			state.insertSelectedSnippet()
		}
	}
}
