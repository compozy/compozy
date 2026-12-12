// Package a2ui implements the host side of A2UI 1.0 for Compozy surfaces:
// the closed `compozy/ui/v1` catalog, wire validation, the durable fold that
// produces one transcript part per surface, and action validation.
//
// The package is pure: it never touches the store, the network, or the
// filesystem beyond its embedded catalog and the official A2UI schemas it
// ships for conformance validation.
package a2ui

import (
	"errors"
	"fmt"
	"strings"
)

// SurfaceEventType is the durable session event a surface message lands as.
const SurfaceEventType = "session.surface"

// PartType is the transcript data-part a projected surface renders from.
const PartType = "data-compozy-surface"

// SurfaceRefEventType is the parent-side durable reference to a hosted
// subagent's surface. It carries no surface content, only the child identity.
const SurfaceRefEventType = "session.surface_ref"

// PartTypeRef is the transcript data-part a hosted subagent surface reference
// renders from.
const PartTypeRef = "data-compozy-surface-ref"

// CatalogID is the only catalog a Compozy surface may reference.
const CatalogID = "compozy/ui/v1"

// ProtocolVersion is the only wire protocol version the host accepts.
const ProtocolVersion = "1.0"

// Reason is a closed, documented failure class surfaced to the agent.
type Reason string

const (
	// ReasonInvalidMessage reports a malformed envelope, wrong order, or a missing required field.
	ReasonInvalidMessage Reason = "a2ui_invalid_message"
	// ReasonUnknownCatalog reports a catalogId other than compozy/ui/v1.
	ReasonUnknownCatalog Reason = "a2ui_unknown_catalog"
	// ReasonUnknownComponent reports a component type outside the catalog.
	ReasonUnknownComponent Reason = "a2ui_unknown_component"
	// ReasonUnknownProperty reports a property outside the component schema.
	ReasonUnknownProperty Reason = "a2ui_unknown_property"
	// ReasonInvalidValue reports a wrong type, enum, range, shape, or a dangling child reference.
	ReasonInvalidValue Reason = "a2ui_invalid_value"
	// ReasonUnknownAction reports an action name outside the surface action registry.
	ReasonUnknownAction Reason = "a2ui_unknown_action"
	// ReasonBudgetExceeded reports a component, byte, depth, surface, or context budget.
	ReasonBudgetExceeded Reason = "a2ui_budget_exceeded"
	// ReasonUnsupportedFeature reports a v1 exclusion such as @checks, @call, media, or function actions.
	ReasonUnsupportedFeature Reason = "a2ui_unsupported_feature"
	// ReasonIntegrityError reports a createSurface for a live surface, or an event ID collision.
	ReasonIntegrityError Reason = "a2ui_integrity_error"
	// ReasonStaleRevision reports an action against an older surface revision.
	ReasonStaleRevision Reason = "a2ui_stale_revision"
)

// Sentinel errors let callers test a failure class without parsing text.
var (
	ErrInvalidMessage     = errors.New("a2ui: invalid message")
	ErrUnknownCatalog     = errors.New("a2ui: unknown catalog")
	ErrUnknownComponent   = errors.New("a2ui: unknown component")
	ErrUnknownProperty    = errors.New("a2ui: unknown property")
	ErrInvalidValue       = errors.New("a2ui: invalid value")
	ErrUnknownAction      = errors.New("a2ui: unknown action")
	ErrBudgetExceeded     = errors.New("a2ui: budget exceeded")
	ErrUnsupportedFeature = errors.New("a2ui: unsupported feature")
	ErrIntegrity          = errors.New("a2ui: integrity error")
	ErrStaleRevision      = errors.New("a2ui: stale revision")
)

var reasonSentinels = map[Reason]error{
	ReasonInvalidMessage:     ErrInvalidMessage,
	ReasonUnknownCatalog:     ErrUnknownCatalog,
	ReasonUnknownComponent:   ErrUnknownComponent,
	ReasonUnknownProperty:    ErrUnknownProperty,
	ReasonInvalidValue:       ErrInvalidValue,
	ReasonUnknownAction:      ErrUnknownAction,
	ReasonBudgetExceeded:     ErrBudgetExceeded,
	ReasonUnsupportedFeature: ErrUnsupportedFeature,
	ReasonIntegrityError:     ErrIntegrity,
	ReasonStaleRevision:      ErrStaleRevision,
}

// Error is a named failure with a JSON Pointer-ish path the agent can fix.
type Error struct {
	Reason Reason
	Path   string
	Detail string
}

// Error renders the reason, path, and detail on one line.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	path := strings.TrimSpace(e.Path)
	detail := strings.TrimSpace(e.Detail)
	switch {
	case path == "" && detail == "":
		return string(e.Reason)
	case detail == "":
		return string(e.Reason) + " at " + path
	case path == "":
		return string(e.Reason) + ": " + detail
	default:
		return string(e.Reason) + " at " + path + ": " + detail
	}
}

// Unwrap exposes the class sentinel so errors.Is works.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return reasonSentinels[e.Reason]
}

// Is matches both the same named reason and the class sentinel.
func (e *Error) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if other, ok := target.(*Error); ok {
		return e.Reason == other.Reason
	}
	return errors.Is(e.Unwrap(), target)
}

// Errorf builds a named failure.
func Errorf(reason Reason, path, format string, args ...any) *Error {
	return &Error{Reason: reason, Path: path, Detail: fmt.Sprintf(format, args...)}
}

// ReasonOf reports the named reason carried by err, when it has one.
func ReasonOf(err error) (Reason, bool) {
	named, ok := errors.AsType[*Error](err)
	if ok {
		return named.Reason, true
	}
	return "", false
}

// NewReasonError wraps a lower-level cause in a named failure without losing it.
func NewReasonError(reason Reason, path string, cause error) *ErrorDetail {
	return &ErrorDetail{
		Named: Errorf(reason, path, "%s", cause.Error()),
		Cause: cause,
	}
}

// ErrorDetail keeps the originating cause alongside a named failure.
type ErrorDetail struct {
	Named *Error
	Cause error
}

// Error renders the named failure.
func (e *ErrorDetail) Error() string { return e.Named.Error() }

// Unwrap exposes both the cause and the class sentinel.
func (e *ErrorDetail) Unwrap() []error { return []error{e.Cause, e.Named} }
