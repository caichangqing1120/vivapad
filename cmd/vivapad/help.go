package main

import (
	"encoding/hex"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

const (
	noHelp uint8 = iota
	aboutHelp
	debugHelp
)

const (
	aboutHelpCommand       = "About VivaPad"
	debugHelpCommand       = "Debug Info..."
	projectPageHelpCommand = "Project Page"
	userGuideHelpCommand   = "User Guide"
	commandLineHelpCommand = "Command Line Arguments..."
	columnModeHelpCommand  = "Column Mode Help"
	projectPageURL         = "https://github.com/caichangqing1120/vivapad"
	userGuideURL           = projectPageURL + "/blob/main/README.md#current-behavior"
	commandLineHelpURL     = projectPageURL + "/blob/main/README.md#command-line-arguments"
	columnModeHelpURL      = projectPageURL + "/blob/main/README.md#column-selection"
)

var buildVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][a-zA-Z0-9.+-]{1,64})?$`)
var goVersionPattern = regexp.MustCompile(`^go[0-9]+\.[0-9]+(?:\.[0-9]+|(?:beta|rc)[0-9]+)?$`)

type buildDetails struct {
	build, revision, platform, goVersion, viva string
}

func helpBuildDetails(info *debug.BuildInfo, goos, goarch string) buildDetails {
	details := buildDetails{"Development build", "Unavailable", goos + "/" + goarch, "Unavailable", "Unavailable"}
	if info == nil {
		return details
	}
	if buildVersionPattern.MatchString(info.Main.Version) {
		details.build = info.Main.Version
	}
	if goVersionPattern.MatchString(info.GoVersion) {
		details.goVersion = info.GoVersion
	}
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			if len(setting.Value) == 40 || len(setting.Value) == 64 {
				if _, err := hex.DecodeString(setting.Value); err == nil {
					details.revision = setting.Value
				}
			}
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if modified && details.revision != "Unavailable" {
		details.revision += " (modified)"
	}
	for _, dep := range info.Deps {
		if dep == nil || dep.Path != "github.com/vivaui/viva" {
			continue
		}
		version := dep.Version
		if dep.Replace != nil {
			version = dep.Replace.Version
			if version == "" || version == "(devel)" {
				details.viva = "Local build"
			}
		}
		if buildVersionPattern.MatchString(version) {
			details.viva = version
		}
		break
	}
	return details
}

func (details buildDetails) rows(mode uint8) []string {
	rows := []string{"Build: " + details.build, "Revision: " + details.revision, "Platform: " + details.platform}
	if mode == debugHelp {
		rows = append(rows, "Go: "+details.goVersion, "Viva: "+details.viva)
	}
	return rows
}

func (details buildDetails) localizedRows(mode uint8, chinese bool) []string {
	if !chinese {
		return details.rows(mode)
	}
	translateVal := func(val string) string {
		switch val {
		case "Development build":
			return "开发构建"
		case "Unavailable":
			return "不可用"
		case "Local build":
			return "本地构建"
		}
		return strings.ReplaceAll(val, " (modified)", "（已修改）")
	}
	rows := []string{
		"构建：" + translateVal(details.build),
		"提交版本：" + translateVal(details.revision),
		"平台：" + details.platform,
	}
	if mode == debugHelp {
		rows = append(rows, "Go："+translateVal(details.goVersion), "Viva："+translateVal(details.viva))
	}
	return rows
}

func (details buildDetails) report() string {
	return "VivaPad\n" + strings.Join(details.rows(debugHelp), "\n")
}

func (state *model) openHelp(mode uint8) {
	info, _ := debug.ReadBuildInfo()
	state.helpDetails = helpBuildDetails(info, runtime.GOOS, runtime.GOARCH)
	state.helpMode, state.helpCopyStatus = mode, ""
}

func (state *model) closeHelp() {
	state.helpMode, state.helpCopyStatus = noHelp, ""
	state.requestEditorCommandFocus()
}

func (state *model) openHelpLink(command string, openURL func(string) error) {
	var target, failure string
	switch command {
	case projectPageHelpCommand:
		target, failure = projectPageURL, "Could not open the project page"
	case userGuideHelpCommand:
		target, failure = userGuideURL, "Could not open the user guide"
	case commandLineHelpCommand:
		target, failure = commandLineHelpURL, "Could not open command-line help"
	case columnModeHelpCommand:
		target, failure = columnModeHelpURL, "Could not open the column selection guide"
	default:
		return
	}
	if err := openURL(target); err != nil {
		state.notice = failure
	}
}

func (state *model) paintHelp(canvas *gfx.Canvas, size gfx.Size) {
	palette := state.palette()
	title := state.tr(aboutHelpCommand, "关于 VivaPad")
	if state.helpMode == debugHelp {
		title = state.tr("Debug Info", "调试信息")
	}
	rows := state.helpDetails.localizedRows(state.helpMode, state.chineseUI)
	width := min(float32(536), size.Width-24)
	height := min(float32(114+len(rows)*25), size.Height-24)
	topMinY := state.customTitlebarTopClearance(canvas, 8)
	if topMinY > 0 && size.Height > 0 {
		height = min(height, max(140, size.Height-topMinY-12))
	}
	x, y := (size.Width-width)/2, (size.Height-height)/2
	if topMinY > 0 {
		y = max(topMinY, y)
	}
	viewport := gfx.Rect{Width: size.Width, Height: size.Height}
	canvas.SetEscapeTarget(helpCloseID)
	canvas.PushFocusScope(helpDialogID)
	canvas.TrapFocus(helpDialogID)
	canvas.PushLayer(4)
	canvas.Fill(viewport, gfx.RGBA(0, 0, 0, 0.25))
	canvas.HitWithOptions(dialogBackdropID, viewport, title, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	canvas.PushLayer(5)
	canvas.SetInitialFocus(helpCloseID)
	bounds := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintDialogSurface(canvas, bounds)
	canvas.Block(bounds)
	canvas.HitWithOptions(helpDialogID, bounds, title, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	smallLabel(canvas, title, gfx.Rect{X: x + 18, Y: y + 12, Width: width - 36, Height: 26}, palette.text, 15)
	canvas.Fill(gfx.Rect{X: x + 18, Y: y + 43, Width: width - 36, Height: 1}, palette.border)
	rowHeight := min(float32(25), (height-104)/float32(len(rows)))
	for index, row := range rows {
		field := gfx.Rect{X: x + 18, Y: y + 51 + float32(index)*rowHeight, Width: width - 36, Height: rowHeight}
		smallLabel(canvas, canvas.FitLine(row, 12, gfx.WeightRegular, field.Width), field, palette.text, 12)
		canvas.HitWithOptions(helpRowScope.At(index), field, row, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	}
	buttonY := y + height - 44
	button := func(id gfx.ID, label string, left float32) bool {
		return state.paintDialogButton(canvas, id, gfx.Rect{X: left, Y: buttonY, Width: 88, Height: 28}, label, false, false)
	}
	if state.helpMode == debugHelp {
		if button(helpCopyID, state.tr("Copy", "复制"), x+width-202) {
			state.helpCopyStatus = state.tr("Copied", "已复制")
			if err := app.SetClipboardText(state.helpDetails.report()); err != nil {
				state.helpCopyStatus = state.tr("Could not copy debug info", "无法复制调试信息")
			}
		}
		smallLabel(canvas, state.helpCopyStatus, gfx.Rect{X: x + 18, Y: buttonY, Width: width - 228, Height: 28}, palette.muted, 11)
	}
	if button(helpCloseID, state.tr("Close", "关闭"), x+width-106) || canvas.Clicked(dialogBackdropID) {
		state.closeHelp()
	}
	canvas.PopLayer()
	canvas.PopLayer()
	canvas.PopFocusScope()
}
