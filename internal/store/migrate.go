package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"
)

var (
	// ErrLegacyDatabase reports a database created by the removed migration runner.
	ErrLegacyDatabase = errors.New("store: database was created by the removed pre-goose migration runner")
	// ErrSchemaBehind reports a database older than the running binary.
	ErrSchemaBehind = errors.New("store: database schema is behind this binary")
	// ErrSchemaAhead reports a database newer than the running binary.
	ErrSchemaAhead = errors.New("store: database schema is ahead of this binary")
	// ErrMigrationConnectionCapacity reports a pool too small for a migration that needs a separate connection.
	ErrMigrationConnectionCapacity = errors.New("store: migration database connection capacity is insufficient")
)

// MigrationStream describes one independently versioned embedded schema.
type MigrationStream struct {
	Name         string
	FS           fs.FS
	Dir          string
	VersionTable string
	LegacyTables []string
	Bootstrap    *MigrationBootstrap
	// Reconciliation optionally completes one published migration whose schema
	// change already exists without its recorded version.
	Reconciliation *MigrationReconciliation
	// ManyDatabases marks a stream that owns one file for each session or workspace. An open that
	// applies no migration is then logged at DEBUG, because a daemon opens thousands of them.
	ManyDatabases bool
}

// StreamStatus describes the applied state of one migration stream.
type StreamStatus struct {
	Stream       string
	Version      int64
	AppliedCount int
	SumDigest    string
}

type migrationInspection struct {
	path      string
	directory migrationDirectory
	status    StreamStatus
}

type migrationStepperFactory func(*sql.DB, MigrationStream, migrationInspection) (*MigrationStepper, error)

// ClassifySQLiteOpenError wraps SQLite corruption errors as ErrSQLiteCorrupt
// while leaving all other errors unchanged.
func ClassifySQLiteOpenError(path string, err error) error {
	return classifySQLiteOpenError(path, err)
}

// Apply validates and applies all pending SQL migrations for stream.
func Apply(ctx context.Context, db *sql.DB, stream MigrationStream) error {
	return applyMigrationStream(ctx, db, stream, newMigrationStepperFromInspection)
}

func applyMigrationStream(
	ctx context.Context,
	db *sql.DB,
	stream MigrationStream,
	newStepper migrationStepperFactory,
) error {
	inspection, err := inspectMigrationStream(ctx, db, stream)
	if err != nil {
		return err
	}
	startedAt := time.Now()
	if migrationStreamAtHead(inspection) {
		if _, err := prepareMigrationPlan(inspection.directory); err != nil {
			return fmt.Errorf("store: prepare migration stream %q: %w", stream.Name, err)
		}
		level := slog.LevelInfo
		if stream.ManyDatabases {
			level = slog.LevelDebug
		}
		logMigrationStreamStatus(ctx, level, inspection.status, startedAt)
		return nil
	}
	bootstrapped, err := tryBootstrapMigrationStream(ctx, db, stream, inspection)
	if err != nil {
		return err
	}
	if bootstrapped {
		return logAppliedMigrationStream(ctx, db, stream, inspection.directory.sumDigest, startedAt)
	}
	if err := reconcileMigrationStream(ctx, db, stream, inspection); err != nil {
		return err
	}
	stepper, err := newStepper(db, stream, inspection)
	if err != nil {
		return err
	}
	if _, err := stepper.UpTo(ctx, inspection.directory.maxVersion); err != nil {
		return err
	}
	return logAppliedMigrationStream(ctx, db, stream, inspection.directory.sumDigest, startedAt)
}

// migrationStreamAtHead reports whether inspection already proves every
// embedded migration in the stream is applied with no pending, missing, ahead,
// or unrecognized versions.
//
// readStreamStatus records distinct positive version IDs (version > 0). When
// the embedded stream versions are strictly contiguous 1..N, any set of N
// distinct positive integers whose maximum is N is necessarily {1..N}. Streams
// with non-contiguous versions fall through to Goose.
func migrationStreamAtHead(inspection migrationInspection) bool {
	count := inspection.directory.migrationCount
	if count == 0 || count != len(inspection.directory.versions) {
		return false
	}
	if inspection.status.Version != inspection.directory.maxVersion ||
		inspection.status.AppliedCount != count ||
		inspection.directory.maxVersion != int64(count) {
		return false
	}
	return versionsAreContiguousFromOne(inspection.directory.versions)
}

func versionsAreContiguousFromOne(versions []int64) bool {
	for index, version := range versions {
		if version != int64(index+1) {
			return false
		}
	}
	return len(versions) > 0
}

func logAppliedMigrationStream(
	ctx context.Context,
	db *sql.DB,
	stream MigrationStream,
	sumDigest string,
	startedAt time.Time,
) error {
	status, err := readStreamStatus(ctx, db, stream, sumDigest)
	if err != nil {
		return err
	}
	logMigrationStreamStatus(ctx, slog.LevelInfo, status, startedAt)
	return nil
}

func logMigrationStreamStatus(ctx context.Context, level slog.Level, status StreamStatus, startedAt time.Time) {
	migrationLogger(ctx).Log(ctx, level, "store.migrations.applied",
		"stream", status.Stream,
		"version", status.Version,
		"applied_count", status.AppliedCount,
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
}

// Status returns stream state without creating or mutating a version table.
func Status(ctx context.Context, db *sql.DB, stream MigrationStream) (StreamStatus, error) {
	inspection, err := inspectMigrationStream(ctx, db, stream)
	if err != nil {
		return StreamStatus{}, err
	}
	return inspection.status, nil
}

// RequireCurrent validates that a migration stream is exactly at the embedded
// head without creating tables or applying migrations.
func RequireCurrent(ctx context.Context, db *sql.DB, stream MigrationStream) error {
	inspection, err := inspectMigrationStream(ctx, db, stream)
	if err != nil {
		return err
	}
	if inspection.status.Version == inspection.directory.maxVersion &&
		inspection.status.AppliedCount == inspection.directory.migrationCount {
		return nil
	}
	return fmt.Errorf(
		"%w: %s stream %s is at version %d with %d applied migrations; "+
			"binary head is version %d with %d migrations; open the database through its writable migration owner first",
		ErrSchemaBehind,
		inspection.path,
		stream.Name,
		inspection.status.Version,
		inspection.status.AppliedCount,
		inspection.directory.maxVersion,
		inspection.directory.migrationCount,
	)
}

func inspectMigrationStream(
	ctx context.Context,
	db *sql.DB,
	stream MigrationStream,
) (migrationInspection, error) {
	if err := validateMigrationInputs(ctx, db, stream); err != nil {
		return migrationInspection{}, err
	}
	path, err := migrationDatabasePath(ctx, db)
	if err != nil {
		return migrationInspection{}, err
	}
	inspection := migrationInspection{path: path}
	if err := refuseLegacyDatabase(ctx, db, stream, path); err != nil {
		migrationLogger(ctx).ErrorContext(ctx, "store.migrations.refused",
			"stream", stream.Name,
			"reason", "legacy_database",
			"path", path,
		)
		return inspection, err
	}
	directory, err := loadMigrationDirectory(stream)
	if err != nil {
		migrationLogger(ctx).ErrorContext(ctx, "store.migrations.refused",
			"stream", stream.Name,
			"reason", "sum_mismatch",
			"path", path,
		)
		return inspection, err
	}
	inspection.directory = directory
	status, err := readStreamStatus(ctx, db, stream, directory.sumDigest)
	if err != nil {
		return inspection, err
	}
	inspection.status = status
	if err := refuseAheadDatabase(path, stream, status, directory.maxVersion); err != nil {
		return inspection, err
	}
	return inspection, nil
}

func validateMigrationInputs(ctx context.Context, db *sql.DB, stream MigrationStream) error {
	if ctx == nil {
		return errors.New("store: migration context is required")
	}
	if db == nil {
		return errors.New("store: migration database is required")
	}
	if stream.Name == "" {
		return errors.New("store: migration stream name is required")
	}
	if stream.FS == nil {
		return fmt.Errorf("store: migration stream %q filesystem is required", stream.Name)
	}
	if stream.Dir == "" {
		return fmt.Errorf("store: migration stream %q directory is required", stream.Name)
	}
	if _, err := NormalizeSQLiteIdentifier(stream.VersionTable); err != nil {
		return fmt.Errorf("store: migration stream %q version table: %w", stream.Name, err)
	}
	for _, table := range stream.LegacyTables {
		if _, err := NormalizeSQLiteIdentifier(table); err != nil {
			return fmt.Errorf("store: migration stream %q legacy table: %w", stream.Name, err)
		}
	}
	return nil
}
