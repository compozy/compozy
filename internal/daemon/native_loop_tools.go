package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	nativeLoopValidationKey = "validation"
	nativeLoopOKKey         = "ok"
)

func (n *daemonNativeTools) loopToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	bindings := n.loopCoreToolBindings(availability)
	maps.Copy(bindings, n.loopInteractionToolBindings(availability))
	n.addLoopLifecycleBindings(bindings, availability)
	return bindings
}

func (n *daemonNativeTools) loopList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopWorkspaceInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := n.nativeLoopWorkspaceID(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := n.loopService().ListLoops(ctx, workspaceID, looppkg.CatalogQuery{
		ProfileID: scope.ProfileID,
		Search:    input.Q,
		Kind:      input.Kind,
		Category:  input.Category,
		Status:    input.Status,
		Sort:      input.Sort,
		Cursor:    input.Cursor,
		Limit:     input.Limit,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	preview := fmt.Sprintf("%d of %d loops", len(response.Loops), response.Page.Total)
	if response.Page.HasMore {
		preview += "; more available"
	}
	return (resultViews[contract.LoopsResponse]{
		Compact: viewLoopList,
		Preview: func(contract.LoopsResponse) string {
			return preview
		},
	}).result(
		req.View,
		response,
	)
}

func (n *daemonNativeTools) loopInspect(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopNameInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, name, err := n.nativeLoopWorkspaceAndName(ctx, req.ToolID, input.WorkspaceID, input.Name, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := n.loopService().GetLoop(ctx, workspaceID, scope.ProfileID, name)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	loop := response.Loop
	return (resultViews[loopInspectResult]{
		Compact: viewLoopInspect,
		Preview: func(loopInspectResult) string {
			return fmt.Sprintf("loop %s v%d", loop.Name, loop.Version)
		},
	}).result(
		req.View,
		loopInspectResult{
			Name:            loop.Name,
			Inputs:          loop.Definition.Inputs,
			Contract:        loop.Definition.Contract,
			EffectiveConfig: loop.EffectiveConfig,
			Start:           loop.Definition.Start,
			Version:         loop.Version,
		},
	)
}

func (n *daemonNativeTools) loopValidate(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopValidateInput
	if err := decodeNativeLoopInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := n.nativeLoopWorkspaceID(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	document, err := loopDefinitionDocument(input.Definition)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	response, err := n.loopService().ValidateLoop(
		ctx,
		workspaceID,
		scope.ProfileID,
		strings.TrimSpace(input.Name),
		contract.ValidateLoopRequest{Definition: document},
	)
	if err != nil {
		if lint, ok := errors.AsType[*core.LoopLintFailedError](err); ok {
			return structuredResult(map[string]any{
				nativeLoopValidationKey: contract.LoopValidationResponse{
					Valid:  false,
					Errors: lint.Errors,
				},
			}, "loop validation failed")
		}
		if runtimeValidation, ok := errors.AsType[*looppkg.RuntimeValidationError](err); ok {
			items := make([]contract.LoopRuntimeValidationItemPayload, 0, len(runtimeValidation.Items))
			for _, item := range runtimeValidation.Items {
				items = append(items, contract.LoopRuntimeValidationItemPayload{
					TaskID: item.TaskID,
					Field:  item.Field,
					Value:  item.Value,
					Reason: item.Reason,
				})
			}
			return structuredResult(map[string]any{
				nativeLoopValidationKey: contract.LoopValidationResponse{
					Valid:             false,
					RuntimeValidation: items,
				},
			}, "loop runtime validation failed")
		}
		if inputValidation, ok := errors.AsType[*looppkg.InputValidationError](err); ok {
			return structuredResult(map[string]any{
				nativeLoopValidationKey: contract.LoopValidationResponse{
					Valid:           false,
					InputValidation: loopInputValidationPayload(inputValidation),
				},
			}, "loop input validation failed")
		}
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	return structuredResult(map[string]any{nativeLoopValidationKey: response}, "loop validation passed")
}

func (n *daemonNativeTools) loopCreate(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopCreateInput
	if err := decodeNativeLoopInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := n.nativeLoopWorkspaceID(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.ExpectedVersion != nil {
		if input.Definition == nil {
			return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "definition")
		}
		name, err := requiredNativeString(req.ToolID, "definition.meta.name", input.Definition.Meta.Name)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		document, err := loopDefinitionDocument(*input.Definition)
		if err != nil {
			return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
		}
		response, err := n.loopService().PatchLoop(ctx, workspaceID, scope.ProfileID, name, contract.PatchLoopRequest{
			ExpectedVersion: input.ExpectedVersion,
			Definition:      document,
		})
		if err != nil {
			return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
		}
		return (resultViews[*contract.LoopResponse]{
			Compact: viewLoopCreate,
			Preview: func(*contract.LoopResponse) string {
				return fmt.Sprintf("loop %s v%d", response.Loop.Name, response.Loop.Version)
			},
		}).result(
			req.View,
			&response,
		)
	}

	var document *contract.LoopDefinitionDocument
	if input.Definition != nil {
		converted, err := loopDefinitionDocument(*input.Definition)
		if err != nil {
			return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
		}
		document = &converted
	}
	response, err := n.loopService().CreateLoop(ctx, workspaceID, scope.ProfileID, contract.CreateLoopRequest{
		Definition:   document,
		ForkFromName: strings.TrimSpace(input.ForkFromName),
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}

	return (resultViews[*contract.LoopResponse]{
		Compact: viewLoopCreate,
		Preview: func(*contract.LoopResponse) string {
			return fmt.Sprintf("loop %s v%d", response.Loop.Name, response.Loop.Version)
		},
	}).result(req.View, &response)
}

func (n *daemonNativeTools) loopRun(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopRunInput
	if err := decodeNativeLoopInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, name, err := n.nativeLoopWorkspaceAndName(ctx, req.ToolID, input.WorkspaceID, input.Name, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := actorContextFromScope(scope)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	configOverrides, err := loopConfigPayload(input.ConfigOverrides)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	response, err := n.loopService().RunLoop(ctx, workspaceID, name, core.LoopRunInput{
		Request: contract.RunLoopRequest{
			Inputs: input.Inputs, ParentLoopRunID: strings.TrimSpace(input.ParentLoopRunID),
			ConfigOverrides: configOverrides,
		},
		ProfileID: scope.ProfileID, StartKind: dsl.StartNativeTool, Actor: actor, Dry: input.Dry,
	})
	if payload, ok := core.SideLoopErrorPayload(err); ok {
		refusal := toolspkg.NewToolError(toolspkg.ErrorCode(payload.Code), req.ToolID, payload.Error, err)
		refusal.HTTPStatus, refusal.PublicMessage = core.StatusForLoopError(err), payload.Error
		return toolspkg.ToolResult{}, refusal
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	preview := fmt.Sprintf("loop %s started", name)
	if input.Dry {
		preview = fmt.Sprintf("loop %s dry run", name)
	}
	return (resultViews[contract.RunLoopResponse]{
		Compact: viewLoopStart,
		Preview: func(contract.RunLoopResponse) string {
			return preview
		},
	}).result(
		req.View,
		response,
	)
}

func (n *daemonNativeTools) loopStatus(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopRunIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, runID, err := n.nativeLoopWorkspaceAndRunID(ctx, req.ToolID, input.WorkspaceID, input.RunID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := n.loopService().GetLoopRun(ctx, workspaceID, runID, readScope)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	return (resultViews[*contract.LoopRunResponse]{
		Compact: viewLoopStatus,
		Preview: func(*contract.LoopRunResponse) string {
			return fmt.Sprintf("loop run %s is %s", runID, response.Run.Status)
		},
	}).result(
		req.View,
		&response,
	)
}

func (n *daemonNativeTools) loopRuns(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopRunsInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := n.nativeLoopWorkspaceID(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := n.loopService().ListLoopRuns(ctx, workspaceID, core.LoopRunListQuery{
		ReadScope: readScope,
		LoopName:  strings.TrimSpace(input.LoopName),
		Status:    strings.TrimSpace(input.Status),
		Cursor:    strings.TrimSpace(input.Cursor),
		Limit:     input.Limit,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	return (resultViews[contract.LoopRunsResponse]{
		Compact: viewLoopRuns,
		Preview: func(contract.LoopRunsResponse) string {
			return fmt.Sprintf("%d loop runs", len(response.Runs))
		},
	}).result(
		req.View,
		response,
	)
}

func (n *daemonNativeTools) loopPause(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return n.loopRunMutation(ctx, scope, req, n.loopService().PauseLoopRun, "pause requested")
}

func (n *daemonNativeTools) loopResume(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return n.loopRunMutation(ctx, scope, req, n.loopService().ResumeLoopRun, "resumed")
}

func (n *daemonNativeTools) loopConfigure(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopConfigureInput
	if err := decodeNativeLoopInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, name, err := n.nativeLoopWorkspaceAndName(ctx, req.ToolID, input.WorkspaceID, input.Name, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	config, err := loopConfigPayload(&input.Config)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	response, err := n.loopService().
		PutLoopConfig(ctx, workspaceID, scope.ProfileID, name, contract.PutLoopConfigRequest{
			Config: *config,
		})
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	return (resultViews[contract.LoopConfigResponse]{
		Compact: viewLoopConfigure,
		Preview: func(contract.LoopConfigResponse) string {
			return fmt.Sprintf("loop %s configured", name)
		},
	}).result(
		req.View,
		response,
	)
}

func (n *daemonNativeTools) loopApprove(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopApproveInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := validateNativeLoopApprovalHash(req.ToolID, input.ApprovalTokenHash); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, runID, err := n.nativeLoopWorkspaceAndRunID(ctx, req.ToolID, input.WorkspaceID, input.RunID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	gateID, err := requiredNativeString(req.ToolID, "gate_id", input.GateID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	decision := looppkg.GateDecision(strings.TrimSpace(input.Decision))
	if !nativeLoopGateDecisionValid(decision) {
		return toolspkg.ToolResult{}, nativeLoopToolError(
			req.ToolID,
			fmt.Errorf("%w: gate decision is invalid: %q", looppkg.ErrValidation, decision),
		)
	}
	actor, err := actorContextFromScope(scope)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	if err := n.loopService().ApproveLoopRun(ctx, workspaceID, runID, contract.ApproveLoopRunRequest{
		GateID:   gateID,
		Decision: contract.LoopGateDecision(decision),
	}, actor); err != nil {
		return toolspkg.ToolResult{}, nativeLoopApproveError(req.ToolID, err)
	}
	message := fmt.Sprintf("loop run %s gate %s decided", runID, gateID)
	return structuredResult(map[string]any{nativeLoopOKKey: true}, message)
}

func (n *daemonNativeTools) loopDelete(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopNameInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, name, err := n.nativeLoopWorkspaceAndName(ctx, req.ToolID, input.WorkspaceID, input.Name, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := n.loopService().DeleteLoop(ctx, workspaceID, scope.ProfileID, name); err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	return structuredResult(map[string]any{nativeLoopOKKey: true}, fmt.Sprintf("loop %s deleted", name))
}

func (n *daemonNativeTools) loopRunMutation(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	mutate func(context.Context, string, string, actorpkg.Context) error,
	preview string,
) (toolspkg.ToolResult, error) {
	var input nativeLoopRunIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, runID, err := n.nativeLoopWorkspaceAndRunID(ctx, req.ToolID, input.WorkspaceID, input.RunID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := actorContextFromScope(scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := mutate(ctx, workspaceID, runID, actor); err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	return structuredResult(map[string]any{nativeLoopOKKey: true}, fmt.Sprintf("loop run %s %s", runID, preview))
}
