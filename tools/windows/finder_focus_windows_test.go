package windows_test

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"vivapad/tools/windows"
)

func TestNotepadPlusPlusFinderFocusRoundTrip(t *testing.T) {
	reference := os.Getenv("VIVAPAD_RTL_REFERENCE_EXE")
	if reference == "" {
		t.Skip("requires pinned portable Notepad++ on an isolated Windows desktop")
	}
	const (
		source       = "finder_token\r\nseparate line\r\nfinder_token\r\n"
		query        = "finder_token"
		keyF7        = 0x76
		wmSetText    = 0x000c
		bmClick      = 0x00f5
		findWhat     = 1601  // IDFINDWHAT in Notepad++ v8.9.8.1
		findAll      = 1641  // IDC_FINDALL_CURRENTFILE
		focusResults = 43045 // IDM_FOCUS_ON_FOUND_RESULTS
		gaRoot       = 2
		getLength    = 2006 // SCI_GETLENGTH
		getAnchor    = 2009 // SCI_GETANCHOR
		getCaret     = 2008 // SCI_GETCURRENTPOS
		getReadOnly  = 2140 // SCI_GETREADONLY
		getModified  = 2159 // SCI_GETMODIFY
		setSelection = 2572 // SCI_SETSELECTION
		anchor       = uintptr(len("finder_token\r\nseparate"))
		caret        = uintptr(len("finder_token\r\n"))
	)
	path := filepath.Join(t.TempDir(), "finder-focus.txt")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	editor := openDesktopEditor(t, reference, "Notepad++", nil, "-multiInst", "-nosession", "-noPlugin", path)
	editor.focusText(t)
	document := focusedDesktopControl(t, editor)
	readDocument := scintillaAt(t, document)
	if got := readDocument(getLength, 0, 0); got != uintptr(len(source)) {
		t.Fatalf("document length = %d, want %d", got, len(source))
	}
	readDocument(setSelection, caret, anchor)
	checkDocument := func(stage string) {
		t.Helper()
		gotAnchor, gotCaret := readDocument(getAnchor, 0, 0), readDocument(getCaret, 0, 0)
		if gotAnchor != anchor || gotCaret != caret || readDocument(getModified, 0, 0) != 0 {
			t.Fatalf("%s: document anchor/caret = %d/%d, want %d/%d with an unmodified buffer", stage, gotAnchor, gotCaret, anchor, caret)
		}
	}
	checkDocument("before search")
	editor.keys(t, keyLeftControl, 'F')
	getAncestor := user32.NewProc("GetAncestor")
	getDlgItem := user32.NewProc("GetDlgItem")
	dialog, _, _ := getAncestor.Call(focusedDesktopControl(t, editor), gaRoot)
	field, _, _ := getDlgItem.Call(dialog, findWhat)
	button, _, _ := getDlgItem.Call(dialog, findAll)
	if dialog == 0 || dialog == editor.hwnd || field == 0 || button == 0 {
		t.Fatalf("Find dialog did not expose Find What and Find All controls: dialog=%#x field=%#x button=%#x", dialog, field, button)
	}
	value, err := syscall.UTF16PtrFromString(query)
	if err != nil {
		t.Fatal(err)
	}
	var result uintptr
	ok, _, err := sendMessageTimeout.Call(field, wmSetText, 0, uintptr(unsafe.Pointer(value)), 2, 1000, uintptr(unsafe.Pointer(&result)))
	runtime.KeepAlive(value)
	if ok == 0 || result == 0 {
		t.Fatalf("set Find What: %v", err)
	}
	if ok, _, err := sendMessageTimeout.Call(button, bmClick, 0, 0, 2, 5000, uintptr(unsafe.Pointer(&result))); ok == 0 {
		t.Fatalf("click Find All in Current Document: %v", err)
	}
	finder := focusedDesktopControl(t, editor)
	if finder == document {
		t.Fatal("Find All left focus in the editor instead of the result pane")
	}
	readFinder := scintillaAt(t, finder)
	if readFinder(getReadOnly, 0, 0) == 0 || readFinder(getLength, 0, 0) <= uintptr(len(source)) {
		t.Fatal("focused control does not contain the read-only search results")
	}
	checkDocument("after search")
	// Closing the Find dialog can leave the main window needing activation.
	// Notepad++ resets focus to the editing view on WM_ACTIVATE.
	editor.activate(t)
	if focusedDesktopControl(t, editor) == finder {
		invokeNotepadCommand(t, editor, focusResults)
	}
	if got := focusedDesktopControl(t, editor); got != document {
		t.Fatalf("could not establish editor as the starting focus: got %#x, document %#x, Finder %#x", got, document, finder)
	}
	checkDocument("before F7")
	for _, step := range []struct {
		name       string
		from, want uintptr
	}{{"Finder", document, finder}, {"editor", finder, document}} {
		foreground, _, _ := getForegroundWindow.Call()
		if got := focusedDesktopControl(t, editor); got != step.from || foreground != editor.hwnd {
			t.Fatalf("before F7 to %s: focus=%#x want %#x, foreground=%#x want %#x", step.name, got, step.from, foreground, editor.hwnd)
		}
		editor.keys(t, keyF7)
		if got := focusedDesktopControl(t, editor); got != step.want {
			t.Fatalf("F7 to %s: focus = %#x, want %#x (document %#x, Finder %#x)", step.name, got, step.want, document, finder)
		}
		checkDocument(step.name)
		t.Logf("F7 focused %s without changing the document selection", step.name)
	}
	editor.close(t)
	awaitBytes(t, path, source)
}

func TestVivaPadWindowsFinderFocusRoundTrip(t *testing.T) {
	binary := os.Getenv("VIVAPAD_RTL_DESKTOP_EXE")
	if binary == "" {
		t.Skip("requires the built VivaPad and an isolated Windows desktop")
	}
	const (
		source = "anchor\r\nhit one\r\nhit two\r\n"
		f7     = 0x76
		down   = 0x28
		enter  = 0x0d
		home   = 0x24
		end    = 0x23
		shift  = 0xa0
	)
	for _, viewport := range []struct {
		name          string
		width, height int32
	}{{"compact", 640, 400}, {"desktop", 960, 600}} {
		t.Run(viewport.name, func(t *testing.T) {
			profile := t.TempDir()
			path := filepath.Join(profile, "finder-focus.txt")
			if err := os.WriteFile(path, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			data := filepath.Join(profile, "appdata")
			if err := os.Mkdir(data, 0700); err != nil {
				t.Fatal(err)
			}
			editor := openDesktopEditor(t, binary, "VivaPad", append(os.Environ(),
				"APPDATA="+data, "LOCALAPPDATA="+data, "VIVA_ACCESSIBILITY=1"), path)
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			dpiContext := user32.NewProc("SetThreadDpiAwarenessContext")
			previous, _, err := dpiContext.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
			if previous == 0 {
				t.Fatalf("use physical desktop coordinates: %v", err)
			}
			defer dpiContext.Call(previous)
			helpResize(t, editor, viewport.width, viewport.height)
			helpClick(t, editor, "Text editor")
			editor.keys(t, keyLeftControl, 'F')
			for _, letter := range "HIT" {
				editor.keys(t, uintptr(letter))
			}
			helpClick(t, editor, "Find All in Current Document")
			helpWait(t, editor, "search results", func(nodes []helpNode) bool {
				_, found := helpFind(nodes, "Find results")
				return found
			})
			helpClick(t, editor, "Text editor")
			editor.keys(t, keyLeftControl, home)
			editor.keys(t, shift, end)
			copySelection := func(want string) {
				t.Helper()
				sequence := windows.ClipboardSequence()
				editor.keys(t, keyLeftControl, 'C')
				helpClipboard(t, want)
				if windows.ClipboardSequence() == sequence {
					t.Fatalf("editor did not copy the current selection %q", want)
				}
			}
			copySelection("anchor")
			editor.keys(t, f7)
			editor.keys(t, down)
			editor.keys(t, f7)
			copySelection("anchor")
			editor.keys(t, f7)
			editor.keys(t, down)
			editor.keys(t, enter)
			copySelection("hit")
			editor.keys(t, home)
			editor.keys(t, shift, end)
			copySelection("hit two")
			editor.close(t)
			awaitBytes(t, path, source)
			t.Log("F7 preserved the selection; Down and Enter opened the second match")
		})
	}
}
