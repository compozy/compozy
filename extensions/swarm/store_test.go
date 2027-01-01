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
	"github.com/compozy/compozy/sdk/go/contracts"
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
	t.Run("Should keep an open ordinary Swarm and its limits when agent leads become available", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		old, migrator := openStoreHistory(t, dir)
		if _, err := migrator.UpTo(t.Context(), 26); err != nil {
			t.Fatal(err)
		}
		applySQL(t, old, `INSERT INTO swarms (id,workspace_id,lead_session_id,objective,title,state,
			request_id,limit_live_members,limit_spend_tokens,helpers_enabled,stall_minutes)
			VALUES ('old','workspace','sess-lead','Objective','Swarm','open','start',8,1234,1,5)`)
		upgraded := reopenStore(t, old, dir)
		if number(t, upgraded, `SELECT COUNT(*) FROM swarms WHERE id='old' AND state='open'
			AND instance_led=0 AND limit_live_members=8 AND limit_spend_tokens=1234 AND helpers_enabled=1`) != 1 {
			t.Fatal("upgrade changed the open Swarm or its limits")
		}
	})
	t.Run("Should preserve version 23 members and retain unresolved children [UT-001]", testMemberRestartUpgrade)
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

func openStoreHistory(t *testing.T, dir string) (*swarmStore, *goose.Provider) {
	t.Helper()
	db, err := openSQLite(filepath.Join(dir, databaseName), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrator, err := goose.NewProvider(goose.DialectSQLite3, db, files, goose.WithTableName("schema_version"))
	if err != nil {
		t.Fatal(err)
	}
	return &swarmStore{DB: db}, migrator
}

func testMessageStoreUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	old, migrator := openStoreHistory(t, dir)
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
	applySQL(t, old, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, end_reason)
		VALUES ('old', 'lead', 'before', '2026-12-01T10:00:00Z', 'error')`)
	if number(t, old, "SELECT COALESCE(SUM(items), 0) FROM panel_activity_counts") != 1 {
		t.Fatal("the old store did not count the turn")
	}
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
	applySQL(t, upgraded, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at)
		VALUES ('old', 'lead', 'after', '2026-12-09T10:00:00Z')`)
	if number(t, upgraded, "SELECT COUNT(*) FROM sqlite_schema WHERE sql LIKE '%panel_activity%'") != 0 {
		t.Fatal("upgrade kept the activity counts that the panel does not read")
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

func TestUnreadMentions(t *testing.T) {
	t.Parallel()
	t.Run("Should exclude the admitted add brief but keep the earlier mention", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		h.onCreate = func() {
			applySQL(t, c.db, `INSERT INTO messages (swarm_id,seq,author_name,author_kind,kind,text,mentions_json)
				SELECT swarm_id, MAX(seq)+1, 'lead','lead','note','@api Review','["api"]' FROM messages`)
		}
		added, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil {
			t.Fatal(err)
		}
		check := func(want ...int) {
			t.Helper()
			result, err := status(t.Context(), c, statusInput{})
			if err != nil || len(result.Members) != 2 || !slices.Equal(result.Members[1].UnreadMentions, want) {
				t.Fatalf("want mentions %v, members = %+v, error = %v", want, result.Members, err)
			}
		}
		check(added.BriefSeq - 1)
		applySQL(t, c.db, "UPDATE outbox SET state='refused', disposition=NULL WHERE reason='first_prompt'")
		check(added.BriefSeq-1, added.BriefSeq)
	})
}

func TestLeadFacts(t *testing.T) {
	t.Parallel()
	t.Run("Should publish a mark that commits while the finish send is slow [IT-016]", testLeadFactsSlowSend)
	t.Run("Should keep a refused row pending until the lead accepts it [IT-016]", testLeadFactsRefused)
	t.Run("Should not let an older swarm change the row of a newer swarm [IT-016]", testLeadFactsOlderSwarm)
	t.Run("Should give the migrated row to the open swarm of a lead [IT-016]", testLeadFactsMigration)
	t.Run("Should remove the facts, the annotation and the badge of an expired swarm [IT-017]", testLeadFactsExpiry)
	t.Run("Should commit a mark before the expiry or report a missing swarm [IT-017]", testLeadFactsExpiryRace)
}

func finishDelivered(t *testing.T, c call, id string) {
	t.Helper()
	if _, err := finish(t.Context(), operatorCall(c, ""), finishInput{
		SwarmID: id, Summary: "Billing moved.", Outcome: outcomeDelivered,
		Links: []resultLink{{Label: "Pull request", URL: "https://example.com/pull/1"}},
		Left:  []leftInput{{Title: "Review the pull request"}, {Title: "Merge the pull request"}},
	}); err != nil {
		t.Fatal(err)
	}
}

func markLeft(ctx context.Context, c call, id string, item int) error {
	_, err := markHandled(ctx, operatorCall(c, ""), markHandledInput{
		SwarmID: id, Item: item, Handled: true,
	})
	return err
}

func requireLeadOutcome(t *testing.T, host *testHost, session, id string, outcome runOutcome, left int) {
	t.Helper()
	got := host.annotations[session]
	want := contracts.SessionAnnotationPayload{
		Namespace: Name, Key: id, Kind: roleLead, Name: roleLead, Outcome: string(outcome), Left: left,
	}
	if got != want {
		t.Fatalf("annotation of %s = %+v, want %+v", session, got, want)
	}
}

func pendingFacts(t *testing.T, db *swarmStore) int {
	t.Helper()
	return number(t, db, "SELECT COUNT(*) FROM lead_facts WHERE published_revision < revision")
}

func testLeadFactsSlowSend(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	finishDelivered(t, c, id)
	var sent []int
	host.onAnnotate = func(params contracts.SessionsAnnotateParams) {
		sent = append(sent, params.Annotation.Left)
		if len(sent) == 1 {
			if err := markLeft(t.Context(), c, id, 1); err != nil {
				t.Errorf("mark during the send: %v", err)
			}
		}
	}
	p.refreshPanels(t.Context(), c.workspace, host)
	if !slices.Equal(sent, []int{2, 1}) || pendingFacts(t, c.db) != 0 {
		t.Fatalf("sent open items %v, pending rows %d", sent, pendingFacts(t, c.db))
	}
	requireLeadOutcome(t, host, "sess-lead", id, outcomeDelivered, 1)
}

func testLeadFactsRefused(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	finishDelivered(t, c, id)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	lead.Archived = true
	setReconcileCatalog(t, host, lead)
	p.refreshPanels(t.Context(), c.workspace, host)
	if pendingFacts(t, c.db) != 1 {
		t.Fatal("the row of an archived lead did not stay pending")
	}
	requireLeadOutcome(t, host, "sess-lead", id, "", 0)

	lead.Archived = false
	setReconcileCatalog(t, host, lead)
	host.annotateErr = hostFailure("annotation_conflict", "")
	for range 2 {
		p.refreshPanels(t.Context(), c.workspace, host)
	}
	if pendingFacts(t, c.db) != 1 {
		t.Fatal("a conflict removed an unchanged row from the pending rows")
	}

	// A new process has no memory of the refused send. The stored row is sufficient.
	host.annotateErr = nil
	restarted := freshProvider()
	restarted.stores = p.stores
	restarted.refreshPanels(t.Context(), c.workspace, host)
	if pendingFacts(t, c.db) != 0 {
		t.Fatal("the restart did not publish the pending row")
	}
	requireLeadOutcome(t, host, "sess-lead", id, outcomeDelivered, 2)
}

func testLeadFactsOlderSwarm(t *testing.T) {
	t.Parallel()
	p, c, older, host := reconciliationFixture(t)
	finishDelivered(t, c, older)
	p.refreshPanels(t.Context(), c.workspace, host)
	requireLeadOutcome(t, host, "sess-lead", older, outcomeDelivered, 2)
	newer, err := p.start(t.Context(), c, startInput{RequestID: "next", Objective: "Migrate invoices"})
	if err != nil {
		t.Fatal(err)
	}
	requireLeadOutcome(t, host, "sess-lead", newer.SwarmID, "", 0)
	const newerRow = `SELECT COUNT(*) FROM lead_facts WHERE lead_session_id = 'sess-lead' AND swarm_id = ?
		AND outcome IS NULL AND open_left = 0 AND published_revision = revision AND revision = ?`
	revision := number(t, c.db, "SELECT revision FROM lead_facts")
	if err := markLeft(t.Context(), c, older, 1); err != nil {
		t.Fatal(err)
	}
	p.refreshPanels(t.Context(), c.workspace, host)
	if number(t, c.db, newerRow, newer.SwarmID, revision) != 1 {
		t.Fatal("the mark of the older swarm changed the row of the newer swarm")
	}
	requireLeadOutcome(t, host, "sess-lead", newer.SwarmID, "", 0)
}

func testLeadFactsMigration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	old, migrator := openStoreHistory(t, dir)
	if _, err := migrator.UpTo(t.Context(), 19); err != nil {
		t.Fatal(err)
	}
	applySQL(t, old, `INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state, request_id,
		limit_live_members, helpers_enabled, stall_minutes, created_at, finished_at) VALUES
		('both-a', 'workspace', 'sess-both', 'A', 'A', 'finished', 'a', 8, 1, 5,
			'2026-12-01T10:00:00.000Z', '2026-12-01T11:00:00.000Z'),
		('both-b', 'workspace', 'sess-both', 'B', 'B', 'open', 'b', 8, 1, 5, '2026-12-02T10:00:00.000Z', NULL),
		('only-a', 'workspace', 'sess-only', 'A', 'A', 'finished', 'a', 8, 1, 5,
			'2026-12-01T10:00:00.000Z', '2026-12-01T11:00:00.000Z')`)
	applySQL(t, old, `INSERT INTO members (swarm_id, name, kind, state, session_id) VALUES
		('both-a', 'lead', 'lead', 'live', 'sess-both'), ('both-b', 'lead', 'lead', 'live', 'sess-both'),
		('only-a', 'lead', 'lead', 'live', 'sess-only')`)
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
	if number(t, upgraded, `SELECT COUNT(*) FROM lead_facts WHERE open_left = 0 AND (
		(lead_session_id = 'sess-both' AND swarm_id = 'both-b' AND outcome IS NULL)
		OR (lead_session_id = 'sess-only' AND swarm_id = 'only-a' AND outcome = 'finished'))`) != 2 ||
		number(t, upgraded, "SELECT COUNT(*) FROM lead_facts") != 2 {
		t.Fatal("the migration did not give each lead the row of its current swarm")
	}
	lead := func(id string) contracts.SessionAnnotationPayload {
		return contracts.SessionAnnotationPayload{Namespace: Name, Key: id, Kind: roleLead, Name: roleLead}
	}
	host := &testHost{annotations: map[string]contracts.SessionAnnotationPayload{
		"sess-both": lead("both-b"), "sess-only": lead("only-a"),
	}}
	c := call{db: upgraded, host: host, workspace: "workspace"}
	p := freshProvider()
	p.stores = &stores{opened: map[string]*swarmStore{c.workspace: upgraded}}
	p.refreshPanels(t.Context(), c.workspace, host)
	requireLeadOutcome(t, host, "sess-both", "both-b", "", 0)
	requireLeadOutcome(t, host, "sess-only", "only-a", "finished", 0)
	finishDelivered(t, c, "both-b")
	p.refreshPanels(t.Context(), c.workspace, host)
	requireLeadOutcome(t, host, "sess-both", "both-b", outcomeDelivered, 2)
}

// expireFinishedSwarm makes the retention of one day apply to a swarm that ended two days ago.
func expireFinishedSwarm(t *testing.T, c call, id string, now time.Time) {
	t.Helper()
	applySQL(t, c.db, "UPDATE swarms SET finished_at = ? WHERE id = ?",
		now.UTC().AddDate(0, 0, -2).Format(finishedTimeLayout), id)
	applySQL(t, c.db, "UPDATE swarm_retention_state SET started_at = ?",
		now.UTC().AddDate(0, 0, -60).Format(time.RFC3339Nano))
}

func setFinishedRetention(t *testing.T, c call, days int) {
	t.Helper()
	if _, err := configure(t.Context(), operatorCall(c, ""), settingsInput{
		Set: &settingsUpdate{FinishedRetentionDays: &days},
	}); err != nil {
		t.Fatal(err)
	}
}

func testLeadFactsExpiry(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	requirePost(t, operatorCall(c, "sess-lead"), postInput{Text: "@api Move the invoices.", RequestID: "receipt"})
	finishDelivered(t, c, id)
	badges := capturePanelBadges(host)
	p.refreshPanels(t.Context(), c.workspace, host)
	requireLeadOutcome(t, host, "sess-lead", id, outcomeDelivered, 2)
	if _, shown := badges["sess-lead"]; !shown {
		t.Fatal("the lead has no badge before the expiry")
	}
	now := time.Now()
	tables := []string{"swarms", "swarm_links", "swarm_left", "message_receipts", "lead_facts"}

	setFinishedRetention(t, c, 0)
	expireFinishedSwarm(t, c, id, now)
	requireReconciliation(t, p, c, now)
	for _, table := range tables {
		if number(t, c.db, "SELECT COUNT(*) FROM "+table) == 0 {
			t.Fatalf("retention 0 removed the rows of %s", table)
		}
	}

	setFinishedRetention(t, c, 1)
	expireFinishedSwarm(t, c, id, now)
	for range 2 {
		requireReconciliation(t, p, c, now)
	}
	for _, table := range tables {
		if count := number(t, c.db, "SELECT COUNT(*) FROM "+table); count != 0 {
			t.Fatalf("expiry kept %d rows of %s", count, table)
		}
	}
	restarted := freshProvider()
	restarted.stores = p.stores
	requireReconciliation(t, restarted, c, now)
	restarted.refreshPanels(t.Context(), c.workspace, host)
	annotation, annotated := host.annotations["sess-lead"]
	if badge, shown := badges["sess-lead"]; annotated || shown {
		t.Fatalf("expired lead has annotation %+v and badge %+v", annotation, badge)
	}
	next, err := restarted.start(t.Context(), c, startInput{RequestID: "next", Objective: "Migrate invoices"})
	if err != nil {
		t.Fatal(err)
	}
	requireLeadOutcome(t, host, "sess-lead", next.SwarmID, "", 0)
}

func testLeadFactsExpiryRace(t *testing.T) {
	t.Parallel()
	_, c, id, _ := reconciliationFixture(t)
	finishDelivered(t, c, id)
	now := time.Now()
	setFinishedRetention(t, c, 1)
	expireFinishedSwarm(t, c, id, now)
	marked := make(chan error, 1)
	go func() { marked <- markLeft(t.Context(), c, id, 1) }()
	expiryErr := removeFinishedSwarm(t.Context(), c.db, id, now)
	markErr := <-marked
	if expiryErr != nil {
		t.Fatal(expiryErr)
	}
	if markErr != nil {
		wantCode(t, markErr, "swarm_not_found")
	}
	if number(t, c.db, "SELECT COUNT(*) FROM lead_facts") != 0 ||
		number(t, c.db, "SELECT COUNT(*) FROM swarm_left") != 0 {
		t.Fatal("a mark during the expiry left rows of the removed swarm")
	}
	wantCode(t, markLeft(t.Context(), c, id, 2), "swarm_not_found")
}

func testMemberRestartUpgrade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	db, migrator := openStoreHistory(t, dir)
	if _, err := migrator.UpTo(ctx, 23); err != nil {
		t.Fatal(err)
	}
	applySQL(t, db, `INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state,
		request_id, limit_live_members, helpers_enabled, stall_minutes)
		VALUES ('old', 'workspace', 'sess-lead', 'Objective', 'Swarm', 'open', 'start', 8, 1, 5)`)
	applySQL(t, db, `INSERT INTO members (swarm_id, name, kind, state, session_id, events_cursor, usage_baseline_tokens)
		VALUES ('old', 'api', 'member', 'live', 'sess-api', 7, 100),
		('old', 'ui', 'member', 'retired', 'sess-ui', 5, 10),
		('old', 'docs', 'member', 'add_failed', NULL, 0, 0)`)
	applySQL(t, db, "CREATE TEMP TABLE expected AS SELECT *, 0 AS restarts FROM members")
	if _, err := migrator.UpTo(ctx, 24); err != nil {
		t.Fatal(err)
	}
	if number(t, db, "SELECT COUNT(*) FROM members") != 3 ||
		number(t, db, "SELECT COUNT(*) FROM (SELECT * FROM expected EXCEPT SELECT * FROM members)") != 0 {
		t.Fatal("the upgrade changed the roster")
	}
	db = reopenStore(t, db, dir)
	if number(t, db, "SELECT COUNT(*) FROM member_sessions") != 2 ||
		number(t, db, `SELECT COUNT(*) FROM member_sessions WHERE current = 1 AND session_id = 'sess-' || name`) != 2 {
		t.Fatal("the upgraded session list does not match the roster")
	}
	switchTestSession(t, db, "old")
	applySQL(t, db, `UPDATE member_restarts SET events_read = 1`)
	applySQL(t, db, `INSERT INTO member_restarts (swarm_id, member_name, requested_by, request_id, request_json,
		runtime_json, state, step, epoch, started_ms, child_name, previous_session_id)
		VALUES ('old','api','lead','lost','{}','{}','running',1,0,1,'api#2','sess-new')`)
	if _, err := db.ExecContext(ctx, `INSERT INTO member_restarts (swarm_id, member_name, requested_by, request_id,
		request_json, runtime_json, state, step, epoch, started_ms, child_name, previous_session_id)
		VALUES ('old','api','lead','concurrent','{}','{}','running',1,0,2,'api#3','sess-new')`); err == nil {
		t.Fatal("the store accepted a second running restart")
	}
	applySQL(t, db, "UPDATE member_restarts SET state = 'failed' WHERE request_id = 'lost'")
	if number(t, db, "SELECT COUNT(*) FROM member_sessions WHERE name = 'api'") != 2 {
		t.Fatal("a canceled restart changed the session list")
	}
	now := expireTestSwarm(t, db, "old")
	if err := sweepFinishedSwarms(
		ctx,
		db,
		now,
	); err != nil ||
		number(t, db, "SELECT COUNT(*) FROM member_restarts") != 2 {
		t.Fatalf("retention lost a child with no create reply: %v", err)
	}
	applySQL(t, db, "UPDATE member_restarts SET child_archived = 1 WHERE state = 'failed'")
	if err := sweepFinishedSwarms(ctx, db, now); err != nil ||
		number(
			t,
			db,
			"SELECT COUNT(*) FROM member_restarts",
		) != 0 || number(t, db, "SELECT COUNT(*) FROM swarms") != 0 {
		t.Fatalf("retention kept the repaired swarm: %v", err)
	}
}

func switchTestSession(t *testing.T, db *swarmStore, id string) {
	t.Helper()
	applySQL(t, db, `INSERT INTO member_restarts (swarm_id, member_name, requested_by, request_id, request_json,
		runtime_json, state, step, epoch, started_ms, child_name, previous_session_id, session_id,
		joined_at, left_at, events_cursor, usage_baseline_tokens)
		SELECT swarm_id, name, 'lead', 'switch', '{}', '{}', 'done', 6, 0, 1, 'api#1', session_id, 'sess-new',
			'2026-12-01T10:00:00Z', '2026-12-01T11:00:00Z', events_cursor, usage_baseline_tokens
		FROM members WHERE swarm_id = ? AND name = 'api'`, id)
	applySQL(t, db, `INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text)
		VALUES (?, 10, '2026-12-01T11:00:00Z', 'lead', 'lead', 'brief', 'Next')`, id)
	applySQL(t, db, `UPDATE members SET session_id = 'sess-new', restarts = 1, events_cursor = 0,
		brief_seq = 10, usage_baseline_tokens = 0 WHERE swarm_id = ? AND name = 'api'`, id)
}

func expireTestSwarm(t *testing.T, db *swarmStore, id string) time.Time {
	t.Helper()
	now := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	c := call{db: db}
	applySQL(t, db, "UPDATE swarms SET state = 'finished' WHERE id = ?", id)
	setFinishedRetention(t, c, 1)
	expireFinishedSwarm(t, c, id, now)
	return now
}
