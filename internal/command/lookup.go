package command

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// MaxCommandNameBytes bounds the bare command name accepted by host invocation.
const MaxCommandNameBytes = 106

var commandNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,105}$`)

// ErrInvalidName reports a bare command name outside the accepted grammar.
var ErrInvalidName = errors.New("command: invalid command name")

// ValidateName enforces the bare command-name grammar shared by the HTTP route,
// the session resolver, and the composer syntax.
func ValidateName(name string) error {
	if !commandNamePattern.MatchString(name) || len(name) > MaxCommandNameBytes {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	return nil
}

// NormalizeName strips one leading slash so route parameters and canonical
// tokens resolve through the same lookup.
func NormalizeName(name string) string {
	return strings.TrimPrefix(strings.TrimSpace(name), "/")
}

// Lookup resolves a bare name or canonical token to the visible descriptor.
// Builtins shadow agent names, so the returned descriptor is authoritative.
func (c Catalog) Lookup(name string) (Descriptor, bool) {
	token := slashToken(NormalizeName(name))
	for _, descriptor := range c.Commands {
		if descriptor.CanonicalToken == token {
			return descriptor, true
		}
	}
	return Descriptor{}, false
}

// IsWithheld reports a name the catalog knows but omits from its visible rows:
// the reserved run builtin or an unavailable skill. It lets command admission
// refuse the name as non-agent work instead of guessing it was never advertised.
func (c Catalog) IsWithheld(name string) bool {
	_, withheld := c.unavailable[slashToken(NormalizeName(name))]
	return withheld
}

// ReservedBuiltin reports the daemon-owned descriptor for a name, including a
// reserved builtin that the catalog hides because it has no availability reason.
func ReservedBuiltin(name string) (BuiltinSpec, bool) {
	normalized := NormalizeName(name)
	for _, builtin := range DefaultBuiltins() {
		if Slug(builtin.Name) == normalized {
			return builtin, true
		}
	}
	return BuiltinSpec{}, false
}
