package remoteclient

import (
	"cmp"
	"encoding/json/v2"
	"io"
	"net/http"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Failure is a typed transport or remote-host failure with a stable machine code.
type Failure struct {
	Status  int
	Code    string
	Message string
	Details map[string]string
}

func (f *Failure) Error() string { return f.Code }

const (
	CodePlanRequired   = "plan_required"
	CodeSessionExpired = "remote_session_expired"
)

var (
	// ErrOffline reports a computer that the client cannot reach through its route.
	ErrOffline = &Failure{
		Status: http.StatusServiceUnavailable, Code: "computer_offline", Message: "The computer is offline.",
	}
	// ErrHostedTLS reports a failed outer TLS handshake with the hosted edge.
	ErrHostedTLS = &Failure{
		Status:  http.StatusServiceUnavailable,
		Code:    "hosted_route_tls_failed",
		Message: remoteproto.HostedTLSFailureMessage,
	}
	// ErrSessionExpired reports a remote credential that is past its expiry.
	ErrSessionExpired = &Failure{
		Status: http.StatusUnauthorized, Code: CodeSessionExpired, Message: "The remote session has expired.",
	}
	// ErrPlanRequired reports a hosted route that the account plan does not allow.
	ErrPlanRequired = &Failure{
		Status: http.StatusPaymentRequired, Code: CodePlanRequired, Message: "Hosted route is part of Pro.",
	}
	// ErrIdentityMismatch reports a descriptor for a different computer at the route address.
	ErrIdentityMismatch = &Failure{
		Status: http.StatusBadGateway, Code: "route_identity_mismatch", Message: "Different computer at this address",
	}
	// ErrPinMismatch reports an inner TLS root that does not match the pinned root.
	// The client writes no inner HTTP byte when it returns this failure.
	ErrPinMismatch = &Failure{
		Status: http.StatusBadGateway, Code: "tls_pin_mismatch", Message: "The computer's TLS identity has changed.",
	}
	// ErrIncompatible reports a computer that shares no protocol version with this client.
	ErrIncompatible = &Failure{
		Status: http.StatusConflict, Code: "computer_incompatible", Message: "Update the computer to connect.",
	}
)

// ResponseFailure decodes the JSON error body of a remote-host response.
// A body that is not a JSON error object returns ErrOffline.
func ResponseFailure(response *http.Response) error {
	var failure struct {
		Code    string            `json:"code"`
		Message string            `json:"error"`
		Details map[string]string `json:"details"`
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxTunnelResponse), &failure); err != nil {
		return ErrOffline
	}
	return &Failure{
		Status: response.StatusCode, Code: cmp.Or(failure.Code, ErrOffline.Code),
		Message: cmp.Or(failure.Message, ErrOffline.Message), Details: failure.Details,
	}
}
