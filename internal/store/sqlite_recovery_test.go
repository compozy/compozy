package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSQLiteUpgradeSource(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should retain exclusive access while copying committed WAL into a private independent database",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "live.db")
			seed := openSQLitePathForTest(t, path)
			if _, err := seed.ExecContext(
				t.Context(),
				"CREATE TABLE sentinel(id TEXT PRIMARY KEY, value TEXT)",
			); err != nil {
				t.Fatal(err)
			}
			if err := seed.Close(); err != nil {
				t.Fatal(err)
			}
			source, err := OpenSQLiteUpgradeSource(t.Context(), path, 50*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := source.Close(); err != nil {
					t.Errorf("close source: %v", err)
				}
			})
			for _, statement := range []string{
				"PRAGMA journal_mode = WAL",
				"PRAGMA wal_autocheckpoint = 0",
				"INSERT INTO sentinel(rowid,id,value) VALUES(42,'row','committed')",
			} {
				if _, err := source.conn.ExecContext(t.Context(), statement); err != nil {
					t.Fatal(err)
				}
			}
			wal, err := os.Stat(path + "-wal")
			if err != nil || wal.Size() == 0 {
				t.Fatalf("committed WAL = %v, %v", wal, err)
			}
			other, err := sql.Open(sqliteDriverName, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := other.Close(); err != nil {
					t.Errorf("close competing database: %v", err)
				}
			})
			assertFenced := func() {
				t.Helper()
				for _, statement := range []string{
					"SELECT * FROM sentinel",
					"INSERT INTO sentinel VALUES('intruder','lost')",
				} {
					if _, err := other.ExecContext(t.Context(), statement); !IsSQLiteBusy(err) {
						t.Fatalf("competing access = %v, want busy", err)
					}
				}
			}
			assertFenced()
			destination := filepath.Join(t.TempDir(), "copy.db")
			if err := source.Copy(t.Context(), destination); err != nil {
				t.Fatal(err)
			}
			assertFenced()
			assertSQLiteUpgradePrivateFile(t, destination)
			copyDB := openSQLitePathForTest(t, destination)
			var rowid int64
			var value string
			if err := copyDB.QueryRowContext(t.Context(), "SELECT rowid,value FROM sentinel").
				Scan(&rowid, &value); err != nil {
				t.Fatal(err)
			}
			if rowid != 42 || value != "committed" {
				t.Fatalf("copied row = %d, %q", rowid, value)
			}
			if _, err := copyDB.ExecContext(t.Context(), "UPDATE sentinel SET value='copy-only'"); err != nil {
				t.Fatal(err)
			}
			if err := source.Close(); err != nil {
				t.Fatal(err)
			}
			if err := other.QueryRowContext(t.Context(), "SELECT value FROM sentinel").Scan(&value); err != nil {
				t.Fatal(err)
			}
			if value != "committed" {
				t.Fatalf("live data changed: %q", value)
			}
		},
	)
	t.Run("Should refuse an existing holder and release every acquired handle after failure", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "live.db")
		holder := openSQLitePathForTest(t, path)
		for _, statement := range []string{
			"CREATE TABLE sentinel(value TEXT)",
			"BEGIN IMMEDIATE",
			"INSERT INTO sentinel VALUES('committed')",
		} {
			if _, err := holder.ExecContext(t.Context(), statement); err != nil {
				t.Fatal(err)
			}
		}
		source, err := OpenSQLiteUpgradeSource(t.Context(), path, 10*time.Millisecond)
		if source != nil {
			if closeErr := source.Close(); closeErr != nil {
				t.Errorf("close source: %v", closeErr)
			}
			t.Fatal("unexpected source")
		}
		if !IsSQLiteBusy(err) {
			t.Fatalf("open error = %v, want busy", err)
		}
		if _, err := holder.ExecContext(t.Context(), "COMMIT"); err != nil {
			t.Fatal(err)
		}
		if err := holder.Close(); err != nil {
			t.Fatal(err)
		}
		source, err = OpenSQLiteUpgradeSource(t.Context(), path, 50*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Errorf("close source: %v", err)
			}
		})
		destination := filepath.Join(t.TempDir(), "existing")
		if err := os.WriteFile(destination, []byte("preserve"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := source.Copy(t.Context(), destination); !errors.Is(err, os.ErrExist) {
			t.Fatalf("existing destination error = %v", err)
		}
		data, err := os.ReadFile(destination)
		if err != nil || string(data) != "preserve" {
			t.Fatalf("existing destination = %q, %v", data, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		failed := filepath.Join(t.TempDir(), "failed.db")
		if err := source.Copy(ctx, failed); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled copy = %v", err)
		}
		if _, err := os.Stat(failed); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("partial copy remains: %v", err)
		}
	})
}

func TestSQLiteUpgradePublication(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve committed WAL in a private backup before publishing in durable order", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		publisher := newSQLiteUpgradePublisher()
		var operations []string
		publisher.syncFile = func(path string) error {
			operations = append(operations, "sync-file:"+filepath.Base(path))
			return syncSQLiteUpgradeFile(path)
		}
		publisher.syncBackupFile = func(src *SQLiteUpgradeSource, path string) error {
			operations = append(operations, "sync-file:"+filepath.Base(path))
			return syncSQLiteUpgradeFileHoldingLock(src, path)
		}
		publisher.link = func(from, to string) error {
			operations = append(operations, "backup")
			return os.Link(from, to)
		}
		publisher.syncDir = func(path string) error {
			operations = append(operations, "sync-dir:"+filepath.Base(path))
			return syncSQLiteUpgradeDirectory(path)
		}
		publisher.rename = func(from, to string) error {
			operations = append(operations, "rename")
			return renameSQLiteUpgradeFile(from, to)
		}
		publisher.writeMarker = func(path string) error {
			operations = append(operations, "marker")
			return fileutil.AtomicWritePrivateFile(path, []byte("committed\n"))
		}
		if err := publisher.publish(t.Context(), source, copyPath, backupPath); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"sync-file:copy.db", "backup", "sync-file:" + filepath.Base(backupPath),
			"sync-dir:backups", "rename", "sync-dir:home", "marker",
		}
		if !slices.Equal(operations, want) {
			t.Fatalf("publication order = %v, want %v", operations, want)
		}
		assertSQLiteUpgradeValue(t, source.path, "upgraded")
		assertSQLiteUpgradeValue(t, backupPath, "committed WAL")
		for _, path := range []string{source.path, backupPath, backupPath + ".ok"} {
			assertSQLiteUpgradePrivateFile(t, path)
		}
		if _, err := os.Stat(copyPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("published copy still exists: %v", err)
		}
	})

	t.Run("Should distinguish precommit failures from committed durability warnings", func(t *testing.T) {
		t.Parallel()
		for _, stage := range []string{
			"sync_copy", "backup", "sync_backup", "sync_backup_directory",
			"rename", "sync_home_directory", "mark_backup",
		} {
			t.Run("Should preserve the commit boundary at "+stage, func(t *testing.T) {
				t.Parallel()
				source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
				publisher := newSQLiteUpgradePublisher()
				injected := syscall.ENOSPC
				publisher.syncFile = func(path string) error {
					if stage == "sync_copy" && path == copyPath ||
						stage == "sync_backup" && path == backupPath {
						return injected
					}
					return syncSQLiteUpgradeFile(path)
				}
				publisher.syncBackupFile = func(src *SQLiteUpgradeSource, path string) error {
					if stage == "sync_backup" && path == backupPath {
						return injected
					}
					return syncSQLiteUpgradeFileHoldingLock(src, path)
				}
				publisher.link = func(from, to string) error {
					if stage == "backup" {
						return injected
					}
					return os.Link(from, to)
				}
				publisher.syncDir = func(path string) error {
					if stage == "sync_backup_directory" && path == filepath.Dir(backupPath) ||
						stage == "sync_home_directory" && path == filepath.Dir(source.path) {
						return injected
					}
					return syncSQLiteUpgradeDirectory(path)
				}
				publisher.rename = func(from, to string) error {
					if stage == "rename" {
						return injected
					}
					return renameSQLiteUpgradeFile(from, to)
				}
				publisher.writeMarker = func(path string) error {
					if stage == "mark_backup" {
						return injected
					}
					return fileutil.AtomicWritePrivateFile(path, []byte("committed\n"))
				}
				err := publisher.publish(t.Context(), source, copyPath, backupPath)
				failure, ok := errors.AsType[*SQLiteUpgradeError](err)
				committed := stage == "sync_home_directory" || stage == "mark_backup"
				if !ok || !errors.Is(err, injected) || failure.Committed != committed ||
					failure.Code != SQLiteUpgradeDiskSpace {
					t.Fatalf("failure = %#v, %v; want typed disk failure committed=%t", failure, err, committed)
				}
				if committed && strings.Contains(err.Error(), "your data is unchanged") {
					t.Fatalf("committed failure advertised rollback: %v", err)
				}
				wantValue := "committed WAL"
				if committed {
					wantValue = "upgraded"
					assertSQLiteUpgradeValue(t, backupPath, "committed WAL")
					if stage == "sync_home_directory" {
						if _, okErr := os.Stat(
							backupPath + sqliteUpgradeBackupMarkerSuffix,
						); !errors.Is(okErr, os.ErrNotExist) {
							t.Fatalf(".ok marker must not be written before home directory sync succeeds: %v", okErr)
						}
					}
				} else if _, statErr := os.Stat(backupPath); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("uncommitted backup was not cleaned up: %v", statErr)
				}
				assertSQLiteUpgradeValue(t, source.path, wantValue)
			})
		}
	})

	t.Run("Should fall back to an independent byte copy only when linking is unavailable", func(t *testing.T) {
		t.Parallel()
		for _, reason := range []error{syscall.EXDEV, errors.ErrUnsupported} {
			t.Run("Should preserve a restore point after "+reason.Error(), func(t *testing.T) {
				t.Parallel()
				source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
				original, err := os.Stat(source.path)
				if err != nil {
					t.Fatal(err)
				}
				publisher := newSQLiteUpgradePublisher()
				publisher.link = func(from, to string) error {
					return &os.LinkError{Op: "link", Old: from, New: to, Err: reason}
				}
				if err := publisher.publish(t.Context(), source, copyPath, backupPath); err != nil {
					t.Fatal(err)
				}
				backup, err := os.Stat(backupPath)
				if err != nil || os.SameFile(original, backup) {
					t.Fatalf("backup = %v, %v; want an independent file", backup, err)
				}
				assertSQLiteUpgradePrivateFile(t, backupPath)
				assertSQLiteUpgradeValue(t, backupPath, "committed WAL")
				assertSQLiteUpgradeValue(t, source.path, "upgraded")
			})
		}
	})

	t.Run("Should refuse live sidecars without removing or replacing their bytes", func(t *testing.T) {
		t.Parallel()
		for _, suffix := range []string{"-wal", "-shm"} {
			t.Run("Should preserve nonempty "+suffix, func(t *testing.T) {
				t.Parallel()
				source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
				if err := source.Close(); err != nil {
					t.Fatal(err)
				}
				before, err := os.ReadFile(source.path)
				if err != nil {
					t.Fatal(err)
				}
				path := source.path + suffix
				if err := os.WriteFile(path, []byte("another holder"), 0o600); err != nil {
					t.Fatal(err)
				}
				failure, ok := errors.AsType[*SQLiteUpgradeError](source.Publish(t.Context(), copyPath, backupPath))
				if !ok || failure.Code != SQLiteUpgradeInUse || failure.Path != path || failure.Committed {
					t.Fatalf("publication failure = %#v, want noncommitted database_in_use", failure)
				}
				after, err := os.ReadFile(source.path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("live database changed: %v", err)
				}
				contents, err := os.ReadFile(path)
				if err != nil || string(contents) != "another holder" {
					t.Fatalf("sidecar = %q, %v", contents, err)
				}
			})
		}
	})

	t.Run("Should refuse aliased copies and preserve existing restore points", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		if err := source.Publish(t.Context(), source.path, backupPath); err == nil {
			t.Fatal("accepted the live database as its own replacement")
		}
		if err := os.MkdirAll(filepath.Dir(backupPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(backupPath, []byte("previous restore point"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := source.Publish(t.Context(), copyPath, backupPath); !errors.Is(err, os.ErrExist) {
			t.Fatalf("existing backup error = %v", err)
		}
		contents, err := os.ReadFile(backupPath)
		if err != nil || string(contents) != "previous restore point" {
			t.Fatalf("previous backup = %q, %v", contents, err)
		}
	})

	t.Run("Should refuse a copy with unclosed WAL state", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		copyDB := openSQLitePathForTest(t, copyPath)
		for _, statement := range []string{
			"PRAGMA journal_mode = WAL", "PRAGMA wal_autocheckpoint = 0",
			"INSERT INTO sentinel VALUES('unfolded copy')",
		} {
			if _, err := copyDB.ExecContext(t.Context(), statement); err != nil {
				t.Fatal(err)
			}
		}
		wal, err := os.Stat(copyPath + "-wal")
		if err != nil || wal.Size() == 0 {
			t.Fatalf("copy WAL = %v, %v; want committed pages outside the main file", wal, err)
		}
		failure, ok := errors.AsType[*SQLiteUpgradeError](source.Publish(t.Context(), copyPath, backupPath))
		if !ok || failure.Code != SQLiteUpgradeInUse || failure.Committed {
			t.Fatalf("publication failure = %#v, want a refused open copy", failure)
		}
		var count int
		if err := copyDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM sentinel").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 2 {
			t.Fatalf("open copy rows = %d, want preserved committed WAL", count)
		}
		if err := copyDB.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should retry from current live data after a refused rename", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		publisher := newSQLiteUpgradePublisher()
		publisher.rename = func(string, string) error { return os.ErrPermission }
		if err := publisher.publish(t.Context(), source, copyPath, backupPath); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("first publication = %v", err)
		}
		live := openSQLitePathForTest(t, source.path)
		if _, err := live.ExecContext(
			t.Context(), "UPDATE sentinel SET value = 'used after failed upgrade'",
		); err != nil {
			t.Fatal(err)
		}
		if err := live.Close(); err != nil {
			t.Fatal(err)
		}
		retry, err := OpenSQLiteUpgradeSource(t.Context(), source.path, 50*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := retry.Close(); err != nil {
				t.Errorf("close retried source: %v", err)
			}
		})
		retryPath := filepath.Join(filepath.Dir(copyPath), "retry.db")
		if err := retry.Copy(t.Context(), retryPath); err != nil {
			t.Fatal(err)
		}
		copyDB := openSQLitePathForTest(t, retryPath)
		if _, err := copyDB.ExecContext(t.Context(), "UPDATE sentinel SET value = 'upgraded on retry'"); err != nil {
			t.Fatal(err)
		}
		if err := copyDB.Close(); err != nil {
			t.Fatal(err)
		}
		if err := retry.Publish(t.Context(), retryPath, backupPath); err != nil {
			t.Fatal(err)
		}
		assertSQLiteUpgradeValue(t, source.path, "upgraded on retry")
		assertSQLiteUpgradeValue(t, backupPath, "used after failed upgrade")
	})

	t.Run("Should stop a canceled publication before rename and release the source", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		publisher := newSQLiteUpgradePublisher()
		publisher.syncDir = func(path string) error {
			cancel()
			return syncSQLiteUpgradeDirectory(path)
		}
		if err := publisher.publish(ctx, source, copyPath, backupPath); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled publication = %v", err)
		}
		assertSQLiteUpgradeValue(t, source.path, "committed WAL")
		if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("canceled backup remains: %v", err)
		}
	})

	t.Run("Should exclude a concurrent writer between sidecar check and rename", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		publisher := newSQLiteUpgradePublisher()
		var concurrentErr error
		publisher.beforeRename = func() error {
			if sqliteUpgradeCloseBeforeRename {
				return nil
			}
			db, err := sql.Open(sqliteDriverName, sqliteCheckpointDSN(source.path))
			if err != nil {
				return err
			}
			defer func() { _ = db.Close() }()
			_, concurrentErr = db.ExecContext(t.Context(), "UPDATE sentinel SET value = 'concurrent writer'")
			return nil
		}
		if err := publisher.publish(t.Context(), source, copyPath, backupPath); err != nil {
			t.Fatalf("publish() error = %v", err)
		}
		if !sqliteUpgradeCloseBeforeRename && (concurrentErr == nil || !IsSQLiteBusy(concurrentErr)) {
			t.Fatalf("concurrent writer before rename error = %v, want SQLITE_BUSY", concurrentErr)
		}
		assertSQLiteUpgradeValue(t, source.path, "upgraded")
		assertSQLiteUpgradeValue(t, backupPath, "committed WAL")
	})

	t.Run("Should abort close-before-rename publication if a writer commits before rename", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		publisher := newSQLiteUpgradePublisher()
		publisher.closeBeforeRename = true
		publisher.skipExclusiveHold = true
		publisher.beforeRename = func() error {
			db := openSQLitePathForTest(t, source.path)
			defer func() { _ = db.Close() }()
			_, err := db.ExecContext(t.Context(), "UPDATE sentinel SET value = 'raced writer'")
			return err
		}
		err := publisher.publish(t.Context(), source, copyPath, backupPath)
		failure, ok := errors.AsType[*SQLiteUpgradeError](err)
		if !ok || failure.Code != SQLiteUpgradeInUse || failure.Committed {
			t.Fatalf("raced publish error = %#v, %v; want uncommitted database_in_use", failure, err)
		}
		assertSQLiteUpgradeValue(t, source.path, "raced writer")
		if _, statErr := os.Stat(backupPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("aborted backup remains: %v", statErr)
		}
	})

	t.Run("Should fold WAL pooled copy to DELETE mode with zero sidecars across immutable read-only reopen", func(
		t *testing.T,
	) {
		t.Parallel()
		copyPath := filepath.Join(t.TempDir(), "copy.db")
		copyDB, err := OpenSQLiteDatabase(t.Context(), copyPath, nil)
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase() error = %v", err)
		}
		for _, stmt := range []string{
			"CREATE TABLE sentinel(value TEXT)",
			"INSERT INTO sentinel VALUES('folded-row')",
		} {
			if _, err := copyDB.ExecContext(t.Context(), stmt); err != nil {
				t.Fatalf("exec %q: %v", stmt, err)
			}
		}
		if walInfo, statErr := os.Stat(copyPath + "-wal"); statErr != nil || walInfo.Size() == 0 {
			t.Fatalf("expected non-empty -wal before fold, got %v, %v", walInfo, statErr)
		}
		if err := FoldAndCheckSQLiteUpgradeCopy(t.Context(), copyDB, copyPath); err != nil {
			t.Fatalf("FoldAndCheckSQLiteUpgradeCopy() error = %v", err)
		}
		if err := RequireSQLiteUpgradeSidecarsAbsent(copyPath, false); err != nil {
			t.Fatalf("sidecars remained after fold: %v", err)
		}
		roDB, err := OpenSQLiteImmutableReadOnly(t.Context(), copyPath)
		if err != nil {
			t.Fatalf("OpenSQLiteImmutableReadOnly() error = %v", err)
		}
		var got string
		if err := roDB.QueryRowContext(t.Context(), "SELECT value FROM sentinel").Scan(&got); err != nil {
			_ = roDB.Close()
			t.Fatalf("read folded copy: %v", err)
		}
		if err := roDB.Close(); err != nil {
			t.Fatalf("close immutable read-only handle: %v", err)
		}
		if got != "folded-row" {
			t.Fatalf("folded value = %q, want folded-row", got)
		}
		if err := RequireSQLiteUpgradeSidecarsAbsent(copyPath, false); err != nil {
			t.Fatalf("immutable read-only reopen recreated sidecars: %v", err)
		}
	})

	t.Run("Should exclude a second OS process writer across backup sync until publish rename", func(t *testing.T) {
		t.Parallel()
		source, copyPath, backupPath := seedSQLiteUpgradePublication(t)
		exe, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable() error = %v", err)
		}
		publisher := newSQLiteUpgradePublisher()
		var childOut []byte
		var childErr error
		publisher.beforeRename = func() error {
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestSQLiteUpgradeCrossProcessWriterHelper$")
			cmd.Env = append(
				os.Environ(),
				"COMPOZY_SQLITE_UPGRADE_WRITER_HELPER=1",
				"COMPOZY_SQLITE_UPGRADE_WRITER_DB="+source.path,
			)
			childOut, childErr = cmd.CombinedOutput()
			return nil
		}
		if err := publisher.publish(t.Context(), source, copyPath, backupPath); err != nil {
			t.Fatalf("publish() error = %v", err)
		}
		if childErr != nil {
			t.Fatalf("cross-process writer helper failed (lock was dropped or bypassed): %v\n%s", childErr, childOut)
		}
		assertSQLiteUpgradeValue(t, source.path, "upgraded")
		assertSQLiteUpgradeValue(t, backupPath, "committed WAL")
	})
}

func TestSQLiteUpgradeCrossProcessWriterHelper(t *testing.T) {
	if os.Getenv("COMPOZY_SQLITE_UPGRADE_WRITER_HELPER") != "1" {
		return
	}
	dbPath := os.Getenv("COMPOZY_SQLITE_UPGRADE_WRITER_DB")
	if dbPath == "" {
		t.Fatal("missing COMPOZY_SQLITE_UPGRADE_WRITER_DB")
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("stat target db %q: %v", dbPath, err)
	}
	db, err := sql.Open(sqliteDriverName, sqliteCheckpointDSN(dbPath))
	if err != nil {
		if runtime.GOOS == "windows" {
			return
		}
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()
	_, err = db.ExecContext(t.Context(), "UPDATE sentinel SET value = 'cross-process intruder'")
	if err == nil {
		t.Fatal("second OS process wrote to live DB while upgrade exclusive lock was supposed to hold")
	}
	if runtime.GOOS != "windows" && !IsSQLiteBusy(err) {
		t.Fatalf("second OS process error = %v, want SQLITE_BUSY", err)
	}
}

func TestSQLiteUpgradeDiskSpace(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		linked     bool
		withoutWAL bool
		short      bool
	}{
		{name: "Should admit the exact WAL-aware hard-link budget", linked: true},
		{name: "Should refuse one byte below the WAL-aware hard-link budget", linked: true, short: true},
		{name: "Should admit the exact budget including an independent backup"},
		{name: "Should refuse a backup copy with insufficient additional space", short: true},
		{name: "Should handle a source without WAL", linked: true, withoutWAL: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source, copyPath, backupPath := seedSQLiteUpgradeSource(t)
			if tc.withoutWAL {
				if _, err := source.conn.ExecContext(t.Context(), "PRAGMA journal_mode = DELETE"); err != nil {
					t.Fatal(err)
				}
			}
			databaseInfo, err := os.Stat(source.path)
			if err != nil {
				t.Fatal(err)
			}
			var walBytes int64
			if !tc.withoutWAL {
				walInfo, err := os.Stat(source.path + "-wal")
				if err != nil || walInfo.Size() == 0 {
					t.Fatalf("committed WAL fixture = %v, %v", walInfo, err)
				}
				walBytes = walInfo.Size()
			}
			required := 2 * (databaseInfo.Size() + walBytes)
			if !tc.linked {
				required += databaseInfo.Size()
			}
			link := os.Link
			if !tc.linked {
				link = func(string, string) error { return errors.ErrUnsupported }
			}
			err = source.checkDiskSpace(copyPath, backupPath, func(path string) (uint64, error) {
				if path != filepath.Dir(copyPath) && path != filepath.Dir(backupPath) {
					t.Fatalf("free-space path = %q, want copy or backup filesystem", path)
				}
				available := required
				if tc.short {
					available--
				}
				return uint64(available), nil
			}, link)
			if tc.short {
				failure, ok := errors.AsType[*SQLiteUpgradeError](err)
				if !ok || failure.Code != SQLiteUpgradeDiskSpace || failure.RequiredBytes != required ||
					failure.Committed || failure.Step != "disk_preflight" {
					t.Fatalf("preflight failure = %#v, %v; want %d required bytes", failure, err, required)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			assertSQLiteUpgradePreflightClean(t, source, copyPath, backupPath)
		})
	}

	t.Run("Should preserve the source and release probe files after filesystem failures", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			link bool
			err  error
			code string
		}{
			{
				name: "Should report disk exhaustion during the link probe", link: true,
				err: syscall.ENOSPC, code: SQLiteUpgradeDiskSpace,
			},
			{
				name: "Should retain a non-fallback link error", link: true,
				err: syscall.EIO, code: SQLiteUpgradeFailed,
			},
			{name: "Should retain free-space query errors", err: syscall.EIO, code: SQLiteUpgradeFailed},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				source, copyPath, backupPath := seedSQLiteUpgradeSource(t)
				link := os.Link
				if tc.link {
					link = func(string, string) error { return tc.err }
				}
				err := source.checkDiskSpace(copyPath, backupPath, func(string) (uint64, error) {
					if tc.link {
						t.Fatal("free-space query ran after the link probe failed")
					}
					return 0, tc.err
				}, link)
				failure, ok := errors.AsType[*SQLiteUpgradeError](err)
				if !ok || !errors.Is(err, tc.err) || failure.Code != tc.code || failure.Committed {
					t.Fatalf("preflight error = %#v, %v; want %s", failure, err, tc.code)
				}
				if !tc.link && failure.RequiredBytes <= 0 {
					t.Fatalf("preflight lost the calculated disk requirement: %#v", failure)
				}
				assertSQLiteUpgradePreflightClean(t, source, copyPath, backupPath)
			})
		}
	})

	t.Run("Should sum core and telemetry sizes in multi-source disk preflight", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		corePath := filepath.Join(dir, "compozy.db")
		telemetryPath := filepath.Join(dir, "compozy.db.telemetry.db")
		if err := os.WriteFile(corePath, bytes.Repeat([]byte("a"), 1024), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(telemetryPath, bytes.Repeat([]byte("b"), 2048), 0o600); err != nil {
			t.Fatal(err)
		}
		upgradeDir := filepath.Join(dir, "upgrade")
		backupsDir := filepath.Join(dir, "backups")
		wantRequired := int64(2 * (1024 + 2048))
		err := checkSQLiteUpgradeDiskSpace(
			[]string{corePath, telemetryPath},
			upgradeDir,
			backupsDir,
			func(string) (uint64, error) { return uint64(wantRequired - 1), nil },
			os.Link,
		)
		failure, ok := errors.AsType[*SQLiteUpgradeError](err)
		if !ok || failure.Code != SQLiteUpgradeDiskSpace || failure.RequiredBytes != wantRequired {
			t.Fatalf("multi-source error = %#v, want required=%d", failure, wantRequired)
		}
	})

	t.Run("Should check free space on cross-device backups directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		corePath := filepath.Join(dir, "compozy.db")
		if err := os.WriteFile(corePath, bytes.Repeat([]byte("a"), 4096), 0o600); err != nil {
			t.Fatal(err)
		}
		upgradeDir := filepath.Join(dir, "upgrade")
		backupsDir := filepath.Join(dir, "backups")
		err := checkSQLiteUpgradeDiskSpace(
			[]string{corePath},
			upgradeDir,
			backupsDir,
			func(path string) (uint64, error) {
				if path == backupsDir {
					return 4095, nil
				}
				return 1 << 30, nil
			},
			func(string, string) error { return syscall.EXDEV },
		)
		failure, ok := errors.AsType[*SQLiteUpgradeError](err)
		if !ok || failure.Code != SQLiteUpgradeDiskSpace ||
			failure.Path != backupsDir || failure.RequiredBytes != 4096 {
			t.Fatalf("cross-device backup space error = %#v, %v; want disk_space on backupsDir req=4096", failure, err)
		}
	})
}

func TestSQLiteUpgradeBackupsRetention(t *testing.T) {
	t.Parallel()

	t.Run("Should unlink live-matching and uncommitted backups before start", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		backups := filepath.Join(home, "backups")
		if err := os.MkdirAll(backups, 0o700); err != nil {
			t.Fatal(err)
		}
		live := filepath.Join(home, "compozy.db")
		if err := os.WriteFile(live, []byte("live"), 0o600); err != nil {
			t.Fatal(err)
		}
		linkedBackup := filepath.Join(backups, "compozy-00236-20261201T000000Z.db")
		if err := os.Link(live, linkedBackup); err != nil {
			t.Fatal(err)
		}
		uncommitted := filepath.Join(backups, "compozy-00236-20261202T000000Z.db")
		if err := os.WriteFile(uncommitted, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
		committed := filepath.Join(backups, "compozy-00235-20261203T000000Z.db")
		if err := os.WriteFile(committed, []byte("good"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := WriteSQLiteUpgradeBackupMarker(committed + ".ok"); err != nil {
			t.Fatal(err)
		}
		manual := filepath.Join(backups, "antes-do-upgrade.db")
		if err := os.WriteFile(manual, []byte("operator manual backup"), 0o600); err != nil {
			t.Fatal(err)
		}
		manualCustom := filepath.Join(backups, "compozy-manual.db")
		if err := os.WriteFile(manualCustom, []byte("operator custom backup"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CleanSQLiteUpgradeBackupsBeforeStart(backups, live); err != nil {
			t.Fatal(err)
		}
		for _, gone := range []string{linkedBackup, uncommitted} {
			if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stale backup %s still exists: %v", filepath.Base(gone), err)
			}
		}
		for _, kept := range []string{committed, committed + ".ok", manual, manualCustom} {
			if _, err := os.Stat(kept); err != nil {
				t.Fatalf("preserved backup %s missing: %v", filepath.Base(kept), err)
			}
		}
	})

	t.Run("Should retain only the two newest committed backups while preserving manual backups", func(t *testing.T) {
		t.Parallel()
		backups := filepath.Join(t.TempDir(), "backups")
		if err := os.MkdirAll(backups, 0o700); err != nil {
			t.Fatal(err)
		}
		manual := filepath.Join(backups, "antes-do-upgrade.db")
		if err := os.WriteFile(manual, []byte("manual"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := WriteSQLiteUpgradeBackupMarker(manual + ".ok"); err != nil {
			t.Fatal(err)
		}
		oldStamp := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := os.Chtimes(manual+".ok", oldStamp, oldStamp); err != nil {
			t.Fatal(err)
		}
		names := []string{
			"compozy-00234-20261201T000000Z.db",
			"compozy-00235-20261202T000000Z.db",
			"compozy-00236-20261203T000000Z.db",
		}
		baseTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		for i, name := range names {
			dbPath := filepath.Join(backups, name)
			if err := os.WriteFile(dbPath, []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dbPath+".telemetry.db", []byte("tel"), 0o600); err != nil {
				t.Fatal(err)
			}
			marker := dbPath + ".ok"
			if err := WriteSQLiteUpgradeBackupMarker(marker); err != nil {
				t.Fatal(err)
			}
			stamp := baseTime.Add(time.Duration(i) * time.Hour)
			if err := os.Chtimes(marker, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		if err := PruneSQLiteUpgradeBackups(backups, 2); err != nil {
			t.Fatal(err)
		}
		oldest := filepath.Join(backups, names[0])
		for _, gone := range []string{oldest, oldest + ".ok", oldest + ".telemetry.db"} {
			if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("pruned backup file %s still exists: %v", filepath.Base(gone), err)
			}
		}
		for _, name := range names[1:] {
			if _, err := os.Stat(filepath.Join(backups, name+".ok")); err != nil {
				t.Fatalf("retained backup %s missing: %v", name, err)
			}
		}
		for _, kept := range []string{manual, manual + ".ok"} {
			if _, err := os.Stat(kept); err != nil {
				t.Fatalf("operator manual backup %s was pruned: %v", filepath.Base(kept), err)
			}
		}
	})
}

func assertSQLiteUpgradePreflightClean(t *testing.T, source *SQLiteUpgradeSource, copyPath, backupPath string) {
	t.Helper()
	for _, directory := range []string{filepath.Dir(copyPath), filepath.Dir(backupPath)} {
		entries, err := os.ReadDir(directory)
		if err != nil || len(entries) != 0 {
			t.Fatalf("preflight left files in %s: %v, %v", directory, entries, err)
		}
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	assertSQLiteUpgradeValue(t, source.path, "committed WAL")
}

func seedSQLiteUpgradeSource(t *testing.T) (*SQLiteUpgradeSource, string, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(filepath.Join(home, "upgrade"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "live.db")
	db := openSQLitePathForTest(t, path)
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE sentinel(value TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	source, err := OpenSQLiteUpgradeSource(t.Context(), path, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := source.Close(); err != nil {
			t.Errorf("close upgrade source: %v", err)
		}
	})
	for _, statement := range []string{
		"PRAGMA journal_mode = WAL", "PRAGMA wal_autocheckpoint = 0",
		"INSERT INTO sentinel(value) VALUES('committed WAL')",
	} {
		if _, err := source.conn.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	return source, filepath.Join(home, "upgrade", "copy.db"),
		filepath.Join(home, "backups", "compozy-00198-20261106T000000Z.db")
}

func seedSQLiteUpgradePublication(t *testing.T) (*SQLiteUpgradeSource, string, string) {
	t.Helper()
	source, copyPath, backupPath := seedSQLiteUpgradeSource(t)
	if err := source.CheckDiskSpace(copyPath, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := source.Copy(t.Context(), copyPath); err != nil {
		t.Fatal(err)
	}
	copyDB := openSQLitePathForTest(t, copyPath)
	if _, err := copyDB.ExecContext(t.Context(), "UPDATE sentinel SET value = 'upgraded'"); err != nil {
		t.Fatal(err)
	}
	if err := copyDB.Close(); err != nil {
		t.Fatal(err)
	}
	return source, copyPath, backupPath
}

func assertSQLiteUpgradeValue(t *testing.T, path, want string) {
	t.Helper()
	db, err := OpenSQLiteReadPool(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close read-back: %v", err)
		}
	}()
	var value string
	if err := db.QueryRowContext(t.Context(), "SELECT value FROM sentinel").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != want {
		t.Fatalf("database %s contains %q, want %q", filepath.Base(path), value, want)
	}
}

func assertSQLiteUpgradePrivateFile(t *testing.T, path string) {
	t.Helper()
	file, err := fileutil.OpenRegularFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Errorf("close private file: %v", err)
		}
	}()
	if err := fileutil.CheckPrivateFile(file); err != nil {
		t.Fatalf("private file %s: %v", filepath.Base(path), err)
	}
}

func TestOpenSQLiteDatabaseRecoveryContract(t *testing.T) {
	t.Parallel()

	t.Run("Should classify corruption without mutating database family files", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dbPath := filepath.Join(t.TempDir(), "corrupt.db")
		family := map[string][]byte{
			dbPath:          []byte("not a sqlite database"),
			dbPath + "-wal": []byte("preserve wal companion"),
			dbPath + "-shm": []byte("preserve shm companion"),
		}
		for path, contents := range family {
			if err := os.WriteFile(path, contents, 0o600); err != nil {
				t.Fatalf("WriteFile(%s) error = %v", filepath.Base(path), err)
			}
		}

		db, err := OpenSQLiteDatabase(ctx, dbPath, nil)
		if db != nil {
			if closeErr := db.Close(); closeErr != nil {
				t.Fatalf("Close(unexpected database) error = %v", closeErr)
			}
			t.Fatal("OpenSQLiteDatabase(corrupt) database is non-nil, want nil")
		}
		if !errors.Is(err, ErrSQLiteCorrupt) {
			t.Fatalf("OpenSQLiteDatabase(corrupt) error = %v, want ErrSQLiteCorrupt", err)
		}

		corruptionErr, corruptionErrMatched := errors.AsType[*SQLiteCorruptionError](err)
		if !corruptionErrMatched {
			t.Fatalf("OpenSQLiteDatabase(corrupt) error = %T, want *SQLiteCorruptionError", err)
		}
		if corruptionErr.Path != dbPath {
			t.Fatalf("SQLiteCorruptionError.Path = %q, want %q", corruptionErr.Path, dbPath)
		}

		for path, want := range family {
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatalf("ReadFile(%s) error = %v", filepath.Base(path), readErr)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("ReadFile(%s) = %q, want preserved %q", filepath.Base(path), got, want)
			}
		}
		matches, globErr := filepath.Glob(dbPath + ".corrupt.*")
		if globErr != nil {
			t.Fatalf("Glob(corrupt files) error = %v", globErr)
		}
		if len(matches) != 0 {
			t.Fatalf("corrupt quarantine files = %v, want none", matches)
		}
	})

	t.Run("Should keep the corruption probe coordinated with live WAL writes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dbPath := filepath.Join(t.TempDir(), "live-wal.db")
		writer, err := OpenSQLiteDatabase(ctx, dbPath, func(ctx context.Context, db *sql.DB) error {
			return executeTestSchema(ctx, db, []string{
				`CREATE TABLE sentinel (id TEXT PRIMARY KEY, value TEXT NOT NULL);`,
				`INSERT INTO sentinel (id, value) VALUES ('row-1', 'alpha');`,
			})
		})
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(writer) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := writer.Close(); closeErr != nil {
				t.Errorf("Close(writer) error = %v", closeErr)
			}
		})
		if err := Checkpoint(ctx, writer); err != nil {
			t.Fatalf("Checkpoint(initial state) error = %v", err)
		}

		probe, err := sql.Open(sqliteDriverName, sqliteReadOnlyDSN(dbPath))
		if err != nil {
			t.Fatalf("Open(probe) error = %v", err)
		}
		probe.SetMaxOpenConns(1)
		probe.SetMaxIdleConns(1)
		t.Cleanup(func() {
			if closeErr := probe.Close(); closeErr != nil {
				t.Errorf("Close(probe) error = %v", closeErr)
			}
		})

		var value string
		if err := probe.QueryRowContext(ctx, `SELECT value FROM sentinel WHERE id = 'row-1'`).
			Scan(&value); err != nil {
			t.Fatalf("QueryRowContext(probe initial value) error = %v", err)
		}
		if value != "alpha" {
			t.Fatalf("probe initial value = %q, want alpha", value)
		}

		if _, err := writer.ExecContext(
			ctx,
			`UPDATE sentinel SET value = 'beta' WHERE id = 'row-1'`,
		); err != nil {
			t.Fatalf("ExecContext(update live database) error = %v", err)
		}
		if err := Checkpoint(ctx, writer); err != nil {
			t.Fatalf("Checkpoint(updated state) error = %v", err)
		}

		if err := probe.QueryRowContext(ctx, `SELECT value FROM sentinel WHERE id = 'row-1'`).
			Scan(&value); err != nil {
			t.Fatalf("QueryRowContext(probe updated value) error = %v", err)
		}
		if value != "beta" {
			t.Fatalf("probe updated value = %q, want beta", value)
		}
	})

	t.Run("Should not quarantine healthy database after malformed initialization error", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dbPath := filepath.Join(t.TempDir(), "healthy.db")
		db, err := OpenSQLiteDatabase(ctx, dbPath, func(ctx context.Context, db *sql.DB) error {
			return executeTestSchema(ctx, db, []string{
				`CREATE TABLE IF NOT EXISTS sentinel (id TEXT PRIMARY KEY, value TEXT NOT NULL);`,
				`INSERT INTO sentinel (id, value) VALUES ('row-1', 'alpha');`,
			})
		})
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(seed) error = %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("Close(seed) error = %v", err)
		}

		initErr := errors.New("malformed config")
		db, err = OpenSQLiteDatabase(ctx, dbPath, func(context.Context, *sql.DB) error {
			return initErr
		})
		if err == nil {
			if db != nil {
				if closeErr := db.Close(); closeErr != nil {
					t.Fatalf("Close(unexpected) error = %v", closeErr)
				}
			}
			t.Fatal("OpenSQLiteDatabase(init fail) error = nil, want initialization error")
		}
		if !errors.Is(err, initErr) {
			t.Fatalf("OpenSQLiteDatabase(init fail) error = %v, want %v", err, initErr)
		}
		if errors.Is(err, ErrSQLiteCorrupt) {
			t.Fatalf("OpenSQLiteDatabase(init fail) error = %v, want non-corruption classification", err)
		}
		matches, err := filepath.Glob(dbPath + ".corrupt.*")
		if err != nil {
			t.Fatalf("Glob(corrupt files) error = %v", err)
		}
		if len(matches) != 0 {
			t.Fatalf("corrupt quarantine files = %v, want none", matches)
		}

		reopened, err := OpenSQLiteDatabase(ctx, dbPath, nil)
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(); closeErr != nil {
				t.Errorf("Close(reopen) error = %v", closeErr)
			}
		})

		var value string
		if err := reopened.QueryRowContext(ctx, `SELECT value FROM sentinel WHERE id = 'row-1'`).
			Scan(&value); err != nil {
			t.Fatalf("QueryRowContext(sentinel) error = %v", err)
		}
		if value != "alpha" {
			t.Fatalf("sentinel value = %q, want alpha", value)
		}
	})
}

func TestCloseSQLiteAfterError(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve both the primary and cleanup failures", func(t *testing.T) {
		t.Parallel()

		primaryErr := errors.New("initialization failed")
		closeErr := errors.New("close failed")
		closer := &sqliteFailureCloser{err: closeErr}

		got := closeSQLiteAfterError(closer, primaryErr, "test database after initialization failure")
		if !errors.Is(got, primaryErr) || !errors.Is(got, closeErr) {
			t.Fatalf("closeSQLiteAfterError() error = %v, want both primary and close failures", got)
		}
		if !closer.closed {
			t.Fatal("closeSQLiteAfterError() did not close the database handle")
		}
	})
}

type sqliteFailureCloser struct {
	err    error
	closed bool
}

func (c *sqliteFailureCloser) Close() error {
	c.closed = true
	return c.err
}

func TestSQLiteUnicodeSearch(t *testing.T) {
	t.Parallel()

	t.Run("Should register Unicode search before any connection opens", func(t *testing.T) {
		t.Parallel()
		db := openSQLitePathForTest(t, filepath.Join(t.TempDir(), "unicode.db"))
		var got string
		if err := db.QueryRowContext(t.Context(), `SELECT compozy_unicode_lower(?)`, "ÁRVORE").Scan(&got); err != nil {
			t.Fatalf("query Unicode lowercase on a direct connection: %v", err)
		}
		if got != "árvore" {
			t.Fatalf("Unicode lowercase = %q, want árvore", got)
		}
	})
}
