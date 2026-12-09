package execution

import (
	"context"

	"github.com/compozy/compozy/internal/hooks"
)

// Payload returns the redacted post-commit hook payload for this terminal transition.
func (m *TerminalMutation) Payload() hooks.LoopExecutionTerminalPayload {
	owner := m.previous
	event := hooks.HookLoopExecutionCompleted
	if m.status == StatusFailed {
		event = hooks.HookLoopExecutionFailed
	}
	return hooks.LoopExecutionTerminalPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     event,
			Timestamp: m.at,
		},
		ProfileID:       owner.ReadScope.ProfileID,
		WorkspaceID:     owner.WorkspaceID,
		ExecutionID:     owner.ExecutionID,
		LoopRunID:       owner.RunID,
		LoopName:        owner.LoopName,
		NodeID:          owner.NodeID,
		Kind:            string(owner.Kind),
		Attempt:         owner.Attempt,
		SessionID:       owner.SessionID,
		AgentName:       owner.AgentName,
		Status:          string(m.status),
		TokensUsed:      m.tokensUsed,
		ActorKind:       string(m.principal.Actor.Kind),
		ActorID:         m.principal.Actor.Ref,
		OriginKind:      string(m.principal.Origin.Kind),
		OriginRef:       m.principal.Origin.Ref,
		Error:           m.failure.Error,
		FailureMetadata: cloneRawJSON(m.failure.Metadata),
	}
}

func (s *Service) publishTerminal(ctx context.Context, mutation *TerminalMutation) error {
	if s.hooks == nil {
		return nil
	}
	payload := mutation.Payload()
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	var err error
	if mutation.status == StatusCompleted {
		_, err = s.hooks.DispatchLoopExecutionCompleted(hookCtx, payload)
	} else {
		_, err = s.hooks.DispatchLoopExecutionFailed(hookCtx, payload)
	}
	return err
}
