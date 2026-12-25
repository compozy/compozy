package spec

import (
	"net/http"
	"slices"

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
	for _, name := range []string{"state", "source", authoredContextAgentKey, "workspace", "workspace_ids"} {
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
	operations := []OperationSpec{
		{
			Method:      http.MethodGet,
			Path:        "/api/cases",
			OperationID: "listCases",
			Summary:     "Find cases by their signals and work",
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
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
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
			Parameters: withProfileSelector(
				pathParam("id", "Case identifier"),
				queryParam(attemptIDParam, "Include an accessible attempt in its first page", false),
			),
			Responses: append(
				[]ResponseSpec{{Status: 200, Description: "Case detail", Body: cases.Case{}}},
				responses...),
		},
	}
	operations = append(operations, caseOutcomeOperations(responses)...)
	return append(operations, caseHistoryOperations(responses)...)
}

func caseOutcomeOperations(errors []ResponseSpec) []OperationSpec {
	refusals := append([]ResponseSpec{
		{Status: 403, Description: "The caller cannot state a result for this case", Body: contract.ErrorPayload{}},
		{Status: 409, Description: "The idempotency key came with other content", Body: contract.ErrorPayload{}},
	}, errors...)
	params := withProfileSelector(pathParam("id", "Case identifier"))
	return []OperationSpec{
		{
			Method:      http.MethodPost,
			Path:        "/api/cases/{id}/outcome",
			OperationID: "stateCaseOutcome",
			Summary:     "State how a case ended",
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
			Parameters:  params,
			RequestBody: cases.OutcomeRequest{},
			Responses: append(
				[]ResponseSpec{
					{Status: 200, Description: "The same statement already stands", Body: cases.StatedResult{}},
					{Status: 201, Description: "Statement recorded", Body: cases.StatedResult{}},
				},
				refusals...),
		},
		{
			Method:      http.MethodDelete,
			Path:        "/api/cases/{id}/outcome",
			OperationID: "withdrawCaseOutcome",
			Summary:     "Withdraw the result that you stated",
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
			Parameters: append(
				slices.Clone(params),
				queryParam("stated_at", "Withdraw only the statement made at this time, as the case gives it", false),
			),
			Responses: append(
				[]ResponseSpec{{Status: 200, Description: "Statement withdrawn", Body: cases.WithdrawnResult{}}},
				refusals...),
		},
	}
}

func caseHistoryOperations(errors []ResponseSpec) []OperationSpec {
	common := []ParameterSpec{
		pathParam("id", "Case identifier"),
		queryParam("cursor", "Snapshot continuation", false),
		intQueryParam("limit", "Page size, 1 to 100"),
	}
	return []OperationSpec{
		{
			Method:      http.MethodGet,
			Path:        "/api/cases/{id}/attempts",
			OperationID: "getCaseAttempts",
			Summary:     "Read attempts of a case step",
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
			Parameters: withProfileSelector(
				append(
					append([]ParameterSpec{}, common...),
					queryParam("step_id", "Step identifier", true),
					queryParam(attemptIDParam, "Include an accessible attempt in its first page", false),
				)...),
			Responses: append(
				[]ResponseSpec{{Status: 200, Description: "Case attempt page", Body: cases.AttemptsPage{}}},
				errors...),
		},
		{
			Method:      http.MethodGet,
			Path:        "/api/cases/{id}/events",
			OperationID: "getCaseEvents",
			Summary:     "Read case events in time order",
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
			Parameters: withProfileSelector(
				append(
					append([]ParameterSpec{}, common...),
					ParameterSpec{
						Name:        "kind",
						In:          specParameterInQuery,
						Kind:        specArrayKind,
						Description: "Event kinds to include",
					},
					enumQueryParam("from", "Start at the oldest or newest page", []string{"start", "end"}),
				)...),
			Responses: append(
				[]ResponseSpec{
					{Status: 200, Description: "Case event page with filtered totals", Body: cases.EventsPage{}},
				},
				errors...),
		},
		{
			Method:      http.MethodGet,
			Path:        "/api/cases/stream",
			OperationID: "streamCases",
			Summary:     "Stream case revision changes",
			Tags:        []string{casesTag},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			AppAccess:   AppAccessDenied,
			Parameters:  withProfileSelector(),
			Responses: append(
				[]ResponseSpec{
					{
						Status:      200,
						Description: "Case identifiers and revisions without content",
						Body:        cases.Change{},
						ContentType: specContentTypeEventStream,
					},
				},
				errors...),
		},
	}
}
