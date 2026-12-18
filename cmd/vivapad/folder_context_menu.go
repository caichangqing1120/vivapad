package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/external"
	"vivapad/internal/foldertree"
)

var (
	folderContextScope     = tree.ID(page, "folder-context-menu")
	folderContextDismissID = tree.ID(page, "folder-context-dismiss")
	folderContextItems     = tree.Sub(page, tree.Name("folder-context-items"))
	folderRevealActiveID   = tree.ID(page, "folder-reveal-active")
	folderCollapseAllID    = tree.ID(page, "folder-collapse-all")
)

type folderContextMenu struct {
	state     components.ContextMenuState
	point     gfx.Point
	path      string
	directory bool
}

func (state *model) folderHitForTarget(target gfx.ID) (folderRowHit, bool) {
	if target.Scope() != folderRowScope {
		return folderRowHit{}, false
	}
	for _, hit := range state.folderRowHits {
		if hit.id == target {
			return hit, true
		}
	}
	return folderRowHit{}, false
}

func (state *model) openFolderContextMenu(event gfx.PointerEvent, hit folderRowHit) gfx.EventResult {
	state.closeAllMenus()
	state.wordCompletion = nil
	state.editorContext.state = state.editorContext.state.Close()
	state.tabContext.state = state.tabContext.state.Close()
	state.folderSelected = hit.path
	state.folderContext = folderContextMenu{
		state:     components.ContextMenuState(false).Open(),
		point:     gfx.Point{X: event.X, Y: event.Y},
		path:      hit.path,
		directory: hit.directory,
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: event.Target}
}

func (state *model) removeFolderRoot(root string) {
	clean := filepath.Clean(root)
	idx := slices.Index(state.folderRoots, clean)
	if idx < 0 {
		return
	}
	state.stopFolderBranch(clean)
	state.folderRoots = slices.Delete(state.folderRoots, idx, idx+1)
	state.folderRowsSnapshot = nil
	state.invalidateFolderFilterCache()
	if state.folderSelected == clean || foldertree.Contains(clean, state.folderSelected) {
		state.folderSelected = ""
	}
	state.notice = state.tr("Removed folder from workspace: ", "已从工作区移除文件夹：") + filepath.Base(clean)
	state.invalidator.Invalidate()
}

func (state *model) folderCollapseAll() {
	if len(state.folderExpanded) == 0 {
		return
	}
	clear(state.folderExpanded)
	state.stopFolderWatching()
	state.folderRowsSnapshot = nil
	state.invalidateFolderFilterCache()
	state.folderOffset = 0
	state.invalidator.Invalidate()
}

func (state *model) folderRevealActiveFile() bool {
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	if doc == nil || doc.Path == "" {
		state.notice = state.tr("Active tab is not saved on disk", "当前标签页尚未保存到磁盘")
		state.showToast(state.notice)
		return false
	}
	target, err := foldertree.CanonicalRoot(doc.Path)
	if err != nil {
		target = filepath.Clean(doc.Path)
	}
	matchedRoot := ""
	for _, root := range state.folderRoots {
		if foldertree.Contains(root, target) {
			matchedRoot = root
			break
		}
	}
	if matchedRoot == "" {
		state.notice = state.tr("Active file is outside workspace folders", "当前文件不在已打开的工作区目录中")
		state.showToast(state.notice)
		return false
	}
	// Expand all ancestor directories from matchedRoot down to filepath.Dir(target).
	cur := matchedRoot
	state.setFolderExpanded(cur, true)
	rel, err := filepath.Rel(matchedRoot, filepath.Dir(target))
	if err == nil && rel != "." && rel != "" {
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "" || part == "." {
				continue
			}
			cur = filepath.Join(cur, part)
			state.setFolderExpanded(cur, true)
		}
	}
	state.folderSelected = target
	state.folderFocusPath = target
	state.invalidateFolderFilterCache()
	state.invalidator.Invalidate()
	return true
}

func (state *model) folderRelativePath(target string) string {
	for _, root := range state.folderRoots {
		if foldertree.Contains(root, target) {
			if rel, err := filepath.Rel(root, target); err == nil && rel != "" {
				return filepath.ToSlash(rel)
			}
		}
	}
	return filepath.Base(target)
}

func (state *model) openFolderFileInSplit(path string) {
	if err := foldertree.CheckCanonicalPath(path); err != nil {
		state.notice = err.Error()
		return
	}
	prevSplit := state.splitEnabled
	prevPane := state.activePane
	prevDocs := state.paneDocs
	targetPane := 1 - state.activePane
	if !state.splitEnabled {
		state.splitEnabled = true
		state.paneDocs[0] = state.space.Current()
		targetPane = 1
	}
	state.activatePane(targetPane)
	if err := state.openIntoWorkspace(func() error {
		return state.openPathOrCompressed(path, state.space.Open)
	}); err != nil {
		state.splitEnabled = prevSplit
		state.paneDocs = prevDocs
		state.activatePane(prevPane)
		state.notice = state.tr("Cannot open ", "无法打开：") + filepath.Base(path) + ": " + err.Error()
		state.invalidator.Invalidate()
		return
	}
	opened := state.space.Current()
	state.paneDocs[targetPane] = opened
	state.showInActivePane(opened)
	state.rememberRecent(opened)
	state.invalidator.Invalidate()
}

func (state *model) paintFolderContextMenu(canvas *gfx.Canvas, size gfx.Size) {
	ctx := &state.folderContext
	if !ctx.state.IsOpen() {
		return
	}
	if ctx.path == "" || !state.folderVisible || state.editorDialogOpen() {
		ctx.state = ctx.state.Close()
		return
	}
	isRoot := state.isWorkspaceRootPath(ctx.path)
	canModify := !isRoot && !state.isPrivateDataPath(ctx.path) && state.folderPathInsideWorkspace(ctx.path)
	searchDir := ctx.path
	if !ctx.directory {
		searchDir = filepath.Dir(ctx.path)
	}

	itemCount := 10
	if isRoot {
		itemCount = 11
	}
	const chromePad = float32(26)
	rowHeight := float32(25)
	if maxH := max(180, size.Height-16); float32(itemCount)*rowHeight+chromePad > maxH {
		rowHeight = max(20, (maxH-chromePad)/float32(itemCount))
	}
	menuWidth := min(float32(250), max(188, size.Width-16))
	menuHeight := float32(itemCount)*rowHeight + chromePad
	menu := components.BeginContextMenu(canvas, state.uiTheme(), gfx.Rect{
		X: ctx.point.X, Y: ctx.point.Y,
		Width: menuWidth, Height: menuHeight,
	}, components.ContextMenuOptions{
		Layer: 8, Scope: folderContextScope, DismissID: folderContextDismissID,
		Viewport: gfx.Rect{Width: size.Width, Height: size.Height}, RowHeight: rowHeight,
	})

	findInFolderID := folderContextItems.At(0)
	openSplitID := folderContextItems.At(1)
	copyPathID := folderContextItems.At(2)
	copyRelID := folderContextItems.At(3)
	revealOSID := folderContextItems.At(4)
	newFileID := folderContextItems.At(5)
	newDirID := folderContextItems.At(6)
	renameID := folderContextItems.At(7)
	deleteID := folderContextItems.At(8)
	removeRootID := folderContextItems.At(9)

	menu.AddItem(components.ContextMenuItem{
		ID:    findInFolderID,
		Label: state.tr("Find in Folder…", "在此文件夹中查找…"),
		Icon:  searchIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       openSplitID,
		Label:    state.tr("Open in Split View", "在分屏中打开"),
		Icon:     splitIcon,
		Disabled: ctx.directory,
	})
	menu.AddSeparator()
	menu.AddItem(components.ContextMenuItem{
		ID:    copyPathID,
		Label: state.tr("Copy Full Path", "复制完整路径"),
		Icon:  copyIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    copyRelID,
		Label: state.tr("Copy Relative Path", "复制相对路径"),
		Icon:  fileIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    revealOSID,
		Label: state.tabContextRevealLabel(),
		Icon:  folderIcon,
	})
	menu.AddSeparator()
	menu.AddItem(components.ContextMenuItem{
		ID:    newFileID,
		Label: state.tr("New File…", "新建文件…"),
		Icon:  newIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:    newDirID,
		Label: state.tr("New Folder…", "新建文件夹…"),
		Icon:  folderIcon,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       renameID,
		Label:    state.tr("Rename…", "重命名…"),
		Icon:     replaceIcon,
		Disabled: !canModify,
	})
	menu.AddItem(components.ContextMenuItem{
		ID:       deleteID,
		Label:    state.tr("Delete…", "删除…"),
		Icon:     trashIcon,
		Disabled: !canModify,
	})
	if isRoot {
		menu.AddItem(components.ContextMenuItem{
			ID:    removeRootID,
			Label: state.tr("Remove from Workspace", "从工作区移除此根目录"),
			Icon:  closeIcon,
		})
	}
	menu.End()

	switch {
	case canvas.Clicked(findInFolderID):
		ctx.state = ctx.state.Dismiss()
		state.command("Find in Files...")
		setSearchFieldText(state.filesRoot, searchDir)
		state.invalidator.Invalidate()
	case !ctx.directory && canvas.Clicked(openSplitID):
		target := ctx.path
		ctx.state = ctx.state.Dismiss()
		state.openFolderFileInSplit(target)
	case canvas.Clicked(copyPathID):
		target := ctx.path
		ctx.state = ctx.state.Dismiss()
		if err := app.SetClipboardText(target); err == nil {
			msg := state.tr("Copied path", "已复制完整路径")
			state.notice = msg
			state.showToast(msg)
		}
	case canvas.Clicked(copyRelID):
		rel := state.folderRelativePath(ctx.path)
		ctx.state = ctx.state.Dismiss()
		if err := app.SetClipboardText(rel); err == nil {
			msg := state.tr("Copied relative path: ", "已复制相对路径：") + rel
			state.notice = msg
			state.showToast(msg)
		}
	case canvas.Clicked(revealOSID):
		target := ctx.path
		isDir := ctx.directory
		ctx.state = ctx.state.Dismiss()
		if isDir {
			if err := external.OpenFolder(target); err != nil {
				state.notice = err.Error()
			}
		} else if state.revealPath == nil {
			state.notice = state.tr("Containing folder is unavailable", "无法在系统中显示目录")
		} else if err := state.revealPath(target); err != nil {
			state.notice = err.Error()
		}
	case canvas.Clicked(newFileID):
		state.folderSelected = ctx.path
		ctx.state = ctx.state.Dismiss()
		state.startFolderNewFile()
	case canvas.Clicked(newDirID):
		state.folderSelected = ctx.path
		ctx.state = ctx.state.Dismiss()
		state.startFolderNewFolder()
	case canModify && canvas.Clicked(renameID):
		state.folderSelected = ctx.path
		ctx.state = ctx.state.Dismiss()
		state.startFolderRename()
	case canModify && canvas.Clicked(deleteID):
		state.folderSelected = ctx.path
		ctx.state = ctx.state.Dismiss()
		state.startFolderDelete()
	case isRoot && canvas.Clicked(removeRootID):
		target := ctx.path
		ctx.state = ctx.state.Dismiss()
		state.removeFolderRoot(target)
	case canvas.Clicked(folderContextDismissID):
		ctx.state = ctx.state.Dismiss()
	}
}

func folderRowFileIconAndTint(row folderRow, expanded bool, palette *themePalette) (gfx.Icon, gfx.Color) {
	if row.directory {
		if expanded {
			return downIcon, palette.accent
		}
		return rightIcon, palette.muted
	}
	ext := strings.ToLower(filepath.Ext(row.name))
	switch ext {
	case ".json", ".json5", ".yaml", ".yml", ".xml", ".toml":
		return outlineTreeIcon, palette.accent
	case ".csv", ".tsv", ".ndjson", ".jsonl":
		return csvTableIcon, palette.changeSaved
	case ".md", ".markdown":
		return eyeIcon, palette.pin
	case ".log", ".out", ".err":
		return searchIcon, palette.warning
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".java", ".rs", ".c", ".h", ".cpp", ".hpp", ".cs", ".rb", ".php", ".sh", ".sql":
		return codeIcon, palette.toolbarInk
	default:
		return fileIcon, palette.muted
	}
}
