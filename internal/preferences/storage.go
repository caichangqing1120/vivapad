package preferences

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"vivapad/internal/datetime"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/printing"
	"vivapad/internal/privatejson"
)

var legacyLocalKeys = map[string]bool{
	"prefs_width":          true,
	"prefs_height":         true,
	"left_dock_width":      true,
	"result_panel_height":  true,
	"find_history":         true,
	"replace_history":      true,
	"onboarding_dismissed": true,
}

// Load reads portable settings from path. Missing files return Default().
// Unknown fields in supported versions are retained in memory and written back
// by Save/SaveMerged. Future versions are rejected without touching the file.
func Load(path string) (State, error) {
	raw, err := privatejson.ReadRegularFile(path, maxSize)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return State{}, err
	}
	state, _, err := decodeSettingsRaw(raw, true)
	if err != nil {
		return State{}, err
	}
	return state, nil
}

// Save writes state to path under the cross-process lock, preserving unknown
// fields already present in a supported existing file. Existing files with an
// unsupported future version are never overwritten.
func Save(path string, state State) error {
	if path == "" {
		return errors.New("settings storage unavailable")
	}
	if err := normalizeState(&state); err != nil {
		return err
	}
	return privatejson.WithLock(path, func() error {
		var diskExtra map[string]json.RawMessage
		if raw, exists, err := readExistingSettings(path); err != nil {
			return err
		} else if exists {
			existing, _, err := decodeSettingsRaw(raw, false)
			if err != nil {
				return err
			}
			diskExtra = existing.extra
		}
		combined := state
		combined.extra = mergeExtraMaps(diskExtra, state.extra)
		data, err := encodeSettings(combined)
		if err != nil {
			return err
		}
		return privatejson.WriteAtomicLocked(path, data)
	})
}

// SaveMerged applies only the fields changed between base and current to the
// latest settings on disk while holding the cross-process lock. Fields changed
// by other windows and unknown fields are preserved.
func SaveMerged(path string, base, current State) error {
	if path == "" {
		return errors.New("settings storage unavailable")
	}
	if err := normalizeState(&current); err != nil {
		return err
	}
	return privatejson.WithLock(path, func() error {
		baseMap, err := buildStateMap(base)
		if err != nil {
			return err
		}
		currentMap, err := buildStateMap(current)
		if err != nil {
			return err
		}
		patch := diffJSONMaps(baseMap, currentMap)
		raw, exists, err := readExistingSettings(path)
		if err != nil {
			return err
		}
		var target map[string]json.RawMessage
		if exists {
			existing, _, err := decodeSettingsRaw(raw, false)
			if err != nil {
				return err
			}
			if len(patch) == 0 {
				return nil
			}
			target, err = buildStateMap(existing)
			if err != nil {
				return err
			}
			if existing.extra != nil {
				if _, err := mergeUnknown(target, existing.extra); err != nil {
					return err
				}
			}
			applyJSONPatch(target, patch)
		} else {
			target, err = buildStateMap(current)
			if err != nil {
				return err
			}
			if base.extra != nil {
				if _, err := mergeUnknown(target, base.extra); err != nil {
					return err
				}
			}
			if current.extra != nil {
				if _, err := mergeUnknown(target, current.extra); err != nil {
					return err
				}
			}
		}
		target["version"] = json.RawMessage(fmt.Sprintf("%d", version))
		mergedRaw, err := json.Marshal(target)
		if err != nil {
			return err
		}
		merged, _, err := decodeSettingsRaw(mergedRaw, true)
		if err != nil {
			return err
		}
		data, err := encodeSettings(merged)
		if err != nil {
			return err
		}
		return privatejson.WriteAtomicLocked(path, data)
	})
}

func readExistingSettings(path string) ([]byte, bool, error) {
	raw, err := privatejson.ReadRegularFile(path, maxSize)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return raw, true, nil
}

func normalizeState(state *State) error {
	state.Theme = state.Theme.Normalized()
	state.defaultGeneral()
	return state.validate()
}

func decodeSettingsRaw(raw []byte, validate bool) (State, map[string]json.RawMessage, error) {
	if len(raw) > maxSize {
		return State{}, nil, fmt.Errorf("settings exceed 64 KiB")
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return State{}, nil, err
	}
	if rawMap == nil {
		return State{}, nil, fmt.Errorf("settings are not a JSON object")
	}
	var stored diskState
	if err := json.Unmarshal(raw, &stored); err != nil {
		return State{}, nil, err
	}
	if stored.Version < 1 || stored.Version > version {
		return State{}, nil, fmt.Errorf("unsupported settings version %d", stored.Version)
	}
	if err := extractLegacyLocal(rawMap, &stored.State); err != nil {
		return State{}, nil, err
	}
	extra, err := extractUnknown(rawMap, reflect.TypeOf(diskState{}))
	if err != nil {
		return State{}, nil, err
	}
	if stored.Version == 1 {
		stored.State.SubFontSize = stored.State.FontSize
		stored.State.ZoomSync = false
	}
	if stored.Version < 3 {
		stored.State.Print = printingDefaultSettings()
	}
	if stored.Version < 4 {
		stored.State.ShowIndentGuides = true
	}
	if stored.Version < 5 {
		stored.State.ShowControls = true
	}
	if stored.Version < 6 {
		stored.State.ChangeHistoryView = "margin"
	}
	if stored.Version < 10 {
		stored.State.RestorePreviousSession = true
		stored.State.RestoreUnsavedChanges = false
		stored.State.RestoreTemporaryFiles = false
	}
	if stored.Version < 11 {
		stored.State.AdminSaveCacheMinutes = 10
	}
	if stored.Version < 12 {
		stored.State.RainbowCSV = true
		stored.State.AutoDetectLanguage = true
		stored.State.EditorConfigEnabled = true
	}
	if stored.Version < 13 {
		stored.State.CloseUnsavedDraftToTrash = false
		stored.State.GlobalHotkeyEnabled = true
		stored.State.GlobalHotkeyShortcut = globalhotkey.DefaultShortcut
		stored.State.Redaction = DefaultRedaction()
	}
	if stored.State.DateTimeFormat == "" {
		stored.State.DateTimeFormat = defaultDateTimeFormat()
	}
	if stored.State.NPCMode == "" {
		stored.State.NPCMode = "abbreviation"
	}
	stored.State.Theme = stored.State.Theme.Normalized()
	stored.State.defaultGeneral()
	stored.State.extra = extra
	if validate {
		if err := stored.State.validate(); err != nil {
			return State{}, nil, err
		}
	}
	return stored.State, rawMap, nil
}

func encodeSettings(state State) ([]byte, error) {
	known, err := buildStateMap(state)
	if err != nil {
		return nil, err
	}
	if state.extra != nil {
		if _, err := mergeUnknown(known, state.extra); err != nil {
			return nil, err
		}
	}
	return encodeBoundedJSON(known)
}

// Prefer editable JSON but never publish a configuration our own reader
// would reject. Compact valid near-limit legacy files before failing.
func encodeBoundedJSON(value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err == nil && len(data)+1 > maxSize {
		data, err = json.Marshal(value)
		if err == nil && len(data) > maxSize {
			return nil, fmt.Errorf("settings exceed 64 KiB")
		}
		if len(data) == maxSize {
			return data, err
		}
	}
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func buildStateMap(state State) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(diskState{Version: version, State: state})
	if err != nil {
		return nil, err
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func extractLegacyLocal(raw map[string]json.RawMessage, state *State) error {
	for key, target := range map[string]any{
		"prefs_width":          &state.PrefsWidth,
		"prefs_height":         &state.PrefsHeight,
		"left_dock_width":      &state.LeftDockWidth,
		"result_panel_height":  &state.ResultPanelHeight,
		"find_history":         &state.FindHistory,
		"replace_history":      &state.ReplaceHistory,
		"onboarding_dismissed": &state.OnboardingDismissed,
	} {
		value, ok := raw[key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(value, target); err != nil {
			return fmt.Errorf("invalid legacy local setting %s: %w", key, err)
		}
	}
	return nil
}

func extractUnknown(raw map[string]json.RawMessage, typ reflect.Type) (map[string]json.RawMessage, error) {
	typ = derefType(typ)
	if typ.Kind() != reflect.Struct {
		return nil, nil
	}
	fields := jsonStructFields(typ)
	var extra map[string]json.RawMessage
	for key, value := range raw {
		if legacyLocalKeys[key] {
			continue
		}
		fieldType, ok := fields[key]
		if !ok {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[key] = value
			continue
		}
		fieldType = derefType(fieldType)
		if fieldType.Kind() != reflect.Struct || !isJSONObject(value) {
			continue
		}
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(value, &nested); err != nil {
			continue
		}
		sub, err := extractUnknown(nested, fieldType)
		if err != nil {
			return nil, err
		}
		if len(sub) != 0 {
			encoded, err := json.Marshal(sub)
			if err != nil {
				return nil, err
			}
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[key] = encoded
		}
	}
	return extra, nil
}

func jsonStructFields(typ reflect.Type) map[string]reflect.Type {
	result := make(map[string]reflect.Type)
	var walk func(reflect.Type)
	walk = func(current reflect.Type) {
		current = derefType(current)
		if current.Kind() != reflect.Struct {
			return
		}
		for index := 0; index < current.NumField(); index++ {
			field := current.Field(index)
			if !field.IsExported() {
				continue
			}
			tag := field.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if field.Anonymous && name == "" {
				walk(field.Type)
				continue
			}
			if name == "" {
				name = field.Name
			}
			result[name] = field.Type
		}
	}
	walk(typ)
	return result
}

func derefType(typ reflect.Type) reflect.Type {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func mergeUnknown(known, extra map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	for key, value := range extra {
		existing, ok := known[key]
		if !ok {
			known[key] = value
			continue
		}
		if isJSONObject(existing) && isJSONObject(value) {
			var a, b map[string]json.RawMessage
			if err := json.Unmarshal(existing, &a); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(value, &b); err != nil {
				return nil, err
			}
			merged, err := mergeUnknown(a, b)
			if err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(merged)
			if err != nil {
				return nil, err
			}
			known[key] = encoded
		}
	}
	return known, nil
}

func mergeExtraMaps(base, overlay map[string]json.RawMessage) map[string]json.RawMessage {
	if len(base) == 0 && len(overlay) == 0 {
		return nil
	}
	result := make(map[string]json.RawMessage, len(base)+len(overlay))
	for key, value := range base {
		result[key] = value
	}
	for key, value := range overlay {
		existing, ok := result[key]
		if ok && isJSONObject(existing) && isJSONObject(value) {
			var a, b map[string]json.RawMessage
			if json.Unmarshal(existing, &a) == nil && json.Unmarshal(value, &b) == nil {
				merged := mergeExtraMaps(a, b)
				if encoded, err := json.Marshal(merged); err == nil {
					result[key] = encoded
					continue
				}
			}
		}
		result[key] = value
	}
	return result
}

func diffJSONMaps(base, current map[string]json.RawMessage) map[string]json.RawMessage {
	patch := make(map[string]json.RawMessage)
	keys := make(map[string]bool, len(base)+len(current))
	for key := range base {
		keys[key] = true
	}
	for key := range current {
		keys[key] = true
	}
	for key := range keys {
		if key == "version" {
			continue
		}
		baseValue, baseOK := base[key]
		currentValue, currentOK := current[key]
		switch {
		case baseOK && currentOK:
			if bytes.Equal(bytes.TrimSpace(baseValue), bytes.TrimSpace(currentValue)) {
				continue
			}
			if isJSONObject(baseValue) && isJSONObject(currentValue) {
				var baseMap, currentMap map[string]json.RawMessage
				if json.Unmarshal(baseValue, &baseMap) == nil && json.Unmarshal(currentValue, &currentMap) == nil {
					sub := diffJSONMaps(baseMap, currentMap)
					if len(sub) != 0 {
						if encoded, err := json.Marshal(sub); err == nil {
							patch[key] = encoded
						}
					}
					continue
				}
			}
			patch[key] = currentValue
		case currentOK:
			patch[key] = currentValue
		case baseOK:
			patch[key] = json.RawMessage("null")
		}
	}
	return patch
}

func printingDefaultSettings() printing.Settings { return printing.DefaultSettings() }

func defaultDateTimeFormat() string { return datetime.DefaultFormat }

func applyJSONPatch(target, patch map[string]json.RawMessage) {
	for key, value := range patch {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			delete(target, key)
			continue
		}
		if existing, ok := target[key]; ok && isJSONObject(existing) && isJSONObject(value) {
			var targetMap, patchMap map[string]json.RawMessage
			if json.Unmarshal(existing, &targetMap) == nil && json.Unmarshal(value, &patchMap) == nil {
				applyJSONPatch(targetMap, patchMap)
				if encoded, err := json.Marshal(targetMap); err == nil {
					target[key] = encoded
					continue
				}
			}
		}
		target[key] = value
	}
}
