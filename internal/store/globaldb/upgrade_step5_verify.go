package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/compozy/compozy/internal/store"
)

func executeLoopSubstratePostMigrationStep5(
	ctx context.Context,
	readOnlyCopyDB *sql.DB,
	wrapped *UpgradeStep3Baseline,
) error {
	status, err := store.Status(ctx, readOnlyCopyDB, MigrationStream())
	if err != nil {
		return fmt.Errorf("globaldb: inspect migration version in Step 5: %w", err)
	}
	if status.Version < loopSubstrateMigrationVersion {
		return nil
	}
	if wrapped == nil {
		return failUpgradeVerification(ctx, "missing_baseline", errors.New("Step 3 baseline is nil"))
	}
	baseline, ok := wrapped.Data.(*loopSubstrateBaseline)
	if !ok || baseline == nil {
		return failUpgradeVerification(ctx, "invalid_baseline", errors.New("Step 3 baseline has unexpected type"))
	}
	if err := verifySQLiteQuickCheck(ctx, readOnlyCopyDB); err != nil {
		return failUpgradeVerification(ctx, "quick_check", err)
	}
	if err := verifyLoopSubstrateSchema(ctx, readOnlyCopyDB); err != nil {
		return failUpgradeVerification(ctx, "schema_drift", err)
	}
	if err := verifyPostMigrationForeignKeys(ctx, readOnlyCopyDB, baseline); err != nil {
		return failUpgradeVerification(ctx, "foreign_key_check", err)
	}
	if err := verifyArchivedAndExecutionCounts(ctx, readOnlyCopyDB, baseline); err != nil {
		return failUpgradeVerification(ctx, "row_count_mismatch", err)
	}
	if err := verifyPerLoopTokenTotals(ctx, readOnlyCopyDB, baseline); err != nil {
		return failUpgradeVerification(ctx, "token_total_mismatch", err)
	}
	if err := verifyLoopRunEventsAndSequences(ctx, readOnlyCopyDB, baseline); err != nil {
		return failUpgradeVerification(ctx, "sequence_or_event_drift", err)
	}
	if err := verifyPreservedRowIDsAndQueue(ctx, readOnlyCopyDB, baseline); err != nil {
		return failUpgradeVerification(ctx, "rowid_or_queue_drift", err)
	}
	slog.InfoContext(
		ctx,
		"upgrade.migration.step",
		"step", upgradeStepVerify,
		"copied_executions", baseline.CopiedExecutions,
		"quarantined_runs", baseline.QuarantinedRuns,
		"retired_open_runs", baseline.RetiredOpenRuns,
		"status", "verified",
	)
	return nil
}

func failUpgradeVerification(ctx context.Context, check string, err error) error {
	slog.ErrorContext(ctx, "upgrade.verification_failed", "check", check, "error", err)
	return fmt.Errorf("globaldb: Step 5 verification (%s): %w", check, err)
}

func verifySQLiteQuickCheck(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("run PRAGMA quick_check: %w", err)
	}
	var messages []string
	for rows.Next() {
		var msg string
		if err := rows.Scan(&msg); err != nil {
			return errors.Join(fmt.Errorf("scan PRAGMA quick_check: %w", err), rows.Close())
		}
		messages = append(messages, msg)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("iterate PRAGMA quick_check: %w", err)
	}
	if len(messages) != 1 || messages[0] != "ok" {
		return fmt.Errorf("PRAGMA quick_check failed: %v", messages)
	}
	return nil
}

func verifyLoopSubstrateSchema(ctx context.Context, db *sql.DB) error {
	tables := make(map[string]bool)
	if err := loadStringSet(ctx, db, "SELECT name FROM sqlite_master WHERE type = 'table'", tables); err != nil {
		return fmt.Errorf("list post-migration tables: %w", err)
	}
	for _, table := range loopSubstrateNewTables {
		if !tables[table] {
			return fmt.Errorf("missing required table %q", table)
		}
	}
	if !tables["scheduler_pause"] {
		return errors.New("scheduler_pause must remain live")
	}
	for _, oldTable := range archivedTaskFamilyTables {
		if tables[oldTable] {
			return fmt.Errorf("retired Task table %q still exists unarchived", oldTable)
		}
		archived := archivedTaskTablePrefix + oldTable
		if !tables[archived] {
			return fmt.Errorf("missing archived table %q", archived)
		}
	}
	for _, ctxTable := range loopSubstrateContextTables {
		if tables[ctxTable] {
			return fmt.Errorf("temporary Step 3 context table %q was not dropped", ctxTable)
		}
	}

	triggers := make(map[string]bool)
	if err := loadStringSet(ctx, db, "SELECT name FROM sqlite_master WHERE type = 'trigger'", triggers); err != nil {
		return fmt.Errorf("list post-migration triggers: %w", err)
	}
	for _, retired := range loopSubstrateRetiredTriggers {
		if triggers[retired] {
			return fmt.Errorf("retired Task trigger %q still exists", retired)
		}
	}
	for _, required := range loopSubstrateRequiredTriggers {
		if !triggers[required] {
			return fmt.Errorf("missing required trigger %q", required)
		}
	}
	return nil
}

func verifyPostMigrationForeignKeys(
	ctx context.Context,
	db *sql.DB,
	baseline *loopSubstrateBaseline,
) error {
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("run post-migration foreign_key_check: %w", err)
	}
	observed := make(map[upgradeFKViolationKey]int)
	for rows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var fkID int64
		if err := rows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			return errors.Join(fmt.Errorf("scan post-migration foreign_key_check: %w", err), rows.Close())
		}
		if !isArchivedTaskTableName(table) {
			return errors.Join(
				fmt.Errorf("foreign key violation on live table %q (rowid=%d, parent=%q, fkid=%d)",
					table, rowID.Int64, parent, fkID),
				rows.Close(),
			)
		}
		key := upgradeFKViolationKey{Table: table, RowID: rowID.Int64, Parent: parent, FKID: fkID}
		observed[key]++
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("iterate post-migration foreign_key_check: %w", err)
	}
	for key, count := range observed {
		if count > baseline.PreExistingFKs[key] {
			return fmt.Errorf(
				"new foreign key violation in %q referencing %q (rowid=%d, fkid=%d): got %d, baseline %d",
				key.Table, key.Parent, key.RowID, key.FKID, count, baseline.PreExistingFKs[key],
			)
		}
	}
	return nil
}

func verifyArchivedAndExecutionCounts(
	ctx context.Context,
	db *sql.DB,
	baseline *loopSubstrateBaseline,
) error {
	for _, oldTable := range archivedTaskFamilyTables {
		archived := archivedTaskTablePrefix + oldTable
		got, err := countSQLiteTableRows(ctx, db, archived)
		if err != nil {
			return err
		}
		if want := baseline.TaskTableCounts[oldTable]; got != want {
			return fmt.Errorf("archived table %q count = %d, want %d", archived, got, want)
		}
	}
	copiedExecs, err := countSQLiteTableRows(ctx, db, "loop_executions")
	if err != nil {
		return err
	}
	if copiedExecs != baseline.CopiedExecutions {
		return fmt.Errorf("loop_executions count = %d, want %d", copiedExecs, baseline.CopiedExecutions)
	}
	var quarantinedRuns, retiredOpenRuns int64
	if err := db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN disposition = 'quarantined_by_upgrade' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN disposition = 'retired_by_upgrade' THEN 1 ELSE 0 END), 0)
		FROM task_retirement_log
		WHERE subject_kind = 'task_run'`,
	).Scan(&quarantinedRuns, &retiredOpenRuns); err != nil {
		return fmt.Errorf("count task_retirement_log run rows: %w", err)
	}
	if quarantinedRuns != baseline.QuarantinedRuns {
		return fmt.Errorf("quarantined run log count = %d, want %d", quarantinedRuns, baseline.QuarantinedRuns)
	}
	if retiredOpenRuns != baseline.RetiredOpenRuns {
		return fmt.Errorf("retired open run log count = %d, want %d", retiredOpenRuns, baseline.RetiredOpenRuns)
	}
	accounted := copiedExecs + quarantinedRuns + retiredOpenRuns + baseline.TerminalNonLoopRuns
	if accounted != baseline.TotalTaskRuns {
		return fmt.Errorf(
			"run accounting mismatch: copied(%d)+quarantined(%d)+retired(%d)+terminal_nonloop(%d) = %d != %d",
			copiedExecs, quarantinedRuns, retiredOpenRuns, baseline.TerminalNonLoopRuns,
			accounted, baseline.TotalTaskRuns,
		)
	}
	for _, check := range []struct {
		table string
		want  int64
	}{
		{"loop_cell_state", baseline.CopiedCellStates},
		{"loop_execution_idempotency", baseline.CopiedIdempotency},
		{"loop_execution_capabilities", baseline.CopiedCapabilities},
		{"loop_execution_terminal_commands", baseline.CopiedTerminalCommands},
	} {
		got, err := countSQLiteTableRows(ctx, db, check.table)
		if err != nil {
			return err
		}
		if got != check.want {
			return fmt.Errorf("%s count = %d, want %d", check.table, got, check.want)
		}
	}
	return verifyCopiedExecutionPayloads(ctx, db)
}

func verifyCopiedExecutionPayloads(ctx context.Context, db *sql.DB) error {
	var resultDiffs int64
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM loop_executions AS e
		JOIN archived_task_runs AS a ON a.id = e.id
		WHERE e.result_json IS NOT a.result_json`,
	).Scan(&resultDiffs); err != nil {
		return fmt.Errorf("compare execution result_json bytes: %w", err)
	}
	if resultDiffs != 0 {
		return fmt.Errorf("%d copied executions differ in result_json from archived_task_runs", resultDiffs)
	}

	var unrewritten int64
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM loop_executions
		WHERE status IN ('queued', 'claimed', 'starting', 'running')
		  AND metadata_json IS NOT NULL
		  AND json_type(metadata_json, '$.resume_from_task_run_id') IS NOT NULL`,
	).Scan(&unrewritten); err != nil {
		return fmt.Errorf("check non-terminal resume_from_task_run_id rewrite: %w", err)
	}
	if unrewritten != 0 {
		return fmt.Errorf("%d non-terminal executions still contain resume_from_task_run_id", unrewritten)
	}
	return nil
}

func verifyPerLoopTokenTotals(
	ctx context.Context,
	db *sql.DB,
	baseline *loopSubstrateBaseline,
) error {
	rows, err := db.QueryContext(ctx, `
		SELECT lr.id,
		       lr.quarantined_tokens,
		       COALESCE((SELECT SUM(e.tokens_used) FROM loop_executions AS e WHERE e.loop_run_id = lr.id), 0)
		FROM loop_runs AS lr`,
	)
	if err != nil {
		return fmt.Errorf("query per-loop post-migration token sums: %w", err)
	}
	seenLoops := make(map[string]bool)
	for rows.Next() {
		var loopRunID string
		var quarantinedTokens, execTokens int64
		if err := rows.Scan(&loopRunID, &quarantinedTokens, &execTokens); err != nil {
			return errors.Join(fmt.Errorf("scan per-loop token sum: %w", err), rows.Close())
		}
		seenLoops[loopRunID] = true
		wantQuarantined := baseline.QuarantinedTokenSums[loopRunID]
		if quarantinedTokens != wantQuarantined {
			return errors.Join(
				fmt.Errorf("loop %q quarantined_tokens = %d, want %d",
					loopRunID, quarantinedTokens, wantQuarantined),
				rows.Close(),
			)
		}
		wantTotal := baseline.PerLoopTokenSums[loopRunID]
		if gotTotal := execTokens + quarantinedTokens; gotTotal != wantTotal {
			return errors.Join(
				fmt.Errorf("loop %q total tokens = %d (exec %d + quarantined %d), want %d",
					loopRunID, gotTotal, execTokens, quarantinedTokens, wantTotal),
				rows.Close(),
			)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("iterate per-loop token sums: %w", err)
	}
	for loopRunID, wantTotal := range baseline.PerLoopTokenSums {
		if !seenLoops[loopRunID] {
			return fmt.Errorf("loop %q disappeared during migration (baseline tokens=%d)", loopRunID, wantTotal)
		}
	}
	return nil
}

func verifyLoopRunEventsAndSequences(
	ctx context.Context,
	db *sql.DB,
	baseline *loopSubstrateBaseline,
) error {
	preCount, _, preDigest, err := digestLoopRunEventsUpTo(ctx, db, baseline.LoopRunEventsMaxSeq)
	if err != nil {
		return err
	}
	if preCount != baseline.LoopRunEventsCount || preDigest != baseline.LoopRunEventsDigest {
		return fmt.Errorf(
			"pre-existing loop_run_events drifted: count=%d (want %d), digest=%s (want %s)",
			preCount, baseline.LoopRunEventsCount, preDigest, baseline.LoopRunEventsDigest,
		)
	}
	totalEvents, err := countSQLiteTableRows(ctx, db, upgradeLoopRunEventsTable)
	if err != nil {
		return err
	}
	wantTotal := baseline.LoopRunEventsCount + baseline.AppendedQuarantineEvts
	if totalEvents != wantTotal {
		return fmt.Errorf("loop_run_events count = %d, want %d", totalEvents, wantTotal)
	}
	var badNewKind int64
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM loop_run_events
		WHERE watch_seq > ? AND kind <> 'node_quarantined'`,
		baseline.LoopRunEventsMaxSeq,
	).Scan(&badNewKind); err != nil {
		return fmt.Errorf("verify appended loop_run_events kinds: %w", err)
	}
	if badNewKind != 0 {
		return fmt.Errorf("found %d unexpected non-quarantine events appended during migration", badNewKind)
	}

	postSeq := make(map[string]int64)
	if err := captureSQLiteSequenceMarks(ctx, db, postSeq); err != nil {
		return err
	}
	for name, preMark := range baseline.SQLiteSequenceMarks {
		targetName := archivedTaskTableName(name)
		gotMark, ok := postSeq[targetName]
		if !ok {
			return fmt.Errorf("sqlite_sequence entry for %q missing after migration (pre=%d)", targetName, preMark)
		}
		if gotMark < preMark {
			return fmt.Errorf("sqlite_sequence for %q regressed from %d to %d", targetName, preMark, gotMark)
		}
	}
	var maxWatchSeq int64
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(watch_seq), 0) FROM loop_run_events").
		Scan(&maxWatchSeq); err != nil {
		return fmt.Errorf("read max watch_seq: %w", err)
	}
	if maxWatchSeq > 0 && postSeq[upgradeLoopRunEventsTable] < maxWatchSeq {
		return fmt.Errorf(
			"sqlite_sequence for loop_run_events (%d) < MAX(watch_seq) (%d)",
			postSeq[upgradeLoopRunEventsTable], maxWatchSeq,
		)
	}
	return nil
}

func verifyPreservedRowIDsAndQueue(
	ctx context.Context,
	db *sql.DB,
	baseline *loopSubstrateBaseline,
) error {
	postLoopRuns := make(map[string]int64, len(baseline.LoopRunsRowIDs))
	if err := captureTableRowIDMap(ctx, db, "SELECT id, rowid FROM loop_runs", postLoopRuns); err != nil {
		return fmt.Errorf("read post-migration loop_runs rowids: %w", err)
	}
	if err := compareRowIDMaps("loop_runs", baseline.LoopRunsRowIDs, postLoopRuns); err != nil {
		return err
	}
	postRequests := make(map[string]int64, len(baseline.LoopRequestsRowIDs))
	if err := captureLoopRequestRowIDs(ctx, db, postRequests); err != nil {
		return err
	}
	if err := compareRowIDMaps("loop_requests", baseline.LoopRequestsRowIDs, postRequests); err != nil {
		return err
	}
	postAutoRuns := make(map[string]int64, len(baseline.AutomationRunsRowIDs))
	if err := captureTableRowIDMap(ctx, db, "SELECT id, rowid FROM automation_runs", postAutoRuns); err != nil {
		return fmt.Errorf("read post-migration automation_runs rowids: %w", err)
	}
	if err := compareRowIDMaps("automation_runs", baseline.AutomationRunsRowIDs, postAutoRuns); err != nil {
		return err
	}

	postQueue := make(map[string]upgradeSessionQueueBaseline, len(baseline.SessionQueueRowIDs))
	if err := captureSessionQueueBaseline(ctx, db, "execution_id", postQueue); err != nil {
		return err
	}
	if len(postQueue) != len(baseline.SessionQueueRowIDs) {
		return fmt.Errorf("session_input_queue count = %d, want %d", len(postQueue), len(baseline.SessionQueueRowIDs))
	}
	for id, want := range baseline.SessionQueueRowIDs {
		got, ok := postQueue[id]
		if !ok {
			return fmt.Errorf("session_input_queue row %q missing after migration", id)
		}
		if got.RowID != want.RowID {
			return fmt.Errorf("session_input_queue row %q rowid = %d, want %d", id, got.RowID, want.RowID)
		}
		if got.GoalInputBatchMaxRow != want.GoalInputBatchMaxRow {
			return fmt.Errorf(
				"session_input_queue row %q goal_input_batch_max_rowid changed from %v to %v",
				id, want.GoalInputBatchMaxRow, got.GoalInputBatchMaxRow,
			)
		}
		if got.InitialExecutionID != want.InitialExecutionID {
			return fmt.Errorf(
				"session_input_queue row %q execution_id = %q, want %q",
				id, got.InitialExecutionID, want.InitialExecutionID,
			)
		}
	}
	var activeInvalidQueue int64
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM session_input_queue
		WHERE status IN ('queued', 'dispatching')
		  AND execution_id <> ''
		  AND execution_id NOT IN (SELECT id FROM loop_executions)`,
	).Scan(&activeInvalidQueue); err != nil {
		return fmt.Errorf("check invalidated non-loop session_input_queue rows: %w", err)
	}
	if activeInvalidQueue != 0 {
		return fmt.Errorf(
			"%d open session_input_queue rows remain bound to retired/quarantined runs",
			activeInvalidQueue,
		)
	}
	return nil
}

func compareRowIDMaps(table string, want, got map[string]int64) error {
	if len(got) != len(want) {
		return fmt.Errorf("%s row count = %d, want %d", table, len(got), len(want))
	}
	for key, wantRowID := range want {
		gotRowID, ok := got[key]
		if !ok {
			return fmt.Errorf("%s key %q missing after migration", table, key)
		}
		if gotRowID != wantRowID {
			return fmt.Errorf("%s key %q rowid = %d, want %d", table, key, gotRowID, wantRowID)
		}
	}
	return nil
}
