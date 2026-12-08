package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"vivapad/internal/syntax"
)

var languageCommands = syntax.Languages()
var (
	udlManagerID         = tree.ID(page, "udl-manager-command")
	languageFilterID     = tree.ID(page, "language-filter-input")
	languageMoreToggleID = tree.ID(page, "language-more-toggle")
)

func (state *model) ensureLanguageFilter() *text.Editor {
	if state.languageFilter == nil {
		state.languageFilter = text.NewEditor("")
	}
	return state.languageFilter
}

func (state *model) availableLanguageCommands() []syntax.Language {
	packs := syntax.LoadedLanguagePacks()
	if len(state.udls) == 0 && len(packs) == 0 {
		return languageCommands
	}
	commands := make([]syntax.Language, 0, len(languageCommands)+len(state.udls)+len(packs))
	for _, definition := range state.udls {
		commands = append(commands, syntax.Language{Label: udlLabelPrefix + definition.Name, Mode: definition.Mode()})
	}
	for _, pack := range packs {
		commands = append(commands, syntax.Language{Label: pack.Name + " (XML)", Mode: pack.Mode})
	}
	return append(commands, languageCommands...)
}

func (state *model) restoreSessionLanguages(flags map[string]string) {
	for _, doc := range state.space.Documents {
		if mode, selected := flags[doc.Path]; selected {
			if !syntax.ValidUDLMode(mode) || state.udlForMode(mode) != nil {
				state.languages[doc] = mode
			}
		}
		state.configureCode(doc)
	}
}

func (state *model) paintLanguageMenu(canvas *gfx.Canvas, size gfx.Size, origin float32) {
	palette := state.palette()
	allCommands := state.availableLanguageCommands()
	filterEd := state.ensureLanguageFilter()
	query := strings.ToLower(strings.TrimSpace(filterEd.String()))
	type indexedLang struct {
		origIndex  int
		spec       syntax.Language
		moreToggle bool
	}
	commands := make([]indexedLang, 0, len(allCommands)+1)
	obscureCount := 0
	for i, spec := range allCommands {
		if query != "" {
			disp := strings.ToLower(state.displayLanguageLabel(spec.Label))
			if !strings.Contains(strings.ToLower(spec.Label), query) &&
				!strings.Contains(disp, query) &&
				!strings.Contains(strings.ToLower(spec.Mode), query) {
				continue
			}
			commands = append(commands, indexedLang{origIndex: i, spec: spec})
			continue
		}
		if syntax.IsObscureLanguageMode(spec.Mode) && !state.menuSelected(spec.Label) {
			obscureCount++
			if !state.showMoreLanguages {
				continue
			}
		}
		commands = append(commands, indexedLang{origIndex: i, spec: spec})
	}
	if query == "" && obscureCount > 0 {
		toggleLabel := state.tr("More Languages…", "更多语言…")
		if state.showMoreLanguages {
			toggleLabel = state.tr("Hide Niche Languages", "收起冷门语言")
		}
		commands = append(commands, indexedLang{
			origIndex:  -1,
			spec:       syntax.Language{Label: toggleLabel},
			moreToggle: true,
		})
	}
	width := min(float32(256), size.Width-8)
	x := min(origin, size.Width-width-4)
	const filterH = float32(28)
	available := size.Height - menuHeight - statusHeight - 30 - filterH
	rowHeight := float32(22)
	scrolling := float32(len(commands))*rowHeight+8 > available
	visible := len(commands)
	controls := float32(0)
	if scrolling {
		controls = 44
		visible = max(1, int((available-controls-8)/rowHeight))
	}
	state.languageVisible = visible
	if len(commands) == 0 {
		state.languageOffset = 0
	} else {
		state.languageOffset = min(max(0, state.languageOffset), max(0, len(commands)-visible))
	}
	rowsShown := visible
	if len(commands) == 0 {
		rowsShown = 1
	}
	height := float32(rowsShown+1)*rowHeight + controls + filterH + 8
	y := menuHeight
	_, panelLayer, _ := state.openMenuLayers()
	canvas.PushLayer(panelLayer)
	canvas.PushOverlayClip(gfx.Rect{Width: size.Width, Height: size.Height})
	panel := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	state.paintElevatedSurface(canvas, panel, 8)
	canvas.HitWithOptions(languagePanelID, panel, state.preferenceText("Languages"), gfx.HitOptions{Role: gfx.RoleMenu})

	inputTheme := state.uiTheme()
	inputTheme.Metrics.ControlHeight, inputTheme.Metrics.FontSizeM, inputTheme.Metrics.RadiusControl = 24, 11, 5
	inputTheme.Border, inputTheme.Ring = palette.border, palette.accent
	components.PaintInput(canvas, inputTheme, gfx.Rect{X: x + 6, Y: y + 4, Width: width - 12, Height: 24}, components.InputSnapshot{
		ID: languageFilterID, Label: state.tr("Filter languages", "筛选语言"), Placeholder: state.tr("Search language...", "搜索语言…"), Value: filterEd.String(), PlatformEditing: canvas.Focused() == languageFilterID,
	})

	manager := gfx.Rect{X: x + 4, Y: y + 4 + filterH, Width: width - 8, Height: rowHeight}
	if canvas.Hovered() == udlManagerID {
		canvas.Rounded(manager, 5, palette.hover)
	}
	managerLabel := state.tr(udlManagerCommand, "用户自定义语言…")
	smallLabel(canvas, managerLabel, manager.Inset(gfx.Insets{Left: 9}), palette.text, 11)
	canvas.HitWithOptions(udlManagerID, manager, managerLabel, gfx.HitOptions{Role: gfx.RoleMenuItem})
	if canvas.Clicked(udlManagerID) {
		state.command(udlManagerCommand)
	}
	if scrolling {
		for _, control := range []struct {
			id    gfx.ID
			icon  gfx.Icon
			label string
			y     float32
			step  int
		}{
			{languagePrevID, upIcon, state.preferenceText("Previous languages"), y + 4 + filterH + rowHeight, -1},
			{languageNextID, downIcon, state.preferenceText("Next languages"), y + height - 26, 1},
		} {
			bounds := gfx.Rect{X: x + 4, Y: control.y, Width: width - 8, Height: 22}
			if canvas.Hovered() == control.id {
				canvas.Fill(bounds, palette.hover)
			}
			canvas.DrawIcon(control.icon, gfx.Rect{X: bounds.X + bounds.Width/2 - 8, Y: bounds.Y + 3, Width: 16, Height: 16}, palette.muted)
			canvas.HitWithOptions(control.id, bounds, control.label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(control.id) {
				state.languageOffset = min(max(0, state.languageOffset+control.step), max(0, len(commands)-visible))
			}
		}
	}
	selected := -1
	if len(commands) == 0 {
		emptyItem := gfx.Rect{X: x + 4, Y: y + 4 + filterH + rowHeight, Width: width - 8, Height: rowHeight}
		smallLabel(canvas, state.tr("No matching languages", "无匹配语言"), emptyItem.Inset(gfx.Insets{Left: 9}), palette.muted, 11)
	} else {
		for row := range visible {
			entry := commands[state.languageOffset+row]
			spec := entry.spec
			item := gfx.Rect{X: x + 4, Y: y + 4 + filterH + controls/2 + float32(row+1)*rowHeight, Width: width - 8, Height: rowHeight}
			if entry.moreToggle {
				if canvas.Hovered() == languageMoreToggleID {
					canvas.Rounded(item, 5, palette.hover)
				}
				smallLabel(canvas, spec.Label, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 32, Height: item.Height}, palette.muted, 11)
				canvas.HitWithOptions(languageMoreToggleID, item, spec.Label, gfx.HitOptions{Role: gfx.RoleMenuItem})
				if canvas.Clicked(languageMoreToggleID) {
					state.showMoreLanguages = !state.showMoreLanguages
					state.invalidator.Invalidate()
				}
				continue
			}
			id := menuItemScope.At(entry.origIndex)
			if canvas.Hovered() == id {
				canvas.Rounded(item, 5, palette.hover)
			}
			checked := state.menuSelected(spec.Label)
			if checked {
				canvas.DrawIcon(checkIcon, gfx.Rect{X: item.X + 5, Y: item.Y + 4, Width: 14, Height: 14}, palette.accent)
			}
			display := state.displayLanguageLabel(spec.Label)
			label := canvas.FitLine(display, 11, gfx.WeightRegular, item.Width-36)
			smallLabel(canvas, label, gfx.Rect{X: item.X + 26, Y: item.Y, Width: item.Width - 32, Height: item.Height}, palette.text, 11)
			canvas.HitWithOptions(id, item, spec.Label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: checked, Hint: display})
			if canvas.Clicked(id) {
				selected = entry.origIndex
			}
		}
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
	if selected >= 0 {
		if state.languageFilter != nil {
			state.languageFilter = text.NewEditor("")
		}
		state.command(allCommands[selected].Label)
	}
}
