package cliinstall

import (
	"os"
	"strings"
	"testing"
)

func TestInstallCreatesLauncherAndDetectsPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	res, err := Install(dir, "/opt/VivaPad/vivapad")
	if err != nil {
		t.Fatalf("Install error: %v", err)
	}
	if !res.AlreadyInPath || res.PathConfigured {
		t.Fatalf("expected AlreadyInPath=true and PathConfigured=false, got %+v", res)
	}
	if _, err := os.Lstat(res.CommandPath); err != nil {
		t.Fatalf("launcher missing at %q: %v", res.CommandPath, err)
	}
}

func TestMergeWindowsPath(t *testing.T) {
	tests := []struct {
		name      string
		current   string
		dir       string
		want      string
		wantAdded bool
	}{
		{
			name:      "empty path",
			current:   "",
			dir:       `C:\Users\demo\AppData\Local\VivaPad\bin`,
			want:      `C:\Users\demo\AppData\Local\VivaPad\bin`,
			wantAdded: true,
		},
		{
			name:      "append new dir",
			current:   `C:\Windows\System32;C:\Go\bin`,
			dir:       `C:\Users\demo\AppData\Local\VivaPad\bin`,
			want:      `C:\Windows\System32;C:\Go\bin;C:\Users\demo\AppData\Local\VivaPad\bin`,
			wantAdded: true,
		},
		{
			name:      "dedup case-insensitive with trailing slash",
			current:   `C:\Windows\System32;c:\users\demo\appdata\local\vivapad\bin\`,
			dir:       `C:\Users\demo\AppData\Local\VivaPad\bin`,
			want:      `C:\Windows\System32;c:\users\demo\appdata\local\vivapad\bin\`,
			wantAdded: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, added := mergeWindowsPath(tc.current, tc.dir)
			if added != tc.wantAdded || got != tc.want {
				t.Fatalf("mergeWindowsPath(%q, %q) = (%q, %t), want (%q, %t)",
					tc.current, tc.dir, got, added, tc.want, tc.wantAdded)
			}
		})
	}
}

func TestPOSIXShimAndDarwinLauncherScripts(t *testing.T) {
	shim := posixShimScript("/opt/My App/vivapad")
	if !strings.HasPrefix(shim, "#!/bin/sh\n") || !strings.Contains(shim, `exec "/opt/My App/vivapad" "$@"`) {
		t.Fatalf("unexpected posix shim: %q", shim)
	}
	mac := unixLauncherScript("/Applications/VivaPad.app/Contents/MacOS/vivapad", true)
	if !strings.Contains(mac, "nohup") || !strings.Contains(mac, "-w|--wait|") ||
		!strings.Contains(mac, "-h|--help") || !strings.Contains(mac, "-V|--version") ||
		!strings.Contains(mac, "[ -p /dev/stdin ]") || !strings.Contains(mac, `--`) {
		t.Fatalf("darwin launcher must background cold starts, keep queries/wait/stdin foreground: %q", mac)
	}
}
