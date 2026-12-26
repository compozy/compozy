package sessiondb

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// OpenExistingSessionReader serves daemon readers outside the manager's recorder pool.
// A missing file must stay missing. Only the guarded writer for an existing owner may migrate it.
func OpenExistingSessionReader(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
) (*ReadOnlySessionDB, error) {
	reader, err := OpenSessionDBReadOnly(ctx, owner, path)
	if !errors.Is(err, store.ErrSchemaBehind) {
		return reader, err
	}
	normalized, err := owner.Normalize()
	if err != nil {
		return nil, err
	}
	writer, err := openExistingOwnedSessionSQLite(ctx, normalized, strings.TrimSpace(path), vacuumSessionSQLite)
	if err != nil {
		return nil, fmt.Errorf("store: upgrade existing session for read: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("store: close upgraded session: %w", err)
	}
	return OpenSessionDBReadOnly(ctx, normalized, path)
}

// NewEventMetadataOpener binds session metadata access to one sessions directory.
func NewEventMetadataOpener(sessionsDir string) store.SessionEventMetadataOpener {
	root := strings.TrimSpace(sessionsDir)
	return func(ctx context.Context, owner store.SessionDBOwner) (store.EventMetadataReadCloser, error) {
		path := store.SessionDBFile(filepath.Join(root, strings.TrimSpace(owner.SessionID)))
		return OpenExistingSessionReader(ctx, owner, path)
	}
}
