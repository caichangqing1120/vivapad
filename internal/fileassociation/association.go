package fileassociation

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	legacyTextProgID  = "dev.vivapad.app.text"
	legacyNoExtProgID = "dev.vivapad.app.noext"
)

// safeSupportedExtensions lists non-executable plain-text and source extensions
// advertised under Applications\vivapad.exe\SupportedTypes so VivaPad appears as
// an optional "Open With" candidate without writing per-extension OpenWithProgids.
// Windows executable and script extensions (such as .bat, .cmd, .ps1) are
// intentionally excluded.
func safeSupportedExtensions() []string {
	extensions := []string{"."}
	for _, icon := range DocumentIcons {
		for _, ext := range strings.Fields(icon.Extensions) {
			extensions = append(extensions, "."+ext)
		}
	}
	return extensions
}

// legacyPollutedExtensions lists every extension to which earlier VivaPad
// versions wrote dev.vivapad.app.text under HKCU\Software\Classes\<ext>\OpenWithProgids.
// Register cleans these entries up automatically so affected users' broken
// associations (notably .bat -> batfile) recover on upgrade.
var legacyPollutedExtensions = []string{
	".txt", ".md", ".markdown", ".json", ".json5", ".jsonc",
	".yaml", ".yml", ".xml", ".csv", ".tsv", ".log",
	".ini", ".toml", ".conf", ".cfg", ".env",
	".go", ".py", ".js", ".ts", ".jsx", ".tsx",
	".html", ".css", ".scss", ".sql", ".sh", ".bat", ".ps1",
}

var legacyBlockedSupportedTypes = []string{".bat", ".ps1"}

var blockedExecutableExtensions = map[string]struct{}{
	".bat":  {},
	".cmd":  {},
	".com":  {},
	".cpl":  {},
	".exe":  {},
	".hta":  {},
	".lnk":  {},
	".msc":  {},
	".msi":  {},
	".msp":  {},
	".pif":  {},
	".ps1":  {},
	".psd1": {},
	".psm1": {},
	".reg":  {},
	".scr":  {},
	".vbe":  {},
	".vbs":  {},
	".wsf":  {},
	".wsh":  {},
}

type entry struct {
	Path  string
	Name  string
	Value string
}

func isBlockedExtension(ext string) bool {
	_, blocked := blockedExecutableExtensions[strings.ToLower(strings.TrimSpace(ext))]
	return blocked
}

// isInstalledExecutable reports whether program appears to be an NSIS-installed
// VivaPad binary (having an uninstaller alongside it) rather than a portable zip,
// temporary build, or `go run` binary that should not write persistent Windows
// Explorer context-menu entries.
func isInstalledExecutable(program string) bool {
	if strings.TrimSpace(program) == "" {
		return false
	}
	dir := filepath.Dir(program)
	for _, name := range []string{"Uninstall.exe", "uninstall.exe"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func explorerContextEntries(program string) []entry {
	return []entry{
		{Path: `Software\Classes\*\shell\VivaPad`, Value: "Edit with VivaPad"},
		{Path: `Software\Classes\*\shell\VivaPad`, Name: "Icon", Value: program + ",0"},
		{Path: `Software\Classes\*\shell\VivaPad\command`, Value: `"` + program + `" "%1"`},
	}
}

// directoryContextEntries registers Explorer folder and folder-background context
// menu entries so a directory can be opened directly as a VivaPad workspace.
func directoryContextEntries(program string) []entry {
	return []entry{
		{Path: `Software\Classes\Directory\shell\VivaPad`, Value: "Open Folder with VivaPad"},
		{Path: `Software\Classes\Directory\shell\VivaPad`, Name: "Icon", Value: program + ",0"},
		{Path: `Software\Classes\Directory\shell\VivaPad\command`, Value: `"` + program + `" "%1"`},
		{Path: `Software\Classes\Directory\Background\shell\VivaPad`, Value: "Open Folder with VivaPad"},
		{Path: `Software\Classes\Directory\Background\shell\VivaPad`, Name: "Icon", Value: program + ",0"},
		{Path: `Software\Classes\Directory\Background\shell\VivaPad\command`, Value: `"` + program + `" "%V"`},
	}
}

// applicationEntries registers VivaPad under Applications\vivapad.exe so it is
// discoverable in Windows "Open With" without writing per-extension
// OpenWithProgids. Writing OpenWithProgids at runtime for extensions backed by
// HKLM legacy ProgIDs without a UserChoice (such as .bat -> batfile) causes
// Windows 10/11 to resolve the extension to Unknown / OpenWith.exe and breaks
// double-click execution, and duplicates the installer's own Capabilities ProgIDs.
func applicationEntries(program string) []entry {
	extensions := safeSupportedExtensions()
	entries := make([]entry, 0, 3+len(extensions))
	entries = append(entries,
		entry{Path: `Software\Classes\Applications\vivapad.exe`, Name: "FriendlyAppName", Value: "VivaPad"},
		entry{Path: `Software\Classes\Applications\vivapad.exe\shell\open\command`, Value: `"` + program + `" "%1"`},
		entry{Path: `Software\Classes\Applications\vivapad.exe\DefaultIcon`, Value: `"` + program + `",0`},
	)
	for _, ext := range extensions {
		if isBlockedExtension(ext) {
			continue
		}
		entries = append(entries, entry{
			Path: `Software\Classes\Applications\vivapad.exe\SupportedTypes`,
			Name: ext,
		})
	}
	return entries
}

func legacyCleanupValues() []entry {
	values := make([]entry, 0, len(legacyPollutedExtensions)*2+2+len(legacyBlockedSupportedTypes))
	for _, ext := range legacyPollutedExtensions {
		values = append(values,
			entry{Path: `Software\Classes\` + ext + `\OpenWithProgids`, Name: legacyTextProgID},
			entry{Path: `Software\Microsoft\Windows\CurrentVersion\ApplicationAssociationToasts`, Name: legacyTextProgID + "_" + ext},
		)
	}
	values = append(values,
		entry{Path: `Software\Classes\.\OpenWithProgids`, Name: legacyNoExtProgID},
		entry{Path: `Software\Microsoft\Windows\CurrentVersion\ApplicationAssociationToasts`, Name: legacyNoExtProgID + "_."},
	)
	for _, ext := range legacyBlockedSupportedTypes {
		values = append(values, entry{
			Path: `Software\Classes\Applications\vivapad.exe\SupportedTypes`,
			Name: ext,
		})
	}
	return values
}

func legacyCleanupKeyTrees() []string {
	return []string{
		`Software\Classes\` + legacyTextProgID + `\shell\open\command`,
		`Software\Classes\` + legacyTextProgID + `\shell\open`,
		`Software\Classes\` + legacyTextProgID + `\shell`,
		`Software\Classes\` + legacyTextProgID,
		`Software\Classes\` + legacyNoExtProgID + `\shell\open\command`,
		`Software\Classes\` + legacyNoExtProgID + `\shell\open`,
		`Software\Classes\` + legacyNoExtProgID + `\shell`,
		`Software\Classes\` + legacyNoExtProgID,
	}
}

func unregisterKeyTrees() []string {
	return []string{
		`Software\Classes\*\shell\VivaPad\command`,
		`Software\Classes\*\shell\VivaPad`,
		`Software\Classes\Directory\Background\shell\VivaPad\command`,
		`Software\Classes\Directory\Background\shell\VivaPad`,
		`Software\Classes\Directory\shell\VivaPad\command`,
		`Software\Classes\Directory\shell\VivaPad`,
		`Software\Classes\Applications\vivapad.exe\SupportedTypes`,
		`Software\Classes\Applications\vivapad.exe\shell\open\command`,
		`Software\Classes\Applications\vivapad.exe\shell\open`,
		`Software\Classes\Applications\vivapad.exe\shell`,
		`Software\Classes\Applications\vivapad.exe\DefaultIcon`,
		`Software\Classes\Applications\vivapad.exe`,
	}
}
