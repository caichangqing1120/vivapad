package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/recent"
)

func (state *model) requestRename() {
	doc := state.space.Current()
	if doc.Path == "" {
		state.renameDoc = doc
		state.renameField = text.NewEditor(doc.Name)
		state.renameField.SetSelection(text.Range{Start: 0, End: state.renameField.RuneCount()})
		state.renameFocus = true
		return
	}
	if state.isPrivateDataPath(doc.Path) {
		state.notice = "Cannot rename an internal VivaPad data file"
		return
	}
	if state.nativePickerActive {
		return
	}
	extension := strings.TrimPrefix(filepath.Ext(doc.Name), ".")
	defer state.requestNativeChooserFocus()
	path, err := state.saveFileNative(app.SaveFileOptions{Title: state.tr("Rename", "重命名"), SuggestedName: doc.Name, DefaultExtension: extension})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.notice = err.Error()
		}
		return
	}
	plan, err := doc.PrepareRename(path)
	if err != nil {
		state.notice = "Rename failed: " + err.Error()
		return
	}
	if !state.renameDestinationAvailable(doc, plan.Target) {
		return
	}
	if plan.Target == doc.Path {
		state.notice = "File name unchanged"
		return
	}
	if plan.TargetExists {
		state.renameSource = doc
		state.renamePlan = plan
		return
	}
	state.applyRenamePlan(plan, false)
}

func (state *model) renameDestinationAvailable(doc *document.Document, path string) bool {
	if state.isPrivateDataPath(path) {
		state.notice = "Rename destination is an internal VivaPad data file"
		return false
	}
	target, _ := os.Stat(path)
	for _, other := range state.space.Documents {
		if other != doc && other.Path != "" && destinationMatchesFile(path, target, other.Path) {
			state.notice = "Rename destination is already open in another tab"
			return false
		}
	}
	return true
}

func (state *model) applyRenamePlan(plan *document.RenamePlan, replace bool) {
	doc := state.renameSource
	if doc == nil {
		doc = state.space.Current()
	}
	if replace && !state.renameDestinationAvailable(doc, plan.Target) {
		return
	}
	oldPath := doc.Path
	if err := plan.Apply(replace); err != nil {
		state.notice = "Rename failed: " + err.Error()
		return
	}
	state.renamePlan, state.renameSource = nil, nil
	entries := state.recentEntries[:0]
	for _, entry := range state.recentEntries {
		if entry.Path != oldPath {
			entries = append(entries, entry)
		}
	}
	state.recentEntries = entries
	state.configureCode(doc)
	state.notice = "Renamed to " + doc.Name
	if state.recentPath != "" {
		if err := recent.Remove(state.recentPath, oldPath); err != nil {
			state.notice = "Recent files not updated: " + err.Error()
		}
	}
	state.stopMonitorAfterPathChange(doc)
	state.rememberRecent(doc)
	if replace {
		state.requestNativeChooserFocus()
	}
}

func (state *model) applyUntitledRename() {
	doc := state.renameDoc
	if doc == nil || state.renameField == nil {
		return
	}
	name := strings.TrimSpace(state.renameField.String())
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\\/:*?\"<>|\r\n\t") || len([]rune(name)) > 254 {
		state.notice = "Rename failed: enter a valid tab name"
		return
	}
	for _, other := range state.space.Documents {
		if other != doc && strings.EqualFold(other.Name, name) {
			state.notice = "Rename failed: name is already in use"
			return
		}
	}
	doc.Name = name
	state.configureCode(doc)
	state.renameDoc, state.renameField = nil, nil
	state.notice = "Renamed tab to " + name
}

func (state *model) cancelRename() {
	wasConfirmingReplace := state.renamePlan != nil
	state.renameDoc, state.renameSource, state.renameField, state.renamePlan = nil, nil, nil, nil
	state.renameFocus = false
	if wasConfirmingReplace {
		state.requestNativeChooserFocus()
	}
}

var renameHeaderCloseID = tree.ID(page, "rename-header-close")

func (state *model) paintRenameDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	width := min(float32(388), size.Width-32)
	title := state.tr("Replace existing file?", "替换已有文件？")
	if state.renameDoc != nil {
		title = state.tr("Rename Current Tab", "重命名当前标签页")
	}
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      renameCancelID,
		HeaderCloseID: renameHeaderCloseID,
		BackdropLabel: state.tr("Rename dialog", "重命名对话框"),
		Title:         title,
		Width:         width,
		Height:        158,
		TrapFocus:     true,
		OnClose:       state.cancelRename,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	if state.renameDoc != nil {
		theme := state.uiTheme()
		theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 28, 12, 6
		theme.Border, theme.Ring = palette.border, palette.accent
		components.PaintInput(canvas, theme, gfx.Rect{X: x + 20, Y: y + 55, Width: width - 40, Height: 28}, components.InputSnapshot{
			ID: renameFieldID, Label: state.tr("New tab name", "新标签名称"), Value: state.renameField.String(), PlatformEditing: canvas.Focused() == renameFieldID,
		})
		if state.renameFocus {
			canvas.RequestFocus(renameFieldID)
			state.renameFocus = false
		}
	} else {
		name := canvas.FitLine(filepath.Base(state.renamePlan.Target), 13, gfx.WeightRegular, width-40)
		smallLabel(canvas, name, gfx.Rect{X: x + 20, Y: y + 50, Width: width - 40, Height: 24}, palette.text, 13)
		directory := canvas.FitLine(filepath.Dir(state.renamePlan.Target), 10, gfx.WeightRegular, width-40)
		smallLabel(canvas, directory, gfx.Rect{X: x + 20, Y: y + 75, Width: width - 40, Height: 20}, palette.muted, 10)
	}
	// Secondary action (Cancel) on left, primary action (Rename/Replace) on right.
	primaryID, primaryLabel := renameApplyID, state.tr("Rename", "重命名")
	if state.renamePlan != nil {
		primaryID, primaryLabel = renameConfirmID, state.tr("Replace", "替换")
	}
	for _, button := range []struct {
		id      gfx.ID
		label   string
		x       float32
		primary bool
	}{
		{renameCancelID, state.tr("Cancel", "取消"), x + width - 196, false},
		{primaryID, primaryLabel, x + width - 104, true},
	} {
		bounds := gfx.Rect{X: button.x, Y: y + 105, Width: 80, Height: 30}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			switch button.id {
			case renameCancelID:
				state.cancelRename()
			case renameApplyID:
				state.applyUntitledRename()
			case renameConfirmID:
				state.applyRenamePlan(state.renamePlan, true)
			}
		}
	}
}
