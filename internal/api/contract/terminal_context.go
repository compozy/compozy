package contract

import (
	"time"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

// TerminalOwnerPayload names the session that opened a terminal. It outlives the run in bound_run.
type TerminalOwnerPayload struct {
	Remote        *TerminalRemoteOwnerPayload `json:"remote,omitempty"`
	SessionID     string                      `json:"session_id"`
	HomeSessionID string                      `json:"home_session_id"`
	OpenedBy      TerminalActorKind           `json:"opened_by"`
}

// TerminalForegroundPayload is the program that holds the terminal. It never carries arguments.
type TerminalForegroundPayload struct {
	Command   string    `json:"command"`
	StartedAt time.Time `json:"started_at"`
}

// WithoutContext removes the fields that a client must ask for with include_context.
func (p TerminalInfoPayload) WithoutContext() TerminalInfoPayload {
	p.Owner, p.Foreground = nil, nil
	return p
}

// WithoutContext removes the fields that a client must ask for with include_context.
func (r TerminalPendingInputRequest) WithoutContext() TerminalPendingInputRequest {
	r.Source, r.ExpiresAt, r.SessionID, r.HomeSessionID = "", nil, "", ""
	return r
}

func terminalContextFromDomain(info terminalpkg.Info) (*TerminalOwnerPayload, *TerminalForegroundPayload) {
	var owner *TerminalOwnerPayload
	if info.Owner != nil {
		owner = &TerminalOwnerPayload{
			SessionID: info.Owner.SessionID, HomeSessionID: info.Owner.HomeSessionID,
			OpenedBy: TerminalActorKind(info.Owner.OpenedBy),
		}
		if remote := info.Owner.Remote; remote != nil {
			owner.Remote = new(TerminalRemoteOwnerPayload(*remote))
		}
	}
	var foreground *TerminalForegroundPayload
	if info.Foreground != nil {
		foreground = &TerminalForegroundPayload{
			Command: info.Foreground.Command, StartedAt: info.Foreground.StartedAt,
		}
	}
	return owner, foreground
}

type TerminalRemoteOwnerPayload struct {
	ComputerID   string `json:"computer_id,omitempty"`
	ComputerName string `json:"computer_name,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Title        string `json:"title,omitempty"`
}

func terminalCommandActorToDomain(actor TerminalCommandActorPayload, profileID string) terminalpkg.Actor {
	result := terminalpkg.Actor{Kind: terminalpkg.ActorKind(actor.Kind), ID: actor.ID, ProfileID: profileID}
	if actor.ComputerID != "" || actor.ComputerName != "" {
		result.Remote = &terminalpkg.RemoteOwner{ComputerID: actor.ComputerID, ComputerName: actor.ComputerName}
	}
	return result
}
