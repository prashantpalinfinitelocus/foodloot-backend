package domain

import "strings"

// LogSafe strips CR and LF from a value before it is written to a log line, so request data (a path, an ID, an error
// message that echoes input) cannot forge extra log lines (CWE-117). It changes nothing else.
func LogSafe(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	return strings.ReplaceAll(s, "\r", "")
}
