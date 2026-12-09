package main

import (
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/crashguard"
	"vivapad/internal/external"
)

const namedBrowserMenuCommand = "View Current File in"

var viewNamedBrowsers = [...]external.NamedBrowser{external.Firefox, external.Chrome, external.Edge, external.InternetExplorer}

func (state *model) openCurrentFileInNamedBrowser(browser external.NamedBrowser) {
	state.closeAllMenus()
	state.requestEditorCommandFocus()
	doc := state.paneDocument(state.activePane)
	path := doc.Path
	if path == "" {
		state.notice = "Save the document before opening it in a browser"
		return
	}
	opening := "Opening saved file in " + string(browser)
	state.notice = opening
	state.namedBrowserRequest++
	request := state.namedBrowserRequest
	finish := func(err error) {
		if state.namedBrowserRequest != request || state.notice != opening {
			return
		}
		if err != nil {
			state.notice = string(browser) + ": " + err.Error()
		} else {
			state.notice = "Open request sent to " + string(browser)
		}
		state.invalidator.Invalidate()
	}
	open := state.openNamedBrowser
	if post := state.postBrowserResult; post != nil {
		crashguard.Go(func() {
			err := open(browser, path)
			post(func() { finish(err) })
		})
		return
	}
	finish(open(browser, path))
}

func (state *model) paintNamedBrowserMenu(canvas *gfx.Canvas, size gfx.Size, parentRight, parentY float32) {
	var labels [len(viewNamedBrowsers)]string
	for index, browser := range viewNamedBrowsers {
		labels[index] = string(browser)
	}
	if selected := state.paintSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: namedBrowserScope, Commands: labels[:], MaxWidth: 190, AnchorY: max(menuHeight, parentY),
		Disabled: func(index int, _ string) bool { return !external.NamedBrowserSupported(viewNamedBrowsers[index]) },
	}); selected >= 0 {
		state.openCurrentFileInNamedBrowser(viewNamedBrowsers[selected])
	}
}
