package main

import "github.com/vivaui/viva/gfx"

var (
	folderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 6), gfx.LineTo(9.5, 6), gfx.LineTo(11.5, 8.5), gfx.LineTo(21, 8.5),
		gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
	}}
	refreshIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(20, 6), gfx.LineTo(20, 11), gfx.LineTo(15, 11),
		gfx.MoveTo(4, 18), gfx.LineTo(4, 13), gfx.LineTo(9, 13),
		gfx.MoveTo(19.5, 10.5), gfx.CubicTo(17.8, 5.8, 11.4, 4.2, 7.2, 7.2), gfx.LineTo(4.8, 9.5),
		gfx.MoveTo(4.5, 13.5), gfx.CubicTo(6.2, 18.2, 12.6, 19.8, 16.8, 16.8), gfx.LineTo(19.2, 14.5),
	}}
	printIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(7, 9), gfx.LineTo(7, 4), gfx.LineTo(17, 4), gfx.LineTo(17, 9),
		gfx.MoveTo(7, 17), gfx.LineTo(4, 17), gfx.LineTo(4, 10), gfx.LineTo(20, 10), gfx.LineTo(20, 17), gfx.LineTo(17, 17),
		gfx.MoveTo(7, 14), gfx.LineTo(17, 14), gfx.LineTo(17, 20), gfx.LineTo(7, 20), gfx.ClosePath(),
	}}
	trashIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 7), gfx.LineTo(20, 7),
		gfx.MoveTo(9, 7), gfx.LineTo(10, 4), gfx.LineTo(14, 4), gfx.LineTo(15, 7),
		gfx.MoveTo(6, 7), gfx.LineTo(7, 20), gfx.LineTo(17, 20), gfx.LineTo(18, 7),
		gfx.MoveTo(10, 11), gfx.LineTo(10, 16), gfx.MoveTo(14, 11), gfx.LineTo(14, 16),
	}}
	externalIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(14, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 10),
		gfx.MoveTo(11, 13), gfx.LineTo(20, 4),
		gfx.MoveTo(18, 14), gfx.LineTo(18, 19), gfx.LineTo(5, 19), gfx.LineTo(5, 6), gfx.LineTo(10, 6),
	}}
	exitIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(10, 4), gfx.LineTo(5, 4), gfx.LineTo(5, 20), gfx.LineTo(10, 20),
		gfx.MoveTo(15, 8), gfx.LineTo(19, 12), gfx.LineTo(15, 16),
		gfx.MoveTo(9, 12), gfx.LineTo(19, 12),
	}}
	replaceIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 8), gfx.LineTo(18, 8), gfx.MoveTo(15, 5), gfx.LineTo(18, 8), gfx.LineTo(15, 11),
		gfx.MoveTo(20, 16), gfx.LineTo(6, 16), gfx.MoveTo(9, 13), gfx.LineTo(6, 16), gfx.LineTo(9, 19),
	}}
	gotoIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 4), gfx.LineTo(18, 10), gfx.LineTo(12, 16),
		gfx.MoveTo(4, 18), gfx.LineTo(4, 10), gfx.LineTo(18, 10),
	}}
	bookmarkIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(7, 4), gfx.LineTo(17, 4), gfx.LineTo(17, 20), gfx.LineTo(12, 16), gfx.LineTo(7, 20), gfx.ClosePath(),
	}}
	historyIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(4, 11), gfx.LineTo(9, 11),
		gfx.MoveTo(4.5, 10.5), gfx.CubicTo(6.2, 5.8, 12.6, 4.2, 16.8, 7.2), gfx.CubicTo(21, 10.2, 20.5, 16.8, 16, 19),
		gfx.CubicTo(12.2, 20.8, 7.6, 19.6, 5.5, 16),
		gfx.MoveTo(12, 8), gfx.LineTo(12, 12.5), gfx.LineTo(15, 14.5),
	}}
	codeIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(9, 7), gfx.LineTo(4, 12), gfx.LineTo(9, 17),
		gfx.MoveTo(15, 7), gfx.LineTo(20, 12), gfx.LineTo(15, 17),
	}}
	diffIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 5), gfx.LineTo(11, 5), gfx.LineTo(11, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(13, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(13, 19), gfx.ClosePath(),
		gfx.MoveTo(6.5, 12), gfx.LineTo(8.5, 12), gfx.MoveTo(15.5, 12), gfx.LineTo(17.5, 12), gfx.MoveTo(16.5, 11), gfx.LineTo(16.5, 13),
	}}
	terminalIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(5, 8), gfx.LineTo(10, 12), gfx.LineTo(5, 16),
		gfx.MoveTo(12, 16), gfx.LineTo(19, 16),
	}}
	zoomInIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(17, 10.5), gfx.CubicTo(17, 15.83, 5, 15.83, 5, 10.5), gfx.CubicTo(5, 5.17, 17, 5.17, 17, 10.5), gfx.ClosePath(),
		gfx.MoveTo(15.2, 14.7), gfx.LineTo(20, 19.5),
		gfx.MoveTo(8.5, 10.5), gfx.LineTo(13.5, 10.5), gfx.MoveTo(11, 8), gfx.LineTo(11, 13),
	}}
	zoomOutIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(17, 10.5), gfx.CubicTo(17, 15.83, 5, 15.83, 5, 10.5), gfx.CubicTo(5, 5.17, 17, 5.17, 17, 10.5), gfx.ClosePath(),
		gfx.MoveTo(15.2, 14.7), gfx.LineTo(20, 19.5),
		gfx.MoveTo(8.5, 10.5), gfx.LineTo(13.5, 10.5),
	}}
	fullscreenIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 9), gfx.LineTo(4, 4), gfx.LineTo(9, 4),
		gfx.MoveTo(15, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 9),
		gfx.MoveTo(4, 15), gfx.LineTo(4, 20), gfx.LineTo(9, 20),
		gfx.MoveTo(15, 20), gfx.LineTo(20, 20), gfx.LineTo(20, 15),
	}}
	eyeIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(2.5, 12), gfx.CubicTo(5.5, 6.5, 18.5, 6.5, 21.5, 12), gfx.CubicTo(18.5, 17.5, 5.5, 17.5, 2.5, 12), gfx.ClosePath(),
		gfx.MoveTo(14.5, 12), gfx.CubicTo(14.5, 15.33, 9.5, 15.33, 9.5, 12), gfx.CubicTo(9.5, 8.67, 14.5, 8.67, 14.5, 12), gfx.ClosePath(),
	}}
	keyboardIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 6), gfx.LineTo(21, 6), gfx.LineTo(21, 18), gfx.LineTo(3, 18), gfx.ClosePath(),
		gfx.MoveTo(6.5, 10), gfx.LineTo(8, 10), gfx.MoveTo(11, 10), gfx.LineTo(13, 10), gfx.MoveTo(16, 10), gfx.LineTo(17.5, 10),
		gfx.MoveTo(7.5, 14), gfx.LineTo(16.5, 14),
	}}
	paletteBrushIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(18.5, 4.5), gfx.LineTo(19.5, 5.5), gfx.LineTo(10.5, 14.5), gfx.LineTo(9.5, 13.5), gfx.ClosePath(),
		gfx.MoveTo(9.5, 13.5), gfx.CubicTo(6.5, 14, 5, 16.5, 4.5, 19.5), gfx.CubicTo(7.5, 19, 10, 17.5, 10.5, 14.5),
	}}
	playIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(7, 5), gfx.LineTo(19, 12), gfx.LineTo(7, 19), gfx.ClosePath(),
	}}
	recordIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(19, 12), gfx.CubicTo(19, 21.33, 5, 21.33, 5, 12), gfx.CubicTo(5, 2.67, 19, 2.67, 19, 12), gfx.ClosePath(),
		gfx.MoveTo(14, 12), gfx.CubicTo(14, 14.67, 10, 14.67, 10, 12), gfx.CubicTo(10, 9.33, 14, 9.33, 14, 12), gfx.ClosePath(),
	}}
	stopIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(6, 6), gfx.LineTo(18, 6), gfx.LineTo(18, 18), gfx.LineTo(6, 18), gfx.ClosePath(),
	}}
	hashIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(5, 9), gfx.LineTo(19, 9), gfx.MoveTo(5, 15), gfx.LineTo(19, 15),
		gfx.MoveTo(10, 4), gfx.LineTo(8, 20), gfx.MoveTo(16, 4), gfx.LineTo(14, 20),
	}}
	sortIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 7), gfx.LineTo(20, 7),
		gfx.MoveTo(4, 12), gfx.LineTo(15, 12),
		gfx.MoveTo(4, 17), gfx.LineTo(10, 17),
	}}
	infoIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(20, 12), gfx.CubicTo(20, 22.67, 4, 22.67, 4, 12), gfx.CubicTo(4, 1.33, 20, 1.33, 20, 12), gfx.ClosePath(),
		gfx.MoveTo(12, 11), gfx.LineTo(12, 16.5),
		gfx.MoveTo(12, 7.5), gfx.LineTo(12, 8),
	}}
	windowIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
		gfx.MoveTo(3, 9.5), gfx.LineTo(21, 9.5),
	}}
	sparklesIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 3), gfx.LineTo(13.8, 9.2), gfx.LineTo(20, 11), gfx.LineTo(13.8, 12.8),
		gfx.LineTo(12, 19), gfx.LineTo(10.2, 12.8), gfx.LineTo(4, 11), gfx.LineTo(10.2, 9.2), gfx.ClosePath(),
	}}
	duplicateIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(8, 8), gfx.LineTo(19, 8), gfx.LineTo(19, 19), gfx.LineTo(8, 19), gfx.ClosePath(),
		gfx.MoveTo(5, 15), gfx.LineTo(5, 5), gfx.LineTo(15, 5),
	}}
	selectAllIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 7), gfx.LineTo(4, 4), gfx.LineTo(7, 4),
		gfx.MoveTo(17, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 7),
		gfx.MoveTo(4, 17), gfx.LineTo(4, 20), gfx.LineTo(7, 20),
		gfx.MoveTo(17, 20), gfx.LineTo(20, 20), gfx.LineTo(20, 17),
		gfx.MoveTo(8, 9), gfx.LineTo(16, 9), gfx.MoveTo(8, 12), gfx.LineTo(16, 12), gfx.MoveTo(8, 15), gfx.LineTo(13, 15),
	}}
	lockIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(6, 11), gfx.LineTo(18, 11), gfx.LineTo(18, 20), gfx.LineTo(6, 20), gfx.ClosePath(),
		gfx.MoveTo(9, 11), gfx.LineTo(9, 7.5), gfx.CubicTo(9, 3.8, 15, 3.8, 15, 7.5), gfx.LineTo(15, 11),
	}}
	tableGridIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
		gfx.MoveTo(3, 10), gfx.LineTo(21, 10), gfx.MoveTo(3, 14.5), gfx.LineTo(21, 14.5),
		gfx.MoveTo(9, 5), gfx.LineTo(9, 19), gfx.MoveTo(15, 5), gfx.LineTo(15, 19),
	}}
	puzzleGridIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 4), gfx.LineTo(10.5, 4), gfx.LineTo(10.5, 10.5), gfx.LineTo(4, 10.5), gfx.ClosePath(),
		gfx.MoveTo(13.5, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 10.5), gfx.LineTo(13.5, 10.5), gfx.ClosePath(),
		gfx.MoveTo(4, 13.5), gfx.LineTo(10.5, 13.5), gfx.LineTo(10.5, 20), gfx.LineTo(4, 20), gfx.ClosePath(),
		gfx.MoveTo(16.75, 13.5), gfx.LineTo(16.75, 20), gfx.MoveTo(13.5, 16.75), gfx.LineTo(20, 16.75),
	}}
	bookGuideIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 6.5), gfx.CubicTo(10, 5, 6.5, 5, 4, 6), gfx.LineTo(4, 18.5), gfx.CubicTo(6.5, 17.5, 10, 17.5, 12, 19),
		gfx.MoveTo(12, 6.5), gfx.CubicTo(14, 5, 17.5, 5, 20, 6), gfx.LineTo(20, 18.5), gfx.CubicTo(17.5, 17.5, 14, 17.5, 12, 19),
		gfx.MoveTo(12, 6.5), gfx.LineTo(12, 19),
	}}
	hamburgerMenuIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 7), gfx.LineTo(20, 7),
		gfx.MoveTo(4, 12), gfx.LineTo(20, 12),
		gfx.MoveTo(4, 17), gfx.LineTo(20, 17),
	}}
	editPencilIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(16.5, 3.5), gfx.LineTo(20.5, 7.5), gfx.LineTo(8, 20), gfx.LineTo(4, 20), gfx.LineTo(4, 16), gfx.ClosePath(),
		gfx.MoveTo(13.5, 6.5), gfx.LineTo(17.5, 10.5),
	}}
	chatBubbleIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 5.5), gfx.LineTo(20, 5.5), gfx.LineTo(20, 15.5), gfx.LineTo(9.5, 15.5), gfx.LineTo(5, 19.5), gfx.LineTo(5, 15.5), gfx.LineTo(4, 15.5), gfx.ClosePath(),
		gfx.MoveTo(8, 10.5), gfx.LineTo(16, 10.5),
	}}
)

func menuCommandIcon(command string) (gfx.Icon, bool) {
	switch command {
	case "New":
		return newIcon, true
	case "Open...", "Recent Files", "Sessions":
		return openIcon, true
	case "Save", "Save As...", "Save a Copy As...", "Save All", "Save Current Recorded Macro...":
		return saveIcon, true
	case "Close":
		return closeIcon, true
	case "Reload from Disk", checkUpdatesCommand:
		return refreshIcon, true
	case localHistoryCommand, closedDraftsCommand, timeSliceCommand:
		return historyIcon, true
	case "Rename...", quickNotesCommand:
		return fileIcon, true
	case "Open Folder as Workspace...", "Open Containing Folder", "Folder as Workspace", projectPanelCommand:
		return folderIcon, true
	case "Open in Default Viewer", namedBrowserMenuCommand:
		return externalIcon, true
	case "Move to Recycle Bin", "Delete", "Delete Line", "Clear Macro", "Clear Marks", "Clear Change History", "Clear Style":
		return trashIcon, true
	case "Print...", "Print Now":
		return printIcon, true
	case newWindowCommand, moveTabNewWindowCommand, administratorWindowCommand, "Windows...":
		return windowIcon, true
	case "Exit":
		return exitIcon, true

	case "Undo", "Undo Latest Multi-Select":
		return undoIcon, true
	case "Redo":
		return redoIcon, true
	case "Cut":
		return cutIcon, true
	case "Copy", "Copy to Clipboard", "Copy Styled Text", copyRedactedCommand:
		return copyIcon, true
	case "Paste", pasteSpecialCommand, clipboardRingCommand:
		return pasteIcon, true
	case "Select All", "Column Editor...":
		return selectAllIcon, true
	case "Duplicate Line":
		return duplicateIcon, true
	case readOnlyCurrentCommand, "Read-Only in Notepad++", smartRedactCommand:
		return lockIcon, true
	case formatDocumentCommand:
		return sparklesIcon, true
	case csvTableCommand:
		return tableGridIcon, true
	case encodingToolsMenu:
		return replaceIcon, true
	case "Comment/Uncomment", structuredToolsMenu, snippetsCommand:
		return codeIcon, true
	case textPipelineCommand, runSubmenuCommand:
		return terminalIcon, true
	case mergeLogsCommand:
		return sortIcon, true

	case "Find...", "Find in Files...", filterLinesCommand, extractRegexMatchesCommand, "Incremental Search":
		return searchIcon, true
	case "Replace...", "Replace in Files...":
		return replaceIcon, true
	case "Find Next", "Next Search Result", "Jump Down", "Next Change":
		return downIcon, true
	case "Find Previous", "Previous Search Result", "Jump Up", "Previous Change":
		return upIcon, true
	case "Go to Line...", "Go to Matching Brace":
		return gotoIcon, true
	case "Mark...", "Bookmark":
		return bookmarkIcon, true
	case "Change History":
		return historyIcon, true

	case "Document List", "Document Map", archiveExplorerCommand:
		return sidebarIcon, true
	case logTimelineCommand:
		return historyIcon, true
	case "Function List", outlinePanelCommand, structureOutlineCommand:
		return codeIcon, true
	case stickyScrollCommand:
		return pinIcon, true
	case "Word Wrap":
		return wrapIcon, true
	case "Zoom In":
		return zoomInIcon, true
	case "Zoom Out":
		return zoomOutIcon, true
	case "Split View":
		return splitIcon, true
	case compareMenu, compareClipboardCommand, compareSavedCommand, compareSplitCommand:
		return diffIcon, true
	case "Monitoring (tail -f)", markdownPreviewCommand, markdownPreviewOnlyCommand:
		return eyeIcon, true
	case "Always on Top":
		return pinIcon, true
	case "Toggle Full Screen Mode":
		return fullscreenIcon, true
	case distractionFreeCommand:
		return eyeIcon, true
	case postItCommand:
		return windowIcon, true
	case themeMenuCommand:
		return moonIcon, true
	case hexViewCommand:
		return hashIcon, true

	case batchConvertCommand:
		return replaceIcon, true
	case "Preferences...", "Date Time Format...", settingsSubmenuCommand:
		return settingsIcon, true
	case ecosystemSubmenuCommand, extensionsCommand:
		return puzzleGridIcon, true
	case sharePackCommand:
		return externalIcon, true
	case macroSubmenuCommand:
		return playIcon, true
	case shortcutMapperCommand:
		return keyboardIcon, true
	case styleConfiguratorCommand, highlightTokenAutoCommand:
		return paletteBrushIcon, true
	case extractStyledLinesCommand:
		return searchIcon, true
	case nppImportCommand:
		return openIcon, true
	case hashToolsMenu, "MD5", "SHA-1", "SHA-256", "SHA-512":
		return hashIcon, true

	case "Record Macro":
		return recordIcon, true
	case "Stop Recording":
		return stopIcon, true
	case "Playback Macro", "Run a Macro Multiple Times...", "Playback 5 Times", "Saved Macros":
		return playIcon, true
	case "Run...":
		return terminalIcon, true
	case "Sort By":
		return sortIcon, true
	case aboutHelpCommand:
		return infoIcon, true
	case userGuideHelpCommand:
		return bookGuideIcon, true
	case commandLineHelpCommand:
		return terminalIcon, true
	case debugHelpCommand:
		return codeIcon, true
	case feedbackHelpCommand:
		return chatBubbleIcon, true
	case onboardingCommand:
		return sparklesIcon, true
	case projectPageHelpCommand:
		return externalIcon, true
	case "Select and Find Next":
		return searchIcon, true
	}
	if command == fileReadOnlyLabel() {
		return fileIcon, true
	}
	return gfx.Icon{}, false
}

func topMenuIcon(index int) gfx.Icon {
	switch index {
	case menuIndexFile:
		return folderIcon
	case menuIndexEdit:
		return editPencilIcon
	case menuIndexSelection:
		return selectAllIcon
	case menuIndexSearch:
		return searchIcon
	case menuIndexView:
		return eyeIcon
	case menuIndexTools:
		return terminalIcon
	case menuIndexHelp:
		return bookGuideIcon
	default:
		return codeIcon
	}
}

func isDestructiveMenuCommand(command string) bool {
	switch command {
	case "Move to Recycle Bin", "Delete", "Delete Line", "Clear Macro", "Clear Marks", "Clear Change History", "Exit":
		return true
	}
	return false
}

func menuIconColor(palette *themePalette, command string, hovered, disabled bool) gfx.Color {
	if disabled {
		color := palette.muted
		color.Alpha *= 0.45
		return color
	}
	if hovered {
		if isDestructiveMenuCommand(command) {
			return palette.danger
		}
		return palette.text
	}
	return palette.muted
}
