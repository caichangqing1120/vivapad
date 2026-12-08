package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"vivapad/internal/cliinstall"
	"vivapad/internal/fileassociation"
)

func TestParseLaunchPlanFlagsAndLineTargets(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "main.go")
	if err := os.WriteFile(realFile, []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	colonFile := filepath.Join(dir, "file:with:colon")

	plan := parseLaunchPlan([]string{"--json", realFile + ":3:12"}, fileExistsOnDisk)
	if !plan.formatJSON || len(plan.targets) != 1 || plan.targets[0].path != realFile || plan.targets[0].line != 3 || plan.targets[0].col != 12 {
		t.Fatalf("unexpected plan for file:line:col: %+v", plan)
	}

	litPlan := parseLaunchPlan([]string{colonFile}, func(p string) bool { return p == colonFile })
	if len(litPlan.targets) != 1 || litPlan.targets[0].path != colonFile || litPlan.targets[0].line != 0 {
		t.Fatalf("literal file with colon was wrongly split: %+v", litPlan)
	}

	winPlan := parseLaunchPlan([]string{`C:\work\main.go:12:4`}, func(string) bool { return false })
	if len(winPlan.targets) != 1 || winPlan.targets[0].path != `C:\work\main.go` || winPlan.targets[0].line != 12 || winPlan.targets[0].col != 4 {
		t.Fatalf("Windows drive path target was wrongly parsed: %+v", winPlan)
	}

	diffPlan := parseLaunchPlan([]string{"--diff", "a.txt", "b.txt"}, func(string) bool { return true })
	if !diffPlan.diff || len(diffPlan.targets) != 2 {
		t.Fatalf("diff plan unexpected: %+v", diffPlan)
	}
}

func TestApplyLaunchPlanPipedJSONAndDiff(t *testing.T) {
	// Piped JSON stdin
	state, driver := startDriver(t)
	piped, trunc, err := readPipedStdin(strings.NewReader(`{"hello":"world","n":1}`), 1024)
	if err != nil || trunc {
		t.Fatalf("readPipedStdin = (%t, %v)", trunc, err)
	}
	state.applyLaunchPlan(launchPlan{formatJSON: true, readStdin: true}, piped, false)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	got := state.space.Current().Editor.String()
	if !strings.Contains(got, "\n") || !strings.Contains(got, `"hello": "world"`) {
		t.Fatalf("piped --json did not format stdin: %q", got)
	}

	// --diff auto-split
	state2, driver2 := startDriver(t)
	d1 := state2.space.Current()
	d1.Editor.Insert("left\n")
	d2 := state2.space.NewDocument()
	d2.Editor.Insert("right\n")
	state2.applyLaunchPlan(launchPlan{diff: true, targets: []launchTarget{{path: "a.txt"}, {path: "b.txt"}}}, "", false)
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state2.splitEnabled || state2.comparison == nil {
		t.Fatalf("--diff did not enable split comparison: split=%t comp=%v", state2.splitEnabled, state2.comparison)
	}
}

func TestFormatCLIInstallNotice(t *testing.T) {
	home := filepath.Join(t.TempDir(), "user")
	zhUpdated := formatCLIInstallNotice(cliinstall.Result{
		CommandPath:     filepath.Join(home, ".local", "bin", "vp"),
		PathConfigured:  true,
		UpdatedProfiles: []string{filepath.Join(home, ".zshrc")},
	}, true, home)
	if !strings.Contains(zhUpdated, "~/.zshrc") || !strings.Contains(zhUpdated, "自动写入") {
		t.Fatalf("unexpected zh updated notice: %q", zhUpdated)
	}

	winUpdated := formatCLIInstallNotice(cliinstall.Result{
		CommandPath:     `C:\Users\demo\AppData\Local\VivaPad\bin\vp.cmd`,
		PathConfigured:  true,
		UpdatedProfiles: []string{`HKCU\Environment\Path`},
	}, true, home)
	if !strings.Contains(winUpdated, "自动加入用户 PATH") {
		t.Fatalf("unexpected Windows notice: %q", winUpdated)
	}

	enReady := formatCLIInstallNotice(cliinstall.Result{
		CommandPath:   "/usr/local/bin/vp",
		AlreadyInPath: true,
	}, false, home)
	if !strings.Contains(enReady, "PATH ready") {
		t.Fatalf("unexpected en ready notice: %q", enReady)
	}

	zhErr := formatCLIInstallNotice(cliinstall.Result{
		CommandPath: "/tmp/vp",
		ConfigError: "permission denied",
	}, true, home)
	if !strings.Contains(zhErr, "permission denied") || !strings.Contains(zhErr, "手动") {
		t.Fatalf("unexpected error fallback notice: %q", zhErr)
	}
}

func TestCLIShellRegistrationFlags(t *testing.T) {
	regPlan := parseLaunchPlan([]string{"--register-shell"}, func(string) bool { return false })
	if !regPlan.registerShell || regPlan.unregisterShell || len(regPlan.targets) != 0 {
		t.Fatalf("unexpected --register-shell plan: %+v", regPlan)
	}

	unregPlan := parseLaunchPlan([]string{"--unregister-shell"}, func(string) bool { return false })
	if !unregPlan.unregisterShell || unregPlan.registerShell || len(unregPlan.targets) != 0 {
		t.Fatalf("unexpected --unregister-shell plan: %+v", unregPlan)
	}

	litPlan := parseLaunchPlan([]string{"--", "--register-shell"}, func(string) bool { return false })
	if litPlan.registerShell || len(litPlan.targets) != 1 || litPlan.targets[0].path != "--register-shell" {
		t.Fatalf("literal filename after -- was wrongly parsed as flag: %+v", litPlan)
	}

	var regCalls, unregCalls int
	handled, err := runShellRegistrationCommand(regPlan, func() error {
		regCalls++
		return nil
	}, func() error {
		unregCalls++
		return nil
	})
	if !handled || err != nil || regCalls != 1 || unregCalls != 0 {
		t.Fatalf("register command = (%t, %v), reg=%d unreg=%d", handled, err, regCalls, unregCalls)
	}

	wantErr := errors.New("registry denied")
	handled, err = runShellRegistrationCommand(unregPlan, func() error {
		regCalls++
		return nil
	}, func() error {
		unregCalls++
		return wantErr
	})
	if !handled || !errors.Is(err, wantErr) || regCalls != 1 || unregCalls != 1 {
		t.Fatalf("unregister command = (%t, %v), reg=%d unreg=%d", handled, err, regCalls, unregCalls)
	}

	bothPlan := parseLaunchPlan([]string{"--register-shell", "--unregister-shell"}, func(string) bool { return false })
	if handled, err := runShellRegistrationCommand(bothPlan, nil, nil); !handled || err == nil {
		t.Fatalf("conflicting shell flags = (%t, %v), want handled error", handled, err)
	}

	normalPlan := parseLaunchPlan([]string{"notes.txt"}, func(string) bool { return false })
	if handled, err := runShellRegistrationCommand(normalPlan, nil, nil); handled || err != nil {
		t.Fatalf("normal launch plan = (%t, %v), want (false, nil)", handled, err)
	}

	if runtime.GOOS != "windows" {
		if handled, err := runShellRegistrationCommand(regPlan, fileassociation.RegisterShell, fileassociation.Unregister); !handled || err != nil {
			t.Fatalf("non-Windows --register-shell = (%t, %v), want (true, nil)", handled, err)
		}
		if handled, err := runShellRegistrationCommand(unregPlan, fileassociation.RegisterShell, fileassociation.Unregister); !handled || err != nil {
			t.Fatalf("non-Windows --unregister-shell = (%t, %v), want (true, nil)", handled, err)
		}
	}
}

func TestLaunchUsageIncludesShellFlags(t *testing.T) {
	if !strings.Contains(launchUsage, "--register-shell") || !strings.Contains(launchUsage, "--unregister-shell") {
		t.Fatalf("launchUsage missing shell registration flags:\n%s", launchUsage)
	}
}
