package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

var (
	// ErrRuntimeSelectionConflict reports a stale compare-and-set revision.
	ErrRuntimeSelectionConflict = errors.New("session: runtime selection revision conflict")
)

// SetRuntimeSelection durably selects the default runtime for future prompts and applies it
// to a live session_config runtime immediately, including during a turn.
func (m *Manager) SetRuntimeSelection(
	ctx context.Context,
	id string,
	selection RuntimeSelection,
	expectedRevision int64,
) (*Info, error) {
	normalized, err := canonicalRuntimeSelection(selection)
	if err != nil {
		return nil, err
	}
	return m.updateRuntimeSelection(ctx, id, normalized, expectedRevision, false)
}

func canonicalRuntimeSelection(selection RuntimeSelection) (*RuntimeSelection, error) {
	normalized, err := NormalizeRuntimeSelection(selection)
	if err != nil {
		return nil, err
	}
	// One provider identity, so an alias compares equal to the bound provider everywhere.
	normalized.Provider = compozyconfig.CanonicalProviderName(normalized.Provider)
	return &normalized, nil
}

// ClearRuntimeSelection removes the durable runtime preference for future prompts.
func (m *Manager) ClearRuntimeSelection(ctx context.Context, id string, expectedRevision int64) (*Info, error) {
	return m.updateRuntimeSelection(ctx, id, nil, expectedRevision, false)
}

func (m *Manager) updateRuntimeSelection(
	ctx context.Context,
	id string,
	selection *RuntimeSelection,
	expectedRevision int64,
	restricted bool,
) (*Info, error) {
	if m == nil {
		return nil, errors.New("session: manager is required")
	}
	if ctx == nil {
		return nil, errors.New("session: runtime selection context is required")
	}
	if expectedRevision < 0 {
		return nil, fmt.Errorf("session: expected runtime selection revision must not be negative")
	}
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, errors.New("session: session id is required")
	}
	ctx, releaseMove, err := m.guardMove(ctx, target, moveWrite)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	ctx, unlock, err := m.lockConversationOperation(ctx, target)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := m.refuseReplacedSession(ctx, target, false); err != nil {
		return nil, err
	}
	if active, ok := m.Get(target); ok {
		meta := active.Meta()
		selection, err = m.admitRuntimeSelection(ctx, active, &meta, selection, restricted)
		if err != nil {
			return nil, err
		}
		return m.applyActiveRuntimeSelection(ctx, active, selection, expectedRevision)
	}
	return m.updateStoppedRuntimeSelection(ctx, target, selection, expectedRevision, restricted)
}

func (m *Manager) updateActiveRuntimeSelection(
	ctx context.Context,
	active *Session,
	selection *RuntimeSelection,
	expectedRevision int64,
) (*Info, error) {
	active.persistMu.Lock()
	defer active.persistMu.Unlock()

	if err := m.persistActiveRuntimeSelection(
		active,
		selection,
		expectedRevision,
		writeSessionMetaSnapshot,
	); err != nil {
		return nil, err
	}
	if err := m.projectSessionLifecycleState(ctx, active, false, nil, "", nil, false); err != nil {
		return nil, err
	}
	return active.Info(), nil
}

func (m *Manager) persistActiveRuntimeSelection(
	active *Session,
	selection *RuntimeSelection,
	expectedRevision int64,
	write func(string, *store.SessionMeta) error,
) error {
	// Keep runtime failure updates and worktree reservations outside the save.
	active.mu.Lock()
	defer active.mu.Unlock()

	if active.worktreeBindingReserved {
		return ErrPromptInProgress
	}
	if active.RuntimeSelectionRevision != expectedRevision {
		return runtimeSelectionConflict(expectedRevision, active.RuntimeSelectionRevision)
	}

	meta := active.metaLocked()
	meta.LimitFallback = nil
	meta.SetRuntimeSelection(store.NewSessionRuntimeSelectionState(
		storeSessionRuntimeSelection(selection), expectedRevision+1,
	))
	meta.UpdatedAt = m.now()
	// A refused live apply belongs to the previous selection.
	if active.runtimeFailureFromLiveApply {
		meta.SetRuntimeFailure("")
	}
	err := write(active.metaPath, &meta)
	if err != nil && !errors.Is(err, fileutil.ErrPublishedNotDurable) {
		return err
	}

	active.limitFallback = nil
	active.SelectedRuntime = cloneRuntimeSelection(selection)
	active.RuntimeSelectionRevision = expectedRevision + 1
	if active.runtimeFailureFromLiveApply {
		active.RuntimeFailure = ""
		active.runtimeFailureFromLiveApply = false
	}
	active.UpdatedAt = meta.UpdatedAt
	if err == nil {
		active.earlyStopRetryDirty = false
	}
	return err
}

// applyActiveRuntimeSelection persists the selection, then applies it to the live process
// when the provider accepts session config changes; otherwise the next prompt applies it.
func (m *Manager) applyActiveRuntimeSelection(
	ctx context.Context,
	active *Session,
	selection *RuntimeSelection,
	expectedRevision int64,
) (*Info, error) {
	info, err := m.updateActiveRuntimeSelection(ctx, active, selection, expectedRevision)
	if err != nil {
		return info, err
	}
	defer m.recheckProviderWakes(active)
	m.refreshSelectedLimitWait(active.ID)
	if selection == nil {
		return info, nil
	}
	m.applyRuntimeSelectionLive(active)
	return active.Info(), nil
}

func (m *Manager) updateStoppedRuntimeSelection(
	ctx context.Context,
	target string,
	selection *RuntimeSelection,
	expectedRevision int64,
	restricted bool,
) (*Info, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	if _, ok := m.Get(target); ok || m.isPending(target) {
		return nil, fmt.Errorf("%w: %s", ErrSessionNotActive, target)
	}
	meta, err := m.readMetaWithContext(ctx, target)
	if err != nil {
		return nil, err
	}
	selection, err = m.admitRuntimeSelection(ctx, nil, &meta, selection, restricted)
	if err != nil {
		return nil, err
	}

	_, selectionRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	if selectionRevision != expectedRevision {
		return nil, runtimeSelectionConflict(expectedRevision, selectionRevision)
	}
	meta.LimitFallback = nil
	meta.SetRuntimeSelection(store.NewSessionRuntimeSelectionState(
		storeSessionRuntimeSelection(selection),
		selectionRevision+1,
	))
	meta.UpdatedAt = m.now()
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
	if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
		return nil, fmt.Errorf("session: persist runtime selection for %q: %w", target, err)
	}
	if err := m.persistSessionCatalogFromMeta(ctx, &meta); err != nil {
		return nil, err
	}
	m.refreshSelectedLimitWait(target)
	return m.sessionInfoFromMeta(ctx, &meta), nil
}

func runtimeSelectionConflict(expected, current int64) error {
	return fmt.Errorf("%w: expected revision %d, current revision %d", ErrRuntimeSelectionConflict, expected, current)
}
