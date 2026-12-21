package document

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStabilityPublishFirstSaveDoesNotReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.txt")
	err := writeAtomicWithCommit(path, []byte("mine"), func() error { return os.WriteFile(path, []byte("racing creator"), 0600) }, publishNewFile)
	data, readErr := os.ReadFile(path)
	if err == nil || readErr != nil || string(data) != "racing creator" {
		t.Fatalf("create=%v read=%v data=%q", err, readErr, data)
	}
}
