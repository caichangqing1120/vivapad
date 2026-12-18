//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>
#include <stdint.h>
#include <stdlib.h>

extern void vivapadAppMenuPreferencesCallback(void);

static void vivapad_app_menu_open_prefs(id self, SEL _cmd, id sender) {
    (void)self;
    (void)_cmd;
    (void)sender;
    vivapadAppMenuPreferencesCallback();
}

static const NSInteger kVivaPadPrefsItemTag = 9001;
static const NSInteger kVivaPadPrefsSepTag = 9002;

static inline id vivapad_ensure_app_menu_target(void) {
    static id target = nil;
    if (target != nil) {
        return target;
    }
    Class cls = objc_getClass("VivaPadAppMenuTarget");
    if (cls == Nil) {
        cls = objc_allocateClassPair([NSObject class], "VivaPadAppMenuTarget", 0);
        if (cls != Nil) {
            class_addMethod(cls, @selector(vivapadOpenPreferences:), (IMP)vivapad_app_menu_open_prefs, "v@:@");
            objc_registerClassPair(cls);
        }
    }
    if (cls != Nil) {
        target = [[cls alloc] init];
    }
    return target;
}

static inline void vivapad_install_app_preferences(const char *titleUTF8, const char *keyUTF8, uint32_t modifierMask) {
    @autoreleasepool {
        if (NSApp == nil || titleUTF8 == NULL) {
            return;
        }
        NSMenu *mainMenu = [NSApp mainMenu];
        if (mainMenu == nil || [mainMenu numberOfItems] == 0) {
            return;
        }
        NSMenu *appMenu = [[mainMenu itemAtIndex:0] submenu];
        if (appMenu == nil) {
            return;
        }
        for (NSInteger i = [appMenu numberOfItems] - 1; i >= 0; i--) {
            NSInteger tag = [[appMenu itemAtIndex:i] tag];
            if (tag == kVivaPadPrefsItemTag || tag == kVivaPadPrefsSepTag) {
                [appMenu removeItemAtIndex:i];
            }
        }
        id target = vivapad_ensure_app_menu_target();
        if (target == nil) {
            return;
        }
        NSString *title = [NSString stringWithUTF8String:titleUTF8];
        if (title == nil || [title length] == 0) {
            title = @"Preferences...";
        }
        NSString *keyEq = @"";
        if (keyUTF8 != NULL) {
            NSString *parsed = [NSString stringWithUTF8String:keyUTF8];
            if (parsed != nil) {
                keyEq = parsed;
            }
        }
        NSMenuItem *prefsItem = [[[NSMenuItem alloc] initWithTitle:title
                                                            action:@selector(vivapadOpenPreferences:)
                                                     keyEquivalent:keyEq] autorelease];
        prefsItem.keyEquivalentModifierMask = (NSEventModifierFlags)modifierMask;
        prefsItem.target = target;
        prefsItem.tag = kVivaPadPrefsItemTag;
        NSMenuItem *sepItem = [NSMenuItem separatorItem];
        sepItem.tag = kVivaPadPrefsSepTag;
        [appMenu insertItem:sepItem atIndex:0];
        [appMenu insertItem:prefsItem atIndex:0];
    }
}

static inline char *vivapad_probe_app_preferences(void) {
    @autoreleasepool {
        if (NSApp == nil) {
            return strdup("");
        }
        NSMenu *mainMenu = [NSApp mainMenu];
        if (mainMenu == nil || [mainMenu numberOfItems] == 0) {
            return strdup("");
        }
        NSMenu *appMenu = [[mainMenu itemAtIndex:0] submenu];
        if (appMenu == nil) {
            return strdup("");
        }
        NSMenuItem *item = [appMenu itemWithTag:kVivaPadPrefsItemTag];
        if (item == nil) {
            return strdup("");
        }
        NSString *info = [NSString stringWithFormat:@"%@|%@|%lu",
                          item.title ?: @"",
                          item.keyEquivalent ?: @"",
                          (unsigned long)item.keyEquivalentModifierMask];
        return strdup([info UTF8String]);
    }
}
*/
import "C"

import (
	"strings"
	"sync"
	"unsafe"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"vivapad/internal/shortcuts"
)

var darwinAppMenuMu sync.Mutex
var darwinAppMenuPreferences func()

//export vivapadAppMenuPreferencesCallback
func vivapadAppMenuPreferencesCallback() {
	darwinAppMenuMu.Lock()
	fn := darwinAppMenuPreferences
	darwinAppMenuMu.Unlock()
	if fn != nil {
		fn()
	}
}

func toKeymapChord(b shortcuts.Chord) keymap.Chord {
	if b.Empty() {
		return keymap.Chord{}
	}
	var mods gfx.Modifiers
	if b.Modifiers&shortcuts.Primary != 0 {
		mods |= primary()
	}
	if b.Modifiers&shortcuts.Control != 0 {
		mods |= gfx.ModifierControl
	}
	if b.Modifiers&shortcuts.Alt != 0 {
		mods |= gfx.ModifierAlt
	}
	if b.Modifiers&shortcuts.Shift != 0 {
		mods |= gfx.ModifierShift
	}
	if chord, ok := keymap.Parse(mods, b.Key); ok {
		return chord
	}
	if chord, ok := keymap.Parse(mods, strings.ToLower(b.Key)); ok {
		return chord
	}
	return keymap.Chord{}
}

func (state *model) buildNativeMenuBarItem(spec menuSpecItem) app.MenuBarItem {
	if spec.Kind == menuItemSeparator {
		return app.MenuBarItem{Separator: true}
	}
	title := spec.Label
	if title == "" {
		title = state.preferenceText(spec.Command)
	}
	if spec.Kind == menuItemSubmenu {
		children := make([]app.MenuBarItem, 0, len(spec.Children))
		for _, child := range spec.Children {
			children = append(children, state.buildNativeMenuBarItem(child))
		}
		return app.MenuBarItem{
			Title:    title,
			Disabled: spec.Disabled,
			Submenu:  children,
		}
	}
	var shortcut keymap.Chord
	if state.shortcuts != nil && spec.Command != "" {
		shortcut = toKeymapChord(state.shortcuts.Binding(spec.Command))
	}
	onSelect := spec.OnSelect
	cmd := spec.Command
	var handler func() gfx.EventResult
	if !spec.Disabled && (onSelect != nil || cmd != "") {
		handler = func() gfx.EventResult {
			if onSelect != nil {
				onSelect()
			} else {
				state.command(cmd)
			}
			state.invalidator.Invalidate()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	return app.MenuBarItem{
		Title:    title,
		Disabled: spec.Disabled,
		Checked:  spec.Checked,
		Shortcut: shortcut,
		OnSelect: handler,
	}
}

func (state *model) buildNativeMenus() ([]app.Menu, []menuSpecItem) {
	spec := state.buildUnifiedMenuSpec(menuTargetDarwin)
	menus := make([]app.Menu, 0, len(spec.Menus))
	for _, section := range spec.Menus {
		items := make([]app.MenuBarItem, 0, len(section.Items))
		for _, item := range section.Items {
			items = append(items, state.buildNativeMenuBarItem(item))
		}
		menus = append(menus, app.Menu{
			Title: state.preferenceText(section.Title),
			Items: items,
		})
	}
	return menus, spec.AppMenu
}

func darwinMenuModifiers(modifiers gfx.Modifiers) uint32 {
	var out uint32
	if modifiers&gfx.ModifierMeta != 0 {
		out |= 1 << 20 // NSEventModifierFlagCommand
	}
	if modifiers&gfx.ModifierShift != 0 {
		out |= 1 << 17 // NSEventModifierFlagShift
	}
	if modifiers&gfx.ModifierAlt != 0 {
		out |= 1 << 19 // NSEventModifierFlagOption
	}
	if modifiers&gfx.ModifierControl != 0 {
		out |= 1 << 18 // NSEventModifierFlagControl
	}
	return out
}

func darwinMenuKeyEquivalent(binding shortcuts.Chord) (string, uint32) {
	chord := toKeymapChord(binding)
	if chord.Char != 0 {
		return strings.ToLower(string(chord.Char)), darwinMenuModifiers(chord.Modifiers)
	}
	if chord.Key >= gfx.KeyF1 && chord.Key <= gfx.KeyF12 {
		fnRune := rune(0xF704 + int(chord.Key-gfx.KeyF1))
		return string(fnRune), darwinMenuModifiers(chord.Modifiers)
	}
	return "", 0
}

func (state *model) bindDarwinAppMenuPreferences(cmd string) {
	darwinAppMenuMu.Lock()
	darwinAppMenuPreferences = func() {
		if state.hasBlockingModal() {
			return
		}
		state.command(cmd)
		state.invalidator.Invalidate()
	}
	darwinAppMenuMu.Unlock()
}

func (state *model) installDarwinAppMenu(appMenu []menuSpecItem) {
	if len(appMenu) == 0 {
		return
	}
	item := appMenu[0]
	title := item.Label
	if title == "" {
		title = state.preferenceText(item.Command)
	}
	cmd := item.Command
	if cmd == "" {
		cmd = "Preferences..."
	}
	state.bindDarwinAppMenuPreferences(cmd)
	var keyEq string
	var modMask uint32
	if state.shortcuts != nil {
		keyEq, modMask = darwinMenuKeyEquivalent(state.shortcuts.Binding(cmd))
	}
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	cKey := C.CString(keyEq)
	defer C.free(unsafe.Pointer(cKey))
	C.vivapad_install_app_preferences(cTitle, cKey, C.uint32_t(modMask))
}

func (state *model) syncNativeMenuBar() {
	if state == nil || state.application == nil {
		return
	}
	menus, appMenu := state.buildNativeMenus()
	state.nativeMenuBar = state.application.SetMenuBar(menus) == nil
	if state.nativeMenuBar {
		state.markdownMenuEnabled = state.canShowMarkdownPreview(state.space.Current())
		state.installDarwinAppMenu(appMenu)
	}
}

func darwinProbeAppPreferences() string {
	cstr := C.vivapad_probe_app_preferences()
	defer C.free(unsafe.Pointer(cstr))
	return C.GoString(cstr)
}
