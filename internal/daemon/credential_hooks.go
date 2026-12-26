package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/hooks"
)

func publishCredentialHook(ctx context.Context, state *bootState, change credential.Change) {
	if state.hookDispatcher == nil {
		return
	}
	var p hooks.CredentialPayload
	var fields []credential.Field
	switch {
	case change.Request != nil:
		r := change.Request
		p.Event = hooks.HookCredentialDecided
		if r.Status == credential.RequestPending {
			p.Event = hooks.HookCredentialRequested
		}
		p.SessionID, p.WorkspaceID, p.ProfileID = r.SessionID, r.WorkspaceID, r.ProfileID
		p.RequestID, p.Result, fields = r.RequestID, r.Status, r.Fields
		if r.Grant != nil {
			p.GrantID, p.Scope = r.Grant.GrantID, r.Grant.Scope
		}
	case change.Use != nil:
		u := change.Use
		p.Event = hooks.HookCredentialUsed
		p.SessionID, p.WorkspaceID, p.ProfileID = u.SessionID, u.WorkspaceID, u.ProfileID
		p.UseID, p.GrantID, p.Scope, p.Result, fields = u.UseID, u.GrantID, u.Scope, u.Result, u.Fields
	default:
		return
	}
	p.Fields = make([]hooks.CredentialField, len(fields))
	for i, f := range fields {
		p.Fields[i] = hooks.CredentialField{Item: f.Item, Field: f.Label}
	}
	if err := state.hookDispatcher.DispatchCredential(ctx, p); err != nil {
		state.logger.WarnContext(ctx, "credential hook dispatch failed", "event", p.Event, "session_id", p.SessionID)
	}
}
