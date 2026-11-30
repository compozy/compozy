package remoteproto

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxNameBytes bounds device and computer display names.
const MaxNameBytes = 128

// NormalizeName trims a device or computer display name and reports whether it is acceptable.
func NormalizeName(value string) (string, bool) {
	name := strings.TrimSpace(value)
	if name == "" || len(name) > MaxNameBytes || !utf8.ValidString(name) ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return "", false
	}
	return name, true
}
