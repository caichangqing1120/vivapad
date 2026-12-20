package main

import (
	"errors"
	"fmt"
	"strings"

	"vivapad/internal/globalhotkey"
)

var registerGlobalHotkey = globalhotkey.Register

// registerGlobalHotkey performs the one startup registration and records its
// actual outcome. Platform support alone says nothing about whether another
// application already owns the shortcut, so the result must reach the UI.
// The shortcut comes from the configurable global hotkey preference.
func (state *model) registerGlobalHotkey(onTrigger func()) error {
	register := state.hotkeyRegister
	if register == nil {
		register = registerGlobalHotkey
	}
	shortcut := strings.TrimSpace(state.globalHotkeyShortcut)
	if shortcut == "" {
		shortcut = globalhotkey.DefaultShortcut
	}
	state.hotkeyAttempted = true
	handle, err := register(shortcut, onTrigger)
	if err != nil {
		state.globalHotkeyHandle = nil
		state.hotkeyErr = err
		return err
	}
	state.globalHotkeyHandle = handle
	state.hotkeyErr = nil
	return nil
}

// globalHotkeyStatusText distinguishes platform capability from the actual
// startup registration result. failed reports a registration error so entry
// points can render it with warning styling.
func (state *model) globalHotkeyStatusText() (text string, failed bool) {
	if !state.globalHotkeyEnabled {
		return state.tr("Global hotkey disabled", "全局热键已关闭"), false
	}
	shortcut := strings.TrimSpace(state.globalHotkeyShortcut)
	if shortcut == "" {
		shortcut = globalhotkey.DefaultShortcut
	}
	if state.hotkeyAttempted {
		if state.hotkeyErr != nil {
			return fmt.Sprintf(state.tr("Global Hotkey (%s): registration failed — %s", "全局热键（%s）：注册失败 — %s"),
				shortcut, state.globalHotkeyFailureReason()), true
		}
		if state.globalHotkeyHandle != nil {
			return fmt.Sprintf(state.tr("Global Hotkey (%s): registered and active.", "全局热键（%s）：已注册并生效。"), shortcut), false
		}
	}
	if state.globalHotkeyStatus != "" {
		return state.globalHotkeyStatus, state.hotkeyErr != nil
	}
	_, hintEN, hintZH := globalhotkey.PlatformStatus()
	hint := hintEN
	if state.chineseUI {
		hint = hintZH
	}
	return fmt.Sprintf(state.tr("Global Hotkey (%s): %s", "全局热键（%s）：%s"), shortcut, hint), false
}

// globalHotkeyRowStatus is a compact status for the narrow Preferences row.
// The full registration message is shown in onboarding and the Shortcuts page.
func (state *model) globalHotkeyRowStatus() (text string, failed bool) {
	if !state.globalHotkeyEnabled {
		return state.tr("Disabled", "已关闭"), false
	}
	if state.hotkeyAttempted {
		if state.hotkeyErr != nil {
			return state.tr("Registration failed", "注册失败"), true
		}
		if state.globalHotkeyHandle != nil {
			return state.tr("Registered and active", "已注册并生效"), false
		}
	}
	if state.hotkeyErr != nil {
		return state.tr("Registration failed", "注册失败"), true
	}
	supported, _, _ := globalhotkey.PlatformStatus()
	if supported {
		return state.tr("Supported", "平台支持"), false
	}
	return state.tr("Unavailable", "当前不可用"), false
}

func (state *model) globalHotkeyFailureReason() string {
	err := state.hotkeyErr
	if err == nil {
		return ""
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "in use") || strings.Contains(lower, "already registered") || strings.Contains(lower, "hot key is already"):
		return state.tr("the shortcut is already in use by another app", "该快捷键已被其他应用占用")
	case errors.Is(err, globalhotkey.ErrUnsupported):
		return state.tr("global hotkeys are unavailable in this desktop session", "当前桌面会话不支持全局热键")
	default:
		return strings.TrimSpace(err.Error())
	}
}
