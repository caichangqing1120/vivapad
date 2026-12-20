//go:build linux

package globalhotkey

import (
	"errors"
	"strings"
	"testing"
)

func TestGlobalHotkeyWaylandAndXWayland(t *testing.T) {
	for _, test := range []struct{ wayland, session, display string }{
		{"wayland-0", "", ":0"}, {"", "wayland", ":1"}, {"wayland-0", "wayland", ""},
	} {
		t.Run(test.wayland+test.session+test.display, func(t *testing.T) {
			t.Setenv("WAYLAND_DISPLAY", test.wayland)
			t.Setenv("XDG_SESSION_TYPE", test.session)
			t.Setenv("DISPLAY", test.display)
			supported, en, zh := platformStatus()
			if supported || !strings.Contains(en, "Wayland") || zh == "" {
				t.Fatalf("%v %s %s", supported, en, zh)
			}
			spec, _ := Parse("Ctrl+Alt+F9")
			h, err := registerPlatform(spec, func() {})
			if h != nil || !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "Wayland") {
				t.Fatalf("%v %v", h, err)
			}
		})
	}
}
