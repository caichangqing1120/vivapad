package recent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"vivapad/internal/document"
)

func TestAddMovesExistingPathToFrontAndCapsHistory(t *testing.T) {
	root := t.TempDir()
	var entries []Entry
	for index := 0; index < 13; index++ {
		entries = Add(entries, Entry{Path: filepath.Join(root, string(rune('a'+index))+".txt")})
	}
	if len(entries) != 10 || filepath.Base(entries[0].Path) != "m.txt" || filepath.Base(entries[9].Path) != "d.txt" {
		t.Fatalf("bounded history = %+v", entries)
	}
	updated := Add(entries, Entry{Path: filepath.Join(root, "f.txt"), Encoding: document.GB18030})
	if len(updated) != 10 || filepath.Base(updated[0].Path) != "f.txt" || updated[0].Encoding != document.GB18030 {
		t.Fatalf("deduplicated history = %+v", updated)
	}
	count := 0
	for _, entry := range updated {
		if entry.Path == updated[0].Path {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("duplicate path count = %d", count)
	}
}

func TestMergeKeepsNewestRecordPerPath(t *testing.T) {
	now := time.Now().UTC()
	path := filepath.Join(t.TempDir(), "doc.txt")
	newer := Entry{Path: path, Encoding: document.UTF8, UsedAt: now}
	older := Entry{Path: path, Encoding: document.GB18030, UsedAt: now.Add(-time.Hour)}
	merged := mergeEntries([]Entry{newer}, []Entry{older})
	if len(merged) != 1 || !merged[0].UsedAt.Equal(newer.UsedAt) || merged[0].Encoding != document.UTF8 {
		t.Fatalf("stale entry won the merge: %+v", merged)
	}
	merged = mergeEntries([]Entry{older}, []Entry{newer})
	if len(merged) != 1 || !merged[0].UsedAt.Equal(newer.UsedAt) {
		t.Fatalf("newest entry lost: %+v", merged)
	}
}

func TestRemoveDeletesOnlyTargetAndPreservesOtherEntries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "recent.json")
	first, second := filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt")
	now := time.Now().UTC()
	for _, entry := range []Entry{{Path: first, UsedAt: now}, {Path: second, UsedAt: now.Add(-time.Minute)}} {
		if _, err := Record(path, entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := Remove(path, first); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got) != 1 || got[0].Path != second {
		t.Fatalf("history after remove = %+v, %v", got, err)
	}
	// Removing an absent entry leaves the remaining history untouched.
	if err := Remove(path, first); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || len(got) != 1 || got[0].Path != second {
		t.Fatalf("absent remove changed history = %+v, %v", got, err)
	}
	if err := Remove(path, second); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || len(got) != 0 {
		t.Fatalf("history after removing last entry = %+v, %v", got, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty history file survived remove: %v", err)
	}
}

func TestRemoveAndRecordConcurrentPreserveOtherEntries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "recent.json")
	removed, kept := filepath.Join(root, "removed.txt"), filepath.Join(root, "kept.txt")
	now := time.Now().UTC()
	for _, entry := range []Entry{{Path: removed, UsedAt: now}, {Path: kept, UsedAt: now.Add(-time.Minute)}} {
		if _, err := Record(path, entry); err != nil {
			t.Fatal(err)
		}
	}
	const additions = 4
	var wg sync.WaitGroup
	errs := make(chan error, additions+1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := Remove(path, removed); err != nil {
			errs <- err
		}
	}()
	for index := 0; index < additions; index++ {
		added := filepath.Join(root, fmt.Sprintf("added-%d.txt", index))
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			if _, err := Record(path, Entry{Path: target}); err != nil {
				errs <- err
			}
		}(added)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	entries, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		seen[filepath.Base(entry.Path)] = true
	}
	if seen["removed.txt"] {
		t.Fatalf("removed entry resurrected: %+v", entries)
	}
	if !seen["kept.txt"] || len(entries) != additions+1 {
		t.Fatalf("concurrent additions lost: %+v", entries)
	}
}

func TestRemoveThenRecordFromAnotherWindowDoesNotResurrect(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "recent.json")
	removed, kept, added := filepath.Join(root, "removed.txt"), filepath.Join(root, "kept.txt"), filepath.Join(root, "added.txt")
	now := time.Now().UTC()
	for _, entry := range []Entry{{Path: removed, UsedAt: now}, {Path: kept, UsedAt: now.Add(-time.Minute)}} {
		if _, err := Record(path, entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := Remove(path, removed); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(path, Entry{Path: added, UsedAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	entries, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Path != added || entries[1].Path != kept {
		t.Fatalf("history after remove and record = %+v", entries)
	}
}

func TestClearThenRecordDoesNotResurrectClearedEntries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "recent.json")
	cleared, added := filepath.Join(root, "cleared.txt"), filepath.Join(root, "added.txt")
	if _, err := Record(path, Entry{Path: cleared}); err != nil {
		t.Fatal(err)
	}
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(path, Entry{Path: added}); err != nil {
		t.Fatal(err)
	}
	entries, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != added {
		t.Fatalf("history after clear and record = %+v", entries)
	}
}

func TestPrivateRecentHistoryRoundTripAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "VivaPad", "recent.json")
	want := []Entry{{Path: filepath.Join(t.TempDir(), "chinese.txt"), Encoding: document.GB18030, UsedAt: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)}}
	if _, err := Record(path, want[0]); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v, %v", got, err)
	}
	fileInfo, err := os.Stat(path)
	if err != nil || !privateMode(fileInfo.Mode()) {
		t.Fatalf("file mode = %+v, %v", fileInfo, err)
	}
	directoryInfo, err := os.Stat(filepath.Dir(path))
	if err != nil || !privateDirMode(directoryInfo.Mode()) {
		t.Fatalf("directory mode = %+v, %v", directoryInfo, err)
	}
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if entries, err := Load(path); err != nil || len(entries) != 0 {
		t.Fatalf("cleared history = %+v, %v", entries, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("history file survived clear: %v", err)
	}
}

func TestRecentHistoryPersistsRegisteredCharacterSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recent.json")
	want := []Entry{{Path: filepath.Join(t.TempDir(), "japanese.txt"), Encoding: document.ShiftJIS, UsedAt: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)}}
	if _, err := Record(path, want[0]); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("registered history = %+v, %v", got, err)
	}
}

func TestRecentHistoryRejectsInvalidAndOversizedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recent.json")
	for _, content := range []string{
		"{",
		`{"version":2,"entries":[]}`,
		`{"version":1,"entries":[{"path":"relative.txt"}]}`,
		`{"version":1,"entries":[{"path":"/tmp/a.txt","encoding":99}]}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted bad history: %q", content)
		}
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"entries":[]}`+strings.Repeat(" ", 1<<20)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("oversized history accepted")
	}
}

// privateMode reports whether mode carries the private-file metadata this
// platform supports: POSIX 0600 on macOS and Linux, or a writable regular file
// on Windows, where Go reports synthetic permission bits and VivaPad keeps the
// privacy of its stores in the profile directory ACL (a separate gate).
func privateMode(mode os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return mode.IsRegular() && mode.Perm()&0200 != 0
	}
	return mode.Perm() == 0600
}

// privateDirMode reports whether mode carries a private directory's metadata:
// POSIX 0700 on macOS and Linux, or a writable directory on Windows.
func privateDirMode(mode os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return mode.IsDir() && mode.Perm()&0200 != 0
	}
	return mode.Perm() == 0700
}
