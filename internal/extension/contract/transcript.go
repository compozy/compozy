package contract

import (
	"encoding/json"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/transcriptblock"
)

const TranscriptComponentsFloor = extensionprotocol.TranscriptComponentsFloor

type TranscriptConfig struct {
	Components []TranscriptComponent `toml:"components,omitempty" json:"components,omitempty"`
}

type TranscriptComponent struct {
	ID          string          `toml:"id"                    json:"id"`
	Name        string          `toml:"name"                  json:"name"`
	Title       string          `toml:"title"                 json:"title"`
	Description string          `toml:"description,omitempty" json:"description,omitempty"`
	PropsSchema json.RawMessage `toml:"props_schema"          json:"props_schema"`
	Args        []string        `toml:"args,omitempty"        json:"args,omitempty"`
	Live        bool            `toml:"live,omitempty"        json:"live,omitzero"`
}

type ComponentRenderRequest struct {
	Component string           `json:"component"`
	Props     json.RawMessage  `json:"props"`
	Context   ComponentContext `json:"context"`
}

type ComponentContext struct {
	SessionID  string                 `json:"session_id,omitempty"`
	Workspace  string                 `json:"workspace"`
	Origin     transcriptblock.Origin `json:"origin"`
	ToolCallID string                 `json:"tool_call_id,omitempty"`
}

type ComponentRenderResponse struct {
	Block transcriptblock.Block `json:"block"`
}
