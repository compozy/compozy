package core

import (
	"cmp"
	"encoding/base64"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

func credentialDate(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
func credentialFields(fields []credential.Field) []contract.CredentialGrantField {
	out := make([]contract.CredentialGrantField, len(fields))
	for i, f := range fields {
		out[i] = contract.CredentialGrantField{Item: f.Item, Label: f.Label, Kind: f.Kind}
	}
	return out
}
func CredentialGrantPayload(g *credential.Grant) *contract.CredentialGrant {
	if g == nil {
		return nil
	}
	return &contract.CredentialGrant{
		GrantID:   g.GrantID,
		RequestID: g.RequestID,
		SessionID: g.SessionID,
		Profile:   g.Profile,
		Scope:     g.Scope,
		State:     g.State,
		Fields:    credentialFields(g.Fields),
		Uses:      g.Uses,
		CreatedAt: g.CreatedAt,
		ExpiresAt: g.ExpiresAt,
	}
}
func (h *BaseHandlers) credentialDecider(c *gin.Context, by string) contract.CredentialDecider {
	kind, id, _ := strings.Cut(by, ":")
	d := contract.CredentialDecider{Kind: kind}
	switch kind {
	case "approver":
		d.KeyID = id
		if k, err := h.Credentials.LookupKey(c.Request.Context(), id); err == nil {
			d.DeviceID = string(k.Key.DeviceID)
			d.Name = k.Name
		}
	case credential.ActorOperator:
		d.DeviceID = cmp.Or(id, credential.LocalDeviceID)
		if id != "" {
			if name, err := h.Credentials.DeviceName(c.Request.Context(), remoteproto.DeviceID(id)); err == nil {
				d.Name = name
			}
		}
	}
	return d
}
func (h *BaseHandlers) credentialPayload(c *gin.Context, r credential.Request, full bool) contract.CredentialRequest {
	out := contract.CredentialRequest{
		RequestID:       r.RequestID,
		SessionID:       r.SessionID,
		ParentSessionID: r.ParentSessionID,
		WorkspaceID:     r.WorkspaceID,
		Profile:         r.Profile,
		Agent:           r.Agent,
		Status:          r.Status,
		Reason:          r.Reason,
		CreatedAt:       r.CreatedAt,
		ExpiresAt:       r.ExpiresAt,
		DecidedAt:       credentialDate(r.DecidedAt),
		Grant:           CredentialGrantPayload(r.Grant),
	}
	if r.DecidedBy != "" {
		out.DecidedBy = new(h.credentialDecider(c, r.DecidedBy))
	}
	if full || r.Status == credential.RequestPending {
		out.Subject = base64.RawURLEncoding.EncodeToString(r.Subject)
		out.OfferedSeconds = new(h.Credentials.OfferedSeconds(r))
	}
	return out
}
func credentialDevice(a credential.Actor, k credential.Approver) contract.CredentialApprover {
	out := contract.CredentialApprover{
		KeyID:       k.Key.KeyID,
		DeviceID:    string(k.Key.DeviceID),
		Name:        k.Name,
		Kind:        string(k.Kind),
		State:       k.State,
		ThisDevice:  k.Key.DeviceID == a.DeviceID,
		CreatedAt:   k.CreatedAt,
		ConfirmedAt: credentialDate(k.ConfirmedAt),
		LastUsedAt:  credentialDate(k.LastUsedAt),
		ConfirmedBy: k.ConfirmedBy,
	}
	if k.State == credential.ApproverPending {
		out.ExpiresAt = &k.ExpiresAt
		out.Code = remoteproto.ComparisonCode(k.Subject)
		out.Subject = base64.RawURLEncoding.EncodeToString(k.Subject)
	}
	return out
}
func (h *BaseHandlers) credentialSigningContext(c *gin.Context) {
	_, a, ok := h.credentialCaller(c, false)
	if !ok {
		return
	}
	s, err := h.Credentials.Context(c.Request.Context())
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	out := contract.CredentialSigningContextResponse{
		AuthorityID:     s.AuthorityID,
		ComputerName:    s.ComputerName,
		DeviceID:        string(a.DeviceID),
		ServerTime:      s.ServerTime,
		Admission:       s.State,
		MaxGrantSeconds: s.MaxGrantSeconds,
		ActiveApprovers: s.Active,
		ThisDevice:      []contract.CredentialSigningKey{},
	}
	for _, k := range s.Keys {
		if k.Key.DeviceID == a.DeviceID {
			out.ThisDevice = append(
				out.ThisDevice,
				contract.CredentialSigningKey{
					KeyID:        k.Key.KeyID,
					Kind:         string(k.Kind),
					State:        k.State,
					Origin:       k.Key.Origin,
					RPID:         k.Key.RPID,
					CredentialID: k.Key.CredentialID,
				},
			)
		}
	}
	c.JSON(200, out)
}
func (h *BaseHandlers) credentialApprovers(c *gin.Context) {
	_, a, ok := h.credentialCaller(c, false)
	if !ok {
		return
	}
	s, err := h.Credentials.Context(c.Request.Context())
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	out := contract.CredentialApproversResponse{Approvers: []contract.CredentialApprover{}}
	for _, k := range s.Keys {
		out.Approvers = append(out.Approvers, credentialDevice(a, k))
	}
	c.JSON(200, out)
}
func (h *BaseHandlers) credentialChallenge(c *gin.Context) {
	_, a, ok := h.credentialCaller(c, false)
	if !ok {
		return
	}
	var req contract.CredentialChallengeRequest
	if decodeStrictJSONBody(c, &req) != nil {
		RespondCredentialError(c, credential.ErrApprovalInvalid)
		return
	}
	reg, expires, err := h.Credentials.Challenge(c.Request.Context(), a, remoteproto.DeviceKind(req.Kind))
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.JSON(201, contract.CredentialChallengeResponse{Registration: reg, ExpiresAt: expires})
}
func (h *BaseHandlers) credentialApprover(c *gin.Context) {
	_, a, ok := h.credentialCaller(c, false)
	if !ok {
		return
	}
	id, ctx := c.Param("id"), c.Request.Context()
	var k credential.Approver
	var err error
	status := 200
	switch {
	case c.Request.Method == "DELETE":
		if err := h.Credentials.RemoveApprover(ctx, a, id); err != nil {
			RespondCredentialError(c, err)
			return
		}
		c.Status(204)
		return
	case id == "":
		var req contract.AddCredentialApproverRequest
		if decodeStrictJSONBody(c, &req) != nil {
			RespondCredentialError(c, credential.ErrApprovalInvalid)
			return
		}
		k, err = h.Credentials.AddApprover(
			ctx,
			a,
			credential.ApproverInput{
				Name:         req.Name,
				Registration: req.Registration,
				WebAuthn:     req.WebAuthn,
				JWS:          req.JWS,
			},
		)
		status = 201
	default:
		var req contract.ConfirmCredentialApproverRequest
		if decodeStrictJSONBody(c, &req) != nil {
			RespondCredentialError(c, credential.ErrApprovalInvalid)
			return
		}
		k, err = h.Credentials.ConfirmApprover(ctx, a, id, req.Code, req.Proof)
	}
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.JSON(status, contract.CredentialApproverResponse{Approver: credentialDevice(a, k)})
}
