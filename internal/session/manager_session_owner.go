package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// SessionOwner returns the scope that owns a session, proven against the catalog,
// without repairing its metadata: resolving where a session lives never writes it (a
// continue/fork source stays byte-for-byte unchanged, ADR-007).
//
// The session directory stays the primary proof: a live session has its metadata
// there. A catalog row whose directory is gone keeps its ownership in the durable
// catalog, so the owner comes from there instead of a missing file. Without that
// fallback the owner projection answers 404 for an orphaned row, and every surface
// that proves a session through it (the web deep link) treats the row as absent.
func (m *Manager) SessionOwner(ctx context.Context, sessionID string) (store.SessionOwner, error) {
	if m == nil {
		return store.SessionOwner{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return store.SessionOwner{}, errors.New("session: session owner context is required")
	}
	meta, err := m.readSessionMetaReadOnly(ctx, sessionID)
	if err != nil {
		return m.catalogSessionOwner(ctx, sessionID, err)
	}
	databaseOwner, err := meta.DatabaseOwner()
	if err != nil {
		return store.SessionOwner{}, err
	}
	return store.SessionOwner{
		SessionID: meta.ID, ProfileID: meta.ProfileID, WorkspaceID: meta.WorkspaceID,
		DatabaseOwner: databaseOwner,
	}, nil
}

// catalogSessionOwner resolves the owner of a session whose metadata document is
// unreadable because its directory is gone. Only a missing document qualifies: a
// metadata read that failed for any other reason keeps its own error, so a
// corrupt or foreign session is never answered from the catalog.
//
// The read stays read-only: the catalog row is never written, and an orphaned
// session's metadata is never repaired (ADR-007).
func (m *Manager) catalogSessionOwner(
	ctx context.Context,
	sessionID string,
	readErr error,
) (store.SessionOwner, error) {
	target, err := normalizeStoredSessionID(sessionID)
	if err != nil {
		return store.SessionOwner{}, readErr
	}
	if m.sessionCatalog == nil {
		return store.SessionOwner{}, readErr
	}
	if !m.sessionDirectoryAbsent(target) {
		return store.SessionOwner{}, readErr
	}

	owner, err := store.LookupSessionOwner(ctx, m.sessionCatalog, m.creationStore, target)
	if err == nil {
		return owner, nil
	}
	if errors.Is(err, store.ErrSessionNotFound) {
		return store.SessionOwner{}, readErr
	}
	// A catalog read failure is not a missing session: reporting it as one would
	// hide an existing orphaned row behind a 404.
	return store.SessionOwner{}, fmt.Errorf("session: read orphaned catalog owner for %q: %w", target, err)
}

// sessionDirectoryAbsent reports that the session's metadata document is not on
// disk. A directory that exists but cannot be read is not absent: the read error
// keeps its own classification.
func (m *Manager) sessionDirectoryAbsent(sessionID string) bool {
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, strings.TrimSpace(sessionID)))
	_, err := os.Lstat(metaPath)
	return errors.Is(err, os.ErrNotExist)
}

func (m *Manager) resolveStoredSessionOwner(
	ctx context.Context,
	meta *store.SessionMeta,
) (store.SessionDBOwner, error) {
	metadataOwner, err := meta.DatabaseOwner()
	if err != nil {
		return store.SessionDBOwner{}, err
	}
	if m == nil || m.sessionCatalog == nil {
		return metadataOwner, nil
	}
	catalogOwner, err := store.LookupSessionOwner(ctx, m.sessionCatalog, m.creationStore, metadataOwner.SessionID)
	if err != nil {
		return store.SessionDBOwner{}, err
	}
	if err := catalogOwner.BindMetadata(meta); err != nil {
		return store.SessionDBOwner{}, err
	}
	return catalogOwner.DatabaseOwner, nil
}
