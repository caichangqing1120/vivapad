package privatejson

import (
	"io"
	"path/filepath"
	"testing"
)

func TestConfigReaderAllowsAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteAtomic(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	reader, err := openConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := WriteAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	old, err := io.ReadAll(reader)
	if err != nil || string(old) != "old" {
		t.Fatalf("old handle = %q, %v", old, err)
	}
	next, err := ReadRegularFile(path, 3)
	if err != nil || string(next) != "new" {
		t.Fatalf("new reader = %q, %v", next, err)
	}
	if _, err := ReadRegularFile(path, 2); err == nil {
		t.Fatal("ignored size limit")
	}
}
