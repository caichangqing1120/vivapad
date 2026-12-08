package main

import (
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"golang.org/x/text/language"
	"vivapad/internal/datetime"
	"vivapad/internal/document"
)

var insertDateCommands = [...]string{"Date Time (short)", "Date Time (long)", "Date Time (customized)"}

func (state *model) insertDateTime(doc *document.Document, kind datetime.Kind) {
	clock := state.clock
	if clock == nil {
		clock = time.Now
	}
	locale := language.Und
	if preferred := app.PreferredLanguages(); len(preferred) > 0 {
		locale = language.Make(preferred[0])
	}
	value, err := datetime.Format(clock(), kind, state.dateTimeFormat, state.dateTimeReverse, locale)
	if err != nil {
		state.notice = "Date time format: " + err.Error()
		return
	}
	state.editWithBookmarkAnchor(doc, func() { doc.Editor.ReplaceRange(doc.Editor.Selection(), value) })
	state.notice = "Inserted date and time"
}

func (state *model) openDateTimeDialog() {
	state.dateTimeDraft = text.NewEditor(state.dateTimeFormat)
	state.dateTimeDraft.SetSelection(text.Range{Start: 0, End: state.dateTimeDraft.RuneCount()})
	state.dateTimeDraftReverse = state.dateTimeReverse
	state.dateTimeError = ""
	state.dateTimeDialogOpen, state.dateTimeFocus = true, true
}

func (state *model) closeDateTimeDialog() {
	state.dateTimeDialogOpen, state.dateTimeDraft, state.dateTimeFocus, state.dateTimeError = false, nil, false, ""
}

func (state *model) applyDateTimeSettings() {
	if !state.dateTimeDialogOpen || state.dateTimeDraft == nil {
		return
	}
	pattern := state.dateTimeDraft.String()
	if err := datetime.ValidatePattern(pattern); err != nil {
		state.dateTimeError = err.Error()
		return
	}
	previousFormat, previousOrder := state.dateTimeFormat, state.dateTimeReverse
	state.dateTimeFormat, state.dateTimeReverse = pattern, state.dateTimeDraftReverse
	if err := state.savePreferences(); err != nil {
		state.dateTimeFormat, state.dateTimeReverse = previousFormat, previousOrder
		state.dateTimeError = err.Error()
		return
	}
	state.closeDateTimeDialog()
	state.notice = "Date time format saved"
}

func (state *model) paintInsertDateMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: insertDateScope, Commands: insertDateCommands[:], MaxWidth: 230, AnchorY: menuHeight + 4 + 19*17,
	})
}

var dateTimeHeaderCloseID = tree.ID(page, "date-time-header-close")

func (state *model) paintDateTimeDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	surface := state.settingsColors()
	width := min(float32(420), size.Width-32)
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		EscapeID:      dateTimeCancelID,
		HeaderCloseID: dateTimeHeaderCloseID,
		BackdropLabel: state.tr("Date time settings", "日期时间格式设置"),
		Title:         state.tr("Date Time Format", "日期时间格式"),
		Width:         width,
		Height:        208,
		OnClose: func() {
			state.closeDateTimeDialog()
			state.requestEditorCommandFocus()
		},
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 30, 12, 6
	theme.Border, theme.Ring = surface.btnBorder, palette.accent
	theme.Background = surface.card
	components.PaintInput(canvas, theme, gfx.Rect{X: x + 20, Y: y + 48, Width: width - 40, Height: 30}, components.InputSnapshot{
		ID: dateTimeFieldID, Label: state.tr("Customized format", "自定义格式"), Value: state.dateTimeDraft.String(), PlatformEditing: canvas.Focused() == dateTimeFieldID,
	})
	if state.dateTimeFocus {
		canvas.RequestFocus(dateTimeFieldID)
		state.dateTimeFocus = false
	}
	toggle := gfx.Rect{X: x + 20, Y: y + 88, Width: width - 40, Height: 24}
	box := gfx.Rect{X: toggle.X, Y: toggle.Y + 4, Width: 15, Height: 15}
	state.paintModernCheckbox(canvas, palette, box, state.dateTimeDraftReverse)
	smallLabel(canvas, state.tr("Date before time (short and long)", "日期在前，时间在后（短/长格式）"), gfx.Rect{X: x + 42, Y: toggle.Y, Width: width - 64, Height: 24}, palette.text, 11)
	canvas.HitWithOptions(dateTimeReverseID, toggle, state.tr("Date before time", "日期在前，时间在后"), gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: state.dateTimeDraftReverse})
	if canvas.Clicked(dateTimeReverseID) {
		state.dateTimeDraftReverse = !state.dateTimeDraftReverse
	}
	if state.dateTimeError != "" {
		message := canvas.FitLine(state.statusMessage(state.dateTimeError), 11, gfx.WeightRegular, width-40)
		smallLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + 120, Width: width - 40, Height: 21}, palette.accent, 11)
	}
	for _, button := range []struct {
		id      gfx.ID
		label   string
		x       float32
		primary bool
	}{
		{dateTimeCancelID, state.tr("Cancel", "取消"), x + width - 190, false},
		{dateTimeApplyID, state.tr("Save", "保存"), x + width - 100, true},
	} {
		bounds := gfx.Rect{X: button.x, Y: y + 158, Width: 80, Height: 30}
		if state.paintDialogButton(canvas, button.id, bounds, button.label, button.primary, false) {
			if button.id == dateTimeCancelID {
				state.closeDateTimeDialog()
			} else {
				state.applyDateTimeSettings()
			}
		}
	}
}
