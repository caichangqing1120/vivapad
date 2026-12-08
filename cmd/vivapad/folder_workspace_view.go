package main

import (
	"path/filepath"
	"slices"

	"github.com/vivaui/viva/gfx"
)

type folderRowHit struct {
	path      string
	directory bool
	id        gfx.ID
}

func (state *model) folderHitsFor(rows []folderRow) []folderRowHit {
	hits := state.folderRowHits
	if slices.EqualFunc(hits, rows, func(hit folderRowHit, row folderRow) bool {
		return hit.path == row.path && hit.directory == row.directory
	}) {
		return hits
	}
	// Preserve the identity of visible rows that moved during a refresh.
	previous := make(map[string]folderRowHit, len(hits))
	for _, hit := range hits {
		previous[hit.path] = hit
	}
	if len(hits) > len(rows) {
		clear(hits[len(rows):])
	}
	hits = slices.Grow(hits, max(0, len(rows)-len(hits)))[:len(rows)]
	for index, row := range rows {
		hit, ok := previous[row.path]
		if !ok || hit.directory != row.directory {
			// A click in flight must not carry over to a new occupant of this slot.
			hit = folderRowHit{path: row.path, directory: row.directory, id: folderRowScope.At(state.folderNextRowID)}
			state.folderNextRowID = (state.folderNextRowID + 1) & ((1 << 31) - 1)
		}
		hits[index] = hit
	}
	state.folderRowHits = hits
	return hits
}

func (state *model) folderFocusAfterRefresh(rows []folderRow, focused gfx.ID) string {
	if focused.Scope() != folderRowScope {
		return ""
	}
	index := slices.IndexFunc(state.folderRowHits, func(hit folderRowHit) bool { return hit.id == focused })
	if index < 0 {
		return ""
	}
	hit := state.folderRowHits[index]
	if slices.ContainsFunc(rows, func(row folderRow) bool { return row.path == hit.path && row.directory == hit.directory }) {
		return hit.path
	}
	for path := hit.path; ; {
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}
		if slices.ContainsFunc(rows, func(row folderRow) bool { return row.path == parent && row.directory }) {
			return parent
		}
		path = parent
	}
}

func (state *model) paintFolderPanel(canvas *gfx.Canvas, bounds gfx.Rect) {
	palette := state.palette()
	canvas.Fill(bounds, palette.dock)
	canvas.Fill(gfx.Rect{X: bounds.Width - 1, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
	canvas.Fill(gfx.Rect{Y: bounds.Y + 33, Width: bounds.Width, Height: 1}, palette.border)
	title := state.tr("Folder as Workspace", "文件夹工作区")
	if bounds.Width < 210 {
		title = state.tr("Workspace", "工作区")
	}
	state.interfaceLabel(canvas, title, gfx.Rect{X: 8, Y: bounds.Y + 5, Width: bounds.Width - 77, Height: 23}, palette.text, 11)
	for _, button := range []struct {
		id    gfx.ID
		icon  gfx.Icon
		label string
		x     float32
	}{
		{folderAddID, newIcon, state.tr("Add folder", "添加文件夹"), bounds.Width - 69},
		{folderRefreshID, redoIcon, state.tr("Refresh folders", "刷新文件夹"), bounds.Width - 47},
		{folderCloseID, closeIcon, state.tr("Close Folder as Workspace", "关闭文件夹工作区"), bounds.Width - 25},
	} {
		buttonBounds := gfx.Rect{X: button.x, Y: bounds.Y + 7, Width: 20, Height: 20}
		if canvas.Hovered() == button.id {
			canvas.Rounded(buttonBounds, 5, palette.hover)
		}
		canvas.DrawIcon(button.icon, buttonBounds.Inset(gfx.All(3)), palette.muted)
		if hitButton(canvas, button.id, buttonBounds, button.label) {
			switch button.id {
			case folderAddID:
				canvas.AfterPaint(state.chooseFolderRoot)
			case folderRefreshID:
				state.refreshFolderTree()
			case folderCloseID:
				state.closeLeftDock("workspace")
				return
			}
		}
	}
	extraH := state.paintFolderToolbarAndFilter(canvas, gfx.Rect{Y: bounds.Y + 34, Width: bounds.Width - 1, Height: max(0, bounds.Height-34)})
	rowArea := gfx.Rect{Y: bounds.Y + 34 + extraH, Width: bounds.Width - 1, Height: max(0, bounds.Height-34-extraH)}
	canvas.HitWithOptions(folderPanelID, rowArea, "Folder as Workspace", gfx.HitOptions{Role: gfx.RoleGroup})
	rows := state.filteredFolderRows()
	visible := max(1, int(rowArea.Height/22))
	focusPath := state.folderFocusPath
	state.folderFocusPath = ""
	if state.folderWatchRefreshPending {
		state.folderWatchRefreshPending = false
		if focusPath == "" {
			focusPath = state.folderFocusAfterRefresh(rows, canvas.Focused())
			if focusPath != "" {
				state.folderSelected = focusPath
			}
		}
	}
	if focusPath != "" {
		if index := slices.IndexFunc(rows, func(row folderRow) bool { return row.path == focusPath }); index >= 0 {
			state.folderOffset = min(max(state.folderOffset, index-visible+1), index)
		}
	}
	state.folderOffset = min(max(0, state.folderOffset), max(0, len(rows)-visible))
	visibleRows := rows[state.folderOffset:min(len(rows), state.folderOffset+visible)]
	hits := state.folderHitsFor(visibleRows)
	canvas.Clip(rowArea)
	var chosen *folderRow
	for index, row := range visibleRows {
		id := hits[index].id
		item := gfx.Rect{X: 4, Y: rowArea.Y + float32(index)*22, Width: rowArea.Width - 7, Height: 22}
		if row.path == state.folderSelected {
			canvas.Rounded(item, 5, palette.selectedRow)
			canvas.Rounded(gfx.Rect{X: item.X + 2, Y: item.Y + 4, Width: 2, Height: item.Height - 8}, 1, palette.accent)
		} else if canvas.Hovered() == id {
			canvas.Rounded(item, 5, palette.hover)
		}
		indent := min(float32(row.depth*13), bounds.Width-64)
		icon := fileIcon
		if row.directory {
			icon = rightIcon
			if state.folderExpanded[row.path] {
				icon = downIcon
			}
		}
		canvas.DrawIcon(icon, gfx.Rect{X: 7 + indent, Y: item.Y + 4, Width: 14, Height: 14}, palette.muted)
		textX := 26 + indent
		state.interfaceLabel(canvas, row.name, gfx.Rect{X: textX, Y: item.Y, Width: max(20, item.Width-textX-4), Height: 22}, palette.text, 11)
		roleLabel := "Open " + row.name
		if row.directory {
			roleLabel = "Toggle folder " + row.name
		}
		canvas.HitWithOptions(id, item, roleLabel, gfx.HitOptions{Role: gfx.RoleButton})
		if row.path == focusPath {
			canvas.RequestFocus(id)
		}
		if canvas.Clicked(id) {
			chosen = &row
		}
	}
	canvas.Unclip()
	if chosen != nil && state.activateFolderRow(*chosen) {
		state.focusEditorOnTabClick(canvas)
	}
}
