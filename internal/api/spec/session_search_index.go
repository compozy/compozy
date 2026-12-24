package spec

import "github.com/compozy/compozy/internal/api/contract"

const specSessionSearchIndexPath = "/api/sessions/search/index"

func sessionSearchIndexOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        specSessionSearchIndexPath,
			AppAccess:   AppAccessDenied,
			OperationID: "getSessionSearchIndex",
			Summary:     "Get the state of the text index of every session",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: sessionSearchIndexResponses(ResponseSpec{
				Status: 200, Description: "OK", Body: contract.SessionSearchIndexStatus{},
			}),
		},
		{
			Method:      httpMethodPost,
			Path:        specSessionSearchIndexPath + "/rebuild",
			AppAccess:   AppAccessDenied,
			OperationID: "rebuildSessionSearchIndex",
			Summary:     "Delete the text index and build it again from the stored sessions",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: sessionSearchIndexResponses(ResponseSpec{
				Status:      202,
				Description: "Accepted: the build runs in the background. During a build the request changes nothing.",
				Body:        contract.SessionSearchIndexStatus{},
			}),
		},
	}
}

func sessionSearchIndexResponses(accepted ResponseSpec) []ResponseSpec {
	return []ResponseSpec{
		accepted,
		{Status: 403, Description: specOperatorSurfaceDescription, Body: contract.ErrorPayload{}},
		{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		{
			Status:      503,
			Description: specServiceUnavailableDependentServiceMissingDescription,
			Body:        contract.ErrorPayload{},
		},
	}
}
