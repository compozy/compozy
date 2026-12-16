package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

const (
	globalMigrationTestTimeout         = 5 * time.Minute
	globalMigrationUpgradeSlotsEnvVar  = "COMPOZY_GO_GLOBALDB_UPGRADE_SLOTS"
	defaultGlobalMigrationUpgradeSlots = 2
)

// modernc.org/libc serializes malloc/free behind a process-global allocatorMu;
// more than 2 concurrent full-stream -race migrations per runner thrash
// allocatorMu and slow every active migration past its deadline. Single-process
// runs default to 2 slots; multi-process CI runners pass
// COMPOZY_GO_GLOBALDB_UPGRADE_SLOTS=1 so 2 processes stay at 2 runner-wide.
var globalMigrationTestUpgradeSlots = make(
	chan struct{},
	parseGlobalMigrationUpgradeSlots(os.Getenv(globalMigrationUpgradeSlotsEnvVar)),
)

func parseGlobalMigrationUpgradeSlots(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultGlobalMigrationUpgradeSlots
	}
	count, err := strconv.Atoi(trimmed)
	if err != nil || count < 1 {
		return defaultGlobalMigrationUpgradeSlots
	}
	return count
}

func globalMigrationTestContext(t *testing.T) context.Context {
	t.Helper()

	return globalMigrationTestContextFrom(t.Context(), t)
}

func globalMigrationTestContextFrom(parent context.Context, t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(parent, globalMigrationTestTimeout)
	t.Cleanup(cancel)
	return ctx
}

func openGlobalMigrationPrefixDatabase(
	t *testing.T,
	path string,
	stream store.MigrationStream,
) (*sql.DB, error) {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	copiedTemplate := false
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := copyGlobalMigrationTemplate(ctx, path, stream); err != nil {
			return nil, err
		}
		copiedTemplate = true
	}

	return store.OpenSQLiteDatabase(
		ctx,
		path,
		func(ctx context.Context, db *sql.DB) error {
			if copiedTemplate {
				return store.RequireCurrent(ctx, db, stream)
			}
			return store.Apply(ctx, db, stream)
		},
	)
}

func defaultTestDaemonUpgradeAuthority(path string) OpenOption {
	homeDir := filepath.Dir(path)
	paths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
	if err != nil {
		paths = compozyconfig.HomePaths{
			HomeDir:           homeDir,
			DatabaseFile:      path,
			UpgradeDir:        filepath.Join(homeDir, "upgrade"),
			BackupsDir:        filepath.Join(homeDir, "backups"),
			UpgradeStatusFile: filepath.Join(homeDir, "upgrade", "status.json"),
			SessionsDir:       filepath.Join(homeDir, "sessions"),
		}
	}
	return WithDaemonUpgradeAuthority(paths)
}

func needsGlobalMigrationUpgradeSlot(ctx context.Context, t *testing.T, path string) bool {
	t.Helper()
	// Probe strictly read-only via store.PlanMigrationsAtPath (never the mutable
	// test hook var) so empty fresh DBs, at-head reopens, and preflight refusal
	// cases do not occupy or block behind heavy migration upgrade slots.
	plan, err := store.PlanMigrationsAtPath(ctx, path, MigrationStream())
	if err != nil {
		return false
	}
	return plan.DatabaseExists && plan.Version > 0 && plan.Version < plan.HeadVersion
}

func acquireGlobalMigrationUpgradeSlot(
	ctx context.Context,
	slots chan struct{},
	needsSlot bool,
) (func(), error) {
	if !needsSlot {
		return func() {}, nil
	}
	select {
	case slots <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() {
				<-slots
			})
		}, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for global migration upgrade slot: %w", ctx.Err())
	}
}

func openGlobalMigrationUpgrade(t *testing.T, path string) (*GlobalDB, error) {
	return openGlobalMigrationUpgradeWithOptions(t, path)
}

func openGlobalMigrationUpgradeWithOptions(
	t *testing.T,
	path string,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	return openGlobalMigrationUpgradeWithSlot(
		t.Context(),
		t,
		path,
		needsGlobalMigrationUpgradeSlot(t.Context(), t, path),
		options...,
	)
}

func openGlobalMigrationUpgradeWithSlot(
	ctx context.Context,
	t *testing.T,
	path string,
	needsSlot bool,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	release, err := acquireGlobalMigrationUpgradeSlot(
		ctx,
		globalMigrationTestUpgradeSlots,
		needsSlot,
	)
	if err != nil {
		return nil, err
	}
	defer release()

	merged := make([]OpenOption, 0, len(options)+1)
	merged = append(merged, defaultTestDaemonUpgradeAuthority(path))
	merged = append(merged, options...)
	return OpenGlobalDB(globalMigrationTestContextFrom(ctx, t), path, merged...)
}

func applyGlobalMigrationUpgrade(
	ctx context.Context,
	t *testing.T,
	db *sql.DB,
	stream store.MigrationStream,
	timeout time.Duration,
) error {
	t.Helper()
	return applyGlobalMigrationUpgradeWithSlots(
		ctx,
		t,
		db,
		stream,
		timeout,
		globalMigrationTestUpgradeSlots,
	)
}

func applyGlobalMigrationUpgradeWithSlots(
	ctx context.Context,
	t *testing.T,
	db *sql.DB,
	stream store.MigrationStream,
	timeout time.Duration,
	slots chan struct{},
) error {
	t.Helper()
	release, err := acquireGlobalMigrationUpgradeSlot(ctx, slots, true)
	if err != nil {
		return err
	}
	defer release()

	applyCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return store.Apply(applyCtx, db, stream)
}

func reopenGlobalMigrationDB(
	ctx context.Context,
	t *testing.T,
	path string,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	merged := make([]OpenOption, 0, len(options)+1)
	merged = append(merged, defaultTestDaemonUpgradeAuthority(path))
	merged = append(merged, options...)
	return OpenGlobalDB(globalMigrationTestContextFrom(ctx, t), path, merged...)
}

func TestGlobalMigrationUpgradeSlotHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should bypass upgrade slots for absent, at-head, and invalid databases", func(t *testing.T) {
		t.Parallel()

		absentPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		if needsGlobalMigrationUpgradeSlot(t.Context(), t, absentPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(absent) = true, want false")
		}

		currentPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, currentPath)
		if needsGlobalMigrationUpgradeSlot(t.Context(), t, currentPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(at-head) = true, want false")
		}

		invalidPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		if err := os.WriteFile(invalidPath, []byte("not-a-sqlite-database"), 0o600); err != nil {
			t.Fatalf("write invalid database: %v", err)
		}
		if needsGlobalMigrationUpgradeSlot(t.Context(), t, invalidPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(invalid) = true, want false")
		}

		historicalPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		if err := copyGlobalMigrationTemplate(
			globalMigrationTestContext(t),
			historicalPath,
			globalMigrationPrefixThrough(t, "00001_baseline.sql"),
		); err != nil {
			t.Fatalf("copy historical prefix template: %v", err)
		}
		if !needsGlobalMigrationUpgradeSlot(t.Context(), t, historicalPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(historical) = false, want true")
		}

		fullSlots := make(chan struct{}, 2)
		fullSlots <- struct{}{}
		fullSlots <- struct{}{}
		bypassCtx, cancelBypass := context.WithTimeout(t.Context(), testutil.Scaled(t, time.Second))
		defer cancelBypass()
		release, err := acquireGlobalMigrationUpgradeSlot(bypassCtx, fullSlots, false)
		if err != nil {
			t.Fatalf("acquireGlobalMigrationUpgradeSlot(needsSlot=false) error = %v", err)
		}
		release()
		if got := len(fullSlots); got != 2 {
			t.Fatalf("occupied slots after bypass release = %d, want 2", got)
		}
	})

	t.Run("Should acquire, release, and respect cancellation when an upgrade slot is required", func(t *testing.T) {
		t.Parallel()

		slots := make(chan struct{}, 1)
		release, err := acquireGlobalMigrationUpgradeSlot(t.Context(), slots, true)
		if err != nil {
			t.Fatalf("acquireGlobalMigrationUpgradeSlot(available) error = %v", err)
		}
		if got := len(slots); got != 1 {
			t.Fatalf("occupied slots after acquire = %d, want 1", got)
		}

		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = acquireGlobalMigrationUpgradeSlot(canceledCtx, slots, true)
		if !errors.Is(err, context.Canceled) ||
			!strings.Contains(err.Error(), "wait for global migration upgrade slot") {
			t.Fatalf("acquireGlobalMigrationUpgradeSlot(canceled) error = %v, want wrapped context.Canceled", err)
		}

		release()
		release()
		if got := len(slots); got != 0 {
			t.Fatalf("occupied slots after idempotent release = %d, want 0", got)
		}
	})

	t.Run("Should parse configured upgrade slot count and gate direct store.Apply upgrades", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			raw  string
			want int
		}{
			{raw: "", want: 2},
			{raw: "1", want: 1},
			{raw: " 1 ", want: 1},
			{raw: "2", want: 2},
			{raw: "0", want: 2},
			{raw: "-1", want: 2},
			{raw: "invalid", want: 2},
		} {
			if got := parseGlobalMigrationUpgradeSlots(tc.raw); got != tc.want {
				t.Fatalf("parseGlobalMigrationUpgradeSlots(%q) = %d, want %d", tc.raw, got, tc.want)
			}
		}

		fullSlots := make(chan struct{}, 1)
		fullSlots <- struct{}{}
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		err := applyGlobalMigrationUpgradeWithSlots(
			canceledCtx,
			t,
			nil,
			MigrationStream(),
			time.Second,
			fullSlots,
		)
		if !errors.Is(err, context.Canceled) ||
			!strings.Contains(err.Error(), "wait for global migration upgrade slot") {
			t.Fatalf("applyGlobalMigrationUpgradeWithSlots(full, canceled) = %v, want slot wait cancellation", err)
		}
		if got := len(fullSlots); got != 1 {
			t.Fatalf("occupied slots after canceled apply = %d, want 1", got)
		}
	})
}
