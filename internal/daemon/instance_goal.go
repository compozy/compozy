package daemon

import (
	"context"
	"crypto/sha256"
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
)

const (
	goalSettled                                = "settled"
	goalFailed                                 = "failed"
	goalReserved                               = "reserved"
	goalActive                                 = "active"
	goalInstancePaused  session.GoalReasonCode = "instance_paused"
	goalInstanceLimited session.GoalReasonCode = "instance_budget_exhausted"
)

type instanceGoalStart struct {
	ReplacesRunID string `json:"replaces_run_id,omitempty"`
	Objective     string
	Runtime       *looppkg.RuntimeSpec
	Caller        session.PromptCaller
	ParentID      string
	WorktreeID    string
	Provider      string
	Model         string
}

func (s *daemonLoopAPIService) routeInstanceGoal(
	ctx context.Context,
	ws, id string,
	caller session.PromptCaller,
	cmd session.GoalCommand,
	runtime *looppkg.RuntimeSpec,
	actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	instance, err := s.goalInstance(ctx, ws, id)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	cmd.Verb = strings.TrimSpace(cmd.Verb)
	starting := cmd.Verb == session.GoalCommandVerbSet || cmd.Verb == session.GoalCommandVerbReplace
	if starting {
		allowed, err := s.allowGoalStart(ctx, caller.ID, actor.Actor.Kind == actorpkg.KindAgentSession)
		if err != nil {
			return session.GoalDispatchDecision{}, err
		}
		if !allowed {
			return goalCommandErrorDecision(session.GoalReasonCallerUnauthorized, nil), nil
		}
	}
	if instance.ID == "" {
		if starting {
			linked, err := s.IsInstanceGoal(ctx, id)
			if err != nil {
				return session.GoalDispatchDecision{}, err
			}
			if linked {
				// Only the current main can authorize a new run on this link.
				return goalCommandErrorDecision(session.GoalReasonCallerUnauthorized, nil), nil
			}
		}
		return s.dispatchSessionGoalControl(ctx, ws, id, cmd, runtime, actor)
	}
	link, err := s.latestInstanceGoal(ctx, instance.ID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if link.ID == "" {
		// A session can already own a Goal when the operator adopts it.
		if !starting {
			return s.dispatchSessionGoalControl(ctx, ws, id, cmd, runtime, actor)
		}
		if decision, err := s.checkAdoptedGoal(ctx, ws, id, cmd); err != nil || decision.Result != nil {
			return decision, err
		}
	}
	if starting {
		if actor.Actor.Kind == actorpkg.KindAgentSession && caller.ID != id {
			return goalCommandErrorDecision(session.GoalReasonCallerUnauthorized, nil), nil
		}
		return s.startInstanceGoal(ctx, instance, caller, cmd, runtime, actor, link)
	}
	return s.controlInstanceGoal(ctx, instance, link, cmd, runtime, actor)
}

func (s *daemonLoopAPIService) checkAdoptedGoal(ctx context.Context, ws, id string, cmd session.GoalCommand) (
	session.GoalDispatchDecision, error,
) {
	legacy, err := s.GetSessionGoal(ctx, ws, id)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if cmd.Verb == session.GoalCommandVerbReplace {
		if legacy == nil || !legacy.Live || legacy.RunID != cmd.ExpectedRunID {
			return goalCommandErrorDecision(session.GoalReasonReplaceStale, legacy), nil
		}
	} else if legacy != nil && legacy.Live {
		return goalCommandErrorDecision(session.GoalReasonReplaceRequired, legacy), nil
	}
	return session.GoalDispatchDecision{}, nil
}

func (s *daemonLoopAPIService) allowGoalStart(ctx context.Context, callerID string, agentCaller bool) (bool, error) {
	if !agentCaller || s.sessionStatus == nil {
		return true, nil
	}
	info, err := storedSessionStatus(ctx, s.sessionStatus, callerID)
	if err != nil {
		return false, err
	}
	return info != nil && info.Type != session.SessionTypeTriage, nil
}

func (s *daemonLoopAPIService) controlInstanceGoal(ctx context.Context, instance agentinstance.Instance,
	link globaldb.InstanceGoal, cmd session.GoalCommand, runtime *looppkg.RuntimeSpec, actor actorpkg.Context,
) (session.GoalDispatchDecision, error) {
	ws, id := instance.WorkspaceID, instance.MainSessionID
	if cmd.Verb == session.GoalCommandVerbStatus {
		return s.statusSessionGoal(ctx, ws, id)
	}
	if cmd.ExpectedRunID != "" && link.RunID != cmd.ExpectedRunID {
		return s.instanceGoalConflict(ctx, ws, id, goalControlStale)
	}
	if link.RunID == "" {
		return s.cancelGoalReservation(ctx, instance, link, cmd, actor)
	}
	projection, err := s.goalPersistence.GetSessionGoalProjection(ctx, looppkg.WorkspaceID(ws), link.SessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if !projection.Found || projection.Cleared || string(projection.RunID) != link.RunID {
		if cmd.ExpectedRunID != "" {
			return s.instanceGoalConflict(ctx, ws, id, goalControlStale)
		}
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	if cmd.Verb == session.GoalCommandVerbResume {
		if reason, err := s.checkGoalAdmission(ctx, instance); err != nil || reason != "" {
			return goalCommandErrorDecision(reason, nil), err
		}
	}
	decision, err := s.dispatchSessionGoalControl(ctx, ws, link.SessionID, cmd, runtime, actor)
	if err == nil && decision.Result != nil {
		if decision.Result.Outcome == session.GoalOutcomeStopped ||
			decision.Result.Outcome == session.GoalOutcomeCleared {
			err = s.settleInstanceGoal(ctx, &link)
		}
		annotateGoal(decision.Result.Snapshot, link)
	}
	return decision, err
}

func (s *daemonLoopAPIService) checkGoalAdmission(
	ctx context.Context,
	instance agentinstance.Instance,
) (session.GoalReasonCode, error) {
	if instance.State != instanceStateActive || instance.ArchivedAt != nil {
		if strings.Contains(instance.PauseReason, "budget") {
			return goalInstanceLimited, nil
		}
		return goalInstancePaused, nil
	}
	manager, ok := s.sessionStatus.(*session.Manager)
	if !ok {
		return "", errors.New("daemon: linked Goal sessions are unavailable")
	}
	if err := manager.CheckInstanceBudget(ctx, instance.MainSessionID); err != nil {
		if _, blocked := errors.AsType[*store.DailyBudgetTurnBlockedError](
			err,
		); blocked ||
			errors.Is(err, store.ErrDailyBudgetRecoveryPending) {
			return goalInstanceLimited, nil
		}
		return "", err
	}
	return "", nil
}

func (s *daemonLoopAPIService) startInstanceGoal(ctx context.Context, instance agentinstance.Instance,
	caller session.PromptCaller, cmd session.GoalCommand, runtime *looppkg.RuntimeSpec, actor actorpkg.Context,
	link globaldb.InstanceGoal) (session.GoalDispatchDecision, error) {
	ws := instance.WorkspaceID
	objective := strings.TrimSpace(cmd.Objective)
	if _, err := session.ParseGoalObjective(objective); err != nil {
		return s.commandErrorDecision(ctx, ws, instance.MainSessionID, err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(objective)))
	key := strings.TrimSpace(cmd.RequestKey)
	if key == "" {
		var err error
		key, err = store.NewID("goal")
		if err != nil {
			return session.GoalDispatchDecision{}, err
		}
	}
	repo, err := s.instanceGoals()
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	previous, err := repo.GoalForRequest(ctx, instance.ID, key)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if previous.ID != "" {
		return s.replayRequestedGoal(ctx, ws, previous, digest, cmd)
	}
	if reason, err := s.checkGoalAdmission(ctx, instance); err != nil || reason != "" {
		return goalCommandErrorDecision(reason, nil), err
	}
	if link.State == goalActive {
		if err := s.settleInstanceGoal(ctx, &link); err != nil {
			return session.GoalDispatchDecision{}, err
		}
	}
	if cmd.Verb == session.GoalCommandVerbReplace && link.ID != "" {
		if link.State != goalActive || link.RunID != cmd.ExpectedRunID {
			return s.instanceGoalConflict(ctx, ws, instance.MainSessionID, session.GoalReasonReplaceStale)
		}
		link.RequestKey, link.ObjectiveDigest = key, digest
		decision, err := s.replaceSessionGoal(
			ctx,
			ws,
			link.SessionID,
			cmd.ExpectedRunID,
			objective,
			runtime,
			actor,
			&link,
		)
		if decision.Result != nil {
			annotateGoal(decision.Result.Snapshot, link)
		}
		return decision, err
	}
	if link.State == goalReserved || link.State == goalActive {
		return s.instanceGoalConflict(ctx, ws, instance.MainSessionID, session.GoalReasonReplaceRequired)
	}
	return s.reserveNewInstanceGoal(ctx, repo, instance, caller, runtime, cmd, key, digest)
}

func (s *daemonLoopAPIService) reserveNewInstanceGoal(
	ctx context.Context,
	repo *globaldb.InstanceRepo,
	instance agentinstance.Instance,
	caller session.PromptCaller,
	runtime *looppkg.RuntimeSpec,
	cmd session.GoalCommand,
	key, digest string,
) (session.GoalDispatchDecision, error) {
	ws := instance.WorkspaceID
	parent, err := s.sessionStatus.Status(ctx, instance.MainSessionID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	runtime, err = s.resolveGoalRuntime(ctx, ws, instance.ProfileID, runtime, parent.Provider, parent.Model)
	if err != nil {
		return s.commandErrorDecision(ctx, ws, parent.ID, err)
	}
	data := instanceGoalStart{Caller: caller, ParentID: parent.ID, Objective: strings.TrimSpace(cmd.Objective),
		Runtime: runtime, Provider: parent.Provider, Model: parent.Model}
	if cmd.Verb == session.GoalCommandVerbReplace {
		data.ReplacesRunID = cmd.ExpectedRunID
		digest = adoptedGoalDigest(digest, cmd.ExpectedRunID)
	}
	reserved, err := newGoalReservation(instance.ID, key, digest, data)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if err = repo.ReserveGoal(ctx, parent.ID, reserved); errors.Is(err, agentinstance.ErrConflict) {
		winner, readErr := repo.GoalForRequest(ctx, instance.ID, key)
		if readErr != nil {
			return session.GoalDispatchDecision{}, readErr
		}
		if winner.ID != "" {
			return s.replayRequestedGoal(ctx, ws, winner, digest, cmd)
		}
		if data.ReplacesRunID != "" {
			return s.instanceGoalConflict(ctx, ws, parent.ID, session.GoalReasonReplaceStale)
		}
		return s.instanceGoalConflict(ctx, ws, parent.ID, session.GoalReasonReplaceRequired)
	} else if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	decision, err := s.continueInstanceGoal(ctx, instance, reserved)
	return replacementOutcome(decision, data.ReplacesRunID), err
}

// Bind a replacement of a pre-adoption Goal to its original run after activation clears the start data.
func adoptedGoalDigest(digest, runID string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(digest+"\x00"+runID)))
}

func (s *daemonLoopAPIService) replayRequestedGoal(ctx context.Context, ws string, previous globaldb.InstanceGoal,
	digest string, cmd session.GoalCommand) (session.GoalDispatchDecision, error) {
	if cmd.Verb == session.GoalCommandVerbReplace && digest != previous.ObjectiveDigest {
		digest = adoptedGoalDigest(digest, cmd.ExpectedRunID)
	}
	decision, err := s.replayInstanceGoal(ctx, ws, previous, digest)
	if cmd.Verb == session.GoalCommandVerbReplace && cmd.ExpectedRunID != previous.RunID {
		return replacementOutcome(decision, cmd.ExpectedRunID), err
	}
	return decision, err
}

func replacementOutcome(decision session.GoalDispatchDecision, previous string) session.GoalDispatchDecision {
	if previous != "" && decision.Result != nil && decision.Result.Outcome == session.GoalOutcomeStarted {
		return goalCommandSuccessDecision(session.GoalOutcomeReplaced, decision.Result.Snapshot, &previous)
	}
	return decision
}

func newGoalReservation(id, key, digest string, data instanceGoalStart) (globaldb.InstanceGoal, error) {
	link := globaldb.InstanceGoal{InstanceID: id, RequestKey: key, ObjectiveDigest: digest, State: goalReserved}
	var err error
	if link.ID, err = store.NewID("ig"); err != nil {
		return link, err
	}
	if link.SessionID, err = store.NewID("sess"); err != nil {
		return link, err
	}
	if data.WorktreeID, err = store.NewID("wt"); err != nil {
		return link, err
	}
	payload, err := json.Marshal(data)
	link.StartJSON = string(payload)
	return link, err
}

func (s *daemonLoopAPIService) replayInstanceGoal(ctx context.Context, ws string, link globaldb.InstanceGoal,
	digest string) (session.GoalDispatchDecision, error) {
	if digest != link.ObjectiveDigest {
		return goalCommandErrorDecision("goal_request_conflict", nil), nil
	}
	snapshot, err := s.linkedSnapshot(ctx, ws, link, true)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if link.RunID == "" && link.State == goalSettled {
		return goalCommandSuccessDecision(session.GoalOutcomeStopped, snapshot, nil), nil
	}
	if link.State == goalFailed && link.RunID == "" {
		return goalCommandErrorDecision(session.GoalReasonCode(looppkg.ReasonCodeGoalOriginInvalid), nil), nil
	}
	return goalCommandSuccessDecision(session.GoalOutcomeStarted, snapshot, nil), nil
}

func (s *daemonLoopAPIService) instanceGoalConflict(ctx context.Context, ws, mainID string,
	reason session.GoalReasonCode,
) (session.GoalDispatchDecision, error) {
	current, err := s.GetSessionGoal(ctx, ws, mainID)
	if err != nil {
		return session.GoalDispatchDecision{}, err
	}
	if current == nil {
		return goalCommandErrorDecision(session.GoalReasonNotActive, nil), nil
	}
	return goalCommandErrorDecision(reason, current), nil
}
