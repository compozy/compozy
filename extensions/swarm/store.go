package swarm

import (
	"context"
	"database/sql"
	"embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"hash/maphash"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/config"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // Register the SQLite driver for database/sql.
)

const (
	schemaHead   = 6
	databaseName = "swarm.db"
)

var errSchemaAhead = errors.New("swarm database schema_ahead")

//go:embed migrations/*.sql
var migrations embed.FS

type stores struct {
	paths   config.HomePaths
	profile string
	mu      sync.Mutex
	opened  map[string]*swarmStore
	closed  bool
}

type swarmStore struct {
	*sql.DB
	readOnly bool
	dir      string
	gateSeed maphash.Seed
	gates    [64]chan struct{}
}

// lockLifecycle fences host prompt admission against lifecycle transitions. Keep it
// cancellable because a host stop can cancel a member waiting inside a tool call.
func (s *swarmStore) lockLifecycle(ctx context.Context, id string) (func(), error) {
	gate := s.gates[maphash.String(s.gateSeed, id)%uint64(len(s.gates))]
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *stores) open(ctx context.Context, workspace string) (*swarmStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sql.ErrConnDone
	}
	if db := s.opened[workspace]; db != nil {
		return db, nil
	}
	dir, err := s.paths.ExtensionDataPath(Name, workspace, s.profile)
	if err != nil {
		return nil, err
	}
	db, err := openStore(ctx, dir)
	if err != nil {
		return nil, err
	}
	if !db.readOnly {
		if err := recoverWakeReservations(ctx, db); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	s.opened[workspace] = db
	return db, nil
}

func (s *stores) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	var err error
	for _, db := range s.opened {
		err = errors.Join(err, db.Close())
	}
	return err
}

func openStore(ctx context.Context, dir string) (*swarmStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create swarm data directory: %w", err)
	}
	path := filepath.Join(dir, databaseName)
	readOnly, err := inspectStore(ctx, path)
	if err != nil {
		return nil, err
	}
	db, err := openSQLite(path, readOnly)
	if err != nil {
		return nil, err
	}
	if !readOnly {
		if err := migrateStore(ctx, db); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	result := &swarmStore{DB: db, readOnly: readOnly, dir: dir, gateSeed: maphash.MakeSeed()}
	for i := range result.gates {
		result.gates[i] = make(chan struct{}, 1)
	}
	return result, nil
}

func openSQLite(path string, readOnly bool) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	filename := url.URL{Scheme: "file", Path: path}
	query := filename.Query()
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "foreign_keys(1)")
	if readOnly {
		query.Set("mode", "ro")
	} else {
		query.Set("_txlock", "immediate")
	}
	filename.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", filename.String())
	if err != nil {
		return nil, fmt.Errorf("open swarm SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func inspectStore(ctx context.Context, path string) (readOnly bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	db, err := openSQLite(path, true)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var versionTable bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'schema_version'
	)`).Scan(&versionTable); err != nil {
		return false, fmt.Errorf("read swarm schema: %w", err)
	}
	if versionTable {
		var version int
		err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version_id), 0) FROM schema_version").Scan(&version)
		if err != nil {
			return false, fmt.Errorf("read swarm schema version: %w", err)
		}
		if version > schemaHead {
			return false, fmt.Errorf("%w: found %d, supported %d", errSchemaAhead, version, schemaHead)
		}
	}
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return false, fmt.Errorf("check swarm database integrity: %w", err)
	}
	if integrity != "ok" {
		slog.WarnContext(ctx, "Swarm database opened read-only after integrity check failure", "path", path)
	}
	return integrity != "ok", nil
}

func migrateStore(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return fmt.Errorf("enable swarm WAL: %w", err)
	}
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, files, goose.WithTableName("schema_version"))
	if err != nil {
		return fmt.Errorf("prepare swarm migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate swarm database: %w", err)
	}
	return nil
}

func (s *swarmStore) write(ctx context.Context, apply func(*sql.Tx) error) (err error) {
	if s.readOnly {
		return failure(codeSwarmState, "Swarm database is read-only after an integrity check failure.", nil)
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err := apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type rowQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type messageDraft struct {
	author    string
	role      string
	kind      string
	body      string
	mention   string
	mentions  []string
	cites     []int
	captures  []captureInput
	requestID string
}

func appendMessage(ctx context.Context, tx *sql.Tx, swarmID string, message messageDraft) (seq int, err error) {
	if message.mention != "" {
		message.mentions = []string{message.mention}
	}
	mentions, err := jsonv2.Marshal(message.mentions)
	if err != nil {
		return 0, err
	}
	cites, err := jsonv2.Marshal(message.cites)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO messages
		(swarm_id, seq, author_name, author_kind, kind, text, mentions_json, cites_json, request_id)
		SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, NULLIF(?, '')
		FROM messages WHERE swarm_id = ? RETURNING seq`,
		swarmID, message.author, message.role, message.kind, message.body, string(mentions), string(cites),
		message.requestID, swarmID).Scan(&seq)
	return seq, err
}

func appendSystemMessage(ctx context.Context, tx *sql.Tx, swarmID, body string) error {
	_, err := appendMessage(ctx, tx, swarmID, messageDraft{author: system, role: system, kind: system, body: body})
	return err
}
