package daemon

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type checkInPolicyStore interface {
	BoundRequiredReads(context.Context, string, string) ([]heartbeat.RequiredReadSpec, error)
	CheckInSessionBinding(context.Context, string) (string, string, string, error)
	Get(context.Context, string) (agentinstance.Instance, error)
	WakeState(context.Context, string) (heartbeat.InstanceWakeState, error)
	ApprovedAuthority(context.Context, string, string) (string, error)
}

func (r *nativeToolPolicyResolver) resolveCheckInPolicy(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	info *session.Info,
	scope toolspkg.Scope,
	workspace *workspacepkg.ResolvedAgentConfig,
	cfg *compozyconfig.Config,
) error {
	policy := &toolspkg.CheckInPolicy{
		Disabled:      cfg.Agents.AlwaysOn.CheckInTools == hookActionDisabled,
		InstanceID:    info.InstanceID,
		MaxToolCalls:  cfg.Agents.AlwaysOn.CheckInMaxToolCalls,
		MaxWriteCalls: cfg.Agents.AlwaysOn.CheckInMaxWriteCalls,
	}
	inputs.CheckIn = policy
	inputs.ApprovalAvailable = false
	repo, ok := r.instanceCallers.(checkInPolicyStore)
	if !ok || info.ID == "" {
		policy.Disabled = true
		policy.Unbound = true
		return nil
	}
	build, capturing := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild)
	instanceID, occurrence, mode, err := repo.CheckInSessionBinding(ctx, info.ID)
	if err != nil {
		return err
	}
	if instanceID == "" {
		caller, err := r.instanceCallers.InstanceCaller(ctx, info.ID)
		if err != nil {
			return err
		}
		instanceID = caller.InstanceID
	}
	if capturing && (info.ID != build.id || instanceID != build.policy.instance.InstanceID ||
		occurrence != build.policy.instance.OccurrenceID) {
		build.mismatch.Store(true)
	}
	if instanceID == "" || occurrence == "" {
		policy.Disabled = true
		policy.Unbound = true
		return nil
	}
	policy.InstanceID = instanceID
	policy.OccurrenceID = occurrence
	instance, err := repo.Get(ctx, instanceID)
	if err != nil {
		return err
	}
	if err := r.applyCheckInAuthority(ctx, policy, info, workspace, cfg, repo); err != nil {
		return err
	}
	policy.Mode = mode
	if mode != heartbeat.CheckModeRun {
		policy.RequiredReads, err = repo.BoundRequiredReads(ctx, instanceID, occurrence)
		if err != nil {
			return err
		}
	}
	r.applyFollowUpReads(policy, info.ID)
	restrictCheckInWrites(policy)
	if capturing && instance.MainSessionID != build.mainID {
		build.mismatch.Store(true)
	}
	return r.bindMainCheckInCeiling(ctx, policy, instance.MainSessionID, scope)
}

func restrictCheckInWrites(policy *toolspkg.CheckInPolicy) {
	if !policy.AllowsApprovedWrites() {
		policy.AllowWrites = nil
		policy.MaxWriteCalls = 0
		policy.AuthorityApproved = false
	}
}

func (r *nativeToolPolicyResolver) applyFollowUpReads(policy *toolspkg.CheckInPolicy, sessionID string) {
	if owner, ok := r.sessions.(interface {
		FollowUpReads(string) *heartbeat.FollowUpReads
	}); ok {
		if reads := owner.FollowUpReads(sessionID); reads != nil {
			policy.RequiredReads = append(policy.RequiredReads, reads.Rules...)
			policy.ObserveRead = reads.Observe
		}
	}
}

func (r *nativeToolPolicyResolver) applyCheckInAuthority(
	ctx context.Context,
	policy *toolspkg.CheckInPolicy,
	info *session.Info,
	workspace *workspacepkg.ResolvedAgentConfig,
	cfg *compozyconfig.Config,
	repo checkInPolicyStore,
) error {
	agent, err := r.resolveAgent(ctx, info.AgentName, workspace)
	if err != nil {
		return err
	}
	authored, digest, dir, err := r.cachedAuthorityPolicy(ctx, agent, info, workspace, cfg)
	if err != nil {
		if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok {
			build.mismatch.Store(true)
		}
		return nil
	}
	approved, err := repo.ApprovedAuthority(ctx, info.ProfileID, dir)
	if err != nil {
		if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok {
			build.mismatch.Store(true)
		}
		return nil
	}
	if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok {
		build.checkApprovedAuthority(info, dir, approved)
	}
	if digest != "" && approved == digest {
		policy.AuthorityApproved = true
		policy.AllowWrites = authored.Frontmatter.CheckIns.AllowWrites
		if v := authored.Frontmatter.CheckIns.MaxToolCalls; v != nil && *v < policy.MaxToolCalls {
			policy.MaxToolCalls = *v
		}
		if v := authored.Frontmatter.CheckIns.MaxWriteCalls; v != nil && *v < policy.MaxWriteCalls {
			policy.MaxWriteCalls = *v
		}
	}
	return nil
}

func (r *nativeToolPolicyResolver) bindMainCheckInCeiling(
	ctx context.Context,
	policy *toolspkg.CheckInPolicy,
	mainSessionID string,
	scope toolspkg.Scope,
) error {
	if mainSessionID == "" {
		policy.NoMainSession = true
		return nil
	}
	mainScope := scope
	mainScope.SessionID = mainSessionID
	mainInputs, err := r.Resolve(ctx, mainScope)
	if err != nil {
		return err
	}
	mainInputs.ApprovalAvailable = true
	catalog, err := builtintools.ToolsetCatalog()
	if err != nil {
		return err
	}
	descriptors := builtintools.NativeDescriptors()
	ids := make([]toolspkg.ToolID, 0, len(descriptors)+1)
	for _, d := range descriptors {
		ids = append(ids, d.ID)
	}
	mainEvaluator, err := toolspkg.NewEffectivePolicyEvaluator(mainInputs, catalog, ids)
	if err != nil {
		return err
	}
	ceilingInputs := mainInputs
	if ceilingInputs.SystemPermissionMode != toolspkg.PermissionModeDenyAll {
		ceilingInputs.SystemPermissionMode = toolspkg.PermissionModeApproveAll
	}
	ceilingEvaluator, err := toolspkg.NewEffectivePolicyEvaluator(ceilingInputs, catalog, ids)
	if err != nil {
		return err
	}
	evaluate := func(callCtx context.Context, d toolspkg.Descriptor, input json.RawMessage, readsOnly bool) bool {
		if callCtx.Err() != nil {
			return false
		}
		evaluator := mainEvaluator
		if readsOnly && toolspkg.AccessOf(d) == toolspkg.AccessWrite {
			evaluator = ceilingEvaluator
		}
		decision, err := evaluator.EvaluateInput(d, input)
		if err != nil || !decision.Callable {
			return false
		}
		if !decision.ApprovalRequired {
			return true
		}
		return r.checkInApprovalAllows(callCtx, mainScope, d, input)
	}
	policy.Ceiling = func(d toolspkg.Descriptor, input json.RawMessage) bool { return evaluate(ctx, d, input, true) }
	policy.RunsUnattended = func(callCtx context.Context, d toolspkg.Descriptor, input json.RawMessage) bool {
		if sessions, ok := r.sessions.(interface{ TriageRepair(string) bool }); ok &&
			sessions.TriageRepair(scope.SessionID) {
			return false
		}
		return evaluate(callCtx, d, input, false)
	}
	return nil
}

func (r *nativeToolPolicyResolver) applyAgentMCPReadAuthority(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	info *session.Info,
	workspace *workspacepkg.ResolvedAgentConfig,
	cfg *compozyconfig.Config,
) error {
	agent, err := r.resolveAgent(ctx, info.AgentName, workspace)
	if err != nil {
		return err
	}
	overrides := heartbeat.AuthorityOverrides(agent.MCPServers)
	if len(overrides) == 0 {
		return nil
	}
	policy := &toolspkg.CheckInPolicy{}
	repo, ok := r.instanceCallers.(checkInPolicyStore)
	approved := false
	if ok {
		if err := r.applyCheckInAuthority(ctx, policy, info, workspace, cfg, repo); err != nil {
			return err
		}
		approved = policy.AuthorityApproved
	}
	inputs.MCPReadOnlyTools = map[string]bool{}
	for server, names := range overrides {
		for _, name := range names {
			id, err := toolspkg.Canonicalize(server, name)
			if err != nil {
				slog.WarnContext(ctx, "mcp_read_only_override_invalid", "agent_name", info.AgentName,
					"session_id", info.ID, "server", server, "tool", name, "error", err)
				continue
			}
			inputs.MCPReadOnlyTools[string(id)] = approved
		}
	}
	return nil
}

func (r *nativeToolPolicyResolver) applyResolvedMCPReadAuthority(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	info *session.Info,
	resolvedScope toolspkg.Scope,
	resolvedWorkspace *workspacepkg.ResolvedAgentConfig,
	cfg *compozyconfig.Config,
) error {
	if resolvedScope.AgentName != "" &&
		workspaceaccess.ActorKind(resolvedScope.ActorKind) != workspaceaccess.ActorDaemon {
		authorityInfo := info
		if authorityInfo == nil {
			authorityInfo = &session.Info{
				AgentName:   resolvedScope.AgentName,
				ProfileID:   resolvedScope.ProfileID,
				WorkspaceID: resolvedScope.WorkspaceID,
			}
		}
		if err := r.applyAgentMCPReadAuthority(ctx, inputs, authorityInfo, resolvedWorkspace, cfg); err != nil {
			return err
		}
	}
	return nil
}

func (r *nativeToolPolicyResolver) checkInApprovalAllows(
	ctx context.Context, scope toolspkg.Scope, descriptor toolspkg.Descriptor, input json.RawMessage,
) bool {
	if r.approvalGrants == nil {
		return false
	}
	key, err := toolApprovalGrantKey(scope, toolspkg.CallRequest{
		Input: toolspkg.ApprovalOperationInput(descriptor, input),
	}, descriptor.ID)
	if err != nil {
		return false
	}
	if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok && r.approvalProjection != nil {
		allowed, err := r.approvalProjection.CheckInApprovalDecision(ctx, key)
		if err == nil {
			build.checkApprovalDecision(key, allowed)
			return allowed
		}
		build.mismatch.Store(true)
	}
	grant, found, err := r.approvalGrants.LookupApprovalGrant(ctx, key)
	return err == nil && found && grant.Decision == toolspkg.ApprovalGrantAllow
}
