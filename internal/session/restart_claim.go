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
		return ClaimResult{}, &InterruptionError{Code: "nothing_interrupted"}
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
		if old != nil && old.State == "continued" {
			return ClaimResult{Status: "already_continuing", InputID: old.InputID}, nil
		}
		if old == nil {
			return ClaimResult{}, &InterruptionError{Code: "nothing_interrupted"}
		}
	}
	if row == nil || row.ID != claim.InterruptionID {
		return ClaimResult{}, &InterruptionError{Code: "stale_interruption"}
	}
	if row.State == "claimed" {
		return ClaimResult{Status: "already_continuing", InputID: row.InputID}, nil
	}
	return m.claimOpenInterruption(ctx, repo, row, claim)
}

func (m *Manager) claimOpenInterruption(
	ctx context.Context, repo interruptionStore, row *store.SessionInterruption, claim InterruptionClaim,
) (ClaimResult, error) {
	if !m.claimRestartInput(claim.SessionID) {
		return ClaimResult{}, ErrPromptInProgress
	}
	var started bool
	defer func() { m.finishRestartInput(ctx, claim.SessionID, started) }()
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
		return ClaimResult{}, &InterruptionError{Code: "stale_interruption"}
	}
	reason, err := m.evaluateInterruption(ctx, &meta, row, cp, claim)
	if err != nil {
		return ClaimResult{}, err
	}
	if reason != "" {
		return ClaimResult{}, &InterruptionError{Code: "continue_refused", Reason: publicRestartReason(reason)}
	}
	started, err = m.startRestartClaim(ctx, &meta, cp, claim)
	if errors.Is(err, store.ErrStaleInterruption) {
		return ClaimResult{}, &InterruptionError{Code: "stale_interruption"}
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
	if claim.Actor != "agent" && claim.Actor != "operator" {
		return "permissions_changed", nil
	}
	if row.State == "asking" {
		if claim.Question == nil || claim.Question.InteractionID != row.QuestionID {
			return "pending_interaction", nil
		}
		cp.Reason = ""
	}
	if row.Reason == "question_expired" && restartOverride(claim.Actor, row.Reason) {
		cp.Reason = ""
	}
	if m.restartBoot.paused && !restartOverride(claim.Actor, "crash_loop") {
		return "crash_loop", nil
	}
	if m.restartBoot.stopped(cp.InterruptedAt) && !restartOverride(claim.Actor, "operator_stop") {
		return "operator_stop", nil
	}
	switch row.Reason {
	case "directory_missing", "worktree_missing", "provider_unavailable", "continuation_failed":
		if publicRestartReason(cp.Reason) == row.Reason {
			cp.Reason = ""
		}
	case "", "pending_interaction":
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
	case "directory_missing", "worktree_missing", "provider_unavailable":
	default:
		return nil
	}
	meta, err := m.readMetaWithContext(ctx, info.ID)
	if err != nil {
		return err
	}
	if s.Reason == "directory_missing" {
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
		InterruptionClaim{Actor: "operator"},
	)
	s.CanContinue = err == nil && reason == ""
	return err
}

// A human message must classify an upgraded session before admission. Only the
// admission transaction can decide whether the message supersedes the old turn.
func (m *Manager) prepareInterruptionInput(ctx context.Context, req *promptRequest) error {
	if !req.humanIngress {
		return nil
	}
	row, err := m.checkedInterruption(ctx, req.target, false)
	if err != nil || row == nil {
		return err
	}
	if !req.hasPromptAdmissionIdentity() {
		req.messageID, req.idempotencyKey = req.turnID, req.turnID
	}
	return nil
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
