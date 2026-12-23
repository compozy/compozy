package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cases"
)

func caseOperations() []OperationSpec {
	params := []ParameterSpec{
		queryParam("q", "Signal key, URL or title", false),
		queryParam("session_id", "Session that handled the case", false),
		enumQueryParam("stage", "Work started", []string{"worked", "no_work", "all"}),
		queryParam("since", "Inclusive update time in RFC3339", false),
		queryParam("until", "Exclusive update time in RFC3339", false),
		queryParam("cursor", "Snapshot continuation", false),
		intQueryParam("limit", "Page size, 1 to 100"),
	}
	for _, name := range []string{"state", "source", "agent", "workspace_ids"} {
		params = append(
			params,
			ParameterSpec{
				Name:        name,
				In:          specParameterInQuery,
				Kind:        specArrayKind,
				Description: "Match any selected " + name,
			},
		)
	}
	responses := []ResponseSpec{
		{Status: 422, Description: "Invalid case filter or cursor", Body: contract.ErrorPayload{}},
		{Status: 404, Description: "Case is absent or inaccessible", Body: contract.ErrorPayload{}},
		{Status: 503, Description: "Case ledger unavailable", Body: contract.ErrorPayload{}},
	}
	return []OperationSpec{
		{
			Method:      http.MethodGet,
			Path:        "/api/cases",
			OperationID: "listCases",
			Summary:     "Find cases by their signals and work",
			Tags:        []string{"cases"},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessAllowed,
			Parameters:  withProfileSelector(params...),
			Responses: append(
				[]ResponseSpec{{Status: 200, Description: "Case page with filtered totals", Body: cases.Page{}}},
				responses...),
		},
		{
			Method:      http.MethodGet,
			Path:        "/api/cases/{id}",
			OperationID: "getCase",
			Summary:     "Read a case and its work history",
			Tags:        []string{"cases"},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessAllowed,
			Parameters: withProfileSelector(
				pathParam("id", "Case identifier"),
				queryParam("attempt_id", "Include an accessible attempt in its first page", false),
			),
			Responses: append(
				[]ResponseSpec{{Status: 200, Description: "Case detail", Body: cases.Case{}}},
				responses...),
		},
	}
}
