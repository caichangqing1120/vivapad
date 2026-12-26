package document

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestOpenSavePreservesCRLFAndBOM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	input := "\xef\xbb\xbffirst\r\n中文\r\n"
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Editor.String(); got != "first\n中文\n" {
		t.Fatalf("editor text = %q", got)
	}
	if doc.Editor.Caret() != 0 {
		t.Fatalf("opened file caret = %d, want start", doc.Editor.Caret())
	}
	if doc.Dirty() {
		t.Fatal("newly opened document is dirty")
	}
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert("last")
	if !doc.Dirty() {
		t.Fatal("editing did not mark dirty")
	}
	if err := doc.Save(""); err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(output), input+"last"; got != want {
		t.Fatalf("saved = %q, want %q", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// Go reports synthetic permission bits on Windows (0666, or 0444 while
		// the read-only attribute is set), so POSIX privacy cannot be checked
		// there; Save must leave the file writable instead.
		if !info.Mode().IsRegular() || info.Mode().Perm()&0200 == 0 || doc.Dirty() {
			t.Fatalf("mode = %v; dirty = %v", info.Mode(), doc.Dirty())
		}
	} else if info.Mode().Perm() != 0600 || doc.Dirty() {
		t.Fatalf("permissions = %v; dirty = %v", info.Mode().Perm(), doc.Dirty())
	}
}

func TestOpenRejectsBinaryAndInvalidUTF8(t *testing.T) {
	for name, data := range map[string][]byte{
		"binary": {'a', 0, 'b'}, "invalid": {0xff}, "control": {0x01, 0x81, 0x40},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := Open(path); err == nil {
				t.Fatal("accepted unsupported content")
			}
		})
	}
}

func TestLFWithoutFinalNewlineSurvivesSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("one\ntwo"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NewlineLabel() != "Unix (LF)" {
		t.Fatalf("newline label = %q", doc.NewlineLabel())
	}
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert("!")
	if err := doc.Save(""); err != nil {
		t.Fatal(err)
	}
	if output, err := os.ReadFile(path); err != nil || string(output) != "one\ntwo!" {
		t.Fatalf("saved = %q, %v", output, err)
	}
}

func TestFailedSaveKeepsDocumentDirtyAndOriginalFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "original.txt")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Insert("new")
	if err := doc.Save(filepath.Join(t.TempDir(), "missing", "new.txt")); err == nil {
		t.Fatal("save to a nonexistent directory succeeded")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" || !doc.Dirty() || doc.Path != canonical {
		t.Fatalf("original=%q, dirty=%v, path=%q", got, doc.Dirty(), doc.Path)
	}
}

func TestSaveRefusesToOverwriteExternallyChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.txt")
	if err := os.WriteFile(path, []byte("initial"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Insert(" local")
	if err := os.WriteFile(path, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(""); err == nil {
		t.Fatal("overwrote changes made outside VivaPad")
	}
	if output, err := os.ReadFile(path); err != nil || string(output) != "external" || !doc.Dirty() {
		t.Fatalf("disk=%q, err=%v, dirty=%v", output, err, doc.Dirty())
	}
}

func TestSaveChecksDiskBytesBeyondFirstBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.txt")
	original := strings.Repeat("a", 100_000)
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Insert("local ")
	const suffix = "z"
	external := original[:len(original)-len(suffix)] + suffix
	if err := os.WriteFile(path, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(""); err == nil || !strings.Contains(err.Error(), "changed on disk") || !doc.Dirty() {
		t.Fatalf("same-length disk edit did not stop Save: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != external {
		t.Fatal("refused Save changed the external edit")
	}
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(""); err != nil || doc.Dirty() {
		t.Fatalf("restoring the original bytes should allow Save: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "local "+original {
		t.Fatal("successful retry did not save the local edit")
	}
}

func BenchmarkSaveRefusesGrownDiskFile(b *testing.B) {
	path := filepath.Join(b.TempDir(), "shared.txt")
	if err := os.WriteFile(path, []byte("saved"), 0600); err != nil {
		b.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	doc.Editor.Insert("local ")
	if err := os.Truncate(path, 8<<20); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := doc.Save(""); err == nil || !strings.Contains(err.Error(), "changed on disk") {
			b.Fatalf("grown file did not stop Save: %v", err)
		}
	}
}

func TestSearchWrapsOverUnicodeAndReplaceUndoesAsOneEdit(t *testing.T) {
	doc := New("new 1")
	doc.Editor.Insert("alpha 中\nALPHA 中\n")
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	if !doc.Find("中", false) || doc.Editor.Selection().Start != 6 {
		t.Fatalf("forward selection = %+v", doc.Editor.Selection())
	}
	if !doc.Find("alpha", true) || doc.Editor.Selection().Start != 0 {
		t.Fatalf("backward selection = %+v", doc.Editor.Selection())
	}
	if count := doc.ReplaceAll("alpha", "beta"); count != 2 || doc.Editor.String() != "beta 中\nbeta 中\n" {
		t.Fatalf("replace count=%d text=%q", count, doc.Editor.String())
	}
	if !doc.Editor.Undo() || doc.Editor.String() != "alpha 中\nALPHA 中\n" {
		t.Fatalf("undo text = %q", doc.Editor.String())
	}
	if doc.Find("", false) || doc.ReplaceAll("", "x") != 0 || strings.Contains(doc.Editor.String(), "x") {
		t.Fatal("empty query must be inert")
	}
}

func TestReplaceCurrentOnlyChangesSelectedMatch(t *testing.T) {
	doc := New("new 1")
	doc.Editor.Insert("one two one")
	doc.Editor.SetSelection(text.Range{Start: 0, End: 3})
	if !doc.ReplaceCurrent("ONE", "three") || doc.Editor.String() != "three two one" {
		t.Fatalf("replace text=%q", doc.Editor.String())
	}
	if doc.ReplaceCurrent("one", "x") {
		t.Fatal("replaced an unrelated selection")
	}
}

func TestPositionHandlesUnicodeWithoutAllocatingPerPaint(t *testing.T) {
	doc := New("new 1")
	doc.Editor.Insert(strings.Repeat("long line content\n", 500) + "中😀")
	if line, column := doc.Position(); line != 501 || column != 3 {
		t.Fatalf("position = %d:%d", line, column)
	}
	if allocations := testing.AllocsPerRun(100, func() { doc.Position() }); allocations != 0 {
		t.Fatalf("position allocated %g times", allocations)
	}
}

func TestPositionAtMixedEndingAndUnicodeBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "positions.txt")
	if err := os.WriteFile(path, []byte("a\t\u4e2d\r\n\nx\u0301\U0001f600\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]int{{1, 1}, {1, 2}, {1, 3}, {1, 4}, {2, 1}, {3, 1}, {3, 2}, {3, 3}, {3, 4}, {4, 1}}
	for caret, position := range want {
		doc.Editor.MoveTo(caret, false)
		if line, column := doc.Position(); [2]int{line, column} != position {
			t.Errorf("caret %d: got %d:%d, want %d:%d", caret, line, column, position[0], position[1])
		}
	}
}

func BenchmarkPositionNearEnd(b *testing.B) {
	const lines = 160_000
	doc := New("large.txt")
	doc.Editor.Insert(strings.Repeat("sample text \u4e2d\U0001f600 and a line break\n", lines) + "e\u0301\U0001f600")
	value := doc.Editor.String()
	doc.Editor.MoveTo(doc.Editor.RuneCount()-1, false)
	b.SetBytes(int64(len(value)))
	b.ReportAllocs()
	for b.Loop() {
		if line, column := doc.Position(); line != lines+1 || column != 3 {
			b.Fatalf("position = %d:%d", line, column)
		}
	}
}

func TestRecoveredUntitledEmptyBufferRemainsDirtyUntilSaved(t *testing.T) {
	doc := New("Recovered example.txt")
	doc.MarkRecovered()
	if !doc.Dirty() {
		t.Fatal("empty recovered buffer could be silently discarded")
	}
	path := filepath.Join(t.TempDir(), "recovered.txt")
	if err := doc.Save(path); err != nil || doc.Dirty() {
		t.Fatalf("saved recovery dirty=%v err=%v", doc.Dirty(), err)
	}
	if doc.DiskDigest() == "" {
		t.Fatal("saved file has no disk digest")
	}
}

func TestDiskDigestIsStableWithoutPerPaintAllocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("text", 10000)), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first := doc.DiskDigest()
	if first == "" || testing.AllocsPerRun(100, func() { doc.DiskDigest() }) != 0 {
		t.Fatal("disk digest recomputed or allocated on each paint")
	}
}

func TestSaveRejectsPathReplacedWithSymlink(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "open.txt")
	target := filepath.Join(root, "target.txt")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Insert("local ")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := doc.Save(""); err == nil {
		t.Fatal("saved through a swapped symlink")
	}
	if value, _ := os.ReadFile(target); string(value) != "external" || !doc.Dirty() {
		t.Fatalf("target=%q dirty=%v", value, doc.Dirty())
	}
}

func TestSaveRefusesWhenTheOriginalDirectoryWasReplaced(t *testing.T) {
	for _, useExplicitPath := range []bool{false, true} {
		name := "implicit path"
		if useExplicitPath {
			name = "explicit original path"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			originalDir := filepath.Join(root, "original")
			otherDir := filepath.Join(root, "other")
			for _, dir := range []string{originalDir, otherDir} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			path, other := filepath.Join(originalDir, "sample.txt"), filepath.Join(otherDir, "sample.txt")
			for path, contents := range map[string]string{path: "original\r\n", other: "unrelated\r\n"} {
				if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			doc, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			boundPath := doc.Path
			before := doc.DiskDigest()
			doc.Editor.Insert("draft")
			draft := doc.Editor.String()
			moved := filepath.Join(root, "moved")
			if err := os.Rename(originalDir, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(otherDir, originalDir); err != nil {
				if os.IsPermission(err) {
					t.Skipf("directory symlinks unavailable: %v", err)
				}
				t.Fatal(err)
			}
			destination := ""
			if useExplicitPath {
				destination = boundPath
			}
			if err := doc.Save(destination); err == nil {
				t.Fatal("save followed the replaced original directory")
			}
			if doc.Path != boundPath || doc.DiskDigest() != before || doc.Editor.String() != draft || !doc.Dirty() {
				t.Fatal("rejected save changed the document or saved baseline")
			}
			for path, want := range map[string]string{filepath.Join(moved, "sample.txt"): "original\r\n", other: "unrelated\r\n"} {
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Fatalf("saved bytes at %q: %q, %v", path, got, err)
				}
			}
		})
	}
}

func TestNewSaveStoresCanonicalPathThroughAliasedParent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.txt")
	doc := New("new 1")
	doc.Editor.Insert("saved")
	if err := doc.Save(path); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Path != canonical {
		t.Fatalf("saved path = %q, canonical = %q", doc.Path, canonical)
	}
}

func TestLargeDocumentAvoidsRetainingSavedDiskCopies(t *testing.T) {
	dir := t.TempDir()
	smallPath := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(smallPath, []byte("hello world\n"), 0600); err != nil {
		t.Fatal(err)
	}
	smallDoc, err := Open(smallPath)
	if err != nil {
		t.Fatal(err)
	}
	if smallDoc.savedDisk == nil || smallDoc.saved == "" || smallDoc.savedHasTextHash {
		t.Fatalf("small doc should retain fast snapshot copies: disk=%v savedLen=%d hash=%v", smallDoc.savedDisk != nil, len(smallDoc.saved), smallDoc.savedHasTextHash)
	}

	largePath := filepath.Join(dir, "large-5mb.txt")
	line := strings.Repeat("0123456789abcdef", 4) + "\n" // 65 bytes
	content := bytes.Repeat([]byte(line), int(SavedSnapshotByteLimit)/len(line)+16384)
	if int64(len(content)) <= SavedSnapshotByteLimit {
		t.Fatalf("fixture size %d must exceed SavedSnapshotByteLimit %d", len(content), SavedSnapshotByteLimit)
	}
	if err := os.WriteFile(largePath, content, 0600); err != nil {
		t.Fatal(err)
	}

	doc, err := Open(largePath)
	if err != nil {
		t.Fatal(err)
	}
	if doc.savedDisk != nil {
		t.Fatalf("large document retained %d-byte savedDisk copy", len(doc.savedDisk))
	}
	if doc.saved != "" {
		t.Fatalf("large document retained %d-byte saved string copy", len(doc.saved))
	}
	if !doc.savedHasTextHash || doc.savedDigest == "" || doc.savedDiskLen != int64(len(content)) {
		t.Fatalf("digest metadata incomplete: hash=%v digest=%q diskLen=%d", doc.savedHasTextHash, doc.savedDigest, doc.savedDiskLen)
	}
	if doc.Dirty() {
		t.Fatal("freshly opened large document reported dirty")
	}
	if matches, err := doc.DiskMatchesSaved(); err != nil || !matches {
		t.Fatalf("DiskMatchesSaved on unchanged file: matches=%v err=%v", matches, err)
	}
	if differs, err := doc.SaveDiffersFromSnapshot(); err != nil || differs {
		t.Fatalf("SaveDiffersFromSnapshot on unchanged file: differs=%v err=%v", differs, err)
	}

	// Edit -> Dirty & differs, Undo -> Clean & matches.
	doc.Editor.Insert("X")
	if !doc.Dirty() {
		t.Fatal("edited large document not dirty")
	}
	if differs, err := doc.SaveDiffersFromSnapshot(); err != nil || !differs {
		t.Fatalf("SaveDiffersFromSnapshot on edited file: differs=%v err=%v", differs, err)
	}
	if !doc.Editor.Undo() || doc.Dirty() {
		t.Fatal("undo back to save point did not clear dirty")
	}

	// ClearHistory after an edit must still be caught by savedTextDigest.
	doc.Editor.Insert("Y")
	doc.Editor.ClearHistory()
	if !doc.Editor.AtSavePoint() || !doc.Dirty() {
		t.Fatal("ClearHistory bypassed digest dirty check on large document")
	}
	doc.Editor.ReplaceRange(text.Range{Start: 0, End: 1}, "")
	doc.Editor.ClearHistory()
	if doc.Dirty() {
		t.Fatal("restoring exact content and clearing history stayed dirty")
	}

	// External same-length tamper at tail must be detected by Save, DiskMatchesSaved, PrepareRename, and PrepareTrash.
	tampered := bytes.Clone(content)
	tampered[len(tampered)-2] = 'Z'
	if err := os.WriteFile(largePath, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if matches, err := doc.DiskMatchesSaved(); err != nil || matches {
		t.Fatalf("DiskMatchesSaved missed tail tamper: matches=%v err=%v", matches, err)
	}
	if err := doc.Save(""); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("Save accepted tampered large document: %v", err)
	}
	if _, err := doc.PrepareRename(filepath.Join(dir, "renamed.txt")); !errors.Is(err, ErrRenameSourceChanged) {
		t.Fatalf("PrepareRename accepted tampered large document: %v", err)
	}
	if _, err := doc.PrepareTrash(); !errors.Is(err, ErrTrashSourceChanged) {
		t.Fatalf("PrepareTrash accepted tampered large document: %v", err)
	}

	// Restore disk content -> PrepareRename, PrepareTrash, SaveWithPermission, and Save succeed without retaining copies.
	if err := os.WriteFile(largePath, content, 0600); err != nil {
		t.Fatal(err)
	}
	if plan, err := doc.PrepareRename(filepath.Join(dir, "renamed.txt")); err != nil || plan == nil {
		t.Fatalf("PrepareRename on unchanged large document failed: %v", err)
	}
	trashPlan, err := doc.PrepareTrash()
	if err != nil {
		t.Fatalf("PrepareTrash on unchanged large document failed: %v", err)
	}
	_ = trashPlan.Close()

	doc.Editor.Insert("head-")
	authCalled := false
	err = doc.saveWithPermission("", func(string, []byte) error { return os.ErrPermission }, func(target string, original, updated []byte) error {
		authCalled = true
		if !bytes.Equal(original, content) {
			t.Fatal("authorize did not receive exact original bytes")
		}
		return os.WriteFile(target, updated, 0600)
	})
	if err != nil || !authCalled || doc.Dirty() {
		t.Fatalf("SaveWithPermission on large document: err=%v authCalled=%v dirty=%v", err, authCalled, doc.Dirty())
	}
	if doc.savedDisk != nil || doc.saved != "" {
		t.Fatalf("Save re-retained full copies on large document: disk=%d saved=%d", len(doc.savedDisk), len(doc.saved))
	}
}
