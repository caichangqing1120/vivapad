package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"vivapad/internal/preferences"
	"vivapad/internal/syntax"
)

type themePalette struct {
	menuBar, toolbarBar, toolbar, tabs, tab, activeTab, dock, mapBackground, statusBar, popup gfx.Color
	chromeLine                                                                                gfx.Color
	border, hover, text, muted, gutter, accent, danger, warning, selectedRow                  gfx.Color
	inputBackground, invalidInput                                                             gfx.Color
	editorBackground, editorForeground, gutterForeground, selection, selectionText            gfx.Color
	toolbarInk, toolbarDisabled, toolbarSelected, toolbarHover, toolbarPressed                gfx.Color
	toolbarFocus, toolbarSeparator, pin, bookmark, mapViewport, mapLine, invisible            gfx.Color
	findMark, findMatch                                                                       gfx.Color
	tokenMarks                                                                                [5]gfx.Color
	changeReverted, changeSaved, changeModified, changeRevertedModified                       gfx.Color
	diff                                                                                      [3]gfx.Color
}

var classicPalette = themePalette{
	menuBar: gfx.RGB24(0xf4f5f8), toolbarBar: gfx.RGB24(0xf4f5f8), toolbar: gfx.RGB24(0xffffff),
	tabs: gfx.RGB24(0xeef0f5), tab: gfx.RGB24(0xe4e7ef), activeTab: gfx.RGB24(0xffffff),
	dock: gfx.RGB24(0xf7f8fb), mapBackground: gfx.RGB24(0xf7f8fb), statusBar: gfx.RGB24(0xf4f5f8), popup: gfx.RGB24(0xffffff),
	chromeLine: gfx.RGB24(0xe2e5ee),
	border:     gfx.RGB24(0xd5dae4), hover: gfx.RGB24(0xeef1f8), text: gfx.RGB24(0x1f2430), muted: gfx.RGB24(0x64748b),
	gutter: gfx.RGB24(0xe0e0e0), accent: gfx.RGB24(0x4f46e5), danger: gfx.RGB24(0xd7263d), warning: gfx.RGB24(0xb45309),
	selectedRow: gfx.RGB24(0xeef2ff), inputBackground: gfx.RGB24(0xffffff), invalidInput: gfx.RGB24(0xffeaed),
	editorBackground: gfx.RGB24(0xffffff), editorForeground: gfx.RGB24(0x1f2430), gutterForeground: gfx.RGB24(0x6e7787),
	selection: gfx.RGB24(0xc7d7fe), selectionText: gfx.RGB24(0x111827),
	toolbarInk: gfx.RGB24(0x374151), toolbarDisabled: gfx.RGB24(0x9ca3af), toolbarSelected: gfx.RGB24(0xe0e7ff),
	toolbarHover: gfx.RGB24(0xe8ecf4), toolbarPressed: gfx.RGB24(0xdde3ef), toolbarFocus: gfx.RGB24(0x4f46e5), toolbarSeparator: gfx.RGB24(0xd8dde8),
	pin: gfx.RGB24(0x4f46e5), bookmark: gfx.RGB24(0x2b68bb), mapViewport: gfx.RGB24(0xeef2ff), mapLine: gfx.RGB24(0x9ea5ac), invisible: gfx.RGB24(0x9296a1),
	findMark:       gfx.RGBA(255, 0, 0, 100.0/255),
	tokenMarks:     [5]gfx.Color{gfx.RGB24(0x6366f1), gfx.RGB24(0xf59e0b), gfx.RGB24(0x10b981), gfx.RGB24(0xec4899), gfx.RGB24(0x0ea5e9)},
	changeReverted: gfx.RGB24(0x40a0bf), changeSaved: gfx.RGB24(0x00a000), changeModified: gfx.RGB24(0xff8000), changeRevertedModified: gfx.RGB24(0xa0c000),
	diff: [3]gfx.Color{gfx.RGB24(0xbb3645), gfx.RGB24(0x237d4a), gfx.RGB24(0x946200)},
}

var modernPalette = themePalette{
	menuBar: gfx.RGB24(0x151821), toolbarBar: gfx.RGB24(0x151821), toolbar: gfx.RGB24(0x232836),
	tabs: gfx.RGB24(0x12151d), tab: gfx.RGB24(0x1d2230), activeTab: gfx.RGB24(0x1e1f22),
	dock: gfx.RGB24(0x171b24), mapBackground: gfx.RGB24(0x181c26), statusBar: gfx.RGB24(0x151821), popup: gfx.RGB24(0x1f2432),
	chromeLine: gfx.RGB24(0x282e3d),
	border:     gfx.RGB24(0x343b4f), hover: gfx.RGB24(0x2a3142), text: gfx.RGB24(0xe5e9f0), muted: gfx.RGB24(0x94a3b8),
	gutter: gfx.RGB24(0x202430), accent: gfx.RGB24(0x818cf8), danger: gfx.RGB24(0xf87171), warning: gfx.RGB24(0xfbbf24),
	selectedRow: gfx.RGB24(0x262d45), inputBackground: gfx.RGB24(0x161922), invalidInput: gfx.RGB24(0x502e39),
	editorBackground: gfx.RGB24(0x1e1f22), editorForeground: gfx.RGB24(0xe5e7eb), gutterForeground: gfx.RGB24(0x8b95a7),
	selection: gfx.RGB24(0x314570), selectionText: gfx.RGB24(0xffffff),
	toolbarInk: gfx.RGB24(0xcbd5e1), toolbarDisabled: gfx.RGB24(0x64748b), toolbarSelected: gfx.RGB24(0x282f4d),
	toolbarHover: gfx.RGB24(0x2a3142), toolbarPressed: gfx.RGB24(0x343d52), toolbarFocus: gfx.RGB24(0x818cf8), toolbarSeparator: gfx.RGB24(0x2c3344),
	pin: gfx.RGB24(0x818cf8), bookmark: gfx.RGB24(0x818cf8), mapViewport: gfx.RGB24(0x2b344d), mapLine: gfx.RGB24(0x788394), invisible: gfx.RGB24(0x8890a0),
	findMark: gfx.RGB24(0x512731), findMatch: gfx.RGB24(0x4b371d),
	tokenMarks:     [5]gfx.Color{gfx.RGB24(0x232852), gfx.RGB24(0x472a14), gfx.RGB24(0x18382c), gfx.RGB24(0x471f36), gfx.RGB24(0x18334a)},
	changeReverted: gfx.RGB24(0x66c5e2), changeSaved: gfx.RGB24(0x63c77b), changeModified: gfx.RGB24(0xffa662), changeRevertedModified: gfx.RGB24(0xb8cd58),
	diff: [3]gfx.Color{gfx.RGB24(0xff7686), gfx.RGB24(0x65d6a3), gfx.RGB24(0xf6c568)},
}

var monokaiPalette = func() themePalette {
	palette := modernPalette
	palette.menuBar, palette.statusBar = gfx.RGB24(0x2e2f28), gfx.RGB24(0x2e2f28)
	palette.toolbarBar, palette.toolbar = palette.menuBar, gfx.RGB24(0x383a31)
	palette.tabs, palette.tab, palette.activeTab = gfx.RGB24(0x2b2c25), gfx.RGB24(0x32342b), gfx.RGB24(0x272822)
	palette.chromeLine, palette.toolbarSeparator = gfx.RGB24(0x3e4036), gfx.RGB24(0x45473d)
	palette.dock, palette.mapBackground, palette.popup = gfx.RGB24(0x2d2e27), gfx.RGB24(0x2d2e27), gfx.RGB24(0x313229)
	palette.inputBackground = gfx.RGB24(0x26271f)
	palette.text, palette.muted, palette.border, palette.hover = gfx.RGB24(0xf8f8f2), gfx.RGB24(0xb6b5a7), gfx.RGB24(0x53554a), gfx.RGB24(0x424438)
	palette.gutter, palette.gutterForeground, palette.invisible = gfx.RGB24(0x34352d), gfx.RGB24(0xb0ae9b), gfx.RGB24(0x9b9989)
	palette.accent, palette.selectedRow, palette.mapViewport = gfx.RGB24(0xc1e872), gfx.RGB24(0x3e4531), gfx.RGB24(0x3c442e)
	palette.toolbarSelected, palette.toolbarHover, palette.toolbarPressed = gfx.RGB24(0x3a4228), gfx.RGB24(0x3a3c31), gfx.RGB24(0x45483b)
	palette.toolbarFocus, palette.pin, palette.bookmark = gfx.RGB24(0xa6e22e), gfx.RGB24(0xa6e22e), gfx.RGB24(0x66d9ef)
	palette.danger, palette.warning = gfx.RGB24(0xf92672), gfx.RGB24(0xe6db74)
	palette.editorBackground, palette.editorForeground = gfx.RGB24(0x272822), gfx.RGB24(0xf8f8f2)
	palette.selection = gfx.RGB24(0x515642)
	palette.diff = [3]gfx.Color{gfx.RGB24(0xf96a9a), gfx.RGB24(0xa6e22e), gfx.RGB24(0xe6db74)}
	return palette
}()

type themeOption struct {
	choice preferences.Theme
	label  string
}

func (option themeOption) command() string { return "Theme: " + option.label }

var themeOptions = [...]themeOption{
	{preferences.ClassicLight, "Classic Light"},
	{preferences.ModernDark, "Modern Dark"},
	{preferences.Monokai, "Monokai"},
	{preferences.FollowSystem, "Follow System"},
}

const themeMenuCommand = "Theme"

var (
	themeMenuScope        = tree.Sub(page, tree.Name("view-theme-menu"))
	preferencesThemeScope = tree.Sub(page, tree.Name("preferences-theme"))
)

func (state *model) beginThemeFrame() {
	choice := state.themeChoice.Normalized()
	desiredAppearance := "light"
	if state.activeCustomTheme != nil {
		if state.activeCustomTheme.IsDark() {
			desiredAppearance = "dark"
		}
	} else {
		switch choice {
		case preferences.FollowSystem:
			desiredAppearance = "system"
		case preferences.ModernDark, preferences.Monokai:
			desiredAppearance = "dark"
		}
	}
	if desiredAppearance != state.nativeAppearanceMode {
		state.nativeAppearanceMode = desiredAppearance
		state.nativeThemeChoice = choice
		state.unwatchAppearance()
		switch desiredAppearance {
		case "system":
			app.SetNativeAppearance(app.AppearanceUnknown)
			state.stopAppearanceWatch = app.WatchSystemAppearance(state.invalidator.Invalidate)
		case "dark":
			app.SetNativeAppearance(app.AppearanceDark)
		default:
			app.SetNativeAppearance(app.AppearanceLight)
		}
	}
	if state.activeCustomTheme != nil {
		resolved := syntax.ClassicLight
		if state.activeCustomTheme.IsDark() {
			resolved = syntax.ModernDark
		}
		if resolved != state.renderTheme {
			state.renderTheme = resolved
			clear(state.changeView)
		}
		return
	}
	resolved := syntax.ClassicLight
	switch choice {
	case preferences.ModernDark:
		resolved = syntax.ModernDark
	case preferences.Monokai:
		resolved = syntax.Monokai
	case preferences.FollowSystem:
		if app.SystemAppearance() == app.AppearanceDark {
			resolved = syntax.ModernDark
		}
	}
	if resolved != state.renderTheme {
		state.renderTheme = resolved
		clear(state.changeView)
	}
}

func (state *model) unwatchAppearance() {
	if state.stopAppearanceWatch != nil {
		state.stopAppearanceWatch()
		state.stopAppearanceWatch = nil
	}
}

func (state *model) palette() *themePalette {
	if state.activeCustomPalette != nil {
		return state.styledPalette(state.activeCustomPalette)
	}
	switch state.renderTheme {
	case syntax.ModernDark:
		return state.styledPalette(&modernPalette)
	case syntax.Monokai:
		return state.styledPalette(&monokaiPalette)
	default:
		return state.styledPalette(&classicPalette)
	}
}

func (state *model) effectivePalette() *themePalette {
	if state == nil {
		return &classicPalette
	}
	if state.activeCustomPalette != nil {
		return state.styledPalette(state.activeCustomPalette)
	}
	switch state.themeChoice.Normalized() {
	case preferences.ModernDark:
		return state.styledPalette(&modernPalette)
	case preferences.Monokai:
		return state.styledPalette(&monokaiPalette)
	case preferences.FollowSystem:
		if app.SystemAppearance() == app.AppearanceDark {
			return state.styledPalette(&modernPalette)
		}
		return state.styledPalette(&classicPalette)
	default:
		return state.styledPalette(&classicPalette)
	}
}

func (state *model) uiTheme() gfx.Theme {
	palette := state.palette()
	if state.renderTheme == syntax.ClassicLight {
		theme := ui.LightTheme()
		theme.Primary, theme.PrimaryForeground = palette.accent, gfx.RGB24(0xffffff)
		theme.Ring, theme.Hover, theme.Border = palette.accent, palette.hover, palette.border
		theme.Selection, theme.SelectionForeground = palette.selection, palette.selectionText
		return theme
	}
	theme := ui.DarkTheme()
	theme.Background, theme.Foreground = palette.inputBackground, palette.text
	theme.Card, theme.CardForeground, theme.CardElevated = palette.popup, palette.text, palette.toolbar
	theme.Popover, theme.PopoverForeground = palette.popup, palette.text
	theme.Border, theme.Hover, theme.Ring = palette.border, palette.hover, palette.accent
	theme.Muted, theme.MutedForeground = palette.dock, palette.muted
	theme.Input, theme.Primary, theme.PrimaryForeground = palette.border, palette.accent, palette.editorBackground
	if state.editorStyle != nil {
		theme.PrimaryForeground = state.editorStyle.base.editorBackground
	}
	theme.Selection, theme.SelectionForeground = palette.selection, palette.selectionText
	return theme
}

func (state *model) editorTheme() gfx.Theme {
	palette := state.palette()
	theme := state.uiTheme()
	theme.Background, theme.Card, theme.Foreground = palette.editorBackground, palette.editorBackground, palette.editorForeground
	theme.Border, theme.Ring, theme.Input, theme.Primary = palette.editorBackground, palette.editorBackground, palette.editorBackground, palette.editorBackground
	theme.MutedForeground = palette.gutterForeground
	theme.Selection, theme.SelectionForeground = palette.selection, palette.selectionText
	return theme
}

func (state *model) themeCommand(command string) bool {
	if command == themeMenuCommand {
		state.productivityMenu = ""
		state.menuOpen, state.themeMenuOpen = 3, true
		state.symbolMenuOpen, state.viewTabMenuOpen, state.foldMenuOpen, state.namedBrowserMenuOpen = false, false, false, false
		state.invalidator.Invalidate()
		return true
	}
	for _, option := range themeOptions {
		if command != option.command() {
			continue
		}
		wasCustom := state.activeCustomTheme != nil
		state.closeAllMenus()
		state.clearPortableTheme()
		if !state.preferencesOpen {
			state.requestEditorCommandFocus()
		}
		switch option.choice {
		case preferences.ClassicLight:
			state.preferredLightTheme = string(preferences.ClassicLight)
		case preferences.ModernDark, preferences.Monokai:
			state.preferredDarkTheme = string(option.choice)
		}
		if wasCustom || state.themeChoice.Normalized() != option.choice {
			state.themeChoice = option.choice
			switch option.choice {
			case preferences.ModernDark:
				state.renderTheme = syntax.ModernDark
			case preferences.Monokai:
				state.renderTheme = syntax.Monokai
			case preferences.FollowSystem:
				if app.SystemAppearance() == app.AppearanceDark {
					state.renderTheme = syntax.ModernDark
				} else {
					state.renderTheme = syntax.ClassicLight
				}
			default:
				state.renderTheme = syntax.ClassicLight
			}
			clear(state.changeView)
			_ = state.savePreferences()
		}
		state.invalidator.Invalidate()
		return true
	}
	return false
}

func (state *model) paintElevatedSurface(canvas *gfx.Canvas, bounds gfx.Rect, radius float32) {
	state.recordMenuSurfaceBounds(bounds)
	palette := state.palette()
	outer, inner := gfx.RGBA(15, 23, 42, 0.06), gfx.RGBA(15, 23, 42, 0.09)
	if state.renderTheme != syntax.ClassicLight {
		outer, inner = gfx.RGBA(0, 0, 0, 0.24), gfx.RGBA(0, 0, 0, 0.16)
	}
	canvas.Rounded(gfx.Rect{X: bounds.X - 2, Y: bounds.Y + 4, Width: bounds.Width + 4, Height: bounds.Height + 3}, radius+2, outer)
	canvas.Rounded(gfx.Rect{X: bounds.X - 1, Y: bounds.Y + 2, Width: bounds.Width + 2, Height: bounds.Height + 1}, radius+1, inner)
	canvas.RoundedBorder(bounds, radius, 1, palette.border, palette.popup)
}

type submenuSpec struct {
	Scope     gfx.Scope
	Commands  []string
	MaxWidth  float32
	Width     float32
	X         float32
	AnchorY   float32
	Checkable bool
	Checked   func(index int, command string) bool
	Disabled  func(index int, command string) bool
}

func placeSubmenuHorizontal(viewportW, parentLeft, parentRight, idealW float32) (x, width float32) {
	const margin = float32(4)
	maxViewportW := max(120, viewportW-2*margin)
	if viewportW > 0 && viewportW < 128 {
		maxViewportW = max(1, viewportW-2*margin)
	}
	targetW := min(idealW, maxViewportW)
	rightAvail := viewportW - parentRight - margin
	leftAvail := parentLeft - margin

	if rightAvail >= targetW {
		return parentRight, targetW
	}
	if leftAvail > rightAvail && leftAvail >= 120 {
		width = min(targetW, leftAvail)
		return max(margin, parentLeft-width), width
	}
	if rightAvail >= 120 {
		return parentRight, min(targetW, rightAvail)
	}
	width = min(targetW, maxViewportW)
	if leftAvail >= rightAvail {
		return margin, width
	}
	return max(margin, viewportW-width-margin), width
}

func (state *model) submenuParentLeft(parentRight float32) float32 {
	if state != nil {
		geo := state.menuHoverGeo()
		if geo.parentPanelRect.Width > 0 {
			diff := (geo.parentPanelRect.X + geo.parentPanelRect.Width) - parentRight
			if diff >= -2 && diff <= 2 {
				return geo.parentPanelRect.X
			}
		}
	}
	return max(0, parentRight-260)
}

func (state *model) paintSubmenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32, spec submenuSpec) int {
	palette := state.palette()
	width, x := spec.Width, spec.X
	if width <= 0 {
		x, width = placeSubmenuHorizontal(size.Width, state.submenuParentLeft(parentRight), parentRight, spec.MaxWidth)
	}
	anchorY := spec.AnchorY
	if spec.Width <= 0 {
		if triggerY, ok := state.currentOpenFlyoutTriggerY(canvas); ok {
			anchorY = triggerY
		}
	}
	rowH := float32(27)
	if len(spec.Commands) > 0 {
		if maxFit := size.Height - statusHeight - anchorY - 12; maxFit > 0 && float32(len(spec.Commands))*rowH > maxFit {
			rowH = max(21, maxFit/float32(len(spec.Commands)))
		}
	}
	height := float32(len(spec.Commands))*rowH + 8
	y := min(anchorY, max(menuHeight, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	if spec.Scope == hashScope && state.menuOpen == menuIndexTools {
		childLayer++
	}
	canvas.PushLayer(childLayer)
	state.paintElevatedSurface(canvas, gfx.Rect{X: x, Y: y, Width: width, Height: height}, 8)
	hot := canvas.Hovered()
	if focus := canvas.FocusVisible(); focus.Scope() == spec.Scope {
		hot = focus
	}
	selected := -1
	hasCheckCol := spec.Checkable || spec.Checked != nil
	for index, command := range spec.Commands {
		item := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*rowH, Width: width - 8, Height: rowH}
		id := spec.Scope.At(index)
		disabled := spec.Disabled != nil && spec.Disabled(index, command)
		if !disabled && hot == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		checked := false
		if spec.Checked != nil {
			checked = spec.Checked(index, command)
		} else if spec.Checkable {
			checked = state.menuSelected(command)
		}
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 5, Y: item.Y + (rowH-14)/2, Width: 14, Height: 14}, palette.accent)
		}
		color := palette.text
		if disabled {
			color = palette.muted
		}
		display := state.preferenceText(command)
		padLeft, padWidth := float32(9), float32(18)
		if hasCheckCol {
			padLeft, padWidth = 25, 35
		}
		label := canvas.FitLine(display, 11, gfx.WeightRegular, item.Width-padWidth)
		smallLabel(canvas, label, gfx.Rect{X: item.X + padLeft, Y: item.Y, Width: item.Width - padLeft - 5, Height: item.Height}, color, 11)
		canvas.HitWithOptions(id, item, command, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Disabled: disabled, Hint: display})
		if !disabled && canvas.Clicked(id) {
			selected = index
		}
	}
	canvas.PopLayer()
	return selected
}

func (state *model) paintCommandSubmenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32, spec submenuSpec) {
	if selected := state.paintSubmenu(canvas, size, parentRight, spec); selected >= 0 {
		command := spec.Commands[selected]
		canvas.AfterPaint(func() {
			state.command(command)
		})
	}
}

func (state *model) paintThemeMenu(canvas *gfx.Canvas, size gfx.Size, parentRight, anchorY float32) {
	palette := state.palette()
	portable := state.allPortableThemes()
	totalRows := len(themeOptions) + len(portable) + 1
	const rowHeight = 26
	height := float32(totalRows*rowHeight + 12)
	x, width := placeSubmenuHorizontal(size.Width, state.submenuParentLeft(parentRight), parentRight, 210)
	y := max(menuHeight, min(anchorY, size.Height-statusHeight-height-4))
	_, _, childLayer := state.openMenuLayers()
	canvas.PushLayer(childLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	state.paintElevatedSurface(canvas, gfx.Rect{X: x, Y: y, Width: width, Height: height}, 8)
	for index, option := range themeOptions {
		bounds := gfx.Rect{X: x + 4, Y: y + 4 + float32(index)*rowHeight, Width: width - 8, Height: rowHeight}
		id := themeMenuScope.At(index)
		checked := state.activeCustomTheme == nil && state.themeChoice.Normalized() == option.choice
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(bounds, 5, palette.hover)
		}
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: bounds.X + 4, Y: bounds.Y + 6, Width: 14, Height: 14}, palette.accent)
		}
		display := state.preferenceText(option.label)
		smallLabel(canvas, display, gfx.Rect{X: bounds.X + 25, Y: bounds.Y, Width: bounds.Width - 28, Height: rowHeight}, palette.text, 11)
		canvas.HitWithOptions(id, bounds, option.label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: display})
		if canvas.Clicked(id) {
			state.themeCommand(option.command())
		}
	}
	sepY := y + 4 + float32(len(themeOptions))*rowHeight + 1
	canvas.Fill(gfx.Rect{X: x + 12, Y: sepY, Width: width - 24, Height: 1}, palette.chromeLine)
	for i, th := range portable {
		row := len(themeOptions) + i
		bounds := gfx.Rect{X: x + 4, Y: y + 7 + float32(row)*rowHeight, Width: width - 8, Height: rowHeight}
		id := themeMenuScope.At(row)
		checked := state.activeCustomTheme != nil && state.activeCustomTheme.Name == th.Name
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(bounds, 5, palette.hover)
		}
		if checked {
			canvas.DrawIcon(checkIcon, gfx.Rect{X: bounds.X + 4, Y: bounds.Y + 6, Width: 14, Height: 14}, palette.accent)
		}
		smallLabel(canvas, th.Name, gfx.Rect{X: bounds.X + 25, Y: bounds.Y, Width: bounds.Width - 28, Height: rowHeight}, palette.text, 11)
		canvas.HitWithOptions(id, bounds, th.Name, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked})
		if canvas.Clicked(id) {
			state.applyPortableThemeByName(th.Name)
			state.closeAllMenus()
		}
	}
	impRow := len(themeOptions) + len(portable)
	impBounds := gfx.Rect{X: x + 4, Y: y + 8 + float32(impRow)*rowHeight, Width: width - 8, Height: rowHeight}
	impID := themeMenuScope.At(impRow)
	if canvas.Hovered() == impID || canvas.FocusVisible() == impID {
		canvas.Rounded(impBounds, 5, palette.hover)
	}
	impLabel := state.preferenceText(importVSCodeThemeCommand)
	smallLabel(canvas, impLabel, gfx.Rect{X: impBounds.X + 25, Y: impBounds.Y, Width: impBounds.Width - 28, Height: rowHeight}, palette.accent, 11)
	canvas.HitWithOptions(impID, impBounds, importVSCodeThemeCommand, gfx.HitOptions{Role: gfx.RoleMenuItem})
	if canvas.Clicked(impID) {
		state.closeAllMenus()
		canvas.AfterPaint(state.requestImportVSCodeTheme)
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
}
