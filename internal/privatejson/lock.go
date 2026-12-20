package privatejson

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// DefaultLockTimeout bounds how long a writer waits for another process holding
// the advisory lock for the same configuration file.
const DefaultLockTimeout = 5 * time.Second

var (
	lockDirMu sync.RWMutex
	lockDir   string
)

// FileLock is an exclusive cross-process lock associated with a target file.
// The lock is held on a machine-local lock file keyed by the target path so
// atomic renames of the target do not invalidate it and lock files never land
// in a synced settings directory.
type FileLock struct {
	path    string
	file    *os.File
	release func(*os.File) error
}

// SetLockDir sets the machine-local directory for advisory lock files, which
// must be outside any synced settings directory. Passing "" restores the
// default OS-local lock directory.
func SetLockDir(dir string) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		lockDirMu.Lock()
		lockDir = ""
		lockDirMu.Unlock()
		return
	}
	clean := filepath.Clean(trimmed)
	if absolute, err := filepath.Abs(clean); err == nil {
		clean = absolute
	}
	lockDirMu.Lock()
	lockDir = clean
	lockDirMu.Unlock()
}

func lockDirectory() string {
	lockDirMu.RLock()
	configured := lockDir
	lockDirMu.RUnlock()
	if configured != "" {
		return configured
	}
	return defaultLockDirectory()
}

func defaultLockDirectory() string {
	root := os.TempDir()
	identity := ""
	if dir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(dir) != "" {
		identity = dir
	} else if dir, err := os.UserHomeDir(); err == nil && strings.TrimSpace(dir) != "" {
		identity = dir
	}
	if identity == "" {
		return filepath.Join(root, "vivapad-locks")
	}
	sum := sha256.Sum256([]byte(filepath.Clean(identity)))
	return filepath.Join(root, "vivapad-locks-"+hex.EncodeToString(sum[:8]))
}

// LockPath returns the machine-local lock-file path used for path.
func LockPath(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Join(lockDirectory(), lockFileName(path))
}

func lockFileName(path string) string {
	cleaned := filepath.Clean(path)
	if absolute, err := filepath.Abs(cleaned); err == nil {
		cleaned = absolute
	}
	// Resolve symlinked directories so two spellings of the same target share
	// one lock. Resolve the nearest existing ancestor and re-append the
	// missing components so a target directory that does not exist yet hashes
	// to the same lock name before and after it is created.
	directory := resolveExistingPrefix(filepath.Dir(cleaned))
	cleaned = filepath.Join(directory, filepath.Base(cleaned))
	if runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	sum := sha256.Sum256([]byte(cleaned))
	return hex.EncodeToString(sum[:16]) + ".lock"
}

// resolveExistingPrefix resolves symlinks in the longest existing prefix of
// path and appends the remaining components unchanged.
func resolveExistingPrefix(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolveExistingPrefix(parent), filepath.Base(path))
}

// AcquireLock acquires the exclusive lock for path using DefaultLockTimeout.
func AcquireLock(path string) (*FileLock, error) {
	return AcquireLockTimeout(path, DefaultLockTimeout)
}

// AcquireLockTimeout acquires the exclusive lock for path, retrying until
// timeout elapses.
func AcquireLockTimeout(path string, timeout time.Duration) (*FileLock, error) {
	if path == "" {
		return nil, errors.New("choose a path before locking")
	}
	lockPath := LockPath(path)
	directory := filepath.Dir(lockPath)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(lockPath); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("configuration lock is not a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	bound, err := os.Lstat(lockPath)
	if err != nil || !bound.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("configuration lock is not a regular file")
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(bound, opened) {
		file.Close()
		return nil, fmt.Errorf("configuration lock changed while opening")
	}
	if timeout <= 0 {
		timeout = DefaultLockTimeout
	}
	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		err = lockFileExclusive(file)
		if err == nil {
			return &FileLock{path: lockPath, file: file, release: unlockFile}, nil
		}
		if !isLockBusy(err) {
			file.Close()
			return nil, err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			file.Close()
			return nil, fmt.Errorf("timed out waiting for configuration lock %s", filepath.Base(path))
		}
		wait := backoff
		if wait > remaining {
			wait = remaining
		}
		time.Sleep(wait)
		if backoff < 25*time.Millisecond {
			backoff *= 2
		}
	}
}

// Release unlocks and closes the lock file. It is safe to call more than once.
func (l *FileLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	file := l.file
	release := l.release
	l.file = nil
	var unlockErr error
	if release != nil {
		unlockErr = release(file)
	}
	closeErr := file.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// WithLock runs fn while holding the exclusive cross-process lock for path.
func WithLock(path string, fn func() error) error {
	lock, err := AcquireLock(path)
	if err != nil {
		return err
	}
	defer lock.Release()
	return fn()
}

// WithLockTimeout runs fn while holding the exclusive cross-process lock for
// path with an explicit wait budget.
func WithLockTimeout(path string, timeout time.Duration, fn func() error) error {
	lock, err := AcquireLockTimeout(path, timeout)
	if err != nil {
		return err
	}
	defer lock.Release()
	return fn()
}
