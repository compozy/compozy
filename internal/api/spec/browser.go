package spec

import (
	"reflect"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/browser"
)

const (
	browserCatalogStreamID = "browserCatalogStream"
	browserListID          = "browserList"
	browserServersID       = "browserServers"
	browserWorkspacePath   = "/api/workspaces/{workspace_id}"
	browserTabsPath        = browserWorkspacePath + "/browsers"
	browserTabPath         = browserTabsPath + "/{tab_id}"
	browserRelayID         = "browserDesktopRelay"
	browserStreamID        = "browserStream"
	browserJournalListID   = "browserJournalList"
	browserExportID        = "browserJournalExport"
	browserPDFID           = "browserPdf"
	browserUploadsID       = "browserUploads"
	browserFacetsID        = "browserJournalFacets"
	browserVisitsID        = "browserRecentVisits"
	browserDownloadsID     = "browserDownloads"
	browserDismissID       = "browserDownloadDismiss"
	browserArtifactID      = "browserArtifact"
)

type browserRoute struct {
	method, path, id, summary string
	access                    AppAccess
	in, out                   any
}

func browserOperations() []OperationSpec {
	routes := slices.Concat(
		browserTabRoutes(), browserCatalogRoutes(),
		browserInteractionRoutes(),
		browserRuntimeRoutes(),
		browserAnnotationAndFileRoutes(),
		browserLoginAndAuditRoutes(),
	)
	result := make([]OperationSpec, 0, len(routes))
	for _, entry := range routes {
		spec := OperationSpec{
			Method:      entry.method,
			Path:        entry.path,
			OperationID: entry.id,
			Summary:     entry.summary,
			AppAccess:   entry.access,
			RequestBody: entry.in,
			Tags:        []string{specWorkspacesKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters:  browserParameters(entry.path, entry.id),
			Responses:   browserResponses(entry.id, entry.out),
		}
		if entry.id == browserUploadsID {
			spec.RequestContentType = RequestUploadForm
		}
		if entry.id == browserRelayID || entry.id == "browserRelayTicket" {
			spec.Transports = []Transport{TransportUDS}
			spec.Auth = map[Transport]OperationAuth{TransportUDS: OperationAuthLocalSocket}
		}
		if strings.HasPrefix(entry.path, browserWorkspacePath+"/browser-profiles") ||
			strings.HasPrefix(
				entry.path,
				browserWorkspacePath+"/browser-vault-policies",
			) || entry.id == browserVisitsID {
			alias := spec
			alias.Summary += " (deprecated, remove in v0.8.15)"
			result = append(result, alias)
			spec.Path = strings.Replace(entry.path, browserWorkspacePath, "/api", 1)
			spec.Path = strings.Replace(spec.Path, "/{id}/import", "/{id}/cookies/import", 1)
			spec.Parameters = browserParameters(spec.Path, entry.id)
			spec.OperationID += "ForProfile"
		}
		switch entry.id {
		case browserListID, browserServersID, browserJournalListID, browserFacetsID:
			all := spec
			all.Path = strings.Replace(entry.path, browserWorkspacePath, "/api", 1)
			all.OperationID += "All"
			all.Summary += " across all projects and User"
			all.AppAccess = AppAccessDenied
			parameterSource := entry.id
			if entry.id == browserServersID {
				parameterSource = browserListID
			}
			selector := boolQueryParam("all_workspaces", "Set to true for All Projects")
			selector.Required = true
			selector.TrueOnly = true
			all.Parameters = append(browserParameters(all.Path, parameterSource), selector)
			result = append(result, all)
		}
		result = append(result, spec)
	}
	return result
}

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

func browserTabRoutes() []browserRoute {
	return []browserRoute{
		{
			httpMethodGet, "/api/browser/engine", "browserStatus", "Browser status",
			AppAccessAllowed, nil, contract.BrowserStatusResult{},
		},
		{
			httpMethodPost, "/api/browser/engine/install", "browserInstall", "Browser install",
			AppAccessDenied, nil, contract.BrowserStatusResult{},
		},
		{
			httpMethodPost, browserTabsPath, "browserOpen", "Browser open",
			AppAccessAllowed, contract.BrowserOpenRequest{}, contract.BrowserTabSnapshot{},
		},
		{
			httpMethodGet, browserTabsPath, browserListID, "Browser list",
			AppAccessAllowed, nil, contract.BrowserTabPage{},
		},
		{
			httpMethodGet, browserTabPath, "browserGet", "Browser get",
			AppAccessAllowed, nil, contract.BrowserTabSnapshot{},
		},
		{
			httpMethodDelete, browserTabPath, "browserClose", "Browser close",
			AppAccessAllowed, nil, contract.BrowserCloseResult{},
		},
		{
			httpMethodPost, browserTabPath + "/navigate", "browserNavigate", "Browser navigate",
			AppAccessAllowed, contract.BrowserNavigateRequest{}, contract.BrowserNavigateResult{},
		},
		{
			httpMethodPost, browserTabPath + "/control", "browserControl", "Browser control",
			AppAccessDenied, contract.BrowserControlRequest{}, contract.BrowserControlResult{},
		},
	}
}

func browserInteractionRoutes() []browserRoute {
	return []browserRoute{
		{
			httpMethodPost, browserTabPath + "/attach-ticket",
			"browserAttachTicket", "Browser attach ticket",
			AppAccessAllowed, contract.BrowserTicketRequest{}, contract.BrowserTicketResult{},
		},
		{
			httpMethodGet, browserTabPath + "/stream", browserStreamID, "Browser stream",
			AppAccessAllowed, nil, nil,
		},
		{
			httpMethodPost, browserTabPath + "/snapshot", "browserSnapshot", "Browser snapshot",
			AppAccessAllowed, contract.BrowserSnapshotRequest{}, contract.BrowserSnapshotResult{},
		},
		{
			httpMethodPost, browserTabPath + "/screenshot",
			"browserSaveScreenshot", "Browser save screenshot",
			AppAccessAllowed, nil, contract.BrowserSaveScreenshotResult{},
		},
		{
			httpMethodGet, browserWorkspacePath + "/browser-artifacts/{id}",
			browserArtifactID, "Browser artifact",
			AppAccessAllowed, nil, nil,
		},
		{
			httpMethodPost, browserTabPath + "/act", "browserAct", "Browser act",
			AppAccessAllowed, contract.BrowserActRequest{}, contract.BrowserActResult{},
		},
		{
			httpMethodPost, browserTabPath + "/find", "browserFind", "Find text on the current page",
			AppAccessDenied, contract.BrowserFindRequest{}, contract.BrowserFindResult{},
		},
		{
			httpMethodPost, browserTabPath + "/wait", "browserWait", "Browser wait",
			AppAccessAllowed, contract.BrowserWaitRequest{}, contract.BrowserWaitResult{},
		},
		{
			httpMethodGet, browserTabPath + "/logs", "browserLogs", "Browser logs",
			AppAccessAllowed, nil, contract.BrowserLogsResult{},
		},
		{
			httpMethodPost, browserTabPath + "/evaluate", "browserEvaluate", "Browser evaluate",
			AppAccessDenied, contract.BrowserEvaluateRequest{}, contract.BrowserEvaluateResult{},
		},
	}
}

func browserRuntimeRoutes() []browserRoute {
	const profiles = browserWorkspacePath + "/browser-profiles"
	const profile = profiles + "/{id}"
	return []browserRoute{
		{
			httpMethodPost, "/api/browser/desktop-relay/ticket",
			"browserRelayTicket", "Browser relay ticket",
			AppAccessDenied, contract.BrowserRelayTicketRequest{}, contract.BrowserRelayTicket{},
		},
		{
			httpMethodGet, "/api/browser/desktop-relay", browserRelayID, "Browser desktop relay",
			AppAccessDenied, nil, nil,
		},
		{
			httpMethodPost, browserTabPath + "/runtime", "browserRuntime", "Browser runtime",
			AppAccessDenied, contract.BrowserSwitchRuntimeRequest{},
			contract.BrowserSwitchRuntimeResult{},
		},
		{
			httpMethodGet, profiles, "browserProfiles", "Browser profiles",
			AppAccessAllowed, nil, contract.BrowserProfilesResult{},
		},
		{
			httpMethodPost, profiles, "browserProfileCreate", "Browser profile create",
			AppAccessDenied, contract.BrowserCreateProfileRequest{}, contract.BrowserProfileSummary{},
		},
		{
			httpMethodGet, profile + "/clear-preview", "browserProfileClearPreview", "Preview a browser profile clear",
			AppAccessDenied, nil, contract.BrowserProfileClearPreview{},
		},
		{
			httpMethodPost, profile + "/clear", "browserProfileClear", "Browser profile clear",
			AppAccessDenied, nil, contract.BrowserClearedProfile{},
		},
		{
			httpMethodDelete, profile, "browserProfileDelete", "Browser profile delete",
			AppAccessDenied, nil, contract.BrowserClearedProfile{},
		},
		{
			httpMethodGet, "/api/browser/import-sources",
			"browserImportSources", "Browser import sources",
			AppAccessDenied, nil, contract.BrowserImportSources{},
		},
		{
			httpMethodPost, profile + "/import", "browserProfileImport", "Browser profile import",
			AppAccessDenied, contract.BrowserImportRequest{}, contract.BrowserImportResult{},
		},
		{
			httpMethodPost, profile + "/cookies/import-batch",
			"browserCookieBatch", "Browser cookie batch",
			AppAccessDenied, contract.BrowserImportRequest{}, contract.BrowserCookieImportReport{},
		},
	}
}

func browserAnnotationAndFileRoutes() []browserRoute {
	const annotation = browserTabPath + "/annotations/{sid}"
	return []browserRoute{
		{
			httpMethodPost, browserTabPath + "/annotations/start",
			"browserAnnotationStart", "Browser annotation start",
			AppAccessDenied, nil, contract.BrowserAnnotationSession{},
		},
		{
			httpMethodPost, browserTabPath + "/pick", "browserPick", "Browser pick",
			AppAccessDenied, contract.BrowserPickRequest{}, contract.BrowserPickedTarget{},
		},
		{
			httpMethodPost, annotation + "/style-preview", "browserStylePreview", "Browser style preview",
			AppAccessDenied, contract.BrowserStylePreviewRequest{}, contract.BrowserOK{},
		},
		{
			httpMethodPost, annotation + "/commit",
			"browserAnnotationCommit", "Browser annotation commit",
			AppAccessDenied, contract.BrowserCommitAnnotationRequest{},
			contract.BrowserAnnotationRecord{},
		},
		{
			httpMethodDelete, annotation, "browserAnnotationCancel", "Browser annotation cancel",
			AppAccessDenied, nil, contract.BrowserOK{},
		},
		{
			httpMethodGet, browserWorkspacePath + "/browser-servers", browserServersID, "Browser servers",
			AppAccessAllowed, nil, contract.BrowserServersResult{},
		},
		{
			httpMethodPost, browserTabPath + "/uploads", browserUploadsID, "Browser uploads",
			AppAccessAllowed, nil, contract.BrowserActResult{},
		},
		{
			httpMethodGet, browserTabPath + "/downloads", browserDownloadsID, "List tab downloads",
			AppAccessDenied, nil, contract.BrowserDownloadList{},
		},
		{
			httpMethodPost, browserTabPath + "/downloads/{download_id}/dismiss", browserDismissID,
			"Dismiss a download. This operation is idempotent.",
			AppAccessDenied, nil, contract.BrowserOK{},
		},
		{
			httpMethodGet, browserTabPath + "/downloads/{download_id}",
			"browserDownload", "Browser download",
			AppAccessAllowed, nil, nil,
		},
		{
			httpMethodGet, browserTabPath + "/pdf", browserPDFID, "Browser pdf",
			AppAccessAllowed, nil, nil,
		},
	}
}

func browserLoginAndAuditRoutes() []browserRoute {
	const login = browserTabPath + "/login-requests"
	const vault = browserWorkspacePath + "/browser-vault-policies"
	const journal = browserWorkspacePath + "/browser-journal"
	return []browserRoute{
		{
			httpMethodPost, login, "browserRequestLogin", "Browser request login",
			AppAccessDenied, contract.BrowserLoginRequest{}, contract.BrowserLoginRequestRecord{},
		},
		{
			httpMethodGet, login + "/{req_id}", "browserLoginGet", "Browser login get",
			AppAccessDenied, nil, contract.BrowserLoginRequestRecord{},
		},
		{
			httpMethodPost, login + "/{req_id}/resolve", "browserLoginResolve", "Browser login resolve",
			AppAccessDenied, contract.BrowserLoginResolution{}, contract.BrowserLoginRequestRecord{},
		},
		{
			httpMethodPost, login + "/{req_id}/ack", "browserLoginAck", "Browser login ack",
			AppAccessDenied, nil, contract.BrowserLoginRequestRecord{},
		},
		{
			httpMethodGet, vault, "browserVaultPolicies", "Browser vault policies",
			AppAccessDenied, nil, contract.BrowserVaultPolicies{},
		},
		{
			httpMethodPut, vault, "browserVaultPut", "Browser vault put",
			AppAccessDenied, contract.BrowserSetVaultPolicyRequest{}, contract.BrowserVaultPolicy{},
		},
		{
			httpMethodDelete, vault, "browserVaultDelete", "Browser vault delete",
			AppAccessDenied, nil, contract.BrowserVaultDeleted{},
		},
		{
			httpMethodGet, journal, browserJournalListID, "Browser journal list",
			AppAccessAllowed, nil, contract.BrowserJournalPage{},
		},
		{
			httpMethodGet, journal + "/facets", browserFacetsID, "List journal facets",
			AppAccessDenied, nil, contract.BrowserJournalFacets{},
		},
		{
			httpMethodGet, journal + "/recent-visits", browserVisitsID, "List up to 32 recent visits",
			AppAccessDenied, nil, contract.BrowserRecentVisits{},
		},
		{
			httpMethodGet, journal + "/export", browserExportID, "Browser journal export",
			AppAccessAllowed, nil, nil,
		},
	}
}

func browserParameters(path, operationID string) []ParameterSpec {
	var params []ParameterSpec
	for _, id := range []string{specWorkspaceIDKey, "tab_id", "id", "download_id", "sid", "req_id"} {
		if strings.Contains(path, "{"+id+"}") {
			params = append(params, pathParam(id, "Browser resource identifier"))
		}
	}
	limit := intQueryParam("limit", "Page size")
	switch operationID {
	case "browserStatus":
		params = append(params, queryParam(specWorkspaceIDKey, "Workspace for server discovery", false))
	case browserPDFID:
		params = append(params, queryParam("doc_id", "Current document identifier", true))
	case "browserVaultDelete":
		params = append(params, queryParam("ref", "Vault reference", true))
	case browserArtifactID:
		params = append(params, enumQueryParam("w", "Thumbnail width in pixels", []string{"320", "480"}))
	case browserUploadsID:
		params = append(params, decimalUint64QueryParam("document_gen", "Document generation for this file chooser"))
	case browserJournalListID, browserExportID, browserFacetsID:
		for _, key := range []string{specKindKey, "tab_id", specSessionIDKey, "q", "since", "until"} {
			params = append(params, queryParam(key, "Journal filter", false))
		}
		params = append(
			params,
			enumQueryParam("actor_kind", "Journal actor", schemaEnumValues[reflect.TypeFor[browser.ActorKind]()]),
			enumQueryParam("outcome", "Journal outcome", schemaEnumValues[reflect.TypeFor[browser.ActionOutcome]()]),
		)
		if operationID != browserFacetsID {
			params = append(params, queryParam("cursor", "Next page cursor", false), limit)
		}
		if operationID == browserExportID {
			params = append(params, queryParam("format", "Archive format", true))
		}
	case browserRelayID:
		params = append(params, boolQueryParam("replace", "Replace the current connection"))
		fallthrough
	case browserStreamID:
		params = append(params,
			queryParam("ticket", "Single-use browser ticket", true),
			boolQueryParam("paused", "Start the stream without frames until the viewer resumes it"),
		)
	case "browserClose":
		params = append(params, intQueryParam("life", "Tab lifetime at the time of selection"))
	case browserCatalogStreamID:
		params = append(
			params,
			queryParam(specWorkspaceIDKey, "Workspace identifier", false),
			boolQueryParam("all_workspaces", "Include all workspaces"),
		)
	case "browserLoginList":
		params = append(params, queryParam(specSessionIDKey, "Requester home session", true))
	case browserListID:
		params = append(params, browserListParameters(path, limit)...)
	case "browserLogs":
		params = append(
			params,
			queryParam(specKindKey, "Log type", false),
			queryParam("level", "Log level", false),
			boolQueryParam("failed_only", "Only failed requests"),
			decimalUint64QueryParam("after_seq", "Exclusive event sequence"),
			limit,
		)
	}
	return withProfileSelector(params...)
}

func browserResponses(operationID string, body any) []ResponseSpec {
	response := ResponseSpec{Status: 200, Description: "OK", Body: body}
	switch operationID {
	case browserCatalogStreamID:
		response.ContentType = specContentTypeEventStream
	case browserStreamID, browserRelayID:
		response.Status = 101
		response.Description = "WebSocket upgrade"
	case browserArtifactID:
		response.ContentType = "image/png"
	case browserPDFID:
		response.ContentType = "application/pdf"
	case "browserDownload":
		response.ContentType = "application/octet-stream"
	case browserExportID:
		response.ContentType = "application/zip"
	}
	responses := []ResponseSpec{response}
	for _, status := range []int{400, 403, 404, 409, 413, 422, 500, 503, 504} {
		description := "Browser operation failed"
		if status == 409 && (operationID == "browserAct" || operationID == browserUploadsID) {
			description = "Conflict. A stale prompt returns " + string(browser.ErrorCodeStaleRef) + "."
		}
		responses = append(
			responses,
			ResponseSpec{Status: status, Description: description, Body: contract.BrowserError{}},
		)
	}
	if operationID == "browserOpen" || operationID == "browserInstall" {
		responses = append(
			responses,
			ResponseSpec{
				Status:      202,
				Description: "Chromium installation in progress",
				Body:        contract.BrowserInstallingResponse{},
			},
		)
	}
	return responses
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
			enumQueryParam(
				"state",
				"Page state",
				[]string{"awake", "asleep"},
			),
			boolQueryParam("closed", "List recently closed tabs"),
		)
	}
	params = append(
		params,
		limit,
		queryParam("cursor", "Next page cursor", false),
	)
	return params
}
