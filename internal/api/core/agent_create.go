package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// CreatedAgentDefinition is the normalized result of one shared agent creation.
type CreatedAgentDefinition struct {
	Agent         compozyconfig.AgentDef
	RuntimeConfig compozyconfig.Config
	WorkspaceID   string
	Warnings      []string
}

// CreateAgentFromRequest validates and persists one AGENT.md definition from a
// shared create-agent request. It is the authoring path used by the
// compozy__agent_create native tool.
func CreateAgentFromRequest(
	ctx context.Context,
	req contract.CreateAgentRequest,
	homePaths compozyconfig.HomePaths,
	globalConfig *compozyconfig.Config,
	workspaces WorkspaceService,
	transportName string,
	profileName string,
	vault VaultService,
	recorders ...settingspkg.WorkspaceMCPApprovalRecorder,
) (CreatedAgentDefinition, error) {
	draft, err := createAgentDraftFromRequest(req)
	if err != nil {
		return CreatedAgentDefinition{}, err
	}
	target, err := createAgentDefinitionTargetFor(
		ctx, req, homePaths, globalConfig, workspaces, transportName, profileName,
	)
	if err != nil {
		return CreatedAgentDefinition{}, err
	}
	if err := target.prepareNewAgent(&draft, homePaths, profileName); err != nil {
		return CreatedAgentDefinition{}, err
	}
	var warnings []string
	approval := AgentMCPApprovalContext{WorkspaceID: target.WorkspaceID, ProfileName: profileName, Warnings: &warnings}
	if len(recorders) > 0 {
		approval.Recorder = recorders[0]
	}
	agent, err := writeAgentDefinitionWithMCP(ctx, vault, target.Path, draft, nil, &req.Agent, approval)
	if err != nil {
		return CreatedAgentDefinition{}, err
	}
	return CreatedAgentDefinition{
		Agent:         agent,
		RuntimeConfig: target.Config,
		WorkspaceID:   target.WorkspaceID,
		Warnings:      warnings,
	}, nil
}

func createAgentDraftFromRequest(req contract.CreateAgentRequest) (compozyconfig.AgentDefinitionDraft, error) {
	agent := req.Agent
	if err := (compozyconfig.AgentDef{Kind: agent.Kind}).ValidateIdentity(); errors.Is(
		err,
		compozyconfig.ErrAgentKindInvalid,
	) {
		return compozyconfig.AgentDefinitionDraft{}, errors.Join(compozyconfig.ErrInvalidAgentDefinition, err)
	}
	agentName := compozyconfig.NormalizeAgentName(agent.Name)
	if agentName == "" {
		return compozyconfig.AgentDefinitionDraft{}, errors.Join(
			errCreateAgentRequestInvalid,
			errors.New("agent.name is required"),
		)
	}
	if err := compozyconfig.ValidateAuthoredAgentName(agentName); err != nil {
		return compozyconfig.AgentDefinitionDraft{}, errors.Join(
			errCreateAgentRequestInvalid,
			compozyconfig.ErrInvalidAgentDefinition,
			err,
		)
	}
	if strings.TrimSpace(agent.Prompt) == "" {
		return compozyconfig.AgentDefinitionDraft{}, errors.Join(
			errCreateAgentRequestInvalid,
			errors.New("agent.prompt is required"),
		)
	}
	if err := session.ValidateReasoningEffort(string(agent.ReasoningEffort)); err != nil {
		return compozyconfig.AgentDefinitionDraft{}, errors.Join(
			errCreateAgentRequestInvalid,
			compozyconfig.ErrInvalidAgentDefinition,
			err,
		)
	}
	disabledSkills := []string(nil)
	if agent.Skills != nil {
		disabledSkills = append([]string(nil), agent.Skills.Disabled...)
	}
	return compozyconfig.AgentDefinitionDraft{
		Name: agentName,
		DisplayName: agentIdentityText(
			agent.DisplayName,
		),
		Description:       agentIdentityText(agent.Description),
		Kind:              agent.Kind,
		Appearance:        compozyconfig.CloneAgentAppearance(agent.Appearance),
		Provider:          agent.Provider,
		Command:           agent.Command,
		SessionEnv:        sessionEnvFromPayload(agent.SessionEnv),
		AutoCompactWindow: agent.AutoCompactWindow,
		LeanEnvironment:   agent.LeanEnvironment,
		Model:             agent.Model,
		ReasoningEffort:   string(agent.ReasoningEffort),
		Speed:             agent.Speed,
		ACPOptions:        agentACPOptionsFromContract(agent.ACPOptions),
		Tools:             append([]string(nil), agent.Tools...),
		Toolsets:          append([]string(nil), agent.Toolsets...),
		DenyTools:         append([]string(nil), agent.DenyTools...),
		WorkspaceAccess:   agent.WorkspaceAccess,
		SessionApproval:   agent.SessionApproval,
		PermissionRules:   permissionRulesFromPayload(agent.PermissionRules),
		Permissions:       string(agent.Permissions),
		Skills:            compozyconfig.AgentSkillsConfig{Disabled: disabledSkills},
		CategoryPath:      append([]string(nil), agent.CategoryPath...),
		FallbackChain:     agentFallbackChainFromContract(agent.FallbackChain),
		Prompt:            agent.Prompt,
	}, nil
}

func validateAgentDraftRuntime(draft compozyconfig.AgentDefinitionDraft, cfg *compozyconfig.Config) error {
	_, agent, err := compozyconfig.RenderAgentDefinition(draft)
	if err != nil {
		return err
	}
	if _, err := cfg.ResolveAgent(agent); err != nil {
		return errors.Join(
			errCreateAgentRequestInvalid,
			fmt.Errorf("agent runtime cannot be resolved in the target scope: %w", err),
		)
	}
	if err := cfg.ValidateAgentFallbackChain(agent); err != nil {
		return errors.Join(errCreateAgentRequestInvalid, compozyconfig.ErrInvalidAgentDefinition, err)
	}
	return nil
}

func createAgentDefinitionPathFor(
	ctx context.Context,
	req contract.CreateAgentRequest,
	homePaths compozyconfig.HomePaths,
	globalConfig *compozyconfig.Config,
	workspaces WorkspaceService,
	transportName string,
) (string, error) {
	target, err := createAgentDefinitionTargetFor(
		ctx, req, homePaths, globalConfig, workspaces, transportName,
	)
	if err != nil {
		return "", err
	}
	return target.Path, nil
}

type createAgentDefinitionTarget struct {
	Path        string
	WorkspaceID string
	Config      compozyconfig.Config
	Agents      []compozyconfig.AgentDef
}

// prepareNewAgent runs only for creates. Updates and copies preserve the authored identity.
func (target *createAgentDefinitionTarget) prepareNewAgent(
	draft *compozyconfig.AgentDefinitionDraft, home compozyconfig.HomePaths, profileName string,
) error {
	draft.Permissions = string(compozyconfig.NewAgentPermissions(draft.Kind, draft.Permissions, ""))
	if err := compozyconfig.ValidateAgentAppearanceForKind(draft.Appearance, draft.Kind); err != nil {
		return errors.Join(compozyconfig.ErrInvalidAgentDefinition, err)
	}
	if err := validateAgentDraftRuntime(*draft, &target.Config); err != nil {
		return err
	}
	if draft.Appearance != nil {
		return nil
	}
	agents := target.Agents
	if target.WorkspaceID == "" {
		// Skip malformed definitions, as the catalog does. Never count a different profile.
		var err error
		agents, _, err = compozyconfig.DiscoverWorkspaceAgentDefs("", nil, home, profileName)
		if err != nil {
			return fmt.Errorf("api: read agent appearances: %w", err)
		}
	}
	draft.Appearance = compozyconfig.NewAgentAppearance(draft.Kind, agents)
	return nil
}

func createAgentDefinitionTargetFor(
	ctx context.Context,
	req contract.CreateAgentRequest,
	homePaths compozyconfig.HomePaths,
	globalConfig *compozyconfig.Config,
	workspaces WorkspaceService,
	transportName string,
	profileNames ...string,
) (createAgentDefinitionTarget, error) {
	name := compozyconfig.NormalizeAgentName(req.Agent.Name)
	switch req.Scope {
	case contract.AgentCreateScopeGlobal:
		var config compozyconfig.Config
		if globalConfig != nil {
			config = *globalConfig
		}
		return createAgentDefinitionTarget{
			Path:   filepath.Join(homePaths.AgentsDir, name, compozyconfig.AgentDefinitionFileName),
			Config: config,
		}, nil
	case contract.AgentCreateScopeWorkspace:
		return workspaceAgentDefinitionTarget(ctx, workspaces, req.Workspace, name, transportName, profileNames)
	default:
		return createAgentDefinitionTarget{}, errors.Join(
			errCreateAgentRequestInvalid,
			fmt.Errorf(
				"scope must be %q or %q",
				contract.AgentCreateScopeWorkspace,
				contract.AgentCreateScopeGlobal,
			),
		)
	}
}

func agentIdentityText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func workspaceAgentDefinitionTarget(
	ctx context.Context, workspaces WorkspaceService, workspace, name, transportName string, profileNames []string,
) (createAgentDefinitionTarget, error) {
	workspaceRef := strings.TrimSpace(workspace)
	if workspaceRef == "" {
		return createAgentDefinitionTarget{}, errors.Join(
			errCreateAgentRequestInvalid,
			errors.New("workspace is required for workspace-scoped agents"),
		)
	}
	if workspaces == nil {
		return createAgentDefinitionTarget{}, fmt.Errorf(
			"%s: %w",
			transportName,
			workspacepkg.ErrWorkspaceResolverUnavailable,
		)
	}
	profileName := ""
	if len(profileNames) > 0 {
		profileName = strings.TrimSpace(profileNames[0])
	}
	resolved, err := resolveWorkspaceAgentProfile(ctx, workspaces, workspaceRef, profileName)
	if err != nil {
		return createAgentDefinitionTarget{}, err
	}
	rootDir := strings.TrimSpace(resolved.RootDir)
	if rootDir == "" {
		return createAgentDefinitionTarget{}, fmt.Errorf(
			"%s: %w",
			transportName,
			workspacepkg.ErrWorkspaceRootMissing,
		)
	}
	profileName = strings.TrimSpace(resolved.ProfileName)
	if profileName == "" {
		return createAgentDefinitionTarget{}, fmt.Errorf(
			"%s: resolved workspace profile is empty",
			transportName,
		)
	}
	return createAgentDefinitionTarget{
		Path: filepath.Join(
			rootDir,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			profileName,
			compozyconfig.AgentsDirName,
			name,
			compozyconfig.AgentDefinitionFileName,
		),
		WorkspaceID: strings.TrimSpace(resolved.ID),
		Config:      resolved.Config,
		Agents:      resolved.Agents,
	}, nil
}
