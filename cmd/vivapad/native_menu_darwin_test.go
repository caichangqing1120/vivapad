//go:build darwin && vivapad_native_menu_test

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/shortcuts"
)

func init() {
	if os.Getenv("VIVAPAD_NATIVE_MENU_CHILD") == "1" {
		if err := runNativeMenuCheck(); err != nil {
			_, _ = os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func runNativeMenuCheck() error {
	state := newModel()
	state.preferencesPath = filepath.Join(os.TempDir(), "vivapad-native-menu-check-prefs.json")
	defer os.Remove(state.preferencesPath)
	state.chineseUI = true
	state.language = "zh-CN"
	config := newNativeConfig(state)
	var canvas gfx.Canvas
	var gotTitles, prefsInitial, prefsUnbound, titlesEn string
	err := app.RunApplication(func(application *app.Application) error {
		if _, err := state.openPrimaryWindow(application, config, &canvas); err != nil {
			return err
		}
		gotTitles = darwinMainMenuTitles()
		prefsInitial = darwinProbeAppPreferences()
		_ = state.shortcuts.Register(state.shortcutCatalog())
		_ = state.shortcuts.Set("Preferences...", shortcuts.Chord{})
		state.syncNativeMenuBar()
		prefsUnbound = darwinProbeAppPreferences()
		state.language = "en"
		state.resolveInterfaceLanguage()
		state.syncNativeMenuBar()
		titlesEn = darwinMainMenuTitles()
		if !application.Delivery().Post(application.Quit) {
			return fmt.Errorf("could not queue application quit")
		}
		return nil
	})
	if err != nil {
		return err
	}
	_, _ = os.Stdout.WriteString("MENUS=" + gotTitles + "\n")
	_, _ = os.Stdout.WriteString("PREFS_INIT=" + prefsInitial + "\n")
	_, _ = os.Stdout.WriteString("PREFS_UNBOUND=" + prefsUnbound + "\n")
	_, _ = os.Stdout.WriteString("MENUS_EN=" + titlesEn + "\n")
	return nil
}

func TestNativeMacOSMenuBarSurvivesOpenWindow(t *testing.T) {
	if os.Getenv("VIVAPAD_TEST_NATIVE_MENU") != "1" {
		t.Skip("set VIVAPAD_TEST_NATIVE_MENU=1 to run native macOS menu verification")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0])
	child.Env = append(os.Environ(), "VIVAPAD_NATIVE_MENU_CHILD=1", "VIVA_SOFTWARE_RENDERING=1")
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("native macOS menu child failed: %v\n%s", err, out)
	}
	text := string(out)
	for _, want := range []string{"文件", "编辑", "选择", "搜索", "视图", "工具", "帮助", "Window", "PREFS_INIT=偏好设置…|,|", "PREFS_UNBOUND=偏好设置…||0", "MENUS_EN=", "|File|Edit|Selection|Search|View|Tools|Help|"} {
		if !strings.Contains(text, want) {
			t.Fatalf("NSApp.mainMenu missing %q; output:\n%s", want, text)
		}
	}
	t.Logf("verified live macOS NSApp.mainMenu: %s", strings.TrimSpace(text))
}
