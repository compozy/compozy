package spec

import "github.com/compozy/compozy/internal/api/contract"

func runtimeStatusOperations() []OperationSpec {
	return []OperationSpec{
		daemonProfileOperation(),
		clientPerformanceOperation(),
		{
			Method:      httpMethodGet,
			Path:        contract.HostResourcesPath,
			OperationID: "getHostResources",
			Summary:     "Get the latest host resource sample",
			Tags:        []string{specDiagnosticsKey},
			AppAccess:   AppAccessDenied,
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Host resource sample", Body: contract.HostResourcesResponse{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/doctor",
			AppAccess:   AppAccessDenied,
			OperationID: "getDoctor",
			Summary:     "Run runtime diagnostics",
			Tags:        []string{specDiagnosticsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				queryParam("only", "Comma-separated probe ids or categories to include", false),
				queryParam("exclude", "Comma-separated probe ids or categories to exclude", false),
				boolQueryParam("quiet", "Omit OK diagnostics"),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.DoctorPayload{}},
				{Status: 400, Description: "Unknown probe id or category", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/status",
			AppAccess:   AppAccessDenied,
			OperationID: "getStatus",
			Summary:     "Get the runtime status snapshot",
			Tags:        []string{specDiagnosticsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.StatusPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/status/identity",
			AppAccess:   AppAccessAllowed,
			OperationID: "getRuntimeIdentity",
			Summary:     "Get the bounded runtime identity",
			Tags:        []string{specDiagnosticsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.RuntimeIdentityPayload{}},
			},
		},
		drainStateOperation(
			httpMethodGet,
			"/api/drain",
			"getDrainStatus",
			"Get daemon drain status without changing admission",
		),
		drainStateOperation(httpMethodPost, "/api/drain", "drainDaemon", "Stop admitting new work"),
		drainStateOperation(httpMethodPost, "/api/undrain", "undrainDaemon", "Resume admission of new work"),
	}
}

func drainStateOperation(method string, path string, operationID string, summary string) OperationSpec {
	return OperationSpec{
		Method:      method,
		Path:        path,
		AppAccess:   AppAccessDenied,
		OperationID: operationID,
		Summary:     summary,
		Tags:        []string{specDiagnosticsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.DrainStatusResponse{}},
			{Status: 503, Description: "Daemon drain controller is unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func daemonProfileOperation() OperationSpec {
	seconds := intQueryParam(
		"seconds",
		"Capture window for cpu, mutex, block and trace only",
	)
	seconds.Minimum, seconds.Maximum, seconds.Default = new(float64(1)), new(float64(120)), 30
	return OperationSpec{
		Method: httpMethodGet, Path: "/api/daemon/profile/{kind}",
		AppAccess: AppAccessDenied, Stability: schemaStabilityExperimental,
		OperationID: "captureDaemonProfile", Summary: "Capture a runtime profile over the local socket",
		Tags: []string{specDiagnosticsKey}, Transports: []Transport{TransportUDS},
		Auth: map[Transport]OperationAuth{TransportUDS: OperationAuthLocalSocket},
		Parameters: []ParameterSpec{
			{
				Name:     specKindKey,
				In:       "path",
				Required: true,
				Kind:     "string",
				Enum: []string{
					"cpu",
					"heap",
					"allocs",
					"goroutine",
					"goroutineleak",
					"mutex",
					"block",
					"threadcreate",
					"trace",
				},
			},
			seconds,
		},
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Go execution trace or gzip-compressed pprof protobuf",
				Body:        binaryResponse{},
				ContentType: "application/octet-stream",
			},
			{
				Status:      400,
				Description: "daemon_profile_invalid: unsupported kind or duration",
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      409,
				Description: "profile_busy: CPU, trace or contention capture already active",
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: "profile_failed: capture canceled or failed", Body: contract.ErrorPayload{}},
		},
	}
}
