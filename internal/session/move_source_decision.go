package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
)

type MovePreparedReceipt struct {
	MoveID           string `json:"move_id"`
	ComputerID       string `json:"computer_id"`
	SessionID        string `json:"session_id"`
	Attempt          int64  `json:"attempt"`
	ManifestDigest   string `json:"manifest_digest"`
	SourceSigningKID string `json:"source_signing_kid"`
	ProfileID        string `json:"profile_id"`
	PolicyDigest     string `json:"policy_digest"`
	// PermissionWarnings are the authoritative resolution warnings computed at
	// prepare time against the workspace directories as they exist then. They can
	// differ from the preflight warnings if the registration changed in between.
	PermissionWarnings []MovePermissionWarning `json:"permission_warnings,omitempty"`
}

type MoveActivationReceipt struct {
	MoveID                string `json:"move_id"`
	ComputerID            string `json:"computer_id"`
	SessionID             string `json:"session_id"`
	Attempt               int64  `json:"attempt"`
	PreparedReceiptDigest string `json:"prepared_receipt_digest"`
}

type MoveDecisionInput struct {
	Decision, ControllerID, ErrorCode, ErrorMessage string
	PreparedReceipt                                 MovePreparedReceipt
}

func (s *MoveService) Progress(ctx context.Context, id, controller, step string, attempt int64) error {
	if step == "heartbeat" && controller != "" {
		if journal, ok := s.journal.(interface {
			TouchSessionMoveController(context.Context, string, string, time.Time) error
		}); ok {
			row, err := s.Journal(ctx, id)
			if err != nil {
				return err
			}
			if row.Role != store.MoveRoleSource {
				return ErrMoveConflict
			}
			return journal.TouchSessionMoveController(ctx, id, controller, s.manager.now())
		}
	}
	ctx, row, release, err := s.sourceLock(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	now := s.manager.now()
	if step != "heartbeat" && step != "setup_running" {
		return ErrMoveConflict
	}
	if step == "setup_running" && row.Phase == store.MoveExporting && row.Attempt == attempt &&
		row.SetupStartedAt.IsZero() && now.Before(row.DeadlineAt) {
		row.SetupStartedAt = now
		row.DeadlineAt = now.Add(s.options.PhaseTimeout + time.Duration(row.SetupAllowanceMS)*time.Millisecond)
	}
	setMoveController(&row, controller, now)
	return s.update(ctx, &row, false)
}

func (s *MoveService) Decide(ctx context.Context, id string, input MoveDecisionInput) (string, error) {
	ctx, row, release, err := s.sourceLock(ctx, id)
	if err != nil {
		return "", err
	}
	defer release()
	return s.decideSource(ctx, &row, input, true)
}

func (s *MoveService) decideSource(
	ctx context.Context,
	row *store.SessionMove,
	input MoveDecisionInput,
	settle bool,
) (string, error) {
	if input.Decision != moveDecisionCommit && input.Decision != moveDecisionAbort {
		return "", remoteproto.ErrMoveDecisionInvalid
	}
	if token, done, err := s.replaySourceDecision(ctx, row, &input, settle); done {
		return token, err
	}
	snapshot, admission, err := decodeMoveSource(row)
	if err != nil {
		return "", err
	}
	now := s.manager.now()
	requestedCommit := input.Decision == moveDecisionCommit
	if requestedCommit && row.Phase == store.MoveExporting && !now.Before(row.DeadlineAt) {
		input.Decision, input.ErrorCode = moveDecisionAbort, moveTimeoutCode
	}
	decision := remoteproto.SignedDecision{
		Protocol:       row.Protocol,
		AccountID:      snapshot.AccountID,
		MoveID:         row.MoveID,
		Generation:     row.Generation,
		Decision:       input.Decision,
		Attempt:        row.Attempt,
		ManifestDigest: row.PayloadDigest,
		Source: remoteproto.MoveDecisionSource{
			ComputerID: remoteproto.ComputerID(row.SourceComputerID),
			SessionID:  row.SourceSessionID,
		},
		Target: remoteproto.MoveDecisionTarget{
			ComputerID: remoteproto.ComputerID(row.TargetComputerID),
		},
		IssuedAt: now.Unix(),
	}
	if err := s.bindAndCheckMoveCommit(ctx, row, &snapshot, &admission, &input, &decision); err != nil {
		return "", err
	}
	token, err := s.manager.SignMoveDecision(ctx, decision)
	if err != nil {
		return "", err
	}
	next := *row
	next.DecisionToken, next.PhaseEnteredAt, next.DeadlineAt = token, now, time.Time{}
	next.PendingReason = ""
	setMoveController(&next, input.ControllerID, now)
	commit := input.Decision == moveDecisionCommit
	if commit {
		next.Phase, next.TargetSessionID = store.MoveCommitted, input.PreparedReceipt.SessionID
		next.Attempt, next.PayloadDigest = decision.Attempt, decision.ManifestDigest
		next.PreparedReceiptJSON, err = moveJSONText(input.PreparedReceipt)
		if err != nil {
			return "", err
		}
		next.BundlePath, next.RetainedUntil = s.bundlePath(row, decision.Attempt), now.Add(s.options.Retention)
		next.WorktreeDisposition = "none"
		if snapshot.Checkout.ID != "" {
			next.WorktreeDisposition = store.MovePending
		}
	} else {
		recordMoveAbort(&next, &input, snapshot.ProviderStopRequested)
	}
	if err := s.update(ctx, &next, commit); err != nil {
		return "", err
	}
	*row = next
	if commit {
		s.publishSourceMoveCommit(ctx, row, &snapshot, admission.RequestID)
		return token, nil
	}
	s.manager.publishMoveTransition(ctx, row, events.SessionMoveFailed)
	if settle {
		err = s.finishSourceAbort(ctx, row)
	}
	if requestedCommit {
		err = errors.Join(ErrMoveAborted, err)
	}
	return token, err
}

func (s *MoveService) publishSourceMoveCommit(
	ctx context.Context, row *store.SessionMove, snapshot *moveSourceSnapshot, requestID string,
) {
	if err := s.recordConfirmedMoveRequest(ctx, row, requestID); err != nil {
		s.manager.logger.WarnContext(
			ctx,
			"publish committed move request receipt",
			"move_id",
			row.MoveID,
			"error",
			err,
		)
	}
	s.manager.publishMoveTransition(ctx, row, events.SessionMoveCommitted)
	s.env.CancelMonitors(row.SessionID)
	s.cleanupSourceCapture(ctx, row, snapshot)
}

func recordMoveAbort(next *store.SessionMove, input *MoveDecisionInput, providerStopRequested bool) {
	next.BundlePath = ""
	if input.ErrorCode == "move_branch_diverged" || input.ErrorCode == moveBranchHeldCode {
		next.ErrorMessage = diagnostics.RedactAndBound(input.ErrorMessage, 512)
	}
	next.Phase, next.ErrorCode, next.RuntimeResume = store.MoveAborted, cmp.Or(
		input.ErrorCode,
		"move_aborted",
	), "not_needed"
	if providerStopRequested {
		next.RuntimeResume = store.MovePending
	}
}

func (s *MoveService) replaySourceDecision(
	ctx context.Context, row *store.SessionMove, input *MoveDecisionInput, settle bool,
) (string, bool, error) {
	switch row.Phase {
	case store.MoveCommitted, store.MoveMoved:
		if input.Decision == moveDecisionAbort {
			return "", true, ErrMoveCommitted
		}
		_, digest, err := moveJSON(input.PreparedReceipt)
		if err != nil {
			return "", true, err
		}
		if digest != preparedMoveDigest(row) {
			return "", true, ErrMoveConflict
		}
		return row.DecisionToken, true, s.touchMoveController(ctx, row, input.ControllerID)
	case store.MoveAborted:
		if input.Decision == moveDecisionCommit {
			return "", true, ErrMoveAborted
		}
		err := s.touchMoveController(ctx, row, input.ControllerID)
		if settle && err == nil {
			err = s.finishSourceAbort(ctx, row)
		}
		return row.DecisionToken, true, err
	}
	return "", false, nil
}

func (s *MoveService) bindAndCheckMoveCommit(
	ctx context.Context, row *store.SessionMove, snapshot *moveSourceSnapshot, admission *MoveAdmission,
	input *MoveDecisionInput, decision *remoteproto.SignedDecision,
) error {
	if input.Decision == moveDecisionCommit {
		if err := bindSourceCommit(row, snapshot, *admission, input.PreparedReceipt, decision); err != nil {
			return err
		}
		kid, err := s.env.SourceKeyID(ctx, MoveIdentity{
			ComputerID: row.SourceComputerID, Name: row.SourceComputerName,
			SessionID: row.SourceSessionID,
		}, snapshot.AccountID)
		if err != nil {
			return err
		}
		if kid != decision.Kid {
			input.Decision, input.ErrorCode = moveDecisionAbort, "move_source_key_invalid"
			decision.Decision, decision.Kid, decision.PreparedReceiptDigest = moveDecisionAbort, "", ""
		}
	}
	return nil
}

func bindSourceCommit(
	row *store.SessionMove,
	snapshot *moveSourceSnapshot,
	admission MoveAdmission,
	receipt MovePreparedReceipt,
	decision *remoteproto.SignedDecision,
) error {
	if row.Phase != store.MoveExporting || receipt.Attempt < 1 || receipt.Attempt > int64(len(snapshot.Attempts)) ||
		receipt.Attempt != row.Attempt || receipt.MoveID != row.MoveID || receipt.ComputerID != row.TargetComputerID ||
		receipt.SessionID == "" || receipt.SourceSigningKID != row.SourceSigningKID ||
		receipt.ProfileID != admission.Target.ProfileID || receipt.PolicyDigest != admission.PolicyDigest ||
		receipt.ManifestDigest != snapshot.Attempts[receipt.Attempt-1].Digest {
		return remoteproto.ErrMoveDecisionInvalid
	}
	_, digest, err := moveJSON(receipt)
	if err != nil {
		return err
	}
	decision.Kid, decision.PreparedReceiptDigest = row.SourceSigningKID, digest
	decision.Attempt, decision.ManifestDigest = receipt.Attempt, receipt.ManifestDigest
	return nil
}

func (s *MoveService) finishSourceAbort(ctx context.Context, row *store.SessionMove) error {
	snapshot, admission, err := decodeMoveSource(row)
	if err != nil || snapshot.AbortSettled {
		return err
	}
	s.cleanupSourceCapture(ctx, row, &snapshot)
	if row.RuntimeResume == store.MovePending {
		if _, err := s.manager.Resume(ctx, row.SessionID); err != nil {
			if ctx.Err() != nil {
				return err
			}
			s.manager.logger.Warn("session move runtime resume failed", "move_id", row.MoveID, "error", err)
			row.RuntimeResume = store.MoveFailed
			s.env.CancelMonitors(row.SessionID)
		} else {
			row.RuntimeResume = "resumed"
		}
		if err := s.update(ctx, row, false); err != nil {
			return err
		}
	}
	summary := fmt.Sprintf("Move to %s failed: %s", cmp.Or(row.TargetComputerName, row.TargetComputerID), row.ErrorCode)
	monitors, err := s.env.ListMonitors(ctx, row.SessionID)
	if err != nil {
		return err
	}
	var undelivered []string
	for _, watch := range monitors {
		if watch.Undelivered {
			undelivered = append(undelivered, cmp.Or(watch.Summary, watch.ID))
		}
	}
	if len(undelivered) != 0 {
		summary += ". Undelivered monitor wakes: " + strings.Join(undelivered, ", ")
	}
	if err := s.manager.recordMoveMarker(
		ctx,
		row,
		row.SessionID,
		transcript.MarkerSessionMoveFailed,
		summary,
	); err != nil {
		return err
	}
	if err := s.recordConfirmedMoveRequest(ctx, row, admission.RequestID); err != nil {
		return err
	}
	snapshot.AbortSettled = true
	row.SnapshotJSON, err = moveJSONText(snapshot)
	if err != nil {
		return err
	}
	return s.update(ctx, row, false)
}

func (s *MoveService) cleanupSourceCapture(ctx context.Context, row *store.SessionMove, snapshot *moveSourceSnapshot) {
	var err error
	// A managed checkout needs its captured objects through cleanup and any later release preview.
	if snapshot.Capture.MoveID != "" && (row.Phase != store.MoveCommitted || snapshot.Checkout.ID == "") {
		err = s.worktrees.DropMoveSnapshot(ctx, snapshot.Checkout, snapshot.Capture)
	}
	// A bundle may have been written before its attempt was journaled.
	for attempt := int64(1); attempt <= maxMoveAttempts; attempt++ {
		if row.Phase != store.MoveCommitted || attempt != row.Attempt {
			err = errors.Join(err, removeMoveFile(s.bundlePath(row, attempt)))
		}
	}
	err = errors.Join(err, os.RemoveAll(s.moveDirectory(row)))
	if err != nil {
		s.manager.logger.Warn("session move snapshot cleanup failed", "move_id", row.MoveID, "error", err)
	}
}

func (s *MoveService) Complete(ctx context.Context, receipt MoveActivationReceipt, controller string) error {
	ctx, row, release, err := s.sourceLock(ctx, receipt.MoveID)
	if err != nil {
		return err
	}
	defer release()
	if (row.Phase != store.MoveCommitted && row.Phase != store.MoveMoved) ||
		receipt.ComputerID != row.TargetComputerID || receipt.SessionID != row.TargetSessionID ||
		receipt.Attempt != row.Attempt || receipt.PreparedReceiptDigest != preparedMoveDigest(&row) {
		return remoteproto.ErrMoveDecisionInvalid
	}
	if row.Phase == store.MoveMoved {
		return errors.Join(
			s.touchMoveController(ctx, &row, controller),
			s.settleMovedCheckout(ctx, &row, s.options.Retention == 0),
		)
	}
	// The journal outlives the source copy, which may be deleted after commit.
	if _, err := s.manager.sessionCatalog.SessionInstanceID(ctx, row.SessionID); err == nil {
		if err := s.recordSourceCompletion(ctx, &row); err != nil {
			return err
		}
	} else if !errors.Is(err, store.ErrSessionNotFound) {
		return err
	}
	row.ActivationReceiptJSON, err = moveJSONText(receipt)
	if err != nil {
		return err
	}
	now := s.manager.now()
	row.Phase, row.PhaseEnteredAt = store.MoveMoved, now
	row.RetainedUntil = now.Add(s.options.Retention)
	setMoveController(&row, controller, now)
	if err := s.update(ctx, &row, false); err != nil {
		return err
	}
	err = s.settleMovedCheckout(ctx, &row, s.options.Retention == 0)
	s.manager.publishMoveTransition(ctx, &row, events.SessionMoved)
	return err
}

func (s *MoveService) recordSourceCompletion(ctx context.Context, row *store.SessionMove) error {
	if row.AdmittedJSON != "" {
		var admission MoveAdmission
		if err := json.Unmarshal([]byte(row.AdmittedJSON), &admission); err != nil {
			return err
		}
		if err := s.recordConfirmedMoveRequest(ctx, row, admission.RequestID); err != nil {
			return err
		}
	}
	source := cmp.Or(row.SourceComputerName, row.SourceComputerID)
	target := cmp.Or(row.TargetComputerName, row.TargetComputerID)
	return s.manager.recordMoveMarker(ctx, row, row.SessionID, transcript.MarkerSessionMoved,
		fmt.Sprintf("Session moved · %s → %s", source, target))
}

func preparedMoveDigest(row *store.SessionMove) string {
	var receipt MovePreparedReceipt
	if json.Unmarshal([]byte(row.PreparedReceiptJSON), &receipt) != nil {
		return ""
	}
	_, digest, err := moveJSON(receipt)
	if err != nil {
		return ""
	}
	return digest
}

func (m *Manager) recordMoveMarker(ctx context.Context, row *store.SessionMove, id, kind, summary string) error {
	return m.recordSessionMoveMarker(ctx, id, kind, row.MoveID, summary, "move_id")
}

func (m *Manager) recordSessionMoveMarker(ctx context.Context, id, kind, key, summary, metadataKey string) error {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	marker, err := transcript.NewMarker(kind, summary, m.now(), map[string]any{metadataKey: key})
	if err != nil {
		return err
	}
	eventID := kind + ":" + key
	event, err := marker.AgentEvent(id, eventID)
	if err != nil {
		return err
	}
	content, err := marshalAgentEvent(event)
	if err != nil {
		return err
	}
	persisted, inserted, err := m.appendDurableSessionEvent(ctx, id, store.SessionEvent{
		ID: eventID, SessionID: id, TurnID: eventID, Type: event.Type, AgentName: meta.AgentName,
		Content: content, Timestamp: event.Timestamp,
	})
	if errors.Is(err, sessiondb.ErrEventIdentityCollision) {
		// The ID is unique per move and marker kind. A retry records a new timestamp, so the
		// stored row differs, but it already holds this marker.
		return nil
	}
	if err == nil && inserted {
		m.publishSessionEventByID(ctx, id, persisted)
	}
	return err
}
