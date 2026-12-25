package contract

import (
	"time"

	"github.com/compozy/compozy/internal/config"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

type SettingsProviderVertexPayload struct {
	Enabled                  *bool                     `json:"enabled,omitempty"`
	Project                  string                    `json:"project,omitempty"`
	Location                 string                    `json:"location,omitempty"`
	Auth                     config.ProviderVertexAuth `json:"auth,omitempty"`
	CredentialsFileRef       string                    `json:"credentials_file_ref,omitempty"`
	APIKeyRef                string                    `json:"api_key_ref,omitempty"`
	ExpressDiscoveryEndpoint string                    `json:"express_discovery_endpoint,omitempty"`
}

type SettingsProviderSettingsPayload struct {
	SessionEnv        map[string]SessionEnvBindingPayload `json:"session_env,omitempty"`
	AutoCompactWindow *int                                `json:"auto_compact_window,omitempty"`
	SteerCapability   config.SteerCapability              `json:"steer_capability,omitempty"`
	Command           string                              `json:"command,omitempty"`
	CommandInherited  bool                                `json:"command_inherited,omitempty"`
	DisplayName       string                              `json:"display_name,omitempty"`
	// Enabled is the effective providers.<name>.enabled value; read only (PATCH .../enabled toggles it).
	Enabled         bool                                    `json:"enabled"`
	Models          *SettingsProviderModelsPayload          `json:"models,omitzero"`
	Harness         string                                  `json:"harness,omitempty"`
	RuntimeProvider string                                  `json:"runtime_provider,omitempty"`
	Transport       string                                  `json:"transport,omitempty"`
	BaseURL         string                                  `json:"base_url,omitempty"`
	AuthMode        string                                  `json:"auth_mode,omitempty"`
	EnvPolicy       string                                  `json:"env_policy,omitempty"`
	RuntimeMCP      string                                  `json:"runtime_mcp,omitempty"`
	HomePolicy      string                                  `json:"home_policy,omitempty"`
	AuthStatusCmd   string                                  `json:"auth_status_command,omitempty"`
	AuthACPMethod   string                                  `json:"auth_acp_method,omitempty"`
	CredentialSlots []SettingsProviderCredentialSlotPayload `json:"credential_slots,omitempty"`
	Vertex          *SettingsProviderVertexPayload          `json:"vertex,omitzero"`
}

// SettingsProviderWritePayload accepts auth_login_command without exposing it on reads.
type SettingsProviderWritePayload struct {
	SessionEnv        map[string]SessionEnvBindingPayload     `json:"session_env,omitzero"`
	AutoCompactWindow *int                                    `json:"auto_compact_window,omitempty"`
	SteerCapability   config.SteerCapability                  `json:"steer_capability,omitempty"`
	Command           string                                  `json:"command,omitempty"`
	DisplayName       string                                  `json:"display_name,omitempty"`
	Models            *SettingsProviderModelsPayload          `json:"models,omitzero"`
	Harness           string                                  `json:"harness,omitempty"`
	RuntimeProvider   string                                  `json:"runtime_provider,omitempty"`
	Transport         string                                  `json:"transport,omitempty"`
	BaseURL           string                                  `json:"base_url,omitempty"`
	AuthMode          string                                  `json:"auth_mode,omitempty"`
	EnvPolicy         string                                  `json:"env_policy,omitempty"`
	RuntimeMCP        string                                  `json:"runtime_mcp,omitempty"`
	HomePolicy        string                                  `json:"home_policy,omitempty"`
	AuthStatusCmd     string                                  `json:"auth_status_command,omitempty"`
	AuthLoginCmd      *string                                 `json:"auth_login_command,omitzero"`
	AuthACPMethod     *string                                 `json:"auth_acp_method,omitzero"`
	CredentialSlots   []SettingsProviderCredentialSlotPayload `json:"credential_slots,omitempty"`
	Vertex            *SettingsProviderVertexPayload          `json:"vertex,omitzero"`
}

type SettingsProviderCredentialSlotPayload struct {
	Name      string `json:"name"`
	TargetEnv string `json:"target_env"`
	SecretRef string `json:"secret_ref"`
	Kind      string `json:"kind,omitempty"`
	Required  bool   `json:"required"`
}

type SettingsProviderCredentialStatusPayload struct {
	Name      string `json:"name"`
	TargetEnv string `json:"target_env"`
	SecretRef string `json:"secret_ref"`
	Kind      string `json:"kind,omitempty"`
	Required  bool   `json:"required"`
	Present   bool   `json:"present"`
	Source    string `json:"source,omitempty"`
}

type SettingsProviderAuthStatusPayload struct {
	Unverified bool                           `json:"unverified,omitempty"`
	Mode       string                         `json:"mode"`
	EnvPolicy  string                         `json:"env_policy"`
	HomePolicy string                         `json:"home_policy"`
	State      string                         `json:"state"`
	Code       string                         `json:"code,omitempty"`
	Message    string                         `json:"message,omitempty"`
	StatusCmd  string                         `json:"status_command,omitempty"`
	Login      ProviderLoginDescriptorPayload `json:"login"`
	// LastProbeAt is when the reported sign-in state was last verified live; absent when never.
	LastProbeAt *time.Time `json:"last_probe_at,omitempty"`
}

type SettingsProviderSecretWritePayload struct {
	Name      string `json:"name,omitempty"`
	SecretRef string `json:"secret_ref"`
	Kind      string `json:"kind,omitempty"`
	Value     string `json:"value"`
}

type SettingsProviderFallbackPayload struct {
	Source   SettingsSourceRefPayload        `json:"source"`
	Settings SettingsProviderSettingsPayload `json:"settings"`
}

type SettingsProviderItemPayload struct {
	SessionEnvStatus []SettingsProviderCredentialStatusPayload `json:"session_env_status,omitempty"`
	Name             string                                    `json:"name"`
	Settings         SettingsProviderSettingsPayload           `json:"settings"`
	RuntimeStrategy  ProviderRuntimeStrategy                   `json:"runtime_strategy,omitempty"`
	Default          bool                                      `json:"default"`
	CommandAvailable bool                                      `json:"command_available"`
	Credentials      []SettingsProviderCredentialStatusPayload `json:"credentials,omitempty"`
	AuthStatus       *SettingsProviderAuthStatusPayload        `json:"auth_status,omitzero"`
	SourceMetadata   SettingsSourceMetadataPayload             `json:"source_metadata"`
	Fallback         *SettingsProviderFallbackPayload          `json:"fallback,omitzero"`
}

type SettingsMCPServerPayload struct {
	ReadOnlyTools []string          `json:"read_only_tools,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Name          string            `json:"name"`
	Transport     string            `json:"transport,omitempty"`
	Command       string            `json:"command,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	SecretEnv     map[string]string `json:"secret_env,omitempty"`
	// CWD is the start folder of a stdio server. A relative path belongs to the project.
	CWD string `json:"cwd,omitempty"`
	// HomePolicy is isolated or operator. An empty value is isolated.
	HomePolicy string `json:"home_policy,omitempty"`
	// ToolTimeout limits one tool call, for example "10m". An empty value uses [mcp].tool_call_timeout.
	ToolTimeout string                        `json:"tool_timeout,omitempty"`
	URL         string                        `json:"url,omitempty"`
	Auth        *SettingsMCPAuthConfigPayload `json:"auth,omitzero"`
}

// SettingsMCPLaunchPayload shows the folder and the home that a stdio MCP server gets at its next start.
type SettingsMCPLaunchPayload struct {
	Folder string `json:"folder,omitempty"`
	// FolderError explains why the server cannot start in its configured folder.
	FolderError string `json:"folder_error,omitempty"`
	// Home is isolated, operator or custom. The environment of the definition names a custom home.
	Home string `json:"home"`
	// HomeFolder is empty when a secret names the home folder.
	HomeFolder string `json:"home_folder,omitempty"`
}

type SettingsMCPAuthConfigPayload struct {
	Registration    string   `json:"registration,omitempty"`
	IssuerURL       string   `json:"issuer_url,omitempty"`
	ClientID        string   `json:"client_id,omitempty"`
	ClientSecretRef string   `json:"client_secret_ref,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
}

type SettingsMCPSecretValuesPayload struct {
	SecretEnv         map[string]string `json:"secret_env,omitempty"`
	OAuthClientSecret *string           `json:"oauth_client_secret,omitzero"`
}

// SettingsMCPSecretPreservationPayload identifies existing bindings to retain without exposing their refs.
type SettingsMCPSecretPreservationPayload struct {
	SecretEnv         []string `json:"secret_env,omitempty"`
	OAuthClientSecret bool     `json:"oauth_client_secret,omitzero"`
}

// SettingsMCPAuthConfigViewPayload is the public, binding-free OAuth configuration projection.
type SettingsMCPAuthConfigViewPayload struct {
	Registration           string   `json:"registration,omitempty"`
	IssuerURL              string   `json:"issuer_url,omitempty"`
	ClientID               string   `json:"client_id,omitempty"`
	ClientSecretConfigured bool     `json:"client_secret_configured"`
	Scopes                 []string `json:"scopes,omitempty"`
}

// SettingsMCPAuthRefreshFailurePayload is the redacted record of a failed MCP OAuth renewal.
// It carries the token endpoint status and OAuth error code, never tokens or error_description.
type SettingsMCPAuthRefreshFailurePayload struct {
	// Class is the bounded failure class, for example invalid_grant, token_endpoint or network.
	Class string `json:"class"`
	// HTTPStatus is the token endpoint response status when the endpoint answered.
	HTTPStatus int `json:"http_status,omitempty"`
	// OAuthError is the provider's sanitized OAuth error code, including codes outside RFC 6749.
	OAuthError string `json:"oauth_error,omitempty"`
	// GrantRejected is true when the provider ended the sign-in and only a new sign-in restores access.
	GrantRejected bool `json:"grant_rejected"`
	// Attempts counts consecutive failed renewals of the current grant.
	Attempts   int       `json:"attempts"`
	OccurredAt time.Time `json:"occurred_at"`
}

type SettingsMCPAuthStatusPayload struct {
	ServerName   string     `json:"server_name"`
	Owner        string     `json:"owner"`
	Scope        string     `json:"scope"`
	WorkspaceID  string     `json:"workspace_id,omitempty"`
	Profile      string     `json:"profile,omitempty"`
	Status       string     `json:"status"`
	RemoteURL    string     `json:"remote_url,omitempty"`
	AuthType     string     `json:"auth_type,omitempty"`
	ClientID     string     `json:"client_id,omitempty"`
	Issuer       string     `json:"issuer,omitempty"`
	Scopes       []string   `json:"scopes,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
	Refreshable  bool       `json:"refreshable"`
	TokenPresent bool       `json:"token_present"`
	Diagnostic   string     `json:"diagnostic,omitempty"`
	// LastRefreshFailure is the latest failed renewal of the current grant, if any.
	LastRefreshFailure *SettingsMCPAuthRefreshFailurePayload `json:"last_refresh_failure,omitempty"`
	// Inherited is true when the requested scope has no own definition and this record belongs
	// to the broader scope that declares the effective definition and owns its credential.
	Inherited bool `json:"inherited,omitempty"`
}

type SettingsMCPServerRuntimeStatusPayload struct {
	FailureClass    string `json:"failure_class,omitempty"`
	Configured      bool   `json:"configured"`
	Initialized     bool   `json:"initialized"`
	State           string `json:"state"`
	Probe           string `json:"probe"`
	ToolCount       int    `json:"tool_count"`
	ProtocolVersion string `json:"protocol_version,omitempty"`
	Reason          string `json:"reason,omitempty"`
	Diagnostic      string `json:"diagnostic,omitempty"`
}

// SettingsMCPExtensionOverridePayload exposes only validated non-secret override fields.
type SettingsMCPExtensionOverridePayload struct {
	Env     map[string]string `json:"env,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	URL     string            `json:"url,omitempty"`
}

type SettingsMCPApprovalStatePayload struct {
	Reason           string `json:"reason,omitempty"`
	Required         bool   `json:"required"`
	State            string `json:"state"`
	DefinitionDigest string `json:"definition_digest"`
}

type SettingsMCPServerItemPayload struct {
	Disabled           bool                                   `json:"disabled,omitzero"`
	DefinitionSource   string                                 `json:"definition_source,omitempty"`
	Approval           SettingsMCPApprovalStatePayload        `json:"approval"`
	CallableInSessions bool                                   `json:"callable_in_sessions"`
	ReadOnlyTools      []string                               `json:"read_only_tools,omitempty"`
	HeadersConfigured  bool                                   `json:"headers_configured,omitzero"`
	Owner              string                                 `json:"owner,omitempty"`
	RuntimeName        string                                 `json:"runtime_name,omitempty"`
	Override           *SettingsMCPExtensionOverridePayload   `json:"override,omitzero"`
	Name               string                                 `json:"name"`
	Transport          string                                 `json:"transport"`
	Command            string                                 `json:"command,omitempty"`
	Args               []string                               `json:"args,omitempty"`
	EnvKeys            []string                               `json:"env_keys,omitempty"`
	SecretEnvKeys      []string                               `json:"secret_env_keys,omitempty"`
	CWD                string                                 `json:"cwd,omitempty"`
	HomePolicy         string                                 `json:"home_policy,omitempty"`
	ToolTimeout        string                                 `json:"tool_timeout,omitempty"`
	Launch             *SettingsMCPLaunchPayload              `json:"launch,omitzero"`
	URL                string                                 `json:"url,omitempty"`
	Auth               *SettingsMCPAuthConfigViewPayload      `json:"auth,omitzero"`
	AuthStatus         *SettingsMCPAuthStatusPayload          `json:"auth_status,omitzero"`
	RuntimeStatus      *SettingsMCPServerRuntimeStatusPayload `json:"runtime_status,omitzero"`
	Scope              SettingsScopeKind                      `json:"scope"`
	WorkspaceID        string                                 `json:"workspace_id,omitempty"`
	Profile            string                                 `json:"profile,omitempty"`
	CatalogEntry       string                                 `json:"catalog_entry,omitempty"`
	CatalogVersion     string                                 `json:"catalog_version,omitempty"`
	SourceMetadata     SettingsSourceMetadataPayload          `json:"source_metadata"`
}

type SettingsHookDeclarationPayload struct {
	Name         string                    `json:"name"`
	Event        hookspkg.HookEvent        `json:"event"`
	Mode         hookspkg.HookMode         `json:"mode,omitempty"`
	Required     bool                      `json:"required,omitzero"`
	Enabled      *bool                     `json:"enabled,omitzero"`
	Priority     int                       `json:"priority,omitzero"`
	Timeout      string                    `json:"timeout,omitempty"`
	Matcher      hookspkg.HookMatcher      `json:"matcher"`
	ExecutorKind hookspkg.HookExecutorKind `json:"executor_kind,omitempty"`
	Command      string                    `json:"command,omitempty"`
	Args         []string                  `json:"args,omitempty"`
	Env          map[string]string         `json:"env,omitempty"`
	SecretEnv    map[string]string         `json:"secret_env,omitempty"`
	Metadata     map[string]string         `json:"metadata,omitempty"`
}

type SettingsHookItemPayload struct {
	Name           string                         `json:"name"`
	Declaration    SettingsHookDeclarationPayload `json:"declaration"`
	SourceMetadata SettingsSourceMetadataPayload  `json:"source_metadata"`
}
