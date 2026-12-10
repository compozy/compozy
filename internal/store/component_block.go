package store

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/transcriptblock"
)

const (
	ComponentBlockEvent        = "component_block"
	ComponentPending           = "pending"
	ComponentOK                = "ok"
	ComponentError             = "error"
	ComponentRenderInterrupted = "component_render_interrupted"
)

// MaxAgentComponentsPerEntry bounds distinct agent snapshots across all fences in one message.
const MaxAgentComponentsPerEntry = 20

// ErrComponentClaimLost reports a claim that was cleared or already finalized.
var ErrComponentClaimLost = errors.New("store: component claim is no longer pending")

// ErrComponentResolveLimit reports that a message already owns its maximum number of snapshots.
var ErrComponentResolveLimit = errors.New("component_resolve_limit")

// ComponentClaimEventID identifies the event that first assigned the block to a transcript entry.
func ComponentClaimEventID(blockID string) string {
	return "ev_" + strings.TrimPrefix(blockID, "cb_") + "_pending"
}

// ComponentRecord is the durable claim or snapshot for a component in one session.
type ComponentRecord struct {
	BlockID          string                 `json:"block_id"`
	DedupeKey        string                 `json:"dedupe_key"`
	Origin           transcriptblock.Origin `json:"origin"`
	ComponentID      string                 `json:"component_id"`
	Title            string                 `json:"title"`
	Extension        string                 `json:"extension"`
	ExtensionVersion string                 `json:"extension_version"`
	ToolCallID       string                 `json:"tool_call_id,omitempty"`
	HostedCallID     string                 `json:"hosted_call_id,omitempty"`
	TurnID           string                 `json:"turn_id,omitempty"`
	OpenUIName       string                 `json:"openui_name"`
	FenceIndex       int64                  `json:"fence_index"`
	NodePath         string                 `json:"node_path"`
	EntryKey         string                 `json:"entry_key,omitempty"`
	Status           string                 `json:"status"`
	ClaimOwner       string                 `json:"claim_owner"`
	ErrorCode        string                 `json:"error_code,omitempty"`
	Live             bool                   `json:"live"`
	Props            json.RawMessage        `json:"props"`
	Block            json.RawMessage        `json:"block,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
}
