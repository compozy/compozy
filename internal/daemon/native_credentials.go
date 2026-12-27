package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/credential"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) credentialToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	ready := func() bool { return n.deps.Sessions != nil && n.deps.Credentials != nil }
	common := n.sessionAwareAvailability(ready)
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDCredentialList: {
			call:         n.credentialTool,
			availability: n.sessionAwareAvailability(func() bool { return ready() && n.deps.CredentialSources != nil }),
		},
		toolspkg.ToolIDCredentialRequest: {
			call: n.credentialTool,
			availability: n.sessionAwareAvailability(
				func() bool { return ready() && n.deps.Terminals != nil && n.deps.Terminals() != nil },
			),
		},
		toolspkg.ToolIDCredentialStatus: {call: n.credentialTool, availability: common},
		toolspkg.ToolIDCredentialCancel: {call: n.credentialTool, availability: common},
	}
}

func (n *daemonNativeTools) credentialTool(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if scope.Operator || scope.SessionID == "" || scope.SessionID != req.SessionID || scope.AllProfiles ||
		scope.ProfileID == "" || (req.ToolID == toolspkg.ToolIDCredentialRequest && scope.WorkspaceID == "") {
		return toolspkg.ToolResult{}, credentialToolError(req.ToolID, credential.ErrSessionRequired)
	}
	actor, err := n.nativeTerminalActor(ctx, scope.WorkspaceID, scope.ProfileID, req)
	if err != nil {
		return toolspkg.ToolResult{}, credentialToolError(req.ToolID, credential.ErrSessionRequired)
	}
	caller := credential.Caller{SessionID: actor.SessionID, WorkspaceID: scope.WorkspaceID, ProfileID: actor.ProfileID}
	var result any
	switch req.ToolID {
	case toolspkg.ToolIDCredentialList:
		result, err = n.listCredentials(ctx, caller, req)
	case toolspkg.ToolIDCredentialRequest:
		result, err = n.requestCredential(ctx, caller, actor, req)
	case toolspkg.ToolIDCredentialStatus, toolspkg.ToolIDCredentialCancel:
		result, err = n.credentialStatus(ctx, caller, req)
	default:
		err = credential.ErrBindingInvalid
	}
	if err != nil {
		return toolspkg.ToolResult{}, credentialToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(result, "Credential result")
}

func credentialToolError(id toolspkg.ToolID, err error) error {
	if _, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		return err
	}
	if _, ok := errors.AsType[*terminalpkg.Error](err); ok {
		return terminalToolError(id, err)
	}
	typed, ok := errors.AsType[*credential.Error](err)
	if !ok {
		typed = credential.ErrSourceUnavailable
	}
	result := toolspkg.NewToolError(
		toolspkg.ErrorCode(typed.Code),
		id,
		typed.Message(),
		typed,
		toolspkg.ReasonCode(typed.Code),
	)
	result.HTTPStatus = typed.Status
	result.PublicMessage = typed.Message()
	return result
}

func (n *daemonNativeTools) listCredentials(
	ctx context.Context,
	c credential.Caller,
	req toolspkg.CallRequest,
) (any, error) {
	var in struct {
		Item string `json:"item"`
	}
	if err := decodeNativeInput(req, &in); err != nil {
		return nil, err
	}
	if in.Item != "" {
		fields, err := n.deps.CredentialSources.Fields(ctx, c.ProfileID, credential.Ref(in.Item))
		if err != nil {
			return nil, err
		}
		return core.CredentialFieldsPayload(fields), nil
	}
	items, err := n.deps.CredentialSources.Items(ctx, c.ProfileID)
	if err != nil {
		return nil, err
	}
	return core.CredentialItemsPayload(items), nil
}

func (n *daemonNativeTools) requestCredential(
	ctx context.Context,
	c credential.Caller,
	actor terminalpkg.Actor,
	req toolspkg.CallRequest,
) (any, error) {
	var in struct {
		contract.CreateCredentialRequest
		Duration string `json:"duration"`
	}
	if err := decodeNativeInput(req, &in); err != nil {
		return nil, err
	}
	if in.DurationSeconds != 0 {
		return nil, credential.ErrBindingInvalid
	}
	if in.Duration != "" {
		duration, err := time.ParseDuration(in.Duration)
		if err != nil || duration < 0 || duration%time.Second != 0 {
			return nil, credential.ErrBindingInvalid
		}
		in.DurationSeconds = int64(duration / time.Second)
	}
	input, err := core.CredentialRequestInput(ctx, n.deps.Terminals(), actor, c, in.CreateCredentialRequest)
	if err != nil {
		return nil, err
	}
	r, err := n.deps.Credentials.Request(ctx, c, input)
	if err != nil {
		return nil, err
	}
	return credentialResult(r), nil
}

type nativeCredentialResult struct {
	RequestID string    `json:"request_id,omitempty"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	GrantID   string    `json:"grant_id,omitempty"`
	Scope     string    `json:"scope,omitempty"`
	State     string    `json:"state,omitempty"`
	Next      string    `json:"next,omitempty"`
}

func credentialResult(r credential.Request) nativeCredentialResult {
	out := nativeCredentialResult{RequestID: r.RequestID, Status: r.Status, Reason: r.Reason, ExpiresAt: r.ExpiresAt}
	if r.Status == credential.RequestPending {
		out.Next = "End your turn if nothing else is left. CompozyOS wakes this session after the decision."
	}
	if g := r.Grant; g != nil {
		out.GrantID, out.Scope, out.State, out.ExpiresAt = g.GrantID, g.Scope, g.State, g.ExpiresAt
	}
	return out
}

func (n *daemonNativeTools) credentialStatus(
	ctx context.Context,
	c credential.Caller,
	req toolspkg.CallRequest,
) (any, error) {
	var in struct {
		RequestID string `json:"request_id"`
	}
	if err := decodeNativeInput(req, &in); err != nil {
		return nil, err
	}
	engine := n.deps.Credentials
	if req.ToolID == toolspkg.ToolIDCredentialCancel {
		r, err := engine.Cancel(ctx, c, in.RequestID)
		return credentialResult(r), err
	}
	if in.RequestID != "" {
		r, err := engine.Read(ctx, in.RequestID, c)
		return credentialResult(r), err
	}
	filter := credential.Filter{Session: c.SessionID, Profile: c.ProfileID, Limit: 100}
	pending, _, err := engine.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	requests := make([]nativeCredentialResult, len(pending))
	for i, r := range pending {
		requests[i] = credentialResult(r)
	}
	grants := []contract.CredentialGrant{}
	for {
		rows, err := engine.Grants(ctx, filter)
		if err != nil {
			return nil, err
		}
		for _, g := range rows[:min(len(rows), filter.Limit)] {
			grants = append(grants, *core.CredentialGrantPayload(&g))
		}
		if len(rows) <= filter.Limit {
			break
		}
		last := rows[filter.Limit-1]
		filter.Stamp, filter.Cursor = last.CreatedAt.Unix(), last.GrantID
	}
	return map[string]any{"requests": requests, "grants": grants}, nil
}
