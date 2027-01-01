package spec

import "github.com/compozy/compozy/internal/api/contract"

func agentMemoryOperations() []OperationSpec {
	operations := make([]OperationSpec, 0, 14)
	for _, item := range []struct {
		method, suffix, id, summary string
		request, response           any
	}{
		{
			httpMethodGet, "/archive", "getAgentMemoryArchive", "Read archived agent memory",
			nil, contract.AgentMemoryDocument{},
		},
		{
			httpMethodPatch, agentMemoryEntrySuffix, "editAgentMemoryEntry", "Edit a memory note by digest (operator only)",
			contract.AgentMemoryEditRequest{}, contract.AgentMemoryDocument{},
		},
		{
			httpMethodDelete, agentMemoryEntrySuffix, "forgetAgentMemoryEntry", "Forget a memory note by digest (operator only)",
			nil, contract.AgentMemoryDocument{},
		},
		{httpMethodGet, "", "getAgentMemory", "Inspect agent memory", nil, contract.AgentMemoryDocument{}},
		{
			"PUT", "", "putAgentMemory", "Replace memory with a digest check",
			contract.AgentMemoryWriteRequest{}, contract.AgentMemoryDocument{},
		},
		{
			httpMethodPost, agentMemoryEntriesSuffix, "addAgentMemory", "Add a dated memory entry",
			contract.AgentMemoryAddRequest{}, contract.AgentMemoryDocument{},
		},
		{
			httpMethodPatch, agentMemoryEntriesSuffix, "replaceAgentMemory", "Replace matching memory text",
			contract.AgentMemoryReplaceRequest{}, contract.AgentMemoryDocument{},
		},
		{
			httpMethodDelete, agentMemoryEntriesSuffix, "removeAgentMemory", "Remove matching memory entries",
			contract.AgentMemoryRemoveRequest{}, contract.AgentMemoryRemoveResponse{},
		},
		{
			httpMethodPost, "/search", "searchAgentMemory", "Search agent notes and accessible sessions",
			contract.AgentMemorySearchRequest{}, contract.AgentMemorySearchResponse{},
		},
		{
			httpMethodPost, "/validate", "validateAgentMemory", "Validate proposed memory content",
			contract.AgentMemoryValidateRequest{}, contract.AgentMemoryValidateResponse{},
		},
		{
			httpMethodGet, "/changes", "listAgentMemoryChanges", "List the last 200 memory changes",
			nil, contract.AgentMemoryChangesResponse{},
		},
		{
			httpMethodPost, agentMemoryUndoSuffix, "undoAgentMemoryChange", "Undo one memory change (operator only)",
			nil, contract.AgentMemoryDocument{},
		},
		{
			httpMethodGet, "/history", "listAgentMemoryHistory", "List the last fifty memory revisions",
			nil, contract.AgentMemoryHistoryResponse{},
		},
		{
			httpMethodPost, "/rollback", "rollbackAgentMemory", "Restore a memory revision",
			contract.AgentMemoryRollbackRequest{}, contract.AgentMemoryDocument{},
		},
	} {
		operations = append(operations, OperationSpec{
			Method:      item.method,
			Path:        "/api/agents/{name}/memory" + item.suffix,
			OperationID: item.id,
			Stability:   schemaStabilityExperimental,
			Summary:     item.summary + " (experimental)",
			Tags:        []string{"agents"},
			AppAccess:   AppAccessDenied,
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters:  agentMemoryParameters(item.suffix),
			RequestBody: item.request,
			Responses:   agentMemoryResponses(item.response),
		})
	}
	return operations
}

func agentMemoryParameters(suffix string) []ParameterSpec {
	params := []ParameterSpec{pathParam("name", "Agent name")}
	if suffix == agentMemoryUndoSuffix {
		params = append(params, pathParam("id", "Memory change ID"))
	}
	if suffix == agentMemoryEntrySuffix {
		params = append(params, pathParam("entry_digest", "Digest of the current or archived note"))
	}
	params = append(params, queryParam("workspace", "Workspace selecting the agent definition", false))
	return withProfileSelector(params...)
}

const agentMemoryUndoSuffix = "/changes/{id}/undo"
const agentMemoryEntriesSuffix = "/entries"
const agentMemoryEntrySuffix = agentMemoryEntriesSuffix + "/{entry_digest}"

func agentMemoryResponses(body any) []ResponseSpec {
	return []ResponseSpec{
		{Status: 200, Description: "OK", Body: body},
		{Status: 400, Description: "Invalid request or profile selection", Body: contract.ErrorPayload{}},
		{Status: 401, Description: "Caller identity is missing or stale", Body: contract.ErrorPayload{}},
		{Status: 403, Description: "Caller cannot access this agent memory", Body: contract.ErrorPayload{}},
		{Status: 404, Description: "Agent, workspace or revision not found", Body: contract.ErrorPayload{}},
		{
			Status:      409,
			Description: "agent_memory_conflict: reload the current digest",
			Body:        contract.ErrorPayload{},
		},
		{
			Status:      422,
			Description: "agent_not_always_on, agent_memory_entry_too_large, agent_memory_budget_exceeded or invalid input",
			Body:        contract.ErrorPayload{},
		},
		{Status: 500, Description: "Memory persistence failed", Body: contract.ErrorPayload{}},
		{Status: 503, Description: "Memory service unavailable", Body: contract.ErrorPayload{}},
	}
}
