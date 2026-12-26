package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/heartbeat"
	profilepkg "github.com/compozy/compozy/internal/profile"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

func checkInFilterFromRequest(c *gin.Context) agentinstance.CheckInFilter {
	return agentinstance.CheckInFilter{
		QuietReason:  c.Query("quiet_reason"),
		RawReason:    c.Query("raw_reason"),
		Evidence:     c.Query("evidence"),
		FailedSource: c.Query("failed_source"),
		Since:        c.Query(sinceQueryKey),
		Until:        c.Query(untilQueryKey),
	}
}

func (h *BaseHandlers) ListAgentInstanceQuietCheckIns(c *gin.Context) {
	if h.AgentInstances == nil || h.AgentInstances.Store == nil {
		h.respondError(c, 503, errors.New("agent instances unavailable"))
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	scope, err := h.instanceProfileScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	filter := agentinstance.CheckInFilter{
		QuietReason: c.Query("reason"),
		Since:       c.Query(sinceQueryKey),
		Until:       c.Query(untilQueryKey),
	}
	if err := filter.Normalize(); err != nil {
		h.respondError(c, 422, err)
		return
	}
	workspaceRef := c.Query("workspace")
	workspaceID, err := h.QuietWorkspaceID(c.Request.Context(), workspaceRef)
	if err != nil {
		h.respondError(c, 422, err)
		return
	}
	query := agentinstance.ListQuery{
		ProfileID: scope.ProfileID, AllProfiles: scope.AllProfiles,
		WorkspaceID: workspaceID, AllWorkspaces: workspaceRef == "",
	}
	result, err := h.ReadQuietCheckIns(c.Request.Context(), actor, query, c.Query("instance"), filter)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(200, result)
}

// QuietWorkspaceID gives the workspace ID of the filter. The global agents and an empty reference have none.
// It reads only the registration: Resolve can write the identity and the root of the workspace, and it fails
// without the folder. The caller is not authorized yet, so the error names only the reference: the cause can
// carry a path of another workspace.
func (h *BaseHandlers) QuietWorkspaceID(ctx context.Context, ref string) (string, error) {
	if ref == "" || ref == userScopeWorkspaceRef {
		return "", nil
	}
	registered, err := h.Workspaces.Get(ctx, ref)
	if err == nil {
		return registered.ID, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
		logger := h.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.WarnContext(ctx, "api: workspace filter of quiet check-ins failed", "error", err)
	}
	return "", fmt.Errorf("workspace %q is not registered or cannot be read", ref)
}

// ReadQuietCheckIns is the one quiet read of HTTP, UDS, CLI and the native tool: the instances that the
// actor may read in the scope of the query, their groups and their current active hours.
func (h *BaseHandlers) ReadQuietCheckIns(
	ctx context.Context,
	actor workspaceaccess.ActorRef,
	query agentinstance.ListQuery,
	instanceID string,
	filter agentinstance.CheckInFilter,
) (contract.QuietCheckInsResponse, error) {
	query.Limit, query.AfterID, query.State, query.AgentName = 100, "", "", ""
	instances, err := h.quietInstances(ctx, actor, query, instanceID)
	if err != nil {
		return contract.QuietCheckInsResponse{}, err
	}
	result, err := h.AgentInstances.QuietCheckIns(ctx, instances, filter)
	if err != nil {
		return contract.QuietCheckInsResponse{}, err
	}
	// Best effort, as in Payload: without the names a link opens the remembered profile.
	owners, err := profileOwnerIdentities(ctx, h.AgentInstances.Profiles)
	if err != nil {
		owners = nil
	}
	for index, instance := range instances {
		result.Agents[index].ProfileName = owners[instance.ProfileID].Name
		hours, err := h.quietAgentHours(ctx, instance)
		if err != nil {
			return contract.QuietCheckInsResponse{}, err
		}
		result.Agents[index].ActiveHours = hours
	}
	return result, nil
}

// quietInstances pages through the scope and keeps the instances whose reports the actor may read.
func (h *BaseHandlers) quietInstances(
	ctx context.Context,
	actor workspaceaccess.ActorRef,
	query agentinstance.ListQuery,
	id string,
) ([]agentinstance.Instance, error) {
	var instances []agentinstance.Instance
	for {
		page, err := h.AgentInstances.Store.List(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, instance := range page {
			if id != "" && instance.ID != id {
				continue
			}
			allowed, err := h.mayReadQuietCheckIns(ctx, actor, instance)
			if err != nil {
				return nil, err
			}
			if allowed {
				instances = append(instances, instance)
			}
		}
		if len(page) < query.Limit {
			return instances, nil
		}
		query.AfterID = page[len(page)-1].ID
	}
}

func (h *BaseHandlers) mayReadQuietCheckIns(
	ctx context.Context,
	actor workspaceaccess.ActorRef,
	instance agentinstance.Instance,
) (bool, error) {
	if err := h.AgentInstances.Authority.Authorize(ctx, actor, instance, "reports"); err != nil {
		if errors.Is(err, agentinstance.ErrForbidden) {
			return false, nil
		}
		return false, err
	}
	if actor.Operator {
		return true, nil
	}
	if h.WorkspaceAccess == nil {
		return false, nil
	}
	decision, err := h.WorkspaceAccess.Authorize(ctx, workspaceaccess.Request{
		Actor:    actor,
		Target:   workspaceaccess.ScopeTarget(instance.WorkspaceID, instance.ProfileID),
		ReadOnly: true,
		Seam:     workspaceaccess.SeamTool,
	})
	if err != nil {
		return false, err
	}
	return decision.Allowed, nil
}

func (api *AgentInstanceAPI) QuietCheckIns(
	ctx context.Context,
	instances []agentinstance.Instance,
	filter agentinstance.CheckInFilter,
) (contract.QuietCheckInsResponse, error) {
	result := contract.QuietCheckInsResponse{
		Groups:         []agentinstance.QuietCheckGroup{},
		SourceFailures: []agentinstance.QuietSourceFailure{},
		Agents:         []contract.QuietCheckAgent{},
	}
	reader, ok := api.Store.(agentinstance.QuietCheckInReader)
	if !ok {
		return result, errors.New("quiet check-in storage unavailable")
	}
	if err := filter.Normalize(); err != nil {
		return result, err
	}
	for _, instance := range instances {
		summary, err := reader.QuietCheckIns(ctx, instance.ID, filter)
		if err != nil {
			return result, err
		}
		for index := range summary.Groups {
			summary.Groups[index].AgentName = instance.AgentName
		}
		for index := range summary.SourceFailures {
			summary.SourceFailures[index].AgentName = instance.AgentName
		}
		result.Groups = append(result.Groups, summary.Groups...)
		result.SourceFailures = append(result.SourceFailures, summary.SourceFailures...)
		result.RecordedTotal += summary.RecordedTotal
		result.CalledModelTotal += summary.CalledModelTotal
		result.UnknownTotal += summary.UnknownTotal
		if summary.HistoryFrom != "" && (result.HistoryFrom == "" || summary.HistoryFrom < result.HistoryFrom) {
			result.HistoryFrom = summary.HistoryFrom
		}
		result.Agents = append(
			result.Agents,
			contract.QuietCheckAgent{
				AgentInstanceID: instance.ID,
				AgentName:       instance.AgentName,
				WorkspaceID:     instance.WorkspaceID,
				State:           instance.State,
				ChecksEnabled:   instance.ChecksEnabled,
			},
		)
	}
	return result, nil
}

func (h *BaseHandlers) quietAgentHours(
	ctx context.Context,
	instance agentinstance.Instance,
) ([]heartbeat.TimeWindow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h.HeartbeatStatus == nil {
		return nil, nil
	}
	workspace := instance.WorkspaceID
	if workspace == "" {
		workspace = "@user"
	}
	owners, err := profileOwnerIdentities(ctx, h.AgentInstances.Profiles)
	if err != nil {
		return nil, err
	}
	owner, ok := owners[instance.ProfileID]
	if !ok {
		return nil, nil
	}
	target, err := h.resolveAuthoredAgentTargetForProfile(
		ctx,
		workspace,
		instance.AgentName,
		profilepkg.ReadScope{ProfileID: instance.ProfileID},
		owner.Name,
	)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if errors.Is(err, workspacepkg.ErrWorkspaceNotFound) || workspacepkg.IsRootUnavailable(err) {
			return nil, nil
		}
		return nil, err
	}
	result, err := h.HeartbeatStatus.Inspect(ctx, heartbeat.InspectRequest{Target: target.heartbeatAuthoringTarget()})
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	if errors.Is(err, heartbeat.ErrAuthoringAgentNotFound) || errors.Is(err, heartbeat.ErrAuthoringNoPolicy) ||
		errors.Is(
			err,
			heartbeat.ErrAuthoringPathRejected,
		) || errors.Is(err, heartbeat.ErrInvalid) || errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return result.Policy.Preferences.ActiveHours, nil
}
