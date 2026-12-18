package spec

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

func browserOperations() []OperationSpec {
	var result []OperationSpec
	for _, entry := range []struct {
		method, path, id, summary string
		access                    AppAccess
		in, out                   any
	}{
		{"GET", "/api/browser/engine", "browserStatus", "Browser status", AppAccessAllowed, nil, contract.BrowserStatusResult{}},
		{"POST", "/api/browser/engine/install", "browserInstall", "Browser install", AppAccessDenied, nil, contract.BrowserStatusResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers", "browserOpen", "Browser open", AppAccessAllowed, contract.BrowserOpenRequest{}, contract.BrowserTabSnapshot{}},
		{"GET", "/api/workspaces/{workspace_id}/browsers", "browserList", "Browser list", AppAccessAllowed, nil, contract.BrowserTabPage{}},
		{"GET", "/api/workspaces/{workspace_id}/browsers/{tab_id}", "browserGet", "Browser get", AppAccessAllowed, nil, contract.BrowserTabSnapshot{}},
		{"DELETE", "/api/workspaces/{workspace_id}/browsers/{tab_id}", "browserClose", "Browser close", AppAccessAllowed, nil, contract.BrowserCloseResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/navigate", "browserNavigate", "Browser navigate", AppAccessAllowed, contract.BrowserNavigateRequest{}, contract.BrowserNavigateResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/control", "browserControl", "Browser control", AppAccessDenied, contract.BrowserControlRequest{}, contract.BrowserControlResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/attach-ticket", "browserAttachTicket", "Browser attach ticket", AppAccessAllowed, contract.BrowserTicketRequest{}, contract.BrowserTicketResult{}},
		{"GET", "/api/workspaces/{workspace_id}/browsers/{tab_id}/stream", "browserStream", "Browser stream", AppAccessAllowed, nil, nil},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/snapshot", "browserSnapshot", "Browser snapshot", AppAccessAllowed, contract.BrowserSnapshotRequest{}, contract.BrowserSnapshotResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/screenshot", "browserSaveScreenshot", "Browser save screenshot", AppAccessAllowed, nil, contract.BrowserSaveScreenshotResult{}},
		{"GET", "/api/workspaces/{workspace_id}/browser-artifacts/{id}", "browserArtifact", "Browser artifact", AppAccessAllowed, nil, nil},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/act", "browserAct", "Browser act", AppAccessAllowed, contract.BrowserActRequest{}, contract.BrowserActResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/wait", "browserWait", "Browser wait", AppAccessAllowed, contract.BrowserWaitRequest{}, contract.BrowserWaitResult{}},
		{"GET", "/api/workspaces/{workspace_id}/browsers/{tab_id}/logs", "browserLogs", "Browser logs", AppAccessAllowed, nil, contract.BrowserLogsResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/evaluate", "browserEvaluate", "Browser evaluate", AppAccessDenied, contract.BrowserEvaluateRequest{}, contract.BrowserEvaluateResult{}},
		{"POST", "/api/browser/desktop-relay/ticket", "browserRelayTicket", "Browser relay ticket", AppAccessDenied, contract.BrowserRelayTicketRequest{}, contract.BrowserRelayTicket{}},
		{"GET", "/api/browser/desktop-relay", "browserDesktopRelay", "Browser desktop relay", AppAccessDenied, nil, nil},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/runtime", "browserRuntime", "Browser runtime", AppAccessDenied, contract.BrowserSwitchRuntimeRequest{}, contract.BrowserSwitchRuntimeResult{}},
		{"GET", "/api/workspaces/{workspace_id}/browser-profiles", "browserProfiles", "Browser profiles", AppAccessAllowed, nil, contract.BrowserProfilesResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browser-profiles", "browserProfileCreate", "Browser profile create", AppAccessDenied, contract.BrowserCreateProfileRequest{}, contract.BrowserProfileSummary{}},
		{"POST", "/api/workspaces/{workspace_id}/browser-profiles/{id}/clear", "browserProfileClear", "Browser profile clear", AppAccessDenied, nil, contract.BrowserClearedProfile{}},
		{"DELETE", "/api/workspaces/{workspace_id}/browser-profiles/{id}", "browserProfileDelete", "Browser profile delete", AppAccessDenied, nil, contract.BrowserClearedProfile{}},
		{"GET", "/api/browser/import-sources", "browserImportSources", "Browser import sources", AppAccessDenied, nil, contract.BrowserImportSources{}},
		{"POST", "/api/workspaces/{workspace_id}/browser-profiles/{id}/import", "browserProfileImport", "Browser profile import", AppAccessDenied, contract.BrowserImportRequest{}, contract.BrowserImportResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browser-profiles/{id}/cookies/import-batch", "browserCookieBatch", "Browser cookie batch", AppAccessDenied, contract.BrowserImportRequest{}, contract.BrowserCookieImportReport{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/annotations/start", "browserAnnotationStart", "Browser annotation start", AppAccessDenied, nil, contract.BrowserAnnotationSession{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/pick", "browserPick", "Browser pick", AppAccessDenied, contract.BrowserPickRequest{}, contract.BrowserPickedTarget{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/annotations/{sid}/style-preview", "browserStylePreview", "Browser style preview", AppAccessDenied, contract.BrowserStylePreviewRequest{}, contract.BrowserOK{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/annotations/{sid}/commit", "browserAnnotationCommit", "Browser annotation commit", AppAccessDenied, contract.BrowserCommitAnnotationRequest{}, contract.BrowserAnnotationRecord{}},
		{"DELETE", "/api/workspaces/{workspace_id}/browsers/{tab_id}/annotations/{sid}", "browserAnnotationCancel", "Browser annotation cancel", AppAccessDenied, nil, contract.BrowserOK{}},
		{"GET", "/api/workspaces/{workspace_id}/browser-servers", "browserServers", "Browser servers", AppAccessAllowed, nil, contract.BrowserServersResult{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/uploads", "browserUploads", "Browser uploads", AppAccessAllowed, nil, contract.BrowserActResult{}},
		{"GET", "/api/workspaces/{workspace_id}/browsers/{tab_id}/downloads/{download_id}", "browserDownload", "Browser download", AppAccessAllowed, nil, nil},
		{"GET", "/api/workspaces/{workspace_id}/browsers/{tab_id}/pdf", "browserPdf", "Browser pdf", AppAccessAllowed, nil, nil},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/login-requests", "browserRequestLogin", "Browser request login", AppAccessDenied, contract.BrowserLoginRequest{}, contract.BrowserLoginRequestRecord{}},
		{"GET", "/api/workspaces/{workspace_id}/browsers/{tab_id}/login-requests/{req_id}", "browserLoginGet", "Browser login get", AppAccessDenied, nil, contract.BrowserLoginRequestRecord{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/login-requests/{req_id}/resolve", "browserLoginResolve", "Browser login resolve", AppAccessDenied, contract.BrowserLoginResolution{}, contract.BrowserLoginRequestRecord{}},
		{"POST", "/api/workspaces/{workspace_id}/browsers/{tab_id}/login-requests/{req_id}/ack", "browserLoginAck", "Browser login ack", AppAccessDenied, nil, contract.BrowserLoginRequestRecord{}},
		{"GET", "/api/workspaces/{workspace_id}/browser-vault-policies", "browserVaultPolicies", "Browser vault policies", AppAccessDenied, nil, contract.BrowserVaultPolicies{}},
		{"PUT", "/api/workspaces/{workspace_id}/browser-vault-policies", "browserVaultPut", "Browser vault put", AppAccessDenied, contract.BrowserSetVaultPolicyRequest{}, contract.BrowserVaultPolicy{}},
		{"DELETE", "/api/workspaces/{workspace_id}/browser-vault-policies", "browserVaultDelete", "Browser vault delete", AppAccessDenied, nil, contract.BrowserVaultDeleted{}},
		{"GET", "/api/workspaces/{workspace_id}/browser-journal", "browserJournalList", "Browser journal list", AppAccessAllowed, nil, contract.BrowserJournalPage{}},
		{"GET", "/api/workspaces/{workspace_id}/browser-journal/export", "browserJournalExport", "Browser journal export", AppAccessAllowed, nil, nil},
	} {
		var params []ParameterSpec
		for _, id := range []string{"workspace_id", "tab_id", "id", "download_id", "sid", "req_id"} {
			if strings.Contains(entry.path, "{"+id+"}") {
				params = append(params, pathParam(id, "Browser resource identifier"))
			}
		}
		switch entry.id {
		case "browserStatus":
			params = append(params, queryParam("workspace_id", "Workspace for server discovery", false))
		case "browserPdf":
			params = append(params, queryParam("doc_id", "Current document identifier", true))
		case "browserVaultDelete":
			params = append(params, queryParam("ref", "Vault reference", true))
		case "browserJournalList", "browserJournalExport":
			for _, key := range []string{"kind", "tab_id", "session_id", "since", "until", "cursor"} {
				params = append(params, queryParam(key, "Journal filter", false))
			}
			params = append(params, intQueryParam("limit", "Page size"))
			if entry.id == "browserJournalExport" {
				params = append(params, queryParam("format", "Archive format", true))
			}
		case "browserDesktopRelay":
			params = append(params, boolQueryParam("replace", "Replace the current connection"))
			fallthrough
		case "browserStream":
			params = append(params, queryParam("ticket", "Single-use browser ticket", true))
		case "browserList":
			params = append(
				params,
				intQueryParam("limit", "Page size"),
				queryParam("cursor", "Next page cursor", false),
			)
		case "browserLogs":
			params = append(
				params,
				queryParam("kind", "Log type", false),
				queryParam("level", "Log level", false),
				boolQueryParam("failed_only", "Only failed requests"),
				decimalUint64QueryParam("after_seq", "Exclusive event sequence", false),
				intQueryParam("limit", "Page size"),
			)
		}
		response := ResponseSpec{Status: 200, Description: "OK", Body: entry.out}
		if entry.id == "browserStream" || entry.id == "browserDesktopRelay" {
			response.Status = 101
			response.Description = "WebSocket upgrade"
		}
		if entry.id == "browserArtifact" {
			response.ContentType = "image/png"
		}
		switch entry.id {
		case "browserPdf":
			response.ContentType = "application/pdf"
		case "browserDownload":
			response.ContentType = "application/octet-stream"
		case "browserJournalExport":
			response.ContentType = "application/zip"
		}
		spec := OperationSpec{
			Method:      entry.method,
			Path:        entry.path,
			OperationID: entry.id,
			Summary:     entry.summary,
			AppAccess:   entry.access,
			RequestBody: entry.in,
			Tags:        []string{specWorkspacesKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters:  withProfileSelector(params...),
			Responses:   []ResponseSpec{response},
		}
		if entry.id == "browserUploads" {
			spec.RequestContentType = RequestUploadForm
		}
		if entry.id == "browserDesktopRelay" || entry.id == "browserRelayTicket" {
			spec.Transports = []Transport{TransportUDS}
			spec.Auth = map[Transport]OperationAuth{TransportUDS: OperationAuthLocalSocket}
		}
		for _, status := range []int{400, 403, 404, 409, 413, 422, 500, 503, 504} {
			spec.Responses = append(
				spec.Responses,
				ResponseSpec{Status: status, Description: "Browser operation failed", Body: contract.BrowserError{}},
			)
		}
		if entry.id == "browserOpen" || entry.id == "browserInstall" {
			spec.Responses = append(
				spec.Responses,
				ResponseSpec{
					Status:      202,
					Description: "Chromium installation in progress",
					Body:        contract.BrowserInstallingResponse{},
				},
			)
		}
		result = append(result, spec)
	}
	return result
}
