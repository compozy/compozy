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
	} {
		var params []ParameterSpec
		for _, id := range []string{"workspace_id", "tab_id", "id"} {
			if strings.Contains(entry.path, "{"+id+"}") {
				params = append(params, pathParam(id, "Browser resource identifier"))
			}
		}
		switch entry.id {
		case "browserStream":
			params = append(params, queryParam("ticket", "Single-use browser ticket", true))
		case "browserList":
			params = append(params, intQueryParam("limit", "Page size"), queryParam("cursor", "Next page cursor", false))
		case "browserLogs":
			params = append(params, queryParam("kind", "Log type", false), queryParam("level", "Log level", false), boolQueryParam("failed_only", "Only failed requests"), decimalUint64QueryParam("after_seq", "Exclusive event sequence", false), intQueryParam("limit", "Page size"))
		}
		response := ResponseSpec{Status: 200, Description: "OK", Body: entry.out}
		if entry.id == "browserStream" {
			response.Status = 101
			response.Description = "WebSocket upgrade"
		}
		if entry.id == "browserArtifact" {
			response.ContentType = "image/png"
		}
		spec := OperationSpec{Method: entry.method, Path: entry.path, OperationID: entry.id, Summary: entry.summary, AppAccess: entry.access, RequestBody: entry.in, Tags: []string{specWorkspacesKey}, Transports: []Transport{TransportHTTP, TransportUDS}, Parameters: withProfileSelector(params...), Responses: []ResponseSpec{response}}
		for _, status := range []int{400, 403, 404, 409, 413, 422, 500, 503, 504} {
			spec.Responses = append(spec.Responses, ResponseSpec{Status: status, Description: "Browser operation failed", Body: contract.BrowserError{}})
		}
		if entry.id == "browserOpen" || entry.id == "browserInstall" {
			spec.Responses = append(spec.Responses, ResponseSpec{Status: 202, Description: "Chromium installation in progress", Body: contract.BrowserInstallingResponse{}})
		}
		result = append(result, spec)
	}
	return result
}
