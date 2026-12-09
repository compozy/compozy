package globaldb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/clientstate"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/windowmanager"
)

const upgradeFixtureSecondaryProfileID = "01K00000000000000000000002"

type upgradeFixtureHome struct {
	HomeDir         string
	DBPath          string
	TelemetryDBPath string
	ClientStatePath string
	ConfigPath      string
	SourceVersion   int64
	Workspaces      map[string]string
	Profiles        []string
}

// upgradeFixtureGoalBindingWitness mirrors the pre-upgrade Goal binding retry
// witness JSON shape (including the frozen expected_task_run_id field name) so
// fixture generation stays decoupled from the retired task package and later
// Go field renames.
type upgradeFixtureGoalBindingWitness struct {
	WorkspaceID                    string `json:"workspace_id"`
	LoopRunID                      string `json:"loop_run_id"`
	Handle                         string `json:"handle"`
	CheckpointGeneration           int    `json:"checkpoint_generation"`
	CheckpointNodeID               string `json:"checkpoint_node_id"`
	CheckpointItemIndex            int    `json:"checkpoint_item_index"`
	ExpectedControlEpoch           int64  `json:"expected_control_epoch"`
	ExpectedCheckpointPhase        string `json:"expected_checkpoint_phase"`
	ExpectedTaskRunID              string `json:"expected_task_run_id"`
	ExpectedQueueEntryID           string `json:"expected_queue_entry_id"`
	ExpectedPromptID               string `json:"expected_prompt_id"`
	ExpectedCheckpointBindingEpoch int64  `json:"expected_checkpoint_binding_epoch"`
	ExpectedCheckpointSessionID    string `json:"expected_checkpoint_session_id"`
	ExpectedCheckpointHandle       string `json:"expected_checkpoint_handle"`
	ExpectedPromptAttempt          int    `json:"expected_prompt_attempt"`
	ExpectedBindingEpoch           int64  `json:"expected_binding_epoch"`
	ExpectedBindingAttemptID       string `json:"expected_binding_attempt_id"`
	ExpectedBindingSessionID       string `json:"expected_binding_session_id"`
	ExpectedBindingProfileRef      string `json:"expected_binding_profile_ref"`
	ExpectedBindingPolicyDigest    string `json:"expected_binding_policy_digest"`
	ExpectedBindingCreationDigest  string `json:"expected_binding_creation_digest"`
	FailureCode                    string `json:"failure_code"`
	PrepareSuccessor               bool   `json:"prepare_successor"`
	SuccessorBindingEpoch          int64  `json:"successor_binding_epoch"`
	SuccessorBindingAttemptID      string `json:"successor_binding_attempt_id"`
	SuccessorSessionID             string `json:"successor_session_id"`
	CreationProfileRef             string `json:"creation_profile_ref"`
	PolicySpecDigest               string `json:"policy_spec_digest"`
	SuccessorCreationDigest        string `json:"successor_creation_digest"`
}

func (w *upgradeFixtureGoalBindingWitness) Digest() (string, error) {
	payload, err := json.Marshal(w)
	if err != nil {
		return "", fmt.Errorf("encode fixture Goal binding witness: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(payload)), nil
}

type upgradeFixtureTelemetryRow struct {
	Seq         int64
	ID          string
	ProfileID   string
	SessionID   string
	WorkspaceID string
	Type        string
	AgentName   string
	ContentJSON string
	TaskID      string
	RunID       string
	Summary     string
	Timestamp   string
	Provider    string
	Outcome     string
}

type upgradeFixtureClientStateEntry struct {
	Partition string
	Domain    string
	Key       string
	Value     []byte
}

type upgradeFixtureClientStateResolver struct{}

func (upgradeFixtureClientStateResolver) ResolveWorkspace(
	_ context.Context,
	ws clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	return clientstate.WorkspaceGeneration("fixture-" + string(ws)), nil
}

func (upgradeFixtureClientStateResolver) ResolveWorkspaceForPurge(
	_ context.Context,
	ws clientstate.WorkspaceID,
) (clientstate.WorkspaceGeneration, error) {
	return clientstate.WorkspaceGeneration("fixture-" + string(ws)), nil
}

func upgradeFixtureCostRepairDay() string {
	return store.LocalDay(time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC))
}

func openUpgradeFixtureDB(
	t *testing.T,
	dbPath string,
	targetMigration string,
	targetVersion int64,
) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatalf("create fixture database directory %q: %v", filepath.Dir(dbPath), err)
	}
	var (
		db  *sql.DB
		err error
	)
	if len(testGlobalDBMigrationTemplatePaths) > 0 {
		db, err = openGlobalMigrationPrefixDatabase(t, dbPath, globalMigrationPrefixThrough(t, targetMigration))
	} else {
		db, err = store.OpenSQLiteDatabase(
			globalMigrationTestContext(t),
			dbPath,
			func(ctx context.Context, target *sql.DB) error {
				stepper, stepErr := store.NewMigrationStepper(ctx, target, MigrationStream())
				if stepErr != nil {
					return stepErr
				}
				_, stepErr = stepper.UpTo(ctx, targetVersion)
				return stepErr
			},
		)
	}
	if err != nil {
		t.Fatalf("open fixture database at %s: %v", targetMigration, err)
	}
	if _, err := db.ExecContext(globalMigrationTestContext(t), "PRAGMA foreign_keys = ON"); err != nil {
		closeUpgradeFixtureDB(t, db)
		t.Fatalf("enable foreign_keys on fixture database %q: %v", dbPath, err)
	}
	return db
}

func openUpgradeFixtureRawSQLite(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqliteDriverName, sqliteDSN(dbPath))
	if err != nil {
		t.Fatalf("open raw SQLite database %q: %v", dbPath, err)
	}
	return db
}

func closeUpgradeFixtureDB(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatalf("close fixture database: %v", err)
	}
}

func loadUpgradeFixtureAsset(t *testing.T, name string) []byte {
	t.Helper()
	assetPath := filepath.Join("testdata", "upgrade_fixtures", name)
	data, err := os.ReadFile(assetPath)
	if err != nil {
		t.Fatalf("read upgrade fixture asset %q: %v", assetPath, err)
	}
	return data
}

func writeUpgradeFixtureFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create fixture directory for %q: %v", path, err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatalf("write fixture file %q: %v", path, err)
	}
}

func execUpgradeFixtureSQL(t *testing.T, db *sql.DB, assetName string, replacements map[string]string) {
	t.Helper()
	sqlText := string(loadUpgradeFixtureAsset(t, assetName))
	for placeholder, value := range replacements {
		escaped := strings.ReplaceAll(value, "'", "''")
		sqlText = strings.ReplaceAll(sqlText, placeholder, escaped)
	}
	if leftover := findUnreplacedFixturePlaceholder(sqlText); leftover != "" {
		t.Fatalf("unreplaced placeholder %q in fixture SQL %q", leftover, assetName)
	}
	if _, err := db.ExecContext(globalMigrationTestContext(t), sqlText); err != nil {
		t.Fatalf("exec fixture SQL %q: %v", assetName, err)
	}
}

func findUnreplacedFixturePlaceholder(content string) string {
	for rest := content; ; {
		_, after, ok := strings.Cut(rest, "__")
		if !ok {
			return ""
		}
		token, _, ok := strings.Cut(after, "__")
		if !ok {
			return ""
		}
		if token != "" && isUpperPlaceholderToken(token) {
			return "__" + token + "__"
		}
		rest = after
	}
}

func isUpperPlaceholderToken(token string) bool {
	hasLetter := false
	for index := range len(token) {
		ch := token[index]
		switch {
		case ch >= 'A' && ch <= 'Z':
			hasLetter = true
		case ch >= '0' && ch <= '9', ch == '_':
		default:
			return false
		}
	}
	return hasLetter
}

func canonicalUpgradeFixtureLoopSnapshot(t *testing.T, assetName string) (string, string, int) {
	t.Helper()
	rawBytes := loadUpgradeFixtureAsset(t, assetName)
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, rawBytes); err != nil {
		t.Fatalf("compact loop snapshot fixture %q: %v", assetName, err)
	}
	raw := compacted.Bytes()
	sum := sha256.Sum256(raw)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if _, err := looppkg.LoadExecutedDefinitionSnapshot(json.RawMessage(raw), digest); err != nil {
		t.Fatalf("validate loop snapshot fixture %q: %v", assetName, err)
	}
	return string(raw), digest, len(raw)
}

func buildUpgradeFixtureWindowSnapshot(t *testing.T, workspaceID string) []byte {
	t.Helper()
	rendered := strings.ReplaceAll(
		string(loadUpgradeFixtureAsset(t, "stable_v084_window_snapshot_v6.json")),
		"__WORKSPACE_ID__",
		workspaceID,
	)
	var snapshot windowmanager.Snapshot
	if err := json.Unmarshal([]byte(rendered), &snapshot); err != nil {
		t.Fatalf("decode window snapshot fixture for %q: %v", workspaceID, err)
	}
	if err := windowmanager.ValidateSnapshot(snapshot); err != nil {
		t.Fatalf("validate window snapshot fixture for %q: %v", workspaceID, err)
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, []byte(rendered)); err != nil {
		t.Fatalf("compact window snapshot fixture for %q: %v", workspaceID, err)
	}
	return compacted.Bytes()
}

func seedUpgradeFixtureTelemetryDB(
	t *testing.T,
	globalDB *sql.DB,
	globalDBPath string,
	rows []upgradeFixtureTelemetryRow,
) string {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	telemetryPath := telemetrydb.Path(globalDBPath)
	telemetry, err := telemetrydb.Open(ctx, telemetryPath)
	if err != nil {
		t.Fatalf("open fixture telemetry database %q: %v", telemetryPath, err)
	}
	if err := bindTelemetryDestination(ctx, globalDB, telemetry.DB()); err != nil {
		if closeErr := telemetry.Close(ctx); closeErr != nil {
			t.Logf("close fixture telemetry database after bind error: %v", closeErr)
		}
		t.Fatalf("bind fixture telemetry database %q: %v", telemetryPath, err)
	}
	const insertSQL = `
		INSERT INTO event_summaries (
			seq, id, profile_id, session_id, workspace_id, type, agent_name,
			content_json, task_id, run_id, summary, timestamp, provider, outcome
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	for _, row := range rows {
		if _, err := telemetry.DB().ExecContext(
			ctx,
			insertSQL,
			row.Seq,
			row.ID,
			row.ProfileID,
			row.SessionID,
			row.WorkspaceID,
			row.Type,
			row.AgentName,
			row.ContentJSON,
			row.TaskID,
			row.RunID,
			row.Summary,
			row.Timestamp,
			row.Provider,
			row.Outcome,
		); err != nil {
			if closeErr := telemetry.Close(ctx); closeErr != nil {
				t.Logf("close fixture telemetry database after insert error: %v", closeErr)
			}
			t.Fatalf("insert fixture telemetry event %q: %v", row.ID, err)
		}
	}
	if err := telemetry.Close(ctx); err != nil {
		t.Fatalf("close fixture telemetry database %q: %v", telemetryPath, err)
	}
	return telemetryPath
}

func seedUpgradeFixtureClientState(
	t *testing.T,
	homeDir string,
	entries []upgradeFixtureClientStateEntry,
) string {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	dbPath := clientstate.DatabasePath(homeDir)
	engine, err := clientstate.Open(
		ctx,
		dbPath,
		upgradeFixtureClientStateResolver{},
		clientstate.DefaultLimits(),
	)
	if err != nil {
		t.Fatalf("open fixture clientstate %q: %v", dbPath, err)
	}
	for _, entry := range entries {
		if _, err := engine.Apply(
			ctx,
			clientstate.WorkspaceID(entry.Partition),
			entry.Domain,
			[]clientstate.Op{{
				Kind:  clientstate.OpPut,
				Key:   entry.Key,
				Value: entry.Value,
			}},
			clientstate.ApplyOptions{Origin: "upgrade-fixture"},
		); err != nil {
			if closeErr := engine.Close(); closeErr != nil {
				t.Logf("close fixture clientstate after apply error: %v", closeErr)
			}
			t.Fatalf("seed clientstate %s/%s/%s: %v", entry.Partition, entry.Domain, entry.Key, err)
		}
	}
	if err := engine.Close(); err != nil {
		t.Fatalf("close fixture clientstate %q: %v", dbPath, err)
	}
	return dbPath
}

func writeUpgradeFixtureSessionMeta(
	t *testing.T,
	homeDir string,
	sessionID string,
	workspaceID string,
	profileID string,
	agentName string,
	sessionType string,
	state string,
) {
	t.Helper()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	meta := &store.SessionMeta{
		ID:                       sessionID,
		AgentName:                agentName,
		Provider:                 "claude",
		RuntimeStatus:            store.SessionRuntimeUnbound,
		ProfileID:                profileID,
		WorkspaceID:              workspaceID,
		SessionType:              sessionType,
		State:                    state,
		EffectiveWorkspaceAccess: "unrestricted",
		CreatedAt:                now,
		UpdatedAt:                now,
	}
	metaPath := store.SessionMetaFile(filepath.Join(homeDir, "sessions", sessionID))
	if err := store.WriteSessionMeta(metaPath, meta); err != nil {
		t.Fatalf("write fixture session meta %q: %v", metaPath, err)
	}
}

func seedUpgradeFixtureHistoricalHookRun(
	t *testing.T,
	homeDir string,
	sessionID string,
	workspaceID string,
	hookName string,
	eventName string,
) {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	ledgerPath := store.SessionDBFile(filepath.Join(homeDir, "sessions", sessionID))
	ledger, err := sessiondb.OpenSessionDB(
		ctx,
		store.SessionDBOwner{SessionID: sessionID, WorkspaceID: workspaceID},
		ledgerPath,
	)
	if err != nil {
		t.Fatalf("open fixture session ledger %q: %v", ledgerPath, err)
	}
	if err := ledger.Close(ctx); err != nil {
		t.Fatalf("close fixture session ledger %q: %v", ledgerPath, err)
	}
	rawDB := openUpgradeFixtureRawSQLite(t, ledgerPath)
	defer closeUpgradeFixtureDB(t, rawDB)
	if _, err := rawDB.ExecContext(
		ctx,
		`INSERT INTO hook_runs (
			id, hook_name, event, source, mode, duration_ns, outcome,
			dispatch_depth, patch_applied, error, required, recorded_at
		) VALUES (?, ?, ?, 'config', 'sync', 1200000, 'applied', 0, NULL, NULL, 0, '2026-12-08T08:16:00Z')`,
		"hr-"+sessionID+"-"+hookName,
		hookName,
		eventName,
	); err != nil {
		t.Fatalf("insert historical hook_runs row %q in %q: %v", eventName, ledgerPath, err)
	}
}

func assertUpgradeFixtureSchemaCurrent(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := store.RequireCurrent(globalMigrationTestContext(t), db, MigrationStream()); err != nil {
		t.Fatalf("upgraded fixture is not at the embedded schema head: %v", err)
	}
}

func queryUpgradeFixtureSchemaVersion(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var version int64
	if err := db.QueryRowContext(
		globalMigrationTestContext(t),
		"SELECT MAX(version_id) FROM "+globalMigrationVersionTable+" WHERE is_applied = 1",
	).Scan(&version); err != nil {
		t.Fatalf("read fixture schema version: %v", err)
	}
	return version
}

func queryUpgradeFixtureCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRowContext(globalMigrationTestContext(t), query, args...).Scan(&count); err != nil {
		t.Fatalf("query fixture count %q: %v", query, err)
	}
	return count
}

func assertUpgradeFixtureIntegrity(t *testing.T, db *sql.DB) {
	t.Helper()
	var integrity string
	if err := db.QueryRowContext(globalMigrationTestContext(t), "PRAGMA integrity_check").Scan(&integrity); err != nil {
		t.Fatalf("run PRAGMA integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("PRAGMA integrity_check = %q, want ok", integrity)
	}
}
