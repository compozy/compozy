package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// TestSessionOwnerResolvesAnOrphanedCatalogRow proves the owner of a catalog row
// whose session directory is gone. The web deep link proves a session through the
// owner projection before it opens the detail, so a 404 here redirects the route to
// the agent page and the orphaned session never opens.
// Owner: AC-2; canonical suite: orphaned session detail.
func TestSessionOwnerResolvesAnOrphanedCatalogRow(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve the owner of a row whose directory is gone", func(t *testing.T) {
		t.Parallel()
		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		catalog.putOrphan(orphanSessionID)

		owner, err := h.manager.SessionOwner(t.Context(), orphanSessionID)
		if err != nil {
			t.Fatalf("SessionOwner(orphaned) error = %v, want the catalog owner", err)
		}
		if owner.SessionID != orphanSessionID {
			t.Fatalf("SessionOwner(orphaned).SessionID = %q, want %q", owner.SessionID, orphanSessionID)
		}
		if owner.ProfileID != store.DefaultProfileID {
			t.Fatalf("SessionOwner(orphaned).ProfileID = %q, want %q", owner.ProfileID, store.DefaultProfileID)
		}
		if owner.WorkspaceID != "ws-primary" {
			t.Fatalf("SessionOwner(orphaned).WorkspaceID = %q, want %q", owner.WorkspaceID, "ws-primary")
		}
		if owner.DatabaseOwner.SessionID != orphanSessionID ||
			owner.DatabaseOwner.WorkspaceID != "ws-primary" {
			t.Fatalf("SessionOwner(orphaned).DatabaseOwner = %+v, want the row's own owner", owner.DatabaseOwner)
		}
	})

	t.Run("Should not repair the orphaned session while resolving its owner", func(t *testing.T) {
		t.Parallel()
		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		catalog.putOrphan(orphanSessionID)

		dir := filepath.Join(h.homePaths.SessionsDir, orphanSessionID)
		if _, err := h.manager.SessionOwner(t.Context(), orphanSessionID); err != nil {
			t.Fatalf("SessionOwner(orphaned) error = %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("session directory stat error = %v, want it still absent", err)
		}
	})

	t.Run("Should report a session the catalog does not know as missing", func(t *testing.T) {
		t.Parallel()
		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))

		if _, err := h.manager.SessionOwner(t.Context(), "sess-absent"); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("SessionOwner(absent) error = %v, want ErrSessionNotFound", err)
		}
	})

	t.Run("Should keep a metadata read failure out of the catalog fallback", func(t *testing.T) {
		t.Parallel()
		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		catalog.putOrphan(orphanSessionID)

		dir := filepath.Join(h.homePaths.SessionsDir, orphanSessionID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		if err := os.WriteFile(
			store.SessionMetaFile(dir), []byte("{not json"), 0o600,
		); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		sentinel := errors.New("injected metadata read failure")
		h.manager.readSessionMeta = func(string) (store.SessionMeta, error) {
			return store.SessionMeta{}, sentinel
		}
		if _, err := h.manager.SessionOwner(t.Context(), orphanSessionID); !errors.Is(err, sentinel) {
			t.Fatalf("SessionOwner(metadata read failure) error = %v, want the injected metadata read error", err)
		}
	})
}

// TestSessionOwnerResolvesAForeignProfileRowFromItsOwnProfile proves the catalog
// fallback answers with the row's own profile. The route compares that profile
// against the request's scope, so a session of another profile stays a 404 for a
// default-profile read — the fallback widens the lookup, never the visibility.
func TestSessionOwnerResolvesAForeignProfileRowFromItsOwnProfile(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	h := newHarness(t, WithSessionCatalog(catalog))
	catalog.mu.Lock()
	catalog.sessions["sess-foreign-profile"] = store.SessionInfo{
		ID: "sess-foreign-profile", AgentName: "coder", WorkspaceID: "ws-primary",
		ProfileID: "profile-marketing", SessionType: string(SessionTypeUser),
		State:     string(StateOrphaned),
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
	catalog.mu.Unlock()

	owner, err := h.manager.SessionOwner(t.Context(), "sess-foreign-profile")
	if err != nil {
		t.Fatalf("SessionOwner(foreign profile) error = %v", err)
	}
	if owner.ProfileID != "profile-marketing" {
		t.Fatalf("SessionOwner(foreign profile).ProfileID = %q, want %q", owner.ProfileID, "profile-marketing")
	}
}
