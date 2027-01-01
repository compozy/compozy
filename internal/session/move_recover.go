package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

// Recover settles source and target journals after worktree reconciliation.
func (s *MoveService) Recover(ctx context.Context) error {
	return errors.Join(s.reconcile(ctx, true, true), s.recoverProjectClones(ctx))
}

// Run owns deadline and deferred-key verification until its daemon context ends.
func (s *MoveService) Run(ctx context.Context) {
	deadline := time.NewTicker(time.Second)
	defer deadline.Stop()
	key := time.NewTicker(2 * time.Minute)
	defer key.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			err = s.reconcile(ctx, false, false)
		case <-key.C:
			err = s.reconcile(ctx, false, true)
		}
		if err != nil && ctx.Err() == nil {
			s.manager.logger.Warn("session move reconciliation failed", "error", err)
		}
	}
}

func (s *MoveService) reconcile(ctx context.Context, boot, verifyKeys bool) error {
	moves, err := s.journal.ListOpenSessionMoves(ctx)
	if err != nil {
		return err
	}
	var result error
	for i := range moves {
		move := &moves[i]
		if _, err := remoteproto.MoveProtocol(move.Protocol); err != nil {
			if boot {
				result = errors.Join(result, fmt.Errorf("recover session move %s: %w", move.MoveID, err))
			}
			continue
		}
		result = errors.Join(result, s.recoverOpenMove(ctx, move, boot, verifyKeys))
	}
	if !boot && !verifyKeys {
		return result
	}
	effects, err := s.journal.ListUnsettledMoveEffects(ctx)
	if err != nil {
		return errors.Join(result, err)
	}
	return errors.Join(result, s.reconcileMoveEffects(ctx, effects, boot), s.sweepMovedCheckouts(ctx))
}

func (s *MoveService) reconcileMoveEffects(ctx context.Context, effects []store.SessionMove, boot bool) error {
	var result error
	for i := range effects {
		move := &effects[i]
		if _, err := remoteproto.MoveProtocol(move.Protocol); err != nil {
			if boot {
				result = errors.Join(result, fmt.Errorf("recover session move %s: %w", move.MoveID, err))
			}
			continue
		}
		switch move.Phase {
		case store.MoveAborted:
			_, err := s.Decide(ctx, move.MoveID, MoveDecisionInput{Decision: moveDecisionAbort})
			result = errors.Join(result, err)
		case store.MoveActive:
			resources, err := readMoveTargetResources(move)
			if err == nil && !resources.ArrivalSettled {
				_, err = s.Activate(ctx, move.MoveID, move.DecisionToken, "")
			}
			result = errors.Join(result, err)
		}
	}
	return result
}

func (s *MoveService) recoverOpenMove(ctx context.Context, move *store.SessionMove, boot, verifyKeys bool) error {
	switch {
	case move.Role == store.MoveRoleSource:
		return s.recoverMoveSource(ctx, move, boot)
	case (boot || verifyKeys) && move.Role == store.MoveRoleTarget && move.DecisionToken != "" &&
		(move.Phase == store.MovePreparing || move.Phase == store.MovePrepared):
		hint, err := remoteproto.ReadMoveDecisionHint(move.DecisionToken)
		if err != nil {
			return err
		}
		return s.Abort(ctx, move.MoveID, move.DecisionToken, "", move.TargetComputerID, hint.AccountID)
	case boot && move.Phase == store.MovePreparing && move.ErrorCode == "":
		return s.recoverPreparingTarget(ctx, move.MoveID)
	case verifyKeys && move.Phase == store.MoveAbortUnverified:
		return s.recoverPendingAbort(ctx, move.MoveID)
	default:
		return nil
	}
}

func (s *MoveService) recoverMoveSource(ctx context.Context, row *store.SessionMove, boot bool) error {
	switch row.Phase {
	case store.MovePending:
		claimed, err := s.claimPendingMove(ctx, row)
		if claimed {
			s.scheduleFreeze(row.MoveID)
		}
		return err
	case store.MoveCommitted:
		if boot {
			ctx, current, release, err := s.sourceLock(ctx, row.MoveID)
			if err != nil {
				return err
			}
			defer release()
			if current.Phase != store.MoveCommitted {
				return nil
			}
			s.env.CancelMonitors(current.SessionID)
			snapshot, admission, err := decodeMoveSource(&current)
			if err != nil {
				return err
			}
			s.cleanupSourceCapture(ctx, &current, &snapshot)
			return s.recordConfirmedMoveRequest(ctx, &current, admission.RequestID)
		}
	case store.MoveFreezing, store.MoveExporting:
		if !boot && s.manager.now().Before(row.DeadlineAt) {
			return nil
		}
		ctx, current, release, err := s.sourceLock(ctx, row.MoveID)
		if err != nil {
			return err
		}
		defer release()
		if (current.Phase != store.MoveFreezing && current.Phase != store.MoveExporting) ||
			(!boot && s.manager.now().Before(current.DeadlineAt)) {
			return nil
		}
		_, err = s.decideSource(
			ctx,
			&current,
			MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: moveTimeoutCode},
			true,
		)
		return err
	}
	return nil
}

func (s *MoveService) recoverPreparingTarget(ctx context.Context, id string) error {
	ctx, release, err := s.targetLock(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, err := s.Journal(ctx, id)
	if err != nil || row.Phase != store.MovePreparing || row.ErrorCode != "" {
		return err
	}
	manifest, err := moveTargetManifest(&row)
	if err != nil {
		return err
	}
	return s.failMovePrepare(ctx, &row, boundTargetWorkspace(&manifest), "move_prepare_interrupted")
}

func (s *MoveService) recoverPendingAbort(ctx context.Context, id string) error {
	ctx, release, err := s.targetLock(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, found, err := s.lookupMoveJournal(ctx, id)
	if err != nil || !found || row.Phase != store.MoveAbortUnverified {
		return err
	}
	_, err = s.verifyPendingAbort(ctx, &row)
	if errors.Is(err, ErrMoveSourceKeyUnavailable) {
		return nil
	}
	return err
}

// RetireSourceKey serializes retirement with admission until the host clears the signing key.
func (s *MoveService) RetireSourceKey(ctx context.Context, computer remoteproto.ComputerID, retire func() error) error {
	s.keyRetirement.Lock()
	defer s.keyRetirement.Unlock()
	moves, err := s.journal.ListOpenSessionMoves(ctx)
	if err != nil {
		return err
	}
	var aborted []string
	for i := range moves {
		if moves[i].Role != store.MoveRoleSource || moves[i].DecisionToken != "" ||
			moves[i].SourceComputerID != string(computer) {
			continue
		}
		ctx, row, release, err := s.sourceLock(ctx, moves[i].MoveID)
		if err != nil {
			return err
		}
		if row.DecisionToken == "" {
			if _, err = s.decideSource(
				ctx,
				&row,
				MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: "move_source_unlinked"},
				false,
			); err == nil {
				aborted = append(aborted, row.MoveID)
			}
		}
		release()
		if err != nil {
			return err
		}
	}
	if err := retire(); err != nil {
		return err
	}
	if len(aborted) != 0 {
		s.manager.startTrackedPromptTask(func() {
			for _, id := range aborted {
				ctx := s.manager.fallbackLifecycleContext()
				if _, err := s.Decide(ctx, id, MoveDecisionInput{Decision: moveDecisionAbort}); err != nil {
					s.manager.logger.Warn("session move retired key recovery failed", "move_id", id, "error", err)
				}
			}
		})
	}
	return nil
}

func (m *Manager) RetireSessionMoveKey(
	ctx context.Context,
	computer remoteproto.ComputerID,
	retire func() error,
) error {
	m.mu.RLock()
	service := m.moveService
	m.mu.RUnlock()
	if service == nil {
		return retire()
	}
	return service.RetireSourceKey(ctx, computer, retire)
}
