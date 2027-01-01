package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

var ErrRestartContinuationSkipped = errors.New("session: restart continuation requires operator input")

// ResumeInterruptedSessions admits ordinary sessions through a bounded pool; delegated and task
// sessions keep their owning recovery path.
func (m *Manager) ResumeInterruptedSessions(ctx context.Context, blocked CheckpointResumeFilter) error {
	recoverChildWakes, err := m.ResumeInterruptedSessionsForBoot(ctx, blocked)
	if err != nil {
		return err
	}
	recoverChildWakes(ctx)
	return ctx.Err()
}

// ResumeInterruptedSessionsForBoot returns historical child wake recovery for the daemon to run after readiness.
func (m *Manager) ResumeInterruptedSessionsForBoot(
	ctx context.Context, blocked CheckpointResumeFilter,
) (func(context.Context), error) {
	var pending restartJobs
	defer func() { m.releaseSettledBootReservations(pending) }()
	if m.restartBoot.paused {
		return func(context.Context) {}, ctx.Err()
	}
	started := time.Now()
	infos, err := m.ListAll(ctx)
	if err != nil {
		m.logRestartPhase(ctx, "resumes", started, 0)
		return nil, err
	}
	blocked.lookup = m.sessionCheckoutRoot
	var jobs restartJobs
	if blocked.delegated != nil {
		jobs, *blocked.delegated = *blocked.delegated, nil
		blocked.delegated = nil
	}
	// Maintenance must respect the same checkout exclusions without retaining boot watermarks.
	filter := blocked.WithSettledRestarts(nil)
	m.actRestartFilter.Store(&filter)
	resumable := m.admitRestartResumes(ctx, infos, &blocked)
	ctx = blocked.WithContext(ctx)
	waiting := m.restartWaitingSessions(ctx, resumable)
	// Proof from this boot keeps the pool for sessions that can have work to continue.
	candidates := slices.DeleteFunc(resumable, func(info *Info) bool {
		return info != nil && !waiting[info.ID] && blocked.restartSettled(info.ID)
	})
	var idle atomic.Int64
	var attempted atomic.Int64
	for _, info := range candidates {
		if info == nil || info.ReplacedBySessionID != "" || info.StopReason != store.StopShutdown ||
			!restartResumeOwns(info.Type, info.Lineage) {
			continue
		}
		id := info.ID
		jobs = append(jobs, &restartJob{info: info, run: func(ctx context.Context, attempt int) error {
			attempted.Add(1)
			resumed, err := m.bootResumeAttempt(ctx, id, waiting[id], attempt)
			if err != nil && ctx.Err() == nil {
				m.logger.WarnContext(ctx, "session: restart continuation unavailable", "session_id", id, "error", err)
			} else if err == nil && !resumed {
				idle.Add(1)
			}
			return err
		}})
	}
	err = jobs.run(ctx)
	m.logRestartPhase(ctx, "resumes", started, int(attempted.Load()))
	if err != nil {
		return nil, err
	}
	if count := idle.Load(); count > 0 {
		m.logger.InfoContext(ctx, "session: restart continuation skipped", "sessions", count,
			"reason", "no_pending_interruption")
	}
	if err := m.recoverSpawnShutdownWakes(ctx, infos); err != nil {
		return nil, err
	}
	m.recoverQuotaWaitSessionsForBoot(ctx)
	pending = jobs
	// The settlement pass reads durable enrollment. The notifier rechecks the live recipient
	// and durable admission, so historical wake delivery can wait for public admission.
	return func(ctx context.Context) {
		if len(jobs) > 0 {
			m.startTrackedPromptTask(func() {
				retryCtx := filter.WithContext(m.fallbackLifecycleContext())
				jobs.retry(retryCtx, defaultSubagentRecoveryRetryDelay)
			})
		}
		m.recoverAndRetryChildSettleWakes(blocked.WithContext(ctx), infos)
	}, ctx.Err()
}

func (m *Manager) logRestartPhase(ctx context.Context, phase string, started time.Time, count int) {
	m.logger.InfoContext(ctx, "session.restart_recovery.phase", "phase", phase, "items", count,
		"duration_ms", time.Since(started).Milliseconds())
}

// Idle instance mains and required worker parents reopen their binding without replaying a
// completed turn. Preserve a refused binding in the existing restart history as well as the log.
func (m *Manager) resumeRestartWaitingSession(ctx context.Context, id string) error {
	if RestartResumeBlocked(ctx, id) {
		return ErrRestartContinuationSkipped
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveRestart)
	if err != nil {
		return err
	}
	defer releaseMove()
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	if err := m.requireSettledRestartTurn(ctx, &meta); err != nil {
		return err
	}
	boundary, err := m.restartWaitingBoundary(ctx, &meta)
	if err != nil {
		return err
	}
	err = m.reopenRestartWaitingSession(ctx, &meta, boundary)
	if err == nil {
		m.logger.InfoContext(ctx, "session: waiting session reopened after restart", "session_id", id)
		return nil
	}
	if restartCanRetry(err, 0) {
		return err
	}
	reason := restartResumeFailedReason
	if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
		reason = refusal.Reason
	} else if errors.Is(err, ErrMonitorOwnerStopped) {
		reason = "stop_not_shutdown"
	}
	return errors.Join(err, m.recordRestartRefusal(ctx, &meta, boundary, reason))
}

// ResumeIdleSessionAfterRestart reopens a qualified settled binding for waiting work.
func (m *Manager) ResumeIdleSessionAfterRestart(ctx context.Context, id string) error {
	if err := m.checkPromptAdmissionSuperseded(ctx, id); err != nil {
		return err
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	if meta.RestartBoundary == nil {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	if err := m.requireSettledRestartTurn(ctx, &meta); err != nil {
		return err
	}
	instance, err := m.restartWaitingInstance(ctx, &meta)
	if err != nil {
		return err
	}
	purpose := resumeIdleOwner
	if instance != nil && instance.Main {
		purpose = resumeIdleInstanceMain
	}
	return m.resumeMonitorOwnerBinding(ctx, meta.ID, *meta.RestartBoundary, purpose)
}

func (m *Manager) requireSettledRestartTurn(ctx context.Context, meta *store.SessionMeta) error {
	blocked, _, err := m.restartInterruptionHold(ctx, meta)
	if err != nil {
		return err
	}
	if blocked {
		return fmt.Errorf("%w: interrupted turn already settled", ErrRestartContinuationSkipped)
	}
	return nil
}

func (m *Manager) restartWaitingBoundary(
	ctx context.Context, meta *store.SessionMeta,
) (*store.SessionRestartCheckpoint, error) {
	// A later command can persist a checkpoint and fail before activity starts.
	// Its interruption checks still apply. Only the earlier alarm can use the settled binding.
	boundary := meta.RestartBoundary
	if retry := meta.EarlyStopRetry; retry.Boundary != nil {
		info, err := m.StoredStatus(ctx, meta.ID)
		if err != nil {
			return nil, err
		}
		if earlyStopRetryMatches(info, retry) {
			boundary = retry.Boundary
		}
	}
	return boundary, nil
}

func (m *Manager) restartWaitingInstance(ctx context.Context, meta *store.SessionMeta) (*InstanceCeiling, error) {
	if normalizeSessionType(Type(meta.SessionType)) != SessionTypeUser || m.instanceCeiling == nil {
		return nil, nil
	}
	instance, err := m.instanceCeiling(ctx, meta.ID, "")
	if err != nil {
		return nil, err
	}
	if instance != nil && instance.Main && !instance.ActiveMain {
		return nil, &MonitorOwnerIneligibleError{Reason: restartInstanceInactiveReason}
	}
	return instance, nil
}

func (m *Manager) reopenRestartWaitingSession(
	ctx context.Context, meta *store.SessionMeta, boundary *store.SessionRestartCheckpoint,
) error {
	instance, err := m.restartWaitingInstance(ctx, meta)
	if err != nil {
		return err
	}
	if boundary != nil {
		if m.inputQueue != nil && instance == nil {
			_, ready, err := m.inputQueue.PeekNext(ctx, meta.ID)
			if err != nil {
				return err
			}
			if ready {
				if err := m.checkPromptAdmissionSuperseded(ctx, meta.ID); err != nil {
					return err
				}
				return m.resumeMonitorOwnerBinding(ctx, meta.ID, *boundary, resumeIdleOwner)
			}
		}
		return m.resumeWaitingBinding(ctx, meta.ID, boundary)
	}
	if instance == nil || !instance.ActiveMain {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	return m.resumeUnboundInstanceAfterRestart(ctx, meta, resumeIdleInstanceMain)
}

// The first prompt binds the provider for an instance session with no accepted route.
func (m *Manager) resumeUnboundInstanceAfterRestart(
	ctx context.Context, meta *store.SessionMeta, purpose restartOwnerResume,
) (err error) {
	if err := m.requireUnboundInstanceRestart(ctx, meta); err != nil {
		return err
	}
	if _, held := m.restartInputsHeld.LoadOrStore(meta.ID, true); held {
		return fmt.Errorf("%w: restart recovery already running", ErrPromptInProgress)
	}
	defer func() {
		m.restartInputsHeld.Delete(meta.ID)
		if err == nil {
			m.afterSessionResumed(ctx, meta.ID)
		}
	}()
	if _, err := m.resume(ctx, meta.ID, resumeUnboundAfterShutdown); err != nil {
		return m.recordRestartStartFailure(ctx, meta, store.SessionRestartCheckpoint{}, err)
	}
	return m.checkReopenedInstance(ctx, meta.ID, purpose)
}

func (m *Manager) requireUnboundInstanceRestart(ctx context.Context, meta *store.SessionMeta) error {
	if err := requireUnboundShutdownResume(meta); err != nil {
		return err
	}
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, meta.ID); err != nil {
		if errors.Is(err, ErrSessionArchived) {
			return &MonitorOwnerIneligibleError{Reason: restartArchivedReason}
		}
		return err
	}
	workspace, err := m.resolveResumeWorkspace(ctx, meta)
	if err != nil {
		if reason := restartWorkspaceRefusal(err); reason != "" {
			return &MonitorOwnerIneligibleError{Reason: reason}
		}
		return &restartFault{reason: "workspace_unavailable", cause: err}
	}
	if !workspace.Config.Session.Restart.AutoContinue {
		return &MonitorOwnerIneligibleError{Reason: restartDisabledReason}
	}
	return m.requireNoPreviousPrompt(ctx, meta.ID)
}

func (m *Manager) requireNoPreviousPrompt(ctx context.Context, id string) error {
	rows, err := m.Events(ctx, id, store.EventQuery{Types: []string{
		acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry,
	}, Limit: 1})
	if err != nil {
		return err
	}
	if len(rows) != 0 {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	return nil
}

func requireUnboundShutdownResume(meta *store.SessionMeta) error {
	if State(meta.State) != StateStopped || sessionMetaStopReason(meta) != store.StopShutdown {
		return ErrMonitorOwnerStopped
	}
	if !isUnboundLogicalResume(meta) || meta.AcceptedRoute != nil || meta.RestartBoundary != nil {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	if restartFailureRequiresOperator(meta.Failure) {
		return &MonitorOwnerIneligibleError{Reason: "agent_failure"}
	}
	return nil
}

// ResumeInterruptedSession consumes a durable interruption through the existing prompt admission owner.
func (m *Manager) ResumeInterruptedSession(ctx context.Context, id string) (bool, error) {
	return m.resumeInterruptedSession(ctx, id, "")
}

func (m *Manager) resumeInterruptedSession(ctx context.Context, id, expectedTurn string) (bool, error) {
	ctx, releaseMove, err := m.guardMove(ctx, id, moveRestart)
	if MoveErrorCode(err) != "" {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer releaseMove()
	ctx, cancel := context.WithTimeout(ctx, m.restartInputHoldLimit())
	defer cancel()
	// Without a reservation, qualify before blocking manual input. The claim
	// still protects the final read against competing recovery attempts.
	if _, reserved := m.restartInputsHeld.Load(id); !reserved && expectedTurn == "" {
		if eligible, err := m.QualifyRestartContinuation(ctx, id); err != nil || !eligible {
			return false, err
		}
	}
	if !m.claimRestartInput(id) {
		return false, fmt.Errorf("%w: restart recovery already running", ErrPromptInProgress)
	}
	var resumed bool
	defer func() { m.finishRestartInput(ctx, id, resumed) }()
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return false, err
	}
	if normalizeSessionType(Type(meta.SessionType)) == SessionTypeSpawned {
		admitted, release, err := m.lockSpawnResumeAdmission(ctx)
		if err != nil {
			return false, err
		}
		defer release()
		ctx = admitted
	}
	checkpoint, found, err := m.pendingRestartCheckpoint(ctx, &meta)
	if err != nil || !found {
		return false, err
	}
	if expectedTurn != "" && checkpoint.TurnID != expectedTurn {
		return false, nil
	}
	resumed, err = m.resumeRestartCheckpoint(ctx, id, &meta, checkpoint)
	return resumed, err
}

func (m *Manager) resumeRestartCheckpoint(
	ctx context.Context, id string, meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint,
) (bool, error) {
	reason, err := m.restartSkipReason(ctx, meta, checkpoint)
	if err != nil {
		return false, err
	}
	if reason != "" {
		return false, m.skipRestartContinuation(ctx, meta, checkpoint, reason)
	}
	if err := m.appendRestartEvent(ctx, meta, restartAttemptEvent, checkpoint, ""); err != nil {
		return false, err
	}
	active, err := m.resume(ctx, id, resumeInterruptedTurn)
	if err != nil {
		return false, m.recordRestartStartFailure(ctx, meta, checkpoint, err)
	}
	current := active.Meta()
	digest, digestErr := restartPolicyDigest(active.AgentDefinition())
	if digestErr != nil || !sameRestartBinding(checkpoint, &current) ||
		(checkpoint.PolicyDigest != "" && digest != checkpoint.PolicyDigest) {
		return false, errors.Join(m.StopWithCause(ctx, id, CauseShutdown, "Restart continuation needs review."),
			digestErr, m.skipRestartContinuation(ctx, &current, checkpoint, "binding_changed_during_resume"))
	}
	result, err := m.admitRestartContinuation(ctx, active, checkpoint)
	if err != nil {
		if m.daemonShuttingDown() {
			return false, err
		}
		if errors.Is(err, ErrPromptInProgress) {
			return false, m.skipRestartContinuation(ctx, &current, checkpoint, restartSupersededReason)
		}
		stopErr := m.StopWithCause(ctx, id, CauseShutdown, "Restart continuation needs review.")
		return false, errors.Join(err, stopErr,
			m.skipRestartContinuation(ctx, &current, checkpoint, "continuation_dispatch_uncertain"))
	}
	if result.Events != nil {
		m.startTrackedPromptTask(func() {
			drainPromptSource(result.Events)
		})
	}
	settleCtx, finish := detachedPromptStopContext(ctx, m)
	defer finish()
	if err := m.appendRestartEvent(
		settleCtx,
		&current,
		restartResumedEvent,
		checkpoint,
		"Resumed after CompozyOS restart.",
	); err != nil {
		return true, err
	}
	return true, nil
}

func (m *Manager) skipRestartContinuation(
	ctx context.Context, meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint, reason string,
) error {
	if reason == restartParentStoppedReason && m.restartAncestorBlocked(ctx, meta.Lineage) {
		return ErrRestartContinuationSkipped
	}
	checkpoint.Reason = reason
	if err := m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint,
		"Interrupted by CompozyOS restart. Automatic continuation paused: "+strings.ReplaceAll(reason, "_", " ")+
			". Review the session before resuming."); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", ErrRestartContinuationSkipped, reason)
}

func (m *Manager) admitRestartContinuation(
	ctx context.Context, active *Session, checkpoint store.SessionRestartCheckpoint,
) (SendPromptResult, error) {
	if result, owned, err := m.resumeAutomationAct(ctx, active.ID, checkpoint.TurnID); owned || err != nil {
		return result, err
	}
	identity := "restart:" + checkpoint.TurnID
	opts := SyntheticPromptOpts{
		Message: restartContinueMessage, TurnID: "turn-" + restartEventID(checkpoint.TurnID, "continue"),
		Metadata: acp.PromptSyntheticMeta{Kind: restartContinuationKind, Reason: daemonRestartedReason,
			WakeEventID: restartEventID(checkpoint.TurnID, restartInterruptedEvent)},
	}
	req, err := m.parseSyntheticPromptRequest(ctx, active.ID, opts)
	if err != nil {
		return SendPromptResult{}, err
	}
	instanceLineage, err := m.queueInstancePrompt(ctx, req)
	if err != nil {
		return SendPromptResult{}, err
	}
	if instanceLineage {
		// An instance lineage never dispatches non-human work directly: the durable selector applies its
		// paused hold and unattended accounting. The stable message id keeps a retried recovery on one row.
		opts.MessageID, opts.Priority = identity, 1
		entry, err := m.EnqueueSyntheticWake(ctx, active.ID, opts)
		if err != nil {
			return SendPromptResult{}, err
		}
		return SendPromptResult{
			Status: store.SessionPromptResultStatusQueued, Mode: BusyInputModeQueue,
			Delivery: store.SessionInputDeliveryAfterTurn, MessageID: entry.MessageID, QueueEntryID: entry.ID,
		}, nil
	}
	req.messageID, req.idempotencyKey = identity, identity
	meta := active.Meta()
	req.runtime = effectiveRuntimeFromMeta(&meta)
	admission, err := m.newPromptAdmissionRequest(meta.WorkspaceID, req,
		store.SessionPromptOperationPrompt, BusyInputModeQueue)
	if err != nil {
		return SendPromptResult{}, err
	}
	unlock := m.lockPromptAdmission(meta.WorkspaceID, active.ID, identity)
	defer unlock()
	return m.submitAdmittedDirectPrompt(ctx, active, req, BusyInputModeQueue, admission)
}
