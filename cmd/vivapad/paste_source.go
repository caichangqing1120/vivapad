package main

import (
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type clipboardSourceFormat uint8

const (
	clipboardHTMLSource clipboardSourceFormat = iota + 1
	clipboardRTFSource
)

var (
	errNoClipboardSource       = errors.New("clipboard does not hold the requested source format")
	errClipboardSourceTooLarge = errors.New("clipboard source exceeds the byte limit")
	readClipboardSource        = nativeClipboardSource
)

func (format clipboardSourceFormat) targets() []string {
	if format == clipboardRTFSource {
		return []string{"text/rtf", "application/rtf"}
	}
	return []string{"text/html"}
}

func clipboardSource(format clipboardSourceFormat, limit int) ([]byte, error) {
	if format != clipboardHTMLSource && format != clipboardRTFSource {
		return nil, fmt.Errorf("unknown clipboard source format %d", format)
	}
	if limit <= 0 {
		return nil, fmt.Errorf("invalid clipboard source byte limit %d", limit)
	}
	return readClipboardSource(format, limit)
}

const (
	pasteSpecialCommand    = "Paste Special"
	pasteHTMLCommand       = "Paste HTML Content"
	pasteRTFCommand        = "Paste RTF Content"
	maxClipboardSourceSize = 4 << 20
)

func isPasteSourceCommand(command string) bool {
	return command == pasteHTMLCommand || command == pasteRTFCommand
}

func (state *model) pasteClipboardSource(command string) {
	doc := state.paneDocument(state.activePane)
	if doc == nil || doc.Editor == nil {
		return
	}
	if state.isReadOnly(doc) {
		state.notice = "Read-only document"
		return
	}
	format := clipboardHTMLSource
	if command == pasteRTFCommand {
		format = clipboardRTFSource
	}
	source, err := clipboardSource(format, maxClipboardSourceSize)
	if err != nil {
		state.notice = "Paste failed: " + err.Error()
		return
	}
	if len(source) == 0 || !utf8.Valid(source) || bytes.IndexByte(source, 0) >= 0 {
		state.notice = "Paste failed: clipboard source contains invalid text"
		return
	}
	state.cancelDocumentComposition(doc)
	input := state.documentTextInput(state.activePane)
	if input == nil || input.OnEvent == nil {
		return
	}
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextPaste, Text: string(source)}); err != nil {
		state.notice = "Paste failed: " + err.Error()
	}
}

func (state *model) paintPasteSpecial(canvas *gfx.Canvas, size gfx.Size, parentRight, parentY float32) {
	commands := [...]string{pasteHTMLCommand, pasteRTFCommand}
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: pasteSpecialScope, Commands: commands[:], MaxWidth: 220, AnchorY: max(menuHeight, parentY),
	})
}
