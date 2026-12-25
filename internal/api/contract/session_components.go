package contract

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/transcriptblock"
)

type SessionComponentDescriptor struct {
	OpenUIName string                   `json:"openui_name"`
	ID         string                   `json:"id"`
	Title      string                   `json:"title"`
	Args       []string                 `json:"args"`
	Live       bool                     `json:"live"`
	Status     ExtensionComponentStatus `json:"status"`
}

type SessionComponentLibraryResponse struct {
	Root          string                       `json:"root"`
	LibrarySchema json.RawMessage              `json:"library_schema"`
	Components    []SessionComponentDescriptor `json:"components"`
}

// ComponentImageRequest names a public image for the local transcript renderer.
type ComponentImageRequest struct {
	URL string `json:"url"`
}

type ResolveSessionComponentRequest struct {
	EntryKey   string          `json:"entry_key"`
	FenceIndex int64           `json:"fence_index"`
	NodePath   string          `json:"node_path"`
	Component  string          `json:"component"`
	Props      json.RawMessage `json:"props"`
}

type ResolveSessionComponentResponse struct {
	Record SessionComponentRecord `json:"record"`
}

// SessionComponentRecord exposes the finalized display snapshot.
type SessionComponentRecord struct {
	BlockID     string                 `json:"block_id"`
	Origin      transcriptblock.Origin `json:"origin"`
	ComponentID string                 `json:"component_id"`
	Title       string                 `json:"title"`
	Extension   string                 `json:"extension"`
	OpenUIName  string                 `json:"openui_name"`
	FenceIndex  int64                  `json:"fence_index"`
	NodePath    string                 `json:"node_path"`
	Status      string                 `json:"status"`
	ErrorCode   string                 `json:"error_code,omitempty"`
	Live        bool                   `json:"live"`
	Block       *transcriptblock.Block `json:"block,omitempty"`
}

type SessionComponentActionsResponse struct {
	AvailableActionIDs []string `json:"available_action_ids"`
}

type RunSessionComponentActionRequest struct {
	ViewSession  string `json:"view_session,omitempty"`
	Revision     string `json:"revision,omitempty"`
	DraftVariant string `json:"draft_variant,omitempty"`
}

type RunSessionComponentActionResponse struct {
	Result SessionComponentActionResult `json:"result"`
}

type SessionComponentActionResult struct {
	Kind       transcriptblock.ActionKind      `json:"kind"`
	ToolCall   *SessionComponentActionToolCall `json:"tool_call,omitempty"`
	ApprovalID string                          `json:"approval_id,omitempty"`
	InputID    string                          `json:"input_id,omitempty"`
	App        string                          `json:"app,omitempty"`
}

type SessionComponentActionToolCall struct {
	Status string `json:"status"`
}
