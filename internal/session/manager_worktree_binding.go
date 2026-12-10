package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

// WorktreeBindingResolver holds checkout usage through the durable binding transition.
type WorktreeBindingResolver interface {
	AcquireSessionWorktreeBinding(context.Context, string, string, string) (string, string, func(), error)
	AcquireSessionWorktreeUnbinding(context.Context, string, string, string) (func(), error)
}

// Empty ref unbinds; nil expected skips the caller fence, while a pointer to "" requires an unbound session.
func (m *Manager) ChangeWorktreeBinding(ctx context.Context, id, ref string, expected *string) (*Info, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: worktree binding context is required", ErrValidation)
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	if err := m.validateWorktreeBindingAdmission(ctx, id); err != nil {
		return nil, err
	}

	var changed *Info
	var previous string
	// Registered first: publish only after every session/checkout reservation releases.
	defer func() {
		if changed != nil {
			m.notifyWorktreeBindingChanged(ctx, changed, previous)
		}
	}()
	ctx, unlock, err := m.tryLockConversationOperation(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := m.refuseReplacedSession(ctx, id, false); err != nil {
		return nil, err
	}
	target, active := m.Get(id)
	if !active {
		info, previousID, didChange, err := m.changeStoppedWorktreeBinding(ctx, id, ref, expected)
		if didChange {
			changed, previous = info, previousID
		}
		return info, err
	}
	if !target.worktreeBindingAdmissionMu.TryLock() {
		return nil, ErrPromptInProgress
	}
	defer target.worktreeBindingAdmissionMu.Unlock()
	if err := target.reserveWorktreeBinding(); err != nil {
		return nil, err
	}
	defer target.releaseWorktreeBinding()
	meta := target.Meta()
	if err := m.recoverActiveWorktreeBinding(ctx, target, &meta); err != nil {
		return nil, err
	}
	if err := m.validateWorktreeBindingChange(ctx, id, &meta, expected); err != nil {
		return nil, err
	}
	cwd, worktreeID, release, err := m.prepareWorktreeBindingDestination(ctx, &meta, ref)
	if err != nil {
		return nil, err
	}
	defer release()
	if worktreeID == meta.WorktreeIDValue() && cwd == meta.CWDValue() {
		return target.Info(), nil
	}
	// Once execution is released, finish the durable transition independently of
	// a disconnected caller while retaining a bounded lifecycle deadline.
	execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if err := m.releaseBoundRuntime(execCtx, target); err != nil {
		return nil, err
	}
	info, err := m.persistWorktreeBinding(execCtx, target, cwd, worktreeID)
	if err == nil {
		changed, previous = info, meta.WorktreeIDValue()
	}
	return info, err
}

func (m *Manager) validateWorktreeBindingChange(
	ctx context.Context, id string, meta *store.SessionMeta, expected *string,
) error {
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, id); err != nil {
		return err
	}
	if expected != nil && *expected != meta.WorktreeIDValue() {
		return store.ErrSessionWorktreeConflict
	}
	return m.requireWorktreeBindingIdle(ctx, id)
}

func (m *Manager) reserveWorktreeBindingCheckouts(workspaceID string, ids ...string) (func(), error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	keys := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		key := workspaceID + "\x00" + id
		if m.worktreeDeliveryFences[key] {
			return nil, worktree.ErrOperationInProgress
		}
		keys[key] = struct{}{}
	}
	if m.worktreeBindingUses == nil {
		m.worktreeBindingUses = make(map[string]int)
	}
	for key := range keys {
		m.worktreeBindingUses[key]++
	}
	return sync.OnceFunc(func() {
		m.lifecycleMu.Lock()
		defer m.lifecycleMu.Unlock()
		for key := range keys {
			m.worktreeBindingUses[key]--
			if m.worktreeBindingUses[key] == 0 {
				delete(m.worktreeBindingUses, key)
			}
		}
	}), nil
}

func (s *Session) reserveWorktreeBinding() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.worktreeBindingRefusalLocked(); err != nil {
		return err
	}
	s.worktreeBindingReserved = true
	return nil
}

func (s *Session) releaseWorktreeBinding() {
	s.mu.Lock()
	s.worktreeBindingReserved = false
	s.mu.Unlock()
}

func (m *Manager) persistWorktreeBinding(ctx context.Context, target *Session, cwd, worktreeID string) (*Info, error) {
	target.persistMu.Lock()
	defer target.persistMu.Unlock()
	meta := target.Meta()
	update := func() {
		target.mu.Lock()
		defer target.mu.Unlock()
		target.WorktreeID, target.CWD = meta.WorktreeIDValue(), meta.CWDValue()
		target.worktreeTransition = store.CloneSessionWorktreeTransition(meta.WorktreeTransition)
		target.UpdatedAt = meta.UpdatedAt
	}
	if err := m.writeWorktreeBinding(ctx, &meta, cwd, worktreeID, update); err != nil {
		return nil, err
	}
	return target.Info(), nil
}

// Recent progress remains fresh after turn completion; it is not execution ownership.
func worktreeBindingOwned(state *SupervisionState) bool {
	for _, signal := range state.WorkSignals {
		if signal.Kind != WorkSignalAgentProgress {
			return true
		}
	}
	return false
}

func worktreeBindingSourceUnknown(state *SupervisionState) bool {
	for _, source := range state.Sources {
		if source.Kind != WorkSignalAgentProgress && source.State == signalSourceUnknown {
			return true
		}
	}
	return false
}

func (s *Session) worktreeBindingRefusalLocked() error {
	if s.stopCause != CauseNone || s.RuntimeStatus == RuntimeStatusBinding ||
		s.RuntimeStatus == RuntimeStatusReconfiguring || s.RuntimeStatus == RuntimeStatusRecovering {
		return ErrPromptInProgress
	}
	if s.process == nil && s.runtimeRelease == nil && s.Liveness != nil && s.Liveness.SubprocessPID != 0 {
		return ErrStopVerificationFailed
	}
	if s.isPromptingLocked() || s.worktreeBindingReserved || s.worktreeForkReserved || s.conversationRewindReserved ||
		len(s.PendingInteractions) != 0 || (s.process != nil && s.process.HasPendingPermission()) {
		return ErrPromptInProgress
	}
	if s.State != StateActive {
		return ErrSessionNotActive
	}
	return s.worktreeBindingEligibilityLocked()
}

func (s *Session) worktreeBindingEligibilityLocked() error {
	if (s.creationProfile != nil && s.creationProfile.RuntimeMode == RuntimeModeVerdictOnly) ||
		normalizeSessionType(s.Type) != SessionTypeUser ||
		s.WorkspaceID == "" ||
		(s.Lineage != nil &&
			(s.Lineage.SpawnRole != "" || s.Lineage.Kind == store.LineageKindSpawn)) {
		return fmt.Errorf("%w: only ordinary project user sessions can change worktrees", ErrValidation)
	}
	return nil
}

func (m *Manager) requireWorktreeBindingIdle(ctx context.Context, id string) error {
	if m.inputQueue != nil {
		pending, err := m.inputQueue.List(ctx, id)
		if err != nil {
			return err
		}
		if len(pending) != 0 {
			return ErrPromptInProgress
		}
	}
	if m.workSignals.hasExternalSources() {
		state := m.workSignals.Inspect(ctx, id, m.now())
		if worktreeBindingOwned(state) || worktreeBindingSourceUnknown(state) {
			return ErrPromptInProgress
		}
	}
	return nil
}

func (m *Manager) recoverActiveWorktreeBinding(ctx context.Context, target *Session, meta *store.SessionMeta) error {
	if meta.WorktreeTransition == nil || !meta.WorktreeTransition.Pending {
		return nil
	}
	catalog, ok := m.sessionCatalog.(store.SessionWorktreeBindingStore)
	if !ok {
		return errors.New("session: worktree binding recovery store is unavailable")
	}
	path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target.ID))
	if err := store.RecoverSessionWorktreeTransition(ctx, catalog, path, meta); err != nil {
		return err
	}
	target.mu.Lock()
	defer target.mu.Unlock()
	target.WorktreeID, target.CWD = meta.WorktreeIDValue(), meta.CWDValue()
	target.worktreeTransition = store.CloneSessionWorktreeTransition(meta.WorktreeTransition)
	return nil
}

func (m *Manager) validateWorktreeBindingAdmission(ctx context.Context, id string) error {
	if err := m.refuseSideOperation(ctx, id, ErrSideWorktreeFixed); err != nil {
		return err
	}
	if _, held := m.restartInputsHeld.Load(id); held || m.sessionStartRun(id) != nil {
		return ErrPromptInProgress
	}
	return nil
}
