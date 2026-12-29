package core

import (
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

func RegisterCredentialSourceRoutes(api gin.IRouter, h *BaseHandlers) {
	const path = "/source"
	group := api.Group("/credentials")
	group.GET(path, h.credentialSourceStatus)
	group.PUT(path, h.putCredentialSource)
	group.DELETE(path, h.disconnectCredentialSource)
	group.POST(path+"/check", h.checkCredentialSource)
	group.GET("/items", h.credentialItems)
	group.GET("/items/fields", h.credentialItemFields)
}

func (h *BaseHandlers) sourceCaller(c *gin.Context, items bool) (string, credential.Actor, bool) {
	caller, actor, ok := h.credentialScopedCaller(c, items, remoteproto.ScopeAdmin)
	if !ok {
		return "", actor, false
	}
	if caller.SessionID == "" && !actor.LocalOperator && actor.Kind != remoteproto.DeviceKindDesktop &&
		actor.Kind != remoteproto.DeviceKindBrowser {
		RespondCredentialError(c, credential.ErrOperatorOnly)
		return "", actor, false
	}
	if h.CredentialSources == nil {
		RespondCredentialError(c, credential.ErrSourceUnavailable)
		return "", actor, false
	}
	all, err := parseBoolQuery(c, "all_profiles")
	if err != nil || all {
		RespondCredentialError(c, credential.ErrNotFound)
		return "", actor, false
	}
	profile, ok := h.sourceProfile(c, caller.ProfileID)
	if !ok {
		RespondCredentialError(c, credential.ErrNotFound)
		return "", actor, false
	}
	return profile, actor, true
}

// Cross-profile grants do not extend credential discovery. The global selection
// applies only if neither the request nor an active session selects a profile.
func (h *BaseHandlers) sourceProfile(c *gin.Context, id string) (string, bool) {
	name := strings.TrimSpace(c.Query("profile"))
	if h.Profiles == nil {
		if id == "" && name == "" {
			name = profileDefaultName
		}
		resolved, err := profileReadScopeWithoutService(id, name)
		return resolved.Scope.ProfileID, err == nil
	}
	resolved, err := h.profileService().Resolve(c.Request.Context(), profilepkg.ResolveInput{
		Flag: name, SessionProfileID: id, Lens: profilepkg.Lens{Kind: profilepkg.SelectionLensGlobal},
	})
	profile := resolved.Profile.ID
	return profile, err == nil && profile != "" && (id == "" || profile == id)
}

func sourcePayload(s credential.Connection) contract.CredentialSource {
	out := contract.CredentialSource{
		Revision: s.Revision, Kind: "onepassword", ConnectedAt: s.ConnectedAt, CheckedAt: s.CheckedAt,
		LastReadAt: credentialDate(s.LastReadAt), LastErrorCode: s.LastErrorCode,
		Vaults: make([]contract.CredentialVault, len(s.Vaults)),
	}
	for i, v := range s.Vaults {
		out.Vaults[i] = contract.CredentialVault(v)
	}
	return out
}

func (h *BaseHandlers) credentialSourceStatus(c *gin.Context) {
	profile, _, ok := h.sourceCaller(c, false)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	s, err := h.CredentialSources.Status(ctx, profile)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	state, err := h.Credentials.Context(ctx)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	out := contract.CredentialSourceResponse{Admission: state.State, ActiveApprovers: state.Active}
	if s.Revision != "" {
		out.Source = new(sourcePayload(s))
	}
	c.JSON(http.StatusOK, out)
}

func (h *BaseHandlers) putCredentialSource(c *gin.Context) {
	profile, actor, ok := h.sourceCaller(c, false)
	if !ok {
		return
	}
	var req contract.PutCredentialSourceRequest
	if decodeStrictJSONBody(c, &req) != nil {
		RespondCredentialError(c, credential.ErrBindingInvalid)
		return
	}
	if req.ResetApprovers && !actor.LocalOperator {
		RespondCredentialError(c, credential.ErrOperatorOnly)
		return
	}
	ctx := c.Request.Context()
	s, changes, err := h.CredentialSources.Connect(ctx, profile, credential.NewSecret(req.Token), req.ResetApprovers)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	for _, change := range changes {
		h.Credentials.Publish(ctx, change)
	}
	out := contract.PutCredentialSourceResponse{Source: sourcePayload(s), Warnings: []string{}}
	if s.WritePermission {
		out.Warnings = append(out.Warnings, "write_permission")
	}
	c.JSON(http.StatusOK, out)
}

func (h *BaseHandlers) disconnectCredentialSource(c *gin.Context) {
	profile, _, ok := h.sourceCaller(c, false)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	changes, err := h.CredentialSources.Disconnect(ctx, profile)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	for _, change := range changes {
		h.Credentials.Publish(ctx, change)
	}
	c.Status(http.StatusNoContent)
}

func (h *BaseHandlers) checkCredentialSource(c *gin.Context) {
	profile, _, ok := h.sourceCaller(c, false)
	if !ok {
		return
	}
	if c.Request.ContentLength != 0 && decodeStrictJSONBody(c, &struct{}{}) != nil {
		RespondCredentialError(c, credential.ErrBindingInvalid)
		return
	}
	s, err := h.CredentialSources.Check(c.Request.Context(), profile)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.CheckCredentialSourceResponse{Source: sourcePayload(s)})
}

func (h *BaseHandlers) credentialItems(c *gin.Context) {
	profile, _, ok := h.sourceCaller(c, true)
	if !ok {
		return
	}
	rows, err := h.CredentialSources.Items(c.Request.Context(), profile)
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.JSON(http.StatusOK, CredentialItemsPayload(rows))
}

func CredentialItemsPayload(rows []credential.Item) contract.CredentialItemsResponse {
	out := contract.CredentialItemsResponse{Items: make([]contract.CredentialItem, len(rows))}
	for i, item := range rows {
		out.Items[i] = contract.CredentialItem{
			VaultID: item.VaultID, Vault: item.Vault, ItemID: item.ItemID, Item: item.Item, Ref: string(item.Ref),
		}
	}
	return out
}

func (h *BaseHandlers) credentialItemFields(c *gin.Context) {
	profile, _, ok := h.sourceCaller(c, true)
	if !ok {
		return
	}
	rows, err := h.CredentialSources.Fields(c.Request.Context(), profile, credential.Ref(c.Query("ref")))
	if err != nil {
		RespondCredentialError(c, err)
		return
	}
	c.JSON(http.StatusOK, CredentialFieldsPayload(rows))
}

func CredentialFieldsPayload(rows []credential.Field) contract.CredentialFieldsResponse {
	out := contract.CredentialFieldsResponse{Fields: make([]contract.CredentialField, len(rows))}
	for i, f := range rows {
		out.Fields[i] = contract.CredentialField{
			FieldID: f.ID.FieldID, SectionID: f.ID.SectionID, Label: f.Label, Kind: f.Kind, Ref: string(f.ID.Ref()),
		}
	}
	return out
}
