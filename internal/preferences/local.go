package preferences

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"vivapad/internal/privatejson"
)

// LocalState holds volatile, machine-local UI state that must not travel with
// portable settings through a sync directory.
type LocalState struct {
	PrefsWidth          int      `json:"prefs_width,omitempty"`
	PrefsHeight         int      `json:"prefs_height,omitempty"`
	LeftDockWidth       int      `json:"left_dock_width,omitempty"`
	ResultPanelHeight   int      `json:"result_panel_height,omitempty"`
	FindHistory         []string `json:"find_history,omitempty"`
	ReplaceHistory      []string `json:"replace_history,omitempty"`
	OnboardingDismissed bool     `json:"onboarding_dismissed,omitempty"`
}

const localVersion = 1

type diskLocalState struct {
	Version int `json:"version"`
	LocalState
}

// IsZero reports whether no machine-local value is set.
func (local LocalState) IsZero() bool {
	return local.PrefsWidth == 0 && local.PrefsHeight == 0 && local.LeftDockWidth == 0 &&
		local.ResultPanelHeight == 0 && len(local.FindHistory) == 0 && len(local.ReplaceHistory) == 0 &&
		!local.OnboardingDismissed
}

// Local returns the volatile fields carried by s.
func (s State) Local() LocalState {
	return LocalState{
		PrefsWidth:          s.PrefsWidth,
		PrefsHeight:         s.PrefsHeight,
		LeftDockWidth:       s.LeftDockWidth,
		ResultPanelHeight:   s.ResultPanelHeight,
		FindHistory:         append([]string(nil), s.FindHistory...),
		ReplaceHistory:      append([]string(nil), s.ReplaceHistory...),
		OnboardingDismissed: s.OnboardingDismissed,
	}
}

// SetLocal replaces the volatile fields carried by s.
func (s *State) SetLocal(local LocalState) {
	s.PrefsWidth = local.PrefsWidth
	s.PrefsHeight = local.PrefsHeight
	s.LeftDockWidth = local.LeftDockWidth
	s.ResultPanelHeight = local.ResultPanelHeight
	s.FindHistory = append([]string(nil), local.FindHistory...)
	s.ReplaceHistory = append([]string(nil), local.ReplaceHistory...)
	s.OnboardingDismissed = local.OnboardingDismissed
}

func (local LocalState) validate() error {
	for _, dim := range []int{local.PrefsWidth, local.PrefsHeight, local.LeftDockWidth, local.ResultPanelHeight} {
		if dim < 0 || dim > 4000 {
			return fmt.Errorf("invalid remembered layout dimension %d", dim)
		}
	}
	if err := validateSearchHistory("find", local.FindHistory); err != nil {
		return err
	}
	if err := validateSearchHistory("replace", local.ReplaceHistory); err != nil {
		return err
	}
	return nil
}

// LoadLocal reads machine-local volatile state. Missing files return zero
// values; future versions are rejected.
func LoadLocal(path string) (LocalState, error) {
	if path == "" {
		return LocalState{}, nil
	}
	raw, err := privatejson.ReadRegularFile(path, maxSize)
	if errors.Is(err, os.ErrNotExist) {
		return LocalState{}, nil
	}
	if err != nil {
		return LocalState{}, err
	}
	var stored diskLocalState
	if err := json.Unmarshal(raw, &stored); err != nil {
		return LocalState{}, err
	}
	if stored.Version < 1 || stored.Version > localVersion {
		return LocalState{}, fmt.Errorf("unsupported local state version %d", stored.Version)
	}
	if err := stored.LocalState.validate(); err != nil {
		return LocalState{}, err
	}
	return stored.LocalState, nil
}

// SaveLocal writes machine-local volatile state with indented JSON.
func SaveLocal(path string, local LocalState) error {
	if path == "" {
		return nil
	}
	return privatejson.WithLock(path, func() error { return writeLocalLocked(path, local) })
}

func writeLocalLocked(path string, local LocalState) error {
	if err := local.validate(); err != nil {
		return err
	}
	data, err := encodeBoundedJSON(diskLocalState{Version: localVersion, LocalState: local})
	if err != nil {
		return err
	}
	return privatejson.WriteAtomicLocked(path, data)
}

// SaveLocalMerged preserves layout and history changed by other windows
// since this window's last successful save.
func SaveLocalMerged(path string, base, current LocalState) error {
	if path == "" {
		return nil
	}
	if err := current.validate(); err != nil {
		return err
	}
	return privatejson.WithLock(path, func() error {
		latest, err := LoadLocal(path)
		if err != nil {
			return err
		}
		if base.PrefsWidth != current.PrefsWidth {
			latest.PrefsWidth = current.PrefsWidth
		}
		if base.PrefsHeight != current.PrefsHeight {
			latest.PrefsHeight = current.PrefsHeight
		}
		if base.LeftDockWidth != current.LeftDockWidth {
			latest.LeftDockWidth = current.LeftDockWidth
		}
		if base.ResultPanelHeight != current.ResultPanelHeight {
			latest.ResultPanelHeight = current.ResultPanelHeight
		}
		if base.OnboardingDismissed != current.OnboardingDismissed {
			latest.OnboardingDismissed = current.OnboardingDismissed
		}
		latest.FindHistory = mergeHistory(base.FindHistory, current.FindHistory, latest.FindHistory)
		latest.ReplaceHistory = mergeHistory(base.ReplaceHistory, current.ReplaceHistory, latest.ReplaceHistory)
		return writeLocalLocked(path, latest)
	})
}

// Replay just the new MRU prefix. Old suffix entries must not resurrect
// previously cleared history or reorder a more recent search in another window.
func mergeHistory(base, current, disk []string) []string {
	if slices.Equal(base, current) {
		return disk
	}
	if len(current) == 0 {
		return nil
	}
	n := len(current)
	for i := 1; i < len(current); i++ {
		remainder := slices.DeleteFunc(slices.Clone(base), func(v string) bool { return slices.Contains(current[:i], v) })
		if slices.Equal(current[i:], remainder[:min(len(remainder), 20-i)]) {
			n = i
			break
		}
	}
	merged := slices.Clone(current[:n])
	for _, v := range disk {
		if len(merged) == 20 {
			break
		}
		if !slices.Contains(merged, v) {
			merged = append(merged, v)
		}
	}
	return merged
}
