package contract

// AgentOrigin identifies the authored root that owns an effective definition.
type AgentOrigin string

const (
	// AgentOriginGlobal identifies a definition stored under COMPOZY_HOME.
	AgentOriginGlobal AgentOrigin = "global"
	// AgentOriginWorkspace identifies a definition stored under a workspace root.
	AgentOriginWorkspace AgentOrigin = "workspace"
)

// UpdateAgentRequest replaces the effective route agent definition.
type UpdateAgentRequest struct {
	Workspace      string             `json:"workspace,omitempty"`
	Agent          CreateAgentPayload `json:"agent"`
	ExpectedDigest string             `json:"expected_digest"`
}

// DuplicateAgentRequest clones the effective route agent definition.
type DuplicateAgentRequest struct {
	Kind string `json:"kind,omitempty"`

	Name      string                   `json:"name"`
	Scope     AgentCreateScope         `json:"scope,omitempty"`
	Workspace string                   `json:"workspace,omitempty"`
	Overrides *DuplicateAgentOverrides `json:"overrides,omitzero"`
}

// DuplicateAgentOverrides captures caller-editable fields applied to a clone.
type DuplicateAgentOverrides struct {
	DisplayName *string        `json:"display_name,omitempty"`
	Description *string        `json:"description,omitempty"`
	Kind        string         `json:"kind,omitempty"`
	Appearance  map[string]any `json:"appearance,omitempty"`

	SessionEnv        map[string]SessionEnvBindingPayload `json:"session_env,omitempty"`
	AutoCompactWindow *int                                `json:"auto_compact_window,omitempty"`
	LeanEnvironment   *bool                               `json:"lean_environment,omitempty"`
	Provider          string                              `json:"provider,omitempty"`
	Command           string                              `json:"command,omitempty"`
	Model             string                              `json:"model,omitempty"`
	ReasoningEffort   ReasoningEffort                     `json:"reasoning_effort,omitempty"`
	Speed             Speed                               `json:"speed,omitempty"`
	ACPOptions        []AgentACPOptionSelection           `json:"acp_options,omitempty"`
	ClearSpeed        bool                                `json:"clear_speed,omitzero"`
	ClearACPOptions   bool                                `json:"clear_acp_options,omitzero"`
	Tools             []string                            `json:"tools,omitempty"`
	Toolsets          []string                            `json:"toolsets,omitempty"`
	DenyTools         []string                            `json:"deny_tools,omitempty"`
	SessionApproval   string                              `json:"session_approval,omitempty"`
	PermissionRules   []AgentPermissionRulePayload        `json:"permission_rules,omitempty"`
	WorkspaceAccess   string                              `json:"workspace_access,omitempty"`
	Permissions       SettingsPermissionMode              `json:"permissions,omitempty"`
	CategoryPath      []string                            `json:"category_path,omitempty"`
	Skills            *CreateAgentSkillsConfig            `json:"skills,omitzero"`
	Prompt            string                              `json:"prompt,omitempty"`
}

// DeleteAgentResponse reports the effective definition removed from disk.
type DeleteAgentResponse struct {
	Name             string      `json:"name"`
	Origin           AgentOrigin `json:"origin"`
	UnshadowedOrigin AgentOrigin `json:"unshadowed_origin,omitempty"`
}

// AgentRuntimeValueSource identifies the authored/default layer that supplied
// one effective runtime value.
type AgentRuntimeValueSource string

const (
	AgentRuntimeValueSourceAgent           AgentRuntimeValueSource = "agent"
	AgentRuntimeValueSourceProjectDefault  AgentRuntimeValueSource = "project_default"
	AgentRuntimeValueSourceProviderDefault AgentRuntimeValueSource = "provider_default"
	AgentRuntimeValueSourceModelDefault    AgentRuntimeValueSource = "model_default"
	// AgentRuntimeValueSourceConfigOverride is an operator [agents.overrides.<name>] value.
	AgentRuntimeValueSourceConfigOverride AgentRuntimeValueSource = "config_override"
	// AgentRuntimeValueSourceAlwaysOnDefault is the level an always-on instance runs at when
	// nothing sets one.
	AgentRuntimeValueSourceAlwaysOnDefault AgentRuntimeValueSource = "always_on_default"
)

// AgentEffectiveRuntimeSources reports provenance for effective agent runtime values.
type AgentEffectiveRuntimeSources struct {
	Provider        AgentRuntimeValueSource `json:"provider"`
	Model           AgentRuntimeValueSource `json:"model,omitempty"`
	ReasoningEffort AgentRuntimeValueSource `json:"reasoning_effort,omitempty"`
	Speed           AgentRuntimeValueSource `json:"speed,omitempty"`
	Permissions     AgentRuntimeValueSource `json:"permissions,omitempty"`
	// FallbackChain is agent for an authored chain, config_override when
	// [agents.overrides.<name>].fallback_chain replaced or cleared it, and empty otherwise.
	FallbackChain AgentRuntimeValueSource `json:"fallback_chain,omitempty"`
}

// AgentEffectiveRuntimePayload is the workspace-scoped runtime projection for
// one authored agent definition.
type AgentEffectiveRuntimePayload struct {
	SessionEnvStatus  []SettingsProviderCredentialStatusPayload `json:"session_env_status,omitempty"`
	SessionEnv        map[string]SessionEnvBindingPayload       `json:"session_env,omitempty"`
	AutoCompactWindow *int                                      `json:"auto_compact_window,omitempty"`
	LeanEnvironment   *bool                                     `json:"lean_environment,omitempty"`
	Provider          string                                    `json:"provider"`
	Model             string                                    `json:"model,omitempty"`
	ReasoningEffort   ReasoningEffort                           `json:"reasoning_effort,omitempty"`
	Speed             Speed                                     `json:"speed,omitempty"`
	ACPOptions        []AgentACPOptionSelection                 `json:"acp_options,omitempty"`
	// PolicyExcludedACPOptions lists the acp_options entries a new non-instance session does
	// not inherit because its permission level forbids unrestricted provider access.
	PolicyExcludedACPOptions []AgentACPOptionSelection `json:"policy_excluded_acp_options,omitempty"`
	// Permissions is the level a new session of the definition starts at: the operator override,
	// then the authored level, then [permissions].mode. An always-on definition with neither
	// reports the level its main instance session runs at (source always_on_default); its
	// non-instance sessions still fall back to [permissions].mode.
	Permissions string `json:"permissions,omitempty"`
	// FallbackChain is the chain a new session of the definition uses: the operator override
	// chain when one is configured, otherwise the authored chain.
	FallbackChain []RoleFallbackStatus         `json:"fallback_chain,omitempty"`
	Sources       AgentEffectiveRuntimeSources `json:"sources"`
}

// AgentDefinitionShadowPayload reports one lower-precedence authored definition.
type AgentDefinitionShadowPayload struct {
	Layer string `json:"layer"`
	Path  string `json:"path"`
}

// AgentPayload is the shared agent definition response payload.
type AgentPayload struct {
	DisplayName string         `json:"display_name,omitempty"`
	Description string         `json:"description,omitempty"`
	Kind        string         `json:"kind,omitempty"`
	Appearance  map[string]any `json:"appearance,omitempty"`

	Label              string         `json:"label"`
	ResolvedAppearance map[string]any `json:"resolved_appearance"`

	SessionEnv          map[string]SessionEnvBindingPayload `json:"session_env,omitempty"`
	AutoCompactWindow   *int                                `json:"auto_compact_window,omitempty"`
	LeanEnvironment     *bool                               `json:"lean_environment,omitempty"`
	Name                string                              `json:"name"`
	Provider            string                              `json:"provider"`
	Command             string                              `json:"command,omitempty"`
	Model               string                              `json:"model,omitempty"`
	ReasoningEffort     ReasoningEffort                     `json:"reasoning_effort,omitempty"`
	Speed               Speed                               `json:"speed,omitempty"`
	ACPOptions          []AgentACPOptionSelection           `json:"acp_options,omitempty"`
	Tools               []string                            `json:"tools,omitempty"`
	Toolsets            []string                            `json:"toolsets,omitempty"`
	DenyTools           []string                            `json:"deny_tools,omitempty"`
	SessionApproval     string                              `json:"session_approval,omitempty"`
	PermissionRules     []AgentPermissionRulePayload        `json:"permission_rules,omitempty"`
	WorkspaceAccess     string                              `json:"workspace_access,omitempty"`
	Permissions         string                              `json:"permissions,omitempty"`
	CategoryPath        []string                            `json:"category_path,omitempty"`
	Accepts             []string                            `json:"accepts,omitempty"`
	CanRemoveMCPServers bool                                `json:"can_remove_mcp_servers,omitempty"`
	MCPServers          []AgentMCPServerJSON                `json:"mcp_servers,omitempty"`
	Origin              AgentOrigin                         `json:"origin"`
	PackageOwned        bool                                `json:"package_owned,omitempty"`
	WorkspaceID         string                              `json:"workspace_id,omitempty"`
	Layer               string                              `json:"layer,omitempty"`
	Shadows             []AgentDefinitionShadowPayload      `json:"shadows,omitempty"`
	Skills              *CreateAgentSkillsConfig            `json:"skills,omitzero"`
	FallbackChain       []RoleFallbackStatus                `json:"fallback_chain,omitempty"`
	DefinitionDigest    string                              `json:"definition_digest"`
	Prompt              string                              `json:"prompt"`
	Diagnostics         []AgentDiagnosticPayload            `json:"diagnostics,omitempty"`
	EffectiveRuntime    *AgentEffectiveRuntimePayload       `json:"effective_runtime,omitzero"`
}

// AgentPermissionRulePayload matches only provider actions submitted for approval.
type AgentPermissionRulePayload struct {
	Kind     string `json:"kind,omitempty"`
	Path     string `json:"path,omitempty"`
	Decision string `json:"decision"`
}
