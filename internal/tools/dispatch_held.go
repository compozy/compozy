package tools

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Disposition distinguishes an approval from a pending action with no effect.
type Disposition string

const (
	DispositionGranted Disposition       = "granted"
	DispositionHeld    Disposition       = "held"
	ToolCallHeld       ToolCallEventKind = "tool_call.held"
)

type approvalDisposition struct {
	kind   Disposition
	ticket ApprovalTicket
}

// CanHoldApproval excludes synchronous callers that cannot return a pending result.
func (r CallRequest) CanHoldApproval() bool { return r.disposition != nil && r.replay == nil }

func (r *CallRequest) HoldApproval(ticket ApprovalTicket) error {
	if !r.CanHoldApproval() || ticket.ApprovalID == "" || ticket.ExpiresAt.IsZero() {
		return ErrApprovalInvalid
	}
	*r.disposition = approvalDisposition{kind: DispositionHeld, ticket: ticket}
	return nil
}

type approvedDispatch struct {
	digest string
	claim  func(context.Context, func() error) error
}

// DispatchApproved repeats admission and binds the durable claim to this invocation only.
func DispatchApproved(
	ctx context.Context,
	registry Registry,
	scope Scope,
	call CallRequest,
	claim func(context.Context, func() error) error,
) (ToolResult, error) {
	if claim == nil || scope.Operator || scope.RemoteCaller != nil || scope.SessionID == "" || registry == nil {
		return ToolResult{}, ErrApprovalInvalid
	}
	digest, err := HeldInputDigest(call.Input)
	if err != nil {
		return ToolResult{}, err
	}
	call.replay = &approvedDispatch{digest: digest, claim: claim}
	return registry.Call(ctx, scope, call)
}

// ApprovedDispatch reports a daemon reentry. Wire input cannot set this marker.
func (r CallRequest) ApprovedDispatch() bool { return r.replay != nil }

func (r CallRequest) verifyApprovedInput() error {
	if r.replay == nil {
		return nil
	}
	digest, err := HeldInputDigest(r.Input)
	if err != nil || digest != r.replay.digest {
		return errors.Join(ErrApprovalInvalid, err)
	}
	return nil
}

func (r *RuntimeRegistry) heldResult(
	ctx context.Context,
	target *dispatchTarget,
	req CallRequest,
	started time.Time,
) (ToolResult, error) {
	ticket := req.disposition.ticket
	data, err := json.Marshal(struct {
		State      string    `json:"state"`
		ApprovalID string    `json:"approval_id"`
		ExpiresAt  time.Time `json:"expires_at"`
	}{"awaiting_approval", ticket.ApprovalID, ticket.ExpiresAt})
	if err != nil {
		return ToolResult{}, err
	}
	const text = "This action needs approval. Continue with independent work. Do not repeat this call."
	result := ToolResult{
		Structured: data,
		Content:    []ToolContent{{Type: approvalFieldText, Text: text}},
		Bytes:      int64(len(text) + len(data)),
	}
	req.ApprovalLabel = "held"
	if target.audit != nil {
		target.audit.approvalID = ticket.ApprovalID
		target.audit.input = req.Input
	}
	if err := r.emit(
		ctx,
		target,
		req,
		ToolCallHeld,
		ToolEventData{StartedAt: started, Input: req.Input, Result: result},
	); err != nil {
		return ToolResult{}, err
	}
	return result, nil
}
