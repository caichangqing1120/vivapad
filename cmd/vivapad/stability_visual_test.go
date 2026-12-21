package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"vivapad/internal/drafttrash"
	"vivapad/internal/preferences"
)

// Exercise the same controls on a narrow and full desktop. Screenshots are
// opt-in because some test hosts only provide a layout driver.
func TestStabilityWorkflowsHeadless(t *testing.T) {
	output := os.Getenv("VIVAPAD_STABILITY_SHOTS")
	if output != "" {
		if err := os.MkdirAll(output, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, theme string
		w, h        int
	}{{"light", "Theme: Classic Light", 900, 720}, {"dark", "Theme: Modern Dark", 1280, 800}} {
		t.Run(tc.name, func(t *testing.T) {
			setup := func(t *testing.T) (*model, *headless.Session) {
				t.Helper()
				s := newModel()
				dir := t.TempDir()
				s.draftTrashPath = filepath.Join(dir, "draft_trash.json")
				s.preferencesPath = filepath.Join(dir, "settings.json")
				s.command(tc.theme)
				session, err := headless.Open(newConfig(s), nil, headless.Options{Scale: 2})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { session.Close() })
				if err := session.Resize(tc.w, tc.h); err != nil {
					t.Fatal(err)
				}
				if err := session.Driver().Pump(); err != nil {
					t.Fatal(err)
				}
				return s, session
			}
			capture := func(t *testing.T, session *headless.Session, scene string) {
				t.Helper()
				if err := session.Driver().Pump(); err != nil {
					t.Fatal(err)
				}
				if issues := headless.CheckLayout(session.Snapshot()); len(issues) != 0 {
					t.Fatalf("%s layout: %+v", scene, issues)
				}
				if output != "" {
					if err := session.Screenshot(filepath.Join(output, tc.name+"-"+scene+".png")); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Run("new-file", func(t *testing.T) {
				s, session := setup(t)
				drv := session.Driver()
				path := filepath.Join(t.TempDir(), "notes.txt")
				s.openArguments([]string{path}, nil)
				if err := drv.Pump(); err != nil {
					t.Fatal(err)
				}
				clickID(t, drv, editorID)
				if err := drv.Type("Save this draft"); err != nil {
					t.Fatal(err)
				}
				if _, err := drv.ShortcutChord(primary(), 's'); err != nil {
					t.Fatal(err)
				}
				capture(t, session, "first-save")
				if snapshotHasHit(drv.Snapshot(), onboardingTipOpenID) && time.Now().Before(s.toast.until) {
					t.Error("onboarding overlaps save toast")
				}
				if b, err := os.ReadFile(path); err != nil || string(b) != "Save this draft" {
					t.Fatalf("saved %q, err=%v notice=%s", b, err, s.notice)
				}
				s.applyLaunchPlan(launchPlan{readStdin: true, wait: true}, "stdin from command line", false)
				s.invalidator.Invalidate()
				capture(t, session, "stdin")
			})
			t.Run("archive", func(t *testing.T) {
				s, session := setup(t)
				s.closeUnsavedDraftToTrash = true
				for i := range drafttrash.MaxEntries {
					if _, _, err := s.ensureDraftTrash().Record("draft", "", fmt.Sprintf("Working draft %d", i), s.nowTime()); err != nil {
						t.Fatal(err)
					}
				}
				s.space.Current().Editor.Insert("Unsaved notes")
				s.closeTab(0)
				s.invalidator.Invalidate()
				capture(t, session, "draft-full")
				if s.pendingClose < 0 {
					t.Fatal("missing confirmation")
				}
				if err := session.Driver().Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
				if !s.space.Current().Dirty() {
					t.Fatal("cancel lost draft")
				}
			})
			t.Run("search", func(t *testing.T) {
				s, session := setup(t)
				d := editOverlayTab(t, s)
				if err := d.Overlay().Insert(0, []byte(strings.Repeat("sample entry\n", 80))); err != nil {
					t.Fatal(err)
				}
				s.query.Insert("entry")
				s.startLargeSearch(d, true, false)
				pumpUntil(t, session.Driver(), 5*time.Second, func() bool { return s.largeSearch == nil })
				capture(t, session, "search")
				if !s.openFileResult(9) {
					t.Fatal(s.notice)
				}
				v := s.largeView(d, 0)
				v.rangeActive = true
				v.rangeAnchor = 0
				v.rangeCaret = 26
				s.copyMarkdownSnippet()
				if !strings.Contains(session.Driver().Clipboard(), "L1-L2") {
					t.Fatal("bad selection", s.notice)
				}
				capture(t, session, "snippet")
			})
			for _, table := range []bool{false, true} {
				t.Run(fmt.Sprintf("table-%t", table), func(t *testing.T) {
					s, session := setup(t)
					drv := session.Driver()
					doc := s.space.Current()
					doc.Name = "events.log"
					doc.Editor.Insert(strings.Repeat("ERROR {\"service\":\"orders\",\"id\":42,\"duration\":317}\n", 32))
					doc.Editor.MoveTo(0, false)
					s.openLogFilter()
					if err := drv.Pump(); err != nil {
						t.Fatal(err)
					}
					if err := drv.Type("ERROR"); err != nil {
						t.Fatal(err)
					}
					if err := drv.Key(gfx.KeyEnter, 0); err != nil {
						t.Fatal(err)
					}
					waitLogFilterDone(t, s, drv.Pump)
					target, name := logFilterToPipelineID, "pipeline"
					if table {
						target, name = logFilterToNDJSONID, "ndjson"
					} else {
						capture(t, session, "filter")
					}
					clickID(t, drv, target)
					waitLogFilterDone(t, s, drv.Pump)
					if s.space.Current() == doc {
						t.Fatal(s.notice)
					}
					if err := drv.Scroll(gfx.ScrollEvent{X: 250, Y: 310, DeltaY: 60}); err != nil {
						t.Fatal(err)
					}
					capture(t, session, name)
				})
			}
			t.Run("markdown", func(t *testing.T) {
				s, session := setup(t)
				dir := t.TempDir()
				path := filepath.Join(dir, "source.md")
				if err := os.WriteFile(path, []byte("# Guide\n\n[Continue](other.md#part-two)"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("# Notes\n\n"+strings.Repeat("First section\n\n", 40)+"## Part Two\n\n"+strings.Repeat("Second section\n\n", 20)), 0600); err != nil {
					t.Fatal(err)
				}
				s.openArguments([]string{path}, nil)
				s.command(markdownPreviewCommand)
				if err := session.Driver().Pump(); err != nil {
					t.Fatal(err)
				}
				clickHitLabelInScope(t, session.Driver(), markdownLinkScope, "Continue")
				capture(t, session, "markdown")
				if s.markdownScrollY <= 0 {
					t.Fatal("fragment not followed")
				}
			})
			t.Run("redaction", func(t *testing.T) {
				s, session := setup(t)
				s.redaction = preferences.DefaultRedaction()
				doc := s.space.Current()
				doc.Editor.Insert("client_secret=local-example")
				doc.Editor.SetSelection(text.Range{End: doc.Editor.RuneCount()})
				s.command("Preferences...")
				if err := session.Driver().Pump(); err != nil {
					t.Fatal(err)
				}
				clickID(t, session.Driver(), preferencesRedactionID)
				clickID(t, session.Driver(), preferencesRedactionEnabledID)
				capture(t, session, "redaction")
				if err := session.Driver().Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
				s.command(copyRedactedCommand)
				if clip := session.Driver().Clipboard(); clip == "" || strings.Contains(clip, "local-example") {
					t.Fatal("bad redacted clipboard")
				}
				capture(t, session, "masked-copy")
			})
		})
	}
}
