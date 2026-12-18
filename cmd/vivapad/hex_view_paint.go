package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/hexview"
)

func hexOffsetDigits(size int64) int {
	if size > 1<<48 {
		return 16
	}
	if size > 1<<32 {
		return 12
	}
	return 8
}
func hexByteColumn(index int) int { return index*3 + index/8 }

func (state *model) hexSegmented(canvas *gfx.Canvas, bounds gfx.Rect, scope gfx.Scope, labels []string, selected int, disabled bool) int {
	palette := state.palette()
	canvas.RoundedBorder(bounds, 6, 1, palette.border, palette.inputBackground)
	if len(labels) == 0 {
		return selected
	}
	cellW := bounds.Width / float32(len(labels))
	font := state.interfaceSize(11)
	for index, label := range labels {
		cell := gfx.Rect{X: bounds.X + float32(index)*cellW, Y: bounds.Y, Width: cellW, Height: bounds.Height}
		id := scope.At(index)
		active := index == selected
		color := palette.text
		if disabled {
			color = palette.muted
		} else if active {
			canvas.Rounded(cell.Inset(gfx.All(2)), 4, palette.toolbarSelected)
			color = palette.accent
		} else if canvas.Hovered() == id {
			canvas.Rounded(cell.Inset(gfx.All(2)), 4, palette.hover)
		}
		canvas.LabelCenter(canvas.FitLine(label, font, gfx.WeightRegular, cell.Width-4), cell, gfx.TextStyle{Size: font, Color: color})
		canvas.HitWithOptions(id, cell, label, gfx.HitOptions{Role: gfx.RoleRadio, Checked: active, Disabled: disabled})
		if !disabled && canvas.Clicked(id) {
			selected = index
		}
	}
	return selected
}

func (state *model) hexInspectorText(d *hexDialog) string {
	if d.source == nil || d.cursor < 0 || d.cursor >= d.size() {
		return state.tr("Inspector: —", "数据透视：—")
	}
	var buf [8]byte
	var n int
	var err error
	if d.buffer != nil {
		n, err = d.buffer.ReadAt(buf[:], d.cursor)
	} else {
		n, err = d.source.ReadAt(buf[:], d.cursor)
	}
	if err != nil && err != io.EOF {
		n = 0
	}
	if n <= 0 {
		return state.tr("Inspector: —", "数据透视：—")
	}
	u8 := buf[0]
	i16 := "—"
	if n >= 2 {
		i16 = fmt.Sprintf("%d", int16(binary.LittleEndian.Uint16(buf[:2])))
	}
	i32 := "—"
	if n >= 4 {
		i32 = fmt.Sprintf("%d", int32(binary.LittleEndian.Uint32(buf[:4])))
	}
	i64 := "—"
	if n >= 8 {
		i64 = fmt.Sprintf("%d", int64(binary.LittleEndian.Uint64(buf[:8])))
	}
	r, rSize := utf8.DecodeRune(buf[:n])
	ch := "·"
	if r != utf8.RuneError && rSize > 0 && r >= 0x20 && r != 0x7f {
		ch = fmt.Sprintf("%q", r)
	}
	return fmt.Sprintf("u8: 0x%02X (%d)   ·   i16: %s   ·   i32: %s   ·   i64: %s   ·   UTF-8: %s", u8, u8, i16, i32, i64, ch)
}

func (state *model) paintHexView(canvas *gfx.Canvas, size gfx.Size) {
	d, p := state.hexView, state.palette()
	bounds := gfx.Rect{Width: size.Width, Height: size.Height}
	canvas.PushFocusScope(hexDialogID)
	canvas.TrapFocus(hexDialogID)
	canvas.SetEscapeTarget(hexCloseID)
	canvas.PushLayer(6)
	defer func() { canvas.PopLayer(); canvas.PopFocusScope() }()
	canvas.Fill(bounds, p.editorBackground)
	canvas.HitWithOptions(dialogBackdropID, bounds, state.preferenceText(hexViewCommand), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	topInset := float32(10)
	if !state.fullscreen {
		leading, trailing := state.titlebarInsets(canvas)
		if state.customTitlebar || leading > 0 || trailing > 0 {
			tbH := customTitlebarHeightFor(state, false)
			topInset = max(topInset, tbH+6)
			if state.customTitlebar {
				if dragW := size.Width - leading - trailing; dragW > 0 {
					canvas.MoveRegion(gfx.Rect{X: leading, Y: 0, Width: dragW, Height: tbH})
				}
			}
		}
	}
	inner := bounds.Inset(gfx.Insets{Top: topInset, Right: 10, Bottom: 10, Left: 10})
	row := func(y, h float32) gfx.Rect { return gfx.Rect{X: inner.X, Y: y, Width: inner.Width, Height: h} }
	button := func(id gfx.ID, x, y, w float32, label string, disabled bool, active bool) bool {
		b := gfx.Rect{X: x, Y: y, Width: w, Height: 25}
		bg, border, fg := p.toolbar, p.border, p.text
		if disabled {
			fg = p.muted
		} else if active {
			bg, border, fg = p.toolbarSelected, p.accent, p.accent
		} else if canvas.Hovered() == id {
			bg = p.hover
		}
		canvas.RoundedBorder(b, 6, 1, border, bg)
		canvas.LabelCenter(canvas.FitLine(label, 11, gfx.WeightRegular, b.Width-6), b, gfx.TextStyle{Size: 11, Color: fg})
		canvas.HitWithOptions(id, b, label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled, Selected: active})
		return !disabled && canvas.Clicked(id)
	}
	field := func(bounds gfx.Rect, id gfx.ID, label, placeholder, value string, disabled bool) {
		theme := state.uiTheme()
		theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = bounds.Height, state.interfaceSize(12), 6
		focused := canvas.Focused() == id && !disabled
		display := value
		if !focused {
			display = canvas.FitLine(value, theme.Metrics.FontSizeM, gfx.WeightRegular, max(12, bounds.Width-28))
		}
		components.PaintInput(canvas, theme, bounds, components.InputSnapshot{
			ID: id, Label: label, Placeholder: placeholder, Value: value, DisplayValue: display, Hint: value, Disabled: disabled, PlatformEditing: focused,
		})
	}
	right := inner.X + inner.Width
	toolbarRows := 4
	if d.saveAs {
		toolbarRows = 5
	}
	toolbarBox := gfx.Rect{X: inner.X, Y: inner.Y, Width: inner.Width, Height: float32(toolbarRows*30 + 6)}
	canvas.RoundedBorder(toolbarBox, 9, 1, p.chromeLine, p.popup)
	padX := inner.X + 8
	padRight := right - 8
	y := inner.Y + 6

	// Row 1: Title + File path + Browse + Open + Close
	titleW := min(float32(110), max(72, inner.Width*0.16))
	state.interfaceLabel(canvas, state.preferenceText(hexViewCommand), gfx.Rect{X: padX, Y: y, Width: titleW, Height: 25}, p.text, 13)
	pathX := padX + titleW + 6
	browseW := float32(62)
	pathW := max(80, padRight-138-browseW-6-pathX)
	field(gfx.Rect{X: pathX, Y: y, Width: pathW, Height: 25}, hexPathID, state.tr("File path", "文件路径"), state.tr("Paste or type a file path", "粘贴或输入文件路径"), d.path.String(), d.confirmClose)
	if button(hexBrowseOpenID, padRight-132-browseW-6, y, browseW, state.tr("Browse…", "浏览…"), d.confirmClose, false) {
		canvas.AfterPaint(state.browseHexOpenFile)
	}
	if button(hexOpenID, padRight-132, y, 62, state.tr("Open", "打开"), d.confirmClose, false) {
		state.loadHexPath()
		canvas.RequestFocus(hexGridID)
	}
	if button(hexCloseID, padRight-64, y, 64, state.tr("Close", "关闭"), false, false) {
		if state.closeHexView() {
			return
		}
	}

	// Row 2: Bytes/row + Decode + Go to offset
	y += 30
	selected := 0
	if d.bytesPerRow == 16 {
		selected = 1
	} else if d.bytesPerRow == 32 {
		selected = 2
	}
	rowsW := float32(102)
	selected = state.hexSegmented(canvas, gfx.Rect{X: padX, Y: y, Width: rowsW, Height: 25}, hexRowsScope, []string{"8", "16", "32"}, selected, d.confirmClose)
	n := []int{8, 16, 32}[selected]
	if n != d.bytesPerRow {
		d.bytesPerRow = n
		d.reveal(d.cursor)
	}
	encX := padX + rowsW + 8
	encW := min(float32(232), max(172, inner.Width*0.36))
	encoding := state.hexSegmented(canvas, gfx.Rect{X: encX, Y: y, Width: encW, Height: 25}, hexEncodingScope, []string{"ASCII", "UTF-8", "GB18030", "Latin-1"}, int(d.encoding), d.confirmClose)
	if d.encoding != hexview.Encoding(encoding) {
		d.encoding = hexview.Encoding(encoding)
		d.cancelSearch()
		d.searched = false
		state.hexReadyMessage()
	}
	offX := encX + encW + 8
	goW := float32(58)
	offW := max(64, padRight-goW-6-offX)
	field(gfx.Rect{X: offX, Y: y, Width: offW, Height: 25}, hexOffsetID, state.tr("Go to offset", "跳转到偏移"), state.tr("0x7B / +16", "偏移 0x7B"), d.offset.String(), d.source == nil || d.confirmClose)
	if button(hexGoID, padRight-goW, y, goW, state.tr("Go", "跳转"), d.source == nil || d.confirmClose, false) {
		state.goHexOffset()
		canvas.RequestFocus(hexGridID)
	}

	// Row 3: Search mode + Search query + Prev/Next/Cancel
	y += 30
	searchMode := 0
	if d.textSearch {
		searchMode = 1
	}
	modeW := min(float32(142), max(108, inner.Width*0.20))
	mode := state.hexSegmented(canvas, gfx.Rect{X: padX, Y: y, Width: modeW, Height: 25}, hexSearchScope, []string{state.tr("Hex bytes", "十六进制字节"), state.tr("Text", "文本")}, searchMode, d.confirmClose)
	if d.textSearch != (mode == 1) {
		d.textSearch = mode == 1
		d.cancelSearch()
		d.searched = false
		state.hexReadyMessage()
	}
	qX := padX + modeW + 8
	qW := max(80, padRight-212-qX)
	field(gfx.Rect{X: qX, Y: y, Width: qW, Height: 25}, hexQueryID, state.tr("Search", "搜索"), state.tr("Byte sequence or text", "字节序列或文本"), d.query.String(), d.confirmClose)
	if button(hexPrevID, padRight-206, y, 66, state.tr("Previous", "上一个"), d.source == nil || d.confirmClose, false) {
		state.startHexSearch(true)
	}
	if button(hexNextID, padRight-134, y, 64, state.tr("Next", "下一个"), d.source == nil || d.confirmClose, false) {
		state.startHexSearch(false)
	}
	if button(hexCancelSearchID, padRight-64, y, 64, state.tr("Cancel", "取消"), d.job == nil || d.confirmClose, false) {
		d.cancelSearch()
		state.hexMessage(state.tr("Search canceled", "已取消搜索"), false)
	}

	// Row 4: Action controls
	y += 30
	editLabel := state.tr("Edit mode", "编辑模式")
	if button(hexEditID, padX, y, 96, editLabel, d.source == nil || d.size() > hexview.MaxEditSize || d.confirmClose, d.buffer != nil) {
		state.toggleHexEdit()
		canvas.RequestFocus(hexGridID)
	}
	if button(hexSaveID, padX+102, y, 64, state.tr("Save", "保存"), d.buffer == nil || d.confirmClose, false) {
		state.saveHexView(false)
		canvas.RequestFocus(hexGridID)
	}
	if button(hexSaveAsID, padX+172, y, 86, state.tr("Save As…", "另存为…"), d.buffer == nil || d.confirmClose, d.saveAs) {
		d.saveAs = true
		canvas.RequestFocus(hexSavePathID)
	}
	if button(hexRefreshID, padX+264, y, 68, state.tr("Refresh", "刷新"), d.source == nil || d.buffer != nil || d.confirmClose, false) {
		state.refreshHexView()
	}
	follow := state.tr("Follow tail", "跟随末尾")
	if button(hexFollowID, padX+338, y, min(110, padRight-(padX+338)), follow, d.source == nil || d.buffer != nil || d.confirmClose, d.follow) {
		d.follow = !d.follow
		state.refreshHexView()
	}
	if d.saveAs {
		y += 30
		browseSaveW := float32(62)
		field(gfx.Rect{X: padX, Y: y, Width: max(80, padRight-92-browseSaveW-6-padX), Height: 25}, hexSavePathID, state.tr("Save As path", "另存为路径"), state.tr("Enter a different destination path, then press Enter", "输入其他目标路径并按 Enter"), d.savePath.String(), false)
		if button(hexBrowseSaveID, padRight-86-browseSaveW-6, y, browseSaveW, state.tr("Browse…", "浏览…"), false, false) {
			canvas.AfterPaint(state.browseHexSaveAsFile)
		}
		if button(hexSaveAsApplyID, padRight-86, y, 86, state.tr("Save As", "另存为"), false, false) {
			state.saveHexView(true)
		}
	}

	gridTop := toolbarBox.Y + toolbarBox.Height + 6
	footer := inner.Y + inner.Height - 68
	state.paintHexGrid(canvas, gfx.Rect{X: inner.X, Y: gridTop, Width: inner.Width, Height: max(1, footer-gridTop-6)})
	inspectorRect := row(footer, 22)
	canvas.RoundedBorder(inspectorRect, 5, 1, p.chromeLine, p.tabs)
	canvas.Label(canvas.FitLine(state.hexInspectorText(d), 11, gfx.WeightRegular, max(20, inspectorRect.Width-16)), inspectorRect.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: p.text, Mono: true})
	status := fmt.Sprintf(state.tr("%d bytes   Offset: 0x%0*X (%d)", "%d 字节   偏移：0x%0*X (%d)"), d.size(), hexOffsetDigits(d.size()), d.cursor, d.cursor)
	if d.buffer != nil {
		if d.dirty() {
			status += " *"
		}
		if d.decoded {
			status += state.tr("   Decode column", "   解码列")
		} else if d.low {
			status += state.tr("   Low nibble", "   低半字节")
		} else {
			status += state.tr("   High nibble", "   高半字节")
		}
	}
	if d.size() > hexview.MaxEditSize {
		status += state.tr("   >64 MiB: read-only", "   >64 MiB：仅可只读浏览")
	}
	state.interfaceLabel(canvas, status, row(footer+24, 21), p.muted, 11)
	color := p.text
	if d.failed {
		color = p.danger
	}
	state.interfaceLabel(canvas, d.message, row(footer+45, 22), color, 12)
	if d.focus {
		if d.source == nil {
			canvas.RequestFocusOnce(hexPathID)
		} else {
			canvas.RequestFocusOnce(hexGridID)
		}
		d.focus = false
	}
	if d.confirmClose {
		state.paintHexCloseConfirm(canvas, size)
	}
}

func (state *model) paintHexGrid(canvas *gfx.Canvas, bounds gfx.Rect) {
	d, p := state.hexView, state.palette()
	const font float32 = 13
	d.cell, d.rowHeight = canvas.MonoCellSize(font, 0)
	d.cell = max(1, d.cell)
	d.rowHeight = max(20, d.rowHeight)
	if d.grid.Width != max(1, bounds.Width-14) {
		d.revealColumn = true
	}
	d.grid = gfx.Rect{X: bounds.X, Y: bounds.Y, Width: max(1, bounds.Width-14), Height: max(1, bounds.Height-14)}
	d.visible = max(1, min(400, int(d.grid.Height/d.rowHeight)-1))
	d.top = min(max(0, d.top), d.lastTop())
	digits := hexOffsetDigits(d.size())
	d.contentWidth = 12 + float32(digits+3+hexByteColumn(d.bytesPerRow)+3+d.bytesPerRow)*d.cell
	d.scrollX = min(max(0, d.scrollX), max(0, d.contentWidth-d.grid.Width))
	if d.revealColumn {
		col := int(d.cursor % int64(d.bytesPerRow))
		base := d.grid.X + 6 + float32(digits+3)*d.cell
		caretX, caretWidth := base+float32(hexByteColumn(col))*d.cell, 2*d.cell
		if d.decoded {
			caretX = base + float32(hexByteColumn(d.bytesPerRow)+3+col)*d.cell
			caretWidth = d.cell
		}
		if caretX-d.scrollX < d.grid.X+4 {
			d.scrollX = caretX - d.grid.X - 4
		}
		if caretX+caretWidth-d.scrollX > d.grid.X+d.grid.Width-4 {
			d.scrollX = caretX + caretWidth - d.grid.X - d.grid.Width + 4
		}
		d.scrollX = min(max(0, d.scrollX), max(0, d.contentWidth-d.grid.Width))
		d.revealColumn = false
	}
	x := d.grid.X + 6 - d.scrollX
	d.hexX = x + float32(digits+3)*d.cell
	d.decodeX = d.hexX + float32(hexByteColumn(d.bytesPerRow)+3)*d.cell
	canvas.Fill(bounds, p.editorBackground)
	canvas.HitWithOptions(hexGridID, d.grid, state.tr("Hex bytes and decoded cells", "十六进制字节与解码单元"), gfx.HitOptions{Role: gfx.RoleTerminal})
	canvas.Clip(d.grid)
	style := gfx.TextStyle{Size: font, Color: p.editorForeground, Mono: true}
	label := func(value string, area gfx.Rect, color gfx.Color) {
		s := style
		s.Color = color
		canvas.Label(value, area, s)
	}
	header := gfx.Rect{X: x, Y: d.grid.Y, Width: float32(digits) * d.cell, Height: d.rowHeight}
	label(state.tr("Offset", "偏移"), header, p.muted)
	for i := range d.bytesPerRow {
		label(fmt.Sprintf("%02X", i), gfx.Rect{X: d.hexX + float32(hexByteColumn(i))*d.cell, Y: header.Y, Width: d.cell * 2, Height: d.rowHeight}, p.muted)
	}
	label(d.encoding.String(), gfx.Rect{X: d.decodeX, Y: header.Y, Width: float32(d.bytesPerRow) * d.cell, Height: d.rowHeight}, p.muted)
	if d.source != nil {
		first := d.top * int64(d.bytesPerRow)
		count := int(min(int64(d.visible*d.bytesPerRow), max(0, d.size()-first)))
		data := make([]byte, count)
		reader := io.ReaderAt(d.source)
		if d.buffer != nil {
			reader = d.buffer
		}
		n, err := reader.ReadAt(data, first)
		data = data[:n]
		if err != nil && err != io.EOF {
			state.hexMessage(err.Error(), true)
		}
		for start := 0; start < len(data); start += d.bytesPerRow {
			bytes := data[start:min(start+d.bytesPerRow, len(data))]
			offset := first + int64(start)
			y := d.grid.Y + float32(start/d.bytesPerRow+1)*d.rowHeight
			label(fmt.Sprintf("%0*X", digits, offset), gfx.Rect{X: x, Y: y, Width: float32(digits) * d.cell, Height: d.rowHeight}, p.muted)
			decoded := []rune(hexview.Decode(bytes, d.encoding))
			for i, b := range bytes {
				h := gfx.Rect{X: d.hexX + float32(hexByteColumn(i))*d.cell, Y: y, Width: d.cell * 2, Height: d.rowHeight}
				cell := gfx.Rect{X: d.decodeX + float32(i)*d.cell, Y: y, Width: d.cell, Height: d.rowHeight}
				active := offset+int64(i) == d.cursor
				if active {
					canvas.Fill(h, p.selectedRow)
					canvas.Fill(cell, p.selectedRow)
					if d.buffer != nil {
						caret := h
						if d.decoded {
							caret = cell
						} else {
							caret.Width = d.cell
							if d.low {
								caret.X += d.cell
							}
						}
						canvas.Border(caret, 1, p.accent, p.selectedRow)
					}
				}
				label(fmt.Sprintf("%02X", b), h, p.editorForeground)
				// Decode promises one rune per byte, not natural glyph width. Each cell
				// has its own clip, so wide CJK/emoji cannot paint into its neighbour.
				canvas.Clip(cell)
				label(string(decoded[i]), cell, p.editorForeground)
				canvas.Unclip()
			}
		}
	}
	canvas.Unclip()
	d.bar = gfx.Rect{X: bounds.X + bounds.Width - 12, Y: bounds.Y, Width: 12, Height: d.grid.Height}
	height := min(d.bar.Height, max(18, d.bar.Height*float32(float64(d.visible)/float64(max(1, d.lastTop()+int64(d.visible))))))
	fraction := float64(d.top) / float64(max(1, d.lastTop()))
	d.thumb = gfx.Rect{X: d.bar.X + 2, Y: d.bar.Y + float32(fraction)*max(0, d.bar.Height-height), Width: 8, Height: height}
	canvas.Fill(d.bar, p.gutter)
	canvas.Rounded(d.thumb, 3, p.muted)
	canvas.HitWithOptions(hexBarID, d.bar, state.tr("Byte scrollbar", "字节滚动条"), gfx.HitOptions{Role: gfx.RoleSlider, SkipFocus: true})
	d.hbar = gfx.Rect{X: bounds.X, Y: bounds.Y + bounds.Height - 12, Width: d.grid.Width, Height: 12}
	width := min(d.hbar.Width, max(18, d.hbar.Width*d.hbar.Width/max(1, d.contentWidth)))
	f := d.scrollX / max(1, d.contentWidth-d.grid.Width)
	d.hthumb = gfx.Rect{X: d.hbar.X + f*max(0, d.hbar.Width-width), Y: d.hbar.Y + 2, Width: width, Height: 8}
	canvas.Fill(d.hbar, p.gutter)
	canvas.Rounded(d.hthumb, 3, p.muted)
	canvas.HitWithOptions(hexHBarID, d.hbar, state.tr("Column scrollbar", "列滚动条"), gfx.HitOptions{Role: gfx.RoleSlider, SkipFocus: true})
}
func (state *model) paintHexCloseConfirm(canvas *gfx.Canvas, size gfx.Size) {
	d, p := state.hexView, state.palette()
	canvas.PushFocusScope(hexConfirmID)
	canvas.TrapFocus(hexConfirmID)
	canvas.SetEscapeTarget(hexKeepID)
	defer canvas.PopFocusScope()
	canvas.PushLayer(7)
	defer canvas.PopLayer()
	panel := gfx.Rect{X: (size.Width - min(500, size.Width-24)) / 2, Y: (size.Height - 130) / 2, Width: min(500, size.Width-24), Height: 130}
	canvas.Fill(gfx.Rect{Width: size.Width, Height: size.Height}, p.dock)
	canvas.HitWithOptions(hexConfirmID, gfx.Rect{Width: size.Width, Height: size.Height}, state.tr("Unsaved byte edits", "字节修改未保存"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.Border(panel, 1, p.border, p.popup)
	canvas.Block(panel)
	state.interfaceLabel(canvas, state.tr("Save changes before closing?", "关闭前保存修改？"), gfx.Rect{X: panel.X + 16, Y: panel.Y + 18, Width: panel.Width - 32, Height: 28}, p.text, 14)
	y := panel.Y + 87
	if p.m5Button(canvas, hexConfirmSaveID, gfx.Rect{X: panel.X + 12, Y: y, Width: 95, Height: 28}, state.tr("Save", "保存"), false) {
		if !state.saveHexView(false) {
			d.confirmClose = false
		} // Expose Save As and the actual failure.
	}
	if p.m5Button(canvas, hexDiscardID, gfx.Rect{X: panel.X + 119, Y: y, Width: 110, Height: 28}, state.tr("Discard", "丢弃"), false) {
		state.discardHexView()
	}
	if p.m5Button(canvas, hexKeepID, gfx.Rect{X: panel.X + 241, Y: y, Width: 95, Height: 28}, state.tr("Cancel", "取消"), false) || canvas.Clicked(hexConfirmID) {
		d.confirmClose = false
		canvas.RequestFocus(hexGridID)
	}
}
func (state *model) hexPointer(event gfx.PointerEvent) gfx.EventResult {
	d := state.hexView
	if d.confirmClose {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		switch event.Target {
		case hexGridID:
			row := int((event.Y-d.grid.Y)/d.rowHeight) - 1
			if row < 0 || row >= d.visible {
				return gfx.EventResult{Handled: true, Focus: hexGridID}
			}
			index := -1
			d.decoded = event.X >= d.decodeX
			if d.decoded {
				index = int((event.X - d.decodeX) / d.cell)
			} else {
				for i := range d.bytesPerRow {
					x := d.hexX + float32(hexByteColumn(i))*d.cell
					if event.X >= x && event.X < x+2*d.cell {
						index = i
						break
					}
				}
			}
			if index >= 0 && index < d.bytesPerRow {
				d.reveal((d.top+int64(row))*int64(d.bytesPerRow) + int64(index))
				if !d.decoded {
					x := d.hexX + float32(hexByteColumn(index))*d.cell
					d.low = event.X >= x+d.cell
				}
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: hexGridID}
		case hexBarID:
			d.drag = 1
			d.grab = d.thumb.Height / 2
			if event.Y >= d.thumb.Y && event.Y < d.thumb.Y+d.thumb.Height {
				d.grab = event.Y - d.thumb.Y
			}
		case hexHBarID:
			d.drag = 2
			d.grab = d.hthumb.Width / 2
			if event.X >= d.hthumb.X && event.X < d.hthumb.X+d.hthumb.Width {
				d.grab = event.X - d.hthumb.X
			}
		}
	}
	if d.drag != 0 {
		if d.drag == 1 {
			fraction := min(1, max(0, (event.Y-d.grab-d.bar.Y)/max(1, d.bar.Height-d.thumb.Height)))
			d.top = int64(math.Round(float64(fraction) * float64(d.lastTop())))
		} else {
			fraction := min(1, max(0, (event.X-d.grab-d.hbar.X)/max(1, d.hbar.Width-d.hthumb.Width)))
			d.scrollX = fraction * max(0, d.contentWidth-d.grid.Width)
		}
		if event.Kind == gfx.PointerUp {
			d.drag = 0
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: hexGridID}
	}
	return gfx.EventResult{}
}
func (state *model) hexScroll(event gfx.ScrollEvent) gfx.EventResult {
	d := state.hexView
	if !d.confirmClose && (event.Target == hexGridID || event.Target == hexBarID || event.Target == hexHBarID) {
		if event.Modifiers&gfx.ModifierShift != 0 || event.Target == hexHBarID {
			d.scrollX = min(max(0, d.scrollX+event.StepY(20)+event.StepX(20)), max(0, d.contentWidth-d.grid.Width))
		} else {
			step := event.StepY(max(1, d.rowHeight)) / max(1, d.rowHeight)
			d.top = min(max(0, d.top+int64(math.Ceil(math.Abs(float64(step))))*int64(hexScrollSign(step))), d.lastTop())
			d.scrollX = min(max(0, d.scrollX+event.StepX(20)), max(0, d.contentWidth-d.grid.Width))
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
func hexScrollSign(v float32) int {
	if v < 0 {
		return -1
	}
	if v > 0 {
		return 1
	}
	return 0
}
