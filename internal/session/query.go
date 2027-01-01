package session

import (
	"context"
	"errors"
	"fmt"
	"os"

	"strings"

	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/store"
)

// InputQueueSummary is the session package projection of durable busy-input queue state.
type InputQueueSummary struct {
	QueueGeneration int64
	PendingInputs   int
	// KeptInputs is the part of PendingInputs that runs only after a person continues the session.
	KeptInputs int
	Cap        int
}

// RunnableInputs returns the number of pending inputs that run without a person.
func (s InputQueueSummary) RunnableInputs() int {
	return max(0, s.PendingInputs-s.KeptInputs)
}

// ListAll returns active and stopped sessions discovered from on-disk metadata.
func (m *Manager) ListAll(ctx context.Context) ([]*Info, error) {
	if ctx == nil {
		return nil, errors.New("session: list context is required")
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("session: list sessions canceled: %w", err)
	}

	ctx = m.MCPAuthorityReadContext(ctx)
	active := m.activeSessionInfos()
	activeByID := make(map[string]*Info, len(active))
	for _, info := range active {
		if info == nil {
			continue
		}
		activeByID[info.ID] = info
	}

	entries, err := os.ReadDir(m.homePaths.SessionsDir)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		m.pruneMetadataCache(nil)
		m.decorateMCPAuthorities(ctx, active, nil)
		return m.projectSessionMoves(ctx, active, true)
	default:
		return nil, fmt.Errorf("session: read sessions directory %q: %w", m.homePaths.SessionsDir, err)
	}

	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	m.pruneMetadataCache(ids)
	rows, err := m.readSessionInventory(ctx)
	if err != nil {
		return nil, err
	}
	infos, err := m.mergePersistedSessionInfos(ctx, ids, activeByID, rows)
	if err != nil {
		return nil, err
	}
	replacements, err := m.sessionReplacements(ctx)
	if err != nil {
		return nil, err
	}
	for _, info := range infos {
		info.ReplacedBySessionID = currentReplacementFromEdges(replacements, info.ID)
	}
	return m.projectSessionMoves(ctx, infos, true)
}

func (m *Manager) mergePersistedSessionInfos(
	ctx context.Context,
	ids []string,
	activeByID map[string]*Info,
	rows sessionInventory,
) ([]*Info, error) {
	infos, err := m.mergeUndecoratedSessionInfos(ctx, ids, activeByID, rows)
	if err != nil {
		return nil, err
	}
	m.decorateMCPAuthorities(ctx, infos, rows)
	return sortSessionInfos(infos), nil
}

// mergeUndecoratedSessionInfos returns an unsorted inventory that does not resolve MCP authority.
func (m *Manager) mergeUndecoratedSessionInfos(
	ctx context.Context,
	ids []string,
	activeByID map[string]*Info,
	rows sessionInventory,
) ([]*Info, error) {
	infos, seen, err := m.readPersistedSessionInfos(ctx, ids, activeByID, rows)
	if err != nil {
		return nil, err
	}
	for id, info := range activeByID {
		if _, ok := seen[id]; ok || info == nil {
			continue
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func (m *Manager) readPersistedSessionInfos(
	ctx context.Context,
	ids []string,
	activeByID map[string]*Info,
	rows sessionInventory,
) ([]*Info, map[string]struct{}, error) {
	infos := make([]*Info, 0, len(ids)+len(activeByID))
	seen := make(map[string]struct{}, len(ids))
	roots := make(map[string]string)
	var failures loggerpkg.FailureSummary
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, nil, fmt.Errorf("session: list sessions canceled: %w", err)
		}
		id = strings.TrimSpace(id)
		if id == "" || strings.HasPrefix(id, sessionDeleteTombstonePrefix) {
			continue
		}
		if info := activeByID[id]; info != nil {
			if row, ok := rows[id]; ok {
				info.InstanceID = row.InstanceID
				info.Restart = restartProjection(info, row.Interruption)
			}
			infos = append(infos, info)
			seen[id] = struct{}{}
			continue
		}
		info, err := m.inventorySessionInfo(ctx, id, rows, roots)
		if err != nil {
			if errors.Is(err, ErrRecoveryPersistence) || errors.Is(err, errInventoryHydration) {
				return nil, nil, err
			}
			if errors.Is(err, ErrSessionNotFound) {
				continue
			}
			failures.Add(id, err)
			continue
		}

		infos = append(infos, info)
		seen[id] = struct{}{}
	}
	m.metadataWarnings.Warn(m.logger, "session: skip unreadable session metadata", failures, m.now())
	return infos, seen, nil
}

// Status returns the current session status from memory or on-disk metadata.
func (m *Manager) Status(ctx context.Context, id string) (*Info, error) {
	info, err := m.StatusWithoutMCPAuthority(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := m.refreshContinueEligibility(ctx, info); err != nil {
		return nil, err
	}
	m.decorateMCPAuthority(m.MCPAuthorityReadContext(ctx), info)
	return info, nil
}

// StatusWithoutMCPAuthority is Status for callers that do not read the effective MCP servers.
func (m *Manager) StatusWithoutMCPAuthority(ctx context.Context, id string) (*Info, error) {
	if ctx != nil {
		if err := m.repairPendingPromotion(ctx, id); err != nil {
			return nil, err
		}
	}
	info, err := m.StoredStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := m.overlaySessionAnnotations(ctx, []*Info{info}); err != nil {
		return nil, err
	}
	if err := m.overlayPinnedAt(ctx, []*Info{info}); err != nil {
		return nil, err
	}
	if _, err := m.projectSessionMoves(ctx, []*Info{info}, false); err != nil {
		return nil, err
	}
	info.ReplacedBySessionID, err = m.currentSessionReplacement(ctx, info.ID)
	if err != nil {
		return nil, err
	}
	return info, nil
}

// StoredStatus reads session state for internal decisions without display-only pins or MCP authority.
func (m *Manager) StoredStatus(ctx context.Context, id string) (*Info, error) {
	return m.storedStatus(ctx, id, true)
}

// StoredStatusWithoutInstance omits the instance binding for monitors and extension events.
// Its empty InstanceID does not indicate whether the session has a binding.
func (m *Manager) StoredStatusWithoutInstance(ctx context.Context, id string) (*Info, error) {
	return m.storedStatus(ctx, id, false)
}

func (m *Manager) storedStatus(ctx context.Context, id string, includeInstance bool) (*Info, error) {
	if ctx == nil {
		return nil, errors.New("session: status context is required")
	}

	target := strings.TrimSpace(id)
	if target == "" {
		return nil, errors.New("session: session id is required")
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("session: status canceled: %w", err)
	}

	if session, ok := m.Get(target); ok {
		info := normalizeExpiredSessionAttach(m.sessionInfoForRead(session), m.now())
		if err := m.readRestartProjection(ctx, info); err != nil {
			return nil, err
		}
		if !includeInstance {
			info.InstanceID = ""
			return info, nil
		}
		if err := m.populateInstanceMetadata(ctx, info); err != nil {
			return nil, err
		}
		return info, nil
	}

	meta, err := m.readMetaWithContext(ctx, target)
	if err != nil {
		return nil, err
	}
	if !m.isPending(target) {
		if err := requirePersistedProvider(&meta); err != nil {
			return nil, err
		}
	}
	info := m.sessionInfoFromMeta(ctx, &meta)
	if err := m.readRestartProjection(ctx, info); err != nil {
		return nil, err
	}
	if err := m.hydrateSessionInfoAttention(ctx, info); err != nil {
		return nil, err
	}
	if info.PendingClarifyCount > 0 || info.PendingPermissionCount > 0 {
		info.PendingInteractions, err = m.PendingInteractions(ctx, target, nil)
		if err != nil {
			return nil, err
		}
	}
	if includeInstance {
		if err := m.populateInstanceMetadata(ctx, info); err != nil {
			return nil, err
		}
	}
	if err := m.populateCatalogMetadata(ctx, info); err != nil {
		return nil, err
	}
	return info, nil
}

// InputQueueSummary returns the durable busy-input state for one session.
func (m *Manager) InputQueueSummary(ctx context.Context, id string) (InputQueueSummary, error) {
	if ctx == nil {
		return InputQueueSummary{}, errors.New("session: input queue summary context is required")
	}
	target := strings.TrimSpace(id)
	if target == "" {
		return InputQueueSummary{}, errors.New("session: session id is required")
	}
	if m.inputQueueStore == nil {
		return InputQueueSummary{Cap: m.busyInput.QueueCap}, nil
	}
	summary, err := m.inputQueueStore.SessionInputQueueSummary(ctx, target)
	if err != nil {
		return InputQueueSummary{}, fmt.Errorf("session: read input queue summary for %q: %w", target, err)
	}
	kept := 0
	if summary.PendingActive > 0 {
		if kept, err = m.keptInputCount(ctx, target); err != nil {
			return InputQueueSummary{}, err
		}
	}
	return InputQueueSummary{
		QueueGeneration: summary.Generation,
		PendingInputs:   summary.PendingActive,
		KeptInputs:      kept,
		Cap:             m.busyInput.QueueCap,
	}, nil
}

// Events returns persisted session events for active or stopped sessions.
func (m *Manager) Events(
	ctx context.Context,
	id string,
	query store.EventQuery,
) (events []store.SessionEvent, err error) {
	target := strings.TrimSpace(id)
	for attempt := range 2 {
		recorder, cleanup, openErr := m.openQueryRecorder(ctx, id)
		if openErr != nil {
			return nil, openErr
		}

		events, err = recorder.Query(ctx, query)
		cleanupErr := cleanup()
		if err == nil {
			if cleanupErr != nil {
				return nil, cleanupErr
			}
			return events, nil
		}
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		if errors.Is(err, store.ErrClosed) && attempt == 0 {
			if _, waitErr := m.waitForSessionFinalization(ctx, target); waitErr != nil {
				return nil, fmt.Errorf(
					"session: wait for finalization for %q after closed recorder: %w",
					target,
					waitErr,
				)
			}
			continue
		}
		return nil, fmt.Errorf("session: query events for %q: %w", target, err)
	}
	return nil, fmt.Errorf("session: query events for %q: %w", target, err)
}

// TokenUsage returns the per-turn usage projection for active or stopped sessions.
func (m *Manager) TokenUsage(ctx context.Context, id string) (usage []store.TokenUsage, err error) {
	target := strings.TrimSpace(id)
	for attempt := range 2 {
		recorder, cleanup, openErr := m.openQueryRecorder(ctx, target)
		if openErr != nil {
			return nil, openErr
		}

		usage, err = recorder.ListTokenUsage(ctx)
		cleanupErr := cleanup()
		if err == nil {
			if cleanupErr != nil {
				return nil, cleanupErr
			}
			return usage, nil
		}
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		if errors.Is(err, store.ErrClosed) && attempt == 0 {
			if _, waitErr := m.waitForSessionFinalization(ctx, target); waitErr != nil {
				return nil, fmt.Errorf(
					"session: wait for finalization for %q after closed recorder: %w",
					target,
					waitErr,
				)
			}
			continue
		}
		return nil, fmt.Errorf("session: list token usage for %q: %w", target, err)
	}
	return nil, fmt.Errorf("session: list token usage for %q: %w", target, err)
}

// History returns turn-grouped persisted session events for active or stopped sessions.
func (m *Manager) History(
	ctx context.Context,
	id string,
	query store.EventQuery,
) (history []store.TurnHistory, err error) {
	target := strings.TrimSpace(id)
	for attempt := range 2 {
		recorder, cleanup, openErr := m.openQueryRecorder(ctx, id)
		if openErr != nil {
			return nil, openErr
		}

		history, err = recorder.History(ctx, query)
		cleanupErr := cleanup()
		if err == nil {
			if cleanupErr != nil {
				return nil, cleanupErr
			}
			return history, nil
		}
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		if errors.Is(err, store.ErrClosed) && attempt == 0 {
			if _, waitErr := m.waitForSessionFinalization(ctx, target); waitErr != nil {
				return nil, fmt.Errorf(
					"session: wait for finalization for %q after closed recorder: %w",
					target,
					waitErr,
				)
			}
			continue
		}
		return nil, fmt.Errorf("session: query history for %q: %w", target, err)
	}
	return nil, fmt.Errorf("session: query history for %q: %w", target, err)
}

func currentReplacementFromEdges(edges map[string]string, sourceID string) string {
	var current string
	next := edges[sourceID]
	for range len(edges) {
		if next == "" {
			break
		}
		current, next = next, edges[next]
	}
	return current
}
