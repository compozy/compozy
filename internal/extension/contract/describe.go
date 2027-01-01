package contract

import (
	"encoding/json"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// DescribePayload is the build-time contract emitted by an SDK describe process.
type DescribePayload struct {
	Name                 string                                    `json:"name"`
	Version              string                                    `json:"version"`
	Description          string                                    `json:"description,omitempty"`
	Provides             []string                                  `json:"provides"`
	Permissions          []string                                  `json:"permissions"`
	RequiresEnv          []string                                  `json:"requires_env,omitempty"`
	Inputs               []DescribeInput                           `json:"inputs,omitempty"`
	Profiles             []DescribeProfile                         `json:"profiles,omitempty"`
	Resources            DescribeResources                         `json:"resources"`
	Subprocess           DescribeSubprocess                        `json:"subprocess"`
	Tools                []toolspkg.ExtensionToolRuntimeDescriptor `json:"tools,omitempty"`
	HookEvents           []DescribeHookEvent                       `json:"hook_events,omitempty"`
	HeartbeatSourceKinds []extensionprotocol.HeartbeatSourceKind   `json:"heartbeat_source_kinds,omitempty"`
	WatchSourceKinds     []string                                  `json:"watch_source_kinds,omitempty"`
	CmdPaletteViews      []string                                  `json:"cmd_palette_views,omitempty"`
	CommandGroups        []ExtensionCommandGroupSpec               `json:"command_groups,omitempty"`
	SDK                  DescribeSDKInfo                           `json:"sdk"`
}

// DescribeInput declares one typed install input with the manifest [[inputs]] grammar.
type DescribeInput struct {
	ID       string               `json:"id"`
	Prompt   string               `json:"prompt"`
	Type     string               `json:"type"`
	Required bool                 `json:"required"`
	Binding  DescribeInputBinding `json:"binding"`
	Default  json.RawMessage      `json:"default,omitempty"`
}

// DescribeInputBinding names the environment variable receiving an input value.
type DescribeInputBinding struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// DescribeProfile declares one profile seeded when an SDK-built extension is installed.
type DescribeProfile struct {
	Name        string                      `json:"name"`
	Color       string                      `json:"color,omitempty"`
	Icon        string                      `json:"icon,omitempty"`
	Emoji       string                      `json:"emoji,omitempty"`
	Defaults    DescribeProfileDefaults     `json:"defaults,omitzero"`
	Credentials []DescribeProfileCredential `json:"credentials,omitempty"`
}

// DescribeProfileDefaults declares profile defaults seeded at creation time.
type DescribeProfileDefaults struct {
	Agent    string `json:"agent,omitempty"`
	Provider string `json:"provider,omitempty"`
}

// DescribeProfileCredential declares one vault-backed setup requirement.
type DescribeProfileCredential struct {
	Provider string `json:"provider"`
	Slot     string `json:"slot"`
}

// DescribeResourcePath binds one static resource path to every profile or one named profile.
type DescribeResourcePath struct {
	Path    string `json:"path"`
	Profile string `json:"profile,omitempty"`
}

// DescribeHookEvent binds one supported hook event to every profile or one named profile.
type DescribeHookEvent struct {
	Event   hookspkg.HookEvent `json:"event"`
	Handler bool               `json:"handler,omitempty"`
	Profile string             `json:"profile,omitempty"`
}

// DescribeResources declares source-relative static resource paths copied into a generation.
type DescribeResources struct {
	PrecheckKinds    []string                                 `json:"precheck_kinds,omitempty"`
	TriggerTemplates []AutomationTemplateDeclaration          `json:"trigger_templates,omitempty"`
	Skills           []DescribeResourcePath                   `json:"skills,omitempty"`
	Loops            []DescribeResourcePath                   `json:"loops,omitempty"`
	Agents           []DescribeResourcePath                   `json:"agents,omitempty"`
	Automation       []DescribeResourcePath                   `json:"automation,omitempty"`
	Layouts          []DescribeResourcePath                   `json:"layouts,omitempty"`
	SessionPanels    []extensionprotocol.SessionPanelManifest `json:"session_panels,omitempty"`
	CmdPalette       CmdPaletteConfig                         `json:"cmd_palette,omitzero"`
	Transcript       *TranscriptConfig                        `json:"transcript,omitempty"`
}

// DescribeSubprocess declares the generated manifest's extension process entrypoint.
type DescribeSubprocess struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// DescribeSDKInfo identifies the SDK and compatibility floor that authored the payload.
type DescribeSDKInfo struct {
	Name              string `json:"name"`
	Version           string `json:"version"`
	ProtocolVersion   string `json:"protocol_version"`
	MinCompozyVersion string `json:"min_compozy_version"`
}

// AutomationTemplateDeclaration binds filter metadata to an existing extension reader.
type AutomationTemplateDeclaration struct {
	ID        string         `toml:"id"        json:"id"`
	Kind      string         `toml:"kind"      json:"kind"`
	Fields    []string       `toml:"fields"    json:"fields"`
	Operators []string       `toml:"operators" json:"operators"`
	Sample    map[string]any `toml:"sample"    json:"sample"`
}
