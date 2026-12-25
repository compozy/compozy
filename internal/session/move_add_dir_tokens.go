package session

import (
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// moveAdditionalDirTokenPrefix marks a portable extra workspace grant. The value
// after the prefix is the source directory's base name; the target resolves it
// against its own registered additional dirs. It is never an absolute path, so a
// policy carrying tokens passes the preflight "no absolute paths" guard.
const moveAdditionalDirTokenPrefix = "add-dir:"

func moveAdditionalDirToken(base string) string {
	return moveAdditionalDirTokenPrefix + base
}

func parseMoveAdditionalDirToken(path string) (string, bool) {
	base, ok := strings.CutPrefix(path, moveAdditionalDirTokenPrefix)
	return base, ok && base != ""
}

// MovePolicyHasAdditionalDirTokens reports whether a portable move policy carries
// add-dir tokens. A coordinator uses this to gate the move on a target that
// advertises the token-resolution capability.
func MovePolicyHasAdditionalDirTokens(policy store.SessionPermissionPolicy) bool {
	return slices.ContainsFunc(policy.WorkspacePaths, func(path string) bool {
		_, ok := parseMoveAdditionalDirToken(path)
		return ok
	})
}
