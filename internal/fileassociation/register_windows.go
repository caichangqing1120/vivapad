package fileassociation

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func Register() error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	return registerAt(registry.CURRENT_USER, "", program, notifyShellAssociationsChanged)
}

// RegisterShell explicitly registers VivaPad's Explorer context menu and
// Applications\vivapad.exe SupportedTypes in HKCU for the current executable
// without requiring an NSIS uninstaller alongside it (e.g. Scoop or
// install.ps1 installs). It never writes per-extension OpenWithProgids,
// excludes all blocked executable/script extensions, and cleans up legacy
// pollution.
func RegisterShell() error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	return registerShellAt(registry.CURRENT_USER, "", program, notifyShellAssociationsChanged)
}

func registerAt(root registry.Key, prefix, program string, notify func() error) error {
	return registerAtMode(root, prefix, program, false, notify)
}

func registerShellAt(root registry.Key, prefix, program string, notify func() error) error {
	if strings.TrimSpace(program) == "" {
		return errors.New("empty executable path")
	}
	return registerAtMode(root, prefix, program, true, notify)
}

func registerAtMode(root registry.Key, prefix, program string, force bool, notify func() error) error {
	var errs []error
	changed, err := cleanupLegacyAt(root, prefix)
	if err != nil {
		errs = append(errs, err)
	}
	if force || isInstalledExecutable(program) {
		ctxChanged, err := writeEntriesIfChanged(root, prefix, explorerContextEntries(program))
		if err != nil {
			errs = append(errs, err)
		}
		dirChanged, err := writeEntriesIfChanged(root, prefix, directoryContextEntries(program))
		if err != nil {
			errs = append(errs, err)
		}
		appChanged, err := writeEntriesIfChanged(root, prefix, applicationEntries(program))
		if err != nil {
			errs = append(errs, err)
		}
		changed = changed || ctxChanged || dirChanged || appChanged
		if hasDocumentIcons() {
			docChanged, err := writeEntriesIfChanged(root, prefix, documentEntries(program))
			if err != nil {
				errs = append(errs, err)
			}
			changed = changed || docChanged
		}
	}
	if changed && notify != nil {
		if err := notify(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Unregister removes VivaPad's runtime Explorer context-menu, Applications
// registration, and any legacy polluted OpenWithProgids entries from HKCU.
func Unregister() error {
	return unregisterWithNotify(registry.CURRENT_USER, "", notifyShellAssociationsChanged)
}

func unregisterWithNotify(root registry.Key, prefix string, notify func() error) error {
	changed, err := unregisterAt(root, prefix)
	var errs []error
	if err != nil {
		errs = append(errs, err)
	}
	if changed && notify != nil {
		if notifyErr := notify(); notifyErr != nil {
			errs = append(errs, notifyErr)
		}
	}
	return errors.Join(errs...)
}

func unregisterAt(root registry.Key, prefix string) (bool, error) {
	legacyChanged, legacyErr := cleanupLegacyAt(root, prefix)
	registered, valueErr := deleteValues(root, prefix, []entry{{Path: `Software\RegisteredApplications`, Name: appID}})
	removed, removeErr := deleteKeyTrees(root, prefix, append(unregisterKeyTrees(), documentKeyTrees()...))
	return legacyChanged || registered || removed, errors.Join(legacyErr, valueErr, removeErr)
}

func hasDocumentIcons() bool {
	const groupIcon = 14
	find := windows.NewLazySystemDLL("kernel32.dll").NewProc("FindResourceW")
	resource, _, _ := find.Call(0, DefaultDocumentIconID, groupIcon)
	return resource != 0
}

func notifyShellAssociationsChanged() error {
	windowShell := windows.NewLazySystemDLL("shell32.dll")
	changeNotify := windowShell.NewProc("SHChangeNotify")
	if err := changeNotify.Find(); err != nil {
		return err
	}
	changeNotify.Call(0x08000000, 0, 0, 0)
	return nil
}

func joinRegistryPath(prefix, path string) string {
	if prefix == "" {
		return path
	}
	return prefix + `\` + path
}

func writeEntriesIfChanged(root registry.Key, prefix string, entries []entry) (bool, error) {
	changed := false
	var errs []error
	for _, item := range entries {
		fullPath := joinRegistryPath(prefix, item.Path)
		if key, err := registry.OpenKey(root, fullPath, registry.QUERY_VALUE); err == nil {
			existing, _, valErr := key.GetStringValue(item.Name)
			_ = key.Close()
			if valErr == nil && existing == item.Value {
				continue
			}
		}
		key, _, err := registry.CreateKey(root, fullPath, registry.SET_VALUE)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		setErr := key.SetStringValue(item.Name, item.Value)
		closeErr := key.Close()
		if setErr != nil {
			errs = append(errs, setErr)
			continue
		}
		if closeErr != nil {
			errs = append(errs, closeErr)
		}
		changed = true
	}
	return changed, errors.Join(errs...)
}

func cleanupLegacyAt(root registry.Key, prefix string) (bool, error) {
	valsChanged, valsErr := deleteValues(root, prefix, legacyCleanupValues())
	keysChanged, keysErr := deleteKeyTrees(root, prefix, legacyCleanupKeyTrees())
	return valsChanged || keysChanged, errors.Join(valsErr, keysErr)
}

func deleteValues(root registry.Key, prefix string, values []entry) (bool, error) {
	changed := false
	var errs []error
	for _, item := range values {
		fullPath := joinRegistryPath(prefix, item.Path)
		readKey, err := registry.OpenKey(root, fullPath, registry.QUERY_VALUE)
		if err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		_, _, valErr := readKey.GetValue(item.Name, nil)
		_ = readKey.Close()
		if errors.Is(valErr, registry.ErrNotExist) {
			continue
		}
		if valErr != nil && !errors.Is(valErr, registry.ErrShortBuffer) {
			errs = append(errs, valErr)
			continue
		}

		writeKey, err := registry.OpenKey(root, fullPath, registry.SET_VALUE)
		if err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		delErr := writeKey.DeleteValue(item.Name)
		closeErr := writeKey.Close()
		if delErr != nil {
			if !errors.Is(delErr, registry.ErrNotExist) {
				errs = append(errs, delErr)
			}
			continue
		}
		if closeErr != nil {
			errs = append(errs, closeErr)
		}
		changed = true
	}
	return changed, errors.Join(errs...)
}

func deleteKeyTrees(root registry.Key, prefix string, keys []string) (bool, error) {
	changed := false
	var errs []error
	for _, path := range keys {
		fullPath := joinRegistryPath(prefix, path)
		key, err := registry.OpenKey(root, fullPath, registry.QUERY_VALUE)
		if err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		stat, statErr := key.Stat()
		_ = key.Close()
		if statErr != nil {
			errs = append(errs, statErr)
			continue
		}
		if stat.SubKeyCount > 0 {
			continue
		}
		if err := registry.DeleteKey(root, fullPath); err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		changed = true
	}
	return changed, errors.Join(errs...)
}
