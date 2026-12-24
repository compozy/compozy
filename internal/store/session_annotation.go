package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var (
	ErrSessionAnnotationInvalid  = errors.New("store: invalid session annotation")
	ErrSessionAnnotationConflict = errors.New("store: session annotation conflict")
)

// SessionAnnotationKindLead marks the session that coordinates an extension-owned group.
const SessionAnnotationKindLead = "lead"

// The outcomes that a lead can show after its group ends. Finished means that the group reported no outcome.
const (
	SessionAnnotationOutcomeDelivered = "delivered"
	SessionAnnotationOutcomePartly    = "partly"
	SessionAnnotationOutcomeCancelled = "cancelled" //nolint:misspell // Wire and stored value.
	SessionAnnotationOutcomeFinished  = "finished"
)

// SessionAnnotation identifies one extension-owned session group and member.
type SessionAnnotation struct {
	Namespace string
	Key       string
	Kind      string
	Name      string
	Fold      bool
	Outcome   string // Empty while the group runs. Only a lead has an outcome.
	Left      int    // Open items that the group left for the operator. Only a lead has them.
}

// Subordinate reports whether an extension group's lead coordinates this session.
func (a *SessionAnnotation) Subordinate() bool {
	return a != nil && a.Kind != SessionAnnotationKindLead
}

func (a *SessionAnnotation) Validate() error {
	if a == nil {
		return nil
	}
	if strings.TrimSpace(a.Namespace) == "" ||
		!validAnnotationText(a.Key, 64) || !validAnnotationText(a.Kind, 32) || !validAnnotationText(a.Name, 64) {
		return ErrSessionAnnotationInvalid
	}
	if a.Subordinate() && (a.Outcome != "" || a.Left != 0) {
		return fmt.Errorf("%w: outcome and left are valid only on kind %q",
			ErrSessionAnnotationInvalid, SessionAnnotationKindLead)
	}
	if a.Left < 0 {
		return fmt.Errorf("%w: left must not be negative", ErrSessionAnnotationInvalid)
	}
	switch a.Outcome {
	case "", SessionAnnotationOutcomeDelivered, SessionAnnotationOutcomePartly,
		SessionAnnotationOutcomeCancelled, SessionAnnotationOutcomeFinished:
		return nil
	default:
		return fmt.Errorf("%w: outcome must be %s, %s, %s or %s", ErrSessionAnnotationInvalid,
			SessionAnnotationOutcomeDelivered, SessionAnnotationOutcomePartly,
			SessionAnnotationOutcomeCancelled, SessionAnnotationOutcomeFinished)
	}
}

func validAnnotationText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

// SessionAnnotationUpdate compares an owner and key in the target's workspace and profile.
type SessionAnnotationUpdate struct {
	SessionID   string
	WorkspaceID string
	ProfileID   string
	Namespace   string
	ExpectedKey string             // Empty means the session must be unannotated.
	Annotation  *SessionAnnotation // Nil clears the annotation.
}

func (u SessionAnnotationUpdate) Validate() error {
	if strings.TrimSpace(u.SessionID) == "" || strings.TrimSpace(u.ProfileID) == "" ||
		strings.TrimSpace(u.Namespace) == "" {
		return fmt.Errorf("%w: session id, profile id, and namespace are required", ErrSessionAnnotationInvalid)
	}
	if u.Annotation != nil && u.Annotation.Namespace != u.Namespace {
		return fmt.Errorf("%w: annotation namespace must match the owner", ErrSessionAnnotationInvalid)
	}
	return u.Annotation.Validate()
}

// SessionAnnotationEntry retains the owner scope of a batched annotation read.
type SessionAnnotationEntry struct {
	WorkspaceID string
	ProfileID   string
	Annotation  SessionAnnotation
}

type SessionAnnotationReader interface {
	SessionAnnotationsByIDs(context.Context, []string) (map[string]SessionAnnotationEntry, error)
}

// SessionAnnotationFilter matches exact, case-sensitive annotation fields.
type SessionAnnotationFilter struct {
	Namespace string `json:"namespace,omitempty"`
	Key       string `json:"key,omitempty"`
}

func (f *SessionAnnotationFilter) Matches(a *SessionAnnotation) bool {
	return f == nil || *f == (SessionAnnotationFilter{}) || a != nil &&
		(f.Namespace == "" || a.Namespace == f.Namespace) && (f.Key == "" || a.Key == f.Key)
}
