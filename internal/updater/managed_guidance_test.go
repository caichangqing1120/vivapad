package updater

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vivaui/viva/update"
)

func TestManagedUpgradeCommandSurvivesWrapping(t *testing.T) {
	for _, info := range []ManagedInfo{
		{Managed: true, Manager: "Homebrew", Command: "brew upgrade --cask vivapad"},
		{Managed: true, Manager: "Scoop", Command: "scoop update vivapad"},
		{Managed: true, Manager: "Winget", Command: "winget upgrade --id caichangqing1120.VivaPad --exact"},
		{Managed: true, Manager: "dpkg", Command: debManualUpgradeCommand},
	} {
		err := fmt.Errorf("check: %w", formatManagedExternallyError(info, update.ErrManagedExternally))
		if !errors.Is(err, update.ErrManagedExternally) || ManagedUpgradeCommand(err) != info.Command {
			t.Fatalf("%v, command %q", err, ManagedUpgradeCommand(err))
		}
	}
}

func TestLinuxDEBUpgradeGuidance(t *testing.T) {
	installedOnly := "vivapad:\n  Installed: 1.0\n  Candidate: 1.0\n  Version table:\n *** 1.0 100\n        100 /var/lib/dpkg/status\n"
	repository := "vivapad:\n  Installed: 1.0\n  Candidate: 2.0\n  Version table:\n     2.0 500\n        500 https://example.invalid stable/main amd64 Packages\n *** 1.0 100\n        100 /var/lib/dpkg/status\n"
	for _, test := range []struct {
		policy string
		repo   bool
	}{{installedOnly, false}, {repository, true}, {"", false}, {strings.ReplaceAll(repository, "Candidate: 2.0", "Candidate: 1.0"), false}} {
		got := linuxDEBManaged(test.policy)
		if !got.Managed {
			t.Fatal("dpkg ownership must still prevent self-overwrite")
		}
		if test.repo {
			if got.Command != "sudo apt update && sudo apt install --only-upgrade vivapad" {
				t.Fatal(got)
			}
		} else {
			if !strings.Contains(got.Command, "sudo apt install ./vivapad_*.deb") || strings.Contains(got.Command, "apt upgrade") {
				t.Fatal(got)
			}
		}
	}
}
