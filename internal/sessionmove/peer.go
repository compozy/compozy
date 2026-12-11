package sessionmove

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const PeerPath = "/api/session-moves/peer"

const (
	peerActivate      = "activate"
	peerAddProject    = "add-project"
	peerAdmit         = "admit"
	peerChainLocation = "chain-location"
	peerCheckTarget   = "check-target"
	peerComplete      = "complete"
	peerDecide        = "decide"
	peerDismiss       = "dismiss"
	peerExport        = "export"
	peerInspect       = "inspect"
	peerJournal       = "journal"
	peerListOpen      = "list-open"
	peerPayload       = "payload"
	peerPrepare       = "prepare"
	peerProgress      = "progress"
	peerReconfirm     = "reconfirm"
)

type Identity struct {
	session.MoveComputer
	AccountID string
	Plan      string
}

type PeerRequest struct {
	Protocol     string `json:"protocol"`
	ControllerID string `json:"controller_computer_id"`
}

type InspectRequest struct {
	PeerRequest
	SessionID string `json:"session_id"`
	RequestID string `json:"request_id,omitempty"`
}

type CheckTargetRequest struct {
	PeerRequest
	session.MoveTargetCheck
}

type AdmitRequest struct {
	PeerRequest
	Source    session.MoveIdentity  `json:"source"`
	Admission session.MoveAdmission `json:"admission"`
}

type ExportRequest struct {
	PeerRequest
	Attempt       int64 `json:"attempt"`
	SelfContained bool  `json:"self_contained"`
}

type ProgressRequest struct {
	PeerRequest
	Attempt int64  `json:"attempt"`
	Step    string `json:"step"`
}

type DecideRequest struct {
	PeerRequest
	Decision        string                      `json:"decision"`
	PreparedReceipt session.MovePreparedReceipt `json:"prepared_receipt,omitzero"`
	ErrorCode       string                      `json:"error_code,omitempty"`
	ErrorMessage    string                      `json:"error_message,omitempty"`
}

type DecisionResponse struct {
	Decision string `json:"decision"`
	KID      string `json:"kid"`
	Token    string `json:"token"`
}

type DecisionDelivery struct {
	PeerRequest
	Token string `json:"token"`
}

type CompleteRequest struct {
	PeerRequest
	session.MoveActivationReceipt
}

type Inspection struct {
	session.MoveSourceInspection
	SigningKID string `json:"source_signing_kid"`
}

type Journal struct {
	Row   store.SessionMove                   `json:"row"`
	Facts contract.ComputerMoveStatusResponse `json:"facts"`
}

type Peer struct {
	Service  *session.MoveService
	Identity func() Identity
}

func (p *Peer) Dispatch(
	ctx context.Context, operation, id string, grant session.MoveGrant, body io.Reader,
) (any, error) {
	if p == nil || p.Service == nil {
		return nil, refusal("move_target_not_admitting", "The computer is not ready for session moves.")
	}
	switch operation {
	case peerChainLocation, peerJournal, peerListOpen:
		return p.readMove(ctx, operation, id)
	}
	local := p.Identity()
	if local.AccountID == "" || local.ComputerID == "" {
		return nil, refusal(
			"move_requires_linked_computer",
			"This computer must be linked to your account to move sessions.",
		)
	}
	if !grant.Local && grant.AccountID != local.AccountID {
		return nil, refusal("move_scope_missing", "The controller belongs to another account.")
	}
	switch operation {
	case peerInspect, peerAdmit, peerReconfirm, peerDismiss, peerExport, peerProgress, peerDecide, peerComplete:
		return p.dispatchMoveSource(ctx, operation, id, local, grant, body)
	default:
		return p.dispatchMoveTarget(ctx, operation, id, local, body)
	}
}

func (p *Peer) readMove(ctx context.Context, operation, id string) (any, error) {
	switch operation {
	case peerChainLocation:
		return p.chainLocation(ctx, id)
	case peerJournal:
		row, err := p.Service.Journal(ctx, id)
		if err != nil {
			return nil, err
		}
		return journalView(&row), nil
	case peerListOpen:
		rows, err := p.Service.ListPeerMoves(ctx)
		if err != nil {
			return nil, err
		}
		result := make([]Journal, 0, len(rows))
		for i := range rows {
			result = append(result, journalView(&rows[i]))
		}
		return result, nil
	}
	return nil, session.ErrMoveNotFound
}

func (p *Peer) dispatchMoveSource(
	ctx context.Context, operation, id string, local Identity, grant session.MoveGrant, body io.Reader,
) (any, error) {
	switch operation {
	case peerInspect:
		return p.inspectMoveSource(ctx, local, body)
	case peerAdmit:
		in, err := decodePeer[AdmitRequest](body)
		if err != nil {
			return nil, err
		}
		if in.Source.ComputerID != local.ComputerID || in.Admission.Protocol != in.Protocol {
			return nil, session.ErrMoveConflict
		}
		row, err := p.Service.Admit(ctx, session.MoveAdmitInput{MoveID: id, AccountID: local.AccountID,
			ControllerID: in.ControllerID, Source: in.Source, Admission: in.Admission, Grant: grant})
		return journalView(&row), err
	case peerReconfirm:
		in, err := decodePeer[ReconfirmRequest](body)
		if err != nil {
			return nil, err
		}
		row, err := p.Service.Reconfirm(ctx, id, in.ControllerID, in.MoveWriterConfirmation, grant)
		if err != nil {
			return nil, err
		}
		return journalView(&row), nil
	case peerDismiss:
		in, err := decodePeer[DismissRequest](body)
		if err != nil {
			return nil, err
		}
		err = p.Service.Dismiss(ctx, in.SessionID, id)
		return contract.DismissComputerMoveResponse{Status: "dismissed"}, err
	case peerExport:
		in, err := decodePeer[ExportRequest](body)
		if err != nil {
			return nil, err
		}
		return p.Service.Export(ctx, id, in.ControllerID, in.Attempt, in.SelfContained)
	case peerProgress:
		in, err := decodePeer[ProgressRequest](body)
		if err != nil {
			return nil, err
		}
		return struct{}{}, p.Service.Progress(ctx, id, in.ControllerID, in.Step, in.Attempt)
	case peerDecide:
		return p.decideMoveSource(ctx, id, body)
	case peerComplete:
		in, err := decodePeer[CompleteRequest](body)
		if err != nil {
			return nil, err
		}
		if in.MoveID != id {
			return nil, session.ErrMoveConflict
		}
		return struct{}{}, p.Service.Complete(ctx, in.MoveActivationReceipt, in.ControllerID)
	default:
		return nil, session.ErrMoveNotFound
	}
}

func (p *Peer) decideMoveSource(ctx context.Context, id string, body io.Reader) (any, error) {
	in, err := decodePeer[DecideRequest](body)
	if err != nil {
		return nil, err
	}
	token, err := p.Service.Decide(ctx, id, session.MoveDecisionInput{
		Decision:        in.Decision,
		ControllerID:    in.ControllerID,
		ErrorCode:       in.ErrorCode,
		ErrorMessage:    in.ErrorMessage,
		PreparedReceipt: in.PreparedReceipt,
	})
	if err != nil {
		return nil, err
	}
	signed, err := remoteproto.ReadMoveDecisionHint(token)
	return DecisionResponse{Decision: signed.Decision, KID: signed.Kid, Token: token}, err
}

func (p *Peer) inspectMoveSource(ctx context.Context, local Identity, body io.Reader) (Inspection, error) {
	in, err := decodePeer[InspectRequest](body)
	if err != nil {
		return Inspection{}, err
	}
	inspection, err := p.Service.Inspect(ctx, in.SessionID, in.RequestID)
	if err != nil {
		return Inspection{}, err
	}
	kid, err := p.Service.SourceSigningKeyID(
		ctx,
		session.MoveIdentity{MoveComputer: local.MoveComputer, SessionID: in.SessionID},
		local.AccountID,
	)
	return Inspection{MoveSourceInspection: inspection, SigningKID: kid}, err
}

func (p *Peer) dispatchMoveTarget(
	ctx context.Context, operation, id string, local Identity, body io.Reader,
) (any, error) {
	switch operation {
	case peerCheckTarget:
		in, err := decodePeer[CheckTargetRequest](body)
		if err != nil {
			return nil, err
		}
		if in.Target.ComputerID != local.ComputerID || in.AccountID != local.AccountID {
			return nil, session.ErrMoveConflict
		}
		return p.Service.CheckTarget(ctx, &in.MoveTargetCheck)
	case peerAddProject:
		return p.addProject(ctx, body)
	case peerActivate, decisionAbort:
		in, err := decodePeer[DecisionDelivery](body)
		if err != nil {
			return nil, err
		}
		if operation == peerActivate {
			return p.Service.Activate(ctx, id, in.Token, in.ControllerID)
		}
		return struct{}{}, p.Service.Abort(ctx, id, in.Token, in.ControllerID, local.ComputerID, local.AccountID)
	default:
		return nil, session.ErrMoveNotFound
	}
}

func decodePeer[T any](body io.Reader) (T, error) {
	var input T
	var envelope PeerRequest
	data, err := io.ReadAll(io.LimitReader(body, manifestLimit+1))
	if err != nil || len(data) > manifestLimit || json.Unmarshal(data, &envelope) != nil ||
		json.Unmarshal(data, &input) != nil {
		return input, refusal("invalid_request", "Invalid peer move request.")
	}
	if _, err := remoteproto.MoveProtocol(envelope.Protocol); err != nil {
		return input, err
	}
	if envelope.ControllerID == "" {
		return input, refusal("invalid_request", "The controller computer id is required.")
	}
	return input, nil
}

type PeerRoute struct {
	Method, Path, Operation string
	Scopes                  []remoteproto.Scope
}

func PeerRoutes() []PeerRoute {
	return []PeerRoute{
		{http.MethodPost, "/inspect", peerInspect, nil},
		{http.MethodPost, "/check-target", peerCheckTarget, []remoteproto.Scope{remoteproto.ScopeFilesW}},
		{http.MethodPost, "/add-project", peerAddProject, addProjectScopes},
		{http.MethodGet, "/list-open", peerListOpen, nil},
		{http.MethodGet, "/:move_id", peerJournal, nil},
		{http.MethodGet, "/:move_id/chain-location", peerChainLocation, nil},
		{
			http.MethodPost,
			"/:move_id/admit",
			peerAdmit,
			[]remoteproto.Scope{remoteproto.ScopeTerminal, remoteproto.ScopeFilesW},
		},
		{
			http.MethodPost,
			"/:move_id/reconfirm",
			peerReconfirm,
			[]remoteproto.Scope{remoteproto.ScopeTerminal, remoteproto.ScopeFilesW},
		},
		{http.MethodPost, "/requests/:request_id/dismiss", peerDismiss, nil},
		{http.MethodPost, "/:move_id/progress", peerProgress, nil},
		{http.MethodPost, "/:move_id/export", peerExport, []remoteproto.Scope{remoteproto.ScopeFilesW}},
		{http.MethodGet, "/:move_id/payload", peerPayload, []remoteproto.Scope{remoteproto.ScopeFilesR}},
		{http.MethodPost, "/:move_id/prepare", peerPrepare, []remoteproto.Scope{remoteproto.ScopeFilesW}},
		{
			http.MethodPost,
			"/:move_id/decide",
			peerDecide,
			[]remoteproto.Scope{remoteproto.ScopeTerminal, remoteproto.ScopeFilesW},
		},
		{http.MethodPost, "/:move_id/activate", peerActivate, []remoteproto.Scope{remoteproto.ScopeFilesW}},
		{http.MethodPost, "/:move_id/abort", decisionAbort, []remoteproto.Scope{remoteproto.ScopeFilesW}},
		{http.MethodPost, "/:move_id/complete", peerComplete, []remoteproto.Scope{remoteproto.ScopeFilesW}},
	}
}
