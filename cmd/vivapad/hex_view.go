package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/hexview"
)

const hexViewCommand = "Hex View..."

var (
	hexConfirmSaveID  = tree.ID(page, "hex-confirm-save")
	hexConfirmID      = tree.ID(page, "hex-confirm")
	hexSaveAsApplyID  = tree.ID(page, "hex-save-as-apply")
	hexDialogID       = tree.ID(page, "hex-dialog")
	hexPathID         = tree.ID(page, "hex-path")
	hexOpenID         = tree.ID(page, "hex-open")
	hexBrowseOpenID   = tree.ID(page, "hex-browse-open")
	hexBrowseSaveID   = tree.ID(page, "hex-browse-save")
	hexCloseID        = tree.ID(page, "hex-close")
	hexGridID         = tree.ID(page, "hex-grid")
	hexBarID          = tree.ID(page, "hex-scrollbar")
	hexHBarID         = tree.ID(page, "hex-horizontal-scrollbar")
	hexOffsetID       = tree.ID(page, "hex-offset")
	hexGoID           = tree.ID(page, "hex-go")
	hexQueryID        = tree.ID(page, "hex-query")
	hexPrevID         = tree.ID(page, "hex-prev")
	hexNextID         = tree.ID(page, "hex-next")
	hexCancelSearchID = tree.ID(page, "hex-cancel-search")
	hexEditID         = tree.ID(page, "hex-edit")
	hexSaveID         = tree.ID(page, "hex-save")
	hexSaveAsID       = tree.ID(page, "hex-save-as")
	hexSavePathID     = tree.ID(page, "hex-save-path")
	hexRefreshID      = tree.ID(page, "hex-refresh")
	hexFollowID       = tree.ID(page, "hex-follow")
	hexDiscardID      = tree.ID(page, "hex-discard")
	hexKeepID         = tree.ID(page, "hex-keep")
	hexRowsScope      = tree.Sub(page, tree.Name("hex-row-size"))
	hexEncodingScope  = tree.Sub(page, tree.Name("hex-encoding"))
	hexSearchScope    = tree.Sub(page, tree.Name("hex-search-mode"))
)

type hexSearchReply struct {
	offset int64
	found  bool
	err    error
}
type hexSearchJob struct {
	cancel context.CancelFunc
	reply  chan hexSearchReply
	done   chan struct{}
}

// hexDialog owns its source, optional byte buffer and search. Only the path,
// query and offset fields use text.Editor; file bytes never enter one.
type hexDialog struct {
	revealColumn                                                bool
	search                                                      func(context.Context, []byte, int64, bool) (int64, bool, error)
	path, offset, query, savePath                               *text.Editor
	source                                                      *hexview.Source
	buffer                                                      *hexview.Buffer
	filename, message                                           string
	failed, focus, follow, decoded, low, textSearch             bool
	confirmClose, saveAs                                        bool
	cursor, top                                                 int64
	selAnchor                                                   int64
	hasSel                                                      bool
	bytesPerRow, visible                                        int
	encoding                                                    hexview.Encoding
	job                                                         *hexSearchJob
	searched                                                    bool
	lastQuery                                                   string
	lastEncoding                                                hexview.Encoding
	lastTextSearch                                              bool
	grid, bar, thumb, hbar, hthumb                              gfx.Rect
	cell, rowHeight, hexX, decodeX, scrollX, contentWidth, grab float32
	drag                                                        int
}

func (d *hexDialog) size() int64 {
	if d.buffer != nil {
		return d.buffer.Size()
	}
	if d.source == nil {
		return 0
	}
	return d.source.Size()
}
func (d *hexDialog) dirty() bool { return d.buffer != nil && d.buffer.Dirty() }
func (d *hexDialog) lastTop() int64 {
	size, width := d.size(), int64(d.bytesPerRow)
	rows := size / width
	if size%width != 0 {
		rows++
	}
	return max(0, rows-int64(d.visible))
}
func (d *hexDialog) reveal(offset int64) {
	d.revealColumn = true
	d.cursor = min(max(0, offset), max(0, d.size()-1))
	row := d.cursor / int64(d.bytesPerRow)
	if row < d.top {
		d.top = row
	}
	if row >= d.top+int64(d.visible) {
		d.top = row - int64(d.visible) + 1
	}
	d.top = min(max(0, d.top), d.lastTop())
	d.low = false
}
func (d *hexDialog) cancelSearch() {
	if d.job != nil {
		d.job.cancel()
		d.job = nil
	}
}
func (d *hexDialog) dispose() {
	d.cancelSearch()
	if d.source != nil {
		_ = d.source.Close()
		d.source = nil
	}
}
func (state *model) openHexView() {
	state.openHexViewPath(state.space.Current().Path)
}
func (state *model) openHexViewPath(path string) {
	if state.hexView != nil {
		return
	}
	state.hexView = &hexDialog{path: text.NewEditor(path), offset: text.NewEditor(""), query: text.NewEditor(""), savePath: text.NewEditor(""), bytesPerRow: 16, visible: 1, focus: true}
	state.menuOpen, state.menuOverflowOpen = -1, false
	state.cancelLiveComposition()
	if path == "" {
		state.hexMessage(state.tr("Please save the file first; or enter another file path", "请先保存文件；也可输入其他文件路径"), false)
	} else {
		state.loadHexPath()
	}
	state.invalidator.Invalidate()
}
func (state *model) hexMessage(message string, failed bool) {
	state.hexView.message, state.hexView.failed = message, failed
}
func hexInputPath(value string) (string, error) {
	// Follow native file dialogs: resolve the actual path, reject empty/NUL input,
	// and let the byte source require a regular file. Never interpret shell syntax.
	if strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
		return "", errors.New("invalid file path")
	}
	return filepath.Abs(value)
}
func (state *model) browseHexOpenFile() {
	d := state.hexView
	if d == nil || state.nativePickerActive {
		return
	}
	if d.dirty() {
		state.hexMessage(state.tr("Save or discard changes before opening another file", "请先保存或丢弃修改，再打开其他文件"), true)
		return
	}
	paths, err := state.openFilesNative(app.OpenFileOptions{Title: state.tr("Open Binary File in Hex View", "在十六进制视图中打开文件")})
	if err != nil || len(paths) == 0 || paths[0] == "" {
		return
	}
	d.path = text.NewEditor(paths[0])
	state.loadHexPath()
	state.invalidator.Invalidate()
}

func (state *model) browseHexSaveAsFile() {
	d := state.hexView
	if d == nil || d.buffer == nil || state.nativePickerActive {
		return
	}
	suggested := filepath.Base(d.filename)
	if suggested == "" || suggested == "." {
		suggested = "edited.bin"
	}
	path, err := state.saveFileNative(app.SaveFileOptions{
		Title:         state.tr("Save Binary File As", "另存十六进制文件"),
		SuggestedName: suggested,
	})
	if err != nil || path == "" {
		return
	}
	d.savePath = text.NewEditor(path)
	state.saveHexView(true)
	state.invalidator.Invalidate()
}

func (state *model) copyHexSelection() bool {
	d := state.hexView
	if d == nil || d.size() <= 0 {
		return false
	}
	lo, hi := d.cursor, d.cursor
	if d.hasSel {
		lo, hi = min(d.selAnchor, d.cursor), max(d.selAnchor, d.cursor)
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= d.size() {
		hi = d.size() - 1
	}
	if hi < lo {
		return false
	}
	const maxCopyBytes = 64 << 10
	count := hi - lo + 1
	if count > maxCopyBytes {
		count = maxCopyBytes
	}
	buf := make([]byte, count)
	var n int
	var err error
	if d.buffer != nil {
		n, err = d.buffer.ReadAt(buf, lo)
	} else if d.source != nil {
		n, err = d.source.ReadAt(buf, lo)
	}
	if n <= 0 && err != nil {
		return false
	}
	buf = buf[:n]
	var out string
	if d.decoded {
		var sb strings.Builder
		for _, b := range buf {
			if b >= 0x20 && b <= 0x7e {
				sb.WriteByte(b)
			} else {
				sb.WriteByte('.')
			}
		}
		out = sb.String()
	} else {
		var sb strings.Builder
		sb.Grow(len(buf) * 3)
		for i, b := range buf {
			if i > 0 {
				sb.WriteByte(' ')
			}
			fmt.Fprintf(&sb, "%02X", b)
		}
		out = sb.String()
	}
	if err := app.SetClipboardText(out); err != nil {
		state.hexMessage(err.Error(), true)
		return true
	}
	state.recordClipboardHistory(out)
	state.hexMessage(fmt.Sprintf(state.tr("Copied %d bytes", "已复制 %d 字节"), len(buf)), false)
	return true
}

func (state *model) loadHexPath() {
	d := state.hexView
	if d.dirty() {
		state.hexMessage(state.tr("Save or discard changes before opening another file", "请先保存或丢弃修改，再打开其他文件"), true)
		return
	}
	path, err := hexInputPath(d.path.String())
	var source *hexview.Source
	if err == nil {
		source, err = hexview.Open(path)
	}
	if err != nil {
		state.hexMessage(err.Error(), true)
		return
	}
	d.dispose()
	d.source, d.buffer, d.filename = source, nil, path
	d.path = text.NewEditor(path)
	d.cursor, d.top, d.scrollX = 0, 0, 0
	d.low, d.searched, d.saveAs, d.confirmClose = false, false, false, false
	state.hexMessage(state.tr("Read-only", "只读"), false)
	state.clearHexOfferPath(path)
}
func (state *model) closeHexView() bool {
	d := state.hexView
	if d == nil {
		return true
	}
	if d.dirty() {
		d.confirmClose = true
		state.hexMessage(state.tr("Save changes before closing?", "关闭前保存修改？"), false)
		return false
	}
	state.discardHexView()
	return true
}
func (state *model) discardHexView() {
	if d := state.hexView; d != nil {
		d.dispose()
	}
	state.hexView = nil
	state.requestNativeChooserFocus()
}
func (state *model) toggleHexEdit() {
	d := state.hexView
	if d.buffer != nil {
		if d.dirty() {
			state.hexMessage(state.tr("Save or undo changes before leaving edit mode", "请先保存或撤销修改，再退出编辑模式"), true)
			return
		}
		d.buffer = nil
		state.refreshHexView()
		return
	}
	if d.source == nil {
		return
	}
	b, err := hexview.NewBuffer(d.filename)
	if err != nil {
		state.hexMessage(err.Error(), true)
		return
	}
	d.cancelSearch()
	// Refresh first so the independent editor and view agree on current length.
	if _, err = d.source.Refresh(); err != nil {
		state.hexMessage(err.Error(), true)
		return
	}
	d.buffer, d.low = b, false
	state.hexMessage(state.tr("Editing bytes; Tab switches columns", "编辑字节；Tab 切换列"), false)
}
func (state *model) refreshHexView() {
	d := state.hexView
	if d == nil || d.source == nil {
		return
	}
	if d.buffer != nil {
		return
	} // Preserve the editor's version for conflict detection.
	d.cancelSearch()
	d.searched = false
	if _, err := d.source.Refresh(); err != nil {
		state.hexMessage(err.Error(), true)
		return
	}
	d.reveal(d.cursor)
	if d.follow {
		d.reveal(max(0, d.size()-1))
		d.top = d.lastTop()
	}
	state.hexReadyMessage()
}
func (state *model) saveHexView(as bool) bool {
	d := state.hexView
	if d.buffer == nil {
		return false
	}
	var err error
	path := d.filename
	if as {
		path, err = hexInputPath(d.savePath.String())
		if err == nil {
			path, err = document.CanonicalSavePath(path)
		}
		if err == nil && state.isPrivateDataPath(path) {
			err = errors.New(state.tr("Save destination is an internal VivaPad data file", "保存目标是 VivaPad 内部数据文件"))
		}
		if err == nil {
			err = d.buffer.SaveAs(path)
		}
	} else {
		err = d.buffer.Save()
	}
	if err != nil {
		if errors.Is(err, hexview.ErrChangedOnDisk) {
			d.saveAs = true
			state.hexMessage(state.tr("File changed on disk. Enter a different Save As path to keep your edits.", "文件已在磁盘上修改。请输入其他“另存为”路径以保留修改。"), true)
		} else {
			state.hexMessage(err.Error(), true)
		}
		return false
	}
	d.cancelSearch()
	d.searched = false
	// Source uses shared handles on Windows; release it before rebinding the path.
	_ = d.source.Close()
	d.source, err = hexview.Open(path)
	d.filename, d.path, d.saveAs = path, text.NewEditor(path), false
	if err != nil {
		state.hexMessage(err.Error(), true)
		return false
	}
	state.hexMessage(state.tr("Saved", "已保存"), false)
	if d.confirmClose {
		state.discardHexView()
	}
	return true
}
func parseHexOffset(input string, current, size int64) (int64, error) {
	value := strings.TrimSpace(input)
	relative := strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-")
	negative := strings.HasPrefix(value, "-")
	if relative {
		value = value[1:]
	}
	base := 10
	if strings.HasPrefix(strings.ToLower(value), "0x") {
		value = value[2:]
		base = 16
	}
	n, err := strconv.ParseInt(value, base, 64)
	if err != nil || n < 0 {
		return 0, hexview.ErrInvalidOffset
	}
	if relative {
		if negative {
			if n > current {
				return 0, hexview.ErrInvalidOffset
			}
			n = current - n
		} else {
			if n > math.MaxInt64-current {
				return 0, hexview.ErrInvalidOffset
			}
			n += current
		}
	}
	if n >= size && !(size == 0 && n == 0) {
		return 0, hexview.ErrInvalidOffset
	}
	return n, nil
}
func (state *model) goHexOffset() {
	d := state.hexView
	off, err := parseHexOffset(d.offset.String(), d.cursor, d.size())
	if err != nil {
		state.hexMessage(state.tr("Invalid offset: use decimal, 0x hex, or relative +/-", "偏移无效：请输入十进制、0x 十六进制或相对 +/-"), true)
		return
	}
	d.reveal(off)
}
func (state *model) startHexSearch(backward bool) {
	d := state.hexView
	if d.source == nil {
		return
	}
	d.cancelSearch()
	query := d.query.String()
	var pattern []byte
	var err error
	if d.textSearch {
		pattern, err = hexview.TextPattern(query, d.encoding)
	} else {
		pattern, err = hexview.ParseHexPattern(query)
	}
	if err != nil || len(pattern) == 0 {
		if err == nil {
			err = hexview.ErrEmptyPattern
		}
		state.hexMessage(err.Error(), true)
		return
	}
	start := d.cursor
	if d.searched && query == d.lastQuery && d.encoding == d.lastEncoding && d.textSearch == d.lastTextSearch {
		if backward {
			if start == 0 {
				state.hexMessage(state.tr("Not found", "未找到"), false)
				return
			}
			start--
		} else {
			start++
		}
	}
	d.lastQuery, d.lastEncoding, d.lastTextSearch = query, d.encoding, d.textSearch
	ctx, cancel := context.WithCancel(context.Background())
	job := &hexSearchJob{cancel: cancel, reply: make(chan hexSearchReply, 1), done: make(chan struct{})}
	d.job = job
	state.hexMessage(state.tr("Searching…", "搜索中…"), false)
	run := d.search
	if run == nil {
		if d.buffer != nil {
			run = d.buffer.Search
		} else {
			run = d.source.Search
		}
	}
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		off, found, err := run(ctx, pattern, start, backward)
		job.reply <- hexSearchReply{off, found, err}
		close(job.done)
		wake()
	})
}
func (state *model) consumeHexSearch() {
	d := state.hexView
	if d == nil || d.job == nil {
		return
	}
	select {
	case reply := <-d.job.reply:
		d.cancelSearch()
		if reply.err != nil {
			state.hexMessage(reply.err.Error(), true)
		} else if !reply.found {
			state.hexMessage(state.tr("Not found", "未找到"), false)
		} else {
			d.reveal(reply.offset)
			d.searched = true
			state.hexMessage(fmt.Sprintf(state.tr("Found at 0x%X", "找到偏移 0x%X"), reply.offset), false)
		}
	default:
	}
}
func (d *hexDialog) textInput(id gfx.ID) *app.TextInput {
	if d.confirmClose && !d.saveAs {
		return nil
	}
	var editor *text.Editor
	switch id {
	case hexPathID:
		editor = d.path
	case hexOffsetID:
		editor = d.offset
	case hexQueryID:
		editor = d.query
	case hexSavePathID:
		if d.saveAs {
			editor = d.savePath
		}
	}
	if editor == nil {
		return nil
	}
	return &app.TextInput{Editor: editor}
}
func (state *model) hexKey(event gfx.KeyEvent, shortcut bool) gfx.EventResult {
	d := state.hexView
	handled := gfx.EventResult{Handled: true, Repaint: true}
	if event.Release {
		return gfx.EventResult{}
	}
	field := d.textInput(event.Target) != nil
	if event.Key == gfx.KeyEscape {
		if shortcut {
			return gfx.EventResult{}
		}
		if d.confirmClose {
			d.confirmClose = false
		} else if d.job != nil {
			d.cancelSearch()
			state.hexMessage(state.tr("Search canceled", "已取消搜索"), false)
		} else if state.closeHexView() {
			handled.Focus = state.commandEditorFocusID()
		}
		return handled
	}
	if field && event.Modifiers&primary() != 0 && strings.EqualFold(event.Text, "s") && d.buffer != nil {
		state.saveHexView(false)
		return handled
	}
	if field {
		if !shortcut && event.Key == gfx.KeyEnter {
			switch event.Target {
			case hexPathID:
				state.loadHexPath()
			case hexOffsetID:
				state.goHexOffset()
				handled.Focus = hexGridID
			case hexQueryID:
				state.startHexSearch(false)
			case hexSavePathID:
				state.saveHexView(true)
			}
			return handled
		}
		return gfx.EventResult{}
	}
	if d.confirmClose {
		if !shortcut && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace || event.Key == gfx.KeyTab) {
			return gfx.EventResult{}
		}
		return handled
	}
	if event.Modifiers&primary() != 0 {
		if event.Key == gfx.KeyHome {
			d.reveal(0)
			return handled
		}
		if event.Key == gfx.KeyEnd {
			d.reveal(max(0, d.size()-1))
			return handled
		}
		if strings.EqualFold(event.Text, "c") {
			state.copyHexSelection()
			return handled
		}
		if d.buffer != nil {
			switch strings.ToLower(event.Text) {
			case "s":
				state.saveHexView(false)
			case "z":
				d.cancelSearch()
				d.searched = false
				if event.Modifiers&gfx.ModifierShift != 0 {
					d.buffer.Redo()
				} else {
					d.buffer.Undo()
				}
				d.low = false
				state.hexReadyMessage()
			case "y":
				d.cancelSearch()
				d.buffer.Redo()
				d.searched = false
				d.low = false
				state.hexReadyMessage()
			}
		}
		return handled
	}
	if shortcut {
		return gfx.EventResult{}
	}
	if event.Target != hexGridID {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyTab:
		d.decoded = !d.decoded
		d.revealColumn = true
		d.low = false
		return handled
	case gfx.KeyLeft, gfx.KeyRight, gfx.KeyUp, gfx.KeyDown, gfx.KeyPageUp, gfx.KeyPageDown:
		extend := event.Modifiers&gfx.ModifierShift != 0
		if extend && !d.hasSel {
			d.selAnchor = d.cursor
			d.hasSel = true
		} else if !extend {
			d.hasSel = false
		}
		switch event.Key {
		case gfx.KeyLeft:
			d.reveal(d.cursor - 1)
		case gfx.KeyRight:
			d.reveal(d.cursor + 1)
		case gfx.KeyUp:
			d.reveal(d.cursor - int64(d.bytesPerRow))
		case gfx.KeyDown:
			d.reveal(d.cursor + int64(d.bytesPerRow))
		case gfx.KeyPageUp:
			d.reveal(d.cursor - int64(d.bytesPerRow*max(1, d.visible-1)))
		case gfx.KeyPageDown:
			d.reveal(d.cursor + int64(d.bytesPerRow*max(1, d.visible-1)))
		}
	case gfx.KeyHome:
		d.reveal(0)
	case gfx.KeyEnd:
		d.reveal(max(0, d.size()-1))
	default:
		if d.buffer == nil || event.Text == "" {
			return handled
		}
		for _, r := range event.Text {
			var err error
			if !d.decoded {
				digit := strings.IndexRune("0123456789abcdef", unicode.ToLower(r))
				if digit < 0 {
					continue
				}
				err = d.buffer.OverwriteNibble(d.cursor, !d.low, byte(digit))
				if err == nil {
					if d.low {
						d.reveal(d.cursor + 1)
					} else {
						d.low = true
					}
				}
			} else {
				if !unicode.IsPrint(r) || (d.encoding != hexview.Latin1 && r > 126) {
					state.hexMessage(state.tr("Only single-byte printable characters are allowed (ASCII for UTF-8 / GB18030)", "仅允许单字节可打印字符（UTF-8 / GB18030 仅允许 ASCII）"), true)
					continue
				}
				p, e := hexview.TextPattern(string(r), d.encoding)
				if e != nil {
					err = e
				} else if len(p) == 1 {
					err = d.buffer.Overwrite(d.cursor, p[0])
					if err == nil {
						d.reveal(d.cursor + 1)
					}
				}
			}
			if err != nil {
				state.hexMessage(err.Error(), true)
			} else {
				d.cancelSearch()
				d.searched = false
				state.hexReadyMessage()
			}
		}
	}
	return handled
}

func (state *model) hexDecodeHint(err error) string {
	var decodeErr *document.DecodeError
	if errors.As(err, &decodeErr) {
		return state.tr("; use View > Hex View... and enter the file path to open as bytes", "；可用 查看 > Hex 视图…，输入文件路径以 Hex 视图打开")
	}
	return ""
}

// hexTextInput accepts text services without a text.Editor or any file contents
// in the native text state. The grid consumes only explicit byte overwrite input.
func (state *model) hexTextInput(id gfx.ID) *app.TextInput {
	d := state.hexView
	if input := d.textInput(id); input != nil {
		return input
	}
	if id != hexGridID || d.confirmClose {
		return nil
	}
	return &app.TextInput{DisableIME: true, NavigationKeys: true, OnEvent: func(event app.TextEvent) (app.TextState, error) {
		if state.hexView != d {
			return app.TextState{}, nil
		}
		if largeCompositionEvent(event) {
			state.hexMessage(state.tr("IME is unavailable in Hex view", "Hex 视图不开放输入法"), false)
			return app.TextState{Redraw: true}, nil
		}
		if event.Kind == app.TextInsert || event.Kind == app.TextPaste {
			result := state.hexKey(gfx.KeyEvent{Target: hexGridID, Text: event.Text}, false)
			return app.TextState{Redraw: result.Repaint}, nil
		}
		return app.TextState{}, nil
	}}
}

func (state *model) hexReadyMessage() {
	if state.hexView.buffer != nil {
		state.hexMessage(state.tr("Editing bytes; Tab switches columns", "编辑字节；Tab 切换列"), false)
	} else {
		state.hexMessage(state.tr("Read-only", "只读"), false)
	}
}
