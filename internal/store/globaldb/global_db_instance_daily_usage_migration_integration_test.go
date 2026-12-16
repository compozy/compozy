//go:build integration

package globaldb

import (
	"context"
	"errors"
	"math/big"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

func TestDailyBudgetProjectionUpgradeSeedsOlderReceiptsExactlyOnce(t *testing.T) {
	t.Parallel()
	t.Run("Should seed prior receipts and preserve the exact projection across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
		stamp := store.FormatTimestamp(at)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00215_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		prefixClosed := false
		t.Cleanup(func() {
			if !prefixClosed {
				if err := prefix.Close(); err != nil {
					t.Errorf("close migration prefix: %v", err)
				}
			}
		})
		if _, err := prefix.ExecContext(ctx, `INSERT INTO agent_instances (
			id, profile_id, agent_name, workspace_id, state, created_by_kind, created_by_id, created_at, updated_at
		) VALUES ('budget-projection-upgrade', ?, 'writer', '', 'active', 'human', 'operator', ?, ?)`,
			store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if _, err := prefix.ExecContext(ctx, `INSERT INTO sessions (
			id, profile_id, scope, agent_name, workspace_id, session_type, state, instance_id, created_at, updated_at
		) VALUES ('budget-upgrade-session', ?, 'global', 'writer', '', 'user', 'running',
			'budget-projection-upgrade', ?, ?)`, store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if _, err := prefix.ExecContext(ctx, `INSERT INTO token_usage_receipts (
			profile_id, session_id, turn_id, instance_id, day, total_tokens, usd_amount, cost_status, created_at
		) VALUES (?, 'budget-upgrade-session', 'old-turn', 'budget-projection-upgrade', ?, 10, '0.1', 'estimated', ?)`,
			store.DefaultProfileID, store.LocalDay(at), stamp); err != nil {
			t.Fatal(err)
		}
		telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		bindErr := bindTelemetryDestination(ctx, prefix, telemetry.DB())
		if err := errors.Join(bindErr, telemetry.Close(ctx)); err != nil {
			t.Fatal(err)
		}
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		prefixClosed = true
		open := func() (*GlobalDB, func()) {
			t.Helper()
			db, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			closed := false
			closeDB := func() {
				if !closed {
					closed = true
					if err := db.Close(context.Background()); err != nil {
						t.Errorf("close upgraded budget DB: %v", err)
					}
				}
			}
			t.Cleanup(closeDB)
			return db, closeDB
		}
		db, closeDB := open()
		ctx = globalMigrationTestContext(t)
		stats := store.TokenStatsUpdate{
			SessionID: "budget-upgrade-session", TurnID: "new-turn", AgentName: "writer", TotalTokens: new(int64(20)),
			CostStatus: "estimated", CostSource: "builtin", CostAmount: new(0.2), CostCurrency: new("USD"),
			Turns: 1, UpdatedAt: at,
		}
		daily := store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID, Day: store.LocalDay(at), AgentName: stats.AgentName,
			TotalTokens: stats.TotalTokens, CostStatus: stats.CostStatus, CostSource: stats.CostSource,
			CostAmount: stats.CostAmount, CostCurrency: stats.CostCurrency, Turns: 1, UpdatedAt: at,
		}
		for _, wantAccepted := range []bool{true, false} {
			accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily)
			if err != nil || accepted != wantAccepted {
				t.Fatalf("post-upgrade receipt accepted=%t err=%v, want accepted=%t", accepted, err, wantAccepted)
			}
		}
		closeDB()
		db, closeDB = open()
		defer closeDB()
		usage, err := db.Instances().ReadDailyBudgetUsage(ctx, "budget-projection-upgrade", at)
		if err != nil || usage.Tokens != 30 || usage.USD == nil || usage.USD.Cmp(big.NewRat(3, 10)) != 0 ||
			usage.HasUnpricedUsage {
			t.Fatalf("reopened projected budget usage=%+v err=%v, want 30 tokens and exact USD 0.30", usage, err)
		}
		var tokens int64
		var usd string
		if err := db.db.QueryRowContext(ctx, `SELECT total_tokens, usd_total
			FROM agent_instance_daily_budget_usage WHERE instance_id='budget-projection-upgrade'
			AND profile_id=? AND day=?`, store.DefaultProfileID, store.LocalDay(at)).Scan(&tokens, &usd); err != nil {
			t.Fatal(err)
		}
		if tokens != 30 || usd != "3/10" {
			t.Fatalf("persisted projection tokens=%d USD=%s, want 30 tokens and 3/10 USD", tokens, usd)
		}
		assertGlobalMigrationIntegrity(ctx, t, db.db)
	})
}
