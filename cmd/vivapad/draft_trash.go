package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/document"
	"vivapad/internal/drafttrash"
)

const closedDraftsCommand = "Closed Drafts..."

var (
	draftTrashPanelID       = tree.ID(page, "draft-trash-panel")
	draftTrashHeaderCloseID = tree.ID(page, "draft-trash-header-close")
	draftTrashCloseID       = tree.ID(page, "draft-trash-close")
	draftTrashRestoreID     = tree.ID(page, "draft-trash-restore")
	draftTrashDeleteID      = tree.ID(page, "draft-trash-delete")
	draftTrashClearID       = tree.ID(page, "draft-trash-clear")
	draftTrashFilterID      = tree.ID(page, "draft-trash-filter")
	draftTrashListID        = tree.ID(page, "draft-trash-list")
	draftTrashPreviewID     = tree.ID(page, "draft-trash-preview")
	draftTrashRowScope      = tree.Sub(page, tree.Name("draft-trash-rows"))
	recentDraftTrashID      = tree.ID(page, "recent-draft-trash")
	emptyLaunchDraftTrashID = tree.ID(page, "empty-launch-draft-trash")
)

type scratchTitleCacheEntry struct {
	revision uint64
	title    string
}

type draftTrashUIState struct {
	open            bool
	entries         []drafttrash.Entry
	searchIndex     []string
	entriesGen      uint64
	cachedFilterGen uint64
	cachedFilterQ   string
	hasFilterCache  bool
	filter          *text.Editor
	filtered        []int
	selected        int
	offset          int
	visible         int
	previewOffset   int
	previewVisible  int
	previewTotal    int
	clearConfirm    bool
	focusPend       bool
	message         string
}

func (ui *draftTrashUIState) setEntries(entries []drafttrash.Entry) {
	ui.entries = entries
	ui.searchIndex = nil
	ui.entriesGen++
	ui.hasFilterCache = false
}

func (state *model) nowTime() time.Time {
	if state.clock != nil {
		return state.clock()
	}
	return time.Now()
}

func (state *model) ensureDraftTrash() *drafttrash.Store {
	if state.draftTrashStore == nil || state.draftTrashStore.Path() != state.draftTrashPath {
		store, err := drafttrash.NewStore(state.draftTrashPath)
		if err != nil && state.notice == "" {
			state.notice = "Draft trash unavailable: " + err.Error()
		}
		state.draftTrashStore = store
	}
	return state.draftTrashStore
}

func (state *model) draftTrashCount() int {
	return state.ensureDraftTrash().Count(state.nowTime())
}

func (state *model) cachedDerivedScratchTitle(doc *document.Document) string {
	if doc == nil || doc.Path != "" || doc.LargeFile() != nil || doc.Editor == nil || doc.Editor.RuneCount() == 0 {
		return ""
	}
	revision, _ := doc.Editor.LFLabelRevision()
	if s := state.docSession(doc); s != nil && s.hasScratchTitle && s.scratchTitle.revision == revision {
		return s.scratchTitle.title
	}
	title := drafttrash.DeriveTitle(doc.Editor.String())
	s := state.ensureDocSession(doc)
	s.scratchTitle = scratchTitleCacheEntry{revision: revision, title: title}
	s.hasScratchTitle = true
	return title
}

func (state *model) recordClosedDraft(doc *document.Document) {
	_, _ = state.recordClosedDraftChecked(doc)
}

func (state *model) recordClosedDraftChecked(doc *document.Document) (bool, error) {
	if doc == nil || doc.Path != "" || doc.LargeFile() != nil || doc.Editor == nil {
		return false, nil
	}
	content := doc.Editor.String()
	if strings.TrimSpace(content) == "" {
		return false, nil
	}
	lang := state.languageFor(doc)
	entry, recorded, err := state.ensureDraftTrash().Record(doc.Name, lang, content, state.nowTime())
	if err != nil {
		state.notice = state.tr("Draft trash not saved: ", "草稿箱保存失败：") + err.Error()
		state.showToastKind(state.notice, toastError)
		return false, err
	}
	return recorded && entry.Truncated, nil
}

func (state *model) shouldAutoArchiveDraft(doc *document.Document) bool {
	if !state.closeUnsavedDraftToTrash || doc == nil || doc.Path != "" || doc.LargeFile() != nil || doc.Editor == nil {
		return false
	}
	if state.streamDocs[doc] {
		return false
	}
	content := doc.Editor.String()
	if strings.TrimSpace(content) == "" {
		return false
	}
	// Auto-archive closes without confirmation only when the complete draft fits
	// in a Closed Drafts Trash entry; larger drafts keep the confirmation flow.
	return len(content) <= drafttrash.MaxEntryBytes
}

// autoArchiveDraftClose closes a non-empty unsaved draft tab directly into the
// 7-day Closed Drafts Trash without prompting, and offers a one-click Undo toast.
func (state *model) autoArchiveDraftClose(index int) bool {
	if index < 0 || index >= len(state.space.Documents) {
		return false
	}
	doc := state.space.Documents[index]
	if !state.shouldAutoArchiveDraft(doc) {
		return false
	}
	content := doc.Editor.String()
	entry, recorded, err := state.ensureDraftTrash().Archive(doc.Name, state.languageFor(doc), content, state.nowTime())
	if err != nil {
		state.notice = state.tr("Draft trash not saved: ", "草稿箱保存失败：") + err.Error()
		state.showToastKind(state.notice, toastError)
		return false
	}
	if !recorded {
		state.notice = state.tr("Draft archive full or unavailable; save or confirm discard", "草稿箱已满或不可用，请保存或确认放弃")
		return false
	}
	if err := state.removeOverlayJournal(doc); err != nil {
		state.notice = state.tr("Cannot discard recovery journal: ", "无法丢弃恢复日志：") + err.Error()
		return false
	}
	if err := state.space.Close(index, true); err != nil {
		state.notice = err.Error()
		return false
	}
	state.recordClosed(doc)
	state.releaseDocument(doc)
	state.rebindClosedDocument(doc)
	msg := state.tr("Draft archived to Closed Drafts Trash (kept 7 days)", "草稿已移入草稿箱（保留 7 天）")
	state.notice = msg
	state.showToastAction(msg, state.tr("Undo", "撤销"), func() { state.undoArchivedDraft(entry) })
	state.invalidator.Invalidate()
	return true
}

func (state *model) undoArchivedDraft(entry drafttrash.Entry) {
	popped, found, err := state.ensureDraftTrash().Pop(entry.ID)
	if err != nil {
		state.notice = state.tr("Cannot undo draft archive: ", "无法撤销草稿归档：") + err.Error()
		state.invalidator.Invalidate()
		return
	}
	if !found {
		popped = entry
	}
	doc := state.restoreDraftIntoEditor(popped)
	if popped.OrigName != "" && doc != nil && !isDefaultUntitledName(popped.OrigName) {
		doc.Name = popped.OrigName
	}
	msg := state.tr("Restored draft: ", "已恢复草稿：") + popped.Title
	state.notice = msg
	state.showToast(msg)
	state.invalidator.Invalidate()
}

func (state *model) rebuildDraftTrashFilter() {
	ui := state.draftTrashUI
	if ui == nil {
		return
	}
	if ui.filter == nil {
		ui.filter = text.NewEditor("")
	}
	q := strings.ToLower(strings.TrimSpace(ui.filter.String()))
	if ui.hasFilterCache && ui.cachedFilterGen == ui.entriesGen && ui.cachedFilterQ == q {
		return
	}
	if q != "" && len(ui.searchIndex) != len(ui.entries) {
		ui.searchIndex = make([]string, len(ui.entries))
		for idx, entry := range ui.entries {
			ui.searchIndex[idx] = strings.ToLower(entry.Title) + "\x00" + strings.ToLower(entry.OrigName) + "\x00" + strings.ToLower(entry.Content)
		}
	}
	ui.filtered = ui.filtered[:0]
	for idx := range ui.entries {
		if q == "" || strings.Contains(ui.searchIndex[idx], q) {
			ui.filtered = append(ui.filtered, idx)
		}
	}
	ui.cachedFilterGen = ui.entriesGen
	ui.cachedFilterQ = q
	ui.hasFilterCache = true
	if len(ui.filtered) == 0 {
		ui.selected = -1
		ui.offset = 0
	} else if ui.selected < 0 || ui.selected >= len(ui.filtered) {
		ui.selected = 0
		ui.offset = 0
		ui.previewOffset = 0
	}
}

func (state *model) openDraftTrashDialog() {
	state.menuOpen, state.recentOpen, state.menuOverflowOpen = -1, false, false
	entries := state.ensureDraftTrash().Entries(state.nowTime())
	selected := -1
	if len(entries) > 0 {
		selected = 0
	}
	state.draftTrashUI = &draftTrashUIState{
		open:      true,
		entries:   entries,
		filter:    text.NewEditor(""),
		selected:  selected,
		visible:   8,
		focusPend: true,
	}
	state.rebuildDraftTrashFilter()
	state.invalidator.Invalidate()
}

func (state *model) closeDraftTrashDialog() {
	if state.draftTrashUI != nil {
		state.draftTrashUI.open = false
		state.draftTrashUI.clearConfirm = false
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) handleDraftTrashKey(event gfx.KeyEvent) gfx.EventResult {
	ui := state.draftTrashUI
	if ui == nil || !ui.open {
		return gfx.EventResult{Handled: true}
	}
	if event.Release {
		if event.Target == draftTrashFilterID {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	switch event.Key {
	case gfx.KeyEscape:
		if ui.clearConfirm {
			ui.clearConfirm = false
			ui.message = ""
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.closeDraftTrashDialog()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
	case gfx.KeyUp, gfx.KeyDown:
		if len(ui.filtered) > 0 {
			step := 1
			if event.Key == gfx.KeyUp {
				step = -1
			}
			ui.selected = (ui.selected + step + len(ui.filtered)) % len(ui.filtered)
			ui.previewOffset = 0
			ui.clearConfirm = false
			if ui.selected < ui.offset {
				ui.offset = ui.selected
			} else if ui.selected >= ui.offset+max(1, ui.visible) {
				ui.offset = ui.selected - max(1, ui.visible) + 1
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEnter:
		if ui.selected >= 0 && ui.selected < len(ui.filtered) {
			state.restoreSelectedDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.commandEditorFocusID()}
		}
		return gfx.EventResult{Handled: true}
	}
	if event.Target == draftTrashFilterID {
		ui.clearConfirm = false
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) restoreDraftIntoEditor(entry drafttrash.Entry) *document.Document {
	var doc *document.Document
	if state.space.IsSoleBlankUntitled() && state.space.Current() != nil && state.space.Current().Editor.RuneCount() == 0 && !state.space.Current().Dirty() {
		doc = state.space.Current()
	} else {
		doc = state.space.NewDocument()
	}
	doc.Editor.Insert(entry.Content)
	doc.Editor.MoveTo(0, false)
	if entry.OrigName != "" && !isDefaultUntitledName(entry.OrigName) {
		doc.Name = entry.OrigName
	}
	if entry.Language != "" {
		state.languages[doc] = entry.Language
	}
	state.configureCode(doc)
	state.showInActivePane(doc)
	if state.nativeMenuBar {
		state.syncNativeMenuBar()
	}
	return doc
}

func (state *model) selectedDraftTrashEntry() (drafttrash.Entry, bool) {
	ui := state.draftTrashUI
	if ui == nil || ui.selected < 0 || ui.selected >= len(ui.filtered) {
		return drafttrash.Entry{}, false
	}
	idx := ui.filtered[ui.selected]
	if idx < 0 || idx >= len(ui.entries) {
		return drafttrash.Entry{}, false
	}
	return ui.entries[idx], true
}

func (state *model) restoreSelectedDraft() {
	ui := state.draftTrashUI
	target, ok := state.selectedDraftTrashEntry()
	if !ok {
		return
	}
	popped, found, err := state.ensureDraftTrash().Pop(target.ID)
	if err != nil {
		ui.message = err.Error()
		state.invalidator.Invalidate()
		return
	}
	if !found {
		popped = target
	}
	ui.open = false
	ui.clearConfirm = false
	state.restoreDraftIntoEditor(popped)
	msg := state.tr("Restored draft: ", "已恢复草稿：") + popped.Title
	state.notice = msg
	state.showToast(msg)
	state.requestEditorCommandFocus()
}

func (state *model) deleteSelectedDraft() {
	ui := state.draftTrashUI
	target, ok := state.selectedDraftTrashEntry()
	if !ok {
		return
	}
	if _, _, err := state.ensureDraftTrash().Pop(target.ID); err != nil {
		ui.message = err.Error()
		state.invalidator.Invalidate()
		return
	}
	ui.setEntries(state.ensureDraftTrash().Entries(state.nowTime()))
	ui.clearConfirm = false
	ui.previewOffset = 0
	ui.message = state.tr("Deleted draft: ", "已删除草稿：") + target.Title
	state.rebuildDraftTrashFilter()
	if state.nativeMenuBar {
		state.syncNativeMenuBar()
	}
	state.invalidator.Invalidate()
}

func (state *model) restoreLatestClosedDraft() bool {
	popped, ok, err := state.ensureDraftTrash().PopLatest(state.nowTime())
	if err != nil {
		state.notice = "Cannot restore closed draft: " + err.Error()
		return true
	}
	if !ok {
		return false
	}
	state.restoreDraftIntoEditor(popped)
	msg := state.tr("Restored draft: ", "已恢复草稿：") + popped.Title
	state.notice = msg
	state.showToast(msg)
	return true
}

func (state *model) clearDraftTrash() {
	if err := state.ensureDraftTrash().Clear(); err != nil {
		if state.draftTrashUI != nil {
			state.draftTrashUI.message = err.Error()
		}
		state.invalidator.Invalidate()
		return
	}
	if state.draftTrashUI != nil {
		state.draftTrashUI.setEntries(nil)
		state.draftTrashUI.filtered = nil
		state.draftTrashUI.selected = -1
		state.draftTrashUI.offset = 0
		state.draftTrashUI.previewOffset = 0
		state.draftTrashUI.clearConfirm = false
		state.draftTrashUI.message = state.tr("Closed drafts cleared", "已清空草稿回收站")
	}
	if state.nativeMenuBar {
		state.syncNativeMenuBar()
	}
	state.invalidator.Invalidate()
}

func (state *model) paintDraftTrashDialog(canvas *gfx.Canvas, size gfx.Size) {
	ui := state.draftTrashUI
	if ui == nil || !ui.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	width, height := min(float32(760), max(0, size.Width-28)), min(float32(500), max(0, size.Height-36))
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       draftTrashPanelID,
		EscapeID:      draftTrashCloseID,
		HeaderCloseID: draftTrashHeaderCloseID,
		BackdropLabel: state.tr("Closed Drafts", "最近关闭的草稿"),
		Title:         state.tr("Closed Scratch Drafts", "最近关闭的未保存草稿"),
		Subtitle:      state.tr("Discarded scratch tabs are kept locally for 7 days (up to 25 drafts).", "放弃保存的临时草稿将在本地自动保留 7 天（最多 25 份）。"),
		Width:         width,
		Height:        height,
		TrapFocus:     true,
		OnClose:       state.closeDraftTrashDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y := shell.X, shell.Y
	width, height = shell.Width, shell.Height

	if ui.focusPend {
		ui.focusPend = false
		canvas.RequestFocusOnce(draftTrashFilterID)
	}
	state.rebuildDraftTrashFilter()

	fieldTheme := state.uiTheme()
	fieldTheme.Metrics.ControlHeight, fieldTheme.Metrics.FontSizeM, fieldTheme.Metrics.RadiusControl = 28, 11.5, 6
	fieldTheme.Border, fieldTheme.Ring = surface.border, surface.accent
	fieldTheme.Background, fieldTheme.Foreground = palette.inputBackground, palette.text
	filterRect := gfx.Rect{X: x + 16, Y: y + 54, Width: width - 32, Height: 28}
	components.PaintInput(canvas, fieldTheme, filterRect, components.InputSnapshot{
		ID:              draftTrashFilterID,
		Label:           state.tr("Filter closed drafts", "筛选已关闭草稿"),
		Placeholder:     state.tr("Search closed drafts by title or content… (↑/↓ select, Enter restore)", "按标题或内容筛选草稿…（↑/↓ 选择，Enter 恢复）"),
		Value:           ui.filter.String(),
		PlatformEditing: canvas.Focused() == draftTrashFilterID,
	})

	bodyTop := y + 90
	bodyH := max(80, height-146)
	listW := min(float32(246), max(156, width*0.35))
	listBox := gfx.Rect{X: x + 16, Y: bodyTop, Width: listW, Height: bodyH}
	previewBox := gfx.Rect{X: listBox.X + listW + 12, Y: bodyTop, Width: max(80, width-32-listW-12), Height: bodyH}

	canvas.RoundedBorder(listBox, 9, 1, surface.border, surface.card)
	canvas.RoundedBorder(previewBox, 9, 1, surface.border, palette.editorBackground)
	canvas.HitWithOptions(draftTrashListID, listBox, state.tr("Closed Drafts", "已关闭草稿列表"), gfx.HitOptions{Role: gfx.RoleGroup})

	if len(ui.filtered) == 0 {
		empty := state.tr("No closed scratch drafts in trash", "草稿回收站为空")
		if len(ui.entries) > 0 {
			empty = state.tr("No matching drafts", "没有匹配的草稿")
		}
		state.interfaceLabel(canvas, empty, listBox.Inset(gfx.All(14)), palette.muted, 11.5)
		hint := state.tr("When you close a non-empty unsaved tab without saving, VivaPad keeps a local copy here.", "关闭非空未保存标签页并选择“放弃”时，草稿会自动保存在此处以便随时恢复。")
		state.interfaceLabel(canvas, hint, previewBox.Inset(gfx.All(16)), palette.muted, 11.5)
		ui.previewTotal = 0
	} else {
		rowH := float32(44)
		ui.visible = max(1, int((listBox.Height-8)/rowH))
		ui.offset = min(ui.offset, max(0, len(ui.filtered)-ui.visible))
		canvas.Clip(listBox.Inset(gfx.All(4)))
		for i := 0; i < ui.visible && ui.offset+i < len(ui.filtered); i++ {
			fIdx := ui.offset + i
			entry := ui.entries[ui.filtered[fIdx]]
			id := draftTrashRowScope.At(fIdx)
			row := gfx.Rect{X: listBox.X + 4, Y: listBox.Y + 4 + float32(i)*rowH, Width: listBox.Width - 8, Height: rowH - 2}
			if fIdx == ui.selected {
				canvas.Rounded(row, 6, surface.navActive)
			} else if canvas.Hovered() == id {
				canvas.Rounded(row, 6, surface.navHover)
			}
			state.settingsLabel(canvas, entry.Title, gfx.Rect{X: row.X + 10, Y: row.Y + 4, Width: row.Width - 20, Height: 18}, palette.text, 12, gfx.WeightMedium)
			ts := entry.ClosedAt.Local().Format("01-02 15:04")
			meta := fmt.Sprintf("%s · %dL · %d B", ts, entry.Lines, entry.Bytes)
			if state.chineseUI {
				meta = fmt.Sprintf("%s · %d 行 · %d B", ts, entry.Lines, entry.Bytes)
			}
			state.interfaceLabel(canvas, meta, gfx.Rect{X: row.X + 10, Y: row.Y + 22, Width: row.Width - 20, Height: 15}, palette.muted, 10)
			canvas.HitWithOptions(id, row, entry.Title, gfx.HitOptions{Role: gfx.RoleButton, Selected: fIdx == ui.selected})
			if canvas.Clicked(id) {
				ui.selected = fIdx
				ui.previewOffset = 0
				ui.clearConfirm = false
				ui.message = ""
			}
		}
		canvas.Unclip()

		if entry, ok := state.selectedDraftTrashEntry(); ok {
			headH := float32(25)
			canvas.Clip(previewBox.Inset(gfx.All(1)))
			canvas.Fill(gfx.Rect{X: previewBox.X + 1, Y: previewBox.Y + 1, Width: previewBox.Width - 2, Height: headH}, surface.tile)
			canvas.Fill(gfx.Rect{X: previewBox.X + 1, Y: previewBox.Y + headH, Width: previewBox.Width - 2, Height: 1}, surface.border)
			headerMeta := fmt.Sprintf("%s  ·  %d lines  ·  %d bytes", entry.OrigName, entry.Lines, entry.Bytes)
			if state.chineseUI {
				headerMeta = fmt.Sprintf("%s  ·  %d 行  ·  %d 字节", entry.OrigName, entry.Lines, entry.Bytes)
			}
			if entry.Truncated {
				headerMeta += state.tr(" (truncated at 256 KiB)", "（超出 256 KiB 部分已截断）")
			}
			state.interfaceLabel(canvas, headerMeta, gfx.Rect{X: previewBox.X + 10, Y: previewBox.Y + 3, Width: previewBox.Width - 20, Height: 20}, palette.muted, 10.5)
			canvas.Unclip()

			contentArea := gfx.Rect{X: previewBox.X + 2, Y: previewBox.Y + headH + 2, Width: previewBox.Width - 4, Height: max(20, previewBox.Height-headH-4)}
			canvas.HitWithOptions(draftTrashPreviewID, contentArea, state.tr("Draft content preview", "草稿内容预览"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			canvas.Clip(contentArea)
			lineH := float32(18)
			ui.previewVisible = max(1, int((contentArea.Height-8)/lineH))
			mono := gfx.TextStyle{Size: 11.5, Color: palette.editorForeground, Mono: true, MonoFace: state.editorMonoFace()}
			rawLines := strings.Split(strings.ReplaceAll(entry.Content, "\r\n", "\n"), "\n")
			ui.previewTotal = len(rawLines)
			ui.previewOffset = min(max(0, ui.previewOffset), max(0, len(rawLines)-ui.previewVisible))
			for lineIdx := 0; lineIdx < ui.previewVisible && ui.previewOffset+lineIdx < len(rawLines); lineIdx++ {
				textLine := strings.ReplaceAll(rawLines[ui.previewOffset+lineIdx], "\t", "    ")
				ly := contentArea.Y + 4 + float32(lineIdx)*lineH
				canvas.Label(canvas.FitLine(textLine, 11.5, gfx.WeightRegular, contentArea.Width-16),
					gfx.Rect{X: contentArea.X + 8, Y: ly, Width: contentArea.Width - 16, Height: lineH}, mono)
			}
			canvas.Unclip()
		}
	}

	footerY := y + height - 42
	clearLabel := state.tr("Clear Trash", "清空回收站")
	if ui.clearConfirm {
		clearLabel = state.tr("Confirm Clear All", "再次点击确认清空")
	}
	deleteLabel := state.tr("Delete", "删除此条")
	closeLabel := state.tr("Close", "关闭")
	restoreLabel := state.tr("Restore Draft", "恢复草稿")
	clearW := state.settingsButtonWidth(canvas, clearLabel)
	deleteW := state.settingsButtonWidth(canvas, deleteLabel)
	closeW := state.settingsButtonWidth(canvas, closeLabel)
	restoreW := state.settingsButtonWidth(canvas, restoreLabel)

	clearRect := gfx.Rect{X: x + 16, Y: footerY, Width: clearW, Height: 28}
	leftEdge := clearRect.X
	if len(ui.entries) > 0 {
		if state.settingsButton(canvas, draftTrashClearID, clearRect, clearLabel, ui.clearConfirm) {
			if !ui.clearConfirm {
				ui.clearConfirm = true
				ui.message = state.tr("Click again to permanently empty trash", "再次点击将永久清空全部草稿")
			} else {
				state.clearDraftTrash()
			}
		}
		leftEdge = clearRect.X + clearRect.Width + 8
	}

	closeRect := gfx.Rect{X: x + width - 16 - closeW, Y: footerY, Width: closeW, Height: 28}
	restoreRect := gfx.Rect{X: closeRect.X - 8 - restoreW, Y: footerY, Width: restoreW, Height: 28}
	deleteRect := gfx.Rect{X: restoreRect.X - 8 - deleteW, Y: footerY, Width: deleteW, Height: 28}
	hasSel := ui.selected >= 0 && ui.selected < len(ui.filtered)
	if hasSel {
		if state.settingsButton(canvas, draftTrashDeleteID, deleteRect, deleteLabel, false) {
			state.deleteSelectedDraft()
			return
		}
		if state.settingsButton(canvas, draftTrashRestoreID, restoreRect, restoreLabel, true) {
			state.restoreSelectedDraft()
			return
		}
	}
	if state.settingsButton(canvas, draftTrashCloseID, closeRect, closeLabel, false) {
		state.closeDraftTrashDialog()
		return
	}

	if ui.message != "" {
		msgLeft := leftEdge + 4
		msgRight := deleteRect.X - 10
		if !hasSel {
			msgRight = closeRect.X - 10
		}
		if msgRight-msgLeft >= 60 {
			state.interfaceLabel(canvas, ui.message, gfx.Rect{X: msgLeft, Y: footerY + 2, Width: msgRight - msgLeft, Height: 24}, palette.muted, 11)
		}
	}
}
