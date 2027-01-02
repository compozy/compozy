package globaldb

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// AdmitPickCorrection checks the sent pick and the claimed correction in the same transaction.
func (a PickAdmission) AdmitPickCorrection(
	ctx context.Context, reportID string, index int, check store.DeliveryCheck,
) error {
	return a.admitPick(ctx, reportID, index, &check)
}

func (a PickAdmission) checkCorrectionOwner(ctx context.Context, q *sqlcgen.Queries, check *store.DeliveryCheck,
	original *sqlcgen.SessionInputQueue) error {
	current, err := readDelivery(ctx, q, check.OriginSessionID, check.RequestID)
	if err != nil {
		return err
	}
	if current != *check || current.State != inputStatusQueued || original.MessageID != current.RequestID ||
		current.CorrectionSessionID != a.SessionID || current.CorrectionMessageID != current.CorrectionID() {
		return agentinstance.ErrScopeMismatch
	}
	entry, err := deliveryInput(ctx, q, current)
	if err != nil {
		return err
	}
	if entry.ID != a.EntryID || entry.Status != store.SessionInputQueueStatusDispatching {
		return agentinstance.ErrScopeMismatch
	}
	return nil
}

func correctionProofRefusal(pick *sqlcgen.AgentInstanceProposalPick, proof pickProof) string {
	if proof.AuthorityDigest == "" {
		return pickReasonUnapproved
	}
	if pick.EventID != "" && (proof.Schedule == nil || proof.Schedule.EventID != pick.EventID ||
		proof.Schedule.ActionID != pick.ActionID.String) {
		return pickReasonChanged
	}
	return ""
}

func blockPickCorrection(ctx context.Context, q *sqlcgen.Queries, check *store.DeliveryCheck,
	pick *sqlcgen.AgentInstanceProposalPick, schedule *agentinstance.PickSchedule, reason string, now time.Time) error {
	entry, err := deliveryInput(ctx, q, *check)
	if err != nil {
		return err
	}
	if err := cancelReplacedSessionInput(ctx, q, &entry, now); err != nil {
		return err
	}
	next := *check
	next.State, next.UpdatedAt = "blocked", now.UnixMilli()
	if err := saveDeliveryCheck(ctx, q, next); err != nil {
		return err
	}
	return recordPickRefusal(ctx, q, pick, schedule, reason, now, &next)
}

func recordPickRefusal(ctx context.Context, q *sqlcgen.Queries, pick *sqlcgen.AgentInstanceProposalPick,
	schedule *agentinstance.PickSchedule, reason string, now time.Time, delivery *store.DeliveryCheck) error {
	if err := recordActionDecision(ctx, q, schedule, pickStateRefused, reason); err != nil {
		return err
	}
	reportID, err := store.NewID("arpt")
	if err != nil {
		return err
	}
	source := "turn:" + pick.QueueEntryID.String
	fields := map[string]any{
		"reason": reason, eventDetailKey: "The agent cannot run this action.", "action_id": pick.ActionID.String,
		"report_id": pick.ReportID,
	}
	if delivery != nil {
		// The delivery publisher uses the same key after a restart.
		source = delivery.ReportSourceKey()
		fields["delivery_state"], fields["request_id"] = delivery.State, delivery.RequestID
		fields["origin_session_id"], fields["turn_id"] = delivery.OriginSessionID, delivery.CheckedTurnID
		fields["gap"], fields["next_action"] = delivery.Gap, delivery.NextAction
		if delivery.EvidenceJSON != "" {
			fields["evidence"] = jsontext.Value(delivery.EvidenceJSON)
		}
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return insertReportWithNotice(ctx, q, sqlcgen.InsertAgentInstanceReportParams{
		ID: reportID, InstanceID: pick.InstanceID, SourceKey: source,
		Kind: instanceReportKindFailure, Payload: string(payload), CreatedAt: store.FormatTimestamp(now),
	}, &noticeRequest{})
}
