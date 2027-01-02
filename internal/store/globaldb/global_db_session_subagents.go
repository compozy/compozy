package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.SubagentStore = (*SessionRepo)(nil)

func (g *SessionRepo) ReserveSubagent(
	ctx context.Context,
	row *store.SessionSubagent,
) (out store.SessionSubagent, created bool, err error) {
	return g.reserveSubagent(ctx, row, nil)
}

func (g *SessionRepo) ReserveRemoteSubagent(
	ctx context.Context,
	row *store.SessionSubagent,
	journal *store.SourceDelegation,
) (store.SessionSubagent, bool, error) {
	if journal == nil || journal.SubagentID != row.ID || journal.Attached != 1 || journal.DelegationID == "" {
		return store.SessionSubagent{}, false, store.ErrDelegationConflict
	}
	return g.reserveSubagent(ctx, row, journal)
}

func (g *SessionRepo) reserveSubagent(
	ctx context.Context,
	row *store.SessionSubagent,
	journal *store.SourceDelegation,
) (out store.SessionSubagent, created bool, err error) {
	// The defaults below fill the reserved row, so the caller's copy stays untouched.
	reserved := *row
	if reserved.CreatedAt.IsZero() {
		reserved.CreatedAt = g.now()
	}
	if reserved.UpdatedAt.IsZero() {
		reserved.UpdatedAt = reserved.CreatedAt
	}
	if reserved.Status == "" {
		reserved.Status = store.SubagentStatusQueued
	}
	if reserved.WorkState == "" {
		reserved.WorkState = store.SubagentWorkStateWorking
	}
	if reserved.Delivery == "" {
		reserved.Delivery = store.SubagentDeliveryNone
	}
	if reserved.Isolation == "" {
		reserved.Isolation = "shared"
	}
	if reserved.Role == "" {
		reserved.Role = "general"
	}
	err = g.withImmediateTransaction(ctx, "reserve subagent", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		key := sqlcgen.GetSubagentByKeyParams{
			ParentSessionID: reserved.ParentSessionID,
			IdempotencyKey:  reserved.IdempotencyKey,
		}
		existing, e := q.GetSubagentByKey(ctx, key)
		if errors.Is(e, sql.ErrNoRows) {
			if e := guardSessionReplacement(ctx, q, reserved.ParentSessionID, false); e != nil {
				return e
			}
			if _, e = q.ReserveSubagent(ctx, subagentInsertParams(&reserved)); e != nil {
				return e
			}
			if journal != nil {
				n, err := q.InsertSourceDelegation(ctx, sqlcgen.InsertSourceDelegationParams(*journal))
				if err := delegationWrite(n, err); err != nil {
					return err
				}
			}
			created = true
			existing, e = q.GetSubagentByKey(ctx, key)
		}
		if e != nil {
			return e
		}
		if existing.RequestFingerprint != reserved.RequestFingerprint {
			return store.ErrSubagentIdempotencyConflict
		}
		var warnings []string
		if created {
			warnings = recordCaseDelegation(ctx, exec, &existing, caseAdmission{
				PriorSubagentID: reserved.PriorSubagentID, SignalKeys: reserved.SignalKeys,
			})
		}
		out, e = subagentFromSQL(&existing)
		out.Warnings = warnings
		return e
	})
	return out, created, err
}
func readSubagent(ctx context.Context, q *sqlcgen.Queries, id string) (store.SessionSubagent, error) {
	row, err := q.GetSubagent(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionSubagent{}, store.ErrSubagentNotFound
	}
	if err != nil {
		return store.SessionSubagent{}, err
	}
	return subagentFromSQL(&row)
}
func (g *SessionRepo) GetSubagent(ctx context.Context, workspaceID, id string) (store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "get subagent"); err != nil {
		return store.SessionSubagent{}, err
	}
	row, err := readSubagent(ctx, g.readQueries, id)
	if err != nil {
		return row, err
	}
	if row.WorkspaceID != workspaceID {
		return store.SessionSubagent{}, store.ErrSubagentNotFound
	}
	return row, nil
}
func (g *SessionRepo) GetSubagentByID(ctx context.Context, id string) (store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "get subagent by id"); err != nil {
		return store.SessionSubagent{}, err
	}
	return readSubagent(ctx, g.readQueries, id)
}
func (g *SessionRepo) GetSubagentByChild(ctx context.Context, id string) (store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "get subagent by child"); err != nil {
		return store.SessionSubagent{}, err
	}
	row, err := g.readQueries.GetSubagentByChild(ctx, sql.NullString{String: id, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionSubagent{}, store.ErrSubagentNotFound
	}
	if err != nil {
		return store.SessionSubagent{}, err
	}
	return subagentFromSQL(&row)
}

func (g *SessionRepo) LinkChild(
	ctx context.Context,
	id, childID string,
	at time.Time,
) (out store.SessionSubagent, err error) {
	err = g.withImmediateTransaction(ctx, "link subagent child", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		_, e := q.LinkSubagentChild(
			ctx,
			sqlcgen.LinkSubagentChildParams{
				ChildID: sql.NullString{String: childID, Valid: true},
				Now:     sql.NullString{String: store.FormatTimestamp(at), Valid: true},
				ID:      id,
			},
		)
		if e != nil {
			return e
		}
		recordCaseChild(ctx, exec, id, childID, at)
		out, e = readSubagent(ctx, q, id)
		return e
	})
	return out, err
}
func (g *SessionRepo) UpdateProgress(ctx context.Context, id, progress string, at time.Time) error {
	return g.withImmediateTransaction(ctx, "update subagent progress", func(exec globalSQLExecutor) error {
		_, err := sqlcgen.New(exec).UpdateSubagentProgress(ctx,
			sqlcgen.UpdateSubagentProgressParams{Progress: progress, UpdatedAt: store.FormatTimestamp(at), ID: id})
		return err
	})
}

// PublishLocalSubagentFiles changes only the return of the same settled delegation.
func (g *SessionRepo) PublishLocalSubagentFiles(ctx context.Context, row *store.SessionSubagent, result string) error {
	return g.executeWriteQuery(
		ctx,
		"publish local subagent files",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			n, err := q.PublishLocalSubagentFiles(ctx, sqlcgen.PublishLocalSubagentFilesParams{
				ID: row.ID, WorkspaceID: row.WorkspaceID, CreatedAt: store.FormatTimestamp(row.CreatedAt),
				Status: row.Status, PreviousReturn: row.FileReturnJSON, FileReturnJson: result,
			})
			if err == nil && n != 1 {
				return store.ErrSubagentNotFound
			}
			return err
		},
	)
}

func (g *SessionRepo) FinalizeSubagent(
	ctx context.Context,
	in store.SubagentFinalize,
) (out store.SessionSubagent, changed bool, err error) {
	if !store.IsSubagentStatusTerminal(in.Status) {
		return out, false, fmt.Errorf("store: nonterminal finalization status %q", in.Status)
	}
	if in.SettledAt.IsZero() {
		in.SettledAt = g.now()
	}
	if in.WorkState == "" {
		in.WorkState = store.SubagentWorkStateResultAvailable
	}
	err = g.withImmediateTransaction(ctx, "finalize subagent", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.FinalizeSubagent(
			ctx,
			sqlcgen.FinalizeSubagentParams{
				FileReturnJson:  in.FileReturnJSON,
				ID:              in.ID,
				Status:          in.Status,
				WorkState:       in.WorkState,
				Result:          subagentNullString(in.Result),
				Error:           subagentNullString(in.Error),
				ResultTruncated: subagentBool(in.ResultTruncated),
				ChildActivity:   in.ChildActivity.String(),
				Now:             sql.NullString{String: store.FormatTimestamp(in.SettledAt), Valid: true},
			},
		)
		if e != nil {
			return e
		}
		if in.WorktreeFacts != nil && in.WorktreeFacts.PRStatus != "" {
			if e := persistSubagentWorktreeFacts(ctx, q, in.ID, *in.WorktreeFacts); e != nil {
				return e
			}
		}
		out, e = readSubagent(ctx, q, in.ID)
		changed = n == 1
		if e == nil && changed {
			recordCaseSubagentStatus(ctx, exec, in.ID, in.SettledAt)
		}
		return e
	})
	return out, changed, err
}
func (g *SessionRepo) UpgradeWakePolicy(ctx context.Context, id string) (out store.SessionSubagent, err error) {
	err = g.withImmediateTransaction(ctx, "upgrade subagent wake policy", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if e := q.UpgradeSubagentWakePolicy(
			ctx,
			sqlcgen.UpgradeSubagentWakePolicyParams{UpdatedAt: store.FormatTimestamp(g.now()), ID: id},
		); e != nil {
			return e
		}
		var e error
		out, e = readSubagent(ctx, q, id)
		return e
	})
	return out, err
}

func (g *SessionRepo) UpdateSubagentState(
	ctx context.Context, id, status, workState string, at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	err = g.withImmediateTransaction(ctx, "update subagent state", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		current, readErr := readSubagent(ctx, q, id)
		if readErr != nil {
			return readErr
		}
		out = current
		if store.IsSubagentStatusTerminal(current.Status) {
			return nil
		}
		switch status {
		case store.SubagentStatusQueued, store.SubagentStatusRunning, store.SubagentStatusWaiting:
		default:
			return fmt.Errorf("store: invalid nonterminal subagent status %q", status)
		}
		switch workState {
		case store.SubagentWorkStateWorking,
			store.SubagentWorkStateWaitingForChildren,
			store.SubagentWorkStateResultAvailable:
		default:
			return fmt.Errorf("store: invalid subagent work state %q", workState)
		}
		if at.IsZero() {
			at = g.now()
		}
		affected, updateErr := q.UpdateSubagentState(ctx, sqlcgen.UpdateSubagentStateParams{
			ID: id, Status: status, WorkState: workState, Now: store.FormatTimestamp(at),
		})
		if updateErr != nil {
			return updateErr
		}
		if affected == 0 {
			return nil
		}
		changed = true
		out, readErr = readSubagent(ctx, q, id)
		if readErr == nil {
			recordCaseSubagentStatus(ctx, exec, id, at)
		}
		return readErr
	})
	return out, changed, err
}

func (g *SessionRepo) UpdateNativeSubagentTitle(
	ctx context.Context,
	id, title string,
	at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	err = g.withImmediateTransaction(ctx, "update native subagent title", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.UpdateNativeSubagentTitle(
			ctx,
			sqlcgen.UpdateNativeSubagentTitleParams{ID: id, Title: title, UpdatedAt: store.FormatTimestamp(at)},
		)
		if e != nil {
			return e
		}
		out, e = readSubagent(ctx, q, id)
		changed = n == 1
		return e
	})
	return out, changed, err
}

func (g *SessionRepo) UpdateNativeSubagentRuntime(
	ctx context.Context,
	id, model, role string,
	at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	err = g.withImmediateTransaction(ctx, "update native subagent runtime", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.UpdateNativeSubagentRuntime(ctx, sqlcgen.UpdateNativeSubagentRuntimeParams{
			ID: id, RuntimeModel: model, Role: role, UpdatedAt: store.FormatTimestamp(at),
		})
		if e != nil {
			return e
		}
		out, e = readSubagent(ctx, q, id)
		changed = n == 1
		return e
	})
	return out, changed, err
}

func (g *SessionRepo) BindNativeSubagentRun(
	ctx context.Context, id, turn, runID string, seq int64, usage *store.SubagentUsage, at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	err = g.withImmediateTransaction(ctx, "bind native subagent run", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.BindNativeSubagentRun(ctx, sqlcgen.BindNativeSubagentRunParams{
			ID: id, Turn: turn, RunID: runID, NativeResumeSeq: seq, UpdatedAt: store.FormatTimestamp(at),
		})
		if e != nil {
			return e
		}
		if n == 1 && usage != nil {
			if _, err := q.UpdateSubagentUsage(ctx, subagentUsageParams(id, runID, *usage, at)); err != nil {
				return err
			}
		}
		out, e = readSubagent(ctx, q, id)
		changed = n == 1
		return e
	})
	return out, changed, err
}

func subagentUsageParams(id, runID string, usage store.SubagentUsage, at time.Time) sqlcgen.UpdateSubagentUsageParams {
	return sqlcgen.UpdateSubagentUsageParams{
		ID:          id,
		RunID:       runID,
		TotalTokens: sql.NullInt64{Int64: usage.TotalTokens, Valid: true},
		ToolUses:    sql.NullInt64{Int64: usage.ToolUses, Valid: true},
		UpdatedAt:   store.FormatTimestamp(at),
	}
}

func (g *SessionRepo) UpdateSubagentUsage(
	ctx context.Context,
	id, runID string,
	usage store.SubagentUsage,
	at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	err = g.withImmediateTransaction(ctx, "update subagent usage", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.UpdateSubagentUsage(ctx, subagentUsageParams(id, runID, usage, at))
		if e != nil {
			return e
		}
		out, e = readSubagent(ctx, q, id)
		changed = n == 1
		return e
	})
	return out, changed, err
}

func (g *SessionRepo) UpdateSubagentChildActivity(
	ctx context.Context, id string, activity store.SubagentChildActivity, at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	if activity == store.SubagentChildActivityUnknown || activity.String() == "" {
		return out, false, fmt.Errorf("store: invalid subagent child activity %d", activity)
	}
	if at.IsZero() {
		at = g.now()
	}
	err = g.withImmediateTransaction(ctx, "update subagent child activity", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.UpdateSubagentChildActivity(ctx, sqlcgen.UpdateSubagentChildActivityParams{
			ID: id, ChildActivity: activity.String(), Now: store.FormatTimestamp(at),
		})
		if e != nil {
			return e
		}
		out, e = readSubagent(ctx, q, id)
		changed = n == 1
		return e
	})
	return out, changed, err
}

func (g *SessionRepo) ReconcileStoppedChildActivity(ctx context.Context) ([]store.SessionSubagent, error) {
	var out []store.SessionSubagent
	err := g.withImmediateTransaction(ctx, "reconcile subagent child activity", func(exec globalSQLExecutor) error {
		rows, e := sqlcgen.New(exec).ReconcileStoppedSubagentChildActivity(ctx, store.FormatTimestamp(g.now()))
		if e != nil {
			return e
		}
		out, e = subagentsFromSQL(rows)
		return e
	})
	return out, err
}

func (g *SessionRepo) EnrichNativeSubagentResult(
	ctx context.Context,
	in store.NativeSubagentResultEnrichment,
) (out store.SessionSubagent, changed bool, err error) {
	if !store.IsSubagentStatusTerminal(in.Status) {
		return out, false, fmt.Errorf("store: nonterminal enrichment status %q", in.Status)
	}
	if in.At.IsZero() {
		in.At = g.now()
	}
	err = g.withImmediateTransaction(ctx, "enrich native subagent result", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		n, e := q.EnrichNativeSubagentResult(ctx, sqlcgen.EnrichNativeSubagentResultParams{
			Result:             sql.NullString{String: in.Result, Valid: true},
			ResultTruncated:    subagentBool(in.ResultTruncated),
			Error:              subagentNullString(in.Error),
			Now:                store.FormatTimestamp(in.At),
			ID:                 in.ID,
			WorkspaceID:        in.WorkspaceID,
			ParentSessionID:    in.ParentSessionID,
			ParentTurnID:       in.ParentTurnID,
			ProviderToolCallID: in.ProviderToolCallID,
			Status:             in.Status,
		})
		if e != nil {
			return e
		}
		out, e = readSubagent(ctx, q, in.ID)
		changed = n == 1
		return e
	})
	return out, changed, err
}

func (g *SessionRepo) ResumeNativeSubagent(
	ctx context.Context, id, turn, runID string, seq int64, at time.Time,
) (out store.SessionSubagent, changed bool, err error) {
	err = g.withImmediateTransaction(ctx, "resume native subagent", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		existing, e := readSubagent(ctx, q, id)
		if e != nil {
			return e
		}
		if e := guardSessionReplacement(ctx, q, existing.ParentSessionID, false); e != nil {
			return e
		}
		n, e := q.ResumeNativeSubagent(ctx, sqlcgen.ResumeNativeSubagentParams{
			ID: id, Turn: turn, RunID: runID, NativeResumeSeq: seq, Now: store.FormatTimestamp(at),
		})
		if e != nil {
			return e
		}
		out, e = readSubagent(ctx, q, id)
		changed = n == 1
		return e
	})
	return out, changed, err
}
