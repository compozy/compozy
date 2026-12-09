package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func assertTableHasColumn(t *testing.T, db *sql.DB, table string, column string) {
	t.Helper()

	columns, err := tableColumns(testutil.Context(t), db, table)
	if err != nil {
		t.Fatalf("tableColumns(%s) error = %v", table, err)
	}
	if _, ok := columns[column]; !ok {
		t.Fatalf("tableColumns(%s) missing %q in %#v", table, column, columns)
	}
}

func assertTableSQLContains(t *testing.T, db *sql.DB, table string, want string) {
	t.Helper()

	sqlText := schemaObjectSQL(t, db, "table", table)
	if !strings.Contains(sqlText, want) {
		t.Fatalf("sqlite schema for table %s = %q, want substring %q", table, sqlText, want)
	}
}

func assertIndexSQLContains(t *testing.T, db *sql.DB, index string, want string) {
	t.Helper()

	sqlText := schemaObjectSQL(t, db, "index", index)
	if !strings.Contains(sqlText, want) {
		t.Fatalf("sqlite schema for index %s = %q, want substring %q", index, sqlText, want)
	}
}

func schemaObjectSQL(t *testing.T, db *sql.DB, objectType string, name string) string {
	t.Helper()

	var sqlText sql.NullString
	if err := db.QueryRowContext(
		testutil.Context(t),
		`SELECT sql FROM sqlite_master WHERE type = ? AND name = ?`,
		objectType,
		name,
	).Scan(&sqlText); err != nil {
		t.Fatalf("query sqlite_master %s %s error = %v", objectType, name, err)
	}
	if !sqlText.Valid {
		return ""
	}
	return strings.TrimSpace(sqlText.String)
}

func coordinatorActorContextForTest() actor.Context {
	return actor.Context{
		Actor:     actor.Identity{Kind: actor.KindDaemon, Ref: "loop"},
		Origin:    actor.Origin{Kind: actor.OriginKindDaemon, Ref: "daemon.loop"},
		Authority: actor.Authority{Read: true, Write: true, CreateGlobal: true},
	}
}

func operatorActorContextForTest(ref string) actor.Context {
	return actor.Context{
		Actor:     actor.Identity{Kind: actor.KindHuman, Ref: ref},
		Origin:    actor.Origin{Kind: actor.OriginKindCLI, Ref: "test"},
		Scope:     actor.CallerScope{Operator: true},
		Authority: actor.Authority{Read: true, Write: true},
	}
}

func coordinatorResultStatus(
	t *testing.T,
	result *looppkg.CoordinatorCompletionResult,
) string {
	t.Helper()

	var payload struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(result.Context, &payload); err != nil {
		t.Fatalf("json.Unmarshal(CoordinatorCompletionResult.Context) error = %v", err)
	}
	return payload.Status
}

func loopEventPayloadForKind(
	t *testing.T,
	events []looppkg.RunEvent,
	kind string,
) map[string]any {
	t.Helper()

	for _, event := range events {
		if event.Kind != kind {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("json.Unmarshal(%s payload) error = %v; payload=%s", kind, err, event.Payload)
		}
		return payload
	}
	t.Fatalf("loop event kind %q not found in %#v", kind, events)
	return nil
}

func newExecutionServiceForTest(
	t *testing.T,
	globalDB *GlobalDB,
	now func() time.Time,
	opts ...execution.Option,
) *execution.Service {
	t.Helper()

	allOpts := []execution.Option{execution.WithStore(globalDB)}
	if now != nil {
		allOpts = append(allOpts, execution.WithClock(now))
	}
	allOpts = append(allOpts, opts...)
	svc, err := execution.NewService(allOpts...)
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	return svc
}

func claimFenceForTest(claim *execution.Claim) execution.Fence {
	return execution.Fence{
		Key:        claim.Lease.Key,
		ClaimToken: claim.ClaimToken,
		CellEpoch:  claim.Lease.CellEpoch,
	}
}

func claimCoordinatorExecutionForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	loopRunID looppkg.RunID,
	now time.Time,
) (*execution.Claim, execution.Execution) {
	t.Helper()

	loopRun, err := globalDB.GetLoopRunByID(ctx, loopRunID)
	if err != nil {
		t.Fatalf("GetLoopRunByID(%s) error = %v", loopRunID, err)
	}
	openID, err := findOpenCoordinatorExecutionIDWithExecutor(ctx, globalDB.readDB, string(loopRun.ID))
	if err != nil {
		t.Fatalf("findOpenCoordinatorExecutionID(%s) error = %v", loopRun.ID, err)
	}
	if openID == "" {
		openID = loopCoordinatorRunID(loopRun.ID, loopRun.Generation+1)
	}
	return claimExactLoopExecutionForTest(ctx, t, globalDB, loopRun, openID, now)
}

func claimExactLoopExecutionForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	run looppkg.Run,
	executionID string,
	now time.Time,
) (*execution.Claim, execution.Execution) {
	t.Helper()

	current, err := globalDB.GetExecution(ctx, executionID)
	if err != nil {
		t.Fatalf("GetExecution(%s) error = %v", executionID, err)
	}
	svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
	claim, err := svc.Claim(ctx, execution.ClaimRequest{
		Key: execution.Key{
			ReadScope:   actor.ReadScope{ProfileID: run.ProfileID},
			WorkspaceID: string(run.WorkspaceID),
			RunID:       string(run.ID),
			ExecutionID: executionID,
		},
		CellEpoch:     current.CellEpoch,
		LeaseDuration: time.Minute,
		At:            now,
	}, coordinatorActorContextForTest())
	if err != nil {
		t.Fatalf("Claim(%s) error = %v", executionID, err)
	}
	claimed, err := globalDB.GetExecution(ctx, executionID)
	if err != nil {
		t.Fatalf("GetExecution(%s after claim) error = %v", executionID, err)
	}
	return claim, claimed
}

func seedLoopExecutionForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	exec *execution.Execution,
) {
	t.Helper()

	profileID := strings.TrimSpace(exec.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	kind := exec.Kind.Normalize()
	if kind == "" {
		kind = execution.KindWorker
	}
	status := exec.Status.Normalize()
	if status == "" {
		status = execution.StatusQueued
	}
	attempt := exec.Attempt
	if attempt <= 0 {
		attempt = 1
	}
	maxAttempts := exec.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = execution.DefaultMaxAttempts
	}
	originKind := string(exec.Origin.Kind.Normalize())
	if originKind == "" {
		originKind = string(actor.OriginKindDaemon)
	}
	originRef := strings.TrimSpace(exec.Origin.Ref)
	if originRef == "" {
		originRef = "daemon.loop"
	}
	priority := strings.TrimSpace(string(exec.Priority))
	if priority == "" {
		priority = string(execution.PriorityMedium)
	}
	queuedAt := exec.QueuedAt
	if queuedAt.IsZero() {
		queuedAt = time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	}
	metadata := string(exec.Metadata)
	if strings.TrimSpace(metadata) == "" {
		metadata = "{}"
	}
	var nodeID sql.NullString
	if exec.NodeID != nil && strings.TrimSpace(*exec.NodeID) != "" {
		nodeID = sql.NullString{String: strings.TrimSpace(*exec.NodeID), Valid: true}
	}
	if _, err := globalDB.DB().ExecContext(
		ctx,
		`INSERT INTO loop_executions (
			id, profile_id, workspace_id, loop_run_id, kind,
			generation, node_id, item_index, attempt, cell_epoch, goal_control_epoch,
			status, recovery_count, max_attempts, previous_execution_id, failure_kind,
			claimed_by_kind, claimed_by_ref, claim_token, claim_token_hash,
			lease_until, heartbeat_at, session_id, worktree_id,
			resolved_worktree_mode, resolved_worktree_ref, origin_kind, origin_ref,
			idempotency_key, priority, metadata_json, result_json, error,
			tokens_used, queued_at, claimed_at, started_at, ended_at
		) VALUES (
			?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?, ?,
			?, ?, ?, ?, ?
		)`,
		exec.ID,
		profileID,
		strings.TrimSpace(exec.WorkspaceID),
		strings.TrimSpace(exec.LoopRunID),
		string(kind),
		nullableExecInt64(exec.Generation),
		nodeID,
		nullableExecInt64(exec.ItemIndex),
		attempt,
		nullableCellEpoch(kind, exec.CellEpoch),
		nullableExecInt64(exec.GoalControlEpoch),
		string(status),
		exec.RecoveryCount,
		maxAttempts,
		nullableExecString(exec.PreviousExecutionID),
		strings.TrimSpace(exec.FailureKind),
		nullableExecString(string(exec.ClaimedBy.Kind)),
		nullableExecString(exec.ClaimedBy.Ref),
		sql.NullString{},
		nullableExecString(exec.ClaimTokenHash),
		nullableExecTime(exec.LeaseUntil),
		nullableExecTime(exec.HeartbeatAt),
		nullableExecString(exec.SessionID),
		nullableExecString(exec.WorktreeID),
		strings.TrimSpace(exec.ResolvedWorktreeMode),
		strings.TrimSpace(exec.ResolvedWorktreeRef),
		originKind,
		originRef,
		nullableExecString(exec.IdempotencyKey),
		priority,
		metadata,
		nullableExecRawJSON(exec.ResultValue()),
		nullableExecString(exec.Error),
		exec.TokensUsed,
		store.FormatTimestamp(queuedAt.UTC()),
		nullableExecTime(exec.ClaimedAt),
		nullableExecTime(exec.StartedAt),
		nullableExecTime(exec.EndedAt),
	); err != nil {
		t.Fatalf("seedLoopExecutionForTest(%s) error = %v", exec.ID, err)
	}
}

func nullableCellEpoch(kind execution.Kind, epoch int64) sql.NullInt64 {
	if kind == execution.KindCoordinator {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: epoch, Valid: true}
}

func createCompletedLoopWorkerRunForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	loopRunID looppkg.RunID,
	suffix string,
	tokensUsed int64,
	now time.Time,
) {
	t.Helper()

	loopRun, err := globalDB.GetLoopRunByID(ctx, loopRunID)
	if err != nil {
		t.Fatalf("GetLoopRunByID(%s) error = %v", loopRunID, err)
	}
	gen := int64(max(1, loopRun.Generation))
	itemIdx := int64(0)
	nodeID := "worker-" + suffix
	seedLoopExecutionForTest(ctx, t, globalDB, &execution.Execution{
		ID:          "run-" + suffix,
		ProfileID:   loopRun.ProfileID,
		WorkspaceID: string(loopRun.WorkspaceID),
		LoopRunID:   string(loopRunID),
		Kind:        execution.KindWorker,
		Generation:  &gen,
		NodeID:      &nodeID,
		ItemIndex:   &itemIdx,
		Attempt:     1,
		Status:      execution.StatusCompleted,
		TokensUsed:  tokensUsed,
		QueuedAt:    now.Add(-time.Minute),
		EndedAt:     now,
	})
}
