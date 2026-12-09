package swarm

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/config"
)

func closeStore(t *testing.T, db *swarmStore) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStoreMigration(t *testing.T) {
	t.Parallel()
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
