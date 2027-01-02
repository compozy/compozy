// Package instancemove coordinates ownership changes for always-on agents.
package instancemove

import (
	"context"
	"time"
)

// Transfer identifies one copy. The instance ID stays the same on both computers.
// Generation is the current generation before reserve and the awarded generation after reserve.
type Transfer struct {
	RepositoryKey   string    `json:"repository_key,omitempty"`
	MoveID          string    `json:"move_id"`
	InstanceID      string    `json:"instance_id"`
	AgentName       string    `json:"agent_name"`
	Source          Endpoint  `json:"source"`
	Target          Endpoint  `json:"target"`
	Generation      int64     `json:"generation"`
	CopyAt          time.Time `json:"copy_at,omitzero"`
	MaxPayloadBytes int64     `json:"max_payload_bytes"`
}

type Endpoint struct {
	ComputerID   string `json:"computer_id"`
	ComputerName string `json:"computer_name"`
	ProfileID    string `json:"profile_id"`
	WorkspaceID  string `json:"workspace_id"`
}

type Usage struct {
	Day   PeriodUsage `json:"day"`
	Month PeriodUsage `json:"month"`
}

type PeriodUsage struct {
	Tokens     int64   `json:"tokens"`
	USD        string  `json:"usd"`
	TokenLimit *int64  `json:"token_limit,omitempty"`
	USDLimit   *string `json:"usd_limit,omitempty"`
	Unpriced   bool    `json:"unpriced"`
}

type Item struct {
	SessionID  string `json:"session_id,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	Code       string `json:"code"`
	Name       string `json:"name,omitempty"`
	Count      int64  `json:"count,omitzero"`
	Detail     string `json:"detail,omitempty"`
}

const (
	MaxDefinitionFiles     = 4096
	MaxDefinitionPathBytes = 1024
)

type Definition struct {
	VaultNames []string          `json:"vault_names,omitempty"`
	MCPLogins  []string          `json:"mcp_logins,omitempty"`
	Digest     string            `json:"digest"`
	Files      map[string]string `json:"files,omitempty"`
}

type Plan struct {
	Usage      *Usage     `json:"usage,omitempty"`
	Moves      []Item     `json:"moves"`
	Stays      []Item     `json:"stays"`
	Missing    []Item     `json:"missing"`
	Blockers   []Item     `json:"blockers"`
	Definition Definition `json:"definition,omitzero"`
}

// Snapshot contains only portable state. Freeze and Import persist both JSON strings
// in agent_instance_moves in the transaction that sets the pause reason.
type Snapshot struct {
	PreviousStateJSON  string `json:"previous_state_json"`
	HeldAutomationJSON string `json:"held_automation_json"`
}

type Payload struct {
	Data   []byte
	Digest string // Unpadded base64url SHA-256 of Data.
}

// State operations must tolerate a retry after a crash. The coordinator saves the
// move row before Freeze or Import. Release and RemoveImport also accept a partial operation.
type State interface {
	Preflight(context.Context, *Transfer) (Plan, error)
	Admit(context.Context, *Transfer, Definition) (Plan, error) // Compare the source definition digest.
	Freeze(context.Context, *Transfer) (Snapshot, error)
	Release(context.Context, *Transfer, Snapshot) error
	Export(context.Context, *Transfer, Snapshot) (Payload, error)
	Import(context.Context, *Transfer, Payload) (Snapshot, error)
	RemoveImport(context.Context, *Transfer) error
	// Archive atomically records the destination and generation. It also stops a superseded copy.
	Archive(context.Context, *Transfer) error
	// Activate starts an arrival or restores an archived source at the awarded generation.
	Activate(context.Context, *Transfer, Snapshot) error
	Complete(context.Context, *Transfer) error // End old source sessions.
}
