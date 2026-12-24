package swarm

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extensionassets"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/pressly/goose/v3"
)

func closeStore(t *testing.T, db *swarmStore) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// reopenStore closes the store and opens the same file again.
func reopenStore(t *testing.T, db *swarmStore, dir string) *swarmStore {
	t.Helper()
	closeStore(t, db)
	reopened, err := openStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	return reopened
}

func TestStoreMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should serialize one workspace's open independently of other workspaces", testStoreOpenScopes)
	t.Run("Should retain shared assets and only expire completed swarms after the grace period", testFinishedRetention)
	t.Run("Should signal a failed integrity check and stop members without a write", testReadOnlyStore)
	t.Run("Should preserve legacy messages and cursors during the messaging upgrade", testMessageStoreUpgrade)
	t.Run("Should count a reported task as finished after the result upgrade [IT-005]", testResultUpgrade)
	t.Run("Should migrate, reopen without loss and refuse an ahead schema without writing", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		open := func() *swarmStore {
			db, err := openStore(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			return db
		}
		db := open()
		if number(t, db, "SELECT MAX(version_id) FROM schema_version") != schemaHead {
			t.Fatal("wrong schema head")
		}
		applySQL(t, db, "INSERT INTO settings VALUES ('test','row')")
		closeStore(t, db)
		db = open()
		if number(t, db, "SELECT COUNT(*) FROM settings WHERE key='test' AND value='row'") != 1 {
			t.Fatal("lost settings")
		}
		applySQL(t, db, "INSERT INTO schema_version (version_id,is_applied) VALUES (?,1)", schemaHead+1)
		closeStore(t, db)
		path := filepath.Join(dir, databaseName)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if db, err := openStore(t.Context(), dir); !errors.Is(err, errSchemaAhead) {
			if db != nil {
				closeStore(t, db)
			}
			t.Fatalf("ahead open = %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("ahead open modified the database, read error = %v", err)
		}
	})
	t.Run("Should separate workspace and profile defaults and snapshot them on start", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		before := startTestSwarm(t, p, c)
		operator := c
		operator.caller.Kind = "human"
		_, err := configure(t.Context(), operator, settingsInput{Set: &settingsUpdate{LiveMembers: new(3)}})
		if err != nil {
			t.Fatal(err)
		}
		replayed := startTestSwarm(t, p, c)
		if before.Limits.LiveMembers != 8 || replayed.Limits.LiveMembers != 8 {
			t.Fatal("new defaults changed the active swarm")
		}
		paths := config.HomePaths{ExtensionDataRoot: t.TempDir()}
		for _, profile := range []string{"00000000000000000000000000", "00000000000000000000000001"} {
			s := stores{paths: paths, profile: profile, opened: map[string]*swarmStore{}}
			for _, ws := range []string{"a", "b"} {
				db, err := s.open(t.Context(), ws)
				if err != nil {
					t.Fatal(err)
				}
				if number(t, db, "SELECT COUNT(*) FROM settings") != 0 {
					t.Fatal("settings crossed scope")
				}
				applySQL(t, db, "INSERT INTO settings VALUES ('test','row')")
			}
			if err := s.close(); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func testFinishedRetention(t *testing.T) {
	t.Parallel()
	p, c, host := newTestSwarm(t)
	old := startTestSwarm(t, p, c).SwarmID
	c.workspaceRoot = t.TempDir()
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "shared.png"), 20, 20)
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "old-only.png"), 40, 40)
	assets := newCaptureTestHost(t, &c, host)
	requirePost(t, c, postInput{Text: "Old evidence", RequestID: "old-capture",
		Captures: []captureInput{{Path: "shared.png"}, {Path: "old-only.png"}}})
	var oldOnly, shared string
	if err := c.db.QueryRowContext(t.Context(), `SELECT asset_id FROM captures WHERE swarm_id = ? ORDER BY rowid DESC LIMIT 1`, old).
		Scan(&oldOnly); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	expired := now.AddDate(0, 0, -60).Format(time.RFC3339Nano)
	applySQL(t, c.db, "UPDATE swarms SET state = 'finished', finished_at = ? WHERE id = ?", expired, old)
	active, err := p.start(t.Context(), c, startInput{RequestID: "new-retention", Objective: "Retained objective"})
	if err != nil {
		t.Fatal(err)
	}
	requirePost(
		t,
		c,
		postInput{
			Text:      "Current evidence",
			RequestID: "shared-capture",
			Captures:  []captureInput{{Path: "shared.png"}},
		},
	)
	if err := c.db.QueryRowContext(t.Context(), "SELECT asset_id FROM captures WHERE swarm_id = ?", active.SwarmID).
		Scan(&shared); err != nil {
		t.Fatal(err)
	}
	applySQL(t, c.db, "UPDATE swarm_retention_state SET started_at = ?", expired)
	if err := sweepFinishedSwarms(
		t.Context(),
		c.db,
		now,
	); err != nil ||
		number(t, c.db, "SELECT COUNT(*) FROM swarms") != 2 {
		t.Fatalf("disabled retention removed saved history: %v", err)
	}
	operator := c
	operator.caller.Kind = callerHuman
	if _, err := configure(
		t.Context(),
		operator,
		settingsInput{Set: &settingsUpdate{FinishedRetentionDays: new(30)}},
	); err != nil {
		t.Fatal(err)
	}
	applySQL(t, c.db, "UPDATE swarm_retention_state SET started_at = ?", now.Format(time.RFC3339Nano))
	if err := sweepFinishedSwarms(
		t.Context(),
		c.db,
		now,
	); err != nil ||
		number(t, c.db, "SELECT COUNT(*) FROM swarms") != 2 {
		t.Fatalf("retention expired migrated history during its grace period: %v", err)
	}
	// Expiry may be revoked after candidate discovery, while cleanup waits
	// for the capture lock. Revalidate the policy in the delete transaction.
	applySQL(
		t,
		c.db,
		"UPDATE swarm_retention_state SET started_at = ?",
		now.AddDate(0, 0, -366).Format(time.RFC3339Nano),
	)
	for _, days := range []int{365, 0} {
		cutoff := now.AddDate(0, 0, -30)
		ids, err := expiredSwarmIDs(t.Context(), c.db, cutoff)
		if err != nil || len(ids) != 1 || ids[0] != old {
			t.Fatalf("expected an expiry candidate before changing the policy: %v, %v", ids, err)
		}
		if _, err := configure(t.Context(), operator, settingsInput{
			Set: &settingsUpdate{FinishedRetentionDays: &days},
		}); err != nil {
			t.Fatal(err)
		}
		if err := removeFinishedSwarm(t.Context(), c.db, old, now); err != nil ||
			number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE id = ?", old) != 1 {
			t.Fatalf("stale expiry decision deleted history with policy %d: %v", days, err)
		}
	}
	if _, err := configure(t.Context(), operator, settingsInput{
		Set: &settingsUpdate{FinishedRetentionDays: new(30)},
	}); err != nil {
		t.Fatal(err)
	}
	applySQL(t, c.db, "UPDATE swarm_retention_state SET started_at = ?", expired)
	if err := sweepFinishedSwarms(t.Context(), c.db, now); err != nil {
		t.Fatal(err)
	}
	if number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE state = 'open'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE swarm_id = ?", old) != 0 {
		t.Fatal("retention preserved the expired history or discarded the active swarm")
	}
	if _, _, err := assets.scope.Read(oldOnly); !errors.Is(err, extensionassets.ErrNotFound) {
		t.Fatalf("expired asset read = %v", err)
	}
	if _, _, err := assets.scope.Read(shared); err != nil {
		t.Fatalf("shared asset read = %v", err)
	}
}

func testReadOnlyStore(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	applySQL(t, c.db, "PRAGMA foreign_keys = OFF")
	applySQL(t, c.db, "INSERT INTO groups (swarm_id, name, title, position) VALUES ('missing-swarm', 'api', 'API', 0)")
	applySQL(t, c.db, "PRAGMA foreign_keys = ON")
	db, err := openStore(t.Context(), c.db.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStore(t, db) })
	c.db = db
	got, err := status(t.Context(), c, statusInput{})
	if err != nil || !got.ReadOnly || got.SwarmID != id {
		t.Fatalf("read-only status = %+v, %v", got, err)
	}
	listed, err := list(t.Context(), c, listInput{})
	if err != nil || !listed.ReadOnly || len(listed.Swarms) != 1 || !listed.Swarms[0].ReadOnly {
		t.Fatalf("read-only list = %+v, %v", listed, err)
	}
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	member := snapshot(id, "sess-api", roleMember, "api", activityWorking)
	member.CreatedByExtension = true
	setReconcileCatalog(t, host, lead, member)
	stopped, err := stop(t.Context(), c, controlInput{})
	if err != nil || !stopped.ReadOnly || !slices.Equal(stopped.Stopped, []string{"api"}) ||
		!slices.Equal(host.retired, []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop}) {
		t.Fatalf("read-only stop = %+v, %v, host = %v", stopped, err, host.retired)
	}
	if number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE state = 'open'") != 1 {
		t.Fatal("emergency stop changed the store")
	}
}

func testStoreOpenScopes(t *testing.T) {
	t.Parallel()
	s := stores{paths: config.HomePaths{ExtensionDataRoot: t.TempDir()}, profile: "00000000000000000000000000"}
	t.Cleanup(func() {
		if err := s.close(); err != nil {
			t.Error(err)
		}
	})
	unlock, err := s.opening.lock(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.open(t.Context(), "b")
		done <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case err = <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	unlock()
	if err != nil {
		t.Fatalf("unrelated workspace open = %v", err)
	}
	first, err := s.open(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.open(ctx, "a")
	if err != nil || again != first {
		t.Fatalf("cached workspace handle differs: %v", err)
	}
}

func testMessageStoreUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, err := openSQLite(filepath.Join(dir, databaseName), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	old := &swarmStore{DB: db}
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrator, err := goose.NewProvider(goose.DialectSQLite3, db, files, goose.WithTableName("schema_version"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.UpTo(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	applySQL(t, old, `INSERT INTO swarms (id,workspace_id,lead_session_id,objective,title,state,
		request_id,limit_live_members,helpers_enabled,stall_minutes)
		VALUES ('old','workspace','sess-lead','Objective','Swarm','open','start',8,1,5)`)
	applySQL(t, old, `INSERT INTO members(swarm_id,name,kind,state,session_id,read_seq)
		VALUES ('old','lead','lead','live','sess-lead',1)`)
	applySQL(t, old, `INSERT INTO messages(swarm_id,seq,author_name,author_kind,kind,text)
		VALUES ('old',1,'system','system','system','Swarm started.')`)
	if _, err := migrator.UpTo(t.Context(), 15); err != nil {
		t.Fatal(err)
	}
	applySQL(t, old, `INSERT INTO provider_notice_batches (swarm_id, first_id, message, last_attempt_ms, sent)
		VALUES ('old', 1, 'Admitted', 1, 1), ('old', 2, 'Retry', 2, 0)`)
	if _, err := migrator.UpTo(t.Context(), 16); err != nil {
		t.Fatal(err)
	}
	applySQL(t, old, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, end_reason)
		VALUES ('old', 'lead', 'before', 'error')`)
	closeStore(t, old)
	upgraded, err := openStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	})
	if number(t, upgraded, `SELECT COUNT(*) FROM turn_spans WHERE swarm_id = 'old'
		AND member_name = 'lead' AND turn_id = 'before' AND end_reason = 'error' AND rate_limit IS NULL
		AND provider IS NULL AND model IS NULL AND total_tokens IS NULL`) != 1 {
		t.Fatal("upgrade changed a prior turn or inferred its rate limit, model or tokens")
	}
	if number(t, upgraded, `SELECT COUNT(*) FROM provider_notice_batches WHERE swarm_id = 'old'
		AND queue_entry_id IS NULL AND ((first_id = 1 AND message = 'Admitted' AND sent = 1)
			OR (first_id = 2 AND message = 'Retry' AND sent = 0))`) != 2 {
		t.Fatal("upgrade changed notice identities or inferred an unknown queue receipt")
	}
	a := actor{role: roleLead, name: roleLead, swarmID: "old"}
	page, err := readFeed(t.Context(), upgraded, a, readInput{Seq: new(1)}, false)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "Swarm started." || *page.ReadSeq != 1 {
		t.Fatalf("upgraded feed = %#v, %v", page, err)
	}
	if number(t, upgraded, `SELECT COUNT(*) FROM members WHERE name = 'lead' AND retire_step = 0
		AND retire_reason IS NULL AND finish_member = 0`) != 1 {
		t.Fatal("legacy roster row acquired a retirement journal")
	}
	if number(t, upgraded, `SELECT COUNT(*) FROM members WHERE name = 'lead' AND usage_baseline_tokens = 0
		AND usage_baseline_cost IS NULL AND usage_baseline_currency = ''`) != 1 {
		t.Fatal("legacy roster row lost its zero usage baseline")
	}
}

func testResultUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, err := openSQLite(filepath.Join(dir, databaseName), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	old := &swarmStore{DB: db}
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrator, err := goose.NewProvider(goose.DialectSQLite3, db, files, goose.WithTableName("schema_version"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.UpTo(t.Context(), 17); err != nil {
		t.Fatal(err)
	}
	applySQL(t, old, `INSERT INTO swarms (id,workspace_id,lead_session_id,objective,title,state,request_id,
		limit_live_members,helpers_enabled,stall_minutes,final_summary,finished_at)
		VALUES ('old','workspace','sess-lead','Objective','Swarm','finished','start',8,1,5,'Ready.',
			strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`)
	applySQL(t, old, `INSERT INTO messages(swarm_id,seq,author_name,author_kind,kind,text)
		VALUES ('old',1,'system','system','system','Swarm started.'), ('old',2,'api','member','done','Ready.'),
			('old',3,'lead','lead','note','@api One more question.')`)
	applySQL(t, old, `INSERT INTO members(swarm_id,name,kind,state,session_id,assignment_title,assignment_state,
			done_summary_seq)
		VALUES ('old','lead','lead','live','sess-lead','','open',NULL),
			('old','api','member','retired','sess-api','Check invoices','open',2)`)

	upgraded := reopenStore(t, old, dir)
	report, err := readStatus(t.Context(), upgraded, "old")
	if err != nil || report.State != stateFinished || report.finalSummary != "Ready." || report.Result != nil ||
		report.Assignments != (assignmentCounts{Total: 1, Finished: 1}) {
		t.Fatalf("upgraded swarm = %+v, %v", report, err)
	}
	if number(t, upgraded, "SELECT COUNT(*) FROM messages") != 3 ||
		number(t, upgraded, "SELECT COUNT(*) FROM members WHERE assignment_state = 'open'") != 2 {
		t.Fatal("the upgrade changed or removed a row")
	}
}
