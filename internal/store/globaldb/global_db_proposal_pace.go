package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/telemetry"
)

const (
	outcomePicked = "picked"
	outcomeSeen   = "seen"
)

var _ agentinstance.ProposalPaceStore = (*InstanceRepo)(nil)

func proposalKinds(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
	now time.Time,
) ([]agentinstance.ProposalKind, error) {
	after, err := q.GetInstanceIgnoreAfter(ctx, id)
	if err != nil {
		return nil, err
	}
	kinds, err := q.ListProposalKinds(ctx, id)
	if err != nil {
		return nil, err
	}
	history, err := q.ListProposalOutcomes(
		ctx,
		sqlcgen.ListProposalOutcomesParams{InstanceID: id, At: now.Add(-14 * 24 * time.Hour).UnixMicro()},
	)
	if err != nil {
		return nil, err
	}
	groups := make(map[string][]agentinstance.ProposalOutcome)
	released := make(map[string]*time.Time)
	for _, k := range kinds {
		groups[k.Kind] = nil
		if k.ReleasedAt.Valid {
			released[k.Kind] = new(time.UnixMicro(k.ReleasedAt.Int64).UTC())
		}
	}
	for _, row := range history {
		ref := agentinstance.ProposalRef{ReportID: row.ReportID, ProposalIndex: int(row.ProposalIndex)}
		groups[row.Kind] = append(groups[row.Kind], agentinstance.ProposalOutcome{
			ProposalRef: ref, BeforeUpgrade: row.At <= after,
			Kind: row.Kind, Outcome: row.Outcome, At: time.UnixMicro(row.At).UTC(),
		})
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]agentinstance.ProposalKind, 0, len(names))
	for _, name := range names {
		out = append(out, agentinstance.ProposalPace(name, groups[name], released[name], now))
	}
	return out, nil
}

func (r *InstanceRepo) ProposalKinds(ctx context.Context, id string) ([]agentinstance.ProposalKind, error) {
	if err := r.checkReady(ctx, "list proposal kinds"); err != nil {
		return nil, err
	}
	return proposalKinds(ctx, r.readQueries, id, r.now())
}

func savePace(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
	kind agentinstance.ProposalKind,
	now time.Time,
) error {
	params := sqlcgen.SaveProposalKindParams{InstanceID: id, Kind: kind.Kind, UpdatedAt: now.UnixMicro()}
	if kind.HeldUntil != nil {
		// The catalog compares the effective start with the creation time of each proposal.
		if kind.LastHoldStart != nil {
			params.UpdatedAt = kind.LastHoldStart.UnixMicro()
		}
		params.HeldUntil = sql.NullInt64{Int64: kind.HeldUntil.UnixMicro(), Valid: true}
	}
	if kind.ReleasedAt != nil {
		params.ReleasedAt = sql.NullInt64{Int64: kind.ReleasedAt.UnixMicro(), Valid: true}
	}
	return q.SaveProposalKind(ctx, params)
}

func (r *InstanceRepo) ReleaseProposalKind(ctx context.Context, id, kind string) error {
	if err := r.checkReady(ctx, "release proposal kind"); err != nil {
		return err
	}
	_, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"release proposal kind",
		func(ctx context.Context, q *sqlcgen.Queries) (struct{}, error) {
			now := r.now()
			kinds, err := proposalKinds(ctx, q, id, now)
			if err != nil {
				return struct{}{}, err
			}
			for _, k := range kinds {
				if k.Kind == kind {
					k.HeldUntil = nil
					k.ReleasedAt = &now
					return struct{}{}, savePace(ctx, q, id, k, now)
				}
			}
			return struct{}{}, agentinstance.ErrReportNotFound
		},
	)
	return err
}

func (r *InstanceRepo) SeeProposals(ctx context.Context, id string, items []agentinstance.ProposalRef) error {
	if err := r.checkReady(ctx, "record visible proposals"); err != nil {
		return err
	}
	var metrics proposalMetrics
	_, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"record visible proposals",
		func(ctx context.Context, q *sqlcgen.Queries) (struct{}, error) {
			metrics = metrics[:0] // A busy write can run this callback again.
			now := r.now()
			for _, item := range items {
				key := sqlcgen.GetProposalDispositionParams{
					InstanceID:    id,
					ReportID:      item.ReportID,
					ProposalIndex: int64(item.ProposalIndex),
				}
				proposal, current, err := proposalForMutation(ctx, q, key, nil)
				if errors.Is(err, agentinstance.ErrAlreadyPicked) || errors.Is(err, agentinstance.ErrReportNotFound) ||
					errors.Is(err, agentinstance.ErrNotDispositionTracked) {
					continue
				}
				if err != nil {
					return struct{}{}, err
				}
				if current.State == string(agentinstance.ProposalDispositionDismissed) {
					continue
				}
				if err := metrics.recordProposalOutcome(ctx, q, key, proposal, outcomeSeen, now); err != nil {
					return struct{}{}, err
				}
			}
			return struct{}{}, nil
		},
	)
	metrics.publish(ctx, err)
	return err
}

// Keep only the dimensions of new rows until the transaction commits.
type proposalMetric struct{ kind, result string }
type proposalMetrics []proposalMetric

func (m proposalMetrics) publish(ctx context.Context, writeErr error) {
	if writeErr != nil {
		return
	}
	for _, point := range m {
		telemetry.RecordProposal(ctx, point.kind, point.result)
	}
}

func (m *proposalMetrics) recordProposalOutcome(
	ctx context.Context, q *sqlcgen.Queries, key sqlcgen.GetProposalDispositionParams,
	p agentinstance.ProposalPayload, outcome string, now time.Time,
) error {
	kind := p.Kind
	if kind == "" {
		kind = agentinstance.ProposalSourceKind(p.ItemKeys)
	}
	if kind == "" {
		return nil
	}
	// An explicit operator action can arrive before the visibility event.
	outcomes := []string{outcome}
	if outcome == outcomePicked || outcome == "dismissed" {
		outcomes = []string{outcomeSeen, outcome}
	}
	for _, result := range outcomes {
		rows, err := q.RecordProposalOutcome(ctx, sqlcgen.RecordProposalOutcomeParams{
			InstanceID: key.InstanceID, ReportID: key.ReportID, ProposalIndex: key.ProposalIndex,
			Kind: kind, Outcome: result, At: now.UnixMicro(),
		})
		if err != nil {
			return err
		}
		if rows > 0 {
			*m = append(*m, proposalMetric{kind: kind, result: result})
		}
	}
	if outcome == outcomeSeen {
		return nil
	}
	if err := q.PruneProposalOutcomes(
		ctx,
		sqlcgen.PruneProposalOutcomesParams{InstanceID: key.InstanceID, At: now.Add(-30 * 24 * time.Hour).UnixMicro()},
	); err != nil {
		return err
	}
	kinds, err := proposalKinds(ctx, q, key.InstanceID, now)
	if err != nil {
		return err
	}
	for _, k := range kinds {
		if k.Kind == kind {
			return savePace(ctx, q, key.InstanceID, k, now)
		}
	}
	return nil
}
