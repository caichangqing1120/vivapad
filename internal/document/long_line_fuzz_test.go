package document

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzLongSingleLineRoutingBoundary(f *testing.F) {
	f.Add([]byte("short"), int64(64))
	f.Add([]byte("a\nb"), int64(1))
	f.Add([]byte("0123456789"), int64(10))
	f.Fuzz(func(t *testing.T, content []byte, threshold int64) {
		if len(content) > 4096 {
			return
		}
		if threshold < 1 || threshold > 4096 {
			return
		}
		oldLight, oldLong := LightweightThreshold, LongLineThreshold
		LightweightThreshold, LongLineThreshold = 1<<20, threshold
		t.Cleanup(func() { LightweightThreshold, LongLineThreshold = oldLight, oldLong })
		path := filepath.Join(t.TempDir(), "fuzz.txt")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		doc, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		want := int64(len(content)) >= threshold && !containsByte(content, '\n')
		if doc.Lightweight() != want {
			t.Fatalf("content len=%d threshold=%d newline=%v lightweight=%v want=%v", len(content), threshold, containsByte(content, '\n'), doc.Lightweight(), want)
		}
	})
}

func containsByte(value []byte, needle byte) bool {
	for _, b := range value {
		if b == needle {
			return true
		}
	}
	return false
}
