package privatejson

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func assertNoLockFiles(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".lock") {
			t.Fatalf("lock file left in %s: %s", dir, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLockPathLivesOutsideTargetDirectory(t *testing.T) {
	SetLockDir("")
	t.Cleanup(func() { SetLockDir("") })
	syncDir := filepath.Join(t.TempDir(), "iCloud", "VivaPad")
	if err := os.MkdirAll(syncDir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(syncDir, "settings.json")
	lockPath := LockPath(target)
	if lockPath == "" {
		t.Fatal("empty lock path")
	}
	rel, err := filepath.Rel(filepath.Dir(target), lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
		t.Fatalf("lock path %q is inside target directory %q", lockPath, filepath.Dir(target))
	}
	if lockPath != LockPath(target) {
		t.Fatal("lock path is not deterministic")
	}
	if lockPath == LockPath(filepath.Join(filepath.Dir(target), "udl.json")) {
		t.Fatal("distinct targets share one lock path")
	}
	lock, err := AcquireLock(target)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(lockPath); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("lock file missing at %q: %v", lockPath, err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	assertNoLockFiles(t, filepath.Dir(target))
}

func TestLockPathStableBeforeAndAfterDirectoryCreation(t *testing.T) {
	SetLockDir("")
	t.Cleanup(func() { SetLockDir("") })
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	target := filepath.Join(link, "new", "recent.json")
	before := LockPath(target)
	if err := os.MkdirAll(filepath.Join(realDir, "new"), 0700); err != nil {
		t.Fatal(err)
	}
	after := LockPath(target)
	if before != after {
		t.Fatalf("lock path changed after directory creation: %q != %q", before, after)
	}
}

func TestLockBlocksSecondAcquirerAfterDirectoryCreation(t *testing.T) {
	SetLockDir("")
	t.Cleanup(func() { SetLockDir("") })
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	target := filepath.Join(link, "new", "recent.json")
	first, err := AcquireLock(target)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	if err := os.MkdirAll(filepath.Join(realDir, "new"), 0700); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if second, err := AcquireLockTimeout(target, 150*time.Millisecond); err == nil {
		second.Release()
		t.Fatal("second lock acquired while first was held after directory creation")
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("second acquirer returned after %v, expected to wait for the lock", elapsed)
	}
}

func TestConcurrentRecordAddsUnderSymlinkAncestorWithoutLoss(t *testing.T) {
	SetLockDir("")
	t.Cleanup(func() { SetLockDir("") })
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	target := filepath.Join(link, "new", "recent.json")
	const writers = 12
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := WithLock(target, func() error {
				var state struct {
					Items []int `json:"items"`
				}
				if data, err := os.ReadFile(target); err == nil {
					if err := json.Unmarshal(data, &state); err != nil {
						return err
					}
				} else if !os.IsNotExist(err) {
					return err
				}
				state.Items = append(state.Items, 1)
				data, err := json.Marshal(state)
				if err != nil {
					return err
				}
				return WriteAtomicLocked(target, data)
			})
			if err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Items []int `json:"items"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != writers {
		t.Fatalf("recorded %d items, want %d", len(state.Items), writers)
	}
}

func TestConfiguredLockDirKeepsLocksOutOfSyncDirectory(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), "VivaPad-state", "locks")
	SetLockDir(lockDir)
	t.Cleanup(func() { SetLockDir("") })
	syncDir := filepath.Join(t.TempDir(), "OneDrive", "VivaPad")
	target := filepath.Join(syncDir, "settings.json")
	lockPath := LockPath(target)
	if filepath.Dir(lockPath) != lockDir {
		t.Fatalf("lock dir = %q, want %q", filepath.Dir(lockPath), lockDir)
	}
	if err := WriteAtomic(target, []byte(`{"version":12}`)); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(lockPath); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("lock file missing in state lock dir %q: %v", lockDir, err)
	}
	assertNoLockFiles(t, syncDir)
}
