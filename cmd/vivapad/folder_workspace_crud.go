package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/foldertree"
)

type folderOpMode uint8

const (
	folderOpNone folderOpMode = iota
	folderOpNewFile
	folderOpNewFolder
	folderOpRename
	folderOpDeleteConfirm
)

var (
	folderFilterInputID = tree.ID(page, "folder-filter-input")
	folderFilterClearID = tree.ID(page, "folder-filter-clear")
	folderNewFileBtnID  = tree.ID(page, "folder-new-file")
	folderNewDirBtnID   = tree.ID(page, "folder-new-dir")
	folderRenameBtnID   = tree.ID(page, "folder-rename")
	folderDeleteBtnID   = tree.ID(page, "folder-delete")
	folderCrudInputID   = tree.ID(page, "folder-crud-input")
	folderCrudOkID      = tree.ID(page, "folder-crud-ok")
	folderCrudCancelID  = tree.ID(page, "folder-crud-cancel")
)

type folderWorkspaceOps struct {
	filterQuery  *text.Editor
	filterFocus  bool
	cachedFilter string
	cachedGen    uint64
	cachedRows   []folderRow
	mutationGen  uint64
	mode         folderOpMode
	targetPath   string
	targetIsDir  bool
	targetInfo   os.FileInfo
	nameBuf      *text.Editor
	focusName    bool
	errorMsg     string
}

func (state *model) ensureFolderFilter() *text.Editor {
	if state.folderOps.filterQuery == nil {
		state.folderOps.filterQuery = text.NewEditor("")
	}
	return state.folderOps.filterQuery
}

func (state *model) ensureFolderNameEditor() *text.Editor {
	if state.folderOps.nameBuf == nil {
		state.folderOps.nameBuf = text.NewEditor("")
	}
	return state.folderOps.nameBuf
}

func (state *model) resetFolderNameEditor(initial string) *text.Editor {
	ed := state.ensureFolderNameEditor()
	if n := ed.RuneCount(); n > 0 {
		ed.ReplaceRange(text.Range{Start: 0, End: n}, "")
	}
	if initial != "" {
		ed.Insert(initial)
		ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	}
	return ed
}

func (state *model) invalidateFolderFilterCache() {
	state.folderOps.mutationGen++
	state.folderOps.cachedRows = nil
}

func (state *model) folderFilterText() string {
	if state.folderOps.filterQuery == nil {
		return ""
	}
	return strings.TrimSpace(state.folderOps.filterQuery.String())
}

func validateFolderEntryName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return fmt.Errorf("enter a valid name")
	}
	if strings.ContainsRune(trimmed, 0) || strings.ContainsAny(trimmed, `/\:*?"<>|`) {
		return fmt.Errorf("name contains invalid path characters")
	}
	return nil
}

func (state *model) folderTargetDirectory() string {
	if state.folderSelected != "" {
		if info, err := os.Lstat(state.folderSelected); err == nil {
			if info.IsDir() {
				return state.folderSelected
			}
			return filepath.Dir(state.folderSelected)
		}
	}
	if len(state.folderRoots) > 0 {
		return state.folderRoots[0]
	}
	return ""
}

func (state *model) isWorkspaceRootPath(path string) bool {
	return slices.Contains(state.folderRoots, filepath.Clean(path))
}

func (state *model) folderPathInsideWorkspace(path string) bool {
	for _, root := range state.folderRoots {
		if foldertree.Contains(root, path) {
			return true
		}
	}
	return false
}

func (state *model) startFolderNewFile() {
	dir := state.folderTargetDirectory()
	if dir == "" {
		state.notice = state.tr("Add a folder before creating files", "请先添加工作区文件夹")
		return
	}
	state.folderOps.mode = folderOpNewFile
	state.folderOps.targetPath = dir
	state.folderOps.targetIsDir = true
	state.folderOps.errorMsg = ""
	state.folderOps.focusName = true
	state.resetFolderNameEditor("untitled.txt")
	state.invalidator.Invalidate()
}

func (state *model) startFolderNewFolder() {
	dir := state.folderTargetDirectory()
	if dir == "" {
		state.notice = state.tr("Add a folder before creating subfolders", "请先添加工作区文件夹")
		return
	}
	state.folderOps.mode = folderOpNewFolder
	state.folderOps.targetPath = dir
	state.folderOps.targetIsDir = true
	state.folderOps.errorMsg = ""
	state.folderOps.focusName = true
	state.resetFolderNameEditor("new-folder")
	state.invalidator.Invalidate()
}

func (state *model) startFolderRename() {
	target := state.folderSelected
	if target == "" || state.isWorkspaceRootPath(target) {
		state.notice = state.tr("Select a file or subfolder to rename", "请选择要重命名的文件或子文件夹")
		return
	}
	if state.isPrivateDataPath(target) {
		state.notice = state.tr("Cannot rename internal VivaPad data file", "无法重命名 VivaPad 内部数据文件")
		return
	}
	info, err := os.Lstat(target)
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.folderOps.mode = folderOpRename
	state.folderOps.targetPath = target
	state.folderOps.targetIsDir = info.IsDir()
	state.folderOps.errorMsg = ""
	state.folderOps.focusName = true
	state.resetFolderNameEditor(filepath.Base(target))
	state.invalidator.Invalidate()
}

func (state *model) startFolderDelete() {
	target := state.folderSelected
	if target == "" || state.isWorkspaceRootPath(target) {
		state.notice = state.tr("Select a file or subfolder to delete", "请选择要删除的文件或子文件夹")
		return
	}
	if state.isPrivateDataPath(target) || !state.folderPathInsideWorkspace(target) {
		state.notice = state.tr("Target cannot be deleted from workspace", "该目标受保护或不在工作区内")
		return
	}
	info, err := os.Lstat(target)
	if err != nil {
		state.notice = err.Error()
		return
	}
	state.folderOps.mode = folderOpDeleteConfirm
	state.folderOps.targetPath = target
	state.folderOps.targetIsDir = info.IsDir()
	state.folderOps.targetInfo = info
	state.folderOps.errorMsg = ""
	state.folderOps.focusName = false
	state.invalidator.Invalidate()
}

func (state *model) cancelFolderCrud() {
	state.folderOps.mode = folderOpNone
	state.folderOps.targetPath = ""
	state.folderOps.targetIsDir = false
	state.folderOps.targetInfo = nil
	state.folderOps.errorMsg = ""
	state.folderOps.focusName = false
	state.invalidator.Invalidate()
}

func (state *model) confirmFolderCrud() bool {
	mode := state.folderOps.mode
	if mode == folderOpNone {
		return false
	}
	target := state.folderOps.targetPath

	if mode == folderOpDeleteConfirm {
		if target == "" || state.isWorkspaceRootPath(target) || state.isPrivateDataPath(target) || !state.folderPathInsideWorkspace(target) {
			state.folderOps.errorMsg = state.tr("Refused to delete protected target", "拒绝删除受保护路径")
			return false
		}
		info, err := os.Lstat(target)
		if err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		if state.folderOps.targetInfo != nil && (!os.SameFile(state.folderOps.targetInfo, info) || info.IsDir() != state.folderOps.targetIsDir) {
			state.folderOps.errorMsg = state.tr("Target changed on disk; cancel and select again", "目标在磁盘上已变化，请取消后重新选择")
			return false
		}
		if info.IsDir() {
			canonTarget := target
			if resolved, err := filepath.EvalSymlinks(target); err == nil {
				canonTarget = resolved
			}
			var toClose []*document.Document
			for _, doc := range state.space.Documents {
				if doc != nil && doc.Path != "" && foldertree.Contains(canonTarget, doc.Path) {
					if doc.Dirty() {
						state.folderOps.errorMsg = state.tr("Save modified files inside folder before deleting", "请先保存该目录内已修改的文件")
						return false
					}
					toClose = append(toClose, doc)
				}
			}
			if err := os.RemoveAll(target); err != nil {
				state.folderOps.errorMsg = err.Error()
				return false
			}
			for _, doc := range toClose {
				if idx := state.documentIndex(doc); idx >= 0 {
					_ = state.space.Close(idx, true)
					state.releaseDocument(doc)
					state.rebindClosedDocument(doc)
				}
			}
		} else {
			for i, doc := range state.space.Documents {
				if doc != nil && doc.Path == target && doc.Dirty() {
					state.folderOps.errorMsg = state.tr("Save or discard edits before deleting file", "请先保存或放弃文件修改后再删除")
					return false
				} else if doc != nil && doc.Path == target {
					_ = state.space.Close(i, true)
					state.releaseDocument(doc)
					break
				}
			}
			if err := state.trashPath(target); err != nil {
				state.folderOps.errorMsg = err.Error()
				return false
			}
		}
		state.folderSelected = filepath.Dir(target)
		state.cancelFolderCrud()
		state.refreshFolderTree()
		state.notice = state.tr("Deleted ", "已删除 ") + filepath.Base(target)
		return true
	}

	rawName := ""
	if state.folderOps.nameBuf != nil {
		rawName = strings.TrimSpace(state.folderOps.nameBuf.String())
	}
	if err := validateFolderEntryName(rawName); err != nil {
		state.folderOps.errorMsg = state.tr("Invalid name", "名称包含非法字符或为空")
		return false
	}

	switch mode {
	case folderOpNewFile:
		if err := foldertree.CheckCanonicalPath(target); err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		dst := filepath.Join(target, rawName)
		if _, err := os.Lstat(dst); err == nil {
			state.folderOps.errorMsg = state.tr("File already exists", "同名文件已存在")
			return false
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		_ = f.Close()
		state.setFolderExpanded(target, true)
		state.refreshFolderTree()
		state.folderSelected = dst
		state.folderFocusPath = dst
		if err := state.openIntoWorkspace(func() error { return state.space.Open(dst) }); err == nil {
			state.showInActivePane(state.space.Current())
			state.rememberRecent(state.space.Current())
		}
		state.cancelFolderCrud()
		state.notice = state.tr("Created ", "已新建文件 ") + rawName
		return true

	case folderOpNewFolder:
		if err := foldertree.CheckCanonicalPath(target); err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		dst := filepath.Join(target, rawName)
		if _, err := os.Lstat(dst); err == nil {
			state.folderOps.errorMsg = state.tr("Folder already exists", "同名目录已存在")
			return false
		}
		if err := os.Mkdir(dst, 0755); err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		state.setFolderExpanded(target, true)
		state.setFolderExpanded(dst, true)
		state.refreshFolderTree()
		state.folderSelected = dst
		state.folderFocusPath = dst
		state.cancelFolderCrud()
		state.notice = state.tr("Created folder ", "已新建文件夹 ") + rawName
		return true

	case folderOpRename:
		parent := filepath.Dir(target)
		if err := foldertree.CheckCanonicalPath(parent); err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		dst := filepath.Join(parent, rawName)
		if dst == target {
			state.cancelFolderCrud()
			return true
		}
		if _, err := os.Lstat(dst); err == nil {
			state.folderOps.errorMsg = state.tr("Target name already exists", "目标名称已存在")
			return false
		}
		if err := os.Rename(target, dst); err != nil {
			state.folderOps.errorMsg = err.Error()
			return false
		}
		for _, doc := range state.space.Documents {
			if doc == nil || doc.Path == "" {
				continue
			}
			if doc.Path == target {
				doc.Path = dst
				doc.Name = filepath.Base(dst)
				state.configureCode(doc)
				state.stopMonitorAfterPathChange(doc)
			} else if state.folderOps.targetIsDir {
				if rel, err := filepath.Rel(target, doc.Path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					doc.Path = filepath.Join(dst, rel)
					state.stopMonitorAfterPathChange(doc)
				}
			}
		}
		if state.folderOps.targetIsDir && state.folderExpanded[target] {
			delete(state.folderExpanded, target)
			state.folderExpanded[dst] = true
		}
		state.refreshFolderTree()
		state.folderSelected = dst
		state.folderFocusPath = dst
		state.cancelFolderCrud()
		state.notice = state.tr("Renamed to ", "已重命名为 ") + rawName
		return true
	}
	return false
}

func (state *model) filteredFolderRows() []folderRow {
	q := strings.ToLower(state.folderFilterText())
	if q == "" {
		return state.folderRows()
	}
	if state.folderOps.cachedRows != nil && state.folderOps.cachedFilter == q && state.folderOps.cachedGen == state.folderOps.mutationGen {
		return state.folderOps.cachedRows
	}
	var out []folderRow
	visited := 0
	const maxVisited = 2000

	var collect func(dir string, depth int) []folderRow
	collect = func(dir string, depth int) []folderRow {
		if visited >= maxVisited {
			return nil
		}
		children, err := foldertree.Children(dir)
		if err != nil {
			return nil
		}
		var matched []folderRow
		for _, child := range children {
			if visited >= maxVisited {
				break
			}
			visited++
			if child.Name == ".git" || child.Name == "node_modules" || child.Name == ".DS_Store" {
				continue
			}
			nameMatch := strings.Contains(strings.ToLower(child.Name), q)
			if child.Directory {
				sub := collect(child.Path, depth+1)
				if nameMatch || len(sub) > 0 {
					matched = append(matched, folderRow{path: child.Path, name: child.Name, depth: depth, directory: true})
					matched = append(matched, sub...)
				}
			} else if nameMatch {
				matched = append(matched, folderRow{path: child.Path, name: child.Name, depth: depth, directory: false})
			}
		}
		return matched
	}

	for _, root := range state.folderRoots {
		rootName := filepath.Base(root)
		sub := collect(root, 1)
		if len(sub) > 0 || strings.Contains(strings.ToLower(rootName), q) {
			out = append(out, folderRow{path: root, name: rootName, depth: 0, directory: true})
			out = append(out, sub...)
		}
	}
	state.folderOps.cachedFilter = q
	state.folderOps.cachedGen = state.folderOps.mutationGen
	state.folderOps.cachedRows = out
	return out
}

func (state *model) paintFolderToolbarAndFilter(canvas *gfx.Canvas, area gfx.Rect) float32 {
	if len(state.folderRoots) == 0 || area.Height < 64 {
		return 0
	}
	palette := state.palette()
	surface := state.settingsColors()

	// Row 1: Action bar (New File, New Folder, Rename, Delete) + live filter input.
	actionY := area.Y + 4
	btnSize := float32(20)
	canModifyTarget := state.folderSelected != "" && !state.isWorkspaceRootPath(state.folderSelected) && !state.isPrivateDataPath(state.folderSelected)
	actions := []struct {
		id       gfx.ID
		icon     gfx.Icon
		label    string
		disabled bool
		run      func()
	}{
		{folderNewFileBtnID, newIcon, state.tr("New File", "新建文件"), false, state.startFolderNewFile},
		{folderNewDirBtnID, folderIcon, state.tr("New Folder", "新建文件夹"), false, state.startFolderNewFolder},
		{folderRenameBtnID, replaceIcon, state.tr("Rename", "重命名"), !canModifyTarget, state.startFolderRename},
		{folderDeleteBtnID, trashIcon, state.tr("Delete", "删除"), !canModifyTarget, state.startFolderDelete},
		{folderRevealActiveID, searchIcon, state.tr("Reveal Active File", "定位当前文件"), state.space.Current() == nil || state.space.Current().Path == "", func() { state.folderRevealActiveFile() }},
		{folderCollapseAllID, collapseAllIcon, state.tr("Collapse All Folders", "折叠全部文件夹"), len(state.folderExpanded) == 0, state.folderCollapseAll},
	}
	bx := area.X + 6
	for _, act := range actions {
		btnRect := gfx.Rect{X: bx, Y: actionY + 2, Width: btnSize, Height: btnSize}
		if !act.disabled && canvas.Hovered() == act.id {
			canvas.Rounded(btnRect, 4, palette.hover)
		}
		ink := palette.muted
		if act.disabled {
			ink.Alpha = 0.32
		}
		canvas.DrawIcon(act.icon, btnRect.Inset(gfx.All(3)), ink)
		canvas.HitWithOptions(act.id, btnRect, act.label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: act.disabled, SkipFocus: true})
		if !act.disabled && canvas.Clicked(act.id) {
			act.run()
		}
		bx += btnSize + 3
	}

	// Filter input on second row.
	filterY := area.Y + 29
	filterW := max(60, area.Width-12)
	filterEd := state.ensureFolderFilter()
	hasFilter := filterEd.String() != ""
	inputW := filterW
	if hasFilter {
		inputW = max(40, filterW-22)
	}
	theme := state.uiTheme()
	theme.Metrics.ControlHeight, theme.Metrics.FontSizeM, theme.Metrics.RadiusControl = 24, 11, 5
	theme.Border, theme.Ring = palette.border, palette.accent
	components.PaintInput(canvas, theme, gfx.Rect{X: area.X + 6, Y: filterY, Width: inputW, Height: 24}, components.InputSnapshot{
		ID:              folderFilterInputID,
		Label:           state.tr("Filter workspace files", "过滤工作区文件"),
		Placeholder:     state.tr("Filter files...", "按文件名过滤..."),
		Value:           filterEd.String(),
		PlatformEditing: canvas.Focused() == folderFilterInputID,
	})
	if state.folderOps.filterFocus {
		canvas.RequestFocus(folderFilterInputID)
		state.folderOps.filterFocus = false
	}
	if hasFilter {
		clearRect := gfx.Rect{X: area.X + 6 + inputW + 2, Y: filterY + 2, Width: 20, Height: 20}
		if canvas.Hovered() == folderFilterClearID {
			canvas.Rounded(clearRect, 4, palette.hover)
		}
		canvas.DrawIcon(closeIcon, clearRect.Inset(gfx.All(4)), palette.muted)
		if hitButton(canvas, folderFilterClearID, clearRect, state.tr("Clear filter", "清除过滤")) {
			if n := filterEd.RuneCount(); n > 0 {
				filterEd.ReplaceRange(text.Range{Start: 0, End: n}, "")
			}
			state.invalidateFolderFilterCache()
		}
	}

	consumed := float32(58)

	// Optional inline CRUD bar when a file/folder operation is active.
	if state.folderOps.mode != folderOpNone {
		crudTop := area.Y + consumed
		crudH := float32(54)
		if state.folderOps.errorMsg != "" {
			crudH += 16
		}
		box := gfx.Rect{X: area.X + 6, Y: crudTop, Width: max(80, area.Width-12), Height: crudH}
		canvas.RoundedBorder(box, 6, 1, surface.accentBorder, palette.popup)

		var promptTitle string
		switch state.folderOps.mode {
		case folderOpNewFile:
			promptTitle = state.tr("New file in ", "新建文件于 ") + filepath.Base(state.folderOps.targetPath)
		case folderOpNewFolder:
			promptTitle = state.tr("New folder in ", "新建目录于 ") + filepath.Base(state.folderOps.targetPath)
		case folderOpRename:
			promptTitle = state.tr("Rename ", "重命名 ") + filepath.Base(state.folderOps.targetPath)
		case folderOpDeleteConfirm:
			promptTitle = state.tr("Delete ", "删除 ") + filepath.Base(state.folderOps.targetPath) + "?"
		}
		smallLabel(canvas, canvas.FitLine(promptTitle, 10.5, gfx.WeightSemibold, box.Width-12), gfx.Rect{X: box.X + 6, Y: box.Y + 4, Width: box.Width - 12, Height: 16}, palette.text, 10.5)

		rowY := box.Y + 22
		okRect := gfx.Rect{X: box.X + box.Width - 46, Y: rowY + 1, Width: 20, Height: 22}
		cancelRect := gfx.Rect{X: box.X + box.Width - 24, Y: rowY + 1, Width: 20, Height: 22}
		if state.folderOps.mode != folderOpDeleteConfirm {
			nameEd := state.ensureFolderNameEditor()
			nameRect := gfx.Rect{X: box.X + 6, Y: rowY, Width: max(40, box.Width-56), Height: 24}
			components.PaintInput(canvas, theme, nameRect, components.InputSnapshot{
				ID:              folderCrudInputID,
				Label:           promptTitle,
				Value:           nameEd.String(),
				PlatformEditing: canvas.Focused() == folderCrudInputID,
			})
			if state.folderOps.focusName {
				canvas.RequestFocus(folderCrudInputID)
				state.folderOps.focusName = false
			}
		} else {
			smallLabel(canvas, state.tr("Confirm removal", "确认移除此项目"), gfx.Rect{X: box.X + 6, Y: rowY + 3, Width: max(40, box.Width-56), Height: 18}, palette.muted, 10)
		}

		canvas.RoundedBorder(okRect, 4, 1, surface.accentBorder, surface.accentSoft)
		canvas.DrawIcon(checkIcon, okRect.Inset(gfx.All(4)), surface.accent)
		if hitButton(canvas, folderCrudOkID, okRect, state.tr("Confirm", "确认")) {
			state.confirmFolderCrud()
		}
		canvas.RoundedBorder(cancelRect, 4, 1, palette.border, palette.toolbar)
		canvas.DrawIcon(closeIcon, cancelRect.Inset(gfx.All(4)), palette.muted)
		if hitButton(canvas, folderCrudCancelID, cancelRect, state.tr("Cancel", "取消")) {
			state.cancelFolderCrud()
		}

		if state.folderOps.errorMsg != "" {
			smallLabel(canvas, canvas.FitLine(state.folderOps.errorMsg, 10, gfx.WeightRegular, box.Width-12), gfx.Rect{X: box.X + 6, Y: rowY + 28, Width: box.Width - 12, Height: 14}, gfx.RGB(215, 70, 70), 10)
		}
		consumed += crudH + 4
	}

	canvas.Fill(gfx.Rect{X: area.X, Y: area.Y + consumed - 1, Width: area.Width, Height: 1}, palette.border)
	return consumed
}

func (state *model) handleFolderCrudKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target == folderFilterInputID {
		if event.Key == gfx.KeyEscape {
			if event.Release {
				return gfx.EventResult{Handled: true}, true
			}
			if ed := state.folderOps.filterQuery; ed != nil && ed.String() != "" {
				if n := ed.RuneCount(); n > 0 {
					ed.ReplaceRange(text.Range{Start: 0, End: n}, "")
				}
				state.invalidateFolderFilterCache()
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}, true
		}
		return gfx.EventResult{}, false
	}
	if state.folderOps.mode != folderOpNone && (event.Target == folderCrudInputID || state.folderOps.mode == folderOpDeleteConfirm) {
		switch event.Key {
		case gfx.KeyEscape:
			if event.Release {
				return gfx.EventResult{Handled: true}, true
			}
			state.cancelFolderCrud()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEnter:
			if event.Release {
				return gfx.EventResult{Handled: true}, true
			}
			state.confirmFolderCrud()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	return gfx.EventResult{}, false
}
