package spec

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

func agentInstanceOperations() []OperationSpec {
	operations := append(agentInstanceCheckOperations(), agentInstanceCatalogOperations()...)
	operations = append(operations, agentMoveOperations()...)
	operations = append(operations, agentInstanceProposalOperations()...)
	operations = append(operations, suspiciousContentOperations()...)
	operations = append(operations, agentInstanceDecisionOperations()...)
	operations = append(operations, externalOperationRoutes()...)
	operations = append(operations, agentInstanceFollowUpOperations()...)
	operations = append(operations, OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/agent-instances/{id}/goals",
		OperationID: "listAgentInstanceGoals",
		Summary:     "List Goals from the main chat of an always-on agent",
		Parameters: []ParameterSpec{
			pathParam("id", "Instance ID"),
			intQueryParam("limit", "Page size from 1 to 100. The default is 50."),
			intQueryParam("offset", "Number of Goals to skip. The default is 0."),
		},
		Responses: []ResponseSpec{ok(contract.AgentInstanceGoalsResponse{})},
	}, OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/agent-instances/{id}/proposal-kinds",
		OperationID: "listAgentInstanceProposalKinds",
		Summary:     "List pick rates and active holds for each proposal kind",
		Parameters: []ParameterSpec{
			pathParam("id", "Instance ID"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Proposal kinds", Body: contract.AgentInstanceProposalKindsResponse{}},
		},
	}, OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/agent-instances/{id}/proposal-kinds/{kind}/release",
		OperationID: "releaseAgentInstanceProposalKind",
		Summary:     "End the hold on a proposal kind",
		Parameters: []ParameterSpec{
			pathParam("id", "Instance ID"),
			pathParam("kind", "Proposal kind"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Proposal kinds", Body: contract.AgentInstanceProposalKindsResponse{}},
		},
	}, OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/agent-instances/monthly-budget/resume",
		OperationID: "resumeGlobalMonthlyBudget",
		Summary:     "Resume autonomous work after the global monthly limit for this profile",
		Responses: []ResponseSpec{
			{Status: 200, Description: "Global monthly budget", Body: contract.GlobalMonthlyBudgetResponse{}},
		},
	}, agentDeliveriesOperation())
	operations = append(operations, agentInstanceDetailOperations()...)
	operations = append(operations, agentInstanceQuietOperation())
	operations = append(operations, agentSkillReviewOperations()...)
	operations = append(operations, agentSkillInstallConflictOperations()...)
	for i := range operations {
		operations[i].AppAccess = AppAccessDenied
		operations[i].Tags = []string{specAgentsKey}
		operations[i].Transports = []Transport{TransportHTTP, TransportUDS}
		operations[i].Parameters = agentInstanceProfileParameters(operations[i])
		operations[i].Responses = append(operations[i].Responses, ResponseSpec{
			Status:      400,
			Description: authoredContextInvalidProfileSelectionDescription,
			Body:        contract.ProfileErrorPayload{},
		})
		for _, status := range []int{403, 404, 409, 422, 429, 500, 503} {
			description := agentInstanceErrorDescription(operations[i].OperationID, status)
			operations[i].Responses = append(
				operations[i].Responses,
				ResponseSpec{Status: status, Description: description, Body: contract.ErrorPayload{}},
			)
		}
	}
	return operations
}

func agentInstanceErrorDescription(operationID string, status int) string {
	description := "Request failed"
	if operationID == "releaseAgentInstanceSuspiciousContent" {
		switch status {
		case 403:
			description = "Only the operator can decide (person_only)."
		case 404:
			description = "The instance or item does not exist (suspicious_content_not_found)."
		case 409:
			description = "The item is no longer on hold (suspicious_content_conflict)."
		case 422:
			description = "Specify release or dismiss (invalid_content_decision)."
		}
	}
	if operationID == "unarchiveAgentInstance" && status == 409 {
		description = "Another live instance occupies the same profile, agent and workspace " +
			"(agent_instance_conflict), or activation is blocked."
	}
	return description
}

// agentInstanceProfileParameters offers the owner-labeled aggregate on instance reads.
// Writes, agent activity, and skill reviews belong to one profile and offer the selector only.
func agentInstanceProfileParameters(operation OperationSpec) []ParameterSpec {
	if operation.Method == httpMethodGet && strings.HasPrefix(operation.Path, "/api/agent-instances") {
		return withProfileScope(operation.Parameters...)
	}
	return withProfileSelector(operation.Parameters...)
}

func agentInstanceCheckOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/agent-instances/{id}/occurrences/{occurrence}",
			OperationID: "getAgentInstanceOccurrence",
			Summary:     "Read an instance check occurrence",
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID"), pathParam("occurrence", "Occurrence ID")},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Occurrence", Body: contract.AgentInstanceOccurrenceResponse{}},
			},
		},
		{
			Method:      httpMethodPatch,
			Path:        "/api/agent-instances/{id}",
			OperationID: "updateAgentInstance",
			Summary:     "Update instance checks, budgets, follow-ups, automatic memory or skill approval",
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID")},
			RequestBody: contract.AgentInstanceUpdateRequest{},
			Responses:   []ResponseSpec{{Status: 200, Description: "Updated", Body: contract.AgentInstanceResponse{}}},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/agent-instances/{id}/check",
			OperationID: "checkAgentInstance",
			Summary:     "Run a check, inspect gates or preview read-only tools",
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID")},
			RequestBody: contract.AgentInstanceCheckRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Gate or dry-run result", Body: contract.AgentInstanceCheckResponse{}},
				{Status: 202, Description: "Check or preview admitted", Body: contract.AgentInstanceCheckResponse{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/agents/activity",
			OperationID: "batchAgentActivity",
			Summary:     "Read activity for up to 100 agent and workspace selections in request order",
			RequestBody: contract.AgentActivityBatchRequest{},
			Responses: []ResponseSpec{
				{
					Status:      200,
					Description: "Scoped activities in request order",
					Body:        contract.AgentActivityBatchResponse{},
				},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/agents/{name}/activity",
			OperationID: "getAgentActivity",
			Summary:     "Read agent activity across authorized workspaces",
			Parameters: []ParameterSpec{
				pathParam("name", "Agent name"),
				intQueryParam("days", "Number of days, from 1 to 365; defaults to 30"),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Scoped activity", Body: contract.AgentActivityResponse{}},
			},
		},
	}
}

func agentInstanceCatalogOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodPost,
			Path:        "/api/agent-instances",
			OperationID: "createAgentInstance",
			Summary:     "Create an always-on agent instance",
			RequestBody: contract.AgentInstanceCreateRequest{},
			Responses: []ResponseSpec{
				{Status: 201, Description: specCreatedDescription, Body: contract.AgentInstanceResponse{}},
				{Status: 200, Description: "Existing instance", Body: contract.AgentInstanceResponse{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/agent-instances",
			OperationID: "listAgentInstances",
			Summary:     "List agent instances",
			Parameters: []ParameterSpec{
				queryParam("workspace", "Workspace reference", false),
				queryParam("all_workspaces", "Include all workspaces", false),
				queryParam("peers", "Read reachable peers without private instance details", false),
				queryParam(authoredContextAgentKey, "Agent name", false),
				queryParam("state", "Instance state. Use archived for archived instances only.", false),
				queryParam("cursor", "Pagination cursor", false),
				queryParam("limit", "Page size", false),
			},
			Responses: []ResponseSpec{
				{
					Status:      200,
					Body:        contract.AgentInstanceListResponse{},
					Description: "Instance list or reachable peers. An authorization-filtered empty peer list may include peers_note.",
				},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/agent-instances/adopt",
			OperationID: "adoptAgentInstance",
			Summary:     "Adopt a root session as an instance",
			RequestBody: contract.AgentInstanceAdoptRequest{},
			Responses: []ResponseSpec{
				{Status: 201, Description: specCreatedDescription, Body: contract.AgentInstanceResponse{}},
			},
		},
	}
}

func agentInstanceProposalOperations() []OperationSpec {
	var operations []OperationSpec
	for _, proposal := range []struct {
		verb, summary     string
		request, response any
	}{
		{"pick", "Pick an instance proposal", contract.AgentInstancePickRequest{}, contract.AgentInstancePickResponse{}},
		{
			specDismissKey, "Dismiss an instance proposal",
			contract.AgentInstancePickRequest{}, contract.AgentInstanceDispositionResponse{},
		},
		{
			"snooze", "Snooze an instance proposal until a future RFC3339 time within 90 days",
			contract.AgentInstanceSnoozeRequest{}, contract.AgentInstanceDispositionResponse{},
		},
		{
			"unsnooze", "Clear an instance proposal snooze",
			contract.AgentInstancePickRequest{}, contract.AgentInstanceUnsnoozeResponse{},
		},
	} {
		operations = append(operations, OperationSpec{
			Method: httpMethodPost, Path: "/api/agent-instances/{id}/reports/{report_id}/" + proposal.verb,
			OperationID: proposal.verb + "AgentInstanceProposal", Summary: proposal.summary,
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID"), pathParam("report_id", "Report ID")},
			RequestBody: proposal.request,
			Responses:   []ResponseSpec{{Status: 200, Description: "OK", Body: proposal.response}},
		})
	}
	return operations
}

func agentInstanceDetailOperations() []OperationSpec {
	var operations []OperationSpec
	for _, verb := range []struct{ method, path, id, summary string }{
		{httpMethodGet, "", "getAgentInstance", "Get an agent instance"},
		{httpMethodPost, "/pause", "pauseAgentInstance", "Pause an agent instance"},
		{httpMethodPost, "/resume", "resumeAgentInstance", "Resume an agent instance"},
		{httpMethodPost, "/ensure-main", "ensureAgentInstanceMain", "Ensure the main session exists"},
		{httpMethodDelete, "", "archiveAgentInstance", "Archive an agent instance and its main session"},
		{httpMethodPost, "/unarchive", "unarchiveAgentInstance", "Restore an agent instance and its main session"},
		{httpMethodGet, "/day-cards", "listAgentInstanceDayCards", "List daily briefings for an agent instance"},
		{httpMethodGet, "/reports", "listAgentInstanceReports", "List durable instance reports"},
		{httpMethodGet, agentInstanceAwaySuffix, "getAgentInstanceAway", "Read the operator's instance away digest"},
		{httpMethodPost, agentInstanceAwaySuffix, "markAgentInstanceSeen", "Mark the instance seen by the local operator"},
		{httpMethodGet, "/check-ins", "listAgentInstanceCheckIns", "List instance wake events"},
	} {
		operation := OperationSpec{
			Method:      verb.method,
			Path:        "/api/agent-instances/{id}" + verb.path,
			OperationID: verb.id,
			Summary:     verb.summary,
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID")},
			Responses:   []ResponseSpec{{Status: 200, Description: "OK", Body: contract.AgentInstanceResponse{}}},
		}
		if verb.method == httpMethodDelete {
			operation.Responses = []ResponseSpec{{Status: 204, Description: "Archived"}}
		}
		if verb.path == "/day-cards" {
			operation.Parameters = append(
				operation.Parameters,
				intQueryParam("limit", "Number of day cards from 1 to 90. The default is 14."),
			)
			operation.Responses = []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.AgentInstanceDayCardsResponse{}},
			}
		}
		if verb.path == "/reports" {
			operation.Parameters = append(
				operation.Parameters,
				queryParam("state", "Filter by pending, reserved, delivered, or indeterminate", false),
				queryParam("cursor", "Pagination cursor", false),
				queryParam("limit", "Page size", false),
			)
			operation.Responses = []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.AgentInstanceReportsResponse{}},
			}
		}

		if verb.path == agentInstanceAwaySuffix {
			var body any = contract.AgentInstanceAwayResponse{}
			if verb.method == httpMethodPost {
				operation.RequestBodyOptional = true
				operation.RequestBody = contract.AgentInstanceSeenRequest{}
				body = contract.AgentInstanceSeenResponse{}
			}
			operation.Responses = []ResponseSpec{{Status: 200, Description: "OK", Body: body}}
		}
		if verb.path == "/check-ins" {
			setAgentInstanceCheckInFilters(&operation)
		}
		operations = append(operations, operation)
	}
	return operations
}

func setAgentInstanceCheckInFilters(operation *OperationSpec) {
	filters := []string{
		"occurrence", "quiet_reason", "raw_reason", "evidence", "failed_source", "since", "until",
	}
	for _, name := range filters {
		operation.Parameters = append(
			operation.Parameters,
			queryParam(name, "Filter recorded check-ins by "+name, false),
		)
	}
	operation.Parameters = append(
		operation.Parameters,
		queryParam("cursor", "Pagination cursor", false),
		intQueryParam("limit", "Page size from 1 to 100; defaults to 50"),
	)
	operation.Responses = []ResponseSpec{
		{
			Status:      200,
			Description: "Wake events, empty when instance wakes are unavailable",
			Body:        contract.AgentInstanceCheckInsResponse{},
		},
	}
}

const agentInstanceAwaySuffix = "/away"

func agentDeliveriesOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/agents/{name}/deliveries",
		OperationID: "listAgentDeliveries",
		Summary:     "List agent deliveries across authorized projects",
		Parameters: []ParameterSpec{
			pathParam("name", "Agent name"),
			queryParam(specWorkspaceKey, "Project ID or name", false),
			queryParam(
				"locale",
				"Catalog language (en or pt-BR)",
				false,
			),
			queryParam(specKindKey, "File type or pull_request", false),
			queryParam("proof", "proven or declared", false),
			queryParam("since", "Start time in RFC 3339, 7d, 30d or all", false),
			queryParam("until", "Exclusive end time in RFC 3339", false),
			queryParam(
				"cursor",
				"Cursor from the previous page",
				false,
			),
			intQueryParam("limit", "Number of deliveries per page (1 to 100, default 50)"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Agent deliveries", Body: contract.AgentDeliveriesResponse{}},
		},
	}
}
