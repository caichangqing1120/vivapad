package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/logfilter"
	"vivapad/internal/sharepack"
	"vivapad/internal/snippets"
	"vivapad/internal/syntax"
	"vivapad/internal/themeimport"
)

const (
	sharePackCommand       = "Share Pack & Sync..."
	installLangPackCommand = "Install Language Pack (.xml)..."
)

var (
	sharePanelID        = tree.ID(page, "share-pack-panel")
	shareCloseID        = tree.ID(page, "share-pack-close")
	shareToggleThemesID = tree.ID(page, "share-pack-inc-themes")
	shareToggleRulesID  = tree.ID(page, "share-pack-inc-rules")
	shareToggleSnipID   = tree.ID(page, "share-pack-inc-snips")
	shareExportFileID   = tree.ID(page, "share-pack-export-file")
	shareCopyJSONID     = tree.ID(page, "share-pack-copy-json")
	shareImportFileID   = tree.ID(page, "share-pack-import-file")
	shareInstallLangID  = tree.ID(page, "share-pack-install-lang")
	shareSyncChooseID   = tree.ID(page, "share-pack-sync-choose")
	shareSyncResetID    = tree.ID(page, "share-pack-sync-reset")
	shareDoneID         = tree.ID(page, "share-pack-done")
)

type sharePackDialogState struct {
	open          bool
	includeThemes bool
	includeRules  bool
	includeSnips  bool
	statusText    string
}

func (state *model) openSharePackDialog() {
	state.closeMenusAndPopups()
	state.sharePackUI = sharePackDialogState{
		open:          true,
		includeThemes: true,
		includeRules:  true,
		includeSnips:  true,
	}
	state.invalidator.Invalidate()
}

func (state *model) closeSharePackDialog() {
	state.sharePackUI.open = false
	state.invalidator.Invalidate()
}

func (state *model) buildSharePack() sharepack.Pack {
	p := sharepack.Pack{
		SchemaVersion: sharepack.SchemaVersion,
		Name:          "VivaPad Team Pack",
		Description:   "Themes, log filter rule sets, and code snippets bundle",
	}
	if state.sharePackUI.includeThemes {
		if len(state.customThemes) > 0 {
			p.Themes = append([]themeimport.Theme(nil), state.customThemes...)
		} else {
			p.Themes = themeimport.CuratedThemes()
		}
	}
	if state.sharePackUI.includeRules {
		p.LogRuleSets = state.allLogRuleSets()
	}
	if state.sharePackUI.includeSnips {
		if items, err := snippets.Load(state.snippetsStorePath()); err == nil {
			for _, it := range items {
				if !it.Builtin {
					p.Snippets = append(p.Snippets, it)
				}
			}
			if len(p.Snippets) == 0 && len(items) > 0 {
				p.Snippets = append(p.Snippets, items[:min(len(items), 8)]...)
			}
		}
	}
	return p
}

func (state *model) importSharePackFromFile(path string) (sharepack.Summary, error) {
	pack, err := sharepack.LoadFile(path)
	if err != nil {
		return sharepack.Summary{}, err
	}
	return state.applyImportedSharePack(pack)
}

func (state *model) applyImportedSharePack(pack sharepack.Pack) (sharepack.Summary, error) {
	var sum sharepack.Summary
	if len(pack.Themes) > 0 {
		path := state.customThemesPath()
		if path == "" {
			return sum, errors.New(state.tr("Theme storage is unavailable", "主题存储不可用"))
		}
		themes, err := themeimport.LoadCustomThemes(path)
		if err != nil {
			return sum, fmt.Errorf("%s: %w", state.tr("Could not read saved themes", "无法读取已保存的主题"), err)
		}
		for _, th := range pack.Themes {
			i := slices.IndexFunc(themes, func(existing themeimport.Theme) bool { return strings.EqualFold(existing.Name, th.Name) })
			if i >= 0 {
				themes[i] = th
			} else {
				themes = append(themes, th)
			}
		}
		if err := themeimport.SaveCustomThemes(path, themes); err != nil {
			return sum, fmt.Errorf("%s: %w", state.tr("Could not save themes", "无法保存主题"), err)
		}
		state.customThemes = themes
		sum.Themes = len(pack.Themes)
	}
	if len(pack.LogRuleSets) > 0 {
		path := state.logRuleSetsPath()
		if path == "" {
			return sum, errors.New(state.tr("Log rule storage is unavailable", "日志规则存储不可用"))
		}
		sets, err := logfilter.LoadRuleSets(path)
		if err != nil {
			return sum, fmt.Errorf("%s: %w", state.tr("Could not read saved log rules", "无法读取已保存的日志规则"), err)
		}
		for _, rs := range pack.LogRuleSets {
			i := slices.IndexFunc(sets, func(existing logfilter.RuleSet) bool { return strings.EqualFold(existing.Name, rs.Name) })
			if i >= 0 {
				sets[i] = rs
			} else {
				sets = append(sets, rs)
			}
		}
		if err := logfilter.SaveRuleSets(path, sets); err != nil {
			return sum, fmt.Errorf("%s: %w", state.tr("Could not save log rules", "无法保存日志规则"), err)
		}
		state.savedLogRuleSets = sets
		sum.LogRuleSets = len(pack.LogRuleSets)
	}
	if len(pack.Snippets) > 0 {
		path := state.snippetsStorePath()
		if path == "" {
			return sum, errors.New(state.tr("Snippet storage is unavailable", "代码片段存储不可用"))
		}
		existing, err := snippets.Load(path)
		if err != nil {
			return sum, fmt.Errorf("%s: %w", state.tr("Could not read saved snippets", "无法读取已保存的代码片段"), err)
		}
		for _, sn := range pack.Snippets {
			sn.Builtin = false
			i := slices.IndexFunc(existing, func(item snippets.Snippet) bool { return item.Prefix == sn.Prefix && item.Name == sn.Name })
			if i >= 0 {
				existing[i] = sn
			} else {
				existing = append(existing, sn)
			}
		}
		if err := snippets.Save(path, existing); err != nil {
			return sum, fmt.Errorf("%s: %w", state.tr("Could not save snippets", "无法保存代码片段"), err)
		}
		if ui := state.snippetsUI; ui != nil {
			ui.items = existing
			ui.loaded = true
			ui.lastFilter = "\x00"
			state.syncSnippetsFilter(ui)
		}
		sum.Snippets = len(pack.Snippets)
	}
	return sum, nil
}

func (state *model) langPacksDir() string {
	if state == nil || state.sessionPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(state.sessionPath), "langpacks")
}

func (state *model) requestInstallLanguagePack() {
	dir := state.langPacksDir()
	if dir == "" {
		return
	}
	paths, err := state.openFilesNative(app.OpenFileOptions{
		Title:         state.tr("Install Chroma XML Language Pack (.xml)", "安装 Chroma XML 语言包（.xml）"),
		AllowMultiple: false,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	pack, err := syntax.InstallLanguagePack(paths[0], dir)
	if err != nil {
		state.sharePackUI.statusText = err.Error()
		state.notice = err.Error()
		return
	}
	msg := fmt.Sprintf(state.tr("Installed language pack: %s (%s)", "已安装语言包：%s（%s）"), pack.Name, pack.Mode)
	state.sharePackUI.statusText = msg
	state.showToast(msg)
}

func defaultBaseConfigDir() string {
	root, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "VivaPad")
}

func (state *model) paintSharePackDialog(canvas *gfx.Canvas, size gfx.Size) {
	if !state.sharePackUI.open {
		return
	}
	palette := state.palette()
	surface := state.settingsColors()
	w := min(float32(600), max(340, size.Width-28))
	h := min(float32(430), max(290, size.Height-20))
	if topMinY := state.customTitlebarTopClearance(canvas, 8); topMinY > 0 && size.Height > 0 {
		h = min(h, max(140, size.Height-topMinY-12))
	}
	compact := h < 405
	gap := float32(12)
	sec1H, sec2H, sec3H := float32(120), float32(62), float32(74)
	headerBottom := float32(68)
	subtitle := state.tr("Bundle themes, log rule sets, and snippets into one JSON file to share directly in chat.", "将主题、日志过滤规则集、代码片段打包为单个 JSON 文件，直接发到群里即可一键导入。")
	if compact {
		gap = 7
		sec1H, sec2H, sec3H = 100, 52, 62
		headerBottom = 56
		subtitle = state.tr("Single-file bundle for chat sharing & serverless sync.", "单文件群内分享包与无服务同步。")
	}
	box, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       sharePanelID,
		EscapeID:      shareCloseID,
		HeaderCloseID: shareCloseID,
		BackdropLabel: state.tr("Share Pack & Sync", "分享包与配置同步"),
		Title:         state.tr("Share Pack, Language Packs & Config Sync", "群内分享包 · 语言包 · 无服务配置同步"),
		Subtitle:      subtitle,
		Width:         w,
		Height:        h,
		BaseLayer:     4,
		TrapFocus:     true,
		OnClose:       state.closeSharePackDialog,
	})
	if closed {
		return
	}
	defer closeShell()

	// Section 1: Bundle contents
	sec1 := gfx.Rect{X: box.X + 22, Y: box.Y + headerBottom, Width: w - 44, Height: sec1H}
	canvas.RoundedBorder(sec1, 10, 1, surface.border, surface.tile)
	canvas.Label(state.tr("1. Single-File Group Share Pack (.vivapad-pack.json)", "1. 一键分享包（.vivapad-pack.json）"),
		gfx.Rect{X: sec1.X + 14, Y: sec1.Y + 8, Width: sec1.Width - 28, Height: 18},
		gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.text})

	themeCnt := len(state.customThemes)
	if themeCnt == 0 {
		themeCnt = len(themeimport.CuratedThemes())
	}
	ruleCnt := len(state.allLogRuleSets())
	toggles := []struct {
		id      gfx.ID
		checked *bool
		label   string
	}{
		{shareToggleThemesID, &state.sharePackUI.includeThemes, fmt.Sprintf(state.tr("Themes (%d)", "主题 (%d)"), themeCnt)},
		{shareToggleRulesID, &state.sharePackUI.includeRules, fmt.Sprintf(state.tr("Log Rules (%d)", "日志规则 (%d)"), ruleCnt)},
		{shareToggleSnipID, &state.sharePackUI.includeSnips, state.tr("Snippets", "代码片段")},
	}
	tgY := sec1.Y + 34
	btnH := float32(28)
	btnY := sec1.Y + sec1H - btnH - 10
	if compact {
		tgY = sec1.Y + 29
		btnH = 26
		btnY = sec1.Y + sec1H - btnH - 8
	}
	tx := sec1.X + 14
	for _, tg := range toggles {
		tw := max(86, canvas.TextWidth(tg.label, 11.5)+30)
		if tx+tw > sec1.X+sec1.Width-10 {
			break
		}
		tr := gfx.Rect{X: tx, Y: tgY, Width: tw, Height: 24}
		bg, bd := surface.btnBg, surface.btnBorder
		if *tg.checked {
			bg, bd = palette.selectedRow, palette.accent
		}
		canvas.RoundedBorder(tr, 6, 1, bd, bg)
		chk := "○ "
		if *tg.checked {
			chk = "✓ "
		}
		canvas.LabelCenter(chk+tg.label, tr, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.text})
		if hitButton(canvas, tg.id, tr, tg.label) {
			*tg.checked = !*tg.checked
		}
		tx += tw + 8
	}

	bw := min(float32(138), (sec1.Width-44)/3)
	if state.paintDialogButton(canvas, shareExportFileID, gfx.Rect{X: sec1.X + 14, Y: btnY, Width: bw, Height: btnH},
		state.tr("Export Pack…", "导出分享包…"), true, false) {
		canvas.AfterPaint(func() {
			path, err := state.saveFileNative(app.SaveFileOptions{
				Title:         state.tr("Export VivaPad Share Pack", "导出 VivaPad 分享包"),
				SuggestedName: "team.vivapad-pack.json",
			})
			if err == nil && strings.TrimSpace(path) != "" {
				if serr := sharepack.SaveFile(path, state.buildSharePack()); serr != nil {
					state.sharePackUI.statusText = serr.Error()
				} else {
					state.sharePackUI.statusText = state.tr("Exported: ", "已导出：") + filepath.Base(path)
					state.showToast(state.tr("Share pack exported", "分享包已导出，可直接发群里"))
				}
			}
		})
	}
	if state.paintDialogButton(canvas, shareCopyJSONID, gfx.Rect{X: sec1.X + 22 + bw, Y: btnY, Width: bw, Height: btnH},
		state.tr("Copy JSON", "复制 JSON"), false, false) {
		raw, merr := sharepack.Marshal(state.buildSharePack())
		if merr != nil {
			state.sharePackUI.statusText = merr.Error()
		} else if cerr := app.SetClipboardText(string(raw)); cerr != nil {
			state.sharePackUI.statusText = cerr.Error()
		} else {
			state.sharePackUI.statusText = state.tr("Copied share pack JSON to clipboard", "已复制分享包 JSON 到剪贴板")
			state.showToast(state.sharePackUI.statusText)
		}
	}
	if state.paintDialogButton(canvas, shareImportFileID, gfx.Rect{X: sec1.X + 30 + 2*bw, Y: btnY, Width: bw, Height: btnH},
		state.tr("Import Pack…", "导入分享包…"), false, false) {
		canvas.AfterPaint(func() {
			paths, err := state.openFilesNative(app.OpenFileOptions{
				Title:         state.tr("Import VivaPad Share Pack", "导入 VivaPad 分享包"),
				AllowMultiple: false,
			})
			if err == nil && len(paths) > 0 {
				sum, ierr := state.importSharePackFromFile(paths[0])
				if ierr != nil {
					state.sharePackUI.statusText = ierr.Error()
					if sum != (sharepack.Summary{}) {
						state.sharePackUI.statusText = fmt.Sprintf(
							state.tr("Import stopped (%d themes, %d rule sets, %d snippets saved). %v", "导入中止（已保存 %d 套主题、%d 套规则集、%d 条片段）。%v"),
							sum.Themes, sum.LogRuleSets, sum.Snippets, ierr,
						)
					}
					return
				}
				state.sharePackUI.statusText = fmt.Sprintf(
					state.tr("Imported %d themes, %d rule sets, %d snippets", "已导入 %d 套主题、%d 套规则集、%d 条片段"),
					sum.Themes, sum.LogRuleSets, sum.Snippets,
				)
				state.showToast(state.sharePackUI.statusText)
			}
		})
	}

	// Section 2: Chroma XML Language Packs (pure Go, zero cgo)
	sec2 := gfx.Rect{X: box.X + 22, Y: sec1.Y + sec1.Height + gap, Width: w - 44, Height: sec2H}
	canvas.RoundedBorder(sec2, 10, 1, surface.border, surface.tile)
	installedPacks := len(syntax.LoadedLanguagePacks())
	canvas.Label(fmt.Sprintf(state.tr("2. Chroma XML Language Packs (%d installed)", "2. 纯 Go 语言包 · Chroma XML（已安装 %d 个）"), installedPacks),
		gfx.Rect{X: sec2.X + 14, Y: sec2.Y + 8, Width: sec2.Width - 168, Height: 18},
		gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.text})
	canvas.Label(canvas.FitLine(state.tr("Zero-cgo cross-platform syntax lexers stored in langpacks/*.xml", "无需编译或 cgo，安装后三端一致生效（存于 langpacks/*.xml）"), 10.5, gfx.WeightRegular, sec2.Width-168),
		gfx.Rect{X: sec2.X + 14, Y: sec2.Y + 28, Width: sec2.Width - 168, Height: 16},
		gfx.TextStyle{Size: 10.5, Color: palette.muted})
	if state.paintDialogButton(canvas, shareInstallLangID, gfx.Rect{X: sec2.X + sec2.Width - 144, Y: sec2.Y + (sec2H-btnH)/2, Width: 130, Height: btnH},
		state.tr("Install .xml…", "安装 .xml 语言包…"), false, false) {
		canvas.AfterPaint(state.requestInstallLanguagePack)
	}

	// Section 3: Serverless Config Sync Folder
	sec3 := gfx.Rect{X: box.X + 22, Y: sec2.Y + sec2.Height + gap, Width: w - 44, Height: sec3H}
	canvas.RoundedBorder(sec3, 10, 1, surface.border, surface.tile)
	canvas.Label(state.tr("3. Serverless Config Sync (iCloud / OneDrive / Git)", "3. 无服务配置同步目录（iCloud / OneDrive / Git 仓库）"),
		gfx.Rect{X: sec3.X + 14, Y: sec3.Y + 8, Width: sec3.Width - 28, Height: 18},
		gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.text})
	activeDir := defaultBaseConfigDir()
	if state.sessionPath != "" {
		activeDir = filepath.Dir(state.sessionPath)
	}
	syncBtnY := sec3.Y + sec3H - btnH - 8
	dirW := max(float32(40), sec3.Width-220)
	canvas.Label(fitMiddleMonoPath(activeDir, dirW-6, 10.5),
		gfx.Rect{X: sec3.X + 14, Y: syncBtnY + 4, Width: dirW, Height: 20},
		gfx.TextStyle{Size: 10.5, Mono: true, Color: palette.muted})
	if state.paintDialogButton(canvas, shareSyncChooseID, gfx.Rect{X: sec3.X + sec3.Width - 196, Y: syncBtnY, Width: 112, Height: btnH},
		state.tr("Choose Folder…", "选择目录…"), false, false) {
		canvas.AfterPaint(func() {
			if folder, err := state.openDirectoryNative(app.OpenDirectoryOptions{Title: state.tr("Choose Sync Config Folder", "选择配置同步目录")}); err == nil && strings.TrimSpace(folder) != "" {
				if serr := sharepack.SetSyncConfigDir(defaultBaseConfigDir(), folder); serr != nil {
					state.sharePackUI.statusText = serr.Error()
				} else {
					state.sharePackUI.statusText = state.tr("Sync folder saved (takes effect on next restart)", "已设置同步目录，下次重启生效")
					state.showToast(state.sharePackUI.statusText)
				}
			}
		})
	}
	if state.paintDialogButton(canvas, shareSyncResetID, gfx.Rect{X: sec3.X + sec3.Width - 78, Y: syncBtnY, Width: 64, Height: btnH},
		state.tr("Reset", "默认"), false, false) {
		if serr := sharepack.SetSyncConfigDir(defaultBaseConfigDir(), ""); serr != nil {
			state.sharePackUI.statusText = serr.Error()
		} else {
			state.sharePackUI.statusText = state.tr("Reset to default config folder", "已恢复默认配置目录")
		}
	}

	footerY := box.Y + h - btnH - 12
	if state.sharePackUI.statusText != "" {
		canvas.Label(canvas.FitLine(state.sharePackUI.statusText, 11, gfx.WeightMedium, w-140),
			gfx.Rect{X: box.X + 22, Y: footerY + 4, Width: w - 140, Height: 20},
			gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.accent})
	}
	if state.paintDialogButton(canvas, shareDoneID, gfx.Rect{X: box.X + w - 98, Y: footerY, Width: 76, Height: btnH},
		state.tr("Done", "完成"), false, false) {
		state.closeSharePackDialog()
	}
}

// fitMiddleMonoPath middle-truncates a path for monospace rendering so the
// trailing directory/filename stays legible without mid-glyph clipping.
func fitMiddleMonoPath(path string, maxW, fontSize float32) string {
	if path == "" || maxW <= 0 || fontSize <= 0 {
		return path
	}
	charW := fontSize * 0.64
	budget := int(maxW / charW)
	runes := []rune(path)
	if budget <= 0 || len(runes) <= budget {
		return path
	}
	if budget <= 5 {
		return string(runes[len(runes)-budget:])
	}
	head := max(1, (budget-1)/3)
	tail := budget - 1 - head
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}
