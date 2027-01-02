package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

const (
	restartUserStopReason         = "daemon_stopped_by_user"
	restartResumeFailedReason     = "resume_failed"
	restartArchivedReason         = "archived"
	restartBindingUnknownReason   = "binding_unknown"
	restartDisabledReason         = "disabled"
	restartInstanceInactiveReason = "instance_inactive"
	restartParentStoppedReason    = "parent_stopped"
	restartSpawnBudgetReason      = "spawn_budget"
	restartAttemptLimitReason     = "restart_limit"
)

// QualifyRestartContinuation lets Loop recovery pause an ineligible action before lease recovery.
func (m *Manager) QualifyRestartContinuation(ctx context.Context, id string) (bool, error) {
	return m.qualifyRestartContinuation(ctx, id, true)
}

func (m *Manager) qualifyRestartContinuation(ctx context.Context, id string, loopAction bool) (bool, error) {
	if m.restartBoot.paused {
		return false, nil
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return false, err
	}
	checkpoint, pending, err := m.pendingRestartCheckpoint(ctx, &meta)
	if err != nil || !pending {
		return false, err
	}
	reason, err := m.restartSkipReason(ctx, &meta, checkpoint)
	if err != nil {
		// A Loop owns its execution lease. Its node must pause instead of entering the session retry pool.
		if fault, ok := errors.AsType[*restartFault](err); loopAction && ok && ctx.Err() == nil {
			return false, m.skipRestartContinuation(ctx, &meta, checkpoint, fault.reason)
		}
		return false, err
	}
	if reason != "" {
		return false, m.skipRestartContinuation(ctx, &meta, checkpoint, reason)
	}
	return true, nil
}

func (m *Manager) restartSkipReason(
	ctx context.Context, meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint,
) (string, error) {
	return m.restartClaimReason(ctx, meta, checkpoint, "boot")
}

func (m *Manager) restartClaimReason(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
	actor string,
) (string, error) {
	if checkpoint.Reason != "" && !restartOverride(actor, checkpoint.Reason) {
		return checkpoint.Reason, nil
	}
	if restartTooOld(m.restartBoot.at, checkpoint.InterruptedAt, m.restartMaxAge) &&
		!restartOverride(actor, "interruption_too_old") {
		return "interruption_expired", nil
	}
	if restartFailureRequiresOperator(meta.Failure) {
		return restartAgentFailureReason, nil
	}
	if PromptDelivery(checkpoint.Delivery).isCommand() {
		return restartMaintenanceCommandReason, nil
	}
	if !sameRestartBinding(checkpoint, meta) {
		return restartBindingChangedReason, nil
	}
	workspace, err := m.resolveResumeWorkspace(ctx, meta)
	if err != nil {
		if reason := restartWorkspaceRefusal(err); reason != "" {
			return reason, nil
		}
		return "", &restartFault{reason: restartWorkspaceUnavailableReason, cause: err}
	}
	cfg := workspace.Config.Session.Restart
	if !cfg.AutoContinue && !restartOverride(actor, restartDisabledReason) {
		return restartDisabledReason, nil
	}
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, meta.ID); err != nil {
		if errors.Is(err, ErrSessionArchived) {
			return restartArchivedReason, nil
		}
		return "", &restartFault{reason: "archive_unavailable", cause: err}
	}
	if reason, err := m.restartRuntimeSkipReason(ctx, meta, checkpoint, &workspace); err != nil || reason != "" {
		return reason, err
	}
	if reason, err := m.restartLimitReason(
		ctx,
		meta,
		cfg,
	); err != nil ||
		reason != "" && !restartOverride(actor, reason) {
		return reason, err
	}
	return m.restartSpawnSkipReason(ctx, meta)
}

func restartWorkspaceRefusal(err error) string {
	switch {
	case errors.Is(err, store.ErrWorkspaceArchived):
		return restartArchivedReason
	case errors.Is(err, workspacepkg.ErrWorkspaceRootMissing):
		return restartDirectoryMissingReason
	default:
		return ""
	}
}

func (m *Manager) restartWorkerExpired(lineage *store.SessionLineage) bool {
	return lineage.TTLExpiresAt == nil || !lineage.TTLExpiresAt.After(m.now())
}

func (m *Manager) restartSpawnSkipReason(ctx context.Context, meta *store.SessionMeta) (string, error) {
	if normalizeSessionType(Type(meta.SessionType)) != SessionTypeSpawned {
		return "", nil
	}
	if !restartResumeOwns(SessionTypeSpawned, meta.Lineage) {
		// Delegated children enter through their service's recovery owner, which enforces
		// their turn lifetime instead of the long-lived worker TTL and spawn budget.
		return "", nil
	}
	lineage := meta.Lineage
	if m.restartWorkerExpired(lineage) {
		waiting, err := m.hasPendingQuotaWait(ctx, meta.ID)
		if err != nil {
			return "", err
		}
		if !waiting {
			return sessionStateExpired, nil
		}
	}
	parent, err := m.Status(ctx, lineage.ParentSessionID)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return "", err
	}
	parentStopped := parent == nil || (parent.State != StateActive && parent.State != StateStarting)
	var governance spawnGovernance
	if parent == nil {
		// Independent workers retain their accepted bounds even after the parent is removed.
		parent = &Info{ID: lineage.ParentSessionID, Lineage: &store.SessionLineage{SpawnBudget: lineage.SpawnBudget}}
		governance = spawnGovernance{rootID: lineage.RootSessionID, depth: max(0, lineage.SpawnDepth-1)}
	} else {
		governance, err = m.spawnGovernanceForParent(ctx, parent)
		if err != nil {
			return "", err
		}
	}
	budget := m.effectiveSpawnBudget(store.NormalizeSessionLineage(parent.ID, parent.Lineage).SpawnBudget)
	if governance.depth+1 > budget.MaxDepth {
		return restartSpawnBudgetReason, nil
	}
	if err := m.validateSpawnCaps(ctx, parent, governance, budget, meta.WorkspaceID); err != nil {
		if errors.Is(err, ErrSpawnLimitExceeded) {
			return restartSpawnBudgetReason, nil
		}
		return "", err
	}
	// Report a stopped parent only after every other check, so monitor recovery can safely
	// reopen a required shutdown-stopped parent without reviving one for an ineligible child.
	if lineage.AutoStopOnParent && parentStopped {
		return restartParentStoppedReason, nil
	}
	return "", nil
}

// restartFailureRequiresOperator reports whether a failure retained on an interrupted session
// records a genuine agent failure. Launch, handshake, deadline and cancellation failures, and a
// transport loss outside a prompt, come from the infrastructure that starts a provider (hosted MCP
// bind, adapter prepare or initialize, a start canceled by daemon shutdown). They say nothing about
// the interrupted turn, so continuation proceeds and the successful resume clears them.
func restartFailureRequiresOperator(failure *store.SessionFailure) bool {
	if failure == nil || failure.IsZero() {
		return false
	}
	switch failure.Kind {
	case store.FailureStartup, store.FailureHandshake, store.FailureTimeout, store.FailureCanceled:
		return false
	case store.FailureTransport:
		return failure.ReasonCode == store.FailureReasonPromptStreamIncomplete ||
			failure.ReasonCode == store.FailureReasonPromptDeliveryReadFailed
	default:
		return true
	}
}

func (m *Manager) restartRuntimeSkipReason(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	worktree, root, err := m.resolveSessionWorktree(ctx, workspace.ID, meta.WorktreeIDValue())
	if err != nil {
		if errors.Is(err, worktreepkg.ErrMissing) || errors.Is(err, worktreepkg.ErrNotFound) ||
			errors.Is(err, os.ErrNotExist) {
			return restartWorktreeMissingReason, nil
		}
		return "", &restartFault{reason: "worktree_unavailable", cause: err}
	}
	if worktree != checkpoint.WorktreeID {
		return restartWorktreeChangedReason, nil
	}
	if root == "" {
		root = workspace.RootDir
	}
	cwd, err := resumeSessionCWD(meta, root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return restartDirectoryMissingReason, nil
		}
		return "", &restartFault{reason: "directory_unavailable", cause: err}
	}
	if cwd != checkpoint.CWD {
		return restartWorktreeChangedReason, nil
	}
	return m.restartRouteSkipReason(ctx, meta, checkpoint, workspace, cwd)
}

func (m *Manager) restartRouteSkipReason(
	ctx context.Context, meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint,
	workspace *workspacepkg.ResolvedWorkspace, cwd string,
) (string, error) {
	spec, err := sessionStartSpecFromMeta(meta, workspace, cwd)
	if err != nil {
		return "", &restartFault{reason: restartRuntimeUnavailableReason, cause: err}
	}
	spec.startAction, spec.acpSessionID = sessionStartActionResume, derefString(meta.ACPSessionID)
	spec.acceptedRoute = store.CloneSessionAcceptedRoute(meta.AcceptedRoute)
	if err := m.pinRestartRuntime(ctx, &spec, &checkpoint); err != nil {
		if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
			return refusal.Reason, nil
		}
		return "", &restartFault{reason: restartRuntimeUnavailableReason, cause: err}
	}
	runtime, err := m.resolveSessionStartRuntime(ctx, &spec, true)
	if err != nil {
		if errors.Is(err, compozyconfig.ErrProviderDisabled) {
			return restartDisabledReason, nil
		}
		return "", &restartFault{reason: "route_unavailable", cause: err}
	}
	if spec.acceptedRoute == nil || spec.resumeReplayReason == acceptedRouteMissingReason {
		return restartRouteChangedReason, nil
	}
	if string(m.startPermissions(startSpecPermissions(&spec, runtime.agent.Permissions))) != checkpoint.Permissions {
		return restartPermissionsChangedReason, nil
	}
	digest, err := restartPolicyDigest(runtime.agentDef)
	if err != nil {
		return "", err
	}
	if checkpoint.PolicyDigest != "" && digest != checkpoint.PolicyDigest {
		return restartPermissionsChangedReason, nil
	}
	return "", nil
}

func (m *Manager) restartLimitReason(
	ctx context.Context, meta *store.SessionMeta, cfg compozyconfig.SessionRestartConfig,
) (string, error) {
	attempts, err := m.Events(ctx, meta.ID, store.EventQuery{Type: restartAttemptEvent,
		Since: m.now().Add(-cfg.Window), Limit: cfg.MaxAttempts})
	if err != nil {
		return "", fmt.Errorf("session: read restart attempts: %w", err)
	}
	if len(attempts) >= cfg.MaxAttempts {
		return restartAttemptLimitReason, nil
	}
	return "", nil
}

func sameRestartBinding(checkpoint store.SessionRestartCheckpoint, meta *store.SessionMeta) bool {
	if checkpoint.WorktreeID != meta.WorktreeIDValue() || checkpoint.CWD != meta.CWDValue() ||
		checkpoint.Permissions != meta.EffectivePermissionsValue() {
		return false
	}
	left, right := checkpoint.Route, meta.AcceptedRoute
	if left == nil || right == nil {
		return false
	}
	return strings.TrimSpace(left.Provider) == strings.TrimSpace(right.Provider) &&
		left.CommandFingerprint == right.CommandFingerprint && left.AuthMode == right.AuthMode &&
		left.HomePolicy == right.HomePolicy
}

func restartTooOld(boot, interrupted time.Time, maxAge time.Duration) bool {
	return !interrupted.IsZero() && boot.Sub(interrupted) >= maxAge
}

// A live selection can replace the effective model while the running turn still uses its original settings.
func (m *Manager) pinRestartRuntime(
	ctx context.Context, spec *sessionStartSpec, checkpoint *store.SessionRestartCheckpoint,
) error {
	if checkpoint == nil || checkpoint.Route == nil || checkpoint.TurnID == "" {
		return nil
	}
	spec.restartRuntimePinned = true
	runtime := runtimeSelectionFromSessionStore(checkpoint.Runtime)
	if runtime == nil {
		if checkpoint.RuntimeRevision == spec.runtimeSelectionRevision {
			return nil
		}
		var err error
		runtime, err = m.legacyRestartRuntime(ctx, spec.sessionID, checkpoint)
		if err != nil {
			return err
		}
	}
	if runtime == nil || runtime.Provider != checkpoint.Route.Provider {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	spec.model, spec.reasoningEffort = runtime.Model, runtime.ReasoningEffort
	spec.speed, spec.acpOptions = runtime.Speed, runtime.ACPOptions
	return nil
}

// Older checkpoints omit the effective runtime. A request cannot prove which fallback settings were accepted.
func (m *Manager) legacyRestartRuntime(
	ctx context.Context, id string, checkpoint *store.SessionRestartCheckpoint,
) (*RuntimeSelection, error) {
	if checkpoint.Route.Attempt > 0 {
		return nil, nil
	}
	// A steer can share the turn ID. The first input owns the runtime, including
	// when a quota replay carries an input recorded under the refused turn.
	inputs, err := m.TurnEvents(ctx, id, store.EventQuery{
		TurnID: checkpoint.TurnID, Forward: true, TopLevelOnly: true, Limit: 1,
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry},
	})
	if err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	return recordedPromptRuntime(inputs[0])
}
