package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// casePick is one picked proposal being written into the cases of its signals.
type casePick struct {
	q               *sqlcgen.Queries
	instance        sqlcgen.AgentInstance
	req             agentinstance.PickRequest
	title           string
	target, queueID string
	now             time.Time
}

func recordCasePick(
	ctx context.Context,
	exec globalSQLExecutor,
	req agentinstance.PickRequest,
	p agentinstance.ProposalPayload,
	target, queueID string,
	now time.Time,
) {
	pick := &casePick{q: sqlcgen.New(exec), req: req, title: p.Title, target: target, queueID: queueID, now: now}
	var err error
	pick.instance, err = pick.q.GetAgentInstance(ctx, req.InstanceID)
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", caseKindPick, "error", err)
		return
	}
	for _, key := range p.ItemKeys {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) != 3 || parts[0] != loopRuntimeSourcePayloadKey {
			continue
		}
		signals, err := caseReportSignals(
			ctx, pick.q, pick.instance, req.ReportID, req.ProposalIndex, parts[1], parts[2],
		)
		if err != nil {
			warnCaseRead(ctx, "case ledger write failed", "transition", caseKindPick, "error", err)
			continue
		}
		for _, signal := range signals {
			caseID := signal.CaseID
			caseSavepoint(ctx, exec, caseKindPick, &caseID, req.ReportID, now, func() error {
				return pick.write(ctx, caseID, signal.ID)
			})
		}
	}
}

func (p *casePick) write(ctx context.Context, caseID, signalID string) error {
	id := "pick_" + p.req.ReportID + "_" + strconv.Itoa(p.req.ProposalIndex) + "_" + caseID
	count, err := p.q.CaseAttemptSignalCount(
		ctx,
		sqlcgen.CaseAttemptSignalCountParams{AttemptID: id, SignalID: signalID},
	)
	if err != nil || count > 0 {
		return err
	}
	if err := p.insertAttempt(ctx, id, caseID); err != nil {
		return err
	}
	if err := p.q.InsertCaseAttemptSignal(
		ctx,
		sqlcgen.InsertCaseAttemptSignalParams{
			AttemptID: id,
			SignalID:  signalID,
			Evidence:  caseEvidenceRecorded,
			Rule:      caseRulePickedTurn,
		},
	); err != nil {
		return err
	}
	return p.q.MarkCaseDirty(
		ctx,
		sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(p.now)},
	)
}

// insertAttempt records the pick under the check that proposed it, when that check is known.
func (p *casePick) insertAttempt(ctx context.Context, id, caseID string) error {
	report, err := p.q.GetCaseReport(ctx, p.req.ReportID)
	if err != nil {
		return err
	}
	var callerID sql.NullString
	caller, err := p.q.GetCaseAttempt(ctx, caseCheckPrefix+strings.TrimPrefix(report.SourceKey, "occ:")+"_"+caseID)
	if err == nil {
		callerID = sql.NullString{String: caller.ID, Valid: true}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return p.q.InsertCaseAttempt(
		ctx,
		sqlcgen.InsertCaseAttemptParams{
			ID:              id,
			CaseID:          caseID,
			Kind:            caseKindPick,
			CallerAttemptID: callerID,
			CallerSessionID: caller.SessionID,
			SessionID:       p.target,
			ProfileID:       p.instance.ProfileID,
			WorkspaceID:     p.instance.WorkspaceID,
			ReportID:        p.req.ReportID,
			ProposalIndex:   strconv.Itoa(p.req.ProposalIndex),
			AdmissionID:     p.queueID,
			AgentName:       p.instance.AgentName,
			Title:           p.title,
			LastStatus:      goalCheckpointPhaseQueued,
			StartedAt:       store.FormatTimestamp(p.now),
		},
	)
}

// caseProposals is one finished check writing its proposals into the cases of their signals.
type caseProposals struct {
	q        *sqlcgen.Queries
	instance sqlcgen.AgentInstance
	req      *heartbeat.FinishRequest
	wake     sqlcgen.AgentInstanceWakeState
	reportID string
}

// caseProposal is one proposal of one signal.
type caseProposal struct {
	index            int
	title            string
	caseID, signalID string
}

func recordCaseFinish(
	ctx context.Context,
	exec globalSQLExecutor,
	req *heartbeat.FinishRequest,
	wake sqlcgen.AgentInstanceWakeState,
) {
	if req.NoSession {
		wake.TriageSessionID = ""
	}
	recordCaseChecks(ctx, exec, req, wake)
	if req.Report == nil {
		return
	}
	batch := &caseProposals{q: sqlcgen.New(exec), req: req, wake: wake}
	proposals, err := batch.load(ctx)
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", instanceReportProposal, "error", err)
		return
	}
	for index, proposal := range proposals {
		for _, key := range proposal.ItemKeys {
			batch.record(ctx, exec, key, caseProposal{index: index, title: proposal.Title})
		}
	}
}

func (b *caseProposals) load(ctx context.Context) ([]heartbeat.TriageProposal, error) {
	report, err := b.q.GetAgentInstanceReportBySource(
		ctx,
		sqlcgen.GetAgentInstanceReportBySourceParams{
			InstanceID: b.req.InstanceID,
			SourceKey:  "occ:" + b.req.OccurrenceID,
		},
	)
	if err != nil {
		return nil, err
	}
	b.reportID = report.ID
	b.instance, err = b.q.GetAgentInstance(ctx, b.req.InstanceID)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Proposals []heartbeat.TriageProposal `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(report.Payload), &payload); err != nil {
		return nil, err
	}
	return payload.Proposals, nil
}

func (b *caseProposals) record(ctx context.Context, exec globalSQLExecutor, key string, proposal caseProposal) {
	parts := strings.SplitN(key, ":", 3)
	if len(parts) != 3 || parts[0] != loopRuntimeSourcePayloadKey {
		return
	}
	signals, err := caseReportSignals(ctx, b.q, b.instance, b.reportID, proposal.index, parts[1], parts[2])
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", instanceReportProposal, "error", err)
		return
	}
	for _, signal := range signals {
		proposal.caseID, proposal.signalID = signal.CaseID, signal.ID
		caseID := signal.CaseID
		caseSavepoint(ctx, exec, instanceReportProposal, &caseID, b.reportID, b.req.Now, func() error {
			return b.write(ctx, proposal)
		})
	}
}

func (b *caseProposals) write(ctx context.Context, p caseProposal) error {
	id := caseCheckPrefix + b.req.OccurrenceID + "_" + p.caseID
	factID := "proposed_" + b.reportID + "_" + strconv.Itoa(p.index) + "_" + p.signalID
	count, err := b.q.CaseFactCount(ctx, factID)
	if err != nil || count > 0 {
		return err
	}
	if err := b.attempt(ctx, id, p); err != nil {
		return err
	}
	at := store.FormatTimestamp(b.req.Now)
	if err := b.q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:        factID,
			CaseID:    p.caseID,
			AttemptID: sql.NullString{String: id, Valid: true},
			SignalID:  sql.NullString{String: p.signalID, Valid: true},
			Kind:      "proposed",
			At:        at,
			Detail:    "{}",
		},
	); err != nil {
		return err
	}
	return b.q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: p.caseID, UpdatedAt: at})
}

// attempt records the check that made the proposal and ties it to the report.
func (b *caseProposals) attempt(ctx context.Context, id string, p caseProposal) error {
	if err := b.q.InsertCaseAttempt(
		ctx,
		sqlcgen.InsertCaseAttemptParams{
			ID:          id,
			CaseID:      p.caseID,
			Kind:        caseKindCheck,
			SessionID:   b.wake.TriageSessionID,
			ProfileID:   b.instance.ProfileID,
			WorkspaceID: b.instance.WorkspaceID,
			ReportID:    b.reportID,
			AgentName:   b.instance.AgentName,
			Title:       p.title,
			LastStatus:  goalJudgeStatusCompleted,
			StartedAt:   b.wake.OccurrenceStartedAt,
			EndedAt:     store.FormatTimestamp(b.req.Now),
		},
	); err != nil {
		return err
	}
	if err := b.q.InsertCaseAttemptSignal(
		ctx,
		sqlcgen.InsertCaseAttemptSignalParams{
			AttemptID: id,
			SignalID:  p.signalID,
			Evidence:  caseEvidenceRecorded,
			Rule:      instanceReportProposal,
		},
	); err != nil {
		return err
	}
	return b.q.AssignCaseAttemptReport(
		ctx,
		sqlcgen.AssignCaseAttemptReportParams{ID: id, ReportID: b.reportID},
	)
}
