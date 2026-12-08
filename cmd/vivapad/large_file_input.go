package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
)

func (state *model) largePointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	pane := paneForTarget(event.Target)
	if state.largeDrag != 0 {
		pane = state.largeDragPane
	}
	if pane < 0 || pane == 1 && !state.splitEnabled {
		return gfx.EventResult{}, false
	}
	doc := state.paneDocument(pane)
	if doc.LargeFile() == nil || state.largeDrag != 0 && state.largeDragDoc != doc {
		state.largeDrag, state.largeDragDoc = 0, nil
		return gfx.EventResult{}, false
	}
	view := state.largeView(doc, pane)
	if event.Kind == gfx.PointerDown || state.largeDrag != 0 && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp) {
		state.cancelLargeEnd()
	}
	code := state.codeEditorForPane(pane)
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		switch event.Target {
		case editorID, rightEditorID:
			state.activatePane(pane)
			view.selectAll = false
			state.clearLargeSelectionNotice()
			state.cancelLargeCopy()
			if offset, ok := code.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok {
				if event.Modifiers&gfx.ModifierShift == 0 {
					view.anchor = offset
					view.rangeActive = false
				} else if len(view.lines) > 0 {
					if !view.rangeActive {
						view.rangeAnchor = view.logicalOffset(view.anchor)
						view.rangeActive = true
					}
					view.rangeCaret = view.logicalOffset(offset)
				}
				view.caret = offset
				state.largeDrag = 1
			}
			state.largeDragPane, state.largeDragDoc = pane, doc
			return gfx.EventResult{Handled: true, Repaint: true, Focus: event.Target}, true
		case scrollbarID, rightScrollbarID:
			state.activatePane(pane)
			view.grab = view.thumb.Height / 2
			if event.Y >= view.thumb.Y && event.Y < view.thumb.Y+view.thumb.Height {
				view.grab = event.Y - view.thumb.Y
			}
			state.largeDrag, state.largeDragPane, state.largeDragDoc = 2, pane, doc
		}
	}
	if state.largeDrag != 0 {
		switch state.largeDrag {
		case 1:
			if len(view.lines) > 0 && (event.Y < view.textArea.Y || event.Y > view.textArea.Y+view.textArea.Height) {
				if !view.rangeActive {
					view.rangeAnchor = view.logicalOffset(view.anchor)
					view.rangeActive = true
				}
				stepLines := 1
				if event.Y < view.textArea.Y {
					stepLines = -max(1, min(6, int((view.textArea.Y-event.Y)/max(1, view.rowHeight))+1))
				} else {
					stepLines = max(1, min(6, int((event.Y-(view.textArea.Y+view.textArea.Height))/max(1, view.rowHeight))+1))
				}
				nextTop := min(view.bottom(doc.LineCount()), max(1, view.top+stepLines))
				if nextTop != view.top {
					view.move(nextTop)
					state.refreshLargeWindow(doc, pane)
				}
				if len(view.lines) > 0 {
					if stepLines < 0 {
						view.caret = 0
						view.rangeCaret = view.lines[0].DisplayOffset
					} else {
						last := view.lines[len(view.lines)-1]
						view.caret = len(view.value)
						view.rangeCaret = last.DisplayOffset + int64(len(last.Text))
					}
				}
			} else if offset, ok := code.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok {
				view.caret = offset
				if view.rangeActive && len(view.lines) > 0 {
					view.rangeCaret = view.logicalOffset(offset)
				}
			}
		case 2:
			travel := max(1, view.bar.Height-view.thumb.Height)
			fraction := float64(min(1, max(0, (event.Y-view.grab-view.bar.Y)/travel)))
			last := view.bottom(doc.LineCount())
			top := 1 + int(math.Round(fraction*float64(last-1)))
			view.move(top)
			state.syncLargeMonitorPause(doc, top, last)
		}
		if event.Kind == gfx.PointerUp {
			state.largeDrag, state.largeDragDoc = 0, nil
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return code.Pointer(event), true
}

func (state *model) scrollLarge(pane int, doc *document.Document, event gfx.ScrollEvent) gfx.EventResult {
	state.cancelLargeEnd()
	view := state.largeView(doc, pane)
	code := state.codeEditorForPane(pane)
	if event.Modifiers&gfx.ModifierShift != 0 {
		result := code.Scroll(event)
		direction := event.StepX(8)
		if direction == 0 {
			direction = event.StepY(max(1, view.rowHeight))
		}
		if state.advanceLargeSegment(doc, pane, direction) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return result
	}
	step := event.StepY(max(1, view.rowHeight))
	if step != 0 {
		rowH := max(float32(1), view.rowHeight)
		last := view.bottom(doc.LineCount())
		if !state.wrap {
			position := float64(view.top-1) + float64(view.fraction+step)/float64(rowH)
			position = min(float64(last-1), max(0, position))
			if top := int(position) + 1; top != view.top {
				view.move(top)
				state.syncLargeMonitorPause(doc, top, last)
			}
			view.fraction = float32(position-float64(view.top-1)) * rowH
		} else if step > 0 {
			rem := step
			for rem > 0 && view.top < last {
				topH := float32(max(1, view.topVisualRows())) * rowH
				if view.fraction+rem < topH {
					view.fraction += rem
					rem = 0
					break
				}
				rem -= topH - view.fraction
				nextTop := view.top + 1
				view.move(nextTop)
				state.syncLargeMonitorPause(doc, nextTop, last)
				view.lineRowCounts = nil
			}
			if rem > 0 {
				view.fraction = min(code.MaxScrollY(), view.fraction+rem)
			}
		} else {
			if view.fraction+step >= 0 {
				view.fraction += step
			} else if view.top > 1 {
				upRows := max(1, int(math.Ceil(float64(-(view.fraction+step))/float64(rowH))))
				nextTop := max(1, view.top-upRows)
				view.move(nextTop)
				state.syncLargeMonitorPause(doc, nextTop, last)
				view.lineRowCounts = nil
			} else {
				view.fraction = 0
			}
		}
	}
	direction := event.StepX(8)
	code.ScrollBy(direction, 0)
	state.advanceLargeSegment(doc, pane, direction)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) syncLargeMonitorPause(doc *document.Document, top, lastTop int) {
	if state.monitors[doc] == nil {
		return
	}
	if state.monitorPaused == nil {
		state.monitorPaused = make(map[*document.Document]bool)
	}
	if top < lastTop {
		state.monitorPaused[doc] = true
	} else {
		delete(state.monitorPaused, doc)
	}
}

func (state *model) advanceLargeSegment(doc *document.Document, pane int, direction float32) bool {
	view := state.largeView(doc, pane)
	code := state.codeEditorForPane(pane)
	if direction == 0 || len(view.lines) == 0 {
		return false
	}
	index := strings.Count(view.value[:view.caret], "\n")
	if index >= len(view.lines) {
		return false
	}
	line := view.lines[index]
	column := 1
	if line.DisplayOffset > line.Offset && view.windowFocus.Line == line.Number {
		column = view.columnBase
	}
	if direction > 0 && code.ScrollX() >= code.MaxScrollX() && line.DisplayOffset+int64(len(line.Text)) < doc.LargeNavigableEnd(line) {
		state.focusLargePosition(doc, pane, line.Number, line.DisplayOffset+int64(len(line.Text)), column+utf8.RuneCountInString(line.Text))
		return true
	}
	if direction < 0 && code.ScrollX() <= 0 && line.DisplayOffset > line.Offset {
		target := max(line.Offset, line.DisplayOffset-largefile.MaxLineBytes/2)
		count, err := doc.LargeFile().CountRunes(target, line.DisplayOffset)
		if err != nil {
			state.notice = err.Error()
			return false
		}
		state.focusLargePosition(doc, pane, line.Number, target, column-count)
		return true
	}
	return false
}

func (state *model) largeKey(doc *document.Document, event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	view := state.largeView(doc, state.activePane)
	result := gfx.EventResult{Handled: true, Repaint: true}
	if view.preedit != nil {
		if event.Key == gfx.KeyEscape {
			state.cancelLargeComposition(doc)
		}
		return result
	}
	if event.Key == gfx.KeyEscape && (view.selectAll || view.rangeActive || state.largeCopy != nil) {
		view.selectAll = false
		view.rangeActive = false
		view.anchor = view.caret
		state.clearLargeSelectionNotice()
		state.cancelLargeCopy()
		return result
	}
	if view.selectAll {
		switch event.Key {
		case gfx.KeyLeft, gfx.KeyUp, gfx.KeyHome, gfx.KeyPageUp,
			gfx.KeyRight, gfx.KeyDown, gfx.KeyEnd, gfx.KeyPageDown:
			view.selectAll = false
			state.clearLargeSelectionNotice()
			state.cancelLargeCopy()
			if event.Key == gfx.KeyLeft || event.Key == gfx.KeyUp || event.Key == gfx.KeyHome || event.Key == gfx.KeyPageUp {
				state.focusLargePosition(doc, state.activePane, 1, 0, 1)
			} else {
				state.jumpLarge(doc, doc.LineCount(), largefile.Match{})
				state.refreshLargeWindow(doc, state.activePane)
				if len(view.lines) > 0 {
					last := view.lines[len(view.lines)-1]
					state.focusLargePosition(doc, state.activePane, last.Number, last.EndOffset, 1)
					state.refreshLargeWindow(doc, state.activePane)
					if last.Clipped {
						state.revealLargeSelectionTail(doc, 0)
						state.startLargeEnd(doc, view, state.activePane, last.Number, 1, last.Offset, last.EndOffset)
						state.largeEnd.selectionEnd = true
					}
				}
			}
			state.refreshLargeWindow(doc, state.activePane)
			return result
		}
	}
	switch event.Key {
	case gfx.KeyPageUp, gfx.KeyPageDown:
		state.cancelLargeEnd()
		extend := event.Modifiers&gfx.ModifierShift != 0
		if extend && len(view.lines) > 0 && !view.rangeActive {
			view.rangeAnchor = view.logicalOffset(view.anchor)
			view.rangeActive = true
		} else if !extend {
			view.rangeActive = false
		}
		step := max(1, view.rows-1)
		if event.Key == gfx.KeyPageUp {
			step = -step
		}
		view.move(min(view.bottom(doc.LineCount()), max(1, view.top+step)))
		if extend {
			state.refreshLargeWindow(doc, state.activePane)
			if len(view.lines) > 0 {
				if event.Key == gfx.KeyPageUp {
					view.caret = 0
					view.rangeCaret = view.lines[0].DisplayOffset
				} else {
					last := view.lines[len(view.lines)-1]
					view.caret = len(view.value)
					view.rangeCaret = last.DisplayOffset + int64(len(last.Text))
				}
			}
		}
	case gfx.KeyHome, gfx.KeyEnd:
		if event.Modifiers&primary() != 0 {
			state.cancelLargeEnd()
			extend := event.Modifiers&gfx.ModifierShift != 0
			if extend && len(view.lines) > 0 && !view.rangeActive {
				view.rangeAnchor = view.logicalOffset(view.anchor)
				view.rangeActive = true
			} else if !extend {
				view.rangeActive = false
			}
			if event.Key == gfx.KeyHome {
				view.move(1)
				view.anchor, view.caret = 0, 0
				if extend {
					view.rangeCaret = 0
				}
			} else {
				view.move(view.bottom(doc.LineCount()))
				view.end = true
				if extend {
					view.rangeCaret = doc.LargeContentLen()
				}
			}
			return result
		}
		fallthrough
	case gfx.KeyLeft, gfx.KeyRight, gfx.KeyUp, gfx.KeyDown:
		movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
		horizontal := event.Key == gfx.KeyLeft || event.Key == gfx.KeyRight
		if horizontal && movement == components.TextareaMoveNone {
			extend = event.Modifiers&gfx.ModifierShift != 0
		}
		if movement == components.TextareaMoveNone && (!horizontal || event.Modifiers&^gfx.ModifierShift != 0) {
			return gfx.EventResult{}
		}
		state.cancelLargeEnd()
		if horizontal && !extend && view.anchor != view.caret {
			if event.Key == gfx.KeyLeft {
				view.caret = min(view.anchor, view.caret)
			} else {
				view.caret = max(view.anchor, view.caret)
			}
			view.anchor = view.caret
			return result
		}
		line, column, absolute := view.position()
		if extend && event.Key == gfx.KeyUp && line == view.top && view.top > 1 && len(view.lines) > 0 {
			if !view.rangeActive {
				view.rangeAnchor = view.logicalOffset(view.anchor)
				view.rangeActive = true
			}
			view.move(view.top - 1)
			state.refreshLargeWindow(doc, state.activePane)
			if len(view.lines) > 0 {
				view.caret = 0
				view.rangeCaret = view.lines[0].DisplayOffset
			}
			return result
		}
		if extend && event.Key == gfx.KeyDown && line >= view.top+view.rows-1 && line < doc.LineCount() && len(view.lines) > 0 {
			if !view.rangeActive {
				view.rangeAnchor = view.logicalOffset(view.anchor)
				view.rangeActive = true
			}
			view.move(min(view.bottom(doc.LineCount()), view.top+1))
			state.refreshLargeWindow(doc, state.activePane)
			if len(view.lines) > 0 {
				last := view.lines[len(view.lines)-1]
				view.caret = len(view.value)
				view.rangeCaret = last.DisplayOffset + int64(len(last.Text))
			}
			return result
		}
		if !extend && event.Key == gfx.KeyUp && line == view.top && view.top > 1 {
			view.rangeActive = false
			state.jumpLarge(doc, line-1, largefile.Match{})
			return result
		}
		if !extend && event.Key == gfx.KeyDown && line >= view.top+view.rows-1 && line < doc.LineCount() {
			view.rangeActive = false
			state.jumpLarge(doc, line+1, largefile.Match{})
			return result
		}
		if index := line - view.loadedTop; index >= 0 && index < len(view.lines) {
			current := view.lines[index]
			first, last := view.starts[index], view.starts[index]+len(current.Text)
			if doc.OverlayEditing() && current.Clipped && event.Key == gfx.KeyRight && view.caret == last {
				state.largeClippedNotice()
				return result
			}
			var target int64
			var nextColumn int
			var reposition bool
			var err error
			switch {
			case event.Key == gfx.KeyHome && current.DisplayOffset > current.Offset:
				if extend {
					view.caret = first
					state.notice = "Selection stopped at loaded large-file segment"
					return result
				}
				target, nextColumn, reposition = current.Offset, 1, true
			case event.Key == gfx.KeyEnd && current.DisplayOffset+int64(len(current.Text)) < doc.LargeNavigableEnd(current):
				if extend {
					view.caret = last
					state.notice = "Selection stopped at loaded large-file segment"
					return result
				}
				state.startLargeEnd(doc, view, state.activePane, line, column, absolute, doc.LargeNavigableEnd(current))
				return result
			case event.Key == gfx.KeyRight && view.caret == last && absolute < doc.LargeNavigableEnd(current):
				target, err = doc.LargeFile().StepRune(absolute, current.Offset, doc.LargeNavigableEnd(current), false)
				nextColumn, reposition = column+1, true
			case event.Key == gfx.KeyLeft && view.caret == first && absolute > current.Offset:
				target, err = doc.LargeFile().StepRune(absolute, current.Offset, doc.LargeNavigableEnd(current), true)
				nextColumn, reposition = column-1, true
			}
			if err != nil {
				state.notice = err.Error()
				return result
			}
			if reposition {
				state.focusLargePosition(doc, state.activePane, line, target, nextColumn)
				return result
			}
		}
		if horizontal && movement == components.TextareaMoveNone {
			if event.Key == gfx.KeyLeft && view.caret > 0 {
				_, width := utf8.DecodeLastRuneInString(view.value[:view.caret])
				view.caret -= width
			} else if event.Key == gfx.KeyRight && view.caret < len(view.value) {
				_, width := utf8.DecodeRuneInString(view.value[view.caret:])
				view.caret += width
			}
		} else {
			view.caret = state.codeEditor().Move(view.value, view.caret, movement)
		}
		if !extend {
			view.anchor = view.caret
			view.rangeActive = false
		} else if view.rangeActive && len(view.lines) > 0 {
			view.rangeCaret = view.logicalOffset(view.caret)
		}
	default:
		if event.Key != gfx.KeyBackspace && event.Key != gfx.KeyDelete && event.Key != gfx.KeyEnter && event.Key != gfx.KeyTab && event.Text == "" {
			return gfx.EventResult{}
		}
		state.cancelLargeEnd()
		state.largeEditKey(doc, event)
	}
	return result
}

func (state *model) copyLarge(doc *document.Document) {
	view := state.largeView(doc, state.activePane)
	if view.selectAll {
		state.startLargeCopy(doc, false)
		return
	}
	if view.rangeActive && view.rangeAnchor != view.rangeCaret {
		state.copyLargeByteSpan(doc, min(view.rangeAnchor, view.rangeCaret), max(view.rangeAnchor, view.rangeCaret))
		return
	}
	if selected := view.selectedText(); selected != "" {
		sanitized := strings.ToValidUTF8(selected, "\uFFFD")
		if err := largeClipboardWrite(sanitized); err != nil {
			state.notice = err.Error()
		} else {
			state.recordClipboardHistory(sanitized)
			if selected == view.value {
				state.notice = "Copied loaded large-file window only"
			}
		}
	}
}

func (state *model) largeStatus(doc *document.Document) string {
	progress := doc.LargeProgress()
	line, column, _ := state.largeView(doc, state.activePane).position()
	total := strconv.Itoa(progress.Lines)
	if !progress.Done {
		total = "?"
	}
	mode := "Large File (Read-Only)"
	if doc.OverlayEditing() {
		mode = "Large File (Overlay Edit)"
		if j := state.overlayJournals[doc]; j != nil && j.failure() != nil {
			mode += state.tr(" — Recovery unavailable", " — 恢复不可用")
		}
	}
	sizeStr := fmt.Sprintf("%.1f MiB", float64(doc.LargeContentLen())/(1<<20))
	if s := state.docSession(doc); s != nil && s.largeOpenDuration > 0 {
		sizeStr += fmt.Sprintf(" · %.1f ms", max(0.1, float64(s.largeOpenDuration.Microseconds())/1000.0))
	}
	status := fmt.Sprintf("%s   %s   Lines indexed: %d / %s   Ln: %d  Col: %d",
		mode, sizeStr, progress.Lines, total, line, column)
	if state.largeView(doc, state.activePane).selectAll {
		status += "   " + state.largeSelectionNotice(doc)
	} else if rv := state.largeView(doc, state.activePane); rv.rangeActive && rv.rangeAnchor != rv.rangeCaret {
		spanBytes := max(rv.rangeAnchor, rv.rangeCaret) - min(rv.rangeAnchor, rv.rangeCaret)
		status += fmt.Sprintf(state.tr("   Sel: %s", "   已选：%s"), largeSelectionSize(spanBytes))
	}
	return status
}

func (state *model) largeViewLabel(doc *document.Document) string {
	if doc.OverlayEditing() {
		return "Large File (Overlay Edit)"
	}
	return "Large File (Read-Only)"
}
