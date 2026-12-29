package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type sessionListInput struct {
	store.LabelQuery
	BoardColumn      []string                `json:"board_column,omitempty"`
	Children         string                  `json:"children,omitempty"`
	Workspace        string                  `json:"workspace,omitempty"`
	Worktree         string                  `json:"worktree,omitempty"`
	State            string                  `json:"state,omitempty"`
	Type             string                  `json:"type,omitempty"`
	Agent            *string                 `json:"agent,omitempty"`
	Kinds            []string                `json:"kind,omitempty"`
	KindMatch        store.SessionFacetMatch `json:"kind_match,omitempty"`
	Agents           []string                `json:"agents,omitempty"`
	AgentsMatch      store.SessionFacetMatch `json:"agents_match,omitempty"`
	Models           []string                `json:"model,omitempty"`
	ModelMatch       store.SessionFacetMatch `json:"model_match,omitempty"`
	IncludeAncestors bool                    `json:"include_ancestors,omitzero"`
	AncestorScope    session.AncestorScope   `json:"ancestor_scope,omitempty"`
	Parent           string                  `json:"parent,omitempty"`
	Root             string                  `json:"root,omitempty"`
	Query            string                  `json:"q,omitempty"`
	Resumable        bool                    `json:"resumable,omitzero"`
	Archive          string                  `json:"archive,omitempty"`
	Later            string                  `json:"later,omitempty"`
	Pinned           string                  `json:"pinned,omitempty"`
	IncludeHealth    bool                    `json:"include_health,omitzero"`
	Sort             string                  `json:"sort,omitempty"`
	Cursor           string                  `json:"cursor,omitempty"`
	Limit            int                     `json:"limit,omitzero"`
}

// sessionList returns the authorized session page with current profile labels and placements.
func (n *daemonNativeTools) sessionList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionListInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.Agent != nil && input.Agents != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, errors.New("agent and agents cannot be combined"))
	}
	workspaceID, err := n.sessionListWorkspaceID(ctx, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	pager, ok := n.deps.Sessions.(core.SessionPageManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: paged session catalog is required")
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	columns, err := session.ParseBoardColumns(input.BoardColumn)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	hideChildren, err := session.ParseChildrenFilter(input.Children)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	query := session.ListQuery{
		Labels: &input.LabelQuery,
		Facets: &store.SessionListFacets{
			Kinds: input.Kinds, KindMatch: input.KindMatch,
			Agents: input.Agents, AgentsMatch: input.AgentsMatch,
			Models: input.Models, ModelMatch: input.ModelMatch,
		},
		IncludeAncestors: input.IncludeAncestors,
		AncestorScope:    input.AncestorScope,
		Columns:          columns,
		HideChildren:     hideChildren,
		ReadScope:        readScope,
		WorkspaceID:      workspaceID,
		WorktreeID:       strings.TrimSpace(input.Worktree),
		State:            strings.TrimSpace(input.State),
		SessionType:      session.Type(strings.TrimSpace(input.Type)),
		ParentSessionID:  strings.TrimSpace(input.Parent),
		RootSessionID:    strings.TrimSpace(input.Root),
		Search:           strings.TrimSpace(input.Query),
		Resumable:        input.Resumable,
		Archive:          store.SessionArchiveFilter(strings.TrimSpace(input.Archive)),
		Later:            store.SessionLaterFilter(strings.TrimSpace(input.Later)),
		Pinned:           store.SessionPinnedFilter(strings.TrimSpace(input.Pinned)),
		Sort:             strings.TrimSpace(input.Sort),
		Cursor:           strings.TrimSpace(input.Cursor),
		Limit:            input.Limit,
	}
	if input.Agent != nil {
		query.AgentName = strings.TrimSpace(*input.Agent)
	}
	if err := query.NormalizeFacets(); err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	page, err := n.nativeCatalogPage(ctx, scope, pager, &query)
	if err != nil {
		if failure, ok := errors.AsType[*store.LabelError](err); ok {
			if failure.Code == "session_labels_unavailable" {
				return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, failure.Error())
			}
			return toolspkg.ToolResult{}, nativeInputError(req.ToolID, failure)
		}
		if errors.Is(err, session.ErrListQueryInvalid) || errors.Is(err, session.ErrListCursorInvalid) {
			return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
		}
		return toolspkg.ToolResult{}, err
	}
	return n.sessionListPayload(ctx, req, input.IncludeHealth, page, n.creatorViewer(scope))
}

func (n *daemonNativeTools) nativeCatalogPage(
	ctx context.Context, scope toolspkg.Scope, pager core.SessionPageManager, query *session.ListQuery,
) (session.ListPage, error) {
	instances, err := n.projectNativeCatalog(ctx, scope, query)
	if err != nil {
		return session.ListPage{}, err
	}
	return instances.CatalogPage(ctx, pager, query)
}

// projectNativeCatalog applies the instance access of the caller to query.
func (n *daemonNativeTools) projectNativeCatalog(
	ctx context.Context, scope toolspkg.Scope, query *session.ListQuery,
) (*core.AgentInstanceAPI, error) {
	if n.deps.AgentInstances == nil {
		return nil, nil
	}
	instances := n.deps.AgentInstances()
	actor, err := n.nativeInstanceActor(ctx, scope)
	if err != nil {
		return nil, err
	}
	_, err = instances.ProjectCatalog(ctx, actor, query, false)
	return instances, err
}

func (n *daemonNativeTools) sessionListWorkspaceID(
	ctx context.Context,
	workspace string,
	scope toolspkg.Scope,
) (string, error) {
	ref := nativeCallerWorkspaceInput(workspace, scope)
	if ref == "" && scope.Operator {
		return workspaceaccess.UserSelector, nil
	}
	if ref == "" || ref == workspaceaccess.UserSelector {
		return ref, nil
	}
	return n.workspaceID(ctx, ref)
}

func (n *daemonNativeTools) sessionListPayload(
	ctx context.Context,
	req toolspkg.CallRequest,
	includeHealth bool,
	page session.ListPage,
	view core.SessionMessageViewer,
) (toolspkg.ToolResult, error) {
	project := func(infos []*session.Info) ([]contract.SessionPayload, error) {
		result := make([]contract.SessionPayload, 0, len(infos))
		for chunk := range slices.Chunk(infos, session.MaxListLimit) {
			rows, err := n.sessionListRows(ctx, req, includeHealth, chunk, page.Placements)
			if err != nil {
				return nil, err
			}

			result = append(result, rows...)
		}
		return result, nil
	}
	payload, err := project(page.Sessions)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	ancestors, err := project(page.Ancestors)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	view.ApplyCreators(ctx, page.Sessions, payload)
	view.ApplyCreators(ctx, page.Ancestors, ancestors)
	core.ApplySessionLabels(payload, page.Labels)
	core.ApplySessionLabels(ancestors, page.Labels)
	response := contract.SessionCatalogResponse{
		LabelBuckets: page.Labels.Buckets, LabelCatalogRevision: page.Labels.Revision,
		Sessions:  payload,
		Ancestors: ancestors,
		Page: contract.SessionCatalogPagePayload{
			Unit: page.Labels.Unit, NextCursor: page.NextCursor,
			HasMore:  page.HasMore,
			Total:    &page.Total,
			Working:  page.Working,
			NeedsYou: page.NeedsYou,
			Limit:    page.Limit,
		},
	}
	return sessionListViews.result(req.View, response)
}

func (n *daemonNativeTools) sessionListRows(
	ctx context.Context,
	req toolspkg.CallRequest,
	includeHealth bool,
	infos []*session.Info,
	placements map[string]store.SessionPlacement,
) ([]contract.SessionPayload, error) {
	var err error
	var payload []contract.SessionPayload
	if !includeHealth {
		payload = core.SessionPayloadsFromInfos(infos, n.deps.Config.Session.Spawn.MaxChildren)
	} else {
		pageReader, ok := n.deps.Sessions.(core.SessionHealthPageReader)
		if !ok {
			return nil, nativeUnavailableError(
				req.ToolID,
				"session health page capability is unavailable",
			)
		}
		payload, err = core.SessionPayloadsWithPageHealth(
			ctx, infos, n.deps.Config.Session.Spawn.MaxChildren, pageReader,
		)
		if err != nil {
			return nil, err
		}
	}
	if err := core.DecorateSessionPullRequests(ctx, n.deps.Sessions, infos, payload); err != nil {
		return nil, err
	}
	payload, err = core.SessionPayloadsWithProfileOwners(ctx, payload, n.deps.Profiles)
	if err != nil {
		return nil, err
	}
	core.ApplySessionPlacements(payload, placements)
	return payload, nil
}
