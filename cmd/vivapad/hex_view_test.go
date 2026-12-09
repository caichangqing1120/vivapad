package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"vivapad/internal/hexview"
	"vivapad/internal/preferences"
)

func TestHexOffsetInput(t *testing.T) {
	for _, tc := range []struct {
		input               string
		current, size, want int64
		valid               bool
	}{
		{"17", 0, 100, 17, true}, {"0x20", 0, 100, 32, true}, {"+0x10", 4, 100, 20, true}, {"-3", 10, 100, 7, true},
		{"010", 0, 100, 10, true}, {"-20", 0, 100, 0, false}, {"100", 0, 100, 0, false}, {"9223372036854775808", 0, 100, 0, false},
	} {
		got, err := parseHexOffset(tc.input, tc.current, tc.size)
		if (err == nil) != tc.valid || tc.valid && got != tc.want {
			t.Errorf("%q: got %d, %v", tc.input, got, err)
		}
	}
}

func hexFixture(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bytes.bin")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func openHexFixture(t *testing.T, state *model, driver *app.Driver, path string) {
	t.Helper()
	state.command(hexViewCommand)
	state.hexView.path = text.NewEditor(path)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, hexOpenID)
	if state.hexView.source == nil {
		t.Fatalf("open: %s", state.hexView.message)
	}
}
func pumpHex(t *testing.T, driver *app.Driver) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}
func waitHexSearch(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	job := state.hexView.job
	if job != nil {
		<-job.done
	}
	state.consumeHexSearch()
	pumpHex(t, driver)
}

func hexKeyTest(t *testing.T, driver *app.Driver, key gfx.Key) {
	t.Helper()
	if err := driver.Key(key, 0); err != nil {
		t.Fatal(err)
	}
}
func hexChord(t *testing.T, driver *app.Driver, mods gfx.Modifiers, key rune) {
	t.Helper()
	if handled, err := driver.ShortcutChord(mods, key); err != nil || !handled {
		t.Fatalf("chord %c: %v %v", key, handled, err)
	}
}
func TestHexEntryAndPalette(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	if err := driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, menuScope.At(3))
	index := slices.Index(menuCommands[3], hexViewCommand)
	if index < 0 {
		t.Fatal("View entry missing")
	}
	clickID(t, driver, menuItemScope.At(index))
	if state.hexView == nil || !strings.Contains(state.hexView.message, "save") {
		t.Fatal("unsaved path guidance missing")
	}
	requireEditorCommandFocus(t, driver, hexPathID)
	clickID(t, driver, hexCloseID)
	pressPaletteShortcut(t, driver, gfx.ModifierShift)
	if err := driver.Type("hex"); err != nil {
		t.Fatal(err)
	}
	if len(state.commandPalette.matches) == 0 || state.commandPalette.matches[0].command != hexViewCommand {
		t.Fatal("Hex palette entry missing")
	}
	clickID(t, driver, paletteRowScope.At(state.commandPalette.matches[0].position))
	if state.hexView == nil {
		t.Fatal("palette failed to open")
	}
	if input := newConfig(state).TextInput(app.TextInputContext{ID: editorID}); input != nil {
		t.Fatal("dialog allowed text document editing")
	}
}
func TestHexOpenPathAndDecodeFailureHint(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte{0, 0xff, 1, 0})
	doc := state.space.Current()
	before := doc.Editor.String()
	if state.openDocumentPaths([]string{path}) || !strings.Contains(state.notice, "Hex View") {
		t.Fatalf("original failure/hint: %s", state.notice)
	}
	state.command(hexViewCommand)
	pumpHex(t, driver)
	clickID(t, driver, hexPathID)
	if err := driver.Type(path); err != nil {
		t.Fatal(err)
	}
	hexKeyTest(t, driver, gfx.KeyEnter)
	if state.hexView.source == nil || state.hexView.size() != 4 {
		t.Fatalf("path input open: %s", state.hexView.message)
	}
	if state.space.Current() != doc || doc.Editor.String() != before {
		t.Fatal("binary entered document pipeline")
	}
	input := newConfig(state).TextInput(app.TextInputContext{ID: hexGridID})
	if input == nil || input.Editor != nil || input.State.Value != "" {
		t.Fatal("file bytes entered native text editor")
	}
	state.hexView.path = text.NewEditor("bad\x00path")
	state.loadHexPath()
	if !state.hexView.failed || state.hexView.size() != 4 {
		t.Fatal("invalid path lost current source")
	}
}
func TestHexSavedCurrentPath(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte("plain text"))
	state.openDocumentPaths([]string{path})
	state.command(hexViewCommand)
	pumpHex(t, driver)
	if state.hexView.filename != state.space.Current().Path || state.hexView.source == nil {
		t.Fatal("current saved path not opened")
	}
}
func TestHexNavigationSearchAndCancel(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	data := append(bytes.Repeat([]byte{0}, 2048), []byte("needle--needle")...)
	openHexFixture(t, state, driver, hexFixture(t, data))
	d := state.hexView
	if err := driver.Scroll(gfx.ScrollEvent{X: d.grid.X + 20, Y: d.grid.Y + 40, DeltaY: 120}); err != nil {
		t.Fatal(err)
	}
	if d.top == 0 {
		t.Fatal("wheel did not scroll")
	}
	hexKeyTest(t, driver, gfx.KeyEnd)
	if d.cursor != int64(len(data)-1) || d.top != d.lastTop() {
		t.Fatal("End")
	}
	hexKeyTest(t, driver, gfx.KeyHome)
	if d.cursor != 0 || d.top != 0 {
		t.Fatal("Home")
	}
	hexKeyTest(t, driver, gfx.KeyPageDown)
	if d.cursor == 0 {
		t.Fatal("PageDown")
	}
	hexKeyTest(t, driver, gfx.KeyPageUp)
	hexKeyTest(t, driver, gfx.KeyDown)
	hexKeyTest(t, driver, gfx.KeyRight)
	if d.cursor != 17 {
		t.Fatalf("arrows: %d", d.cursor)
	}
	clickID(t, driver, hexOffsetID)
	if err := driver.Type("0x800"); err != nil {
		t.Fatal(err)
	}
	hexKeyTest(t, driver, gfx.KeyEnter)
	if d.cursor != 2048 {
		t.Fatal("offset input")
	}
	d.query = text.NewEditor("6e 65 65 64 6c 65")
	pumpHex(t, driver)
	clickID(t, driver, hexNextID)
	waitHexSearch(t, state, driver)
	if d.cursor != 2048 {
		t.Fatalf("hex search %d %s", d.cursor, d.message)
	}
	clickID(t, driver, hexNextID)
	waitHexSearch(t, state, driver)
	if d.cursor != 2056 {
		t.Fatal("next hex search")
	}
	clickID(t, driver, hexPrevID)
	waitHexSearch(t, state, driver)
	if d.cursor != 2048 {
		t.Fatal("previous search")
	}
	clickID(t, driver, hexSearchScope.At(1))
	d.query = text.NewEditor("needle")
	pumpHex(t, driver)
	clickID(t, driver, hexNextID)
	waitHexSearch(t, state, driver)
	if d.cursor != 2048 {
		t.Fatal("text search")
	}
	d.query = text.NewEditor("absent")
	pumpHex(t, driver)
	clickID(t, driver, hexNextID)
	waitHexSearch(t, state, driver)
	if d.message != "Not found" {
		t.Fatal(d.message)
	}
	d.search = func(ctx context.Context, _ []byte, _ int64, _ bool) (int64, bool, error) {
		<-ctx.Done()
		return 0, false, ctx.Err()
	}
	clickID(t, driver, hexNextID)
	job := d.job
	clickID(t, driver, hexCancelSearchID)
	<-job.done
	reply := <-job.reply
	if d.job != nil || d.message != "Search canceled" {
		t.Fatal("cancel status")
	}
	if reply.err != nil && !errors.Is(reply.err, context.Canceled) {
		t.Fatal(reply.err)
	}
	// A late result from a canceled job must not move the cursor or update status.
	state.consumeHexSearch()
	if d.message != "Search canceled" {
		t.Fatal("stale result")
	}
}
func TestHexDecodeCellsClippedAndAligned(t *testing.T) {
	for _, enc := range []hexview.Encoding{hexview.ASCII, hexview.UTF8, hexview.GB18030, hexview.Latin1} {
		t.Run(enc.String(), func(t *testing.T) {
			state, driver := startDriver(t)
			defer state.discardHexView()
			state.chineseUI = true
			state.themeChoice = preferences.ModernDark
			data := []byte{0x41, 0xff, 0x20, 0x42}
			if enc == hexview.UTF8 {
				data = []byte("A界😀B")
			} else if enc == hexview.GB18030 {
				var err error
				data, err = hexview.TextPattern("A界😀B", enc)
				if err != nil {
					t.Fatal(err)
				}
			}
			openHexFixture(t, state, driver, hexFixture(t, data))
			clickID(t, driver, hexEncodingScope.At(int(enc)))
			d := state.hexView
			decoded := []rune(hexview.Decode(data, enc))
			found := 0
			for _, label := range driver.Snapshot().Texts {
				if label.Bounds.Y != d.grid.Y+d.rowHeight || label.Bounds.X < d.decodeX {
					continue
				}
				i := int(mathRound((label.Bounds.X - d.decodeX) / d.cell))
				if i >= len(decoded) || label.Value != string(decoded[i]) {
					t.Fatalf("cell %d: %q", i, label.Value)
				}
				if label.Bounds.Width != d.cell || !label.Style.Mono || !label.HasClip || label.ClipOf.Width > d.cell+.01 {
					t.Fatalf("cell not independently clipped: %+v", label)
				}
				found++
			}
			if found != len(data) {
				t.Fatalf("%d cells, want %d", found, len(data))
			}
			for _, n := range []int{0, 2, 1} {
				clickID(t, driver, hexRowsScope.At(n))
			}
			if d.bytesPerRow != 16 {
				t.Fatal("row size selector")
			}
		})
	}
}
func mathRound(v float32) int { return int(v + .5) }
func TestHexNibbleUndoRedoSave(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte{0x12, 0x34, 0, 0xff})
	openHexFixture(t, state, driver, path)
	clickID(t, driver, hexEditID)
	d := state.hexView
	if err := driver.Type("a"); err != nil {
		t.Fatal(err)
	}
	if !d.low || d.buffer.Bytes()[0] != 0xa2 {
		t.Fatal("high nibble")
	}
	if !slices.ContainsFunc(driver.Snapshot().Texts, func(label gfx.Text) bool {
		return label.Value == "A2" && label.Bounds.X == d.hexX && label.Bounds.Y == d.grid.Y+d.rowHeight
	}) {
		t.Fatal("typed high nibble was not immediately repainted")
	}

	if err := driver.Type("b"); err != nil {
		t.Fatal(err)
	}
	if d.low || d.cursor != 1 || d.buffer.Bytes()[0] != 0xab {
		t.Fatal("low nibble")
	}
	hexChord(t, driver, primary(), 'z')
	if d.buffer.Bytes()[0] != 0x12 || d.dirty() {
		t.Fatal("undo")
	}
	hexChord(t, driver, primary()|gfx.ModifierShift, 'z')
	if d.buffer.Bytes()[0] != 0xab {
		t.Fatal("redo")
	}
	hexKeyTest(t, driver, gfx.KeyTab)
	if !d.decoded || driver.Snapshot().Focused != hexGridID {
		t.Fatal("Tab must switch columns while retaining grid focus")
	}
	if err := driver.Type("Z"); err != nil {
		t.Fatal(err)
	}
	want := []byte{0xab, 'Z', 0, 0xff}
	hexChord(t, driver, primary(), 's')
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) || d.dirty() {
		t.Fatalf("save: %x %v dirty=%v", got, err, d.dirty())
	}
}
func TestHexEditSearchUsesUnsavedBytes(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	openHexFixture(t, state, driver, hexFixture(t, []byte("abc")))
	clickID(t, driver, hexEditID)
	if err := driver.Type("ff"); err != nil {
		t.Fatal(err)
	}
	d := state.hexView
	d.reveal(0)
	d.query = text.NewEditor("ff 62")
	pumpHex(t, driver)
	clickID(t, driver, hexNextID)
	waitHexSearch(t, state, driver)
	if d.cursor != 0 || !strings.HasPrefix(d.message, "Found") {
		t.Fatal("search ignored edit overlay")
	}
}
func TestHexChangedOnDiskAndSaveAs(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte{0x12, 0x34})
	openHexFixture(t, state, driver, path)
	clickID(t, driver, hexEditID)
	if err := driver.Type("ab"); err != nil {
		t.Fatal(err)
	}
	// Length changes detect the conflict without filesystem timestamp assumptions.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte{0x56})
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	hexChord(t, driver, primary(), 's')
	d := state.hexView
	if !d.saveAs || !d.failed || !d.dirty() || !strings.Contains(d.message, "changed on disk") {
		t.Fatal(d.message)
	}
	dest := filepath.Join(t.TempDir(), "saved.bin")
	clickID(t, driver, hexSavePathID)
	if err := driver.Type(dest); err != nil {
		t.Fatal(err)
	}
	hexKeyTest(t, driver, gfx.KeyEnter)
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, []byte{0xab, 0x34}) || d.dirty() || !sameHexPath(d.filename, dest) {
		t.Fatalf("save as: %x %v", got, err)
	}
	original, _ := os.ReadFile(path)
	if !bytes.Equal(original, []byte{0x12, 0x34, 0x56}) {
		t.Fatal("conflicted file overwritten")
	}
}
func TestHexUnsavedCloseConfirmation(t *testing.T) {
	for _, action := range []string{"discard", "save", "cancel"} {
		t.Run(action, func(t *testing.T) {
			state, driver := startDriver(t)
			defer state.discardHexView()
			path := hexFixture(t, []byte{0x12})
			openHexFixture(t, state, driver, path)
			clickID(t, driver, hexEditID)
			if err := driver.Type("ab"); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, hexCloseID)
			if state.hexView == nil || !state.hexView.confirmClose {
				t.Fatal("missing unsaved confirmation")
			}
			switch action {
			case "discard":
				clickID(t, driver, hexDiscardID)
			case "save":
				clickID(t, driver, hexConfirmSaveID)
			case "cancel":
				clickID(t, driver, hexKeepID)
			}
			if action == "cancel" {
				if state.hexView == nil || state.hexView.confirmClose || !state.hexView.dirty() {
					t.Fatal("cancel lost edits")
				}
				return
			}
			if state.hexView != nil {
				t.Fatal("dialog did not close")
			}
			got, err := os.ReadFile(path)
			want := byte(0x12)
			if action == "save" {
				want = 0xab
			}
			if err != nil || !bytes.Equal(got, []byte{want}) {
				t.Fatalf("close %s: %x %v", action, got, err)
			}
		})
	}
}
func TestHexRefreshFollowTail(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte("abc"))
	openHexFixture(t, state, driver, path)
	d := state.hexView
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(bytes.Repeat([]byte("X"), 4096))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	if d.size() != 3 {
		t.Fatal("unexpected polling")
	}
	clickID(t, driver, hexFollowID)
	if d.size() != 4099 || d.cursor != 4098 || d.top != d.lastTop() {
		t.Fatal("refresh/follow failed")
	}
	// Activation performs one refresh, with no ticker or background polling.
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte{'Y'})
	closeErr = f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	newConfig(state).OnActivate()
	pumpHex(t, driver)
	if d.size() != 4100 || d.cursor != 4099 {
		t.Fatal("activation refresh")
	}
}
func TestHexSparseGiBVirtualScroll(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, nil)
	hexPrepareSparse(t, path)
	if err := os.Truncate(path, 1<<30); err != nil {
		t.Skipf("filesystem cannot create sparse file: %v", err)
	}
	if n := hexDiskAllocation(t, path); n > 8<<20 {
		t.Skipf("filesystem lacks sparse allocation (%d physical bytes); TempDir removes fixture", n)
	}
	// The deferred dialog close releases Source before TempDir cleanup, including on Windows.
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	openHexFixture(t, state, driver, path)
	d := state.hexView
	if !batchConvertHit(t, driver, hexEditID).Disabled || !strings.Contains(d.message, "Read-only") {
		t.Fatal("large editing not disabled")
	}
	hexKeyTest(t, driver, gfx.KeyEnd)
	if d.cursor != (1<<30)-1 || d.top != d.lastTop() {
		t.Fatal("GiB end navigation")
	}
	hexKeyTest(t, driver, gfx.KeyHome)
	bar := d.bar
	if err := driver.Press(bar.X+6, bar.Y+bar.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(bar.X+6, bar.Y+bar.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if d.top <= 0 || d.top >= d.lastTop() {
		t.Fatalf("scrollbar drag: %d", d.top)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 32<<20 {
		t.Fatalf("virtual view allocated %d bytes", used)
	}
	d.query = text.NewEditor("ff ff ff ff")
	state.startHexSearch(false)
	job := d.job
	d.cancelSearch()
	<-job.done
	pumpHex(t, driver)
	if d.job != nil {
		t.Fatal("large search cancellation")
	}
}
func TestHexOffsetWidth(t *testing.T) {
	for _, tc := range []struct {
		size   int64
		digits int
	}{{0, 8}, {1 << 32, 8}, {1<<32 + 1, 12}, {1 << 48, 12}, {1<<48 + 1, 16}} {
		if got := hexOffsetDigits(tc.size); got != tc.digits {
			t.Errorf("%d: %d", tc.size, got)
		}
	}
}

func sameHexPath(a, b string) bool {
	// CanonicalSavePath resolves e.g. macOS /var -> /private/var.
	ca, ea := filepath.EvalSymlinks(a)
	cb, eb := filepath.EvalSymlinks(b)
	return ea == nil && eb == nil && ca == cb
}

func TestHexCursorRevealsDecodedColumn(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	openHexFixture(t, state, driver, hexFixture(t, bytes.Repeat([]byte{'A'}, 80)))
	if err := driver.Resize(700, 620); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, hexRowsScope.At(2))
	clickID(t, driver, hexEditID)
	hexKeyTest(t, driver, gfx.KeyTab)
	d := state.hexView
	x := d.decodeX + float32(d.cursor%int64(d.bytesPerRow))*d.cell
	if x < d.grid.X || x+d.cell > d.grid.X+d.grid.Width {
		t.Fatal("decoded caret is outside the visible viewport after Tab")
	}
}
func TestHexDecodedTypingAndSavePreservesTextTab(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	path := hexFixture(t, []byte("plain"))
	state.openDocumentPaths([]string{path})
	doc := state.space.Current()
	state.command(hexViewCommand)
	pumpHex(t, driver)
	clickID(t, driver, hexEditID)
	d := state.hexView
	hexKeyTest(t, driver, gfx.KeyTab)
	for _, enc := range []hexview.Encoding{hexview.ASCII, hexview.UTF8, hexview.GB18030} {
		clickID(t, driver, hexEncodingScope.At(int(enc)))
		// Click the first decoded byte to restore focus after the selector.
		if err := driver.Click(d.decodeX+d.cell/2, d.grid.Y+d.rowHeight*1.5); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("é"); err != nil {
			t.Fatal(err)
		}
		if d.buffer.Bytes()[0] != 'p' || !d.failed {
			t.Fatalf("%s accepted multibyte/non-ASCII input", enc)
		}
	}
	clickID(t, driver, hexEncodingScope.At(int(hexview.Latin1)))
	if err := driver.Click(d.decodeX+d.cell/2, d.grid.Y+d.rowHeight*1.5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("é"); err != nil {
		t.Fatal(err)
	}
	if d.buffer.Bytes()[0] != 0xe9 || d.failed {
		t.Fatal("Latin-1 single byte input")
	}
	// Saving from an ordinary path/query field still saves the byte editor.
	clickID(t, driver, hexQueryID)
	hexChord(t, driver, primary(), 's')
	if doc.Editor.String() != "plain" || doc.Dirty() {
		t.Fatal("hex save mutated the text tab")
	}
	got, err := os.ReadFile(path)
	if err != nil || got[0] != 0xe9 {
		t.Fatal(got, err)
	}
}
func TestHexWindowCloseAndEscape(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	openHexFixture(t, state, driver, hexFixture(t, []byte{0x12}))
	clickID(t, driver, hexEditID)
	if err := driver.Type("ab"); err != nil {
		t.Fatal(err)
	}
	allowed := false
	newConfig(state).OnCloseRequest(func() { allowed = true })
	pumpHex(t, driver)
	if allowed || state.hexView == nil || !state.hexView.confirmClose {
		t.Fatal("window close bypassed unsaved confirmation")
	}
	hexKeyTest(t, driver, gfx.KeyEscape)
	if state.hexView == nil || state.hexView.confirmClose || !state.hexView.dirty() {
		t.Fatal("Escape did not cancel confirmation")
	}
}
func TestHexSaveFailureKeepsEdits(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	openHexFixture(t, state, driver, hexFixture(t, []byte{0x12}))
	clickID(t, driver, hexEditID)
	if err := driver.Type("ab"); err != nil {
		t.Fatal(err)
	}
	d := state.hexView
	clickID(t, driver, hexSaveAsID)
	d.savePath = text.NewEditor(filepath.Join(t.TempDir(), "missing", "output.bin"))
	pumpHex(t, driver)
	clickID(t, driver, hexSaveAsApplyID)
	if !d.failed || !d.dirty() || d.buffer.Bytes()[0] != 0xab {
		t.Fatal("save error lost edits or was not shown")
	}
}

func TestHexToolbarClearsCustomTitlebarControls(t *testing.T) {
	state, driver := startDriver(t)
	defer state.discardHexView()
	state.testTitlebarInsets = &[2]float32{0, 138}
	for _, vp := range [][2]int{{1280, 800}, {700, 620}} {
		if err := driver.Resize(vp[0], vp[1]); err != nil {
			t.Fatal(err)
		}
		path := hexFixture(t, []byte{0xde, 0xad, 0xbe, 0xef})
		openHexFixture(t, state, driver, path)
		for _, id := range []gfx.ID{hexPathID, hexOpenID, hexCloseID} {
			var bounds gfx.Rect
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == id {
					bounds = hit.Bounds
					break
				}
			}
			if bounds.Width == 0 {
				t.Fatalf("at %dx%d missing hit %v", vp[0], vp[1], id)
			}
			if bounds.Y < menuHeight {
				t.Fatalf("at %dx%d hit %v bounds %+v overlaps %vpx custom titlebar controls [0..%v)", vp[0], vp[1], id, bounds, menuHeight, menuHeight)
			}
		}
		clickID(t, driver, hexCloseID)
		if state.hexView != nil {
			t.Fatalf("at %dx%d hexCloseID failed to close Hex View", vp[0], vp[1])
		}
	}
}
