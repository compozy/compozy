package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	caseBackfillKey          = "cases.backfill.v1"
	caseBackfillRowsPerWrite = 16
	caseBackfillWriteBudget  = 15 * time.Millisecond
)

var errCaseRecoveryPositionMoved = errors.New("case recovery position changed")

type caseBackfillPosition struct {
	Phase    string `json:"phase"`
	After    string `json:"after"`
	Complete bool   `json:"complete"`
}

func (r *CaseRepo) Maintain(ctx context.Context, limit int) error {
	if err := r.checkReady(ctx, "recover case ledger"); err != nil {
		return err
	}
	position, err := loadCaseBackfillPosition(ctx, r.readQueries)
	if err != nil {
		return fmt.Errorf("load case backfill position: %w", err)
	}
	backfill := caseBackfill{repo: r, position: position, limit: limit, now: r.now()}
	if err := backfill.step(ctx); err != nil && !errors.Is(err, errCaseRecoveryPositionMoved) {
		return err
	}
	if err := r.repairCaseBatch(ctx, limit, backfill.now); !errors.Is(err, errCaseRecoveryPositionMoved) {
		return err
	}
	return nil
}

func loadCaseBackfillPosition(ctx context.Context, q *sqlcgen.Queries) (caseBackfillPosition, error) {
	position := caseBackfillPosition{Phase: caseBackfillReports}
	value, err := q.GetAppMetadata(ctx, caseBackfillKey)
	if errors.Is(err, sql.ErrNoRows) {
		return position, nil
	}
	if err != nil {
		return position, err
	}
	err = json.Unmarshal([]byte(value), &position)
	return position, err
}

type caseBackfill struct {
	repo     *CaseRepo
	position caseBackfillPosition
	limit    int
	now      time.Time
}

func (b *caseBackfill) step(ctx context.Context) error {
	switch b.position.Phase {
	case caseBackfillReports:
		return b.reports(ctx)
	case "subagents":
		return b.subagents(ctx)
	case "messages":
		return b.messages(ctx)
	default:
		return b.pullRequests(ctx)
	}
}

// The resume position commits with the rows that advanced it.
func (b *caseBackfill) write(
	ctx context.Context,
	replay func(context.Context, *store.WriteTx) (caseBackfillPosition, error),
) error {
	var next caseBackfillPosition
	err := store.ExecuteWriteOperation(
		ctx,
		b.repo.db,
		"recover case ledger",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			current, err := loadCaseBackfillPosition(ctx, q)
			if err != nil {
				return err
			}
			if current != b.position {
				return errCaseRecoveryPositionMoved
			}
			next, err = replay(ctx, tx)
			if err != nil {
				return err
			}
			encoded, err := json.Marshal(next)
			if err != nil {
				return err
			}
			return q.UpsertAppMetadata(ctx, sqlcgen.UpsertAppMetadataParams{
				Key: caseBackfillKey, Value: string(encoded), UpdatedAt: store.FormatTimestamp(b.now),
			})
		},
	)
	if err == nil {
		b.position = next
	}
	return err
}

func backfillCaseRows[T any](
	ctx context.Context,
	b *caseBackfill,
	rows []T,
	nextPhase string,
	key func(T) string,
	replay func(context.Context, *store.WriteTx, T) error,
) error {
	endOfPhase := caseBackfillPosition{
		Phase:    nextPhase,
		Complete: b.position.Complete || nextPhase == caseBackfillReports,
	}
	if len(rows) == 0 && b.limit > 0 {
		return b.write(ctx, func(context.Context, *store.WriteTx) (caseBackfillPosition, error) {
			return endOfPhase, nil
		})
	}
	for first := 0; first < len(rows); {
		last := min(first+caseBackfillRowsPerWrite, len(rows))
		after := first
		err := b.write(ctx, func(ctx context.Context, tx *store.WriteTx) (caseBackfillPosition, error) {
			started := time.Now()
			after = first
			next := b.position
			for _, row := range rows[first:last] {
				id := key(row)
				if err := isolateCaseRow(ctx, tx, id, func() error { return replay(ctx, tx, row) }); err != nil {
					return next, err
				}
				next.After = id
				after++
				if time.Since(started) >= caseBackfillWriteBudget {
					break
				}
			}
			if after == len(rows) && len(rows) < b.limit {
				return endOfPhase, nil
			}
			return next, nil
		})
		if err != nil {
			return err
		}
		first = after
	}
	return nil
}

func caseBackfillID(id string) string { return id }

func (b *caseBackfill) reports(ctx context.Context) error {
	cutoff := ""
	if b.position.Complete {
		cutoff = store.FormatTimestamp(b.now.Add(-48 * time.Hour))
	}
	ids, err := b.repo.readQueries.ListCaseBackfillReports(ctx, sqlcgen.ListCaseBackfillReportsParams{
		AfterID: b.position.After, CreatedAt: cutoff, BatchLimit: int64(b.limit),
	})
	if err != nil {
		return fmt.Errorf("list reports for case backfill: %w", err)
	}
	return backfillCaseRows(
		ctx,
		b,
		ids,
		"subagents",
		caseBackfillID,
		func(ctx context.Context, tx *store.WriteTx, id string) error {
			row, err := sqlcgen.New(tx).GetCaseReport(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return recoverCaseReport(ctx, tx, row, !b.position.Complete)
		},
	)
}

func (b *caseBackfill) subagents(ctx context.Context) error {
	ids, err := b.repo.readQueries.ListCaseBackfillSubagents(ctx, sqlcgen.ListCaseBackfillSubagentsParams{
		AfterID: b.position.After, BatchLimit: int64(b.limit),
	})
	if err != nil {
		return fmt.Errorf("list subagents for case backfill: %w", err)
	}
	return backfillCaseRows(ctx, b, ids, "messages", caseBackfillID, b.replaySubagent)
}

func (b *caseBackfill) replaySubagent(ctx context.Context, tx *store.WriteTx, id string) error {
	q := sqlcgen.New(tx)
	row, err := q.GetSubagent(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !b.position.Complete || row.CreatedAt >= store.FormatTimestamp(b.now.Add(-48*time.Hour)) {
		// An explicit delegation or a missing-write marker owns its case attribution.
		settled, err := q.CaseDelegationSettled(ctx, row.ID)
		if err != nil {
			return err
		}
		if !settled {
			recordCaseDelegation(ctx, tx, &row, caseAdmission{})
		}
	}
	if row.ChildSessionID.Valid {
		recordCaseChild(ctx, tx, row.ID, row.ChildSessionID.String, b.now)
	}
	return nil
}

func (r *CaseRepo) listCaseRecoveryAdmissions(ctx context.Context, cutoff, after string, limit int) ([]string, error) {
	q := r.readQueries
	targets, err := q.ListCaseRecentAdmissionTargets(ctx, sqlcgen.ListCaseRecentAdmissionTargetsParams{
		CreatedAt: cutoff, AfterID: after,
	})
	if err != nil {
		return nil, err
	}
	turns := make(map[string]string, len(targets))
	for _, target := range targets {
		turn := caseActivity(target.ActivityJson).TurnID
		if turn == "" && target.State == globalDBSessionStateActive {
			turn = target.OpenTurn
		}
		turns[target.SessionID] = turn
	}
	encoded, err := json.Marshal(turns)
	if err != nil {
		return nil, err
	}
	return q.ListCaseRecentAdmissions(ctx, sqlcgen.ListCaseRecentAdmissionsParams{
		CreatedAt: cutoff, AfterID: after, BatchLimit: int64(limit), TargetTurns: string(encoded),
	})
}

func (b *caseBackfill) messages(ctx context.Context) error {
	cutoff := store.FormatTimestamp(b.now.Add(-48 * time.Hour))
	for remaining := b.limit; remaining > 0; {
		ids, err := b.repo.listCaseRecoveryAdmissions(ctx, cutoff, b.position.After, remaining)
		if err != nil {
			return fmt.Errorf("list admissions for case backfill: %w", err)
		}
		if len(ids) == 0 {
			return b.advance(ctx, caseBackfillPosition{Phase: "pull_requests", Complete: b.position.Complete})
		}
		for _, id := range ids {
			if err := b.replayMessage(ctx, id); err != nil {
				return err
			}
		}
		remaining -= len(ids)
	}
	return nil
}

func (b *caseBackfill) advance(ctx context.Context, next caseBackfillPosition) error {
	return b.write(ctx, func(context.Context, *store.WriteTx) (caseBackfillPosition, error) { return next, nil })
}

func (b *caseBackfill) pullRequests(ctx context.Context) error {
	rows, err := b.repo.readQueries.ListCaseBackfillPullRequests(ctx, sqlcgen.ListCaseBackfillPullRequestsParams{
		AfterID: b.position.After, BatchLimit: int64(b.limit),
	})
	if err != nil {
		return fmt.Errorf("list pull requests for case backfill: %w", err)
	}
	for _, key := range rows {
		source := worktree.PullRequestKey{WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch}
		if err := b.repo.projectPendingCasePullRequests(ctx, source); err != nil {
			return err
		}
		params := sqlcgen.GetCasePullRequestForReplayParams(key)
		sourceRow, err := b.repo.readQueries.GetCasePullRequestForReplay(ctx, params)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("load pull request for case replay: %w", err)
		}
		var targets []casePullRequestReplay
		if err == nil {
			targets, err = prepareCasePullRequestReplay(ctx, b.repo.readQueries, source, sourceRow)
			if err != nil {
				return fmt.Errorf("prepare case pull request replay: %w", err)
			}
		}
		after := key.WorkspaceID + "\n" + key.RepoKey + "\n" + key.Branch
		if err := b.writeTargets(ctx, after, len(targets), func(ctx context.Context, tx *store.WriteTx, i int) error {
			row, err := sqlcgen.New(tx).GetCasePullRequestForReplay(ctx, params)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			// A concurrent refresh projects its own observation. Ignore stale selections from this pass.
			if row == sourceRow {
				targets[i].target.record(ctx, tx, targets[i].entry, b.now)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if len(rows) < b.limit {
		return b.advance(ctx, caseBackfillPosition{Phase: caseBackfillReports, Complete: true})
	}
	return nil
}

// Only the final batch advances the source cursor. An interrupted source can replay its committed prefix.
func (b *caseBackfill) writeTargets(
	ctx context.Context,
	after string,
	count int,
	apply func(context.Context, *store.WriteTx, int) error,
) error {
	return writeCaseBatches(
		ctx,
		count,
		func(ctx context.Context, batch func(context.Context, *store.WriteTx) (bool, error)) error {
			return b.write(ctx, func(ctx context.Context, tx *store.WriteTx) (caseBackfillPosition, error) {
				done, err := batch(ctx, tx)
				next := b.position
				if done {
					next.After = after
				}
				return next, err
			})
		},
		func(ctx context.Context, tx *store.WriteTx, i int) error {
			return isolateCaseRow(ctx, tx, after, func() error { return apply(ctx, tx, i) })
		},
	)
}

func writeCaseBatches(
	ctx context.Context,
	count int,
	write func(context.Context, func(context.Context, *store.WriteTx) (bool, error)) error,
	apply func(context.Context, *store.WriteTx, int) error,
) error {
	for first := 0; ; {
		after := first
		err := write(ctx, func(ctx context.Context, tx *store.WriteTx) (bool, error) {
			started := time.Now()
			after = first
			for after < min(first+caseBackfillRowsPerWrite, count) {
				if err := apply(ctx, tx, after); err != nil {
					return false, err
				}
				after++
				if time.Since(started) >= caseBackfillWriteBudget {
					break
				}
			}
			return after == count, nil
		})
		if err != nil || after == count {
			return err
		}
		first = after
	}
}
