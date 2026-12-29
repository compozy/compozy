package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

var errSessionListWorkspaceResolution = errors.New("api: session list workspace resolution failed")

// includeCapabilitiesKey is true by default. With false, a row leaves out what a reader takes only
// from one session.
const includeCapabilitiesKey = "include_capabilities"

// sessionRowParts names the optional parts of a catalog row that a reader asked for.
type sessionRowParts struct {
	health       bool
	capabilities bool
}

// RegisterSessionCatalogRoutes registers the global list and its related reads on HTTP and UDS.
func RegisterSessionCatalogRoutes(sessions gin.IRouter, handlers *BaseHandlers) {
	sessions.GET("", handlers.ListSessions)
	sessions.GET("/facets", handlers.ListSessionFacets)
	sessions.GET("/rows", handlers.ListSessionRows)
	sessions.GET("/catalog-stream", handlers.StreamSessionCatalog)
	sessions.GET("/attention-summary", handlers.SessionAttentionSummary)
	sessions.GET("/finished-summary", handlers.SummarizeFinishedSessions)
	sessions.GET("/agent-choices", handlers.ListSessionAgentChoices)
}

// ListSessions returns one bounded page from the shared public session catalog.
func (h *BaseHandlers) ListSessions(c *gin.Context) {
	h.listSessionCatalog(c, false)
}

func (h *BaseHandlers) listSessionCatalog(c *gin.Context, rows bool) {
	c.Request = c.Request.WithContext(h.toolReadContext(c.Request.Context()))
	if !h.requireOperatorOrGrantedAgent(c, "session catalog") {
		return
	}
	var selection *session.RowSelection
	if rows {
		selection = requestedSessionRows(c)
		if selection == nil {
			return
		}
	}
	query, parts, err := h.parseSessionListQuery(c)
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
	pager, ok := h.Sessions.(SessionPageManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: paged session catalog is required"))
		return
	}
	if rows {
		query = sessionRowsQuery(&query, selection)
	} else if !h.applySessionCatalogOptions(c, &query) {
		return
	}
	if _, err := h.instanceFacets(c, &query, false); err != nil {
		if !c.Writer.Written() {
			h.instanceError(c, err)
		}
		return
	}
	page, err := h.AgentInstances.CatalogPage(c.Request.Context(), pager, &query)
	if err != nil {
		if _, ok := errors.AsType[*store.LabelError](err); ok {
			respondLabelError(c, err)
			return
		}
		status := http.StatusInternalServerError
		if errors.Is(err, session.ErrListQueryInvalid) || errors.Is(err, session.ErrListCursorInvalid) {
			status = http.StatusBadRequest
		}
		h.respondError(c, status, err)
		return
	}
	if rows {
		h.respondSessionRows(c, page, selection.IDs(), parts)
		return
	}
	response, err := h.sessionCatalogPageResponse(c.Request.Context(), page, query.SkipTotal, parts)
	if err != nil {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	response.InstanceThreads = sessionCatalogInstanceThreadsEcho(query.InstanceThreads)
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) applySessionCatalogOptions(c *gin.Context, query *session.ListQuery) bool {
	exclude, err := parseBoolQuery(c, "exclude_instance_main")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return false
	}
	query.ExcludeInstanceMain = exclude
	return applySessionCatalogInstanceThreads(c, query) && (!query.Labels.Enabled() || h.requireLabelListGrant(c))
}

func (h *BaseHandlers) sessionCatalogPageResponse(
	ctx context.Context,
	page session.ListPage,
	skipTotal bool,
	parts sessionRowParts,
) (contract.SessionCatalogResponse, error) {
	payloads, err := h.sessionCatalogRows(ctx, page.Sessions, page.Placements, parts)
	if err != nil {
		return contract.SessionCatalogResponse{}, err
	}
	ancestors, err := h.sessionCatalogRows(ctx, page.Ancestors, page.Placements, parts)
	if err != nil {
		return contract.SessionCatalogResponse{}, err
	}
	var total *int
	if !skipTotal {
		total = &page.Total
	}
	ApplySessionLabels(payloads, page.Labels)
	ApplySessionLabels(ancestors, page.Labels)
	return contract.SessionCatalogResponse{
		LabelCatalogRevision: page.Labels.Revision, LabelBuckets: page.Labels.Buckets,
		Sessions:  payloads,
		Ancestors: ancestors,
		Page: contract.SessionCatalogPagePayload{
			Unit: page.Labels.Unit, NextCursor: page.NextCursor,
			HasMore:  page.HasMore,
			Total:    total,
			Working:  page.Working,
			NeedsYou: page.NeedsYou,
			Limit:    page.Limit,
		},
	}, nil
}

// sessionCatalogRows decorates rows in batches that the health read accepts.
func (h *BaseHandlers) sessionCatalogRows(
	ctx context.Context,
	infos []*session.Info,
	placements map[string]store.SessionPlacement,
	parts sessionRowParts,
) ([]contract.SessionPayload, error) {
	result := []contract.SessionPayload{}
	if len(infos) > session.MaxListLimit {
		result = make([]contract.SessionPayload, 0, len(infos))
	}
	for chunk := range slices.Chunk(infos, session.MaxListLimit) {
		rows, err := h.sessionPayloadsWithOptionalHealth(ctx, chunk, parts)
		if err != nil {
			return nil, err
		}
		ApplySessionPlacements(rows, placements)
		if len(chunk) == len(infos) {
			return rows, nil
		}
		result = append(result, rows...)
	}
	return result, nil
}

func isSessionListWorkspaceError(err error) bool {
	return errors.Is(err, errSessionListWorkspaceResolution)
}

func (h *BaseHandlers) parseSessionListQuery(c *gin.Context) (session.ListQuery, sessionRowParts, error) {
	readScope, allWorkspaces, workspaceID, err := h.parseSessionCatalogReadScope(c)
	if err != nil {
		if errors.Is(err, session.ErrCatalogScopeInvalid) {
			return session.ListQuery{}, sessionRowParts{}, fmt.Errorf("%w: %v", session.ErrListQueryInvalid, err)
		}
		if isProfileDomainError(err) {
			return session.ListQuery{}, sessionRowParts{}, err
		}
		return session.ListQuery{}, sessionRowParts{}, fmt.Errorf("%w: %w", errSessionListWorkspaceResolution, err)
	}
	workspaceIDs, err := h.parseSessionListWorkspaceIDs(c, allWorkspaces)
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	flags, err := parseSessionListFlags(c)
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	badges, err := session.ParseBadgeFilters(c.QueryArray("badge"))
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, fmt.Errorf("%w: %w", session.ErrListQueryInvalid, err)
	}
	limit, err := ParseOptionalInt(c.Query("limit"))
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	sessionType, err := parseSessionListType(c.Query("type"))
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	subagents, err := parseSessionListSubagents(c.Query("subagents"))
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	board, err := parseSessionListBoardFilters(c)
	if err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	flags.parts.capabilities = flags.parts.capabilities && !MobileRequest(c.Request.Context())
	query := session.ListQuery{
		OmitPermissionPolicy:      !flags.parts.capabilities,
		Folder:                    strings.TrimSpace(c.Query("folder")),
		ExcludeFinishedAutomation: board.excludeFinishedAutomation,
		ExcludeAutomation:         board.excludeAutomation,

		Columns:          board.columns,
		HideChildren:     board.hideChildren,
		Subagents:        subagents,
		SkipTotal:        flags.skipTotal,
		IncludeAncestors: flags.includeAncestors,
		ReadScope:        readScope,
		WorkspaceID:      workspaceID,
		AllWorkspaces:    allWorkspaces,
		WorkspaceIDs:     workspaceIDs,
		WorktreeID:       strings.TrimSpace(c.Query("worktree")),
		State:            strings.TrimSpace(c.Query("state")),
		SessionType:      sessionType,
		AgentName:        strings.TrimSpace(c.Query("agent")),
		ParentSessionID:  strings.TrimSpace(c.Query("parent")),
		RootSessionID:    strings.TrimSpace(c.Query("root")),
		// Lists every session outside one tree, such as the parents a session may move under.
		ExcludeRootSessionID: strings.TrimSpace(c.Query("exclude_root")),
		SearchTitleAgent:     flags.searchTitleAgent,
		Search:               strings.TrimSpace(c.Query("q")),
		Resumable:            flags.resumable,
		AttentionOnly:        flags.attentionOnly,
		Badges:               badges,
		Archive:              store.SessionArchiveFilter(strings.TrimSpace(c.Query("archive"))),
		Later:                store.SessionLaterFilter(strings.TrimSpace(c.Query("later"))),
		Pinned:               store.SessionPinnedFilter(strings.TrimSpace(c.Query("pinned"))),
		Sort:                 strings.TrimSpace(c.Query("sort")),
		Cursor:               strings.TrimSpace(c.Query("cursor")),
		Limit:                limit,
		AnnotationFilter: &store.SessionAnnotationFilter{
			Namespace: c.Query("annotation_namespace"), Key: c.Query("annotation_key"),
		},
	}
	if err := h.applySessionListFacets(c, &query); err != nil {
		return session.ListQuery{}, sessionRowParts{}, err
	}
	return query, flags.parts, nil
}

func (h *BaseHandlers) applySessionListFacets(c *gin.Context, query *session.ListQuery) error {
	labels, err := parseLabelQuery(c)
	if err != nil {
		return err
	}
	if labels.Enabled() {
		query.Labels = &labels
	}
	params := c.Request.URL.Query()
	if params.Has("agent") && params.Has("agents") {
		return fmt.Errorf("%w: agent and agents cannot be combined", session.ErrListQueryInvalid)
	}
	if params.Has("workspace_match") && !params.Has("workspace_ids") {
		return fmt.Errorf("%w: workspace_match requires workspace_ids", session.ErrListQueryInvalid)
	}
	query.AncestorScope = session.AncestorScope(params.Get("ancestor_scope"))
	query.Facets = &store.SessionListFacets{
		Kinds: params["kind"], KindMatch: store.SessionFacetMatch(params.Get("kind_match")),
		Agents: params["agents"], AgentsMatch: store.SessionFacetMatch(params.Get("agents_match")),
		Models: params["model"], ModelMatch: store.SessionFacetMatch(params.Get("model_match")),
		WorkspaceMatch: store.SessionFacetMatch(params.Get("workspace_match")),
	}
	if err := query.NormalizeFacets(); err != nil {
		return err
	}
	if query.Facets != nil && query.Facets.WorkspaceMatch == store.SessionFacetIsNot {
		var err error
		query.Facets.WorkspaceScopeIDs, err = defaultActiveWorkspaceIDs(c.Request.Context(), h.Workspaces, nil)
		if err != nil {
			return fmt.Errorf("%w: %w", errSessionListWorkspaceResolution, err)
		}
	}
	return nil
}

type sessionListFlags struct {
	skipTotal        bool
	parts            sessionRowParts
	includeAncestors bool
	resumable        bool
	attentionOnly    bool
	searchTitleAgent bool
}

func parseSessionListFlags(c *gin.Context) (sessionListFlags, error) {
	var flags sessionListFlags
	for _, flag := range []struct {
		name   string
		target *bool
	}{
		{"skip_total", &flags.skipTotal},
		{"include_health", &flags.parts.health},
		{"include_ancestors", &flags.includeAncestors},
		{"resumable", &flags.resumable},
		{"attention", &flags.attentionOnly},
	} {
		value, err := parseBoolQuery(c, flag.name)
		if err != nil {
			return sessionListFlags{}, err
		}
		*flag.target = value
	}
	titleAgent, err := session.ParseListSearchFields(c.Query("search_fields"))
	if err != nil {
		return sessionListFlags{}, err
	}
	flags.searchTitleAgent = titleAgent
	flags.parts.capabilities, err = parseIncludeCapabilities(c)
	if err != nil {
		return sessionListFlags{}, err
	}
	return flags, nil
}

// parseIncludeCapabilities keeps the complete row for a reader that does not decline a part of it.
func parseIncludeCapabilities(c *gin.Context) (bool, error) {
	if strings.TrimSpace(c.Query(includeCapabilitiesKey)) == "" {
		return true, nil
	}
	return parseBoolQuery(c, includeCapabilitiesKey)
}

type sessionListBoardFilters struct {
	columns                   []string
	hideChildren              bool
	excludeFinishedAutomation bool
	excludeAutomation         bool
}

func parseSessionListBoardFilters(c *gin.Context) (sessionListBoardFilters, error) {
	columns, err := session.ParseBoardColumns(c.QueryArray("board_column"))
	if err != nil {
		return sessionListBoardFilters{}, err
	}
	hideChildren, err := session.ParseChildrenFilter(c.Query("children"))
	if err != nil {
		return sessionListBoardFilters{}, err
	}
	excludeFinished, err := parseBoolQuery(c, "exclude_finished_automation")
	if err != nil {
		return sessionListBoardFilters{}, err
	}
	excludeAutomation, err := parseBoolQuery(c, "exclude_automation")
	if err != nil {
		return sessionListBoardFilters{}, err
	}
	return sessionListBoardFilters{columns, hideChildren, excludeFinished, excludeAutomation}, nil
}

// parseSessionListWorkspaceIDs resolves the All projects narrowing, mapping the legacy global alias.
func (h *BaseHandlers) parseSessionListWorkspaceIDs(c *gin.Context, allWorkspaces bool) ([]string, error) {
	raw := c.QueryArray("workspace_ids")
	for index, value := range raw {
		resolved, err := resolveLegacyGlobalSelector(c, strings.TrimSpace(value), h.Workspaces)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", session.ErrWorkspaceSelectionReserved, err)
		}
		raw[index] = resolved
	}
	if allWorkspaces {
		var err error
		raw, err = defaultActiveWorkspaceIDs(c.Request.Context(), h.Workspaces, raw)
		if err != nil {
			return nil, err
		}
	}
	return session.NormalizeWorkspaceIDs(raw, allWorkspaces)
}

func parseSessionListSubagents(raw string) (string, error) {
	subagents := strings.TrimSpace(raw)
	switch subagents {
	case "", "include", "exclude", "only":
		return subagents, nil
	default:
		return "", fmt.Errorf("%w: unsupported subagents %q", session.ErrListQueryInvalid, subagents)
	}
}

func parseSessionListType(raw string) (session.Type, error) {
	sessionType := session.Type(strings.TrimSpace(raw))
	switch sessionType {
	case "", session.SessionTypeUser, session.SessionTypeSystem,
		session.SessionTypeCoordinator, session.SessionTypeSpawned:
		return sessionType, nil
	default:
		return "", fmt.Errorf("%w: unsupported type %q", session.ErrListQueryInvalid, sessionType)
	}
}
