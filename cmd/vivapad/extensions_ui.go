package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/buildinfo"
	"vivapad/internal/document"
	"vivapad/internal/extension"
	"vivapad/internal/external"
	"vivapad/internal/workbench"
)

const extensionsCommand = "Extensions..."

var chooseImportExtension = func(title string) (string, error) {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: title, AllowMultiple: false})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", app.ErrCanceled
	}
	return paths[0], nil
}

func (state *model) chooseImportExtensionNative(title string) (string, error) {
	done, ok := state.beginNativePicker()
	if !ok {
		return "", app.ErrCanceled
	}
	defer done()
	return chooseImportExtension(title)
}

var (
	extensionsPanelID       = tree.ID(page, "extensions-panel")
	extensionsHeaderCloseID = tree.ID(page, "extensions-header-close")
	extensionsCloseID       = tree.ID(page, "extensions-close")
	extReloadID             = tree.ID(page, "extensions-reload")
	extOpenFolderID         = tree.ID(page, "extensions-open-folder")
	extResetGrantsID        = tree.ID(page, "extensions-reset-grants")
	extInstallSamplesID     = tree.ID(page, "extensions-install-samples")
	extImportID             = tree.ID(page, "extensions-import")
	extRunScope             = tree.Sub(page, tree.Name("extensions-run"))
	extRemoveScope          = tree.Sub(page, tree.Name("extensions-remove"))
	extConsentListID        = tree.ID(page, "extensions-consent-list")
	extConsentOnceID        = tree.ID(page, "extensions-consent-once")
	extConsentAlwaysID      = tree.ID(page, "extensions-consent-always")
	extConsentDenyID        = tree.ID(page, "extensions-consent-deny")
)

type extConsentRequest struct {
	ext extension.LoadedExtension
	cmd extension.CommandSpec
}

type extRunJob struct {
	doc         *document.Document
	ext         extension.LoadedExtension
	cmd         extension.CommandSpec
	inputKind   string
	inputStart  int
	inputEnd    int
	snapshotDoc string
	docEOL      string
	cancel      context.CancelFunc
	reply       chan extRunReply
}

type extRunReply struct {
	result extension.InvokeResult
	stderr string
	err    error
}

type extensionUIState struct {
	open           bool
	extDir         string
	runner         *extension.Runner
	grants         *extension.GrantStore
	exts           []extension.LoadedExtension
	loadErrs       []extension.LoadError
	pending        *extConsentRequest
	job            *extRunJob
	consentOffset  int
	consentVisible int
	offset         int
	notice         string
	lastLogTitle   string
	lastLogBody    string
	lastLogErr     bool
}

type extRow struct {
	ext     *extension.LoadedExtension
	cmd     *extension.CommandSpec
	loadErr *extension.LoadError
	title   string
	detail  string
}

func (state *model) ensureExtensions() *extensionUIState {
	if state.extensions == nil {
		layout := state.storageLayout()
		extDir := layout.ExtensionsDir()
		// Permission grants are machine-local: never place them in the portable
		// settings/sync directory.
		grantsPath := layout.ExtensionGrantsFile()
		if extDir == "" && state.preferencesPath != "" {
			configDir := filepath.Dir(state.preferencesPath)
			extDir = filepath.Join(configDir, "extensions")
			grantsPath = filepath.Join(configDir, "extension-grants.json")
		}
		grants, _ := extension.LoadGrants(grantsPath)
		state.extensions = &extensionUIState{
			extDir: extDir,
			runner: extension.NewRunner(),
			grants: grants,
		}
	}
	return state.extensions
}

func (state *model) openExtensionsDialog() {
	es := state.ensureExtensions()
	es.open = true
	es.pending = nil
	state.reloadExtensions()
	state.invalidator.Invalidate()
}

func (state *model) closeExtensionsDialog() {
	if state.extensions == nil {
		return
	}
	state.extensions.open = false
	state.extensions.pending = nil
	state.requestEditorCommandFocus()
	state.invalidator.Invalidate()
}

func (state *model) closeExtensionsRuntime() {
	if state.extensions == nil {
		return
	}
	if state.extensions.job != nil {
		state.extensions.job.cancel()
		state.extensions.job = nil
	}
	if state.extensions.runner != nil {
		state.extensions.runner.Close()
	}
}

func (state *model) reloadExtensions() {
	es := state.ensureExtensions()
	es.exts, es.loadErrs = extension.Discover(es.extDir)
	es.offset = 0
}

func (state *model) runExtensionOrPrompt(ext extension.LoadedExtension, cmd extension.CommandSpec) {
	es := state.ensureExtensions()
	if es.job != nil {
		es.notice = state.tr("An extension is already running", "已有扩展正在运行中")
		return
	}
	if len(cmd.Permissions) > 0 && !es.grants.Check(ext, cmd.ID) {
		es.consentOffset = 0
		es.pending = &extConsentRequest{ext: ext, cmd: cmd}
		state.invalidator.Invalidate()
		return
	}
	state.startExtensionJob(ext, cmd)
}

func (state *model) grantAndRunExtension(always bool) {
	es := state.ensureExtensions()
	if es.pending == nil {
		return
	}
	ext, cmd := es.pending.ext, es.pending.cmd
	es.pending = nil
	if always {
		if err := es.grants.GrantAlways(ext, cmd); err != nil {
			es.notice = state.tr("Could not save permission grant: ", "无法保存授权：") + err.Error()
			return
		}
	} else {
		es.grants.GrantOnce(ext, cmd.ID)
	}
	state.startExtensionJob(ext, cmd)
}

func (state *model) denyExtensionConsent() {
	es := state.ensureExtensions()
	es.pending = nil
	es.notice = state.tr("Extension permission denied", "已拒绝扩展授权")
	state.invalidator.Invalidate()
}

func (state *model) startExtensionJob(ext extension.LoadedExtension, cmd extension.CommandSpec) {
	es := state.ensureExtensions()
	doc := state.space.Current()
	if doc.LargeFile() != nil || doc.Lightweight() {
		es.notice = state.tr("Extensions are unavailable for large files", "大文件暂不支持外部扩展")
		es.grants.ConsumeOnce(ext, cmd.ID)
		return
	}
	if state.isReadOnly(doc) && (cmd.HasPermission("write_selection") || cmd.HasPermission("write_document")) {
		es.notice = state.preferenceText("Read-only document")
		es.grants.ConsumeOnce(ext, cmd.ID)
		return
	}
	value := doc.Editor.String()
	sel := doc.Editor.Selection()
	start, end := doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
	eolStr := docEOLString(doc.LineEnding())
	eolName := "lf"
	switch doc.LineEnding() {
	case document.CRLF:
		eolName = "crlf"
	case document.CR:
		eolName = "cr"
	}

	inputKind := "none"
	inputText := ""
	inStart, inEnd := 0, len(value)
	canReadSel := cmd.HasPermission("read_selection")
	canReadDoc := cmd.HasPermission("read_document")

	switch {
	case cmd.Input == "document" && canReadDoc:
		inputKind = "document"
		inputText = strings.ReplaceAll(value, "\n", eolStr)
	case start != end && canReadSel:
		inputKind = "selection"
		inputText = strings.ReplaceAll(value[start:end], "\n", eolStr)
		inStart, inEnd = start, end
	case canReadDoc:
		inputKind = "document"
		inputText = strings.ReplaceAll(value, "\n", eolStr)
	case canReadSel && cmd.Input == "selection_or_document":
		// If selection empty but only read_selection allowed, pass empty selection.
		inputKind = "selection"
		inStart, inEnd = start, end
	}

	ctxPath := ""
	if cmd.HasPermission("read_path") {
		ctxPath = doc.Path
	}

	req := extension.InvokeRequest{
		V:       extension.ProtocolVersion,
		Type:    "invoke",
		ID:      fmt.Sprintf("call-%d", doc.Editor.RuneCount()),
		Command: cmd.ID,
		Context: extension.InvokeContext{
			AppVersion: buildVersionLabel(),
			Platform:   runtime.GOOS,
			Language:   state.languageFor(doc),
			EOL:        eolName,
			Encoding:   "utf-8",
			Path:       ctxPath,
		},
		Input: extension.InvokeInput{
			Kind:  inputKind,
			Text:  inputText,
			Start: inStart,
			End:   inEnd,
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &extRunJob{
		doc:         doc,
		ext:         ext,
		cmd:         cmd,
		inputKind:   inputKind,
		inputStart:  inStart,
		inputEnd:    inEnd,
		snapshotDoc: value,
		docEOL:      eolStr,
		cancel:      cancel,
		reply:       make(chan extRunReply, 1),
	}
	es.job = job
	es.notice = state.tr("Running extension: ", "正在运行扩展：") + cmd.Title.Display(state.chineseUI)
	wake := state.invalidator.Invalidate

	crashguard.Go(func() {
		res, stderr, err := es.runner.Invoke(ctx, ext, cmd, req)
		job.reply <- extRunReply{result: res, stderr: stderr, err: err}
		wake()
	})
	state.invalidator.Invalidate()
}

func docEOLString(eol document.LineEnding) string {
	switch eol {
	case document.CRLF:
		return "\r\n"
	case document.CR:
		return "\r"
	default:
		return "\n"
	}
}

func buildVersionLabel() string {
	v := strings.TrimPrefix(buildinfo.Version, "v")
	if v == "" {
		return "v0.1.0"
	}
	return "v" + v
}

func (state *model) consumeExtensionResult() {
	es := state.extensions
	if es == nil || es.job == nil {
		return
	}
	job := es.job
	select {
	case reply := <-job.reply:
		es.job = nil
		job.cancel()
		es.grants.ConsumeOnce(job.ext, job.cmd.ID)

		if reply.err != nil {
			msg := reply.err.Error()
			if tail := extension.SanitizeMessage(reply.stderr); tail != "" {
				msg += " (" + tail + ")"
			}
			es.lastLogTitle = job.cmd.Title.Display(state.chineseUI)
			es.lastLogBody = msg
			es.lastLogErr = true
			es.notice = msg
			state.notice = msg
			state.invalidator.Invalidate()
			return
		}

		if state.documentIndex(job.doc) < 0 {
			es.notice = state.tr("Target document was closed", "目标文档已关闭")
			state.invalidator.Invalidate()
			return
		}
		if job.doc.Editor.String() != job.snapshotDoc {
			msg := state.tr("Document changed while extension was running; retry", "扩展运行期间文档已修改，请重试")
			es.notice = msg
			state.notice = msg
			state.invalidator.Invalidate()
			return
		}

		if job.cmd.HasPermission("write_selection") || job.cmd.HasPermission("write_document") {
			sourceSlice := job.snapshotDoc[job.inputStart:job.inputEnd]
			physicalSource := strings.ReplaceAll(sourceSlice, "\n", job.docEOL)
			updated, changed, err := extension.ApplyEdits(physicalSource, reply.result, job.docEOL)
			if err != nil {
				es.notice = err.Error()
				state.notice = err.Error()
				state.invalidator.Invalidate()
				return
			}
			if changed {
				title := job.cmd.Title.Display(state.chineseUI)
				applied, err := applyToolReplacement(job.doc, title, job.snapshotDoc, job.inputStart, job.inputEnd, updated)
				if err != nil {
					es.notice = err.Error()
					state.notice = err.Error()
					state.invalidator.Invalidate()
					return
				}
				es.notice = applied
			}
		}

		if len(reply.result.Decorations) > 0 && job.doc != nil {
			decs := make([]workbench.LineDecoration, len(reply.result.Decorations))
			for i, d := range reply.result.Decorations {
				decs[i] = workbench.LineDecoration{Line: d.Line, Badge: d.Badge, Color: d.Color, Hover: d.Hover}
			}
			state.ensureWorkbench().SetDecorations(documentDecorationKey(job.doc), "ext:"+job.ext.Manifest.ID, decs)
		}
		if panel := reply.result.Panel; panel != nil {
			var pb strings.Builder
			fmt.Fprintf(&pb, "# %s\n\n", panel.Title)
			if panel.Kind == "table" && len(panel.Columns) > 0 {
				pb.WriteString("| " + strings.Join(panel.Columns, " | ") + " |\n")
				pb.WriteString("|" + strings.Repeat(" :--- |", len(panel.Columns)) + "\n")
				for _, row := range panel.Rows {
					pb.WriteString("| " + strings.Join(row, " | ") + " |\n")
				}
			} else {
				pb.WriteString(panel.Content)
				if !strings.HasSuffix(panel.Content, "\n") {
					pb.WriteByte('\n')
				}
			}
			state.openNamedScratchTab(panel.Title+".md", pb.String(), ".md")
		}

		if msg := extension.SanitizeMessage(reply.result.Message); msg != "" {
			es.lastLogTitle = job.cmd.Title.Display(state.chineseUI)
			es.lastLogBody = msg
			es.lastLogErr = false
			es.notice = msg
			state.notice = msg
			state.showToast(msg)
		} else if reply.result.Status == "noop" {
			es.lastLogTitle = job.cmd.Title.Display(state.chineseUI)
			es.lastLogBody = state.tr("No changes", "内容无变化")
			es.lastLogErr = false
			es.notice = state.tr("No changes", "内容无变化")
		} else {
			es.lastLogTitle = job.cmd.Title.Display(state.chineseUI)
			es.lastLogBody = state.tr("Completed successfully", "执行完成")
			es.lastLogErr = false
		}
		if tail := extension.SanitizeMessage(reply.stderr); tail != "" {
			es.lastLogBody += " | stderr: " + tail
		}
		es.open = false
		state.requestEditorCommandFocus()
		state.invalidator.Invalidate()
	default:
	}
}

func (state *model) buildExtensionRows() []extRow {
	es := state.ensureExtensions()
	var rows []extRow
	for i := range es.exts {
		ext := &es.exts[i]
		for j := range ext.Manifest.Commands {
			cmd := &ext.Manifest.Commands[j]
			rows = append(rows, extRow{
				ext:    ext,
				cmd:    cmd,
				title:  cmd.Title.Display(state.chineseUI),
				detail: ext.Manifest.Name + " · v" + ext.Manifest.Version,
			})
		}
	}
	for i := range es.loadErrs {
		le := &es.loadErrs[i]
		rows = append(rows, extRow{
			loadErr: le,
			title:   filepath.Base(le.Dir),
			detail:  le.Err.Error(),
		})
	}
	return rows
}

func (state *model) paintExtensionsDialog(canvas *gfx.Canvas, size gfx.Size) {
	es := state.ensureExtensions()
	if !es.open {
		return
	}
	palette := state.palette()
	if es.pending != nil {
		state.paintExtensionConsentDialog(canvas, size, palette)
		return
	}
	shell, closeShell, closed := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       extensionsPanelID,
		EscapeID:      extensionsCloseID,
		HeaderCloseID: extensionsHeaderCloseID,
		BackdropLabel: state.tr("Extensions", "扩展管理"),
		Title:         state.tr("External Extensions", "外部扩展管理"),
		Width:         min(float32(720), max(0, size.Width-24)),
		Height:        min(float32(510), max(0, size.Height-32)),
		BackdropColor: gfx.RGBA(0, 0, 0, 0.30),
		TrapFocus:     true,
		OnClose:       state.closeExtensionsDialog,
	})
	if closed {
		return
	}
	defer closeShell()
	x, y, width, height := shell.X, shell.Y, shell.Width, shell.Height

	rx := x + 20
	reloadLabel := state.tr("Reload", "刷新")
	reloadW := state.settingsButtonWidth(canvas, reloadLabel)
	if state.settingsButton(canvas, extReloadID, gfx.Rect{X: rx, Y: y + 48, Width: reloadW, Height: 26}, reloadLabel, false) {
		state.reloadExtensions()
	}
	rx += reloadW + 8

	folderLabel := state.tr("Open Folder", "打开扩展目录")
	folderW := state.settingsButtonWidth(canvas, folderLabel)
	if state.settingsButton(canvas, extOpenFolderID, gfx.Rect{X: rx, Y: y + 48, Width: folderW, Height: 26}, folderLabel, false) {
		if es.extDir != "" {
			_ = os.MkdirAll(es.extDir, 0700)
			_ = external.OpenFolder(es.extDir)
		}
	}
	rx += folderW + 8

	resetLabel := state.tr("Reset Grants", "重置授权")
	resetW := state.settingsButtonWidth(canvas, resetLabel)
	if state.settingsButton(canvas, extResetGrantsID, gfx.Rect{X: rx, Y: y + 48, Width: resetW, Height: 26}, resetLabel, false) {
		_ = es.grants.ResetAll()
		es.notice = state.tr("Extension permission grants reset", "已重置所有扩展授权")
	}
	rx += resetW + 8

	samplesLabel := state.tr("Install Samples", "安装示例扩展")
	samplesW := state.settingsButtonWidth(canvas, samplesLabel)
	if state.settingsButton(canvas, extInstallSamplesID, gfx.Rect{X: rx, Y: y + 48, Width: samplesW, Height: 26}, samplesLabel, false) {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			es.notice = exeErr.Error()
		} else if err := extension.InstallSamples(es.extDir, exe); err != nil {
			es.notice = err.Error()
		} else {
			state.reloadExtensions()
			es.notice = state.tr("Installed built-in sample tools (SQL, Cron, cURL)", "已安装内置示例扩展（SQL、Cron、cURL）")
		}
	}
	rx += samplesW + 8

	importLabel := state.tr("Import...", "导入…")
	importW := state.settingsButtonWidth(canvas, importLabel)
	if rx+importW <= x+width-20 {
		if state.settingsButton(canvas, extImportID, gfx.Rect{X: rx, Y: y + 48, Width: importW, Height: 26}, importLabel, false) {
			canvas.AfterPaint(func() {
				chosen, err := state.chooseImportExtensionNative(state.tr("Select manifest.json or extension folder", "选择 manifest.json 或扩展目录"))
				if err != nil {
					if !errors.Is(err, app.ErrCanceled) {
						es.notice = err.Error()
					}
				} else if id, err := extension.ImportExtension(es.extDir, chosen); err != nil {
					es.notice = err.Error()
				} else {
					state.reloadExtensions()
					es.notice = state.tr("Imported extension: ", "已导入扩展：") + id
				}
			})
		}
	}

	logBoxH := float32(46)
	listY := y + 84
	listH := max(60, height-142-logBoxH)
	rows := state.buildExtensionRows()
	if len(rows) == 0 {
		empty := state.tr("No extensions installed yet — click Install Samples or Import", "暂无外部扩展，可点击“安装示例扩展”或“导入…”")
		state.interfaceLabel(canvas, empty, gfx.Rect{X: x + 20, Y: listY + 12, Width: width - 40, Height: 24}, palette.muted, 12)
	} else {
		rowH := float32(34)
		visible := max(1, int(listH/rowH))
		es.offset = min(es.offset, max(0, len(rows)-visible))
		runLabel := state.tr("Run", "运行")
		remLabel := state.tr("Remove", "移除")
		runW := state.settingsButtonWidth(canvas, runLabel)
		remW := state.settingsButtonWidth(canvas, remLabel)
		removedID := ""
		for row := 0; row < visible && es.offset+row < len(rows); row++ {
			idx := es.offset + row
			item := rows[idx]
			ry := listY + float32(row)*rowH
			bounds := gfx.Rect{X: x + 16, Y: ry, Width: width - 32, Height: rowH - 2}
			canvas.Rounded(bounds, 6, palette.dock)
			textW := bounds.Width - runW - remW - 32
			if item.loadErr != nil {
				state.interfaceLabel(canvas, item.title+": "+item.detail, gfx.Rect{X: bounds.X + 10, Y: bounds.Y + 4, Width: bounds.Width - 20, Height: 24}, palette.danger, 11)
				continue
			}
			canvas.Label(canvas.FitLine(item.title, 12, gfx.WeightMedium, textW), gfx.Rect{X: bounds.X + 10, Y: bounds.Y + 2, Width: textW, Height: 16}, gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: palette.text})
			canvas.Label(canvas.FitLine(item.detail, 10, gfx.WeightRegular, textW), gfx.Rect{X: bounds.X + 10, Y: bounds.Y + 17, Width: textW, Height: 14}, gfx.TextStyle{Size: 10, Color: palette.muted})
			remRect := gfx.Rect{X: bounds.X + bounds.Width - remW - 8, Y: bounds.Y + 3, Width: remW, Height: 26}
			if state.settingsButton(canvas, extRemoveScope.At(idx), remRect, remLabel, false) {
				removedID = item.ext.Manifest.ID
			}
			runRect := gfx.Rect{X: remRect.X - runW - 6, Y: bounds.Y + 3, Width: runW, Height: 26}
			if state.settingsButton(canvas, extRunScope.At(idx), runRect, runLabel, true) {
				state.runExtensionOrPrompt(*item.ext, *item.cmd)
			}
		}
		if removedID != "" {
			if err := extension.RemoveExtension(es.extDir, removedID); err != nil {
				es.notice = err.Error()
			} else {
				state.reloadExtensions()
				es.notice = state.tr("Removed extension: ", "已移除扩展：") + removedID
			}
		}
	}

	logBox := gfx.Rect{X: x + 16, Y: y + height - 50 - logBoxH, Width: width - 32, Height: logBoxH}
	canvas.RoundedBorder(logBox, 6, 1, palette.border, palette.dock)
	logTitle := state.tr("Last Output / Log", "最近输出 / 错误日志")
	if es.lastLogTitle != "" {
		logTitle += " · " + es.lastLogTitle
	}
	logColor := palette.muted
	logText := state.tr("Run an extension to see output or error details here.", "运行任意扩展后，此处将显示最近一次执行结果或错误日志。")
	if es.lastLogBody != "" {
		logText = es.lastLogBody
		logColor = palette.text
		if es.lastLogErr {
			logColor = palette.danger
		}
	}
	canvas.Label(canvas.FitLine(logTitle, 10.5, gfx.WeightMedium, logBox.Width-16), gfx.Rect{X: logBox.X + 8, Y: logBox.Y + 4, Width: logBox.Width - 16, Height: 16}, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightMedium, Color: palette.muted})
	canvas.Label(canvas.FitLine(logText, 11, gfx.WeightRegular, logBox.Width-16), gfx.Rect{X: logBox.X + 8, Y: logBox.Y + 21, Width: logBox.Width - 16, Height: 18}, gfx.TextStyle{Size: 11, Color: logColor})

	footerY := y + height - 42
	canvas.Fill(gfx.Rect{X: x + 1, Y: footerY - 6, Width: width - 2, Height: 1}, palette.border)
	closeLabel := state.tr("Close", "关闭")
	closeW := state.settingsButtonWidth(canvas, closeLabel)
	noticeW := width - closeW - 52
	if es.notice != "" && noticeW > 40 {
		state.interfaceLabel(canvas, es.notice, gfx.Rect{X: x + 20, Y: footerY, Width: noticeW, Height: 26}, palette.muted, 11)
	}
	if state.settingsButton(canvas, extensionsCloseID, gfx.Rect{X: x + width - closeW - 20, Y: footerY, Width: closeW, Height: 28}, closeLabel, false) {
		state.closeExtensionsDialog()
	}
}

func (state *model) paintExtensionConsentDialog(canvas *gfx.Canvas, size gfx.Size, palette *themePalette) {
	req := state.extensions.pending
	shell, closeShell, _ := state.beginModalShell(canvas, size, modalShellSpec{
		PanelID:       extensionsPanelID,
		EscapeID:      extConsentDenyID,
		BackdropLabel: state.tr("Extensions", "扩展管理"),
		Title:         state.tr("Authorize Extension Execution", "确认扩展权限"),
		Width:         min(float32(560), max(0, size.Width-24)),
		Height:        360,
		BackdropColor: gfx.RGBA(0, 0, 0, 0.30),
		TrapFocus:     true,
	})
	defer closeShell()
	x, y, width, height := shell.X, shell.Y, shell.Width, shell.Height
	meta := fmt.Sprintf("%s (v%s) — %s", req.ext.Manifest.Name, req.ext.Manifest.Version, req.cmd.Title.Display(state.chineseUI))
	state.interfaceLabel(canvas, canvas.FitLine(meta, state.interfaceSize(12), gfx.WeightRegular, width-40), gfx.Rect{X: x + 20, Y: y + 42, Width: width - 40, Height: 20}, palette.text, 12)
	state.interfaceLabel(canvas, canvas.FitLine(req.ext.Executable, state.interfaceSize(10), gfx.WeightRegular, width-40), gfx.Rect{X: x + 20, Y: y + 64, Width: width - 40, Height: 18}, palette.muted, 10)

	warn := state.tr(
		"VivaPad limits document data at protocol level. OS network, process and disk access has no enforced sandbox.",
		"VivaPad 在协议层限制文档数据传递。系统层无强制沙箱，不限制联网、子进程或磁盘访问。",
	)
	warnSize := state.interfaceSize(11)
	warnLineH := max(float32(17), warnSize+3)
	warnLines := canvas.WrapLines(nil, warn, warnSize, gfx.WeightRegular, width-40, 8)
	warnH := float32(len(warnLines)) * warnLineH
	warnY := y + height - 54 - warnH
	list := gfx.Rect{X: x + 20, Y: y + 112, Width: width - 40, Height: warnY - (y + 112) - 12}
	es := state.extensions
	rowH := max(float32(22), state.interfaceSize(11)+6)
	es.consentVisible = max(1, int((list.Height-8)/rowH))
	es.consentOffset = min(max(0, es.consentOffset), max(0, len(req.cmd.Permissions)-es.consentVisible))
	heading := fmt.Sprintf(state.tr("Permissions (%d)", "权限（%d）"), len(req.cmd.Permissions))
	if len(req.cmd.Permissions) > es.consentVisible {
		heading += fmt.Sprintf(" · %d–%d / %d", es.consentOffset+1, min(len(req.cmd.Permissions), es.consentOffset+es.consentVisible), len(req.cmd.Permissions))
	}
	state.interfaceLabel(canvas, heading, gfx.Rect{X: x + 20, Y: y + 88, Width: width - 40, Height: 20}, palette.text, 11)
	canvas.RoundedBorder(list, 6, 1, palette.border, state.settingsColors().tile)
	canvas.HitWithOptions(extConsentListID, list, state.tr("Permissions, scroll or use arrow and page keys", "权限列表，可用滚轮、方向键或翻页键滚动"), gfx.HitOptions{Role: gfx.RoleGroup})
	for row := 0; row < es.consentVisible && es.consentOffset+row < len(req.cmd.Permissions); row++ {
		perm := req.cmd.Permissions[es.consentOffset+row]
		color, suffix := palette.text, ""
		if extension.IsHighRiskPermission(perm) {
			color = palette.danger
			suffix = state.tr(" (high risk)", "（高风险）")
		}
		state.interfaceLabel(canvas, "• "+perm+suffix, gfx.Rect{X: list.X + 8, Y: list.Y + 4 + float32(row)*rowH, Width: list.Width - 16, Height: rowH}, color, 11)
	}
	for i, line := range warnLines {
		canvas.Label(line, gfx.Rect{X: x + 20, Y: warnY + float32(i)*warnLineH, Width: width - 40, Height: warnLineH}, gfx.TextStyle{Size: warnSize, Color: palette.warning})
	}

	denyLabel := state.tr("Deny", "拒绝")
	onceLabel := state.tr("Allow Once", "仅本次允许")
	alwaysLabel := state.tr("Always Allow", "始终允许")
	denyW := state.settingsButtonWidth(canvas, denyLabel)
	onceW := state.settingsButtonWidth(canvas, onceLabel)
	alwaysW := state.settingsButtonWidth(canvas, alwaysLabel)

	bx := x + width - 20 - denyW
	if state.settingsButton(canvas, extConsentDenyID, gfx.Rect{X: bx, Y: y + height - 42, Width: denyW, Height: 28}, denyLabel, false) {
		state.denyExtensionConsent()
		return
	}
	bx -= 8 + onceW
	if state.settingsButton(canvas, extConsentOnceID, gfx.Rect{X: bx, Y: y + height - 42, Width: onceW, Height: 28}, onceLabel, false) {
		state.grantAndRunExtension(false)
		return
	}
	bx -= 8 + alwaysW
	if state.settingsButton(canvas, extConsentAlwaysID, gfx.Rect{X: bx, Y: y + height - 42, Width: alwaysW, Height: 28}, alwaysLabel, true) {
		state.grantAndRunExtension(true)
		return
	}
}
