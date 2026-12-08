package recovery

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"vivapad/internal/document"
)

func TestSaveLoadPrivateDirtyBuffers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "VivaPad", "recovery.json")
	// A saved-path tab keeps a platform-absolute path: "/tmp/example.go" is not
	// absolute on Windows, where Save rejects it.
	saved := filepath.Join(t.TempDir(), "example.go")
	want := State{Active: 0, Tabs: []Tab{{
		Path: saved, Name: "example.go", Content: "猫\ntext",
		Encoding: document.UTF8, LineEnding: document.LF,
		DiskDigest: strings.Repeat("a", 64), SelectionStart: 1, SelectionEnd: 1, ReadOnly: true, Pinned: true,
	}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("loaded=%+v err=%v, want %+v", got, err, want)
	}
	info, err := os.Stat(path)
	if err != nil || !privateMode(info.Mode()) {
		t.Fatalf("backup file permissions = %+v, %v", info, err)
	}
	directory, err := os.Stat(filepath.Dir(path))
	if err != nil || !privateDirMode(directory.Mode()) {
		t.Fatalf("backup directory permissions = %+v, %v", directory, err)
	}
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if state, err := Load(path); err != nil || len(state.Tabs) != 0 {
		t.Fatalf("cleared backup = %+v, %v", state, err)
	}
}

func TestRecoveryV9TabColorRoundTripAndV8Fallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Tabs: []Tab{{Name: "new 1", Content: "draft", TabColor: 4}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("recovery color = %+v, %v", got, err)
	}
	want.Tabs[0].TabColor = 6
	if err := Save(path, want); err == nil {
		t.Fatal("accepted invalid recovery tab color")
	}
	if err := os.WriteFile(path, []byte(`{"version":8,"active":0,"tabs":[{"name":"new 1","content":"draft","tab_color":4}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got.Tabs[0].TabColor != 0 {
		t.Fatalf("v8 recovery tab color = %+v, %v", got, err)
	}
}

func TestMacintoshCRRecoveryRoundTripsWithoutChangingEnumValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Tabs: []Tab{{Name: "new 1", Content: "a\nb", Encoding: document.UTF8, LineEnding: document.CR}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("CR recovery = %+v, %v", got, err)
	}
}

func TestMixedEOLRecoveryRoundTripAndInvalidSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Tabs: []Tab{{Name: "mixed.txt", Content: "a\nb\nc\n", Encoding: document.UTF8, LineEnding: document.CRLF, LineEndings: "WLM"}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed EOL backup = %+v, %v", got, err)
	}
	for _, invalid := range []string{"W", "W?M", "WLMM"} {
		bad := want
		bad.Tabs = []Tab{want.Tabs[0]}
		bad.Tabs[0].LineEndings = invalid
		if err := Save(path, bad); err == nil {
			t.Fatalf("accepted invalid EOL sequence %q", invalid)
		}
	}
}

func TestRecoveryRejectsCorruptAndOversizedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	for _, content := range []string{
		"{",
		`{"version":10,"active":-1,"tabs":[]}`,
		`{"version":1,"active":0,"tabs":[{"path":"relative.txt","name":"x","content":"x","disk_digest":""}]}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted corrupt backup %q", content)
		}
	}
	if err := Save(path, State{Active: 0, Tabs: []Tab{{Name: "huge", Content: strings.Repeat("x", 33<<20)}}}); err == nil {
		t.Fatal("wrote backup above the size limit")
	}
}

func TestRecoveryReadLimitRequiresActualEOF(t *testing.T) {
	const valid = `{"version":9,"active":-1,"tabs":[]}`
	const atLimit = valid + " \r\n\t"
	limit := int64(len(atLimit))
	for _, tc := range []struct {
		name, input string
		wantError   string
	}{
		{"below limit", valid, ""},
		{"exact limit", atLimit, ""},
		{"whitespace beyond limit", atLimit + " ", "exceeds"},
		{"data beyond limit", atLimit + "!" + strings.Repeat("x", 128), "exceeds"},
		{"trailing data inside limit", valid + "{}", "trailing data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.NewReader(tc.input)
			state, err := decodeRecovery(source, limit)
			if tc.wantError == "" {
				if err != nil || state.Active != -1 || len(state.Tabs) != 0 {
					t.Fatalf("valid backup did not load: %+v, %v", state, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("read %d bytes of a %d-byte stream at limit %d: %v", len(tc.input)-source.Len(), len(tc.input), limit, err)
			}
			if consumed := int64(len(tc.input) - source.Len()); consumed > limit+1 {
				t.Fatalf("read %d bytes past a %d-byte limit", consumed, limit)
			}
		})
	}
}

func TestEscapedOversizeRecoveryKeepsPreviousBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	if err := Save(path, State{Active: 0, Tabs: []Tab{{Name: "draft", Content: "keep me"}}}); err != nil {
		t.Fatal(err)
	}
	state := State{Active: 0, Tabs: []Tab{{Name: "draft", Content: strings.Repeat("\x01", 6<<20)}}}
	if err := Save(path, state); err == nil || !strings.Contains(err.Error(), "exceeds 32 MiB") {
		t.Fatalf("oversized encoded backup = %v", err)
	}
	loaded, err := Load(path)
	if err != nil || len(loaded.Tabs) != 1 || loaded.Tabs[0].Content != "keep me" {
		t.Fatalf("refused backup changed the last valid draft: %+v, %v", loaded, err)
	}
}

func TestEncodedContentsFitAtJSONSizeBoundary(t *testing.T) {
	tabs := []Tab{{Content: "\x00\x01\b\f\n\r\t"}, {Content: "<>&\"\\\u2028\u2029\u732b\U0001f4dd"}, {}}
	size := 0
	for _, tab := range tabs {
		encoded, err := json.Marshal(tab.Content)
		if err != nil {
			t.Fatal(err)
		}
		size += len(encoded)
	}
	if !encodedContentsFit(tabs, size) || encodedContentsFit(tabs, size-1) {
		t.Fatalf("content size check disagrees with encoding/json at %d bytes", size)
	}
}

func BenchmarkRejectEscapedOversizeRecovery(b *testing.B) {
	path := filepath.Join(b.TempDir(), "recovery.json")
	state := State{Active: 0, Tabs: []Tab{{Name: "draft", Content: strings.Repeat("\x01", 6<<20)}}}
	b.ReportAllocs()
	for b.Loop() {
		if err := Save(path, state); err == nil || !strings.Contains(err.Error(), "exceeds 32 MiB") {
			b.Fatalf("oversized encoded backup = %v", err)
		}
	}
}

func TestV3RecoveryDefaultsToEditableBuffer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	value := `{"version":3,"active":0,"tabs":[{"name":"new 1","content":"draft"}]}`
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	stored, err := Load(path)
	if err != nil || len(stored.Tabs) != 1 || stored.Tabs[0].ReadOnly {
		t.Fatalf("v3 read-only recovery migration = %+v, %v", stored, err)
	}
}

func TestV4RecoveryDefaultsToUnpinnedBuffer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	value := `{"version":4,"active":0,"tabs":[{"name":"new 1","content":"draft","pinned":true}]}`
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	stored, err := Load(path)
	if err != nil || len(stored.Tabs) != 1 || stored.Tabs[0].Pinned {
		t.Fatalf("v4 pin migration = %+v, %v", stored, err)
	}
}

func TestWriterCoalescesLatestAndClearWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "VivaPad", "recovery.json")
	writer := NewWriter(path, nil)
	first := State{Active: 0, Tabs: []Tab{{Name: "new 1", Content: "first"}}}
	latest := State{Active: 0, Tabs: []Tab{{Name: "new 1", Content: "latest"}}}
	writer.Submit(first)
	writer.Submit(latest)
	if err := writer.Wait(); err != nil {
		t.Fatal(err)
	}
	stored, err := Load(path)
	if err != nil || !reflect.DeepEqual(stored, latest) {
		t.Fatalf("coalesced backup = %+v, %v", stored, err)
	}
	if err := writer.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("backup reappeared after clear: %v", err)
	}
}

func TestRecoveryPersistsSplitPaneOfDirtyTab(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Split: true, ActivePane: 1, Divider: 0.42,
		Tabs: []Tab{{Name: "new 2", Content: "right draft", Pane: 1}},
	}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("split backup = %+v, %v, want %+v", got, err, want)
	}
}

func TestLegacyRecoveryV1StillLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"tabs":[{"name":"new 1","content":"draft"}],"active":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got.Tabs) != 1 || got.Split || got.Tabs[0].Pane != 0 {
		t.Fatalf("legacy recovery = %+v, %v", got, err)
	}
}

func TestLegacyRecoveryV2UsesCurrentEncodingAsDiskFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	content := `{"version":2,"active":0,"tabs":[{"name":"new 1","content":"中文","encoding":4}]}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got.Tabs) != 1 || got.Tabs[0].DiskEncoding != document.GB18030 {
		t.Fatalf("v2 recovery = %+v, %v", got, err)
	}
}

func TestRecoveryPersistsRegisteredCurrentAndDiskEncodings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Tabs: []Tab{{Name: "draft", Content: "日本", Encoding: document.GBK, DiskEncoding: document.ShiftJIS}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("registered recovery = %+v, %v", got, err)
	}
}

func TestRecoveryPreservesExplicitNormalTextAndRustModes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Tabs: []Tab{
		{Name: "source.go", Content: "draft", LanguageSelected: true},
		{Name: "notes.txt", Content: "fn main() {}", Language: ".rs", LanguageSelected: true},
	}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("language recovery = %+v, %v", got, err)
	}
	want.Tabs[1].Language = "not-a-language"
	if err := Save(path, want); err == nil {
		t.Fatal("unknown recovery language accepted")
	}
}

func TestRecoveryFoldHeadersRoundTripAndRejectUnsafeLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	want := State{Active: 0, Tabs: []Tab{{Name: "draft.json", Content: "{\n  value\n}\n", FoldedHeaders: []int{0}}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("recovery folds = %+v, %v", got, err)
	}
	want.Tabs[0].FoldedHeaders = []int{0, 0}
	if err := Save(path, want); err == nil {
		t.Fatal("repeated recovery fold accepted")
	}
	want.Tabs[0].FoldedHeaders = []int{4}
	if err := Save(path, want); err == nil {
		t.Fatal("out-of-range recovery fold accepted")
	}
}

func TestLoadExistingDistinguishesMissingEmptyAndCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.json")
	if got, exists, err := LoadExisting(path); exists || err != nil || got.Active != -1 {
		t.Fatalf("missing recovery = (%+v, %v, %v)", got, exists, err)
	}
	if err := Save(path, State{Active: -1}); err != nil {
		t.Fatal(err)
	}
	if got, exists, err := LoadExisting(path); !exists || err != nil || len(got.Tabs) != 0 || got.Active != -1 {
		t.Fatalf("valid empty recovery = (%+v, %v, %v)", got, exists, err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := LoadExisting(path); !exists || err == nil {
		t.Fatalf("corrupt recovery = (exists=%v, err=%v), want exists=true and error", exists, err)
	}
}

func TestShardedRecoveryMigratesLegacyV9AndClearsTabsDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recovery.json")
	legacyV9 := `{"version":9,"active":1,"tabs":[{"name":"new 1","content":"alpha","tab_color":2},{"name":"new 2","content":"beta","pinned":true}]}`
	if err := os.WriteFile(path, []byte(legacyV9), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || len(loaded.Tabs) != 2 || loaded.Active != 1 || loaded.Tabs[0].TabColor != 2 || !loaded.Tabs[1].Pinned {
		t.Fatalf("legacy v9 load = %+v, %v", loaded, err)
	}

	// Next Save upgrades seamlessly to v10 manifest + tabs/<id>.json shards.
	if err := Save(path, loaded); err != nil {
		t.Fatal(err)
	}
	rawManifest, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var manifest diskManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil || manifest.Version != version || len(manifest.Shards) != 2 {
		t.Fatalf("upgraded manifest = %+v, %v", manifest, err)
	}
	tabsDir := filepath.Join(dir, "tabs")
	entries, err := os.ReadDir(tabsDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("tabs shard dir entries = %v, %v", entries, err)
	}
	reloaded, err := Load(path)
	if err != nil || !reflect.DeepEqual(reloaded, loaded) {
		t.Fatalf("reloaded sharded state = %+v, %v", reloaded, err)
	}

	// Clear must remove both manifest and tabs/ directory.
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("manifest still exists after Clear: %v", err)
	}
	if _, err := os.Stat(tabsDir); !os.IsNotExist(err) {
		t.Fatalf("tabs dir still exists after Clear: %v", err)
	}
}

func TestShardedRecoveryIncrementalDirtyTabWriteAndPrune(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recovery.json")
	tabsDir := filepath.Join(dir, "tabs")

	initial := State{
		Active: 0,
		Tabs: []Tab{
			{Name: "unchanged.txt", Content: "stable content"},
			{Name: "dirty.txt", Content: "version 1"},
		},
	}
	if err := Save(path, initial); err != nil {
		t.Fatal(err)
	}
	raw1, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m1 diskManifest
	if err := json.Unmarshal(raw1, &m1); err != nil || len(m1.Shards) != 2 {
		t.Fatalf("initial manifest = %+v, %v", m1, err)
	}
	unchangedShardPath := filepath.Join(tabsDir, m1.Shards[0].ID+".json")
	oldDirtyShardPath := filepath.Join(tabsDir, m1.Shards[1].ID+".json")

	// Backdate both shards so any rewrite would change ModTime noticeably.
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(unchangedShardPath, past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldDirtyShardPath, past, past); err != nil {
		t.Fatal(err)
	}

	// Mutate only tab 1; tab 0 must NOT be rewritten.
	updated := State{
		Active: 1,
		Tabs: []Tab{
			initial.Tabs[0],
			{Name: "dirty.txt", Content: "version 2 updated"},
		},
	}
	if err := Save(path, updated); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(unchangedShardPath)
	if err != nil {
		t.Fatalf("unchanged shard disappeared: %v", err)
	}
	if !info.ModTime().Equal(past) {
		t.Fatalf("unchanged tab shard was rewritten: modtime=%v, want %v", info.ModTime(), past)
	}
	if _, err := os.Stat(oldDirtyShardPath); !os.IsNotExist(err) {
		t.Fatalf("orphaned shard was not pruned: %v", err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, updated) {
		t.Fatalf("incremental load = %+v, %v", got, err)
	}
}

func TestShardedRecoveryAllowsTotalAbove32MiBAndProtectsPreviousShardsOnOversizedTab(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recovery.json")
	tabsDir := filepath.Join(dir, "tabs")

	// 3 tabs x 14 MiB = 42 MiB total (> 32 MiB global), each <= 32 MiB per-tab limit.
	chunk := strings.Repeat("a", 14<<20)
	multi := State{
		Active: 2,
		Tabs: []Tab{
			{Name: "tab1.log", Content: chunk},
			{Name: "tab2.log", Content: chunk + "b"},
			{Name: "tab3.log", Content: chunk + "c"},
		},
	}
	if err := Save(path, multi); err != nil {
		t.Fatalf("multi-tab >32 MiB Save failed: %v", err)
	}
	loaded, err := Load(path)
	if err != nil || len(loaded.Tabs) != 3 || loaded.Active != 2 || len(loaded.Tabs[2].Content) != len(chunk)+1 {
		t.Fatalf("multi-tab >32 MiB Load mismatch: len=%d active=%d err=%v", len(loaded.Tabs), loaded.Active, err)
	}

	// Snapshot the persisted shard filenames on disk before attempting an oversized update.
	entriesBefore, err := os.ReadDir(tabsDir)
	if err != nil || len(entriesBefore) != 3 {
		t.Fatalf("expected 3 persisted shards before oversized Save, got %d err=%v", len(entriesBefore), err)
	}

	// Multi-tab Save where one tab grows past 32 MiB must return an explicit oversize error
	// and preserve the previous valid manifest AND all 3 historical shards on disk (no silent skip/prune).
	mixedOversized := State{
		Active: 2,
		Tabs: []Tab{
			{Name: "tab1.log", Content: "modified sibling draft"},
			{Name: "tab2.log", Content: strings.Repeat("z", 33<<20)},
			{Name: "tab3.log", Content: chunk + "c"},
		},
	}
	if err := Save(path, mixedOversized); err == nil || !strings.Contains(err.Error(), "exceeds 32 MiB") {
		t.Fatalf("expected explicit >32 MiB error on multi-tab oversized Save, got %v", err)
	}

	// Borderline tab whose content fits maxBytes alone (~32 MiB - 24 bytes) but exceeds 32 MiB
	// once wrapped in tabShard JSON metadata must also roll back new sibling shards and preserve previous state.
	borderlineOversized := State{
		Active: 1,
		Tabs: []Tab{
			{Name: "tab1.log", Content: "transient new sibling shard"},
			{Name: "tab2.log", Content: strings.Repeat("y", maxBytes-24)},
		},
	}
	if err := Save(path, borderlineOversized); err == nil || !strings.Contains(err.Error(), "exceeds 32 MiB") {
		t.Fatalf("expected explicit >32 MiB error on borderline shard Save, got %v", err)
	}

	entriesAfter, err := os.ReadDir(tabsDir)
	if err != nil || !reflect.DeepEqual(dirEntryNames(entriesBefore), dirEntryNames(entriesAfter)) {
		t.Fatalf("failed oversized Save altered shard files: before=%v after=%v err=%v",
			dirEntryNames(entriesBefore), dirEntryNames(entriesAfter), err)
	}
	preserved, err := Load(path)
	if err != nil || !reflect.DeepEqual(preserved, multi) {
		t.Fatalf("previous multi-tab backup was not preserved: len=%d active=%d err=%v",
			len(preserved.Tabs), preserved.Active, err)
	}

	// Stale .vivapad-tab-* temporary files left behind by an interrupted crash must be cleaned up by pruneUnusedShards.
	staleTemp1 := filepath.Join(tabsDir, ".vivapad-tab-stale-12345")
	staleTemp2 := filepath.Join(tabsDir, ".vivapad-tab-orphan-67890")
	for _, p := range []string{staleTemp1, staleTemp2} {
		if err := os.WriteFile(p, []byte("partial-crash-temp"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	smallValid := State{
		Active: 0,
		Tabs:   []Tab{{Name: "clean.txt", Content: "healthy"}},
	}
	if err := Save(path, smallValid); err != nil {
		t.Fatalf("Save after stale temp creation failed: %v", err)
	}
	for _, p := range []string{staleTemp1, staleTemp2} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("stale temp file %s was not cleaned by pruneUnusedShards: err=%v", p, err)
		}
	}

	// Saving an empty state with a leftover .vivapad-tab-* temp file removes both the temp file and tabsDir.
	staleTemp3 := filepath.Join(tabsDir, ".vivapad-tab-empty-cleanup")
	if err := os.WriteFile(staleTemp3, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, State{Active: -1}); err != nil {
		t.Fatalf("empty Save failed: %v", err)
	}
	if _, err := os.Lstat(tabsDir); !os.IsNotExist(err) {
		t.Fatalf("tabsDir should be removed when empty after temp cleanup, got err=%v", err)
	}

	// Reject unsupported future version and path traversal shard IDs.
	for _, corrupt := range []string{
		`{"version":11,"active":-1,"shards":[]}`,
		`{"version":10,"active":0,"shards":[{"id":"../escape","size":10}]}`,
	} {
		if err := os.WriteFile(path, []byte(corrupt), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted corrupt manifest %s", corrupt)
		}
	}
}

func dirEntryNames(entries []os.DirEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

// privateMode reports whether mode carries the private-file metadata this
// platform supports: POSIX 0600 on macOS and Linux, or a writable regular file
// on Windows, where Go reports synthetic permission bits and VivaPad keeps the
// privacy of its stores in the profile directory ACL (a separate gate).
func privateMode(mode os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return mode.IsRegular() && mode.Perm()&0200 != 0
	}
	return mode.Perm() == 0600
}

// privateDirMode reports whether mode carries a private directory's metadata:
// POSIX 0700 on macOS and Linux, or a writable directory on Windows.
func privateDirMode(mode os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return mode.IsDir() && mode.Perm()&0200 != 0
	}
	return mode.Perm() == 0700
}
