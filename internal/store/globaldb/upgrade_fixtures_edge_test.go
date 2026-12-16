package globaldb

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

const (
	upgradeFixturePre152JournalOnlyProfileID = "01K00000000000000000000003"
	upgradeFixturePre152UserJournalProfileID = "01K00000000000000000000004"
	upgradeFixturePre152LayoutOnlyProfileID  = "01K00000000000000000000005"
)

type upgradeFixtureDirtyPost00152 struct {
	upgradeFixtureHome
	CostRepairSessionID  string
	CostRepairDay        string
	ExpectedRepairedCost float64
	OrphanFKRunID        string
	ScopeMismatchRunID   string
	UserScopeRunID       string
	DanglingRefRunID     string
	MalformedMetaRunID   string
	DanglingLoopRunID    string
}

type upgradeFixturePre00152 struct {
	upgradeFixtureHome
	HomeWorkspaceID      string
	ProjectWorkspaceID   string
	JournalOnlyProfileID string
	UserJournalProfileID string
	LayoutOnlyProfileID  string
	CostRepairSessionID  string
	CostRepairDay        string
	ExpectedRepairedCost float64
	EventSummaryMaxSeq   int64
}

type upgradeFixturePre00190 struct {
	upgradeFixtureHome
	WorkspaceID          string
	LoopRunID            string
	CostRepairSessionID  string
	CostRepairDay        string
	ExpectedRepairedCost float64
	EventSummaryMaxSeq   int64
}

// buildUpgradeFixtureDirtyPost00152 materializes Fixture 2 (schema 00198,
// sourceVersion in 191..198) with a genuine pre-existing FK violation, dangling
// logical references, malformed metadata, scope-mismatched nonzero tokens,
// empty-profile Loop sidecar rows, and pending 00199 usage cost repair.
func buildUpgradeFixtureDirtyPost00152(t *testing.T, homeDir string) upgradeFixtureDirtyPost00152 {
	t.Helper()

	wsAlphaRoot := filepath.Join(homeDir, "projects", "dirty-alpha")
	wsBetaRoot := filepath.Join(homeDir, "projects", "dirty-beta")
	for _, dir := range []string{homeDir, wsAlphaRoot, wsBetaRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create dirty post-00152 fixture dir %q: %v", dir, err)
		}
	}

	costDay := upgradeFixtureCostRepairDay()
	dbPath := filepath.Join(homeDir, GlobalDatabaseName)
	db := openUpgradeFixtureDB(t, dbPath, "00198_schema.sql", 198)
	execUpgradeFixtureSQL(t, db, "dirty_post00152_seed.sql", map[string]string{
		"__WS_DIRTY_ALPHA_ROOT__": wsAlphaRoot,
		"__WS_DIRTY_BETA_ROOT__":  wsBetaRoot,
		"__COST_REPAIR_DAY__":     costDay,
	})

	ctx := globalMigrationTestContext(t)
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		closeUpgradeFixtureDB(t, db)
		t.Fatalf("disable foreign_keys for dirty FK fixture row: %v", err)
	}
	execUpgradeFixtureSQL(t, db, "dirty_post00152_fk_violation.sql", nil)
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		closeUpgradeFixtureDB(t, db)
		t.Fatalf("re-enable foreign_keys after dirty FK fixture row: %v", err)
	}

	telemetryPath := seedUpgradeFixtureTelemetryDB(t, db, dbPath, []upgradeFixtureTelemetryRow{
		{
			Seq:         1,
			ID:          "ev-dirty-1",
			ProfileID:   store.DefaultProfileID,
			SessionID:   "sess-dirty-cost-repair",
			WorkspaceID: "ws-dirty-alpha",
			Type:        "session.created",
			AgentName:   "coder",
			ContentJSON: `{"workspace_id":"ws-dirty-alpha"}`,
			Summary:     "Dirty fixture cost-repair session created",
			Timestamp:   "2026-11-05T12:00:00Z",
			Provider:    "claude",
			Outcome:     "info",
		},
		{
			Seq:         2,
			ID:          "ev-dirty-2",
			ProfileID:   store.DefaultProfileID,
			SessionID:   "sess-dirty-cost-estimated",
			WorkspaceID: "ws-dirty-alpha",
			Type:        "session.created",
			AgentName:   "reviewer",
			ContentJSON: `{"workspace_id":"ws-dirty-alpha"}`,
			Summary:     "Dirty fixture estimated-cost session created",
			Timestamp:   "2026-11-05T12:00:00Z",
			Provider:    "claude",
			Outcome:     "info",
		},
	})
	closeUpgradeFixtureDB(t, db)

	seedCostRepairLedger(t, dbPath, "sess-dirty-cost-repair", "ws-dirty-alpha", "coder", []float64{1.0, 3.0})
	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-dirty-cost-repair",
		"ws-dirty-alpha",
		store.DefaultProfileID,
		"coder",
		"user",
		"stopped",
	)
	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-dirty-cost-estimated",
		"ws-dirty-alpha",
		store.DefaultProfileID,
		"reviewer",
		"user",
		"stopped",
	)

	return upgradeFixtureDirtyPost00152{
		HomeDir:         homeDir,
		DBPath:          dbPath,
		TelemetryDBPath: telemetryPath,
		SourceVersion:   198,
		Workspaces: map[string]string{
			"ws-dirty-alpha": wsAlphaRoot,
			"ws-dirty-beta":  wsBetaRoot,
		},
		Profiles:             []string{store.DefaultProfileID, upgradeFixtureSecondaryProfileID},
		CostRepairSessionID:  "sess-dirty-cost-repair",
		CostRepairDay:        costDay,
		ExpectedRepairedCost: 3.0,
		OrphanFKRunID:        "run-dirty-orphan-fk",
		ScopeMismatchRunID:   "run-dirty-scope-mismatch",
		UserScopeRunID:       "run-dirty-user-scope",
		DanglingRefRunID:     "run-dirty-ok-dangling-refs",
		MalformedMetaRunID:   "run-dirty-bad-meta",
		DanglingLoopRunID:    "run-dirty-dangling-loop",
	}
}

// buildUpgradeFixturePre00152 materializes Fixture 3 (schema 00150, < 152) with
// a home-root workspace registration, sibling workspace and user-* terminal
// journals, clientstate.db layout profiles, in-core event_summaries, and legacy
// Loop/Task/Cost rows crossing 00152 + 00190-00191 + 00199 + 00239.
func buildUpgradeFixturePre00152(t *testing.T, homeDir string) upgradeFixturePre00152 {
	t.Helper()

	wsProjRoot := filepath.Join(homeDir, "projects", "legacy-app")
	for _, dir := range []string{homeDir, wsProjRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create pre-00152 fixture dir %q: %v", dir, err)
		}
	}

	costDay := upgradeFixtureCostRepairDay()
	dbPath := filepath.Join(homeDir, GlobalDatabaseName)
	db := openUpgradeFixtureDB(t, dbPath, "00150_schema.sql", 150)
	execUpgradeFixtureSQL(t, db, "pre00152_seed.sql", map[string]string{
		"__HOME_DIR__":            homeDir,
		"__WS_PROJ_LEGACY_ROOT__": wsProjRoot,
		"__COST_REPAIR_DAY__":     costDay,
	})
	closeUpgradeFixtureDB(t, db)

	seedUpgradeFixtureLegacyJournal(
		t,
		homeDir,
		"ws-home-legacy",
		"rec-legacy-home-journal",
		upgradeFixturePre152JournalOnlyProfileID,
	)
	seedUpgradeFixtureLegacyJournal(
		t,
		homeDir,
		"user-legacy",
		"rec-legacy-user-journal",
		upgradeFixturePre152UserJournalProfileID,
	)

	clientStatePath := seedUpgradeFixtureClientState(t, homeDir, []upgradeFixtureClientStateEntry{
		{
			Partition: "ws-home-legacy",
			Domain:    "window_manager",
			Key:       statekeys.Snapshot(store.DefaultProfileID),
			Value:     buildUpgradeFixtureWindowSnapshot(t, "ws-home-legacy"),
		},
		{
			Partition: "ws-home-legacy",
			Domain:    "window_manager",
			Key:       statekeys.Snapshot(upgradeFixturePre152LayoutOnlyProfileID),
			Value:     buildUpgradeFixtureWindowSnapshot(t, "ws-home-legacy"),
		},
	})

	seedCostRepairLedger(t, dbPath, "sess-legacy-proj", "ws-proj-legacy", "coder", []float64{1.0, 2.5})
	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-legacy-home",
		"ws-home-legacy",
		store.DefaultProfileID,
		"coder",
		"user",
		"stopped",
	)
	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-legacy-proj",
		"ws-proj-legacy",
		store.DefaultProfileID,
		"coder",
		"user",
		"active",
	)

	return upgradeFixturePre00152{
		HomeDir:         homeDir,
		DBPath:          dbPath,
		ClientStatePath: clientStatePath,
		SourceVersion:   150,
		Workspaces: map[string]string{
			"ws-home-legacy": homeDir,
			"ws-proj-legacy": wsProjRoot,
		},
		Profiles: []string{
			store.DefaultProfileID,
			upgradeFixturePre152JournalOnlyProfileID,
			upgradeFixturePre152UserJournalProfileID,
			upgradeFixturePre152LayoutOnlyProfileID,
		},
		HomeWorkspaceID:      "ws-home-legacy",
		ProjectWorkspaceID:   "ws-proj-legacy",
		JournalOnlyProfileID: upgradeFixturePre152JournalOnlyProfileID,
		UserJournalProfileID: upgradeFixturePre152UserJournalProfileID,
		LayoutOnlyProfileID:  upgradeFixturePre152LayoutOnlyProfileID,
		CostRepairSessionID:  "sess-legacy-proj",
		CostRepairDay:        costDay,
		ExpectedRepairedCost: 2.5,
		EventSummaryMaxSeq:   78,
	}
}

func seedUpgradeFixtureLegacyJournal(
	t *testing.T,
	homeDir string,
	workspaceID string,
	recordingID string,
	profileID string,
) {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	journal, err := workspacedb.Open(ctx, workspacedb.Options{
		HomeDir:       homeDir,
		WorkspaceID:   workspaceID,
		WorkspaceRoot: homeDir,
	})
	if err != nil {
		t.Fatalf("open legacy journal %q: %v", workspaceID, err)
	}
	if _, err := journal.DB().ExecContext(
		ctx,
		`INSERT INTO terminal_recordings (
			id, terminal_id, profile_id, digest, path, started_at, bytes, expires_at
		) VALUES (?, 'term-legacy', ?, 'sha256:legacy', '/fixture/recording', 1, 0, 2)`,
		recordingID,
		profileID,
	); err != nil {
		if closeErr := journal.Close(ctx); closeErr != nil {
			t.Logf("close legacy journal %q after insert error: %v", workspaceID, closeErr)
		}
		t.Fatalf("insert terminal_recordings row in %q: %v", workspaceID, err)
	}
	if err := journal.Close(ctx); err != nil {
		t.Fatalf("close legacy journal %q: %v", workspaceID, err)
	}
}

// buildUpgradeFixturePre00190 materializes the pre-00190 fixture (schema 00189,
// < 190) where event_summaries still lives in compozy.db with no telemetry.db
// sibling yet, paired with pending 00199 cost repair and active Loop/Task rows.
func buildUpgradeFixturePre00190(t *testing.T, homeDir string) upgradeFixturePre00190 {
	t.Helper()

	wsRoot := filepath.Join(homeDir, "projects", "pre190-app")
	for _, dir := range []string{homeDir, wsRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create pre-00190 fixture dir %q: %v", dir, err)
		}
	}

	costDay := upgradeFixtureCostRepairDay()
	dbPath := filepath.Join(homeDir, GlobalDatabaseName)
	db := openUpgradeFixtureDB(t, dbPath, "00189_schema.sql", 189)
	execUpgradeFixtureSQL(t, db, "pre00190_seed.sql", map[string]string{
		"__WS_PRE190_ROOT__":  wsRoot,
		"__COST_REPAIR_DAY__": costDay,
	})
	closeUpgradeFixtureDB(t, db)

	seedCostRepairLedger(t, dbPath, "sess-pre190-cost", "ws-pre190", "coder", []float64{1.25, 3.25})
	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-pre190-cost",
		"ws-pre190",
		store.DefaultProfileID,
		"coder",
		"user",
		"stopped",
	)

	return upgradeFixturePre00190{
		HomeDir:       homeDir,
		DBPath:        dbPath,
		SourceVersion: 189,
		Workspaces: map[string]string{
			"ws-pre190": wsRoot,
		},
		Profiles:             []string{store.DefaultProfileID},
		WorkspaceID:          "ws-pre190",
		LoopRunID:            "lr-pre190",
		CostRepairSessionID:  "sess-pre190-cost",
		CostRepairDay:        costDay,
		ExpectedRepairedCost: 3.25,
		EventSummaryMaxSeq:   105,
	}
}

func seedCostRepairLedger(t *testing.T, globalPath, sessionID, workspaceID, agent string, amounts []float64) {
	t.Helper()
	ledgerPath := store.SessionDBFile(filepath.Join(filepath.Dir(globalPath), "sessions", sessionID))
	ledger, err := sessiondb.OpenSessionDB(
		t.Context(),
		store.SessionDBOwner{SessionID: sessionID, WorkspaceID: workspaceID},
		ledgerPath,
	)
	if err != nil {
		t.Fatal(err)
	}
	var previous float64
	for index, amount := range amounts {
		cost := 0.0
		if amount >= previous {
			cost = amount - previous
		}
		previous = amount
		turnID := fmt.Sprintf("cost-turn-%d", index)
		timestamp := time.Date(2026, 7, 15, 12, index, 0, 0, time.UTC)
		usage := acp.TokenUsage{
			TurnID:             turnID,
			CostAmount:         new(cost),
			ReportedCostAmount: new(amount),
			CostCurrency:       new("USD"),
			Timestamp:          timestamp,
		}
		payload, err := transcript.MarshalAgentEvent(
			acp.AgentEvent{Type: acp.EventTypeDone, TurnID: turnID, Usage: &usage},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := ledger.Record(
			t.Context(),
			store.SessionEvent{
				TurnID:    turnID,
				Type:      acp.EventTypeDone,
				AgentName: agent,
				Content:   payload,
				Timestamp: timestamp,
			},
		); err != nil {
			t.Fatal(err)
		}
		if err := ledger.RecordTokenUsage(
			t.Context(),
			store.TokenUsage{
				TurnID:             turnID,
				CostAmount:         new(cost),
				ReportedCostAmount: new(amount),
				CostCurrency:       new("USD"),
				Timestamp:          timestamp,
			},
		); err != nil {
			t.Fatal(err)
		}
	}
	if err := ledger.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}
