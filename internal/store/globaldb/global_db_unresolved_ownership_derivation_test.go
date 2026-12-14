package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

// TestSessionHasUnresolvedTokenOwnershipDerivesFromAncestry owns the invariant that the
// sweep's budget retention reads the CURRENT ancestry instead of the value frozen on the
// receipt at insert time. A receipt whose parent edge breaks after the receipt was written
// must still be retained, so the sweep never erases spend it cannot attribute.
// Invariant: the retention verdict follows the current ancestry, not the insert-time decision;
// owner: BUG-20260712-budget-unresolved-unreachable; canonical suite: token usage receipts.
func TestSessionHasUnresolvedTokenOwnershipDerivesFromAncestry(t *testing.T) {
	t.Run("Should detect an ancestry that broke after the receipt was written", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(at)
		const leaf = "sess-derive-leaf"
		const parent = "sess-derive-parent"
		// The profile owns an agent instance, so an ancestry without a root edge is unresolved.
		if _, err := db.db.ExecContext(ctx, `INSERT INTO agent_instances (
			id, profile_id, agent_name, workspace_id, state, created_by_kind, created_by_id, created_at, updated_at
		) VALUES ('instance-derive', ?, 'writer', '', 'active', 'human', 'operator', ?, ?)`,
			store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct{ id, parent, kind string }{
			{parent, "", ""},
			{leaf, parent, "spawn"},
		} {
			if _, err := db.db.ExecContext(ctx, `INSERT INTO sessions (
				id, profile_id, scope, agent_name, workspace_id, session_type, state,
				parent_session_id, root_session_id, lineage_kind, created_at, updated_at
			) VALUES (?, ?, 'global', 'writer', '', 'user', 'stopped', ?, ?, ?, ?, ?)`,
				row.id, store.DefaultProfileID, row.parent, parent, row.kind, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		stats := store.TokenStatsUpdate{
			SessionID: leaf, TurnID: "turn-derive", AgentName: "writer",
			TotalTokens: new(int64(13)), CostStatus: "unknown", CostSource: "none", UpdatedAt: at,
		}
		daily := store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID, Day: store.LocalDay(at), AgentName: "writer",
			TotalTokens: stats.TotalTokens, CostStatus: stats.CostStatus, CostSource: stats.CostSource,
			UpdatedAt: at,
		}
		accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily)
		if err != nil || !accepted {
			t.Fatalf("receipt accepted=%v error=%v", accepted, err)
		}
		// The ancestry is intact, so the receipt is attributed and the row is not retained.
		if unresolved, err := db.SessionHasUnresolvedTokenOwnership(ctx, leaf); err != nil || unresolved {
			t.Fatalf("intact ancestry unresolved=%v error=%v, want resolved", unresolved, err)
		}
		// The ancestry breaks after the receipt was written: the parent edge is gone from
		// sessions and from the deleted lineage, so no owner can be resolved anymore.
		if _, err := db.db.ExecContext(ctx, `DROP TRIGGER preserve_deleted_session_budget_lineage`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, parent); err != nil {
			t.Fatal(err)
		}
		if unresolved, err := db.SessionHasUnresolvedTokenOwnership(ctx, leaf); err != nil || !unresolved {
			t.Fatalf("broken ancestry unresolved=%v error=%v, want detected as unresolved", unresolved, err)
		}
		// The persisted flag still records the decision made at insert time; only the
		// derived read changed, so the daily spend guardrail keeps its own signal.
		var persisted int64
		if err := db.db.QueryRowContext(ctx,
			`SELECT ownership_unresolved FROM token_usage_receipts WHERE session_id = ?`, leaf,
		).Scan(&persisted); err != nil {
			t.Fatal(err)
		}
		if persisted != 0 {
			t.Fatalf("persisted ownership_unresolved = %d, want the frozen value untouched", persisted)
		}
	})

	t.Run("Should not retain a session without a receipt", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(at)
		if _, err := db.db.ExecContext(ctx, `INSERT INTO agent_instances (
			id, profile_id, agent_name, workspace_id, state, created_by_kind, created_by_id, created_at, updated_at
		) VALUES ('instance-no-receipt', ?, 'writer', '', 'active', 'human', 'operator', ?, ?)`,
			store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `INSERT INTO sessions (
			id, profile_id, scope, agent_name, workspace_id, session_type, state,
			parent_session_id, root_session_id, lineage_kind, created_at, updated_at
		) VALUES ('sess-no-receipt', ?, 'global', 'writer', '', 'user', 'stopped', 'sess-missing-parent',
			'sess-missing-parent', 'spawn', ?, ?)`,
			store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if unresolved, err := db.SessionHasUnresolvedTokenOwnership(ctx, "sess-no-receipt"); err != nil || unresolved {
			t.Fatalf("session without a receipt unresolved=%v error=%v, want not retained", unresolved, err)
		}
	})

	t.Run("Should keep a receipt attributed to a session whose ancestry resolves", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(at)
		if _, err := db.db.ExecContext(ctx, `INSERT INTO agent_instances (
			id, profile_id, agent_name, workspace_id, state, created_by_kind, created_by_id, created_at, updated_at
		) VALUES ('instance-resolved', ?, 'writer', '', 'active', 'human', 'operator', ?, ?)`,
			store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		const root = "sess-resolved-root"
		if _, err := db.db.ExecContext(ctx, `INSERT INTO sessions (
			id, profile_id, scope, agent_name, workspace_id, session_type, state,
			instance_id, created_at, updated_at
		) VALUES (?, ?, 'global', 'writer', '', 'user', 'stopped', 'instance-resolved', ?, ?)`,
			root, store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		stats := store.TokenStatsUpdate{
			SessionID: root, TurnID: "turn-resolved", AgentName: "writer",
			TotalTokens: new(int64(21)), CostStatus: "unknown", CostSource: "none", UpdatedAt: at,
		}
		daily := store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID, Day: store.LocalDay(at), AgentName: "writer",
			TotalTokens: stats.TotalTokens, CostStatus: stats.CostStatus, CostSource: stats.CostSource,
			UpdatedAt: at,
		}
		accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily)
		if err != nil || !accepted {
			t.Fatalf("receipt accepted=%v error=%v", accepted, err)
		}
		if unresolved, err := db.SessionHasUnresolvedTokenOwnership(ctx, root); err != nil || unresolved {
			t.Fatalf("root session unresolved=%v error=%v, want resolved", unresolved, err)
		}
	})

	t.Run("Should not retain a receipt whose deleted parent edge is preserved", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(at)
		const leaf = "sess-preserved-leaf"
		const parent = "sess-preserved-parent"
		if _, err := db.db.ExecContext(ctx, `INSERT INTO agent_instances (
			id, profile_id, agent_name, workspace_id, state, created_by_kind, created_by_id, created_at, updated_at
		) VALUES ('instance-preserved', ?, 'writer', '', 'active', 'human', 'operator', ?, ?)`,
			store.DefaultProfileID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct{ id, parent, kind string }{
			{parent, "", ""},
			{leaf, parent, "spawn"},
		} {
			if _, err := db.db.ExecContext(ctx, `INSERT INTO sessions (
				id, profile_id, scope, agent_name, workspace_id, session_type, state,
				parent_session_id, root_session_id, lineage_kind, created_at, updated_at
			) VALUES (?, ?, 'global', 'writer', '', 'user', 'stopped', ?, ?, ?, ?, ?)`,
				row.id, store.DefaultProfileID, row.parent, parent, row.kind, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		stats := store.TokenStatsUpdate{
			SessionID: leaf, TurnID: "turn-preserved", AgentName: "writer",
			TotalTokens: new(int64(9)), CostStatus: "unknown", CostSource: "none", UpdatedAt: at,
		}
		daily := store.TokenUsageDailyUpdate{
			ProfileID: store.DefaultProfileID, Day: store.LocalDay(at), AgentName: "writer",
			TotalTokens: stats.TotalTokens, CostStatus: stats.CostStatus, CostSource: stats.CostSource,
			UpdatedAt: at,
		}
		accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily)
		if err != nil || !accepted {
			t.Fatalf("receipt accepted=%v error=%v", accepted, err)
		}
		// The product's own delete preserves the parent edge for a same-profile child,
		// so the ancestry still resolves and the row stays eligible for removal.
		if _, err := db.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, parent); err != nil {
			t.Fatal(err)
		}
		if unresolved, err := db.SessionHasUnresolvedTokenOwnership(ctx, leaf); err != nil || unresolved {
			t.Fatalf("preserved ancestry unresolved=%v error=%v, want resolved", unresolved, err)
		}
	})
}
