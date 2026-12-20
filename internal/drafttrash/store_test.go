package drafttrash

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestDeriveTitleExtractsMeaningfulSnippet(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"empty", "   \n\t  ", ""},
		{"markdown heading", "\n## Sprint Retro Notes\n- item 1", "Sprint Retro Notes"},
		{"json object skips brace", "{\n  \"orderNo\": \"202612050001\",\n  \"status\": \"PAID\"\n}", "\"orderNo\": \"20261205000…"},
		{"sql query", "SELECT id, amount FROM pay_order WHERE tenant_id = 42;", "SELECT id, amount FROM…"},
		{"comment header", "// TODO: check webhook signature\nconst x = 1", "TODO: check webhook sig…"},
		{"single brace fallback", "{\n}\n", "{"},
		{"cjk truncation", "排查生产环境支付回调超时与死信队列积压问题记录整理2026", "排查生产环境支付回调超时与死信队列积压问题记录…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DeriveTitle(tc.content)
			if got != tc.want {
				t.Fatalf("DeriveTitle() = %q, want %q", got, tc.want)
			}
			if utf8.RuneCountInString(got) > maxTitleRunes {
				t.Fatalf("rune count %d exceeds %d: %q", utf8.RuneCountInString(got), maxTitleRunes, got)
			}
		})
	}
}

func TestStoreLifecycleRetentionAndBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft_trash.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Hour)

	if _, ok, err := store.Record("new 1", ".txt", "   \n  ", base); err != nil || ok {
		t.Fatalf("whitespace draft should be ignored: ok=%v err=%v", ok, err)
	}

	// Oversized UTF-8 CJK draft truncates cleanly on rune boundary.
	huge := strings.Repeat("中文日志排查", 60000)
	entry, ok, err := store.Record("new 1", ".log", huge, base)
	if err != nil || !ok || !entry.Truncated || !utf8.ValidString(entry.Content) || len(entry.Content) > MaxEntryBytes {
		t.Fatalf("huge entry = %+v, ok=%v, err=%v", entry, ok, err)
	}

	// Cap at MaxEntries = 25.
	for i := 0; i < 30; i++ {
		_, ok, err := store.Record("new 2", ".sql", "SELECT "+string(rune('A'+i%26))+strings.Repeat("x", i), base.Add(time.Duration(i+1)*time.Minute))
		if err != nil || !ok {
			t.Fatalf("record %d failed: %v", i, err)
		}
	}
	if got := store.Count(base.Add(time.Hour)); got != MaxEntries {
		t.Fatalf("count = %d, want %d", got, MaxEntries)
	}

	// Reload from disk and verify persistence + retention pruning.
	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Count(base.Add(time.Hour)); got != MaxEntries {
		t.Fatalf("reloaded count = %d, want %d", got, MaxEntries)
	}
	entries := reloaded.Entries(base.Add(time.Hour))
	popped, ok, err := reloaded.Pop(entries[0].ID)
	if err != nil || !ok || popped.ID != entries[0].ID || reloaded.Count(base.Add(time.Hour)) != MaxEntries-1 {
		t.Fatalf("Pop failed: ok=%v err=%v count=%d", ok, err, reloaded.Count(base.Add(time.Hour)))
	}

	// Expired after 8 days.
	if got := reloaded.Count(base.Add(8 * 24 * time.Hour)); got != 0 {
		t.Fatalf("expired entries retained: %d", got)
	}

	if err := reloaded.Clear(); err != nil {
		t.Fatal(err)
	}
	// Cleared entries leave tombstones so a stale window cannot write them
	// back; the file therefore remains, but reloads as empty.
	cleared, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cleared.Count(base.Add(time.Hour)); got != 0 {
		t.Fatalf("entries after Clear = %d, want 0", got)
	}
}

func TestStoreRetentionExactSevenDayBoundary(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "draft_trash.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if _, ok, err := store.Record("new 1", ".txt", "kept until exactly seven days", base); err != nil || !ok {
		t.Fatalf("Record = (%v, %v)", ok, err)
	}
	if got := store.Count(base.Add(Retention)); got != 1 {
		t.Fatalf("entry at exactly 7 days count = %d, want 1", got)
	}
	if got := store.Count(base.Add(Retention + time.Nanosecond)); got != 0 {
		t.Fatalf("entry past 7 days count = %d, want 0", got)
	}
	// A fresh store verifies entries are kept just before the boundary.
	fresh, err := NewStore(filepath.Join(t.TempDir(), "draft_trash.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := fresh.Record("new 2", ".txt", "second draft", base); err != nil || !ok {
		t.Fatalf("second Record = (%v, %v)", ok, err)
	}
	if got := fresh.Count(base.Add(Retention - time.Second)); got != 1 {
		t.Fatalf("entry before 7 days count = %d, want 1", got)
	}
	if got := fresh.Count(base.Add(Retention + time.Second)); got != 0 {
		t.Fatalf("entry after 7 days count = %d, want 0", got)
	}
}
