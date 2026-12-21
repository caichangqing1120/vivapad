package privatejson

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ReadRegularFile reads path after verifying it is a bounded regular file and
// that the opened handle still refers to the same file. When another process
// atomically replaces the file between Lstat and Open, the read is retried on
// the new inode instead of failing the caller.
func ReadRegularFile(path string, limit int64) ([]byte, error) {
	const attempts = 4
	for attempt := 0; attempt < attempts; attempt++ {
		bound, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !bound.Mode().IsRegular() || bound.Size() > limit {
			return nil, fmt.Errorf("invalid configuration file size or type")
		}
		file, err := openConfig(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && attempt < attempts-1 {
				continue
			}
			return nil, err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > limit {
			file.Close()
			return nil, fmt.Errorf("invalid configuration file size or type")
		}
		if !os.SameFile(bound, info) {
			file.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, limit+1))
		file.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("invalid configuration file size or type")
		}
		return data, nil
	}
	return nil, fmt.Errorf("invalid configuration file size or type")
}

func Load(path string, limit int64, dst any) error {
	if path == "" {
		return nil
	}
	bound, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bound.Mode().IsRegular() || bound.Size() > limit {
		return fmt.Errorf("invalid configuration file size or type")
	}
	file, err := openConfig(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > limit || !os.SameFile(bound, info) {
		return fmt.Errorf("invalid configuration file size or type")
	}
	reader := &io.LimitedReader{R: file, N: limit + 1}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF || reader.N == 0 {
		return fmt.Errorf("configuration has trailing data or exceeds its size limit")
	}
	return nil
}

// Save writes value to path under the cross-process lock for path.
func Save(path string, limit int64, value any) error {
	if path == "" {
		return errors.New("configuration storage unavailable")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("configuration exceeds its size limit")
	}
	return WriteAtomic(path, data)
}

// WriteAtomic writes data to path atomically while holding the cross-process
// lock for path.
func WriteAtomic(path string, data []byte) error {
	if path == "" {
		return errors.New("choose a path before saving")
	}
	return WithLock(path, func() error {
		return WriteAtomicLocked(path, data)
	})
}

// WriteAtomicNoLock writes data to path atomically without an advisory lock.
// Use it for user-chosen export destinations, where an extra lock entry for an
// arbitrary export path is unnecessary; shared configuration files must use
// WriteAtomic.
func WriteAtomicNoLock(path string, data []byte) error {
	return writeAtomic(path, data)
}

// WriteAtomicLocked writes data to path atomically. The caller must already
// hold the lock for path (for example through WithLock).
func WriteAtomicLocked(path string, data []byte) error {
	return writeAtomic(path, data)
}

func writeAtomic(path string, data []byte) error {
	if path == "" {
		return errors.New("choose a path before saving")
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("configuration directory is not a regular directory")
	}
	if existing, err := os.Lstat(path); err == nil {
		if !existing.Mode().IsRegular() {
			return fmt.Errorf("configuration target is not a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(directory, ".vivapad-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err := temp.Chmod(0600); err != nil {
		return err
	}
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return Replace(temp.Name(), path)
}
