package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"

	"fmt"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// PickProposal owns manual pick idempotency and queue admission in one transaction.
func (r *InstanceRepo) PickProposal(ctx context.Context, req agentinstance.PickRequest) (agentinstance.Pick, error) {
	if err := r.checkReady(ctx, "pick instance proposal"); err != nil {
		return agentinstance.Pick{}, err
	}
	if req.Actor != pickActorOperator {
		return agentinstance.Pick{}, agentinstance.ErrProposalPickOperatorOnly
	}
	var metrics proposalMetrics
	var pick agentinstance.Pick
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"pick instance proposal",
		func(ctx context.Context, tx *store.WriteTx) error {
			metrics = metrics[:0] // A busy write can run this callback again.
			q := sqlcgen.New(tx)
			key := sqlcgen.GetProposalDispositionParams{
				InstanceID:    req.InstanceID,
				ReportID:      req.ReportID,
				ProposalIndex: int64(req.ProposalIndex),
			}
			proposal, current, err := proposalForMutation(ctx, q, key, req.Actions)
			if err != nil {
				return err
			}
			switch agentinstance.ProposalDispositionState(current.State) {
			case agentinstance.ProposalDispositionDismissed:
				return agentinstance.ErrAlreadyDismissed
			case agentinstance.ProposalDispositionSnoozed:
				if _, err := q.ClearProposalSnooze(ctx, sqlcgen.ClearProposalSnoozeParams(key)); err != nil {
					return err
				}
			}
			now := r.now()
			pick, err = insertInstancePick(ctx, tx, req, proposal, now)
			if err == nil {
				err = metrics.recordProposalOutcome(ctx, q, key, proposal, outcomePicked, now)
			}
			return err
		},
	)
	metrics.publish(ctx, err)
	return pick, err
}

func insertInstancePick(
	ctx context.Context,
	exec globalSQLExecutor,
	req agentinstance.PickRequest,
	p agentinstance.ProposalPayload,
	now time.Time,
) (agentinstance.Pick, error) {
	q := sqlcgen.New(exec)
	target, err := activePickTarget(ctx, q, req.InstanceID)
	if err != nil {
		return agentinstance.Pick{}, err
	}
	generation, err := q.GetSessionInputGeneration(ctx, target)
	if err != nil {
		return agentinstance.Pick{}, err
	}
	id, err := store.NewID("input")
	if err != nil {
		return agentinstance.Pick{}, err
	}
	text, err := agentinstance.PickPromptText(p, p.Action)
	if err != nil {
		return agentinstance.Pick{}, err
	}
	entry := store.SessionInputQueueInsert{
		ID:                id,
		SessionID:         target,
		MessageID:         fmt.Sprintf("pick:%s:%d", req.ReportID, req.ProposalIndex),
		Text:              text,
		Mode:              store.SessionInputQueueModeQueue,
		Delivery:          store.SessionInputDeliveryAfterTurn,
		SessionGeneration: generation,
		QueueCap:          req.QueueCap,
		Now:               now,
		HumanIngress:      req.Actor == pickActorOperator,
	}
	if err := setAutoPickMetadata(&entry, req, p); err != nil {
		return agentinstance.Pick{}, err
	}
	if err := admitPickInput(ctx, exec, entry); err != nil {
		return agentinstance.Pick{}, err
	}
	action := ""
	if p.Action != nil {
		action = p.Action.ID
	}
	eventID := ""
	if req.Schedule != nil && req.Schedule.ActionID != "" {
		eventID = req.Schedule.EventID
	}
	err = q.InsertProposalPick(
		ctx,
		sqlcgen.InsertProposalPickParams{
			ReportID:        req.ReportID,
			ProposalIndex:   int64(req.ProposalIndex),
			InstanceID:      req.InstanceID,
			ActionID:        sql.NullString{String: action, Valid: action != ""},
			Actor:           req.Actor,
			TargetSessionID: target,
			QueueEntryID:    sql.NullString{String: id, Valid: true},
			PickedAt:        store.FormatTimestamp(now), EventID: eventID,
		},
	)
	if err == nil {
		recordCasePick(ctx, exec, req, p, target, id, now)
	}
	return agentinstance.Pick{
		InstanceID:    req.InstanceID,
		ReportID:      req.ReportID,
		ProposalIndex: req.ProposalIndex,
		Actor:         req.Actor,
		ActionID:      action,
		TargetSession: target,
		QueueEntryID:  id,
		State:         inputStatusQueued,
		PickedAt:      now,
	}, err
}

func activePickTarget(ctx context.Context, q *sqlcgen.Queries, instanceID string) (string, error) {
	instance, err := q.GetAgentInstance(ctx, instanceID)
	if err != nil {
		return "", err
	}
	if instance.State != instanceStateActive || instance.ArchivedAt.Valid {
		return "", agentinstance.ErrInstanceNotActive
	}
	target := instance.MainSessionID.String
	if target == "" {
		return "", agentinstance.ErrNoMainSession
	}
	return target, nil
}

func pickQueueState(status string) string {
	switch status {
	case inputStatusQueued, "dispatching":
		return inputStatusQueued
	case store.SessionInputQueueStatusSent:
		return "delivered"
	case caseStatusCanceled:
		return "cancelled" //nolint:misspell // projected wire enum
	default:
		return pickStateFailed
	}
}

const (
	runtimeStatusRunning   = "running"
	checkInDecisionDenied  = "denied"
	instanceReportProposal = "proposal"
	instanceStateActive    = "active"
	pickActorAutoAccept    = "auto_accept"
	pickActorOperator      = "operator"
	pickStateFailed        = "failed"
	inputStatusQueued      = "queued"
	autoAcceptStatusNone   = "none"
)

func setAutoPickMetadata(
	entry *store.SessionInputQueueInsert,
	req agentinstance.PickRequest,
	p agentinstance.ProposalPayload,
) error {
	if req.Actor == pickActorAutoAccept {
		turn, err := store.NewID("turn")
		if err != nil {
			return err
		}
		run, err := store.NewID("run")
		if err != nil {
			return err
		}
		metadata, err := json.Marshal(
			map[string]any{
				"kind":                       pickActorAutoAccept,
				loopRunEventPayloadKeyReason: "proposal_auto_accept",
				"summary":                    p.Title,
				"instance_id":                req.InstanceID,
				"report_id":                  req.ReportID,
				"proposal_index":             req.ProposalIndex,
				"schedule":                   req.Schedule, "authority_digest": req.AuthorityDigest,
			},
		)
		if err != nil {
			return err
		}
		entry.OwnerKind = store.SessionInputOwnerSynthetic
		entry.TurnID = turn
		entry.SyntheticPrompt = &store.SessionInputSyntheticPrompt{RunID: run, Metadata: metadata}
	}
	return nil
}

func admitPickInput(ctx context.Context, exec globalSQLExecutor, entry store.SessionInputQueueInsert) error {
	entry = entry.Normalize()
	if err := entry.Validate(); err != nil {
		return err
	}
	if err := checkSessionInputQueueCap(ctx, exec, entry); err != nil {
		return err
	}
	if _, err := insertSessionInputQueueEntry(ctx, exec, entry); err != nil {
		return err
	}
	return nil
}
