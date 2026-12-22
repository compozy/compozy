// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"

	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/push"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

// pushRelayLimit fits the largest valid relay: every envelope with a full-size JWE plus routing fields.
const pushRelayLimit = remoteproto.PushMaxEnvelopes*(remoteproto.PushMaxJWEBytes+512) + 8<<10

func (r *controlRoutes) registerPush(mux *http.ServeMux) {
	mux.Handle("PUT /v1/devices/self/push", r.device(r.registerPushDevice))
	mux.Handle("DELETE /v1/devices/self/push", r.device(r.unregisterPushDevice))
	mux.HandleFunc("POST /v1/computers/{id}/notifications", r.relayPush)
	mux.HandleFunc("GET /v1/computers/{id}/notifications/{event_id}", r.pushOutcome)
}

func (r *controlRoutes) registerPushDevice(
	w http.ResponseWriter,
	req *http.Request,
	principal control.DevicePrincipal,
) {
	var input remoteproto.PushRegistration
	if _, ok := r.decode(w, req, &input, false); !ok {
		return
	}
	ctx, cancel := controlContext(req)
	defer cancel()
	err := r.config.Push.Register(ctx, pushPrincipal(principal), input)
	r.pushRespond(w, req, http.StatusNoContent, nil, err)
}

func (r *controlRoutes) unregisterPushDevice(
	w http.ResponseWriter, req *http.Request, principal control.DevicePrincipal,
) {
	ctx, cancel := controlContext(req)
	defer cancel()
	err := r.config.Push.Unregister(ctx, pushPrincipal(principal))
	r.pushRespond(w, req, http.StatusNoContent, nil, err)
}

func (r *controlRoutes) relayPush(w http.ResponseWriter, req *http.Request) {
	var input remoteproto.PushRelayRequest
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, pushRelayLimit))
	if err != nil || json.Unmarshal(body, &input, json.RejectUnknownMembers(true)) != nil {
		r.fail(w, req, control.ErrInvalidInput)
		return
	}
	r.computerKeyRequest(w, req, body, func(computer store.ControlComputer, proof control.ComputerRequestAuth) {
		ctx, cancel := controlContext(req)
		defer cancel()
		if err := r.config.Service.ConsumeComputerProof(ctx, computer, proof); err != nil {
			r.fail(w, req, err)
			return
		}
		result, err := r.config.Push.Relay(ctx, computer, input)
		r.pushRespond(w, req, http.StatusAccepted, result, err)
	})
}

func (r *controlRoutes) pushOutcome(w http.ResponseWriter, req *http.Request) {
	r.computerKeyRequest(w, req, nil, func(computer store.ControlComputer, proof control.ComputerRequestAuth) {
		ctx, cancel := controlContext(req)
		defer cancel()
		if err := r.config.Service.ConsumeComputerProof(ctx, computer, proof); err != nil {
			r.fail(w, req, err)
			return
		}
		outcome, err := r.config.Push.Outcome(ctx, computer, req.PathValue("event_id"))
		r.pushRespond(w, req, http.StatusOK, outcome, err)
	})
}

func (r *controlRoutes) pushRespond(w http.ResponseWriter, req *http.Request, status int, data any, err error) {
	if failure, ok := errors.AsType[*push.Error](err); ok {
		WriteError(w, failure.Status, failure.Code, failure.Message)
		return
	}
	r.respond(w, req, status, data, err)
}

func pushPrincipal(principal control.DevicePrincipal) push.Principal {
	return push.Principal{
		AccountID: principal.AccountID, DeviceID: principal.DeviceID, JKT: principal.JKT,
		SessionID: principal.SessionID,
	}
}
