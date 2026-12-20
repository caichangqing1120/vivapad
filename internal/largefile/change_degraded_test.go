package largefile

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// forceDegradedStamps makes every opened file look like it lives on a file
// system without a change time, as FAT32/exFAT and some SMB mounts do.
func forceDegradedStamps(t *testing.T) {
	t.Helper()
	previous := readChangeStamp
	readChangeStamp = func(_ *os.File, info os.FileInfo) (changeStamp, error) {
		return changeStamp{seconds: info.ModTime().UnixNano(), size: info.Size(), degraded: true}, nil
	}
	t.Cleanup(func() { readChangeStamp = previous })
}

func TestDegradedChangeStampStillSavesOnUnchangedBase(t *testing.T) {
	forceDegradedStamps(t)
	path := filepath.Join(t.TempDir(), "fat32.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta\n"), 0600); err != nil {
		t.Fatal(err)
	}
	base, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	if !base.openedStamp.degraded || base.stampSampleErr != nil || base.stampSample.size != int64(len("alpha\nbeta\n")) {
		t.Fatalf("degraded baseline not captured: stamp=%+v sampleErr=%v", base.openedStamp, base.stampSampleErr)
	}
	overlay := NewOverlay(base)
	if err := overlay.Insert(0, []byte("edit\n")); err != nil {
		t.Fatal(err)
	}
	if err := overlay.Save(context.Background()); err != nil {
		t.Fatalf("degraded change stamp refused an unchanged base: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "edit\nalpha\nbeta\n" {
		t.Fatalf("saved contents = %q, %v", contents, err)
	}
}

func TestDegradedChangeStampDetectsEqualSizeRewriteWithRestoredModTime(t *testing.T) {
	forceDegradedStamps(t)
	for _, operation := range []string{"save", "replace"} {
		t.Run(operation, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "fat32.txt")
			original := bytes.Repeat([]byte("A"), 4096)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			base, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer base.Close()
			overlay := NewOverlay(base)
			if err := overlay.Insert(0, []byte("edited\n")); err != nil {
				t.Fatal(err)
			}
			// Rewrite the same number of bytes and restore the old timestamp:
			// only the head/tail content baseline can expose this.
			external := bytes.Repeat([]byte("B"), len(original))
			if err := os.WriteFile(path, external, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			var operationErr error
			if operation == "save" {
				operationErr = overlay.Save(context.Background())
			} else {
				_, operationErr = base.ReplaceAll(context.Background(), "B", "C", SearchOptions{})
			}
			if !errors.Is(operationErr, ErrChanged) {
				t.Fatalf("%s accepted external rewrite: %v", operation, operationErr)
			}
			contents, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(contents, external) {
				t.Fatalf("failed %s damaged the original file: %v", operation, readErr)
			}
		})
	}
}

func TestDegradedChangeStampTailRewriteDetected(t *testing.T) {
	forceDegradedStamps(t)
	path := filepath.Join(t.TempDir(), "fat32.bin")
	original := append(bytes.Repeat([]byte("H"), baselineSampleBytes), []byte(strings.Repeat("T", 512))...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	base, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	external := bytes.Clone(original)
	copy(external[len(external)-16:], []byte("XXXXXXXXXXXXXXX!"))
	if err := os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := base.ReplaceAll(context.Background(), "H", "I", SearchOptions{}); !errors.Is(err, ErrChanged) {
		t.Fatalf("tail rewrite accepted: %v", err)
	}
}
