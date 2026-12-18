package largefile

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestReplaceAllBeyondResultLimitPreservesUnmatchedBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "large.txt")
	source := append([]byte{0xef, 0xbb, 0xbf}, bytes.Repeat([]byte("keep\x00 ERROR\r\n"), MaxMatches+7)...)
	source = append(source, []byte("tail\runchanged\n")...)
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	originalInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count, err := file.ReplaceAll(context.Background(), "error", "fixed", SearchOptions{WholeWord: true})
	if err != nil || count != MaxMatches+7 {
		t.Fatalf("replace count %d: %v", count, err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte{0xef, 0xbb, 0xbf}, bytes.Repeat([]byte("keep\x00 fixed\r\n"), MaxMatches+7)...)
	want = append(want, []byte("tail\runchanged\n")...)
	if !bytes.Equal(got, want) {
		t.Fatalf("output differs: got %q... (%d bytes), want %q... (%d bytes)", got[:20], len(got), want[:20], len(want))
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != originalInfo.Mode().Perm() {
		t.Fatalf("source permissions changed: %v, %v", info, err)
	}
	assertNoReplaceTemp(t, root)
}

func TestReplaceOneUsesSelectedMatchAndRejectsStaleSource(t *testing.T) {
	path := fixture(t, "cat cat cat\n")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	selected, found, err := file.Find(context.Background(), "cat", SearchOptions{}, 4, false)
	if err != nil || !found || selected.Offset != 4 {
		t.Fatalf("selected %+v, found %t: %v", selected, found, err)
	}
	replaced, err := file.ReplaceOne(context.Background(), "cat", "DOG", SearchOptions{}, selected)
	if err != nil || !replaced {
		t.Fatalf("replace selected: %t, %v", replaced, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "cat DOG cat\n" {
		t.Fatalf("single replacement: %q, %v", got, err)
	}
	if _, err := file.ReplaceOne(context.Background(), "cat", "x", SearchOptions{}, selected); !errors.Is(err, ErrChanged) {
		t.Fatalf("retired source must refuse another write: %v", err)
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestReplaceAllRegexCapturesInLongLine(t *testing.T) {
	prefix := strings.Repeat("x", 2<<20)
	path := fixture(t, "HEAD\r\n", prefix, " id=42 end\rTAIL")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count, err := file.ReplaceAll(context.Background(), `(?P<label>id)=(?P<number>\d+)`, `${number}:$1:$$:$0`, SearchOptions{Regex: true})
	if err != nil || count != 1 {
		t.Fatalf("long regex replacement %d: %v", count, err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "HEAD\r\n" + prefix + " 42:id:$:id=42 end\rTAIL"; string(got) != want {
		t.Fatalf("long regex output: length=%d, tail=%q", len(got), got[len(got)-40:])
	}
}

func TestReplaceAllRegexCapturesEveryMatchInLongLine(t *testing.T) {
	prefix := strings.Repeat("x", pageSize+17)
	path := fixture(t, prefix, " id=42 then id=43\n")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count, err := file.ReplaceAll(context.Background(), `(id)=([0-9]+)`, `$1:$2`, SearchOptions{Regex: true})
	if err != nil || count != 2 {
		t.Fatalf("replace two long-line matches: %d, %v", count, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != prefix+" id:42 then id:43\n" {
		t.Fatalf("both captures must survive: %q, %v", got[len(prefix):], err)
	}
}

func TestReplaceAllDuplicateNamedGroupUsesParticipatingCapture(t *testing.T) {
	for _, prefix := range []string{"", strings.Repeat("x", pageSize+17)} {
		path := fixture(t, prefix, " a b\n")
		file, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		count, replaceErr := file.ReplaceAll(context.Background(), `(?P<x>a)|(?P<x>b)`, `[${x}]`, SearchOptions{Regex: true})
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if replaceErr != nil || count != 2 {
			t.Fatalf("replace duplicate named groups: %d, %v", count, replaceErr)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != prefix+" [a] [b]\n" {
			t.Fatalf("participating capture: %q, %v", got[len(prefix):], err)
		}
	}
}

func TestReplaceAllWholeWordMatchesDocumentCharacterClasses(t *testing.T) {
	for _, prefix := range []string{"", strings.Repeat("x", pageSize+17) + " "} {
		path := fixture(t, prefix, "-- -  word\n")
		file, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		found, err := file.Search(context.Background(), "-", SearchOptions{WholeWord: true}, MaxMatches)
		if err != nil || len(found.Matches) != 1 || found.Matches[0].Offset != int64(len(prefix)+3) {
			t.Fatalf("punctuation whole-word hits: %+v, %v", found.Matches, err)
		}
		if count, err := file.ReplaceAll(context.Background(), " ", "!", SearchOptions{WholeWord: true}); err != nil || count != 0 {
			t.Fatalf("whitespace cannot be a whole word: %d, %v", count, err)
		}
		count, err := file.ReplaceAll(context.Background(), "-", "X", SearchOptions{WholeWord: true})
		if closeErr := file.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || count != 1 {
			t.Fatalf("punctuation whole-word replace: %d, %v", count, err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != prefix+"-- X  word\n" {
			t.Fatalf("whole-word output: %q, %v", got[len(prefix):], err)
		}
	}
}

func TestReplaceAllStreamsLargeCapture(t *testing.T) {
	prefix := strings.Repeat("x", 2<<20)
	path := fixture(t, "prefix<", prefix, ">tail\n")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count, err := file.ReplaceAll(context.Background(), `<(?P<content>x+)>`, `[$0:${content}]`, SearchOptions{Regex: true})
	if err != nil || count != 1 {
		t.Fatalf("large capture %d: %v", count, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "prefix[<"+prefix+">:"+prefix+"]tail\n" {
		t.Fatalf("large capture output length=%d: %v", len(got), err)
	}
}

func TestReplaceAllRejectsChangedSourceAndUnsafePath(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(t *testing.T, path string)
	}{
		{"append", func(t *testing.T, path string) {
			file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.WriteString("second\n"); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}},
		{"symlink", func(t *testing.T, path string) {
			other := filepath.Join(filepath.Dir(path), "other.txt")
			if err := os.Rename(path, other); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, path); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
		}},
	} {
		t.Run(change.name, func(t *testing.T) {
			path := fixture(t, "first\n")
			file, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			change.apply(t, path)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.ReplaceAll(context.Background(), "first", "new", SearchOptions{}); !errors.Is(err, ErrChanged) {
				t.Fatalf("stale source should fail: %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("source changed by refused replacement: %q, %v", after, err)
			}
			assertNoReplaceTemp(t, filepath.Dir(path))
		})
	}
}

func TestReplaceAllRejectsEqualSizeRewriteWithRestoredModTime(t *testing.T) {
	path := fixture(t, "alpha\n")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	opened, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	handle, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handle.WriteAt([]byte("omega\n"), 0); err != nil {
		t.Fatal(err)
	}
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, opened.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, opened.ModTime(), opened.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed, err := os.Stat(path)
	if err != nil || !os.SameFile(opened, changed) || opened.Size() != changed.Size() || !opened.ModTime().Equal(changed.ModTime()) || opened.Mode().Perm() != changed.Mode().Perm() {
		t.Fatalf("fixture did not preserve the visible revision: %v, %v", changed, err)
	}
	if _, err := file.ReplaceAll(context.Background(), "omega", "DELTA", SearchOptions{}); !errors.Is(err, ErrChanged) {
		t.Fatalf("externally rewritten source must be refused: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "omega\n" {
		t.Fatalf("replacement overwrote the external change: %q, %v", got, err)
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestReplaceAllCancellationAndNoOpLeaveSourceUntouched(t *testing.T) {
	path := fixture(t, "same\r\nsame\n")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := file.ReplaceAll(ctx, "same", "different", SearchOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled replace: %v", err)
	}
	if count, err := file.ReplaceAll(context.Background(), "missing", "different", SearchOptions{}); err != nil || count != 0 {
		t.Fatalf("no match: %d, %v", count, err)
	}
	if count, err := file.ReplaceAll(context.Background(), "same", "same", SearchOptions{}); err != nil || count != 0 {
		t.Fatalf("same-byte replacement: %d, %v", count, err)
	}
	if count, err := file.ReplaceAll(context.Background(), `^`, "added", SearchOptions{Regex: true}); err != nil || count != 0 {
		t.Fatalf("zero-length regex must not insert text: %d, %v", count, err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("no-op replaced file identity: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "same\r\nsame\n" {
		t.Fatalf("no-op changed source: %q, %v", got, err)
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestReplaceAllRejectsReadOnlyFile(t *testing.T) {
	path := fixture(t, "word\n")
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.ReplaceAll(context.Background(), "word", "other", SearchOptions{}); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("read-only source should be refused: %v", err)
	}
	if contents, err := os.ReadFile(path); err != nil || string(contents) != "word\n" {
		t.Fatalf("read-only source changed: %q, %v", contents, err)
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestReplaceAllRejectsTightenedPermissionsWithoutChangingContents(t *testing.T) {
	path := fixture(t, "word\n")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	current, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode().Perm() == current.Mode().Perm() {
		t.Skip("platform does not distinguish these permission modes")
	}
	if !os.SameFile(before, current) || before.Size() != current.Size() || !before.ModTime().Equal(current.ModTime()) {
		t.Fatal("fixture changed more than the source permissions")
	}
	if _, err := file.ReplaceAll(context.Background(), "word", "other", SearchOptions{}); !errors.Is(err, ErrChanged) {
		t.Fatalf("permission change must be rejected: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "word\n" {
		t.Fatalf("rejected replacement changed the source: %q, %v", data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != current.Mode().Perm() {
		t.Fatalf("rejected replacement reset tightened permissions: %v, %v", info, err)
	}
	assertNoReplaceTemp(t, filepath.Dir(path))
}

func TestReplaceAllMatchesRegexpTemplateSemanticsAndUnicodeWholeWord(t *testing.T) {
	path := fixture(t, "猫foo foo_ FOO café\n")
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count, err := file.ReplaceAll(context.Background(), `(?P<word>foo)`, `$0/${word}/$$/$missing/$01/${1}/$-`, SearchOptions{Regex: true, WholeWord: true})
	if err != nil || count != 1 {
		t.Fatalf("whole word replacement %d: %v", count, err)
	}
	expression := regexp.MustCompile(`(?i:(?P<word>foo))`)
	want := expression.ReplaceAllStringFunc("FOO", func(value string) string {
		return string(expression.ExpandString(nil, `$0/${word}/$$/$missing/$01/${1}/$-`, value, expression.FindStringSubmatchIndex(value)))
	})
	if got, err := os.ReadFile(path); err != nil || string(got) != "猫foo foo_ "+want+" café\n" {
		t.Fatalf("replacement template semantics: %q, %v; want %q", got, err, want)
	}
}

type replaceProbeContext struct {
	context.Context
	probe func() error
}

func (ctx *replaceProbeContext) Err() error {
	return ctx.probe()
}

func TestReplaceAllCancelsAfterCreatingDraft(t *testing.T) {
	path := fixture(t, "first\nsecond\n")
	root := filepath.Dir(path)
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sawDraft := false
	ctx := &replaceProbeContext{Context: context.Background(), probe: func() error {
		matches, _ := filepath.Glob(filepath.Join(root, ".vivapad-*"))
		if len(matches) != 0 {
			sawDraft = true
			return context.Canceled
		}
		return nil
	}}
	if _, err := file.ReplaceAll(ctx, "first", "new", SearchOptions{}); !errors.Is(err, context.Canceled) || !sawDraft {
		t.Fatalf("cancel after draft creation: %v, saw draft %t", err, sawDraft)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first\nsecond\n" {
		t.Fatalf("canceled replacement wrote source: %q, %v", got, err)
	}
	assertNoReplaceTemp(t, root)
}

func TestReplaceAllRejectsSourceChangedDuringDraftEvenWithRestoredTimestamp(t *testing.T) {
	path := fixture(t, "first\nsecond\n")
	root := filepath.Dir(path)
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mutated := false
	ctx := &replaceProbeContext{Context: context.Background(), probe: func() error {
		if mutated {
			return nil
		}
		matches, _ := filepath.Glob(filepath.Join(root, ".vivapad-*"))
		if len(matches) == 0 {
			return nil
		}
		mutated = true
		if err := os.WriteFile(path, []byte("other\nsecond\n"), 0600); err != nil {
			return err
		}
		return os.Chtimes(path, info.ModTime(), info.ModTime())
	}}
	if _, err := file.ReplaceAll(ctx, "first", "new", SearchOptions{}); !errors.Is(err, ErrChanged) || !mutated {
		t.Fatalf("mutated source should refuse commit: %v, mutation happened %t", err, mutated)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "other\nsecond\n" {
		t.Fatalf("external writer's data was lost: %q, %v", got, err)
	}
	assertNoReplaceTemp(t, root)
}

func TestReplaceAllFindsMatchPast64MiBWithoutLoadingWholeLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.txt")
	output, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	const offset = 70 << 20
	_, writeErr := output.WriteAt([]byte("TAIL_MARKER\n"), offset)
	if err := errors.Join(writeErr, output.Close()); err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count, err := file.ReplaceAll(context.Background(), "TAIL_MARKER", "DONE", SearchOptions{})
	if err != nil || count != 1 {
		t.Fatalf("replace past 64 MiB: %d, %v", count, err)
	}
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if info, err := input.Stat(); err != nil || info.Size() != offset+5 {
		t.Fatalf("replacement size: %v, %v", info, err)
	}
	var tail [5]byte
	if _, err := input.ReadAt(tail[:], offset); err != nil || string(tail[:]) != "DONE\n" {
		t.Fatalf("long-line tail %q: %v", tail, err)
	}
}

func TestReplaceAllPreserveCaseMatchesCamelAndPascalStyle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "camel.txt")
	if err := os.WriteFile(path, []byte("camelCase PascalCase UPPERCASE Titlecase lowercase\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if n, err := file.ReplaceAll(context.Background(), "camelcase", "NEWValue", SearchOptions{PreserveCase: true}); err != nil || n != 1 {
		t.Fatalf("camelCase replace: n=%d err=%v", n, err)
	}
	file.Close()
	file2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file2.Close()
	if n, err := file2.ReplaceAll(context.Background(), "pascalcase", "newValue", SearchOptions{PreserveCase: true}); err != nil || n != 1 {
		t.Fatalf("PascalCase replace: n=%d err=%v", n, err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "nEWValue NewValue UPPERCASE Titlecase lowercase\n"
	if string(got) != want {
		t.Fatalf("PreserveCase camel/pascal = %q, want %q", string(got), want)
	}
}

func assertNoReplaceTemp(t *testing.T, directory string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(directory, ".vivapad-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary output left behind: %v, %v", files, err)
	}
}
