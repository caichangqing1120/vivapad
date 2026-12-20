package main

import (
	"errors"
	"fmt"
	"strings"

	"vivapad/internal/globalhotkey"
)

// registerGlobalHotkey performs the one startup registration and records its
// actual outcome. Platform support alone says nothing about whether another
// application already owns the shortcut, so the result must reach the UI.
func (state *model) registerGlobalHotkey(onTrigger func()) error {
	register := state.hotkeyRegister
	if register == nil {
		register = globalhotkey.Register
	}
	state.hotkeyAttempted = true
	handle, err := register(globalhotkey.DefaultShortcut, onTrigger)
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
	shortcut := globalhotkey.DefaultShortcut
	if state.hotkeyAttempted {
		if state.hotkeyErr != nil {
			return fmt.Sprintf(state.tr("Global Hotkey (%s): registration failed — %s", "全局热键（%s）：注册失败 — %s"),
				shortcut, state.globalHotkeyFailureReason()), true
		}
		if state.globalHotkeyHandle != nil {
			return fmt.Sprintf(state.tr("Global Hotkey (%s): registered and active.", "全局热键（%s）：已注册并生效。"), shortcut), false
		}
	}
	_, hintEN, hintZH := globalhotkey.PlatformStatus()
	hint := hintEN
	if state.chineseUI {
		hint = hintZH
	}
	return fmt.Sprintf(state.tr("Global Hotkey (%s): %s", "全局热键（%s）：%s"), shortcut, hint), false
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
