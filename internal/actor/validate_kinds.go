package actor

import (
	"fmt"
	"strings"
)

// Normalize returns the normalized representation of the actor kind.
func (k Kind) Normalize() Kind {
	return Kind(strings.ToLower(strings.TrimSpace(string(k))))
}

// Validate reports whether the actor kind is supported.
func (k Kind) Validate(path string) error {
	switch k.Normalize() {
	case KindHuman,
		KindAgentSession,
		KindAutomation,
		KindExtension,
		KindDaemon:
		return nil
	case "":
		return fmt.Errorf("%w: %s is required", ErrValidation, path)
	default:
		return fmt.Errorf("%w: %s has unsupported value %q", ErrValidation, path, k)
	}
}

// Normalize returns the normalized representation of the origin kind.
func (k OriginKind) Normalize() OriginKind {
	return OriginKind(strings.ToLower(strings.TrimSpace(string(k))))
}

// Validate reports whether the origin kind is supported.
func (k OriginKind) Validate(path string) error {
	switch k.Normalize() {
	case OriginKindCLI,
		OriginKindWeb,
		OriginKindUDS,
		OriginKindHTTP,
		OriginKindAutomation,
		OriginKindExtension,
		OriginKindAgentSession,
		OriginKindDaemon:
		return nil
	case "":
		return fmt.Errorf("%w: %s is required", ErrValidation, path)
	default:
		return fmt.Errorf("%w: %s has unsupported value %q", ErrValidation, path, k)
	}
}
