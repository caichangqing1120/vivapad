package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"vivapad/internal/extension"
)

func TestExtensionConsentAllPermissionsScroll(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, size := range [][2]int{{800, 600}, {1024, 768}, {1440, 900}} {
			t.Run(fmt.Sprintf("dark-%v-%dx%d", dark, size[0], size[1]), func(t *testing.T) {
				state := newModel()
				if dark {
					state.command("Theme: Modern Dark")
				} else {
					state.command("Theme: Classic Light")
				}
				perms, _ := extension.NormalizePermissions([]string{"read_selection", "read_document", "write_selection", "write_document", "read_path", "network", "run_process", "read_files", "network"})
				state.extensions = &extensionUIState{open: true, pending: &extConsentRequest{cmd: extension.CommandSpec{Permissions: perms}, ext: extension.LoadedExtension{Manifest: extension.Manifest{Name: "Permission Demo", Version: "1.0"}, Executable: "/extensions/demo/run"}}}
				session, err := headless.Open(newConfig(state), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				driver := session.Driver()
				if err := driver.Resize(size[0], size[1]); err != nil {
					t.Fatal(err)
				}
				check := func() {
					t.Helper()
					if problems := headless.CheckLayout(driver.Snapshot()); len(problems) > 0 {
						t.Fatalf("layout %v", problems)
					}
				}
				check()
				labels := func() string {
					var b strings.Builder
					for _, txt := range driver.Snapshot().Texts {
						b.WriteString(txt.Value)
						b.WriteByte('\n')
					}
					return b.String()
				}
				if !strings.Contains(labels(), "Permissions (8)") {
					t.Fatalf("missing count in %s", labels())
				}
				before := state.extensions.consentOffset
				var bounds gfx.Rect
				for _, hit := range driver.Snapshot().Hits {
					if hit.ID == extConsentListID {
						bounds = hit.Bounds
					}
				}
				if bounds.Width == 0 {
					t.Fatal("no scrollable list")
				}
				if err := driver.Scroll(gfx.ScrollEvent{X: bounds.X + 10, Y: bounds.Y + 10, DeltaY: 60}); err != nil {
					t.Fatal(err)
				}
				if state.extensions.consentOffset <= before {
					t.Fatal("wheel did not scroll")
				}
				if err := driver.Key(gfx.KeyHome, 0); err != nil {
					t.Fatal(err)
				}
				if state.extensions.consentOffset != 0 {
					t.Fatal("Home did not reset")
				}
				for _, key := range []gfx.Key{gfx.KeyDown, gfx.KeyUp, gfx.KeyPageDown, gfx.KeyEnd} {
					if err := driver.Key(key, 0); err != nil {
						t.Fatal(err)
					}
					check()
				}
				if !strings.Contains(labels(), "read_selection") {
					t.Fatal("last permission inaccessible")
				}
				if dir := os.Getenv("VIVAPAD_BATCH2_SCREENSHOTS"); dir != "" {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					if err := session.Screenshot(filepath.Join(dir, fmt.Sprintf("consent-%v-%dx%d.png", dark, size[0], size[1]))); err != nil {
						t.Fatal(err)
					}
				}
				clickID(t, driver, extConsentDenyID)
				if state.extensions.pending != nil {
					t.Fatal("deny did not respond")
				}
			})
		}
	}
}
