package extensionpkg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	receipts, err := h.annotatedChildReceipts(ctx, page.Sessions, workspaceID)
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
		summary.CreatedByExtension = summary.CreatedByExtension ||
			extensionChildReceiptMatches(receipts[info.ID], info.Lineage, info.Annotation.Namespace)
		if err := h.populateAnnotatedSessionFacts(ctx, info, &summary); err != nil {
			return extensioncontract.SessionsAnnotatedListResult{}, err
		}
		if summary.Workspace == "" {
			summary.Workspace = workspaceRoot
		}
		result.Sessions = append(result.Sessions, summary)
	}
	return result, nil
}

func (h *HostAPIHandler) annotatedChildReceipts(
	ctx context.Context, infos []*session.Info, workspaceID string,
) (map[string]string, error) {
	if h.children.store == nil {
		return nil, nil
	}
	var ids []string
	for _, info := range infos {
		if info.Lineage != nil && info.Lineage.Kind == store.LineageKindProvenance {
			ids = append(ids, info.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := h.children.store.ListSessions(ctx, store.SessionListQuery{
		IDs: ids, WorkspaceID: workspaceID, ReadScope: store.ReadScope{ProfileID: hostAPIProfileID(ctx)},
		Archive: store.SessionArchiveInclude, Limit: len(ids),
	})
	if err != nil {
		return nil, err
	}
	receipts := make(map[string]string, len(rows))
	for i := range rows {
		receipts[rows[i].ID] = rows[i].AnnotationIntent
	}
	return receipts, nil
}

func annotatedSessionSummary(info *session.Info) extensioncontract.AnnotatedSessionSummary {
	activity := sessionActivityIdle
	var providerError string
	switch {
	case info.State == session.StateStopped && (info.StopActor == "human" || info.StopActor == "agent_session" ||
		strings.HasPrefix(info.StopActor, "extension:")):
		activity = sessionActivityStopped
	case info.Failure != nil && info.Failure.Kind != store.FailureCanceled:
		activity = sessionActivityFailed
		providerError = cmp.Or(string(info.Failure.ReasonCode), string(info.Failure.Kind))
	case info.State == session.StateStopped || info.State == session.StateStopping:
		activity = sessionActivityStopped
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
		ParentSessionID:       store.NormalizeSessionLineage(info.ID, info.Lineage).ParentSessionID,
		WorktreeID:            info.WorktreeID,
		LastProviderError:     providerError,
		AttentionSeen:         info.FailureSeenAt != nil || session.AttentionAcknowledged(info),
		AttentionAcknowledged: session.AttentionAcknowledged(info),
		Pending: extensioncontract.SessionAnnotationPending{
			Questions:   info.PendingClarifyCount,
			Approvals:   info.PendingPermissionCount,
			Credentials: info.PendingCredentialCount,
		},
	}
}

func isReleasedSession(info *session.Info) bool {
	return info.State == session.StateActive && info.RuntimeStatus == session.RuntimeStatusUnbound &&
		info.RuntimeGeneration > 0
}

func (h *HostAPIHandler) populateAnnotatedSessionFacts(
	ctx context.Context,
	info *session.Info,
	summary *extensioncontract.AnnotatedSessionSummary,
) error {
	if err := h.populateSessionSummaryFacts(ctx, info, &summary.SessionSummary); err != nil {
		return fmt.Errorf("read summary facts for session %q: %w", info.ID, err)
	}
	if info.State == session.StateStopped && info.StopReason == store.StopShutdown && info.StopActor == "daemon" {
		outcome, err := session.ReadShutdownOutcome(ctx, h.sessions, info.ID)
		if err != nil {
			return fmt.Errorf("read shutdown outcome for session %q: %w", info.ID, err)
		}
		switch {
		case outcome.Refusal != "":
			summary.Activity, summary.LastProviderError = sessionActivityFailed, "restart_refused:"+outcome.Refusal
		case !outcome.Pending && !outcome.Continued && summary.Activity == sessionActivityStopped:
			summary.Activity = sessionActivityIdle
		}
	}
	return nil
}
