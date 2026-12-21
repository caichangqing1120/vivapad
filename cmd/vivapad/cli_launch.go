package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"vivapad/internal/buildinfo"
	"vivapad/internal/cliinstall"
	"vivapad/internal/document"
	"vivapad/internal/largefile"
	"vivapad/internal/texttools"
)

const installCLICommand = "Install 'vp' CLI"

const maxPipedStdinBytes = 16 << 20

type launchTarget struct {
	path string
	line int
	col  int
}

type launchPlan struct {
	targets         []launchTarget
	tearoffDraft    string
	help            bool
	version         bool
	newWindow       bool
	wait            bool
	registerShell   bool
	unregisterShell bool
	diff            bool
	merge           bool
	formatJSON      bool
	readStdin       bool
}

func fileExistsOnDisk(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// parseLaunchPlan parses power-user CLI flags (--diff, --json, -, file:line[:col])
// while leaving parseLaunchArguments unchanged for existing launch operand behavior.
func parseLaunchPlan(args []string, exists func(string) bool) launchPlan {
	if exists == nil {
		exists = fileExistsOnDisk
	}
	var plan launchPlan
	literalOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !literalOnly {
			switch arg {
			case "-h", "--help":
				plan.help = true
				return plan
			case "--version", "-V":
				plan.version = true
				continue
			case "--new-window":
				plan.newWindow = true
				continue
			case "-w", "--wait":
				plan.wait = true
				continue
			case "--":
				literalOnly = true
				continue
			case tearoffDraftFlag:
				if i+1 < len(args) {
					plan.tearoffDraft = args[i+1]
					i++
				}
				continue
			case "--diff":
				plan.diff = true
				continue
			case "--merge":
				plan.merge = true
				continue
			case "--json", "--format":
				plan.formatJSON = true
				continue
			case "--register-shell":
				plan.registerShell = true
				continue
			case "--unregister-shell":
				plan.unregisterShell = true
				continue
			case "-":
				plan.readStdin = true
				continue
			}
		}
		plan.targets = append(plan.targets, splitTargetLocation(arg, exists))
	}
	return plan
}

func runShellRegistrationCommand(plan launchPlan, registerFn, unregisterFn func() error) (bool, error) {
	if !plan.registerShell && !plan.unregisterShell {
		return false, nil
	}
	if plan.registerShell && plan.unregisterShell {
		return true, errors.New("--register-shell and --unregister-shell cannot be used together")
	}
	if plan.registerShell {
		if registerFn == nil {
			return true, nil
		}
		return true, registerFn()
	}
	if unregisterFn == nil {
		return true, nil
	}
	return true, unregisterFn()
}

func splitTargetLocation(raw string, exists func(string) bool) launchTarget {
	if exists != nil && exists(raw) {
		return launchTarget{path: raw}
	}
	// Try path:line:col or path:line when literal path does not exist.
	lastColon := strings.LastIndexByte(raw, ':')
	if lastColon <= 0 || lastColon == len(raw)-1 {
		return launchTarget{path: raw}
	}
	// Guard Windows drive letters like C:\foo
	if lastColon == 1 && len(raw) >= 2 && ((raw[0] >= 'a' && raw[0] <= 'z') || (raw[0] >= 'A' && raw[0] <= 'Z')) {
		return launchTarget{path: raw}
	}
	n1, err1 := strconv.Atoi(raw[lastColon+1:])
	if err1 != nil || n1 <= 0 {
		return launchTarget{path: raw}
	}
	prefix := raw[:lastColon]
	if secondColon := strings.LastIndexByte(prefix, ':'); secondColon > 1 {
		if n0, err0 := strconv.Atoi(prefix[secondColon+1:]); err0 == nil && n0 > 0 {
			cand := prefix[:secondColon]
			if exists == nil || exists(cand) || strings.ContainsAny(cand, `/\.`) {
				return launchTarget{path: cand, line: n0, col: n1}
			}
		}
	}
	return launchTarget{path: prefix, line: n1}
}

func (p launchPlan) paths() []string {
	if len(p.targets) == 0 {
		return nil
	}
	out := make([]string, len(p.targets))
	for i, t := range p.targets {
		out[i] = t.path
	}
	return out
}

func stdinIsPiped() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	mode := fi.Mode()
	if mode&os.ModeCharDevice != 0 {
		return false
	}
	// Pipes (`cmd | vp`) and file redirections (`vp < a.json`) both count as piped input.
	return mode&os.ModeNamedPipe != 0 || mode.IsRegular()
}

func readPipedStdin(r io.Reader, limit int64) (string, bool, error) {
	if r == nil {
		return "", false, nil
	}
	if limit <= 0 {
		limit = maxPipedStdinBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return "", false, err
	}
	truncated := int64(len(data)) > limit
	if truncated {
		data = data[:limit]
	}
	return string(data), truncated, nil
}

type launchStdinInput struct {
	piped          string
	pipedTruncated bool
	liveCold       bool
}

// resolveLaunchStdin decides how stdin is delivered for this invocation. Wait
// sessions always buffer stdin so the forwarded request carries the content
// before the target tab is registered for completion tracking.
func resolveLaunchStdin(plan launchPlan, r io.Reader) (launchStdinInput, error) {
	var in launchStdinInput
	if plan.wait {
		if plan.readStdin || (len(plan.targets) == 0 && stdinIsPiped()) {
			var err error
			in.piped, in.pipedTruncated, err = readPipedStdin(r, maxPipedStdinBytes)
			return in, err
		}
		return in, nil
	}
	if plan.readStdin && !plan.formatJSON {
		in.liveCold = true
		return in, nil
	}
	if plan.readStdin || (len(plan.targets) == 0 && stdinIsPiped()) {
		var err error
		in.piped, in.pipedTruncated, err = readPipedStdin(r, maxPipedStdinBytes)
		return in, err
	}
	return in, nil
}

func (state *model) applyLaunchPlan(plan launchPlan, stdinText string, stdinTruncated bool) *document.Document {
	return state.applyLaunchPlanWithTargets(plan, stdinText, stdinTruncated, nil)
}

// applyLaunchPlanWithTargets applies plan using already-resolved file target docs
// (when the caller opened them itself) and returns the stdin document if created.
func (state *model) applyLaunchPlanWithTargets(plan launchPlan, stdinText string, stdinTruncated bool, targetDocs []*document.Document) *document.Document {
	if plan.tearoffDraft != "" {
		state.applyTearoffDraft(plan.tearoffDraft)
		return nil
	}
	if stdinText != "" || (plan.wait && plan.readStdin) {
		doc := state.space.Current()
		if !state.space.IsSoleBlankUntitled() || doc.Editor.CanUndo() || doc.Editor.CanRedo() || state.isReadOnly(doc) || doc.Editor.CompositionActive() {
			doc = state.space.NewDocument()
		}
		textVal := stdinText
		if plan.formatJSON {
			if formatted, err := texttools.FormatJSON(textVal, "  "); err == nil {
				textVal = formatted
				state.languages[doc] = ".json"
			}
		}
		doc.Name = "stdin"
		doc.Editor.Insert(textVal)
		doc.Editor.ClearHistory()
		state.showInActivePane(doc)
		if stdinTruncated {
			state.notice = state.tr("Piped input truncated at 16 MiB", "管道输入超过 16 MiB，已截断显示")
		}
		return doc
	}
	if plan.merge && len(plan.targets) >= 2 {
		paths := make([]string, len(plan.targets))
		for i, t := range plan.targets {
			paths[i] = t.path
		}
		if err := state.mergeLogPathsSync(paths); err != nil {
			state.notice = err.Error()
		}
		return nil
	}
	if plan.diff && len(plan.targets) >= 2 {
		left, right := state.resolveDiffLaunchDocs(plan, targetDocs)
		if left != nil && right != nil {
			state.splitEnabled = true
			state.paneDocs[0] = left
			state.paneDocs[1] = right
			state.activePane = 0
			state.space.Select(state.documentIndex(left))
			state.command(compareSplitCommand)
		}
		return nil
	}
	if len(plan.targets) > 0 {
		last := plan.targets[len(plan.targets)-1]
		doc := state.findLaunchDocumentByPath(last.path)
		if doc == nil {
			for _, candidate := range state.space.Documents {
				if sameLaunchPath(state.persistentDocPath(candidate), last.path) {
					doc = candidate
					break
				}
			}
		}
		if doc == nil {
			return nil
		}
		if doc != state.space.Current() {
			state.space.Select(state.documentIndex(doc))
			state.activateOpenedDocument(doc)
		}
		if plan.formatJSON && !state.isReadOnly(doc) && doc.LargeFile() == nil && doc.Editor != nil {
			if formatted, err := texttools.FormatJSON(doc.Editor.String(), "  "); err == nil {
				if err := replaceDocumentText(doc, formatted); err == nil {
					state.languages[doc] = ".json"
				}
			}
		}
		if last.line > 0 && doc != nil {
			col := max(1, last.col)
			if doc.LargeFile() != nil {
				state.jumpLargeCol(doc, last.line, col, largefile.Match{})
			} else if doc.Editor != nil {
				if state.goToLineCol(doc, last.line, col) {
					if ed := state.codeEditor(); ed != nil {
						ed.Reveal(doc.Editor.ByteOffset(doc.Editor.Caret()))
					}
				}
			}
		}
	}
	return nil
}

// resolveDiffLaunchDocs picks the two documents for a --diff launch from the
// resolved request targets, then from paths opened in this window, and only
// falls back to the most recent tabs when no target docs are available.
func (state *model) resolveDiffLaunchDocs(plan launchPlan, targetDocs []*document.Document) (*document.Document, *document.Document) {
	if len(targetDocs) >= 2 {
		return targetDocs[len(targetDocs)-2], targetDocs[len(targetDocs)-1]
	}
	if docs := state.launchTargetDocuments(plan); len(docs) >= 2 {
		return docs[len(docs)-2], docs[len(docs)-1]
	}
	docs := state.space.Documents
	if len(docs) >= 2 {
		return docs[len(docs)-2], docs[len(docs)-1]
	}
	return nil, nil
}

func (state *model) launchTargetDocuments(plan launchPlan) []*document.Document {
	docs := make([]*document.Document, 0, len(plan.targets))
	for _, target := range plan.targets {
		if target.path == "" {
			continue
		}
		if doc := state.findLaunchDocumentByPath(target.path); doc != nil {
			docs = append(docs, doc)
		}
	}
	return docs
}

func shortCLIProfilePath(p, homeDir string) string {
	if strings.TrimSpace(homeDir) == "" {
		return p
	}
	cleanHome := filepath.Clean(homeDir)
	cleanPath := filepath.Clean(p)
	if rel, err := filepath.Rel(cleanHome, cleanPath); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		if rel == "." {
			return "~"
		}
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

func launchVersion() string {
	return "vivapad " + buildinfo.Version + "\n"
}

func formatCLIInstallNotice(res cliinstall.Result, chinese bool, homeDir string) string {
	tr := func(en, zh string) string {
		if chinese {
			return zh
		}
		return en
	}
	if res.PathConfigured {
		if len(res.UpdatedProfiles) == 1 && res.UpdatedProfiles[0] == `HKCU\Environment\Path` {
			return tr("Installed vp and added to user PATH (open a new terminal to use vp)",
				"已安装 vp 并自动加入用户 PATH（重开终端即可直接使用 vp）")
		}
		short := make([]string, len(res.UpdatedProfiles))
		for i, p := range res.UpdatedProfiles {
			short[i] = shortCLIProfilePath(p, homeDir)
		}
		return fmt.Sprintf(tr("Installed vp and updated %s (open a new terminal to use vp)",
			"已安装 vp 并自动写入 %s（重开终端即可直接使用 vp）"), strings.Join(short, ", "))
	}
	if res.AlreadyInPath {
		return fmt.Sprintf(tr("Installed vp at %s (PATH ready — run vp directly in terminal)",
			"已安装 vp 至 %s（PATH 已就绪，可直接在终端使用 vp）"), res.CommandPath)
	}
	dir := filepath.Dir(res.CommandPath)
	if res.ConfigError != "" {
		return fmt.Sprintf(tr("Installed vp at %s, but auto-PATH failed: %s (add %s to PATH)",
			"已安装 vp 至 %s，但自动配置 PATH 失败：%s（可手动将 %s 加入 PATH）"),
			res.CommandPath, res.ConfigError, dir)
	}
	return fmt.Sprintf(tr("Installed vp at %s (add %s to PATH)",
		"已安装 vp 命令至 %s（请将 %s 加入 PATH）"), res.CommandPath, dir)
}

func (state *model) installCLICommandAction() {
	exe, err := os.Executable()
	if err != nil {
		state.notice = err.Error()
		return
	}
	res, err := cliinstall.Install("", exe)
	if err != nil {
		state.notice = state.tr("CLI install failed: ", "安装 vp 命令失败：") + err.Error()
		state.showToast(state.notice)
		return
	}
	home, _ := os.UserHomeDir()
	msg := formatCLIInstallNotice(res, state.chineseUI, home)
	state.notice = msg
	state.showToast(msg)
}
