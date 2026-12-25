package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

func TestBrowserStorage(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the current history entry across a database reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		opts := Options{HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir()}
		db, err := Open(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		tab := BrowserTab{
			ID:                    "tab",
			ProfileID:             "owner",
			BrowserProfile:        "default",
			CreatorKind:           "human",
			CreatorID:             "operator",
			LastURL:               "https://one.test",
			ViewportJSON:          "{}",
			TaintedSecretRefsJSON: "[]",
		}
		if err := db.SaveBrowserTab(ctx, tab, true); err != nil {
			t.Fatal(err)
		}
		tab.LastURL = "https://two.test"
		tab.PositionJSON = `{"index":1,"entries":[{"url":"https://one.test"},{"url":"https://two.test"}]}`
		if err := db.SaveBrowserTab(ctx, tab, false); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		next := openWorkspaceTestDB(ctx, t, opts)
		got, err := next.GetBrowserTab(ctx, tab.ProfileID, tab.ID)
		if err != nil || got.PositionJSON != tab.PositionJSON || got.LastURL != tab.LastURL {
			t.Fatalf("Restored tab = %+v, %v", got, err)
		}
	})

	t.Run("Should retain terminal records when a version five workspace opens", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		options := Options{HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir()}
		path, err := workspaceDatabasePath(options.HomeDir, options.WorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		previous, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
			stepper, err := store.NewMigrationStepper(ctx, db, MigrationStream())
			if err != nil {
				return err
			}
			if _, err := stepper.UpTo(ctx, 5); err != nil {
				return err
			}
			_, err = db.ExecContext(ctx, `INSERT INTO terminal_recordings (
				id, terminal_id, profile_id, digest, path, started_at, bytes, expires_at
			) VALUES ('rec', 'term', 'owner', 'digest', 'recording', 10, 12, 100)`)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := previous.Close(); err != nil {
			t.Fatal(err)
		}
		db := openWorkspaceTestDB(ctx, t, options)
		status, err := store.Status(ctx, db.DB(), MigrationStream())
		if err != nil || status.Version != 11 || status.AppliedCount != 11 {
			t.Fatalf("workspace status = %+v, error = %v", status, err)
		}
		q := sqlcgen.New(db.DB())
		recording, err := q.GetTerminalRecording(ctx, "rec")
		if err != nil || recording.ProfileID != "owner" || recording.Bytes != 12 {
			t.Fatalf("recording after upgrade = %+v, error = %v", recording, err)
		}
		if err := q.InsertBrowserProfile(ctx, sqlcgen.InsertBrowserProfileParams{
			ID: "default", ProfileID: "owner", Name: "Default", PartitionHash: "1234567890abcdef1234",
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should preserve earlier rows and leave new browser fields null", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		const address = "https://shop.test/report?id=42#details"
		options := Options{HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir()}
		path, err := workspaceDatabasePath(options.HomeDir, options.WorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		previous, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
			stepper, err := store.NewMigrationStepper(ctx, db, MigrationStream())
			if err != nil {
				return err
			}
			if _, err := stepper.UpTo(ctx, 6); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO browser_tabs
				(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at)
				VALUES ('tab','owner','default','human','operator','{}',1,1)`); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO browser_artifacts
				(id,tab_id,profile_id,kind,filename,mime_type,digest,path,bytes,created_at,expires_at)
				VALUES ('download','tab','owner','download','a.txt','text/plain','hash','path',3,1,4)`); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO browser_journal_entries
				(id,tab_id,profile_id,actor_kind,actor_id,kind,url,summary,created_at)
				VALUES ('entry','tab','owner','human','operator','error','https://shop.test','Failed.',2)`); err != nil {
				return err
			}
			if _, err := stepper.UpTo(ctx, 7); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO browser_tabs
				(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at,background,last_url)
				VALUES ('report','owner','default','agent','session','{}',1,1,1,?)`, address); err != nil {
				return err
			}
			if _, err := stepper.UpTo(ctx, 8); err != nil {
				return err
			}
			if _, err = db.ExecContext(ctx, `INSERT INTO browser_tabs
				(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at,last_url_failed)
				VALUES ('retry','owner','default','human','operator','{}',1,1,1)`); err != nil {
				return err
			}
			if _, err := stepper.UpTo(ctx, 9); err != nil {
				return err
			}
			_, err = db.ExecContext(ctx, `INSERT INTO browser_tabs
   (id,profile_id,browser_profile,creator_kind,creator_id,owner_session_id,viewport_json,created_at,updated_at,requested_runtime,closed_at,background)
   VALUES ('closed','owner','default','agent','agent','child','{}',1,4,'desktop',4,1);
   INSERT INTO browser_login_requests (id,tab_id,profile_id,requester_actor_kind,requester_actor_id,
   reason,status,delivery_mode,created_at,deadline_at)
   VALUES ('login','closed','owner','agent','agent','approval','tab_closed','wake',1,3)`)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := previous.Close(); err != nil {
			t.Fatal(err)
		}
		db := openWorkspaceTestDB(ctx, t, options)
		status, err := store.Status(ctx, db.DB(), MigrationStream())
		if err != nil || status.Version != 11 || status.AppliedCount != 11 {
			t.Fatalf("workspace status = %+v, error = %v", status, err)
		}
		q := sqlcgen.New(db.DB())
		closed, err := db.GetBrowserTab(ctx, "owner", "closed")
		if err != nil || !closed.Closed || closed.ClosedAt.Int64 != 4 || closed.CloseReason != "" ||
			closed.HomeSessionID.Valid || closed.OwnerSessionID != "child" || closed.Revision != 1 || closed.Life != 1 ||
			closed.PositionJSON != "{}" || closed.RequestedRuntime != "desktop" || !closed.Background {
			t.Fatalf("upgraded tab = %+v, error = %v", closed, err)
		}
		login, err := db.GetBrowserLoginRequest(ctx, "owner", "login")
		if err != nil || login.CloseReason != "" || login.Status != "tab_closed" || login.Reason != "approval" {
			t.Fatalf("upgraded login = %+v, error = %v", login, err)
		}
		retry, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: "owner", ID: "retry"})
		if err != nil || retry.RequestedRuntime.Valid || !browserTab(retry).LastURLFailed {
			t.Fatalf("version eight tab after upgrade = %+v, error = %v", retry, err)
		}
		report, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: "owner", ID: "report"})
		if err != nil || report.LastUrlFailed.Valid || report.LastUrl != address {
			t.Fatalf("version seven tab after upgrade = %+v, error = %v", report, err)
		}
		if saved := browserTab(report); saved.LastURLFailed || !saved.Background || saved.LastURL != address {
			t.Fatalf("The upgrade changed the background tab = %+v", saved)
		}
		tab, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: "owner", ID: "tab"})
		if err != nil || tab.CreatorKind != "human" || tab.CreatorID != "operator" || tab.Background.Valid {
			t.Fatalf("tab after upgrade = %+v, error = %v", tab, err)
		}
		file, err := db.GetBrowserArtifact(ctx, "owner", "download")
		if err != nil || file.TabID != tab.ID || file.Filename != "a.txt" || file.Bytes != 3 || file.DismissedAt.Valid {
			t.Fatalf("download after upgrade = %+v, error = %v", file, err)
		}
		if err := db.DismissBrowserDownload(ctx, "owner", tab.ID, file.ID); err != nil {
			t.Fatal(err)
		}
		expired, err := db.GetBrowserArtifact(ctx, "owner", file.ID)
		if err != nil || expired.DismissedAt.Valid {
			t.Fatalf("expired download changed = %+v, error = %v", expired, err)
		}
		entry, err := q.GetBrowserJournalEntry(
			ctx,
			sqlcgen.GetBrowserJournalEntryParams{ProfileID: "owner", ID: "entry"},
		)
		if err != nil || entry.TabID != tab.ID || entry.Kind != "error" || entry.Summary != "Failed." ||
			entry.TabTitle.Valid || entry.ActorLabel.Valid || entry.Outcome.Valid || entry.ErrorCode.Valid {
			t.Fatalf("journal entry after upgrade = %+v, error = %v", entry, err)
		}
	})

	t.Run("Should prune only closed tabs before the profile cutoff", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openBrowserTestDB(t)
		for id, closed := range map[string]any{"old": 1, "recent": 2, "open": nil} {
			if _, err := db.ExecContext(ctx, `INSERT INTO browser_tabs
				(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at,closed_at)
				VALUES (?, 'a','default','human','operator','{}',1,1,?)`, id, closed); err != nil {
				t.Fatal(err)
			}
		}
		q := sqlcgen.New(db)
		for _, profile := range []string{"b", "a"} {
			n, err := q.PruneClosedBrowserTabs(ctx, sqlcgen.PruneClosedBrowserTabsParams{ProfileID: profile, Cutoff: 2})
			if err != nil || profile == "b" && n != 0 || profile == "a" && n != 1 {
				t.Fatalf("profile %s pruned %d tabs, error = %v", profile, n, err)
			}
		}
	})

	t.Run("Should roll back a reopen and all peer moves when a peer revision changes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openWorkspaceTestDB(ctx, t, Options{
			HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir(),
		})
		_, err := db.DB().ExecContext(ctx, `INSERT INTO browser_tabs
			(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at,position,closed_at)
			VALUES ('closed','a','default','human','operator','{}',1,1,1,2),
			('first','a','default','human','operator','{}',1,1,1,NULL),
			('second','a','default','human','operator','{}',1,1,2,NULL)`)
		if err != nil {
			t.Fatal(err)
		}
		read := func(id string) BrowserTab {
			t.Helper()
			tab, err := db.GetBrowserTab(ctx, "a", id)
			if err != nil {
				t.Fatal(err)
			}
			return tab
		}
		closed, first, second := read("closed"), read("first"), read("second")
		peers := []BrowserTab{first, second}
		peers[0].Position, peers[1].Position = 2, 3
		if err := db.SaveBrowserPlacements(ctx, "a", []BrowserTab{second}); err != nil {
			t.Fatal(err)
		}
		if err := db.ReopenBrowserTab(ctx, closed, peers); !errors.Is(err, ErrBrowserRevision) {
			t.Fatalf("Expected a stale peer revision, got %v.", err)
		}
		if read("closed") != closed || read("first") != first || read("second").Position != second.Position {
			t.Fatal("A failed reopen changed the closed tab or a peer.")
		}
	})

	t.Run("Should prune expired groups on a home move and skip cleanup on reorder", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openWorkspaceTestDB(ctx, t, Options{
			HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir(),
		})
		_, err := db.DB().ExecContext(ctx, `INSERT INTO browser_tab_groups
			(profile_id,home_session_id,creator_key,color,seq) VALUES
			('a','before','operator',0,0), ('a','expired','operator',0,0), ('a','recent','operator',0,0);
			INSERT INTO browser_tabs
			(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at,home_session_id,closed_at)
			VALUES ('moving','a','default','human','operator','{}',1,1,'before',NULL),
			('old','a','default','human','operator','{}',1,1,'expired',1),
			('closed','a','default','human','operator','{}',1,1,'recent',unixepoch('now') * 1000)`)
		if err != nil {
			t.Fatal(err)
		}
		row, err := db.GetBrowserTab(ctx, "a", "moving")
		if err != nil {
			t.Fatal(err)
		}
		row.Position, row.Pinned, row.Muted = 2, true, true
		if err := db.SaveBrowserPlacements(ctx, "a", []BrowserTab{row}); err != nil {
			t.Fatal(err)
		}
		groups, err := db.ListBrowserTabGroups(ctx, "a")
		if err != nil || len(groups) != 3 {
			t.Fatalf("Groups after reorder = %v, error = %v", groups, err)
		}
		row, err = db.GetBrowserTab(ctx, "a", "moving")
		if err != nil {
			t.Fatal(err)
		}
		row.HomeSessionID.String = "after"
		row.Group = BrowserTabGroup{HomeSessionID: "after", CreatorKey: "operator"}
		if err := db.SaveBrowserPlacements(ctx, "a", []BrowserTab{row}); err != nil {
			t.Fatal(err)
		}
		groups, err = db.ListBrowserTabGroups(ctx, "a")
		if err != nil || len(groups) != 2 || groups[0].HomeSessionID != "after" || groups[1].HomeSessionID != "recent" {
			t.Fatalf("Groups after move = %v, error = %v", groups, err)
		}
	})

	t.Run("Should preserve profile ownership on every browser table", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openBrowserTestDB(t)
		for _, tc := range []struct{ table, values string }{
			{"browser_profiles", `(profile_id,id,name,kind,partition_hash,created_at,updated_at)
				VALUES ('a','default','Default','persistent','hash',1,1)`},
			{"browser_tab_groups", `(profile_id,home_session_id,creator_key,color,seq) VALUES ('a','','operator',0,0)`},
			{"browser_tabs", `(id,profile_id,browser_profile,creator_kind,creator_id,viewport_json,created_at,updated_at)
				VALUES ('tab','a','default','human','operator','{}',1,1)`},
			{"browser_artifacts", `(id,profile_id,kind,filename,mime_type,digest,path,bytes,created_at,expires_at)
				VALUES ('art','a','annotation','a.png','image/png','digest','a.png',1,1,2)`},
			{"browser_journal_entries", `(id,tab_id,profile_id,actor_kind,actor_id,kind,url,summary,created_at)
				VALUES ('entry','tab','a','human','operator','navigate','url','summary',1)`},
			{"browser_recent_urls", `(profile_id,url,title,visited_at) VALUES ('a','url','title',1)`},
			{"browser_login_requests", `(id,tab_id,profile_id,requester_actor_kind,requester_actor_id,
				reason,status,delivery_mode,created_at,deadline_at)
				VALUES ('req','tab','a','session','actor','login','pending','inline',1,2)`},
		} {
			if _, err := db.ExecContext(ctx, "INSERT INTO "+tc.table+" "+tc.values); err != nil {
				t.Fatalf("insert %s: %v", tc.table, err)
			}
			_, err := db.ExecContext(ctx, "UPDATE "+tc.table+" SET profile_id = 'b'")
			if err == nil || !strings.Contains(err.Error(), "profile_owner_immutable") {
				t.Errorf("update %s owner error = %v", tc.table, err)
			}
		}
	})

	t.Run("Should save a tab independently of the retired workspace visit table", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openWorkspaceTestDB(
			ctx,
			t,
			Options{HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir()},
		)
		tab := BrowserTab{
			ID: "one", ProfileID: "a", BrowserProfile: "default", CreatorKind: "human", CreatorID: "operator",
			LastURL: "about:blank", TaintedSecretRefsJSON: "[]", ViewportJSON: "{}",
		}
		if err := db.SaveBrowserTab(ctx, tab, true); err != nil {
			t.Fatal(err)
		}
		_, err := db.DB().ExecContext(ctx, `CREATE TRIGGER reject_recent BEFORE INSERT ON browser_recent_urls
 BEGIN SELECT RAISE(ABORT, 'recent URL rejected'); END`)
		if err != nil {
			t.Fatal(err)
		}
		tab.LastURL = "https://example.org/"
		if err := db.SaveBrowserTab(ctx, tab, false); err != nil {
			t.Fatalf("save error = %v", err)
		}
		stored, err := db.GetBrowserTab(ctx, tab.ProfileID, tab.ID)
		if err != nil || stored.LastURL != tab.LastURL {
			t.Fatalf("stored URL = %q, error = %v", stored.LastURL, err)
		}
	})

	t.Run("Should isolate tab ownership and close only the requested loop run", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		q := sqlcgen.New(openBrowserTestDB(t))
		tab := sqlcgen.InsertBrowserTabParams{
			ID: "one", ProfileID: "a", BrowserProfile: "default", CreatorKind: "session",
			CreatorID: "agent", OwnerSessionID: "session", OwnerLoopRunID: "run", Autonomous: 1,
			TaintedSecretRefsJson: "[]", ViewportJson: "{}", PositionJson: "{}", Zoom: 1, ColorScheme: "system",
		}
		if err := q.InsertBrowserTab(ctx, tab); err != nil {
			t.Fatal(err)
		}
		tab.ID, tab.OwnerLoopRunID = "two", "other"
		if err := q.InsertBrowserTab(ctx, tab); err != nil {
			t.Fatal(err)
		}
		tab.ID, tab.ProfileID, tab.OwnerLoopRunID = "three", "b", "run"
		if err := q.InsertBrowserTab(ctx, tab); err != nil {
			t.Fatal(err)
		}
		if _, err := q.GetBrowserTab(
			ctx,
			sqlcgen.GetBrowserTabParams{ProfileID: "a", ID: "three"},
		); !errors.Is(
			err,
			sql.ErrNoRows,
		) {
			t.Fatalf("cross-profile read error = %v", err)
		}
		n, err := q.CloseLoopRunBrowserTabs(ctx, sqlcgen.CloseLoopRunBrowserTabsParams{
			ProfileID: "a", OwnerLoopRunID: "run", ClosedAt: sql.NullInt64{Int64: 42, Valid: true},
		})
		if err != nil || n != 1 {
			t.Fatalf("closed tabs = %d, error = %v", n, err)
		}
		for profile, id := range map[string]string{"a": "two", "b": "three"} {
			rows, err := q.ListOpenBrowserTabs(ctx, profile)
			if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].OwnerSessionID != "session" {
				t.Fatalf("open tabs for %s = %+v, error = %v", profile, rows, err)
			}
		}
	})

	t.Run("Should preserve journal entries when the associated artifact expires", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		q := sqlcgen.New(openBrowserTestDB(t))
		if err := q.InsertBrowserArtifact(ctx, sqlcgen.InsertBrowserArtifactParams{
			ID: "art", ProfileID: "a", Kind: "screenshot", Filename: "image.png", MimeType: "image/png",
		}); err != nil {
			t.Fatal(err)
		}
		entry := sqlcgen.InsertBrowserJournalEntryParams{
			ID: "entry", ProfileID: "b", TabID: "tab", ArtifactID: sql.NullString{String: "art", Valid: true},
		}
		if n, err := q.InsertBrowserJournalEntry(ctx, entry); err != nil || n != 0 {
			t.Fatalf("cross-profile artifact links = %d, error = %v", n, err)
		}
		entry.ProfileID = "a"
		if n, err := q.InsertBrowserJournalEntry(ctx, entry); err != nil || n != 1 {
			t.Fatalf("journal entries = %d, error = %v", n, err)
		}
		n, err := q.DeleteBrowserArtifact(ctx, sqlcgen.DeleteBrowserArtifactParams{ProfileID: "a", ID: "art"})
		if err != nil || n != 1 {
			t.Fatalf("deleted artifacts = %d, error = %v", n, err)
		}
		got, err := q.GetBrowserJournalEntry(ctx, sqlcgen.GetBrowserJournalEntryParams{ProfileID: "a", ID: "entry"})
		if err != nil || got.ArtifactID.Valid {
			t.Fatalf("journal entry = %+v, error = %v", got, err)
		}
	})

	t.Run("Should retain the latest 32 distinct URLs per profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		q := sqlcgen.New(openBrowserTestDB(t))
		for i := range 33 {
			if err := q.UpsertBrowserRecentURL(ctx, sqlcgen.UpsertBrowserRecentURLParams{
				ProfileID: "a", Url: fmt.Sprintf("https://example.org/%d", i), VisitedAt: int64(i),
			}); err != nil {
				t.Fatal(err)
			}
		}
		for _, profile := range []string{"a", "b"} {
			if err := q.UpsertBrowserRecentURL(ctx, sqlcgen.UpsertBrowserRecentURLParams{
				ProfileID: profile, Url: "https://example.org/1", VisitedAt: 50,
			}); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := q.ListBrowserRecentURLs(ctx, "a")
		if err != nil || len(rows) != 32 || rows[0].VisitedAt != 50 || rows[31].VisitedAt != 2 {
			t.Fatalf("recent URLs = %+v, error = %v", rows, err)
		}
	})

	t.Run("Should allow one pending login and preserve its first resolution and receipt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		q := sqlcgen.New(openBrowserTestDB(t))
		req := sqlcgen.InsertBrowserLoginRequestParams{
			ProfileID: "a", ID: "first", TabID: "tab", RequesterActorKind: "session", RequesterActorID: "agent",
			Reason: "sign in", DeliveryMode: "inline", CreatedAt: 1, DeadlineAt: 10,
		}
		if err := q.InsertBrowserLoginRequest(ctx, req); err != nil {
			t.Fatal(err)
		}
		req.ID = "second"
		if err := q.InsertBrowserLoginRequest(ctx, req); err == nil {
			t.Fatal("second pending login succeeded")
		}
		resolution := sqlcgen.ResolveBrowserLoginRequestParams{
			ProfileID: "a", ID: "first", Status: "completed", ResolvedAt: sql.NullInt64{Int64: 5, Valid: true},
		}
		if n, err := q.ResolveBrowserLoginRequest(ctx, resolution); err != nil || n != 1 {
			t.Fatalf("first resolution rows = %d, error = %v", n, err)
		}
		resolution.Status = "canceled"
		if n, err := q.ResolveBrowserLoginRequest(ctx, resolution); err != nil || n != 0 {
			t.Fatalf("second resolution rows = %d, error = %v", n, err)
		}
		if err := q.InsertBrowserLoginRequest(ctx, req); err != nil {
			t.Fatal(err)
		}
		ack := sqlcgen.AcknowledgeBrowserLoginRequestParams{ProfileID: "a", ID: "first"}
		if n, err := q.AcknowledgeBrowserLoginRequest(ctx, ack); err != nil || n != 1 {
			t.Fatalf("receipt rows = %d, error = %v", n, err)
		}
		late := sqlcgen.MarkBrowserLoginDeliveredParams{ProfileID: "a", ID: "first"}
		if n, err := q.MarkBrowserLoginDelivered(ctx, late); err != nil || n != 0 {
			t.Fatalf("late delivery rows = %d, error = %v", n, err)
		}
		got, err := q.GetBrowserLoginRequest(ctx, sqlcgen.GetBrowserLoginRequestParams{ProfileID: "a", ID: "first"})
		if err != nil || got.Status != "completed" || got.DeliveryState != "acknowledged" {
			t.Fatalf("resolved login = %+v, error = %v", got, err)
		}
	})
}

func openBrowserTestDB(t *testing.T) *sql.DB {
	t.Helper()
	return openWorkspaceTestDB(t.Context(), t, Options{
		HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir(),
	}).DB()
}
