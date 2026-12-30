package globaldb

import (
	"context"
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
	for i := range rows {
		err := r.projectCasePullRequest(ctx, &rows[i], targets)
		if err != nil && !errors.Is(err, errCaseObservationComplete) {
			return err
		}
	}
	return nil
}

var errCaseObservationComplete = errors.New("case observation already complete")

func (r *repoBase) projectCasePullRequest(
	ctx context.Context, row *sqlcgen.CasePullRequestPending, targets []casePullRequestTarget,
) error {
	now, err := store.ParseTimestamp(row.RecordedAt)
	if err != nil {
		return err
	}
	observed, err := pointerTime(row.ObservedAt)
	if err != nil {
		return err
	}
	entry := worktree.PullRequestEntry{
		Key: worktree.PullRequestKey{
			WorkspaceID: row.WorkspaceID, RepoKey: row.RepoKey, Branch: row.Branch, OriginOnly: row.OriginOnly != 0,
		},
		Facts: &worktree.ForgeStatus{
			PRNumber: pointerInt(row.PrNumber), PRURL: row.Url, Title: row.Title, PRState: &row.State,
			CanonicalOrigin: row.CanonicalOrigin, FetchedAt: observed,
		},
	}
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
				if err != nil || !done {
					return err
				}
				return q.CompleteCasePullRequest(ctx, row.Seq)
			},
		)
	}
	return writeCaseBatches(ctx, len(targets), write, func(ctx context.Context, tx *store.WriteTx, i int) error {
		targets[i].record(ctx, tx, entry, now)
		return nil
	})
}
