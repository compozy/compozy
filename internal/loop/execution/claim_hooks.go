package execution

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
)

func claimHookContext(lease Lease, principal actor.Context) hooks.LoopExecutionClaimContext {
	return hooks.LoopExecutionClaimContext{
		ProfileID:   lease.ReadScope.ProfileID,
		WorkspaceID: lease.WorkspaceID,
		ExecutionID: lease.ExecutionID,
		LoopRunID:   lease.RunID,
		LoopName:    lease.LoopName,
		NodeID:      lease.NodeID,
		Kind:        string(lease.Kind),
		Attempt:     lease.Attempt,
		SessionID:   lease.SessionID,
		AgentName:   lease.AgentName,
		ActorKind:   string(principal.Actor.Kind),
		ActorID:     principal.Actor.Ref,
		OriginKind:  string(principal.Origin.Kind),
		OriginRef:   principal.Origin.Ref,
	}
}

func (s *Service) preClaim(
	ctx context.Context,
	lease Lease,
	principal actor.Context,
	at time.Time,
) (hooks.LoopExecutionClaimCriteria, error) {
	if s.hooks == nil {
		return hooks.LoopExecutionClaimCriteria{}, nil
	}
	payload := hooks.LoopExecutionPreClaimPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     hooks.HookLoopExecutionPreClaim,
			Timestamp: at,
		},
		LoopExecutionClaimContext: claimHookContext(lease, principal),
	}
	result, err := s.hooks.DispatchLoopExecutionPreClaim(ctx, payload)
	if err != nil {
		return hooks.LoopExecutionClaimCriteria{}, err
	}
	if result.Denied {
		return hooks.LoopExecutionClaimCriteria{}, fmt.Errorf(
			"%w: %s",
			ErrPermissionDenied,
			actor.RedactClaimTokens(result.DenyReason),
		)
	}
	if result.Criteria.PriorityMin < 0 {
		return hooks.LoopExecutionClaimCriteria{}, fmt.Errorf("%w: claim priority must be nonnegative", ErrValidation)
	}
	for _, capability := range result.Criteria.RequiredCapabilities {
		if strings.TrimSpace(capability) == "" || strings.ContainsAny(capability, " \t\r\n,") {
			return hooks.LoopExecutionClaimCriteria{}, fmt.Errorf("%w: invalid claim capability", ErrValidation)
		}
	}
	return result.Criteria, nil
}

func (s *Service) publishClaimed(ctx context.Context, claim *Claim, principal actor.Context) {
	if s.hooks == nil {
		return
	}
	payload := hooks.LoopExecutionClaimedPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     hooks.HookLoopExecutionClaimed,
			Timestamp: claim.ClaimedAt,
		},
		LoopExecutionClaimContext: claimHookContext(claim.Lease, principal),
		ClaimedAt:                 claim.ClaimedAt,
		LeaseUntil:                claim.Lease.LeaseUntil,
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	if _, err := s.hooks.DispatchLoopExecutionClaimed(hookCtx, payload); err != nil {
		s.logger.WarnContext(
			hookCtx,
			"execution claimed hook failed",
			"execution_id",
			claim.Lease.ExecutionID,
			"error",
			err,
		)
	}
}
