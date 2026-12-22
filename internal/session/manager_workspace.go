package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/retired"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// ErrCreateScopeConflict rejects project selectors supplied with explicit User scope.
var ErrCreateScopeConflict = errors.New("session_create_scope_conflict")

// ErrCoordinatorSessionRetired reports that a historical coordinator session cannot be resumed.
var ErrCoordinatorSessionRetired = errors.New("coordinator_session_retired")

const (
	sessionDefaultProfileName     = "default"
	coordinatorReadFallback       = "general"
	coordinatorReadFallbackPrompt = "Historical coordinator session read-only fallback."
)

// ValidateSessionResumable reports whether a persisted session type remains resumable.
func ValidateSessionResumable(sessionType Type) error {
	if normalizeSessionType(sessionType) == SessionTypeCoordinator {
		return fmt.Errorf(
			"%w: historical coordinator sessions are read-only after %s",
			ErrCoordinatorSessionRetired,
			retired.RemovalVersion,
		)
	}
	return nil
}

func resolveStoredSessionWorkspace(
	ctx context.Context,
	meta *store.SessionMeta,
	resolver workspacepkg.RuntimeResolver,
	profileNames ProfileNameResolver,
) (workspacepkg.ResolvedWorkspace, error) {
	if meta == nil {
		return workspacepkg.ResolvedWorkspace{}, errors.New("session: session metadata is required")
	}
	if resolver == nil {
		return workspacepkg.ResolvedWorkspace{}, errors.New("session: workspace resolver is required")
	}

	workspaceID := strings.TrimSpace(meta.WorkspaceID)
	if workspaceID == "" {
		return resolveUserWorkspace(ctx, resolver, meta.ProfileID)
	}

	resolved, err := resolveWorkspaceForProfile(ctx, resolver, profileNames, workspaceID, meta.ProfileID)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, fmt.Errorf(
			"session: resolve workspace %q for session %q: %w",
			workspaceID,
			meta.ID,
			err,
		)
	}
	return resolved, nil
}

func (m *Manager) resolveCreateWorkspace(
	ctx context.Context,
	opts *CreateOpts,
) (workspacepkg.ResolvedWorkspace, error) {
	resolver, err := m.requireWorkspaceResolver()
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}

	workspaceRef := strings.TrimSpace(opts.Workspace)
	workspacePath := strings.TrimSpace(opts.WorkspacePath)
	if opts.Scope == workspacepkg.ScopeUser {
		if workspaceRef != "" || workspacePath != "" || opts.Worktree != "" || opts.CWD != "" {
			return workspacepkg.ResolvedWorkspace{}, errors.Join(ErrValidation, ErrCreateScopeConflict)
		}
		return resolveUserWorkspace(ctx, resolver, normalizeCreateProfileID(opts.ProfileID))
	}
	if workspacepkg.ParseRef(workspaceRef).Kind == workspacepkg.RefUser {
		if workspacePath != "" || opts.Worktree != "" || opts.CWD != "" {
			return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrUserScopeWorktreeUnsupported
		}
		return resolveUserWorkspace(ctx, resolver, normalizeCreateProfileID(opts.ProfileID))
	}

	switch {
	case workspaceRef == "" && workspacePath == "":
		return workspacepkg.ResolvedWorkspace{}, errors.New("session: workspace or workspace path is required")
	case workspaceRef != "" && workspacePath != "":
		return workspacepkg.ResolvedWorkspace{}, errors.New(
			"session: workspace and workspace path are mutually exclusive",
		)
	case workspacePath != "":
		return m.resolveCreateWorkspacePath(ctx, resolver, workspacePath, opts.ProfileID)
	default:
		resolved, err := resolveWorkspaceForProfile(ctx, resolver, m.profileNames, workspaceRef, opts.ProfileID)
		if err != nil {
			return workspacepkg.ResolvedWorkspace{}, fmt.Errorf("session: resolve workspace %q: %w", workspaceRef, err)
		}
		return resolved, nil
	}
}

// resolveCreateWorkspacePath registers or resolves a workspace path for the creating profile.
func (m *Manager) resolveCreateWorkspacePath(
	ctx context.Context,
	resolver workspacepkg.RuntimeResolver,
	workspacePath string,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	profileResolver, ok := resolver.(workspacepkg.ProfileRegistrationResolver)
	if !ok {
		return workspacepkg.ResolvedWorkspace{}, errors.New(
			"session: workspace resolver does not support profile path registration",
		)
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" || profileID == store.DefaultProfileID {
		resolved, err := profileResolver.ResolveOrRegisterForProfile(ctx, workspacePath, sessionDefaultProfileName)
		if err != nil {
			return workspacepkg.ResolvedWorkspace{}, fmt.Errorf(
				"session: resolve default profile workspace path %q: %w", workspacePath, err,
			)
		}
		applyDefaultProfileIdentity(&resolved)
		return requireActiveResolvedWorkspace(&resolved)
	}
	profileName, err := resolveProfileName(ctx, m.profileNames, profileID)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	resolved, err := profileResolver.ResolveOrRegisterForProfile(ctx, workspacePath, profileName)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, fmt.Errorf(
			"session: resolve profile workspace path %q: %w", workspacePath, err,
		)
	}
	resolved.ProfileID = profileID
	return requireActiveResolvedWorkspace(&resolved)
}

func (m *Manager) resolveResumeWorkspace(
	ctx context.Context,
	meta *store.SessionMeta,
) (workspacepkg.ResolvedWorkspace, error) {
	if meta != nil {
		if err := ValidateSessionResumable(Type(meta.SessionType)); err != nil {
			return workspacepkg.ResolvedWorkspace{}, err
		}
	}
	resolver, err := m.requireWorkspaceResolver()
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}

	return resolveStoredSessionWorkspace(ctx, meta, resolver, m.profileNames)
}

// currentConfigResolver resolves identity and current configuration without discovering skills.
type currentConfigResolver interface {
	ResolveCurrentAgentConfig(ctx context.Context, ref, profileName string) (workspacepkg.ResolvedAgentConfig, error)
}

// resolveStoredSessionConfig is resolveResumeWorkspace for callers that read only identity and configuration.
func (m *Manager) resolveStoredSessionConfig(
	ctx context.Context,
	meta *store.SessionMeta,
) (workspacepkg.ResolvedAgentConfig, error) {
	workspaceID := strings.TrimSpace(meta.WorkspaceID)
	resolver, ok := m.workspace.(currentConfigResolver)
	if !ok || workspaceID == "" || workspacepkg.ParseRef(workspaceID).Kind == workspacepkg.RefUser {
		// User scope takes its root directory from the full resolution.
		resolved, err := m.resolveResumeWorkspace(ctx, meta)
		if err != nil {
			return workspacepkg.ResolvedAgentConfig{}, err
		}
		return workspacepkg.ResolvedAgentConfig{
			Workspace: resolved.Workspace, WorkspaceID: resolved.WorkspaceID,
			ProfileID: resolved.ProfileID, ProfileName: resolved.ProfileName,
			Config: resolved.Config, Agents: resolved.Agents,
		}, nil
	}
	if err := ValidateSessionResumable(Type(meta.SessionType)); err != nil {
		return workspacepkg.ResolvedAgentConfig{}, err
	}
	resolved, err := resolveConfigForProfile(ctx, resolver, m.profileNames, workspaceID, meta.ProfileID)
	if err != nil {
		return workspacepkg.ResolvedAgentConfig{}, fmt.Errorf(
			"session: resolve workspace %q for session %q: %w",
			workspaceID,
			meta.ID,
			err,
		)
	}
	return resolved, nil
}

func resolveConfigForProfile(
	ctx context.Context,
	resolver currentConfigResolver,
	profileNames ProfileNameResolver,
	workspaceID string,
	profileID string,
) (workspacepkg.ResolvedAgentConfig, error) {
	profileName := sessionDefaultProfileName
	if profileID = strings.TrimSpace(profileID); profileID != "" && profileID != store.DefaultProfileID {
		var err error
		if profileName, err = resolveProfileName(ctx, profileNames, profileID); err != nil {
			return workspacepkg.ResolvedAgentConfig{}, err
		}
	}
	resolved, err := resolver.ResolveCurrentAgentConfig(ctx, workspaceID, profileName)
	if err != nil {
		return workspacepkg.ResolvedAgentConfig{}, err
	}
	if resolved.ArchivedAt != nil {
		return workspacepkg.ResolvedAgentConfig{}, store.ErrWorkspaceArchived
	}
	return resolved, nil
}

func resolveWorkspaceForProfile(
	ctx context.Context,
	resolver workspacepkg.RuntimeResolver,
	profileNames ProfileNameResolver,
	workspaceRef string,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	if workspacepkg.ParseRef(workspaceRef).Kind == workspacepkg.RefUser {
		return resolveUserWorkspace(ctx, resolver, profileID)
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" || profileID == store.DefaultProfileID {
		profileResolver, ok := resolver.(workspacepkg.ProfileRuntimeResolver)
		if !ok {
			return workspacepkg.ResolvedWorkspace{}, errors.New(
				"session: workspace resolver does not support profile layers",
			)
		}
		resolved, err := profileResolver.ResolveForProfile(
			ctx,
			workspaceRef,
			sessionDefaultProfileName,
		)
		if err != nil {
			return workspacepkg.ResolvedWorkspace{}, err
		}
		applyDefaultProfileIdentity(&resolved)
		return requireActiveResolvedWorkspace(&resolved)
	}
	profileName, err := resolveProfileName(ctx, profileNames, profileID)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	profileResolver, ok := resolver.(workspacepkg.ProfileRuntimeResolver)
	if !ok {
		return workspacepkg.ResolvedWorkspace{}, errors.New(
			"session: workspace resolver does not support profile layers",
		)
	}
	resolved, err := profileResolver.ResolveForProfile(ctx, workspaceRef, profileName)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	resolved.ProfileID = profileID
	return requireActiveResolvedWorkspace(&resolved)
}

func applyDefaultProfileIdentity(resolved *workspacepkg.ResolvedWorkspace) {
	if resolved == nil {
		return
	}
	resolved.ProfileID = store.DefaultProfileID
	resolved.ProfileName = sessionDefaultProfileName
}

func resolveProfileName(ctx context.Context, profileNames ProfileNameResolver, profileID string) (string, error) {
	if profileNames == nil {
		return "", errors.New("session: profile name resolver is required for profile workspace resolution")
	}
	profileName, err := profileNames.ProfileName(ctx, strings.TrimSpace(profileID))
	if err != nil {
		return "", fmt.Errorf("session: resolve profile name %q: %w", strings.TrimSpace(profileID), err)
	}
	return profileName, nil
}

func (m *Manager) requireWorkspaceResolver() (workspacepkg.RuntimeResolver, error) {
	if m.workspace == nil {
		return nil, errors.New("session: workspace resolver is required")
	}
	return m.workspace, nil
}

func resolveWorkspaceAgent(
	agentName string,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
) (compozyconfig.AgentDef, error) {
	target := strings.TrimSpace(agentName)
	if target == "" {
		return compozyconfig.AgentDef{}, errors.New("session: agent name is required")
	}
	if resolvedWorkspace == nil {
		return compozyconfig.AgentDef{}, errors.New("session: resolved workspace is required")
	}

	for _, agent := range resolvedWorkspace.Agents {
		if strings.TrimSpace(agent.Name) != target {
			continue
		}
		return agent, nil
	}

	return compozyconfig.AgentDef{}, fmt.Errorf("%w: %s", workspacepkg.ErrAgentNotAvailable, target)
}

func (m *Manager) resolveWorkspaceAgentArtifacts(
	agentName string,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
) (AgentArtifacts, error) {
	if m != nil && m.agentResolver != nil {
		if resolver, ok := m.agentResolver.(AgentArtifactResolver); ok {
			return resolver.ResolveAgentArtifacts(agentName, resolvedWorkspace)
		}
		agent, err := m.agentResolver.ResolveAgent(agentName, resolvedWorkspace)
		if err != nil {
			return AgentArtifacts{}, err
		}
		return AgentArtifacts{Agent: agent}, nil
	}
	agent, err := resolveWorkspaceAgent(agentName, resolvedWorkspace)
	if err != nil {
		return AgentArtifacts{}, err
	}
	return AgentArtifacts{Agent: agent}, nil
}

func (m *Manager) resolveWorkspaceAgentArtifactsForSession(
	agentName string,
	sessionType Type,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
) (AgentArtifacts, error) {
	artifacts, err := m.resolveWorkspaceAgentArtifacts(agentName, resolvedWorkspace)
	if err == nil {
		return artifacts, nil
	}
	if !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		return AgentArtifacts{}, err
	}

	fallback, ok := builtinSessionAgentDef(agentName, sessionType)
	if !ok {
		return AgentArtifacts{}, err
	}
	return AgentArtifacts{Agent: fallback}, nil
}

func resolveWorkspaceSessionAgentForType(
	agentName string,
	provider string,
	sessionType Type,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
	agentResolver AgentResolver,
) (compozyconfig.ResolvedAgent, error) {
	agentDef, err := resolveWorkspaceSessionAgentDefinition(agentName, sessionType, resolvedWorkspace, agentResolver)
	if err != nil {
		return compozyconfig.ResolvedAgent{}, err
	}
	resolved, err := resolvedWorkspace.Config.ResolveSessionAgent(agentDef, provider)
	if err != nil {
		return compozyconfig.ResolvedAgent{}, err
	}
	resolved.ProfileName = strings.TrimSpace(resolvedWorkspace.ProfileName)
	return resolved, nil
}

func resolveWorkspaceSessionAgentDefinition(
	agentName string,
	sessionType Type,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
	agentResolver AgentResolver,
) (compozyconfig.AgentDef, error) {
	if resolvedWorkspace == nil {
		return compozyconfig.AgentDef{}, errors.New("session: resolved workspace is required")
	}

	var (
		agentDef compozyconfig.AgentDef
		err      error
	)
	if agentResolver != nil {
		agentDef, err = agentResolver.ResolveAgent(agentName, resolvedWorkspace)
	} else {
		agentDef, err = resolveWorkspaceAgent(agentName, resolvedWorkspace)
	}
	if err != nil {
		if !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
			return compozyconfig.AgentDef{}, err
		}
		fallback, ok := builtinSessionAgentDef(agentName, sessionType)
		if !ok {
			return compozyconfig.AgentDef{}, err
		}
		agentDef = fallback
	}

	return agentDef, nil
}

func builtinSessionAgentDef(_ string, sessionType Type) (compozyconfig.AgentDef, bool) {
	if normalizeSessionType(sessionType) != SessionTypeCoordinator {
		return compozyconfig.AgentDef{}, false
	}
	return builtinCoordinatorReadFallback()
}

func builtinCoordinatorReadFallback() (compozyconfig.AgentDef, bool) {
	if def, ok := compozyconfig.BuiltinAgentDef(coordinatorReadFallback); ok {
		return def, true
	}
	return compozyconfig.AgentDef{
		Name:   coordinatorReadFallback,
		Prompt: coordinatorReadFallbackPrompt,
	}, true
}

func resolveUserWorkspace(
	ctx context.Context,
	resolver workspacepkg.RuntimeResolver,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	userResolver, ok := resolver.(workspacepkg.UserRuntimeResolver)
	if !ok {
		return workspacepkg.ResolvedWorkspace{}, errors.New("session: workspace resolver does not support User scope")
	}
	return userResolver.ResolveUser(ctx, normalizeCreateProfileID(profileID))
}

func requireActiveResolvedWorkspace(resolved *workspacepkg.ResolvedWorkspace) (workspacepkg.ResolvedWorkspace, error) {
	if resolved.ArchivedAt != nil {
		return workspacepkg.ResolvedWorkspace{}, store.ErrWorkspaceArchived
	}
	return *resolved, nil
}
