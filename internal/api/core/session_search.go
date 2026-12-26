package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const (
	// SessionSearchFiltersHeader advertises the filters that a remote search accepts.
	SessionSearchFiltersHeader = "X-Compozy-Session-Search-Filters"

	archiveKey     = "archive"
	profileKey     = "profile"
	allProfilesKey = "all_profiles"

	sessionSearchSequenceParam  = "sequence"
	sessionSearchFromParam      = "from"
	sessionSearchShelfValues    = "include, only or exclude"
	sessionSearchBooleanValues  = "true or false"
	sessionSearchRequiredValues = "a session ID"
)

var errSessionSearchCatalogMissing = errors.New("api: searchable session catalog is required")

// sessionSearchParams are the parameters of a search. The search refuses the other parameters of the
// session list, because it cannot apply them.
var sessionSearchParams = []string{
	"q", limitKey, archiveKey, "later", "badge",
	workspaceIDKey, "all_workspaces", "workspace_ids", "workspace_match",
	profileKey, allProfilesKey,
	"agent", "agents", "agents_match", "model", "model_match", "kind", "kind_match",
	"label", "exclude_label", "unlabeled", "without_label_group", "label_catalog_revision",
	includeCapabilitiesKey,
}

var sessionSearchPreviewParams = []string{
	sessionIDKey, sessionSearchSequenceParam, "q", sessionSearchFromParam, profileKey, allProfilesKey,
}

// SessionSearchCatalog reads the sessions that one search can use and the rows of its answer.
type SessionSearchCatalog interface {
	SearchableSessions(ctx context.Context, query session.ListQuery) (session.SearchableCatalog, error)
	SearchResultPage(ctx context.Context, query session.ListQuery, ids []string) (session.ListPage, error)
}

// SessionSearchAnswer is one search result with the catalog rows that it names. A session that left
// the scope after the search has no row.
type SessionSearchAnswer struct {
	Result sessionsearch.Result
	Page   session.ListPage
}

// sessionSearchParameterError names a parameter that the search cannot use, and its values.
type sessionSearchParameterError struct {
	field  string
	values string
}

func (e *sessionSearchParameterError) Error() string {
	return fmt.Sprintf("%s must be %s.", e.field, e.values)
}

// sessionSearchScope gives the text search the permitted sessions of one list query.
type sessionSearchScope struct {
	catalog SessionSearchCatalog
	query   *session.ListQuery
}

func (s sessionSearchScope) SearchableSessions(
	ctx context.Context, words string,
) (sessionsearch.Population, error) {
	query := *s.query
	query.Search = words
	catalog, err := s.catalog.SearchableSessions(ctx, query)
	if err != nil {
		return sessionsearch.Population{}, err
	}
	refs := make([]sessionsearch.SessionRef, len(catalog.Sessions))
	for index := range catalog.Sessions {
		refs[index] = sessionsearch.SessionRef(catalog.Sessions[index])
	}
	return sessionsearch.Population{Sessions: refs, Projects: catalog.Projects, Agents: catalog.Agents}, nil
}

// RunSessionSearch searches the sessions of query, and reads the rows of the answer with the same
// scope. The caller resolves the scope and its access first.
func RunSessionSearch(
	ctx context.Context,
	service SessionSearchIndexService,
	catalog SessionSearchCatalog,
	instances *AgentInstanceAPI,
	query *session.ListQuery,
	request sessionsearch.Request,
) (SessionSearchAnswer, error) {
	request.Scope = sessionSearchScope{catalog: catalog, query: query}
	result, err := service.Search(ctx, request)
	if err != nil {
		return SessionSearchAnswer{}, err
	}
	ids := make([]string, 0, len(result.Sessions)+len(result.Messages)+len(result.Targets))
	for index := range result.Sessions {
		ids = append(ids, result.Sessions[index].SessionID)
	}
	for index := range result.Messages {
		ids = append(ids, result.Messages[index].SessionID)
	}
	for index := range result.Targets {
		ids = append(ids, result.Targets[index].SessionID)
	}
	page, err := catalog.SearchResultPage(ctx, *query, ids)
	if err != nil {
		return SessionSearchAnswer{}, err
	}
	page, err = instances.hydratePage(ctx, query, page)
	if err != nil {
		return SessionSearchAnswer{}, err
	}
	// A clear or a rewind can complete while the catalog gives the rows.
	service.DropRemoved(&result)
	return SessionSearchAnswer{Result: result, Page: page}, nil
}

// SessionSearchFailure returns the public error of a request that a search or a preview refuses. The
// other errors belong to the session catalog.
func SessionSearchFailure(err error) (contract.ErrorPayload, bool) {
	parameter, isParameter := errors.AsType[*sessionSearchParameterError](err)
	switch {
	case isParameter:
	case errors.Is(err, sessionsearch.ErrQueryRequired):
		return contract.ErrorPayload{
			Code: contract.SessionSearchQueryRequiredCode, Error: "Add a word to search, or use file: or cmd:.",
		}, true
	case errors.Is(err, sessionsearch.ErrQueryTooLong):
		return contract.ErrorPayload{
			Code:  contract.SessionSearchQueryTooLongCode,
			Error: fmt.Sprintf("Use a search of %d bytes or less.", sessionsearch.MaxQueryBytes),
		}, true
	case errors.Is(err, sessionsearch.ErrMatchGone):
		return contract.ErrorPayload{
			Code: contract.SessionSearchMatchGoneCode, Error: "This message is no longer in the session.",
		}, true
	case errors.Is(err, sessionsearch.ErrQueryInvalid):
		parameter = &sessionSearchParameterError{field: "q", values: "UTF-8 text without NUL characters"}
	case errors.Is(err, sessionsearch.ErrLimitInvalid):
		parameter = sessionSearchLimitError()
	case errors.Is(err, sessionsearch.ErrAuthorInvalid):
		parameter = &sessionSearchParameterError{field: sessionSearchFromParam, values: "me or agent"}
	case errors.Is(err, session.ErrListQueryInvalid):
		return contract.ErrorPayload{Code: contract.SessionSearchParameterInvalidCode, Error: err.Error()}, true
	default:
		return contract.ErrorPayload{}, false
	}
	return contract.ErrorPayload{
		Code: contract.SessionSearchParameterInvalidCode, Error: parameter.Error(), Field: parameter.field,
	}, true
}

func sessionSearchLimitError() *sessionSearchParameterError {
	return &sessionSearchParameterError{
		field: limitKey, values: fmt.Sprintf("a number from 1 to %d", sessionsearch.MaxLimit),
	}
}

// SearchSessions finds sessions by their titles and by the text of their messages.
func (h *BaseHandlers) SearchSessions(c *gin.Context) {
	c.Request = c.Request.WithContext(h.toolReadContext(c.Request.Context()))
	if !h.requireOperatorOrGrantedAgent(c, "session catalog") {
		return
	}
	catalog, ok := h.sessionSearchCatalog(c)
	if !ok {
		return
	}
	request, err := parseSessionSearchRequest(c)
	if err != nil {
		h.respondSessionSearchError(c, err)
		return
	}
	query, parts, err := h.parseSessionListQuery(c)
	if err != nil {
		h.respondSessionSearchError(c, err)
		return
	}
	ApplySessionSearchDefaults(&query)
	if query.Labels.Enabled() && !h.requireLabelListGrant(c) {
		return
	}
	if _, err := h.instanceFacets(c, &query, false); err != nil {
		if !c.Writer.Written() {
			h.instanceError(c, err)
		}
		return
	}
	answer, err := RunSessionSearch(
		c.Request.Context(), h.SessionSearchIndex, catalog, h.AgentInstances, &query, request,
	)
	if err != nil {
		h.respondSessionSearchError(c, err)
		return
	}
	rows, err := h.sessionCatalogRows(c.Request.Context(), answer.Page.Sessions, answer.Page.Placements, parts)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	// The rows need more reads after the search, and a removal can complete during them.
	h.SessionSearchIndex.DropRemoved(&answer.Result)
	c.Header(SessionSearchFiltersHeader, "badge")
	c.JSON(http.StatusOK, sessionSearchResponse(&answer.Result, rows))
}

func (h *BaseHandlers) sessionSearchCatalog(c *gin.Context) (SessionSearchCatalog, bool) {
	if h.SessionSearchIndex == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSessionSearchIndexUnavailable)
		return nil, false
	}
	catalog, ok := h.Sessions.(SessionSearchCatalog)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errSessionSearchCatalogMissing)
	}
	return catalog, ok
}

// ApplySessionSearchDefaults makes a list query a search scope. A search includes every shelf unless
// the caller selects one, and the text and the limit belong to the search request.
func ApplySessionSearchDefaults(query *session.ListQuery) {
	query.Search, query.Limit = "", 0
	if query.Archive == "" {
		query.Archive = session.ArchiveInclude
	}
	if query.Later == "" {
		query.Later = session.LaterInclude
	}
}

func parseSessionSearchRequest(c *gin.Context) (sessionsearch.Request, error) {
	if err := checkSessionSearchParams(c, sessionSearchParams); err != nil {
		return sessionsearch.Request{}, err
	}
	for _, name := range []string{archiveKey, "later"} {
		switch strings.TrimSpace(c.Query(name)) {
		case "", string(session.ArchiveInclude), string(session.ArchiveOnly), string(session.ArchiveExclude):
		default:
			return sessionsearch.Request{}, &sessionSearchParameterError{field: name, values: sessionSearchShelfValues}
		}
	}
	for _, name := range []string{"all_workspaces", allProfilesKey, "unlabeled", includeCapabilitiesKey} {
		if _, err := parseBoolQuery(c, name); err != nil {
			return sessionsearch.Request{}, &sessionSearchParameterError{
				field:  name,
				values: sessionSearchBooleanValues,
			}
		}
	}
	request := sessionsearch.Request{Text: c.Query("q"), Limit: sessionsearch.DefaultLimit}
	if raw := strings.TrimSpace(c.Query(limitKey)); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil {
			return sessionsearch.Request{}, sessionSearchLimitError()
		}
		request.Limit = limit
	}
	return request, nil
}

func checkSessionSearchParams(c *gin.Context, accepted []string) error {
	var refused []string
	for name := range c.Request.URL.Query() {
		if !slices.Contains(accepted, name) {
			refused = append(refused, name)
		}
	}
	if len(refused) == 0 {
		return nil
	}
	return &sessionSearchParameterError{
		field: slices.Min(refused), values: "absent. This request accepts " + strings.Join(accepted, ", "),
	}
}

// respondSessionSearchError keeps the errors of the session list for its scope and its filters.
func (h *BaseHandlers) respondSessionSearchError(c *gin.Context, err error) {
	if payload, ok := SessionSearchFailure(err); ok {
		status := http.StatusBadRequest
		if payload.Code == contract.SessionSearchMatchGoneCode {
			status = http.StatusConflict
		}
		c.JSON(status, payload)
		return
	}
	if _, ok := errors.AsType[*store.LabelError](err); ok {
		respondLabelError(c, err)
		return
	}
	if isProfileDomainError(err) {
		respondProfileError(c, err)
		return
	}
	status := StatusForSessionError(err)
	if isSessionListWorkspaceError(err) {
		status = StatusForWorkspaceError(err)
	}
	h.respondError(c, status, err)
}

// PreviewSessionSearch returns a part of one conversation around a match.
func (h *BaseHandlers) PreviewSessionSearch(c *gin.Context) {
	if h.SessionSearchIndex == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSessionSearchIndexUnavailable)
		return
	}
	request, err := parseSessionSearchPreview(c)
	if err != nil {
		h.respondSessionSearchError(c, err)
		return
	}
	if !h.requirePreviewSession(c, request.SessionID) {
		return
	}
	preview, err := h.SessionSearchIndex.Preview(c.Request.Context(), request)
	if err != nil {
		h.respondSessionSearchError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionSearchPreviewResponse{
		SessionID: preview.SessionID, MatchOffset: preview.MatchOffset, MatchCount: preview.MatchCount,
		Messages: sessionSearchPreviewMessages(preview.Messages),
		Matches:  sessionSearchPreviewMessages(preview.Matches),
	})
}

// requirePreviewSession admits a session that a search can show to the caller. The route names no
// project, so an agent needs access to the project that owns the session. Each refusal is equal to the
// answer for a session that does not exist.
func (h *BaseHandlers) requirePreviewSession(c *gin.Context, sessionID string) bool {
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return false
	}
	info, err := h.Sessions.Status(c.Request.Context(), sessionID)
	if err != nil {
		status := StatusForSessionError(err)
		if status == http.StatusNotFound {
			err = errWorkspaceScopedResourceNotFound
		}
		h.respondError(c, status, err)
		return false
	}
	if !h.requireSessionInProfile(c, info, scope) {
		return false
	}
	hidden := isInternalSessionInfo(info.Lineage) || info.VerdictOnly && info.Type == session.SessionTypeSystem
	if hidden || !h.callerReachesProject(c, info) {
		h.respondError(c, http.StatusNotFound, errWorkspaceScopedResourceNotFound)
		return false
	}
	return true
}

// callerReachesProject reports that the operator, or the agent session of the request, can read the
// project and the profile of a session.
func (h *BaseHandlers) callerReachesProject(c *gin.Context, info *session.Info) bool {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return true
	}
	caller, err := h.resolveAgentCaller(c.Request.Context(), credentials, "session.search.preview")
	if err != nil {
		return false
	}
	if caller.Session.WorkspaceID == info.WorkspaceID && caller.Session.ProfileID == info.ProfileID {
		return true
	}
	// An empty project selects the project of the caller, so work outside a project needs its name.
	owner := cmp.Or(info.WorkspaceID, workspaceaccess.UserSelector)
	return h.authorizeGrantedProfile(c, caller, owner, info.ProfileID, false) == nil
}

func parseSessionSearchPreview(c *gin.Context) (sessionsearch.PreviewRequest, error) {
	if err := checkSessionSearchParams(c, sessionSearchPreviewParams); err != nil {
		return sessionsearch.PreviewRequest{}, err
	}
	request := sessionsearch.PreviewRequest{
		SessionID: strings.TrimSpace(c.Query(sessionIDKey)), Text: c.Query("q"),
	}
	if request.SessionID == "" {
		return request, &sessionSearchParameterError{
			field: sessionIDKey, values: sessionSearchRequiredValues,
		}
	}
	if raw := strings.TrimSpace(c.Query(sessionSearchSequenceParam)); raw != "" {
		sequence, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || sequence < 0 {
			return request, &sessionSearchParameterError{
				field: sessionSearchSequenceParam, values: "the sequence number of a message",
			}
		}
		request.Sequence = &sequence
	}
	for _, raw := range c.QueryArray(sessionSearchFromParam) {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		author, err := sessionsearch.ParseAuthor(name)
		if err != nil {
			return request, err
		}
		request.Authors = append(request.Authors, author)
	}
	return request, nil
}
