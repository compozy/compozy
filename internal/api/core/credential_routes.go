package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

func RegisterCredentialRoutes(api gin.IRouter, h *BaseHandlers) {
	api.POST("/workspaces/:workspace_id/sessions/:session_id/credential-requests", h.createCredential)
	group := api.Group("/credentials")
	group.GET("/requests", h.credentialRequests)
	group.GET("/requests/:id", h.credentialRequest)
	group.POST("/requests/:id/approve", h.credentialRequest)
	group.POST("/requests/:id/deny", h.credentialRequest)
	group.POST("/requests/:id/cancel", h.credentialRequest)
	group.GET("/grants", h.credentialGrants)
	group.DELETE("/grants/:id", h.credentialRevoke)
	group.GET("/uses", h.credentialHistory)
	group.GET("/signing-context", h.credentialSigningContext)
	group.GET("/approvers", h.credentialApprovers)
	group.POST("/approvers/challenges", h.credentialChallenge)
	group.POST("/approvers", h.credentialApprover)
	group.POST("/approvers/:id/confirm", h.credentialApprover)
	group.DELETE("/approvers/:id", h.credentialApprover)
}

func RespondCredentialError(c *gin.Context, err error) {
	e, ok := errors.AsType[*credential.Error](err)
	if !ok {
		e = credential.ErrSourceUnavailable
	}
	details := make(map[string]string, len(e.Details))
	for k, v := range e.Details {
		details[k] = fmt.Sprint(v)
	}
	c.AbortWithStatusJSON(FailureStatus(c, e.Status, err), contract.ErrorPayload{
		Code: e.Code, Error: e.Message(), Details: details,
	})
}

func (h *BaseHandlers) credentialCaller(c *gin.Context, sessionOK bool) (credential.Caller, credential.Actor, bool) {
	return h.credentialScopedCaller(c, sessionOK, remoteproto.ScopeSessions)
}

func (h *BaseHandlers) credentialScopedCaller(
	c *gin.Context,
	sessionOK bool,
	scope remoteproto.Scope,
) (credential.Caller, credential.Actor, bool) {
	var caller credential.Caller
	var actor credential.Actor
	ctx := c.Request.Context()
	if _, app := AppTokenFromContext(ctx); app {
		RespondCredentialError(c, credential.ErrOperatorOnly)
		return caller, actor, false
	}
	p, remote := remotehost.PrincipalFromContext(ctx)
	switch {
	case hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) ||
		strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession)) != "":
		if !sessionOK || remote {
			RespondCredentialError(c, credential.ErrOperatorOnly)
			return caller, actor, false
		}
		a, ok := h.requireAgentCaller(c, "credential")
		if !ok {
			return caller, actor, false
		}
		s := a.Session
		run, err := h.Sessions.ActivePromptRun(ctx, s.ID)
		if err != nil || run.SessionID != s.ID || run.ProfileID != s.ProfileID || run.WorkspaceID != s.WorkspaceID ||
			run.RunID == "" ||
			run.Generation <= 0 {
			RespondCredentialError(c, credential.ErrSessionRequired)
			return caller, actor, false
		}
		caller = credential.Caller{SessionID: s.ID, WorkspaceID: s.WorkspaceID, ProfileID: s.ProfileID}
	case remote:
		if !p.Scopes[scope] || p.DeviceID == "" || p.DeviceID == credential.LocalDeviceID {
			RespondCredentialError(c, credential.ErrOperatorOnly)
			return caller, actor, false
		}
		actor = credential.Actor{DeviceID: p.DeviceID, Kind: p.Kind}
	default:
		actor = credential.Actor{DeviceID: credential.LocalDeviceID, LocalOperator: true}
	}
	if h.Credentials == nil {
		RespondCredentialError(c, credential.ErrSourceUnavailable)
		return caller, actor, false
	}
	return caller, actor, true
}

type credentialCwdResolver interface {
	CredentialCwd(context.Context, string, string, string, terminalpkg.Actor) (string, error)
}

// CredentialRequestInput gives HTTP and native calls the same destination and field bindings.
func CredentialRequestInput(
	ctx context.Context,
	manager TerminalProvider,
	actor terminalpkg.Actor,
	caller credential.Caller,
	req contract.CreateCredentialRequest,
) (credential.RequestInput, error) {
	input := credential.RequestInput{
		SessionID: caller.SessionID,
		Purpose:   req.Purpose,
		Duration:  time.Duration(req.DurationSeconds) * time.Second,
	}
	for _, b := range req.Credentials {
		input.Fields = append(
			input.Fields,
			credential.FieldBinding{Ref: credential.Ref(b.Ref), Env: b.Env, Stdin: b.Stdin, Prompt: b.Prompt},
		)
	}
	if req.TerminalID != "" {
		if req.Command != "" || req.Worktree != "" || req.Cwd != "" || len(req.Args)+len(req.Env) > 0 || req.Visible {
			return credential.RequestInput{}, credential.ErrBindingInvalid
		}
		input.Use.TerminalID = req.TerminalID
		return input, nil
	}
	resolver, ok := manager.(credentialCwdResolver)
	if !ok {
		return credential.RequestInput{}, credential.ErrBindingInvalid
	}
	cwd, err := resolver.CredentialCwd(ctx, caller.WorkspaceID, req.Worktree, req.Cwd, actor)
	if err != nil {
		return credential.RequestInput{}, err
	}
	input.Use.Command = &credential.Command{
		Command: req.Command,
		Args:    req.Args,
		Cwd:     cwd,
		Env:     req.Env,
		Visible: req.Visible,
	}
	return input, nil
}

func (h *BaseHandlers) createCredential(c *gin.Context) {
	caller, _, ok := h.credentialCaller(c, true)
	if !ok {
		return
	}
	if caller.SessionID == "" || caller.SessionID != c.Param("session_id") ||
		caller.WorkspaceID != c.Param("workspace_id") {
		RespondCredentialError(c, credential.ErrSessionRequired)
		return
	}
	var req contract.CreateCredentialRequest
	if decodeStrictJSONBody(c, &req) != nil || req.DurationSeconds < 0 ||
		req.DurationSeconds > int64((1<<63-1)/time.Second) {
		RespondCredentialError(c, credential.ErrBindingInvalid)
		return
	}
	var terminalActor terminalpkg.Actor
	if req.TerminalID == "" {
		terminalActor, ok = h.terminalActor(c, caller.WorkspaceID, caller.ProfileID, "credential.request")
		if !ok {
			return
		}
	}
	input, err := CredentialRequestInput(c.Request.Context(), h.Terminal, terminalActor, caller, req)
	if err != nil {
		if errors.Is(err, credential.ErrBindingInvalid) {
			RespondCredentialError(c, err)
		} else {
			h.respondTerminalError(c, err)
		}
		return
	}
	r, err := h.Credentials.Request(c.Request.Context(), caller, input)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	if r.RequestID == "" {
		c.JSON(
			200,
			contract.CreateCredentialResponse{
				Status: credential.RequestApproved,
				Grant:  CredentialGrantPayload(r.Grant),
			},
		)
		return
	}
	status := 200
	if r.Created {
		status = 201
	}
	c.JSON(status, contract.CreateCredentialResponse{Request: new(h.credentialPayload(c, r, false))})
}
func (h *BaseHandlers) credentialRequest(c *gin.Context) {
	cancel := strings.HasSuffix(c.FullPath(), "/cancel")
	read := c.Request.Method == http.MethodGet
	caller, actor, ok := h.credentialCaller(c, read || cancel)
	if !ok {
		return
	}
	ctx, id := c.Request.Context(), c.Param("id")
	var r credential.Request
	var err error
	switch {
	case read:
		r, err = h.Credentials.Read(ctx, id, caller)
	case cancel:
		r, err = h.Credentials.Cancel(ctx, caller, id)
	case strings.HasSuffix(c.FullPath(), "/deny"):
		r, err = h.Credentials.Deny(ctx, actor, id)
	default:
		var input contract.ApproveCredentialRequest
		if decodeStrictJSONBody(c, &input) != nil {
			RespondCredentialError(c, credential.ErrApprovalInvalid)
			return
		}
		r, err = h.Credentials.Approve(ctx, actor, id, input.Proof)
	}
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.JSON(200, contract.CredentialRequestResponse{Request: h.credentialPayload(c, r, read)})
}

func (h *BaseHandlers) credentialFilter(c *gin.Context, agent bool) (credential.Filter, bool) {
	caller, actor, ok := h.credentialCaller(c, agent)
	if !ok {
		return credential.Filter{}, false
	}
	f := credential.Filter{Session: c.Query("session"), Status: c.Query("status"), Limit: 100}
	if caller.SessionID != "" &&
		(c.Query("all_profiles") == trueValue || f.Session != "" && f.Session != caller.SessionID) {
		RespondCredentialError(c, credential.ErrNotFound)
		return f, false
	}
	if actor.Kind != remoteproto.DeviceKindMobile {
		scope, err := h.resolveProfileReadScope(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return f, false
		}
		f.Profile = scope.ProfileID
	}
	if caller.SessionID != "" {
		if f.Profile != caller.ProfileID {
			RespondCredentialError(c, credential.ErrNotFound)
			return f, false
		}
		f.Session = caller.SessionID
	} else {
		f.Children = true
	}
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 200 {
			RespondCredentialError(c, credential.ErrBindingInvalid)
			return f, false
		}
		f.Limit = v
	}
	if raw := c.Query("cursor"); raw != "" {
		stamp, id, ok := strings.Cut(raw, ".")
		n, err := strconv.ParseInt(stamp, 10, 64)
		if !ok || err != nil || id == "" {
			RespondCredentialError(c, credential.ErrBindingInvalid)
			return f, false
		}
		f.Stamp, f.Cursor = n, id
	}
	return f, true
}

func (h *BaseHandlers) credentialRequests(c *gin.Context) {
	f, ok := h.credentialFilter(c, true)
	if !ok {
		return
	}
	rows, recent, err := h.Credentials.List(c.Request.Context(), f)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	out := contract.CredentialRequestsResponse{
		Requests: []contract.CredentialRequest{},
		Recent:   []contract.CredentialRequest{},
	}
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[f.Limit-1]
		out.NextCursor = fmt.Sprintf("%d.%s", last.CreatedAt.Unix(), last.RequestID)
	}
	for _, r := range rows {
		out.Requests = append(out.Requests, h.credentialPayload(c, r, false))
	}
	for _, r := range recent {
		out.Recent = append(out.Recent, h.credentialPayload(c, r, false))
	}
	c.JSON(200, out)
}

func (h *BaseHandlers) credentialGrants(c *gin.Context) {
	f, ok := h.credentialFilter(c, true)
	if !ok {
		return
	}
	rows, err := h.Credentials.Grants(c.Request.Context(), f)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	out := contract.CredentialGrantsResponse{Grants: []contract.CredentialGrant{}}
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[f.Limit-1]
		out.NextCursor = fmt.Sprintf("%d.%s", last.CreatedAt.Unix(), last.GrantID)
	}
	for _, g := range rows {
		out.Grants = append(out.Grants, *CredentialGrantPayload(&g))
	}
	c.JSON(200, out)
}

func (h *BaseHandlers) credentialRevoke(c *gin.Context) {
	_, a, ok := h.credentialCaller(c, false)
	if !ok {
		return
	}
	if err := h.Credentials.Revoke(c.Request.Context(), a, c.Param("id")); err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.Status(204)
}

func (h *BaseHandlers) credentialHistory(c *gin.Context) {
	f, ok := h.credentialFilter(c, false)
	if !ok {
		return
	}
	if since := c.Query("since"); since != "" {
		t, err := time.Parse(time.RFC3339, since)
		if err != nil {
			RespondCredentialError(c, credential.ErrBindingInvalid)
			return
		}
		f.Since = t
	}
	rows, err := h.Credentials.History(c.Request.Context(), f)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	out := contract.CredentialUsesResponse{Uses: []contract.CredentialUse{}}
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[f.Limit-1]
		out.NextCursor = fmt.Sprintf("%d.%s", last.UsedAt.Unix(), last.UseID)
	}
	for _, u := range rows {
		out.Uses = append(
			out.Uses,
			contract.CredentialUse{
				UseID:       u.UseID,
				GrantID:     u.GrantID,
				SessionID:   u.SessionID,
				Fields:      credentialFields(u.Fields),
				Destination: u.Destination,
				ApprovedBy:  h.credentialDecider(c, u.ApprovedBy),
				Result:      u.Result,
				ErrorCode:   u.ErrorCode,
				UsedAt:      u.UsedAt,
			},
		)
	}
	c.JSON(200, out)
}
