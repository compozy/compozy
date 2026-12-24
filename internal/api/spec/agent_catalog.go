package spec

import "github.com/compozy/compozy/internal/api/contract"

func agentCatalogOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/agents/catalog",
			AppAccess:   AppAccessAllowed,
			OperationID: "listAgentCatalog",
			Summary:     "List a filtered agent fleet with exact session metrics",
			Tags:        []string{specAgentsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(
				queryParam(
					specWorkspaceKey,
					"Workspace id, name, or path; omit for Global definitions and cross-workspace session metrics",
					false,
				),
				enumQueryParam("group", "Group identical scoped definitions", []string{authoredContextAgentKey}),
				queryParam("name", "Exact agent name", false),
				queryParam("q", "Case-insensitive agent name, label or category search", false),
				queryParam("category", "Exact category path joined by slash separators", false),
				enumQueryParam("status", "Agent session status", []string{specActiveKey, "idle"}),
				queryParam("cursor", "Opaque cursor bound to workspace and filters", false),
				intQueryParam("limit", "Agents per page (1-100; default 50)"),
			),
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.AgentCatalogResponse{}},
				{Status: 400, Description: specInvalidFilterDescription, Body: contract.ErrorPayload{}},
				{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 410, Description: specWorkspaceRootMissingDescription, Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
				{Status: 503, Description: "Workspace resolver unavailable", Body: contract.ErrorPayload{}},
			},
		},
	}
}
