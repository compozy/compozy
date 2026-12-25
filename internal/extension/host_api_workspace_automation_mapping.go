package extensionpkg

import (
	"context"

	"errors"
	"fmt"

	"strings"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"

	"github.com/compozy/compozy/internal/session"
)

func (h *HostAPIHandler) requireHostAPISessionWorkspace(
	ctx context.Context,
	workspaceRef string,
	sessionID string,
) (*session.Info, error) {
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	workspaceID, err := h.resolveRequiredWorkspaceID(ctx, workspaceRef)
	if err != nil {
		return nil, err
	}
	info, err := h.sessions.Status(ctx, id)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			return nil, notFoundRPCError("session", id, err)
		}
		return nil, err
	}
	if info == nil || info.Type == session.SessionTypeTriage || strings.TrimSpace(info.WorkspaceID) != workspaceID {
		return nil, notFoundRPCError(
			"session",
			id,
			fmt.Errorf("%w: session=%q workspace_id=%q", session.ErrSessionNotFound, id, workspaceID),
		)
	}
	return info, nil
}

func (h *HostAPIHandler) automationManager() (HostAPIAutomationManager, error) {
	if h == nil {
		return nil, errors.New("extension: host api handler is required")
	}
	if h.automation != nil {
		return h.automation, nil
	}
	if h.automationGetter != nil {
		if automation := h.automationGetter(); automation != nil {
			return automation, nil
		}
	}
	return nil, errors.New("extension: automation manager is not configured")
}

func (h *HostAPIHandler) resolveAutomationWorkspaceID(ctx context.Context, rawWorkspace string) (string, error) {
	trimmed := strings.TrimSpace(rawWorkspace)
	if trimmed == "" {
		return "", nil
	}
	if h.workspaces == nil {
		return trimmed, nil
	}
	resolved, err := h.workspaces.Resolve(ctx, trimmed)
	if err != nil {
		return "", err
	}
	return hostAPIResolvedWorkspaceRegistrationID(&resolved)
}

func (h *HostAPIHandler) jobFromCreateParams(
	ctx context.Context,
	req hostAPIAutomationJobCreateParams,
) (automationpkg.Job, error) {
	workspaceID, err := h.resolveAutomationWorkspaceID(ctx, req.WorkspaceID)
	if err != nil {
		return automationpkg.Job{}, err
	}
	job := apicontract.AutomationJobFromCreateRequest(req)
	job.ProfileID = hostAPIProfileID(ctx)
	job.TargetInstanceScope = hostAPIAutomationInstanceScope(job.TargetInstanceScope, job.WorkspaceID, workspaceID)
	job.WorkspaceID = workspaceID
	return job, nil
}

func (h *HostAPIHandler) triggerFromCreateParams(
	ctx context.Context,
	req hostAPIAutomationTriggerCreateParams,
) (automationpkg.Trigger, error) {
	workspaceID, err := h.resolveAutomationWorkspaceID(ctx, req.WorkspaceID)
	if err != nil {
		return automationpkg.Trigger{}, err
	}
	trigger := apicontract.AutomationTriggerFromCreateRequest(req)
	trigger.ProfileID = hostAPIProfileID(ctx)
	trigger.TargetInstanceScope = hostAPIAutomationInstanceScope(
		trigger.TargetInstanceScope,
		trigger.WorkspaceID,
		workspaceID,
	)
	trigger.WorkspaceID = workspaceID
	return trigger, nil
}

// hostAPIAutomationInstanceScope resolves an instance scope that repeats the workspace reference of the
// definition. Every other value reaches the validation unchanged.
func hostAPIAutomationInstanceScope(scope string, workspaceRef string, workspaceID string) string {
	if scope != "" && scope == workspaceRef {
		return workspaceID
	}
	return scope
}

// hostAPIAutomationManaged reports a definition that config.toml or an extension package owns. A client
// can only turn it on or off.
func hostAPIAutomationManaged(source automationpkg.JobSource) bool {
	return source == automationpkg.JobSourceConfig || source == automationpkg.JobSourcePackage
}
