package main

import (
	"bytes"
	"testing"

	"github.com/vivaui/viva/tools/winpkg"
)

func TestInstallerRegistersIconsAfterLegacyAssociationsAndUnregistersBeforeDeleting(t *testing.T) {
	generated, err := (winpkg.Script{
		Name: "VivaPad", Version: "1.1.7", ID: "dev.vivapad.app", Arch: "amd64",
		Executable: "vivapad.exe", Program: "vivapad.exe", Output: "setup.exe",
		FileTypes: []winpkg.FileType{{Name: "Text", Extensions: []string{"txt"}}},
	}).Generate()
	if err != nil {
		t.Fatal(err)
	}
	script, err := addShellRegistration(generated)
	if err != nil {
		t.Fatal(err)
	}
	register := bytes.Index(script, []byte(`--register-shell`))
	legacy := bytes.Index(script, []byte(`\FileAssociations" ".txt"`))
	unregister := bytes.Index(script, []byte(`--unregister-shell`))
	uninstallSection := bytes.Index(script, []byte(`Section "Uninstall"`))
	remove := bytes.Index(script[uninstallSection:], []byte(`  Delete "$INSTDIR\${APP_EXE}"`))
	if legacy < 0 || register < legacy || unregister < uninstallSection || remove < 0 || uninstallSection+remove < unregister {
		t.Fatalf("legacy=%d register=%d uninstall=%d unregister=%d remove=%d", legacy, register, uninstallSection, unregister, remove)
	}
}
