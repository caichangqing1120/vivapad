package main

import "github.com/vivaui/viva/gfx"

var defaultModalPanelID = tree.ID(page, "modal-dialog-panel")

// modalShellSpec configures VivaPad's unified modal dialog backdrop, focus trap,
// elevated card surface, header title/subtitle/icon, and top-right close button.
type modalShellSpec struct {
	PanelID       gfx.ID
	EscapeID      gfx.ID
	HeaderCloseID gfx.ID
	BackdropLabel string
	Title         string
	Subtitle      string
	Icon          gfx.Icon
	Width, Height float32
	BaseLayer     uint16
	SingleLayer   bool
	BackdropColor gfx.Color
	TrapFocus     bool
	CloseDisabled bool
	OnClose       func()
}

func (state *model) customTitlebarTopClearance(canvas *gfx.Canvas, pad float32) float32 {
	if state == nil || state.fullscreen {
		return 0
	}
	var leading, trailing float32
	if canvas != nil {
		leading, trailing = state.titlebarInsets(canvas)
	} else if state.testTitlebarInsets != nil {
		leading, trailing = state.testTitlebarInsets[0], state.testTitlebarInsets[1]
	}
	if state.customTitlebar || leading > 0 || trailing > 0 {
		return customTitlebarHeightFor(state, false) + pad
	}
	return 0
}

func (state *model) beginModalShell(canvas *gfx.Canvas, size gfx.Size, spec modalShellSpec) (gfx.Rect, func(), bool) {
	palette := state.palette()
	surface := state.settingsColors()
	if !spec.CloseDisabled && spec.EscapeID != (gfx.ID{}) {
		canvas.SetEscapeTarget(spec.EscapeID)
	}
	baseLayer := spec.BaseLayer
	if baseLayer == 0 {
		baseLayer = 3
	}
	viewport := gfx.Rect{Width: size.Width, Height: size.Height}
	backdrop := spec.BackdropColor
	if backdrop == (gfx.Color{}) {
		backdrop = gfx.RGBA(10, 14, 22, 0.34)
	}
	backdropLabel := spec.BackdropLabel
	if backdropLabel == "" {
		backdropLabel = spec.Title
	}
	if backdropLabel == "" {
		backdropLabel = "Modal dialog"
	}
	panelID := spec.PanelID
	if panelID == (gfx.ID{}) {
		panelID = defaultModalPanelID
	}

	trapped := spec.TrapFocus && panelID != (gfx.ID{})
	if trapped {
		canvas.PushFocusScope(panelID)
		canvas.TrapFocus(panelID)
	}
	canvas.PushLayer(baseLayer)
	canvas.Fill(viewport, backdrop)
	canvas.HitWithOptions(dialogBackdropID, viewport, backdropLabel, gfx.HitOptions{
		Role:      gfx.RoleButton,
		Disabled:  spec.CloseDisabled,
		SkipFocus: true,
	})
	if !spec.SingleLayer {
		canvas.PushLayer(baseLayer + 1)
	}
	cleanup := func() {
		if !spec.SingleLayer {
			canvas.PopLayer()
		}
		canvas.PopLayer()
		if trapped {
			canvas.PopFocusScope()
		}
	}

	shellH := spec.Height
	topMinY := state.customTitlebarTopClearance(canvas, 8)
	if topMinY > 0 && size.Height > 0 {
		shellH = min(shellH, max(140, size.Height-topMinY-12))
	}
	shellY := (size.Height - shellH) / 2
	if topMinY > 0 {
		shellY = max(topMinY, shellY)
	}
	shell := gfx.Rect{
		X:      (size.Width - spec.Width) / 2,
		Y:      shellY,
		Width:  spec.Width,
		Height: shellH,
	}
	state.paintDialogSurface(canvas, shell)
	canvas.Block(shell)
	canvas.HitWithOptions(panelID, shell, backdropLabel, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	if trapped && !spec.CloseDisabled && spec.OnClose != nil && canvas.Clicked(dialogBackdropID) {
		spec.OnClose()
		cleanup()
		return shell, func() {}, true
	}

	titleX := shell.X + 20
	if len(spec.Icon.Commands) > 0 {
		badge := gfx.Rect{X: shell.X + 18, Y: shell.Y + 13, Width: 30, Height: 30}
		canvas.Rounded(badge, 8, surface.accentSoft)
		canvas.DrawIcon(spec.Icon, badge.Inset(gfx.All(7)), surface.accent)
		titleX = shell.X + 56
	}
	closeRect := gfx.Rect{X: shell.X + shell.Width - 44, Y: shell.Y + 13, Width: 26, Height: 26}
	maxTextW := max(40, shell.X+shell.Width-titleX-20)
	if spec.HeaderCloseID != (gfx.ID{}) {
		maxTextW = max(40, closeRect.X-titleX-12)
	}
	if spec.Title != "" {
		titleY := shell.Y + 13
		if spec.Subtitle == "" {
			titleY = shell.Y + 14
		}
		state.settingsLabel(canvas, spec.Title, gfx.Rect{X: titleX, Y: titleY, Width: maxTextW, Height: 22}, palette.text, 15, gfx.WeightSemibold)
	}
	if spec.Subtitle != "" {
		state.interfaceLabel(canvas, spec.Subtitle, gfx.Rect{X: titleX, Y: shell.Y + 34, Width: maxTextW, Height: 16}, palette.muted, 10.5)
	}
	if spec.HeaderCloseID != (gfx.ID{}) {
		if state.paintDialogHeaderCloseWithState(canvas, spec.HeaderCloseID, closeRect, state.tr("Close", "关闭"), spec.CloseDisabled) {
			if spec.OnClose != nil {
				spec.OnClose()
			}
			cleanup()
			return shell, func() {}, true
		}
	}
	return shell, cleanup, false
}

// paintDialogSurface renders the unified elevated rounded surface used by all
// desktop modal dialogs so legacy and new panels share one visual language.
func (state *model) paintDialogSurface(canvas *gfx.Canvas, bounds gfx.Rect) {
	surface := state.settingsColors()
	canvas.Elevate(bounds, 12, gfx.ShadowLG)
	canvas.RoundedBorder(bounds, 12, 1, surface.border, surface.canvas)
}

// paintDialogHeaderClose renders the unified rounded close button in the
// top-right corner of modal dialogs.
func (state *model) paintDialogHeaderClose(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string) bool {
	return state.paintDialogHeaderCloseWithState(canvas, id, bounds, label, false)
}

func (state *model) paintDialogHeaderCloseWithState(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string, disabled bool) bool {
	palette := state.palette()
	surface := state.settingsColors()
	bg := surface.tile
	if !disabled && canvas.Hovered() == id {
		bg = surface.tileHover
	}
	canvas.RoundedBorder(bounds, 8, 1, surface.border, bg)
	if !disabled && canvas.FocusVisible() == id {
		canvas.RoundedBorder(bounds, 8, 1.5, surface.accent, gfx.Color{})
	}
	canvas.DrawIcon(closeIcon, centeredIconBounds(bounds, 13), palette.muted)
	if disabled {
		canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: true})
		return false
	}
	return hitButton(canvas, id, bounds, label)
}

// paintDialogButton renders a rounded action button with hover, focus, and
// optional primary accent styling consistent with Preferences and Update UI.
func (state *model) paintDialogButton(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string, primary, disabled bool) bool {
	palette := state.palette()
	surface := state.settingsColors()
	fill, ink, border := surface.btnBg, surface.btnText, surface.btnBorder
	weight := gfx.WeightMedium
	if disabled {
		fill, ink, border = surface.tile, palette.muted, surface.border
	} else if primary {
		fill, ink, border = surface.primaryBg, surface.primaryText, surface.primaryBg
		if canvas.Hovered() == id {
			fill, border = surface.primaryHoverBg, surface.primaryHoverBg
		}
	} else if canvas.Hovered() == id {
		fill, border = surface.btnHoverBg, surface.accentBorder
	}
	if !disabled && canvas.FocusVisible() == id {
		border = surface.accent
	}
	canvas.RoundedBorder(bounds, 8, 1, border, fill)
	sz := state.interfaceSize(11.5)
	canvas.LabelCenter(canvas.FitLine(label, sz, weight, max(0, bounds.Width-10)), bounds, gfx.TextStyle{
		Size: sz, Weight: weight, Color: ink,
	})
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled})
	return !disabled && canvas.Clicked(id)
}
