package largefile

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixtureTB(t testing.TB, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "overlay-源😀.txt")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Always reopen the output path, never inspect the retired source handle.
// In particular no test manually renames/deletes/replaces an open source;
// Windows replacement semantics are exercised only through Save's existing
// commitReplacement helper. Native Windows execution is still required in CI.
func readSaved(t testing.TB, path string) []byte {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOverlaySaveAndRebase(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"empty", ""}, {"mixed bytes", "base\r\n猫\x00tail"}, {"multiple pages", strings.Repeat("a", pageSize+33)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, path := openOverlay(t, []byte(tc.source))
			if err := o.Insert(0, []byte("prefix\n")); err != nil {
				t.Fatal(err)
			}
			if err := o.Replace(o.Len()-2, o.Len(), []byte("尾\n")); err != nil {
				t.Fatal(err)
			}
			want := overlayBytes(t, o)
			if err := o.Save(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := readSaved(t, path)
			if !bytes.Equal(got, want) || sha256.Sum256(got) != sha256.Sum256(want) || !bytes.Equal(o.savedDigest, hashBytes(want)) {
				t.Fatal("saved bytes/digest differ")
			}
			if o.Dirty() || o.EditCount() != 2 {
				t.Fatal("save point/history")
			}
			if err := o.Save(context.Background()); !errors.Is(err, ErrChanged) {
				t.Fatalf("retired base reused: %v", err)
			}
			assertNoReplaceTemp(t, filepath.Dir(path))
			if !o.Undo() || !o.Dirty() || !o.Redo() || o.Dirty() {
				t.Fatal("undo/redo must track the saved state")
			}
			newBase, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer newBase.Close()
			if err := o.Rebase(newBase); err != nil {
				t.Fatal(err)
			}
			if o.Dirty() || o.EditCount() != 0 || o.AddedBytes() != 0 || o.Undo() || o.Redo() {
				t.Fatal("rebase did not reset overlay")
			}
			assertOverlay(t, o, want)
			if err := o.Insert(o.Len(), []byte("again")); err != nil {
				t.Fatal(err)
			}
			if err := o.Save(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := readSaved(t, path); !bytes.Equal(got, append(bytes.Clone(want), []byte("again")...)) {
				t.Fatal("second save after rebase")
			}
		})
	}
}

func hashBytes(data []byte) []byte {
	digest := sha256.Sum256(data)
	return digest[:]
}

func TestOverlaySaveEmptyOutput(t *testing.T) {
	o, path := openOverlay(t, []byte("all deleted"))
	if err := o.Delete(0, o.Len()); err != nil {
		t.Fatal(err)
	}
	if err := o.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(readSaved(t, path)) != 0 || !bytes.Equal(o.savedDigest, hashBytes(nil)) {
		t.Fatal("empty save")
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestOverlayRebaseRejectsWrongBaseAndUnsavedEdits(t *testing.T) {
	o, path := openOverlay(t, []byte("abc"))
	if err := o.Rebase(o.base); !errors.Is(err, ErrChanged) {
		t.Fatalf("rebase before save: %v", err)
	}
	if err := o.Insert(0, []byte("!")); err != nil {
		t.Fatal(err)
	}
	if err := o.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"short", "xxxx"} {
		wrong, _ := openOverlay(t, []byte(data))
		if err := o.Rebase(wrong.base); !errors.Is(err, ErrChanged) {
			t.Fatalf("wrong base %q: %v", data, err)
		}
	}
	newBase, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer newBase.Close()
	if err := o.Insert(0, []byte("?")); err != nil {
		t.Fatal(err)
	}
	if err := o.Rebase(newBase); !errors.Is(err, ErrChanged) || !o.Dirty() || o.EditCount() != 2 {
		t.Fatalf("unsaved edits lost: %v", err)
	}
	if !o.Undo() {
		t.Fatal("undo to save point")
	}
	if err := o.Rebase(newBase); err != nil {
		t.Fatal(err)
	}
	assertOverlay(t, o, []byte("!abc"))
}

func TestOverlaySaveRejectsExternalChanges(t *testing.T) {
	for _, change := range []string{"rewrite", "append", "restored mtime", "refresh", "permissions"} {
		t.Run(change, func(t *testing.T) {
			o, path := openOverlay(t, []byte("alpha\n"))
			if err := o.Insert(0, []byte("edit")); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if change == "permissions" {
				if err := os.Chmod(path, 0400); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(path, 0600) })
			} else {
				data := []byte("omega\n")
				if change == "append" || change == "refresh" {
					data = []byte("alpha\nmore\n")
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				if change == "restored mtime" {
					if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				}
				if change == "refresh" {
					if _, err := o.base.Refresh(); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := readSaved(t, path)
			if err := o.Save(context.Background()); !errors.Is(err, ErrChanged) {
				t.Fatalf("external change accepted: %v", err)
			}
			if !bytes.Equal(readSaved(t, path), before) || !o.Dirty() {
				t.Fatal("refused save changed target/edits")
			}
			assertNoReplaceTemp(t, filepath.Dir(path))
		})
	}
}

func TestOverlaySaveRejectsReadOnlySource(t *testing.T) {
	path := fixtureTB(t, []byte("original"))
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0600) })
	base, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	o := NewOverlay(base)
	if err := o.Save(context.Background()); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("read-only save: %v", err)
	}
	if string(readSaved(t, path)) != "original" {
		t.Fatal("read-only source changed")
	}
}

func TestOverlaySaveCancellationDuringOutput(t *testing.T) {
	for _, added := range []bool{false, true} {
		t.Run(map[bool]string{false: "base piece", true: "added piece"}[added], func(t *testing.T) {
			source := bytes.Repeat([]byte("a"), 4*pageSize)
			o, path := openOverlay(t, source)
			if added {
				if err := o.Replace(0, o.Len(), bytes.Repeat([]byte("b"), 4*pageSize)); err != nil {
					t.Fatal(err)
				}
			} else if err := o.Insert(o.Len(), []byte("tail")); err != nil {
				t.Fatal(err)
			}
			sawOutput := false
			ctx := &replaceProbeContext{Context: context.Background(), probe: func() error {
				matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".vivapad-*"))
				if len(matches) > 0 {
					if info, err := os.Stat(matches[0]); err == nil && info.Size() >= pageSize {
						sawOutput = true
						return context.Canceled
					}
				}
				return nil
			}}
			if err := o.Save(ctx); !errors.Is(err, context.Canceled) || !sawOutput {
				t.Fatalf("mid-write cancellation: %v, output=%t", err, sawOutput)
			}
			if !bytes.Equal(readSaved(t, path), source) || !o.Dirty() {
				t.Fatal("canceled save changed source/edits")
			}
			assertNoReplaceTemp(t, filepath.Dir(path))
		})
	}
}

func TestOverlaySaveDetectsChangeDuringOutput(t *testing.T) {
	o, path := openOverlay(t, []byte("alpha\n"))
	if err := o.Insert(0, []byte("edit")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	ctx := &replaceProbeContext{Context: context.Background(), probe: func() error {
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".vivapad-*"))
		if !changed && len(matches) > 0 {
			changed = true
			if err := os.WriteFile(path, []byte("omega\n"), 0600); err != nil {
				return err
			}
			return os.Chtimes(path, info.ModTime(), info.ModTime())
		}
		return nil
	}}
	if err := o.Save(ctx); !errors.Is(err, ErrChanged) || !changed {
		t.Fatalf("mutation accepted: %v, mutated=%t", err, changed)
	}
	if string(readSaved(t, path)) != "omega\n" {
		t.Fatal("external write was lost")
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestOverlaySaveFailureInjection(t *testing.T) {
	for _, failure := range []string{"space", "space query", "unknown space", "create", "short output", "commit", "pre-canceled"} {
		t.Run(failure, func(t *testing.T) {
			o, path := openOverlay(t, []byte("original"))
			if err := o.Insert(0, []byte("edit")); err != nil {
				t.Fatal(err)
			}
			oldFree, oldCreate, oldCommit := saveFreeBytes, createSaveTemp, commitSaveReplacement
			t.Cleanup(func() { saveFreeBytes, createSaveTemp, commitSaveReplacement = oldFree, oldCreate, oldCommit })
			injected := errors.New("injected I/O failure")
			wantErr := injected
			ctx := context.Background()
			created := false
			createSaveTemp = func(dir, pattern string) (*os.File, error) {
				created = true
				return os.CreateTemp(dir, pattern)
			}
			switch failure {
			case "space":
				saveFreeBytes = func(string) (uint64, error) { return 1, nil }
				wantErr = ErrInsufficientSpace
			case "space query":
				saveFreeBytes = func(string) (uint64, error) { return 0, injected }
			case "unknown space":
				saveFreeBytes = func(string) (uint64, error) { return 0, errDiskSpaceUnknown }
				wantErr = nil
			case "create":
				createSaveTemp = func(string, string) (*os.File, error) { return nil, injected }
			case "pre-canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				wantErr = context.Canceled
			case "short output":
				// Start output after a prefilled byte, deterministically
				// exercising the length check without chmod or timing assumptions.
				createSaveTemp = func(dir, pattern string) (*os.File, error) {
					f, err := os.CreateTemp(dir, pattern)
					if err == nil {
						_, err = f.Write([]byte("!"))
					}
					return f, err
				}
				wantErr = io.ErrShortWrite
			case "commit":
				commitSaveReplacement = func(draft, target string) error {
					if string(readSaved(t, draft)) != "editoriginal" || target != path {
						t.Fatal("commit must receive the complete draft and correct target")
					}
					return injected
				}
			}
			err := o.Save(ctx)
			if !errors.Is(err, wantErr) {
				t.Fatalf("%s: %v want %v", failure, err, wantErr)
			}
			if failure == "space" && (!strings.Contains(err.Error(), "need ") || !strings.Contains(err.Error(), "available ")) {
				t.Fatal("space error must include required and available bytes")
			}
			if (failure == "space" || failure == "space query" || failure == "pre-canceled") && created {
				t.Fatal("preflight failure created a draft")
			}
			want := "original"
			if wantErr == nil {
				want = "editoriginal"
			}
			if string(readSaved(t, path)) != want {
				t.Fatal("failed save changed original")
			}
			assertNoReplaceTemp(t, filepath.Dir(path))
		})
	}
}

func TestOverlayWorksBeforeIndexCompletion(t *testing.T) {
	source := bytes.Repeat([]byte("line\n"), pageSize)
	path := fixtureTB(t, source)
	handle, err := openShared(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := handle.Stat()
	if err != nil {
		_ = handle.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// Same File initialization as Open, with the index worker deliberately not
	// launched. No scheduler timing can accidentally complete this index.
	base := &File{handle: handle, path: path, ctx: ctx, cancel: cancel, info: info,
		progress: Progress{Size: info.Size(), Lines: 1}, checkpoints: []checkpoint{{line: 1}},
		resume: make(chan struct{}, 1), pages: make(map[int64]*list.Element)}
	base.openedStamp, base.stampErr = readChangeStamp(handle, info)
	defer base.Close()
	if _, err := base.indexPage(make([]byte, pageSize+1)); err != nil {
		t.Fatal(err)
	}
	if base.Progress().Done {
		t.Fatal("fixture index already complete")
	}
	o := NewOverlay(base)
	if err := o.Insert(2*pageSize, []byte("EDIT\n")); err != nil {
		t.Fatal(err)
	}
	if err := o.Delete(0, 5); err != nil {
		t.Fatal(err)
	}
	want := append(bytes.Clone(source[5:2*pageSize]), []byte("EDIT\n")...)
	want = append(want, source[2*pageSize:]...)
	assertOverlay(t, o, want)
	if err := o.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	if base.Progress().Done || !bytes.Equal(readSaved(t, path), want) {
		t.Fatal("operations depended on line index completion")
	}
}

func TestOverlaySave200MiBMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sparse-200MiB.bin")
	const size = int64(200 << 20)
	// Cleanup runs after deferred source/output closes, also on failure/Skip.
	t.Cleanup(func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("remove large fixture: %v", err)
		}
	})
	createSparseOverlayFixture(t, path, size)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	base, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	o := NewOverlay(base)
	var offsets [100]int64
	for i := range offsets {
		offsets[i] = int64(i)*(2<<20) + int64(i) // insertions shift later bytes
		if err := o.Insert(offsets[i], []byte{byte(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("200 MiB + 100 edits: TotalAlloc delta=%d bytes (%.3f MiB), elapsed=%s", allocated, float64(allocated)/(1<<20), time.Since(start))
	if allocated >= 64<<20 {
		t.Fatalf("allocation budget exceeded: %d", allocated)
	}
	output, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	info, err := output.Stat()
	if err != nil || info.Size() != size+100 {
		t.Fatalf("saved size: %v %v", info, err)
	}
	for i, off := range offsets {
		var sample [2]byte
		if _, err := output.ReadAt(sample[:], off); err != nil || sample[0] != byte(i+1) || sample[1] != 0 {
			t.Fatalf("sample %d at %d: %v %v", i, off, sample, err)
		}
		if off > 0 {
			if _, err := output.ReadAt(sample[:1], off-1); err != nil || sample[0] != 0 {
				t.Fatalf("unchanged neighbor %d: %v %v", i, sample, err)
			}
		}
	}
	var tail [1]byte
	if _, err := output.ReadAt(tail[:], size+99); err != nil || tail[0] != 0 {
		t.Fatalf("unchanged tail: %v %v", tail, err)
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestOverlaySaveAsWritesNewFileAndChecksDiskSpace(t *testing.T) {
	o, origPath := openOverlay(t, []byte("alpha\nbeta\n"))
	if err := o.Insert(0, []byte("header\n")); err != nil {
		t.Fatal(err)
	}
	destDir := t.TempDir()
	destPath := filepath.Join(destDir, "copy.log")
	if err := o.SaveAs(context.Background(), destPath); err != nil {
		t.Fatalf("SaveAs failed: %v", err)
	}
	if string(readSaved(t, destPath)) != "header\nalpha\nbeta\n" {
		t.Fatalf("dest content = %q", readSaved(t, destPath))
	}
	if string(readSaved(t, origPath)) != "alpha\nbeta\n" {
		t.Fatalf("original altered: %q", readSaved(t, origPath))
	}
	if o.Dirty() {
		t.Fatal("overlay should be clean after SaveAs")
	}

	// Insufficient disk space check rejects without leaving artifacts.
	if err := o.Insert(0, []byte("more\n")); err != nil {
		t.Fatal(err)
	}
	prevFree := saveFreeBytes
	saveFreeBytes = func(string) (uint64, error) { return 1024, nil }
	t.Cleanup(func() { saveFreeBytes = prevFree })
	destLow := filepath.Join(destDir, "low.log")
	if err := o.SaveAs(context.Background(), destLow); !errors.Is(err, ErrInsufficientSpace) {
		t.Fatalf("expected ErrInsufficientSpace, got %v", err)
	}
	if _, err := os.Stat(destLow); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("low-space target should not exist: %v", err)
	}
}

func TestOverlaySaveReadAmplificationReduced(t *testing.T) {
	const fileSize = int64(4 << 20)
	line := strings.Repeat("log-entry-0123456789abcdef-", 4) + "\n"
	source := bytes.Repeat([]byte(line), int(fileSize)/len(line)+1)[:fileSize]
	o, path := openOverlay(t, source)
	if err := o.Insert(128, []byte("EDITED\n")); err != nil {
		t.Fatal(err)
	}
	want := overlayBytes(t, o)

	var totalRead int64
	oldHook := saveReadHook
	saveReadHook = func(n int64) { totalRead += n }
	t.Cleanup(func() { saveReadHook = oldHook })

	if err := o.Save(context.Background()); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	next, err := o.OpenSaved(path)
	if err != nil {
		t.Fatalf("OpenSaved failed: %v", err)
	}
	defer next.Close()
	if !next.Progress().Done {
		t.Fatal("OpenSaved did not reuse streaming index; background full-file reindex would run")
	}
	if err := o.Rebase(next); err != nil {
		t.Fatalf("Rebase failed: %v", err)
	}
	// Expect ~1x base read plus at most 2 bounded baseline samples (2 * 128 KiB),
	// dramatically below the legacy 5x read amplification.
	maxAllowed := fileSize + 4*baselineSampleBytes
	ratio := float64(totalRead) / float64(fileSize)
	t.Logf("Save+OpenSaved+Rebase read %d bytes for %d-byte file (%.3fx)", totalRead, fileSize, ratio)
	if totalRead > maxAllowed {
		t.Fatalf("read amplification too high: read %d bytes (%.3fx), want <= %d", totalRead, ratio, maxAllowed)
	}
	if !bytes.Equal(readSaved(t, path), want) {
		t.Fatal("saved bytes mismatch")
	}
	assertOverlay(t, o, want)
}

func TestOverlayOpenSavedMatchesFullIndex(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{name: "empty", data: nil},
		{name: "trailing CR", data: []byte("one\r\ntwo\rthree\nfour\r")},
		{
			name: "split CRLF across chunk boundary and long line",
			data: bytes.Join([][]byte{
				bytes.Repeat([]byte("a"), pageSize-1),
				[]byte("\r\n"),
				bytes.Repeat([]byte("b"), pageSize+17),
				[]byte("\n"),
				bytes.Repeat([]byte("line\n"), lineStride+50),
				[]byte("tail\r"),
			}, nil),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o, path := openOverlay(t, []byte("seed"))
			if err := o.Replace(0, o.Len(), tc.data); err != nil {
				t.Fatal(err)
			}
			if err := o.Save(context.Background()); err != nil {
				t.Fatal(err)
			}
			fast, err := o.OpenSaved(path)
			if err != nil {
				t.Fatal(err)
			}
			defer fast.Close()
			if !fast.Progress().Done {
				t.Fatal("OpenSaved did not deliver completed index")
			}
			full, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer full.Close()
			fullProg := indexed(t, full)
			fastProg := fast.Progress()
			if fastProg.Size != fullProg.Size || fastProg.IndexedBytes != fullProg.IndexedBytes || fastProg.Lines != fullProg.Lines {
				t.Fatalf("progress mismatch: fast=%+v full=%+v", fastProg, fullProg)
			}
			fast.mu.RLock()
			fastCP, fastLineStart, fastTrailingCR := append([]checkpoint(nil), fast.checkpoints...), fast.lineStart, fast.trailingCR
			fast.mu.RUnlock()
			full.mu.RLock()
			fullCP, fullLineStart, fullTrailingCR := append([]checkpoint(nil), full.checkpoints...), full.lineStart, full.trailingCR
			full.mu.RUnlock()
			if fastLineStart != fullLineStart || fastTrailingCR != fullTrailingCR || len(fastCP) != len(fullCP) {
				t.Fatalf("index metadata mismatch: fast=(lineStart=%d trailingCR=%v cp=%d) full=(lineStart=%d trailingCR=%v cp=%d)",
					fastLineStart, fastTrailingCR, len(fastCP), fullLineStart, fullTrailingCR, len(fullCP))
			}
			for i := range fastCP {
				if fastCP[i] != fullCP[i] {
					t.Fatalf("checkpoint[%d]: fast=%+v full=%+v", i, fastCP[i], fullCP[i])
				}
			}
		})
	}
}

func TestOverlayRebaseDetectsTamperingAfterSave(t *testing.T) {
	o, path := openOverlay(t, []byte("alpha\nbeta\n"))
	if err := o.Insert(0, []byte("edit-")); err != nil {
		t.Fatal(err)
	}
	if err := o.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Repeat([]byte("X"), int(info.Size()))
	if err := os.WriteFile(path, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	next, err := o.OpenSaved(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if err := o.Rebase(next); !errors.Is(err, ErrChanged) {
		t.Fatalf("tampered post-save file accepted by Rebase: %v", err)
	}
}

func TestOverlaySaveAsReadOnlySourceReadOnlyTargetAndSymlinkToSource(t *testing.T) {
	t.Run("SaveAs from read-only 0444 source creates writable 0644 file that supports subsequent Save", func(t *testing.T) {
		dir := t.TempDir()
		srcPath := filepath.Join(dir, "readonly-source.log")
		if err := os.WriteFile(srcPath, []byte("alpha\nbeta\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(srcPath, 0444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(srcPath, 0600) })

		base, err := Open(srcPath)
		if err != nil {
			t.Fatal(err)
		}
		defer base.Close()
		o := NewOverlay(base)
		if err := o.Insert(0, []byte("first\n")); err != nil {
			t.Fatal(err)
		}

		destPath := filepath.Join(dir, "writable-copy.log")
		if err := o.SaveAs(context.Background(), destPath); err != nil {
			t.Fatalf("SaveAs from read-only source failed: %v", err)
		}
		destInfo, err := os.Stat(destPath)
		if err != nil {
			t.Fatal(err)
		}
		if destInfo.Mode().Perm()&0200 == 0 {
			t.Fatalf("SaveAs propagated read-only mode %04o to new file", destInfo.Mode().Perm())
		}
		if runtime.GOOS != "windows" && destInfo.Mode().Perm() != 0644 {
			t.Fatalf("new target perm = %04o, want 0644", destInfo.Mode().Perm())
		}

		// Rebase onto destPath and verify subsequent in-place Save succeeds.
		next, err := o.OpenSaved(destPath)
		if err != nil {
			t.Fatal(err)
		}
		defer next.Close()
		if err := o.Rebase(next); err != nil {
			t.Fatalf("Rebase onto SaveAs target failed: %v", err)
		}
		if err := o.Insert(0, []byte("second\n")); err != nil {
			t.Fatal(err)
		}
		if err := o.Save(context.Background()); err != nil {
			t.Fatalf("subsequent in-place Save on SaveAs target failed: %v", err)
		}
		if got := string(readSaved(t, destPath)); got != "second\nfirst\nalpha\nbeta\n" {
			t.Fatalf("saved content = %q", got)
		}
	})

	t.Run("SaveAs rejects overwriting an existing read-only target and inherits writable target permissions", func(t *testing.T) {
		o, _ := openOverlay(t, []byte("source\n"))
		if err := o.Insert(0, []byte("edit\n")); err != nil {
			t.Fatal(err)
		}

		dir := t.TempDir()
		roTarget := filepath.Join(dir, "existing-ro.log")
		if err := os.WriteFile(roTarget, []byte("protected\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(roTarget, 0444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roTarget, 0600) })

		if err := o.SaveAs(context.Background(), roTarget); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("SaveAs onto read-only target = %v, want os.ErrPermission", err)
		}
		if got := string(readSaved(t, roTarget)); got != "protected\n" {
			t.Fatalf("read-only target was modified: %q", got)
		}
		assertNoReplaceTemp(t, dir)

		// Writable existing target preserves its existing permissions (e.g. 0600).
		rwTarget := filepath.Join(dir, "existing-private.log")
		if err := os.WriteFile(rwTarget, []byte("old\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := o.SaveAs(context.Background(), rwTarget); err != nil {
			t.Fatalf("SaveAs onto writable target failed: %v", err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(rwTarget)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("writable target perm = %v err=%v, want 0600", info.Mode().Perm(), err)
			}
		}
	})

	t.Run("SaveAs through symlink pointing to source delegates to in-place Save", func(t *testing.T) {
		o, srcPath := openOverlay(t, []byte("base\n"))
		if err := o.Insert(0, []byte("via-symlink\n")); err != nil {
			t.Fatal(err)
		}
		linkDir := t.TempDir()
		linkPath := filepath.Join(linkDir, "source-alias.log")
		if err := os.Symlink(srcPath, linkPath); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation unavailable on Windows without privilege: %v", err)
			}
			t.Fatal(err)
		}

		if err := o.SaveAs(context.Background(), linkPath); err != nil {
			t.Fatalf("SaveAs via symlink to source failed: %v", err)
		}
		// Symlink itself must remain a symbolic link, and source must contain the updated content.
		linfo, err := os.Lstat(linkPath)
		if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("linkPath should remain a symlink after in-place SaveAs: mode=%v err=%v", linfo.Mode(), err)
		}
		if got := string(readSaved(t, srcPath)); got != "via-symlink\nbase\n" {
			t.Fatalf("srcPath content = %q", got)
		}
	})
}
