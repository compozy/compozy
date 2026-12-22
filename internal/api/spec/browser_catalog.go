package spec

import "github.com/compozy/compozy/internal/api/contract"

func browserCatalogRoutes() []browserRoute {
	return []browserRoute{
		{httpMethodPatch, browserTabPath, "browserUpdate", "Update a tab",
			AppAccessAllowed, contract.BrowserUpdateRequest{}, contract.BrowserTabSnapshot{}},
		{httpMethodPost, browserWorkspacePath + "/browser-close", "browserBulkClose", "Close selected tabs",
			AppAccessAllowed, contract.BrowserBulkCloseRequest{}, contract.BrowserBulkCloseResult{}},
		{httpMethodPost, browserTabPath + "/reopen", "browserReopen", "Reopen a tab",
			AppAccessAllowed, nil, contract.BrowserTabSnapshot{}},
		{httpMethodPost, browserWorkspacePath + "/browser-reopen", "browserReopenLatest", "Reopen the last closed tab",
			AppAccessAllowed, contract.BrowserReopenRequest{}, contract.BrowserTabSnapshot{}},
		{
			httpMethodGet,
			browserWorkspacePath + "/browser-login-requests",
			"browserLoginList",
			"List pending sign-in requests",
			AppAccessDenied,
			nil,
			contract.BrowserLoginPage{},
		},
		{httpMethodGet, "/api/browsers/catalog-stream", browserCatalogStreamID, "Stream browser catalog changes",
			AppAccessDenied, nil, contract.BrowserCatalogPayload{}},
	}
}

func browserListParameters(path string, limit ParameterSpec) []ParameterSpec {
	var params []ParameterSpec
	if path == browserTabsPath {
		params = append(
			params,
			boolQueryParam("mine", "Only tabs that the caller created"),
			queryParam(specSessionIDKey, "Home session or an empty string for the workspace Browser", false),
			queryParam("creator_session_id", "Creator session", false),
			queryParam("group", "Creator group", false),
			enumQueryParam("state", "Page state", []string{"awake", "asleep"}),
			boolQueryParam("closed", "List recently closed tabs"),
		)
	}
	return append(params, limit, queryParam("cursor", "Next page cursor", false))
}
