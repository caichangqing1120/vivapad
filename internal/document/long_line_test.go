package document

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRoutesLongSingleLineToLightweightMode(t *testing.T) {
	oldLight, oldLong := LightweightThreshold, LongLineThreshold
	LightweightThreshold, LongLineThreshold = 1<<20, 64
	t.Cleanup(func() { LightweightThreshold, LongLineThreshold = oldLight, oldLong })

	path := filepath.Join(t.TempDir(), "long-line.json")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if !doc.Lightweight() {
		t.Fatal("long single line should use lightweight mode")
	}
}

func TestOpenKeepsOrdinaryShortMultilineDocument(t *testing.T) {
	oldLight, oldLong := LightweightThreshold, LongLineThreshold
	LightweightThreshold, LongLineThreshold = 1<<20, 64
	t.Cleanup(func() { LightweightThreshold, LongLineThreshold = oldLight, oldLong })

	path := filepath.Join(t.TempDir(), "multiline.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x\n", 40)), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if doc.Lightweight() {
		t.Fatal("short multiline document should keep ordinary mode")
	}
}
