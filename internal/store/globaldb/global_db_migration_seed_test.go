package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	atlasmigrate "ariga.io/atlas/sql/migrate"
	"github.com/compozy/compozy/internal/store"
	"github.com/gofrs/flock"
)

const globalMigrationSeedCacheVersion = "v1"

type globalMigrationSeedPrefix struct {
	name      string
	version   int64
	digest    string
	cachePath string
}

type globalMigrationSeedStore struct {
	lockCh        chan struct{}
	dir           string
	cacheDir      string
	names         []string
	prefixes      []globalMigrationSeedPrefix
	byDigest      map[string]int
	templates     map[string]string
	stepDB        *sql.DB
	stepper       *store.MigrationStepper
	steppedCount  int
	writeSnapshot func(string, globalMigrationSeedPrefix) error
}

func newGlobalMigrationSeedStore(dir string) *globalMigrationSeedStore {
	return &globalMigrationSeedStore{
		lockCh:        make(chan struct{}, 1),
		dir:           dir,
		templates:     make(map[string]string),
		writeSnapshot: writeGlobalMigrationSeedSnapshot,
	}
}

func newGlobalMigrationSeedStoreWithNames(
	dir string,
	cacheDir string,
	names []string,
) *globalMigrationSeedStore {
	return &globalMigrationSeedStore{
		lockCh:        make(chan struct{}, 1),
		dir:           dir,
		cacheDir:      cacheDir,
		names:         slices.Clone(names),
		templates:     make(map[string]string),
		writeSnapshot: writeGlobalMigrationSeedSnapshot,
	}
}

func (s *globalMigrationSeedStore) lock(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("wait for global migration seed lock: %w", err)
	}
	select {
	case s.lockCh <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for global migration seed lock: %w", ctx.Err())
	}
}

func (s *globalMigrationSeedStore) unlock() {
	<-s.lockCh
}

func (s *globalMigrationSeedStore) close() error {
	if s == nil {
		return nil
	}
	s.lockCh <- struct{}{}
	defer s.unlock()
	if s.stepDB == nil {
		return nil
	}
	err := s.stepDB.Close()
	s.stepDB = nil
	s.stepper = nil
	return err
}

func (s *globalMigrationSeedStore) initLocked() error {
	if s.prefixes != nil {
		return nil
	}
	names := s.names
	if len(names) == 0 {
		var err error
		names, err = canonicalGlobalMigrationNames()
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return errors.New("build global migration seeds: migration list is empty")
		}
		s.names = names
	}
	if s.cacheDir == "" {
		cacheDir, err := globalMigrationSeedCacheDir()
		if err != nil {
			return err
		}
		if os.Getenv("COMPOZY_GO_TEST_UNCACHED") == "1" {
			cacheDir = filepath.Join(s.dir, "uncached-migration-seeds")
		}
		s.cacheDir = cacheDir
	}
	prefixes := make([]globalMigrationSeedPrefix, 0, len(names))
	byDigest := make(map[string]int, len(names))
	fullStream := MigrationStream()
	memoryDirectory := &atlasmigrate.MemDir{}
	for index, name := range names {
		contents, err := fs.ReadFile(fullStream.FS, path.Join(fullStream.Dir, name))
		if err != nil {
			return fmt.Errorf("read global migration %q: %w", name, err)
		}
		if err := memoryDirectory.WriteFile(name, contents); err != nil {
			return fmt.Errorf("write in-memory global migration %q: %w", name, err)
		}
		checksum, err := memoryDirectory.Checksum()
		if err != nil {
			return fmt.Errorf("checksum global migration prefix through %q: %w", name, err)
		}
		digest := checksum.Sum()
		version, err := globalMigrationSeedVersion(name)
		if err != nil {
			return err
		}
		prefixes = append(prefixes, globalMigrationSeedPrefix{
			name:      name,
			version:   version,
			digest:    digest,
			cachePath: filepath.Join(s.cacheDir, globalMigrationSeedCacheKey(digest)+".db"),
		})
		byDigest[digest] = index
	}
	s.prefixes = prefixes
	s.byDigest = byDigest
	return nil
}

func (s *globalMigrationSeedStore) resolveTemplatePath(
	ctx context.Context,
	stream store.MigrationStream,
) (string, error) {
	digest, err := globalMigrationStreamDigest(stream)
	if err != nil {
		return "", err
	}
	if err := s.lock(ctx); err != nil {
		return "", err
	}
	defer s.unlock()
	if sourcePath, ok := s.templates[digest]; ok {
		return sourcePath, nil
	}
	if err := s.initLocked(); err != nil {
		return "", err
	}
	targetIndex, ok := s.byDigest[digest]
	if !ok {
		return "", fmt.Errorf("global migration template for digest %q is not initialized", digest)
	}
	target := s.prefixes[targetIndex]
	if cached, err := isNonEmptyGlobalMigrationSeedFile(target.cachePath); err != nil {
		return "", err
	} else if cached {
		s.templates[target.digest] = target.cachePath
		return target.cachePath, nil
	}
	if err := s.ensurePrefixLocked(ctx, targetIndex); err != nil {
		return "", err
	}
	return s.templates[target.digest], nil
}

func (s *globalMigrationSeedStore) ensurePrefixLocked(ctx context.Context, targetIndex int) (retErr error) {
	if err := os.MkdirAll(s.cacheDir, 0o700); err != nil {
		return fmt.Errorf("create global migration cache directory: %w", err)
	}
	fileLock := flock.New(filepath.Join(s.cacheDir, "build.lock"), flock.SetPermissions(0o600))
	locked, err := fileLock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return errors.Join(fmt.Errorf("lock global migration seed cache: %w", err), fileLock.Close())
	}
	if !locked {
		return errors.Join(errors.New("lock global migration seed cache: context ended"), fileLock.Close())
	}
	defer func() {
		retErr = errors.Join(
			retErr,
			wrapGlobalMigrationSeedCacheError("unlock", fileLock.Unlock()),
			wrapGlobalMigrationSeedCacheError("close", fileLock.Close()),
		)
	}()

	target := s.prefixes[targetIndex]
	if cached, err := isNonEmptyGlobalMigrationSeedFile(target.cachePath); err != nil {
		return err
	} else if cached {
		s.templates[target.digest] = target.cachePath
		return nil
	}
	return s.stepThroughLocked(ctx, targetIndex)
}

func (s *globalMigrationSeedStore) resetBuilderLocked(databasePath string) error {
	var errs []error
	if s.stepDB != nil {
		if err := s.stepDB.Close(); err != nil {
			errs = append(errs, fmt.Errorf("reset global migration seed builder: %w", err))
		}
		s.stepDB = nil
	}
	s.stepper = nil
	s.steppedCount = 0
	if err := os.Remove(databasePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, fmt.Errorf("remove reset global migration seed database: %w", err))
	}
	return errors.Join(errs...)
}

func (s *globalMigrationSeedStore) stepThroughLocked(ctx context.Context, targetIndex int) error {
	databasePath := filepath.Join(s.dir, GlobalDatabaseName)
	if s.stepDB != nil && targetIndex < s.steppedCount {
		if err := s.resetBuilderLocked(databasePath); err != nil {
			return err
		}
	}
	if s.stepDB == nil {
		cachedCount, err := s.seedBuilderFromCacheLocked(databasePath, targetIndex)
		if err != nil {
			return err
		}
		db, stepper, err := openGlobalMigrationSeedBuilder(ctx, databasePath)
		if err != nil {
			return err
		}
		s.stepDB = db
		s.stepper = stepper
		s.steppedCount = cachedCount
	}
	writeSnapshot := s.writeSnapshot
	if writeSnapshot == nil {
		writeSnapshot = writeGlobalMigrationSeedSnapshot
	}
	for index := s.steppedCount; index <= targetIndex; index++ {
		prefix := s.prefixes[index]
		applied, err := s.stepper.UpTo(ctx, prefix.version)
		if err != nil {
			stepErr := fmt.Errorf("apply global migration prefix through %q: %w", prefix.name, err)
			return errors.Join(stepErr, s.resetBuilderLocked(databasePath))
		}
		if applied != 1 {
			stepErr := fmt.Errorf(
				"apply global migration prefix through %q: applied %d migrations, want exactly 1",
				prefix.name,
				applied,
			)
			return errors.Join(stepErr, s.resetBuilderLocked(databasePath))
		}
		if err := writeSnapshot(databasePath, prefix); err != nil {
			return errors.Join(err, s.resetBuilderLocked(databasePath))
		}
		s.templates[prefix.digest] = prefix.cachePath
		s.steppedCount = index + 1
	}
	return nil
}

func (s *globalMigrationSeedStore) seedBuilderFromCacheLocked(
	databasePath string,
	targetIndex int,
) (int, error) {
	cachedCount := 0
	for index := 0; index <= targetIndex; index++ {
		cached, err := isNonEmptyGlobalMigrationSeedFile(s.prefixes[index].cachePath)
		if err != nil {
			return 0, err
		}
		if !cached {
			break
		}
		s.templates[s.prefixes[index].digest] = s.prefixes[index].cachePath
		cachedCount++
	}
	if cachedCount == 0 {
		return 0, nil
	}
	if err := copyGlobalMigrationSeedFile(s.prefixes[cachedCount-1].cachePath, databasePath); err != nil {
		return 0, err
	}
	return cachedCount, nil
}

func openGlobalMigrationSeedBuilder(
	ctx context.Context,
	databasePath string,
) (*sql.DB, *store.MigrationStepper, error) {
	if err := os.MkdirAll(filepath.Dir(databasePath), 0o755); err != nil {
		return nil, nil, fmt.Errorf("create global migration seed directory: %w", err)
	}
	dsn := globalMigrationSeedBuilderDSN(databasePath)
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("open global migration seed builder %q: %w", databasePath, err)
	}
	// Keep at least two connections available for foreign-key rebuild migrations.
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	if err := db.PingContext(ctx); err != nil {
		return nil, nil, errors.Join(
			fmt.Errorf("ping global migration seed builder %q: %w", databasePath, err),
			db.Close(),
		)
	}
	stepper, err := store.NewMigrationStepper(ctx, db, MigrationStream())
	if err != nil {
		return nil, nil, errors.Join(
			fmt.Errorf("create incremental global migration provider: %w", err),
			db.Close(),
		)
	}
	return db, stepper, nil
}

func globalMigrationSeedBuilderDSN(databasePath string) string {
	u := url.URL{
		Scheme: "file",
		Path:   store.SqliteFilePath(databasePath),
	}
	query := u.Query()
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", store.DefaultSQLiteBusyTimeoutMS))
	query.Add("_pragma", "foreign_keys(ON)")
	// Ephemeral fixture builder snapshots are published atomically via temp file + rename.
	// Keeping the rollback journal in memory avoids 254 per-step WAL checkpoints and fsyncs
	// while writing committed pages directly into databasePath in standard rollback format.
	query.Add("_pragma", "journal_mode(MEMORY)")
	query.Add("_pragma", "synchronous(OFF)")
	query.Add("_pragma", "temp_store(MEMORY)")
	query.Add("_pragma", "cache_size(-16384)")
	u.RawQuery = query.Encode()
	return u.String()
}

func isNonEmptyGlobalMigrationSeedFile(filePath string) (bool, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("stat global migration snapshot %q: %w", filePath, err)
	}
	return info.Size() > 0, nil
}

func buildGlobalMigrationTestSeedsWithNames(
	ctx context.Context,
	dir string,
	cacheDir string,
	names []string,
) (databasePath string, templates map[string]string, err error) {
	if len(names) == 0 {
		return "", nil, errors.New("build global migration seeds: migration list is empty")
	}
	seedStore := newGlobalMigrationSeedStoreWithNames(dir, cacheDir, names)
	defer func() {
		err = errors.Join(err, seedStore.close())
	}()

	if lockErr := seedStore.lock(ctx); lockErr != nil {
		return "", nil, lockErr
	}
	if initErr := seedStore.initLocked(); initErr != nil {
		seedStore.unlock()
		return "", nil, initErr
	}
	for index := range seedStore.prefixes {
		if stepErr := seedStore.ensurePrefixLocked(ctx, index); stepErr != nil {
			seedStore.unlock()
			return "", nil, stepErr
		}
	}
	templates = make(map[string]string, len(seedStore.prefixes))
	for _, prefix := range seedStore.prefixes {
		templates[prefix.digest] = prefix.cachePath
	}
	lastCachePath := seedStore.prefixes[len(seedStore.prefixes)-1].cachePath
	seedStore.unlock()

	if closeErr := seedStore.close(); closeErr != nil {
		return "", nil, fmt.Errorf("close global migration seed database: %w", closeErr)
	}
	databasePath = filepath.Join(dir, GlobalDatabaseName)
	if _, statErr := os.Stat(databasePath); errors.Is(statErr, os.ErrNotExist) {
		if copyErr := copyGlobalMigrationSeedFile(lastCachePath, databasePath); copyErr != nil {
			return "", nil, copyErr
		}
	}
	if valErr := validateGlobalMigrationSeed(ctx, databasePath, names); valErr != nil {
		return "", nil, valErr
	}
	return databasePath, templates, nil
}

func validateGlobalMigrationSeed(ctx context.Context, databasePath string, names []string) (err error) {
	stream, _, err := makeGlobalMigrationPrefix(names)
	if err != nil {
		return err
	}
	database, err := store.OpenSQLiteDatabase(ctx, databasePath, nil)
	if err != nil {
		return fmt.Errorf("open global migration seed for validation: %w", err)
	}
	defer func() {
		if closeErr := database.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close validated global migration seed: %w", closeErr))
		}
	}()
	if err := store.RequireCurrent(ctx, database, stream); err != nil {
		return fmt.Errorf("validate global migration seed version: %w", err)
	}
	var integrity string
	if err := database.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("check global migration seed integrity: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("check global migration seed integrity: got %q, want ok", integrity)
	}
	return nil
}

func globalMigrationSeedVersion(name string) (int64, error) {
	versionText, _, found := strings.Cut(name, "_")
	if !found {
		return 0, fmt.Errorf("parse global migration version from %q: missing underscore", name)
	}
	version, err := strconv.ParseInt(versionText, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse global migration version from %q: %w", name, err)
	}
	return version, nil
}

func wrapGlobalMigrationSeedCacheError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s global migration seed cache lock: %w", operation, err)
}

func globalMigrationSeedCacheDir() (string, error) {
	cacheBase := strings.TrimSpace(os.Getenv("GOCACHE"))
	if cacheBase == "" {
		userCacheDir, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("resolve user cache directory for global migration seeds: %w", err)
		}
		cacheBase = filepath.Join(userCacheDir, "go-build")
	}
	return filepath.Join(cacheBase, "compozy", "globaldb-migration-seeds", globalMigrationSeedCacheVersion), nil
}

func globalMigrationSeedCacheKey(digest string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(digest)))
}

func writeGlobalMigrationSeedSnapshot(
	databasePath string,
	prefix globalMigrationSeedPrefix,
) (err error) {
	if cached, statErr := isNonEmptyGlobalMigrationSeedFile(prefix.cachePath); statErr != nil {
		return statErr
	} else if cached {
		return nil
	}
	temporaryPath := fmt.Sprintf("%s.tmp-%d", prefix.cachePath, os.Getpid())
	if err := os.Remove(temporaryPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale global migration snapshot temp file %q: %w", temporaryPath, err)
	}
	defer func() {
		if err == nil {
			return
		}
		if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(
				err,
				fmt.Errorf("remove failed global migration snapshot %q: %w", temporaryPath, removeErr),
			)
		}
	}()
	if err := copyGlobalMigrationSeedFile(databasePath, temporaryPath); err != nil {
		return fmt.Errorf("snapshot global migration prefix through %q: %w", prefix.name, err)
	}
	if err := os.Rename(temporaryPath, prefix.cachePath); err != nil {
		return fmt.Errorf("publish global migration snapshot %q: %w", prefix.cachePath, err)
	}
	return nil
}

func copyGlobalMigrationTemplate(ctx context.Context, targetPath string, stream store.MigrationStream) error {
	if testGlobalDBMigrationSeeds == nil {
		return errors.New("global migration seed store is not initialized")
	}
	sourcePath, err := testGlobalDBMigrationSeeds.resolveTemplatePath(ctx, stream)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return fmt.Errorf("create global migration target directory: %w", err)
	}
	return copyGlobalMigrationSeedFile(sourcePath, targetPath)
}

func copyGlobalMigrationSeedFile(sourcePath, targetPath string) (err error) {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open global migration seed source %q: %w", sourcePath, err)
	}
	defer func() {
		if closeErr := source.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close global migration seed source %q: %w", sourcePath, closeErr))
		}
	}()
	target, err := os.OpenFile(targetPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open global migration seed target %q: %w", targetPath, err)
	}
	defer func() {
		if closeErr := target.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close global migration seed target %q: %w", targetPath, closeErr))
		}
	}()
	if _, err := io.Copy(target, source); err != nil {
		return fmt.Errorf("copy global migration seed %q to %q: %w", sourcePath, targetPath, err)
	}
	return nil
}

func TestGlobalMigrationTestSeedCache(t *testing.T) {
	t.Parallel()
	names, err := canonicalGlobalMigrationNames()
	if err != nil {
		t.Fatalf("canonicalGlobalMigrationNames() error = %v", err)
	}
	names = names[:3]

	t.Run("Should reuse persisted snapshots across cache builds", func(t *testing.T) {
		t.Parallel()
		cacheDir := t.TempDir()
		_, firstTemplates, err := buildGlobalMigrationTestSeedsWithNames(t.Context(), t.TempDir(), cacheDir, names[:2])
		if err != nil {
			t.Fatalf("first buildGlobalMigrationTestSeedsWithNames() error = %v", err)
		}
		for _, templatePath := range firstTemplates {
			if err := os.Chmod(templatePath, 0o400); err != nil {
				t.Fatalf("make cached template read-only: %v", err)
			}
		}
		_, secondTemplates, err := buildGlobalMigrationTestSeedsWithNames(t.Context(), t.TempDir(), cacheDir, names[:2])
		if err != nil {
			t.Fatalf("second buildGlobalMigrationTestSeedsWithNames() error = %v", err)
		}
		if len(secondTemplates) != len(firstTemplates) {
			t.Fatalf("second template count = %d, want %d", len(secondTemplates), len(firstTemplates))
		}
		for digest, firstTemplate := range firstTemplates {
			if secondTemplates[digest] != firstTemplate {
				t.Fatalf("template %q path = %q, want cached %q", digest, secondTemplates[digest], firstTemplate)
			}
		}
	})

	t.Run(
		"Should build migration prefixes lazily on demand and serve earlier versions without replaying",
		func(t *testing.T) {
			t.Parallel()
			cacheDir := t.TempDir()
			seedStore := newGlobalMigrationSeedStoreWithNames(t.TempDir(), cacheDir, names)
			t.Cleanup(func() {
				if closeErr := seedStore.close(); closeErr != nil {
					t.Errorf("close lazy seed store: %v", closeErr)
				}
			})

			prefix2 := globalMigrationPrefix(t, names[:2]...)
			path2, err := seedStore.resolveTemplatePath(t.Context(), prefix2)
			if err != nil {
				t.Fatalf("resolveTemplatePath(v2) error = %v", err)
			}
			if seedStore.steppedCount != 2 {
				t.Fatalf("steppedCount after v2 = %d, want 2 (v3 must not be built yet)", seedStore.steppedCount)
			}
			if err := validateGlobalMigrationSeed(t.Context(), path2, names[:2]); err != nil {
				t.Fatalf("validate v2 lazy snapshot error = %v", err)
			}

			prefix1 := globalMigrationPrefix(t, names[:1]...)
			path1, err := seedStore.resolveTemplatePath(t.Context(), prefix1)
			if err != nil {
				t.Fatalf("resolveTemplatePath(v1) error = %v", err)
			}
			if seedStore.steppedCount != 2 {
				t.Fatalf("steppedCount after earlier v1 lookup = %d, want unchanged 2", seedStore.steppedCount)
			}
			if err := validateGlobalMigrationSeed(t.Context(), path1, names[:1]); err != nil {
				t.Fatalf("validate v1 lazy snapshot error = %v", err)
			}

			prefix3 := globalMigrationPrefix(t, names[:3]...)
			path3, err := seedStore.resolveTemplatePath(t.Context(), prefix3)
			if err != nil {
				t.Fatalf("resolveTemplatePath(v3) error = %v", err)
			}
			if seedStore.steppedCount != 3 {
				t.Fatalf("steppedCount after incremental v3 = %d, want 3", seedStore.steppedCount)
			}
			if err := validateGlobalMigrationSeed(t.Context(), path3, names[:3]); err != nil {
				t.Fatalf("validate v3 lazy snapshot error = %v", err)
			}
		},
	)

	t.Run("Should recover seed builder after snapshot publication failure", func(t *testing.T) {
		t.Parallel()
		cacheDir := t.TempDir()
		seedStore := newGlobalMigrationSeedStoreWithNames(t.TempDir(), cacheDir, names)
		t.Cleanup(func() {
			if closeErr := seedStore.close(); closeErr != nil {
				t.Errorf("close lazy seed store: %v", closeErr)
			}
		})

		failOnce := true
		publishErr := errors.New("simulated snapshot rename failure")
		seedStore.writeSnapshot = func(databasePath string, prefix globalMigrationSeedPrefix) error {
			if failOnce && prefix.name == names[1] {
				failOnce = false
				return publishErr
			}
			return writeGlobalMigrationSeedSnapshot(databasePath, prefix)
		}

		prefix2 := globalMigrationPrefix(t, names[:2]...)
		if _, err := seedStore.resolveTemplatePath(t.Context(), prefix2); !errors.Is(err, publishErr) {
			t.Fatalf("first resolveTemplatePath(v2) error = %v, want %v", err, publishErr)
		}
		if seedStore.stepDB != nil || seedStore.steppedCount != 0 {
			t.Fatalf("builder not reset after publication failure: stepDB=%v steppedCount=%d",
				seedStore.stepDB, seedStore.steppedCount)
		}

		path2, err := seedStore.resolveTemplatePath(t.Context(), prefix2)
		if err != nil {
			t.Fatalf("retry resolveTemplatePath(v2) error = %v", err)
		}
		if err := validateGlobalMigrationSeed(t.Context(), path2, names[:2]); err != nil {
			t.Fatalf("validate recovered v2 snapshot error = %v", err)
		}
	})

	t.Run("Should honor context cancellation while waiting for the in-process seed lock", func(t *testing.T) {
		t.Parallel()
		seedStore := newGlobalMigrationSeedStoreWithNames(t.TempDir(), t.TempDir(), names)
		seedStore.lockCh <- struct{}{}
		t.Cleanup(seedStore.unlock)

		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		prefix1 := globalMigrationPrefix(t, names[:1]...)
		_, err := seedStore.resolveTemplatePath(canceledCtx, prefix1)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("resolveTemplatePath(canceled ctx) error = %v, want context.Canceled", err)
		}
	})
}

func globalMigrationPrefix(t *testing.T, names ...string) store.MigrationStream {
	t.Helper()
	stream, _, err := makeGlobalMigrationPrefix(names)
	if err != nil {
		t.Fatalf("build global migration prefix: %v", err)
	}
	return stream
}

func globalMigrationPrefixBefore(t *testing.T, excludedMigration string) store.MigrationStream {
	t.Helper()
	names, err := canonicalGlobalMigrationNames()
	if err != nil {
		t.Fatalf("list global migration prefix: %v", err)
	}
	index, _ := slices.BinarySearch(names, excludedMigration)
	return globalMigrationPrefix(t, names[:index]...)
}

func makeGlobalMigrationPrefix(names []string) (store.MigrationStream, string, error) {
	fullStream := MigrationStream()
	memoryDirectory := &atlasmigrate.MemDir{}
	files := fstest.MapFS{}
	for _, name := range names {
		contents, err := fs.ReadFile(fullStream.FS, path.Join(fullStream.Dir, name))
		if err != nil {
			return store.MigrationStream{}, "", fmt.Errorf("read global migration %q: %w", name, err)
		}
		if err := memoryDirectory.WriteFile(name, contents); err != nil {
			return store.MigrationStream{}, "", fmt.Errorf("write in-memory global migration %q: %w", name, err)
		}
		files[path.Join(fullStream.Dir, name)] = &fstest.MapFile{Data: append([]byte(nil), contents...)}
	}
	checksum, err := memoryDirectory.Checksum()
	if err != nil {
		return store.MigrationStream{}, "", fmt.Errorf("checksum global migration prefix: %w", err)
	}
	checksumBytes, err := checksum.MarshalText()
	if err != nil {
		return store.MigrationStream{}, "", fmt.Errorf("marshal global migration prefix checksum: %w", err)
	}
	files[path.Join(fullStream.Dir, atlasmigrate.HashFileName)] = &fstest.MapFile{Data: checksumBytes}
	fullStream.FS = files
	return fullStream, checksum.Sum(), nil
}

func canonicalGlobalMigrationNames() ([]string, error) {
	stream := MigrationStream()
	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		return nil, fmt.Errorf("read global migration directory: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	return names, nil
}

func globalMigrationStreamDigest(stream store.MigrationStream) (string, error) {
	checksumBytes, err := fs.ReadFile(stream.FS, path.Join(stream.Dir, atlasmigrate.HashFileName))
	if err != nil {
		return "", fmt.Errorf("read global migration prefix checksum: %w", err)
	}
	var checksum atlasmigrate.HashFile
	if err := checksum.UnmarshalText(checksumBytes); err != nil {
		return "", fmt.Errorf("parse global migration prefix checksum: %w", err)
	}
	return checksum.Sum(), nil
}
