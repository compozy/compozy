package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// PickAdmission binds the last authorization check to one claimed synthetic entry.
type PickAdmission struct {
	Repo               *InstanceRepo
	SessionID, EntryID string
	Resolve            func(context.Context, string) (heartbeat.CheckTarget, error)
	Limit              int
}

type pickProof struct {
	queuedText      string
	Schedule        *agentinstance.PickSchedule `json:"schedule"`
	AuthorityDigest string                      `json:"authority_digest"`
}

func (a PickAdmission) AdmitAutoPick(ctx context.Context, reportID string, index int) error {
	return a.admitPick(ctx, reportID, index, nil)
}

func (a PickAdmission) admitPick(
	ctx context.Context, reportID string, index int, correction *store.DeliveryCheck,
) error {
	key := sqlcgen.GetProposalPickParams{ReportID: reportID, ProposalIndex: int64(index)}
	pick, err := a.Repo.readQueries.GetProposalPick(ctx, key)
	if correction != nil && errors.Is(err, sql.ErrNoRows) {
		return a.commitPickAdmission(ctx, key, nil, correction)
	}
	if err != nil {
		return err
	}
	if !a.ownsPick(&pick, correction) {
		return agentinstance.ErrScopeMismatch
	}
	if pick.Actor == pickActorOperator {
		return nil
	}
	return a.commitPickAdmission(ctx, key, &pick, correction)
}

func (a PickAdmission) commitPickAdmission(
	ctx context.Context,
	key sqlcgen.GetProposalPickParams,
	pick *sqlcgen.GetProposalPickRow,
	correction *store.DeliveryCheck,
) error {
	r := a.Repo
	var target heartbeat.CheckTarget
	var digest string
	var err error
	if pick != nil {
		target, err = a.Resolve(ctx, pick.InstanceID)
		if err != nil {
			return err
		}
		digest, err = heartbeat.AuthorityDigest(target.Policy.Frontmatter.CheckIns,
			heartbeat.AuthorityActions(target.Policy.Frontmatter.Actions), target.ReadOnlyTools)
		if err != nil {
			return err
		}
	}
	var refused bool
	var trip *store.InstancePauseTrip
	err = store.ExecuteWriteOperation(
		ctx,
		r.db,
		"admit automatic pick",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			now := r.now()
			trip = nil
			if pick == nil {
				refused = true
				return a.blockMissingPick(ctx, q, key, correction, now)
			}
			owned, proof, err := a.claimedPick(ctx, q, pick, correction)
			if correction != nil && errors.Is(err, sql.ErrNoRows) {
				// Retention can run between the first read and the write transaction.
				refused = true
				return a.blockMissingPick(ctx, q, key, correction, now)
			}
			if err != nil {
				return err
			}
			reason, err := a.refusal(ctx, q, owned, &target, proof, digest, now)
			if err != nil {
				return err
			}
			if correction != nil && reason == "" {
				reason = correctionProofRefusal(owned, proof)
			}
			if reason == "" {
				original := a
				original.EntryID = pick.QueueEntryID.String
				reason, trip, err = original.checkLimits(ctx, q, now)
				if err != nil {
					return err
				}
			}
			refused = reason != ""
			if !refused {
				return nil
			}
			if correction != nil {
				return blockPickCorrection(ctx, q, correction, owned, proof.Schedule, reason, now)
			}
			return cancelAutoPick(ctx, q, owned, proof.Schedule, reason, now)
		},
	)
	if err != nil {
		return err
	}
	if trip != nil {
		return errors.Join(agentinstance.ErrAutoPickRefused, &store.DailyBudgetTurnBlockedError{PausedInstance: trip})
	}
	if refused {
		return agentinstance.ErrAutoPickRefused
	}
	return nil
}

func (a PickAdmission) ownsPick(pick *sqlcgen.GetProposalPickRow, correction *store.DeliveryCheck) bool {
	if correction != nil {
		return pick.TargetSessionID == correction.OriginSessionID &&
			(pick.Actor == pickActorOperator || pick.Actor == pickActorAutoAccept)
	}
	return pick.Actor == pickActorAutoAccept && pick.TargetSessionID == a.SessionID &&
		pick.QueueEntryID.String == a.EntryID
}

func readPickProof(row *sqlcgen.SessionInputQueue) (pickProof, error) {
	var input struct {
		Metadata pickProof `json:"metadata"`
	}
	err := json.Unmarshal([]byte(row.SyntheticPromptJson.String), &input)
	input.Metadata.queuedText = row.Text
	return input.Metadata, err
}

func (a PickAdmission) refusal(ctx context.Context, q *sqlcgen.Queries, pick *sqlcgen.AgentInstanceProposalPick,
	target *heartbeat.CheckTarget, proof pickProof, digest string, now time.Time) (string, error) {
	instance, err := q.GetAgentInstance(ctx, pick.InstanceID)
	if err != nil {
		return "", err
	}
	if instance.State != instanceStateActive || instance.ArchivedAt.Valid || target.Gate != "" ||
		!target.Policy.Enabled {
		return pickReasonInactive, nil
	}
	if instance.MainSessionID.String != a.SessionID {
		return pickReasonNoMain, nil
	}
	actions := target.Policy.Frontmatter.Actions
	index := slices.IndexFunc(
		actions,
		func(action heartbeat.ActionDecl) bool { return action.ID == pick.ActionID.String },
	)
	if index < 0 {
		return pickReasonMissing, nil
	}
	reason, err := scheduleRefusal(ctx, q, instance, proof.Schedule, actions[index], now)
	if reason != "" || err != nil {
		return reason, err
	}
	if proof.AuthorityDigest == "" {
		if proof.Schedule != nil || pick.EventID != "" {
			return pickReasonUnapproved, nil
		}
		matches, err := matchesLegacyPick(ctx, q, pick, actions[index], proof.queuedText)
		if err != nil {
			return "", err
		}
		if !matches {
			return pickReasonUnapproved, nil
		}
	} else if proof.AuthorityDigest != digest {
		return pickReasonUnapproved, nil
	}
	approved, err := autoPickAuthorityDigest(ctx, q, &heartbeat.FinishRequest{
		AuthorityDigest: digest, DefinitionDir: target.DefinitionDir,
	}, instance.ProfileID)
	if err != nil {
		return "", err
	}
	if digest == "" || approved != digest {
		return pickReasonUnapproved, nil
	}
	return "", nil
}

// Older queue entries contain the complete prompt but no authority digest.
func matchesLegacyPick(ctx context.Context, q *sqlcgen.Queries, pick *sqlcgen.AgentInstanceProposalPick,
	action heartbeat.ActionDecl, queued string) (bool, error) {
	report, err := q.GetInstanceReportForPick(ctx, sqlcgen.GetInstanceReportForPickParams{
		ID: pick.ReportID, InstanceID: pick.InstanceID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if report.Kind != instanceReportProposal {
		return false, nil
	}
	proposals, err := pickProposals(
		[]byte(report.Payload), []agentinstance.ActionSnapshot{agentinstance.ActionSnapshot(action)},
	)
	if err != nil || pick.ProposalIndex < 0 || pick.ProposalIndex >= int64(len(proposals)) {
		return false, nil
	}
	proposal := proposals[pick.ProposalIndex]
	if proposal.Action == nil {
		return false, nil
	}
	prompt, err := agentinstance.PickPromptText(proposal, proposal.Action)
	return err == nil && store.NormalizeSessionInputText(prompt, nil) == queued, nil
}

func (a PickAdmission) checkLimits(ctx context.Context, q *sqlcgen.Queries, now time.Time,
) (string, *store.InstancePauseTrip, error) {
	earlier, err := q.CountEarlierAutoPicks(ctx, sqlcgen.CountEarlierAutoPicksParams{
		EntryID: a.EntryID, Since: store.FormatTimestamp(now.Add(-24 * time.Hour)),
	})
	if err != nil {
		return "", nil, err
	}
	if earlier >= int64(a.Limit) {
		return pickReasonLimit, nil, nil
	}
	allowed, trip, err := admitDailyBudgetTurnTx(ctx, q, a.SessionID, now)
	if err != nil {
		return "", nil, err
	}
	if !allowed {
		return pickReasonLimit, trip, nil
	}
	return "", nil, nil
}

func cancelAutoPick(ctx context.Context, q *sqlcgen.Queries, pick *sqlcgen.AgentInstanceProposalPick,
	schedule *agentinstance.PickSchedule, reason string, now time.Time) error {
	stamp := store.FormatTimestamp(now)
	changed, err := q.CancelRefusedAutoPick(ctx, sqlcgen.CancelRefusedAutoPickParams{
		ID: pick.QueueEntryID.String, UpdatedAt: stamp, CanceledAt: sql.NullString{String: stamp, Valid: true},
	})
	if err != nil || changed == 0 {
		return err
	}
	return recordPickRefusal(ctx, q, pick, schedule, reason, now, nil)
}

func cancelQueuedAutoPicks(ctx context.Context, q *sqlcgen.Queries, id string, now time.Time) error {
	picks, err := q.ListQueuedAutoPicks(ctx, id)
	if err != nil {
		return err
	}
	for i := range picks {
		if err := refuseQueuedPick(ctx, q, picks[i].QueueEntryID.String, pickReasonInactive, now); err != nil {
			return err
		}
	}
	return nil
}

func refuseQueuedPick(ctx context.Context, q *sqlcgen.Queries, id, reason string, now time.Time) error {
	pick, err := q.GetAutoPickForEntry(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	row, err := q.GetSessionInputQueueEntryByID(ctx, id)
	if err != nil {
		return err
	}
	proof, err := readPickProof(&row)
	if err != nil {
		return err
	}
	return cancelAutoPick(ctx, q, &pick, proof.Schedule, reason, now)
}

func (a PickAdmission) claimedPick(ctx context.Context, q *sqlcgen.Queries, original *sqlcgen.GetProposalPickRow,
	correction *store.DeliveryCheck,
) (*sqlcgen.AgentInstanceProposalPick, pickProof, error) {
	owned, err := q.GetAutoPickForEntry(ctx, original.QueueEntryID.String)
	if err != nil {
		return nil, pickProof{}, err
	}
	if owned.ReportID != original.ReportID || owned.ProposalIndex != original.ProposalIndex ||
		owned.InstanceID != original.InstanceID || owned.TargetSessionID != original.TargetSessionID {
		return nil, pickProof{}, agentinstance.ErrScopeMismatch
	}
	row, err := q.GetSessionInputQueueEntryByID(ctx, original.QueueEntryID.String)
	if err != nil {
		return nil, pickProof{}, err
	}
	status := store.SessionInputQueueStatusDispatching
	if correction != nil {
		status = store.SessionInputQueueStatusSent
		if err := a.checkCorrectionOwner(ctx, q, correction, row.MessageID); err != nil {
			return nil, pickProof{}, err
		}
	}
	if row.SessionID != owned.TargetSessionID || row.OwnerKind.String != store.SessionInputOwnerSynthetic ||
		row.Status != status {
		return nil, pickProof{}, agentinstance.ErrScopeMismatch
	}
	proof, err := readPickProof(&row)
	return &owned, proof, err
}
