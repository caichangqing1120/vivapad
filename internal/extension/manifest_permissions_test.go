package extension

import (
	"reflect"
	"testing"
)

func TestExtensionNormalizePermissions(t *testing.T) {
	got, err := NormalizePermissions([]string{"read_selection", "network", "read_document", "run_process", "read_files", "write_document", "write_selection", "read_path", "network"})
	want := []string{"network", "read_files", "run_process", "write_document", "write_selection", "read_document", "read_path", "read_selection"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
	if _, err := NormalizePermissions([]string{"network", "invalid", "network"}); err == nil {
		t.Fatal("unknown permission accepted")
	}
}
