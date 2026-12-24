package swarm

import (
	"context"
	"database/sql"
	"embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/config"
	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"
)

const (
	schemaHead   = 22
	databaseName = "swarm.db"
)

var errSchemaAhead = errors.New("swarm database schema_ahead")

//go:embed migrations/*.sql
var migrations embed.FS

type stores struct {
	options  *runtimeOptions
	paths    config.HomePaths
	profile  string
	mu       sync.Mutex
	opening  swarmLocks
	inFlight sync.WaitGroup
	opened   map[string]*swarmStore
	closed   bool
}

type swarmStore struct {
	*sql.DB
	options      *runtimeOptions
	readOnly     bool
	dir          string
	gates        swarmLocks
	controls     swarmLocks
	retirements  swarmLocks
	assets       swarmLocks
	hostBudget   hostRequestBudget
	panelUsage   panelUsageCache
	usageRetries usageRetries
	panelSearch  panelSearchCache
	// lastTurnReads maps a turnCycle to the last unreportedTurn that it asked for.
	lastTurnReads sync.Map
}

// lockLifecycle fences host prompt admission against lifecycle transitions. Keep it
// cancellable because a host stop can cancel a member waiting inside a tool call.
func (s *swarmStore) lockLifecycle(ctx context.Context, id string) (func(), error) {
	return s.gates.lock(ctx, id)
}

func (s *stores) open(ctx context.Context, workspace string) (*swarmStore, error) {
	unlock, err := s.opening.lock(ctx, workspace)
	if err != nil {
		return nil, err
	}
	defer unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, sql.ErrConnDone
	}
	if db := s.opened[workspace]; db != nil {
		s.mu.Unlock()
		return db, nil
	}
	s.inFlight.Add(1)
	s.mu.Unlock()
	defer s.inFlight.Done()
	dir, err := s.paths.ExtensionDataPath(Name, workspace, s.profile)
	if err != nil {
		return nil, err
	}
	db, err := openStore(ctx, dir, s.limits())
	if err != nil {
		return nil, err
	}
	if !db.readOnly {
		if err := recoverWakeReservations(ctx, db); err != nil {
			return nil, errors.Join(err, db.Close())
		}
		if err := sweepAbandonedCaptureFiles(ctx, db); err != nil {
			slog.WarnContext(ctx, "Could not sweep abandoned Swarm capture files", "error", err)
		}
	}
	s.mu.Lock()
	closed := s.closed
	if !closed {
		if s.opened == nil {
			s.opened = make(map[string]*swarmStore)
		}
		s.opened[workspace] = db
	}
	s.mu.Unlock()
	if closed {
		return nil, errors.Join(sql.ErrConnDone, db.Close())
	}
	return db, nil
}

func (s *stores) close() error {
	s.mu.Lock()
	s.closed = true
	opened := s.opened
	s.opened = nil
	s.mu.Unlock()
	s.inFlight.Wait()
	var err error
	for _, db := range opened {
		err = errors.Join(err, db.Close())
	}
	return err
}

func openStore(ctx context.Context, dir string, options ...runtimeOptions) (*swarmStore, error) {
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
	var policy runtimeOptions
	if len(options) > 0 {
		policy = options[0]
	}
	policy = policy.resolved()
	return &swarmStore{DB: db, readOnly: readOnly, dir: dir, options: &policy,
		hostBudget: hostRequestBudget{policy: policy.host}}, nil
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
		return inspectStoreError(ctx, path, fmt.Errorf("read swarm schema: %w", err))
	}
	if versionTable {
		var version int
		err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version_id), 0) FROM schema_version").Scan(&version)
		if err != nil {
			return inspectStoreError(ctx, path, fmt.Errorf("read swarm schema version: %w", err))
		}
		if version > schemaHead {
			return false, fmt.Errorf("%w: found %d, supported %d", errSchemaAhead, version, schemaHead)
		}
	}
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return inspectStoreError(ctx, path, fmt.Errorf("check swarm database integrity: %w", err))
	}
	if integrity == "ok" {
		// integrity_check excludes foreign keys, which protect roster and wake ownership.
		var invalidReferences bool
		err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pragma_foreign_key_check)").
			Scan(&invalidReferences)
		if err != nil {
			return inspectStoreError(ctx, path, fmt.Errorf("check swarm foreign keys: %w", err))
		}
		if !invalidReferences {
			return false, nil
		}
	}
	slog.WarnContext(ctx, "Swarm database opened read-only after integrity check failure", "path", path)
	return true, nil
}

func inspectStoreError(ctx context.Context, path string, err error) (bool, error) {
	// SQLite encodes the stable primary result code in the low byte.
	const (
		primaryCodeMask = 0xff
		sqliteCorrupt   = 11 // SQLITE_CORRUPT
		sqliteNotADB    = 26 // SQLITE_NOTADB
	)
	if cause, ok := errors.AsType[*sqlite.Error](err); ok {
		switch cause.Code() & primaryCodeMask {
		case sqliteCorrupt, sqliteNotADB:
			slog.WarnContext(
				ctx,
				"Swarm database opened read-only after integrity check failure",
				"path",
				path,
				"error",
				err,
			)
			return true, nil
		}
	}
	return false, err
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
	headline  string
	via       string
	replyTo   int
	// asMember makes the selected member the author of an operator call.
	asMember bool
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
		(swarm_id, seq, author_name, author_kind, kind, text, mentions_json, cites_json, request_id,
			headline, via, reply_to)
		SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, 0)
		FROM messages WHERE swarm_id = ? RETURNING seq`,
		swarmID, message.author, message.role, message.kind, message.body, string(mentions), string(cites),
		message.requestID, message.headline, message.via, message.replyTo, swarmID).Scan(&seq)
	return seq, err
}

func appendSystemMessage(ctx context.Context, tx *sql.Tx, swarmID, body string) error {
	_, err := appendMessage(ctx, tx, swarmID, messageDraft{author: system, role: system, kind: system, body: body})
	return err
}
