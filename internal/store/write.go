package store

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	defaultWriteOperation         = "sqlite_write"
	defaultWriteMaxAttempts       = 15
	defaultWriteMinRetryDelay     = 20 * time.Millisecond
	defaultWriteMaxRetryDelay     = 150 * time.Millisecond
	defaultWriteRollbackTimeout   = 5 * time.Second
	sqlitePrimaryResultCodeMask   = 0xff
	sqliteBeginImmediateStatement = "BEGIN IMMEDIATE"
	sqliteCommitStatement         = "COMMIT"
	sqliteRollbackStatement       = "ROLLBACK"
)

var errWriteReentry = errors.New("store: nested write transaction on the same database is not supported")

type writeContextKey struct{}

type writeContextOwner struct {
	db     *sql.DB
	parent *writeContextOwner
	active atomic.Bool
	// began records that a write transaction started, so an admitted write that never reached SQLite is not
	// counted against its turn.
	began atomic.Bool
}

// WriteTx is the single-connection transaction handle passed to ExecuteWrite callbacks.
type WriteTx struct {
	conn        *sql.Conn
	afterCommit []func()
}

// AfterCommit registers a callback that runs immediately after this write transaction commits
// durably in SQLite while the database write admission lock is still held. Callbacks are skipped
// when the callback fails, a commit fence or guard rejects the write, the context cancels, or the
// transaction rolls back or retries.
func (tx *WriteTx) AfterCommit(fn func()) {
	if tx == nil || fn == nil {
		return
	}
	tx.afterCommit = append(tx.afterCommit, fn)
}

func (tx *WriteTx) runAfterCommit() {
	if tx == nil {
		return
	}
	for _, fn := range tx.afterCommit {
		fn()
	}
}

// ExecContext executes a statement inside the active write transaction.
func (tx *WriteTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if tx == nil || tx.conn == nil {
		return nil, errors.New("store: write transaction is closed")
	}
	return tx.conn.ExecContext(ctx, query, args...)
}

// PrepareContext prepares a statement inside the active write transaction.
func (tx *WriteTx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	if tx == nil || tx.conn == nil {
		return nil, errors.New("store: write transaction is closed")
	}
	return tx.conn.PrepareContext(ctx, query)
}

// QueryContext executes a query inside the active write transaction.
func (tx *WriteTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if tx == nil || tx.conn == nil {
		return nil, errors.New("store: write transaction is closed")
	}
	return tx.conn.QueryContext(ctx, query, args...)
}

// QueryRowContext executes a single-row query inside the active write transaction.
func (tx *WriteTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.conn.QueryRowContext(ctx, query, args...)
}

// ExecuteWrite runs bounded immediate writes; callbacks propagate ctx and reuse WriteTx for the same database.
func ExecuteWrite(ctx context.Context, db *sql.DB, fn func(context.Context, *WriteTx) error) error {
	cfg := defaultExecuteWriteConfig()
	cfg.operation = writeCallerOperation()
	return executeWrite(ctx, db, cfg, fn)
}

type executeWriteConfig struct {
	operation     string
	background    bool
	maxAttempts   int
	minRetryDelay time.Duration
	maxRetryDelay time.Duration
	jitter        func(time.Duration, time.Duration) time.Duration
}

func defaultExecuteWriteConfig() executeWriteConfig {
	return executeWriteConfig{
		maxAttempts:   defaultWriteMaxAttempts,
		minRetryDelay: defaultWriteMinRetryDelay,
		maxRetryDelay: defaultWriteMaxRetryDelay,
		jitter:        randomWriteRetryDelay,
	}
}

func executeWrite(
	ctx context.Context,
	db *sql.DB,
	cfg executeWriteConfig,
	fn func(context.Context, *WriteTx) error,
) (err error) {
	if ctx == nil {
		return errors.New("store: execute write context is required")
	}
	if db == nil {
		return errors.New("store: execute write database is required")
	}
	if fn == nil {
		return errors.New("store: execute write callback is required")
	}
	parent, ok := ctx.Value(writeContextKey{}).(*writeContextOwner)
	if !ok {
		parent = nil
	}
	for owner := parent; owner != nil; owner = owner.parent {
		if sameWriteDatabase(owner.db, db) && owner.active.Load() {
			return errWriteReentry
		}
	}
	cfg = normalizeExecuteWriteConfig(cfg)

	admission, unregister := registerWriteAdmission(db)
	defer unregister()
	started := time.Now()
	var admitted time.Time
	owner := &writeContextOwner{db: db, parent: parent}
	observeCtx := ctx
	defer func() { observeWrite(observeCtx, cfg.operation, started, admitted, owner.began.Load(), err) }()
	releaseAdmission, err := admission.acquire(ctx, cfg.background)
	if err != nil {
		return writeContentionError(db, cfg.operation, 0, started, err)
	}
	defer releaseAdmission()
	admitted = time.Now()
	owner.active.Store(true)
	defer owner.active.Store(false)
	ctx = context.WithValue(ctx, writeContextKey{}, owner)
	var lastErr error
	for attempt := 1; attempt <= cfg.maxAttempts; attempt++ {
		err := executeWriteAttempt(ctx, db, cfg.operation, fn)
		if err == nil {
			return nil
		}
		lastErr = err
		if !IsSQLiteBusy(err) {
			return err
		}
		if attempt == cfg.maxAttempts {
			return writeContentionError(db, cfg.operation, attempt, started, err)
		}
		if waitErr := waitForWriteRetry(ctx, cfg.jitter(cfg.minRetryDelay, cfg.maxRetryDelay)); waitErr != nil {
			return writeContentionError(db, cfg.operation, attempt, started, errors.Join(err, waitErr))
		}
	}

	return lastErr
}

func normalizeExecuteWriteConfig(cfg executeWriteConfig) executeWriteConfig {
	defaults := defaultExecuteWriteConfig()
	if cfg.operation == "" {
		cfg.operation = defaultWriteOperation
	}
	if cfg.maxAttempts <= 0 {
		cfg.maxAttempts = defaults.maxAttempts
	}
	if cfg.minRetryDelay <= 0 {
		cfg.minRetryDelay = defaults.minRetryDelay
	}
	cfg.maxRetryDelay = max(cfg.maxRetryDelay, cfg.minRetryDelay)
	if cfg.jitter == nil {
		cfg.jitter = defaults.jitter
	}
	return cfg
}

func executeWriteAttempt(
	ctx context.Context,
	db *sql.DB,
	operation string,
	fn func(context.Context, *WriteTx) error,
) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: acquire sqlite write connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, sql.ErrConnDone) {
			closeErr = fmt.Errorf("store: close sqlite write connection: %w", closeErr)
			if err == nil {
				err = closeErr
				return
			}
			err = errors.Join(err, closeErr)
		}
	}()

	if err := beginSQLiteImmediate(ctx, conn); err != nil {
		return fmt.Errorf("store: begin immediate sqlite write: %w", err)
	}
	if owner, ok := ctx.Value(writeContextKey{}).(*writeContextOwner); ok {
		owner.began.Store(true)
	}
	releaseOwner := trackWriteOwner(db, operation)
	var callbackElapsed, commitElapsed time.Duration
	defer func() { releaseOwner(callbackElapsed, commitElapsed) }()
	active := true
	defer func() {
		if !active {
			return
		}
		if rollbackErr := rollbackWriteTx(context.WithoutCancel(ctx), conn); rollbackErr != nil {
			rollbackErr = discardSQLiteConnection(conn, rollbackErr)
			if err == nil {
				err = rollbackErr
				return
			}
			err = errors.Join(err, rollbackErr)
		}
	}()

	tx := &WriteTx{conn: conn}
	callbackStarted := time.Now()
	callbackErr := fn(ctx, tx)
	callbackElapsed = time.Since(callbackStarted)
	if callbackErr != nil {
		return fmt.Errorf("store: execute sqlite write callback: %w", callbackErr)
	}
	if err := validateMutationCommitFence(ctx); err != nil {
		return fmt.Errorf("store: mutation commit fence: %w", err)
	}
	if guard, ok := ctx.Value(mutationCommitGuardContextKey{}).(MutationCommitGuard); ok && guard != nil {
		release, guardErr := guard(ctx)
		if guardErr != nil {
			return fmt.Errorf("store: mutation commit guard: %w", guardErr)
		}
		defer release()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("store: commit sqlite write: %w", err)
	}
	// Once commit starts, cancellation must not disguise a durable write as retryable failure.
	commitStarted := time.Now()
	_, commitErr := conn.ExecContext(context.WithoutCancel(ctx), sqliteCommitStatement)
	commitElapsed = time.Since(commitStarted)
	if commitErr != nil {
		return fmt.Errorf("store: commit sqlite write: %w", commitErr)
	}
	active = false
	tx.runAfterCommit()
	return nil
}

func rollbackWriteTx(ctx context.Context, conn *sql.Conn) error {
	rollbackCtx, cancel := context.WithTimeout(ctx, defaultWriteRollbackTimeout)
	defer cancel()
	if _, err := conn.ExecContext(rollbackCtx, sqliteRollbackStatement); err != nil {
		return fmt.Errorf("store: rollback sqlite write: %w", err)
	}
	return nil
}

func waitForWriteRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("store: wait for sqlite write retry: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

func randomWriteRetryDelay(minDelay time.Duration, maxDelay time.Duration) time.Duration {
	if maxDelay <= minDelay {
		return minDelay
	}
	span := maxDelay - minDelay
	offset, err := cryptorand.Int(cryptorand.Reader, big.NewInt(int64(span)+1))
	if err != nil {
		return minDelay
	}
	return minDelay + time.Duration(offset.Int64())
}

// IsSQLiteBusy reports whether err is a SQLite BUSY or LOCKED condition.
func IsSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errSQLiteCheckpointBusy) {
		return true
	}
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return false
	}
	code := sqliteErr.Code() & sqlitePrimaryResultCodeMask
	return code == sqlite3.SQLITE_BUSY || code == sqlite3.SQLITE_LOCKED
}

// IsStorageUnavailable identifies storage failures independently of provider or SQL contract failures.
func IsStorageUnavailable(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return true
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.ENOSPC) ||
		errors.Is(err, syscall.EIO) || errors.Is(err, syscall.EROFS) {
		return true
	}
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return false
	}
	switch sqliteErr.Code() & sqlitePrimaryResultCodeMask {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED, sqlite3.SQLITE_READONLY,
		sqlite3.SQLITE_IOERR, sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_FULL,
		sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_NOTADB:
		return true
	default:
		return false
	}
}

// IsSQLiteIdentityConstraint reports whether err is a primary-key or unique-key collision.
func IsSQLiteIdentityConstraint(err error) bool {
	if err == nil {
		return false
	}
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	if !ok || sqliteErr == nil {
		return false
	}
	return sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY ||
		sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
