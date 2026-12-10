package actor

import (
	"fmt"
	"strings"
)

// Validate reports whether the actor identity contains a supported kind and non-empty reference.
func (a Identity) Validate(path string) error {
	if err := a.Kind.Validate(nestedPath(path, "kind")); err != nil {
		return err
	}
	if strings.TrimSpace(a.Ref) == "" {
		return fmt.Errorf("%w: %s is required", ErrValidation, nestedPath(path, "ref"))
	}
	return validateReferenceSize(a.Ref, nestedPath(path, "ref"))
}

// IsZero reports whether the actor identity is empty.
func (a Identity) IsZero() bool {
	return a.Kind.Normalize() == "" && strings.TrimSpace(a.Ref) == ""
}

// Validate reports whether the read-side actor reference is canonical.
func (a Ref) Validate(path string) error {
	return Identity(a).Validate(path)
}

// IsZero reports whether the read-side actor reference is empty.
func (a Ref) IsZero() bool {
	return Identity(a).IsZero()
}

// Validate reports whether the origin contains a supported kind and non-empty reference.
func (o Origin) Validate(path string) error {
	if err := o.Kind.Validate(nestedPath(path, "kind")); err != nil {
		return err
	}
	if strings.TrimSpace(o.Ref) == "" {
		return fmt.Errorf("%w: %s is required", ErrValidation, nestedPath(path, "ref"))
	}
	return validateReferenceSize(o.Ref, nestedPath(path, "ref"))
}

// Validate reports whether the authority flags are internally consistent.
func (a Authority) Validate(path string) error {
	if !a.Write && (a.CreateGlobal || a.CreateWorkspace) {
		return fmt.Errorf("%w: %s create permissions require write permission", ErrValidation, path)
	}
	return nil
}

// Validate reports whether caller ownership is canonical for the actor kind.
func (s CallerScope) Validate(actor Identity) error {
	if err := s.validateUserProfile(actor); err != nil {
		return err
	}
	sessionID := strings.TrimSpace(s.SessionID)
	workspaceID := strings.TrimSpace(s.WorkspaceID)
	if sessionID != s.SessionID {
		return fmt.Errorf("%w: scope.session_id must be canonical", ErrValidation)
	}
	if workspaceID != s.WorkspaceID {
		return fmt.Errorf("%w: scope.workspace_id must be canonical", ErrValidation)
	}
	if err := validateReferenceSize(sessionID, "scope.session_id"); err != nil {
		return err
	}
	if err := validateReferenceSize(workspaceID, "scope.workspace_id"); err != nil {
		return err
	}

	switch actor.Kind.Normalize() {
	case KindAgentSession:
		if s.Operator {
			return fmt.Errorf("%w: scope.operator is not allowed for agent_session", ErrValidation)
		}
		if sessionID == "" {
			return fmt.Errorf("%w: scope.session_id is required for agent_session", ErrValidation)
		}
		if sessionID != strings.TrimSpace(actor.Ref) {
			return fmt.Errorf("%w: scope.session_id must match actor.ref", ErrValidation)
		}
		if workspaceID == "" && s.UserProfileID == "" {
			return fmt.Errorf("%w: scope.workspace_id is required for agent_session", ErrValidation)
		}
	case KindHuman:
		if !s.Operator {
			return fmt.Errorf("%w: scope.operator is required for human", ErrValidation)
		}
		if sessionID != "" {
			return fmt.Errorf("%w: scope.session_id is not allowed for human", ErrValidation)
		}
	default:
		if s.Operator {
			return fmt.Errorf("%w: scope.operator is reserved for human", ErrValidation)
		}
		if sessionID != "" {
			return fmt.Errorf("%w: scope.session_id is reserved for agent_session", ErrValidation)
		}
	}
	return nil
}

func (s CallerScope) validateUserProfile(actor Identity) error {
	if s.UserProfileID != "" {
		if actor.Kind.Normalize() != KindAgentSession || s.WorkspaceID != "" ||
			strings.TrimSpace(s.UserProfileID) != s.UserProfileID {
			return fmt.Errorf(
				"%w: User actor requires an agent session, a canonical profile and no workspace",
				ErrValidation,
			)
		}
		if err := validateReferenceSize(s.UserProfileID, "scope.user_profile_id"); err != nil {
			return err
		}
	}
	return nil
}

// Validate reports whether the actor context contains a valid principal, origin, and authority envelope.
func (a Context) Validate() error {
	if err := a.Actor.Validate("actor"); err != nil {
		return err
	}
	if err := a.Origin.Validate("origin"); err != nil {
		return err
	}
	if err := validateActorOriginPair(a.Actor, a.Origin); err != nil {
		return err
	}
	if err := a.Authority.Validate("authority"); err != nil {
		return err
	}
	if err := a.Scope.Validate(a.Actor); err != nil {
		return err
	}
	if a.ReadScope != (ReadScope{}) {
		if err := a.ReadScope.Validate(); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrValidation, nestedPath("actor", "read_scope"), err)
		}
	}
	return nil
}
