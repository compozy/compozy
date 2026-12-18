package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

func sessionLabelOperations() []OperationSpec {
	const root = "/api/workspaces/{workspace_id}/sessions/{session_id}/labels"
	const catalog = "/api/session-labels"
	ids := []ParameterSpec{
		pathParam("workspace_id", "Workspace id or @user"),
		pathParam("session_id", "Displayed root id"),
	}
	op := func(method, path, id, summary string, request, response any, params ...ParameterSpec) OperationSpec {
		return OperationSpec{Method: method, Path: path, OperationID: id, Summary: summary, AppAccess: AppAccessAllowed,
			Tags: []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(params...), RequestBody: request, Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: response},
				{Status: 400, Description: "Invalid label request", Body: contract.ErrorPayload{}},
				{Status: 403, Description: "Profile management denied", Body: contract.ErrorPayload{}},
				{Status: 404, Description: "Session, group or label unavailable", Body: contract.ErrorPayload{}},
				{Status: 409, Description: "Ownership, revision or selection conflict", Body: contract.ErrorPayload{}},
				{Status: 503, Description: "Labels unavailable", Body: contract.ErrorPayload{}},
			}}
	}
	return []OperationSpec{
		op(
			httpMethodGet,
			catalog,
			"listSessionLabels",
			"Read profile label definitions",
			nil,
			store.SessionLabelCatalog{},
			boolQueryParam(
				"archived",
				"Page archived labels",
			),
			intQueryParam("limit", "Archive page size (1-100)"),
			queryParam("cursor", "Archive continuation", false),
		),
		op(
			httpMethodPost,
			catalog+"/edits",
			"editSessionLabels",
			"Edit profile label definitions",
			store.SessionLabelEdit{},
			store.SessionLabelResult{},
		),
		op(httpMethodGet, root, "getSessionLabels", "Read root assignments", nil, store.RootLabels{}, ids...),
		op(
			httpMethodPatch,
			root,
			"updateSessionLabels",
			"Change root assignments",
			store.RootLabelChange{},
			store.RootLabels{},
			ids...),
	}
}

func sessionLabelParameters() []ParameterSpec {
	repeated := func(name, desc string) ParameterSpec {
		return ParameterSpec{Name: name, In: specParameterInQuery, Kind: specArrayKind, Description: desc}
	}
	return []ParameterSpec{
		boolQueryParam("include_labels", "Include authorized label owners and root labels"),
		repeated("label", "Match any value per group and every selected group"),
		repeated("exclude_label", "Exclude any of these values"),
		boolQueryParam("unlabeled", "Only owners with no labels"),
		repeated("without_label_group", "Require no value in these groups"),
		queryParam("label_sort_group", "Label sort group or none", false),
		repeated("label_sort_order", "Ordered active IDs for this read"),
		queryParam("label_catalog_revision", "Guard the source catalog revision", false),
		enumQueryParam("label_view", "Page rows or whole threads", []string{"rows", "threads"}),
		queryParam("label_group_by", "Count distinct roots per label in a Single or Multiple group", false),
		queryParam("label_bucket", "Restrict to one value or none", false),
	}
}

func sessionFacetExtraParameters() []ParameterSpec {
	params := append(sessionCatalogKindAgentModelParameters(), sessionLabelParameters()...)
	for _, p := range sessionCatalogRowParameters() {
		switch p.Name {
		case "sort", "folder", "board_column", "attention", "badge", "q", "search_fields":
			params = append(params, p)
		}
	}
	return params
}
