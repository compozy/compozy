//go:build integration

package globaldb

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/credential"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBSessionAttentionMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should index existing interruptions and pending quota waits on upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00296_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		const stamp = "2026-12-01T00:00:00Z"
		func() {
			defer func() {
				if err := prior.Close(); err != nil {
					t.Error(err)
				}
			}()
			if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
				t.Fatal(err)
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO sessions
 (id,profile_id,agent_name,scope,workspace_id,state,stop_reason,input_generation,created_at,updated_at)
 VALUES ('restart',?,'coder','global','','stopped','shutdown',2,?,?)`, store.DefaultProfileID, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO session_interruptions
 (id,session_id,turn_id,workspace_id,profile_id,interrupted_at,state,updated_at)
 VALUES ('interrupted','restart','turn','',?,?,'needs_you',?)`, store.DefaultProfileID, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO session_input_queue
 (id,session_id,status,mode,text,session_generation,enqueued_at,updated_at,quota_wait_json)
 VALUES ('a','restart','queued','queue','old',1,?1,?1,json_object('attempt',?2)),
        ('b','restart','dispatching','queue','resume',2,?1,?1,json_object('attempt',?3)),
        ('c','restart','queued','queue','later',2,?1,?1,json_object('attempt',?2))`,
				stamp, store.SessionQuotaRefusalLimit, store.SessionQuotaRefusalLimit-1); err != nil {
				t.Fatal(err)
			}
		}()
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		var phase, updated, badge string
		var waiting bool
		err = db.db.QueryRowContext(ctx, "SELECT open_interruption_state,quota_wait_active,updated_at,"+
			sessionCatalogBadgeExpression+" FROM sessions WHERE id='restart'").Scan(&phase, &waiting, &updated, &badge)
		if err != nil || phase != store.InterruptionNeedsYou || !waiting || updated != stamp || badge != "waiting" {
			t.Fatalf("upgraded projection = %q, %t, %q, %q, %v", phase, waiting, updated, badge, err)
		}
		if _, err := db.db.ExecContext(ctx, "DELETE FROM session_input_queue WHERE id='b'"); err != nil {
			t.Fatal(err)
		}
		err = db.db.QueryRowContext(ctx, "SELECT "+sessionCatalogBadgeExpression+" FROM sessions WHERE id='restart'").
			Scan(&badge)
		if err != nil || badge != "needs-attention" {
			t.Fatalf("badge after quota release = %q, %v", badge, err)
		}
	})

	t.Run("Should preserve pending requests and allow large forms only for clarification records", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00254_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		now := store.FormatTimestamp(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES ('ws-form',?,'[]','form',?,?)`,
			t.TempDir(),
			now,
			now,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO sessions(profile_id,id,name,agent_name,workspace_id,session_type,state,created_at,updated_at) VALUES (?,'s-form','Form','coder','ws-form','user','active',?,?)`,
			store.DefaultProfileID,
			now,
			now,
		); err != nil {
			t.Fatal(err)
		}
		const insert = `INSERT INTO session_pending_interactions(interaction_id,session_id,kind,provider_request_id,payload_json,status,created_at) VALUES (?,'s-form',?,?,?,'pending',?)`
		const original = `{"choices":["A","B"]}`
		if _, err := prior.ExecContext(ctx, insert, "one", "clarify", "r1", original, now); err != nil {
			t.Fatal(err)
		}
		if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		var payload string
		if err := upgraded.DB().
			QueryRowContext(ctx, `SELECT payload_json FROM session_pending_interactions WHERE interaction_id='one' AND status='pending'`).
			Scan(&payload); err != nil ||
			payload != original {
			t.Fatalf("preserved payload = %q, %v", payload, err)
		}
		large := `{"questions":[` + strings.Repeat(
			`{"question":"Where?","description":"`+strings.Repeat("a", 500)+`"},`,
			9,
		) + `{"question":"When?"}]}`
		if _, err := upgraded.DB().ExecContext(ctx, insert, "two", "clarify", "r2", large, now); err != nil {
			t.Fatal(err)
		}
		if _, err := upgraded.DB().ExecContext(ctx, insert, "three", "permission", "r3", large, now); err == nil ||
			!strings.Contains(
				err.Error(),
				"CHECK constraint failed: json_valid(payload_json) AND length(CAST(payload_json AS BLOB))",
			) {
			t.Fatalf("oversized permission error = %v, want the payload size constraint", err)
		}
	})
	t.Run("Should add canonical attention state and preserve it across reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00065_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open prefix before 00065 error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		now := store.FormatTimestamp(time.Date(2026, 8, 15, 20, 45, 0, 0, time.UTC))
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, created_at, updated_at
		) VALUES ('ws-attention-migration', ?, '[]', 'attention-migration', ?, ?)`,
			t.TempDir(), now, now); err != nil {
			t.Fatalf("seed workspace before 00065 error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO sessions (
			id, name, agent_name, workspace_id, session_type, state, created_at, updated_at
		) VALUES ('sess-attention-migration', 'Attention migration', 'coder',
			'ws-attention-migration', 'user', 'active', ?, ?)`, now, now); err != nil {
			t.Fatalf("seed session before 00065 error = %v", err)
		}
		columns, err := tableColumns(ctx, prefixDB, "sessions")
		if err != nil {
			t.Fatalf("tableColumns(sessions before 00065) error = %v", err)
		}
		if _, exists := columns["attention_revision"]; exists {
			t.Fatal("sessions.attention_revision exists before 00065")
		}
		pendingExists, err := tableExists(ctx, prefixDB, "session_pending_interactions")
		if err != nil {
			t.Fatalf("tableExists(session_pending_interactions before 00065) error = %v", err)
		}
		if pendingExists {
			t.Fatal("session_pending_interactions exists before 00065")
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close prefix before 00065 error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade through 00065 error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		upgradedClosed := false
		t.Cleanup(func() {
			if upgradedClosed {
				return
			}
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close upgraded database error = %v", closeErr)
			}
		})
		assertTableHasColumns(t, upgraded.db, "sessions", []string{
			"pending_permission_count",
			"pending_clarify_count",
			"attention_revision",
			"last_settled_revision",
			"last_seen_revision",
			"last_seen_at",
			"attention_changed_at",
		})
		assertTableHasColumns(t, upgraded.db, "session_pending_interactions", []string{
			"interaction_id", "session_id", "kind", "provider_request_id", "status",
		})
		assertIndexesPresent(
			t,
			upgraded.db,
			"session_pending_interactions",
			"idx_session_pending_interactions_session_status",
			"uq_session_pending_interactions_active_provider_request",
		)
		attention, err := upgraded.GetSessionAttention(ctx, "sess-attention-migration")
		if err != nil {
			t.Fatalf("GetSessionAttention(after migration) error = %v", err)
		}
		if attention != (store.SessionAttention{BlockerRevision: 1}) {
			t.Fatalf("migrated attention defaults = %#v, want an unacknowledged baseline", attention)
		}
		commit, err := upgraded.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: "interaction-migration", SessionID: "sess-attention-migration",
			Kind: store.PendingInteractionKindClarify, ProviderRequestID: "request-migration",
			Title: "Migration question", CreatedAt: time.Date(2026, 8, 15, 20, 46, 0, 0, time.UTC),
		})
		if err != nil || commit.After.PendingClarifyCount != 1 || commit.After.AttentionRevision != 1 {
			t.Fatalf("CreatePendingInteraction(after migration) = %#v, error = %v", commit, err)
		}
		fence := commit.After.Fence()
		fence.AcknowledgeBlockers = true
		seen, err := upgraded.DismissSessionAttention(ctx, "sess-attention-migration", fence, time.Now())
		if err != nil || !seen.After.Acknowledged() {
			t.Fatalf("acknowledge before reopen: %+v, %v", seen, err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(after migration) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded database before reopen error = %v", err)
		}
		upgradedClosed = true

		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("reopen migrated database error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened database error = %v", closeErr)
			}
		})
		interactions, err := reopened.ListPendingInteractions(ctx, "sess-attention-migration", nil)
		if err != nil {
			t.Fatalf("ListPendingInteractions(after reopen) error = %v", err)
		}
		if len(interactions) != 1 || interactions[0].InteractionID != "interaction-migration" {
			t.Fatalf("interactions after reopen = %#v, want durable canonical row", interactions)
		}
		reopenedAttention, err := reopened.GetSessionAttention(ctx, "sess-attention-migration")
		if err != nil {
			t.Fatalf("GetSessionAttention(after reopen) error = %v", err)
		}
		if reopenedAttention.PendingClarifyCount != 1 || reopenedAttention.AttentionRevision != 2 ||
			!reopenedAttention.Acknowledged() {
			t.Fatalf("attention after reopen = %#v, want durable projection", reopenedAttention)
		}
	})
}

// UT-049: existing audit rows retain unknown attribution after migration.
// Owner: globaldb migrations; canonical suite: session attention migration.
func TestPermissionInitiatorMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve unknown initiators on pre-migration rows", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00166_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		for _, query := range []string{
			`INSERT INTO workspaces (id,root_dir,add_dirs,name,created_at,updated_at) VALUES ('legacy-ws','/tmp/legacy','[]','legacy','2026-01-01','2026-01-01')`,
			`INSERT INTO sessions (profile_id,id,name,agent_name,workspace_id,session_type,state,created_at,updated_at) VALUES ('` + store.DefaultProfileID + `','legacy-session','legacy','coder','legacy-ws','user','active','2026-01-01','2026-01-01')`,
			`INSERT INTO permission_log (id,session_id,agent_name,action,resource,decision,policy_used,timestamp) VALUES ('legacy-decision','legacy-session','coder','execute','terminal','reject_once','interactive','2026-01-01')`,
		} {
			if _, err := prior.ExecContext(ctx, query); err != nil {
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for _, table := range []string{"sessions", "permission_log"} {
			var kind, actor string
			if err := upgraded.DB().
				QueryRowContext(ctx, "SELECT initiator_kind, initiator_id FROM "+table).
				Scan(&kind, &actor); err != nil {
				t.Fatal(err)
			}
			if kind != "" || actor != "" {
				t.Fatalf("%s attribution = %q/%q", table, kind, actor)
			}
		}
	})
}

func TestCredentialAttentionMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should group boot cancellations per session and count expiry separately (IT-012)", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		const session = "primary"
		ws := registerSessionForGlobalTests(t, db, session)
		otherWS := registerSessionForGlobalTests(t, db, "other")
		ctx := t.Context()
		now := time.Now().UTC().Truncate(time.Second)
		clock := func() time.Time { return now }
		if err := db.CredentialTransaction(ctx, clock, func(tx credential.Transaction, at time.Time) error {
			for _, id := range []string{"first", "second", "expired", "command", "other"} {
				r := credentialRow(ws, session, id, at)
				if id != "command" {
					r.InputRequestID = id
				}
				if id == "other" {
					r.SessionID, r.WorkspaceID = "other", otherWS
				}
				if id == "expired" {
					r.CreatedAt, r.ExpiresAt = at.Add(-time.Hour), at
				}
				if err := tx.Insert(r); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		before, err := db.GetSessionAttention(ctx, session)
		if err != nil || before.PendingCredentialCount != 4 {
			t.Fatal("initial session attention", err)
		}
		other, err := db.GetSessionAttention(ctx, "other")
		if err != nil || other.PendingCredentialCount != 1 {
			t.Fatal("initial attention for the other session", err)
		}
		var published []credential.Request
		engine := credential.New(credential.Options{
			Store: db, Clock: clock,
			AfterCommit: func(_ context.Context, change credential.Change) {
				published = append(published, *change.Request)
			},
		})
		next, err := engine.Sweep(ctx, true, "")
		if err != nil || !next.Equal(now.Add(time.Hour)) {
			t.Fatal("expected the command to remain pending", next, err)
		}
		after, err := db.GetSessionAttention(ctx, session)
		if err != nil || after.PendingCredentialCount != 1 || after.AttentionRevision != before.AttentionRevision+2 {
			t.Fatal("expected one expiry and one cancellation batch", after, err)
		}
		after, err = db.GetSessionAttention(ctx, "other")
		if err != nil || after.PendingCredentialCount != 0 || after.AttentionRevision != other.AttentionRevision+1 {
			t.Fatal("expected one cancellation in the other session", after, err)
		}
		want := map[string]string{
			"first": credential.RequestCanceled, "second": credential.RequestCanceled,
			"other": credential.RequestCanceled, "expired": credential.RequestExpired,
		}
		for _, r := range published {
			if r.Status != want[r.RequestID] || r.WakeState != credential.WakeDue ||
				r.Status == credential.RequestCanceled && r.Reason != "prompt_closed" {
				t.Fatal("unexpected boot decision", r.RequestID, r.Status, r.Reason)
			}
			delete(want, r.RequestID)
		}
		if len(want) != 0 {
			t.Fatal("missing boot decisions", want)
		}
	})
	t.Run("Should preserve catalog order and advance attention once per committed change (IT-012)", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00278_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		now := time.Now().UTC().Truncate(time.Second)
		stamp := store.FormatTimestamp(now)
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES ('cred',?,'[]','test',?,?)`,
			t.TempDir(),
			stamp,
			stamp,
		); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct {
			id, activity        string
			permission, clarify int
		}{{"running", `{"turn_id":"turn"}`, 0, 0}, {"auth", "{}", 1, 0}, {"question", "{}", 0, 1}, {"idle", "{}", 0, 0}} {
			if _, err := prior.ExecContext(
				ctx,
				`INSERT INTO sessions(profile_id,id,name,agent_name,workspace_id,session_type,state,created_at,updated_at,activity_json,pending_permission_count,pending_clarify_count) VALUES (?,?,?,'coder','cred','user','active',?,?,?,?,?)`,
				store.DefaultProfileID,
				row.id,
				row.id,
				stamp,
				stamp,
				row.activity,
				row.permission,
				row.clarify,
			); err != nil {
				t.Fatal(err)
			}
		}
		if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		ctx = globalMigrationTestContext(t)
		projection := func(id, badge string, rank, band int) {
			t.Helper()
			var got string
			var r, b int
			if err := db.DB().
				QueryRowContext(ctx, "SELECT "+sessionCatalogBadgeExpression+","+sessionCatalogAttentionRankExpression+","+sessionCatalogNavigatorBandExpression+" FROM sessions WHERE id=?", id).
				Scan(&got, &r, &b); err != nil || got != badge || r != rank ||
				b != band {
				t.Fatalf("%s: %s %d %d %v", id, got, r, b, err)
			}
		}
		projection("running", "running", 2, 2)
		projection("idle", "idle", 2, 3)
		projection("auth", "waiting-for-auth", 0, 0)
		projection("question", "waiting-for-input", 0, 0)
		at := now.Add(time.Second)
		insert := func(id string) error {
			return db.CredentialTransaction(
				ctx,
				func() time.Time { return at },
				func(tx credential.Transaction, _ time.Time) error {
					return tx.Insert(credentialRow("cred", "running", id, at))
				},
			)
		}
		done := make(chan error, 2)
		for _, id := range []string{"one", "two"} {
			go func() { done <- insert(id) }()
		}
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		projection("running", "waiting-for-auth", 0, 0)
		check := func(n int, revision int64) {
			t.Helper()
			a, err := db.GetSessionAttention(ctx, "running")
			if err != nil || a.PendingCredentialCount != n || a.AttentionRevision != revision {
				t.Fatalf("count %d revision %d: %v", a.PendingCredentialCount, a.AttentionRevision, err)
			}
		}
		check(2, 2)
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET state='stopped',stop_reason='agent_crashed',failure_kind='process_exit' WHERE id='running'"); err != nil {
			t.Fatal(err)
		}
		projection("running", "failed", 0, 0)
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET failure_seen_at=? WHERE id='running'", store.FormatTimestamp(at)); err != nil {
			t.Fatal(err)
		}
		projection("running", "waiting-for-auth", 0, 0)
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		rows, err := db.SessionStatusRows(ctx, scope)
		if err != nil || rows["running"] == nil || rows["running"].Attention.PendingCredentialCount != 2 {
			t.Fatal("summary", err)
		}
		for _, order := range []string{"navigator", "attention"} {
			q := store.SessionCatalogPageQuery{
				ReadScope:   scope,
				WorkspaceID: "cred",
				Archive:     store.SessionArchiveExclude,
				Later:       store.SessionLaterExclude,
				Sort:        order,
				Limit:       1,
			}
			page, err := db.PageSessions(ctx, q)
			if err != nil || len(page.Sessions) == 0 || page.Sessions[0].ID != "running" {
				t.Fatal(order, err)
			}
			q.After = &store.SessionCatalogPosition{
				ID:            "running",
				PrimaryAt:     at,
				SecondaryAt:   now,
				CreatedAt:     now,
				NavigatorBand: new(0),
			}
			page, err = db.PageSessions(ctx, q)
			if err != nil || len(page.Sessions) == 0 || page.Sessions[0].ID == "running" {
				t.Fatal("second page", order, err)
			}
		}
		if _, err := db.MarkSessionSeen(ctx, "running", at); err != nil {
			t.Fatal(err)
		}
		check(2, 2)
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET state='stopped',stop_reason='user_canceled' WHERE id='running'"); err != nil {
			t.Fatal(err)
		}
		check(0, 3)
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, _ time.Time) error {
			_, err := tx.Settle("one", credential.Decision{Status: "denied"})
			return err
		}); err == nil {
			t.Fatal("second decision succeeded")
		}
		check(0, 3)
	})
}

func TestCredentialFamilyArchiveCursor(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve both tied rows after a family archive (IT-012)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, ws, parent, now := subagentFixture(t)
		const child = "child"
		registerSubagentSession(t, db, ws, child, parent, store.SubagentSpawnRole, now)
		reserveSubagent(t, db, ws, parent, "job", now)
		if _, err := db.LinkChild(ctx, "job", child, now); err != nil {
			t.Fatal(err)
		}
		finalizeSubagent(t, db, "job", now)
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
			for _, id := range []string{parent, child} {
				if err := tx.Insert(credentialRow(ws, id, "request-"+id, at)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetSessionArchived(ctx, ws, parent, true); err != nil {
			t.Fatal(err)
		}
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: ws,
			Archive: store.SessionArchiveOnly, Later: store.SessionLaterExclude, Sort: "navigator", Limit: 1,
		}
		first, err := db.PageSessions(ctx, q)
		if err != nil || len(first.Sessions) == 0 || first.Sessions[0].ID != child {
			t.Fatalf("first archived session: %+v, %v", first, err)
		}
		anchor := first.Sessions[0]
		at := anchor.AttentionSnapshot().AttentionChangedAt
		if at == nil {
			t.Fatal("missing archive attention time")
		}
		q.After = &store.SessionCatalogPosition{
			ID:            child,
			PrimaryAt:     *at,
			SecondaryAt:   anchor.UpdatedAt,
			CreatedAt:     anchor.CreatedAt,
			NavigatorBand: new(3),
		}
		second, err := db.PageSessions(ctx, q)
		if err != nil || len(second.Sessions) != 1 || second.Sessions[0].ID != parent {
			t.Fatalf("second archived session: %+v, %v", second, err)
		}
		tied := second.Sessions[0].AttentionSnapshot().AttentionChangedAt
		if tied == nil || !at.Equal(*tied) {
			t.Fatal("family archive timestamps differ")
		}
	})
}
