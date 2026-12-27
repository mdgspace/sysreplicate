package util

import "strings"

// ShellQuote wraps s in single quotes for a generated shell script, so the
// shell reads it as one word and runs nothing inside it.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
