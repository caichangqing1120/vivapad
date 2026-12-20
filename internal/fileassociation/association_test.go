package fileassociation

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRegistrationNeverWritesOpenWithProgidsOrHijacksDefaults(t *testing.T) {
	exe := `C:\Program Files\VivaPad\vivapad.exe`
	all := append(explorerContextEntries(exe), applicationEntries(exe)...)
	all = append(all, documentEntries(exe)...)
	if len(all) < 20 {
		t.Fatalf("expected explorer context and supported types entries, got %d", len(all))
	}
	for _, e := range all {
		lowerPath := strings.ToLower(e.Path)
		if strings.Contains(lowerPath, `openwithprogids`) {
			t.Fatalf("runtime registration must not pollute OpenWithProgids: %+v", e)
		}
		if e.Name == "" && strings.HasPrefix(lowerPath, `software\classes\.`) {
			t.Fatalf("runtime registration must not overwrite default association for %q", e.Path)
		}
	}
}

func TestDocumentIconsSeparateCommonFormatsAndCoverSupportedTypes(t *testing.T) {
	entries := documentEntries(`C:\Program Files\VivaPad\vivapad.exe`)
	associations := map[string]string{}
	for _, item := range entries {
		if item.Path != capabilitiesKey+`\FileAssociations` {
			continue
		}
		if _, exists := associations[item.Name]; exists || isBlockedExtension(item.Name) {
			t.Fatalf("duplicate or disallowed file association: %s", item.Name)
		}
		associations[item.Name] = item.Value
	}
	for _, ext := range safeSupportedExtensions()[1:] {
		if _, exists := associations[ext]; !exists {
			t.Errorf("%s has no document association", ext)
		}
	}
	seen := map[string]string{}
	for _, ext := range []string{".txt", ".md", ".yaml", ".json", ".xml", ".ini", ".csv", ".tsv", ".sql", ".log", ".html", ".js", ".ts", ".go", ".py"} {
		progID := associations[ext]
		if previous := seen[progID]; progID == "" || previous != "" {
			t.Errorf("%q needs its own icon group, got %q also used by %q", ext, progID, previous)
		}
		seen[progID] = ext
	}
	if associations[".conf"] == "" || associations[".conf"] != associations[".cfg"] {
		t.Fatal("less common configuration files should share the generic document icon")
	}
}

func TestApplicationEntriesExcludeExecutableScripts(t *testing.T) {
	exe := `C:\Program Files\VivaPad\vivapad.exe`
	entries := applicationEntries(exe)
	if entries[0].Path != `Software\Classes\Applications\vivapad.exe` || entries[0].Name != "FriendlyAppName" {
		t.Fatalf("unexpected FriendlyAppName entry: %+v", entries[0])
	}
	if entries[1].Path != `Software\Classes\Applications\vivapad.exe\shell\open\command` || entries[1].Value != `"`+exe+`" "%1"` {
		t.Fatalf("unexpected open command entry: %+v", entries[1])
	}
	if entries[2].Path != `Software\Classes\Applications\vivapad.exe\DefaultIcon` || entries[2].Value != `"`+exe+`",0` {
		t.Fatalf("unexpected default icon entry: %+v", entries[2])
	}
	seenDot := false
	for _, e := range entries[3:] {
		if e.Name == "." {
			seenDot = true
		}
		for _, forbidden := range []string{".bat", ".cmd", ".ps1", ".vbs", ".exe", ".com", ".msi", ".reg"} {
			if strings.EqualFold(e.Name, forbidden) {
				t.Fatalf("executable/script extension %q must not be registered: %+v", forbidden, e)
			}
		}
	}
	if !seenDot {
		t.Fatal("expected extensionless '.' candidate under Applications\\vivapad.exe\\SupportedTypes")
	}
}

func TestExplorerContextEntries(t *testing.T) {
	exe := `C:\Program Files\VivaPad\vivapad.exe`
	ctx := explorerContextEntries(exe)
	if len(ctx) != 3 || ctx[0].Value != "Edit with VivaPad" || ctx[2].Value != `"`+exe+`" "%1"` {
		t.Fatalf("explorerContextEntries = %+v", ctx)
	}
}

func TestLegacyCleanupCoversBatPs1AndLegacyProgIDs(t *testing.T) {
	values := legacyCleanupValues()
	want := map[string]bool{
		`Software\Classes\.bat\OpenWithProgids|dev.vivapad.app.text`:                                       false,
		`Software\Classes\.ps1\OpenWithProgids|dev.vivapad.app.text`:                                       false,
		`Software\Classes\.\OpenWithProgids|dev.vivapad.app.noext`:                                         false,
		`Software\Microsoft\Windows\CurrentVersion\ApplicationAssociationToasts|dev.vivapad.app.text_.bat`: false,
		`Software\Microsoft\Windows\CurrentVersion\ApplicationAssociationToasts|dev.vivapad.app.noext_.`:   false,
		`Software\Classes\Applications\vivapad.exe\SupportedTypes|.bat`:                                    false,
		`Software\Classes\Applications\vivapad.exe\SupportedTypes|.ps1`:                                    false,
	}
	for _, v := range values {
		key := v.Path + "|" + v.Name
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for k, found := range want {
		if !found {
			t.Errorf("legacyCleanupValues missing %q", k)
		}
	}
}

func TestIsInstalledExecutableDetectsUninstaller(t *testing.T) {
	portableDir := t.TempDir()
	portableExe := filepath.Join(portableDir, "vivapad.exe")
	if err := os.WriteFile(portableExe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if isInstalledExecutable(portableExe) {
		t.Fatal("portable directory without Uninstall.exe must not be treated as installed")
	}

	installedDir := t.TempDir()
	installedExe := filepath.Join(installedDir, "vivapad.exe")
	uninstaller := filepath.Join(installedDir, "Uninstall.exe")
	if err := os.WriteFile(installedExe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uninstaller, []byte("uninst"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isInstalledExecutable(installedExe) {
		t.Fatal("directory containing Uninstall.exe should be treated as installed")
	}
}

func TestBlockedExecutableExtensionsExhaustive(t *testing.T) {
	if len(blockedExecutableExtensions) < 20 {
		t.Fatalf("expected at least 20 blocked executable extensions, got %d", len(blockedExecutableExtensions))
	}
	entries := applicationEntries(`C:\Users\demo\scoop\apps\vivapad\current\vivapad.exe`)
	for _, e := range entries[3:] {
		if isBlockedExtension(e.Name) {
			t.Fatalf("blocked extension %q leaked into applicationEntries", e.Name)
		}
	}
}

func TestNonWindowsShellRegistrationIsNoOp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("real HKCU registration is covered by isolated registry prefix tests on Windows")
	}
	if err := RegisterShell(); err != nil {
		t.Fatalf("RegisterShell() on %s = %v, want nil", runtime.GOOS, err)
	}
	if err := Unregister(); err != nil {
		t.Fatalf("Unregister() on %s = %v, want nil", runtime.GOOS, err)
	}
}

func TestDirectoryContextMenuEntriesAndUnregister(t *testing.T) {
	exe := `C:\Program Files\VivaPad\vivapad.exe`
	entries := directoryContextEntries(exe)
	if len(entries) != 6 {
		t.Fatalf("directoryContextEntries len = %d, want 6", len(entries))
	}
	foundDir, foundBg := false, false
	for _, e := range entries {
		if e.Path == `Software\Classes\Directory\shell\VivaPad\command` && e.Value == `"`+exe+`" "%1"` {
			foundDir = true
		}
		if e.Path == `Software\Classes\Directory\Background\shell\VivaPad\command` && e.Value == `"`+exe+`" "%V"` {
			foundBg = true
		}
	}
	if !foundDir || !foundBg {
		t.Fatalf("directory/background commands missing: dir=%v bg=%v entries=%+v", foundDir, foundBg, entries)
	}
	keys := unregisterKeyTrees()
	for _, want := range []string{
		`Software\Classes\Directory\shell\VivaPad\command`,
		`Software\Classes\Directory\shell\VivaPad`,
		`Software\Classes\Directory\Background\shell\VivaPad\command`,
		`Software\Classes\Directory\Background\shell\VivaPad`,
	} {
		if !slices.Contains(keys, want) {
			t.Errorf("unregisterKeyTrees missing %q", want)
		}
	}
}
