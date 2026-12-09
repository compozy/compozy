package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func captureLoopSubstrateBaseline(
	ctx context.Context,
	db *sql.DB,
	recordedAt string,
) (*loopSubstrateBaseline, error) {
	baseline := &loopSubstrateBaseline{
		RecordedAt:           recordedAt,
		PreExistingFKs:       make(map[upgradeFKViolationKey]int),
		TaskTableCounts:      make(map[string]int64, len(archivedTaskFamilyTables)),
		PerLoopTokenSums:     make(map[string]int64),
		QuarantinedTokenSums: make(map[string]int64),
		SQLiteSequenceMarks:  make(map[string]int64),
		LoopRunsRowIDs:       make(map[string]int64),
		LoopRequestsRowIDs:   make(map[string]int64),
		SessionQueueRowIDs:   make(map[string]upgradeSessionQueueBaseline),
		AutomationRunsRowIDs: make(map[string]int64),
	}
	if err := capturePreExistingForeignKeys(ctx, db, baseline.PreExistingFKs); err != nil {
		return nil, err
	}
	for _, table := range archivedTaskFamilyTables {
		count, err := countSQLiteTableRows(ctx, db, table)
		if err != nil {
			return nil, err
		}
		baseline.TaskTableCounts[table] = count
	}
	baseline.TotalTaskRuns = baseline.TaskTableCounts["task_runs"]

	var err error
	baseline.LoopRunEventsCount, baseline.LoopRunEventsMaxSeq, baseline.LoopRunEventsDigest, err =
		digestLoopRunEventsUpTo(ctx, db, -1)
	if err != nil {
		return nil, err
	}
	if err := captureSQLiteSequenceMarks(ctx, db, baseline.SQLiteSequenceMarks); err != nil {
		return nil, err
	}
	if err := captureTableRowIDMap(ctx, db, "SELECT id, rowid FROM loop_runs", baseline.LoopRunsRowIDs); err != nil {
		return nil, fmt.Errorf("globaldb: capture loop_runs rowids: %w", err)
	}
	if err := captureLoopRequestRowIDs(ctx, db, baseline.LoopRequestsRowIDs); err != nil {
		return nil, err
	}
	if err := captureSessionQueueBaseline(ctx, db, "task_run_id", baseline.SessionQueueRowIDs); err != nil {
		return nil, err
	}
	if err := captureTableRowIDMap(
		ctx, db, "SELECT id, rowid FROM automation_runs", baseline.AutomationRunsRowIDs,
	); err != nil {
		return nil, fmt.Errorf("globaldb: capture automation_runs rowids: %w", err)
	}
	return baseline, nil
}

func capturePreExistingForeignKeys(
	ctx context.Context,
	db *sql.DB,
	dst map[upgradeFKViolationKey]int,
) error {
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("globaldb: capture pre-migration foreign_key_check: %w", err)
	}
	for rows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var fkID int64
		if err := rows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan pre-migration foreign_key_check: %w", err), rows.Close())
		}
		key := upgradeFKViolationKey{
			Table:  archivedTaskTableName(table),
			RowID:  rowID.Int64,
			Parent: archivedTaskTableName(parent),
			FKID:   fkID,
		}
		dst[key]++
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate pre-migration foreign_key_check: %w", err)
	}
	return nil
}

func countSQLiteTableRows(ctx context.Context, db *sql.DB, table string) (int64, error) {
	var count int64
	// #nosec G202 -- table comes from the fixed migration inventory.
	query := "SELECT COUNT(*) FROM " + quoteMigrationIdentifier(table)
	if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return 0, fmt.Errorf("globaldb: count rows in %s: %w", table, err)
	}
	return count, nil
}

func digestLoopRunEventsUpTo(
	ctx context.Context,
	db *sql.DB,
	maxWatchSeq int64,
) (int64, int64, string, error) {
	query := `SELECT watch_seq, id, loop_run_id, workspace_id, seq, kind, payload_json, at, delivery_key
		FROM loop_run_events`
	var args []any
	if maxWatchSeq >= 0 {
		query += ` WHERE watch_seq <= ?`
		args = append(args, maxWatchSeq)
	}
	query += ` ORDER BY watch_seq ASC`
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, 0, "", fmt.Errorf("globaldb: digest loop_run_events: %w", err)
	}
	hasher := sha256.New()
	var count, highest int64
	for rows.Next() {
		var watchSeq, seq int64
		var id, loopRunID, workspaceID, kind, payloadJSON, at string
		var deliveryKey sql.NullString
		if err := rows.Scan(
			&watchSeq, &id, &loopRunID, &workspaceID, &seq, &kind, &payloadJSON, &at, &deliveryKey,
		); err != nil {
			return 0, 0, "", errors.Join(fmt.Errorf("globaldb: scan loop_run_events digest: %w", err), rows.Close())
		}
		count++
		if watchSeq > highest {
			highest = watchSeq
		}
		writeDigestFields(
			hasher,
			strconv.FormatInt(watchSeq, 10),
			id,
			loopRunID,
			workspaceID,
			strconv.FormatInt(seq, 10),
			kind,
			payloadJSON,
			at,
			nullableDigestValue(deliveryKey),
		)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, 0, "", fmt.Errorf("globaldb: iterate loop_run_events digest: %w", err)
	}
	return count, highest, hex.EncodeToString(hasher.Sum(nil)), nil
}

func writeDigestFields(hasher hash.Hash, fields ...string) {
	for _, field := range fields {
		hasher.Write([]byte(strconv.Itoa(len(field))))
		hasher.Write([]byte{':'})
		hasher.Write([]byte(field))
		hasher.Write([]byte{'|'})
	}
	hasher.Write([]byte{'\n'})
}

func nullableDigestValue(value sql.NullString) string {
	if !value.Valid {
		return "<NULL>"
	}
	return "S:" + value.String
}

func captureSQLiteSequenceMarks(ctx context.Context, db *sql.DB, dst map[string]int64) error {
	exists, err := userScopeMigrationTableExists(ctx, db, "sqlite_sequence")
	if err != nil || !exists {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT name, seq FROM sqlite_sequence")
	if err != nil {
		return fmt.Errorf("globaldb: query sqlite_sequence: %w", err)
	}
	for rows.Next() {
		var name string
		var seq int64
		if err := rows.Scan(&name, &seq); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan sqlite_sequence: %w", err), rows.Close())
		}
		dst[name] = seq
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate sqlite_sequence: %w", err)
	}
	return nil
}

func captureTableRowIDMap(ctx context.Context, db *sql.DB, query string, dst map[string]int64) error {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var rowID int64
		if err := rows.Scan(&id, &rowID); err != nil {
			return errors.Join(err, rows.Close())
		}
		dst[id] = rowID
	}
	return errors.Join(rows.Err(), rows.Close())
}

func captureLoopRequestRowIDs(ctx context.Context, db *sql.DB, dst map[string]int64) error {
	rows, err := db.QueryContext(
		ctx,
		"SELECT loop_run_id, generation, node_id, item_index, rowid FROM loop_requests",
	)
	if err != nil {
		return fmt.Errorf("globaldb: capture loop_requests rowids: %w", err)
	}
	for rows.Next() {
		var loopRunID, nodeID string
		var generation, itemIndex, rowID int64
		if err := rows.Scan(&loopRunID, &generation, &nodeID, &itemIndex, &rowID); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan loop_requests rowid: %w", err), rows.Close())
		}
		key := fmt.Sprintf("%s|%d|%s|%d", loopRunID, generation, nodeID, itemIndex)
		dst[key] = rowID
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate loop_requests rowids: %w", err)
	}
	return nil
}

func captureSessionQueueBaseline(
	ctx context.Context,
	db *sql.DB,
	execCol string,
	dst map[string]upgradeSessionQueueBaseline,
) error {
	// #nosec G201 -- execCol is a constant column name supplied by the caller.
	query := fmt.Sprintf(
		"SELECT id, rowid, goal_input_batch_max_rowid, status, %s FROM session_input_queue",
		quoteMigrationIdentifier(execCol),
	)
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("globaldb: capture session_input_queue rowids: %w", err)
	}
	for rows.Next() {
		var id, status, execID string
		var entry upgradeSessionQueueBaseline
		if err := rows.Scan(&id, &entry.RowID, &entry.GoalInputBatchMaxRow, &status, &execID); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan session_input_queue rowid: %w", err), rows.Close())
		}
		entry.InitialStatus = status
		entry.InitialExecutionID = execID
		dst[id] = entry
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate session_input_queue rowids: %w", err)
	}
	return nil
}

// detectRetiredPreClaimHooks scans saved config.toml and AGENT.md files read-only under homeDir and
// registered workspace roots for retired task.run.pre_claim hook declarations (IT-057).
func detectRetiredPreClaimHooks(homeDir string, workspaceRoots []string) []string {
	homeDir = strings.TrimSpace(homeDir)
	candidates := make([]string, 0, 4+len(workspaceRoots))
	if homeDir != "" {
		candidates = append(candidates, filepath.Join(homeDir, "config.toml"))
		if profileConfigs, err := filepath.Glob(filepath.Join(homeDir, "profiles", "*", "config.toml")); err == nil {
			candidates = append(candidates, profileConfigs...)
		}
		agentsRoot := filepath.Join(homeDir, "agents")
		if err := filepath.WalkDir(agentsRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if !entry.IsDir() && strings.EqualFold(entry.Name(), "AGENT.md") {
				candidates = append(candidates, path)
			}
			return nil
		}); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("globaldb: scan agents directory for retired pre_claim hooks", "path", agentsRoot, "error", err)
		}
	}
	for _, root := range workspaceRoots {
		trimmed := strings.TrimSpace(root)
		if trimmed == "" {
			continue
		}
		candidates = append(candidates, filepath.Join(trimmed, ".compozy", "config.toml"))
	}
	seen := make(map[string]bool, len(candidates))
	matches := make([]string, 0)
	for _, candidate := range candidates {
		clean := filepath.Clean(candidate)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		// #nosec G304 -- candidate paths are derived from operator homeDir and registered workspace roots.
		data, err := os.ReadFile(clean)
		if err != nil {
			continue
		}
		if containsRetiredPreClaimHookDeclaration(string(data)) {
			matches = append(matches, clean)
		}
	}
	slices.Sort(matches)
	return matches
}

func containsRetiredPreClaimHookDeclaration(content string) bool {
	if !strings.Contains(content, upgradeRetiredPreClaimEvent) {
		return false
	}
	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(trimmed, upgradeRetiredPreClaimEvent) {
			return true
		}
	}
	return false
}
