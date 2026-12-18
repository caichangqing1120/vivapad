package main

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
)

var (
	statusGoToID           = tree.ID(page, "status-go-to")
	statusIndentID         = tree.ID(page, "status-indent")
	statusZoomID           = tree.ID(page, "status-zoom")
	statusEncodingID       = tree.ID(page, "status-encoding")
	statusEOLID            = tree.ID(page, "status-eol")
	statusLanguageID       = tree.ID(page, "status-language")
	statusLanguageFilterID = tree.ID(page, "status-language-filter")
	statusLargeEditID      = tree.ID(page, "status-large-edit")
	statusLiveTailID       = tree.ID(page, "status-live-tail")
	statusDismissID        = tree.ID(page, "status-dismiss")
	statusMenuID           = tree.ID(page, "status-menu")
	statusPreviousID       = tree.ID(page, "status-previous")
	statusNextID           = tree.ID(page, "status-next")
	statusChoiceScope      = tree.Sub(page, tree.Name("status-choices"))
)

type statusPopup struct {
	kind                      gfx.ID
	anchor                    gfx.Rect
	doc                       *document.Document
	offset, visible, selected int
	rawFilter                 string
	scrollToSelected          bool
	filter                    *text.Editor
}

var quickEncodings = []string{"UTF-8", "UTF-8 BOM", "UTF-16 LE", "UTF-16 BE", "GB18030", "Windows-1252"}

var quickIndentChoices = []string{
	"Indent: Spaces",
	"Indent: Tabs",
	"Indent: Language Default",
	"Tab Width: 2",
	"Tab Width: 4",
	"Tab Width: 8",
	"TAB to Space",
	"Space to TAB (Leading)",
}

func (state *model) statusIndentLabel(doc *document.Document) string {
	label, _ := state.statusIndentDisplay(doc)
	return label
}

func (state *model) statusIndentDisplay(doc *document.Document) (string, float32) {
	useTabs := state.indentMode == "tabs"
	width := state.tabWidth
	if doc != nil && doc.Editor != nil {
		if opts, ok := doc.Editor.Code(); ok {
			useTabs = opts.HardTabs
			if opts.TabWidth > 0 {
				width = opts.TabWidth
			}
		} else if state.indentMode == "language" {
			lang := state.languageFor(doc)
			useTabs = lang == ".go" || lang == ".makefile" || strings.EqualFold(doc.Name, "Makefile")
		}
	}
	if width <= 0 {
		width = 4
	}
	if useTabs {
		if state.chineseUI {
			switch width {
			case 2:
				return "制表符: 2", 76
			case 4:
				return "制表符: 4", 76
			case 8:
				return "制表符: 8", 76
			}
			return "制表符: " + strconv.Itoa(width), 0
		}
		switch width {
		case 2:
			return "Tabs: 2", 68
		case 4:
			return "Tabs: 4", 68
		case 8:
			return "Tabs: 8", 68
		}
		return "Tabs: " + strconv.Itoa(width), 0
	}
	if state.chineseUI {
		switch width {
		case 2:
			return "空格: 2", 68
		case 4:
			return "空格: 4", 68
		case 8:
			return "空格: 8", 68
		}
		return "空格: " + strconv.Itoa(width), 0
	}
	switch width {
	case 2:
		return "Spaces: 2", 76
	case 4:
		return "Spaces: 4", 76
	case 8:
		return "Spaces: 8", 76
	}
	return "Spaces: " + strconv.Itoa(width), 0
}

var quickLanguages = func() []string {
	commands := slices.Clone(menuCommands[5])
	for _, language := range languageCommands {
		if !slices.Contains(commands, language.Label) {
			commands = append(commands, language.Label)
		}
	}
	return commands
}()

func (popup statusPopup) choices() ([]string, string) {
	switch popup.kind {
	case statusEOLID:
		return eolCommands[:], "Line endings"
	case statusIndentID:
		return quickIndentChoices, "Indentation"
	case statusEncodingID:
		return quickEncodings, "Encodings"
	case statusLanguageID:
		return quickLanguages, "Languages"
	}
	return nil, ""
}

func (state *model) ensureStatusLanguageFilter() *text.Editor {
	if state.statusPopup.filter == nil {
		state.statusPopup.filter = text.NewEditor("")
	}
	return state.statusPopup.filter
}

// statusLanguageTextInput returns the TextInput target for the status bar
// language filter box so composition.go can route text/IME events cleanly.
func (state *model) statusLanguageTextInput(id gfx.ID) *app.TextInput {
	if state.statusPopup.kind == statusLanguageID && id == statusLanguageFilterID {
		return &app.TextInput{Editor: state.ensureStatusLanguageFilter()}
	}
	return nil
}

// statusLanguageAllowShortcut reports whether the status bar language filter
// input should receive plain typing/shortcut pass-through while open.
func (state *model) statusLanguageAllowShortcut(target gfx.ID) bool {
	return state.statusPopup.kind == statusLanguageID && target == statusLanguageFilterID
}

func (state *model) filteredStatusLanguages(all []string, rawQuery string) []string {
	query := strings.ToLower(strings.TrimSpace(rawQuery))
	if query == "" {
		return all
	}
	matched := make([]string, 0, len(all))
	for _, cmd := range all {
		lowerCmd := strings.ToLower(cmd)
		lowerDisp := strings.ToLower(state.displayLanguageLabel(cmd))
		if strings.Contains(lowerCmd, query) || strings.Contains(lowerDisp, query) {
			matched = append(matched, cmd)
			continue
		}
		if mode, ok := state.languageForCommand(cmd); ok && strings.Contains(strings.ToLower(mode), query) {
			matched = append(matched, cmd)
		}
	}
	return matched
}

func (state *model) statusPopupAllItems() ([]string, string) {
	popup := &state.statusPopup
	allItems, title := popup.choices()
	if popup.kind == statusLanguageID && len(state.udls) > 0 {
		allItems = make([]string, 0, len(quickLanguages)+len(state.udls))
		for _, definition := range state.udls {
			allItems = append(allItems, udlLabelPrefix+definition.Name)
		}
		allItems = append(allItems, quickLanguages...)
	}
	return allItems, title
}

func (state *model) statusPopupItems() ([]string, string) {
	allItems, title := state.statusPopupAllItems()
	if state.statusPopup.kind == statusLanguageID {
		filterEd := state.ensureStatusLanguageFilter()
		return state.filteredStatusLanguages(allItems, filterEd.String()), title
	}
	return allItems, title
}

func (state *model) syncStatusLanguageSelection(items []string) {
	popup := &state.statusPopup
	if popup.kind != statusLanguageID {
		return
	}
	raw := ""
	if popup.filter != nil {
		raw = popup.filter.String()
	}
	if raw != popup.rawFilter {
		popup.rawFilter = raw
		popup.selected = 0
		popup.offset = 0
		popup.scrollToSelected = false
	}
	if len(items) == 0 {
		popup.selected = 0
		popup.offset = 0
		popup.scrollToSelected = false
		return
	}
	popup.selected = min(max(0, popup.selected), len(items)-1)
}

func (state *model) statusPopupKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if state.statusPopup.kind != statusLanguageID || event.Target != statusLanguageFilterID {
		return gfx.EventResult{}, false
	}
	if event.Modifiers != 0 {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyUp, gfx.KeyDown, gfx.KeyEnter:
		if event.Release {
			return gfx.EventResult{Handled: true}, true
		}
	default:
		return gfx.EventResult{}, false
	}
	items, _ := state.statusPopupItems()
	state.syncStatusLanguageSelection(items)
	popup := &state.statusPopup
	switch event.Key {
	case gfx.KeyUp, gfx.KeyDown:
		if len(items) == 0 {
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		step := 1
		if event.Key == gfx.KeyUp {
			step = -1
		}
		popup.selected = (popup.selected + step + len(items)) % len(items)
		popup.scrollToSelected = true
		if popup.visible > 0 {
			if popup.selected < popup.offset {
				popup.offset = popup.selected
			} else if popup.selected >= popup.offset+popup.visible {
				popup.offset = popup.selected - popup.visible + 1
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyEnter:
		if len(items) == 0 {
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		chosen := items[popup.selected]
		state.statusPopup = statusPopup{}
		state.command(chosen)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
	}
	return gfx.EventResult{}, false
}

func scrollListStep(event gfx.ScrollEvent) int {
	delta := float64(event.StepY(23))
	return int(math.Copysign(math.Ceil(math.Abs(delta)), delta))
}

func (state *model) paintStatusAction(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string) {
	palette := state.palette()
	hint := ""
	if !id.IsZero() {
		if state.statusPopup.kind == id {
			state.statusPopup.anchor = bounds
		}
		switch id {
		case statusGoToID:
			hint = state.preferenceText("Go to Line")
		case statusIndentID:
			hint = state.tr("Change indentation & tab width", "切换缩进方式与宽度")
		case statusZoomID:
			hint = state.tr("Click to reset zoom (100%)", "点击恢复默认缩放 (100%)")
		case statusEOLID:
			hint = state.preferenceText("Change line endings")
		case statusEncodingID:
			hint = state.preferenceText("Change encoding")
		case statusLanguageID:
			hint = state.preferenceText("Change language")
		case statusGitBranchID:
			hint = state.tr("Compare with Git HEAD", "与 Git HEAD 对比")
		case statusLargeEditID:
			hint = state.tr("Enable Large File Editing", "启用大文件编辑")
		case statusLiveTailID:
			hint = state.tr("Toggle Live Tail Pause / Resume", "切换实时跟随暂停/恢复")
		}
		pill := bounds.Inset(gfx.Insets{Top: 3, Right: 3, Bottom: 3, Left: 3})
		if id == statusLargeEditID || id == statusLiveTailID {
			pillBg := palette.accent
			if id == statusLiveTailID {
				if doc := state.space.Current(); state.monitorPaused[doc] {
					pillBg = palette.warning
				} else {
					pillBg = palette.changeSaved
				}
			}
			pillBg.Alpha = 0.14
			if canvas.Hovered() == id {
				pillBg.Alpha = 0.22
			}
			canvas.Rounded(pill, 5, pillBg)
		} else if canvas.Hovered() == id || state.statusPopup.kind == id {
			canvas.Rounded(pill, 5, palette.toolbarHover)
		}
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(pill, 5, 1, palette.toolbarFocus, gfx.Color{})
		}
		canvas.HitWithOptions(id, bounds, hint+": "+label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Expanded: state.statusPopup.kind == id})
		if canvas.Clicked(id) {
			state.useStatusAction(canvas, id, bounds)
		}
	}
	textBounds := gfx.Rect{X: bounds.X + 7, Y: bounds.Y, Width: bounds.Width - 10, Height: bounds.Height}
	color := palette.text
	if id == statusLargeEditID {
		color = palette.accent
	} else if id == statusLiveTailID {
		if doc := state.space.Current(); state.monitorPaused[doc] {
			color = palette.warning
		} else {
			color = palette.changeSaved
		}
	}
	state.interfaceLabel(canvas, label, textBounds, color, 11)
}

func (state *model) useStatusAction(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect) {
	if id == statusLiveTailID {
		state.statusPopup = statusPopup{}
		if doc := state.space.Current(); doc != nil && state.monitors[doc] != nil {
			if state.monitorPaused[doc] {
				state.resumeMonitoringFollow(doc)
			} else {
				if state.monitorPaused == nil {
					state.monitorPaused = make(map[*document.Document]bool)
				}
				state.monitorPaused[doc] = true
				state.invalidator.Invalidate()
			}
		}
		return
	}
	if id == statusLargeEditID {
		state.statusPopup = statusPopup{}
		state.command(enableLargeEditCommand)
		return
	}
	if id == statusZoomID {
		state.statusPopup = statusPopup{}
		state.command("Restore Default Zoom")
		return
	}
	if id == statusGoToID {
		state.statusPopup = statusPopup{}
		state.command("Go to Line...")
		canvas.RequestFocusOnce(goToFieldID)
		return
	}
	if id == statusGitBranchID {
		state.statusPopup = statusPopup{}
		state.compareWithGitHEAD()
		return
	}
	doc := state.space.Current()
	if (id == statusEOLID || id == statusEncodingID) && state.isReadOnly(doc) {
		state.statusPopup = statusPopup{}
		state.notice = state.tr("Read-only document", "当前文档为只读")
		if doc.LargeFile() != nil {
			state.notice = state.tr(document.ErrLargeFileReadOnly.Error(), "大文件当前为只读模式")
		}
		canvas.RequestFocusOnce(state.commandEditorFocusID())
		state.invalidator.Invalidate()
		return
	}
	if state.statusPopup.kind == id {
		state.statusPopup = statusPopup{}
		canvas.RequestFocusOnce(state.commandEditorFocusID())
		return
	}
	popup := statusPopup{kind: id, anchor: bounds, doc: doc}
	if id == statusLanguageID {
		popup.filter = text.NewEditor("")
		state.statusPopup = popup
		canvas.RequestFocusOnce(statusLanguageFilterID)
		return
	}
	state.statusPopup = popup
	canvas.RequestFocusOnce(statusChoiceScope.At(0))
}

func (state *model) paintStatusPopup(canvas *gfx.Canvas, size gfx.Size) {
	if state.statusPopup.kind.IsZero() {
		state.paintFirstRunOnboardingTip(canvas, size)
		return
	}
	if state.statusPopup.kind == statusLargeModeID {
		state.paintLargeModePopup(canvas, size)
		return
	}
	popup := &state.statusPopup
	allItems, title := state.statusPopupAllItems()
	if len(allItems) == 0 || popup.doc != state.space.Current() || state.editorCommandFocusBlocked() || state.distractionFree || state.postIt.active {
		*popup = statusPopup{}
		return
	}
	isLang := popup.kind == statusLanguageID
	items := allItems
	filterH := float32(0)
	var filterEd *text.Editor
	if isLang {
		filterH = 30
		filterEd = state.ensureStatusLanguageFilter()
		items = state.filteredStatusLanguages(allItems, filterEd.String())
		state.syncStatusLanguageSelection(items)
	}
	const rowHeight = float32(23)
	topFloor := max(float32(4), state.topChromeHeight()+4, state.customTitlebarTopClearance(canvas, 8))
	maxPopupH := min(max(rowHeight*3+filterH+8, size.Height-statusHeight-topFloor-6), float32(344))
	availRowsH := max(rowHeight, maxPopupH-filterH-8)
	visible := min(len(items), max(1, int(availRowsH/rowHeight)))
	controls := float32(0)
	if visible < len(items) {
		controls = 2 * rowHeight
		visible = max(1, visible-2)
	}
	popup.visible = visible
	maximum := max(0, len(items)-visible)
	if popup.scrollToSelected && visible > 0 {
		if popup.selected < popup.offset {
			popup.offset = popup.selected
		} else if popup.selected >= popup.offset+visible {
			popup.offset = popup.selected - visible + 1
		}
		popup.scrollToSelected = false
	}
	popup.offset = min(max(0, popup.offset), maximum)
	rowsShown := visible
	if len(items) == 0 {
		rowsShown = 1
	}
	baseWidth := float32(204)
	if isLang {
		baseWidth = 228
	}
	width := min(baseWidth, size.Width-8)
	height := float32(rowsShown)*rowHeight + controls + filterH + 8
	x := min(max(4, popup.anchor.X+popup.anchor.Width-width), size.Width-width-4)
	y := max(topFloor, size.Height-statusHeight-height-3)
	palette := state.palette()
	canvas.SetEscapeTarget(statusDismissID)
	canvas.PushLayer(7)
	canvas.HitWithOptions(statusDismissID, gfx.Rect{Width: size.Width, Height: size.Height - statusHeight}, state.preferenceText("Dismiss status menu"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(8)
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(statusMenuID, panel, state.preferenceText(title), gfx.HitOptions{Role: gfx.RoleMenu, SkipFocus: true})

	if isLang {
		inputTheme := state.uiTheme()
		inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = 24, 11, 5
		inputTheme.Border, inputTheme.Ring = palette.border, palette.accent
		inputTheme.Background, inputTheme.Foreground = palette.inputBackground, palette.text
		components.PaintInput(canvas, inputTheme, gfx.Rect{X: x + 6, Y: y + 5, Width: width - 12, Height: 24}, components.InputSnapshot{
			ID:              statusLanguageFilterID,
			Label:           state.tr("Filter languages", "筛选语言"),
			Placeholder:     state.tr("Search language...", "搜索语言…"),
			Value:           filterEd.String(),
			NavigationKeys:  true,
			PlatformEditing: canvas.Focused() == statusLanguageFilterID,
		})
	}

	if controls != 0 {
		for _, control := range []struct {
			id    gfx.ID
			label string
			icon  gfx.Icon
			y     float32
			step  int
		}{
			{statusPreviousID, state.preferenceText("Previous choices"), upIcon, y + 4 + filterH, -1},
			{statusNextID, state.preferenceText("More choices"), downIcon, y + height - rowHeight - 4, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: rowHeight}
			if canvas.Hovered() == control.id {
				canvas.Rounded(bounds, 5, palette.hover)
			}
			canvas.DrawIcon(control.icon, gfx.Rect{X: x + (width-14)/2, Y: bounds.Y + 4, Width: 14, Height: 14}, palette.muted)
			if hitButton(canvas, control.id, bounds, control.label) {
				popup.offset = min(max(0, popup.offset+control.step), maximum)
			}
		}
	}
	selected := ""
	if len(items) == 0 {
		emptyBounds := gfx.Rect{X: x + 4, Y: y + 4 + filterH, Width: width - 8, Height: rowHeight}
		smallLabel(canvas, state.tr("No matching languages", "无匹配语言"), emptyBounds.Inset(gfx.Insets{Left: 9}), palette.muted, 11)
	} else {
		for row := range visible {
			itemIdx := popup.offset + row
			command := items[itemIdx]
			id := statusChoiceScope.At(row)
			bounds := gfx.Rect{X: x + 4, Y: y + 4 + filterH + controls/2 + float32(row)*rowHeight, Width: width - 8, Height: rowHeight}
			keySelected := isLang && itemIdx == popup.selected && canvas.Focused() == statusLanguageFilterID
			if keySelected || canvas.Hovered() == id || canvas.FocusVisible() == id {
				canvas.Rounded(bounds, 5, palette.hover)
			}
			if keySelected {
				canvas.Rounded(gfx.Rect{X: bounds.X + 2, Y: bounds.Y + 5, Width: 2, Height: rowHeight - 10}, 1, palette.accent)
			}
			checked := state.menuSelected(command)
			if checked {
				canvas.DrawIcon(checkIcon, gfx.Rect{X: x + 9, Y: bounds.Y + 4, Width: 14, Height: 14}, palette.accent)
			}
			display := state.preferenceText(command)
			if isLang {
				display = state.displayLanguageLabel(command)
			}
			smallLabel(canvas, canvas.FitLine(display, 11, gfx.WeightRegular, width-36), gfx.Rect{X: x + 27, Y: bounds.Y, Width: width - 33, Height: rowHeight}, palette.text, 11)
			canvas.HitWithOptions(id, bounds, command, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Selected: isLang && itemIdx == popup.selected, Hint: display})
			if canvas.Clicked(id) {
				selected = command
			}
		}
	}
	canvas.PopLayer()
	canvas.PopLayer()
	if selected != "" || canvas.Clicked(statusDismissID) {
		*popup = statusPopup{}
		if selected != "" {
			state.command(selected)
		}
		canvas.RequestFocusOnce(state.commandEditorFocusID())
	}
}
