package core

import (
	"errors"

	"net/http"

	"strings"

	"github.com/compozy/compozy/internal/api/contract"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/heartbeat"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/soul"

	"github.com/gin-gonic/gin"
)

// GetSessionHealth returns metadata-only session health and wake eligibility.
func (h *BaseHandlers) GetSessionHealth(c *gin.Context) {
	health, _, _, ok := h.sessionHealthPayloadForRoute(c)
	if !ok {
		return
	}
	h.respondAuthoredJSON(c, http.StatusOK, contract.SessionHealthResponse{Health: health})
}

// GetSessionStatus returns compact session health with wake state when available.
func (h *BaseHandlers) GetSessionStatus(c *gin.Context) {
	health, badge, info, ok := h.sessionHealthPayloadForRoute(c)
	if !ok {
		return
	}
	response := contract.SessionStatusResponse{
		Diagnostics:         MissingWorkspaceDiagnostics(c.GetString("workspace_root_missing")),
		LifecycleState:      health.LifecycleState,
		Verified:            health.Verified,
		Escalated:           health.Escalated,
		Attention:           health.Attention,
		SessionID:           health.SessionID,
		WorkspaceID:         health.WorkspaceID,
		AgentName:           health.AgentName,
		State:               health.State,
		Badge:               badge,
		Health:              health.Health,
		ActivePrompt:        health.ActivePrompt,
		Attachable:          health.Attachable,
		EligibleForWake:     health.EligibleForWake,
		IneligibilityReason: health.IneligibilityReason,
		PendingInteractions: make([]contract.PendingInteractionPayload, 0),
		UpdatedAt:           health.UpdatedAt,
	}
	if info != nil {
		response.Restart = info.Restart.WithoutPath()
		response.Lineage = contract.SessionLineagePayloadWithSpawnDefault(
			info.Lineage, h.Config.Session.Spawn.MaxChildren,
		)
		response.Derivation = sessionDerivationPayload(info)
		if response.Derivation != nil {
			// The words of a person can match the guard. addSessionRecordStatus returns them.
			response.Derivation.FirstMessage = nil
		}
	}
	queue, err := h.Sessions.InputQueueSummary(c.Request.Context(), health.SessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	response.Queue = &contract.SessionQueueSummaryPayload{Entries: queue.PendingInputs, Cap: queue.Cap}
	response.ReplyWatches, err = sessionReplyWatchPayloads(c.Request.Context(), h.Sessions, info.WorkspaceID, info.ID)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	if manager, available := h.Sessions.(SessionAttentionManager); available {
		interactions, err := manager.PendingInteractions(c.Request.Context(), health.SessionID, nil)
		if err != nil {
			h.respondError(c, http.StatusInternalServerError, err)
			return
		}
		response.PendingInteractions = VisibleInteractionPayloads(c.Request.Context(), interactions)
	}
	if h.HeartbeatStatus != nil && len(response.Diagnostics) == 0 {
		status, err := h.availableHeartbeatStatusForHealth(c.Request.Context(), health, info, false)
		if err != nil {
			h.respondError(c, StatusForHeartbeatError(err), err)
			return
		}
		if status != nil {
			response.WakeState = status.WakeState
		}
	}
	if err := contract.ValidateAuthoredContextRedacted(response); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	addSessionRecordStatus(&response, info)
	c.JSON(http.StatusOK, response)
}

// addSessionRecordStatus copies the fields that explain the state of a session from its record. The caller
// adds them after the authored-context guard: a diagnostic such as "env: node: No such file or directory"
// matches the guard, and a refused answer would hide the failure that the reader asks for.
func addSessionRecordStatus(response *contract.SessionStatusResponse, info *session.Info) {
	// The status answer has no spawn budget, so the limit does not matter here.
	record := SessionPayloadFromInfo(info, 0)
	response.StopReason = record.StopReason
	response.StopDetail = diagnostics.RedactAndBound(record.StopDetail, maxDiagnosticPayloadBytes)
	response.Failure = record.Failure
	response.Runtime = &record.Runtime
	response.Supervision = record.Supervision
	response.ComputerMove = record.ComputerMove
	response.Derivation = record.Derivation
	response.CreatedAt = &record.CreatedAt
}

// InspectSession returns detailed health, wake audit, and policy correlation metadata.
func (h *BaseHandlers) InspectSession(c *gin.Context) {
	includeEvents, err := parseBoolQuery(c, "include_recent_wake_events")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	health, _, info, ok := h.sessionHealthPayloadForRoute(c)
	if !ok {
		return
	}
	response := contract.SessionInspectResponse{
		SessionID: health.SessionID,
		Health:    health,
	}
	if diagnostics := MissingWorkspaceDiagnostics(c.GetString("workspace_root_missing")); len(diagnostics) > 0 {
		for _, diagnostic := range diagnostics {
			response.Diagnostics = append(response.Diagnostics, contract.AuthoredContextDiagnosticPayload{
				Code: diagnostic.Code, Severity: contract.AuthoredDiagnosticWarning,
				Message: diagnostic.Message,
			})
		}
	}
	if h.HeartbeatStatus != nil && len(response.Diagnostics) == 0 {
		status, statusErr := h.availableHeartbeatStatusForHealth(c.Request.Context(), health, info, true)
		if statusErr != nil {
			h.respondError(c, StatusForHeartbeatError(statusErr), statusErr)
			return
		}
		if status != nil {
			response.WakeState = status.WakeState
			response.PolicyDigest = status.Digest
			response.ConfigDigest = status.ConfigDigest
			response.Diagnostics = status.Diagnostics
		}
	}
	if includeEvents {
		// Wake history is durable metadata owned by the authorized session.
		target := authoredAgentTarget{
			profileID: info.ProfileID, sessionWorkspaceID: info.WorkspaceID, agentName: info.AgentName,
		}
		events, eventsErr := h.heartbeatWakeEvents(c.Request.Context(), target, health.SessionID)
		if eventsErr != nil {
			h.respondError(c, StatusForHeartbeatError(eventsErr), eventsErr)
			return
		}
		response.WakeEvents = events
	}
	h.respondAuthoredJSON(c, http.StatusOK, response)
}

func (h *BaseHandlers) inspectSoulTarget(c *gin.Context, target authoredAgentTarget) {
	if target.packageOwned {
		resolved, err := target.resolvePackageOwnedSoul(c.Request.Context(), nil)
		h.respondSoulPayload(c, target.agentName, &resolved, target.soulConfigProvenance(), err)
		return
	}
	if h.SoulAuthoring == nil {
		h.respondError(c, StatusForSoulError(errSoulAuthoringUnavailable), errSoulAuthoringUnavailable)
		return
	}
	result, err := h.SoulAuthoring.Validate(c.Request.Context(), soul.ValidateRequest{
		Target: target.soulAuthoringTarget(),
	})
	h.respondSoulPayload(c, target.agentName, &result.Soul, target.soulConfigProvenance(), err)
}

func (h *BaseHandlers) validateSoulTarget(c *gin.Context, target authoredAgentTarget, body string) {
	if target.packageOwned {
		var bodyPtr *string
		if strings.TrimSpace(body) != "" {
			bodyPtr = &body
		}
		resolved, err := target.resolvePackageOwnedSoul(c.Request.Context(), bodyPtr)
		h.respondSoulPayload(c, target.agentName, &resolved, target.soulConfigProvenance(), err)
		return
	}
	if h.SoulAuthoring == nil {
		h.respondError(c, StatusForSoulError(errSoulAuthoringUnavailable), errSoulAuthoringUnavailable)
		return
	}
	var bodyPtr *string
	if strings.TrimSpace(body) != "" {
		bodyPtr = &body
	}
	result, err := h.SoulAuthoring.Validate(c.Request.Context(), soul.ValidateRequest{
		Target: target.soulAuthoringTarget(),
		Body:   bodyPtr,
	})
	h.respondSoulPayload(c, target.agentName, &result.Soul, target.soulConfigProvenance(), err)
}

func (h *BaseHandlers) inspectHeartbeatTarget(c *gin.Context, target authoredAgentTarget) {
	if target.packageOwned && h.HeartbeatStatus == nil {
		policy, err := target.resolvePackageOwnedHeartbeat(c.Request.Context(), nil)
		h.respondHeartbeatPolicy(c, target, target.agentName, &policy, "", err)
		return
	}
	if h.HeartbeatStatus == nil {
		h.respondError(c, StatusForHeartbeatError(errHeartbeatStatusMissing), errHeartbeatStatusMissing)
		return
	}
	result, err := h.HeartbeatStatus.Inspect(c.Request.Context(), heartbeat.InspectRequest{
		Target: target.heartbeatAuthoringTarget(),
	})
	if err != nil {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	snapshotID := ""
	if result.Snapshot != nil {
		snapshotID = result.Snapshot.ID
	}
	h.respondHeartbeatPolicy(c, target, result.AgentName, &result.Policy, snapshotID, nil)
}

func (h *BaseHandlers) respondSoulPayload(
	c *gin.Context,
	agentName string,
	resolved *soul.ResolvedSoul,
	provenance soul.ConfigProvenance,
	err error,
) {
	if err != nil && !errors.Is(err, soul.ErrInvalid) {
		h.respondError(c, StatusForSoulError(err), err)
		return
	}
	payload := contract.AgentSoulPayloadFromResolved(agentName, resolved, "", provenance)
	status := http.StatusOK
	if err != nil || resolved == nil || !resolved.Valid {
		status = http.StatusUnprocessableEntity
	}
	h.respondAuthoredJSON(c, status, payload)
}

func (h *BaseHandlers) respondSoulMutation(
	c *gin.Context,
	target authoredAgentTarget,
	result *soul.MutationResult,
	err error,
) {
	if err != nil {
		if errors.Is(err, soul.ErrInvalid) {
			if result != nil {
				h.respondSoulPayload(c, target.agentName, &result.Soul, target.soulConfigProvenance(), err)
				return
			}
		}
		h.respondError(c, StatusForSoulError(err), err)
		return
	}
	response, err := soulMutationResponse(target, result)
	if err != nil {
		h.respondError(c, StatusForSoulError(err), err)
		return
	}
	h.respondAuthoredJSON(c, http.StatusOK, response)
}

func (h *BaseHandlers) respondHeartbeatPolicy(
	c *gin.Context,
	target authoredAgentTarget,
	agentName string,
	policy *heartbeat.ResolvedPolicy,
	snapshotID string,
	err error,
) {
	if err != nil && !errors.Is(err, heartbeat.ErrInvalid) {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	payload, convertErr := contract.HeartbeatPolicyPayloadFromResolved(agentName, policy, snapshotID)
	if convertErr != nil {
		h.respondError(c, StatusForHeartbeatError(convertErr), convertErr)
		return
	}
	status := http.StatusOK
	if err != nil || policy == nil || !policy.Valid {
		status = http.StatusUnprocessableEntity
	}
	if policy != nil && policy.Valid {
		// The caller's resolved target: validate and write name their workspace in the body.
		authority, authorityErr := h.authorityPayload(c.Request.Context(), target, policy)
		if authorityErr != nil {
			h.respondError(c, 503, authorityErr)
			return
		}
		payload.Authority = authority
		payload.Diagnostics = append(
			payload.Diagnostics,
			h.heartbeatSelectorWarnings(c, target, policy.Frontmatter.CheckIns)...)
	}
	h.respondAuthoredJSON(c, status, payload)
}

func (h *BaseHandlers) respondHeartbeatMutation(
	c *gin.Context,
	target authoredAgentTarget,
	result *heartbeat.MutationResult,
	err error,
) {
	if err != nil {
		if errors.Is(err, heartbeat.ErrInvalid) {
			if result != nil {
				h.respondHeartbeatPolicy(c, target, target.agentName, &result.Policy, "", err)
				return
			}
		}
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	response, err := heartbeatMutationResponse(result)
	if err != nil {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	authority, authorityErr := h.authorityPayload(c.Request.Context(), target, &result.Policy)
	if authorityErr != nil {
		h.respondError(c, 503, authorityErr)
		return
	}
	response.Heartbeat.Authority = authority
	h.respondAuthoredJSON(c, http.StatusOK, response)
}

func (h *BaseHandlers) respondAuthoredJSON(c *gin.Context, status int, payload any) {
	if err := contract.ValidateAuthoredContextRedacted(payload); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(status, payload)
}
