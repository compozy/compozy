package cli

import (
	"context"
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/spf13/cobra"
)

type agentDefinitionFlags struct {
	mcpServers, removeMCPServers                                                 []string
	displayName, description, kind, avatar, seed, color, icon, emoji, background string
	generation                                                                   int

	provider        string
	command         string
	model           string
	reasoningEffort string
	speed           string
	acpOptions      []string
	acpToggles      []string
	prompt          string
	promptFile      string
	tools           []string
	toolsets        []string
	denyTools       []string
	permissions     string
	categoryPath    []string
	disabledSkills  []string
	// fallbackRoutes are ordered --fallback-route values; clearFallbackChain empties the chain.
	fallbackRoutes     []string
	clearFallbackChain bool
}

type agentDefinitionReadClient interface {
	GetAgent(context.Context, string, AgentQuery) (AgentRecord, error)
}

func addAgentDefinitionFlags(cmd *cobra.Command, flags *agentDefinitionFlags) {
	addAgentIdentityFlags(cmd, flags)
	cmd.Flags().StringVar(&flags.provider, cliProviderKey, "", "Provider name for sessions using this agent")
	cmd.Flags().StringVar(&flags.command, agentCommandKey, "", "Optional provider command override")
	cmd.Flags().StringVar(&flags.model, agentModelKey, "", "Optional provider model")
	cmd.Flags().StringVar(&flags.reasoningEffort, agentReasoningEffortKey, "", "Optional default reasoning effort")
	cmd.Flags().StringVar(&flags.speed, agentSpeedField, "", "Optional default runtime speed (normal or fast)")
	bindACPOptionFlags(
		cmd,
		&flags.acpOptions,
		&flags.acpToggles,
		"ACP select option default (repeatable: id=value_id)",
		"ACP boolean option default (repeatable: id=true|false)",
	)
	cmd.Flags().StringVar(&flags.prompt, "prompt", "", "Agent system prompt body")
	cmd.Flags().StringVar(&flags.promptFile, "prompt-file", "", "Read the agent system prompt body from a file")
	cmd.Flags().StringArrayVar(&flags.tools, "tool", nil, "Allowed tool pattern (repeatable)")
	cmd.Flags().StringArrayVar(&flags.toolsets, "toolset", nil, "Allowed toolset reference (repeatable)")
	cmd.Flags().StringArrayVar(&flags.denyTools, "deny-tool", nil, "Denied tool pattern (repeatable)")
	cmd.Flags().StringVar(&flags.permissions, configPermissionsKey, "", "Optional permission mode")
	cmd.Flags().StringArrayVar(&flags.categoryPath, agentCategoryKey, nil, "Agent category path segment (repeatable)")
	cmd.Flags().StringArrayVar(
		&flags.disabledSkills,
		agentDisableSkillFlag,
		nil,
		"Disabled skill name (repeatable)",
	)
}

func createAgentRequestFromFlags(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	name string,
	flags *agentDefinitionFlags,
) (contract.CreateAgentRequest, error) {
	name, err := normalizePublicAgentName(name)
	if err != nil {
		return contract.CreateAgentRequest{}, err
	}
	if err := validateAgentKindFlag(cmd, flags); err != nil {
		return contract.CreateAgentRequest{}, err
	}
	prompt, _, err := agentPromptFromFlags(cmd, flags, true)
	if err != nil {
		return contract.CreateAgentRequest{}, err
	}
	if err := validateAgentReasoningEffort(flags.reasoningEffort); err != nil {
		return contract.CreateAgentRequest{}, err
	}
	speed, err := parseAgentSpeedFlag(flags.speed)
	if err != nil {
		return contract.CreateAgentRequest{}, err
	}
	acpOptions, err := parseACPFlags(flags.acpOptions, flags.acpToggles)
	if err != nil {
		return contract.CreateAgentRequest{}, err
	}
	workspace, err := resolveWorkspaceFlagOverride(cmd, deps, client, false)
	if err != nil {
		return contract.CreateAgentRequest{}, err
	}
	scope := contract.AgentCreateScopeGlobal
	if workspace != "" {
		scope = contract.AgentCreateScopeWorkspace
	}
	disabledSkills := normalizeAgentFlagValues(flags.disabledSkills)
	var skills *contract.CreateAgentSkillsConfig
	if len(disabledSkills) > 0 {
		skills = &contract.CreateAgentSkillsConfig{Disabled: disabledSkills}
	}
	request := contract.CreateAgentRequest{
		Scope:     scope,
		Workspace: workspace,
		Agent: contract.CreateAgentPayload{
			Name:            name,
			MCPServers:      agentMCPReferencesFromFlags(flags.mcpServers),
			Provider:        strings.TrimSpace(flags.provider),
			Command:         strings.TrimSpace(flags.command),
			Model:           strings.TrimSpace(flags.model),
			ReasoningEffort: contract.ReasoningEffort(strings.TrimSpace(flags.reasoningEffort)),
			Speed:           speed,
			ACPOptions:      acpOptions,
			Tools:           normalizeAgentFlagValues(flags.tools),
			Toolsets:        normalizeAgentFlagValues(flags.toolsets),
			DenyTools:       normalizeAgentFlagValues(flags.denyTools),
			Permissions:     contract.SettingsPermissionMode(strings.TrimSpace(flags.permissions)),
			CategoryPath:    normalizeAgentFlagValues(flags.categoryPath),
			Skills:          skills,
			Prompt:          prompt,
		},
	}
	if err := applyAgentIdentityFlags(cmd, &request.Agent, flags); err != nil {
		return contract.CreateAgentRequest{}, err
	}
	request.Agent.Permissions = contract.SettingsPermissionMode(compozyconfig.NewAgentPermissions(
		request.Agent.Kind, string(request.Agent.Permissions), "",
	))
	if err := applyAgentFallbackChainFlags(cmd, &request.Agent, flags); err != nil {
		return contract.CreateAgentRequest{}, err
	}
	return request, nil
}

func updateAgentRequestFromFlags(
	cmd *cobra.Command,
	client agentDefinitionReadClient,
	name string,
	workspace string,
	expectedDigest string,
	flags *agentDefinitionFlags,
) (contract.UpdateAgentRequest, error) {
	name, err := normalizePublicAgentName(name)
	if err != nil {
		return contract.UpdateAgentRequest{}, err
	}
	if cmd.Flags().Changed("kind") {
		if err := validateAgentKindFlag(cmd, flags); err != nil {
			return contract.UpdateAgentRequest{}, err
		}
		current, err := client.GetAgent(cmd.Context(), name, AgentQuery{Workspace: workspace})
		if err != nil {
			return contract.UpdateAgentRequest{}, err
		}
		kind := current.Kind
		if kind == "" {
			kind = compozyconfig.AgentKindOnDemand
		}
		if flags.kind != kind {
			return contract.UpdateAgentRequest{}, fmt.Errorf(
				"agent_kind_immutable: %w",
				compozyconfig.ErrAgentKindImmutable,
			)
		}
	}
	expectedDigest = strings.TrimSpace(expectedDigest)
	if expectedDigest == "" {
		return contract.UpdateAgentRequest{}, cliErrorf("cli: --expected-digest is required")
	}
	current, err := client.GetAgent(cmd.Context(), name, AgentQuery{Workspace: workspace})
	if err != nil {
		return contract.UpdateAgentRequest{}, err
	}
	payload := createAgentPayloadFromRecord(&current)
	if err := applyAgentDefinitionOverrides(cmd, &payload, flags); err != nil {
		return contract.UpdateAgentRequest{}, err
	}
	payload.Name = name
	payload.MCPServers = agentMCPReferencesFromFlags(flags.mcpServers)
	payload.RemoveMCPServers = normalizeAgentFlagValues(flags.removeMCPServers)
	if err := applyAgentFallbackChainFlags(cmd, &payload, flags); err != nil {
		return contract.UpdateAgentRequest{}, err
	}
	return contract.UpdateAgentRequest{
		Workspace:      workspace,
		Agent:          payload,
		ExpectedDigest: expectedDigest,
	}, nil
}

func duplicateAgentRequestFromFlags(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	name string,
	scope string,
	flags *agentDefinitionFlags,
) (contract.DuplicateAgentRequest, error) {
	name, err := normalizePublicAgentName(name)
	if err != nil {
		return contract.DuplicateAgentRequest{}, err
	}
	if err := validateAgentKindFlag(cmd, flags); err != nil {
		return contract.DuplicateAgentRequest{}, err
	}
	createScope, err := parseAgentCreateScope(scope)
	if err != nil {
		return contract.DuplicateAgentRequest{}, err
	}
	workspace, err := resolveWorkspaceFlagOverride(
		cmd,
		deps,
		client,
		createScope == contract.AgentCreateScopeWorkspace,
	)
	if err != nil {
		return contract.DuplicateAgentRequest{}, err
	}
	overrides, err := duplicateAgentOverridesFromFlags(cmd, name, flags)
	if err != nil {
		return contract.DuplicateAgentRequest{}, err
	}
	return contract.DuplicateAgentRequest{
		Name:      name,
		Kind:      flags.kind,
		Scope:     createScope,
		Workspace: workspace,
		Overrides: overrides,
	}, nil
}

func createAgentPayloadFromRecord(agent *AgentRecord) contract.CreateAgentPayload {
	return contract.CreateAgentPayload{
		Name: agent.Name,
		DisplayName: new(
			agent.DisplayName,
		),
		Description:       new(agent.Description),
		Kind:              agent.Kind,
		Appearance:        compozyconfig.CloneAgentAppearance(agent.Appearance),
		Provider:          agent.Provider,
		Command:           agent.Command,
		SessionEnv:        maps.Clone(agent.SessionEnv),
		AutoCompactWindow: agent.AutoCompactWindow,
		LeanEnvironment:   agent.LeanEnvironment,
		Model:             agent.Model,
		ReasoningEffort:   agent.ReasoningEffort,
		Speed:             agent.Speed,
		ACPOptions:        cloneAgentACPOptions(agent.ACPOptions),
		Tools:             cloneStrings(agent.Tools),
		Toolsets:          cloneStrings(agent.Toolsets),
		DenyTools:         cloneStrings(agent.DenyTools),
		Permissions:       contract.SettingsPermissionMode(agent.Permissions),
		CategoryPath:      cloneStrings(agent.CategoryPath),
		Skills:            cloneAgentSkills(agent.Skills),
		FallbackChain:     agentFallbackChainFromRecord(agent.FallbackChain),
		Prompt:            agent.Prompt,
	}
}

func sanitizeProviderChangeSettings(cmd *cobra.Command, payload *contract.CreateAgentPayload) {
	if !cmd.Flags().Changed(agentModelKey) {
		payload.Model = ""
	}
	if !cmd.Flags().Changed(agentCommandKey) {
		payload.Command = ""
	}
	if !cmd.Flags().Changed(agentReasoningEffortKey) {
		payload.ReasoningEffort = ""
	}
	if !cmd.Flags().Changed(runtimeACPOptionFlag) && !cmd.Flags().Changed(runtimeACPToggleFlag) {
		payload.ACPOptions = nil
	}
}

func applyAgentDefinitionOverrides(
	cmd *cobra.Command,
	payload *contract.CreateAgentPayload,
	flags *agentDefinitionFlags,
) error {
	if err := applyAgentIdentityFlags(cmd, payload, flags); err != nil {
		return err
	}
	if cmd.Flags().Changed(cliProviderKey) {
		oldProvider := compozyconfig.CanonicalProviderName(payload.Provider)
		payload.Provider = strings.TrimSpace(flags.provider)
		if compozyconfig.CanonicalProviderName(payload.Provider) != oldProvider {
			sanitizeProviderChangeSettings(cmd, payload)
		}
	}
	if cmd.Flags().Changed(agentCommandKey) {
		payload.Command = strings.TrimSpace(flags.command)
	}
	if cmd.Flags().Changed(agentModelKey) {
		payload.Model = strings.TrimSpace(flags.model)
	}
	if cmd.Flags().Changed(agentReasoningEffortKey) {
		if err := validateAgentReasoningEffort(flags.reasoningEffort); err != nil {
			return err
		}
		payload.ReasoningEffort = contract.ReasoningEffort(strings.TrimSpace(flags.reasoningEffort))
	}
	if cmd.Flags().Changed(agentSpeedField) {
		speed, err := parseAgentSpeedFlag(flags.speed)
		if err != nil {
			return err
		}
		payload.Speed = speed
	}
	if cmd.Flags().Changed(runtimeACPOptionFlag) || cmd.Flags().Changed(runtimeACPToggleFlag) {
		options, err := parseACPFlags(flags.acpOptions, flags.acpToggles)
		if err != nil {
			return err
		}
		payload.ACPOptions = options
	}
	applyAgentAccessOverrides(cmd, payload, flags)
	prompt, changed, err := agentPromptFromFlags(cmd, flags, false)
	if err != nil {
		return err
	}
	if changed {
		payload.Prompt = prompt
	}
	return nil
}

// applyAgentAccessOverrides copies the changed tool, permission, category and skill flags.
func applyAgentAccessOverrides(
	cmd *cobra.Command, payload *contract.CreateAgentPayload, flags *agentDefinitionFlags,
) {
	if cmd.Flags().Changed("tool") {
		payload.Tools = normalizeAgentFlagValues(flags.tools)
	}
	if cmd.Flags().Changed("toolset") {
		payload.Toolsets = normalizeAgentFlagValues(flags.toolsets)
	}
	if cmd.Flags().Changed("deny-tool") {
		payload.DenyTools = normalizeAgentFlagValues(flags.denyTools)
	}
	if cmd.Flags().Changed(configPermissionsKey) {
		payload.Permissions = contract.SettingsPermissionMode(strings.TrimSpace(flags.permissions))
	}
	if cmd.Flags().Changed(agentCategoryKey) {
		payload.CategoryPath = normalizeAgentFlagValues(flags.categoryPath)
	}
	if cmd.Flags().Changed(agentDisableSkillFlag) {
		payload.Skills = &contract.CreateAgentSkillsConfig{
			Disabled: normalizeAgentFlagValues(flags.disabledSkills),
		}
	}
}

func duplicateAgentOverridesFromFlags(
	cmd *cobra.Command,
	name string,
	flags *agentDefinitionFlags,
) (*contract.DuplicateAgentOverrides, error) {
	payload := contract.CreateAgentPayload{Name: name}
	if err := applyAgentDefinitionOverrides(cmd, &payload, flags); err != nil {
		return nil, err
	}
	changed := agentIdentityFlagsChanged(cmd)
	for _, name := range []string{
		cliProviderKey, agentCommandKey, agentModelKey, agentReasoningEffortKey,
		agentSpeedField, runtimeACPOptionFlag, runtimeACPToggleFlag,
		clientToolsPromptKey, "prompt-file", toolToolKey, "toolset", "deny-tool", configPermissionsKey, agentCategoryKey,
		agentDisableSkillFlag,
	} {
		changed = changed || cmd.Flags().Changed(name)
	}
	if !changed {
		return nil, nil
	}
	return &contract.DuplicateAgentOverrides{
		DisplayName:     payload.DisplayName,
		Description:     payload.Description,
		Kind:            payload.Kind,
		Appearance:      payload.Appearance,
		Provider:        payload.Provider,
		Command:         payload.Command,
		Model:           payload.Model,
		ReasoningEffort: payload.ReasoningEffort,
		Speed:           payload.Speed,
		ACPOptions:      cloneAgentACPOptions(payload.ACPOptions),
		Tools:           payload.Tools,
		Toolsets:        payload.Toolsets,
		DenyTools:       payload.DenyTools,
		Permissions:     payload.Permissions,
		CategoryPath:    payload.CategoryPath,
		Skills:          payload.Skills,
		Prompt:          payload.Prompt,
	}, nil
}

func agentPromptFromFlags(
	cmd *cobra.Command,
	flags *agentDefinitionFlags,
	required bool,
) (string, bool, error) {
	promptChanged := cmd.Flags().Changed("prompt")
	fileChanged := cmd.Flags().Changed("prompt-file")
	if promptChanged && fileChanged {
		return "", false, cliErrorf("cli: use either --prompt or --prompt-file, not both")
	}
	if !promptChanged && !fileChanged {
		if required {
			return "", false, cliErrorf("cli: --prompt or --prompt-file is required")
		}
		return "", false, nil
	}
	prompt := strings.TrimSpace(flags.prompt)
	if fileChanged {
		path := strings.TrimSpace(flags.promptFile)
		if path == "" {
			return "", false, cliErrorf("cli: --prompt-file cannot be empty")
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return "", false, wrapCLIError("cli: read prompt file %q", err, path)
		}
		prompt = strings.TrimSpace(string(contents))
	}
	if prompt == "" {
		return "", false, cliErrorf("cli: agent prompt cannot be empty")
	}
	return prompt, true, nil
}

func agentMCPReferencesFromFlags(names []string) []contract.AgentMCPServerInput {
	references := []contract.AgentMCPServerInput{}
	for _, name := range normalizeAgentFlagValues(names) {
		references = append(references, contract.AgentMCPServerInput{Name: name, Reference: true})
	}
	return references
}
