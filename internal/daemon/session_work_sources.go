package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolruntime"
)

type sessionLoopWorkReader interface {
	ListSessionLoopWork(context.Context, store.ReadScope, string, string, looppkg.RunID) ([]looppkg.SessionWork, error)
}

type sessionWorkSources struct {
	state   *bootState
	manager *session.Manager
	now     func() time.Time
}

type workStatusCacheKey struct{ id string }
type workStatusCacheValue struct {
	info *session.Info
	err  error
}

type workLoopCacheKey struct{ id string }
type workLoopCacheValue struct {
	rows []looppkg.SessionWork
	err  error
}

func (s sessionWorkSources) cachedSessionStatus(ctx context.Context, id string) (*session.Info, error) {
	cache := session.WorkInspectionCacheFromContext(ctx)
	key := workStatusCacheKey{id: id}
	if raw, ok := cache.Get(key); ok {
		if cached, valid := raw.(workStatusCacheValue); valid {
			return cached.info, cached.err
		}
	}
	info, err := storedSessionStatus(ctx, s.manager, id)
	cache.Set(key, workStatusCacheValue{info: info, err: err})
	return info, err
}

func (s sessionWorkSources) tools(ctx context.Context, id string) ([]session.WorkSignal, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.state.processRegistry == nil {
		return nil, errors.New("tool process registry is unavailable")
	}
	result := make([]session.WorkSignal, 0)
	for _, observation := range s.state.processRegistry.Observations(id) {
		until := observation.VerifiedAt.Add(2 * toolruntime.SweepInterval)
		result = append(result, session.WorkSignal{
			Kind: session.WorkSignalToolRunning, Since: observation.Record.CreatedAt,
			Ref: observation.Record.ID, ValidUntil: until, StaleAttention: true,
			OutsideRuntime: observation.Detached,
		})
	}
	return result, nil
}

func (s sessionWorkSources) children(ctx context.Context, id string) ([]session.WorkSignal, error) {
	parent, err := s.cachedSessionStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.state.registry.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: parent.ProfileID}, WorkspaceID: parent.WorkspaceID,
		ParentSessionID: id,
	})
	if err != nil {
		return nil, err
	}
	cooperativeGrace := s.state.currentConfig().Session.Stop.CooperativeGrace
	result := make([]session.WorkSignal, 0)
	for i := range rows {
		row := &rows[i]
		// A session continued or forked from this one is not its child and keeps no work.
		if store.HierarchyParentSessionID(row.Lineage) != id {
			continue
		}
		// A daemon-owned child (auto-title) is not work the session delegated: it must
		// not hold the parent waiting, like it stays out of catalogs and metrics.
		if row.Lineage.Kind == store.LineageKindSide || session.IsInternalSpawnRole(row.Lineage.SpawnRole) {
			continue
		}
		// A stopped child whose metadata is unchanged since the last pass keeps no work.
		info, settled, err := s.manager.StoredStatusUnlessSettled(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		if settled {
			continue
		}
		now := s.now()
		until := now.Add(2 * toolruntime.SweepInterval)
		switch info.State {
		case session.StateStarting, session.StateActive:
			// Delegations can still owe their parent a result between child turns.
			if info.State == session.StateActive && row.Lineage.SpawnRole != store.SubagentSpawnRole {
				until = activeChildWorkDeadline(info, until)
				if !until.After(now) {
					continue
				}
			}
			finished, err := s.childDelegationFinished(ctx, row.ID, row.Lineage.SpawnRole)
			if err != nil {
				return nil, err
			}
			if finished {
				continue
			}
		case session.StateStopping:
			child, ok := s.manager.Get(info.ID)
			if !ok {
				return nil, errors.New("stopping child has no live stop episode")
			}
			until = child.StoppingDeadline(cooperativeGrace)
			if until.IsZero() {
				return nil, errors.New("stopping child has no stop deadline")
			}
		default:
			continue
		}
		result = append(result, session.WorkSignal{Kind: session.WorkSignalActiveChild,
			Since: info.CreatedAt, Ref: info.ID, ValidUntil: until, StaleAttention: info.State == session.StateStopping,
		})
	}
	return result, nil
}

func activeChildWorkDeadline(info *session.Info, limit time.Time) time.Time {
	if info.Prompting {
		return limit
	}
	var latest time.Time
	if info.Supervision != nil {
		for _, signal := range info.Supervision.WorkSignals {
			// A finished turn can leave progress or a background terminal behind.
			if session.WaitingOnFor([]session.WorkSignal{signal}) != "" && signal.ValidUntil.After(latest) {
				latest = signal.ValidUntil
			}
		}
	}
	// Propagating a wait cannot renew the evidence that justified it.
	if latest.After(limit) {
		return limit
	}
	return latest
}

// A completed delegation can keep its ACP session alive without keeping its parent waiting.
func (s sessionWorkSources) childDelegationFinished(ctx context.Context, id, role string) (bool, error) {
	if role != store.SubagentSpawnRole {
		return false, nil
	}
	db, ok := s.state.registry.(store.SubagentStore)
	if !ok {
		return false, errors.New("subagent store is unavailable")
	}
	row, err := db.GetSubagentByChild(ctx, id)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return store.IsSubagentStatusTerminal(row.Status), nil
}

func (s sessionWorkSources) leases(ctx context.Context, id string) ([]session.WorkSignal, error) {
	if s.state.loops == nil || s.state.loops.store == nil {
		return nil, errors.New("execution store is unavailable")
	}
	info, err := s.cachedSessionStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.state.loops.store.ListExecutionsBySession(ctx, id)
	if err != nil {
		return nil, err
	}
	profileID := strings.TrimSpace(info.ProfileID)
	result := make([]session.WorkSignal, 0)
	for i := range rows {
		row := &rows[i]
		if profileID != "" && strings.TrimSpace(row.ProfileID) != profileID {
			continue
		}
		switch row.Status.Normalize() {
		case execution.StatusClaimed, execution.StatusStarting, execution.StatusRunning:
			if row.LeaseUntil.IsZero() {
				continue
			}
			result = append(result, session.WorkSignal{
				Kind:  session.WorkSignalTaskLease,
				Since: row.ClaimedAt, Ref: row.ID, ValidUntil: row.LeaseUntil,
			})
		}
	}
	return result, nil
}

func (s sessionWorkSources) loopWork(ctx context.Context, id string) ([]looppkg.SessionWork, error) {
	cache := session.WorkInspectionCacheFromContext(ctx)
	key := workLoopCacheKey{id: id}
	if raw, ok := cache.Get(key); ok {
		if cached, valid := raw.(workLoopCacheValue); valid {
			return cached.rows, cached.err
		}
	}
	reader, ok := s.state.registry.(sessionLoopWorkReader)
	if !ok {
		return nil, errors.New("loop work store is unavailable")
	}
	info, err := s.cachedSessionStatus(ctx, id)
	if err != nil {
		cache.Set(key, workLoopCacheValue{err: err})
		return nil, err
	}
	var judgeRunID looppkg.RunID
	if s.state.loops != nil && s.state.loops.judges != nil {
		judgeRunID = s.state.loops.judges.executions.loopRunForSession(id)
	}
	rows, err := reader.ListSessionLoopWork(
		ctx,
		store.ReadScope{ProfileID: info.ProfileID},
		info.WorkspaceID,
		id,
		judgeRunID,
	)
	cache.Set(key, workLoopCacheValue{rows: rows, err: err})
	return rows, err
}

// loops projects durable Loop work, omitting quiet paused or watching Runs that require no attention.
func (s sessionWorkSources) loops(ctx context.Context, id string) ([]session.WorkSignal, error) {
	rows, err := s.loopWork(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make([]session.WorkSignal, 0, len(rows))
	for _, row := range rows {
		if (row.Status == looppkg.StatusPaused || row.Status == looppkg.StatusWatching) && !row.NeedsAttention &&
			len(row.Waits) == 0 {
			continue
		}
		result = append(result, sessionLoopWorkSignal(row))
	}
	return result, nil
}

// Durable leases and admitted wait deadlines bound activity; reading a run never renews it.
func sessionLoopWorkSignal(row looppkg.SessionWork) session.WorkSignal {
	until := row.ReconciledAt.Add(2 * defaultLoopMaintenanceInterval)
	if initial := row.Since.Add(2 * defaultLoopMaintenanceInterval); initial.After(until) {
		until = initial
	}
	if row.LeaseUntil.After(until) {
		until = row.LeaseUntil
	}
	attention := ""
	if row.NeedsAttention {
		attention = "Loop work requires attention; inspect the run's node failures and quarantine."
	}
	if row.Status == looppkg.StatusNeedsApproval {
		attention = "The Goal or Loop is waiting for approval; inspect the run's pending request."
	}
	for _, wait := range row.Waits {
		if wait.ClaimState == looppkg.WaitClaimInterventionRequired {
			attention = "A Loop wait requires intervention; inspect the run's pending request."
			continue
		}
		deadline := wait.ResumeAt
		if wait.NextEscalationAt != nil && (deadline == nil || wait.NextEscalationAt.Before(*deadline)) {
			deadline = wait.NextEscalationAt
		}
		if deadline != nil && deadline.Add(2*defaultLoopMaintenanceInterval).After(until) {
			until = deadline.Add(2 * defaultLoopMaintenanceInterval)
		}
	}
	return session.WorkSignal{
		Kind: session.WorkSignalLoopRun, Since: row.Since, Ref: string(row.RunID), ValidUntil: until,
		StaleAttention: attention == "", AttentionReason: attention,
	}
}

func (s sessionWorkSources) waits(ctx context.Context, id string) ([]session.WorkSignal, error) {
	rows, err := s.loopWork(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make([]session.WorkSignal, 0)
	for i := range rows {
		row := &rows[i]
		for _, wait := range row.Waits {
			if wait.ClaimState != looppkg.WaitClaimWaiting && wait.ClaimState != looppkg.WaitClaimClaimed {
				continue
			}
			deadline := wait.ResumeAt
			if wait.NextEscalationAt != nil && (deadline == nil || wait.NextEscalationAt.Before(*deadline)) {
				deadline = wait.NextEscalationAt
			}
			if deadline == nil {
				return nil, errors.New("scheduled wait has no admission deadline")
			}
			result = append(result, session.WorkSignal{Kind: session.WorkSignalScheduledWait,
				Since: wait.CreatedAt, Ref: string(row.RunID) + ":" + string(wait.NodeID), ValidUntil: *deadline,
			})
		}
	}
	return result, nil
}

// replies delegates to the reply-watch service, which owns the watch states and the target liveness rule.
func (s sessionWorkSources) replies(ctx context.Context, id string) ([]session.WorkSignal, error) {
	service := s.manager.ReplyWatches()
	if service == nil {
		return nil, errors.New("reply watch service is unavailable")
	}
	return service.AwaitingReplySignals(ctx, id, s.now().Add(2*toolruntime.SweepInterval))
}

func (s sessionWorkSources) monitors(ctx context.Context, id string) ([]session.WorkSignal, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.state.sessionMonitors == nil {
		return nil, errors.New("monitor service is unavailable")
	}
	result := make([]session.WorkSignal, 0)
	for _, item := range s.state.sessionMonitors.List(id) {
		if item.Status != monitor.StatusActive && item.Status != monitor.StatusDelivering {
			continue
		}
		validUntil := item.DeadlineAt
		if item.Status == monitor.StatusDelivering {
			validUntil = s.now().Add(2 * toolruntime.SweepInterval)
		}
		result = append(result, session.WorkSignal{
			Kind: session.WorkSignalActiveMonitor, Since: item.CreatedAt,
			Ref: item.ID, ValidUntil: validUntil,
		})
	}
	return result, nil
}

func (s sessionWorkSources) creatorMonitorCovers(creatorID string, child *session.Info, badge session.Badge) bool {
	if s.state.sessionMonitors == nil {
		return false
	}
	childBadge := session.BadgeForInfo(child)
	turnFailed := session.TurnFailedAttention(child, childBadge)
	if badge == session.BadgeFailed && !turnFailed && childBadge != session.BadgeFailed {
		// Someone watched this turn fail, so the badge does not show the failure to a monitor.
		return false
	}
	for _, item := range s.state.sessionMonitors.List(creatorID) {
		state := settledMonitorState(string(badge))
		if item.ComputerID != "" || item.Kind != monitor.KindSession ||
			!slices.Contains(item.TargetSessionIDs, child.ID) {
			continue
		}
		switch item.Status {
		case monitor.StatusActive:
			// Early-stop supervision asks about the upcoming settlement before it has a revision.
			if state == monitor.TargetStateIdle && child.LastSettledRevision == 0 &&
				slices.Contains(item.States, monitor.TargetStateNextIdle) {
				return true
			}
			_, covered := monitor.EvaluateTargets(
				monitor.Spec{States: item.States, TargetScopes: item.TargetScopes, Until: monitor.UntilAny},
				[]monitor.TargetStatus{{
					SessionID: child.ID, State: state,
					SettledRevision: child.LastSettledRevision, TurnFailed: turnFailed,
				}},
			)
			if covered {
				return true
			}
		case monitor.StatusDelivering, monitor.StatusFired:
			if item.Reason != monitor.ReasonConditionMet {
				continue
			}
			if slices.ContainsFunc(item.Targets, func(target monitor.TargetStatus) bool {
				return firedMonitorCovers(&target, item.FiredAt, child, badge)
			}) {
				return true
			}
		}
	}
	return false
}

func firedMonitorCovers(
	target *monitor.TargetStatus,
	firedAt time.Time,
	child *session.Info,
	badge session.Badge,
) bool {
	if target.SessionID != child.ID || !target.Matched ||
		settledMonitorState(target.State) != settledMonitorState(string(badge)) {
		return false
	}
	if target.OccurrenceID != "" {
		return target.OccurrenceID == core.MonitorAttentionOccurrence(child, badge)
	}
	return child.AttentionChangedAt != nil && !firedAt.Before(*child.AttentionChangedAt)
}

// Session watches select idle for both idle and unseen completed targets.
func settledMonitorState(state string) string {
	if state == string(session.BadgeDone) {
		return string(session.BadgeIdle)
	}
	return state
}
