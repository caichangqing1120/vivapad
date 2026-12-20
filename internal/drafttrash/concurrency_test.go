package drafttrash

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func draftHelper(t *testing.T) {
	t.Helper()
	dir := os.Getenv("VIVAPAD_DRAFT_DIR")
	if dir == "" {
		return
	}
	store, err := NewStore(filepath.Join(dir, "draft_trash.json"))
	if err != nil {
		t.Fatal(err)
	}
	switch os.Getenv("VIVAPAD_DRAFT_OP") {
	case "pop":
		if _, ok, err := store.Pop(os.Getenv("VIVAPAD_DRAFT_ID")); err != nil || !ok {
			t.Fatalf("pop %s: ok=%v err=%v", os.Getenv("VIVAPAD_DRAFT_ID"), ok, err)
		}
	case "record":
		if _, ok, err := store.Record("", ".txt", os.Getenv("VIVAPAD_DRAFT_VALUE"), time.Time{}); err != nil || !ok {
			t.Fatalf("record %s: ok=%v err=%v", os.Getenv("VIVAPAD_DRAFT_VALUE"), ok, err)
		}
	default:
		t.Fatalf("unknown draft helper op %q", os.Getenv("VIVAPAD_DRAFT_OP"))
	}
}

func runDraftHelpers(t *testing.T, dir string, operations []map[string]string) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, len(operations))
	for _, operation := range operations {
		wg.Add(1)
		go func(operation map[string]string) {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestMultiProcessDraftTrashOperations$")
			cmd.Env = append(os.Environ(), "VIVAPAD_DRAFT_DIR="+dir)
			for key, value := range operation {
				cmd.Env = append(cmd.Env, key+"="+value)
			}
			if output, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Errorf("%v: %v: %s", operation, err, output)
			}
		}(operation)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestMultiProcessDraftTrashOperations(t *testing.T) {
	if os.Getenv("VIVAPAD_DRAFT_DIR") != "" {
		draftHelper(t)
		return
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "draft_trash.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC()
	ids := make([]string, 0, 6)
	for index := 0; index < 6; index++ {
		entry, ok, err := store.Record("", ".txt", fmt.Sprintf("draft entry %d", index), base.Add(time.Duration(index)*time.Second))
		if err != nil || !ok {
			t.Fatalf("record %d: ok=%v err=%v", index, ok, err)
		}
		ids = append(ids, entry.ID)
	}

	operations := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		operations = append(operations, map[string]string{"VIVAPAD_DRAFT_OP": "pop", "VIVAPAD_DRAFT_ID": id})
	}
	runDraftHelpers(t, dir, operations)

	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Count(base.Add(time.Hour)); got != 0 {
		t.Fatalf("entries after concurrent pop = %d, want 0", got)
	}
	disk, _, err := loadDisk(path)
	if err != nil {
		t.Fatal(err)
	}
	tombstoned := make(map[string]bool, len(disk.Tombstones))
	for _, tomb := range disk.Tombstones {
		tombstoned[tomb.ID] = true
	}
	for _, id := range ids {
		if !tombstoned[id] {
			t.Fatalf("restored entry %s has no tombstone", id)
		}
	}

	// Concurrent writers keep every distinct draft.
	operations = operations[:0]
	for index := 0; index < 6; index++ {
		operations = append(operations, map[string]string{
			"VIVAPAD_DRAFT_OP":    "record",
			"VIVAPAD_DRAFT_VALUE": fmt.Sprintf("concurrent draft %d", index),
		})
	}
	runDraftHelpers(t, dir, operations)
	reloaded, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Count(base.Add(time.Hour)); got != 6 {
		t.Fatalf("concurrent records = %d, want 6", got)
	}
}

func TestStaleStoreDoesNotResurrectRestoredDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft_trash.json")
	stale, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC()
	first, _, err := stale.Record("", ".txt", "first draft", base)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := stale.Record("", ".txt", "second draft", base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	restorer, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := restorer.Pop(first.ID); err != nil || !ok {
		t.Fatalf("restore first draft: ok=%v err=%v", ok, err)
	}

	// The stale view reloads under the lock and must not see or re-persist the
	// restored entry.
	for _, entry := range stale.Entries(base.Add(time.Hour)) {
		if entry.ID == first.ID {
			t.Fatalf("stale store resurrected restored entry %s", first.ID)
		}
	}
	recorded, ok, err := stale.Record("", ".txt", "first draft", base.Add(2*time.Second))
	if err != nil || !ok {
		t.Fatalf("record after restore: ok=%v err=%v", ok, err)
	}
	if recorded.ID == first.ID {
		t.Fatal("record reused the restored entry ID")
	}
	final, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range final.Entries(base.Add(time.Hour)) {
		if entry.ID == first.ID {
			t.Fatalf("restored entry resurrected on disk: %+v", entry)
		}
	}
}
