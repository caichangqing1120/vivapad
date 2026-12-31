package main

import (
	"fmt"
	"path/filepath"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/regexengine"
	"vivapad/internal/syntax"
)

var (
	findAllOpenID         = tree.ID(page, "find-all-open")
	filesHeaderCloseID    = tree.ID(page, "files-header-close")
	filesSheetID          = tree.ID(page, "files-sheet")
	searchToggleReplaceID = tree.ID(page, "search-toggle-replace")
	findNewlineBtnID      = tree.ID(page, "find-insert-newline")
	replaceNewlineBtnID   = tree.ID(page, "replace-insert-newline")
	replaceFileCheckScope = tree.Sub(page, tree.Name("replace-file-checks"))
	bottomDockTabScope    = tree.Sub(page, tree.Name("bottom-dock-tabs"))
)

func (state *model) paintModernCheckbox(canvas *gfx.Canvas, palette *themePalette, box gfx.Rect, checked bool) {
	if checked {
		canvas.RoundedBorder(box, 3, 1, palette.accent, palette.accent)
		markColor := palette.activeTab
		if state.renderTheme != syntax.ClassicLight {
			markColor = palette.editorBackground
		}
		canvas.DrawIcon(checkIcon, box.Inset(gfx.All(1)), markColor)
		return
	}
	canvas.RoundedBorder(box, 3, 1, palette.border, palette.popup)
}

func (state *model) paintSearch(canvas *gfx.Canvas, width, y float32) {
	palette := state.palette()
	surface := state.settingsColors()
	panelH := state.searchPanelHeight()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: panelH}, surface.sidebar)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, surface.border)
	card := gfx.Rect{X: 8, Y: y + 4, Width: max(40, width-16), Height: max(32, panelH-8)}
	canvas.Elevate(card, 9, gfx.ShadowXS)
	canvas.RoundedBorder(card, 9, 1, surface.border, surface.card)
	collapsed := state.searchReplaceCollapsed()
	if collapsed && state.searchAssist.popover == searchPopoverReplaceHistory {
		state.searchAssist.popover = searchPopoverNone
	}
	showNLBtn := width >= 780
	extraBtnsW := float32(0)
	if showNLBtn {
		extraBtnsW = 24
	}
	nextW, prevW := float32(64), float32(74)
	allW, openW := float32(116), float32(132)
	repW, repAllW, repOpenW := float32(70), float32(87), float32(88)
	compactActions := width < 900
	if compactActions {
		nextW, prevW = 28, 28
		if width < 600 {
			allW, openW = 28, 32
		} else {
			allW, openW = 82, 104
			if width < 700 {
				allW, openW = 58, 80
			}
		}
		repW, repAllW, repOpenW = 28, 28, 28
	}
	const labelX, labelW, inputX = float32(36), float32(56), float32(92)
	badgeReserve := float32(72)
	if width < 640 {
		badgeReserve = 58
	}
	row1ButtonsW := nextW + prevW + allW + openW + 20
	fieldWidth := min(330, max(108, width-inputX-30-extraBtnsW-row1ButtonsW-badgeReserve-35))
	fieldTheme := state.uiTheme()
	fieldTheme.Metrics.ControlHeight, fieldTheme.Metrics.FontSizeM, fieldTheme.Metrics.RadiusControl = 26, 12, 6
	fieldTheme.Border, fieldTheme.Ring = surface.btnBorder, palette.accent
	fieldTheme.Background, fieldTheme.Foreground = palette.inputBackground, palette.text

	toggleRect := gfx.Rect{X: 12, Y: y + 7, Width: 20, Height: 25}
	toggleBg := surface.btnBg
	if canvas.Hovered() == searchToggleReplaceID {
		toggleBg = surface.btnHoverBg
	}
	canvas.RoundedBorder(toggleRect, 5, 1, surface.btnBorder, toggleBg)
	toggleIcon := downIcon
	toggleLabel := state.tr("Hide Replace", "收起替换行")
	if collapsed {
		toggleIcon = rightIcon
		toggleLabel = state.tr("Show Replace", "展开替换行")
	}
	canvas.DrawIcon(toggleIcon, centeredIconBounds(toggleRect, 12), palette.muted)
	canvas.HitWithOptions(searchToggleReplaceID, toggleRect, toggleLabel, gfx.HitOptions{
		Role: gfx.RoleButton, Expanded: !collapsed, Hint: toggleLabel, SkipFocus: true,
	})
	if canvas.Clicked(searchToggleReplaceID) {
		state.setSearchReplaceCollapsed(!collapsed)
		collapsed = state.searchReplaceCollapsed()
		if collapsed {
			if state.searchAssist.popover == searchPopoverReplaceHistory {
				state.searchAssist.popover = searchPopoverNone
			}
			switch canvas.Focused() {
			case replacementID, replaceNewlineBtnID, replaceHistoryBtnID, replaceID, replaceAllID, replaceOpenID:
				canvas.RequestFocus(queryID)
			}
		} else if state.query.String() != "" {
			canvas.RequestFocus(replacementID)
		}
	}

	paintField := func(id, histID, nlID gfx.ID, histKind searchPopoverKind, editor *text.Editor, row float32, label, histHint string) {
		label = state.preferenceText(label)
		state.interfaceLabel(canvas, label, gfx.Rect{X: labelX, Y: y + row, Width: labelW, Height: 26}, palette.text, 12)
		components.PaintInput(canvas, fieldTheme, gfx.Rect{X: inputX, Y: y + row, Width: fieldWidth, Height: 25}, components.InputSnapshot{
			ID: id, Label: label, Value: editor.String(), PlatformEditing: canvas.Focused() == id,
		})
		hx := inputX + fieldWidth + 2
		if showNLBtn {
			nlRect := gfx.Rect{X: hx, Y: y + row, Width: 22, Height: 25}
			bg := surface.btnBg
			if canvas.Hovered() == nlID {
				bg = surface.btnHoverBg
			}
			canvas.RoundedBorder(nlRect, 5, 1, surface.btnBorder, bg)
			canvas.LabelCenter("↵", nlRect, gfx.TextStyle{Size: 11, Color: palette.muted})
			nlHint := state.tr("Insert newline (multi-line search)", "插入换行符（多行查找替换）")
			canvas.HitWithOptions(nlID, nlRect, nlHint, gfx.HitOptions{Role: gfx.RoleButton, Hint: nlHint, SkipFocus: true})
			if canvas.Clicked(nlID) {
				editor.Insert("\n")
				if id == queryID && state.searchOpen {
					state.livePreviewFindMatch()
				}
				canvas.RequestFocus(id)
			}
			hx += 24
		}
		state.paintSearchHistoryButton(canvas, histID, histKind, gfx.Rect{X: hx, Y: y + row, Width: 22, Height: 25}, histHint)
	}
	paintField(queryID, findHistoryBtnID, findNewlineBtnID, searchPopoverFindHistory, state.query, 7, "Find:", state.tr("Find History", "查找历史"))
	if !collapsed {
		paintField(replacementID, replaceHistoryBtnID, replaceNewlineBtnID, searchPopoverReplaceHistory, state.replacement, 35, "Replace:", state.tr("Replace History", "替换历史"))
	}
	if state.searchFocusPending {
		canvas.RequestFocus(queryID)
		state.searchFocusPending = false
	}
	actionBaseX := inputX + fieldWidth + 30 + extraBtnsW
	x := actionBaseX
	searchAction := func(id gfx.ID, label string, top float32, buttonWidth float32, primary bool, glyph string) bool {
		display := state.preferenceText(label)
		bounds := gfx.Rect{X: x, Y: y + top, Width: buttonWidth, Height: 25}
		background, borderColor, textColor, weight := surface.btnBg, surface.btnBorder, surface.btnText, gfx.WeightRegular
		if primary {
			background, borderColor, textColor, weight = surface.primaryBg, surface.primaryBg, surface.primaryText, gfx.WeightMedium
		}
		if canvas.Hovered() == id {
			if primary {
				background = surface.primaryHoverBg
			} else {
				background = surface.btnHoverBg
			}
		}
		canvas.RoundedBorder(bounds, 7, 1, borderColor, background)
		if compactActions && buttonWidth <= 32 {
			canvas.LabelCenter(glyph, bounds, gfx.TextStyle{Size: 13, Weight: weight, Color: textColor})
		} else {
			caption := display
			if id == findAllCurrentID {
				caption = state.tr("Find in Current", "查找当前文档")
			}
			if id == findAllOpenID {
				caption = state.tr("Find in All Open", "查找所有打开文档")
			}
			if width < 700 && id == findAllCurrentID {
				caption = state.tr("Current", "当前文档")
			}
			if width < 700 && id == findAllOpenID {
				caption = state.tr("All Open", "所有打开文档")
			}
			canvas.LabelCenter(canvas.FitLine(caption, 11, weight, bounds.Width-8), bounds, gfx.TextStyle{Size: 11, Weight: weight, Color: textColor})
		}
		x += buttonWidth + 5
		canvas.HitWithOptions(id, bounds, display, gfx.HitOptions{Role: gfx.RoleButton, Hint: display})
		return canvas.Clicked(id)
	}
	if searchAction(findNextID, "Next", 7, nextW, true, "↓") {
		state.find(false)
	}
	if searchAction(findPreviousID, "Previous", 7, prevW, false, "↑") {
		state.find(true)
	}
	if searchAction(findAllCurrentID, "Find All in Current Document", 7, allW, false, "≡") {
		state.findAllCurrent()
	}
	if searchAction(findAllOpenID, "Find All in Open Documents", 7, openW, false, "≡+") {
		state.findAllOpenDocuments()
	}
	if avail := (width - 35) - (x + 6); avail >= 50 {
		if current, total, ok := state.searchMatchCount(); ok {
			countText, countColor := state.tr("No results", "无结果"), palette.danger
			if total == 0 && len(state.space.Documents) > 1 {
				countText = state.tr("0 in file", "当前文件 0")
			}
			if total > 0 {
				countColor = palette.muted
				if current > 0 {
					countText = fmt.Sprintf("%d / %d", current, total)
				} else {
					countText = fmt.Sprintf(state.tr("%d matches", "%d 处"), total)
				}
			}
			badgeWidth := min(avail, max(48, canvas.TextWidth(countText, 11)+12))
			badgeBounds := gfx.Rect{X: x + 6, Y: y + 9, Width: badgeWidth, Height: 21}
			canvas.RoundedBorder(badgeBounds, 4, 1, palette.chromeLine, palette.toolbar)
			canvas.LabelCenter(canvas.FitLine(countText, 11, gfx.WeightRegular, badgeWidth-8), badgeBounds, gfx.TextStyle{Size: 11, Color: countColor})
		}
	}
	if !collapsed {
		x = actionBaseX
		if searchAction(replaceID, "Replace", 35, repW, false, "↔") {
			state.replaceCurrentAndFindNext()
		}
		if searchAction(replaceAllID, "Replace All", 35, repAllW, false, "↔∗") {
			state.replaceAllInCurrentDoc()
		}
		if searchAction(replaceOpenID, "Replace Open", 35, repOpenW, false, "↔⤢") {
			state.replaceAllOpenDocuments()
		}
	}
	optionY := y + 63
	guidanceY := y
	if collapsed {
		optionY -= searchReplaceRowHeight
		guidanceY -= searchReplaceRowHeight
	}
	type searchOptItem struct {
		id      gfx.ID
		label   string
		hint    string
		checked *bool
	}
	options := []searchOptItem{
		{matchCaseID, "Match case", "Alt+C", &state.searchOptions.MatchCase},
		{wholeWordID, "Whole word", "Alt+W", &state.searchOptions.WholeWord},
		{regexID, "Regular expression", "Alt+R", &state.searchOptions.Regex},
		{preserveCaseID, state.tr("Preserve case", "保留大小写"), "Alt+P", &state.searchOptions.PreserveCase},
		{searchInSelectionID, "In selection", "Alt+L", &state.searchInSelection},
	}
	optX := float32(12)
	maxOptX := width - 16
	optFontSize := state.interfaceSize(11)
	for _, option := range options {
		label := state.preferenceText(option.label)
		span := max(float32(72), canvas.TextWidth(label, optFontSize)+26)
		if option.id == regexID {
			span = max(span, 132)
		}
		if optX+span > maxOptX {
			break
		}
		box := gfx.Rect{X: optX, Y: optionY + 4, Width: 14, Height: 14}
		state.paintModernCheckbox(canvas, palette, box, *option.checked)
		state.interfaceLabel(canvas, label, gfx.Rect{X: optX + 20, Y: optionY, Width: span - 20, Height: 22}, palette.text, 11)
		canvas.HitWithOptions(option.id, gfx.Rect{X: optX, Y: optionY, Width: span, Height: 22}, label, gfx.HitOptions{
			Role: gfx.RoleCheckbox, Checked: *option.checked, Hint: label + " (" + option.hint + ")",
		})
		if canvas.Clicked(option.id) {
			*option.checked = !*option.checked
			if option.id == searchInSelectionID {
				state.setSearchInSelection(state.searchInSelection)
			}
			if option.id == matchCaseID || option.id == wholeWordID || option.id == regexID {
				state.livePreviewFindMatch()
			}
		}
		optX += span + 10
	}
	state.paintSearchGuidance(canvas, width, guidanceY)
	closeBounds := gfx.Rect{X: width - 29, Y: y + 6, Width: 22, Height: 22}
	canvas.DrawIcon(closeIcon, controlIconBounds(closeBounds), palette.muted)
	if hitButton(canvas, searchCloseID, closeBounds, state.preferenceText("Close search")) {
		state.searchOpen = false
		if state.largeSearch != nil {
			doc := state.largeSearch.doc
			state.cancelLargeSearch()
			state.setLargeSearchNotice(doc, "Search canceled")
		}
	}
}

func (state *model) submitGoTo() gfx.ID {
	state.goToLine()
	if state.goToOpen {
		return goToFieldID
	}
	return state.commandEditorFocusID()
}

func (state *model) paintGoTo(canvas *gfx.Canvas, width, y float32) {
	palette := state.palette()
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: goToHeight}, palette.menuBar)
	canvas.Fill(gfx.Rect{Y: y, Width: width, Height: 1}, palette.border)
	state.interfaceLabel(canvas, state.preferenceText("Go to line:"), gfx.Rect{X: 12, Y: y + 8, Width: 76, Height: 26}, palette.text, 12)
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 26, 12, 6
	components.PaintInput(canvas, theme, gfx.Rect{X: 90, Y: y + 8, Width: 160, Height: 26}, components.InputSnapshot{
		ID: goToFieldID, Label: state.preferenceText("Line number"), Value: state.goToField.String(), PlatformEditing: canvas.Focused() == goToFieldID,
	})
	button := gfx.Rect{X: 259, Y: y + 8, Width: 48, Height: 26}
	canvas.RoundedBorder(button, 6, 1, palette.border, palette.toolbar)
	canvas.LabelCenter(state.preferenceText("Go"), button, gfx.TextStyle{Size: 12, Color: palette.text})
	if hitButton(canvas, goToButtonID, button, state.preferenceText("Go to line")) {
		canvas.RequestFocus(state.submitGoTo())
	}
	closeBounds := gfx.Rect{X: width - 29, Y: y + 9, Width: 22, Height: 22}
	canvas.DrawIcon(closeIcon, controlIconBounds(closeBounds), palette.muted)
	if hitButton(canvas, goToCloseID, closeBounds, state.preferenceText("Close go to line")) {
		state.goToOpen = false
		canvas.RequestFocus(state.commandEditorFocusID())
	}
}

func (state *model) paintFilesDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	surface := state.settingsColors()
	canvas.SetEscapeTarget(filesCancelID)
	// True modeless floating window: do not register a fullscreen backdrop so the
	// user can continue clicking and scrolling the editor behind/around the dialog.
	canvas.PushLayer(2)
	width, height, shift := min(560, size.Width-32), float32(346), float32(0)
	if size.Width >= 920 {
		width = min(640, size.Width-32)
	} else if size.Width < 700 {
		width = min(608, size.Width-16)
	}
	title := "Find in Files"
	if state.filesReplaceMode {
		height, shift, title = 384, 38, "Replace in Files"
	}
	topChrome := state.topChromeHeight() + 10
	topSafe := max(float32(16), state.topChromeHeight(), state.customTitlebarTopClearance(canvas, 8))
	compact := size.Height > 0 && size.Height < topSafe+height+12
	ctrlH := float32(26)
	findOff, repOff, dirOff, patOff, encOff, recOff, optOff, msgOff, msgH, btnOff, btnH := float32(45), float32(81), float32(81+shift), float32(117+shift), float32(151+shift), float32(183+shift), float32(215+shift), float32(244+shift), float32(48), float32(301+shift), float32(29)
	if compact {
		ctrlH = 24
		shift = 0
		if state.filesReplaceMode {
			shift = 28
		}
		findOff = 40
		repOff = 68
		dirOff = 68 + shift
		patOff = 96 + shift
		encOff = 124 + shift
		recOff = 150 + shift
		optOff = 175 + shift
		msgOff = 200 + shift
		msgH = 34
		btnOff = 238 + shift
		btnH = 26
		height = 274 + shift
	}
	x := max(16, size.Width-width-20)
	y := max(topSafe, min(max(topSafe, topChrome), size.Height-height-36))
	if size.Width < 760 {
		x = (size.Width - width) / 2
		y = max(topSafe, min(max(topSafe, (size.Height-height)/2), max(topSafe, size.Height-height-8)))
	}
	shell := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.Elevate(shell, 12, gfx.ShadowLG)
	canvas.RoundedBorder(shell, 12, 1, surface.accentBorder, surface.canvas)
	canvas.HitWithOptions(filesSheetID, shell, state.preferenceText(title), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	headerTop := float32(12)
	if compact {
		headerTop = 9
	}
	state.settingsLabel(canvas, state.preferenceText(title), gfx.Rect{X: x + 18, Y: y + headerTop, Width: width - 68, Height: 26}, palette.text, 15, gfx.WeightSemibold)
	if state.paintDialogHeaderClose(canvas, filesHeaderCloseID, gfx.Rect{X: x + width - 42, Y: y + headerTop, Width: 26, Height: 26}, state.tr("Close", "关闭")) {
		state.cancelFilesDialog()
		canvas.RequestFocus(state.commandEditorFocusID())
		canvas.PopLayer()
		return
	}
	fieldTheme := state.uiTheme()
	fieldTheme.Metrics.ControlHeight, fieldTheme.Metrics.FontSizeM, fieldTheme.Metrics.RadiusControl = ctrlH, 12, 6
	fieldTheme.Border, fieldTheme.Ring = palette.border, palette.accent
	fieldTheme.Background, fieldTheme.Foreground = palette.inputBackground, palette.text
	field := func(id gfx.ID, label, value string, offset, fieldWidth float32) {
		label = state.preferenceText(label)
		state.interfaceLabel(canvas, label, gfx.Rect{X: x + 18, Y: y + offset, Width: 76, Height: ctrlH}, palette.text, 12)
		focused := canvas.Focused() == id
		display := value
		if !focused {
			display = canvas.FitLine(value, fieldTheme.Metrics.FontSizeM, gfx.WeightRegular, max(12, fieldWidth-28))
		}
		components.PaintInput(canvas, fieldTheme, gfx.Rect{X: x + 94, Y: y + offset, Width: fieldWidth, Height: ctrlH}, components.InputSnapshot{
			ID: id, Label: label, Value: value, DisplayValue: display, PlatformEditing: focused,
		})
	}
	field(queryID, "Find:", state.query.String(), findOff, width-116)
	if state.filesReplaceMode {
		field(replacementID, "Replace:", state.replacement.String(), repOff, width-116)
	}
	field(filesRootID, "Directory:", state.filesRoot.String(), dirOff, width-201)
	filterW := min(176, max(100, (width-116-76)/2))
	field(filesPatternID, "Filter:", state.filesPattern.String(), patOff, filterW)
	if state.filesExclude == nil {
		state.filesExclude = text.NewEditor("")
	}
	exLabelX := x + 94 + filterW + 10
	exLabelW := float32(58)
	exFieldX := exLabelX + exLabelW
	exFieldW := max(84, (x+width-22)-exFieldX)
	exLabel := state.tr("Exclude:", "排除：")
	state.interfaceLabel(canvas, exLabel, gfx.Rect{X: exLabelX, Y: y + patOff, Width: exLabelW, Height: ctrlH}, palette.text, 12)
	exVal := state.filesExclude.String()
	exFocused := canvas.Focused() == filesExcludeID
	exDisp := exVal
	if !exFocused {
		exDisp = canvas.FitLine(exVal, fieldTheme.Metrics.FontSizeM, gfx.WeightRegular, max(12, exFieldW-20))
	}
	components.PaintInput(canvas, fieldTheme, gfx.Rect{X: exFieldX, Y: y + patOff, Width: exFieldW, Height: ctrlH}, components.InputSnapshot{
		ID: filesExcludeID, Label: exLabel, Placeholder: state.tr("node_modules, *.min.js", "node_modules, *.min.js"), Value: exVal, DisplayValue: exDisp, PlatformEditing: exFocused,
	})
	button := func(id gfx.ID, label string, bounds gfx.Rect, primary bool) bool {
		label = state.preferenceText(label)
		return state.settingsButton(canvas, id, bounds, label, primary)
	}
	if button(filesBrowseID, "Browse...", gfx.Rect{X: x + width - 96, Y: y + dirOff, Width: 78, Height: ctrlH}, false) {
		canvas.AfterPaint(state.browseFilesDirectory)
	}
	chkH := float32(26)
	if compact {
		chkH = 22
	}
	checkbox := func(id gfx.ID, label string, checked *bool, left, top, span float32) {
		label = state.preferenceText(label)
		box := gfx.Rect{X: left, Y: top + (chkH-14)/2, Width: 14, Height: 14}
		state.paintModernCheckbox(canvas, palette, box, *checked)
		state.interfaceLabel(canvas, label, gfx.Rect{X: left + 20, Y: top, Width: span - 20, Height: chkH}, palette.text, 11)
		canvas.HitWithOptions(id, gfx.Rect{X: left, Y: top, Width: span, Height: chkH}, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: *checked})
		if canvas.Clicked(id) {
			*checked = !*checked
		}
	}
	state.interfaceLabel(canvas, state.preferenceText("Encoding:"), gfx.Rect{X: x + 18, Y: y + encOff, Width: 76, Height: ctrlH}, palette.text, 12)
	segmentX := x + float32(94)
	for _, mode := range []struct {
		id       gfx.ID
		label    string
		encoding document.Encoding
		width    float32
	}{
		{filesUnicodeID, "Unicode (auto)", document.UTF8, 111},
		{filesGB18030ID, "GB18030", document.GB18030, 92},
		{filesWindowsID, "Windows-1252", document.Windows1252, 119},
	} {
		label := state.preferenceText(mode.label)
		bounds := gfx.Rect{X: segmentX, Y: y + encOff, Width: mode.width, Height: ctrlH}
		selected := state.filesEncoding == mode.encoding
		background, foreground := palette.toolbar, palette.text
		if selected || canvas.Hovered() == mode.id {
			background = palette.hover
		}
		if selected {
			foreground = palette.accent
		}
		canvas.Border(bounds, 1, palette.border, background)
		canvas.LabelCenter(canvas.FitLine(label, 11, gfx.WeightRegular, bounds.Width-8), bounds, gfx.TextStyle{Size: 11, Color: foreground})
		canvas.HitWithOptions(mode.id, bounds, label, gfx.HitOptions{Role: gfx.RoleRadio, Checked: selected})
		if canvas.Clicked(mode.id) {
			state.filesEncoding = mode.encoding
		}
		segmentX += mode.width
	}
	checkbox(filesRecursiveID, "In all sub-folders", &state.filesRecursive, x+94, y+recOff, 152)
	checkbox(filesGitignoreID, state.tr("Respect .gitignore", "遵循 .gitignore"), &state.filesRespectGitignore, x+254, y+recOff, 160)
	checkbox(matchCaseID, "Match case", &state.searchOptions.MatchCase, x+18, y+optOff, 100)
	checkbox(wholeWordID, "Whole word", &state.searchOptions.WholeWord, x+122, y+optOff, 102)
	checkbox(regexID, "Regular expression", &state.searchOptions.Regex, x+228, y+optOff, 140)
	if state.filesReplaceMode && width >= 510 {
		checkbox(preserveCaseID, state.tr("Preserve case", "保留大小写"), &state.searchOptions.PreserveCase, x+372, y+optOff, 114)
	}
	if state.searchOptions.Regex && state.query.String() != "" {
		q := state.query.String()
		badgeText := "RE2"
		badgeHint := state.tr("RE2 regex engine", "RE2 正则引擎")
		if regexengine.RequiresPCRE(q) {
			if largefile.IsLineScopedPCRE(q) {
				badgeText = "PCRE"
				badgeHint = state.tr("Line-scoped PCRE enabled", "已启用行级 PCRE 正则")
			} else {
				badgeText = "RE2 Only"
				badgeHint = state.preferenceText("Directory search supports RE2 only")
			}
		}
		bounds := gfx.Rect{X: x + width - 102, Y: y + optOff + (chkH-20)/2 + 1, Width: 84, Height: 20}
		canvas.Rounded(bounds, 10, surface.accentSoft)
		canvas.LabelCenter(badgeText, bounds, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: surface.accent})
		canvas.HitWithOptions(searchEngineBadgeID, bounds, badgeText, gfx.HitOptions{SkipFocus: true, Hint: badgeHint})
	}
	if state.filesSearching {
		state.interfaceLabel(canvas, state.preferenceText("Working..."), gfx.Rect{X: x + 18, Y: y + btnOff + 2, Width: 160, Height: btnH - 2}, palette.muted, 12)
	} else if state.filesReplaceMode {
		if button(replacePreviewID, "Preview", gfx.Rect{X: x + width - 190, Y: y + btnOff, Width: 82, Height: btnH}, true) {
			state.startReplacePreview()
		}
	} else if button(filesSearchID, "Find All", gfx.Rect{X: x + width - 190, Y: y + btnOff, Width: 82, Height: btnH}, true) {
		state.startFileSearch()
	}
	if state.filesMessage != "" {
		message := state.statusMessage(state.filesMessage)
		bounds := gfx.Rect{X: x + 18, Y: y + msgOff, Width: width - 36, Height: msgH}
		lineH := float32(20)
		if compact {
			lineH = 17
		}
		for index, line := range canvas.WrapLines(nil, message, 11, gfx.WeightRegular, bounds.Width, 2) {
			smallLabel(canvas, line, gfx.Rect{X: bounds.X, Y: bounds.Y + float32(index)*lineH, Width: bounds.Width, Height: lineH}, palette.danger, 11)
		}
		canvas.HitWithOptions(searchErrorHintID, bounds, message, gfx.HitOptions{SkipFocus: true, Hint: message})
	}
	if button(filesCancelID, "Cancel", gfx.Rect{X: x + width - 98, Y: y + btnOff, Width: 80, Height: btnH}, false) {
		state.cancelFilesDialog()
		canvas.RequestFocus(state.commandEditorFocusID())
	}
	canvas.PopLayer()
}

func (state *model) selectedReplaceFileCount() int {
	if state.replacePlan == nil {
		return 0
	}
	count := 0
	for _, ch := range state.replacePlan.Changes {
		if state.replaceExcluded == nil || !state.replaceExcluded[ch.Path] {
			count++
		}
	}
	return count
}

func (state *model) paintReplaceConfirm(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	plan := state.replacePlan
	if plan == nil {
		return
	}
	if !state.filesApplying {
		canvas.SetEscapeTarget(replaceCancelID)
	}
	canvas.PushLayer(7)
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, gfx.RGBA(0, 0, 0, 0.25))
	canvas.HitWithOptions(replaceBackdropID, gfx.Rect{Width: size.Width, Height: size.Height}, state.preferenceText("Replace in Files preview"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(8)
	shownRows := min(6, len(plan.Changes))
	extraNoteH := float32(0)
	if len(plan.Changes) > 6 {
		extraNoteH = 22
	}
	idealH := 138 + float32(shownRows)*26 + extraNoteH
	width, height := min(540, size.Width-32), min(max(204, idealH), min(340, size.Height-32))
	x, y := (size.Width-width)/2, (size.Height-height)/2
	state.paintDialogSurface(canvas, gfx.Rect{X: x, Y: y, Width: width, Height: height})
	selectedFiles, selectedMatches := 0, 0
	for _, ch := range plan.Changes {
		if state.replaceExcluded == nil || !state.replaceExcluded[ch.Path] {
			selectedFiles++
			selectedMatches += ch.Count
		}
	}
	title := fmt.Sprintf("Replace %d matches in %d/%d files?", selectedMatches, selectedFiles, len(plan.Changes))
	if state.chineseUI {
		title = fmt.Sprintf("替换已选 %d/%d 个文件中的 %d 处匹配？", selectedFiles, len(plan.Changes), selectedMatches)
	}
	smallLabel(canvas, title, gfx.Rect{X: x + 20, Y: y + 14, Width: width - 40, Height: 30}, palette.text, 15)
	warning := fmt.Sprintf(state.tr("%d files skipped. Uncheck any file below to exclude it before replacing.", "跳过 %d 个文件。可取消勾选下方任意文件以排除替换。"), plan.FilesSkipped)
	warning = canvas.FitLine(warning, 11, gfx.WeightRegular, width-40)
	smallLabel(canvas, warning, gfx.Rect{X: x + 20, Y: y + 46, Width: width - 40, Height: 22}, palette.muted, 11)
	const maxVisibleRows = 6
	state.searchAssist.replaceConfirmVisible = maxVisibleRows
	maxOffset := max(0, len(plan.Changes)-maxVisibleRows)
	state.searchAssist.replaceConfirmOffset = min(max(0, state.searchAssist.replaceConfirmOffset), maxOffset)
	offset := state.searchAssist.replaceConfirmOffset
	listRect := gfx.Rect{X: x + 16, Y: y + 74, Width: width - 32, Height: float32(shownRows)*26 + 4}
	canvas.HitWithOptions(replaceConfirmListID, listRect, state.tr("Files to replace", "待替换文件列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	for rowIdx := 0; rowIdx < shownRows && offset+rowIdx < len(plan.Changes); rowIdx++ {
		index := offset + rowIdx
		change := plan.Changes[index]
		checked := state.replaceExcluded == nil || !state.replaceExcluded[change.Path]
		row := gfx.Rect{X: x + 20, Y: y + 76 + float32(rowIdx)*26, Width: width - 40, Height: 24}
		cbID := replaceFileCheckScope.At(index)
		box := gfx.Rect{X: row.X, Y: row.Y + 5, Width: 14, Height: 14}
		state.paintModernCheckbox(canvas, palette, box, checked)
		label := fmt.Sprintf(state.tr("%s  (%d replacements)", "%s（替换 %d 处）"), filepath.Base(change.Path), change.Count)
		label = canvas.FitLine(label, 12, gfx.WeightRegular, row.Width-22)
		rowInk := palette.text
		if !checked {
			rowInk = palette.muted
		}
		smallLabel(canvas, label, gfx.Rect{X: row.X + 22, Y: row.Y, Width: row.Width - 22, Height: row.Height}, rowInk, 12)
		if !state.filesApplying {
			canvas.HitWithOptions(cbID, row, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: checked, SkipFocus: true})
			if canvas.Clicked(cbID) {
				if state.replaceExcluded == nil {
					state.replaceExcluded = make(map[string]bool)
				}
				state.replaceExcluded[change.Path] = checked
			}
		}
	}
	if len(plan.Changes) > maxVisibleRows {
		scrollHint := fmt.Sprintf(state.tr("Showing %d–%d of %d files (scroll to inspect all)", "显示第 %d–%d / %d 个文件（滚轮查看更多）"), offset+1, min(len(plan.Changes), offset+shownRows), len(plan.Changes))
		smallLabel(canvas, scrollHint, gfx.Rect{X: x + 20, Y: y + 76 + float32(shownRows)*26, Width: width - 40, Height: 22}, palette.muted, 11)
	}
	if state.filesApplying {
		smallLabel(canvas, state.preferenceText("Applying changes..."), gfx.Rect{X: x + 20, Y: y + height - 43, Width: 190, Height: 28}, palette.muted, 12)
	} else if state.notice == "Save or close modified tabs before replacing files" ||
		state.notice == "Close tabs opened with another encoding before replacing files" {
		message := canvas.FitLine(state.statusMessage(state.notice), 11, gfx.WeightRegular, width-40)
		smallLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + height - 68, Width: width - 40, Height: 22}, palette.danger, 11)
	}
	if !state.filesApplying {
		confirmLabel := state.preferenceText("Replace Files")
		cancelLabel := state.preferenceText("Cancel")
		confirmBounds := gfx.Rect{X: x + width - 216, Y: y + height - 44, Width: 108, Height: 30}
		cancelBounds := gfx.Rect{X: x + width - 98, Y: y + height - 44, Width: 80, Height: 30}
		if state.settingsButton(canvas, replaceConfirmID, confirmBounds, confirmLabel, selectedFiles > 0) && selectedFiles > 0 {
			state.startReplaceApply()
		}
		if state.settingsButton(canvas, replaceCancelID, cancelBounds, cancelLabel, false) {
			state.cancelReplacePreview()
		}
	}
	canvas.PopLayer()
	canvas.PopLayer()
}
