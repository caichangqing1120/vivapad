package main

import (
	"path/filepath"
	"testing"
	"time"
	"vivapad/internal/preferences"
)

func TestStabilityFreshOverlayResults(t *testing.T) {
	s, drv := startDriver(t)
	d := editOverlayTab(t, s)
	if e := d.Overlay().Insert(0, []byte("edited again ")); e != nil {
		t.Fatal(e)
	}
	s.query.Insert("draft")
	s.startLargeSearch(d, true, false)
	pumpUntil(t, drv, 3*time.Second, func() bool { return s.largeSearch == nil })
	if len(s.fileResults.Matches) != 1 {
		t.Fatal("fixture no results", s.notice)
	}
	if !s.openFileResult(0) {
		t.Errorf("fresh result rejected; search stored=%d, overlay=%d notice=%s", s.fileResults.Matches[0].LargeRevision, d.Overlay().Version(), s.notice)
	}
}

func TestStabilityLocalHistoryMerge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	a, b := newStartupModelMode(nil, path, false), newStartupModelMode(nil, path, true)
	defer b.shutdownLightRecovery(false)
	a.recordFindHistory("needle-a")
	b.wrap = !b.wrap
	if e := b.savePreferences(); e != nil {
		t.Fatal(e)
	}
	v, e := preferences.LoadLocal(a.localStatePath)
	if e != nil || len(v.FindHistory) != 1 || v.FindHistory[0] != "needle-a" {
		t.Errorf("wrap erased history: %+v %v", v, e)
	}
	b.recordFindHistory("needle-b")
	v, e = preferences.LoadLocal(a.localStatePath)
	if e != nil || len(v.FindHistory) != 2 || v.FindHistory[0] != "needle-b" || v.FindHistory[1] != "needle-a" {
		t.Errorf("lost concurrent search: %+v %v", v, e)
	}
}
