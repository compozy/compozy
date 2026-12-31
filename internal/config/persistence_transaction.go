package config

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	configOverlayLockFilename    = ".config-overlay.lock"
	configOverlayLockFileMode    = 0o600
	configOverlayLockPollDelay   = 10 * time.Millisecond
	configOverlayLockWaitTimeout = 10 * time.Second
)

type configOverlayTxnEntry struct {
	sem  chan struct{}
	refs int
}

var (
	// configOverlayTxnSems serializes multi-step overlay transactions per home directory
	// in-process with context-cancellable acquisition before acquiring the cross-process file lock.
	configOverlayTxnSemsMu sync.Mutex
	configOverlayTxnSems   = map[string]*configOverlayTxnEntry{}
	// configOverlayWriteMu guards low-level overlay publication and retirement archive swaps.
	// Always acquire the per-home transaction lock before configOverlayWriteMu.
	configOverlayWriteMu sync.Mutex
)

func acquireConfigOverlayTxnLock(ctx context.Context, homePaths HomePaths) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(homePaths.HomeDir)
	if key != "" {
		key = filepath.Clean(key)
	}
	configOverlayTxnSemsMu.Lock()
	entry, ok := configOverlayTxnSems[key]
	if !ok {
		entry = &configOverlayTxnEntry{sem: make(chan struct{}, 1)}
		configOverlayTxnSems[key] = entry
	}
	entry.refs++
	configOverlayTxnSemsMu.Unlock()

	releaseRef := func() {
		configOverlayTxnSemsMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(configOverlayTxnSems, key)
		}
		configOverlayTxnSemsMu.Unlock()
	}
	select {
	case entry.sem <- struct{}{}:
		return func() {
			<-entry.sem
			releaseRef()
		}, nil
	case <-ctx.Done():
		releaseRef()
		return nil, fmt.Errorf("config: acquire config overlay transaction lock: %w", ctx.Err())
	}
}

// OverlayCommitCleanupError reports cleanup errors (such as closing the parent directory or
// releasing the cross-process lock) that occurred only after the overlay mutation had already
// committed durably to disk.
type OverlayCommitCleanupError struct {
	Err error
}

func (e *OverlayCommitCleanupError) Error() string {
	if e == nil || e.Err == nil {
		return "config: post-commit overlay cleanup failed"
	}
	return fmt.Sprintf("config: post-commit overlay cleanup: %v", e.Err)
}

func (e *OverlayCommitCleanupError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// IsOverlayCommittedCleanupError reports whether err represents only cleanup failures raised
// after the config overlay mutation had already committed durably to disk.
func IsOverlayCommittedCleanupError(err error) bool {
	if err == nil {
		return false
	}
	_, ok := errors.AsType[*OverlayCommitCleanupError](err)
	return ok
}

func joinOverlayPostCommitCleanup(currentErr, cleanupErr error, committed bool) error {
	if cleanupErr == nil {
		return currentErr
	}
	if !committed {
		return errors.Join(currentErr, cleanupErr)
	}
	if currentErr == nil {
		return &OverlayCommitCleanupError{Err: cleanupErr}
	}
	if existing, ok := errors.AsType[*OverlayCommitCleanupError](currentErr); ok {
		return &OverlayCommitCleanupError{Err: errors.Join(existing.Err, cleanupErr)}
	}
	return errors.Join(currentErr, cleanupErr)
}

// OverlayWriteLock represents a held in-process and cross-process config overlay write lock.
type OverlayWriteLock struct {
	homePaths HomePaths
	committed bool
}

// EditConfigOverlay applies one validated mutation while the caller already holds the
// overlay write lock acquired via WithConfigOverlayLock.
func (l *OverlayWriteLock) EditConfigOverlay(
	workspaceRoot string,
	target WriteTarget,
	mutate func(*OverlayEditor) error,
) (Config, error) {
	if l == nil {
		return Config{}, errors.New("config: overlay write lock is required")
	}
	l.committed = false
	cfg, err := editConfigOverlayAndApplyLocked(l.homePaths, workspaceRoot, target, mutate, nil)
	if err == nil || IsOverlayCommittedCleanupError(err) {
		l.committed = true
	}
	return cfg, err
}

// WithConfigOverlayLock holds both the in-process transaction lock and a cross-process file
// lock for homePaths across fn so callers can perform an atomic compare-and-write against
// concurrent writers (such as CLI `compozy config set` and daemon settings saves).
func WithConfigOverlayLock(
	ctx context.Context,
	homePaths HomePaths,
	fn func(*OverlayWriteLock) error,
) error {
	return withConfigOverlayLock(ctx, homePaths, acquireConfigOverlayFileLock, fn)
}

func withConfigOverlayLock(
	ctx context.Context,
	homePaths HomePaths,
	acquireFileLock func(context.Context, HomePaths) (func() error, error),
	fn func(*OverlayWriteLock) error,
) (returnErr error) {
	if fn == nil {
		return errors.New("config: overlay lock callback is required")
	}
	releaseTxn, err := acquireConfigOverlayTxnLock(ctx, homePaths)
	if err != nil {
		return err
	}
	defer releaseTxn()
	release, err := acquireFileLock(ctx, homePaths)
	if err != nil {
		return err
	}
	lock := &OverlayWriteLock{homePaths: homePaths}
	defer func() {
		returnErr = joinOverlayPostCommitCleanup(returnErr, release(), lock.committed)
	}()
	return fn(lock)
}

func acquireConfigOverlayFileLock(ctx context.Context, homePaths HomePaths) (func() error, error) {
	homeDir := strings.TrimSpace(homePaths.HomeDir)
	if homeDir == "" {
		return func() error { return nil }, nil
	}
	if err := os.MkdirAll(homeDir, privateDirMode); err != nil {
		return nil, fmt.Errorf("config: prepare config overlay lock directory: %w", err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	lockCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		lockCtx, cancel = context.WithTimeout(ctx, configOverlayLockWaitTimeout)
		defer cancel()
	}
	lockPath := filepath.Join(homeDir, configOverlayLockFilename)
	fileLock := flock.New(lockPath, flock.SetPermissions(configOverlayLockFileMode))
	locked, err := fileLock.TryLockContext(lockCtx, configOverlayLockPollDelay)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.Join(
				fmt.Errorf(
					"config: timed out waiting for config overlay lock "+
						"(another Compozy process is updating config; retry shortly): %w",
					err,
				),
				fileLock.Close(),
			)
		}
		return nil, errors.Join(
			fmt.Errorf("config: acquire config overlay lock: %w", err),
			fileLock.Close(),
		)
	}
	if !locked {
		return nil, errors.Join(
			errors.New(
				"config: config overlay lock unavailable "+
					"(another Compozy process is updating config; retry shortly)",
			),
			fileLock.Close(),
		)
	}
	return func() error {
		return errors.Join(fileLock.Unlock(), fileLock.Close())
	}, nil
}

// EditConfigOverlayAndApply restores rejected writes; apply must not re-enter overlay mutation.
func EditConfigOverlayAndApply(
	homePaths HomePaths,
	workspaceRoot string,
	target WriteTarget,
	mutate func(*OverlayEditor) error,
	apply func(Config) error,
) (cfg Config, err error) {
	if !target.isConfigTarget() {
		return Config{}, fmt.Errorf("config: write target %q is not a config overlay", target.Kind())
	}
	if mutate == nil {
		return Config{}, errors.New("config: config overlay mutation is required")
	}
	releaseTxn, txnErr := acquireConfigOverlayTxnLock(context.Background(), homePaths)
	if txnErr != nil {
		return Config{}, txnErr
	}
	defer releaseTxn()
	release, lockErr := acquireConfigOverlayFileLock(context.Background(), homePaths)
	if lockErr != nil {
		return Config{}, lockErr
	}
	defer func() {
		committed := err == nil || IsOverlayCommittedCleanupError(err)
		err = joinOverlayPostCommitCleanup(err, release(), committed)
	}()
	return editConfigOverlayAndApplyLocked(homePaths, workspaceRoot, target, mutate, apply)
}

func prepareOverlayEditor(target WriteTarget, original []byte, existed bool) (*OverlayEditor, []byte, error) {
	contents, err := archiveRetiredSkillMarketplace(original, target.path)
	if err != nil {
		return nil, nil, err
	}
	// Same order as migrateRetiredConfigKeys, so a write to an overlay that still carries retired
	// settings validates the document the loader would read.
	contents, _, err = archiveRetiredMemorySettings(contents, target.path)
	if err != nil {
		return nil, nil, err
	}
	contents, _, err = migrateRetiredAlwaysOnTable(contents, target.path)
	if err != nil {
		return nil, nil, err
	}
	contents, _ = archiveWrittenGeneralDefaults(contents)
	editor, err := newOverlayEditor(target.path, contents)
	if err != nil {
		return nil, nil, err
	}
	editor.scope = target.Scope()
	// A new global config records the host zone as the user zone; automation inherits it. Existing
	// overlays are never rewritten, so their schedules keep the zone they resolved to before.
	if !existed && target.kind == WriteTargetGlobalConfig {
		if err := editor.SetValue([]string{"defaults", "timezone"}, cmp.Or(HostTimezone(), "UTC")); err != nil {
			return nil, nil, err
		}
	}
	return editor, contents, nil
}

func editConfigOverlayAndApplyLocked(
	homePaths HomePaths,
	workspaceRoot string,
	target WriteTarget,
	mutate func(*OverlayEditor) error,
	apply func(Config) error,
) (cfg Config, err error) {
	if !target.isConfigTarget() {
		return Config{}, fmt.Errorf("config: write target %q is not a config overlay", target.Kind())
	}
	if mutate == nil {
		return Config{}, errors.New("config: config overlay mutation is required")
	}
	configOverlayWriteMu.Lock()
	defer configOverlayWriteMu.Unlock()
	original, existed, err := readOptionalRegularFile(target.path, "config overlay")
	if err != nil {
		return Config{}, err
	}
	editor, contents, err := prepareOverlayEditor(target, original, existed)
	if err != nil {
		return Config{}, err
	}
	if err := mutate(editor); err != nil {
		return Config{}, err
	}
	rendered, err := editor.Bytes()
	if err != nil {
		return Config{}, err
	}
	if err := validateTimezoneWrite(target, contents, rendered); err != nil {
		return Config{}, err
	}
	finalCfg, err := validateEffectiveConfigWriteLocked(homePaths, workspaceRoot, target, rendered)
	if err != nil {
		return Config{}, err
	}
	directory, name, err := fileutil.OpenOrCreateParentDirectory(target.path, privateDirMode)
	if err != nil {
		return Config{}, err
	}
	committed := false
	defer func() {
		err = joinOverlayPostCommitCleanup(err, directory.Close(), committed)
	}()
	if err := requireOverlayContents(directory, name, target.path, original, existed); err != nil {
		return Config{}, err
	}
	rollback := func() error {
		return restoreConfigOverlay(directory, name, target.path, original, rendered, existed)
	}
	if err := writePersistedFileInDirectory(directory, name, target.path, rendered, true); err != nil {
		return Config{}, errors.Join(err, rollback())
	}
	if apply != nil {
		if applyErr := apply(finalCfg); applyErr != nil {
			return Config{}, errors.Join(applyErr, rollback())
		}
	}
	committed = true
	return finalCfg, nil
}

func requireOverlayContents(directory *fileutil.Directory, name, path string, expected []byte, existed bool) error {
	current, exists, err := readOptionalRegularFileFromDirectory(directory, name, path, "config overlay")
	if err != nil {
		return err
	}
	if exists != existed || !bytes.Equal(current, expected) {
		return errors.New("config: overlay changed during mutation; retry against the current file")
	}
	return nil
}

func restoreConfigOverlay(
	directory *fileutil.Directory,
	name, path string,
	original, rendered []byte,
	existed bool,
) error {
	current, exists, err := readOptionalRegularFileFromDirectory(directory, name, path, "config overlay")
	if err != nil {
		return fmt.Errorf("config: inspect rejected overlay: %w", err)
	}
	if exists == existed && bytes.Equal(current, original) {
		return nil
	}
	if !exists || !bytes.Equal(current, rendered) {
		return errors.New("config: preserve concurrent overlay edit during rollback; retry against the current file")
	}
	if existed {
		err = writePersistedFileInDirectory(directory, name, path, original, true)
	} else {
		err = directory.RemoveRegularFile(name)
	}
	if err != nil {
		return fmt.Errorf("config: restore rejected overlay: %w", err)
	}
	return nil
}
