package settings

import (
	"errors"
	"fmt"
)

// ErrValidation marks malformed settings requests or payloads.
var ErrValidation = errors.New("settings: validation")

// ErrNotFound marks missing settings sections, collections, or items.
var ErrNotFound = errors.New("settings: not found")

// ErrConflict marks conflicting settings scope or target combinations.
var ErrConflict = errors.New("settings: conflict")

// ErrForbidden marks settings operations rejected by policy.
var ErrForbidden = errors.New("settings: forbidden")

// ErrNativeAppsForbidden identifies a desktop change from a caller without local operator access.
var ErrNativeAppsForbidden = fmt.Errorf("%w: only the local operator can change desktop app settings", ErrForbidden)

// ErrUnprocessable marks settings requests whose selected resource exists but
// cannot be processed because its backing state is invalid.
var ErrUnprocessable = errors.New("settings: unprocessable")

// ErrUnavailable marks a required settings dependency that is not configured.
var ErrUnavailable = errors.New("settings: unavailable")

// StaleRevisionError reports an optimistic concurrency rejection when a settings section
// changed since the caller last read it.
type StaleRevisionError struct {
	Section          SectionName
	ExpectedRevision string
	CurrentRevision  string
}

func (e *StaleRevisionError) Error() string {
	if e == nil {
		return "settings: stale revision"
	}
	return fmt.Sprintf("settings: section %q changed since last read", e.Section)
}

func (e *StaleRevisionError) Unwrap() error {
	return ErrConflict
}

func validationError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrValidation, err)
}

func notFoundError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrNotFound, err)
}

func conflictError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrConflict, err)
}

func unprocessableError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrUnprocessable, err)
}

func unavailableError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}
