//go:build vivapad_preview

package main

import "testing"

func TestPreviewDiagnosticsShowBetaVersion(t *testing.T) {
	if got := diagnosticRows()[0]; got != "Version: 1.2.0-beta.1 (beta)" {
		t.Fatalf("preview diagnostics = %q", got)
	}
}
