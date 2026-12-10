package contract

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/transcriptblock"
)

type ExtensionComponentStatus string

const (
	ExtensionComponentOK       ExtensionComponentStatus = "ok"
	ExtensionComponentInactive ExtensionComponentStatus = "extension_inactive"
	ExtensionComponentConflict ExtensionComponentStatus = "name_conflict"
)

func ExtensionComponentStatusValues() []string {
	return []string{
		string(ExtensionComponentOK),
		string(ExtensionComponentInactive),
		string(ExtensionComponentConflict),
	}
}

type CompactExtensionComponent struct {
	ID         string                   `json:"id"`
	OpenUIName string                   `json:"openui_name"`
	Live       bool                     `json:"live"`
	Status     ExtensionComponentStatus `json:"status"`
}

type ExtensionComponent struct {
	CompactExtensionComponent
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	Args        []string `json:"args"`
}

type ExtensionComponentListItem struct {
	Extension string `json:"extension"`
	ExtensionComponent
}

type ExtensionComponentsResponse struct {
	Components []ExtensionComponentListItem `json:"components"`
}

type RenderExtensionComponentRequest struct {
	Component string          `json:"component"`
	Props     json.RawMessage `json:"props"`
	Workspace string          `json:"workspace,omitempty"`
}

type RenderExtensionComponentResponse struct {
	Component string                `json:"component"`
	Block     transcriptblock.Block `json:"block"`
	Nodes     int                   `json:"nodes"`
	Bytes     int                   `json:"bytes"`
}
