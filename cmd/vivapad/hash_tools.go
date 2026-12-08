package main

import (
	"errors"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/hashops"
)

type hashDialogMode uint8

const (
	hashFromText hashDialogMode = iota + 1
	hashFromFiles
)

var hashCommands = [...]string{"Generate...", "Generate from files...", "Generate from selection into clipboard"}

type hashTextKey struct {
	input     string
	algorithm hashops.Algorithm
	eachLine  bool
}

func hashAlgorithmForName(name string) hashops.Algorithm {
	switch name {
	case "MD5":
		return hashops.MD5
	case "SHA-1":
		return hashops.SHA1
	case "SHA-256":
		return hashops.SHA256
	case "SHA-512":
		return hashops.SHA512
	}
	return 0
}

func (state *model) hashSelectionToClipboard(doc *document.Document) {
	if doc.Editor.SelectionCount() != 1 || state.hasMultipleStreamSelections(doc) {
		state.notice = "Select a single text range to hash"
		return
	}
	selection := doc.Editor.Selection()
	if pane := state.activePane; state.rectangles[pane].active {
		rect := state.rectangles[pane]
		if rect.doc == doc && rect.value == doc.Editor.String() {
			rows := doc.RectangleRows(state.rectangleForPane(pane))
			if len(rows) != 1 {
				state.notice = "Select a single text range to hash"
				return
			}
			selection = rows[0].Range
		}
	}
	if selection.Start == selection.End {
		state.notice = "Select text to hash"
		return
	}
	value, err := doc.TextRangeWithLineEndings(selection)
	if err != nil {
		state.notice = "Hash copy failed: " + err.Error()
		return
	}
	result, err := hashops.Digest(state.hashAlgorithm, []byte(value))
	if err == nil {
		err = app.SetClipboardText(result)
	}
	if err != nil {
		state.notice = "Hash copy failed: " + err.Error()
		return
	}
	state.notice = state.hashAlgorithm.String() + " copied"
}

func (state *model) openHashDialog(mode hashDialogMode) {
	if state.hashAlgorithm == 0 {
		state.notice = "Choose a hash algorithm"
		return
	}
	state.hashDialogOpen, state.hashMode = true, mode
	state.hashInput = text.NewEditor("")
	state.hashInputLayout, state.hashResultLayout = components.TextareaLayout{}, components.TextareaLayout{}
	state.hashResult, state.hashError = "", ""
	state.hashTextKey = hashTextKey{}
	state.hashEachLine, state.hashFocus = false, mode == hashFromText
}

func (state *model) closeHashDialog() {
	state.hashDialogOpen, state.hashInput, state.hashResult, state.hashError, state.hashFocus = false, nil, "", "", false
	state.hashTextKey = hashTextKey{}
	state.hashInputLayout, state.hashResultLayout = components.TextareaLayout{}, components.TextareaLayout{}
}

func (state *model) refreshTextHash(input string) {
	key := hashTextKey{input: input, algorithm: state.hashAlgorithm, eachLine: state.hashEachLine}
	if key == state.hashTextKey {
		return
	}
	state.hashResult, _ = hashops.Text(key.algorithm, key.input, key.eachLine)
	state.hashTextKey = key
}

func (state *model) chooseHashFiles() {
	paths, err := state.openFilesNative(app.OpenFileOptions{Title: state.tr("Choose files to hash", "选择要计算哈希的文件"), AllowMultiple: true})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err == nil {
		state.hashResult, err = hashops.Files(state.hashAlgorithm, paths)
	}
	if err != nil {
		state.hashResult, state.hashError = "", err.Error()
	} else {
		state.hashError = ""
	}
}

func (state *model) copyHashResult() {
	if state.hashResult == "" {
		return
	}
	if err := app.SetClipboardText(state.hashResult); err != nil {
		state.hashError = err.Error()
		return
	}
	state.hashError = ""
}

func (state *model) paintHashMenu(canvas *gfx.Canvas, size gfx.Size, parentLeft, parentRight, rowY float32) {
	width := min(float32(252), size.Width-8)
	x := parentRight
	if x+width > size.Width-2 {
		x = max(2, parentLeft-width)
	}
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: hashScope, Commands: hashCommands[:], Width: width, X: x, AnchorY: rowY - 4,
	})
}

func (state *model) paintHashDialog(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	canvas.SetEscapeTarget(hashCloseID)
	canvas.PushLayer(3)
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, gfx.RGBA(0, 0, 0, 0.25))
	canvas.HitWithOptions(dialogBackdropID, gfx.Rect{Width: size.Width, Height: size.Height}, state.tr("Hash tool", "哈希计算工具"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(4)
	width := min(float32(500), size.Width-32)
	height := min(float32(310), size.Height-24)
	x, y := (size.Width-width)/2, (size.Height-height)/2
	state.paintDialogSurface(canvas, gfx.Rect{X: x, Y: y, Width: width, Height: height})
	smallLabel(canvas, state.tr("Generate ", "生成 ")+state.hashAlgorithm.String(), gfx.Rect{X: x + 20, Y: y + 13, Width: width - 40, Height: 28}, palette.text, 15)
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 28, 12, 2
	theme.Border, theme.Ring = palette.border, palette.accent
	if state.hashMode == hashFromText {
		input := state.hashInput.String()
		selection := state.hashInput.Selection()
		components.PaintTextarea(canvas, theme, gfx.Rect{X: x + 20, Y: y + 46, Width: width - 40, Height: 83}, components.TextareaSnapshot{
			ID: hashInputID, Label: state.tr("Text to hash", "待计算文本"), Value: input, Placeholder: state.tr("Text", "输入文本"), HideEditorText: true, Layout: &state.hashInputLayout,
			ShowCaret: true, Caret: state.hashInput.ByteOffset(state.hashInput.Caret()),
			SelectionStart: state.hashInput.ByteOffset(selection.Start), SelectionEnd: state.hashInput.ByteOffset(selection.End),
		})
		if state.hashFocus {
			canvas.RequestFocus(hashInputID)
			state.hashFocus = false
		}
		checkbox := gfx.Rect{X: x + 20, Y: y + 135, Width: width - 40, Height: 23}
		if canvas.Clicked(hashEachLineID) {
			state.hashEachLine = !state.hashEachLine
		}
		box := gfx.Rect{X: checkbox.X, Y: checkbox.Y + 3, Width: 17, Height: 17}
		canvas.Border(box, 1, palette.border, palette.popup)
		if state.hashEachLine {
			canvas.DrawIcon(checkIcon, box.Inset(gfx.All(2)), palette.accent)
		}
		eachLineLabel := state.tr("Hash each line", "按行分别计算哈希")
		smallLabel(canvas, eachLineLabel, gfx.Rect{X: checkbox.X + 26, Y: checkbox.Y, Width: checkbox.Width - 26, Height: 23}, palette.text, 11)
		canvas.HitWithOptions(hashEachLineID, checkbox, eachLineLabel, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: state.hashEachLine})
		state.refreshTextHash(input)
	} else {
		choose := gfx.Rect{X: x + 20, Y: y + 52, Width: 146, Height: 28}
		canvas.Border(choose, 1, palette.border, palette.toolbar)
		canvas.LabelCenter(state.tr("Choose files...", "选择文件..."), choose, gfx.TextStyle{Size: 11, Color: palette.text})
		if hitButton(canvas, hashBrowseID, choose, state.tr("Choose files to hash", "选择要计算哈希的文件")) {
			canvas.AfterPaint(state.chooseHashFiles)
		}
	}
	resultY := y + 163
	if state.hashMode == hashFromFiles {
		resultY = y + 90
	}
	components.PaintTextarea(canvas, theme, gfx.Rect{X: x + 20, Y: resultY, Width: width - 40, Height: y + height - 60 - resultY}, components.TextareaSnapshot{
		ID: hashResultID, Label: state.tr("Hash result", "哈希结果"), Value: state.hashResult, ReadOnly: true, Placeholder: state.tr("Result", "结果"), Layout: &state.hashResultLayout,
	})
	if state.hashError != "" {
		message := canvas.FitLine(state.statusMessage(state.hashError), 11, gfx.WeightRegular, width-40)
		smallLabel(canvas, message, gfx.Rect{X: x + 20, Y: y + height - 52, Width: width - 40, Height: 18}, palette.accent, 11)
	}
	for _, button := range []struct {
		id    gfx.ID
		label string
		x     float32
	}{
		{hashCopyID, state.tr("Copy", "复制"), x + width - 190},
		{hashCloseID, state.tr("Close", "关闭"), x + width - 100},
	} {
		bounds := gfx.Rect{X: button.x, Y: y + height - 43, Width: 80, Height: 28}
		canvas.Border(bounds, 1, palette.border, palette.toolbar)
		canvas.LabelCenter(button.label, bounds, gfx.TextStyle{Size: 11, Color: palette.text})
		if hitButton(canvas, button.id, bounds, button.label) {
			if button.id == hashCloseID {
				state.closeHashDialog()
			} else {
				state.copyHashResult()
			}
		}
	}
	canvas.PopLayer()
	canvas.PopLayer()
}
