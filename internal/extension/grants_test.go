package extension

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func testGrantExtension(id string) LoadedExtension {
	ext := LoadedExtension{ManifestHash: "manifest-" + id, BinaryHash: "binary-" + id}
	ext.Manifest.ID = id
	return ext
}

func testGrantCommand(id string) CommandSpec { return CommandSpec{ID: id} }

func TestGrantsMergeAcrossStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extension-grants.json")
	a, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	extA, extB := testGrantExtension("com.test.a"), testGrantExtension("com.test.b")
	if err := a.GrantAlways(extA, testGrantCommand("run")); err != nil {
		t.Fatal(err)
	}
	if err := b.GrantAlways(extB, testGrantCommand("run")); err != nil {
		t.Fatal(err)
	}
	if !b.Check(extA, "run") {
		t.Fatal("second store overwrote a grant written by another window")
	}
	fresh, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fresh.Check(extA, "run") || !fresh.Check(extB, "run") {
		t.Fatalf("merged grants incomplete: %+v", fresh.always)
	}
}

func TestRevokeExtensionPreservesOtherStoresGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extension-grants.json")
	a, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	extA, extB := testGrantExtension("com.test.a"), testGrantExtension("com.test.b")
	if err := a.GrantAlways(extA, testGrantCommand("run")); err != nil {
		t.Fatal(err)
	}
	if err := a.GrantAlways(extB, testGrantCommand("run")); err != nil {
		t.Fatal(err)
	}
	b, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.RevokeExtension(extA.Manifest.ID); err != nil {
		t.Fatal(err)
	}
	if b.Check(extA, "run") {
		t.Fatal("revoked grant still active in memory")
	}
	fresh, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Check(extA, "run") {
		t.Fatal("revoked grant persisted")
	}
	if !fresh.Check(extB, "run") {
		t.Fatal("unrelated grant was removed by revoke")
	}
}

func TestResetAllRewritesEmptyGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extension-grants.json")
	store, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	ext := testGrantExtension("com.test.reset")
	if err := store.GrantAlways(ext, testGrantCommand("run")); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetAll(); err != nil {
		t.Fatal(err)
	}
	fresh, err := LoadGrants(path)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.HasPersistentGrant(ext.Manifest.ID) || fresh.Check(ext, "run") {
		t.Fatalf("grants survived reset: %+v", fresh.always)
	}
}

func TestGrantsRejectNonRegularTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extension-grants.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := LoadGrants(path)
	if err == nil {
		t.Fatal("directory accepted as grants file")
	}
	if err := store.GrantAlways(testGrantExtension("com.test.dir"), testGrantCommand("run")); err == nil {
		t.Fatal("grant written over a directory")
	}
}

func TestMultiProcessGrantMerge(t *testing.T) {
	dir := os.Getenv("VIVAPAD_GRANTS_DIR")
	if dir != "" {
		store, err := LoadGrants(filepath.Join(dir, "extension-grants.json"))
		if err != nil {
			t.Fatal(err)
		}
		ext := testGrantExtension(os.Getenv("VIVAPAD_GRANTS_EXT"))
		if err := store.GrantAlways(ext, testGrantCommand("run")); err != nil {
			t.Fatal(err)
		}
		return
	}

	dir = t.TempDir()
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for index := 0; index < workers; index++ {
		id := fmt.Sprintf("com.test.grant.%d", index)
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestMultiProcessGrantMerge$")
			cmd.Env = append(os.Environ(),
				"VIVAPAD_GRANTS_DIR="+dir,
				"VIVAPAD_GRANTS_EXT="+id,
			)
			if output, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Errorf("%s: %v: %s", id, err, output)
			}
		}(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	store, err := LoadGrants(filepath.Join(dir, "extension-grants.json"))
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < workers; index++ {
		id := fmt.Sprintf("com.test.grant.%d", index)
		if !store.HasPersistentGrant(id) {
			t.Fatalf("grant %s lost under concurrent writers: %+v", id, store.always)
		}
	}
}
