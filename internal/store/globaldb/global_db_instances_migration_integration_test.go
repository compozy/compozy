//go:build integration

package globaldb

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
)

// TestInstanceWakeMigration owns upgrade preservation and opt-in safety in the global store.
func TestInstanceWakeMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve same-day reports without guessing their original schedule or day", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		old, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00305_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{
			`INSERT INTO agent_instances (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('old-day','00000000000000000000000000','coder','active','human','','2027-01-01','2027-01-01')`,
			`INSERT INTO agent_instance_reports (id,instance_id,source_key,kind,payload,created_at)
 VALUES ('r1','old-day','occ:a','activity','{"reason":"scheduled_briefing","detail":"First"}','2027-01-01T11:00:00Z'),
 ('r2','old-day','occ:b','activity','{"reason":"scheduled_briefing","detail":"Second"}','2027-01-01T12:00:00Z')`,
		} {
			if _, err := old.ExecContext(ctx, query); err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, old, path), old.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		reports, err := db.InstanceReports().
			ListReports(ctx, agentinstance.ReportQuery{InstanceID: "old-day", Limit: 10})
		if err != nil || len(reports) != 2 || reports[0].ID != "r1" || reports[1].ID != "r2" {
			t.Fatal(reports, err)
		}
		cards, err := db.Instances().ListDayCards(ctx, "old-day", 14)
		if err != nil || len(cards) != 0 {
			t.Fatal(cards, err)
		}
	})
	t.Run("Should preserve inflight wake state when adding the spend brake", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		old, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00179_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`INSERT INTO agent_instances (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
    VALUES ('brake-upgrade','00000000000000000000000000','coder','active','human','','2026-11-02','2026-11-02')`,
			`INSERT INTO agent_instance_wake_state (instance_id,next_wake_at,occurrence_id,failure_streak)
    VALUES ('brake-upgrade','2026-11-03','inflight-check',2)`,
		} {
			if _, err := old.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if err := old.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		var turns, failures int64
		var engaged, next, occurrence string
		if err := db.db.QueryRowContext(ctx, `SELECT unattended_turns,engaged_at,next_wake_at,occurrence_id,failure_streak
   FROM agent_instance_wake_state WHERE instance_id='brake-upgrade'`).
			Scan(
				&turns, &engaged, &next, &occurrence, &failures,
			); err != nil {
			t.Fatal(err)
		}
		if turns != 0 || engaged != "" || next != "2026-11-03" || occurrence != "inflight-check" || failures != 2 {
			t.Fatalf("upgrade state: %d %q %q %q %d", turns, engaged, next, occurrence, failures)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE agent_instance_wake_state SET unattended_turns=17, engaged_at='2026-11-02'
   WHERE instance_id='brake-upgrade'`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO agent_instance_paused_runs VALUES ('brake-upgrade','goal','goal-1','2026-11-02')`,
		); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if err := reopened.db.QueryRowContext(ctx, `SELECT unattended_turns FROM agent_instance_wake_state WHERE instance_id='brake-upgrade'`).
			Scan(&turns); err != nil {
			t.Fatal(err)
		}
		var runID string
		if err := reopened.db.QueryRowContext(ctx, `SELECT run_id FROM agent_instance_paused_runs WHERE instance_id='brake-upgrade'`).
			Scan(&runID); err != nil {
			t.Fatal(err)
		}
		if turns != 17 || runID != "goal-1" {
			t.Fatalf("reopened turns=%d run=%q", turns, runID)
		}
	})

	t.Run("Should preserve legacy events and require opt in only on upgrade", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		old, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00167_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		for _, statement := range []string{
			`INSERT INTO agent_instances (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
    VALUES ('old-instance','00000000000000000000000000','coder','active','human','','2026-11-01','2026-11-01')`,
			`INSERT INTO agent_heartbeat_wake_events (id,workspace_id,agent_name,source,result,reason,created_at,expires_at)
    VALUES ('user-event','','coder','manual','skipped','heartbeat_disabled','2026-11-01','2027-11-01')`,
		} {
			if _, err := old.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if err := old.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		var enabled int
		var next, occurrence string
		if err := db.db.QueryRowContext(ctx, `SELECT i.checks_enabled,w.next_wake_at,w.occurrence_id
   FROM agent_instances i JOIN agent_instance_wake_state w ON w.instance_id=i.id
   WHERE i.id='old-instance'`).Scan(&enabled, &next, &occurrence); err != nil {
			t.Fatal(err)
		}
		if enabled != 0 || next != "" || occurrence != "" {
			t.Fatalf("upgrade enabled=%d next=%q occurrence=%q", enabled, next, occurrence)
		}
		dispatcher := &instanceRecoveryDispatcher{}
		service, err := heartbeat.NewCheckService(
			ctx,
			db.Instances(),
			&instanceCheckEnvironment{},
			dispatcher,
			heartbeat.CheckConfig{
				Enabled:       true,
				Interval:      time.Hour,
				MaxInterval:   24 * time.Hour,
				Retention:     24 * time.Hour,
				Timeout:       time.Minute,
				MaxConcurrent: 2,
				BatchSize:     10,
			},
			func() time.Time { return time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) },
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		if err := service.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		if err := service.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		if dispatcher.calls.Load() != 0 {
			t.Fatal("upgrade dispatched triage without opt in")
		}
		var wakeCount int
		if err := db.db.QueryRowContext(ctx, "SELECT count(*) FROM agent_heartbeat_wake_events").
			Scan(&wakeCount); err != nil {
			t.Fatal(err)
		}
		if wakeCount != 1 {
			t.Fatalf("upgrade created wake events: %d", wakeCount)
		}
		var reason, detail string
		var denied int
		if err := db.db.QueryRowContext(ctx, `SELECT reason,detail,denied_calls FROM agent_heartbeat_wake_events WHERE id='user-event'`).
			Scan(&reason, &detail, &denied); err != nil {
			t.Fatal(err)
		}
		if reason != "heartbeat_disabled" || detail != "" || denied != 0 {
			t.Fatalf("legacy event: %q %q %d", reason, detail, denied)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO agent_heartbeat_wake_events (id,workspace_id,agent_name,source,result,reason,created_at,expires_at)
   VALUES ('timer-event','','coder','timer','quiet','quiet','2026-11-01','2027-11-01')`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE agent_instances SET checks_enabled=1 WHERE id='old-instance'`,
		); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if err := reopened.db.QueryRowContext(ctx, `SELECT checks_enabled FROM agent_instances WHERE id='old-instance'`).
			Scan(&enabled); err != nil {
			t.Fatal(err)
		}
		if enabled != 1 {
			t.Fatal("reopen reset operator opt in")
		}
	})
}

// IT-018. New ownership keys require a deliberate move rule, including keys on local records.
func TestInstanceMoveInventory(t *testing.T) {
	t.Run("Should import a receipt with its attempt or default an older export to attempt one", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		scope := moveScope{args: []any{"agent", store.DefaultProfileID, "coder", "ws", "user", "2026-01-01",
			`["job"]`, `[]`}}
		const fields = `{"job_id":"job","change_key":"one","run_id":"run","tool_id":"comment",
			"target":"issue","state":"confirmed","result_json":"{}","at":"2026-12-31",`
		rows := []jsontext.Value{
			jsontext.Value(fields + `"effect_digest":"old"}`),
			jsontext.Value(fields + `"effect_digest":"new","attempt":3}`),
		}
		for _, table := range portableTables {
			if table.name != "automation_change_effects" {
				continue
			}
			if err := scope.insertRows(ctx, db.db, table, rows); err != nil {
				t.Fatal(err)
			}
			var count int
			err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM automation_change_effects
				WHERE (effect_digest='old' AND attempt=1) OR (effect_digest='new' AND attempt=3)`).Scan(&count)
			if err != nil || count != 2 {
				t.Fatalf("imported receipts=%d err=%v", count, err)
			}
			return
		}
		t.Fatal("move inventory excludes automation receipts")
	})
	t.Run("Should bind discarded webhook deliveries to the local address after the move", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newMoveFixture(t)
		const insert = `INSERT INTO resource_records(kind,id,version,scope_kind,scope_id,owner_kind,owner_id,
 source_kind,source_id,spec_json,created_at,updated_at) VALUES
 ('automation.trigger','incoming',1,'workspace',?1,'daemon','test','daemon','test',
 json_object('profile_id',?2,'workspace_id',?1,'agent_name','coder','target_kind','agent_instance',
 'source','dynamic','event','webhook','webhook_id',?3,'endpoint_slug',?4,'enabled',1),?5,?5)`
		stamp := store.FormatTimestamp(f.now)
		f.exec(t, f.a, insert, f.x.Source.WorkspaceID, f.x.Source.ProfileID, "wbh_original", moveSourceSlug, stamp)
		f.exec(t, f.a, `INSERT INTO automation_discarded_events
 (id,trigger_id,delivery_id,rule_index,title,summary,content_digest,routing_json,payload,at)
 VALUES ('discard','incoming','d1',0,'title','summary','digest',
 '{"Kind":"webhook","EndpointSlug":"source-secret","WebhookID":"wbh_original"}',x'7B7D',?)`, stamp)
		snap := f.freeze(t)
		if err := f.a.CheckMoveDispatch(ctx, "incoming"); !errors.Is(err, agentinstance.ErrInstanceMoving) {
			t.Fatalf("webhook during move = %v", err)
		}
		arrival := f.prepare(t, f.export(t, snap))
		f.x.Generation++
		if err := f.a.Instances().ArchiveMove(ctx, &f.x); err != nil {
			t.Fatal(err)
		}
		if err := f.a.CheckMoveDispatch(ctx, "incoming"); !errors.Is(err, agentinstance.ErrInstanceMoving) {
			t.Fatalf("webhook after move = %v", err)
		}
		f.exec(t, f.b, insert, f.x.Target.WorkspaceID, f.x.Target.ProfileID, "wbh_new", "fresh", stamp)
		if err := f.b.Instances().ActivateMove(ctx, &f.x, arrival, "target-main", "binding", "user", nil); err != nil {
			t.Fatal(err)
		}
		f.want(t, f.b, `SELECT json_extract(routing_json,'$.WorkspaceID')||'/'||
 json_extract(routing_json,'$.EndpointSlug')||'/'||json_extract(routing_json,'$.WebhookID')||'/'||hex(payload)
 FROM automation_discarded_events`, f.x.Target.WorkspaceID+"/fresh/wbh_new/7B7D")
	})

	t.Run("Should classify every table with an agent key", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		rows, err := db.db.QueryContext(t.Context(), `SELECT DISTINCT s.name
			FROM sqlite_schema AS s JOIN pragma_table_info(s.name) AS c
			WHERE s.type='table' AND (c.name IN ('instance_id','agent_name','agent_id','default_agent','runtime_agent')
			OR c.name GLOB '*_instance_id' OR c.name GLOB '*_agent_name' OR c.name GLOB '*_agent_id'
			OR EXISTS (SELECT 1 FROM pragma_foreign_key_list(s.name) f WHERE f."table"='agent_instances'))`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		found := false
		for rows.Next() {
			var table string
			if err := rows.Scan(&table); err != nil {
				t.Fatal(err)
			}
			if table == "agent_instances" {
				found = true
			}
			switch moveInventory[table] {
			case moveCopy, moveBlock, moveStay, moveRebuild:
			default:
				t.Errorf("Missing move rule for %s", table)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !found {
			t.Fatal("The inventory did not find the agent table.")
		}
	})
}

// IT-018. One generation replaces the carry. Receipts still belong to the computer that paid.
func TestInstanceMoveBudget(t *testing.T) {
	t.Run("Should retain day and month usage after a move from a restored source", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		target := openTestGlobalDB(t)
		q := sqlcgen.New(target.db)
		at := time.Date(2027, 1, 5, 12, 0, 0, 0, time.Local)
		const profile = store.DefaultProfileID
		const id = "restored"
		if _, err := target.db.ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES (?,?,?,'active','human','','2027-01-01','2027-01-01')`, id, profile, id); err != nil {
			t.Fatal(err)
		}
		receive := func(generation, tokens int64, usd *big.Rat, unpriced bool) {
			t.Helper()
			total := agentinstance.DailyBudgetUsage{Tokens: tokens, USD: usd, HasUnpricedUsage: unpriced}
			source := moveUsage{Day: store.LocalDay(at), Daily: total, Monthly: total}
			if err := applyMoveUsage(ctx, q, profile, id, generation, &source); err != nil {
				t.Fatal(err)
			}
		}
		// A sends 10. B spends 20 before A restores its older copy.
		receive(2, 10, big.NewRat(10, 1), true)
		if _, err := target.db.ExecContext(ctx, `INSERT INTO token_usage_receipts
 (profile_id,session_id,turn_id,instance_id,day,total_tokens,usd_amount,cost_status,created_at)
 VALUES (?,'main','local',?,?,20,'20','estimated',?)`,
			profile, id, store.LocalDay(at), store.FormatTimestamp(at)); err != nil {
			t.Fatal(err)
		}
		wantUsage := func(tokens int64, usd *big.Rat) {
			t.Helper()
			got, err := readMoveUsage(ctx, q, profile, id, at)
			if err != nil {
				t.Fatal(err)
			}
			for _, period := range []agentinstance.DailyBudgetUsage{got.Daily, got.Monthly} {
				if period.Tokens != tokens || period.USD == nil || period.USD.Cmp(usd) != 0 ||
					!period.HasUnpricedUsage {
					t.Fatalf("agent usage = %+v, want %d tokens, USD %s and unpriced usage", period, tokens, usd)
				}
			}
		}
		receive(4, 10, big.NewRat(10, 1), false)
		wantUsage(30, big.NewRat(30, 1))
		// A newer token total and a newer price can arrive on separate trips.
		receive(5, 35, nil, false)
		wantUsage(35, big.NewRat(30, 1))
		receive(6, 25, big.NewRat(125, 4), false)
		wantUsage(35, big.NewRat(125, 4))
		invalid := moveUsage{Day: store.LocalDay(at), Monthly: agentinstance.DailyBudgetUsage{USD: big.NewRat(-1, 1)}}
		if err := applyMoveUsage(ctx, q, profile, id, 7, &invalid); !errors.Is(err, errDailyBudgetTotalsInvalid) {
			t.Fatalf("invalid source total = %v", err)
		}
	})
	t.Run("Should carry the exact day and month across repeated moves and midnight", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		a, b := openTestGlobalDB(t), openTestGlobalDB(t)
		at := time.Date(2027, 1, 5, 12, 0, 0, 0, time.Local)
		const profile = store.DefaultProfileID
		const id = "travel"
		for _, db := range []*GlobalDB{a, b} {
			if _, err := db.db.ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES (?,?,?,'active','human','','2027-01-01','2027-01-01')`, id, profile, id); err != nil {
				t.Fatal(err)
			}
		}
		charge := func(db *GlobalDB, n int64) {
			t.Helper()
			if _, err := db.db.ExecContext(ctx, `INSERT INTO token_usage_receipts
 (profile_id,session_id,turn_id,instance_id,day,total_tokens,usd_amount,cost_status,created_at)
 VALUES (?,'main',?,?,?, ?,?,'estimated',?)`, profile, fmt.Sprint(n), id, store.LocalDay(at), n, fmt.Sprint(n), store.FormatTimestamp(at)); err != nil {
				t.Fatal(err)
			}
		}
		move := func(from, to *GlobalDB, generation, want, local int64) {
			t.Helper()
			u, err := readMoveUsage(ctx, sqlcgen.New(from.db), profile, id, at)
			if err != nil {
				t.Fatal(err)
			}
			q := sqlcgen.New(to.db)
			for range 2 {
				if err := applyMoveUsage(ctx, q, profile, id, generation, &u); err != nil {
					t.Fatal(err)
				}
			}
			total, err := readMoveUsage(ctx, q, profile, id, at)
			if err != nil {
				t.Fatal(err)
			}
			shared, err := readMonthlyUsage(ctx, q, profile, agentinstance.GlobalBudgetScope, at)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range []agentinstance.DailyBudgetUsage{total.Daily, total.Monthly} {
				if v.Tokens != want || v.USD == nil || v.USD.Cmp(big.NewRat(want, 1)) != 0 {
					t.Fatalf("agent total = %+v, want %d", v, want)
				}
			}
			if shared.Tokens != local ||
				(local > 0 && (shared.USD == nil || shared.USD.Cmp(big.NewRat(local, 1)) != 0)) ||
				(local == 0 && shared.USD != nil && shared.USD.Sign() != 0) {
				t.Fatalf("profile total = %+v, want %d", shared, local)
			}
		}
		charge(a, 4)
		move(a, b, 2, 4, 0)
		charge(b, 2)
		move(b, a, 3, 6, 4)
		charge(a, 1)
		move(a, b, 4, 7, 2)
		next, err := readMoveUsage(ctx, sqlcgen.New(b.db), profile, id, at.AddDate(0, 0, 1))
		if err != nil || next.Daily.Tokens != 0 || next.Monthly.Tokens != 7 {
			t.Fatalf("new day = %+v, error = %v", next, err)
		}
	})
}
