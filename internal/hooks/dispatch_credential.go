package hooks

import (
	"context"
	"errors"
	"slices"
)

type CredentialField struct {
	Item  string `json:"item"`
	Field string `json:"field"`
}

// Profile and workspace select the declarations. They are not part of the hook input.
type CredentialPayload struct {
	Event       HookEvent         `json:"event"`
	ProfileID   string            `json:"-"`
	WorkspaceID string            `json:"-"`
	SessionID   string            `json:"session_id"`
	RequestID   string            `json:"request_id,omitempty"`
	GrantID     string            `json:"grant_id,omitempty"`
	UseID       string            `json:"use_id,omitempty"`
	Fields      []CredentialField `json:"fields"`
	Scope       string            `json:"scope,omitempty"`
	Result      string            `json:"result"`
}

type CredentialObservationPatch struct{}

func (p CredentialPayload) cloneForAsync() CredentialPayload {
	p.Fields = slices.Clone(p.Fields)
	return p
}

func (p CredentialPayload) HookProfileID() string { return p.ProfileID }
func (p CredentialPayload) hookSessionContext() SessionContext {
	return SessionContext{ProfileID: p.ProfileID, WorkspaceID: p.WorkspaceID, SessionID: p.SessionID}
}

func credentialHookEventDescriptors() map[HookEvent]EventDescriptor {
	out := map[HookEvent]EventDescriptor{}
	for _, event := range []HookEvent{HookCredentialRequested, HookCredentialDecided, HookCredentialUsed} {
		out[event] = EventDescriptor{
			Event:         event,
			Family:        HookEventFamilyCredential,
			PayloadSchema: "CredentialPayload",
			PatchSchema:   "CredentialObservationPatch",
		}
	}
	return out
}

func (h *Hooks) DispatchCredential(ctx context.Context, p CredentialPayload) error {
	if p.Event.Family() != HookEventFamilyCredential {
		return errors.New("hooks: invalid credential event")
	}
	_, err := h.executeDispatch(ctx, p.Event, p, dispatchConfig[CredentialPayload, CredentialObservationPatch]{
		match: func(m HookMatcher, p CredentialPayload) bool { return matchStringField(m.WorkspaceID, p.WorkspaceID) },
		apply: applyNoop[CredentialPayload, CredentialObservationPatch],
	})
	return err
}
