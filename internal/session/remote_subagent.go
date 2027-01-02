package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// A local child of a remote subagent shares the restriction on further distribution.
func InRemoteSubagentTree(
	ctx context.Context,
	parent *Info,
	lookup func(context.Context, string) (*Info, error),
) (bool, error) {
	if parent.Lineage == nil {
		return false, nil
	}
	root := parent
	if id := parent.Lineage.RootSessionID; id != "" && id != parent.ID {
		var err error
		root, err = lookup(ctx, id)
		if errors.Is(err, ErrSessionNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if root == nil || root.ID != id {
			return false, ErrSessionNotFound
		}
	}
	return root.Lineage.RemoteSubagentRoot(root.ID), nil
}

// CreateRemoteChild uses the identifiers fixed by the target before any side effect.
func (m *Manager) CreateRemoteChild(ctx context.Context, opts *CreateOpts) error {
	id := opts.DesiredSessionID
	existing, err := m.StoredStatus(ctx, id)
	if err == nil {
		if existing.Type != SessionTypeSpawned || !existing.Lineage.RemoteSubagentRoot(id) ||
			existing.StartedBy.ComputerID != opts.Creator.StartedBy.ComputerID ||
			existing.StartedBy.SessionID != opts.Creator.StartedBy.SessionID ||
			existing.WorkspaceID != opts.Workspace || existing.WorktreeID != opts.Worktree {
			return ErrValidation
		}
		return nil
	}
	if !errors.Is(err, ErrSessionNotFound) {
		return err
	}
	input := *opts
	input.remoteDelegation = true
	_, err = m.Create(ctx, &input)
	return err
}

func (m *Manager) PromptRemoteChild(ctx context.Context, id, message, text string, origin *acp.PromptOriginMeta) error {
	r := managerSubagentRuntime{m: m}
	admitted, err := r.HasAdmission(ctx, &store.SessionSubagent{ID: message, ChildSessionID: &id})
	if err != nil || admitted {
		return err
	}
	if _, ok := m.Get(id); !ok {
		if _, err := m.Resume(ctx, id); err != nil {
			return err
		}
	}
	result, err := m.SendPrompt(ctx, id, SendPromptOpts{
		Message: text, MessageID: message, IdempotencyKey: message, Mode: BusyInputModeQueue, Origin: origin,
		Caller: PromptCaller{Kind: LinkProvenanceAgent, ID: origin.SessionID},
	})
	if err != nil {
		return err
	}
	if result.Events != nil {
		m.startTrackedPromptTask(func() {
			for range result.Events {
			}
		})
	}
	return nil
}

type RemoteChildResult struct {
	Status, Text, Error, WaitingFor string
	ReleaseCompleted                func() `json:"-"`
}

func (m *Manager) ObserveRemoteChild(ctx context.Context, id string) (RemoteChildResult, error) {
	r := managerSubagentRuntime{m: m}
	child, err := r.Snapshot(ctx, id)
	if err != nil {
		return RemoteChildResult{}, err
	}
	active := RemoteChildResult{Status: store.SubagentStatusRunning}
	if child.quotaWaitErr != nil {
		return active, child.quotaWaitErr
	}
	if wait := remoteWaitState(&child, false); wait.WaitingFor != "" {
		return wait, nil
	}
	if child.Info.State == StateStopped && child.Info.StopReason == store.StopShutdown && !child.Delivering {
		turn, err := r.Result(ctx, id)
		if err != nil {
			return active, err
		}
		if !turn.Completed && !turn.AttemptLimit || child.Queued > 0 {
			return active, nil
		}
		info := *child.Info
		info.StopReason = store.StopCompleted
		child.Info = &info
	}
	if child.inTransition(false) {
		return active, nil
	}
	summary, err := m.subagentService().Summaries(ctx, []string{id})
	if err != nil {
		return active, err
	}
	badge := BadgeForInfo(child.Info)
	if deriveSubagentWorkState(child.Active, child.Queued, summary[id].Live) != store.SubagentWorkStateResultAvailable {
		return remoteWaitState(&child, summary[id].Live > 0), nil
	}
	return m.remoteChildResult(ctx, id, child.Info, badge)
}

func (m *Manager) remoteChildResult(
	ctx context.Context,
	id string,
	info *Info,
	badge Badge,
) (RemoteChildResult, error) {
	active := RemoteChildResult{Status: store.SubagentStatusRunning}
	turn, err := (managerSubagentRuntime{m: m}).Result(ctx, id)
	if err != nil {
		return active, err
	}
	if !turn.Completed && turn.Error == "" && info.State != StateStopped {
		return active, nil
	}
	status, failure := childSettledStatus(info, badge)
	if status == store.SubagentStatusCompleted && turn.Error != "" {
		status = store.SubagentStatusFailed
		failure = &turn.Error
	}
	if status == store.SubagentStatusCompleted {
		if s, ok := m.subagentService().(*subagentService); ok {
			status, err = s.quotaStoppedStatus(ctx, id, &turn)
			if err != nil {
				return active, err
			}
		}
	}
	result := RemoteChildResult{Status: status, Text: turn.Text}
	if s, ok := m.subagentService().(*subagentService); ok {
		result.ReleaseCompleted = s.completedRelease(id, status, info, &turn)
	}
	if failure != nil {
		result.Error = *failure
	}
	return result, nil
}

func (m *Manager) StopRemoteChild(ctx context.Context, id string) error {
	if _, err := m.StoredStatus(ctx, id); errors.Is(err, ErrSessionNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	var descendants error
	if service, ok := m.subagentService().(*subagentService); ok {
		descendants = service.stopDelegateTree(ctx, id)
	} else {
		descendants = m.subagentService().OnParentStopped(ctx, id)
	}
	quota := m.CancelStoppedSessionQuotaWaits(ctx, id)
	stop := m.Stop(ctx, id)
	if errors.Is(stop, ErrSessionNotActive) || errors.Is(stop, ErrSessionNotFound) {
		stop = nil
	}
	return errors.Join(descendants, quota, stop, m.clearRemoteInputs(ctx, id))
}

type remoteOwners struct{ rows, children map[string]bool }

func (s *subagentService) remoteOwners(ctx context.Context) (remoteOwners, error) {
	db, ok := s.store.(interface {
		SourceDelegations(context.Context) ([]store.SourceDelegation, error)
		TargetDelegations(context.Context) ([]store.TargetDelegation, error)
	})
	if !ok {
		return remoteOwners{}, nil
	}
	sources, err := db.SourceDelegations(ctx)
	if err != nil {
		return remoteOwners{}, err
	}
	targets, err := db.TargetDelegations(ctx)
	if err != nil {
		return remoteOwners{}, err
	}
	owners := remoteOwners{rows: map[string]bool{}, children: map[string]bool{}}
	for i := range sources {
		if sources[i].Attached == 1 {
			owners.rows[sources[i].SubagentID] = true
		}
	}
	for i := range targets {
		if id := targets[i].SessionID; id != "" {
			owners.children[id] = true
		}
	}
	return owners, nil
}

// ResumeRemoteChild runs only under the journal lock, after the target checks for a stop.
func (m *Manager) ResumeRemoteChild(ctx context.Context, id string) error {
	r := managerSubagentRuntime{m: m}
	child, err := r.Snapshot(ctx, id)
	if err != nil {
		return err
	}
	if child.quotaWaitErr != nil {
		return child.quotaWaitErr
	}
	if child.Delivering || child.WaitingForQuota || child.Info.State != StateStopped ||
		child.Info.StopReason != store.StopShutdown {
		return nil
	}
	turn, err := r.Result(ctx, id)
	if err != nil || ((turn.Completed || turn.AttemptLimit) && child.Queued == 0) {
		return err
	}
	return r.ResumeChild(ctx, &store.SessionSubagent{ChildSessionID: &id})
}

func (m *Manager) clearRemoteInputs(ctx context.Context, id string) error {
	if m.inputQueue == nil {
		return nil
	}
	turn, err := m.newPromptTurnID()
	if err != nil {
		return err
	}
	_, err = m.inputQueue.Clear(
		ctx,
		store.SessionInputClearRequest{SessionID: id, TurnID: turn, ActorKind: LinkProvenanceAgent, ActorID: id},
	)
	return err
}

// TryDelegationSlot leaves waiting to the journal so cancel can acquire the child lock.
func (m *Manager) TryDelegationSlot(ctx context.Context, owner, id string, limit int) (context.Context, func(), error) {
	if id != "" {
		return m.BeginSlot(ctx, owner, id, limit)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := m.checkSessionCreationAdmission(ctx); err != nil {
		return nil, nil, err
	}
	hard := m.AgentHardLimit()
	if working, ok := m.tryAgentSlot(hard); !ok {
		return nil, nil, &AgentLimitError{Max: hard, Working: working}
	}
	slot := &agentStartSlot{manager: m}
	return context.WithValue(ctx, agentSlotKey{}, slot), func() { slot.release(nil) }, nil
}

func remoteWaitState(child *subagentSnapshot, descendants bool) RemoteChildResult {
	result := RemoteChildResult{Status: store.SubagentStatusWaiting}
	switch {
	case child.WaitingForQuota:
		result.WaitingFor = "quota"
	case child.Info.State == StateActive && (child.Info.PendingPermission || child.Info.PendingPermissionCount > 0):
		result.WaitingFor = "approval"
	case child.Info.State == StateActive && child.Info.PendingClarifyCount > 0:
		result.WaitingFor = "question"
	case descendants:
		result.WaitingFor = "subagents"
	default:
		result.Status = store.SubagentStatusRunning
	}
	return result
}
