// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const migrationLockNamespace = 1_129_270_362
const migrationWait = 2 * time.Minute

//go:embed migrations/*.sql
var migrations embed.FS

type MigrationReport struct {
	Version int64
	Applied int
}

func MigrateUp(ctx context.Context, directDSN string) (_ MigrationReport, retErr error) {
	config, err := postgresConfig(directDSN)
	if err != nil {
		return MigrationReport{}, err
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return MigrationReport{}, connectionError("connect to cloud Postgres for migrations", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		retErr = errors.Join(retErr, conn.Close(closeCtx))
	}()
	// Take the lock before Goose checks for pending work or initializes its version table.
	if err := acquireMigrationLock(ctx, conn); err != nil {
		return MigrationReport{}, err
	}
	// Release queued table readers after at most five seconds of lock contention.
	config.RuntimeParams["lock_timeout"] = "5s"
	config.RuntimeParams["statement_timeout"] = "0"
	db := stdlib.OpenDB(*config)
	defer func() { retErr = errors.Join(retErr, db.Close()) }()
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return MigrationReport{}, fmt.Errorf("read embedded cloud migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return MigrationReport{}, fmt.Errorf("configure cloud migrations: %w", err)
	}
	applied, err := applyMigrations(ctx, provider)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("apply cloud migrations: %w", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("read cloud migration version: %w", err)
	}
	return MigrationReport{Version: version, Applied: applied}, nil
}

func acquireMigrationLock(ctx context.Context, conn *pgx.Conn) error {
	wait, cancel := context.WithTimeout(ctx, migrationWait)
	defer cancel()
	for {
		var acquired bool
		err := conn.QueryRow(wait, "SELECT pg_try_advisory_lock($1, hashtext(current_schema()))", migrationLockNamespace).
			Scan(&acquired)
		if err != nil {
			return fmt.Errorf("lock cloud migrations: %w", err)
		}
		if acquired {
			return nil
		}
		select {
		case <-wait.Done():
			return fmt.Errorf("wait for another cloud migration: %w", wait.Err())
		case <-time.After(time.Second):
		}
	}
}

func applyMigrations(ctx context.Context, provider *goose.Provider) (int, error) {
	start := time.Now()
	applied := 0
	for {
		results, err := provider.Up(ctx)
		for _, result := range results {
			if result.Error == nil {
				applied++
			}
		}
		pg, ok := errors.AsType[*pgconn.PgError](err)
		if !ok || pg.Code != "55P03" || time.Since(start) >= migrationWait {
			return applied, err
		}
		select {
		case <-ctx.Done():
			return applied, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
