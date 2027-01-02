package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) ClaimInterruption(ctx context.Context, claim InterruptionClaim) (ClaimResult, error) {
	repo := m.interruptions()
	if repo == nil || claim.InterruptionID == "" {
		return ClaimResult{}, &InterruptionError{Code: NothingInterruptedCode}
	}
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return ClaimResult{}, err
	}
	ctx, release, err := m.guardMove(ctx, claim.SessionID, moveRestart)
	if err != nil {
		return ClaimResult{}, err
	}
	defer release()
	unlock := m.lockPromptKey("continue:" + claim.SessionID)
	defer unlock()
	row, err := m.checkedInterruption(ctx, claim.SessionID, false)
	if err != nil {
		return ClaimResult{}, err
	}
	if row == nil {
		old, err := repo.SessionInterruption(ctx, claim.SessionID, claim.InterruptionID)
		if err != nil {
			return ClaimResult{}, err
		}
		if old != nil && old.State == store.InterruptionContinued {
			return ClaimResult{Status: "already_continuing", InputID: old.InputID}, nil
		}
		if old == nil {
			return ClaimResult{}, &InterruptionError{Code: NothingInterruptedCode}
		}
	}
	if row == nil || row.ID != claim.InterruptionID {
		return ClaimResult{}, &InterruptionError{Code: StaleInterruptionCode}
	}
	if row.State == store.InterruptionClaimed {
		return ClaimResult{Status: "already_continuing", InputID: row.InputID}, nil
	}
	return m.claimOpenInterruption(ctx, repo, row, claim)
}

func (m *Manager) claimOpenInterruption(
	ctx context.Context, repo interruptionStore, row *store.SessionInterruption, claim InterruptionClaim,
) (ClaimResult, error) {
	hold := m.claimRestartInput(claim.SessionID)
	if hold == nil {
		return ClaimResult{}, ErrPromptInProgress
	}
	var started bool
	defer func() { m.finishRestartInput(ctx, claim.SessionID, hold, started, false) }()
	meta, err := m.readMetaWithContext(ctx, claim.SessionID)
	if err != nil {
		return ClaimResult{}, err
	}
	if normalizeSessionType(Type(meta.SessionType)) == SessionTypeSpawned {
		admitted, releaseSpawn, err := m.lockSpawnResumeAdmission(ctx)
		if err != nil {
			return ClaimResult{}, err
		}
		defer releaseSpawn()
		ctx = admitted
	}
	cp, eligible, err := m.interruptedCheckpoint(ctx, &meta, row.TurnID)
	if err != nil {
		return ClaimResult{}, err
	}
	if !eligible || !isDaemonShutdownStop(sessionMetaStopReason(&meta), meta.StopActor, meta.StopDetail) {
		return ClaimResult{}, &InterruptionError{Code: StaleInterruptionCode}
	}
	reason, err := m.evaluateInterruption(ctx, &meta, row, cp, claim)
	if err != nil {
		return ClaimResult{}, err
	}
	if reason != "" {
		refusal := &InterruptionError{Code: ContinueRefusedCode, Reason: publicRestartReason(reason)}
		m.warnRestartFailure(ctx, claim.SessionID, refusal)
		return ClaimResult{}, refusal
	}
	started, err = m.startRestartClaim(ctx, &meta, cp, claim)
	if errors.Is(err, store.ErrStaleInterruption) {
		return ClaimResult{}, &InterruptionError{Code: StaleInterruptionCode}
	}
	if err != nil {
		return ClaimResult{}, err
	}
	result := ClaimResult{Status: "continuing"}
	current, err := repo.SessionInterruption(ctx, claim.SessionID, row.ID)
	if current != nil {
		result.InputID = current.InputID
	}
	return result, err
}

func (m *Manager) evaluateInterruption(
	ctx context.Context,
	meta *store.SessionMeta,
	row *store.SessionInterruption,
	cp store.SessionRestartCheckpoint,
	claim InterruptionClaim,
) (string, error) {
	if claim.Actor != restartAgent && claim.Actor != restartOperator {
		return restartPermissionsChangedReason, nil
	}
	if claim.Question != nil && row.State != store.InterruptionAsking {
		return restartPendingInteractionReason, nil
	}
	if row.State == store.InterruptionAsking {
		if claim.Question == nil || claim.Question.InteractionID != row.QuestionID {
			return restartPendingInteractionReason, nil
		}
		cp.Reason = ""
	}
	if row.Reason == store.RestartQuestionExpired && restartOverride(claim.Actor, row.Reason) {
		cp.Reason = ""
	}
	if m.restartBoot.paused && !restartOverride(claim.Actor, restartCrashLoopReason) {
		return restartCrashLoopReason, nil
	}
	if m.restartBoot.stopped(cp.InterruptedAt) && !restartOverride(claim.Actor, store.RestartOperatorStop) {
		return store.RestartOperatorStop, nil
	}
	switch row.Reason {
	case restartDirectoryMissingReason,
		restartWorktreeMissingReason,
		restartProviderUnavailableReason,
		"continuation_failed":
		if publicRestartReason(cp.Reason) == row.Reason {
			cp.Reason = ""
		}
	case "", restartPendingInteractionReason:
	default:
		if !restartOverride(claim.Actor, row.Reason) {
			return row.Reason, nil
		}
	}
	return m.restartClaimReason(ctx, meta, cp, claim.Actor)
}

func (m *Manager) refreshContinueEligibility(ctx context.Context, info *Info) error {
	s := info.Restart
	if s == nil || s.State != RestartStateInterrupted {
		return nil
	}
	switch s.Reason {
	case restartDirectoryMissingReason, restartWorktreeMissingReason, restartProviderUnavailableReason:
	default:
		return nil
	}
	meta, err := m.readMetaWithContext(ctx, info.ID)
	if err != nil {
		return err
	}
	if s.Reason == restartDirectoryMissingReason {
		s.MissingPath = missingRestartDirectory(info.Workspace, &meta)
	}
	if meta.RestartBoundary == nil || meta.RestartBoundary.TurnID != s.TurnID {
		return nil
	}
	reason, err := m.evaluateInterruption(
		ctx,
		&meta,
		&store.SessionInterruption{Reason: s.Reason},
		*meta.RestartBoundary,
		InterruptionClaim{Actor: restartOperator},
	)
	s.CanContinue = err == nil && reason == ""
	if s.CanContinue {
		s.Reason, s.MissingPath = "", ""
	}
	return err
}

// A human message must classify an upgraded session before admission. Only the
// admission transaction can decide whether the message supersedes the old turn.
func (m *Manager) prepareInterruptionInput(
	ctx context.Context,
	req *promptRequest,
	mode BusyInputMode,
) (string, error) {
	if !req.humanIngress {
		return "", nil
	}
	row, err := m.checkedInterruption(ctx, req.target, false)
	if err != nil || row == nil {
		return "", err
	}
	// A queued operator message can replace an interruption, even before the upgrade pass reaches it.
	// A personal stop and input directed at a specific live turn still require an active session.
	if !req.resumeStopped && req.operatorAuthored() && mode == BusyInputModeQueue && req.expectedTurnID == "" &&
		row.State != store.InterruptionUnchecked {
		meta, err := m.readMetaWithContext(ctx, req.target)
		if err != nil {
			return "", err
		}
		req.resumeStopped = State(meta.State) == StateStopped &&
			isDaemonShutdownStop(sessionMetaStopReason(&meta), meta.StopActor, meta.StopDetail)
	}
	if !req.hasPromptAdmissionIdentity() {
		req.messageID, req.idempotencyKey = req.turnID, req.turnID
	}
	if row.State == store.InterruptionAsking {
		return row.QuestionID, nil
	}
	return "", nil
}

// A missing root also makes each child path look absent. Check the root first.
// A permission or configuration error does not prove that a directory is missing.
func missingRestartDirectory(root string, meta *store.SessionMeta) string {
	if root == "" {
		return ""
	}
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return root
		}
		return ""
	}
	cwd := meta.CWDValue()
	if cwd == "" && meta.CreationProfile != nil {
		cwd = meta.CreationProfile.CWD
	}
	if cwd == "" {
		return ""
	}
	if !filepath.IsAbs(cwd) {
		cwd = filepath.Join(root, cwd)
	}
	relative, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(relative) {
		return ""
	}
	if _, err := os.Stat(cwd); errors.Is(err, os.ErrNotExist) {
		return cwd
	}
	return ""
}

func (m *Manager) startRestartClaim(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
	claim InterruptionClaim,
) (bool, error) {
	id := meta.ID
	row, err := m.checkedInterruption(ctx, id, false)
	if err != nil {
		return false, err
	}
	if row == nil || row.ID != claim.InterruptionID || row.TurnID != checkpoint.TurnID ||
		row.State == store.InterruptionClaimed || (claim.Actor == "boot" && row.State != store.InterruptionHeld) ||
		(row.State == store.InterruptionAsking) != (claim.Question != nil) {
		return false, store.ErrStaleInterruption
	}
	if err := m.appendRestartEvent(ctx, meta, restartAttemptEvent, checkpoint, ""); err != nil {
		return false, err
	}
	active, err := m.resume(ctx, id, resumeInterruptedTurn)
	if errors.Is(err, store.ErrStaleInterruption) {
		return false, err
	}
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
	result, err := m.admitRestartContinuation(ctx, active, checkpoint, claim)
	if err != nil {
		if m.daemonShuttingDown() {
			return false, err
		}
		if claim.Question != nil || errors.Is(err, store.ErrStaleInterruption) {
			return false, m.stopUnclaimedRestart(ctx, active, claim, err)
		}
		if errors.Is(err, ErrDaemonShuttingDown) {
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
	m.publishRestartChange(&current)
	if result.MessageID == "interruption:"+claim.InterruptionID {
		// The sent receipt records the resume. A queued claim can still lose to a human message.
		return true, nil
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
