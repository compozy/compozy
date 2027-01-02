package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// PermissionLimit returns the broadest mode a delegation from parent to target may request.
func (s *subagentService) PermissionLimit(
	ctx context.Context,
	parent *Info,
	target SubagentTarget,
) (SubagentPermissionLimit, error) {
	return s.runtime.PermissionLimit(ctx, parent, target)
}

func (s *subagentService) delegationPermissions(
	ctx context.Context,
	parent *Info,
	req SubagentRequest,
	limit SubagentPermissionLimit,
) (compozyconfig.PermissionMode, store.SessionPermissionPolicy, *store.SessionPermissionPolicy, error) {
	effectiveParent := *parent
	effectiveParent.Lineage = store.CloneSessionLineage(store.NormalizeSessionLineage(parent.ID, parent.Lineage))
	var resolvedParent *store.SessionPermissionPolicy
	if resolver, ok := s.runtime.(MCPAuthorityResolver); ok {
		policy, err := resolver.EffectiveMCPAuthority(WithMCPAuthoritySession(ctx, parent), parent.ID)
		if err != nil {
			return "", store.SessionPermissionPolicy{}, nil, err
		}
		effectiveParent.Lineage.PermissionPolicy = store.FreezePermissionPolicy(policy)
		resolvedParent = &policy
	}
	mode, policy, err := subagentPermissions(&effectiveParent, req, limit)
	if err != nil {
		return "", store.SessionPermissionPolicy{}, nil, &SubagentError{
			Code: "permission_escalation_denied", Message: err.Error(), Err: err,
		}
	}
	// The effective set validates the request; only explicitly named categories become lists.
	if req.Narrowing == nil || req.Narrowing.Tools == nil {
		policy.ToolsMode = store.PermissionInherit
		policy.Tools = store.NormalizeSessionLineage(parent.ID, parent.Lineage).PermissionPolicy.Thaw().Tools
	}
	if req.Narrowing == nil || req.Narrowing.MCPServers == nil {
		policy.MCPServersMode = store.PermissionInherit
		policy.MCPServers = nil
	}
	return mode, policy, resolvedParent, nil
}

func (s *subagentService) resolveDelegationTarget(
	ctx context.Context, parent *Info, req SubagentRequest,
) (subagentResolution, error) {
	limit, err := s.runtime.PermissionLimit(ctx, parent, req.Target)
	if err != nil {
		return subagentResolution{}, fmt.Errorf(
			"session: resolve subagent permission limit: %w",
			err,
		)
	}
	mode, policy, resolvedParent, err := s.delegationPermissions(ctx, parent, req, limit)
	if err != nil {
		return subagentResolution{}, fmt.Errorf(
			"session: resolve subagent delegation policy: %w",
			err,
		)
	}
	target, err := s.runtime.Resolve(ctx, parent, req.Target)
	if err != nil {
		return subagentResolution{}, fmt.Errorf(
			"session: resolve subagent target: %w",
			err,
		)
	}
	if req.Target.ACPOptions == nil {
		target.ACPOptions = RestrictInheritedACPOptions(target.Provider, cmp.Or(mode, limit.Mode), target.ACPOptions)
	}
	return subagentResolution{
		target:    target,
		mode:      mode,
		limit:     limit.Mode,
		policy:    policy,
		authority: resolvedParent,
	}, nil
}

func (s *subagentService) Delegate(ctx context.Context, req SubagentRequest) (result Subagent, resultErr error) {
	req, err := normalizeSubagentRequest(req)
	if err != nil {
		return Subagent{}, err
	}
	snap, err := s.caller(ctx, req.Caller)
	if err != nil {
		return Subagent{}, err
	}
	id := subagentID(req.Caller.SessionID, req.IdempotencyKey)
	defer func() {
		if resultErr != nil {
			s.recordCaseRefusal(ctx, req, id, resultErr)
		}
	}()
	unlock := s.lock(req.Caller.SessionID)
	fingerprint, existing, found, err := s.priorReplay(ctx, &req, id)
	if err != nil {
		unlock()
		return Subagent{}, err
	}
	if found {
		unlock()
		return s.replay(ctx, &existing)
	}
	if s.hasQueuedStart(id) {
		unlock()
		return Subagent{}, ErrSubagentNotFound
	}
	// A saved delegation replayed above outlives its target, so only new work resolves permissions.
	resolution, err := s.resolveDelegationTarget(ctx, snap.Info, req)
	if err != nil {
		unlock()
		return Subagent{}, err
	}
	depth, err := s.depth(ctx, req.Caller.SessionID)
	if err != nil {
		unlock()
		return Subagent{}, err
	}
	defer admission.Track(s.workAdmission)()
	if s.workAdmission != nil {
		if err := s.workAdmission.Check(ctx); err != nil {
			unlock()
			return Subagent{}, err
		}
	}
	release, err := s.pinPrior(ctx, &req, snap.Info.ProfileID, id)
	if err != nil {
		unlock()
		return Subagent{}, err
	}
	row, created, err := s.reserveWithFiles(ctx, &req, snap, &resolution, depth, fingerprint)
	if err != nil || !created || req.Remote != nil {
		release()
	}
	if err != nil {
		unlock()
		if errors.Is(err, store.ErrSubagentIdempotencyConflict) {
			err = invalidSubagent("idempotency_key reused with a different request.")
		}
		return Subagent{}, err
	}
	if !created {
		unlock()
		return s.replay(ctx, &row)
	}
	if req.Remote != nil {
		unlock()
		return s.acceptRemote(ctx, &req, &row)
	}
	start, queued, err := s.scheduleReservedDelegation(ctx, &req, snap.Info, &row, &resolution, release)
	unlock()
	if err != nil {
		defer start.finish()
		return s.failDelegation(ctx, &row, "", err)
	}
	return s.acceptSubagentStart(ctx, req, &row, start, queued)
}

// Transfer the prior pin to the flight while the caller holds the parent lock.
func (s *subagentService) scheduleReservedDelegation(
	ctx context.Context, req *SubagentRequest, parent *Info, row *store.SessionSubagent,
	resolution *subagentResolution, release func(),
) (*subagentStart, bool, error) {
	start := s.prepareDelegationStart(ctx, req, parent, row, resolution)
	finish := start.finish
	start.finish = func() { release(); finish() }
	queued, err := s.scheduleSubagent(ctx, start, resolution.limit)
	return start, queued, err
}

// Register the flight before publishing its reservation under the parent lock.
func (s *subagentService) prepareDelegationStart(
	ctx context.Context, req *SubagentRequest, parent *Info, row *store.SessionSubagent, resolution *subagentResolution,
) *subagentStart {
	finish := s.trackFlight(row.ID)
	s.publish(ctx, row)
	s.runtime.PublishParent(ctx, row.ParentSessionID)
	opts := subagentSpawnOptions(row, resolution.target, resolution.mode, resolution.policy)
	opts.resolvedParentAuthority = resolution.authority
	return &subagentStart{req: *req, parent: parent, row: *row, opts: opts, finish: finish}
}

// launchDelegation isolates and starts the child of a reserved delegation.
func (s *subagentService) launchDelegation(
	ctx context.Context,
	req SubagentRequest,
	parent *Info,
	row *store.SessionSubagent,
	opts *SpawnOpts,
	finishFlight func(),
) (Subagent, error) {
	if err := s.prepareIsolationOpts(ctx, req, parent, row, opts); err != nil {
		return s.failIsolatedDelegation(ctx, row, "", err)
	}
	result, err := s.startDelegation(ctx, req, row, opts, finishFlight)
	result.Warnings = row.Warnings
	return result, err
}

func (s *subagentService) startDelegation(
	ctx context.Context,
	req SubagentRequest,
	row *store.SessionSubagent,
	opts *SpawnOpts,
	finishFlight func(),
) (Subagent, error) {
	id := row.ID
	child, err := s.runtime.Spawn(ctx, opts)
	if err != nil {
		return s.handleSubagentSpawnFailure(ctx, row, child, err)
	}
	current, linked, err := s.linkDelegationChild(ctx, row, child)
	if err != nil {
		if errors.Is(err, store.ErrSubagentNotFound) {
			// Deletion won before the link. Only the child session remains.
			s.deleteOrphanChild(ctx, child)
			return Subagent{}, ErrSubagentNotFound
		}
		return s.failDelegation(ctx, row, child, err)
	}
	if !linked {
		return s.stopCanceledDelegation(ctx, row, &current, child)
	}
	row = &current
	// An isolated queue worker owns rollback through first prompt admission.
	if opts.queuedGrant == nil || row.Isolation != SubagentIsolationWorktree {
		finishFlight()
	}
	// Stop can win while the provider starts; never admit work after that boundary.
	caller, err := s.delegationParent(ctx, req.Caller, opts)
	if err != nil {
		return s.failDelegation(ctx, row, child, err)
	}
	if isSideLineage(caller.Info.Lineage) {
		// The side family now includes a linked child in its deletion preview.
		s.runtime.PublishParent(ctx, row.ParentSessionID)
	}
	// Cancel can win between link and admission; it owns the child stop then.
	// Admission never resumes the child, so a cancel that finishes stopping it
	// after this check makes Admit fail instead of restarting canceled work.
	if current, err := s.store.GetSubagentByID(ctx, id); err != nil {
		return s.failDelegation(ctx, row, child, err)
	} else if store.IsSubagentStatusTerminal(current.Status) {
		return s.stopCanceledDelegation(ctx, row, &current, child)
	} else if opts.queuedGrant != nil && current.Delivery == store.SubagentDeliveryDisposed {
		return s.failDelegation(ctx, row, child, ErrSubagentParentNotActive)
	}
	if err = s.runtime.Admit(ctx, row, s.firstPrompt(ctx, row, req.Task), false); err != nil {
		if current, readErr := s.store.GetSubagentByID(ctx, id); readErr == nil &&
			store.IsSubagentStatusTerminal(current.Status) {
			return s.stopCanceledDelegation(ctx, row, &current, child)
		}
		return s.failDelegation(ctx, row, child, err)
	}
	// The child runs now, and its turn can already be settled. Neither the mark nor that settlement
	// may end with a canceled tool call.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
	if err := s.markFirstPromptAdmitted(settleCtx, id); err != nil {
		return Subagent{}, err
	}
	if row.FilesJSON != "" {
		s.removeFiles(settleCtx, row.ID, false)
	}
	if err := s.OnChildSettled(settleCtx, child); err != nil {
		return Subagent{}, err
	}
	if req.Mode == SubagentModeWait {
		return presentSubagent(row), nil
	}
	return s.Get(ctx, row.WorkspaceID, id)
}

// Check cancellation and link the child under one parent lock. Cleanup runs after unlock.
func (s *subagentService) linkDelegationChild(
	ctx context.Context, row *store.SessionSubagent, child string,
) (store.SessionSubagent, bool, error) {
	defer s.lock(row.ParentSessionID)()
	current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if err != nil || store.IsSubagentStatusTerminal(current.Status) {
		return current, false, err
	}
	linked, err := s.store.LinkChild(ctx, row.ID, child, s.now().UTC())
	if err == nil {
		s.publish(ctx, &linked)
	}
	return linked, err == nil, err
}

func (s *subagentService) stopCanceledDelegation(
	ctx context.Context,
	row, current *store.SessionSubagent,
	child string,
) (Subagent, error) {
	if row.Isolation == SubagentIsolationWorktree {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		if _, err := s.compensateIsolation(cleanup, row, child); err != nil {
			return Subagent{}, err
		}
	} else if err := s.stopChildSession(ctx, child); err != nil {
		return Subagent{}, err
	}
	return presentSubagent(current), nil
}

func (s *subagentService) handleSubagentSpawnFailure(
	ctx context.Context,
	row *store.SessionSubagent,
	child string,
	err error,
) (Subagent, error) {
	id := row.ID
	if row.Isolation == SubagentIsolationWorktree {
		return s.failIsolatedDelegation(ctx, row, child, err)
	}
	if errors.Is(err, ErrSubagentCapabilityDenied) && !queuedStart(ctx, row) {
		if deleteErr := s.store.DeleteReserved(context.WithoutCancel(ctx), id); deleteErr != nil {
			return Subagent{}, errors.Join(err, deleteErr)
		}
		s.mu.Lock()
		if flight := s.flights[id]; flight != nil {
			flight.err = err
		}
		s.mu.Unlock()
		s.runtime.PublishParent(ctx, row.ParentSessionID)
		return Subagent{}, err
	}
	return s.failDelegation(ctx, row, child, err)
}

// deleteOrphanChild removes a child session whose delegation row was deleted while
// the provider was spawning it. The cleanup survives request cancellation.
func (s *subagentService) deleteOrphanChild(ctx context.Context, child string) {
	if child == "" {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	s.logError(ctx, "delete_orphan_child", s.runtime.DeleteSession(cleanup, child))
}

func (s *subagentService) failDelegation(
	ctx context.Context,
	row *store.SessionSubagent,
	child string,
	cause error,
) (Subagent, error) {
	if row.Isolation == SubagentIsolationWorktree {
		return s.failIsolatedDelegation(ctx, row, child, cause)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	unlock := s.lock(row.ParentSessionID)
	summary := cause.Error()
	settled, changed, err := s.finalizeSubagentWithRetry(
		cleanup,
		store.SubagentFinalize{
			ID:        row.ID,
			Status:    store.SubagentStatusFailed,
			WorkState: store.SubagentWorkStateResultAvailable,
			Error:     &summary,
			SettledAt: s.now().UTC(),
		},
	)
	if err == nil && changed {
		// The retries may have spent the whole cleanup budget; publishing on a
		// dead context skips the parent catalog upsert.
		publishCtx, publishCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		s.publishTerminal(publishCtx, &settled)
		publishCancel()
	}
	unlock()
	if child != "" {
		// The terminal write above may have consumed the cleanup budget on retries;
		// the child still has to be stopped under its own bounded context.
		stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		err = errors.Join(err, s.runtime.Stop(stopCtx, child))
		stopCancel()
	}
	if err != nil {
		return Subagent{}, errors.Join(cause, err)
	}
	return presentSubagent(&settled), nil
}

func (s *subagentService) wait(
	ctx context.Context,
	row *store.SessionSubagent,
	timeout time.Duration,
) (Subagent, error) {
	updates, cancel, err := s.SubscribeSubagentUpdates(ctx, row.ParentSessionID)
	if err != nil {
		return Subagent{}, err
	}
	defer cancel()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		current, err := s.Get(ctx, row.WorkspaceID, row.ID)
		if err != nil {
			return Subagent{}, err
		}
		if remoteSlotWait(&current) {
			if err := s.UpgradeWakePolicy(ctx, row.ID); err != nil {
				return Subagent{}, err
			}
			return s.Get(ctx, row.WorkspaceID, row.ID)
		}
		if store.IsSubagentStatusTerminal(current.Status) || current.Delivery == store.SubagentDeliveryDisposed ||
			current.Delivery == "held" {
			if acknowledgeWaitResult(&current) {
				return s.Status(ctx, SubagentCaller{
					WorkspaceID: row.WorkspaceID, SessionID: row.ParentSessionID, TurnID: row.ParentTurnID,
				}, row.ID)
			}
			return current, nil
		}
		select {
		case <-ctx.Done():
			return Subagent{}, ctx.Err()
		case <-s.ctx.Done():
			return Subagent{}, s.ctx.Err()
		case _, open := <-updates:
			if !open {
				return Subagent{}, fmt.Errorf("session: subagent update stream closed")
			}
		case <-timer.C:
			if err := s.UpgradeWakePolicy(ctx, row.ID); err != nil {
				return Subagent{}, err
			}
			current, err = s.Get(ctx, row.WorkspaceID, row.ID)
			current.WaitTimedOut = true
			return current, err
		}
	}
}

func (s *subagentService) reserveDelegation(
	ctx context.Context,
	req SubagentRequest,
	target SubagentTarget,
	depth int,
	fingerprint string,
) (store.SessionSubagent, bool, error) {
	id := subagentID(req.Caller.SessionID, req.IdempotencyKey)
	now := s.now().UTC()
	policyName := store.SubagentWakePolicyAlways
	if req.Mode == SubagentModeWait {
		policyName = store.SubagentWakePolicySettledOnly
	}
	taskChars := int32(utf8.RuneCountInString(req.Task)) //nolint:gosec // a task is far below 2^31 runes
	row := store.SessionSubagent{
		FilesJSON: req.fileManifest, FileReturnJSON: pendingFileReturn(&req),
		SignalKeys: req.SignalKeys, PriorSubagentID: req.PriorSubagentID,
		Isolation: req.Isolation, ID: id, WorkspaceID: req.Caller.WorkspaceID, ParentSessionID: req.Caller.SessionID,
		ParentTurnID: req.Caller.TurnID, ParentToolCallID: req.Caller.ToolCallID,
		Origin: store.SubagentOriginDelegated, IdempotencyKey: req.IdempotencyKey, RequestFingerprint: fingerprint,
		Title: req.Title, Role: req.Role, TaskChars: taskChars, PendingTask: &req.Task,
		Labels:       maps.Clone(req.Labels),
		RuntimeAgent: target.Agent, RuntimeProvider: target.Provider, RuntimeModel: target.Model,
		RuntimeEffort: target.ReasoningEffort, RuntimeSpeed: target.Speed, Depth: depth + 1,
		Status: store.SubagentStatusQueued, WorkState: store.SubagentWorkStateWorking,
		WakePolicy: policyName, Delivery: store.SubagentDeliveryNone, CreatedAt: now, UpdatedAt: now,
	}
	if req.Computer == "local" {
		row.PlacementJSON = `{"reason":"named"}`
	}
	if req.Remote != nil {
		if s.remote == nil {
			return store.SessionSubagent{}, false, ErrSubagentTargetUnavailable
		}
		to := *req.Remote
		req.Remote = nil
		req.Target = target
		to.Request = req
		to.Prompt = s.firstPrompt(ctx, &row, req.Task)
		return s.remote.Begin(ctx, &row, &to)
	}
	return s.store.ReserveSubagent(ctx, &row)
}
