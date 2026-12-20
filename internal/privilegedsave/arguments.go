package privilegedsave

import "strings"

// quoteWindowsArgument renders one argument for a command line parsed by
// CommandLineToArgvW / the MSVC CRT, following the documented backslash and
// quote rules. ShellExecuteExW takes an executable and a parameter string
// separately, so only the parameters need this escaping; no shell is involved.
func quoteWindowsArgument(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\n\v\"") {
		return value
	}
	var builder strings.Builder
	builder.Grow(len(value) + 2)
	builder.WriteByte('"')
	backslashes := 0
	for _, character := range value {
		switch character {
		case '\\':
			backslashes++
		case '"':
			// Backslashes before a quote are literal; the quote itself is escaped
			// with a preceding backslash.
			builder.WriteString(strings.Repeat(`\`, backslashes*2+1))
			builder.WriteRune(character)
			backslashes = 0
		default:
			if backslashes != 0 {
				builder.WriteString(strings.Repeat(`\`, backslashes))
				backslashes = 0
			}
			builder.WriteRune(character)
		}
	}
	// Trailing backslashes would escape the closing quote, so double them.
	if backslashes != 0 {
		builder.WriteString(strings.Repeat(`\`, backslashes*2))
	}
	builder.WriteByte('"')
	return builder.String()
}
