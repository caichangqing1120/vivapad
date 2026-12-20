package main

import (
	"time"

	"github.com/vivaui/viva/gfx"
)

const toastDuration = 2400 * time.Millisecond

const toastActionDuration = 6500 * time.Millisecond

var toastActionID = tree.ID(page, "toast-action")

type toastKind uint8

const (
	toastSuccess toastKind = iota
	toastWarning
	toastError
)

type toastState struct {
	message     string
	kind        toastKind
	until       time.Time
	actionLabel string
}

func (state *model) showToast(message string) {
	state.showToastKind(message, toastSuccess)
}

func (state *model) showToastKind(message string, kind toastKind) {
	state.toast = toastState{message: message, kind: kind, until: time.Now().Add(toastDuration)}
	state.toastAction = nil
	state.invalidator.Invalidate()
}

func (state *model) showToastAction(message, actionLabel string, actionFn func()) {
	state.toast = toastState{
		message:     message,
		kind:        toastSuccess,
		until:       time.Now().Add(toastActionDuration),
		actionLabel: actionLabel,
	}
	state.toastAction = actionFn
	state.invalidator.Invalidate()
}

func (state *model) paintToast(canvas *gfx.Canvas, size gfx.Size, status float32) {
	if state.toast.message == "" {
		return
	}
	remaining := time.Until(state.toast.until)
	if remaining <= 0 {
		state.toast = toastState{}
		state.toastAction = nil
		return
	}
	canvas.RequestFrameIn(remaining)
	if size.Width < 100 || size.Height < status+60 {
		return
	}
	colors := state.palette()
	fontSize := state.interfaceSize(12)
	actionW := float32(0)
	if state.toast.actionLabel != "" {
		actionW = max(48, canvas.TextWidthWeight(state.toast.actionLabel, state.interfaceSize(11), gfx.WeightSemibold)+18)
	}
	width := min(float32(400)+actionW, size.Width-28, canvas.TextWidth(state.toast.message, fontSize)+44+actionW+8)
	bounds := gfx.Rect{X: size.Width - width - 14, Y: size.Height - status - 46, Width: width, Height: 34}
	icon, iconColor := checkIcon, colors.pin
	switch state.toast.kind {
	case toastWarning:
		icon, iconColor = warningIcon, colors.warning
	case toastError:
		icon, iconColor = closeIcon, colors.danger
	}
	canvas.PushLayer(9)
	canvas.Rounded(gfx.Rect{X: bounds.X, Y: bounds.Y + 2, Width: bounds.Width, Height: bounds.Height + 2}, 10, gfx.RGBA(0, 0, 0, .13))
	canvas.RoundedBorder(bounds, 10, 1, colors.border, colors.popup)
	canvas.DrawIcon(icon, gfx.Rect{X: bounds.X + 10, Y: bounds.Y + 9, Width: 16, Height: 16}, iconColor)
	msgW := width - 41
	if actionW > 0 {
		msgW -= actionW + 6
	}
	state.interfaceLabel(canvas, state.toast.message, gfx.Rect{X: bounds.X + 32, Y: bounds.Y, Width: msgW, Height: 34}, colors.text, 12)
	if actionW > 0 {
		btn := gfx.Rect{X: bounds.X + width - actionW - 8, Y: bounds.Y + 6, Width: actionW, Height: 22}
		fill := colors.toolbar
		if canvas.Hovered() == toastActionID {
			fill = colors.hover
		}
		canvas.RoundedBorder(btn, 6, 1, colors.accent, fill)
		canvas.LabelCenter(state.toast.actionLabel, btn, gfx.TextStyle{Size: state.interfaceSize(11), Weight: gfx.WeightSemibold, Color: colors.accent})
		if hitButton(canvas, toastActionID, btn, state.toast.actionLabel) {
			fn := state.toastAction
			state.toast = toastState{}
			state.toastAction = nil
			if fn != nil {
				canvas.AfterPaint(fn)
			}
		}
	}
	canvas.PopLayer()
}
