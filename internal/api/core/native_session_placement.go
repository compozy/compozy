package core

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/gin-gonic/gin"
)

// NativeSessionPlacement travels inside the signed input. Only the receiving host supplies Owner.
type NativeSessionPlacement struct {
	Placed        *contract.SessionPlacementInput `json:"placed"`
	ReservationID string                          `json:"reservation_id,omitempty"`
	Owner         string                          `json:"-"`
}

const (
	nativeInvalidReservation = "invalid_reservation"
	nativeAutomaticLimit     = toolspkg.ErrorCode(computers.AutomaticLimitReached)
)

type nativePlacementKey struct{}

func NativeSessionPlacementFrom(ctx context.Context) (NativeSessionPlacement, bool) {
	p, ok := ctx.Value(nativePlacementKey{}).(NativeSessionPlacement)
	return p, ok
}

// Verify the original input before removing the private fields from the public tool call.
func bindNativePlacement(c *gin.Context, id toolspkg.ToolID, req *contract.ToolInvokeRequest) bool {
	if id != toolspkg.ToolIDSessionCreate {
		return true
	}
	var fields map[string]jsontext.Value
	if json.Unmarshal(req.Input, &fields) != nil || fields["placed"] == nil && fields["reservation_id"] == nil {
		return true
	}
	var p NativeSessionPlacement
	if err := json.Unmarshal(req.Input, &p); err != nil || p.Placed == nil || p.Placed.Reason == "named" ||
		fields["computer"] != nil || strings.TrimSpace(req.ToolCallID) == "" {
		invalidComputerBody(c)
		return false
	}
	if !validHostPlacement(c, &contract.CreateSessionRequest{Placed: p.Placed, ReservationID: p.ReservationID}) {
		return false
	}
	owner, ok := requireHostOperator(c, remoteproto.ScopeSessions, false)
	if !ok {
		return false
	}
	p.Owner = owner
	delete(fields, "placed")
	delete(fields, "reservation_id")
	input, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		invalidComputerBody(c)
		return false
	}
	req.Input = input
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), nativePlacementKey{}, p))
	return true
}

func nativeCreateKey(scope toolspkg.Scope, id string) sessionCreateKey {
	return sessionCreateKey{profileID: scope.ProfileID, nativeSender: "native:" + scope.SenderKey(), id: id}
}

// PlaceNativeSession keeps the native caller's authority while using the HTTP and UDS placement loop.
func (h *BaseHandlers) PlaceNativeSession(ctx context.Context, scope toolspkg.Scope,
	request contract.CreateSessionRequest, profile string, reach func(remoteproto.ComputerID) bool,
	send func(context.Context, remoteproto.ComputerID, *contract.CreateSessionRequest) (toolspkg.ToolResult, error),
) (toolspkg.ToolResult, error) {
	// A generated ID protects the send, but the transport cannot reproduce it.
	suppliedID := strings.TrimSpace(request.IdempotencyKey) != ""
	if !suppliedID {
		request.IdempotencyKey = rand.Text()
	}
	key := nativeCreateKey(scope, request.IdempotencyKey)
	var result toolspkg.ToolResult
	var failure error
	err := h.placeAutoSession(
		ctx,
		key,
		autoSessionRequest{request: request, reach: reach},
		profile,
		func(
			ctx context.Context, d computers.PlacementDecision, placed *contract.CreateSessionRequest, replay bool,
		) placementAttempt {
			result, failure = send(ctx, d.Chosen.ComputerID, placed)
			if failure == nil {
				result.ComputerID = d.Chosen.ComputerID
				return placementAttempt{outcome: placementAccepted}
			}
			// A preparation failure leaves a fresh key free. A repeat must still contact the original target.
			remote := d.Chosen.ComputerID != computers.LocalID
			if remote && result.ComputerID == "" && !replay {
				return placementAttempt{}
			}
			e, ok := errors.AsType[*toolspkg.ToolError](failure)
			if (!remote || result.ComputerID != "") && ok && e.HTTPStatus > 0 &&
				e.HTTPStatus < http.StatusInternalServerError {
				if replay && e.HTTPStatus == http.StatusForbidden && e.Code == nativeInvalidReservation {
					return placementAttempt{outcome: placementStale}
				}
				if e.HTTPStatus == http.StatusConflict {
					switch e.Code {
					case nativeAutomaticLimit,
						hostExecutionOff,
						hostAgentMissing,
						hostProviderMissing,
						hostModelMissing,
						hostProjectMissing,
						hostNotPermitted,
						hostSkillMissing,
						hostMCPMissing,
						hostOnBattery,
						hostLowDisk,
						hostCPUBusy,
						hostMemoryBusy:
						return placementAttempt{refusal: computers.CandidateState(e.Code)}
					}
				}
				return placementAttempt{}
			}
			if !remote {
				return placementAttempt{}
			}
			message := uilocale.English.Format("native_placement_unconfirmed_without_key",
				map[string]string{placementComputerParam: d.Chosen.Name})
			uncertain := nativePlacementError(
				sessionCreateUnconfirmed,
				message,
				http.StatusServiceUnavailable,
				failure,
			)
			uncertain.Retryable = suppliedID
			failure = uncertain
			return placementAttempt{outcome: placementUnconfirmed}
		},
	)
	if err != nil {
		return toolspkg.ToolResult{}, nativeCreateError(err)
	}
	return result, failure
}

func nativeCreateError(err error) error {
	if expired, ok := errors.AsType[*placementReplayExpired](err); ok {
		message := uilocale.English.Format("native_placement_unconfirmed_without_key",
			map[string]string{placementComputerParam: expired.computer})
		return nativePlacementError(sessionCreateUnconfirmed, message, http.StatusServiceUnavailable, err)
	}
	if errors.Is(err, errSessionCreateKeyReused) {
		return nativePlacementError(
			deriveCodeIdempotencyConflict,
			"This tool call ID belongs to another request.",
			http.StatusConflict,
			err,
		)
	}
	return err
}

func nativePlacementError(code toolspkg.ErrorCode, message string, status int, cause error) *toolspkg.ToolError {
	e := toolspkg.NewToolError(code, toolspkg.ToolIDSessionCreate, message, cause)
	e.PublicMessage, e.HTTPStatus = message, status
	return e
}

// AcceptNativeSession replays a completed session before the ledger checks the grant.
// The callback records acceptance even when later result serialization fails.
func (h *BaseHandlers) AcceptNativeSession(ctx context.Context, scope toolspkg.Scope,
	request contract.CreateSessionRequest, p NativeSessionPlacement,
	create func(context.Context, store.ComputerPlacement, func(*session.Info)) (toolspkg.ToolResult, error),
	render func(*session.Info) (toolspkg.ToolResult, error),
) (toolspkg.ToolResult, error) {
	key := nativeCreateKey(scope, request.IdempotencyKey)
	remote := p.Owner != "local"
	if remote {
		key.deviceID = remoteproto.DeviceID(strings.TrimPrefix(p.Owner, "device:"))
	}
	info, _, settle, err := h.claimCreateResult(ctx, key, request, sessionCreateTTL(remote), true)
	if err != nil {
		return toolspkg.ToolResult{}, nativeCreateError(err)
	}
	if settle == nil {
		return render(info)
	}
	defer func() { settle(info, "") }()
	if remote && request.NewWorktree != nil {
		var cancel context.CancelFunc
		ctx, cancel = claimedWorktreeContext(ctx)
		defer cancel()
	}
	ledger, ok := h.Sessions.(hostSlotLedger)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("session slot ledger is unavailable")
	}
	ctx, release, err := ledger.BeginSlot(ctx, p.Owner, p.ReservationID, h.HostLimits().Effective)
	if errors.Is(err, session.ErrSlotReservation) {
		return toolspkg.ToolResult{}, nativePlacementError(
			nativeInvalidReservation,
			"The reservation is not valid.",
			http.StatusForbidden,
			err,
		)
	}
	if errors.Is(err, session.ErrAutomaticLimit) {
		return toolspkg.ToolResult{}, nativePlacementError(
			nativeAutomaticLimit,
			"This computer has no free automatic slot.",
			http.StatusConflict,
			err,
		)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	defer release()
	placement := h.createdPlacement(&contract.CreateSessionRequest{Placed: p.Placed}, materializedSessionWorktree{})
	if scope.RemoteCaller != nil {
		placement.FromComputerID = scope.RemoteCaller.ComputerID
	}
	return create(ctx, placement, func(created *session.Info) { info = created })
}
