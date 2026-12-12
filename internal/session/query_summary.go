package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// StatusSummary combines durable counts with authoritative live snapshots without rich hydration.
func (m *Manager) StatusSummary(ctx context.Context) (store.SessionStatusSummary, error) {
	if ctx == nil {
		return store.SessionStatusSummary{}, errors.New("session: status summary context is required")
	}
	live := m.List()
	reader, ok := m.sessionCatalog.(store.SessionStatusRowsReader)
	if !ok {
		return store.SessionStatusSummary{}, errors.New("session: status summary catalog is required")
	}
	rows, err := reader.SessionStatusRows(ctx, store.ReadScope{AllProfiles: true})
	if err != nil {
		return store.SessionStatusSummary{}, fmt.Errorf("session: read status rows: %w", err)
	}
	result := store.SessionStatusSummary{ByStatus: make(map[string]int), ByBadge: make(map[string]int)}
	liveIDs := make(map[string]struct{}, len(live))
	for _, info := range live {
		if info != nil {
			liveIDs[info.ID] = struct{}{}
			countStatus(&result, info)
		}
	}
	if err := m.countStatusMetadata(ctx, rows, liveIDs, &result); err != nil {
		return store.SessionStatusSummary{}, fmt.Errorf("session: read status metadata: %w", err)
	}
	return result, nil
}

func countStatus(result *store.SessionStatusSummary, info *Info) {
	state := strings.TrimSpace(string(info.State))
	if state == "" {
		state = "unknown"
	}
	result.Total++
	result.ByStatus[state]++
	result.ByBadge[string(BadgeForInfo(info))]++
	if info.State == StateActive {
		result.Active++
	}
}

// Keep ListAll's metadata population without retaining a rich Info for each session.
func (m *Manager) countStatusMetadata(
	ctx context.Context, rows map[string]*store.SessionStatusRow, liveIDs map[string]struct{},
	result *store.SessionStatusSummary,
) error {
	entries, err := os.ReadDir(m.homePaths.SessionsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: read status metadata: %w", err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	m.pruneMetadataCache(ids)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, live := liveIDs[id]; live || strings.HasPrefix(id, sessionDeleteTombstonePrefix) {
			continue
		}
		if err := m.countStatusEntry(ctx, id, rows[id], result); errors.Is(err, errInventoryHydration) {
			return err
		}
	}
	return nil
}

func (m *Manager) countStatusEntry(
	ctx context.Context, id string, row *store.SessionStatusRow, result *store.SessionStatusSummary,
) error {
	meta, err := m.readInventoryMetadata(id)
	if err != nil {
		return err
	}
	if !m.isPending(id) {
		if row == nil {
			return store.ErrSessionNotFound
		}
		owner := store.SessionInfo{ID: id, ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID}
		if err := owner.BindCatalogMetadata(ctx, m.creationStore, &meta); err != nil {
			return err
		}
	}
	// Metadata owns these badge inputs. Attention remains catalog-owned.
	info := Info{
		ID: id, State: State(meta.State), StopVerificationFailed: meta.StopVerificationFailed,
		Failure: meta.Failure, Liveness: meta.Liveness, RuntimeRecovery: meta.RuntimeRecoveryValue(),
	}
	if row != nil {
		applyAttentionToInfo(&info, row.Attention)
	} else if err := m.hydrateSessionInfoAttention(ctx, &info); err != nil {
		return errors.Join(errInventoryHydration, err)
	}
	countStatus(result, &info)
	return nil
}
