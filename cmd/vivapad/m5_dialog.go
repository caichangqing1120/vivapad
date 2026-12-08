package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/preferences"
)

var (
	m5DialogID      = tree.ID(page, "m5-dialog")
	m5CancelID      = tree.ID(page, "m5-cancel")
	m5HeaderCloseID = tree.ID(page, "m5-header-close")
	m5Fields        = tree.Sub(page, tree.Name("m5-fields"))
)

type m5Dialog struct {
	kind        string
	fields      []*text.Editor
	index, size int
	styleRow    int
	theme       preferences.Theme
	message     string
	focus       bool
	udl         udlManagerOptions
}

func (state *model) openM5Dialog(kind string, index int, values ...string) *m5Dialog {
	dialog := &m5Dialog{kind: kind, index: index, focus: true}
	for _, value := range values {
		dialog.fields = append(dialog.fields, text.NewEditor(value))
	}
	state.m5 = dialog
	state.menuOpen, state.menuOverflowOpen = -1, false
	state.wordCompletion, state.calltip = nil, nil
	state.cancelLiveComposition()
	state.invalidator.Invalidate()
	return dialog
}

func (state *model) closeM5Dialog() {
	state.m5 = nil
	state.requestNativeChooserFocus()
}

func (state *model) m5TextInput(id gfx.ID) *app.TextInput {
	for index, editor := range state.m5.fields {
		if id == m5Fields.At(index) {
			return &app.TextInput{Editor: editor}
		}
	}
	return nil
}

func (state *model) paintM5Dialog(canvas *gfx.Canvas, size gfx.Size) {
	dialog := state.m5
	width, height := float32(530), float32(348)
	if dialog.kind == projectPanelCommand {
		width, height = 388, 158
	}
	panel, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       m5DialogID,
		EscapeID:      m5CancelID,
		HeaderCloseID: m5HeaderCloseID,
		BackdropLabel: state.preferenceText(dialog.kind),
		Width:         min(width, size.Width-20),
		Height:        min(height, size.Height-20),
		BaseLayer:     5,
		TrapFocus:     true,
		OnClose:       state.closeM5Dialog,
	})
	if closed {
		return
	}
	defer closeShell()
	inner := panel.Inset(gfx.All(16))
	switch dialog.kind {
	case styleConfiguratorCommand:
		state.paintStyleConfigurator(canvas, inner, dialog)
	case udlManagerCommand:
		state.paintUDLManager(canvas, inner, dialog)
	case projectPanelCommand:
		state.paintProjectName(canvas, inner, dialog)
	}
	if state.m5 == dialog && dialog.focus && len(dialog.fields) > 0 {
		canvas.RequestFocusOnce(m5Fields.At(0))
		dialog.focus = false
	}
	cancel := state.tr("Cancel", "取消")
	// Secondary action (Cancel) sits left of the primary Save button when a Save action is present.
	cancelX := inner.X + inner.Width - 74
	hasPrimarySave := dialog.kind == styleConfiguratorCommand || dialog.kind == projectPanelCommand || (dialog.kind == udlManagerCommand && dialog.udl.action == udlEdit)
	if hasPrimarySave {
		cancelX = inner.X + inner.Width - 156
	}
	if state.m5 == dialog && state.paintDialogButton(canvas, m5CancelID, gfx.Rect{X: cancelX, Y: inner.Y + inner.Height - 29, Width: 74, Height: 29}, cancel, false, false) {
		state.closeM5Dialog()
	}
}

func (state *model) paintM5Field(canvas *gfx.Canvas, bounds gfx.Rect, index int, label, placeholder string, invalid bool) {
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM = bounds.Height, 12
	if invalid {
		theme.Background = state.palette().invalidInput
	}
	id := m5Fields.At(index)
	components.PaintInput(canvas, theme, bounds, components.InputSnapshot{ID: id, Label: label,
		Placeholder: placeholder, Value: state.m5.fields[index].String(), PlatformEditing: canvas.Focused() == id})
}

func (palette *themePalette) m5Button(canvas *gfx.Canvas, id gfx.ID, bounds gfx.Rect, label string, disabled bool) bool {
	background, ink := palette.toolbar, palette.text
	if disabled {
		ink = palette.muted
	} else if canvas.Hovered() == id || canvas.FocusVisible() == id {
		background = palette.hover
	}
	canvas.RoundedBorder(bounds, 6, 1, palette.border, background)
	canvas.LabelCenter(canvas.FitLine(label, 11, gfx.WeightRegular, bounds.Width-6), bounds, gfx.TextStyle{Size: 11, Color: ink})
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled})
	return !disabled && canvas.Clicked(id)
}
