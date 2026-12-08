//go:build (darwin && !cgo) || (!darwin && !windows && !linux)

package main

import "github.com/vivaui/viva/app"

func nativeClipboardSource(clipboardSourceFormat, int) ([]byte, error) {
	return nil, app.ErrUnsupported
}
