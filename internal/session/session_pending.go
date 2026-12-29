package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) createPendingInteraction(
	ctx context.Context,
	req store.PendingInteractionCreate,
) (store.SessionAttentionCommit, error) {
	commit, err := m.commitCreatePendingInteraction(ctx, req)
	if err == nil && commit.Interaction != nil {
		m.publishAttentionCommit(ctx, commit.Interaction.SessionID, commit)
	}
	return commit, err
}

func (m *Manager) commitCreatePendingInteraction(
	ctx context.Context,
	req store.PendingInteractionCreate,
) (store.SessionAttentionCommit, error) {
	if m.attentionStore == nil {
		return store.SessionAttentionCommit{}, errors.New("session: attention store is required")
	}
	if strings.TrimSpace(req.InteractionID) == "" {
		interactionID, err := m.newInteractionID()
		if err != nil {
			return store.SessionAttentionCommit{}, err
		}
		req.InteractionID = interactionID
	}
	if req.CreatedAt.IsZero() {
		req.CreatedAt = m.now().UTC()
	}
	commit, err := m.commitAttention(ctx, req.SessionID, func() (store.SessionAttentionCommit, error) {
		return m.attentionStore.CreatePendingInteraction(ctx, req)
	})
	if err != nil {
		return store.SessionAttentionCommit{}, fmt.Errorf("session: create pending interaction: %w", err)
	}
	return commit, nil
}

func (m *Manager) transitionPendingInteraction(
	ctx context.Context,
	sessionID string,
	req store.PendingInteractionTransition,
) (store.SessionAttentionCommit, error) {
	commit, err := m.commitTransitionPendingInteraction(ctx, sessionID, req)
	if err == nil && commit.Interaction != nil {
		m.publishAttentionCommit(ctx, commit.Interaction.SessionID, commit)
	}
	return commit, err
}

func (m *Manager) commitTransitionPendingInteraction(
	ctx context.Context,
	sessionID string,
	req store.PendingInteractionTransition,
) (store.SessionAttentionCommit, error) {
	if m.attentionStore == nil {
		return store.SessionAttentionCommit{}, errors.New("session: attention store is required")
	}
	if req.At.IsZero() {
		req.At = m.now().UTC()
	}
	commit, err := m.commitAttention(ctx, sessionID, func() (store.SessionAttentionCommit, error) {
		return m.attentionStore.TransitionPendingInteraction(ctx, req)
	})
	if err != nil {
		return store.SessionAttentionCommit{}, fmt.Errorf("session: transition pending interaction: %w", err)
	}
	return commit, nil
}

// PendingInteractions lists the sanitized canonical records for one session.
func (m *Manager) PendingInteractions(
	ctx context.Context,
	sessionID string,
	statuses []string,
) ([]store.PendingInteraction, error) {
	if m == nil || m.attentionStore == nil {
		return nil, errors.New("session: attention store is required")
	}
	if ctx == nil {
		return nil, errors.New("session: pending interactions context is required")
	}
	interactions, err := m.attentionStore.ListPendingInteractions(ctx, strings.TrimSpace(sessionID), statuses)
	if err != nil {
		return nil, fmt.Errorf("session: list pending interactions: %w", err)
	}
	return clonePendingInteractions(interactions), nil
}

func (m *Manager) DescendantPendingInteractions(
	ctx context.Context,
	sessionID string,
	statuses []string,
) ([]store.PendingInteraction, error) {
	reader, ok := m.attentionStore.(interface {
		ListDescendantPendingInteractions(context.Context, string, []string) ([]store.PendingInteraction, error)
	})
	if !ok {
		return nil, errors.New("session: descendant interaction store is required")
	}
	interactions, err := reader.ListDescendantPendingInteractions(ctx, strings.TrimSpace(sessionID), statuses)
	if err != nil {
		return nil, fmt.Errorf("session: list descendant pending interactions: %w", err)
	}
	return clonePendingInteractions(interactions), nil
}

// RecoverPendingInteractions marks requests from a dead turn as restart-orphaned.
func (m *Manager) RecoverPendingInteractions(ctx context.Context, sessionID string) (int, error) {
	return m.recoverPendingInteractions(ctx, sessionID, false)
}

// ExpireRestartInteractions terminalizes decisions whose provider turn was lost during restart.
func (m *Manager) ExpireRestartInteractions(ctx context.Context, sessionID string) (int, error) {
	return m.recoverPendingInteractions(ctx, sessionID, true)
}

func (m *Manager) recoverPendingInteractions(ctx context.Context, sessionID string, expire bool) (int, error) {
	if m == nil || m.attentionStore == nil {
		return 0, nil
	}
	if ctx == nil {
		return 0, errors.New("session: pending interaction recovery context is required")
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return 0, errors.New("session: pending interaction recovery session id is required")
	}
	if _, active := m.Get(target); active {
		return 0, nil
	}
	statuses := []string{store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned}
	interactions, err := m.attentionStore.ListPendingInteractions(ctx, target, statuses)
	if err != nil {
		return 0, fmt.Errorf("session: list pending interactions during restart recovery: %w", err)
	}
	settled := 0
	for _, interaction := range interactions {
		at := m.now().UTC()
		expired := interaction.ExpiresAt != nil && !at.Before(*interaction.ExpiresAt)
		if !expire && !expired && interaction.Status == store.PendingInteractionStatusOrphaned {
			continue
		}
		transition := store.PendingInteractionTransition{
			InteractionID: interaction.InteractionID,
			Status:        store.PendingInteractionStatusOrphaned, At: at,
		}
		if expire || expired {
			transition = terminalInteractionTransition(interaction, transition.At, "failed-by-restart")
		}
		commit, err := m.transitionPendingInteraction(ctx, interaction.SessionID, transition)
		if err != nil {
			return settled, fmt.Errorf(
				"session: settle interaction %q during restart recovery: %w",
				interaction.InteractionID,
				err,
			)
		}
		if commit.Outcome != store.PendingInteractionOutcomeAlreadyResolved &&
			commit.Interaction != nil && commit.Interaction.Status == transition.Status {
			settled++
		}
	}
	return settled, nil
}

func (m *Manager) hydrateSessionAttention(ctx context.Context, target *Session) error {
	if m.attentionStore == nil || target == nil {
		return nil
	}
	projection, err := m.attentionStore.GetSessionAttention(ctx, target.ID)
	if err != nil {
		return fmt.Errorf("session: hydrate attention projection for %q: %w", target.ID, err)
	}
	interactions, err := m.attentionStore.ListPendingInteractions(ctx, target.ID, nil)
	if err != nil {
		return fmt.Errorf("session: hydrate pending interactions for %q: %w", target.ID, err)
	}
	target.mu.Lock()
	// A write can commit while the interaction list is loading. Keep the
	// resident projection and its requests together if either revision advanced.
	if projection.AttentionRevision >= target.AttentionRevision &&
		projection.BlockerRevision >= target.BlockerRevision {
		applyAttentionProjectionLocked(target, projection)
		target.PendingInteractions = clonePendingInteractions(interactions)
	}
	target.mu.Unlock()
	return nil
}

func (m *Manager) hydrateSessionInfoAttention(ctx context.Context, info *Info) error {
	if m.attentionStore == nil || info == nil {
		return nil
	}
	projection, err := m.attentionStore.GetSessionAttention(ctx, info.ID)
	if err != nil {
		return fmt.Errorf("session: hydrate attention projection for %q: %w", info.ID, err)
	}
	applyAttentionToInfo(info, projection)
	return nil
}

func (m *Manager) refreshPendingInteractions(ctx context.Context, sessionID string) error {
	active, ok := m.Get(sessionID)
	if !ok {
		return nil
	}
	interactions, err := m.attentionStore.ListPendingInteractions(ctx, sessionID, nil)
	if err != nil {
		return fmt.Errorf("session: refresh pending interactions for %q: %w", sessionID, err)
	}
	active.mu.Lock()
	active.PendingInteractions = clonePendingInteractions(interactions)
	active.mu.Unlock()
	return nil
}

// commitAttention orders durable attention writes with their resident projection updates.
func (m *Manager) commitAttention(
	ctx context.Context,
	sessionID string,
	write func() (store.SessionAttentionCommit, error),
) (store.SessionAttentionCommit, error) {
	unlock, err := m.lockAttentionCommit(ctx, sessionID)
	if err != nil {
		return store.SessionAttentionCommit{}, err
	}
	defer unlock()
	return m.commitAttentionLocked(sessionID, write)
}

// commitAttentionLocked applies a durable result while the caller owns its session lock.
func (m *Manager) commitAttentionLocked(
	sessionID string,
	write func() (store.SessionAttentionCommit, error),
) (store.SessionAttentionCommit, error) {
	commit, err := write()
	if err != nil {
		return commit, err
	}
	if commit.Interaction != nil {
		sessionID = commit.Interaction.SessionID
	}
	m.applyAttentionProjection(sessionID, commit.After)
	m.applyPendingInteractionCommit(sessionID, commit.Interaction)
	return commit, nil
}

func (m *Manager) applyAttentionProjection(sessionID string, projection store.SessionAttention) {
	active, ok := m.Get(sessionID)
	if !ok {
		return
	}
	active.mu.Lock()
	applyAttentionProjectionLocked(active, projection)
	active.mu.Unlock()
}

func (m *Manager) applyPendingInteractionCommit(
	sessionID string,
	committed *store.PendingInteraction,
) {
	if committed == nil {
		return
	}
	active, ok := m.Get(sessionID)
	if !ok {
		return
	}
	interaction := store.SanitizePendingInteraction(*committed)
	active.mu.Lock()
	next := make([]store.PendingInteraction, 0, len(active.PendingInteractions)+1)
	replaced := false
	for _, existing := range active.PendingInteractions {
		if existing.InteractionID == interaction.InteractionID {
			replaced = true
			if pendingInteractionIsActionable(interaction.Status) {
				next = append(next, interaction)
			}
			continue
		}
		if pendingInteractionIsActionable(existing.Status) {
			next = append(next, existing)
		}
	}
	if !replaced && pendingInteractionIsActionable(interaction.Status) {
		next = append(next, interaction)
	}
	slices.SortFunc(next, func(a, b store.PendingInteraction) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.InteractionID, b.InteractionID))
	})
	active.PendingInteractions = clonePendingInteractions(next)
	active.mu.Unlock()
}

func pendingInteractionIsActionable(status string) bool {
	switch status {
	case store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned:
		return true
	default:
		return false
	}
}

func applyAttentionProjectionLocked(target *Session, projection store.SessionAttention) {
	target.PendingCredentialCount = projection.PendingCredentialCount
	target.PendingPermissionCount = projection.PendingPermissionCount
	target.PendingClarifyCount = projection.PendingClarifyCount
	target.BlockerState = projection.BlockerState
	target.AttentionRevision = projection.AttentionRevision
	target.LastSettledRevision = projection.LastSettledRevision
	target.LastSeenRevision = projection.LastSeenRevision
	target.LastSeenAt = cloneTimePointer(projection.LastSeenAt)
	target.AttentionChangedAt = cloneTimePointer(projection.AttentionChangedAt)
	target.EndedEarlyTurnID = projection.EndedEarlyTurnID
	target.FailureSeenAt = cloneTimePointer(projection.FailureSeenAt)
}

func clonePendingInteractions(values []store.PendingInteraction) []store.PendingInteraction {
	if len(values) == 0 {
		return []store.PendingInteraction{}
	}
	result := make([]store.PendingInteraction, len(values))
	for index := range values {
		result[index] = store.SanitizePendingInteraction(values[index])
		result[index].Payload.Choices = append([]string(nil), result[index].Payload.Choices...)
		result[index].Payload.Decisions = append([]string(nil), result[index].Payload.Decisions...)
		result[index].ResolvedAt = cloneTimePointer(result[index].ResolvedAt)
	}
	return result
}

// attentionCommitLock serializes one session while references keep its lock registered.
type attentionCommitLock struct {
	token chan struct{}
	refs  int
}

// lockAttentionCommit preserves session ordering while allowing canceled waiters to leave.
func (m *Manager) lockAttentionCommit(ctx context.Context, sessionID string) (func(), error) {
	sessionID = strings.TrimSpace(sessionID)
	m.attentionCommitMu.Lock()
	if m.attentionCommitLocks == nil {
		m.attentionCommitLocks = make(map[string]*attentionCommitLock)
	}
	lock := m.attentionCommitLocks[sessionID]
	if lock == nil {
		lock = &attentionCommitLock{token: make(chan struct{}, 1)}
		lock.token <- struct{}{}
		m.attentionCommitLocks[sessionID] = lock
	}
	lock.refs++
	m.attentionCommitMu.Unlock()
	select {
	case <-lock.token:
	case <-ctx.Done():
		m.releaseAttentionCommitRef(sessionID, lock)
		return nil, ctx.Err()
	}
	return func() {
		lock.token <- struct{}{}
		m.releaseAttentionCommitRef(sessionID, lock)
	}, nil
}

// releaseAttentionCommitRef removes idle lock entries after their final owner or waiter leaves.
func (m *Manager) releaseAttentionCommitRef(sessionID string, lock *attentionCommitLock) {
	m.attentionCommitMu.Lock()
	defer m.attentionCommitMu.Unlock()
	lock.refs--
	if lock.refs == 0 {
		delete(m.attentionCommitLocks, sessionID)
	}
}
