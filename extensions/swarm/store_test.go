package swarm

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/pressly/goose/v3"
)

func closeStore(t *testing.T, db *swarmStore) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStoreMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should serialize one workspace's open independently of other workspaces", testStoreOpenScopes)
	t.Run("Should preserve legacy messages and cursors during the messaging upgrade", testMessageStoreUpgrade)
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
