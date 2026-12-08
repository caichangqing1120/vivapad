package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"vivapad/internal/foldertree"
	"vivapad/internal/session"
)

type folderRow struct {
	path      string
	name      string
	depth     int
	directory bool
}

func (state *model) folderPanelWidth(width float32) float32 {
	if state.leftDockCount() == 0 {
		return 0
	}
	if state.leftDockCustomWidth > 0 {
		return max(0, min(max(150, state.leftDockCustomWidth), width-180, 420))
	}
	return max(0, min(250, max(140, width*0.27), width-180))
}

func (state *model) addFolderRoot(path string) error {
	root, err := foldertree.CanonicalRoot(path)
	if err != nil {
		return err
	}
	for _, existing := range state.folderRoots {
		if foldertree.Contains(existing, root) {
			current := existing
			relative, _ := filepath.Rel(existing, root)
			for _, part := range strings.Split(relative, string(filepath.Separator)) {
				state.setFolderExpanded(current, true)
				if part != "." {
					current = filepath.Join(current, part)
				}
			}
			state.folderSelected, state.folderVisible = root, true
			return nil
		}
		if foldertree.Contains(root, existing) {
			return fmt.Errorf("remove the nested root before adding %s", root)
		}
	}
	if len(state.folderRoots) >= 64 {
		return fmt.Errorf("too many folder roots")
	}
	state.folderRoots = append(state.folderRoots, root)
	state.folderRowsSnapshot = nil
	state.folderSelected, state.folderVisible = root, true
	return nil
}

func (state *model) chooseFolderRoot() {
	if state.nativePickerActive {
		return
	}
	defer state.requestNativeChooserFocus()
	path, err := state.openDirectoryNative(app.OpenDirectoryOptions{Title: state.tr("Open Folder as Workspace", "打开文件夹作为工作区")})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err == nil && path == "" {
		return
	}
	if err == nil {
		err = state.addFolderRoot(path)
	}
	if err != nil {
		state.notice = "Folder unavailable: " + err.Error()
	}
}

func (state *model) addCurrentDocumentFolder() {
	path := state.space.Current().Path
	if path == "" {
		state.notice = "Save the document before adding its folder"
		return
	}
	if err := state.addFolderRoot(filepath.Dir(path)); err != nil {
		state.notice = "Folder unavailable: " + err.Error()
	}
}

func (state *model) restoreFolderWorkspace(stored session.State) {
	notice := state.notice
	var missing string
	for _, root := range stored.FolderRoots {
		err := foldertree.CheckCanonicalPath(root)
		if err == nil {
			err = state.addFolderRoot(root)
		}
		if err != nil {
			missing = "Folder unavailable: " + err.Error()
		}
	}
	state.folderVisible = stored.FolderVisible
	state.notice = notice
	if missing != "" {
		state.notice = missing
	}
}

func (state *model) setFolderExpanded(path string, expanded bool) {
	if state.folderExpanded[path] != expanded {
		state.folderExpanded[path] = expanded
		state.folderRowsSnapshot = nil
	}
}

func (state *model) folderRows() []folderRow {
	if state.folderRowsSnapshot != nil {
		return state.folderRowsSnapshot
	}
	var rows []folderRow
	cacheable := true
	var appendChildren func(string, int)
	appendChildren = func(path string, depth int) {
		if !state.folderExpanded[path] {
			return
		}
		children, ok := state.folderCache[path]
		if !ok || state.folderWatching[path] == nil && !state.folderWatchUnavailable {
			if err := foldertree.CheckCanonicalPath(path); err != nil {
				cacheable = false
				state.stopFolderBranch(path)
				state.notice = "Folder unavailable: " + err.Error()
				return
			}
		}
		state.ensureFolderWatch(path)
		if state.folderWatching[path] == nil {
			cacheable = false
		}
		if !ok {
			var err error
			children, err = foldertree.Children(path)
			if err != nil {
				cacheable = false
				state.notice = "Folder unavailable: " + err.Error()
				return
			}
			state.folderCache[path] = children
		}
		for _, child := range children {
			rows = append(rows, folderRow{path: child.Path, name: child.Name, depth: depth, directory: child.Directory})
			if child.Directory {
				appendChildren(child.Path, depth+1)
			}
		}
	}
	for _, root := range state.folderRoots {
		rows = append(rows, folderRow{path: root, name: filepath.Base(root), directory: true})
		appendChildren(root, 1)
	}
	if cacheable {
		state.folderRowsSnapshot = rows
	}
	return rows
}

func (state *model) activateFolderRow(row folderRow) bool {
	state.folderSelected = row.path
	if row.directory {
		state.setFolderExpanded(row.path, !state.folderExpanded[row.path])
		if !state.folderExpanded[row.path] {
			state.stopFolderBranch(row.path)
		}
		return false
	}
	err := foldertree.CheckCanonicalPath(row.path)
	if err == nil {
		err = state.openIntoWorkspace(func() error {
			return state.openPathOrCompressed(row.path, state.space.Open)
		})
	}
	if err != nil {
		state.notice = "Cannot open " + row.name + ": " + err.Error()
		return false
	}
	state.showInActivePane(state.space.Current())
	state.rememberRecent(state.space.Current())
	return true
}

func (state *model) refreshFolderTree() {
	// An expanded path may now refer to a different directory.
	state.stopFolderWatching()
	state.folderWatchUnavailable = false
	state.invalidateFolderFilterCache()
	state.notice = "Folder tree refreshed"
}
