package core

import (
	"context"
	"errors"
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
		Since:        c.Query("since"),
		Until:        c.Query("until"),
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
		Since:       c.Query("since"),
		Until:       c.Query("until"),
	}
	if err := filter.Normalize(); err != nil {
		h.respondError(c, 422, err)
		return
	}
	query, err := h.agentInstanceListQuery(c, scope, c.Query("workspace") == "")
	if err != nil {
		h.respondError(c, 422, err)
		return
	}
	query.Limit, query.AfterID, query.State, query.AgentName = 100, "", "", ""
	var instances []agentinstance.Instance
	for {
		page, err := h.AgentInstances.Store.List(c.Request.Context(), query)
		if err != nil {
			h.instanceError(c, err)
			return
		}
		for _, instance := range page {
			if id := c.Query("instance"); id != "" && instance.ID != id {
				continue
			}
			if err := h.AgentInstances.Authority.Authorize(
				c.Request.Context(),
				actor,
				instance,
				"reports",
			); err != nil {
				if errors.Is(err, agentinstance.ErrForbidden) {
					continue
				}
				h.instanceError(c, err)
				return
			}
			if !actor.Operator {
				if h.WorkspaceAccess == nil {
					continue
				}
				decision, err := h.WorkspaceAccess.Authorize(c.Request.Context(), workspaceaccess.Request{
					Actor:    actor,
					Target:   workspaceaccess.ScopeTarget(instance.WorkspaceID, instance.ProfileID),
					ReadOnly: true,
					Seam:     workspaceaccess.SeamTool,
				})
				if err != nil {
					h.instanceError(c, err)
					return
				}
				if !decision.Allowed {
					continue
				}
			}
			instances = append(instances, instance)
		}
		if len(page) < query.Limit {
			break
		}
		query.AfterID = page[len(page)-1].ID
	}
	result, err := h.AgentInstances.QuietCheckIns(c.Request.Context(), instances, filter)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	for index, instance := range instances {
		hours, err := h.quietAgentHours(c.Request.Context(), instance)
		if err != nil {
			h.instanceError(c, err)
			return
		}
		result.Agents[index].ActiveHours = hours
	}
	c.JSON(200, result)
}

func (api *AgentInstanceAPI) QuietCheckIns(
	ctx context.Context,
	instances []agentinstance.Instance,
	filter agentinstance.CheckInFilter,
) (contract.QuietCheckInsResponse, error) {
	result := contract.QuietCheckInsResponse{QuietCheckSummary: agentinstance.QuietCheckSummary{
		Groups: []agentinstance.QuietCheckGroup{}, SourceFailures: []agentinstance.QuietSourceFailure{},
	}, Agents: []contract.QuietCheckAgent{}}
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
