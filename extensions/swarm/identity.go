package swarm

import (
	"context"
	"database/sql"
	"errors"
)

const (
	callerHuman    = "human"
	stopActorHuman = "human"
)

const (
	roleLead           = "lead"
	roleMember         = "member"
	roleHelper         = "helper"
	roleOperator       = "operator"
	roleNonparticipant = "nonparticipant"
	roleReader         = "reader"
	callerSession      = "agent_session"
	stateStarting      = "starting"
	stateOpen          = "open"
	statePaused        = "paused"
	stateFinished      = "finished"
	stateReadOnly      = "read_only"
	stateLive          = "live"
	stateAdding        = "adding"
	stateRetiring      = "retiring"
	stateRetired       = "retired"
	stateAddFailed     = "add_failed"
)

func explicitStop(actor string) bool {
	return actor == stopActorHuman || actor == callerSession
}

type actor struct {
	role        string
	name        string
	swarmID     string
	memberState string
	// selectedByOperator marks a member that a human caller selected. The host has no
	// sender session for that call, so Swarm sends the wakes as its own notices.
	selectedByOperator bool
}

func (c call) actor(ctx context.Context) (actor, error) {
	switch c.caller.Kind {
	case callerHuman:
		member, err := lookupSession(ctx, c.db, c.subject)
		return actor{role: roleOperator, name: roleOperator, swarmID: member.swarmID}, err
	case callerSession:
		if c.caller.SessionID == "" {
			return actor{role: roleReader}, nil
		}
		return lookupSession(ctx, c.db, c.caller.SessionID)
	default:
		return actor{role: roleReader}, nil
	}
}

func lookupSession(ctx context.Context, q rowQuery, sessionID string) (actor, error) {
	result := actor{role: roleNonparticipant}
	if sessionID == "" {
		return result, nil
	}
	err := q.QueryRowContext(ctx, `SELECT m.swarm_id, m.kind, m.name, m.state FROM members m
		JOIN swarms s ON s.id = m.swarm_id WHERE m.session_id = ?
		ORDER BY s.state = 'open' DESC, s.state = 'paused' DESC, s.created_at DESC, s.rowid DESC LIMIT 1`, sessionID).
		Scan(&result.swarmID, &result.role, &result.name, &result.memberState)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return result, err
}

// reportedBy names the caller that filed a report for another author.
func (a actor) reportedBy() string {
	if a.selectedByOperator {
		return roleOperator
	}
	return ""
}

func resolveSwarm(a actor, requested string) (string, error) {
	switch a.role {
	case roleLead, roleMember, roleHelper:
		if requested != "" && requested != a.swarmID {
			return "", invalid("swarm_id", "your session can change only its own swarm "+a.swarmID)
		}
		return a.swarmID, nil
	default:
		if id := firstNonempty(requested, a.swarmID); id != "" {
			return id, nil
		}
		return "", invalid("swarm_id", "provide a swarm ID or select a participant session")
	}
}

// resolveReadableSwarm lets a participant read another swarm in this workspace and
// profile as an outside reader, without a cursor.
func resolveReadableSwarm(a actor, requested string) (actor, string, error) {
	if a.hasRoster() && requested != "" && requested != a.swarmID {
		a = actor{role: roleReader, swarmID: requested}
	}
	id, err := resolveSwarm(a, requested)
	return a, id, err
}

func firstNonempty(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}
