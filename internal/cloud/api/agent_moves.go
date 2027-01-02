// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

func (r *controlRoutes) registerAgentMoves(mux *http.ServeMux) {
	const path = "POST /v1/computers/{id}/agent-instance-moves/"
	actions := []string{
		remoteproto.AgentMovePreflight,
		remoteproto.AgentMoveReserve, remoteproto.AgentMoveConfirm,
		remoteproto.AgentMoveActivate, remoteproto.AgentMoveRelease,
	}
	for _, action := range actions {
		mux.HandleFunc(path+action, func(w http.ResponseWriter, req *http.Request) {
			var input remoteproto.AgentMoveRequest
			body, ok := r.decode(w, req, &input, false)
			if !ok {
				return
			}
			r.computerKeyRequest(w, req, body, func(computer store.ControlComputer, proof control.ComputerRequestAuth) {
				r.changeAgentMove(w, req, computer, proof, control.DevicePrincipal{}, action, input)
			})
		})
	}
	// remoteproto.AgentMoveRestore as a literal: the phone route check reads patterns from the source.
	mux.Handle("POST /v1/computers/{id}/agent-instance-moves/restore-here", r.device(r.restoreAgentMove))
	mux.HandleFunc("POST /v1/agent-instance-moves/read", r.readAgentMove)
}

func (r *controlRoutes) restoreAgentMove(w http.ResponseWriter, req *http.Request, principal control.DevicePrincipal) {
	var input remoteproto.AgentMoveRequest
	body, ok := r.decode(w, req, &input, false)
	if !ok {
		return
	}
	ctx, cancel := controlContext(req)
	defer cancel()
	computer, err := r.config.Service.ComputerIdentity(ctx, remoteproto.ComputerID(req.PathValue("id")))
	if err != nil {
		r.fail(w, req, err)
		return
	}
	proof, err := r.computerProof(req, computer.Key, body)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	r.changeAgentMove(w, req, computer, proof, principal, remoteproto.AgentMoveRestore, input)
}

func (r *controlRoutes) changeAgentMove(
	w http.ResponseWriter, req *http.Request, computer store.ControlComputer, proof control.ComputerRequestAuth,
	principal control.DevicePrincipal, action string, input remoteproto.AgentMoveRequest,
) {
	ctx, cancel := controlContext(req)
	defer cancel()
	result, err := r.config.Service.ChangeAgentMove(ctx, computer, proof, principal, action, input)
	if conflict, ok := errors.AsType[*control.AgentMoveConflict](err); ok {
		WriteJSON(w, http.StatusConflict, ErrorResponse{
			Code: remoteproto.AgentMoveSuperseded, Error: "Another computer owns this agent.",
			Details: map[string]any{"computer_id": conflict.ID, "computer_name": conflict.Name},
		})
		return
	}
	r.respond(w, req, http.StatusOK, result, err)
}

// POST keeps the token out of request URLs. This endpoint never changes an agent.
func (r *controlRoutes) readAgentMove(w http.ResponseWriter, req *http.Request) {
	w.Header().Set(cacheControl, noStore)
	var ref remoteproto.AgentMoveRef
	if _, ok := r.decode(w, req, &ref, false); !ok {
		return
	}
	ctx, cancel := controlContext(req)
	defer cancel()
	result, err := r.config.Service.ReadAgentMove(ctx, ref)
	r.respond(w, req, http.StatusOK, result, err)
}
