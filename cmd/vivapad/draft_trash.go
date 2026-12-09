package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"vivapad/internal/document"
	"vivapad/internal/drafttrash"
)

const closedDraftsCommand = "Closed Drafts..."

var (
	draftTrashPanelID       = tree.ID(page, "draft-trash-panel")
	draftTrashHeaderCloseID = tree.ID(page, "draft-trash-header-close")
	draftTrashCloseID       = tree.ID(page, "draft-trash-close")
	draftTrashRestoreID     = tree.ID(page, "draft-trash-restore")
	draftTrashClearID       = tree.ID(page, "draft-trash-clear")
	draftTrashListID        = tree.ID(page, "draft-trash-list")
	draftTrashRowScope      = tree.Sub(page, tree.Name("draft-trash-rows"))
	recentDraftTrashID      = tree.ID(page, "recent-draft-trash")
	emptyLaunchDraftTrashID = tree.ID(page, "empty-launch-draft-trash")
)

type scratchTitleCacheEntry struct {
	revision uint64
	title    string
}

type draftTrashUIState struct {
	open     bool
	entries  []drafttrash.Entry
	selected int
	offset   int
	visible  int
	message  string
}

func (state *model) nowTime() time.Time {
	if state.clock != nil {
		return state.clock()
	}
	return time.Now()
}

func (state *model) ensureDraftTrash() *drafttrash.Store {
	if state.draftTrashStore == nil {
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
	if doc == nil || doc.Path != "" || doc.LargeFile() != nil || doc.Editor == nil {
		return
	}
	content := doc.Editor.String()
	if strings.TrimSpace(content) == "" {
		return
	}
	lang := state.languageFor(doc)
	if _, _, err := state.ensureDraftTrash().Record(doc.Name, lang, content, state.nowTime()); err != nil && state.notice == "" {
		state.notice = "Draft trash not saved: " + err.Error()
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
		open:     true,
		entries:  entries,
		selected: selected,
		visible:  8,
	}
	state.invalidator.Invalidate()
}

func (state *model) closeDraftTrashDialog() {
	if state.draftTrashUI != nil {
		state.draftTrashUI.open = false
	}
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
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

func (state *model) restoreSelectedDraft() {
	ui := state.draftTrashUI
	if ui == nil || ui.selected < 0 || ui.selected >= len(ui.entries) {
		return
	}
	target := ui.entries[ui.selected]
	popped, ok, err := state.ensureDraftTrash().Pop(target.ID)
	if err != nil {
		ui.message = err.Error()
		state.invalidator.Invalidate()
		return
	}
	if !ok {
		popped = target
	}
	ui.open = false
	state.restoreDraftIntoEditor(popped)
	msg := state.tr("Restored draft: ", "已恢复草稿：") + popped.Title
	state.notice = msg
	state.showToast(msg)
	state.requestEditorCommandFocus()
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
		state.draftTrashUI.entries = nil
		state.draftTrashUI.selected = -1
		state.draftTrashUI.offset = 0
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

	bodyTop := y + 54
	bodyH := max(80, height-110)
	listW := min(float32(246), max(156, width*0.35))
	listBox := gfx.Rect{X: x + 16, Y: bodyTop, Width: listW, Height: bodyH}
	previewBox := gfx.Rect{X: listBox.X + listW + 12, Y: bodyTop, Width: max(80, width-32-listW-12), Height: bodyH}

	canvas.RoundedBorder(listBox, 9, 1, surface.border, surface.card)
	canvas.RoundedBorder(previewBox, 9, 1, surface.border, palette.editorBackground)
	canvas.HitWithOptions(draftTrashListID, listBox, state.tr("Closed Drafts", "已关闭草稿列表"), gfx.HitOptions{Role: gfx.RoleGroup})

	if len(ui.entries) == 0 {
		empty := state.tr("No closed scratch drafts in trash", "草稿回收站为空")
		state.interfaceLabel(canvas, empty, listBox.Inset(gfx.All(14)), palette.muted, 11.5)
		hint := state.tr("When you close a non-empty unsaved tab without saving, VivaPad keeps a local copy here.", "关闭非空未保存标签页并选择“放弃”时，草稿会自动保存在此处以便随时恢复。")
		state.interfaceLabel(canvas, hint, previewBox.Inset(gfx.All(16)), palette.muted, 11.5)
	} else {
		rowH := float32(44)
		ui.visible = max(1, int((listBox.Height-8)/rowH))
		ui.offset = min(ui.offset, max(0, len(ui.entries)-ui.visible))
		canvas.Clip(listBox.Inset(gfx.All(4)))
		for i := 0; i < ui.visible && ui.offset+i < len(ui.entries); i++ {
			idx := ui.offset + i
			entry := ui.entries[idx]
			id := draftTrashRowScope.At(idx)
			row := gfx.Rect{X: listBox.X + 4, Y: listBox.Y + 4 + float32(i)*rowH, Width: listBox.Width - 8, Height: rowH - 2}
			if idx == ui.selected {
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
			canvas.HitWithOptions(id, row, entry.Title, gfx.HitOptions{Role: gfx.RoleButton, Selected: idx == ui.selected})
			if canvas.Clicked(id) {
				ui.selected = idx
				ui.message = ""
			}
		}
		canvas.Unclip()

		if ui.selected >= 0 && ui.selected < len(ui.entries) {
			entry := ui.entries[ui.selected]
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

			lineH := float32(18)
			maxLines := max(1, int((previewBox.Height-headH-12)/lineH))
			mono := gfx.TextStyle{Size: 11.5, Color: palette.editorForeground, Mono: true, MonoFace: state.editorMonoFace()}
			rawLines := strings.SplitN(strings.ReplaceAll(entry.Content, "\r\n", "\n"), "\n", maxLines+1)
			for lineIdx := 0; lineIdx < min(len(rawLines), maxLines); lineIdx++ {
				textLine := strings.ReplaceAll(rawLines[lineIdx], "\t", "    ")
				ly := previewBox.Y + headH + 6 + float32(lineIdx)*lineH
				canvas.Label(canvas.FitLine(textLine, 11.5, gfx.WeightRegular, previewBox.Width-20),
					gfx.Rect{X: previewBox.X + 10, Y: ly, Width: previewBox.Width - 20, Height: lineH}, mono)
			}
			canvas.Unclip()
		}
	}

	footerY := y + height - 42
	clearLabel := state.tr("Clear Trash", "清空回收站")
	closeLabel := state.tr("Close", "关闭")
	restoreLabel := state.tr("Restore Draft", "恢复草稿")
	clearW := state.settingsButtonWidth(canvas, clearLabel)
	closeW := state.settingsButtonWidth(canvas, closeLabel)
	restoreW := state.settingsButtonWidth(canvas, restoreLabel)

	clearRect := gfx.Rect{X: x + 16, Y: footerY, Width: clearW, Height: 28}
	if len(ui.entries) > 0 {
		if state.settingsButton(canvas, draftTrashClearID, clearRect, clearLabel, false) {
			state.clearDraftTrash()
		}
	}

	closeRect := gfx.Rect{X: x + width - 16 - closeW, Y: footerY, Width: closeW, Height: 28}
	restoreRect := gfx.Rect{X: closeRect.X - 8 - restoreW, Y: footerY, Width: restoreW, Height: 28}
	if ui.selected >= 0 && ui.selected < len(ui.entries) {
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
		msgLeft := clearRect.X + clearRect.Width + 10
		msgRight := restoreRect.X - 10
		if ui.selected < 0 {
			msgRight = closeRect.X - 10
		}
		if msgRight-msgLeft >= 60 {
			state.interfaceLabel(canvas, ui.message, gfx.Rect{X: msgLeft, Y: footerY + 2, Width: msgRight - msgLeft, Height: 24}, palette.muted, 11)
		}
	}
}
