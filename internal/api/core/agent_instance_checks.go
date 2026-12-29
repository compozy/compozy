package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/gin-gonic/gin"
)

type AgentInstanceChecker interface {
	CheckWithOptions(context.Context, heartbeat.CheckRequest) (heartbeat.CheckResult, error)
}

func (h *BaseHandlers) CheckAgentInstance(c *gin.Context) {
	var request contract.AgentInstanceCheckRequest
	if err := decodeRequiredReadBody(c, &request); err != nil {
		h.respondError(c, 422, err)
		return
	}
	options, err := request.Options()
	if err != nil {
		h.respondError(c, http.StatusUnprocessableEntity, err)
		return
	}
	verb := "check"
	if options.Mode != heartbeat.CheckModeRun {
		verb = "check_dry_run"
	}
	instance, ok := h.instanceTarget(c, verb)
	if !ok {
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	if options.Mode == heartbeat.CheckModeRun && !actor.Operator &&
		!agentinstance.ControlsInReach(actor, instance.WorkspaceID, instance.ProfileID) {
		h.instanceError(c, agentinstance.ErrForbidden)
		return
	}
	if h.AgentInstances.Checks == nil {
		h.respondError(c, 503, errors.New("instance checks unavailable"))
		return
	}
	options.InstanceID, options.CallerIsOp = instance.ID, actor.Operator
	result, err := h.AgentInstances.Checks.CheckWithOptions(c.Request.Context(), options)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	response := AgentInstanceCheckResponse(result)
	status := http.StatusOK
	if result.OccurrenceID != "" {
		status = http.StatusAccepted
	}
	c.JSON(status, response)
}

type AgentInstanceCheckSettings interface {
	SetChecks(context.Context, string, bool) (agentinstance.Instance, error)
}

func (h *BaseHandlers) UpdateAgentInstance(c *gin.Context) {
	var request agentInstanceUpdateBody
	if err := decodeAuthoredJSONBody(c, &request, false); err != nil {
		h.respondError(c, 422, err)
		return
	}
	if setFields(
		request.ChecksEnabled != nil,
		request.DailyBudget != nil,
		request.MonthlyBudget != nil,
		request.SkillAutoApprove != nil,
		request.FollowUpsEnabled != nil,
		request.AutoMemoryEnabled != nil,
	) != 1 {
		h.respondError(
			c,
			422,
			responseMessageError("Specify exactly one instance setting."),
		)
		return
	}
	if request.FollowUpsEnabled != nil || request.AutoMemoryEnabled != nil {
		h.updateInstanceAutomation(c, request)
		return
	}
	if request.MonthlyBudget != nil {
		h.updateAgentInstanceMonthlyBudget(c, *request.MonthlyBudget)
		return
	}
	if request.DailyBudget != nil {
		h.updateAgentInstanceDailyBudget(c.Request.Context(), c, *request.DailyBudget)
		return
	}
	if request.SkillAutoApprove != nil {
		h.updateAgentInstanceSkillAutoApprove(c.Request.Context(), c, *request.SkillAutoApprove)
		return
	}
	verb := "checks_off"
	if *request.ChecksEnabled {
		verb = "checks_on"
	}
	instance, ok := h.instanceTarget(c, verb)
	if !ok {
		return
	}
	if h.AgentInstances.CheckSettings == nil {
		h.respondError(c, 503, errors.New("instance check settings unavailable"))
		return
	}
	updated, err := h.AgentInstances.CheckSettings.SetChecks(c.Request.Context(), instance.ID, *request.ChecksEnabled)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	payload, err := h.AgentInstances.Payload(c.Request.Context(), updated)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentInstanceResponse{Instance: payload})
}

type AgentInstanceOccurrenceReader interface {
	Occurrence(context.Context, string, string) (agentinstance.Occurrence, error)
}

func (h *BaseHandlers) GetAgentInstanceOccurrence(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "occurrence")
	if !ok {
		return
	}
	reader, ok := h.AgentInstances.Store.(AgentInstanceOccurrenceReader)
	if !ok {
		h.respondError(c, 503, errors.New("instance occurrences unavailable"))
		return
	}
	result, err := reader.Occurrence(c.Request.Context(), instance.ID, c.Param("occurrence"))
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, AgentInstanceOccurrenceResponse(result))
}

func AgentInstanceOccurrenceResponse(result agentinstance.Occurrence) contract.AgentInstanceOccurrenceResponse {
	if result.PreviewProposals == nil {
		result.PreviewProposals = []agentinstance.PreviewProposal{}
	}
	if result.ToolCalls == nil {
		result.ToolCalls = []agentinstance.CheckInToolCall{}
	}
	return contract.AgentInstanceOccurrenceResponse{
		ReadAudit:        readAuditPayload(result.ReadAudit),
		Preview:          result.Preview,
		PreviewProposals: result.PreviewProposals,
		PreviewSummary:   result.PreviewSummary,
		ToolCalls:        result.ToolCalls,
		State:            result.State,
		Result:           result.Result,
		Reason:           result.Reason,
		ReportID:         result.ReportID,
	}
}

// The public API uses empty arrays even for older reports without a read audit.
func readAuditPayload(a agentinstance.ReadAudit) agentinstance.ReadAudit {
	if a.ReadEvidence == nil {
		a.ReadEvidence = []agentinstance.ReadEvidence{}
	}
	if a.UnsatisfiedReads == nil {
		a.UnsatisfiedReads = []model.UnsatisfiedRead{}
	}
	return a
}

// AgentInstanceCheckResponse projects the public check result for every transport.
func AgentInstanceCheckResponse(result heartbeat.CheckResult) contract.AgentInstanceCheckResponse {
	response := contract.AgentInstanceCheckResponse{
		State: result.State, Preview: result.Preview, Sources: result.Sources, Cases: result.Cases,
		Gate:         result.Gate,
		OccurrenceID: result.OccurrenceID,
		Digest:       []contract.AgentInstanceCheckDigest{},
	}
	if result.Digest != nil {
		response.Digest = make([]contract.AgentInstanceCheckDigest, 0, len(result.Digest.Items))
		for _, item := range result.Digest.Items {
			response.Digest = append(
				response.Digest,
				contract.AgentInstanceCheckDigest{
					Key:     item.Key,
					Summary: agentDigestItemSummary(item),
					Source:  agentDigestItemSource(item),
				},
			)
		}
	}
	return response
}

func agentCheckDigestSummary(key string) string {
	family, rest, _ := strings.Cut(key, ":")
	label := map[string]string{
		"task": "Blocked task", "run": "Queued run", "health": "Session health",
		queryFilterIdleValue: "Idle session", "auto": "Failed automation", "monitor": "Fired monitor",
	}[family]
	return diagnostics.RedactAndBound(label+" "+strings.ReplaceAll(rest, ":", " · "), 200)
}

func agentDigestItemSummary(item heartbeat.DigestItem) string {
	if strings.HasPrefix(item.Key, "source:") {
		return item.Summary
	}
	return agentCheckDigestSummary(item.Key)
}
func agentDigestItemSource(item heartbeat.DigestItem) *contract.AgentInstanceProposalSource {
	if item.Source == nil {
		return nil
	}
	s := item.Source
	return &contract.AgentInstanceProposalSource{
		Kind:       s.Kind,
		SourceID:   s.SourceID,
		SourceRef:  s.SourceRef,
		ItemKey:    s.ItemKey,
		URL:        s.URL,
		EventID:    s.EventID,
		TriggerID:  s.TriggerID,
		RunID:      s.RunID,
		ReceivedAt: s.ReceivedAt,
	}
}
