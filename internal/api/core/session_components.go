package core

import (
	"cmp"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/components"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type SessionComponentService interface {
	Library(context.Context, string, string) (components.Library, error)
	Resolve(context.Context, components.ResolveRequest) (store.ComponentRecord, error)
	AvailableActions(context.Context, *session.Info, string) ([]string, error)
	RunAction(
		context.Context,
		*session.Info,
		session.PromptCaller,
		components.ActionReference,
	) (components.ActionResult, error)
}

func (h *BaseHandlers) SessionComponentLibrary(c *gin.Context) {
	info, ok := h.componentSession(c, false)
	if !ok {
		return
	}
	library, err := h.SessionComponents.Library(c.Request.Context(), info.WorkspaceID, info.ProfileID)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	payload := contract.SessionComponentLibraryResponse{
		Root: library.Root, LibrarySchema: library.LibrarySchema,
		Components: make([]contract.SessionComponentDescriptor, 0, len(library.Components)),
	}
	for _, component := range library.Components {
		payload.Components = append(payload.Components, contract.SessionComponentDescriptor(component))
	}
	c.JSON(http.StatusOK, payload)
}

func (h *BaseHandlers) ResolveSessionComponent(c *gin.Context) {
	info, ok := h.componentSession(c, true)
	if !ok {
		return
	}
	const maxResolveRequestBytes = 2 * transcriptblock.MaxPropsSize
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxResolveRequestBytes)
	var req contract.ResolveSessionComponentRequest
	if err := jsonv2.UnmarshalRead(c.Request.Body, &req); err != nil {
		respondComponentResolveError(c, extensionpkg.ErrComponentPropsInvalid)
		return
	}
	record, err := h.SessionComponents.Resolve(c.Request.Context(), components.ResolveRequest{
		SessionID: info.ID, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID,
		EntryKey: req.EntryKey, FenceIndex: req.FenceIndex, NodePath: req.NodePath,
		Component: req.Component, Props: req.Props,
	})
	if err != nil {
		if !respondComponentResolveError(c, err) {
			h.respondError(c, StatusForSessionError(err), err)
		}
		return
	}
	payload := contract.SessionComponentRecord{
		BlockID: record.BlockID, Origin: record.Origin, ComponentID: record.ComponentID,
		Title: record.Title, Extension: record.Extension, OpenUIName: record.OpenUIName,
		FenceIndex: record.FenceIndex, NodePath: record.NodePath,
		Status: record.Status, ErrorCode: record.ErrorCode, Live: record.Live,
	}
	if len(record.Block) != 0 {
		payload.Block = new(transcriptblock.Block)
		if err := jsonv2.Unmarshal(record.Block, payload.Block); err != nil {
			h.respondError(c, http.StatusInternalServerError, err)
			return
		}
	}
	c.JSON(http.StatusOK, contract.ResolveSessionComponentResponse{Record: payload})
}

func (h *BaseHandlers) componentSession(c *gin.Context, mutation bool) (*session.Info, bool) {
	// The global route addresses sessions by id, including workspace-owned sessions.
	id := strings.TrimSpace(c.Param(sessionIDKey))
	if h.Sessions == nil || h.SessionComponents == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("session components unavailable"))
		return nil, false
	}
	ctx := h.toolReadContext(c.Request.Context())
	info, err := h.Sessions.Status(ctx, id)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return nil, false
	}
	if info == nil || info.Type == session.SessionTypeTriage {
		h.respondError(c, http.StatusNotFound, session.ErrSessionNotFound)
		return nil, false
	}
	workspace := cmp.Or(info.WorkspaceID, workspaceaccess.UserSelector)
	selectProfile := h.resolveProfileReadSelectionForWorkspace
	if mutation {
		selectProfile = h.resolveProfileMutationSelectionForWorkspace
	}
	scope, err := selectProfile(c, workspace)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return nil, false
	}
	if !scope.Scope.Matches(info.ProfileID) {
		h.respondError(c, http.StatusNotFound, session.ErrSessionNotFound)
		return nil, false
	}
	return info, true
}

func respondComponentResolveError(c *gin.Context, err error) bool {
	for _, outcome := range []struct {
		err     error
		status  int
		message string
	}{
		{extensionpkg.ErrComponentUnknown, http.StatusUnprocessableEntity, "The component is unavailable in this library."},
		{extensionpkg.ErrComponentPropsInvalid, http.StatusUnprocessableEntity, "The component arguments are invalid."},
		{store.ErrComponentResolveLimit, http.StatusUnprocessableEntity, "Component not shown (limit reached)."},
		{extensionpkg.ErrComponentExtensionInactive, http.StatusConflict, "The extension is disabled."},
	} {
		if errors.Is(err, outcome.err) {
			c.JSON(outcome.status, contract.ErrorPayload{Code: outcome.err.Error(), Error: outcome.message})
			return true
		}
	}
	return false
}
