package daemon

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type terminalSessionEnvironment interface {
	SessionEnvironment(context.Context, session.PromptRunIdentity) (config.SessionEnv, error)
}

var _ terminalSessionEnvironment = (*session.Manager)(nil)

func terminalEnvironmentProvider(state *bootState) terminal.EnvironmentProvider {
	return func(ctx context.Context, workspaceID string, actor terminal.Actor) (terminal.LaunchEnvironment, error) {
		if actor.Kind == terminal.ActorKindSystem || actor.Kind == terminal.ActorKindRemoteAgent {
			return terminal.LaunchEnvironment{}, nil
		}
		if state.profiles == nil {
			return terminal.LaunchEnvironment{}, terminal.ErrServiceUnavailable
		}
		profileName, err := state.profiles.ProfileName(ctx, actor.RunScope(workspaceID).ProfileID)
		if err != nil {
			return terminal.LaunchEnvironment{}, err
		}
		declarations, err := terminalEnvironmentDeclarations(ctx, state, workspaceID, profileName, actor)
		if err != nil {
			return terminal.LaunchEnvironment{}, err
		}
		if len(declarations) == 0 {
			return terminal.LaunchEnvironment{}, nil
		}
		if state.providerVault == nil {
			return terminal.LaunchEnvironment{}, terminal.ErrServiceUnavailable
		}
		values, err := providers.ResolveSessionEnv(ctx, declarations, profileName, state.providerVault)
		if err != nil {
			return terminal.LaunchEnvironment{}, err
		}
		result := terminal.LaunchEnvironment{Values: values, Unset: slices.Sorted(maps.Keys(declarations))}
		cleanups := make([]func(), 0, len(values))
		for name, value := range values {
			cleanups = append(cleanups, providers.RegisterSessionEnvRedaction(name, declarations[name], value))
		}
		result.Release = func() {
			for _, cleanup := range cleanups {
				cleanup()
			}
		}
		for name := range declarations {
			if _, present := values[name]; !present {
				state.logger.Info("terminal.session_env.optional_missing", "name", name)
			}
		}
		return result, nil
	}
}

// terminalEnvironmentDeclarations loads active-run declarations for agents or the acting
// profile's project/User declarations for human terminals.
func terminalEnvironmentDeclarations(
	ctx context.Context, state *bootState, workspaceID, profileName string, actor terminal.Actor,
) (config.SessionEnv, error) {
	if actor.Kind == terminal.ActorKindAgent && !actor.IsRelaunch() {
		owner, ok := state.sessions.(terminalSessionEnvironment)
		if !ok {
			return nil, terminal.ErrServiceUnavailable
		}
		source := actor.RunScope(workspaceID)
		return owner.SessionEnvironment(ctx, session.PromptRunIdentity{
			SessionID: actor.SessionID, WorkspaceID: source.WorkspaceID, ProfileID: source.ProfileID,
			RunID: actor.RunID, Generation: actor.Generation,
		})
	}
	var resolved workspace.ResolvedWorkspace
	var err error
	if workspaceID == "" || workspaceID == workspaceaccess.UserSelector {
		resolved, err = state.workspaceResolver.ResolveUser(ctx, actor.ProfileID)
	} else {
		resolved, err = state.workspaceResolver.ResolveForProfile(ctx, workspaceID, profileName)
	}
	if err != nil {
		return nil, err
	}
	agentName, providerName, err := terminalEnvironmentOwner(ctx, state, workspaceID, actor, &resolved)
	if err != nil {
		return nil, err
	}
	var agentDeclarations config.SessionEnv
	for _, agent := range resolved.Agents {
		if agent.Name != agentName {
			continue
		}
		agentDeclarations = agent.SessionEnv
		if strings.TrimSpace(agent.Provider) != "" && !actor.IsRelaunch() {
			providerName = agent.Provider
		}
		break
	}
	if strings.TrimSpace(providerName) == "" {
		return config.MergeSessionEnv(nil, agentDeclarations), nil
	}
	provider, err := resolved.Config.ResolveProvider(providerName)
	if err != nil {
		return nil, err
	}
	return config.MergeSessionEnv(provider.SessionEnv, agentDeclarations), nil
}

func terminalEnvironmentOwner(
	ctx context.Context,
	state *bootState,
	workspaceID string,
	actor terminal.Actor,
	resolved *workspace.ResolvedWorkspace,
) (string, string, error) {
	providerName := resolved.Config.Defaults.Provider
	agentName := resolved.Config.Defaults.Agent
	if actor.IsRelaunch() && actor.Kind == terminal.ActorKindAgent {
		info, err := state.sessions.Status(ctx, actor.SessionID)
		if err != nil {
			return "", "", err
		}
		if info == nil || info.AgentName != actor.ID || info.ProfileID != actor.ProfileID ||
			info.WorkspaceID != workspaceID ||
			info.ArchivedAt != nil ||
			info.ReplacedBySessionID != "" {
			return "", "", terminal.ErrSessionScope
		}
		agentName = actor.ID
		if info.Provider != "" {
			providerName = info.Provider
		}
	}
	return agentName, providerName, nil
}
