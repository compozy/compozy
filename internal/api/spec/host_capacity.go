package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
)

func hostCapacityOperations() []OperationSpec {
	get := computerOperation(
		http.MethodGet,
		contract.HostLimitsPath,
		"getHostLimits",
		"Read the agent limits on this computer",
		nil,
		computerSuccess(http.StatusOK, "Agent limits", contract.HostLimitsResponse{}),
	)
	patch := computerOperation(
		http.MethodPatch,
		contract.HostLimitsPath,
		"patchHostLimits",
		"Set the automatic agent limit on this computer",
		contract.PatchHostLimitsRequest{},
		computerSuccess(http.StatusOK, "Updated agent limits", contract.HostLimitsResponse{}),
	)
	capacity := computerOperation(
		http.MethodPost,
		contract.HostCapacityPath,
		"readHostCapacity",
		"Check the requested project and runtime on this computer",
		contract.HostCapacityRequest{},
		computerSuccess(http.StatusOK, "Capacity and missing requirements", contract.HostCapacityResponse{}),
	)
	reserve := computerOperation(
		http.MethodPost,
		contract.HostReservationsPath,
		"reserveHostSlot",
		"Reserve one agent slot for a linked controller",
		contract.HostReservationRequest{},
		computerSuccess(http.StatusCreated, "Reserved agent slot", contract.HostReservationResponse{}),
	)
	for i := range reserve.Responses {
		if reserve.Responses[i].Status == http.StatusConflict {
			reserve.Responses[i] = computerSuccess(
				http.StatusConflict,
				"Computer cannot accept automatic work",
				contract.HostReservationConflict{},
			)
		}
	}
	release := computerOperation(
		http.MethodDelete,
		contract.HostReservationsPath+"/{id}",
		"releaseHostSlot",
		"Release an unused reservation on this computer",
		nil,
		computerSuccess(http.StatusNoContent, "Reservation released", nil),
	)
	release.Parameters = []ParameterSpec{pathParam("id", "Reservation ID")}
	return []OperationSpec{get, patch, capacity, reserve, release}
}
