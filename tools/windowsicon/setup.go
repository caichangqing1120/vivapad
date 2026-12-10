package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/vivaui/viva/tools/manifest"
	"github.com/vivaui/viva/tools/winpkg"
)

func buildSetup(app *manifest.Manifest, program, output string, ico []byte) error {
	makensis, err := winpkg.Find()
	if err != nil {
		return err
	}
	scratch, err := os.MkdirTemp("", "vivapad-nsis-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)

	icon := filepath.Join(scratch, "icon.ico")
	if err := os.WriteFile(icon, ico, 0o600); err != nil {
		return err
	}
	program, err = filepath.Abs(program)
	if err != nil {
		return err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	minimumWindows, err := winpkg.ProgramWindows(program)
	if err != nil {
		return err
	}
	var legacyTypes []winpkg.FileType
	for _, kind := range app.App.FileTypes {
		legacyTypes = append(legacyTypes, winpkg.FileType{Name: kind.Name, Extensions: kind.Extensions})
	}
	draft := output + ".viva-tmp"
	defer os.Remove(draft)
	script, err := (winpkg.Script{
		Name: app.App.Name, Version: app.App.Version, Publisher: app.Windows.Publisher, URL: app.Windows.URL,
		ID: app.App.ID, Scope: app.Windows.InstallScope(), Executable: "vivapad.exe", Program: program,
		Icon: icon, Output: draft, Arch: "amd64", URLSchemes: app.App.URLSchemes,
		FileTypes: legacyTypes, Windows: minimumWindows,
	}).Generate()
	if err != nil {
		return err
	}
	script, err = addShellRegistration(script)
	if err != nil {
		return err
	}
	source := filepath.Join(scratch, "installer.nsi")
	if err := os.WriteFile(source, script, 0o600); err != nil {
		return err
	}
	command := exec.Command(makensis, "-INPUTCHARSET", "UTF8", "-NOCD", "-V2", source)
	command.Dir = scratch
	command.Env = append(os.Environ(), "SOURCE_DATE_EPOCH=315532800")
	if log, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("makensis: %w\n%s", err, log)
	}
	return os.Rename(draft, output)
}

// The Viva installer retains its legacy file types so existing Windows default
// choices keep opening VivaPad. Install and uninstall also run the same shell
// registration commands used by ZIP-based installs.
func addShellRegistration(script []byte) ([]byte, error) {
	install := []byte("  SectionGetSize ${SecMain} $0\n")
	uninstall := []byte("  Call un.EnsureClosed\n")
	if bytes.Count(script, install) != 1 || bytes.Count(script, uninstall) != 1 {
		return nil, fmt.Errorf("Viva NSIS template is missing the shell registration insertion points")
	}
	script = bytes.Replace(script, install, append([]byte(`  ClearErrors
  ExecWait '"$INSTDIR\${APP_EXE}" --register-shell' $0
  ${If} ${Errors}
  ${OrIf} $0 != 0
    DetailPrint "VivaPad could not register Windows file icons."
    SetErrorLevel 1
    Abort
  ${EndIf}
`), install...), 1)
	script = bytes.Replace(script, uninstall, append(uninstall, []byte(`  ExecWait '"$INSTDIR\${APP_EXE}" --unregister-shell'
`)...), 1)
	return script, nil
}
