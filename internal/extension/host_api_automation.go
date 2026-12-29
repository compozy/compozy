package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) handleAutomationJobsGet(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	job, err := h.automationJobForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	return job, nil
}

func (h *HostAPIHandler) handleAutomationJobsCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationJobCreateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}

	job, err := h.jobFromCreateParams(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := job.Validate("job"); err != nil {
		return nil, invalidParamsRPCError(err)
	}

	created, err := automation.CreateJob(extensionJobContext(ctx), job)
	if err != nil {
		return nil, err
	}
	return automationpkg.WithDeliveryDefault(job, created), nil
}

func (h *HostAPIHandler) handleAutomationJobsUpdate(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationJobUpdateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}
	if !params.HasChanges() {
		return nil, invalidParamsRPCError(errors.New("automation job update must include at least one field"))
	}

	current, err := h.automationJobForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}

	if hostAPIAutomationManaged(current.Source) {
		if err := apicontract.ValidateAutomationManagedJobUpdate(params.UpdateJobRequest); err != nil {
			return nil, invalidParamsRPCError(err)
		}
		return automation.SetJobEnabled(ctx, current.ID, *params.Enabled)
	}

	next, err := apicontract.ApplyAutomationJobPatch(current, params.UpdateJobRequest)
	if err != nil {
		return nil, invalidParamsRPCError(err)
	}
	if err := next.Validate("job"); err != nil {
		return nil, invalidParamsRPCError(err)
	}

	return automation.UpdateJob(extensionJobContext(ctx), next)
}

func (h *HostAPIHandler) handleAutomationJobsDelete(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	current, err := h.automationJobForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	if hostAPIAutomationManaged(current.Source) {
		return nil, invalidParamsRPCError(errors.New("managed automation jobs cannot be deleted"))
	}
	if err := automation.DeleteJob(ctx, current.ID); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (h *HostAPIHandler) handleAutomationJobsTrigger(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationJobTriggerParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	job, err := h.automationJobForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	return automation.TriggerJobWithPayload(ctx, job.ID, params.Payload)
}

func (h *HostAPIHandler) handleAutomationJobsRuns(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationJobRunsParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	job, err := h.automationJobForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	return automation.ListRuns(ctx, automationpkg.RunQuery{
		ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		JobID:     job.ID,
		Status:    params.Status,
		Limit:     params.Limit,
	})
}

func (h *HostAPIHandler) handleAutomationTriggersGet(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	trigger, err := h.automationTriggerForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	return apicontract.TriggerPayloadFromTrigger(trigger), nil
}

func (h *HostAPIHandler) handleAutomationTriggersCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTriggerCreateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}

	trigger, err := h.triggerFromCreateParams(ctx, params)
	if err != nil {
		return nil, err
	}

	webhookSecret := apicontract.WebhookSecretWriteFromCreateRequest(params)
	created, err := automation.CreateTrigger(ctx, trigger, webhookSecret)
	if err != nil {
		return nil, err
	}
	return apicontract.TriggerPayloadFromTrigger(created), nil
}

func (h *HostAPIHandler) handleAutomationTriggersUpdate(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTriggerUpdateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}
	if !params.HasChanges() {
		return nil, invalidParamsRPCError(errors.New("automation trigger update must include at least one field"))
	}

	current, err := h.automationTriggerForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}

	if hostAPIAutomationManaged(current.Source) {
		if err := apicontract.ValidateAutomationManagedTriggerUpdate(params.UpdateTriggerRequest); err != nil {
			return nil, invalidParamsRPCError(err)
		}
		updated, err := automation.SetTriggerEnabled(ctx, current.ID, *params.Enabled)
		if err != nil {
			return nil, err
		}
		return apicontract.TriggerPayloadFromTrigger(updated), nil
	}

	next, err := apicontract.ApplyAutomationTriggerPatch(current, params.UpdateTriggerRequest)
	if err != nil {
		return nil, invalidParamsRPCError(err)
	}

	webhookSecret := apicontract.WebhookSecretWriteFromUpdateRequest(params.UpdateTriggerRequest)
	updated, err := automation.UpdateTrigger(ctx, next, webhookSecret)
	if err != nil {
		return nil, err
	}
	return apicontract.TriggerPayloadFromTrigger(updated), nil
}

func (h *HostAPIHandler) handleAutomationTriggersDelete(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	current, err := h.automationTriggerForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	if hostAPIAutomationManaged(current.Source) {
		return nil, invalidParamsRPCError(errors.New("managed automation triggers cannot be deleted"))
	}
	if err := automation.DeleteTrigger(ctx, current.ID); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (h *HostAPIHandler) handleAutomationTriggersRuns(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTriggerRunsParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, invalidParamsRPCError(errors.New("id is required"))
	}

	trigger, err := h.automationTriggerForBoundSession(ctx, automation, params.ID)
	if err != nil {
		return nil, err
	}
	return automation.ListRuns(ctx, automationpkg.RunQuery{
		ReadScope: store.ReadScope{ProfileID: trigger.ProfileID},
		TriggerID: trigger.ID,
		Status:    params.Status,
		Limit:     params.Limit,
	})
}

func (h *HostAPIHandler) handleAutomationTriggersFire(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationTriggerFireParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}

	workspaceID, err := h.resolveAutomationWorkspaceID(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}

	request := automationpkg.ExtensionTriggerRequest{
		Event:       params.Event,
		Scope:       params.Scope,
		WorkspaceID: workspaceID,
		Payload:     cloneJSONMap(params.Payload),
	}
	if err := request.Validate("trigger_fire"); err != nil {
		return nil, invalidParamsRPCError(err)
	}

	return automation.FireExtensionTrigger(ctx, request)
}

func (h *HostAPIHandler) handleAutomationRuns(ctx context.Context, raw json.RawMessage) (any, error) {
	automation, err := h.automationManager()
	if err != nil {
		return nil, err
	}

	var params hostAPIAutomationRunsParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if err := h.requireBoundAutomationRunFilter(
		ctx,
		automation,
		params.JobID,
		params.TriggerID,
	); err != nil {
		return nil, err
	}
	profileID := hostAPIProfileID(ctx)

	return automation.ListRuns(ctx, automationpkg.RunQuery{
		ReadScope: store.ReadScope{ProfileID: profileID},
		JobID:     strings.TrimSpace(params.JobID),
		TriggerID: strings.TrimSpace(params.TriggerID),
		Status:    params.Status,
		Limit:     params.Limit,
	})
}

func extensionJobContext(ctx context.Context) context.Context {
	return workspaceaccess.WithOrigin(ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorExtension})
}
