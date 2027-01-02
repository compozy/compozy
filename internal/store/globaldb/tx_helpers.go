package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type globalSQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func rollbackTx(tx *sql.Tx, action string) error {
	if tx == nil {
		return nil
	}
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return fmt.Errorf("store: rollback %s transaction: %w", action, err)
	}
	return nil
}

func restoreForeignKeys(ctx context.Context, conn *sql.Conn) error {
	if conn == nil {
		return nil
	}
	// dynamic-sql: SQLite connection configuration is not a schema query owned by sqlc.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("store: restore sqlite foreign keys: %w", err)
	}
	return nil
}

func joinCleanupError(target *error, cleanupErr error) {
	if cleanupErr == nil || target == nil {
		return
	}
	if *target == nil {
		*target = cleanupErr
		return
	}
	*target = errors.Join(*target, cleanupErr)
}

// executeWriteQuery gives single-statement mutations the same admission,
// cancellation and owner diagnostics as multi-statement repository operations.
func (r *repoBase) executeWriteQuery(
	ctx context.Context,
	operation string,
	run func(context.Context, *sqlcgen.Queries) error,
) error {
	return store.ExecuteWriteOperation(ctx, r.db, operation, func(ctx context.Context, tx *store.WriteTx) error {
		return run(ctx, sqlcgen.New(tx))
	})
}

func executeWriteQueryResult[T any](
	ctx context.Context,
	r *repoBase,
	operation string,
	run func(context.Context, *sqlcgen.Queries) (T, error),
) (T, error) {
	var result T
	err := r.executeWriteQuery(ctx, operation, func(ctx context.Context, queries *sqlcgen.Queries) error {
		var err error
		result, err = run(ctx, queries)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

func (r *repoBase) withImmediateTransaction(
	ctx context.Context,
	action string,
	run func(exec globalSQLExecutor) error,
) error {
	if r == nil || r.db == nil {
		return errors.New("store: repository is required")
	}
	var committed *outboxSignalExecutor
	if err := store.ExecuteWriteOperation(ctx, r.db, action, func(_ context.Context, tx *store.WriteTx) error {
		transaction := &outboxSignalExecutor{globalSQLExecutor: tx, signals: r.outboxSignals}
		if err := run(transaction); err != nil {
			return err
		}
		if len(transaction.decisions.pending) > 0 {
			if err := transaction.collectSessionDecisions(ctx, r.now()); err != nil {
				return err
			}
		}
		committed = transaction
		return nil
	}); err != nil {
		err = mapTerminalCommandGuardError(err)
		return fmt.Errorf("store: %s transaction: %w", action, err)
	}
	r.outboxSignals.publishMessages(committed.messages)
	r.outboxSignals.fire(committed.load())
	r.outboxSignals.publishReservations(ctx, committed)
	r.outboxSignals.publishCredentialDecisions(ctx, committed.decisions.changes)
	if committed.restart != nil {
		r.outboxSignals.publishRestartSettlement(ctx, *committed.restart)
	}
	for _, id := range committed.supersededReplyWatches {
		logSupersededReplyWatch(ctx, id)
	}
	return nil
}

func joinRowsCloseError(rows *sql.Rows, base error, context string) error {
	closeErr := rows.Close()
	switch {
	case base != nil && closeErr != nil:
		return errors.Join(base, fmt.Errorf("store: close %s rows: %w", context, closeErr))
	case base != nil:
		return base
	case closeErr != nil:
		return fmt.Errorf("store: close %s rows: %w", context, closeErr)
	default:
		return nil
	}
}

func boolInt64(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
