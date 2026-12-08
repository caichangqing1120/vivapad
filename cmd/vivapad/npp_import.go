package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"vivapad/internal/crashguard"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/nppimport"
	"vivapad/internal/preferences"
	"vivapad/internal/session"
	"vivapad/internal/syntax"
)

const nppImportCommand = "Import from Notepad++..."

type nppImportDialog struct {
	root                      *text.Editor
	directory, platform       string
	detected                  []string
	plan                      *nppimport.Plan
	policy                    nppimport.ConflictPolicy
	theme                     int
	targetTheme               preferences.Theme
	rows                      []nppimport.Item
	offset, visible, selected int
	job                       *nppImportJob
	result                    *nppimport.ApplyResult
	err                       error
	message, backupDir        string
	focus                     bool
}

type nppImportJob struct {
	applying bool
	done     chan struct{}
	ready    chan struct{}
	reply    nppImportReply
}

type nppImportReply struct {
	plan   *nppimport.Plan
	writer *nppImportWriter
	result *nppimport.ApplyResult
	err    error
}

// This is presentation-only: never use sanitized/truncated text as a path,
// configuration value, command ID, or key when reading/writing data.
func nppImportText(value string) string {
	var result []rune
	for _, r := range value {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if len(result) == 199 {
			return string(result) + "…"
		}
		result = append(result, r)
	}
	return string(result)
}

func (state *model) openNPPImportDialog() {
	if state.nppImport != nil {
		return
	}
	dialog := &nppImportDialog{root: text.NewEditor(""), selected: -1, focus: true, targetTheme: preferences.ClassicLight}
	switch state.renderTheme {
	case syntax.ModernDark:
		dialog.targetTheme = preferences.ModernDark
	case syntax.Monokai:
		dialog.targetTheme = preferences.Monokai
	}
	dialog.detected = nppimport.Detect()
	if len(dialog.detected) > 0 {
		dialog.directory = dialog.detected[0]
		dialog.root = text.NewEditor(dialog.directory)
	}
	state.nppImport = dialog
	state.menuOpen, state.menuOverflowOpen = -1, false
	state.calltip = nil
	state.invalidator.Invalidate()
}

func (state *model) closeNPPImportDialog() bool {
	if state.nppImport == nil {
		return true
	}
	if job := state.nppImport.job; job != nil && job.applying {
		return false
	}
	state.nppImport = nil
	state.requestNativeChooserFocus()
	return true
}

func (dialog *nppImportDialog) readFields() {
	if dialog.job != nil {
		return
	}
	if path := dialog.root.String(); path != dialog.directory {
		dialog.directory = path
		dialog.plan = nil
		dialog.rows = nil
		dialog.result = nil
		dialog.err = nil
		dialog.message = ""
		dialog.backupDir = ""
		dialog.offset = 0
		dialog.selected = -1
	}
}
func (dialog *nppImportDialog) textInput(id gfx.ID) *app.TextInput {
	if id == nppRootID && dialog.job == nil {
		return &app.TextInput{Editor: dialog.root}
	}
	return nil
}
func (dialog *nppImportDialog) canApply() bool {
	return dialog.job == nil && dialog.plan != nil && dialog.result == nil && (len(dialog.plan.UDLs) > 0 || len(dialog.plan.Shortcuts) > 0 || len(dialog.plan.Macros) > 0 || len(dialog.plan.RunCommands) > 0 || !dialog.plan.Preferences.Empty() || len(dialog.plan.Themes) > 0 || dialog.plan.Session != nil)
}

func (state *model) browseNPPImport() {
	dialog := state.nppImport
	if dialog == nil || dialog.job != nil {
		return
	}
	path, err := state.openDirectoryNative(app.OpenDirectoryOptions{Title: state.preferenceText(nppImportCommand), InitialDirectory: dialog.root.String()})
	if err == nil {
		dialog.root = text.NewEditor(path)
		dialog.readFields()
	} else if !errors.Is(err, app.ErrCanceled) {
		dialog.message = state.tr("Could not select directory.", "无法选择目录。")
		dialog.err = err
	}
}

func (state *model) startNPPImportJob(applying bool, run func() nppImportReply) {
	job := &nppImportJob{applying: applying, done: make(chan struct{}), ready: make(chan struct{})}
	state.nppImport.job = job
	wake := state.invalidator.Invalidate
	crashguard.Go(func() { job.reply = run(); close(job.ready); wake(); close(job.done) })
}

func (state *model) loadNPPImport() {
	dialog := state.nppImport
	if dialog == nil || dialog.job != nil {
		return
	}
	dialog.readFields()
	if strings.TrimSpace(dialog.directory) == "" {
		return
	}
	dialog.plan, dialog.rows, dialog.result, dialog.err = nil, nil, nil, nil
	dialog.message, dialog.backupDir = "", ""
	dialog.offset, dialog.selected = 0, -1
	directory, platform := dialog.directory, dialog.platform
	state.startNPPImportJob(false, func() nppImportReply {
		plan, err := nppimport.LoadWithOptions(directory, nppimport.LoadOptions{Platform: platform})
		if err == nil {
			explainNPPSessionPersistence(plan)
		}
		return nppImportReply{plan: plan, err: err}
	})
}
func (state *model) applyNPPImport() {
	dialog := state.nppImport
	if dialog == nil || dialog.job != nil {
		return
	}
	dialog.readFields()
	if !dialog.canApply() {
		return
	}
	writer := newNPPImportWriter(state, dialog.plan)
	plan := dialog.plan
	opts := nppimport.ApplyOptions{Conflict: dialog.policy, TargetTheme: dialog.targetTheme}
	if len(plan.Themes) > 0 {
		opts.ThemeName = plan.Themes[dialog.theme].Name
	}
	state.startNPPImportJob(true, func() nppImportReply {
		existing, err := writer.existing()
		if err != nil {
			return nppImportReply{writer: writer, err: err}
		}
		opts.Existing = existing
		result, err := nppimport.Apply(plan, writer, opts)
		return nppImportReply{writer: writer, result: &result, err: err}
	})
}

func (state *model) consumeNPPImportJob() {
	dialog := state.nppImport
	if dialog == nil || dialog.job == nil {
		return
	}
	select {
	case <-dialog.job.ready:
	default:
		return
	}
	job := dialog.job
	reply := job.reply
	dialog.job = nil
	dialog.err = reply.err
	if !job.applying {
		dialog.plan = reply.plan
		if reply.err != nil {
			dialog.message = state.tr("Could not load configuration. Choose a regular, accessible directory with valid XML files within the size limits; links are not allowed.", "无法加载配置。请选择可读取的普通目录，确保 XML 格式正确且未超过大小限制；不允许符号链接。")
			return
		}
		dialog.theme = 0
		for i, theme := range reply.plan.Themes {
			if theme.Name == "stylers.xml" {
				dialog.theme = i
			}
		}
		dialog.rows = nil
		for _, status := range []nppimport.Status{nppimport.Importable, nppimport.Degraded, nppimport.Skipped, nppimport.Unsupported} {
			for _, item := range reply.plan.Items {
				if item.Status == status {
					dialog.rows = append(dialog.rows, item)
				}
			}
		}
		return
	}
	dialog.result = reply.result
	writer := reply.writer
	if writer == nil {
		return
	}
	dialog.backupDir = writer.backupDir
	// Even a partially completed Apply must agree with the running instance.
	reloadErr := state.reloadNPPImport(writer)
	if dialog.err == nil && reloadErr != nil {
		dialog.err = reloadErr
	}
	if dialog.err != nil {
		if errors.Is(dialog.err, errNPPImportBusy) {
			dialog.message = state.tr("Another window is importing into this configuration. Try again after it finishes.", "另一个窗口正在导入到此配置目录，请在其完成后重试。")
			return
		}
		if writer.backupDir == "" {
			dialog.message = state.tr("Import failed before writing. Backup failed or target configuration could not be validated; no configuration was changed.", "写入前导入失败：备份失败或目标配置校验未通过；配置未被改写。")
		} else {
			pending := ""
			if reply.result != nil {
				for _, kind := range reply.result.Pending {
					if pending != "" {
						pending += ", "
					}
					pending += state.nppKindLabel(kind)
				}
			}
			if reloadErr != nil {
				if pending != "" {
					pending += ", "
				}
				pending += state.tr("refresh running instance", "刷新运行中的实例")
			}
			dialog.message = state.tr("Backed up; unfinished steps: ", "已备份，未完成的步骤：") + pending
		}
	} else {
		dialog.message = state.tr("Import completed. Settings are active now.", "导入完成，设置已立即生效。")
		state.showToast(dialog.message)
	}
}

func (state *model) nppStatusLabel(status nppimport.Status) string {
	switch status {
	case nppimport.Importable:
		return state.tr("Importable", "可导入")
	case nppimport.Degraded:
		return state.tr("Degraded", "降级")
	case nppimport.Skipped:
		return state.tr("Skipped", "跳过")
	default:
		return state.tr("Unsupported", "不支持")
	}
}
func (state *model) nppKindLabel(kind nppimport.Kind) string {
	switch kind {
	case nppimport.UDL:
		return state.tr("UDLs", "自定义语言")
	case nppimport.Shortcut:
		return state.tr("Shortcuts", "快捷键")
	case nppimport.Macro:
		return state.tr("Macros", "宏")
	case nppimport.RunCommand:
		return state.tr("Run commands", "运行命令")
	case nppimport.Preference:
		return state.tr("Preferences", "偏好设置")
	case nppimport.Session:
		return state.tr("Session", "会话")
	case nppimport.Theme:
		return state.tr("Theme", "主题")
	}
	return nppImportText(string(kind))
}
func (state *model) nppImportSummary(dialog *nppImportDialog) string {
	if job := dialog.job; job != nil {
		if job.applying {
			return state.tr("Importing…", "正在导入…")
		}
		return state.tr("Loading preview…", "正在加载预览…")
	}
	if result := dialog.result; result != nil {
		failed := 0
		if result.Failed != "" {
			failed = 1
		}
		return fmt.Sprintf(state.tr("Completed %d · Failed %d · Pending %d", "已完成 %d · 失败 %d · 待处理 %d"), len(result.Completed), failed, len(result.Pending))
	}
	if dialog.plan == nil {
		return state.tr("Load a preview before importing. Commands are imported as data only.", "请先加载预览，再确认导入。命令仅作为数据导入。")
	}
	counts := dialog.plan.Summary()
	return fmt.Sprintf("%s %d · %s %d · %s %d · %s %d", state.nppStatusLabel(nppimport.Importable), counts[nppimport.Importable], state.nppStatusLabel(nppimport.Degraded), counts[nppimport.Degraded], state.nppStatusLabel(nppimport.Skipped), counts[nppimport.Skipped], state.nppStatusLabel(nppimport.Unsupported), counts[nppimport.Unsupported])
}

// Keep source values intact; translate only the planner's explanatory text.
// Unrecognized validation details stay verbatim and pass through the sanitizer.
var nppImportReasonsZH = strings.NewReplacer(
	nppTransientSessionReason, "书签、光标选区和目录展开及选中状态会立即应用，但原生会话不会在重启后保留这些细节。",
	"path is relative, unsafe, or belongs to another platform (target ", "路径为相对路径、不安全或属于其他平台 (目标：",
	"path is not accessible on target ", "在目标平台无法访问路径：",
	"parent folder root is unavailable", "上级根目录不可用",
	"selected item has no available folder root", "所选项没有可用的根目录",
	"folder browser root", "文件夹浏览器根目录",
	"no verified VivaPad command mapping for ", "没有经过验证的 VivaPad 命令映射：",
	"native text-input binding is fixed and cannot be overridden", "系统文本快捷键固定，无法覆盖",
	"conflicts within import batch with ", "与本批次中的快捷键冲突：",
	"conflicts with default ", "与默认快捷键冲突：",
	"macro shortcut is not imported; named macro remains available for playback", "不导入宏的快捷键；仍可按名称回放宏",
	"Run shortcut is not imported; command remains available in Run menu", "不导入运行快捷键；命令仍可在运行菜单中使用",
	"preferences.State has no default encoding or default EOL field; format/encoding are not applied", "当前偏好不支持默认编码和换行符，不导入这些字段",
	"tab width must be between 1 and 16", "Tab 宽度必须在 1 到 16 之间",
	"invalid boolean value", "无效的布尔值",
	"no supported token colors", "没有支持的语法配色",
	"unsupported Run variable ", "不支持的运行变量：",
	"unsupported macro action", "不支持的宏操作",
	"existing name retained", "保留现有名称",
	"existing override retained; command IDs cannot be renamed", "保留现有覆盖；命令标识不能重命名",
	"existing language overwritten", "已覆盖现有语言",
	"existing item overwritten", "已覆盖现有条目",
	"renamed to ", "重命名为：",
	"unbound to allow ", "解除绑定以允许：",
	"Apply conflict policy required", "导入时按所选冲突策略处理",
	"invalid RGB color ignored", "已忽略无效的 RGB 颜色",
	"invalid colorStyle ignored", "已忽略无效的配色样式",
	"lexer-specific colors flattened; first token color retained", "合并不同语言的配色，保留首个语法配色",
	"per-token backgrounds are not supported", "不支持单独语法元素的背景色",
	"Keywords1..8 share one keyword color; keyword-group styles are lost", "Keywords1..8 共用一种颜色，不保留分组样式",
	"case-insensitive matching becomes case-sensitive", "忽略大小写匹配改为区分大小写",
	"line-comment position restrictions are lost", "不保留行注释位置限制",
	"keyword prefix matching becomes whole-word matching", "关键字前缀匹配改为整词匹配",
	"line-comment continuation/custom end rules are lost", "不保留行注释续行和自定义结束规则",
	"additional comment delimiters are lost", "不保留额外注释分隔符",
	"not represented: ", "不支持：",
	" (folding, number patterns or operator highlighting)", "（折叠、数字模式或操作符高亮）",
	"Windows executable/path/environment is not portable to ", "Windows 程序、路径或环境变量无法迁移到：",
	"shell operators are not supported by Run's direct execution", "运行命令不支持 Shell 操作符",
	" refers to VivaPad executable instead of Notepad++", " 将指向 VivaPad 程序",
)

func (state *model) nppImportReason(reason string) string {
	reason = nppImportText(reason)
	return nppImportText(state.tr(reason, nppImportReasonsZH.Replace(reason)))
}

const nppTransientSessionReason = "Bookmarks, cursor selections and expanded/selected folders apply now; native sessions do not retain these details after restart."

func explainNPPSessionPersistence(plan *nppimport.Plan) {
	if plan.Session == nil {
		return
	}
	transient := map[string]bool{}
	for _, files := range [][]session.NPPFile{plan.Session.Main, plan.Session.Sub} {
		for _, file := range files {
			if len(file.Marks) > 0 || file.StartPos != 0 || file.EndPos != 0 {
				transient[file.Path] = true
			}
		}
	}
	for _, folder := range plan.Session.FolderRoots {
		if len(folder.Expanded) > 0 || plan.Session.FolderSelected != "" {
			transient[folder.Path] = true
		}
	}
	for i := range plan.Items {
		item := &plan.Items[i]
		if item.Kind == nppimport.Session && transient[item.Name] && item.Status == nppimport.Importable {
			item.Status = nppimport.Degraded
			if item.Reason != "" {
				item.Reason += "; "
			}
			item.Reason += nppTransientSessionReason
		}
	}
}
