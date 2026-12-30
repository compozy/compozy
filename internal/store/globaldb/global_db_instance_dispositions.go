package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ agentinstance.ProposalDispositionStore = (*InstanceRepo)(nil)

// Read the report, pick and disposition under the same write lock as the mutation.
func proposalForMutation(ctx context.Context, q *sqlcgen.Queries, key sqlcgen.GetProposalDispositionParams,
	actions []agentinstance.ActionSnapshot,
) (agentinstance.ProposalPayload, sqlcgen.AgentInstanceProposalDisposition, error) {
	var empty agentinstance.ProposalPayload
	var none sqlcgen.AgentInstanceProposalDisposition
	row, err := q.GetInstanceReportForPick(
		ctx,
		sqlcgen.GetInstanceReportForPickParams{ID: key.ReportID, InstanceID: key.InstanceID},
	)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return empty, none, agentinstance.ErrReportNotFound
	case err != nil:
		return empty, none, err
	case row.Kind != instanceReportProposal:
		return empty, none, agentinstance.ErrReportNotProposal
	case strings.HasPrefix(row.SourceKey, "skill_review:"):
		return empty, none, agentinstance.ErrNotActionProposal
	case row.PicksTracked != 1:
		return empty, none, agentinstance.ErrNotDispositionTracked
	}
	proposals, err := pickProposals([]byte(row.Payload), actions)
	if err != nil {
		return empty, none, err
	}
	if key.ProposalIndex < 0 || key.ProposalIndex >= int64(len(proposals)) {
		return empty, none, agentinstance.ErrProposalRange
	}
	_, err = q.GetProposalPick(
		ctx,
		sqlcgen.GetProposalPickParams{ReportID: key.ReportID, ProposalIndex: key.ProposalIndex},
	)
	if err == nil {
		return empty, none, agentinstance.ErrAlreadyPicked
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return empty, none, err
	}
	current, err := q.GetProposalDisposition(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return proposals[key.ProposalIndex], current, err
}

func (r *InstanceRepo) SetProposalDisposition(
	ctx context.Context,
	req agentinstance.ProposalDispositionRequest,
) (agentinstance.ProposalDisposition, error) {
	var empty agentinstance.ProposalDisposition
	if req.Actor != pickActorOperator {
		return empty, agentinstance.ErrDispositionOperatorOnly
	}
	if err := r.checkReady(ctx, "set proposal disposition"); err != nil {
		return empty, err
	}
	var metrics proposalMetrics
	disposition, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"set proposal disposition",
		func(ctx context.Context, q *sqlcgen.Queries) (agentinstance.ProposalDisposition, error) {
			metrics = metrics[:0] // A busy write can run this callback again.
			key := sqlcgen.GetProposalDispositionParams{
				InstanceID:    req.InstanceID,
				ReportID:      req.ReportID,
				ProposalIndex: int64(req.ProposalIndex),
			}
			proposal, current, err := proposalForMutation(ctx, q, key, nil)
			if err != nil {
				return empty, err
			}
			if current.State == string(agentinstance.ProposalDispositionDismissed) {
				if req.State == agentinstance.ProposalDispositionDismissed {
					return proposalDisposition(current)
				}
				return empty, agentinstance.ErrAlreadyDismissed
			}
			now := r.now().UTC()
			var until sql.NullString
			switch req.State {
			case agentinstance.ProposalDispositionDismissed:
				if req.SnoozedUntil != nil {
					return empty, agentinstance.ErrInvalidSnoozeTime
				}
			case agentinstance.ProposalDispositionSnoozed:
				if req.SnoozedUntil == nil || !req.SnoozedUntil.After(now) ||
					req.SnoozedUntil.After(now.Add(agentinstance.ProposalSnoozeLimit)) {
					return empty, agentinstance.ErrInvalidSnoozeTime
				}
				req.SnoozedUntil = new(req.SnoozedUntil.UTC())
				until = sql.NullString{String: store.FormatTimestamp(*req.SnoozedUntil), Valid: true}
			default:
				return empty, errors.New("invalid proposal disposition")
			}
			err = q.SetProposalDisposition(ctx, sqlcgen.SetProposalDispositionParams{
				InstanceID: key.InstanceID, ReportID: key.ReportID, ProposalIndex: key.ProposalIndex,
				State: string(req.State), SnoozedUntil: until, UpdatedAt: store.FormatTimestamp(now),
			})
			if err != nil {
				return empty, err
			}
			if err := metrics.recordProposalOutcome(ctx, q, key, proposal, string(req.State), now); err != nil {
				return empty, err
			}
			return agentinstance.ProposalDisposition{
				InstanceID:    req.InstanceID,
				ReportID:      req.ReportID,
				ProposalIndex: req.ProposalIndex,
				State:         req.State,
				Actor:         req.Actor,
				SnoozedUntil:  req.SnoozedUntil,
				UpdatedAt:     now,
			}, nil
		},
	)
	metrics.publish(ctx, err)
	return disposition, err
}

func (r *InstanceRepo) ClearProposalSnooze(ctx context.Context, instanceID, reportID string, index int) (bool, error) {
	if err := r.checkReady(ctx, "clear proposal snooze"); err != nil {
		return false, err
	}
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"clear proposal snooze",
		func(ctx context.Context, q *sqlcgen.Queries) (bool, error) {
			key := sqlcgen.GetProposalDispositionParams{
				InstanceID:    instanceID,
				ReportID:      reportID,
				ProposalIndex: int64(index),
			}
			_, _, err := proposalForMutation(ctx, q, key, nil)
			if err != nil {
				return false, err
			}
			count, err := q.ClearProposalSnooze(ctx, sqlcgen.ClearProposalSnoozeParams(key))
			return count > 0, err
		},
	)
}

func (r *InstanceRepo) WakeExpiredProposalSnoozes(ctx context.Context, now time.Time, limit int) ([]string, error) {
	if err := r.checkReady(ctx, "wake expired proposal snoozes"); err != nil {
		return nil, err
	}
	if now.IsZero() || limit <= 0 {
		return nil, errors.New("proposal wake requires a time and a positive limit")
	}
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"wake expired proposal snoozes",
		func(ctx context.Context, q *sqlcgen.Queries) ([]string, error) {
			return q.WakeExpiredProposalSnoozes(ctx, sqlcgen.WakeExpiredProposalSnoozesParams{
				Now: sql.NullString{String: store.FormatTimestamp(now), Valid: true}, BatchLimit: int64(limit),
			})
		},
	)
}

func proposalDisposition(row sqlcgen.AgentInstanceProposalDisposition) (agentinstance.ProposalDisposition, error) {
	at, err := store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return agentinstance.ProposalDisposition{}, err
	}
	until, err := store.ParseNullableTimestamp(row.SnoozedUntil.String)
	if err != nil {
		return agentinstance.ProposalDisposition{}, err
	}
	return agentinstance.ProposalDisposition{
		InstanceID: row.InstanceID, ReportID: row.ReportID, ProposalIndex: int(row.ProposalIndex),
		State: agentinstance.ProposalDispositionState(row.State), SnoozedUntil: until, Actor: row.Actor, UpdatedAt: at,
	}, nil
}

func (r *InstanceRepo) ListProposalDispositions(
	ctx context.Context,
	reportID string,
) ([]agentinstance.ProposalDisposition, error) {
	return listProposalDispositions(ctx, r.repoBase, reportID)
}

func listProposalDispositions(
	ctx context.Context,
	r *repoBase,
	reportID string,
) ([]agentinstance.ProposalDisposition, error) {
	if err := r.checkReady(ctx, "list proposal dispositions"); err != nil {
		return nil, err
	}
	rows, err := r.readQueries.ListProposalDispositions(ctx, sqlcgen.ListProposalDispositionsParams{
		ReportID: reportID, Now: sql.NullString{String: store.FormatTimestamp(r.now()), Valid: true},
	})
	if err != nil {
		return nil, err
	}
	result := make([]agentinstance.ProposalDisposition, 0, len(rows))
	for _, row := range rows {
		d, err := proposalDisposition(row)
		if err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, nil
}

func (r *InstanceRepo) ListRecentDismissedProposals(
	ctx context.Context,
	instanceID string,
	since time.Time,
	limit int,
) ([]agentinstance.DismissedProposalContext, error) {
	return r.triageDispositions(
		ctx,
		instanceID,
		agentinstance.ProposalDispositionDismissed,
		since,
		min(max(limit, 0), 20),
	)
}

func (r *InstanceRepo) TriageDispositions(
	ctx context.Context,
	instanceID string,
) (agentinstance.TriageDispositions, error) {
	now := r.now()
	dismissed, err := r.ListRecentDismissedProposals(
		ctx,
		instanceID,
		now.Add(-agentinstance.ProposalDismissalWindow),
		20,
	)
	if err != nil {
		return agentinstance.TriageDispositions{}, err
	}
	snoozed, err := r.triageDispositions(ctx, instanceID, agentinstance.ProposalDispositionSnoozed, now, -1)
	return agentinstance.TriageDispositions{Dismissed: dismissed, Snoozed: snoozed}, err
}

func (r *InstanceRepo) triageDispositions(
	ctx context.Context,
	instanceID string,
	state agentinstance.ProposalDispositionState,
	since time.Time,
	limit int,
) ([]agentinstance.DismissedProposalContext, error) {
	if err := r.checkReady(ctx, "list triage dispositions"); err != nil {
		return nil, err
	}
	rows, err := r.readQueries.ListTriageDispositions(ctx, sqlcgen.ListTriageDispositionsParams{
		InstanceID: instanceID, State: string(state), Since: store.FormatTimestamp(since), PageLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	result := make([]agentinstance.DismissedProposalContext, 0, len(rows))
	for _, row := range rows {
		var proposal struct {
			Title    string   `json:"title"`
			ItemKeys []string `json:"item_keys"`
		}
		if err := json.Unmarshal([]byte(row.Proposal), &proposal); err != nil {
			return nil, err
		}
		at, err := store.ParseTimestamp(row.UpdatedAt)
		if err != nil {
			return nil, err
		}
		until, err := store.ParseNullableTimestamp(row.SnoozedUntil.String)
		if err != nil {
			return nil, err
		}
		result = append(
			result,
			agentinstance.DismissedProposalContext{Title: proposal.Title, ItemKeys: proposal.ItemKeys,
				ReportID: row.ReportID, ProposalIndex: int(row.ProposalIndex), UpdatedAt: at, SnoozedUntil: until},
		)
	}
	return result, nil
}
