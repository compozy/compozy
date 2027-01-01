package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
)

var _ store.SessionStatusRowsReader = (*SessionRepo)(nil)
var _ store.SessionFailureSummaryReader = (*SessionRepo)(nil)

const sessionFailedWhere = "failure_kind IS NOT NULL AND failure_kind <> '' AND trim(failure_kind) <> ''"

// SessionStatusRows omits histories, runtime options and authority projections.
func (g *SessionRepo) SessionStatusRows(
	ctx context.Context, scope store.ReadScope,
) (result map[string]*store.SessionStatusRow, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("store: read session status rows: %w", err)
		}
	}()
	if err := g.checkReady(ctx, "session status rows"); err != nil {
		return nil, err
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	where, args := store.BuildClauses(store.ReadScopeClause("profile_id", scope))
	// dynamic-sql: the owner/attention snapshot follows the caller's profile selection.
	rows, err := g.readDB.QueryContext(ctx, store.AppendWhere(`SELECT id, profile_id, workspace_id,
 pending_credential_count, pending_permission_count, pending_clarify_count, last_settled_revision, last_seen_revision,
 ended_early_turn_id, failure_seen_at, blocker_revision, blocker_ack_revision,
 COALESCE(stop_reason,''), COALESCE(stop_actor,''), COALESCE(stop_detail,''),
 archived_at IS NOT NULL OR parked_at IS NOT NULL, `+stoppedQuotaWaitSQL(sessionCatalogPrefix)+`,
 COALESCE((SELECT state FROM session_interruptions si
 WHERE si.session_id=sessions.id AND si.state NOT IN ('continued','closed')), '') FROM sessions`, where), args...)
	if err != nil {
		return nil, fmt.Errorf("store: query status rows: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	result = make(map[string]*store.SessionStatusRow)
	var id string
	var failureSeen sql.NullString
	for rows.Next() {
		var info store.SessionStatusRow
		attention := &info.Attention
		if err := rows.Scan(
			&id,
			&info.ProfileID,
			&info.WorkspaceID,
			&attention.PendingCredentialCount,
			&attention.PendingPermissionCount,
			&attention.PendingClarifyCount,
			&attention.LastSettledRevision,
			&attention.LastSeenRevision,
			&attention.EndedEarlyTurnID,
			&failureSeen,
			&attention.BlockerRevision,
			&attention.BlockerAckRevision,
			&info.StopReason, &info.StopActor, &info.StopDetail, &info.SuppressRestartAttention,
			&info.WaitingForQuota, &info.RestartPhase,
		); err != nil {
			return nil, err
		}
		attention.FailureSeenAt, err = parseNullableAttentionTime(failureSeen, "failure seen")
		if err != nil {
			return nil, err
		}
		result[id] = &info
	}
	return result, rows.Err()
}

func (g *SessionRepo) SessionFailureSummary(
	ctx context.Context,
	scope store.ReadScope,
) (result store.SessionFailureSummary, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("store: read session failure summary: %w", err)
		}
	}()
	if err := g.checkReady(ctx, "session failure summary"); err != nil {
		return result, err
	}
	if err := scope.Validate(); err != nil {
		return result, err
	}
	where, args := store.BuildClauses(store.ReadScopeClause("profile_id", scope))
	where = append(where, sessionFailedWhere)
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, fmt.Errorf("store: begin failure summary: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	// dynamic-sql: failure counts and their bounded detail share the caller's profile selection.
	rows, err := tx.QueryContext(
		ctx,
		store.AppendWhere("SELECT trim(failure_kind), COUNT(1) FROM sessions", where)+" GROUP BY 1",
		args...)
	if err != nil {
		return result, fmt.Errorf("store: query failure counts: %w", err)
	}
	result, err = scanSessionFailureCounts(rows)
	if err != nil {
		return result, err
	}
	if result.Total == 0 {
		return result, tx.Commit()
	}
	where = append(where, "trim(failure_kind) <> '"+string(store.FailureCanceled)+"'")
	// dynamic-sql: select only the ten failure details within the same scoped snapshot.
	rows, err = tx.QueryContext(
		ctx,
		store.AppendWhere(
			`SELECT id, agent_name, provider, workspace_id, state, failure_kind,
            failure_summary, crash_bundle_path, updated_at FROM sessions`,
			where,
		)+" ORDER BY updated_at DESC, created_at DESC, id DESC LIMIT 10",
		args...)
	if err != nil {
		return result, fmt.Errorf("store: query recent failures: %w", err)
	}
	for rows.Next() {
		var info store.SessionInfo
		var failure store.SessionFailure
		var updated string
		if scanErr := rows.Scan(
			&info.ID,
			&info.AgentName,
			&info.Provider,
			&info.WorkspaceID,
			&info.State,
			&failure.Kind,
			&failure.Summary,
			&failure.CrashBundlePath,
			&updated,
		); scanErr != nil {
			return result, errors.Join(scanErr, rows.Close())
		}
		info.UpdatedAt, err = store.ParseTimestamp(updated)
		if err != nil {
			return result, errors.Join(err, rows.Close())
		}
		info.Failure = new(failure.Normalize())
		result.Recent = append(result.Recent, info)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func scanSessionFailureCounts(rows *sql.Rows) (result store.SessionFailureSummary, err error) {
	defer func() { err = errors.Join(err, rows.Close()) }()
	result.ByKind = make(map[store.FailureKind]int)
	for rows.Next() {
		var kind store.FailureKind
		var count int
		if err := rows.Scan(&kind, &count); err != nil {
			return result, err
		}
		result.Total += count
		result.ByKind[kind] = count
	}
	return result, rows.Err()
}

// SessionFailuresSince implements store.SessionFailureSummaryReader.
func (g *SessionRepo) SessionFailuresSince(
	ctx context.Context, scope store.ReadScope, since time.Time,
) (counts []store.SessionFailureCount, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("store: read session failures since %s: %w", store.FormatTimestamp(since), err)
		}
	}()
	if err := g.checkReady(ctx, "recent session failures"); err != nil {
		return nil, err
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	where, args := store.BuildClauses(store.ReadScopeClause("profile_id", scope))
	// dynamic-sql: the failure window follows the caller's profile selection.
	rows, err := g.readDB.QueryContext(ctx, store.AppendWhere(
		"SELECT trim(failure_kind), COUNT(1), MAX(updated_at) FROM sessions",
		append(where, sessionFailedWhere, "updated_at >= ?"),
	)+" GROUP BY 1 ORDER BY 1", append(args, store.FormatTimestamp(since))...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var item store.SessionFailureCount
		var last string
		if err := rows.Scan(&item.Kind, &item.Count, &last); err != nil {
			return nil, err
		}
		if item.LastAt, err = store.ParseTimestamp(last); err != nil {
			return nil, err
		}
		counts = append(counts, item)
	}
	return counts, rows.Err()
}

// SessionUseSince implements store.SessionFailureSummaryReader.
func (g *SessionRepo) SessionUseSince(
	ctx context.Context, scope store.ReadScope, since time.Time,
) (uses []store.SessionUse, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("store: read session use since %s: %w", store.FormatTimestamp(since), err)
		}
	}()
	if err := g.checkReady(ctx, "recent session use"); err != nil {
		return nil, err
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	where, args := store.BuildClauses(store.ReadScopeClause("profile_id", scope))
	// dynamic-sql: the use window follows the caller's profile selection.
	rows, err := g.readDB.QueryContext(ctx, store.AppendWhere(
		"SELECT agent_name, provider, MAX(COALESCE(last_update_at, updated_at)) FROM sessions",
		append(where, "COALESCE(last_update_at, updated_at) >= ?"),
	)+" GROUP BY agent_name, provider ORDER BY agent_name, provider", append(args, store.FormatTimestamp(since))...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var item store.SessionUse
		var last string
		if err := rows.Scan(&item.AgentName, &item.Provider, &last); err != nil {
			return nil, err
		}
		if item.LastAt, err = store.ParseTimestamp(last); err != nil {
			return nil, err
		}
		uses = append(uses, item)
	}
	return uses, rows.Err()
}
