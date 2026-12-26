// Package computers owns the local controller's remote computer registry and connections.
package computers

import (
	"context"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

type Status string

const (
	Connected      Status = "connected"
	Connecting     Status = "connecting"
	Offline        Status = "offline"
	NeedsAttention Status = "needs_attention"
	NeedsPro       Status = "needs_pro"
	Incompatible   Status = "incompatible"
	Disabled       Status = "disabled"
)

const (
	DefaultWeight = config.DefaultComputerWeight
	PlanOK        = "ok"
	PlanLimited   = "limited"
)

type RemoveOptions struct {
	Unlink    bool
	Uninstall bool
}

type View struct {
	store.Computer
	Status      Status
	PlanState   string
	RouteInUse  *store.ComputerRoute
	RouteErrors map[string]string
	Scopes      []remoteproto.Scope
	Diagnosis   *Diagnosis
	Protocol    *remoteproto.ProtocolRange
}

type Diagnosis struct {
	Step    string
	Code    string
	Message string
	At      time.Time
}

type Account interface {
	IdentityLifetime() (context.Context, account.Installation)
	UseDevice(context.Context, func(context.Context, cloudclient.Credentials) error) error
}

type Cloud interface {
	Computers(context.Context, cloudclient.Credentials) ([]remoteproto.AccountComputer, error)
	ComputerGrant(
		context.Context,
		cloudclient.Credentials,
		remoteproto.ComputerID,
		remoteproto.RouteKind,
	) (string, error)
	UnlinkComputer(context.Context, remoteproto.ComputerID, cloudclient.Credentials) error
	RenameComputer(
		context.Context, cloudclient.Credentials, remoteproto.ComputerID, string,
	) (remoteproto.AccountComputer, error)
}

// ForwardResolver returns the loopback socket of an established SSH forward.
type ForwardResolver func(context.Context, store.ComputerRoute) (string, error)

// Failure is the shared remote failure type, so tunnel failures keep their identity here.
type Failure = remoteclient.Failure

const (
	CodeDeviceRevoked  = "device_revoked"
	CodePlanRequired   = remoteclient.CodePlanRequired
	CodeLeaseExpired   = "remote_entitlement_unavailable"
	CodeSessionExpired = remoteclient.CodeSessionExpired
)

var (
	ErrNotFound      = &Failure{Status: http.StatusNotFound, Code: "computer_not_found", Message: "Computer not found."}
	ErrRouteNotFound = &Failure{
		Status: http.StatusNotFound, Code: "computer_route_not_found", Message: "Learned route not found.",
	}
	ErrOffline = remoteclient.ErrOffline
	// ErrResponseTimeout reports a bridged request that timed out while the tunnel stayed open.
	// It is not a 504: on the prompt route, a 504 tells the Web UI that the daemon refused the prompt.
	// After a timeout, the remote computer can still have accepted the request.
	ErrResponseTimeout = &Failure{
		Status: http.StatusServiceUnavailable, Code: "computer_response_timeout",
		Message: "The computer did not respond in time.",
	}
	// ErrRequestFailed reports a bridged request that failed while the tunnel stayed open.
	ErrRequestFailed = &Failure{
		Status: http.StatusBadGateway, Code: "computer_request_failed",
		Message: "The computer did not complete the request.",
	}
	ErrHostedTLS      = remoteclient.ErrHostedTLS
	ErrSessionExpired = remoteclient.ErrSessionExpired
	ErrDisabled       = &Failure{
		Status: http.StatusConflict, Code: "computer_disabled", Message: "This computer is turned off here.",
	}
	ErrPlanRequired     = remoteclient.ErrPlanRequired
	ErrIdentityMismatch = remoteclient.ErrIdentityMismatch
	ErrPinMismatch      = remoteclient.ErrPinMismatch
	ErrIncompatible     = remoteclient.ErrIncompatible
	ErrClaimToken       = &Failure{
		Status: http.StatusBadRequest, Code: "claim_token_not_remote",
		Message: "Loop execution leases stay on the computer that owns them.",
	}
	ErrRouteNotRemote = &Failure{
		Status: http.StatusNotFound, Code: "route_not_remote", Message: "This route is available locally only.",
	}
)
