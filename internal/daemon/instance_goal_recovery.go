package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentinstance"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *daemonLoopAPIService) continueInstanceGoal(ctx context.Context, instance agentinstance.Instance,
	link globaldb.InstanceGoal) (session.GoalDispatchDecision, error) {
	startCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, busy := s.goalStarts.LoadOrStore(link.ID, cancel); busy {
		return s.replayInstanceGoal(ctx, instance.WorkspaceID, link, link.ObjectiveDigest)
	}
	defer s.goalStarts.Delete(link.ID)
	repo, err := s.instanceGoals()
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	current, err := repo.GoalForSession(ctx, link.SessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if current.State != goalReserved {
		return s.replayInstanceGoal(ctx, instance.WorkspaceID, current, link.ObjectiveDigest)
	}
	link = current
	if err := s.settleInstanceGoal(ctx, &link); err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if link.RunID != "" {
		return s.replayInstanceGoal(ctx, instance.WorkspaceID, link, link.ObjectiveDigest)
	}
	decision, err := s.materializeInstanceGoal(startCtx, instance, &link)
	if err == nil && decision.Result != nil && decision.Result.Outcome == session.GoalOutcomeStarted {
		link.State = goalActive
		annotateGoal(decision.Result.Snapshot, link)
		return decision, nil
	}
	if ctx.Err() != nil {
		return decision, ctx.Err()
	}
	// A lost reply after the run commit must never turn into a second start or a failure report.
	current, readErr := repo.GoalForSession(ctx, link.SessionID)
	if readErr != nil {
		return decision, errors.Join(err, readErr)
	}
	if current.RunID != "" {
		return s.replayInstanceGoal(ctx, instance.WorkspaceID, current, link.ObjectiveDigest)
	}
	if current.State != goalReserved {
		if stopErr := s.stopGoalSession(ctx, current); stopErr != nil {
			return decision, stopErr
		}
		return s.replayInstanceGoal(ctx, instance.WorkspaceID, current, link.ObjectiveDigest)
	}
	return s.recordGoalStartError(ctx, current, decision, err)
}

func (s *daemonLoopAPIService) failGoalStart(ctx context.Context, link globaldb.InstanceGoal, reason string) error {
	result := globaldb.GoalResult{Status: looppkg.StatusFailed, Failure: reason}
	if err := s.finishInstanceGoal(ctx, link, result); err != nil {
		return err
	}
	return s.stopGoalSession(ctx, link)
}

func (s *daemonLoopAPIService) stopGoalSession(ctx context.Context, link globaldb.InstanceGoal) error {
	manager, ok := s.sessionStatus.(*session.Manager)
	if !ok {
		return nil
	}
	info, err := manager.StoredStatus(ctx, link.SessionID)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.SpendInstanceID == link.InstanceID && info.State == session.StateActive {
		return manager.Stop(ctx, link.SessionID)
	}
	return nil
}

func (s *daemonLoopAPIService) materializeInstanceGoal(ctx context.Context, instance agentinstance.Instance,
	link *globaldb.InstanceGoal) (session.GoalDispatchDecision, error) {
	var data instanceGoalStart
	if err := json.Unmarshal([]byte(link.StartJSON), &data); err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if reason, err := s.checkGoalAdmission(ctx, instance); reason != "" || err != nil {
		return goalCommandErrorDecision(reason, nil), err
	}
	ws := instance.WorkspaceID
	actor, denied, err := s.resolveGoalCommandActor(ctx, data.Caller, ws, data.ParentID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if denied != nil {
		return *denied, nil
	}
	manager, ok := s.sessionStatus.(*session.Manager)
	if !ok {
		return session.GoalDispatchDecision{}, errors.New("daemon: linked Goal sessions are unavailable")
	}
	creator, err := session.LocalCreator(ctx, manager, instance.MainSessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if err := s.ensureGoalWorktree(ctx, instance, link, data.WorktreeID); err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if err := ensureGoalSession(ctx, manager, instance, link, creator, data); err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if data.ReplacesRunID != "" {
		if err := s.retireAdoptedGoal(ctx, instance, &data, actor); err != nil {
			return session.GoalDispatchDecision{}, err
		}
	}
	return s.startSessionGoal(ctx, ws, link.SessionID, data.Objective, data.Runtime, actor, link)
}

// Read the original session directly. The main now shows the reservation.
func (s *daemonLoopAPIService) retireAdoptedGoal(ctx context.Context, instance agentinstance.Instance,
	data *instanceGoalStart, actor actorpkg.Context,
) error {
	ws := looppkg.WorkspaceID(instance.WorkspaceID)
	run, err := s.persistence.GetLoopRun(ctx, ws, looppkg.RunID(data.ReplacesRunID))
	if err != nil {
		return err
	}
	if run.Origin == nil || run.Origin.SessionID != data.ParentID || run.Origin.GoalLinkID != "" ||
		run.ProfileID != instance.ProfileID {
		return agentinstance.ErrScopeMismatch
	}
	// Recovery can resume after cancellation committed but before the new run started.
	if run.Status == looppkg.StatusCanceled {
		return nil
	}
	if !run.Status.Live() || data.ParentID != instance.MainSessionID {
		return agentinstance.ErrScopeMismatch
	}
	return s.aggregate.CancelRun(ctx, ws, run.ID, "The operator replaced the Goal.", actor)
}

func (s *daemonLoopAPIService) ensureGoalWorktree(ctx context.Context, instance agentinstance.Instance,
	link *globaldb.InstanceGoal, plannedID string) error {
	ws := instance.WorkspaceID
	if ws == "" {
		return nil
	}
	project, err := s.workspaceResolver.Get(ctx, ws)
	if err != nil {
		return err
	}
	if project.ID != ws || project.ArchivedAt != nil || project.RootMissing {
		return workspacepkg.ErrWorkspaceRootMissing
	}
	if s.goalWorktrees == nil {
		return errors.New("daemon: the Goal worktree service is unavailable")
	}
	if link.WorktreeID != "" {
		plannedID = link.WorktreeID
	}
	item, err := s.goalWorktrees.Resolve(ctx, ws, plannedID)
	if errors.Is(err, worktree.ErrNotFound) && link.WorktreeID == "" {
		item, err = s.goalWorktrees.CreateReady(ctx, ws, worktree.CreateOptions{
			ID: plannedID, ProfileID: instance.ProfileID, Origin: worktree.OriginManual,
			Name: "goal-" + strings.TrimPrefix(link.ID, "ig-"),
		})
		if errors.Is(err, worktree.ErrWorkspaceNotGitBacked) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	if item.ID != plannedID || item.ProfileID != instance.ProfileID || item.State != worktree.StateReady {
		return errors.New("daemon: the linked Goal worktree is unavailable")
	}
	if link.WorktreeID != "" {
		return nil
	}
	link.WorktreeID, link.Branch = item.ID, item.Branch
	repo, err := s.instanceGoals()
	if err != nil {
		return err
	}
	return repo.SetGoalWorktree(ctx, *link)
}

func ensureGoalSession(ctx context.Context, manager *session.Manager, instance agentinstance.Instance,
	link *globaldb.InstanceGoal, creator session.Creator, data instanceGoalStart) error {
	info, err := manager.StoredStatus(ctx, link.SessionID)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		opts := session.CreateOpts{
			DesiredSessionID: link.SessionID,
			ProfileID:        instance.ProfileID,
			Workspace:        instance.WorkspaceID,
			SpendInstanceID:  instance.ID,
			AgentName:        instance.AgentName,
			Type:             session.SessionTypeUser,
			Worktree:         link.WorktreeID,
			Creator:          creator,
			Origin:           creator.Origin,
			Provider:         data.Provider,
			Model:            data.Model,
			Lineage:          &store.SessionLineage{ParentSessionID: data.ParentID, Kind: store.LineageKindProvenance},
		}
		if instance.WorkspaceID == "" {
			opts.Scope = workspacepkg.ScopeUser
		}
		info, err = manager.CreateAccepted(ctx, &session.CreateAcceptedOpts{Session: opts})
	}
	if err != nil {
		return err
	}
	if info.InstanceID != "" || info.SpendInstanceID != instance.ID || info.WorkspaceID != instance.WorkspaceID ||
		info.ProfileID != instance.ProfileID || info.Lineage == nil || info.Lineage.Kind != store.LineageKindProvenance ||
		info.Lineage.ParentSessionID != data.ParentID || info.WorktreeID != link.WorktreeID {
		return agentinstance.ErrScopeMismatch
	}
	if mainStoppedByShutdown(info) {
		_, err = manager.Resume(ctx, info.ID)
		return err
	}
	if info.State != session.StateActive {
		return session.ErrSessionNotActive
	}
	return nil
}

func (s *daemonLoopAPIService) settleInstanceGoal(ctx context.Context, link *globaldb.InstanceGoal) error {
	repo, err := s.instanceGoals()
	if err != nil {
		return err
	}
	status, err := repo.RecoverGoalRun(ctx, link)
	if err != nil {
		return err
	}
	if status == "" && link.State == goalReserved {
		return nil
	}
	if status.Live() {
		return nil
	}
	failed := status == "" || status == looppkg.StatusFailed
	if status == "" {
		status = looppkg.StatusFailed
	}
	result := globaldb.GoalResult{Status: status}
	if err := s.finishInstanceGoal(ctx, *link, result); err != nil {
		return err
	}
	link.State = goalSettled
	if failed {
		link.State = goalFailed
	}
	return nil
}

func (s *daemonLoopAPIService) recoverInstanceGoals(ctx context.Context) error {
	provider, ok := s.creationStore.(instanceRepositoryProvider)
	if !ok {
		return nil
	}
	pending, err := provider.Instances().PendingGoals(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, link := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.reconcileInstanceGoal(ctx, link); err != nil {
			failures = append(failures, fmt.Errorf("daemon: reconcile linked Goal %s: %w", link.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (s *daemonLoopAPIService) reconcileInstanceGoal(ctx context.Context, link globaldb.InstanceGoal) error {
	repo, err := s.instanceGoals()
	if err != nil {
		return err
	}
	instance, err := repo.Get(ctx, link.InstanceID)
	if err != nil {
		return err
	}
	if instance.ArchivedAt != nil {
		current, err := repo.GoalForSession(ctx, link.SessionID)
		if err != nil || current.ID != link.ID || current.InstanceID != instance.ID || current.RunID != link.RunID {
			return err
		}
		return s.stopArchivedLink(ctx, instance, current)
	}
	if link.State == goalReserved {
		_, err = s.continueInstanceGoal(ctx, instance, link)
		return err
	}
	return s.settleInstanceGoal(ctx, &link)
}

func (s *daemonLoopAPIService) stopArchivedGoal(ctx context.Context, instance agentinstance.Instance) error {
	link, err := s.latestInstanceGoal(ctx, instance.ID)
	if err != nil {
		return err
	}
	return s.stopArchivedLink(ctx, instance, link)
}

func (s *daemonLoopAPIService) stopArchivedLink(ctx context.Context, instance agentinstance.Instance,
	link globaldb.InstanceGoal,
) error {
	if link.State == goalReserved {
		return s.failGoalStart(ctx, link, "instance_archived")
	}
	if link.State != goalActive {
		return nil
	}
	actor, err := actorpkg.DeriveDaemonContext("instance-archive", "instance-archive")
	if err != nil {
		return err
	}
	actor.ReadScope = actorpkg.ReadScope{ProfileID: instance.ProfileID}
	run, err := s.persistence.GetLoopRun(ctx, looppkg.WorkspaceID(instance.WorkspaceID), looppkg.RunID(link.RunID))
	if err != nil {
		return err
	}
	if run.Origin == nil || run.Origin.GoalLinkID != link.ID || run.Origin.SessionID != link.SessionID ||
		run.ProfileID != instance.ProfileID {
		return agentinstance.ErrScopeMismatch
	}
	if run.Status.Live() {
		if err := s.aggregate.CancelRun(
			ctx,
			run.WorkspaceID,
			run.ID,
			"The operator archived the agent.",
			actor,
		); err != nil {
			return err
		}
	}
	if err := s.settleInstanceGoal(ctx, &link); err != nil {
		return err
	}
	manager, ok := s.sessionStatus.(*session.Manager)
	if !ok {
		return nil
	}
	return (instanceMainSessions{sessions: manager}).Stop(ctx, link.SessionID)
}
