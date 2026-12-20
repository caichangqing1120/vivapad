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
	w := min(float32(580), max(340, size.Width-28))
	compact := size.Height < 420
	headerBottom := float32(68)
	sec1H := float32(120)
	subtitle := state.tr("Bundle themes, log rule sets, and snippets into one JSON file to share directly in chat.", "将主题、日志过滤规则集、代码片段打包为单个 JSON 文件，直接发到群里即可一键导入。")
	if compact {
		headerBottom = 56
		sec1H = 100
		subtitle = state.tr("Single-file bundle for chat sharing & config import/export.", "单文件群内分享包与配置导入导出。")
	}
	h := headerBottom + sec1H + 64
	if topMinY := state.customTitlebarTopClearance(canvas, 8); topMinY > 0 && size.Height > 0 {
		h = min(h, max(140, size.Height-topMinY-12))
	}
	box, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       sharePanelID,
		EscapeID:      shareCloseID,
		HeaderCloseID: shareCloseID,
		BackdropLabel: state.tr("Share Pack", "群内分享包"),
		Title:         state.tr("Share Pack (Import / Export)", "群内分享包（导入 / 导出）"),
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

	// Section 1: Bundle contents (pure import/export; sync folder lives in Preferences)
	sec1 := gfx.Rect{X: box.X + 22, Y: box.Y + headerBottom, Width: w - 44, Height: sec1H}
	canvas.RoundedBorder(sec1, 10, 1, surface.border, surface.tile)
	canvas.Label(state.tr("Single-File Group Share Pack (.vivapad-pack.json)", "群内分享包（.vivapad-pack.json）"),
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
		state.tr("Export Pack", "导出分享包"), true, false) {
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
		state.tr("Import Pack", "导入分享包"), false, false) {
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
