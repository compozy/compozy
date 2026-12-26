package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/getkin/kin-openapi/openapi3"
)

func clientPerformanceOperation() OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: "/api/client-performance", OperationID: "recordClientPerformance",
		Summary:   "Record a local batch of Web timings or desktop process samples",
		AppAccess: AppAccessDenied, Tags: []string{specDiagnosticsKey}, Transports: []Transport{TransportHTTP},
		RequestBody: contract.ClientPerformanceRequest{},
		Responses: []ResponseSpec{
			{Status: 204, Description: specNoContentDescription},
			{Status: 400, Description: "Invalid performance batch", Body: contract.ErrorPayload{}},
			{Status: 401, Description: "Sign in required", Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 413, Description: specPayloadTooLargeDescription, Body: contract.ErrorPayload{}},
			{Status: 429, Description: specRateLimitedDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func clientPerformanceSchema(schema *openapi3.Schema) {
	schema.WithoutAdditionalProperties().WithMinProperties(1).WithMaxProperties(1)
	schema.Properties["timings"].Value.WithMinItems(1).WithMaxItems(contract.MaxClientTimings)
	schema.Properties["processes"].Value.WithMinItems(1).WithMaxItems(contract.MaxDesktopProcesses)
}

func clientTimingSchema(schema *openapi3.Schema) {
	schema.WithoutAdditionalProperties()
	setStringEnum(schema.Properties["kind"].Value, []string{"interaction", "long_frame"})
	setStringEnum(schema.Properties["route"].Value, telemetry.ClientRoutes())
	setStringEnum(schema.Properties["source"].Value, telemetry.ClientSources())
	for _, key := range []string{"duration_ms", "script_ms", "layout_ms"} {
		schema.Properties[key].Value.WithMin(0).WithMax(contract.MaxClientDurationMS).Nullable = false
	}
	schema.Properties["duration_ms"].Value.WithMin(1)
}

func desktopProcessSchema(schema *openapi3.Schema) {
	schema.WithoutAdditionalProperties()
	setStringEnum(schema.Properties["process_type"].Value, telemetry.DesktopProcessTypes())
	schema.Properties["cpu_percent"].Value.WithMin(0).WithMax(contract.MaxDesktopCPUPercent).Nullable = false
	schema.Properties["memory_bytes"].Value.WithMin(0).WithMax(contract.MaxDesktopMemoryBytes).Nullable = false
}
