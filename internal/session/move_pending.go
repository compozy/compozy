package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const (
	movePendingTurn    = "turn"
	movePendingWriters = "writers_changed"
)

func validateMoveGrant(grant MoveGrant, account string) error {
	if grant.Local {
		return nil
	}
	if grant.AccountID != account || grant.DeviceID == "" ||
		!slices.Contains(grant.Scopes, remoteproto.ScopeSessions) ||
		!slices.Contains(grant.Scopes, remoteproto.ScopeTerminal) ||
		!slices.Contains(grant.Scopes, remoteproto.ScopeFilesW) {
		return moveError("move_scope_missing")
	}
	return nil
}

func (s *MoveService) moveInputBusy(ctx context.Context, info *Info) (bool, error) {
	if info.Prompting || (info.State != StateActive && info.State != StateStopped) {
		return true, nil
	}
	queue, err := s.manager.InputQueueSummary(ctx, info.ID)
	return queue.PendingInputs != 0, err
}

func (s *MoveService) scheduleFreeze(id string) {
	s.manager.startTrackedPromptTask(func() {
		if err := s.freeze(s.manager.fallbackLifecycleContext(), id); err != nil {
			s.manager.logger.Warn("session move freeze failed", "move_id", id, "error", err)
		}
	})
}

func (s *MoveService) claimPendingMove(ctx context.Context, observed *store.SessionMove) (bool, error) {
	if observed.PendingReason == movePendingWriters && s.manager.now().Before(observed.DeadlineAt) {
		return false, nil
	}
	ctx, release, err := s.manager.lockMoveAdmission(ctx, observed.SessionID, true)
	if errors.Is(err, ErrPromptInProgress) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer release()
	row, err := s.Journal(ctx, observed.MoveID)
	if err != nil {
		return false, err
	}
	if row.Role != store.MoveRoleSource || row.Phase != store.MovePending {
		return false, nil
	}
	if row.PendingReason == movePendingWriters {
		if s.manager.now().Before(row.DeadlineAt) {
			return false, nil
		}
		_, err := s.decideSource(
			ctx,
			&row,
			MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: moveWritersChangedCode},
			true,
		)
		return false, err
	}
	info, err := s.manager.Status(ctx, row.SessionID)
	if err != nil {
		return false, err
	}
	busy, err := s.moveInputBusy(ctx, info)
	if err != nil || busy {
		return false, err
	}
	if !s.moveGrantStillValid(ctx, row.GrantJSON) {
		_, err := s.decideSource(
			ctx,
			&row,
			MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: "move_scope_missing"},
			true,
		)
		return false, err
	}
	s.setFreezing(&row)
	if err := s.update(ctx, &row, false); err != nil {
		return false, err
	}
	return true, nil
}

func (s *MoveService) setFreezing(row *store.SessionMove) {
	now := s.manager.now()
	row.Phase, row.PendingReason = store.MoveFreezing, ""
	row.PhaseEnteredAt, row.DeadlineAt = now, now.Add(s.options.PhaseTimeout)
}

func (s *MoveService) moveGrantStillValid(ctx context.Context, encoded string) bool {
	if encoded == moveLocalComputerJSON {
		return true
	}
	var grant MoveGrant
	return json.Unmarshal([]byte(encoded), &grant) == nil && !grant.Local &&
		s.env.MoveGrantChecker != nil && s.env.MoveGrantChecker(ctx, grant)
}

type MoveWriterConfirmation struct {
	WritersRevision  int64    `json:"writers_revision"`
	ConfirmedWriters []string `json:"confirmed_writers"`
}

func MoveWriterIDsMatch(writers []MoveWriter, ids []string) bool {
	available := make([]string, 0, len(writers))
	for _, writer := range writers {
		available = append(available, writer.ApprovalID())
	}
	return slices.Equal(slices.Sorted(slices.Values(available)), slices.Sorted(slices.Values(ids)))
}

func readMoveWriters(row *store.SessionMove) (moveWriters, error) {
	var writers moveWriters
	err := json.Unmarshal([]byte(row.WritersJSON), &writers)
	return writers, err
}

func (s *MoveService) askMoveWriters(
	ctx context.Context,
	row *store.SessionMove,
	writers moveWriters,
	current []MoveWriter,
) error {
	now := s.manager.now()
	row.Phase, row.PendingReason = store.MovePending, movePendingWriters
	row.PhaseEnteredAt, row.DeadlineAt = now, now.Add(s.options.PhaseTimeout)
	row.WritersRevision++
	writers.Current = current
	var err error
	row.WritersJSON, err = moveJSONText(writers)
	if err != nil {
		return err
	}
	if err := s.update(ctx, row, false); err != nil {
		return err
	}
	s.manager.PublishMoveEvent(ctx, row.SessionID, events.SessionMoveWritersChanged,
		row.MoveID+":"+row.PhaseEnteredAt.Format(time.RFC3339Nano), map[string]any{
			"move_id": row.MoveID, "writers_revision": row.WritersRevision,
			"current": moveEventWriters(current), "confirmed": moveEventWriters(writers.Confirmed),
		})
	return nil
}

func (s *MoveService) Reconfirm(
	ctx context.Context,
	id, controller string,
	confirmation MoveWriterConfirmation,
	grant MoveGrant,
) (store.SessionMove, error) {
	ctx, row, release, err := s.sourceLock(ctx, id)
	if err != nil {
		return row, err
	}
	defer release()
	snapshot, _, err := decodeMoveSource(&row)
	if err != nil {
		return row, err
	}
	if err := validateMoveGrant(grant, snapshot.AccountID); err != nil {
		return row, err
	}
	writers, err := readMoveWriters(&row)
	if err != nil {
		return row, err
	}
	if moveWritersAlreadyConfirmed(&row, &writers, &confirmation) {
		return row, nil
	}
	if row.Phase != store.MovePending || row.PendingReason != movePendingWriters {
		return row, ErrMoveConflict
	}
	if !s.manager.now().Before(row.DeadlineAt) {
		_, err := s.decideSource(
			ctx,
			&row,
			MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: moveWritersChangedCode},
			true,
		)
		if err != nil {
			return row, err
		}
		return row, &ErrMoveWritersChanged{Current: writers.Current, Revision: row.WritersRevision}
	}
	info, err := s.manager.Status(ctx, row.SessionID)
	if err != nil {
		return row, err
	}
	releaseWriters, err := s.manager.lockMoveWriters(ctx, row.SessionID)
	if err != nil {
		return row, err
	}
	defer releaseWriters()
	current, err := s.env.ListWriters(ctx, info)
	if err != nil {
		return row, &MoveError{Code: moveWriterStopFailedCode, Cause: err}
	}
	if !equalMoveWriters(current, writers.Current) {
		if err := s.askMoveWriters(ctx, &row, writers, current); err != nil {
			return row, err
		}
		return row, &ErrMoveWritersChanged{Current: current, Revision: row.WritersRevision}
	}
	if confirmation.WritersRevision != row.WritersRevision ||
		!MoveWriterIDsMatch(current, confirmation.ConfirmedWriters) {
		return row, &ErrMoveWritersChanged{Current: current, Revision: row.WritersRevision}
	}
	err = s.acceptMoveWriters(ctx, &row, info, &writers, current, controller, &grant)
	return row, err
}

func moveWritersAlreadyConfirmed(
	row *store.SessionMove, writers *moveWriters, confirmation *MoveWriterConfirmation,
) bool {
	return writers.AcceptedRevision > 0 && row.WritersRevision == writers.AcceptedRevision &&
		confirmation.WritersRevision == writers.AcceptedRevision &&
		MoveWriterIDsMatch(writers.Confirmed, confirmation.ConfirmedWriters)
}

func (s *MoveService) acceptMoveWriters(
	ctx context.Context, row *store.SessionMove, info *Info, writers *moveWriters,
	current []MoveWriter, controller string, grant *MoveGrant,
) error {
	busy, err := s.moveInputBusy(ctx, info)
	if err != nil {
		return err
	}
	writers.Confirmed, writers.AcceptedRevision = current, row.WritersRevision
	row.WritersJSON, err = moveJSONText(writers)
	if err != nil {
		return err
	}
	row.GrantJSON = `"local"`
	if !grant.Local {
		row.GrantJSON, err = moveJSONText(grant)
		if err != nil {
			return err
		}
	}
	setMoveController(row, controller, s.manager.now())
	s.setFreezing(row)
	if busy {
		row.Phase, row.PendingReason, row.DeadlineAt = store.MovePending, movePendingTurn, time.Time{}
	}
	if err := s.update(ctx, row, false); err != nil {
		return err
	}
	if !busy {
		s.scheduleFreeze(row.MoveID)
	}
	return nil
}

// checkMoveAdmissionInspection refuses a start whose policy or writer list no longer matches
// the session. A changed writer list returns the current list before anything stops.
func checkMoveAdmissionInspection(inspection *MoveSourceInspection, admission *MoveAdmission) error {
	if err := inspection.Git.CheckHistory(admission.KnownCommits); err != nil {
		return err
	}
	policyDigest, err := MovePolicyDigest(inspection.Session)
	if err != nil {
		return err
	}
	if policyDigest != admission.PolicyDigest {
		return &MoveError{Code: movePolicyUnsupportedCode, Cause: ErrMovePolicyChanged}
	}
	// The coordinator is not guaranteed to be the upgraded build: an older coordinator
	// relays the token-bearing policy without the session_move/2 assertion. The source is
	// the component that minted the tokens, so it fail-closes here unless the admission
	// carries an explicit target capability confirmation. Root-only moves stay on /1.
	if MovePolicyHasAdditionalDirTokens(inspection.Session.PermissionPolicy) &&
		!admission.TargetAddDirTokensSupported {
		return moveError(moveUnsupportedVersionCode)
	}
	if !moveWritersCovered(inspection.Writers, admission.ConfirmedWriters) {
		return &ErrMoveWritersChanged{Current: inspection.Writers}
	}
	return nil
}

func moveWritersCovered(current, confirmed []MoveWriter) bool {
	for _, writer := range current {
		if !slices.ContainsFunc(confirmed, func(approved MoveWriter) bool {
			return writer.ID == approved.ID && writer.Kind == approved.Kind &&
				writer.PID == approved.PID && writer.StartedAt.Equal(approved.StartedAt)
		}) {
			return false
		}
	}
	return true
}

func equalMoveWriters(left, right []MoveWriter) bool {
	return slices.EqualFunc(sortedMoveWriters(left), sortedMoveWriters(right), func(a, b MoveWriter) bool {
		return a.ID == b.ID && a.Kind == b.Kind && a.Name == b.Name && a.Command == b.Command &&
			a.PID == b.PID && a.StartedAt.Equal(b.StartedAt)
	})
}

func sortedMoveWriters(writers []MoveWriter) []MoveWriter {
	result := slices.Clone(writers)
	slices.SortFunc(result, func(a, b MoveWriter) int {
		return cmp.Or(strings.Compare(a.Kind+"\x00"+a.ID, b.Kind+"\x00"+b.ID), cmp.Compare(a.PID, b.PID))
	})
	return result
}
