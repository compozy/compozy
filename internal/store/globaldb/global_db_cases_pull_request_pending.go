package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/worktree"
)

// Save the facts needed by the ledger in the same transaction as the replaceable forge row.
func queueCasePullRequest(
	ctx context.Context,
	q *sqlcgen.Queries,
	entry worktree.PullRequestEntry,
	now time.Time,
) error {
	f := entry.Facts
	if f == nil || f.PRURL == "" {
		return nil
	}
	state, _ := casePullRequestState(f)
	return q.QueueCasePullRequest(ctx, sqlcgen.QueueCasePullRequestParams{
		WorkspaceID: entry.Key.WorkspaceID, RepoKey: entry.Key.RepoKey, Branch: entry.Key.Branch,
		OriginOnly: boolInt64(entry.Key.OriginOnly), CanonicalOrigin: f.CanonicalOrigin,
		PrNumber: nullableInt(f.PRNumber), Url: f.PRURL, Title: f.Title, State: state,
		ObservedAt: nullableTime(f.FetchedAt), RecordedAt: store.FormatTimestamp(now),
	})
}

func (g *WorktreeRepo) recordCasePullRequest(ctx context.Context, key worktree.PullRequestKey) {
	if err := g.projectPendingCasePullRequests(ctx, key); err != nil {
		telemetry.RecordCaseWriteFailure(ctx, caseKindPullRequest)
		warnCaseRead(ctx, "case ledger write failed", "transition", caseKindPullRequest, "error", err)
	}
}

// Process older observations first, even when a new save overtakes an interrupted projection.
func (r *repoBase) projectPendingCasePullRequests(ctx context.Context, key worktree.PullRequestKey) error {
	rows, err := r.readQueries.ListPendingCasePullRequests(ctx, sqlcgen.ListPendingCasePullRequestsParams{
		WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch,
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	targets, err := casePullRequestTargets(ctx, r.readQueries, key)
	if err != nil {
		return err
	}
	// A failed branch write must not block the independent numbered origin, or vice versa.
	blocked := make(map[int64]bool)
	for i := range rows {
		slot := rows[i].OriginOnly
		if blocked[slot] {
			continue
		}
		retry, err := r.projectCasePullRequest(ctx, &rows[i], targets)
		if errors.Is(err, errCaseObservationComplete) {
			continue
		}
		if err != nil {
			return err
		}
		blocked[slot] = retry
	}
	return nil
}

var errCaseObservationComplete = errors.New("case observation already complete")

func pendingCasePullRequestEntry(row *sqlcgen.CasePullRequestPending) (worktree.PullRequestEntry, time.Time, error) {
	now, err := store.ParseTimestamp(row.RecordedAt)
	if err != nil {
		return worktree.PullRequestEntry{}, time.Time{}, err
	}
	observed, err := pointerTime(row.ObservedAt)
	if err != nil {
		return worktree.PullRequestEntry{}, time.Time{}, err
	}
	return worktree.PullRequestEntry{
		Key: worktree.PullRequestKey{
			WorkspaceID: row.WorkspaceID, RepoKey: row.RepoKey, Branch: row.Branch, OriginOnly: row.OriginOnly != 0,
		},
		Facts: &worktree.ForgeStatus{
			PRNumber: pointerInt(row.PrNumber), PRURL: row.Url, Title: row.Title, PRState: &row.State,
			CanonicalOrigin: row.CanonicalOrigin, FetchedAt: observed,
		},
	}, now, nil
}

// A missing-write repair covers one target. Only the full projection can remove the observation.
func (target *casePullRequestTarget) repairEntry(
	ctx context.Context, q *sqlcgen.Queries, entry worktree.PullRequestEntry, now time.Time,
) (worktree.PullRequestEntry, time.Time, error) {
	key := entry.Key
	row, err := q.GetFirstPendingCasePullRequest(ctx, sqlcgen.GetFirstPendingCasePullRequestParams{
		WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch, OriginOnly: boolInt64(key.OriginOnly),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return entry, now, nil
	}
	if err != nil {
		return worktree.PullRequestEntry{}, time.Time{}, err
	}
	target.pending = &row
	return pendingCasePullRequestEntry(&row)
}

// A late attempt can have an earlier start time. Search past these arrivals before writer admission.
func (r *repoBase) pendingCaseTargets(
	ctx context.Context, row *sqlcgen.CasePullRequestPending, targets []casePullRequestTarget,
) ([]casePullRequestTarget, error) {
	through := caseBranchThroughTime
	if row.OriginOnly != 0 {
		through = row.ObservedAt.String
	}
	var eligible []casePullRequestTarget
	for _, target := range targets {
		id, err := r.readQueries.GetPendingCasePullRequestAttempt(ctx, sqlcgen.GetPendingCasePullRequestAttemptParams{
			CaseID: target.caseID, SessionID: target.sessionID, ThroughTime: through, ThroughSeq: row.ThroughSeq,
		})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		target.attemptID, target.pending = id, row
		eligible = append(eligible, target)
	}
	return eligible, nil
}

func (r *repoBase) projectCasePullRequest(
	ctx context.Context, row *sqlcgen.CasePullRequestPending, targets []casePullRequestTarget,
) (bool, error) {
	entry, now, err := pendingCasePullRequestEntry(row)
	if err != nil {
		return false, err
	}
	eligible, err := r.pendingCaseTargets(ctx, row, targets)
	if err != nil {
		return false, err
	}
	// Savepoints commit missing-write markers with the successful targets. A skipped target has no failure.
	ctx, trace := withCaseReplayTrace(ctx)
	retry := func() bool { return trace.unreadable || len(trace.failed) != 0 }
	write := func(ctx context.Context, batch func(context.Context, *store.WriteTx) (bool, error)) error {
		return store.ExecuteWriteOperation(
			ctx,
			r.db,
			"record case pull request",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				pending, err := q.CasePullRequestPending(ctx, row.Seq)
				if err != nil {
					return err
				}
				if !pending {
					// Another writer finished the observation after discovery.
					return errCaseObservationComplete
				}
				done, err := batch(ctx, tx)
				if err != nil || !done || retry() {
					return err
				}
				return q.CompleteCasePullRequest(ctx, row.Seq)
			},
		)
	}
	err = writeCaseBatches(ctx, len(eligible), write, func(ctx context.Context, tx *store.WriteTx, i int) error {
		eligible[i].record(ctx, tx, entry, now)
		return nil
	})
	return retry(), err
}
