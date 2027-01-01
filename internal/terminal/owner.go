package terminal

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrSessionScope reports that a session does not belong to the workspace and profile of a terminal.
var ErrSessionScope = errors.New("terminal session is outside the workspace or profile")

// SessionHomeResolver returns the topmost parent of a session. It wraps ErrSessionScope when the
// session is unknown in the workspace and profile. It returns a home together with an error when it
// verified the session but could not read a parent.
type SessionHomeResolver func(ctx context.Context, workspaceID, profileID, sessionID string) (string, error)

// WithSessionHomeResolver sets the lineage reader that names the owner session of a terminal.
func WithSessionHomeResolver(resolver SessionHomeResolver) Option {
	return func(service *Service) error {
		if resolver == nil {
			return errors.New("terminal: session home resolver is required")
		}
		service.sessionHome = resolver
		return nil
	}
}

// BelongsTo matches the opener across turns without exposing a remote sender key.
func (o *Owner) BelongsTo(actor Actor) bool {
	if o == nil {
		return false
	}
	if o.OpenedBy == ActorKindRemoteAgent || actor.Kind == ActorKindRemoteAgent {
		return o.OpenedBy == actor.Kind && o.senderKey != "" && o.senderKey == actor.SenderKey
	}
	return actor.SessionID != "" && o.SessionID == actor.SessionID
}

// openOwner names the session behind an open. Only an operator can name a session, so only that
// value needs a check.
func (m *Service) openOwner(ctx context.Context, request OpenRequest) (*Owner, error) {
	sessionID := strings.TrimSpace(request.SessionID)
	if request.Actor.Kind != ActorKindHuman || sessionID == "" {
		return m.agentOwner(ctx, request.WS, request.Actor), nil
	}
	if m.sessionHome == nil {
		return nil, fmt.Errorf("terminal: check session %q: %w", sessionID, ErrServiceUnavailable)
	}
	home, err := m.sessionHome(ctx, request.WS, request.Actor.ProfileID, sessionID)
	switch {
	case errors.Is(err, ErrSessionScope):
		return nil, &Error{
			Code:    ErrorCodeProfileSessionConflict,
			Message: "session_id names a session outside this workspace or profile", Err: err,
		}
	case err != nil && home == "":
		return nil, fmt.Errorf("terminal: check session %q: %w", sessionID, errors.Join(ErrServiceUnavailable, err))
	case err != nil:
		m.logger.Warn("terminal: resolve home session", "session_id", sessionID, "error", err)
		home = sessionID
	}
	return &Owner{SessionID: sessionID, HomeSessionID: home, OpenedBy: ActorKindHuman}, nil
}

// agentOwner trusts the session of an agent, because the runtime bound it. A failed lineage read
// falls back to that session.
func (m *Service) agentOwner(ctx context.Context, workspaceID string, actor Actor) *Owner {
	if actor.Kind == ActorKindRemoteAgent {
		return &Owner{OpenedBy: actor.Kind, Remote: new(actor.RemoteOwnerValue()), senderKey: actor.SenderKey}
	}
	if actor.Kind != ActorKindAgent {
		return nil
	}
	owner := &Owner{SessionID: actor.SessionID, HomeSessionID: actor.SessionID, OpenedBy: ActorKindAgent}
	if m.sessionHome == nil {
		return owner
	}
	source := actor.RunScope(workspaceID)
	home, err := m.sessionHome(ctx, source.WorkspaceID, source.ProfileID, actor.SessionID)
	if err != nil {
		m.logger.Warn("terminal: resolve home session", "session_id", actor.SessionID, "error", err)
		return owner
	}
	owner.HomeSessionID = home
	return owner
}

type Destination struct {
	WorkspaceID string
	ProfileID   string
}

// TerminalDestination rejects ambiguous IDs before any caller selects a handle.
func (m *Service) TerminalDestination(id ID) (Destination, bool) {
	if dst, ok := m.liveDestination(id); ok || m.records == nil || id == "" {
		return dst, ok
	}
	rows, err := m.records.ListEndedTerminalRecords(
		context.Background(),
		RecordScope{ID: id, IncludeActive: true, AllWorkspaces: true, AllProfiles: true},
	)
	if err != nil || len(rows) != 1 {
		return Destination{}, false
	}
	return Destination{WorkspaceID: rows[0].WorkspaceID, ProfileID: rows[0].ProfileID}, true
}
func (m *Service) liveDestination(id ID) (Destination, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var owner Destination
	found := false
	for key := range m.terminals {
		if key.id != id {
			continue
		}
		if found {
			return Destination{}, false
		}
		owner, found = Destination{WorkspaceID: key.workspaceID, ProfileID: key.profileID}, true
	}
	return owner, found
}
