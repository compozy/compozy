package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/nativeapps"
)

const desktopAppsTag = "desktop-apps"

func nativeAppOperations() []OperationSpec {
	var ops []OperationSpec
	for _, r := range []struct {
		method, path, id, summary string
		body                      any
	}{
		{http.MethodGet, nativeapps.OpStatus, "nativeAppStatus", "Read desktop app availability", nil},
		{http.MethodGet, nativeapps.GrantsPath, "nativeAppGrants", "List desktop app permissions", nil},
		{http.MethodPut, nativeapps.GrantsPath, "nativeAppAllow",
			"Permit a desktop app for one agent", nativeapps.PermissionRequest{}},
		{http.MethodDelete, nativeapps.GrantsPath, "nativeAppRevoke", "Remove one desktop app permission", nil},
		{http.MethodGet, nativeapps.OpWindows, "nativeAppWindows", "List windows of a permitted app", nil},
		{http.MethodPost, nativeapps.OpOpen, "nativeAppOpen", "Open a permitted desktop app", nativeapps.Input{}},
		{http.MethodPost, nativeapps.OpSnapshot, "nativeAppSnapshot", "Read a permitted window", nativeapps.Input{}},
		{http.MethodPost, nativeapps.OpAct, "nativeAppAct", "Act on the latest window snapshot", nativeapps.Input{}},
		{http.MethodPost, nativeapps.OpStop, "nativeAppStop", "Stop desktop input and clear the queue", nil},
	} {
		params := []ParameterSpec{
			queryParam(specWorkspaceIDKey, "Project ID or @user", false),
			queryParam("agent_name", "Agent name", false),
		}
		if r.method == http.MethodDelete || r.path == nativeapps.OpWindows {
			params = append(params, queryParam("app_id", "App bundle ID", true))
		}
		if r.method == http.MethodGet || r.path == nativeapps.OpOpen || r.path == nativeapps.OpSnapshot ||
			r.path == nativeapps.OpAct {
			headers := agentIdentityHeaderParameters()
			for i := range headers {
				headers[i].Required = r.method != http.MethodGet
			}
			params = append(params, headers...)
		}
		params = withProfileSelector(params...)
		description := "Desktop app result"
		if r.path == nativeapps.OpStatus {
			description = "Each status.permissions item has a name and a granted flag. " +
				"macOS reports accessibility, screen_recording and input_monitoring. " +
				"Only the operator can see active and stopped sessions."
		}
		if r.path == nativeapps.GrantsPath && r.method == http.MethodGet {
			description = "Omit agent_name and workspace_id to list all permissions in the selected profile as the operator. " +
				"Each agent can see only its own permissions."
		}
		ops = append(ops, OperationSpec{
			AppAccess:   AppAccessDenied,
			Method:      r.method,
			Path:        "/api/native-apps/" + r.path,
			OperationID: r.id,
			Summary:     r.summary,
			RequestBody: r.body,
			Tags:        []string{desktopAppsTag},
			Parameters:  params,
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{{Status: 200, Description: description, Body: nativeapps.Result{}},
				{Status: 403, Description: "Permission required", Body: nativeapps.Result{}},
				{Status: 409, Description: "Input interrupted", Body: nativeapps.Result{}},
				{Status: 503, Description: "Desktop app unavailable", Body: nativeapps.Result{}}},
		})
	}
	return append(ops, nativeAppRelayOperations()...)
}

func nativeAppRelayOperations() []OperationSpec {
	var ops []OperationSpec
	for _, r := range []struct {
		method, path, id string
		input, output    any
		status           int
	}{
		{http.MethodPost, "/ticket", "nativeAppRelayTicket", nativeapps.RelayClient{}, nativeapps.Ticket{}, 201},
		{http.MethodGet, "", "nativeAppDesktopRelay", nil, nil, 101},
	} {
		op := OperationSpec{
			AppAccess:   AppAccessDenied,
			Method:      r.method,
			Path:        "/api/native-apps/desktop-relay" + r.path,
			OperationID: r.id,
			Summary:     "Connect the local desktop app",
			Tags:        []string{desktopAppsTag},
			RequestBody: r.input,
			Transports: []Transport{
				TransportUDS,
			},
			Auth:      map[Transport]OperationAuth{TransportUDS: OperationAuthLocalSocket},
			Responses: []ResponseSpec{{Status: r.status, Description: "Local desktop relay", Body: r.output}},
		}
		if r.status == 101 {
			op.Parameters = []ParameterSpec{queryParam("ticket", "Single-use relay ticket", true)}
		}
		ops = append(ops, op)
	}
	return ops
}
