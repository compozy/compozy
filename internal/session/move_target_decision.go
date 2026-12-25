package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *MoveService) Activate(ctx context.Context, id, token, controller string) (MoveActivationReceipt, error) {
	ctx, release, err := s.targetLock(ctx, id)
	if err != nil {
		return MoveActivationReceipt{}, err
	}
	defer release()
	row, err := s.Journal(ctx, id)
	if err != nil {
		return MoveActivationReceipt{}, err
	}
	manifest, decision, err := s.authorizeMoveActivation(&row, token)
	if err != nil {
		return MoveActivationReceipt{}, err
	}
	ctx, releaseAdmission, err := s.manager.lockMoveAdmission(ctx, row.SessionID, false)
	if err != nil {
		return MoveActivationReceipt{}, err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			releaseAdmission()
		}
	}()
	row, err = s.Journal(ctx, id)
	if err != nil {
		return MoveActivationReceipt{}, err
	}
	resources, err := readMoveTargetResources(&row)
	if err != nil {
		return MoveActivationReceipt{}, err
	}
	receipt := MoveActivationReceipt{
		MoveID: id, ComputerID: row.TargetComputerID, SessionID: row.SessionID, Attempt: row.Attempt,
		PreparedReceiptDigest: decision.PreparedReceiptDigest,
	}
	if row.Phase == store.MovePrepared {
		row.ActivationReceiptJSON, err = moveJSONText(receipt)
		if err != nil {
			return MoveActivationReceipt{}, err
		}
		now := s.manager.now()
		row.Phase, row.PhaseEnteredAt, row.DecisionToken = store.MoveActive, now, token
		setMoveController(&row, controller, now)
		if err := s.update(ctx, &row, false); err != nil {
			return MoveActivationReceipt{}, err
		}
		s.manager.publishMoveTransition(ctx, &row, events.SessionMoved)
	} else if err := s.touchMoveController(ctx, &row, controller); err != nil {
		return MoveActivationReceipt{}, err
	}
	if err := s.finishRetainedCheckout(ctx, &row, &resources); err != nil {
		return MoveActivationReceipt{}, err
	}
	if !resources.ArrivalSettled {
		handedOff = true
		s.manager.startTrackedPromptTask(func() {
			defer releaseAdmission()
			if err := s.runMoveArrival(ctx, &row, &manifest, &resources); err != nil {
				s.manager.logger.Warn("session move arrival failed", "move_id", id, "error", err)
			}
		})
	}
	return receipt, nil
}

func (s *MoveService) authorizeMoveActivation(
	row *store.SessionMove, token string,
) (MoveManifest, remoteproto.SignedDecision, error) {
	if row.Role != store.MoveRoleTarget || (row.Phase != store.MovePrepared && row.Phase != store.MoveActive) {
		return MoveManifest{}, remoteproto.SignedDecision{}, remoteproto.ErrMoveDecisionInvalid
	}
	manifest, err := moveTargetManifest(row)
	if err != nil {
		return MoveManifest{}, remoteproto.SignedDecision{}, err
	}
	decision, err := s.verifyPersistedDecision(row, token)
	if err != nil || !matchesMoveDecision(row, manifest.AccountID, decision, moveDecisionCommit) ||
		decision.Kid != row.SourceSigningKID || decision.Attempt != row.Attempt ||
		decision.ManifestDigest != row.PayloadDigest ||
		decision.PreparedReceiptDigest != preparedMoveDigest(row) {
		return MoveManifest{}, remoteproto.SignedDecision{}, remoteproto.ErrMoveDecisionInvalid
	}
	if row.Phase == store.MovePrepared && row.DecisionToken != "" {
		return MoveManifest{}, remoteproto.SignedDecision{}, ErrMoveAborted
	}
	if row.Phase == store.MoveActive && row.DecisionToken != token {
		return MoveManifest{}, remoteproto.SignedDecision{}, ErrMoveConflict
	}
	return manifest, decision, nil
}

func (s *MoveService) runMoveArrival(
	parent context.Context, row *store.SessionMove, manifest *MoveManifest, resources *moveTargetResources,
) error {
	// The signed activation is durable. The daemon owns the arrival work after the peer request ends.
	ctx, cancel := context.WithCancel(context.WithoutCancel(store.WithoutMutationCommitGuard(parent)))
	defer cancel()
	stop := context.AfterFunc(s.manager.fallbackLifecycleContext(), cancel)
	defer stop()
	delivered, err := s.moveArrivalDelivered(ctx, row)
	if err != nil {
		return err
	}
	if delivered {
		return s.settleMoveArrival(ctx, row, resources)
	}
	if err := s.manager.recordMoveMarker(ctx, row, row.SessionID, transcript.MarkerSessionMoved,
		fmt.Sprintf("Session moved · %s → %s", manifest.Source.Name, manifest.Target.Name)); err != nil {
		return err
	}
	if _, err := s.manager.Resume(ctx, row.SessionID); err != nil {
		if ctx.Err() != nil {
			return err
		}
		s.manager.logger.Warn("session move provider start failed", "move_id", row.MoveID, "error", err)
		return s.holdMoveArrival(ctx, row, manifest, resources)
	}
	if resources.ArrivalPrompt == "" {
		monitors := s.recreateMoveMonitors(ctx, row, manifest, resources)
		resources.ArrivalPrompt = formatMoveArrival(manifest, resources, monitors)
		if err := s.writeMoveTargetResources(ctx, row, resources); err != nil {
			return err
		}
	}
	_, err = s.manager.SendPrompt(ctx, row.SessionID, SendPromptOpts{
		Message: resources.ArrivalPrompt, MessageID: deriveFirstMessageID(row.WorkspaceID, row.MoveID),
		IdempotencyKey: moveArrivalKey(row.MoveID),
	})
	if err != nil {
		if ctx.Err() != nil || s.manager.deriveFirstMessageDispatched(ctx, row.SessionID, moveArrivalKey(row.MoveID)) {
			return err
		}
		if stopErr := s.manager.StopWithCause(
			ctx,
			row.SessionID,
			CauseFailed,
			diagnostics.RedactAndBound(err.Error(), 2048),
		); stopErr != nil {
			return errors.Join(err, stopErr)
		}
		return s.holdMoveArrival(ctx, row, manifest, resources)
	}
	return s.settleMoveArrival(ctx, row, resources)
}

func moveArrivalKey(id string) string { return id + ":arrival" }

func (s *MoveService) recreateMoveMonitors(
	ctx context.Context,
	row *store.SessionMove,
	manifest *MoveManifest,
	resources *moveTargetResources,
) []string {
	lines := make([]string, 0, len(manifest.Monitors))
	for i := range manifest.Monitors {
		watch := &manifest.Monitors[i]
		if !watch.watchesPullRequest() {
			lines = append(lines, resources.cancelMonitor(manifest, watch))
			continue
		}
		if err := s.env.RecreatePRMonitor(ctx, row.SessionID, row.MoveID, *watch); err != nil {
			s.manager.logger.Warn("session move monitor recreation failed", "move_id", row.MoveID,
				"pull_request", watch.Number, "error", diagnostics.RedactAndBound(err.Error(), 2048))
			lines = append(lines, resources.cancelMonitor(manifest, watch))
		} else {
			lines = append(lines, fmt.Sprintf("Watching PR #%d (%s) again.", watch.Number, watch.Repository))
			resources.MonitorsRecreated = append(
				resources.MonitorsRecreated,
				fmt.Sprintf("pull_request#%d", watch.Number),
			)
		}
	}
	return lines
}

func (w *MoveMonitor) watchesPullRequest() bool { return w.Kind == "pull_request" && !w.Undelivered }

// cancelMonitor records a monitor that does not run on the target and returns its line in the notice.
func (r *moveTargetResources) cancelMonitor(manifest *MoveManifest, watch *MoveMonitor) string {
	if !watch.watchesPullRequest() {
		label := cmp.Or(watch.Summary, watch.Kind+" "+watch.ID)
		r.MonitorsCanceled = append(r.MonitorsCanceled, label)
		return "Canceled monitor: " + label
	}
	r.MonitorsCanceled = append(r.MonitorsCanceled, fmt.Sprintf("pull_request#%d", watch.Number))
	target := cmp.Or(manifest.Target.Name, manifest.Target.ComputerID)
	return fmt.Sprintf("Couldn't watch PR #%d on %s.", watch.Number, target)
}

func formatMoveArrival(manifest *MoveManifest, resources *moveTargetResources, monitorLines []string) string {
	source := cmp.Or(manifest.Source.Name, manifest.Source.ComputerID)
	target := cmp.Or(manifest.Target.Name, manifest.Target.ComputerID)
	git := manifest.Git
	lines := []string{
		"<compozy-environment-change>",
		fmt.Sprintf("This session moved from %s to %s.", source, target),
		"Working directory: " + resources.CheckoutPath,
		fmt.Sprintf(
			"Branch: %s. %d unpushed commits, %d staged, %d unstaged.",
			git.TargetBranch,
			git.UnpushedCommits,
			git.Staged,
			git.Unstaged,
		),
		"Ignored files such as .env were not copied.",
	}
	if git.Branch != git.TargetBranch {
		lines = append(
			lines,
			fmt.Sprintf(
				"The branch is %s on %s, because %s is checked out in the project root there.",
				git.TargetBranch,
				target,
				git.Branch,
			),
		)
	}
	if resources.SetupError != "" {
		lines = append(
			lines,
			fmt.Sprintf("Setup failed on %s: %s.", target, diagnostics.RedactAndBound(resources.SetupError, 2048)),
		)
	}
	if runtime := manifest.Session.Runtime; runtime.Fallback {
		lines = append(
			lines,
			fmt.Sprintf("Model %s is not available on %s. Using %s.", runtime.RequestedModel, target, runtime.Model),
		)
	}
	lines = append(lines, monitorLines...)
	lines = append(lines, "</compozy-environment-change>", "", manifest.ContinuationPrompt)
	return strings.Join(lines, "\n")
}

func (s *MoveService) Abort(ctx context.Context, id, token, controller, localComputer, account string) error {
	hint, err := remoteproto.ReadMoveDecisionHint(token)
	if err != nil || !validMoveID(id) || hint.MoveID != id || hint.Decision != moveDecisionAbort ||
		string(hint.Target.ComputerID) != localComputer || hint.AccountID != account {
		return remoteproto.ErrMoveDecisionInvalid
	}
	ctx, release, err := s.targetLock(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, found, err := s.lookupMoveJournal(ctx, id)
	if err != nil {
		return err
	}
	if found {
		return s.abortKnownTarget(ctx, &row, hint, token, controller)
	}
	now := s.manager.now()
	row = store.SessionMove{
		MoveID:           id,
		Role:             store.MoveRoleTarget,
		Protocol:         hint.Protocol,
		Phase:            store.MoveAborted,
		Generation:       hint.Generation,
		SourceComputerID: string(hint.Source.ComputerID),
		SourceSessionID:  hint.Source.SessionID,
		TargetComputerID: localComputer,
		DecisionToken:    token,
		Attempt:          hint.Attempt,
		PayloadDigest:    hint.ManifestDigest,
		CreatedAt:        now,
		UpdatedAt:        now,
		PhaseEnteredAt:   now,
	}
	setMoveController(&row, controller, now)
	switch err := s.verifyUnpreparedAbort(ctx, token, hint); {
	case err == nil:
		return s.journal.InsertSessionMove(ctx, &row)
	case errors.Is(err, ErrMoveSourceKeyUnavailable):
		row.Phase = store.MoveAbortUnverified
		return s.journal.InsertSessionMove(ctx, &row)
	default:
		return err
	}
}

func (s *MoveService) abortKnownTarget(
	ctx context.Context, row *store.SessionMove, hint remoteproto.SignedDecision, token, controller string,
) error {
	if row.Role != store.MoveRoleTarget || !matchesMoveDecision(row, hint.AccountID, hint, moveDecisionAbort) {
		return remoteproto.ErrMoveDecisionInvalid
	}
	switch row.Phase {
	case store.MoveActive:
		return ErrMoveCommitted
	case store.MoveAborted:
		if row.DecisionToken != token {
			return ErrMoveConflict
		}
		return s.touchMoveController(ctx, row, controller)
	case store.MoveAbortUnverified:
		if row.DecisionToken != token {
			return ErrMoveConflict
		}
		_, err := s.verifyPendingAbort(ctx, row)
		return err
	}
	manifest, err := moveTargetManifest(row)
	if err != nil || hint.AccountID != manifest.AccountID {
		return remoteproto.ErrMoveDecisionInvalid
	}
	if row.DecisionToken != "" && row.DecisionToken != token {
		return ErrMoveConflict
	}
	if row.DecisionToken == "" {
		decision, err := s.verifyPersistedDecision(row, token)
		if err != nil {
			key, keyErr := s.readMoveKey(ctx, row.SourceComputerID, manifest.AccountID, "")
			if keyErr != nil {
				return keyErr
			}
			decision, err = s.manager.VerifyMoveDecision(token, key)
		}
		if err != nil || !matchesMoveDecision(row, manifest.AccountID, decision, moveDecisionAbort) {
			return remoteproto.ErrMoveDecisionInvalid
		}
		setMoveController(row, controller, s.manager.now())
		row.DecisionToken = token
		if err := s.update(ctx, row, false); err != nil {
			return err
		}
	}
	if row.SessionID != "" {
		if err := s.rollbackMoveTarget(ctx, row, boundTargetWorkspace(&manifest)); err != nil {
			return err
		}
	}
	now := s.manager.now()
	row.Phase, row.PhaseEnteredAt, row.DecisionToken = store.MoveAborted, now, token
	row.SessionID, row.TargetSessionID, row.OwnedResourcesJSON = "", "", ""
	setMoveController(row, controller, now)
	return s.update(ctx, row, false)
}

func (s *MoveService) verifyPersistedDecision(
	row *store.SessionMove,
	token string,
) (remoteproto.SignedDecision, error) {
	var key remoteproto.JWK
	if err := json.Unmarshal([]byte(row.SourceSigningJWK), &key); err != nil {
		return remoteproto.SignedDecision{}, err
	}
	return s.manager.VerifyMoveDecision(token, key)
}

func matchesMoveDecision(row *store.SessionMove, account string, d remoteproto.SignedDecision, decision string) bool {
	return d.Protocol == row.Protocol && d.MoveID == row.MoveID && d.Generation == row.Generation &&
		d.AccountID == account && d.Decision == decision && string(d.Source.ComputerID) == row.SourceComputerID &&
		d.Source.SessionID == row.SourceSessionID && string(d.Target.ComputerID) == row.TargetComputerID
}

func moveTargetManifest(row *store.SessionMove) (MoveManifest, error) {
	var manifest MoveManifest
	err := json.Unmarshal([]byte(row.SnapshotJSON), &manifest)
	return manifest, err
}

func boundTargetWorkspace(manifest *MoveManifest) worktree.Workspace {
	return worktree.Workspace{ID: manifest.Target.WorkspaceID, Root: manifest.Target.WorkspacePath}
}

func (s *MoveService) verifyUnpreparedAbort(ctx context.Context, token string, hint remoteproto.SignedDecision) error {
	key, err := s.readMoveKey(ctx, string(hint.Source.ComputerID), hint.AccountID, "")
	if err != nil {
		if errors.Is(err, ErrMoveSourceKeyInvalid) {
			return remoteproto.ErrMoveDecisionInvalid
		}
		return err
	}
	_, err = s.manager.VerifyMoveDecision(token, key)
	return err
}

// verifyPendingAbort returns whether the row still exists after verification.
func (s *MoveService) verifyPendingAbort(ctx context.Context, row *store.SessionMove) (bool, error) {
	hint, err := remoteproto.ReadMoveDecisionHint(row.DecisionToken)
	if err == nil {
		err = s.verifyUnpreparedAbort(ctx, row.DecisionToken, hint)
	}
	switch {
	case errors.Is(err, ErrMoveSourceKeyUnavailable):
		return true, err
	case err != nil:
		return false, s.journal.DeleteUnverifiedMoveAbort(ctx, row.MoveID)
	default:
		row.Phase, row.PhaseEnteredAt = store.MoveAborted, s.manager.now()
		return true, s.update(ctx, row, false)
	}
}
