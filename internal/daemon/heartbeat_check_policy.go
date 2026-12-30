package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/compozy/compozy/internal/backgroundmodel"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/managedsidecar"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func resolveInstanceCheckPolicy(
	ctx context.Context,
	definitions instanceDefinitions,
	resolver heartbeat.PolicyResolver,
	target *heartbeat.CheckTarget,
) error {
	instance := target.Instance
	workspace, err := definitions.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
	if err != nil {
		return err
	}
	agent, err := definitions.agents.ResolveAgent(instance.AgentName, &workspace)
	if errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		target.Gate = "definition_missing"
		return nil
	}
	if err != nil {
		return err
	}
	if agent.Kind != compozyconfig.AgentKindAlwaysOn {
		target.Gate = "definition_not_always_on"
		return nil
	}
	authoring := heartbeat.AuthoringTarget{
		ProfileID:     instance.ProfileID,
		ProfileName:   workspace.ProfileName,
		WorkspaceID:   instance.WorkspaceID,
		WorkspaceRoot: workspace.RootDir,
		AgentName:     instance.AgentName,
		AgentPath:     agent.SourcePath,
		Config:        workspace.Config.Agents.Heartbeat,
		CheckInLimits: &heartbeat.CheckInLimits{
			MaxToolCalls:  workspace.Config.Agents.AlwaysOn.CheckInMaxToolCalls,
			MaxWriteCalls: workspace.Config.Agents.AlwaysOn.CheckInMaxWriteCalls,
		},
	}
	policy, err := resolveTimerPolicy(ctx, resolver, authoring)
	if errors.Is(err, heartbeat.ErrInvalid) || errors.Is(err, heartbeat.ErrPathEscape) {
		target.Gate = "heartbeat_invalid"
		return nil
	}
	if err != nil {
		return err
	}
	// Runtime validation belongs to triage startup, not policy or report-action reads.
	resolveCheckTriageRoute(&workspace.Config, &agent, target)
	if runtime, runtimeErr := workspace.Config.ResolveSessionAgent(agent, ""); runtimeErr == nil {
		target.AgentProvider, target.AgentModel = runtime.Provider, runtime.Model
		target.AgentReasoningEffort = runtime.ReasoningEffort
	}
	target.ReadOnlyTools = heartbeat.AuthorityOverrides(agent.MCPServers)
	target.DefinitionDir = filepath.Dir(agent.SourcePath)
	target.RootDir = workspace.RootDir
	if resolver, ok := definitions.agents.(interface {
		ResolveAgentArtifacts(string, *workspacepkg.ResolvedWorkspace) (session.AgentArtifacts, error)
	}); ok {
		artifacts, err := resolver.ResolveAgentArtifacts(instance.AgentName, &workspace)
		if err != nil {
			return err
		}
		target.UntrustedScripts = artifacts.PackageOwned
	}
	target.Policy = policy
	target.MainPrompting = definitions.sessions.IsPrompting(instance.MainSessionID)
	target.Scope.ProfileID = instance.ProfileID
	target.Scope.WorkspaceID = instance.WorkspaceID
	target.Scope.MainSessionID = instance.MainSessionID
	target.Scope.Unrestricted = instance.GrantCeiling == "unrestricted" && agent.WorkspaceAccess == "unrestricted"
	return nil
}

func resolveCheckTriageRoute(cfg *compozyconfig.Config, agent *compozyconfig.AgentDef, target *heartbeat.CheckTarget) {
	triageProvider := compozyconfig.CanonicalProviderName(cfg.Agents.Heartbeat.TriageProvider)
	if runtime, runtimeErr := cfg.ResolveSessionAgent(*agent, triageProvider); runtimeErr == nil {
		// Recovery runs inside the catalog refresh. Only session creation can query the live catalog.
		if route, routeErr := backgroundmodel.RoleAgent(
			cfg, cfg.Roles.Background, agent, runtime, compozyconfig.RuntimeOverrides{},
		); routeErr == nil {
			runtime = route
		}
		choice := backgroundmodel.SelectTriage(backgroundmodel.Selection{
			Role: cfg.Roles.Background, Provider: runtime.Provider, Model: runtime.Model,
			TriageModel: cfg.Agents.Heartbeat.TriageModels[runtime.Provider],
		})
		target.TriageProvider, target.TriageModel = choice.Provider, choice.Model
	}
}

// timerPolicyRoot contains HEARTBEAT.md by the agent's own directory when the
// definition lives outside the workspace, as every user-level agent does.
func timerPolicyRoot(target heartbeat.AuthoringTarget) string {
	if _, within := managedsidecar.RelativeWithinRoot(target.WorkspaceRoot, target.AgentPath); within {
		return target.WorkspaceRoot
	}
	return filepath.Dir(target.AgentPath)
}

func resolveTimerPolicy(
	ctx context.Context,
	resolver heartbeat.PolicyResolver,
	target heartbeat.AuthoringTarget,
) (heartbeat.ResolvedPolicy, error) {
	var policy heartbeat.ResolvedPolicy
	var found bool
	var err error
	if resolver != nil {
		policy, found, err = resolver.ResolveHeartbeatPolicy(ctx, target)
		if err != nil {
			return policy, err
		}
	}
	if !found {
		policy, err = heartbeat.Resolve(
			ctx,
			heartbeat.ResolveRequest{
				CheckInLimits: target.CheckInLimits,
				AgentPath:     target.AgentPath,
				WorkspaceRoot: timerPolicyRoot(target),
				Config:        target.Config,
			},
		)
		if err != nil {
			return policy, err
		}
	}
	err = finishTimerPolicy(&policy, target)
	return policy, err
}

func finishTimerPolicy(
	policy *heartbeat.ResolvedPolicy,
	target heartbeat.AuthoringTarget,
) error {
	if target.CheckInLimits != nil {
		if err := policy.Frontmatter.CheckIns.ValidateBounds(*target.CheckInLimits); err != nil {
			return fmt.Errorf("%w: %w", heartbeat.ErrInvalid, err)
		}
	}
	policy.Enabled = target.Config.Enabled && (!policy.Present || policy.Frontmatter.Enabled)
	return nil
}
