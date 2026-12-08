package actor

import (
	"errors"
	"fmt"
	"strings"
)

// ErrValidation reports invalid principal, authority, or ingress identity.
var ErrValidation = errors.New("actor: validation failed")

// ErrPermissionDenied reports that the resolved actor context lacks authority for the requested action.
var ErrPermissionDenied = errors.New("actor: permission denied")

// MaxReferenceBytes caps persisted identifiers and external references at 256 bytes.
const MaxReferenceBytes = 256

func validateReferenceSize(value string, path string) error {
	if len(value) > MaxReferenceBytes {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrValidation, path, MaxReferenceBytes)
	}
	return nil
}

func nestedPath(path string, field string) string {
	trimmedPath := strings.TrimSpace(path)
	trimmedField := strings.TrimSpace(field)
	if trimmedPath == "" {
		return trimmedField
	}
	if trimmedField == "" {
		return trimmedPath
	}
	return trimmedPath + "." + trimmedField
}
