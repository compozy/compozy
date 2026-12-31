package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	ctx context.Context, q *sqlcgen.Queries, source *sqlcgen.ForgePullRequest,
	entry worktree.PullRequestEntry, now time.Time,
) (worktree.PullRequestEntry, time.Time, error) {
	key := entry.Key
	row, err := q.GetFirstPendingCasePullRequest(ctx, sqlcgen.GetFirstPendingCasePullRequestParams{
		WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch, OriginOnly: boolInt64(key.OriginOnly),
	})
	if errors.Is(err, sql.ErrNoRows) {
		// Legacy branch gaps have no attempt to check against a membership cutoff.
		if target.attemptID == "" || entry.Facts == nil || entry.Facts.PRURL == "" {
			return entry, now, nil
		}
		initial, err := q.GetCaseAttemptSequence(ctx)
		if err != nil {
			return entry, now, fmt.Errorf("read case repair membership: %w", err)
		}
		observed, err := target.replayObservation(ctx, q, source, entry, initial)
		target.cutoff = observed.cutoff
		return entry, now, err
	}
	if err != nil {
		return worktree.PullRequestEntry{}, time.Time{}, err
	}
	target.cutoff = &row.ThroughSeq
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
		err := target.selectAttempt(ctx, r.readQueries, through, row.ThroughSeq)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		eligible = append(eligible, target)
	}
	return eligible, nil
}

func (target *casePullRequestTarget) selectAttempt(
	ctx context.Context, q *sqlcgen.Queries, through string, cutoff int64,
) error {
	id, err := q.GetPendingCasePullRequestAttempt(ctx, sqlcgen.GetPendingCasePullRequestAttemptParams{
		CaseID: target.caseID, SessionID: target.sessionID, ThroughTime: through, ThroughSeq: cutoff,
	})
	if err != nil {
		return fmt.Errorf("select case pull request attempt: %w", err)
	}
	target.attemptID, target.cutoff = id, &cutoff
	return nil
}

type casePullRequestReplay struct {
	target casePullRequestTarget
	entry  worktree.PullRequestEntry
	source *sqlcgen.ForgePullRequest
}

func caseReplaySource(
	ctx context.Context, q *sqlcgen.Queries, key worktree.PullRequestKey,
) (sqlcgen.ForgePullRequest, error) {
	row, err := q.GetCasePullRequestForReplay(ctx, sqlcgen.GetCasePullRequestForReplayParams{
		WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch, OriginOnly: boolInt64(key.OriginOnly),
	})
	if err != nil {
		return row, err
	}
	// Compare only the fields that supply this slot. Older rows can supply both slots from the branch.
	if key.OriginOnly && row.OriginObservation.Valid {
		return sqlcgen.ForgePullRequest{
			WorkspaceID: row.WorkspaceID, RepoKey: row.RepoKey, Branch: row.Branch,
			OriginObservation: row.OriginObservation, OriginCaseCutoff: row.OriginCaseCutoff,
		}, nil
	}
	row.OriginObservation, row.OriginCaseCutoff = sql.NullString{}, sql.NullInt64{}
	return row, nil
}

// A concurrent refresh invalidates only the slot that supplied this observation.
func (r casePullRequestReplay) record(ctx context.Context, tx *store.WriteTx, now time.Time) error {
	row, err := caseReplaySource(ctx, sqlcgen.New(tx), r.entry.Key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("recheck case pull request source: %w", err)
	}
	if row != *r.source {
		return nil
	}
	r.target.record(ctx, tx, r.entry, now)
	return nil
}

// Read each slot separately. A failed branch savepoint must not hide a completed origin or vice versa.
func prepareCasePullRequestReplay(
	ctx context.Context, q *sqlcgen.Queries, source worktree.PullRequestKey,
) ([]casePullRequestReplay, error) {
	targets, err := casePullRequestTargets(ctx, q, source)
	if err != nil || len(targets) == 0 {
		return nil, err
	}
	// Every target that can share a fact must use the same initial membership, even across slots.
	initial, err := q.GetCaseAttemptSequence(ctx)
	if err != nil {
		return nil, fmt.Errorf("read initial case backfill membership: %w", err)
	}
	var ready []casePullRequestReplay
	for _, origin := range []bool{false, true} {
		source.OriginOnly = origin
		row, err := caseReplaySource(ctx, q, source)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read case pull request source: %w", err)
		}
		entry, ok := casePullRequestSlot(ctx, row, origin)
		if !ok || entry.Facts == nil || entry.Facts.PRURL == "" {
			continue
		}
		for _, target := range targets {
			ok, err := target.prepareReplay(ctx, q, entry, &row, initial)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) || skipCaseBackfillRow(ctx, target.caseID, err) {
					continue
				}
				return nil, err
			}
			if ok {
				ready = append(ready, casePullRequestReplay{target: target, entry: entry, source: &row})
			}
		}
	}
	return ready, nil
}

// The first eligible session saves the boundary in its savepoint, even when the fact is unchanged.
// Later sessions and concurrent retries use the same boundary without rewriting the row.
func saveCasePullRequestSource(
	ctx context.Context, q *sqlcgen.Queries, key caseWriteKey, stamp string, cutoff int64,
) (int64, error) {
	source, err := q.GetCasePullRequestSource(ctx, sqlcgen.GetCasePullRequestSourceParams{
		CaseID: key.caseID, SourceID: key.sourceID, OriginOnly: boolInt64(key.originOnly), Url: key.prURL,
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read case pull request source: %w", err)
	}
	if err == nil && source.ObservedAt == stamp {
		return source.ThroughSeq, nil
	}
	if err := q.UpsertCasePullRequestSource(ctx, sqlcgen.UpsertCasePullRequestSourceParams{
		CaseID: key.caseID, SourceID: key.sourceID, OriginOnly: boolInt64(key.originOnly), Url: key.prURL,
		ObservedAt: stamp, ThroughSeq: cutoff,
	}); err != nil {
		return 0, fmt.Errorf("save case pull request source: %w", err)
	}
	return cutoff, nil
}

func (target casePullRequestTarget) replayObservation(
	ctx context.Context,
	q *sqlcgen.Queries,
	row *sqlcgen.ForgePullRequest,
	entry worktree.PullRequestEntry,
	initial int64,
) (recordedCasePullRequest, error) {
	if entry.Facts.FetchedAt == nil {
		return recordedCasePullRequest{}, nil
	}
	stamp := store.FormatTimestamp(*entry.Facts.FetchedAt)
	observed, err := casePullRequestObservation(ctx, q, target.caseID, entry.Facts, stamp)
	if err != nil || observed.cutoff != nil {
		// Preserve the cutoff in grouped facts that predate source-specific membership.
		return observed, err
	}
	cutoff := row.BranchCaseCutoff
	if entry.Key.OriginOnly && row.OriginObservation.Valid {
		cutoff = row.OriginCaseCutoff
	}
	if !cutoff.Valid {
		return observed, nil
	}
	source, err := q.GetCasePullRequestSource(ctx, sqlcgen.GetCasePullRequestSourceParams{
		CaseID: target.caseID, SourceID: casePullRequestSourceID(entry.Key),
		OriginOnly: boolInt64(entry.Key.OriginOnly), Url: entry.Facts.PRURL,
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Initial backfill for this source. Another branch or slot can already have a fact for the URL.
		observed.cutoff = &initial
	case err != nil:
		return observed, fmt.Errorf("read case pull request membership: %w", err)
	case source.ObservedAt == stamp:
		observed.cutoff = &source.ThroughSeq
		observed.sourceRecorded = true
	default:
		observed.cutoff = &cutoff.Int64
	}
	return observed, nil
}

func (target *casePullRequestTarget) prepareReplay(
	ctx context.Context,
	q *sqlcgen.Queries,
	entry worktree.PullRequestEntry,
	row *sqlcgen.ForgePullRequest,
	initial int64,
) (bool, error) {
	session, err := target.session(ctx, q, entry.Key)
	if err != nil {
		return false, fmt.Errorf("read case pull request session: %w", err)
	}
	if entry.Key.OriginOnly != (session.LinkedNumber != 0) {
		return false, nil
	}
	observed, err := target.replayObservation(ctx, q, row, entry, initial)
	if err != nil {
		return false, err
	}
	if observed.cutoff == nil {
		return true, nil
	}
	// Another source can share both the fact and the session without having saved its own cutoff.
	if observed.sourceRecorded && observed.id != "" {
		last, err := q.GetLatestCasePullRequestLink(ctx, sqlcgen.GetLatestCasePullRequestLinkParams{
			CaseID: target.caseID, SessionID: target.sessionID, Url: entry.Facts.PRURL,
		})
		if err == nil && last.FactID == observed.id {
			return false, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("read last case pull request link: %w", err)
		}
	}
	through := caseBranchThroughTime
	if entry.Key.OriginOnly {
		through = store.FormatTimestamp(*entry.Facts.FetchedAt)
	}
	if err := target.selectAttempt(ctx, q, through, *observed.cutoff); err != nil {
		return false, err
	}
	return true, nil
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
