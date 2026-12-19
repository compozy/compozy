package daemon

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func (s *daemonLoopAPIService) RunLoop(
	ctx context.Context, workspaceID, name string, input core.LoopRunInput,
) (contract.RunLoopResponse, error) {
	ws, err := normalizeLoopWorkspaceID(workspaceID)
	if err != nil {
		return contract.RunLoopResponse{}, err
	}
	values, err := cloneLoopAPIMap(input.Request.Inputs)
	if err != nil {
		return contract.RunLoopResponse{}, err
	}
	inputs := looppkg.Inputs{
		ProfileID: strings.TrimSpace(input.ProfileID), Values: values,
		ParentLoopRunID: looppkg.RunID(strings.TrimSpace(input.Request.ParentLoopRunID)),
	}
	if input.Request.ConfigOverrides != nil {
		inputs.ConfigOverrides, err = loopConfigDomain(*input.Request.ConfigOverrides)
		if err != nil {
			return contract.RunLoopResponse{}, err
		}
	}
	if input.Dry {
		_, err := looppkg.ResolveStartBinding(ctx, s.resolver, ws, inputs.ProfileID, name, input.StartKind)
		if err != nil {
			return contract.RunLoopResponse{}, err
		}
		plan, err := s.aggregate.DryRun(ctx, ws, name, inputs)
		if err != nil {
			return contract.RunLoopResponse{}, err
		}
		payload, err := loopPlanPayload(plan)
		if err != nil {
			return contract.RunLoopResponse{}, err
		}
		return contract.RunLoopResponse{DryRun: payload}, nil
	}
	if err := looppkg.CheckStartSession(ctx, input.Actor, s.checkLoopSession); err != nil {
		return contract.RunLoopResponse{}, err
	}
	webEndpoint, err := s.resolveLoopRunWebEndpoint(ctx, ws)
	if err != nil {
		return contract.RunLoopResponse{}, err
	}
	run, err := looppkg.StartFromActor(ctx, s.aggregate, s.resolver, looppkg.StartBindingRequest{
		WorkspaceID: ws, LoopName: name, Kind: input.StartKind, Inputs: inputs,
	}, input.Actor)
	if err != nil {
		return contract.RunLoopResponse{}, err
	}
	payload, err := loopRunPayload(run)
	if err != nil {
		return contract.RunLoopResponse{}, err
	}
	return contract.RunLoopResponse{Run: &payload, WebURL: webEndpoint.runURL(payload.ID)}, nil
}
