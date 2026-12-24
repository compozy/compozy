package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// ListSessionFacets returns exact population counts separately from bounded rows.
func (h *BaseHandlers) ListSessionFacets(c *gin.Context) {
	if !h.requireOperatorOrGrantedAgent(c, "session catalog facets") {
		return
	}
	query, _, err := h.parseSessionListQuery(c)
	if err != nil {
		if isProfileDomainError(err) {
			respondProfileError(c, err)
			return
		}
		status := http.StatusBadRequest
		if isSessionListWorkspaceError(err) {
			status = StatusForWorkspaceError(err)
		}
		h.respondError(c, status, err)
		return
	}
	if query.Labels.Enabled() && !h.requireLabelListGrant(c) {
		return
	}
	manager, ok := h.Sessions.(SessionCatalogFacetManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session catalog facets are required"))
		return
	}
	query.ExcludeInstanceMain, err = parseBoolQuery(c, "exclude_instance_main")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	if !applySessionCatalogInstanceThreads(c, &query) {
		return
	}
	instances, err := h.instanceFacets(c, &query, true)
	if err != nil {
		if !c.Writer.Written() {
			h.instanceError(c, err)
		}
		return
	}

	facets, err := manager.CatalogFacets(c.Request.Context(), query)
	if err != nil {
		if _, ok := errors.AsType[*store.LabelError](err); ok {
			respondLabelError(c, err)
			return
		}
		status := http.StatusInternalServerError
		if errors.Is(err, session.ErrListQueryInvalid) {
			status = http.StatusBadRequest
		}
		h.respondError(c, status, err)
		return
	}
	response := sessionCatalogFacetsResponse(&facets, query.InstanceThreads)
	addInstanceFacets(&response, instances)
	c.JSON(http.StatusOK, response)
}

// sessionCatalogFacetsResponse projects the catalog facets and echoes the applied thread mode.
func sessionCatalogFacetsResponse(
	facets *store.SessionCatalogFacetResult, mode store.SessionInstanceThreads,
) contract.SessionCatalogFacetsResponse {
	response := contract.SessionCatalogFacetsResponse{
		LabelBuckets: facets.Labels.Buckets, LabelCatalogRevision: facets.Labels.Revision,
		Facets:      sessionFacetPayload(facets.Facets),
		ByProfile:   make([]contract.SessionProfileFacetsPayload, 0, len(facets.ByProfile)),
		ByWorkspace: make([]contract.SessionWorkspaceFacetsPayload, 0, len(facets.ByWorkspace)),
		Later:       facets.Later,

		InstanceThreads: sessionCatalogInstanceThreadsEcho(mode),
	}
	for _, workspace := range facets.ByWorkspace {
		response.ByWorkspace = append(
			response.ByWorkspace,
			contract.SessionWorkspaceFacetsPayload{
				WorkspaceID: workspace.WorkspaceID,
				Facets:      sessionFacetPayload(workspace.Facets),
			},
		)
	}
	for _, profile := range facets.ByProfile {
		response.ByProfile = append(
			response.ByProfile,
			contract.SessionProfileFacetsPayload{
				ProfileID: profile.ProfileID,
				Facets:    sessionFacetPayload(profile.Facets),
			},
		)
	}
	return response
}

func sessionFacetPayload(facets store.SessionCatalogFacets) contract.SessionCatalogFacetsPayload {
	return contract.SessionCatalogFacetsPayload{
		Board: contract.SessionBoardCountsPayload{
			NeedsYou: facets.Board.NeedsYou,
			Working:  facets.Board.Working,
			Waiting:  facets.Board.Waiting,
			InReview: facets.Board.InReview,
			Done:     facets.Board.Done,
		},
		All:               facets.All,
		NeedsYou:          facets.NeedsYou,
		Working:           facets.Working,
		Finished:          facets.Finished,
		Idle:              facets.Idle,
		TerminalApprovals: facets.TerminalApprovals,
	}
}
