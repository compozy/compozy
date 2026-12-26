package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/ctxlock"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

const (
	windowManagerStateDomain     = "window_manager"
	windowManagerSnapshotKeyStem = "snapshot"
)

// windowManagerSnapshotKey partitions the per-workspace aggregate by profile:
// desktops are per-profile working state, so one workspace holds one document
// per profile rather than one document overall (US-026).
func windowManagerSnapshotKey(profileID string) string {
	return statekeys.Snapshot(profileID)
}

// windowManagerSnapshotProfile reports the profile a stored aggregate key owns.
func windowManagerSnapshotProfile(key string) (string, bool) {
	profileID, partitioned := strings.CutPrefix(key, windowManagerSnapshotKeyStem+":")
	if !partitioned || profileID == "" {
		return "", false
	}
	return profileID, true
}

// A commit needs the previous revision and windows for Browser links. Keep one validated
// document per profile. The commit still reads the store and compares the complete value.
type windowManagerCommitBase struct {
	encoded   []byte
	workspace windowmanager.WorkspaceID
	revision  windowmanager.Revision
	windows   map[windowmanager.WindowID]windowmanager.Window
}

// windowManagerRepository persists one typed aggregate per workspace, for one profile.
type windowManagerRepository struct {
	browserHomes browserLayoutSource
	service      clientstate.Service
	profileID    string
	logger       *slog.Logger

	lastRead atomic.Pointer[windowManagerCommitBase]
	mu       sync.Mutex
	locks    map[windowmanager.WorkspaceID]*ctxlock.Mutex
	// emptyDesktopsSettled caches the workspaces whose durable empty-desktop marker this process
	// has seen or written; see emptyDesktopsPending.
	emptyDesktopsSettled sync.Map
	// Each partition lock protects the live Browser links for that desktop.
	liveBrowserLayouts     sync.Map
	deferredBrowserLayouts sync.Map

	// writeMu guards the durable-write section, not just the flag: a commit holds
	// it shared from before its seal check until after its store write returns, so
	// sealing — which takes it exclusively — cannot overtake a write already in
	// flight.
	writeMu sync.RWMutex
	sealed  bool
}

// errWindowManagerProfileDeleted refuses durable writes for a profile whose
// desktops are being removed.
var errWindowManagerProfileDeleted = errors.New("daemon: window-manager profile was deleted")

// seal closes this profile's write path for good and waits for the writes already
// inside it.
//
// Deletion enumerates and removes stored arrangements, so a commit that is midway
// through its store write must finish before the enumeration starts — otherwise it
// lands afterwards and resurrects the partition that was just removed. Taking the
// write lock exclusively is that barrier: it returns only once every earlier commit
// has left the section, and every later one fails before it writes.
func (r *windowManagerRepository) seal() {
	r.writeMu.Lock()
	r.sealed = true
	r.lastRead.Store(nil)
	r.writeMu.Unlock()
}

type windowManagerRepositoryOption func(*windowManagerRepository)

func withWindowManagerRepositoryLogger(logger *slog.Logger) windowManagerRepositoryOption {
	return func(repository *windowManagerRepository) {
		if logger != nil {
			repository.logger = logger
		}
	}
}

var _ windowmanager.Repository = (*windowManagerRepository)(nil)

func newWindowManagerRepository(
	service clientstate.Service,
	profileID string,
	options ...windowManagerRepositoryOption,
) (*windowManagerRepository, error) {
	if service == nil {
		return nil, errors.New("daemon: window-manager client-state service is required")
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return nil, errors.New("daemon: window-manager profile is required")
	}
	repository := &windowManagerRepository{
		service:   service,
		profileID: profileID,
		logger:    slog.Default(),
		locks:     make(map[windowmanager.WorkspaceID]*ctxlock.Mutex),
	}
	for _, option := range options {
		if option != nil {
			option(repository)
		}
	}
	return repository, nil
}

func (r *windowManagerRepository) Load(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
) (windowmanager.Snapshot, error) {
	snapshot, _, err := r.LoadWithRepairs(ctx, workspaceID)
	return snapshot, err
}

// LoadWithRepairs reports the current windows that changed in this read's durable write.
func (r *windowManagerRepository) LoadWithRepairs(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
) (windowmanager.Snapshot, []windowmanager.WindowID, error) {
	unlock, err := r.lockWorkspace(ctx, workspaceID)
	if err != nil {
		return windowmanager.Snapshot{}, nil, err
	}
	defer unlock()
	// Shared for the whole body: migration below writes, and a sealed profile
	// has no arrangement left to read. Reporting it as absent lets the tab
	// activation coalescer drop its pending flush quietly
	// while the manager closes.
	r.writeMu.RLock()
	defer r.writeMu.RUnlock()
	if r.sealed {
		return windowmanager.Snapshot{}, nil, fmt.Errorf(
			"daemon: load snapshot: %w",
			windowmanager.ErrSnapshotNotFound,
		)
	}
	return r.loadBrowserLayout(ctx, workspaceID, nil)
}

func (r *windowManagerRepository) loadBrowserLayout(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
	lookup windowmanager.BrowserHomeLookup,
) (windowmanager.Snapshot, []windowmanager.WindowID, error) {
	entry, err := r.service.Get(
		ctx,
		clientstate.WorkspaceID(workspaceID),
		windowManagerStateDomain,
		windowManagerSnapshotKey(r.profileID),
	)
	if err != nil {
		return windowmanager.Snapshot{}, nil, mapWindowManagerStoreError("load snapshot", err)
	}
	version := storedWindowManagerSnapshotVersion(entry.Value)
	if version < windowmanager.SnapshotVersion {
		snapshot, err := r.migrateSnapshot(ctx, workspaceID, entry)
		return snapshot, nil, err
	}
	snapshot, err := decodeWindowManagerSnapshot(entry.Value, workspaceID, version)
	if err != nil {
		return snapshot, nil, err
	}
	r.lastRead.Store(&windowManagerCommitBase{
		encoded: entry.Value, workspace: workspaceID, revision: snapshot.Revision, windows: snapshot.CloneWindows(),
	})
	// Read the notice first. A later read error must not hide a committed repair from subscribers.
	status, err := r.readMigrationRecord(ctx, workspaceID)
	if err != nil {
		return snapshot, nil, err
	}
	var notice *windowmanager.MigrationStatus
	if status.State != "none" && !status.Acknowledged {
		status, err = r.countSupersededBackups(ctx, workspaceID, status)
		if err != nil {
			return snapshot, nil, err
		}
		notice = &status
	}
	snapshot, repaired, err := r.reconcileLoadedSnapshot(ctx, workspaceID, snapshot, entry, lookup)
	if err != nil {
		return snapshot, nil, err
	}
	snapshot.Migration = notice
	return snapshot, repaired, nil
}

func (r *windowManagerRepository) Commit(ctx context.Context, commit *windowmanager.Commit) error {
	if err := validateWindowManagerCommit(commit); err != nil {
		return err
	}
	unlock, err := r.lockWorkspace(ctx, commit.WorkspaceID)
	if err != nil {
		return err
	}
	defer unlock()
	// Held shared across the whole durable write below, so a seal cannot slip
	// between this check and the store write it guards.
	r.writeMu.RLock()
	defer r.writeMu.RUnlock()
	if r.sealed {
		return errWindowManagerProfileDeleted
	}

	current, entryRevision, exists, err := r.loadCurrent(ctx, commit.WorkspaceID)
	if err != nil {
		return err
	}
	currentRevision := windowmanager.Revision(0)
	if exists {
		currentRevision = current.Revision
	}
	if currentRevision != commit.ExpectedRevision {
		return &windowmanager.RevisionConflictError{
			Expected: commit.ExpectedRevision,
			Current:  currentRevision,
		}
	}

	snapshot := commit.Snapshot
	snapshot.Migration = nil
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("daemon: encode window-manager snapshot: %w", err)
	}
	ops := []clientstate.Op{{
		Kind:  clientstate.OpPut,
		Key:   windowManagerSnapshotKey(r.profileID),
		Value: encoded,
		IfRev: entryRevision,
	}}
	// A committed aggregate never holds a seeded New Tab, so mark it settled (#1799).
	_, settled := r.emptyDesktopsSettled.Load(commit.WorkspaceID)
	if !settled {
		ops = append(ops, r.emptyDesktopsMarker())
	}
	entries, err := r.service.Apply(
		ctx,
		clientstate.WorkspaceID(commit.WorkspaceID),
		windowManagerStateDomain,
		ops,
		clientstate.ApplyOptions{Origin: commit.Event.Origin},
	)
	if err != nil {
		if errors.Is(err, clientstate.ErrRevConflict) {
			return &windowmanager.RevisionConflictError{
				Expected: commit.ExpectedRevision,
				Current:  currentRevision,
			}
		}
		return mapWindowManagerStoreError("commit snapshot", err)
	}
	if len(entries) != len(ops) || entries[0].Deleted {
		return errors.New("daemon: window-manager snapshot commit returned an invalid result")
	}
	r.trackBrowserLinks(ctx, &current, &snapshot, commit.Event.CommandID)
	r.emptyDesktopsSettled.Store(commit.WorkspaceID, struct{}{})
	return nil
}

func (r *windowManagerRepository) DeleteWorkspace(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
) error {
	unlock, err := r.lockWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	defer unlock()
	r.writeMu.RLock()
	defer r.writeMu.RUnlock()
	// Deleting a workspace's copy of an already-removed profile is a no-op.
	if r.sealed {
		return nil
	}

	if err := r.purgePartition(ctx, workspaceID); err != nil {
		return err
	}
	r.liveBrowserLayouts.Delete(workspaceID)
	r.deferredBrowserLayouts.Delete(workspaceID)
	r.forgetCommitBase(workspaceID)
	r.emptyDesktopsSettled.Delete(workspaceID)
	return nil
}

// loadCurrent reads the revision and previous windows. Other snapshot fields can be absent.
func (r *windowManagerRepository) loadCurrent(
	ctx context.Context,
	workspaceID windowmanager.WorkspaceID,
) (windowmanager.Snapshot, uint64, bool, error) {
	entry, err := r.service.Get(
		ctx,
		clientstate.WorkspaceID(workspaceID),
		windowManagerStateDomain,
		windowManagerSnapshotKey(r.profileID),
	)
	if errors.Is(err, clientstate.ErrNotFound) {
		return windowmanager.Snapshot{}, 0, false, nil
	}
	if err != nil {
		return windowmanager.Snapshot{}, 0, false, mapWindowManagerStoreError(
			"load current snapshot",
			err,
		)
	}
	if base := r.lastRead.Load(); base != nil && base.workspace == workspaceID &&
		bytes.Equal(base.encoded, entry.Value) {
		r.lastRead.CompareAndSwap(base, nil)
		return windowmanager.Snapshot{
			WorkspaceID: workspaceID, Revision: base.revision, Windows: base.windows,
		}, entry.Rev, true, nil
	}
	snapshot, err := decodeWindowManagerSnapshot(
		entry.Value,
		workspaceID,
		storedWindowManagerSnapshotVersion(entry.Value),
	)
	if err != nil {
		return windowmanager.Snapshot{}, 0, false, err
	}
	return snapshot, entry.Rev, true, nil
}

// lockWorkspace serializes the operations on one stored layout. The wait ends with ctx.
func (r *windowManagerRepository) lockWorkspace(
	ctx context.Context, workspaceID windowmanager.WorkspaceID,
) (func(), error) {
	r.mu.Lock()
	lock := r.locks[workspaceID]
	if lock == nil {
		lock = &ctxlock.Mutex{}
		r.locks[workspaceID] = lock
	}
	r.mu.Unlock()
	if err := lock.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("daemon: wait for the stored layout %q: %w", workspaceID, err)
	}
	return lock.Unlock, nil
}

func (r *windowManagerRepository) forgetCommitBase(workspaceID windowmanager.WorkspaceID) {
	if base := r.lastRead.Load(); base != nil && base.workspace == workspaceID {
		r.lastRead.CompareAndSwap(base, nil)
	}
}

func (r *windowManagerRepository) forgetWorkspace(workspaceID windowmanager.WorkspaceID) {
	r.forgetCommitBase(workspaceID)
	r.mu.Lock()
	r.liveBrowserLayouts.Delete(workspaceID)
	r.deferredBrowserLayouts.Delete(workspaceID)
	delete(r.locks, workspaceID)
	r.mu.Unlock()
}

func validateWindowManagerCommit(commit *windowmanager.Commit) error {
	if commit == nil {
		return fmt.Errorf("daemon: window-manager commit is required: %w", windowmanager.ErrInvalidTopology)
	}
	if commit.WorkspaceID == "" ||
		commit.Snapshot.WorkspaceID != commit.WorkspaceID ||
		commit.Event.WorkspaceID != commit.WorkspaceID {
		return fmt.Errorf("daemon: window-manager commit workspace identity: %w", windowmanager.ErrInvalidTopology)
	}
	nextRevision, err := windowmanager.NextTopologyRevision(commit.ExpectedRevision)
	if err != nil {
		return fmt.Errorf("daemon: window-manager commit revision: %w", err)
	}
	if commit.Snapshot.Revision != nextRevision ||
		commit.Event.Revision != commit.Snapshot.Revision {
		return fmt.Errorf(
			"daemon: window-manager commit must advance exactly once: %w",
			windowmanager.ErrInvalidTopology,
		)
	}
	if err := windowmanager.ValidateSnapshot(commit.Snapshot); err != nil {
		return fmt.Errorf("daemon: validate window-manager commit: %w", err)
	}
	return nil
}

func mapWindowManagerStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	var mapped error
	switch {
	case errors.Is(err, clientstate.ErrNotFound):
		mapped = windowmanager.ErrSnapshotNotFound
	case errors.Is(err, clientstate.ErrWorkspaceNotFound):
		mapped = windowmanager.ErrWorkspaceNotFound
	case errors.Is(err, clientstate.ErrRevConflict):
		mapped = windowmanager.ErrRevisionConflict
	case errors.Is(err, clientstate.ErrClosed):
		mapped = windowmanager.ErrClosed
	case errors.Is(err, clientstate.ErrKeyQuota):
		mapped = &windowmanager.SnapshotQuotaError{Cause: err}
	default:
		mapped = err
	}
	return fmt.Errorf("daemon: %s: %w", operation, mapped)
}
