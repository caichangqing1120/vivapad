package fileassociation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func deleteTreeRecursive(root registry.Key, path string) {
	key, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return
	}
	names, _ := key.ReadSubKeyNames(-1)
	_ = key.Close()
	for _, name := range names {
		deleteTreeRecursive(root, path+`\`+name)
	}
	_ = registry.DeleteKey(root, path)
}

func currentUserSID(t *testing.T) *windows.SID {
	t.Helper()
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatalf("GetTokenUser: %v", err)
	}
	return user.User.Sid
}

func denyKeySetValue(t *testing.T, subkey string) {
	t.Helper()
	sid := currentUserSID(t)
	objectName := `CURRENT_USER\` + subkey
	sd, err := windows.GetNamedSecurityInfo(objectName, windows.SE_REGISTRY_KEY, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo(%q): %v", objectName, err)
	}
	origDACL, _, err := sd.DACL()
	if err != nil {
		t.Fatalf("DACL(%q): %v", objectName, err)
	}
	newDACL, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{
		{
			AccessPermissions: windows.KEY_SET_VALUE,
			AccessMode:        windows.DENY_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_USER,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		},
	}, origDACL)
	if err != nil {
		t.Fatalf("ACLFromEntries(%q): %v", objectName, err)
	}
	if err := windows.SetNamedSecurityInfo(objectName, windows.SE_REGISTRY_KEY, windows.DACL_SECURITY_INFORMATION, nil, nil, newDACL, nil); err != nil {
		t.Fatalf("SetNamedSecurityInfo(deny %q): %v", objectName, err)
	}
	t.Cleanup(func() {
		if err := windows.SetNamedSecurityInfo(objectName, windows.SE_REGISTRY_KEY, windows.DACL_SECURITY_INFORMATION, nil, nil, origDACL, nil); err != nil {
			t.Errorf("SetNamedSecurityInfo(restore %q): %v", objectName, err)
		}
	})
}

func TestWriteEntriesIfChangedIsIdempotent(t *testing.T) {
	prefix := fmt.Sprintf(`Software\VivaPadAssociationTest%d`, os.Getpid())
	t.Cleanup(func() { deleteTreeRecursive(registry.CURRENT_USER, prefix) })

	entries := []entry{
		{Path: `Software\Classes\*\shell\VivaPad`, Value: "Edit with VivaPad"},
		{Path: `Software\Classes\*\shell\VivaPad\command`, Value: `"C:\Program Files\VivaPad\vivapad.exe" "%1"`},
	}
	changed, err := writeEntriesIfChanged(registry.CURRENT_USER, prefix, entries)
	if err != nil || !changed {
		t.Fatalf("first writeEntriesIfChanged = (%v, %v), want (true, nil)", changed, err)
	}
	changed, err = writeEntriesIfChanged(registry.CURRENT_USER, prefix, entries)
	if err != nil || changed {
		t.Fatalf("second identical writeEntriesIfChanged = (%v, %v), want (false, nil)", changed, err)
	}

	entries[1].Value = `"D:\Program Files\VivaPad\vivapad.exe" "%1"`
	changed, err = writeEntriesIfChanged(registry.CURRENT_USER, prefix, entries)
	if err != nil || !changed {
		t.Fatalf("updated writeEntriesIfChanged = (%v, %v), want (true, nil)", changed, err)
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, entries[1].Path), registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	got, _, err := key.GetStringValue("")
	if err != nil || got != entries[1].Value {
		t.Fatalf("registered command = %q, err = %v", got, err)
	}
}

func TestCleanupLegacyRemovesBatPollutionAndPreservesOtherApps(t *testing.T) {
	prefix := fmt.Sprintf(`Software\VivaPadAssociationCleanupTest%d`, os.Getpid())
	t.Cleanup(func() { deleteTreeRecursive(registry.CURRENT_USER, prefix) })

	polluted := []entry{
		{Path: `Software\Classes\dev.vivapad.app.text\shell\open\command`, Value: `"D:\VivaPad\vivapad.exe" "%1"`},
		{Path: `Software\Classes\dev.vivapad.app.noext\shell\open\command`, Value: `"D:\VivaPad\vivapad.exe" "%1"`},
		{Path: `Software\Classes\.bat\OpenWithProgids`, Name: "dev.vivapad.app.text"},
		{Path: `Software\Classes\.bat\OpenWithProgids`, Name: "other.app.progid"},
		{Path: `Software\Classes\.ps1\OpenWithProgids`, Name: "dev.vivapad.app.text"},
		{Path: `Software\Classes\.\OpenWithProgids`, Name: "dev.vivapad.app.noext"},
		{Path: `Software\Classes\Applications\vivapad.exe\SupportedTypes`, Name: ".bat"},
		{Path: `Software\Classes\Applications\vivapad.exe\SupportedTypes`, Name: ".txt"},
	}
	if _, err := writeEntriesIfChanged(registry.CURRENT_USER, prefix, polluted); err != nil {
		t.Fatal(err)
	}
	// Windows stores ApplicationAssociationToasts entries as REG_DWORD (0).
	toastPath := joinRegistryPath(prefix, `Software\Microsoft\Windows\CurrentVersion\ApplicationAssociationToasts`)
	toastCreate, _, err := registry.CreateKey(registry.CURRENT_USER, toastPath, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := toastCreate.SetDWordValue("dev.vivapad.app.text_.bat", 0); err != nil {
		_ = toastCreate.Close()
		t.Fatal(err)
	}
	if err := toastCreate.SetDWordValue("other.app_.bat", 0); err != nil {
		_ = toastCreate.Close()
		t.Fatal(err)
	}
	if err := toastCreate.Close(); err != nil {
		t.Fatal(err)
	}

	changed, err := cleanupLegacyAt(registry.CURRENT_USER, prefix)
	if err != nil || !changed {
		t.Fatalf("first cleanupLegacyAt = (%v, %v), want (true, nil)", changed, err)
	}
	changed, err = cleanupLegacyAt(registry.CURRENT_USER, prefix)
	if err != nil || changed {
		t.Fatalf("second cleanupLegacyAt = (%v, %v), want (false, nil)", changed, err)
	}

	// Verify dev.vivapad.app.text was removed from .bat\OpenWithProgids while other.app.progid stayed.
	batKey, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\.bat\OpenWithProgids`), registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer batKey.Close()
	if _, _, err := batKey.GetValue("dev.vivapad.app.text", nil); !errors.Is(err, registry.ErrNotExist) {
		t.Fatalf("dev.vivapad.app.text still exists under .bat\\OpenWithProgids: err=%v", err)
	}
	if _, _, err := batKey.GetValue("other.app.progid", nil); err != nil {
		t.Fatalf("cleanup removed unrelated app value under .bat\\OpenWithProgids: err=%v", err)
	}

	// Verify legacy ProgID tree is deleted.
	if key, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\dev.vivapad.app.text`), registry.QUERY_VALUE); err == nil {
		_ = key.Close()
		t.Fatal("legacy ProgID key dev.vivapad.app.text still exists")
	}

	// Verify .bat was removed from SupportedTypes while .txt remained.
	supKey, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\Applications\vivapad.exe\SupportedTypes`), registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer supKey.Close()
	if _, _, err := supKey.GetValue(".bat", nil); !errors.Is(err, registry.ErrNotExist) {
		t.Fatalf(".bat still exists under SupportedTypes: err=%v", err)
	}
	if _, _, err := supKey.GetValue(".txt", nil); err != nil {
		t.Fatalf(".txt was unexpectedly removed from SupportedTypes: err=%v", err)
	}

	// Verify ApplicationAssociationToasts (REG_DWORD) cleaned only VivaPad's entry.
	toastKey, err := registry.OpenKey(registry.CURRENT_USER, toastPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer toastKey.Close()
	if _, _, err := toastKey.GetIntegerValue("dev.vivapad.app.text_.bat"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatalf("dev.vivapad.app.text_.bat still exists in ApplicationAssociationToasts: err=%v", err)
	}
	if _, _, err := toastKey.GetIntegerValue("other.app_.bat"); err != nil {
		t.Fatalf("cleanup removed unrelated toast value: err=%v", err)
	}
}

func TestDeleteValuesProbesReadOnlyAndContinuesPastACLErrors(t *testing.T) {
	prefix := fmt.Sprintf(`Software\VivaPadAssociationACLTest%d`, os.Getpid())
	// Note: t.Cleanup runs LIFO, so registering deleteTreeRecursive before
	// denyKeySetValue guarantees original DACLs are restored before deletion.
	t.Cleanup(func() { deleteTreeRecursive(registry.CURRENT_USER, prefix) })

	// 1. Key earlier in legacyPollutedExtensions (.txt) without the legacy value:
	//    denying SET_VALUE must NOT fail because deleteValues probes read-only first.
	txtPath := joinRegistryPath(prefix, `Software\Classes\.txt\OpenWithProgids`)
	// 2. Another earlier key (.md) WITH the legacy value and SET_VALUE denied:
	//    must record an error yet continue to clean .bat/.ps1 and trigger notify.
	mdPath := joinRegistryPath(prefix, `Software\Classes\.md\OpenWithProgids`)
	seed := []entry{
		{Path: `Software\Classes\.txt\OpenWithProgids`, Name: "other.txt.progid"},
		{Path: `Software\Classes\.md\OpenWithProgids`, Name: "dev.vivapad.app.text"},
		{Path: `Software\Classes\.bat\OpenWithProgids`, Name: "dev.vivapad.app.text"},
		{Path: `Software\Classes\.ps1\OpenWithProgids`, Name: "dev.vivapad.app.text"},
	}
	if _, err := writeEntriesIfChanged(registry.CURRENT_USER, prefix, seed); err != nil {
		t.Fatal(err)
	}

	// First verify read-only probe produces zero errors on .txt when value is absent.
	denyKeySetValue(t, txtPath)
	txtChanged, txtErr := deleteValues(registry.CURRENT_USER, prefix, []entry{
		{Path: `Software\Classes\.txt\OpenWithProgids`, Name: legacyTextProgID},
	})
	if txtErr != nil || txtChanged {
		t.Fatalf("read-only probe on absent value = (%v, %v), want (false, nil)", txtChanged, txtErr)
	}

	// Now deny SET_VALUE on .md (which DOES hold dev.vivapad.app.text) and run registerAt.
	denyKeySetValue(t, mdPath)
	portableExe := filepath.Join(t.TempDir(), "vivapad.exe")
	notified := 0
	regErr := registerAt(registry.CURRENT_USER, prefix, portableExe, func() error {
		notified++
		return nil
	})
	if regErr == nil {
		t.Fatal("expected aggregated ACL error from protected .md key, got nil")
	}
	if notified != 1 {
		t.Fatalf("notifyShellAssociationsChanged count = %d, want 1 despite earlier ACL error", notified)
	}

	// Verify .bat and .ps1 were still cleaned despite the earlier .md ACL error.
	for _, ext := range []string{".bat", ".ps1"} {
		k, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\`+ext+`\OpenWithProgids`), registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		_, _, valErr := k.GetValue(legacyTextProgID, nil)
		_ = k.Close()
		if !errors.Is(valErr, registry.ErrNotExist) {
			t.Fatalf("%s still contains %s after ACL error on earlier key: err=%v", ext, legacyTextProgID, valErr)
		}
	}
}

func TestUnregisterRemovesExplorerContextAndApplicationKeys(t *testing.T) {
	prefix := fmt.Sprintf(`Software\VivaPadAssociationUnregisterTest%d`, os.Getpid())
	t.Cleanup(func() { deleteTreeRecursive(registry.CURRENT_USER, prefix) })

	exe := `C:\Program Files\VivaPad\vivapad.exe`
	if _, err := writeEntriesIfChanged(registry.CURRENT_USER, prefix, explorerContextEntries(exe)); err != nil {
		t.Fatal(err)
	}
	if _, err := writeEntriesIfChanged(registry.CURRENT_USER, prefix, applicationEntries(exe)); err != nil {
		t.Fatal(err)
	}

	changed, err := unregisterAt(registry.CURRENT_USER, prefix)
	if err != nil || !changed {
		t.Fatalf("first unregisterAt = (%v, %v), want (true, nil)", changed, err)
	}
	changed, err = unregisterAt(registry.CURRENT_USER, prefix)
	if err != nil || changed {
		t.Fatalf("second unregisterAt = (%v, %v), want (false, nil)", changed, err)
	}
	for _, sub := range []string{`Software\Classes\*\shell\VivaPad`, `Software\Classes\Applications\vivapad.exe`} {
		if key, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, sub), registry.QUERY_VALUE); err == nil {
			_ = key.Close()
			t.Fatalf("key %q still exists after Unregister", sub)
		}
	}
}

func TestRegisterShellRegistersPortableExecutableAndCleansLegacy(t *testing.T) {
	prefix := fmt.Sprintf(`Software\VivaPadAssociationRegisterShellTest%d`, os.Getpid())
	t.Cleanup(func() { deleteTreeRecursive(registry.CURRENT_USER, prefix) })

	// Seed legacy .bat OpenWithProgids pollution to confirm RegisterShell cleans it.
	seed := []entry{
		{Path: `Software\Classes\.bat\OpenWithProgids`, Name: legacyTextProgID},
		{Path: `Software\Classes\Applications\vivapad.exe\SupportedTypes`, Name: ".bat"},
	}
	if _, err := writeEntriesIfChanged(registry.CURRENT_USER, prefix, seed); err != nil {
		t.Fatal(err)
	}

	portableExe := filepath.Join(t.TempDir(), "vivapad.exe")
	if err := os.WriteFile(portableExe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if isInstalledExecutable(portableExe) {
		t.Fatal("precondition failed: portable executable unexpectedly detected as installed")
	}

	notified := 0
	if err := registerShellAt(registry.CURRENT_USER, prefix, portableExe, func() error {
		notified++
		return nil
	}); err != nil {
		t.Fatalf("registerShellAt failed: %v", err)
	}
	if notified != 1 {
		t.Fatalf("notify count = %d, want 1", notified)
	}

	// Second identical call should be idempotent and not notify again.
	if err := registerShellAt(registry.CURRENT_USER, prefix, portableExe, func() error {
		notified++
		return nil
	}); err != nil {
		t.Fatalf("second registerShellAt failed: %v", err)
	}
	if notified != 1 {
		t.Fatalf("second registerShellAt notified unexpectedly: count=%d", notified)
	}

	// Explorer context menu command must point to portableExe.
	cmdKey, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\*\shell\VivaPad\command`), registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("missing explorer context menu command: %v", err)
	}
	gotCmd, _, err := cmdKey.GetStringValue("")
	_ = cmdKey.Close()
	if err != nil || gotCmd != `"`+portableExe+`" "%1"` {
		t.Fatalf("context menu command = %q, err=%v", gotCmd, err)
	}

	// SupportedTypes must include .txt and never include blocked extensions like .bat or .ps1.
	supKey, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\Applications\vivapad.exe\SupportedTypes`), registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("missing SupportedTypes key: %v", err)
	}
	defer supKey.Close()
	if _, _, err := supKey.GetValue(".txt", nil); err != nil {
		t.Fatalf("expected .txt in SupportedTypes: %v", err)
	}
	for ext := range blockedExecutableExtensions {
		if _, _, err := supKey.GetValue(ext, nil); !errors.Is(err, registry.ErrNotExist) {
			t.Fatalf("blocked extension %q must not exist in SupportedTypes: err=%v", ext, err)
		}
	}

	// Legacy .bat OpenWithProgids pollution must be removed.
	batKey, err := registry.OpenKey(registry.CURRENT_USER, joinRegistryPath(prefix, `Software\Classes\.bat\OpenWithProgids`), registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	_, _, valErr := batKey.GetValue(legacyTextProgID, nil)
	_ = batKey.Close()
	if !errors.Is(valErr, registry.ErrNotExist) {
		t.Fatalf("legacy %s still present under .bat\\OpenWithProgids: err=%v", legacyTextProgID, valErr)
	}
}
