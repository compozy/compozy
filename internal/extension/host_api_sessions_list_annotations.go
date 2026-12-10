package extensionpkg

import (
	"cmp"
	"context"
	"errors"
	"strings"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) listAnnotatedSessions(
	ctx context.Context, params *hostAPISessionsListParams, archive store.SessionArchiveFilter,
) (extensioncontract.SessionsAnnotatedListResult, error) {
	var result extensioncontract.SessionsAnnotatedListResult
	if err := requireAnnotationNamespace(ctx, params.Annotation.Namespace); err != nil {
		return result, err
	}
	if h.children.manager == nil {
		return result, unavailableRPCError(errors.New("session catalog is not configured"))
	}
	workspaceID, workspaceRoot, err := h.resolveHostAPISessionListWorkspace(ctx, params.Workspace)
	if err != nil {
		return result, err
	}
	if key, ok := hostAPIInstanceKeyFromContext(ctx); ok && key.WorkspaceID != "" {
		if workspaceID != "" && workspaceID != key.WorkspaceID {
			return result, invalidParamsRPCError(errors.New("workspace conflicts with the extension instance"))
		}
		if workspaceID == "" {
			workspaceID, workspaceRoot, err = h.resolveHostAPISessionListWorkspace(ctx, key.WorkspaceID)
			if err != nil {
				return result, err
			}
		}
	}
	if workspaceID == "" {
		return result, invalidParamsRPCError(errors.New("workspace is required for an annotation filter"))
	}
	page, err := h.children.manager.ListPage(ctx, session.ListQuery{
		WorkspaceID: workspaceID,
		ReadScope:   store.ReadScope{ProfileID: hostAPIProfileID(ctx)},
		AnnotationFilter: &store.SessionAnnotationFilter{
			Namespace: params.Annotation.Namespace,
			Key:       params.Annotation.Key,
		},
		Archive:         archive,
		Later:           session.LaterInclude,
		Subagents:       "include",
		SkipTotal:       true,
		SkipDecorations: true,
		Cursor:          strings.TrimSpace(params.Cursor),
		Limit:           params.Limit,
	})
	if errors.Is(err, session.ErrListCursorInvalid) || errors.Is(err, session.ErrListQueryInvalid) {
		return result, invalidParamsRPCError(err)
	}
	if err != nil {
		return result, err
	}
	result.Complete, result.NextCursor = !page.HasMore, page.NextCursor
	result.Sessions = make([]extensioncontract.AnnotatedSessionSummary, 0, len(page.Sessions))
	for _, info := range page.Sessions {
		if info.Annotation == nil {
			return extensioncontract.SessionsAnnotatedListResult{},
				errors.New("annotated catalog row is missing its annotation")
		}
		summary := annotatedSessionSummary(info)
		if err := h.populateSessionSummaryFacts(ctx, info, &summary.SessionSummary); err != nil {
			return extensioncontract.SessionsAnnotatedListResult{}, err
		}
		if summary.Workspace == "" {
			summary.Workspace = workspaceRoot
		}
		result.Sessions = append(result.Sessions, summary)
	}
	return result, nil
}

func annotatedSessionSummary(info *session.Info) extensioncontract.AnnotatedSessionSummary {
	activity := "idle"
	var providerError string
	switch {
	case info.Failure != nil && info.Failure.Kind != store.FailureCanceled:
		activity = "failed"
		providerError = cmp.Or(string(info.Failure.ReasonCode), string(info.Failure.Kind))
	case info.State == session.StateStopped || info.State == session.StateStopping:
		activity = "stopped"
	case info.Prompting:
		activity = "working"
	}
	return extensioncontract.AnnotatedSessionSummary{
		SessionSummary: hostAPISummary(info),
		Annotation:     *apicontract.SessionAnnotationPayloadFromStore(info.Annotation),
		Archived:       info.ArchivedAt != nil, Released: isReleasedSession(info),
		Later:    info.Later != nil,
		Activity: activity,
		CreatedByExtension: info.InitiatorKind == string(workspaceaccess.ActorExtension) &&
			info.InitiatorID == info.Annotation.Namespace,
		ParentSessionID:   store.NormalizeSessionLineage(info.ID, info.Lineage).ParentSessionID,
		WorktreeID:        info.WorktreeID,
		LastProviderError: providerError,
		Pending: extensioncontract.SessionAnnotationPending{
			Questions: info.PendingClarifyCount, Approvals: info.PendingPermissionCount,
		},
	}
}

func isReleasedSession(info *session.Info) bool {
	return info.State == session.StateActive && info.RuntimeStatus == session.RuntimeStatusUnbound &&
		info.RuntimeGeneration > 0
}
