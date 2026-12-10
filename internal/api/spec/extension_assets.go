package spec

import "github.com/compozy/compozy/internal/api/contract"

func extensionAssetOperation() OperationSpec {
	responses := []ResponseSpec{
		{Status: 200, Description: "Registered image", Body: binaryResponse{}, ContentType: specBinaryContentType},
		{Status: 206, Description: "Image byte range", Body: binaryResponse{}, ContentType: specBinaryContentType},
		{Status: 416, Description: "Requested range not satisfiable"},
	}
	for _, status := range []int{400, 403, 404, 415, 500} {
		responses = append(responses, ResponseSpec{
			Status: status, Description: "Asset read failed", Body: contract.SessionPanelErrorResponse{},
		})
	}
	return OperationSpec{
		Method: httpMethodGet, Path: "/api/workspaces/{workspace_id}/extensions/{extension}/assets/{asset}",
		OperationID: "readExtensionAsset", Summary: "Read a registered extension image",
		Parameters: withProfileSelector(workspaceIDParam(), pathParam("extension", "Extension name"),
			pathParam("asset", "Registered asset ID")),
		Responses: responses, Tags: []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		AppAccess: AppAccessDenied, Stability: schemaStabilityExperimental,
	}
}
