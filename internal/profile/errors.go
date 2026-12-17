package profile

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound         = errors.New("profile not found")
	ErrArchived         = errors.New("profile archived")
	ErrNameInvalid      = errors.New("profile name invalid")
	ErrNameTaken        = errors.New("profile name taken")
	ErrNameReserved     = errors.New("profile name reserved")
	ErrPermanent        = errors.New("profile is permanent")
	ErrOwnsWork         = errors.New("profile owns work")
	ErrSessionsRunning  = errors.New("profile sessions are running")
	ErrPlanStale        = errors.New("profile plan is stale")
	ErrUnavailable      = errors.New("profile unavailable")
	ErrSessionConflict  = errors.New("profile session conflict")
	ErrApprovalsPending = errors.New("profile approvals are pending")
	ErrInvalidInput     = errors.New("profile input is invalid")
)

// ErrLayerUnresolved reports that the remembered profile's config layer cannot be resolved
// because a lifecycle operation still reserves the profile.
//
// The sentinel lets a caller match the condition without parsing the message, while the
// typed error keeps the operation that reserves the profile.
var ErrLayerUnresolved = errors.New("profile config layer unresolved")

// UnresolvedLayerError reports that the remembered profile's config layer cannot be
// resolved because a lifecycle operation still reserves the profile.
//
// The message names the operation, its kind and its status, so the operator knows which
// operation to retry instead of guessing from a generic failure.
type UnresolvedLayerError struct {
	ProfileName     string
	OperationID     string
	OperationKind   string
	OperationStatus string
	OperationError  string
}

func (e *UnresolvedLayerError) Error() string {
	if e == nil {
		return ErrLayerUnresolved.Error()
	}
	suffix := ""
	if e.OperationError != "" {
		suffix = ": " + e.OperationError
	}
	return fmt.Sprintf(
		"profile %q config layer is unresolved: lifecycle operation %s (%s) is %s%s",
		e.ProfileName,
		e.OperationID,
		e.OperationKind,
		e.OperationStatus,
		suffix,
	)
}

// Unwrap exposes the sentinel so errors.Is matches the condition itself.
func (e *UnresolvedLayerError) Unwrap() error {
	return ErrLayerUnresolved
}

type Error struct {
	Code    string
	Message string
	Action  string
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return "profile error"
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func domainError(code, message, action string, cause error) error {
	return &Error{Code: code, Message: message, Action: action, Cause: cause}
}
