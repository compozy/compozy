package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/nativeapps"
)

func nativeAppOperations() []OperationSpec {
	var ops []OperationSpec
	for _, r := range []struct {
		method, path, id, summary string
		body                      any
	}{
		{"GET", "status", "nativeAppStatus", "Read desktop app availability", nil},
		{"GET", "grants", "nativeAppGrants", "List desktop app permissions", nil},
		{"PUT", "grants", "nativeAppAllow", "Permit a desktop app for one agent", nativeapps.PermissionRequest{}},
		{"DELETE", "grants", "nativeAppRevoke", "Remove one desktop app permission", nil},
		{"GET", "windows", "nativeAppWindows", "List windows of a permitted app", nil},
		{"POST", "open", "nativeAppOpen", "Open a permitted desktop app", nativeapps.Input{}},
		{"POST", "snapshot", "nativeAppSnapshot", "Read a permitted window", nativeapps.Input{}},
		{"POST", "act", "nativeAppAct", "Act on the latest window snapshot", nativeapps.Input{}},
		{"POST", "stop", "nativeAppStop", "Stop desktop input and clear the queue", nil},
	} {
		params := []ParameterSpec{
			queryParam("workspace_id", "Project ID or @user", false),
			queryParam("agent_name", "Agent name", false),
		}
		if r.method == http.MethodDelete || r.path == "windows" {
			params = append(params, queryParam("app_id", "App bundle ID", true))
		}
		if r.method == http.MethodGet || r.path == "open" || r.path == "snapshot" || r.path == "act" {
			headers := agentIdentityHeaderParameters()
			for i := range headers {
				headers[i].Required = r.method != http.MethodGet
			}
			params = append(params, headers...)
		}
		params = withProfileSelector(params...)
		description := "Desktop app result"
		if r.path == "status" {
			description = "Each status.permissions item has a name and a granted flag. " +
				"macOS reports accessibility, screen_recording and input_monitoring."
		}
		ops = append(ops, OperationSpec{
			AppAccess:   AppAccessDenied,
			Method:      r.method,
			Path:        "/api/native-apps/" + r.path,
			OperationID: r.id,
			Summary:     r.summary,
			RequestBody: r.body,
			Tags:        []string{"Desktop apps"},
			Parameters:  params,
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{{Status: 200, Description: description, Body: nativeapps.Result{}},
				{Status: 403, Description: "Permission required", Body: nativeapps.Result{}},
				{Status: 409, Description: "Input interrupted", Body: nativeapps.Result{}},
				{Status: 503, Description: "Desktop app unavailable", Body: nativeapps.Result{}}},
		})
	}
	for _, r := range []struct {
		method, path, id string
		input, output    any
		status           int
	}{
		{"POST", "/ticket", "nativeAppRelayTicket", nativeapps.RelayClient{}, nativeapps.Ticket{}, 201},
		{"GET", "", "nativeAppDesktopRelay", nil, nil, 101},
	} {
		op := OperationSpec{
			AppAccess:   AppAccessDenied,
			Method:      r.method,
			Path:        "/api/native-apps/desktop-relay" + r.path,
			OperationID: r.id,
			Summary:     "Connect the local desktop app",
			Tags:        []string{"Desktop apps"},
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
