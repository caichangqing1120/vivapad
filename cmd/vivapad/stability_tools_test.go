package main

import (
	"github.com/vivaui/viva/gfx"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"vivapad/internal/preferences"
)

func TestStabilityLogRelay(t *testing.T) {
	for _, table := range []bool{true, false} {
		s, drv := startDriver(t)
		if e := drv.Resize(1280, 800); e != nil {
			t.Fatal(e)
		}
		d := s.space.Current()
		d.Name = "service.log"
		body := "ERROR {\"message\":\"" + strings.Repeat("x", 3000) + "\",\"id\":\"end-marker\"}\n"
		d.Editor.Insert(body)
		d.Editor.ClearHistory()
		s.openLogFilter()
		if e := drv.Pump(); e != nil {
			t.Fatal(e)
		}
		if e := drv.Type("ERROR"); e != nil {
			t.Fatal(e)
		}
		if e := drv.Key(gfx.KeyEnter, 0); e != nil {
			t.Fatal(e)
		}
		waitLogFilterDone(t, s, drv.Pump)
		if len(s.logFilter.result.Matches) != 1 {
			t.Fatal("not matched")
		}
		id := logFilterToPipelineID
		if table {
			id = logFilterToNDJSONID
		}
		clickID(t, drv, id)
		waitLogFilterDone(t, s, drv.Pump)
		if e := drv.Pump(); e != nil {
			t.Fatal(e)
		}
		if s.space.Current() == d || !strings.Contains(s.space.Current().Editor.String(), "end-marker") {
			t.Errorf("table=%t src=%d dest=%s len=%d notice=%s", table, len(body), s.space.Current().Name, len(s.space.Current().Editor.String()), s.notice)
		}
	}
}

func TestStabilityLargeSnippet(t *testing.T) {
	s, drv := startDriver(t)
	d := openOverlayTab(t, s)
	if e := d.EnableOverlayEdit(); e != nil {
		t.Fatal(e)
	}
	if e := d.Overlay().Insert(0, []byte("line1\nline2\nline3\nline4\n")); e != nil {
		t.Fatal(e)
	}
	s.invalidator.Invalidate()
	if e := drv.Pump(); e != nil {
		t.Fatal(e)
	}
	v := s.largeView(d, 0)
	if !strings.HasPrefix(v.value, "line1\nline2\nline3") {
		t.Fatal("bad fixture", v.value)
	}
	for _, reverse := range []bool{false, true} {
		v.anchor = 0
		v.caret = 17
		if reverse {
			v.anchor, v.caret = v.caret, v.anchor
		}
		drv.SetClipboard("")
		s.command(copyMarkdownSnippetCommand)
		if !strings.Contains(drv.Clipboard(), "L1-L3") {
			t.Errorf("snippet got %q notice=%q", drv.Clipboard(), s.notice)
		}
	}
}

func TestStabilityMarkdownFragment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "front.md")
	for n, v := range map[string]string{"front.md": "# Front\n\n[Other](./other.md#middle)\n", "other.md": "# Start\n\n" + strings.Repeat("long line words\n\n", 65) + "## Middle\n\nend\n"} {
		if e := os.WriteFile(filepath.Join(dir, n), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s := newStartupModel([]string{path}, filepath.Join(dir, "session.json"))
	s.command(markdownPreviewCommand)
	_, drv := openHeadlessState(t, s, 900, 720)
	clickHitLabelInScope(t, drv, markdownLinkScope, "Other")
	if e := drv.Pump(); e != nil {
		t.Fatal(e)
	}
	if s.markdownScrollY <= 0 {
		t.Errorf("doc=%s y=%v max=%v notice=%s", s.space.Current().Name, s.markdownScrollY, s.markdownMaxScroll, s.notice)
	}
}

func TestStabilityRedactionRefusesPartialClipboard(t *testing.T) {
	s, drv := startDriver(t)
	s.redaction = preferences.DefaultRedaction()
	s.redaction.Enabled = true
	original := strings.Repeat("password=\"\" ", 10001) + "password=private"
	d := s.space.Current()
	d.Editor.Insert(original)
	drv.SetClipboard("before")
	s.copyRedactedText(d)
	if drv.Clipboard() != "before" || d.Editor.String() != original || !strings.Contains(s.notice, "failed") {
		t.Fatalf("partial redaction copied. notice=%s", s.notice)
	}
}
func TestStabilityRelayRejectsStaleDocument(t *testing.T) {
	s, driver := startDriver(t)
	d := s.space.Current()
	d.Editor.Insert("ERROR one\n")
	s.openLogFilter()
	s.logFilter.query.Insert("ERROR")
	s.runLogFilter()
	waitLogFilterDone(t, s, driver.Pump)
	d.Editor.Insert("ERROR another\n")
	s.relayLogFilterToPipeline()
	waitLogFilterDone(t, s, driver.Pump)
	if s.space.Current() != d || s.notice != staleSearchResultNotice {
		t.Errorf("stale results used: %q", s.notice)
	}
}
