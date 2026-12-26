package spec

import (
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
)

const (
	specAPINotificationsAttentionPath   = "/api/notifications/attention"
	specAPINotificationsAcknowledgePath = specAPINotificationsAttentionPath + "/acknowledge"

	specOperatorSurfaceDescription = "Operator surface"
)

func attentionNotificationOperations() []OperationSpec {
	parameters := withProfileScope(
		queryParam("receipt_profile", "Profile owning acknowledgement receipts, including aggregate reads", false),
		queryParam("workspace", "Home workspace scope; empty selects global tasks", false),
		boolQueryParam("all_workspaces", "Every project's tasks, matching an All projects Home overview"),
	)
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        specAPINotificationsAttentionPath,
			AppAccess:   AppAccessAllowed,
			OperationID: "listAttentionNotifications",
			Summary:     "List unread operator notifications across all workspaces and source profiles",
			Tags:        []string{specNotificationsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Parameters: append(slices.Clone(parameters), intQueryParam(
				"bell_page",
				"One-based page of 100 rows. Group failures by automation, profile and workspace. Omit for individual occurrences.",
			)),
			Responses: []ResponseSpec{
				{Status: 200, Description: "Exact counts and up to 100 rows. The snapshot includes every occurrence.",
					Body: contract.AttentionNotificationsResponse{}},
				{Status: 400, Description: "Invalid scope", Body: contract.ErrorPayload{}},
				{Status: 403, Description: specOperatorSurfaceDescription, Body: contract.ErrorPayload{}},
				{Status: 503, Description: "Notification source unavailable", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        specAPINotificationsAcknowledgePath,
			AppAccess:   AppAccessAllowed,
			OperationID: "acknowledgeAttentionNotifications",
			Summary:     "Acknowledge an exact notification snapshot",
			Tags:        []string{specNotificationsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: append(
				parameters,
				enumQueryParam("surface", "Snapshot owner (default bell)", []string{"bell", "home"}),
			),
			RequestBody: contract.AcknowledgeAttentionRequest{},
			Responses: []ResponseSpec{
				{
					Status:      204,
					Description: "Receipts committed atomically; bell layout-upgrade notices also acknowledged durably",
				},
				{Status: 400, Description: "Invalid snapshot request", Body: contract.ErrorPayload{}},
				{Status: 403, Description: specOperatorSurfaceDescription, Body: contract.ErrorPayload{}},
				{
					Status:      409,
					Description: "Snapshot expired or does not belong to this scope; refresh",
					Body:        contract.ErrorPayload{},
				},
				{Status: 503, Description: "Notification store unavailable", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
	}
}
