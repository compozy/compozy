//go:build integration

package remotetest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	atlasmigrate "ariga.io/atlas/sql/migrate"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

const legacyGlobalTail = "00218_schema.sql" // v0.7.8

var (
	sqliteHeaderPrefix        = []byte("SQLite format 3\x00")
	legacyGlobalTemplateMu    sync.Mutex
	legacyGlobalTemplateCache []byte
)

func OpenLegacyGlobalDB(ctx context.Context, filename string) (*sql.DB, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	cleanPath := strings.TrimSpace(filename)
	if cleanPath != "" {
		if _, err := os.Stat(cleanPath); errors.Is(err, os.ErrNotExist) {
			template, err := legacyGlobalTemplateBytes(ctx)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(cleanPath), 0o755); err != nil {
				return nil, fmt.Errorf("create legacy global db dir: %w", err)
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				if err := os.Remove(cleanPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
					return nil, fmt.Errorf("remove stale legacy sidecar %q: %w", cleanPath+suffix, err)
				}
			}
			if err := os.WriteFile(cleanPath, template, 0o600); err != nil {
				return nil, fmt.Errorf("write legacy global db template: %w", err)
			}
			return store.OpenSQLiteDatabase(ctx, cleanPath, func(ctx context.Context, db *sql.DB) error {
				return seedLegacyTelemetry(ctx, db, cleanPath)
			})
		}
	}
	return store.OpenSQLiteDatabase(ctx, filename, func(ctx context.Context, db *sql.DB) error {
		stream, _, err := legacyGlobalStream()
		if err != nil {
			return err
		}
		if err := store.Apply(ctx, db, stream); err != nil {
			return err
		}
		return seedLegacyTelemetry(ctx, db, filename)
	})
}

func legacyGlobalTemplateBytes(ctx context.Context) (_ []byte, retErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	legacyGlobalTemplateMu.Lock()
	defer legacyGlobalTemplateMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(legacyGlobalTemplateCache) > 0 {
		return legacyGlobalTemplateCache, nil
	}
	stream, key, err := legacyGlobalStream()
	if err != nil {
		return nil, err
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("locate legacy global cache: %w", err)
	}
	cacheDir := filepath.Join(root, "compozy", "test", "legacy-global")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, fmt.Errorf("create legacy global cache: %w", err)
	}
	cachePath := filepath.Join(cacheDir, key+".db")
	if cached := readLegacyGlobalTemplate(ctx, cachePath); cached != nil {
		legacyGlobalTemplateCache = cached
		return legacyGlobalTemplateCache, nil
	}

	dir, err := os.MkdirTemp("", "compozy-legacy-global-seed-*")
	if err != nil {
		return nil, fmt.Errorf("create legacy global seed dir: %w", err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("remove legacy global seed dir: %w", rmErr))
		}
	}()

	templatePath := filepath.Join(dir, store.GlobalDatabaseName)
	db, err := store.OpenSQLiteDatabase(ctx, templatePath, func(ctx context.Context, db *sql.DB) error {
		return store.Apply(ctx, db, stream)
	})
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return nil, errors.Join(fmt.Errorf("checkpoint legacy global seed: %w", err), db.Close())
	}
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = DELETE"); err != nil {
		return nil, errors.Join(fmt.Errorf("fold legacy global seed journal: %w", err), db.Close())
	}
	if err := db.Close(); err != nil {
		return nil, fmt.Errorf("close legacy global seed: %w", err)
	}
	data, err := os.ReadFile(templatePath)
	if err != nil {
		return nil, fmt.Errorf("read legacy global seed: %w", err)
	}
	publishLegacyGlobalTemplateCache(cachePath, data)
	legacyGlobalTemplateCache = data
	return legacyGlobalTemplateCache, nil
}

// readLegacyGlobalTemplate ignores corrupt files so a later migration never
// receives a partial seed. Publishers replace the file with an atomic rename.
func readLegacyGlobalTemplate(ctx context.Context, cachePath string) []byte {
	before, err := os.Stat(cachePath)
	if err != nil || !before.Mode().IsRegular() {
		return nil
	}
	data, err := os.ReadFile(cachePath)
	if err != nil || !bytes.HasPrefix(data, sqliteHeaderPrefix) {
		return nil
	}
	db, err := store.OpenSQLiteImmutableReadOnly(ctx, cachePath)
	if err != nil {
		return nil
	}
	var result string
	err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result)
	if closeErr := db.Close(); closeErr != nil || err != nil || result != "ok" {
		return nil
	}
	after, err := os.Stat(cachePath)
	if err != nil || !os.SameFile(before, after) {
		return nil
	}
	return data
}

func publishLegacyGlobalTemplateCache(cachePath string, data []byte) {
	tmp, err := os.CreateTemp(filepath.Dir(cachePath), "compozy-legacy-global-tmp-*")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, cachePath); err != nil {
		_ = os.Remove(tmpPath)
	}
}

// The released schema already relocated telemetry and recorded an identity in both databases.
func seedLegacyTelemetry(ctx context.Context, db *sql.DB, filename string) (err error) {
	identity, err := store.NewID("telemetry")
	if err != nil {
		return err
	}
	target, err := telemetrydb.Open(ctx, telemetrydb.Path(filename))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, target.Close(context.WithoutCancel(ctx))) }()
	if _, err := db.ExecContext(ctx, `INSERT INTO app_metadata(key, value, updated_at)
		VALUES ('store.telemetry_identity', ?, ?)`, identity, store.FormatTimestamp(time.Now().UTC())); err != nil {
		return err
	}
	_, err = target.DB().ExecContext(ctx, "INSERT INTO telemetry_identity(singleton, identity) VALUES (1, ?)", identity)
	return err
}

func legacyGlobalStream() (store.MigrationStream, string, error) {
	stream := globaldb.MigrationStream()
	stream.Bootstrap = nil
	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		return stream, "", err
	}
	files := fstest.MapFS{}
	dir := &atlasmigrate.MemDir{}
	for _, entry := range entries {
		name := entry.Name()
		if name > legacyGlobalTail {
			break
		}
		file := path.Join(stream.Dir, name)
		data, err := fs.ReadFile(stream.FS, file)
		if err != nil {
			return stream, "", err
		}
		if err := dir.WriteFile(name, data); err != nil {
			return stream, "", err
		}
		files[file] = &fstest.MapFile{Data: data}
	}
	sum, err := dir.Checksum()
	if err != nil {
		return stream, "", err
	}
	sumBytes, err := sum.MarshalText()
	if err != nil {
		return stream, "", err
	}
	files[path.Join(stream.Dir, atlasmigrate.HashFileName)] = &fstest.MapFile{Data: sumBytes}
	stream.FS = files
	digest := sha256.Sum256(sumBytes)
	return stream, hex.EncodeToString(digest[:8]), nil
}
