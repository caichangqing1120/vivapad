package main

import (
	"errors"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func (state *model) openSaveSessionOptions() {
	if _, err := state.nppSessionStateWithFolders(false); err != nil {
		state.notice = err.Error()
		return
	}
	if state.saveSessionPicker != nil {
		if state.nativePickerActive {
			return
		}
		defer state.requestNativeChooserFocus()
		selection, err := state.saveFileWithCheckboxNative(
			app.SaveFileOptions{Title: state.tr("Save Session", "保存会话"), SuggestedName: "session.xml", DefaultExtension: "xml"},
			app.SaveFileCheckbox{Label: state.tr("Save Folder as Workspace", "同时保存文件夹工作区"), Checked: state.folderVisible},
		)
		if err == nil {
			state.saveNPPSessionSelection(selection)
			return
		}
		if errors.Is(err, app.ErrCanceled) {
			return
		}
		if !errors.Is(err, app.ErrUnsupported) && !errors.Is(err, app.ErrNoDriverResponse) {
			state.notice = err.Error()
			return
		}
	}
	state.saveSessionOptionsOpen = true
	state.saveSessionIncludeWorkspace = state.folderVisible
	state.saveSessionError = ""
}

var saveSessionHeaderCloseID = tree.ID(page, "save-session-header-close")

func (state *model) paintSaveSessionOptions(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	width, height := min(float32(420), size.Width-32), float32(180)
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      saveSessionCancelID,
		HeaderCloseID: saveSessionHeaderCloseID,
		BackdropLabel: state.tr("Save Session options", "保存会话选项"),
		Title:         state.tr("Save Session", "保存会话"),
		Width:         width,
		Height:        height,
		OnClose:       func() { state.saveSessionOptionsOpen = false },
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + 52, Width: width - 2, Height: 1}, palette.border)
	box := gfx.Rect{X: x + 22, Y: y + 71, Width: 17, Height: 17}
	canvas.Border(box, 1, palette.border, palette.popup)
	if state.saveSessionIncludeWorkspace {
		canvas.DrawIcon(checkIcon, box.Inset(gfx.All(2)), palette.accent)
	}
	toggle := gfx.Rect{X: x + 20, Y: y + 65, Width: width - 40, Height: 29}
	wsLabel := state.tr("Save Folder as Workspace", "同时保存文件夹工作区")
	smallLabel(canvas, wsLabel, gfx.Rect{X: x + 48, Y: toggle.Y, Width: width - 70, Height: toggle.Height}, palette.text, 11)
	canvas.HitWithOptions(saveSessionWorkspaceID, toggle, wsLabel, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: state.saveSessionIncludeWorkspace, Disabled: !state.folderVisible})
	if canvas.Clicked(saveSessionWorkspaceID) && state.folderVisible {
		state.saveSessionIncludeWorkspace = !state.saveSessionIncludeWorkspace
		state.saveSessionError = ""
	}
	if state.saveSessionError != "" {
		message := canvas.FitLine(state.statusMessage(state.saveSessionError), 11, gfx.WeightRegular, width-40)
		smallLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + 105, Width: width - 40, Height: 18}, palette.accent, 11)
	}
	canvas.Fill(gfx.Rect{X: x + 1, Y: y + height - 52, Width: width - 2, Height: 1}, palette.border)
	// Secondary action (Cancel) on left, primary action (Save...) on right.
	for _, button := range []struct {
		id      gfx.ID
		label   string
		offset  float32
		primary bool
	}{
		{saveSessionCancelID, state.tr("Cancel", "取消"), 199, false},
		{saveSessionConfirmID, state.tr("Save...", "保存..."), 101, true},
	} {
		bounds := gfx.Rect{X: x + width - button.offset, Y: y + height - 41, Width: 86, Height: 28}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			if button.id == saveSessionCancelID {
				state.saveSessionOptionsOpen = false
			} else {
				includeWorkspace := state.saveSessionIncludeWorkspace
				canvas.AfterPaint(func() { state.saveNPPSession(includeWorkspace) })
			}
		}
	}
}
