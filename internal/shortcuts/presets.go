package shortcuts

import (
	"fmt"
	"slices"
	"sort"
)

// Preset identifies a named editor keymap scheme for zero-friction migration.
type Preset struct {
	ID            string
	Name          string
	DescriptionEN string
	DescriptionZH string
	Bindings      map[string]Chord
}

// PresetConflict reports two commands claiming the same chord in a preset.
type PresetConflict struct {
	Chord    Chord
	Commands []string
}

// Presets returns the 4 built-in keymap presets: Notepad++, VS Code, Sublime Text, JetBrains.
func Presets() []Preset {
	return []Preset{
		{
			ID:            "notepad++",
			Name:          "Notepad++",
			DescriptionEN: "Classic VivaPad / Notepad++ default bindings.",
			DescriptionZH: "经典 VivaPad / Notepad++ 默认键位。",
			Bindings:      map[string]Chord{},
		},
		{
			ID:            "vscode",
			Name:          "VS Code",
			DescriptionEN: "Primary+D next occurrence, Primary+Shift+K delete line, Primary+G go to line.",
			DescriptionZH: "Primary+D 选下个同词、Primary+Shift+K 删行、Primary+G 跳行。",
			Bindings: map[string]Chord{
				MultiSelectNext:    {Primary, "D"},
				MultiSelectAll:     {Primary | Shift, "L"},
				"Duplicate Line":   {Alt | Shift, "Down"},
				"Delete Line":      {Primary | Shift, "K"},
				"Go to Line...":    {Primary, "G"},
				"Format Document":  {Alt | Shift, "F"},
				"Find in Files...": {Primary | Shift, "F"},
				CommandPalette:     {Primary | Shift, "P"},
				QuickSwitcher:      {Primary, "P"},
				"Word Wrap":        {Alt, "Z"},
				"Split View":       {Primary, `\`},
				"Text Pipeline...": {Primary | Shift, `\`},
			},
		},
		{
			ID:            "sublime",
			Name:          "Sublime Text",
			DescriptionEN: "Primary+D next word, Primary+Shift+D duplicate line, Primary+Shift+K delete line.",
			DescriptionZH: "Primary+D 选同词、Primary+Shift+D 复制行、Primary+Shift+K 删行。",
			Bindings: map[string]Chord{
				MultiSelectNext:    {Primary, "D"},
				"Duplicate Line":   {Primary | Shift, "D"},
				"Delete Line":      {Primary | Shift, "K"},
				MultiSelectAll:     {Alt, "F3"},
				"Go to Line...":    {Control, "G"},
				"Find in Files...": {Primary | Shift, "F"},
				CommandPalette:     {Primary | Shift, "P"},
				QuickSwitcher:      {Primary, "P"},
				"lowercase":        {Primary | Shift, "U"},
				"UPPERCASE":        {Primary | Alt, "U"},
			},
		},
		{
			ID:            "jetbrains",
			Name:          "JetBrains",
			DescriptionEN: "Primary+D duplicate line, Primary+Y delete line, Primary+Alt+L format, Alt+J next occurrence.",
			DescriptionZH: "Primary+D 复制行、Primary+Y 删行、Primary+Alt+L 格式化、Alt+J 选同词。",
			Bindings: map[string]Chord{
				"Duplicate Line":   {Primary, "D"},
				"Delete Line":      {Primary, "Y"},
				MultiSelectNext:    {Alt, "J"},
				MultiSelectAll:     {Alt | Shift, "J"},
				"Format Document":  {Primary | Alt, "L"},
				"Go to Line...":    {Primary, "G"},
				"Find in Files...": {Primary | Shift, "F"},
				CommandPalette:     {Primary | Shift, "A"},
				QuickSwitcher:      {Primary | Shift, "O"},
			},
		},
	}
}

// PresetByID looks up a built-in keymap preset by its ID (case-sensitive lowercase).
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets() {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// DetectPresetConflicts computes effective bindings after applying preset on registry
// and reports any duplicate non-empty chords across distinct registered commands.
func (registry *Registry) DetectPresetConflicts(preset Preset) []PresetConflict {
	used := make(map[Chord][]string)
	for id, cmd := range registry.commands {
		chord := cmd.Default
		if override, ok := preset.Bindings[id]; ok && !cmd.Fixed && override.Valid() {
			chord = override
		}
		if chord.Empty() {
			continue
		}
		used[chord] = append(used[chord], id)
	}
	var conflicts []PresetConflict
	for chord, ids := range used {
		if len(ids) > 1 {
			sort.Strings(ids)
			conflicts = append(conflicts, PresetConflict{Chord: chord, Commands: ids})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		return conflicts[i].Commands[0] < conflicts[j].Commands[0]
	})
	return conflicts
}

// ApplyPreset resets previous overrides and installs the requested preset's bindings,
// using ReplaceConflict so canonical Primary/Control collisions on every OS are resolved safely.
func (registry *Registry) ApplyPreset(presetID string) (applied int, cleared []string, err error) {
	preset, ok := PresetByID(presetID)
	if !ok {
		return 0, nil, fmt.Errorf("unknown shortcut preset %q", presetID)
	}
	if err := registry.ResetAll(); err != nil {
		return 0, nil, err
	}
	if len(preset.Bindings) == 0 {
		return 0, nil, nil
	}
	ids := make([]string, 0, len(preset.Bindings))
	for id := range preset.Bindings {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		chord := preset.Bindings[id]
		cmd, exists := registry.commands[id]
		if !exists || cmd.Fixed || !chord.Valid() {
			continue
		}
		blocked := false
		for _, key := range physicalVariants(chord) {
			if owner := registry.Lookup(key); owner != "" && owner != id {
				if registry.isOptionalAlias(owner, key) {
					continue
				}
				if registry.IsFixed(owner) {
					blocked = true
					break
				}
				if !slices.Contains(cleared, owner) {
					cleared = append(cleared, owner)
				}
			}
		}
		if blocked {
			continue
		}
		if rerr := registry.ReplaceConflict(id, chord); rerr != nil {
			continue
		}
		applied++
	}
	sort.Strings(cleared)
	return applied, cleared, nil
}
