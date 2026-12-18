package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/compressedlog"
	"vivapad/internal/crashguard"
	"vivapad/internal/document"
	"vivapad/internal/logmerge"
)

const archiveExplorerCommand = "Archive Explorer"

var (
	leftDockArchiveID   = tree.ID(page, "left-dock-archive")
	archivePanelID      = tree.ID(page, "archive-panel")
	archiveCloseID      = tree.ID(page, "archive-close")
	archiveFilterID     = tree.ID(page, "archive-filter")
	archiveSelectLogsID = tree.ID(page, "archive-select-logs")
	archiveMergeBtnID   = tree.ID(page, "archive-merge-selected")
	archiveRowScope     = tree.Sub(page, tree.Name("archive-rows"))
	archiveCheckScope   = tree.Sub(page, tree.Name("archive-checks"))
)

type archiveMergeReply struct {
	outPath string
	stats   logmerge.Stats
	err     error
}

type archiveMergeJob struct {
	archivePath string
	cancel      context.CancelFunc
	reply       chan archiveMergeReply
	mu          sync.Mutex
	canceled    bool
}

type archiveExplorerState struct {
	visible     bool
	filter      *text.Editor
	filterFocus bool
	offset      int
	pageRows    int
	selected    map[string]bool
	seeded      map[string]bool
	mergeJob    *archiveMergeJob
}

func archiveSelectionKey(archivePath, entryPath string) string {
	return archivePath + "\x00" + entryPath
}

func (state *model) ensureArchiveFilter() *text.Editor {
	if state.archiveExplorer.filter == nil {
		state.archiveExplorer.filter = text.NewEditor("")
	}
	return state.archiveExplorer.filter
}

func (state *model) toggleArchiveExplorer() {
	state.toggleLeftDock("archive")
	state.invalidator.Invalidate()
}

func (state *model) seedArchiveExplorerFor(archivePath string, infos []compressedlog.EntryInfo) {
	if archivePath == "" || len(infos) == 0 {
		return
	}
	if state.archiveExplorer.seeded == nil {
		state.archiveExplorer.seeded = make(map[string]bool)
	}
	if state.archiveExplorer.seeded[archivePath] {
		return
	}
	state.archiveExplorer.seeded[archivePath] = true
	if state.archiveExplorer.selected == nil {
		state.archiveExplorer.selected = make(map[string]bool)
	}
	for _, info := range infos {
		if info.IsLog {
			state.archiveExplorer.selected[archiveSelectionKey(archivePath, info.Path)] = true
		}
	}
}

func (state *model) activeArchiveMeta() (*document.Document, *compressedDocMeta) {
	if state == nil || len(state.compressedArchives) == 0 {
		return nil, nil
	}
	doc := state.space.Current()
	if state.splitEnabled {
		doc = state.paneDocument(state.activePane)
	}
	if meta := state.compressedArchives[doc]; meta != nil {
		return doc, meta
	}
	for _, candidate := range state.space.Documents {
		if meta := state.compressedArchives[candidate]; meta != nil {
			return candidate, meta
		}
	}
	return nil, nil
}

func (state *model) archiveEntryInfos(meta *compressedDocMeta) []compressedlog.EntryInfo {
	if meta == nil {
		return nil
	}
	if len(meta.entryInfos) > 0 {
		return meta.entryInfos
	}
	infos := make([]compressedlog.EntryInfo, 0, len(meta.entries))
	for _, p := range meta.entries {
		base := filepath.Base(p)
		ext := strings.ToLower(filepath.Ext(base))
		infos = append(infos, compressedlog.EntryInfo{
			Path:  p,
			Name:  base,
			IsLog: ext == ".log" || ext == ".txt" || ext == ".jsonl" || ext == ".ndjson" || ext == ".out" || ext == ".err",
		})
	}
	return infos
}

func (state *model) scrollArchivePanel(event gfx.ScrollEvent) gfx.EventResult {
	_, meta := state.activeArchiveMeta()
	if meta == nil {
		return gfx.EventResult{}
	}
	filtered := compressedlog.FilterEntries(state.archiveEntryInfos(meta), state.ensureArchiveFilter().String())
	step := 1
	if event.StepY(24) < 0 {
		step = -1
	}
	state.archiveExplorer.offset = min(max(0, state.archiveExplorer.offset+step), max(0, len(filtered)-max(1, state.archiveExplorer.pageRows)))
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) cancelArchiveMerge() {
	if job := state.archiveExplorer.mergeJob; job != nil {
		state.archiveExplorer.mergeJob = nil
		job.mu.Lock()
		job.canceled = true
		job.mu.Unlock()
		if job.cancel != nil {
			job.cancel()
		}
		select {
		case reply := <-job.reply:
			if reply.outPath != "" {
				_ = os.Remove(reply.outPath)
			}
		default:
		}
	}
}

func (state *model) consumeArchiveMerge() {
	job := state.archiveExplorer.mergeJob
	if job == nil {
		return
	}
	select {
	case reply := <-job.reply:
		state.archiveExplorer.mergeJob = nil
		if job.cancel != nil {
			job.cancel()
		}
		if reply.err != nil {
			if !errors.Is(reply.err, context.Canceled) {
				state.notice = state.tr("Archive merge failed: ", "归档日志合并失败：") + reply.err.Error()
			}
			state.invalidator.Invalidate()
			return
		}
		state.openMergedLogResult(reply.outPath, reply.stats)
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) mergeSelectedArchiveEntries(meta *compressedDocMeta) {
	if state.archiveExplorer.mergeJob != nil {
		state.cancelArchiveMerge()
		state.notice = state.tr("Archive merge canceled", "已取消归档日志合并")
		state.invalidator.Invalidate()
		return
	}
	if meta == nil || meta.archivePath == "" {
		return
	}
	infos := state.archiveEntryInfos(meta)
	var chosen []string
	for _, info := range infos {
		if state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, info.Path)] {
			chosen = append(chosen, info.Path)
		}
	}
	if len(chosen) < 2 {
		msg := state.tr("Select at least 2 archive log entries to merge", "请至少勾选 2 个归档日志条目进行合并")
		state.notice = msg
		state.showToast(msg)
		return
	}
	archivePath := meta.archivePath
	ctx, cancel := context.WithCancel(context.Background())
	job := &archiveMergeJob{
		archivePath: archivePath,
		cancel:      cancel,
		reply:       make(chan archiveMergeReply, 1),
	}
	state.archiveExplorer.mergeJob = job
	state.notice = state.tr("Merging archive logs...", "正在后台解压并合并归档日志…")
	wake := state.invalidator.Invalidate
	crashguard.Go(func() {
		if err := ctx.Err(); err != nil {
			job.reply <- archiveMergeReply{err: err}
			wake()
			return
		}
		extracted, cleanup, err := compressedlog.ExtractEntriesToTempContext(ctx, archivePath, chosen, compressedlog.MaxDecompressedBytes)
		if cleanup != nil {
			defer func() { _ = cleanup() }()
		}
		if err != nil {
			job.reply <- archiveMergeReply{err: err}
			wake()
			return
		}
		if err := ctx.Err(); err != nil {
			job.reply <- archiveMergeReply{err: err}
			wake()
			return
		}
		sources := make([]logmerge.Source, 0, len(extracted))
		for i, item := range extracted {
			sources = append(sources, logmerge.Source{
				Label: item.InnerName,
				Path:  item.TempPath,
				Color: logmerge.DefaultSourcePalette[i%len(logmerge.DefaultSourcePalette)],
			})
		}
		tempDir := filepath.Join(os.TempDir(), "vivapad-logmerge")
		outPath, stats, err := logmerge.MergeToTempFile(ctx, sources, tempDir, 0)
		if err != nil {
			if outPath != "" {
				_ = os.Remove(outPath)
			}
			job.reply <- archiveMergeReply{err: err}
			wake()
			return
		}
		job.mu.Lock()
		aborted := job.canceled || ctx.Err() != nil
		if !aborted {
			job.reply <- archiveMergeReply{outPath: outPath, stats: stats}
		}
		job.mu.Unlock()
		if aborted {
			if outPath != "" {
				_ = os.Remove(outPath)
			}
			return
		}
		wake()
	})
	state.invalidator.Invalidate()
}

func (state *model) paintArchivePanel(canvas *gfx.Canvas, bounds gfx.Rect) {
	state.consumeArchiveMerge()
	palette := state.palette()
	surface := state.settingsColors()
	doc, meta := state.activeArchiveMeta()
	state.paintLeftDockChrome(canvas, bounds, state.tr("Archive Explorer", "归档包浏览器"), 0, archiveCloseID, state.tr("Close Archive Explorer", "关闭归档包浏览器"), "archive")

	if meta == nil {
		empty := state.tr("Open a .zip or .tar.gz bundle to browse & merge logs", "打开 .zip 或 .tar.gz 诊断包即可浏览并合并多日志")
		smallLabel(canvas, canvas.FitLine(empty, 11, gfx.WeightRegular, max(20, bounds.Width-20)),
			gfx.Rect{X: 10, Y: bounds.Y + 44, Width: max(20, bounds.Width-20), Height: 24}, palette.muted, 11)
		return
	}

	filterEd := state.ensureArchiveFilter()
	state.paintLeftDockFilter(canvas, gfx.Rect{X: 8, Y: bounds.Y + 39, Width: max(40, bounds.Width-16), Height: 26},
		archiveFilterID, state.tr("Filter archive files", "筛选归档内文件"), state.tr("Filter archive files...", "筛选包内文件..."), filterEd.String(), &state.archiveExplorer.filterFocus)

	allInfos := state.archiveEntryInfos(meta)
	filtered := compressedlog.FilterEntries(allInfos, filterEd.String())
	if state.archiveExplorer.selected == nil {
		state.archiveExplorer.selected = make(map[string]bool)
	}
	selectedCount := 0
	for _, info := range allInfos {
		if state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, info.Path)] {
			selectedCount++
		}
	}

	actionY := bounds.Y + 71
	selBtn := gfx.Rect{X: 8, Y: actionY, Width: max(62, min(88, (bounds.Width-22)*0.42)), Height: 24}
	mergeBtn := gfx.Rect{X: selBtn.X + selBtn.Width + 6, Y: actionY, Width: max(70, bounds.Width-selBtn.Width-22), Height: 24}

	selBg := palette.toolbar
	if canvas.Hovered() == archiveSelectLogsID {
		selBg = palette.hover
	}
	canvas.RoundedBorder(selBtn, 5, 1, palette.border, selBg)
	selLabel := state.tr("Select Logs", "全选日志")
	canvas.LabelCenter(canvas.FitLine(selLabel, 10.5, gfx.WeightRegular, selBtn.Width-8), selBtn, gfx.TextStyle{Size: 10.5, Color: palette.text})
	if hitButton(canvas, archiveSelectLogsID, selBtn, selLabel) {
		logCount := 0
		allLogsChecked := true
		for _, info := range filtered {
			if !info.IsLog {
				continue
			}
			logCount++
			if !state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, info.Path)] {
				allLogsChecked = false
			}
		}
		if logCount == 0 {
			msg := state.tr("No log entries in current filter", "当前筛选结果中没有日志文件")
			state.notice = msg
			state.showToastKind(msg, toastWarning)
		} else {
			for _, info := range filtered {
				if info.IsLog {
					state.archiveExplorer.selected[archiveSelectionKey(meta.archivePath, info.Path)] = !allLogsChecked
				}
			}
		}
	}

	merging := state.archiveExplorer.mergeJob != nil
	canMerge := merging || selectedCount >= 2
	mergeBg, mergeFg, mergeBorder := palette.toolbar, palette.muted, palette.border
	if canMerge {
		mergeBg, mergeFg, mergeBorder = surface.accentSoft, surface.accent, surface.accentBorder
		if canvas.Hovered() == archiveMergeBtnID {
			mergeBg, mergeFg, mergeBorder = palette.accent, surface.primaryText, palette.accent
		}
	}
	canvas.RoundedBorder(mergeBtn, 5, 1, mergeBorder, mergeBg)
	mergeLabel := fmt.Sprintf(state.tr("Merge Logs (%d)", "合并日志 (%d)"), selectedCount)
	if merging {
		mergeLabel = state.tr("Cancel Merge", "取消合并")
	}
	canvas.LabelCenter(canvas.FitLine(mergeLabel, 10.5, gfx.WeightSemibold, mergeBtn.Width-8), mergeBtn, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: mergeFg})
	canvas.HitWithOptions(archiveMergeBtnID, mergeBtn, mergeLabel, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !canMerge, SkipFocus: true})
	if canMerge && canvas.Clicked(archiveMergeBtnID) {
		state.mergeSelectedArchiveEntries(meta)
		return
	}

	footerH := float32(22)
	listTop := actionY + 30
	rowArea := gfx.Rect{X: 1, Y: listTop, Width: bounds.Width - 2, Height: max(0, bounds.Y+bounds.Height-listTop-footerH)}
	canvas.HitWithOptions(archivePanelID, rowArea, state.tr("Archive entries list", "归档包文件列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})

	const rowH = float32(24)
	state.archiveExplorer.pageRows = max(1, int(rowArea.Height/rowH))
	state.archiveExplorer.offset = min(max(0, state.archiveExplorer.offset), max(0, len(filtered)-state.archiveExplorer.pageRows))

	canvas.Clip(rowArea)
	openEntry := ""
	toggleKey := ""
	for pos := state.archiveExplorer.offset; pos < len(filtered) && pos-state.archiveExplorer.offset < state.archiveExplorer.pageRows; pos++ {
		item := filtered[pos]
		row := gfx.Rect{X: 4, Y: rowArea.Y + float32(pos-state.archiveExplorer.offset)*rowH, Width: rowArea.Width - 7, Height: rowH}
		rowID := archiveRowScope.At(pos & functionRowIndexMask)
		chkID := archiveCheckScope.At(pos & functionRowIndexMask)
		active := item.Path == meta.entryPath
		if active {
			canvas.Rounded(row, 5, palette.selectedRow)
			canvas.Rounded(gfx.Rect{X: row.X + 2, Y: row.Y + 4, Width: 2, Height: row.Height - 8}, 1, palette.accent)
		} else if canvas.Hovered() == rowID || canvas.Hovered() == chkID {
			canvas.Rounded(row, 5, palette.hover)
		}

		sKey := archiveSelectionKey(meta.archivePath, item.Path)
		checked := state.archiveExplorer.selected[sKey]
		chkBox := gfx.Rect{X: row.X + 6, Y: row.Y + 4, Width: 15, Height: 15}
		chkBg, chkBorder := palette.inputBackground, palette.border
		if checked {
			chkBg, chkBorder = palette.accent, palette.accent
		}
		canvas.RoundedBorder(chkBox, 3.5, 1, chkBorder, chkBg)
		if checked {
			canvas.DrawIcon(checkIcon, chkBox.Inset(gfx.All(2.5)), gfx.RGB24(0xffffff))
		}
		if hitButton(canvas, chkID, gfx.Rect{X: row.X + 2, Y: row.Y, Width: 22, Height: row.Height}, state.tr("Select for log merge: ", "勾选合并：")+item.Path) {
			toggleKey = sKey
		}

		sizeStr := compressedlog.FormatEntrySize(item.Bytes)
		sizeW := canvas.TextWidth(sizeStr, 9.5) + 8
		nameX := row.X + 26
		nameW := max(20, row.X+row.Width-nameX-sizeW-4)
		displayPath := item.Path
		canvas.Label(canvas.FitLine(displayPath, 10.8, gfx.WeightRegular, nameW),
			gfx.Rect{X: nameX, Y: row.Y, Width: nameW, Height: row.Height},
			gfx.TextStyle{Size: 10.8, Color: palette.text})
		if item.Bytes > 0 {
			canvas.Label(sizeStr, gfx.Rect{X: row.X + row.Width - sizeW, Y: row.Y, Width: sizeW, Height: row.Height},
				gfx.TextStyle{Size: 9.5, Mono: true, Color: palette.muted})
		}

		hitRect := gfx.Rect{X: nameX - 2, Y: row.Y, Width: max(16, row.X+row.Width-nameX+2), Height: row.Height}
		canvas.HitWithOptions(rowID, hitRect, item.Path, gfx.HitOptions{
			Role: gfx.RoleButton,
			Hint: fmt.Sprintf("%s (%s)", item.Path, sizeStr),
		})
		if canvas.Clicked(rowID) {
			openEntry = item.Path
		}
	}
	canvas.Unclip()

	footerRect := gfx.Rect{X: 9, Y: bounds.Y + bounds.Height - footerH, Width: max(20, bounds.Width-18), Height: footerH}
	canvas.Fill(gfx.Rect{X: 0, Y: footerRect.Y, Width: bounds.Width, Height: 1}, palette.border)
	footerText := fmt.Sprintf("%s · %d/%d", filepath.Base(meta.archivePath), len(filtered), len(allInfos))
	smallLabel(canvas, canvas.FitLine(footerText, 10, gfx.WeightRegular, footerRect.Width), footerRect, palette.muted, 10)

	if toggleKey != "" {
		state.archiveExplorer.selected[toggleKey] = !state.archiveExplorer.selected[toggleKey]
		state.invalidator.Invalidate()
	}
	if openEntry != "" && doc != nil {
		state.openCompressedArchiveEntry(doc, openEntry)
	}
}
