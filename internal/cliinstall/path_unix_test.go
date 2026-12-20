//go:build !windows

package cliinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestInstallUnixAutoConfiguresZshAndIsIdempotent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")

	res, err := InstallWithOptions(Options{
		ExecPath: "/Applications/VivaPad.app/Contents/MacOS/vivapad",
		HomeDir:  home,
		Shell:    "/bin/zsh",
	})
	if err != nil {
		t.Fatalf("InstallWithOptions error: %v", err)
	}
	wantBin := filepath.Join(home, ".local", "bin", "vp")
	if res.CommandPath != wantBin || !res.PathConfigured || len(res.UpdatedProfiles) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}

	rcPath := filepath.Join(home, ".zshrc")
	raw, err := os.ReadFile(rcPath)
	if err != nil {
		t.Fatalf("missing %s: %v", rcPath, err)
	}
	if !strings.Contains(string(raw), vivapadPathMarker) || !strings.Contains(string(raw), `$HOME/.local/bin`) {
		t.Fatalf("unexpected .zshrc content:\n%s", string(raw))
	}

	// Simulate fresh shell process where ~/.local/bin isn't in PATH yet, but ~/.zshrc already has the marker.
	t.Setenv("PATH", "/usr/bin:/bin")
	res2, err := InstallWithOptions(Options{
		ExecPath: "/Applications/VivaPad.app/Contents/MacOS/vivapad",
		HomeDir:  home,
		Shell:    "/bin/zsh",
	})
	if err != nil {
		t.Fatalf("second InstallWithOptions error: %v", err)
	}
	if res2.PathConfigured || !res2.AlreadyInPath {
		t.Fatalf("expected AlreadyInPath=true and PathConfigured=false on 2nd run, got %+v", res2)
	}
	raw2, err := os.ReadFile(rcPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw2) != string(raw) {
		t.Fatalf(".zshrc modified on repeat run:\n%s", string(raw2))
	}
}

func TestInstallUnixDetectsExistingManualPathAndSupportsBashAndFish(t *testing.T) {
	// Pre-existing manual export -> untouched
	home := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	rcPath := filepath.Join(home, ".zshrc")
	manual := "export PATH=\"$HOME/.local/bin:$PATH\"\n"
	if err := os.WriteFile(rcPath, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	res, err := InstallWithOptions(Options{
		ExecPath: "/usr/local/bin/vivapad",
		HomeDir:  home,
		Shell:    "/bin/zsh",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.PathConfigured || !res.AlreadyInPath {
		t.Fatalf("expected AlreadyInPath=true when manual export exists: %+v", res)
	}
	got, _ := os.ReadFile(rcPath)
	if string(got) != manual {
		t.Fatalf("existing manual .zshrc was modified: %q", string(got))
	}

	// Bash
	bashHome := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	bashRes, err := InstallWithOptions(Options{
		ExecPath: "/usr/local/bin/vivapad",
		HomeDir:  bashHome,
		Shell:    "/bin/bash",
	})
	if err != nil || !bashRes.PathConfigured || len(bashRes.UpdatedProfiles) == 0 {
		t.Fatalf("bash InstallWithOptions = (%+v, %v)", bashRes, err)
	}
	wantBash := ".bashrc"
	if runtime.GOOS == "darwin" {
		wantBash = ".bash_profile"
	}
	if filepath.Base(bashRes.UpdatedProfiles[0]) != wantBash {
		t.Fatalf("bash target = %q, want %s", bashRes.UpdatedProfiles[0], wantBash)
	}

	// Fish
	fishHome := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	fishRes, err := InstallWithOptions(Options{
		ExecPath: "/usr/local/bin/vivapad",
		HomeDir:  fishHome,
		Shell:    "/opt/homebrew/bin/fish",
	})
	if err != nil || !fishRes.PathConfigured || len(fishRes.UpdatedProfiles) != 1 {
		t.Fatalf("fish InstallWithOptions = (%+v, %v)", fishRes, err)
	}
	fishRaw, err := os.ReadFile(filepath.Join(fishHome, ".config", "fish", "conf.d", "vivapad.fish"))
	if err != nil || !strings.Contains(string(fishRaw), `fish_add_path -m "$HOME/.local/bin"`) {
		t.Fatalf("unexpected fish conf: %q, %v", string(fishRaw), err)
	}
}

func TestInstallUnixDarwinUsesBackgroundingWrapperScript(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	res, err := InstallWithOptions(Options{
		ExecPath: "/Applications/VivaPad.app/Contents/MacOS/vivapad",
		HomeDir:  home,
		Shell:    "/bin/zsh",
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(res.CommandPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		if info.Mode()&os.ModeSymlink != 0 {
			t.Fatal("darwin launcher must be a wrapper script, not a direct symlink")
		}
		raw, err := os.ReadFile(res.CommandPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "nohup") || !strings.Contains(string(raw), "-w|--wait|") || !strings.Contains(string(raw), "-V|--version") {
			t.Fatalf("unexpected darwin launcher script:\n%s", raw)
		}
	}
}

func TestDarwinLauncherScriptPreservesIOAndDetachesGUI(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake vivapad")
	marker := filepath.Join(dir, "gui-marker")
	fakeScript := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  --version) printf 'vivapad 9.9.9\\n' ;;\n" +
		"  --help) printf 'Usage: vivapad\\n' ;;\n" +
		"  gui) printf '%s' \"$*\" > \"" + marker + ".tmp.$$\" && mv \"" + marker + ".tmp.$$\" \"" + marker + "\"; sleep 1 ;;\n" +
		"  *) cat ;;\n" +
		"esac\n"
	if err := os.WriteFile(fake, []byte(fakeScript), 0755); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(dir, "vp")
	if err := os.WriteFile(launcher, []byte(unixLauncherScript(fake, true)), 0755); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("/bin/sh", launcher, "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "vivapad 9.9.9") {
		t.Fatalf("--version output = %q err=%v", out, err)
	}
	out, err = exec.Command("/bin/sh", launcher, "--help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Usage: vivapad") {
		t.Fatalf("--help output = %q err=%v", out, err)
	}

	cmd := exec.Command("/bin/sh", launcher, "-")
	cmd.Stdin = strings.NewReader("piped-json")
	out, err = cmd.CombinedOutput()
	if err != nil || string(out) != "piped-json" {
		t.Fatalf("piped stdin output = %q err=%v", out, err)
	}

	fileStdin := filepath.Join(dir, "a.json")
	if err := os.WriteFile(fileStdin, []byte("file-json"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(fileStdin)
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("/bin/sh", launcher)
	cmd.Stdin = f
	out, err = cmd.CombinedOutput()
	_ = f.Close()
	if err != nil || string(out) != "file-json" {
		t.Fatalf("redirected stdin output = %q err=%v", out, err)
	}

	// A GUI launch with no terminal/pipe stdin detaches and returns promptly.
	start := time.Now()
	cmd = exec.Command("/bin/sh", launcher, "gui")
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("GUI launch failed: %v %s", err, out)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("GUI launch blocked foreground for %v", elapsed)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if raw, readErr := os.ReadFile(marker); readErr == nil {
			if string(raw) != "gui" {
				t.Fatalf("detached GUI args = %q", raw)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("detached GUI process did not run")
}
