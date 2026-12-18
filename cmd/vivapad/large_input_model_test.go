package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

func largeInputFixture(t *testing.T, initial string, journal bool, paneOnly ...bool) (*model, *app.Driver, *document.Document) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "input.txt")
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	state.groupLargeTypingUndo = false
	config := newConfig(state)
	if len(paneOnly) > 0 && paneOnly[0] {
		// Property tests exercise the real Driver/provider/key routes and real pane
		// painter. Avoid rebuilding unrelated menus/toolbars 18,000 times under
		// race instrumentation. Gate/save/recovery tests retain the full window.
		config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
			if doc := state.space.Current(); doc.LargeFile() != nil {
				state.paintLargePane(canvas, gfx.Rect{Width: size.Width, Height: size.Height}, 0, doc)
			}
		}
	}
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	state.sessionPath = filepath.Join(root, "config", "session.json")
	doc, err := document.OpenLarge(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { driver.Close(); state.shutdownOverlayJournals(); _ = doc.Close() })
	if err = doc.LargeFile().WaitInitialIndex(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = state.space.AddOpened(doc); err != nil {
		t.Fatal(err)
	}
	state.activateOpenedDocument(doc)
	if journal {
		err = state.enableOverlayJournal(doc)
	} else {
		err = doc.EnableOverlayEdit()
	}
	if err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err = driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editorID)
	view := state.largeView(doc, 0)
	view.anchor, view.caret = 0, 0
	return state, driver, doc
}

// Independent reference: history stores full values, navigation works on rune
// boundaries, and CRLF is one display cell. It knows nothing about pieces/indexes.
type inputModelEdit struct {
	before, after string
	start         int
}
type inputModel struct {
	value, eol    string
	anchor, caret int
	history       []inputModelEdit
	cursor        int
}

func (m *inputModel) replace(start, end int, value string) {
	if start == end && value == "" {
		return
	}
	after := m.value[:start] + value + m.value[end:]
	m.history = append(m.history[:m.cursor], inputModelEdit{m.value, after, start})
	m.cursor++
	m.value, m.caret = after, start+len(value)
	m.anchor = m.caret
}
func (m *inputModel) insert(value string) {
	m.replace(min(m.anchor, m.caret), max(m.anchor, m.caret), value)
}
func (m *inputModel) delete(back bool) {
	a, b := min(m.anchor, m.caret), max(m.anchor, m.caret)
	if a == b {
		if back && a == 0 || !back && b == len(m.value) {
			return
		}
		if a > 0 && a < len(m.value) && m.value[a-1:a+1] == "\r\n" {
			a--
			b++
		} else if back {
			if a >= 2 && m.value[a-2:a] == "\r\n" {
				a -= 2
			} else {
				_, w := utf8.DecodeLastRuneInString(m.value[:a])
				a -= w
			}
		} else {
			if b+2 <= len(m.value) && m.value[b:b+2] == "\r\n" {
				b += 2
			} else {
				_, w := utf8.DecodeRuneInString(m.value[b:])
				b += w
			}
		}
	}
	m.replace(a, b, "")
}
func (m *inputModel) undo(redo bool) {
	if redo {
		if m.cursor == len(m.history) {
			return
		}
		e := m.history[m.cursor]
		m.value, m.caret = e.after, e.start
		m.cursor++
	} else {
		if m.cursor == 0 {
			return
		}
		m.cursor--
		e := m.history[m.cursor]
		m.value, m.caret = e.before, e.start
	}
	m.anchor = m.caret
}
func (m *inputModel) move(right, extend bool) {
	if !extend && m.anchor != m.caret {
		if right {
			m.caret = max(m.anchor, m.caret)
		} else {
			m.caret = min(m.anchor, m.caret)
		}
	} else if right && m.caret < len(m.value) {
		if strings.HasPrefix(m.value[m.caret:], "\r\n") {
			m.caret += 2
		} else {
			_, w := utf8.DecodeRuneInString(m.value[m.caret:])
			m.caret += w
		}
	} else if !right && m.caret > 0 {
		if strings.HasSuffix(m.value[:m.caret], "\r\n") {
			m.caret -= 2
		} else {
			_, w := utf8.DecodeLastRuneInString(m.value[:m.caret])
			m.caret -= w
		}
	}
	if !extend {
		m.anchor = m.caret
	}
}

// Enumerate physical-to-window positions independently. Synthetic newline maps
// to the CR (or LF); the next position maps after the complete physical ending.
func referenceWindow(value string, top, count int) (string, []int) {
	var shown strings.Builder
	offsets := []int{}
	line := 1
	for i := 0; i <= len(value); {
		start := i
		for i < len(value) && value[i] != '\r' && value[i] != '\n' {
			i++
		}
		end := i
		next := i
		if next < len(value) {
			next++
			if value[i] == '\r' && next < len(value) && value[next] == '\n' {
				next++
			}
		}
		if line >= top && line < top+count {
			for j := start; j < end; {
				offsets = append(offsets, j)
				r, w := utf8.DecodeRuneInString(value[j:end])
				shown.WriteRune(r)
				j += w
			}
			offsets = append(offsets, end)
			if next <= len(value) && end < len(value) && line+1 < top+count {
				shown.WriteByte('\n')
			} else {
				break
			}
		}
		if end == len(value) {
			break
		}
		i = next
		line++
	}
	return shown.String(), offsets
}

func assertInputModel(t *testing.T, state *model, doc *document.Document, m *inputModel, step int) {
	t.Helper()
	// Compare via small chunks, rather than accidentally materializing the base.
	got := make([]byte, doc.Overlay().Len())
	for off := 0; off < len(got); {
		end := min(off+127, len(got))
		n, err := doc.Overlay().ReadAt(got[off:end], int64(off))
		if err != nil || n != end-off {
			t.Fatalf("step %d read %d: %v", step, n, err)
		}
		off = end
	}
	if !bytes.Equal(got, []byte(m.value)) {
		t.Fatalf("step %d content\ngot  %q\nwant %q", step, got, m.value)
	}
	view := state.largeView(doc, 0)
	_, _, off := view.position()
	if off != int64(m.caret) {
		t.Fatalf("step %d caret %d want %d; top %d, view %q, text %q", step, off, m.caret, view.top, view.value, m.value)
	}
	if doc.Editor.String() != "" {
		t.Fatalf("step %d polluted doc.Editor", step)
	}
}

func TestLargeInputRandomDriverModel(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		for _, seed := range []int64{7, 142857, 8675309} {
			t.Run(fmt.Sprintf("%q/%d", eol, seed), func(t *testing.T) {
				initial := "first猫🙂" + eol + eol + "last" + eol
				state, driver, doc := largeInputFixture(t, initial, false, true)
				rng := rand.New(rand.NewSource(seed))
				m := &inputModel{value: initial, eol: eol}
				clip := ""
				read, write := largeClipboardRead, largeClipboardWrite
				largeClipboardRead = func() (string, error) { return clip, nil }
				largeClipboardWrite = func(s string) error { clip = s; return nil }
				defer func() { largeClipboardRead, largeClipboardWrite = read, write }()
				for step := 0; step < 3000; step++ {
					op := rng.Intn(16)
					// Bound model growth while still allowing multi-window navigation.
					if len(m.value) > 2500 {
						op = 11
					}
					var err error
					switch op {
					case 0, 1, 2, 3:
						value := []string{"a", "Z", "猫", "🙂"}[op]
						if step%2 == 0 {
							err = driver.Type(value)
						} else {
							state.largeKey(doc, gfx.KeyEvent{Text: value})
							state.invalidator.Invalidate()
							err = driver.Pump()
						}
						m.insert(value)
					case 4:
						err = driver.Key(gfx.KeyEnter, 0)
						m.insert(eol)
					case 5:
						err = driver.Key(gfx.KeyBackspace, 0)
						m.delete(true)
					case 6:
						err = driver.Key(gfx.KeyDelete, 0)
						m.delete(false)
					case 7, 8, 9, 10:
						right, extend := op%2 == 0, op >= 9
						modifiers := gfx.Modifiers(0)
						if extend {
							modifiers = gfx.ModifierShift
						}
						key := gfx.KeyLeft
						if right {
							key = gfx.KeyRight
						}
						err = driver.Key(key, modifiers)
						m.move(right, extend)
					case 11, 12:
						view := state.largeView(doc, 0)
						shown, offsets := referenceWindow(m.value, view.loadedTop, view.loadedRows)
						if shown != view.value {
							t.Fatalf("step %d window %q want %q", step, view.value, shown)
						}
						a, b := rng.Intn(len(offsets)), rng.Intn(len(offsets))
						err = driver.SelectText(a, b)
						m.anchor, m.caret = offsets[a], offsets[b]
						if op == 11 {
							if err == nil {
								err = driver.Key(gfx.KeyBackspace, 0)
							}
							m.delete(true)
						} else {
							if step%2 == 0 {
								_, err = driver.ShortcutChord(primary(), 'x')
							} else {
								state.command("Cut")
							}
							m.replace(min(m.anchor, m.caret), max(m.anchor, m.caret), "")
							state.invalidator.Invalidate()
							if err == nil {
								err = driver.Pump()
							}
						}
					case 13:
						clip = "p\r\n猫\rq\n🙂"
						// Exercise menu clipboard seam and the platform TextPaste path alternately.
						if step%2 == 0 {
							state.command("Paste")
							state.invalidator.Invalidate()
							err = driver.Pump()
						} else {
							driver.SetClipboard(clip)
							_, err = driver.ShortcutChord(primary(), 'v')
						}
						m.insert("p" + eol + "猫" + eol + "q" + eol + "🙂")
					case 14:
						_, err = driver.ShortcutChord(primary(), 'z')
						m.undo(false)
					case 15:
						if step%3 == 0 {
							_, err = driver.ShortcutChord(primary(), 'y')
						} else if step%3 == 1 {
							_, err = driver.ShortcutChord(primary()|gfx.ModifierShift, 'z')
						} else {
							state.command("Redo")
							state.invalidator.Invalidate()
							err = driver.Pump()
						}
						m.undo(true)
					}
					if err != nil {
						t.Fatalf("step %d op %d: %v", step, op, err)
					}
					assertInputModel(t, state, doc, m, step)
				}
				t.Log("3000 driver/model operations; editor stayed empty")
			})
		}
	}
}
