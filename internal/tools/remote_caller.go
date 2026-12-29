package tools

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// RemoteCaller identifies the verified source of a tool call. Only a proved computer has a ComputerID.
type RemoteCaller struct {
	VerifiedAt                              time.Time `json:"-"`
	Kind, ComputerID, DeviceID, DisplayName string
	SessionID, WorkspaceID, ProfileID       string
	AgentName, Title, TurnID, ToolCallID    string
	ReplyRequestID                          string
	Hop                                     int
	Ceiling                                 CallerCeiling
}

// CallerCeiling contains the limits from the live source session. A nil tool list means no authored list.
type CallerCeiling struct {
	Level, WorkspaceAccess, Approvals string
	Tools                             *[]string
	InstanceDepth                     int
}

// SenderKey separates sessions with the same ID on different devices.
func (c RemoteCaller) SenderKey() string {
	if c.ComputerID != "" {
		return "cmp:" + c.ComputerID + "/" + c.SessionID
	}
	return "dev:" + c.DeviceID + "/" + c.SessionID
}

// SenderKey never substitutes a foreign session ID for a local session ID.
func (s Scope) SenderKey() string {
	if s.RemoteCaller != nil {
		return s.RemoteCaller.SenderKey()
	}
	return strings.TrimSpace(s.SessionID)
}

// HumanOperator distinguishes a person from a caller with operator authority.
func (s Scope) HumanOperator() bool {
	return s.Operator && s.RemoteCaller == nil && !s.Automation && !s.AgentShell &&
		(s.ActorKind == "" || s.ActorKind == string(workspaceaccess.ActorHuman))
}
