package main

import (
	"runtime"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
)

var readOnlyCommands = [...]string{
	"Read-Only on Current Document", "Read-Only for All Documents", "Clear Read-Only for All Documents",
}

func (state *model) isReadOnly(doc *document.Document) bool {
	if doc == nil {
		return false
	}
	if state.readOnly[doc] || state.monitors[doc] != nil {
		return true
	}
	if doc.LargeFile() != nil && (!doc.OverlayEditing() || doc.OverlaySaving()) {
		return true
	}
	readonly, _ := document.FileReadOnly(doc.Path)
	return readonly
}

// isReadOnlyForPaint caches disk read-only metadata per paint frame so repeated
// UI checks during a single paint never execute redundant os.Stat syscalls.
func (state *model) isReadOnlyForPaint(doc *document.Document) bool {
	if doc == nil {
		return false
	}
	if state.readOnly[doc] || state.monitors[doc] != nil {
		return true
	}
	if doc.LargeFile() != nil && (!doc.OverlayEditing() || doc.OverlaySaving()) {
		return true
	}
	if doc.Path == "" {
		return false
	}
	if state.paintFrame > 0 {
		if s := state.docSession(doc); s != nil && s.fileROFrame == state.paintFrame && s.fileROPath == doc.Path {
			return s.fileROVal
		}
		readonly, _ := document.FileReadOnly(doc.Path)
		s := state.ensureDocSession(doc)
		s.fileROFrame = state.paintFrame
		s.fileROPath = doc.Path
		s.fileROVal = readonly
		return readonly
	}
	readonly, _ := document.FileReadOnly(doc.Path)
	return readonly
}

func fileReadOnlyLabel() string {
	if runtime.GOOS == "windows" {
		return "Read-Only Attribute in Windows"
	}
	return "File Read-Only Attribute"
}

func (state *model) restoreSessionReadOnly(flags map[string]bool) {
	for _, doc := range state.space.Documents {
		if flags[doc.Path] {
			state.readOnly[doc] = true
		}
	}
}

func (state *model) textMutation(command string) bool {
	if command == formatDocumentCommand {
		return true
	}
	if tool, _ := findTextTool(command); tool.transform != nil {
		return true
	}
	if _, ok := document.EncodingFromLabel(command); ok {
		return true
	}
	if _, _, ok := numericSortForCommand(command); ok {
		return true
	}
	if _, ok := blankOperationForCommand(command); ok {
		return true
	}
	switch command {
	case pasteHTMLCommand, pasteRTFCommand, functionCompletionCommand, undoLargeBurstCommand:
		return true
	case "UTF-8", "UTF-8 BOM", "UTF-16 LE", "UTF-16 BE":
		return true
	case "Undo", "Redo", "Cut", "Paste", "Delete", "Redact Selection", "Redact Selection with Bullets", smartRedactCommand, "Word Completion", "Path Completion", "Column Editor...", "Duplicate Line", "Duplicate Lines Up", "Delete Line", "Indent Lines", "Unindent Lines",
		"Unix (LF)", "Windows (CR LF)", "Macintosh (CR)",
		"Toggle Single Line Comment", "Single Line Comment", "Single Line Uncomment", "Block Comment", "Block Uncomment",
		"Date Time (short)", "Date Time (long)", "Date Time (customized)",
		"Join Lines", "Reverse Line Order", "Insert Blank Line Above Current", "Insert Blank Line Below Current", "Split Lines", "Move Up Current Line", "Move Down Current Line",
		"Sort In Locale Order Ascending", "Sort In Locale Order Descending", "Randomize Line Order",
		"UPPERCASE", "lowercase", "Proper Case", "Proper Case (blend)", "Sentence case", "Sentence case (blend)", "Invert Case", "Random Case", "Sort Lines Ascending", "Sort Lines Descending", "Remove Duplicate Lines",
		"Sort Ascending (Ignore Case)", "Sort Descending (Ignore Case)", "Remove Empty Lines", "Remove Blank Lines",
		"Remove Consecutive Duplicates", "Playback Macro", "Playback 5 Times", "Cut Bookmarked Lines",
		"Paste to (Replace) Bookmarked Lines", "Remove Bookmarked Lines", "Remove Non-Bookmarked Lines":
		return true
	}
	return false
}

func (state *model) paintReadOnlyMenu(canvas *gfx.Canvas, size gfx.Size, parentRight float32) {
	state.paintCommandSubmenu(canvas, size, parentRight, submenuSpec{
		Scope: readOnlyScope, Commands: readOnlyCommands[:], MaxWidth: 310, AnchorY: menuHeight + 4 + 16*27,
		Checked: func(index int, _ string) bool { return index == 0 && state.readOnly[state.space.Current()] },
	})
}
