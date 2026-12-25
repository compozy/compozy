package session

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

type sessionDeleteTombstoneState uint8

const (
	sessionDeleteTombstoneStaged sessionDeleteTombstoneState = iota + 1
	sessionDeleteTombstoneCommitted
)

var errInvalidSessionDeleteTombstone = errors.New("session: invalid deletion tombstone")

func sessionDeleteTombstoneName(prefix string, target string, deletionID string) string {
	encodedTarget := base64.RawURLEncoding.EncodeToString([]byte(target))
	return prefix + encodedTarget + "." + deletionID
}

func parseSessionDeleteTombstoneParts(name string) (sessionDeleteTombstoneState, string, string, error) {
	cleanName := strings.TrimSpace(name)
	state := sessionDeleteTombstoneState(0)
	value := ""
	switch {
	case strings.HasPrefix(cleanName, sessionDeleteStagedPrefix):
		state = sessionDeleteTombstoneStaged
		value = strings.TrimPrefix(cleanName, sessionDeleteStagedPrefix)
	case strings.HasPrefix(cleanName, sessionDeleteCommittedPrefix):
		state = sessionDeleteTombstoneCommitted
		value = strings.TrimPrefix(cleanName, sessionDeleteCommittedPrefix)
	default:
		return 0, "", "", fmt.Errorf("%w name %q", errInvalidSessionDeleteTombstone, name)
	}
	encoded, suffix, found := strings.CutLast(value, ".")
	if !found || encoded == "" || suffix == "" {
		return 0, "", "", fmt.Errorf("%w name %q", errInvalidSessionDeleteTombstone, name)
	}
	decodedTarget, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return 0, "", "", fmt.Errorf(
			"%w target %q: %w",
			errInvalidSessionDeleteTombstone,
			name,
			err,
		)
	}
	target, err := normalizeStoredSessionID(string(decodedTarget))
	if err != nil {
		return 0, "", "", fmt.Errorf(
			"%w target %q: %w",
			errInvalidSessionDeleteTombstone,
			name,
			err,
		)
	}
	return state, target, suffix, nil
}

// IsDeleteTombstoneName reports whether name in the sessions directory belongs to a deletion and not to
// a session.
func IsDeleteTombstoneName(name string) bool {
	return strings.HasPrefix(name, sessionDeleteTombstonePrefix) || fileutil.IsBoundRemovalName(name)
}

func (m *Manager) cleanupDeleteTombstones() {
	entries, err := os.ReadDir(m.homePaths.SessionsDir)
	if err != nil {
		m.logger.Warn("session: scan deletion tombstones", "error", err)
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && IsDeleteTombstoneName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	m.recoverInterruptedRemovals(m.homePaths.SessionsDir, names)
	for _, name := range names {
		if !fileutil.IsBoundRemovalName(name) {
			m.recoverSessionDelete(filepath.Join(m.homePaths.SessionsDir, name), name)
		}
	}
}

// recoverSessionDelete continues one deletion of a previous daemon. A committed deletion goes to the
// worker without a read of its folder. A staged folder is settled here, because the session list must
// contain each session that it restores.
func (m *Manager) recoverSessionDelete(path string, name string) {
	state, target, _, err := parseSessionDeleteTombstoneParts(name)
	if err == nil && m.deletedSessions != nil && state == sessionDeleteTombstoneCommitted {
		m.deletedSessions.enqueue(&deletedSession{id: target, path: path, phase: deletedSessionSweep})
		return
	}
	if err == nil {
		err = m.cleanupSessionDeleteTombstone(path, name)
		if err == nil {
			return
		}
		if m.deletedSessions != nil {
			phase := deletedSessionResolve
			if errors.Is(err, errDeletedSessionWindowReconciliationPending) {
				phase = deletedSessionSweep
			}
			m.deletedSessions.enqueue(&deletedSession{id: target, path: path, phase: phase})
			return
		}
	}
	m.logger.Warn("session: retain deletion tombstone for later retry", "path", path, "error", err)
}

func (m *Manager) acquireDeleteTombstoneLease(
	ctx context.Context,
	canonicalDBPath string,
) (*sessiondb.FamilyLease, error) {
	acquireLease := m.acquireSessionDBFamilyLease
	if acquireLease == nil {
		acquireLease = sessiondb.AcquireFamilyLease
	}
	return acquireLease(ctx, canonicalDBPath)
}

// openedSessionDelete holds the folder of one deletion and the lease of its session.
type openedSessionDelete struct {
	state           sessionDeleteTombstoneState
	target          string
	deletionID      string
	path            string
	canonicalDBPath string
	lease           *sessiondb.FamilyLease
	parent          *fileutil.Directory
	directory       *fileutil.Directory
	// hasMetadata is false when an interrupted removal already took the metadata.
	hasMetadata bool
	meta        store.SessionMeta
	owner       store.SessionDBOwner
	// database is nil when the metadata or the event store is already gone.
	database *sessiondb.FamilyFile
}

func (m *Manager) openSessionDelete(ctx context.Context, path string, name string) (*openedSessionDelete, error) {
	state, target, deletionID, err := parseSessionDeleteTombstoneParts(name)
	if err != nil {
		return nil, err
	}
	canonicalDBPath := store.SessionDBFile(filepath.Join(m.homePaths.SessionsDir, target))
	lease, err := m.acquireDeleteTombstoneLease(ctx, canonicalDBPath)
	if err != nil {
		return nil, err
	}
	opened := &openedSessionDelete{
		state: state, target: target, deletionID: deletionID,
		path: path, canonicalDBPath: canonicalDBPath, lease: lease,
	}
	if err := opened.bind(ctx, m.homePaths.SessionsDir, name); err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	return opened, nil
}

func (d *openedSessionDelete) bind(ctx context.Context, sessionsDir string, name string) error {
	var err error
	if d.parent, err = fileutil.OpenDirectoryForMutation(sessionsDir); err != nil {
		return err
	}
	if d.directory, err = d.parent.OpenDirectoryForMove(name); err != nil {
		return err
	}
	d.meta, d.owner, err = readSessionDeleteMetadata(ctx, d.directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: read deletion tombstone metadata: %w", err)
	}
	if strings.TrimSpace(d.meta.ID) != d.target {
		return fmt.Errorf("session: deletion tombstone metadata id %q does not match %q", d.meta.ID, d.target)
	}
	d.hasMetadata = true
	return d.bindDatabase(ctx)
}

func (d *openedSessionDelete) bindDatabase(ctx context.Context) error {
	file, err := d.directory.OpenRegularFile(store.SessionDatabaseName)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if d.database, err = d.lease.BindOwnedFile(ctx, d.owner, store.SessionDBFile(d.path)); err != nil {
		return err
	}
	return requireSessionDBInDirectory(d.database, d.directory)
}

// Close releases the folder before the lease.
func (d *openedSessionDelete) Close() error {
	err := errors.Join(d.database.Close(), d.directory.Close(), d.parent.Close())
	d.lease.Release()
	return err
}

func (m *Manager) cleanupSessionDeleteTombstone(path string, name string) error {
	ctx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	return m.cleanupSessionDeleteTombstoneWithContext(ctx, path, name, false)
}

// cleanupSessionDeleteTombstoneWithContext restores a staged folder of a session that still exists, or
// removes the folder. The folder of a deleted session waits until its windows are clean, because its
// name is the only durable record of the work.
func (m *Manager) cleanupSessionDeleteTombstoneWithContext(
	ctx context.Context,
	path string,
	name string,
	windowsClean bool,
) (retErr error) {
	opened, err := m.openSessionDelete(ctx, path, name)
	if err != nil {
		return err
	}
	defer func() {
		retErr = errors.Join(retErr, opened.Close())
	}()
	restored, err := m.settleSessionDelete(ctx, opened)
	if err != nil || restored {
		return err
	}
	if m.deletedSessions != nil && !windowsClean {
		return fmt.Errorf("%w for %q", errDeletedSessionWindowReconciliationPending, opened.target)
	}
	if err := opened.database.Close(); err != nil {
		return err
	}
	return m.removeBoundSessionDelete(opened.directory, path)
}

// eraseSessionDeleteTombstone removes the content of a deleted session whose windows still wait. The
// empty folder stays, because its name is the durable record of the work.
func (m *Manager) eraseSessionDeleteTombstone(ctx context.Context, path string, name string) (retErr error) {
	opened, err := m.openSessionDelete(ctx, path, name)
	if err != nil {
		return err
	}
	defer func() {
		retErr = errors.Join(retErr, opened.Close())
	}()
	restored, err := m.settleSessionDelete(ctx, opened)
	if err != nil || restored {
		return err
	}
	if err := opened.database.Close(); err != nil {
		return err
	}
	// The held capability moves the folder, but it has no write access on Windows.
	content, err := opened.directory.ReopenForMutation(path)
	if err != nil {
		return err
	}
	defer func() {
		retErr = errors.Join(retErr, content.Close())
	}()
	names, err := content.ReadDir()
	if err != nil {
		return err
	}
	for _, child := range names {
		if err := content.RemoveAll(child); err != nil {
			return fmt.Errorf("session: erase deletion tombstone %q: %w", path, err)
		}
	}
	return nil
}

// settleSessionDelete restores a staged folder when the catalog still has the session. If not, the
// deletion is final, and the attachments go first.
func (m *Manager) settleSessionDelete(ctx context.Context, opened *openedSessionDelete) (bool, error) {
	restore := false
	if opened.state == sessionDeleteTombstoneStaged {
		var err error
		if restore, err = m.shouldRestoreStagedSessionDelete(ctx, opened.target, opened.owner); err != nil {
			return false, err
		}
	}
	if restore && opened.database == nil {
		return false, fmt.Errorf("session: staged deletion of %q has no event store to restore", opened.target)
	}
	if opened.hasMetadata {
		if err := m.recoverSessionAttachmentDelete(
			opened.meta.WorkspaceID, opened.target, opened.deletionID, restore,
		); err != nil {
			return false, fmt.Errorf("session: recover attachment deletion for %q: %w", opened.target, err)
		}
	}
	if restore {
		return true, m.restoreStagedSessionDelete(
			ctx, opened.owner, opened.canonicalDBPath, opened.parent, opened.directory, opened.database,
		)
	}
	if opened.database == nil {
		return false, nil
	}
	return false, opened.database.VerifyOwnerAt(ctx, opened.owner, store.SessionDBFile(opened.path))
}

func (m *Manager) restoreStagedSessionDelete(
	ctx context.Context,
	owner store.SessionDBOwner,
	canonicalDBPath string,
	parent *fileutil.Directory,
	directory *fileutil.Directory,
	database *sessiondb.FamilyFile,
) error {
	result, moveErr := database.MoveParentDirectory(ctx, owner, directory, parent, filepath.Dir(canonicalDBPath))
	if !result.Committed() {
		return errors.Join(moveErr, result.PostCommitErr)
	}
	return errors.Join(
		moveErr,
		result.PostCommitErr,
		database.VerifyOwnerAt(ctx, owner, canonicalDBPath),
	)
}

func (m *Manager) shouldRestoreStagedSessionDelete(
	ctx context.Context,
	target string,
	owner store.SessionDBOwner,
) (bool, error) {
	catalogOwner, exists, known, err := m.sessionCatalogOwnerState(ctx, target)
	if err != nil {
		return false, err
	}
	if known && !exists {
		return false, nil
	}
	if exists && catalogOwner != owner {
		return false, fmt.Errorf(
			"%w: staged deletion owner %+v does not match catalog owner %+v",
			store.ErrSessionWorkspaceMismatch,
			owner,
			catalogOwner,
		)
	}
	return true, nil
}

func (m *Manager) sessionCatalogOwnerState(
	ctx context.Context,
	target string,
) (store.SessionDBOwner, bool, bool, error) {
	if m == nil || m.sessionCatalog == nil {
		return store.SessionDBOwner{}, false, false, nil
	}
	owner, err := store.LookupSessionOwner(ctx, m.sessionCatalog, m.creationStore, target)
	if errors.Is(err, store.ErrSessionNotFound) {
		return store.SessionDBOwner{}, false, true, nil
	}
	if err != nil {
		return store.SessionDBOwner{}, false, true, fmt.Errorf(
			"session: resolve catalog owner for deletion recovery: %w",
			err,
		)
	}
	return owner.DatabaseOwner, true, true, nil
}

func readSessionMetaFromDirectory(directory *fileutil.Directory) (store.SessionMeta, error) {
	payload, _, err := directory.ReadRegularFile(store.SessionMetaName)
	if err != nil {
		return store.SessionMeta{}, err
	}
	var meta store.SessionMeta
	if err := json.Unmarshal(payload, &meta); err != nil {
		return store.SessionMeta{}, fmt.Errorf("session: decode deletion metadata: %w", err)
	}
	if err := meta.Validate(); err != nil {
		return store.SessionMeta{}, err
	}
	return meta, nil
}

func requireSessionDBInDirectory(database *sessiondb.FamilyFile, directory *fileutil.Directory) (retErr error) {
	file, err := directory.OpenRegularFile(store.SessionDatabaseName)
	if err != nil {
		return err
	}
	defer func() {
		retErr = errors.Join(retErr, file.Close())
	}()
	return database.RequireSameFile(file)
}

func (m *Manager) removeStagedSessionDelete(entry stagedSessionDelete, path string) error {
	if entry.capabilities == nil || entry.capabilities.directory == nil {
		return errors.New("session: staged deletion directory capability is required")
	}
	if err := entry.capabilities.database.Close(); err != nil {
		return err
	}
	return m.removeBoundSessionDelete(entry.capabilities.directory, path)
}

func (m *Manager) removeBoundSessionDelete(directory *fileutil.Directory, path string) error {
	if m.removeAllPath != nil {
		return m.removeAllPath(path)
	}
	if err := directory.RemoveBoundTree(); err != nil {
		return fmt.Errorf("session: remove deletion tombstone %q: %w", path, err)
	}
	return nil
}
