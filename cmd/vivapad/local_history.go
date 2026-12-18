package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/compare"
	"vivapad/internal/document"
	"vivapad/internal/localhistory"
	"vivapad/internal/syntax"
)

const localHistoryCommand = "Local History..."

var (
	localHistoryPanelID       = tree.ID(page, "local-history-panel")
	localHistoryListID        = tree.ID(page, "local-history-list")
	localHistoryPreviewID     = tree.ID(page, "local-history-preview")
	localHistoryCompareID     = tree.ID(page, "local-history-compare")
	localHistoryRestoreID     = tree.ID(page, "local-history-restore")
	localHistoryCloseID       = tree.ID(page, "local-history-close")
	localHistoryHeaderCloseID = tree.ID(page, "local-history-header-close")
	localHistoryRowScope      = tree.Sub(page, tree.Name("local-history-rows"))
)

type localHistoryUIState struct {
	open           bool
	doc            *document.Document
	entries        []localhistory.Entry
	selected       int
	offset         int
	visible        int
	preview        string
	previewEntryID string
	previewErr     string
	previewOffset  int
	previewVisible int
	diffRows       []historyDiffRow
	diffRemoved    int
	diffAdded      int
	diffRev        uint64
	diffSelected   int
	diffComputed   bool
}

func (state *model) ensureLocalHistoryStore() *localhistory.Store {
	if state.localHistoryStore != nil {
		return state.localHistoryStore
	}
	if state.sessionPath != "" {
		state.localHistoryStore = localhistory.NewStore(filepath.Join(filepath.Dir(state.sessionPath), "history"))
	} else if state.preferencesPath != "" {
		state.localHistoryStore = localhistory.NewStore(filepath.Join(filepath.Dir(state.preferencesPath), "history"))
	}
	return state.localHistoryStore
}

func (state *model) recordLocalHistory(doc *document.Document, reason string) {
	if doc == nil || doc.Path == "" || doc.LargeFile() != nil || doc.Editor == nil {
		return
	}
	store := state.ensureLocalHistoryStore()
	if store == nil {
		return
	}
	_, _, _ = store.Record(doc.Path, []byte(doc.Editor.String()), reason)
}

func (state *model) openLocalHistoryDialog() {
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	if doc == nil || doc.Path == "" {
		state.notice = state.tr("Save the file first to browse Local History", "请先保存文件后再查看本地历史记录")
		return
	}
	store := state.ensureLocalHistoryStore()
	if store == nil {
		state.notice = state.tr("Local History storage is unavailable", "本地历史存储不可用")
		return
	}
	entries, err := store.List(doc.Path)
	if err != nil {
		state.notice = err.Error()
		return
	}
	ui := &localHistoryUIState{
		open:     true,
		doc:      doc,
		entries:  entries,
		selected: -1,
	}
	if len(entries) > 0 {
		ui.selected = 0
		if raw, err := store.Read(doc.Path, entries[0].ID); err == nil {
			ui.preview = string(raw)
			ui.previewEntryID = entries[0].ID
			ui.previewErr = ""
		} else {
			ui.preview = ""
			ui.previewEntryID = ""
			ui.previewErr = err.Error()
		}
	}
	state.localHistoryUI = ui
	state.invalidator.Invalidate()
}

func (state *model) closeLocalHistoryDialog() {
	if state.localHistoryUI != nil {
		state.localHistoryUI.open = false
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) selectLocalHistoryEntry(idx int) {
	ui := state.localHistoryUI
	if ui == nil || idx < 0 || idx >= len(ui.entries) {
		return
	}
	ui.selected = idx
	ui.previewOffset = 0
	ui.diffComputed = false
	if idx < ui.offset {
		ui.offset = idx
	} else if ui.visible > 0 && idx >= ui.offset+ui.visible {
		ui.offset = idx - ui.visible + 1
	}
	ui.preview = ""
	ui.previewEntryID = ""
	ui.previewErr = ""
	store := state.ensureLocalHistoryStore()
	if store != nil && ui.doc != nil {
		if raw, err := store.Read(ui.doc.Path, ui.entries[idx].ID); err == nil {
			ui.preview = string(raw)
			ui.previewEntryID = ui.entries[idx].ID
		} else {
			ui.previewErr = err.Error()
		}
	}
}

func (state *model) compareSelectedLocalHistory() {
	ui := state.localHistoryUI
	if ui == nil || ui.selected < 0 || ui.selected >= len(ui.entries) || ui.doc == nil {
		return
	}
	entry := ui.entries[ui.selected]
	if ui.previewErr != "" || ui.previewEntryID != entry.ID {
		state.notice = state.tr("Snapshot unavailable: ", "快照读取失败：") + ui.previewErr
		return
	}
	doc := ui.doc
	previewText := strings.ReplaceAll(strings.ReplaceAll(ui.preview, "\r\n", "\n"), "\r", "\n")
	state.closeLocalHistoryDialog()
	if !canCompareDocument(doc) {
		state.notice = "Compare is unavailable for large documents"
		return
	}
	tsLabel := entry.Timestamp.Local().Format("01-02 15:04:05")
	view := &compareView{
		owner:         state,
		current:       -1,
		wasSplit:      state.splitEnabled,
		positionDirty: true,
		saved:         true,
		savedPane:     1 - state.activePane,
		historyLabel:  state.tr("History ", "历史快照 ") + tsLabel,
	}
	view.docs[1-view.savedPane] = doc
	view.values[view.savedPane] = previewText
	view.rawValues[view.savedPane] = previewText
	if idx := state.documentIndex(doc); idx >= 0 {
		state.space.Select(idx)
	}
	if view.refresh() {
		state.comparison = view
		state.notice = view.status()
	} else {
		state.notice = "Compare is unavailable for large documents"
	}
	state.invalidator.Invalidate()
}

func (state *model) handleLocalHistoryKey(event gfx.KeyEvent) gfx.EventResult {
	ui := state.localHistoryUI
	if ui == nil || !ui.open {
		return gfx.EventResult{Handled: true}
	}
	if event.Key == gfx.KeyTab {
		return gfx.EventResult{}
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	switch event.Key {
	case gfx.KeyEscape:
		state.closeLocalHistoryDialog()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	case gfx.KeyUp, gfx.KeyDown:
		if len(ui.entries) > 0 {
			step := 1
			if event.Key == gfx.KeyUp {
				step = -1
			}
			next := (ui.selected + step + len(ui.entries)) % len(ui.entries)
			state.selectLocalHistoryEntry(next)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEnter:
		if ui.selected >= 0 && ui.selected < len(ui.entries) {
			state.compareSelectedLocalHistory()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) paintLocalHistoryDialog(canvas *gfx.Canvas, size gfx.Size) {
	ui := state.localHistoryUI
	if ui == nil || !ui.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	title := state.tr("Local History", "本地历史记录")
	if ui.doc != nil {
		title += " — " + ui.doc.Name
	}
	width, height := min(float32(780), max(0, size.Width-28)), min(float32(520), max(0, size.Height-36))
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       localHistoryPanelID,
		EscapeID:      localHistoryCloseID,
		HeaderCloseID: localHistoryHeaderCloseID,
		BackdropLabel: state.tr("Local History", "本地历史记录"),
		Title:         title,
		Width:         width,
		Height:        height,
		TrapFocus:     true,
		OnClose:       state.closeLocalHistoryDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	width, height = shell.Width, shell.Height

	bodyTop := y + 48
	bodyH := max(80, height-104)
	listW := min(float32(250), max(160, width*0.33))
	listBox := gfx.Rect{X: x + 16, Y: bodyTop, Width: listW, Height: bodyH}
	previewBox := gfx.Rect{X: listBox.X + listW + 12, Y: bodyTop, Width: max(80, width-32-listW-12), Height: bodyH}

	canvas.RoundedBorder(listBox, 9, 1, surface.border, surface.card)
	canvas.RoundedBorder(previewBox, 9, 1, surface.border, palette.editorBackground)
	canvas.HitWithOptions(localHistoryListID, listBox, state.tr("Snapshots", "历史快照"), gfx.HitOptions{Role: gfx.RoleGroup})

	if len(ui.entries) == 0 {
		state.interfaceLabel(canvas, state.tr("No snapshots recorded yet", "暂无历史快照记录"), listBox.Inset(gfx.All(14)), palette.muted, 11.5)
	} else {
		rowH := float32(42)
		ui.visible = max(1, int((listBox.Height-8)/rowH))
		ui.offset = min(ui.offset, max(0, len(ui.entries)-ui.visible))
		canvas.Clip(listBox.Inset(gfx.All(4)))
		for i := 0; i < ui.visible && ui.offset+i < len(ui.entries); i++ {
			idx := ui.offset + i
			entry := ui.entries[idx]
			id := localHistoryRowScope.At(idx)
			row := gfx.Rect{X: listBox.X + 4, Y: listBox.Y + 4 + float32(i)*rowH, Width: listBox.Width - 8, Height: rowH - 2}
			if idx == ui.selected {
				canvas.Rounded(row, 6, surface.navActive)
			} else if canvas.Hovered() == id {
				canvas.Rounded(row, 6, surface.navHover)
			}
			ts := entry.Timestamp.Local().Format("01-02 15:04:05")
			reason := state.localHistoryReasonLabel(entry.Reason)
			state.settingsLabel(canvas, ts, gfx.Rect{X: row.X + 10, Y: row.Y + 4, Width: row.Width - 20, Height: 17}, palette.text, 12, gfx.WeightMedium)
			meta := fmt.Sprintf("%s · %d 行 · %d B", reason, entry.Lines, entry.Bytes)
			if !state.chineseUI {
				meta = fmt.Sprintf("%s · %dL · %d B", reason, entry.Lines, entry.Bytes)
			}
			state.interfaceLabel(canvas, meta, gfx.Rect{X: row.X + 10, Y: row.Y + 21, Width: row.Width - 20, Height: 15}, palette.muted, 10)
			canvas.HitWithOptions(id, row, ts, gfx.HitOptions{Role: gfx.RoleButton, Selected: idx == ui.selected})
			if canvas.Clicked(id) {
				state.selectLocalHistoryEntry(idx)
			}
		}
		canvas.Unclip()
	}

	if ui.selected >= 0 && ui.selected < len(ui.entries) {
		curRev := uint64(0)
		if ui.doc != nil && ui.doc.Editor != nil {
			curRev = ui.doc.Editor.TrackEdits()
		}
		if !ui.diffComputed || ui.diffSelected != ui.selected || ui.diffRev != curRev {
			curNorm := ""
			if ui.doc != nil && ui.doc.Editor != nil {
				curNorm = strings.ReplaceAll(state.cachedDocText(ui.doc), "\r\n", "\n")
			}
			snapNorm := strings.ReplaceAll(ui.preview, "\r\n", "\n")
			ui.diffRows, ui.diffRemoved, ui.diffAdded = buildLocalHistoryDiffRows(snapNorm, curNorm)
			ui.diffRev = curRev
			ui.diffSelected = ui.selected
			ui.diffComputed = true
		}
		diffRows, removedCount, addedCount := ui.diffRows, ui.diffRemoved, ui.diffAdded

		headH := float32(25)
		canvas.Clip(previewBox.Inset(gfx.All(1)))
		canvas.Fill(gfx.Rect{X: previewBox.X + 1, Y: previewBox.Y + 1, Width: previewBox.Width - 2, Height: headH}, surface.tile)
		canvas.Fill(gfx.Rect{X: previewBox.X + 1, Y: previewBox.Y + headH, Width: previewBox.Width - 2, Height: 1}, surface.border)
		summary := state.tr("Identical to current buffer", "与当前编辑器内容一致")
		summaryColor := palette.muted
		if removedCount > 0 || addedCount > 0 {
			summary = fmt.Sprintf(state.tr("Snapshot vs Current  ·  -%d snapshot / +%d current", "历史快照对比当前文档  ·  -%d 快照行 / +%d 当前行"), removedCount, addedCount)
			summaryColor = surface.accent
		}
		state.interfaceLabel(canvas, summary, gfx.Rect{X: previewBox.X + 10, Y: previewBox.Y + 4, Width: previewBox.Width - 20, Height: 18}, summaryColor, 10.5)
		canvas.Unclip()

		contentArea := gfx.Rect{X: previewBox.X + 2, Y: previewBox.Y + headH + 2, Width: previewBox.Width - 4, Height: max(20, previewBox.Height-headH-4)}
		canvas.HitWithOptions(localHistoryPreviewID, contentArea, state.tr("Snapshot diff preview", "快照差异预览"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
		canvas.Clip(contentArea)
		lineH := float32(17)
		ui.previewVisible = max(1, int((contentArea.Height-8)/lineH))
		ui.previewOffset = min(max(0, ui.previewOffset), max(0, len(diffRows)-ui.previewVisible))
		for i := 0; i < ui.previewVisible && ui.previewOffset+i < len(diffRows); i++ {
			dr := diffRows[ui.previewOffset+i]
			rowRect := gfx.Rect{X: contentArea.X + 2, Y: contentArea.Y + 4 + float32(i)*lineH, Width: contentArea.Width - 4, Height: lineH}
			fg := palette.editorForeground
			marker := " "
			switch dr.kind {
			case -1:
				canvas.Fill(rowRect, gfx.RGBA(239, 68, 68, 0.13))
				fg = palette.danger
				marker = "-"
			case 1:
				canvas.Fill(rowRect, gfx.RGBA(34, 197, 94, 0.13))
				if state.renderTheme == syntax.ClassicLight {
					fg = gfx.RGB24(0x15803d)
				} else {
					fg = gfx.RGB24(0x4ade80)
				}
				marker = "+"
			}
			gutterRect := gfx.Rect{X: rowRect.X + 6, Y: rowRect.Y, Width: 36, Height: lineH}
			canvas.Label(dr.lineNo, gutterRect, gfx.TextStyle{Size: 10, Color: palette.muted, Mono: true})
			codeRect := gfx.Rect{X: rowRect.X + 44, Y: rowRect.Y, Width: max(20, rowRect.Width-50), Height: lineH}
			canvas.Label(canvas.FitLine(marker+" "+dr.text, 11, gfx.WeightRegular, codeRect.Width), codeRect, gfx.TextStyle{Size: 11, Color: fg, Mono: true})
		}
		canvas.Unclip()
	}

	// Footer actions
	footerY := y + height - 46
	canvas.Fill(gfx.Rect{X: x + 1, Y: footerY, Width: width - 2, Height: 1}, surface.border)
	previewReady := ui.selected >= 0 && ui.selected < len(ui.entries) && ui.previewErr == "" && ui.previewEntryID == ui.entries[ui.selected].ID
	canAct := previewReady && ui.doc != nil && ui.doc.LargeFile() == nil && !state.isReadOnly(ui.doc)

	rx := x + width - 16
	closeLabel := state.tr("Close", "关闭")
	closeW := state.settingsButtonWidth(canvas, closeLabel)
	closeBtn := gfx.Rect{X: rx - closeW, Y: footerY + 9, Width: closeW, Height: 28}
	rx = closeBtn.X - 8

	restoreLabel := state.tr("Restore Version", "恢复此版本")
	restoreW := state.settingsButtonWidth(canvas, restoreLabel)
	restoreBtn := gfx.Rect{X: rx - restoreW, Y: footerY + 9, Width: restoreW, Height: 28}
	rx = restoreBtn.X - 8

	compareLabel := state.tr("Compare with Current", "与当前版本对比")
	compareW := state.settingsButtonWidth(canvas, compareLabel)
	compareBtn := gfx.Rect{X: rx - compareW, Y: footerY + 9, Width: compareW, Height: 28}

	if state.paintDialogButton(canvas, localHistoryCompareID, compareBtn, compareLabel, true, !previewReady || ui.doc == nil) {
		state.compareSelectedLocalHistory()
	}
	if state.paintDialogButton(canvas, localHistoryRestoreID, restoreBtn, restoreLabel, false, !canAct) {
		state.recordLocalHistory(ui.doc, "restore")
		if err := replaceDocumentText(ui.doc, ui.preview); err != nil {
			state.notice = err.Error()
		} else {
			state.notice = state.tr("Restored snapshot to active document", "已恢复所选历史快照（支持 Ctrl/Cmd+Z 撤销）")
		}
		state.showToast(state.notice)
		state.closeLocalHistoryDialog()
	}
	if state.paintDialogButton(canvas, localHistoryCloseID, closeBtn, closeLabel, false, false) {
		state.closeLocalHistoryDialog()
	}
}

func replaceDocumentText(doc *document.Document, next string) error {
	if doc == nil || doc.Editor == nil {
		return nil
	}
	cur := doc.Editor.String()
	if cur == next {
		return nil
	}
	batch, err := doc.PrepareTargetEdits([]document.ReplacementEdit{{Start: 0, End: len(cur), Text: next}})
	if err != nil {
		return err
	}
	return batch.Apply()
}

func (state *model) localHistoryReasonLabel(reason string) string {
	if !state.chineseUI {
		return reason
	}
	switch reason {
	case "save":
		return "保存"
	case "format":
		return "格式化"
	case "restore":
		return "恢复前备份"
	default:
		return reason
	}
}

type historyDiffRow struct {
	lineNo string
	text   string
	kind   int // -1 snapshot-only, 0 unchanged, +1 current-only
}

func buildLocalHistoryDiffRows(snapshotText, currentText string) ([]historyDiffRow, int, int) {
	leftLines := strings.Split(snapshotText, "\n")
	rightLines := strings.Split(currentText, "\n")
	diff := compare.DiffLines(snapshotText, currentText)
	if len(diff.Hunks) == 0 {
		rows := make([]historyDiffRow, 0, len(leftLines))
		for i, line := range leftLines {
			rows = append(rows, historyDiffRow{lineNo: fmt.Sprintf("%4d", i+1), text: line, kind: 0})
		}
		return rows, 0, 0
	}
	rows := make([]historyDiffRow, 0, len(leftLines)+len(rightLines))
	removed, added := 0, 0
	lPos := 0
	for idx, h := range diff.Hunks {
		ctxStart := max(lPos, h.LeftStart-2)
		if ctxStart > lPos && len(rows) > 0 {
			rows = append(rows, historyDiffRow{lineNo: " ...", text: "···", kind: 0})
		}
		for i := ctxStart; i < h.LeftStart && i < len(leftLines); i++ {
			rows = append(rows, historyDiffRow{lineNo: fmt.Sprintf("%4d", i+1), text: leftLines[i], kind: 0})
		}
		for i := h.LeftStart; i < h.LeftEnd && i < len(leftLines); i++ {
			rows = append(rows, historyDiffRow{lineNo: fmt.Sprintf("%4d", i+1), text: leftLines[i], kind: -1})
			removed++
		}
		for j := h.RightStart; j < h.RightEnd && j < len(rightLines); j++ {
			rows = append(rows, historyDiffRow{lineNo: fmt.Sprintf("%4d", j+1), text: rightLines[j], kind: 1})
			added++
		}
		lPos = h.LeftEnd
		nextLimit := len(leftLines)
		if idx+1 < len(diff.Hunks) {
			nextLimit = min(nextLimit, diff.Hunks[idx+1].LeftStart)
		}
		afterEnd := min(nextLimit, lPos+2)
		for i := lPos; i < afterEnd; i++ {
			rows = append(rows, historyDiffRow{lineNo: fmt.Sprintf("%4d", i+1), text: leftLines[i], kind: 0})
		}
		lPos = afterEnd
	}
	return rows, removed, added
}
