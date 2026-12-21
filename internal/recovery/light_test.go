package recovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lightFixture(t *testing.T) (string, LightFingerprint) {
	t.Helper()
	base := filepath.Join(t.TempDir(), "big.txt")
	if err := os.WriteFile(base, []byte(strings.Repeat("base line\n", 200)), 0600); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := ComputeLightFingerprint(base)
	if err != nil {
		t.Fatal(err)
	}
	return base, fingerprint
}

func lightSnapshot(content string) LightSnapshot {
	return LightSnapshot{Name: "big.txt", Content: content, SelectionStart: 2, SelectionEnd: 2, Dirty: true}
}

func TestLightJournalRoundTripResumeAndRotation(t *testing.T) {
	base, fingerprint := lightFixture(t)
	dir := t.TempDir()
	path := LightJournalPath(dir, base)
	if !strings.HasSuffix(path, ".vplight") || strings.Contains(path, "big.txt") {
		t.Fatalf("journal path leaks or misses suffix: %q", path)
	}
	writer, recovered, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil || recovered.Found {
		t.Fatalf("fresh journal = %+v, %v", recovered, err)
	}
	if err := writer.Checkpoint(lightSnapshot("first")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Checkpoint(lightSnapshot("second")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReplayLight(path)
	if err != nil || !got.Found || got.Truncated || got.Snapshot.Content != "second" || got.Entries != 2 {
		t.Fatalf("replay = %+v, %v", got, err)
	}
	if got.Snapshot.SelectionStart != 2 || got.Fingerprint != fingerprint {
		t.Fatalf("metadata lost: %+v", got)
	}

	resumed, recovered, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil || !recovered.Found || recovered.Snapshot.Content != "second" {
		t.Fatalf("resume = %+v, %v", recovered, err)
	}
	if err := resumed.Checkpoint(lightSnapshot("third")); err != nil {
		t.Fatal(err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	got, err = ReplayLight(path)
	if err != nil || got.Snapshot.Content != "third" || got.Snapshot.Sequence != 3 {
		t.Fatalf("resumed replay = %+v, %v", got, err)
	}

	previous := lightEntriesBeforeRotate
	lightEntriesBeforeRotate = 2
	t.Cleanup(func() { lightEntriesBeforeRotate = previous })
	rotating, _, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 5; index++ {
		if err := rotating.Checkpoint(lightSnapshot("rotated")); err != nil {
			t.Fatal(err)
		}
	}
	if err := rotating.Close(); err != nil {
		t.Fatal(err)
	}
	got, err = ReplayLight(path)
	if err != nil || got.Snapshot.Content != "rotated" || got.Entries > 2 {
		t.Fatalf("rotated replay = %+v, %v", got, err)
	}
	if err := rotating.Checkpoint(lightSnapshot("closed")); err == nil {
		t.Fatal("closed writer accepted a checkpoint")
	}
}

func TestLightJournalTrimsTornAndCorruptTails(t *testing.T) {
	base, fingerprint := lightFixture(t)
	path := LightJournalPath(t.TempDir(), base)
	writer, _, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Checkpoint(lightSnapshot("one")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	firstOnly, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ReplayLight(path); err != nil || got.Entries != 1 || got.Truncated {
		t.Fatalf("first checkpoint = %+v, %v", got, err)
	}
	resumed, _, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := resumed.Checkpoint(lightSnapshot("two")); err != nil {
		t.Fatal(err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	both, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	firstFrameEnd := len(firstOnly)
	// A torn first frame recovers nothing, without an error.
	if err := os.WriteFile(path, both[:firstFrameEnd-1], 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReplayLight(path); err != nil || got.Found || !got.Truncated || got.Entries != 0 {
		t.Fatalf("torn first frame = %+v, %v", got, err)
	}
	// Every truncation inside the second frame keeps the first snapshot only.
	for cut := firstFrameEnd; cut <= len(both); cut++ {
		if err := os.WriteFile(path, both[:cut], 0600); err != nil {
			t.Fatal(err)
		}
		got, err := ReplayLight(path)
		if err != nil || !got.Found || got.Snapshot.Content != "one" && got.Snapshot.Content != "two" {
			t.Fatalf("cut %d: %+v, %v", cut, got, err)
		}
		wantEntries, wantTruncated := 1, true
		switch cut {
		case firstFrameEnd:
			wantTruncated = false
		case len(both):
			wantEntries, wantTruncated = 2, false
		}
		if got.Truncated != wantTruncated || got.Entries != wantEntries {
			t.Fatalf("cut %d: truncated=%v entries=%d", cut, got.Truncated, got.Entries)
		}
	}
	if err := os.WriteFile(path, both, 0600); err != nil {
		t.Fatal(err)
	}
	// A corrupted second frame is a damaged suffix, not applicable edits.
	corrupt := bytes.Clone(both)
	corrupt[len(corrupt)-1] ^= 0xff
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReplayLight(path)
	if err != nil || !got.Found || !got.Truncated || got.Snapshot.Content != "one" {
		t.Fatalf("corrupt suffix = %+v, %v", got, err)
	}
	// Reopening trims the torn suffix and accepts new checkpoints.
	resumed, recovered, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil || !recovered.Found || recovered.Snapshot.Content != "one" {
		t.Fatalf("trim on open = %+v, %v", recovered, err)
	}
	if err := resumed.Checkpoint(lightSnapshot("after repair")); err != nil {
		t.Fatal(err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	got, err = ReplayLight(path)
	if err != nil || got.Snapshot.Content != "after repair" || got.Entries != 2 {
		t.Fatalf("post-repair replay = %+v, %v", got, err)
	}
}

func TestLightJournalRefusesChangedBaseWithoutTouchingIt(t *testing.T) {
	base, fingerprint := lightFixture(t)
	path := LightJournalPath(t.TempDir(), base)
	writer, _, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Checkpoint(lightSnapshot("keep me")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := fingerprint
	changed.ModTime++
	changed.Size++
	if _, _, err := OpenLight(path, changed, "big.txt"); !errors.Is(err, ErrLightBaseChanged) {
		t.Fatalf("changed base accepted: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("refusal modified journal: %v", err)
	}
	if got, err := ReplayLight(path); err != nil || got.Snapshot.Content != "keep me" {
		t.Fatalf("journal lost after refusal: %+v, %v", got, err)
	}
}

func TestLightJournalEmptyFileIsRecreatedAndWriteFailureKeepsOldDraft(t *testing.T) {
	base, fingerprint := lightFixture(t)
	path := LightJournalPath(t.TempDir(), base)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writer, recovered, err := OpenLight(path, fingerprint, "big.txt")
	if err != nil || recovered.Found {
		t.Fatalf("empty journal = %+v, %v", recovered, err)
	}
	if err := writer.Checkpoint(lightSnapshot("durable")); err != nil {
		t.Fatal(err)
	}
	// Simulate the device refusing further writes: the checkpoint reports the
	// failure and the writer retires instead of looping, while the previous
	// durable draft stays on disk.
	_ = writer.file.Close()
	if err := writer.Checkpoint(lightSnapshot("lost")); err == nil {
		t.Fatal("checkpoint on a closed file succeeded")
	}
	if err := writer.Checkpoint(lightSnapshot("lost again")); err == nil {
		t.Fatal("retired writer accepted another checkpoint")
	}
	got, err := ReplayLight(path)
	if err != nil || !got.Found || got.Snapshot.Content != "durable" {
		t.Fatalf("durable draft = %+v, %v", got, err)
	}
}

func TestLightFingerprintDetectsSampledContentChanges(t *testing.T) {
	base, fingerprint := lightFixture(t)
	info, err := os.Stat(base)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] = '!'
	if err := os.WriteFile(base, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(base, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed, err := ComputeLightFingerprint(base)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Size != fingerprint.Size || changed.ModTime != fingerprint.ModTime {
		t.Fatalf("fixture did not preserve identity: %+v", changed)
	}
	if changed.Head == fingerprint.Head && changed.Tail == fingerprint.Tail {
		t.Fatal("tail rewrite was not reflected in the fingerprint")
	}
}

func TestLightJournalRemovesLockFileOnRemoveDiscardAndFailure(t *testing.T) {
	base, fingerprint := lightFixture(t)
	lockPath := func(path string) string { return path + ".lock" }
	assertGone := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("lock or journal still present at %s: %v", path, err)
		}
	}

	t.Run("Remove", func(t *testing.T) {
		path := LightJournalPath(t.TempDir(), base)
		writer, _, err := OpenLight(path, fingerprint, "big.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(lockPath(path)); err != nil {
			t.Fatalf("lock file missing while writer active: %v", err)
		}
		if err := writer.Checkpoint(lightSnapshot("saved")); err != nil {
			t.Fatal(err)
		}
		if err := writer.Remove(); err != nil {
			t.Fatal(err)
		}
		assertGone(t, path)
		assertGone(t, lockPath(path))
	})

	t.Run("Discard", func(t *testing.T) {
		path := LightJournalPath(t.TempDir(), base)
		writer, _, err := OpenLight(path, fingerprint, "big.txt")
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Checkpoint(lightSnapshot("discard")); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := DiscardLight(path); err != nil {
			t.Fatal(err)
		}
		assertGone(t, path)
		assertGone(t, lockPath(path))
	})

	t.Run("FailedOpen", func(t *testing.T) {
		path := LightJournalPath(t.TempDir(), base)
		writer, _, err := OpenLight(path, fingerprint, "big.txt")
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Checkpoint(lightSnapshot("keep")); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		changed := fingerprint
		changed.ModTime++
		if _, _, err := OpenLight(path, changed, "big.txt"); !errors.Is(err, ErrLightBaseChanged) {
			t.Fatalf("changed base accepted: %v", err)
		}
		assertGone(t, lockPath(path))
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("failed OpenLight removed the journal: %v", err)
		}
	})

	t.Run("ActiveWriter", func(t *testing.T) {
		path := LightJournalPath(t.TempDir(), base)
		writer, _, err := OpenLight(path, fingerprint, "big.txt")
		if err != nil {
			t.Fatal(err)
		}
		if err := RemoveLightLock(path); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(lockPath(path)); err != nil {
			t.Fatalf("RemoveLightLock removed an active lock: %v", err)
		}
		if err := writer.Remove(); err != nil {
			t.Fatal(err)
		}
		assertGone(t, path)
		assertGone(t, lockPath(path))
	})
}

func TestStabilityLightIncrementalResumeRotate(t *testing.T) {
	base, fp := lightFixture(t)
	path := LightJournalPath(t.TempDir(), base)
	initial := strings.Repeat("中文&😀\n", 10000)
	var size int64
	for i, word := range []string{"abc", "abcd", "abce", "ab中", "ab串", "zz", ""} {
		w, _, err := OpenLight(path, fp, "sample")
		if err != nil {
			t.Fatal(err)
		}
		snap := lightSnapshot(initial + word + initial)
		snap.LineEndings = strings.Repeat("L", 20000)
		if err := w.Checkpoint(snap); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := ReplayLight(path)
		if err != nil || !got.Found || got.Truncated || got.Snapshot.Content != snap.Content || got.Snapshot.LineEndings != snap.LineEndings || got.Snapshot.Sequence != uint64(i+1) {
			t.Fatalf("frame %d: failed to replay: %v", i, err)
		}
		if i > 0 && got.ValidBytes-size > 4096 {
			t.Errorf("small edit appended %d bytes", got.ValidBytes-size)
		}
		size = got.ValidBytes
	}
}

func TestStabilityLightVersionOneMigration(t *testing.T) {
	base, fp := lightFixture(t)
	path := LightJournalPath(t.TempDir(), base)
	header, err := encodeLightHeader(lightHeader{Version: 1, Fingerprint: fp, Name: "big.txt"})
	if err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"sequence":3,"content":"old","name":"big.txt","dirty":true}`)
	frame := make([]byte, 12+len(legacy))
	lightOrder.PutUint64(frame, uint64(len(legacy)))
	copy(frame[12:], legacy)
	h := crc32.New(lightCRC)
	h.Write(frame[:8])
	h.Write(legacy)
	lightOrder.PutUint32(frame[8:], h.Sum32())
	if err := os.WriteFile(path, append(header, frame...), 0600); err != nil {
		t.Fatal(err)
	}
	w, restored, err := OpenLight(path, fp, "big.txt")
	if err != nil || !restored.Found || restored.Snapshot.Content != "old" {
		t.Fatal("old journal unreadable", err)
	}
	defer w.Close()
	if err := w.Checkpoint(lightSnapshot("new")); err != nil {
		t.Fatal(err)
	}
	got, err := ReplayLight(path)
	if err != nil || !got.Found || got.Snapshot.Content != "new" || got.Snapshot.Sequence != 4 || got.Entries != 1 {
		t.Fatalf("legacy upgrade: %+v %v", got, err)
	}
}

func TestStabilityLightDeltaBoundaries(t *testing.T) {
	before := lightSnapshot("unchanged")
	for _, edit := range []lightEdit{{Prefix: 99}, {Suffix: -1}, {Prefix: 4, Suffix: 6}, {EOLPrefix: 1}, {InsertBytes: -2}} {
		raw, err := json.Marshal(edit)
		if err != nil {
			t.Fatal(err)
		}
		payload := make([]byte, 4+len(raw))
		lightOrder.PutUint32(payload, uint32(len(raw)))
		copy(payload[4:], raw)
		if _, ok := decodeLightEdit(payload, before); ok {
			t.Errorf("accepted invalid edit %+v", edit)
		}
	}
}

func TestStabilityDiscardRefusesLiveLightWriter(t *testing.T) {
	base, fp := lightFixture(t)
	path := LightJournalPath(t.TempDir(), base)
	w, _, err := OpenLight(path, fp, "sample")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Checkpoint(lightSnapshot("private edits")); err != nil {
		t.Fatal(err)
	}
	if err := DiscardLight(path); !errors.Is(err, ErrLightLocked) {
		t.Errorf("discard of live journal returned %v", err)
	}
	got, err := ReplayLight(path)
	if err != nil || got.Snapshot.Content != "private edits" {
		t.Fatalf("live journal lost: %v", err)
	}
}
