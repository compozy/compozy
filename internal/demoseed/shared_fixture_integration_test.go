//go:build integration

package demoseed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

type sharedReplacedSeedFixture struct {
	baseDir         string
	homeDir         string
	paths           config.HomePaths
	now             time.Time
	replacedNow     time.Time
	first           Result
	replaced        Result
	replacedAgain   Result
	foreignID       string
	obsoleteFixture string
	repeatErr       error
	db              *globaldb.GlobalDB
}

var (
	sharedReplacedSeedOnce sync.Once
	sharedReplacedSeedVal  *sharedReplacedSeedFixture
	sharedReplacedSeedErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if err := cleanupSharedReplacedSeedFixture(); err != nil {
		fmt.Fprintf(os.Stderr, "shared demoseed fixture cleanup failed: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func cleanupSharedReplacedSeedFixture() error {
	if sharedReplacedSeedVal == nil {
		return nil
	}
	var errs []error
	if sharedReplacedSeedVal.db != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		if err := sharedReplacedSeedVal.db.Close(closeCtx); err != nil {
			errs = append(errs, fmt.Errorf("close shared demoseed db: %w", err))
		}
		cancel()
	}
	if sharedReplacedSeedVal.baseDir != "" {
		if err := os.RemoveAll(sharedReplacedSeedVal.baseDir); err != nil {
			errs = append(errs, fmt.Errorf("remove shared demoseed dir: %w", err))
		}
	}
	return errors.Join(errs...)
}

// getSharedReplacedSeed lazily builds one Seed -> foreign project + obsolete file ->
// Seed(repeat) -> Seed(Replace) -> Seed(Replace) fixture shared by read-only assertions
// across TestSeed, TestSeedBoard, TestSeedAlwaysOn, and TestSeedAutomationCatalog.
func getSharedReplacedSeed(t *testing.T) *sharedReplacedSeedFixture {
	t.Helper()
	sharedReplacedSeedOnce.Do(func() {
		sharedReplacedSeedVal, sharedReplacedSeedErr = buildSharedReplacedSeedFixture()
	})
	if sharedReplacedSeedErr != nil {
		t.Fatalf("shared demoseed fixture setup failed: %v", sharedReplacedSeedErr)
	}
	return sharedReplacedSeedVal
}

func buildSharedReplacedSeedFixture() (*sharedReplacedSeedFixture, error) {
	ctx := context.Background()
	now := time.Date(2026, 7, 27, 20, 0, 0, 0, time.UTC)
	baseDir, err := os.MkdirTemp("", "compozy-demoseed-shared-*")
	if err != nil {
		return nil, fmt.Errorf("create shared demoseed temp dir: %w", err)
	}
	fx := &sharedReplacedSeedFixture{
		baseDir:     baseDir,
		homeDir:     filepath.Join(baseDir, "home"),
		now:         now,
		replacedNow: now.Add(2 * time.Hour),
	}
	cleanupOnErr := func(retErr error) (*sharedReplacedSeedFixture, error) {
		var closeErr error
		if fx.db != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
			closeErr = fx.db.Close(closeCtx)
			cancel()
		}
		removeErr := os.RemoveAll(baseDir)
		return nil, errors.Join(retErr, closeErr, removeErr)
	}

	first, err := Seed(ctx, Options{HomeDir: fx.homeDir, Now: now})
	if err != nil {
		return cleanupOnErr(fmt.Errorf("Seed(first): %w", err))
	}
	fx.first = first

	fx.obsoleteFixture = filepath.Join(first.WorkspaceRoot, "obsolete-seed-fixture.md")
	if err := os.WriteFile(fx.obsoleteFixture, []byte("obsolete\n"), 0o644); err != nil {
		return cleanupOnErr(fmt.Errorf("WriteFile(obsolete fixture): %w", err))
	}
	if err := writeSeedMarker(first.WorkspaceRoot, workspaceKeyLaunch); err != nil {
		return cleanupOnErr(fmt.Errorf("writeSeedMarker(obsolete fixture): %w", err))
	}

	foreignID, err := fileForeignProjectFixture(ctx, first, fx.homeDir)
	if err != nil {
		return cleanupOnErr(err)
	}
	fx.foreignID = foreignID

	_, fx.repeatErr = Seed(ctx, Options{HomeDir: fx.homeDir, Now: now})

	replaced, err := Seed(ctx, Options{HomeDir: fx.homeDir, Replace: true, Now: now.Add(time.Hour)})
	if err != nil {
		return cleanupOnErr(fmt.Errorf("Seed(replace): %w", err))
	}
	fx.replaced = replaced

	replacedAgain, err := Seed(ctx, Options{HomeDir: fx.homeDir, Replace: true, Now: fx.replacedNow})
	if err != nil {
		return cleanupOnErr(fmt.Errorf("Seed(second replace): %w", err))
	}
	fx.replacedAgain = replacedAgain

	paths, err := config.ResolveHomePathsFrom(fx.homeDir)
	if err != nil {
		return cleanupOnErr(fmt.Errorf("ResolveHomePathsFrom(): %w", err))
	}
	fx.paths = paths

	// Read Later deadlines at the same instant as the final seed.
	db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile, globaldb.WithClock(newTimeline(fx.replacedNow).Now))
	if err != nil {
		return cleanupOnErr(fmt.Errorf("OpenGlobalDB(reopen): %w", err))
	}
	fx.db = db
	return fx, nil
}

// fileForeignProjectFixture registers an operator project in the seed's folder before a replace.
func fileForeignProjectFixture(ctx context.Context, result Result, homeDir string) (_ string, err error) {
	db, err := globaldb.OpenGlobalDB(ctx, result.DatabaseFile)
	if err != nil {
		return "", fmt.Errorf("OpenGlobalDB() for foreign project: %w", err)
	}
	defer func() {
		if closeErr := db.Close(context.WithoutCancel(ctx)); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close foreign project db: %w", closeErr))
		}
	}()
	root := filepath.Join(homeDir, "operator-project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("MkdirAll(operator-project): %w", err)
	}
	const foreignID = "ws_operator_project"
	if err := db.InsertWorkspace(ctx, compozyworkspace.Workspace{
		ID: foreignID, RootDir: root, Name: "operator-project", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}); err != nil {
		return "", fmt.Errorf("InsertWorkspace(foreign project): %w", err)
	}
	if err := db.MoveWorkspace(ctx, store.DefaultProfileID, foreignID, northstarProjectFolderID); err != nil {
		return "", fmt.Errorf("MoveWorkspace(foreign project): %w", err)
	}
	return foreignID, nil
}
