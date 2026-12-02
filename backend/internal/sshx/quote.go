package sshx

import "strings"

// Quote returns s as one POSIX shell word in single quotes. A single quote
// becomes '\”. The result is safe in sh -c for any input except NUL.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
