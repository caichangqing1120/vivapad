package updater

import (
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/update"
)

func TestDetectDarwinManagedPaths(t *testing.T) {
	tests := []struct {
		name           string
		execPath       string
		resolvedPath   string
		homeDir        string
		homebrewPrefix string
		existingDirs   map[string]bool
		wantManaged    bool
		wantCommand    string
	}{
		{
			name:         "apple silicon caskroom direct",
			execPath:     "/opt/homebrew/Caskroom/vivapad/1.0.0/VivaPad.app/Contents/MacOS/vivapad",
			resolvedPath: "/opt/homebrew/Caskroom/vivapad/1.0.0/VivaPad.app/Contents/MacOS/vivapad",
			wantManaged:  true,
			wantCommand:  "brew upgrade --cask vivapad",
		},
		{
			name:         "intel caskroom direct",
			execPath:     "/usr/local/Caskroom/vivapad/1.0.0/VivaPad.app/Contents/MacOS/vivapad",
			resolvedPath: "/usr/local/Caskroom/vivapad/1.0.0/VivaPad.app/Contents/MacOS/vivapad",
			wantManaged:  true,
			wantCommand:  "brew upgrade --cask vivapad",
		},
		{
			name:         "applications app with apple silicon caskroom receipt",
			execPath:     "/Applications/VivaPad.app/Contents/MacOS/vivapad",
			resolvedPath: "/Applications/VivaPad.app/Contents/MacOS/vivapad",
			homeDir:      "/Users/alice",
			existingDirs: map[string]bool{"/opt/homebrew/Caskroom/vivapad": true},
			wantManaged:  true,
			wantCommand:  "brew upgrade --cask vivapad",
		},
		{
			name:           "user applications app with custom homebrew prefix receipt",
			execPath:       "/Users/alice/Applications/VivaPad.app/Contents/MacOS/vivapad",
			resolvedPath:   "/Users/alice/Applications/VivaPad.app/Contents/MacOS/vivapad",
			homeDir:        "/Users/alice",
			homebrewPrefix: "/Users/alice/homebrew",
			existingDirs:   map[string]bool{"/Users/alice/homebrew/Caskroom/vivapad": true},
			wantManaged:    true,
			wantCommand:    "brew upgrade --cask vivapad",
		},
		{
			name:         "applications app without caskroom receipt is unmanaged",
			execPath:     "/Applications/VivaPad.app/Contents/MacOS/vivapad",
			resolvedPath: "/Applications/VivaPad.app/Contents/MacOS/vivapad",
			homeDir:      "/Users/alice",
			existingDirs: map[string]bool{},
			wantManaged:  false,
		},
		{
			name:         "local dev build is unmanaged even if caskroom receipt exists",
			execPath:     "/Users/alice/src/vivapad/build/VivaPad.app/Contents/MacOS/vivapad",
			resolvedPath: "/Users/alice/src/vivapad/build/VivaPad.app/Contents/MacOS/vivapad",
			homeDir:      "/Users/alice",
			existingDirs: map[string]bool{"/opt/homebrew/Caskroom/vivapad": true},
			wantManaged:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := detectDarwinManaged(tc.execPath, tc.resolvedPath, tc.homeDir, tc.homebrewPrefix, func(p string) bool {
				return tc.existingDirs[p]
			})
			if got.Managed != tc.wantManaged {
				t.Fatalf("detectDarwinManaged().Managed = %t, want %t (got=%+v)", got.Managed, tc.wantManaged, got)
			}
			if got.Command != tc.wantCommand {
				t.Fatalf("detectDarwinManaged().Command = %q, want %q", got.Command, tc.wantCommand)
			}
		})
	}
}

func TestDetectWindowsManagedPaths(t *testing.T) {
	tests := []struct {
		name           string
		execPath       string
		resolvedPath   string
		scoopDir       string
		scoopGlobalDir string
		wantManaged    bool
		wantCommand    string
	}{
		{
			name:         "scoop user current junction",
			execPath:     `C:\Users\alice\scoop\apps\vivapad\current\vivapad.exe`,
			resolvedPath: `C:\Users\alice\scoop\apps\vivapad\1.0.0\vivapad.exe`,
			wantManaged:  true,
			wantCommand:  "scoop update vivapad",
		},
		{
			name:         "scoop global install",
			execPath:     `C:\ProgramData\scoop\apps\vivapad\current\vivapad.exe`,
			resolvedPath: `C:\ProgramData\scoop\apps\vivapad\1.0.0\vivapad.exe`,
			wantManaged:  true,
			wantCommand:  "scoop update vivapad",
		},
		{
			name:         "scoop mixed case and forward slashes",
			execPath:     `D:/Tools/Scoop/Apps/VivaPad/1.2.0/vivapad.exe`,
			resolvedPath: `D:/Tools/Scoop/Apps/VivaPad/1.2.0/vivapad.exe`,
			wantManaged:  true,
			wantCommand:  "scoop update vivapad",
		},
		{
			name:         "scoop custom root shim",
			execPath:     `D:\pkg\shims\vivapad.exe`,
			resolvedPath: `D:\pkg\shims\vivapad.exe`,
			scoopDir:     `D:\pkg`,
			wantManaged:  true,
			wantCommand:  "scoop update vivapad",
		},
		{
			name:         "nsis program files install is unmanaged",
			execPath:     `C:\Program Files\VivaPad\vivapad.exe`,
			resolvedPath: `C:\Program Files\VivaPad\vivapad.exe`,
			wantManaged:  false,
		},
		{
			name:         "install.ps1 localappdata install is unmanaged",
			execPath:     `C:\Users\alice\AppData\Local\Programs\VivaPad\vivapad.exe`,
			resolvedPath: `C:\Users\alice\AppData\Local\Programs\VivaPad\vivapad.exe`,
			wantManaged:  false,
		},
		{
			name:         "portable zip folder is unmanaged",
			execPath:     `D:\Portable\VivaPad\vivapad.exe`,
			resolvedPath: `D:\Portable\VivaPad\vivapad.exe`,
			wantManaged:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := detectWindowsManaged(tc.execPath, tc.resolvedPath, tc.scoopDir, tc.scoopGlobalDir)
			if got.Managed != tc.wantManaged {
				t.Fatalf("detectWindowsManaged().Managed = %t, want %t (got=%+v)", got.Managed, tc.wantManaged, got)
			}
			if got.Command != tc.wantCommand {
				t.Fatalf("detectWindowsManaged().Command = %q, want %q", got.Command, tc.wantCommand)
			}
		})
	}
}

func TestEngineCheckReportsPackageManagerCommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		info ManagedInfo
	}{
		{
			name: "homebrew",
			info: ManagedInfo{Managed: true, Manager: "Homebrew", Command: "brew upgrade --cask vivapad"},
		},
		{
			name: "scoop",
			info: ManagedInfo{Managed: true, Manager: "Scoop", Command: "scoop update vivapad"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newFixture(t, "delta")
			fixture.engine.managedInfo = func() ManagedInfo { return tc.info }
			candidate, err := fixture.engine.Check(t.Context())
			if candidate != nil {
				t.Fatalf("expected nil candidate for managed install, got %+v", candidate)
			}
			if !errors.Is(err, update.ErrManagedExternally) {
				t.Fatalf("expected ErrManagedExternally, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.info.Command) {
				t.Fatalf("error %q missing upgrade command %q", err.Error(), tc.info.Command)
			}
		})
	}
}
