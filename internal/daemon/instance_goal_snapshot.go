package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	looppkg "github.com/compozy/compozy/internal/loop"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func (s *daemonLoopAPIService) goalInstance(
	ctx context.Context,
	workspaceID, sessionID string,
) (agentinstance.Instance, error) {
	if s.sessionStatus == nil {
		return agentinstance.Instance{}, nil
	}
	info, err := storedSessionStatus(ctx, s.sessionStatus, sessionID)
	if errors.Is(err, store.ErrSessionNotFound) || errors.Is(err, session.ErrSessionNotFound) {
		return agentinstance.Instance{}, nil
	}
	if err != nil || info == nil || info.InstanceID == "" {
		return agentinstance.Instance{}, err
	}
	repo, err := s.instanceGoals()
	if err != nil {
		return agentinstance.Instance{}, err
	}
	instance, err := repo.Get(ctx, info.InstanceID)
	if err != nil {
		return agentinstance.Instance{}, err
	}
	if instance.WorkspaceID != strings.TrimSpace(workspaceID) || instance.ProfileID != info.ProfileID ||
		instance.MainSessionID != sessionID || info.ID != sessionID {
		return agentinstance.Instance{}, session.ErrSessionNotFound
	}
	return instance, nil
}

func (s *daemonLoopAPIService) instanceGoals() (*globaldb.InstanceRepo, error) {
	provider, ok := s.creationStore.(instanceRepositoryProvider)
	if !ok {
		return nil, errors.New("daemon: Goal instance reader is unavailable")
	}
	return provider.Instances(), nil
}

func (s *daemonLoopAPIService) latestInstanceGoal(ctx context.Context, id string) (globaldb.InstanceGoal, error) {
	repo, err := s.instanceGoals()
	if err != nil {
		return globaldb.InstanceGoal{}, err
	}
	links, err := repo.Goals(ctx, id, 1, 0)
	if err != nil || len(links) == 0 {
		return globaldb.InstanceGoal{}, err
	}
	return links[0], nil
}

func (s *daemonLoopAPIService) ListInstanceGoals(
	ctx context.Context,
	id string,
	limit, offset int,
) ([]session.GoalSnapshot, error) {
	repo, err := s.instanceGoals()
	if err != nil {
		return nil, err
	}
	instance, err := repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	links, err := repo.Goals(ctx, id, limit, offset)
	if err != nil {
		return nil, err
	}
	items := make([]session.GoalSnapshot, 0, len(links))
	for _, link := range links {
		snapshot, err := s.linkedSnapshot(ctx, instance.WorkspaceID, link, true)
		if err != nil {
			return nil, err
		}
		if snapshot != nil {
			items = append(items, *snapshot)
		}
	}
	return items, nil
}

func annotateGoal(snapshot *session.GoalSnapshot, link globaldb.InstanceGoal) {
	if snapshot == nil {
		return
	}
	snapshot.GoalSessionID = link.SessionID
	snapshot.InstanceID = link.InstanceID
	snapshot.LinkState = link.State
	snapshot.Branch = link.Branch
	snapshot.WorktreeID = link.WorktreeID
	snapshot.SharedFolder = link.WorktreeID == "" && link.State != goalReserved
}

func (s *daemonLoopAPIService) linkedSnapshot(
	ctx context.Context,
	ws string,
	link globaldb.InstanceGoal,
	history bool,
) (*session.GoalSnapshot, error) {
	if link.RunID == "" {
		if link.Cleared && !history {
			return nil, nil
		}
		var data instanceGoalStart
		if link.StartJSON != "" {
			if err := json.Unmarshal([]byte(link.StartJSON), &data); err != nil {
				return nil, err
			}
		}
		snapshot := &session.GoalSnapshot{
			OriginSessionID: link.SessionID,
			BoundSessionID:  link.SessionID,
			Objective:       data.Objective,
			Status:          "waiting",
			RunStatus:       string(looppkg.StatusQueued),
			Live:            link.State == goalReserved,
			Context:         session.GoalContextSnapshot{State: loopManagedContextStateUnknown},
		}
		if link.State == goalSettled {
			snapshot.Status = goalStatusFromRun(looppkg.StatusCanceled)
			snapshot.RunStatus = string(looppkg.StatusCanceled)
		}
		if link.State == goalFailed {
			snapshot.Status = "blocked"
			snapshot.RunStatus = string(looppkg.StatusFailed)
		}
		annotateGoal(snapshot, link)
		return snapshot, nil
	}
	workspace := looppkg.WorkspaceID(ws)
	projection, err := s.goalPersistence.GetSessionGoalProjection(ctx, workspace, link.SessionID)
	if err != nil {
		return nil, err
	}
	if !projection.Found || string(projection.RunID) != link.RunID || projection.Cleared {
		if !history {
			return nil, nil
		}
		run, err := s.persistence.GetLoopRun(ctx, workspace, looppkg.RunID(link.RunID))
		if err != nil {
			return nil, err
		}
		repo, err := s.instanceGoals()
		if err != nil {
			return nil, err
		}
		verdict, err := repo.GoalVerdict(ctx, workspace, run.ID)
		if err != nil {
			return nil, err
		}
		projection = goalpkg.SessionProjection{Found: true, RunID: run.ID, RunStatus: run.Status, LastVerdict: verdict,
			OriginSessionID: link.SessionID, DefinitionDigest: run.DefinitionDigest}
	}
	snapshot, err := s.hydrateGoal(ctx, workspace, projection, link.SessionID)
	annotateGoal(snapshot, link)
	return snapshot, err
}

func (s *daemonLoopAPIService) IsInstanceGoal(ctx context.Context, id string) (bool, error) {
	provider, ok := s.creationStore.(instanceRepositoryProvider)
	if !ok {
		return false, nil
	}
	link, err := provider.Instances().GoalForSession(ctx, id)
	return link.ID != "", err
}
