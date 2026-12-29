package remoteproto

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var privateValue = regexp.MustCompile(
	`(?i)([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|(serial( number)?|uuid|host ?name|user ?name|s/n)[:= ])`,
)

// CleanMachine accepts known device kinds and at most 64 printable characters per name.
// It stays here because the phone reads descriptors and must not link the hardware probes.
func CleanMachine(kind, name string) (deviceKind, model string) {
	switch kind {
	case "macbook", "mac-studio", "mac-mini", "imac", "pc-laptop", "pc-tower", "server", "cloud":
	default:
		kind = ""
	}
	if privateValue.MatchString(name) {
		return kind, ""
	}
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(name) {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return kind, ""
		}
		b.WriteRune(r)
		count++
		if count == 64 {
			break
		}
	}
	return kind, strings.TrimSpace(b.String())
}
