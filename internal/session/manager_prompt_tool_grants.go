package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type promptToolGrantAuthority interface {
	PlanPromptToolGrants(
		context.Context, *Info, compozyconfig.AgentDef, []commandpkg.Invocation,
	) (store.PromptToolGrantPlan, error)
	InvalidateSessionToolGrants()
}

type promptToolGrantAdmissionStore interface {
	CommitSessionPromptDispatchWithToolGrants(
		context.Context, string, string, string, time.Time, store.PromptToolGrantPlan,
	) (*store.SessionToolGrantResult, error)
}

func hasPromptToolGrantPlan(plan store.PromptToolGrantPlan) bool {
	return len(plan.Grants) != 0 || plan.RestrictedCommand != ""
}

func (m *Manager) dispatchTurnStartWithToolGrants(
	ctx context.Context, state *promptTurnDispatchState, req *promptRequest,
) error {
	if err := m.dispatchTurnStart(ctx, state); err != nil {
		return err
	}
	if req.commitGrantDispatch == nil {
		return nil
	}
	return req.commitGrantDispatch(ctx, req.skillInvocations)
}

func (m *Manager) preparePromptToolGrants(ctx context.Context, req *promptRequest) error {
	if !req.humanIngress || req.appIngress || req.meta.Origin != nil || len(req.skillInvocations) == 0 {
		return nil
	}
	if _, ok := m.commandService.(promptToolGrantAuthority); !ok {
		return nil
	}
	info, err := m.Status(ctx, req.target)
	if err != nil {
		return err
	}
	plan, err := m.planPromptToolGrants(ctx, info, req.skillInvocations)
	if err != nil {
		return err
	}
	if !hasPromptToolGrantPlan(plan) {
		return nil
	}
	req.toolGrantPlan = &plan
	if !req.hasPromptAdmissionIdentity() {
		id, err := store.NewID("msg")
		if err != nil {
			return err
		}
		req.messageID, req.idempotencyKey = id, id
	}
	return nil
}

func (m *Manager) planPromptToolGrants(
	ctx context.Context, info *Info, invocations []commandpkg.Invocation,
) (store.PromptToolGrantPlan, error) {
	authority, ok := m.commandService.(promptToolGrantAuthority)
	if !ok || len(invocations) == 0 {
		return store.PromptToolGrantPlan{}, nil
	}
	agent, _ := m.SessionAgentDefinition(info.ID)
	return authority.PlanPromptToolGrants(ctx, info, agent, invocations)
}

func (m *Manager) commitPromptToolGrants(
	ctx context.Context, session *Session, admission *store.SessionPromptAdmission, plan store.PromptToolGrantPlan,
) (*store.SessionToolGrantResult, error) {
	if !hasPromptToolGrantPlan(plan) {
		return nil, m.commitPromptAdmissionDispatch(ctx, *admission)
	}
	writer, ok := m.promptAdmissionStore.(promptToolGrantAdmissionStore)
	if !ok {
		return nil, errors.New("session: prompt tool grant admission store is unavailable")
	}
	result, err := writer.CommitSessionPromptDispatchWithToolGrants(
		ctx, admission.WorkspaceID, admission.SessionID, admission.IdempotencyKey, m.now(), plan,
	)
	if err == nil {
		m.observePromptToolGrant(ctx, session, admission.TurnID, result, plan.RestrictedCommand)
	}
	return result, err
}

func (m *Manager) observeQueuedToolGrants(
	ctx context.Context, session *Session, admission *store.SessionPromptAdmission, plan store.PromptToolGrantPlan,
) {
	if admission.Result != nil {
		m.observePromptToolGrant(
			ctx,
			session,
			session.CurrentTurnID(),
			admission.Result.ToolGrant,
			plan.RestrictedCommand,
		)
	}
}

func (m *Manager) observePromptToolGrant(
	ctx context.Context, session *Session, turnID string, result *store.SessionToolGrantResult, command string,
) {
	if result == nil {
		return
	}
	if result.Applied {
		m.invalidateSessionToolGrants()
	}
	if result.Reason == "session_policy" && command != "" {
		m.emitTranscriptMarker(ctx, session, turnID, transcript.MarkerToolGrantRestricted,
			fmt.Sprintf("This session's tools are restricted by its parent. %s is not available here.", command), nil)
	}
}
