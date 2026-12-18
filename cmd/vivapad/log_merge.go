package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/crashguard"
	"vivapad/internal/logmerge"
	"vivapad/internal/themeimport"
)

const mergeLogsCommand = "Merge Logs by Time..."

var (
	mergePanelID   = tree.ID(page, "log-merge-panel")
	mergeCloseID   = tree.ID(page, "log-merge-close")
	mergeAddID     = tree.ID(page, "log-merge-add")
	mergeAddOpenID = tree.ID(page, "log-merge-add-open")
	mergeClearID   = tree.ID(page, "log-merge-clear")
	mergeRunID     = tree.ID(page, "log-merge-run")
	mergeCancelID  = tree.ID(page, "log-merge-cancel")
	mergeListID    = tree.ID(page, "log-merge-list")
	mergeDelScope  = tree.Sub(page, tree.Name("log-merge-remove"))
)

type logMergeDialogState struct {
	open    bool
	sources []logmerge.Source
	offset  int
	visible int
	busy    bool
	errText string
	cancel  context.CancelFunc
	result  chan logMergeResult
}

type logMergeResult struct {
	outPath string
	stats   logmerge.Stats
	err     error
}

func (state *model) openLogMergeDialog() {
	state.closeMenusAndPopups()
	if state.logMergeUI == nil {
		state.logMergeUI = &logMergeDialogState{}
	}
	state.logMergeUI.open = true
	state.logMergeUI.errText = ""
	if len(state.logMergeUI.sources) == 0 {
		state.addOpenTabsToLogMerge()
	}
	state.invalidator.Invalidate()
}

func (state *model) closeLogMergeDialog() {
	if state.logMergeUI != nil {
		if state.logMergeUI.busy {
			state.cancelLogMerge()
			return
		}
		state.logMergeUI.open = false
	}
	state.invalidator.Invalidate()
}

func (state *model) cancelLogMerge() {
	if state.logMergeUI == nil || !state.logMergeUI.busy {
		return
	}
	if state.logMergeUI.cancel != nil {
		state.logMergeUI.cancel()
		state.logMergeUI.cancel = nil
	}
	state.logMergeUI.errText = state.tr("Canceling log merge…", "正在取消合并…")
	state.invalidator.Invalidate()
}

func (state *model) addLogMergePaths(paths []string) {
	if state.logMergeUI == nil {
		state.logMergeUI = &logMergeDialogState{}
	}
	seen := make(map[string]bool, len(state.logMergeUI.sources))
	for _, s := range state.logMergeUI.sources {
		seen[s.Path] = true
	}
	for _, p := range paths {
		if strings.TrimSpace(p) == "" || seen[p] {
			continue
		}
		idx := len(state.logMergeUI.sources)
		state.logMergeUI.sources = append(state.logMergeUI.sources, logmerge.Source{
			Label: filepath.Base(p),
			Path:  p,
			Color: logmerge.DefaultSourcePalette[idx%len(logmerge.DefaultSourcePalette)],
		})
		seen[p] = true
	}
}

func (state *model) addOpenTabsToLogMerge() {
	var paths []string
	for _, doc := range state.space.Documents {
		if doc.Path != "" {
			paths = append(paths, doc.Path)
		}
	}
	state.addLogMergePaths(paths)
}

func (state *model) runLogMergeAsync() {
	ui := state.logMergeUI
	if ui == nil || ui.busy || len(ui.sources) < 2 {
		if ui != nil && len(ui.sources) < 2 {
			ui.errText = state.tr("Please add at least 2 log files to merge.", "请至少添加 2 个日志文件进行合并。")
		}
		return
	}
	ui.busy = true
	ui.errText = ""
	ctx, cancel := context.WithCancel(context.Background())
	ui.cancel = cancel
	ch := make(chan logMergeResult, 1)
	ui.result = ch
	sources := append([]logmerge.Source(nil), ui.sources...)
	tempDir := filepath.Join(os.TempDir(), "vivapad-logmerge")
	inv := &state.invalidator
	crashguard.Go(func() {
		outPath, stats, err := logmerge.MergeToTempFile(ctx, sources, tempDir, 0)
		ch <- logMergeResult{outPath: outPath, stats: stats, err: err}
		inv.Invalidate()
	})
}

func (state *model) mergeLogPathsSync(paths []string) error {
	if len(paths) < 2 {
		return fmt.Errorf("need at least 2 files for --merge")
	}
	sources := make([]logmerge.Source, 0, len(paths))
	for i, p := range paths {
		sources = append(sources, logmerge.Source{
			Path:  p,
			Color: logmerge.DefaultSourcePalette[i%len(logmerge.DefaultSourcePalette)],
		})
	}
	tempDir := filepath.Join(os.TempDir(), "vivapad-logmerge")
	outPath, stats, err := logmerge.MergeToTempFile(context.Background(), sources, tempDir, 0)
	if err != nil {
		return err
	}
	state.openMergedLogResult(outPath, stats)
	return nil
}

func (state *model) consumeLogMergeResult() {
	ui := state.logMergeUI
	if ui == nil || !ui.busy || ui.result == nil {
		return
	}
	select {
	case res := <-ui.result:
		ui.busy = false
		ui.result = nil
		if ui.cancel != nil {
			ui.cancel()
			ui.cancel = nil
		}
		if res.err != nil {
			if res.err == context.Canceled {
				ui.errText = state.tr("Log merge canceled", "已取消日志合并")
			} else {
				ui.errText = res.err.Error()
			}
			return
		}
		ui.open = false
		state.openMergedLogResult(res.outPath, res.stats)
	default:
	}
}

func (state *model) openMergedLogResult(outPath string, stats logmerge.Stats) {
	if !state.openDocumentPaths([]string{outPath}) {
		if outPath != "" {
			_ = os.Remove(outPath)
		}
		return
	}
	doc := state.space.Current()
	doc.Name = fmt.Sprintf(state.tr("Merged (%d logs).log", "合并时间线（%d 份日志）.log"), len(stats.Sources))
	state.readOnly[doc] = true
	state.languages[doc] = ".log"
	state.documentMapVisible = true
	state.logTimelineMode = true
	state.mergedTempFiles = append(state.mergedTempFiles, outPath)
	state.showToast(fmt.Sprintf(
		state.tr("Merged %d entries (%d lines) from %d logs", "已按时间合并 %d 份日志 · 共 %d 条记录（%d 行）"),
		len(stats.Sources), stats.EntryCount, stats.LineCount,
	))
	state.invalidator.Invalidate()
}

func (state *model) cleanupMergedLogTemps() {
	for _, p := range state.mergedTempFiles {
		_ = os.Remove(p)
	}
	state.mergedTempFiles = nil
}

func (state *model) paintLogMergeDialog(canvas *gfx.Canvas, size gfx.Size) {
	state.consumeLogMergeResult()
	ui := state.logMergeUI
	if ui == nil || !ui.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	w := min(float32(580), max(330, size.Width-36))
	h := min(float32(390), max(260, size.Height-36))
	box, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       mergePanelID,
		EscapeID:      mergeCloseID,
		HeaderCloseID: mergeCloseID,
		BackdropLabel: state.tr("Merge Logs", "合并日志"),
		Title:         state.tr("Merge Logs by Timestamp", "多文件按时间戳合并（时间线排障）"),
		Subtitle:      state.tr("Supports plain .log/.txt and .gz archives. Stack traces stay attached to parent lines.", "支持 .log / .txt 与 .gz 压缩日志流式 k 路合并，多行堆栈自动跟随所属记录。"),
		Width:         w,
		Height:        h,
		BaseLayer:     4,
		TrapFocus:     true,
		CloseDisabled: ui.busy,
		OnClose:       state.closeLogMergeDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	w, h = box.Width, box.Height

	// Toolbar row
	tbY := box.Y + 68
	if state.paintDialogButton(canvas, mergeAddID, gfx.Rect{X: box.X + 20, Y: tbY, Width: 108, Height: 26},
		state.tr("+ Add Files…", "+ 添加文件…"), false, ui.busy) {
		canvas.AfterPaint(func() {
			paths, err := state.openFilesNative(app.OpenFileOptions{
				Title:         state.tr("Choose log files to merge", "选择要合并的日志文件"),
				AllowMultiple: true,
			})
			if err == nil && len(paths) > 0 {
				state.addLogMergePaths(paths)
			}
		})
	}
	if state.paintDialogButton(canvas, mergeAddOpenID, gfx.Rect{X: box.X + 136, Y: tbY, Width: 118, Height: 26},
		state.tr("Add Open Tabs", "导入已开标签"), false, ui.busy) {
		state.addOpenTabsToLogMerge()
	}
	if len(ui.sources) > 0 && w >= 420 {
		if state.paintDialogButton(canvas, mergeClearID, gfx.Rect{X: box.X + w - 82, Y: tbY, Width: 62, Height: 26},
			state.tr("Clear", "清空"), false, ui.busy) {
			ui.sources = nil
		}
	}

	// Source list (scrollable when > visible rows)
	listBox := gfx.Rect{X: box.X + 20, Y: tbY + 34, Width: w - 40, Height: h - 178}
	canvas.RoundedBorder(listBox, 8, 1, surface.border, surface.tile)
	canvas.HitWithOptions(mergeListID, listBox, state.tr("Log files to merge", "待合并日志文件列表"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	if len(ui.sources) == 0 {
		canvas.LabelCenter(state.tr("Add 2 or more .log / .gz files (or run: vp --merge a.log b.log.gz)", "请添加 2 个及以上 .log / .gz 文件（也支持命令行 vp --merge a.log b.log.gz）"),
			listBox.Inset(gfx.All(12)), gfx.TextStyle{Size: 11.5, Color: palette.muted})
	} else {
		rowH := float32(28)
		ui.visible = max(1, int((listBox.Height-10)/rowH))
		ui.offset = min(max(0, ui.offset), max(0, len(ui.sources)-ui.visible))
		removeIdx := -1
		for rowIdx := 0; rowIdx < ui.visible && ui.offset+rowIdx < len(ui.sources); rowIdx++ {
			i := ui.offset + rowIdx
			src := ui.sources[i]
			ry := listBox.Y + 6 + float32(rowIdx)*rowH
			swatch, ok := themeimport.ParseHex(src.Color)
			if !ok {
				swatch = palette.accent
			}
			canvas.Rounded(gfx.Rect{X: listBox.X + 10, Y: ry + 9, Width: 10, Height: 10}, 5, swatch)
			canvas.Label(canvas.FitLine(src.Label, 11.5, gfx.WeightMedium, 140),
				gfx.Rect{X: listBox.X + 26, Y: ry, Width: 140, Height: rowH},
				gfx.TextStyle{Size: 11.5, Weight: gfx.WeightMedium, Color: palette.text})
			pathW := max(0, listBox.Width-206)
			if pathW > 40 {
				canvas.Label(fitMiddleMonoPath(src.Path, pathW-6, 10.5),
					gfx.Rect{X: listBox.X + 170, Y: ry, Width: pathW, Height: rowH},
					gfx.TextStyle{Size: 10.5, Mono: true, Color: palette.muted})
			}
			delRect := gfx.Rect{X: listBox.X + listBox.Width - 28, Y: ry + 4, Width: 20, Height: 20}
			delID := mergeDelScope.At(i)
			if !ui.busy && canvas.Hovered() == delID {
				canvas.Rounded(delRect, 4, palette.hover)
			}
			canvas.DrawIcon(closeIcon, centeredIconBounds(delRect, 10), palette.muted)
			canvas.HitWithOptions(delID, delRect, state.tr("Remove", "移除"), gfx.HitOptions{Role: gfx.RoleButton, Disabled: ui.busy})
			if !ui.busy && canvas.Clicked(delID) {
				removeIdx = i
			}
		}
		if removeIdx >= 0 {
			ui.sources = append(ui.sources[:removeIdx], ui.sources[removeIdx+1:]...)
		}
		if len(ui.sources) > ui.visible {
			scrollInfo := fmt.Sprintf(state.tr("%d–%d of %d files (scroll)", "第 %d–%d / %d 个文件（滚轮查看更多）"), ui.offset+1, min(len(ui.sources), ui.offset+ui.visible), len(ui.sources))
			canvas.Label(scrollInfo, gfx.Rect{X: box.X + 20, Y: listBox.Y + listBox.Height + 3, Width: w - 40, Height: 16}, gfx.TextStyle{Size: 10, Color: palette.muted})
		}
	}

	if ui.errText != "" {
		canvas.Label(canvas.FitLine(ui.errText, 11, gfx.WeightMedium, w-40),
			gfx.Rect{X: box.X + 20, Y: box.Y + h - 68, Width: w - 40, Height: 18},
			gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.danger})
	}

	footerY := box.Y + h - 46
	runLabel := state.tr("Merge Timeline", "合并为时间线")
	if ui.busy {
		runLabel = state.tr("Merging…", "正在合并…")
	}
	if state.paintDialogButton(canvas, mergeRunID, gfx.Rect{X: box.X + w - 144, Y: footerY, Width: 124, Height: 30}, runLabel, true, ui.busy || len(ui.sources) < 2) {
		state.runLogMergeAsync()
	}
	cancelLabel := state.tr("Cancel", "取消")
	if ui.busy {
		cancelLabel = state.tr("Stop", "取消合并")
	}
	if state.paintDialogButton(canvas, mergeCancelID, gfx.Rect{X: box.X + w - 226, Y: footerY, Width: 74, Height: 30}, cancelLabel, false, false) {
		state.closeLogMergeDialog()
	}
}
