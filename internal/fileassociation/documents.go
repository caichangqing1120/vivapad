package fileassociation

import (
	"fmt"
	"strings"
)

const (
	appID                 = "dev.vivapad.app"
	capabilitiesKey       = `Software\` + appID + `\Capabilities`
	DefaultDocumentIconID = 100
)

// DocumentIcon describes one Windows icon resource. IDs are stable because
// Windows saves the icon location in the registered file types.
type DocumentIcon struct {
	ID         int
	Label      string
	Color      uint32
	Extensions string
}

var DocumentIcons = []DocumentIcon{
	{DefaultDocumentIconID, "FILE", 0x556477, "conf cfg properties"},
	{101, "TXT", 0x526378, "txt"},
	{102, "MD", 0x7250a2, "md markdown"},
	{103, "YAML", 0xb34455, "yaml yml"},
	{104, "JSON", 0x926015, "json json5 jsonc"},
	{105, "XML", 0xc44f23, "xml"},
	{106, "TOML", 0x865143, "toml"},
	{107, "CSV", 0x267458, "csv"},
	{108, "TSV", 0x356d51, "tsv"},
	{109, "INI", 0x477080, "ini"},
	{110, "LOG", 0x435486, "log"},
	{111, "ENV", 0x806419, "env"},
	{112, "SQL", 0x1b7586, "sql"},
	{113, "HTML", 0xac492d, "html htm"},
	{114, "CSS", 0x395aa9, "css"},
	{115, "SCSS", 0xa34171, "scss"},
	{116, "JS", 0x8d6718, "js mjs cjs"},
	{117, "TS", 0x2265a5, "ts"},
	{118, "JSX", 0x2b7e88, "jsx"},
	{119, "TSX", 0x315b99, "tsx"},
	{120, "GO", 0x157387, "go"},
	{121, "PY", 0x346a9c, "py"},
	{122, "SH", 0x357350, "sh"},
	{123, "C", 0x4d6391, "c h"},
	{124, "C++", 0x375089, "cpp cxx cc hpp"},
	{125, "C#", 0x705092, "cs"},
	{126, "JAVA", 0xa3452c, "java"},
	{127, "RUST", 0x8c4f36, "rs"},
	{128, "PHP", 0x656495, "php"},
	{129, "RB", 0xa84350, "rb"},
	{130, "SWFT", 0xbf4f2b, "swift"},
	{131, "KT", 0x7553a9, "kt kts"},
}

func documentEntries(program string) []entry {
	entries := []entry{
		{Path: `Software\RegisteredApplications`, Name: appID, Value: capabilitiesKey},
		{Path: capabilitiesKey, Name: "ApplicationName", Value: "VivaPad"},
		{Path: capabilitiesKey, Name: "ApplicationDescription", Value: "VivaPad text editor"},
		{Path: capabilitiesKey, Name: "ApplicationIcon", Value: fmt.Sprintf(`"%s",0`, program)},
	}
	for _, icon := range DocumentIcons {
		progID := documentProgID(icon)
		path := `Software\Classes\` + progID
		entries = append(entries,
			entry{Path: path, Value: icon.Label + " document"},
			entry{Path: path + `\DefaultIcon`, Value: fmt.Sprintf(`"%s",-%d`, program, icon.ID)},
			entry{Path: path + `\shell\open\command`, Value: `"` + program + `" "%1"`},
		)
		for _, ext := range strings.Fields(icon.Extensions) {
			entries = append(entries, entry{
				Path:  capabilitiesKey + `\FileAssociations`,
				Name:  "." + ext,
				Value: progID,
			})
		}
	}
	return entries
}

func documentProgID(icon DocumentIcon) string {
	return fmt.Sprintf("%s.document.%d", appID, icon.ID)
}

func documentKeyTrees() []string {
	paths := []string{capabilitiesKey + `\FileAssociations`, capabilitiesKey}
	for _, icon := range DocumentIcons {
		path := `Software\Classes\` + documentProgID(icon)
		paths = append(paths, path+`\DefaultIcon`, path+`\shell\open\command`, path+`\shell\open`, path+`\shell`, path)
	}
	return paths
}
