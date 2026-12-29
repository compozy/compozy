package core

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) GetAgentInstanceAway(c *gin.Context) {
	if !h.requireOperatorSurface(c, "instance away") {
		return
	}
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}

	response, err := h.AgentInstances.Away(c.Request.Context(), instance.ID)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (api *AgentInstanceAPI) Away(ctx context.Context, id string) (contract.AgentInstanceAwayResponse, error) {
	response := contract.AgentInstanceAwayResponse{Reports: []contract.AgentInstanceReportPayload{}}
	reader, ok := api.Store.(agentinstance.SeenStore)
	if !ok {
		return response, errors.New("instance seen storage unavailable")
	}
	seen, err := reader.LastSeen(ctx, id, agentinstance.LocalOperator)
	if err != nil {
		return response, err
	}
	response.LastSeenAt = seen
	checks, ok := api.Store.(agentinstance.CheckInReader)
	if !ok {
		return response, errors.New("instance check-in storage unavailable")
	}
	quiet, err := checks.CountQuietCheckIns(ctx, id, seen)
	if err != nil {
		return response, err
	}
	response.QuietCheckIns = int(quiet)
	view, err := api.proposalVisibility(ctx, id)
	if err != nil {
		return response, err
	}
	query := agentinstance.ReportQuery{InstanceID: id, Limit: 100}
	if seen != nil {
		query.AfterCreatedAt = view.after(*seen)
	}
	for {
		reports, err := api.Reports.ListReports(ctx, query)
		if err != nil {
			return response, err
		}
		for _, report := range reports {
			if api.ProjectReport != nil {
				if err := api.ProjectReport(ctx, id, &report); err != nil {
					return response, err
				}
			}
			if seen != nil && !report.CreatedAt.After(*seen) && report.Kind != agentinstance.ReportKindProposal {
				continue
			}
			var payload contract.AgentInstanceReportPayload
			if err := json.Unmarshal(report.Payload, &payload); err != nil {
				return response, err
			}
			payload.ReadAudit = readAuditPayload(payload.ReadAudit)
			payload.ID, payload.Kind, payload.State, payload.CreatedAt = report.ID, report.Kind, report.State, report.CreatedAt
			if view.apply(&payload, seen) {
				response.Reports = append(response.Reports, payload)
			}
		}
		if len(reports) < query.Limit {
			return response, nil
		}
		last := reports[len(reports)-1]
		query.AfterCreatedAt, query.AfterID = last.CreatedAt, last.ID
	}
}

// MarkAgentInstanceSeen commits acknowledgement before scheduling projection publication.
func (h *BaseHandlers) MarkAgentInstanceSeen(c *gin.Context) {
	if !projectOperator(c) {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: personOnlyErrorCode, Error: "Only the operator can mark proposals as seen.",
		})
		return
	}
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	reader, ok := h.AgentInstances.Store.(agentinstance.SeenStore)
	if !ok {
		h.respondError(c, 503, errors.New("instance seen storage unavailable"))
		return
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	if c.Request.ContentLength != 0 {
		var req contract.AgentInstanceSeenRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
		if len(req.Items) > 0 {
			repo, ok := h.AgentInstances.Store.(agentinstance.ProposalPaceStore)
			if !ok {
				h.respondError(c, http.StatusServiceUnavailable, errPaceUnavailable)
				return
			}
			if err := repo.SeeProposals(c.Request.Context(), instance.ID, req.Items); err != nil {
				h.proposalMutationError(c, err)
				return
			}
			seen, err := reader.LastSeen(c.Request.Context(), instance.ID, agentinstance.LocalOperator)
			if err != nil {
				h.instanceError(c, err)
				return
			}
			var response contract.AgentInstanceSeenResponse
			if seen != nil {
				response.LastSeenAt = *seen
			}
			c.JSON(http.StatusOK, response)
			return
		}
	}
	at, err := h.AgentInstances.MarkSeen(c.Request.Context(), instance.ID, now)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentInstanceSeenResponse{LastSeenAt: at})
}

// MarkSeen keeps operator acknowledgement separate from provider report delivery.
func (api *AgentInstanceAPI) MarkSeen(ctx context.Context, id string, now time.Time) (time.Time, error) {
	return api.markSeen(ctx, id, now, false)
}

func (api *AgentInstanceAPI) markSeen(ctx context.Context, id string, now time.Time, main bool) (time.Time, error) {
	reader, ok := api.Store.(agentinstance.SeenStore)
	if !ok {
		return time.Time{}, errors.New("instance seen storage unavailable")
	}
	instance, err := api.Store.Get(ctx, id)
	if err != nil {
		return time.Time{}, err
	}
	var at agentinstance.SeenResult
	if main {
		r, ok := api.Store.(interface {
			MarkMainSeen(context.Context, string, time.Time) (agentinstance.SeenResult, error)
		})
		if !ok {
			return time.Time{}, errors.New("instance main acknowledgement is unavailable")
		}
		at, err = r.MarkMainSeen(ctx, id, now)
	} else {
		at, err = reader.MarkSeen(ctx, id, agentinstance.LocalOperator, now)
	}
	if err != nil {
		return time.Time{}, err
	}
	if api.AfterSeen != nil {
		api.AfterSeen(ctx, instance, at.Interactions)
	}
	return at.LastSeenAt, nil
}

func (h *BaseHandlers) ListAgentInstanceCheckIns(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	filter := checkInFilterFromRequest(c)
	if err := filter.Normalize(); err != nil {
		h.respondError(c, 422, err)
		return
	}
	if occurrence := c.Query("occurrence"); occurrence != "" {
		if filter != (agentinstance.CheckInFilter{}) {
			h.respondError(c, 422, errors.New("occurrence cannot be combined with check-in filters"))
			return
		}
		reader, ok := h.AgentInstances.Store.(agentinstance.CheckInToolReader)
		if !ok {
			h.respondError(c, 503, errors.New("check-in tool storage unavailable"))
			return
		}
		row, err := reader.CheckInOccurrence(c.Request.Context(), instance.ID, occurrence)
		if err != nil {
			h.instanceError(c, err)
			return
		}
		c.JSON(
			200,
			contract.AgentInstanceCheckInsResponse{
				CheckIns: []contract.AgentInstanceCheckInPayload{checkInPayload(row)},
			},
		)
		return
	}
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			h.respondError(c, 422, errors.New("limit must be from 1 to 100"))
			return
		}
		limit = value
	}
	response, err := h.AgentInstances.CheckIns(c.Request.Context(), instance.ID, c.Query("cursor"), limit, filter)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (api *AgentInstanceAPI) CheckIns(
	ctx context.Context,
	id, cursor string,
	limit int,
	filters ...agentinstance.CheckInFilter,
) (contract.AgentInstanceCheckInsResponse, error) {
	response := contract.AgentInstanceCheckInsResponse{CheckIns: []contract.AgentInstanceCheckInPayload{}}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 {
		return response, errors.New("limit must be from 1 to 100")
	}
	reader, ok := api.Store.(agentinstance.CheckInReader)
	if !ok {
		return response, errors.New("instance check-in storage unavailable")
	}
	var rows []agentinstance.CheckIn
	var err error
	if len(filters) > 0 && filters[0] != (agentinstance.CheckInFilter{}) {
		filtered, ok := api.Store.(agentinstance.QuietCheckInReader)
		if !ok {
			return response, errors.New("filtered check-in storage unavailable")
		}
		rows, err = filtered.ListFilteredCheckIns(ctx, id, cursor, limit+1, filters[0])
	} else {
		rows, err = reader.ListCheckIns(ctx, id, cursor, limit+1)
	}
	if err != nil {
		return response, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		response.NextCursor = rows[len(rows)-1].ID
	}
	for _, row := range rows {
		response.CheckIns = append(response.CheckIns, checkInPayload(row))
	}
	return response, nil
}

func checkInPayload(row agentinstance.CheckIn) contract.AgentInstanceCheckInPayload {
	return contract.AgentInstanceCheckInPayload{
		Sources: row.Sources, QuietReason: row.QuietReason, Evidence: row.Evidence, CalledModel: row.CalledModel,
		ID:           row.ID,
		ReadAudit:    readAuditPayload(row.ReadAudit),
		OccurrenceID: row.OccurrenceID,
		ToolsStatus:  row.ToolsStatus,
		ToolCalls:    row.ToolCalls,
		Proposals:    row.Proposals,
		Result:       row.Result,
		Reason:       row.Reason,
		Detail:       row.Detail,
		CreatedAt:    row.CreatedAt,
	}
}
