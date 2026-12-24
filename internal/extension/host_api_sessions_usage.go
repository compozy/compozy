package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (h *HostAPIHandler) handleSessionsUsage(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	info, err := h.sessionUsageTarget(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	return h.sessionUsage(ctx, info.ID)
}

func (h *HostAPIHandler) handleSessionsUsageSummary(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.SessionsUsageSummaryParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Annotation.Namespace) == "" || strings.TrimSpace(params.Annotation.Key) == "" {
		return nil, invalidParamsRPCError(errors.New("annotation.namespace and annotation.key are required"))
	}
	if err := requireAnnotationNamespace(ctx, params.Annotation.Namespace); err != nil {
		return nil, err
	}
	workspaceID, err := h.resolveRequiredWorkspaceID(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if key, ok := hostAPIInstanceKeyFromContext(ctx); ok && key.WorkspaceID != "" && key.WorkspaceID != workspaceID {
		return nil, invalidParamsRPCError(errors.New("workspace_id conflicts with the extension instance"))
	}
	if h.children.store == nil {
		return nil, unavailableRPCError(errors.New("session annotation store is not configured"))
	}
	rows, err := h.children.store.ListSessions(ctx, store.SessionListQuery{
		WorkspaceID: workspaceID,
		ReadScope:   store.ReadScope{ProfileID: hostAPIProfileID(ctx)},
		AnnotationFilter: &store.SessionAnnotationFilter{
			Namespace: params.Annotation.Namespace,
			Key:       params.Annotation.Key,
		},
		Archive: store.SessionArchiveInclude,
		Limit:   math.MaxInt,
	})
	if err != nil {
		return nil, err
	}
	turns, err := h.sessionTurnUsage(ctx, rows, params.Turns)
	if err != nil {
		return nil, err
	}
	summarize := h.summarizeSessionUsage
	if len(params.Windows) > 0 {
		summarize = func(
			ctx context.Context, rows []store.SessionInfo,
		) (extensioncontract.SessionsUsageSummaryResult, error) {
			return h.summarizeUsageWindows(ctx, rows, params.Windows)
		}
	}
	result, err := summarize(ctx, rows)
	if err != nil {
		return nil, err
	}
	result.Turns = turns
	return result, nil
}

const maxUsageTurnIDs = 200

// turnUsageReader reads the token reports of single turns.
type turnUsageReader interface {
	QueryTurnTokens(
		ctx context.Context,
		sessionID, profileID string,
		turnIDs []string,
	) ([]store.TokenUsageReceipt, error)
}

// sessionTurnUsage answers only for the sessions of the annotation group. A turn without a report is absent.
func (h *HostAPIHandler) sessionTurnUsage(
	ctx context.Context, rows []store.SessionInfo, requested []extensioncontract.SessionUsageTurns,
) ([]extensioncontract.SessionTurnUsage, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	count := 0
	seen := make(map[string]bool, len(requested))
	for _, turns := range requested {
		count += len(turns.TurnIDs)
		if turns.SessionID == "" || seen[turns.SessionID] || len(turns.TurnIDs) == 0 ||
			slices.Contains(turns.TurnIDs, "") {
			return nil, invalidParamsRPCError(errors.New("each turns entry requires a distinct session and turn IDs"))
		}
		seen[turns.SessionID] = true
	}
	if count > maxUsageTurnIDs {
		return nil, invalidParamsRPCError(fmt.Errorf("turns accepts at most %d turn IDs in one call", maxUsageTurnIDs))
	}
	reader, ok := h.observer.(turnUsageReader)
	if !ok {
		return nil, unavailableRPCError(errors.New("observer cannot read the usage of a turn"))
	}
	eligible := make(map[string]bool, len(rows))
	for index := range rows {
		eligible[rows[index].ID] = true
	}
	result := make([]extensioncontract.SessionTurnUsage, 0, count)
	for _, turns := range requested {
		if !eligible[turns.SessionID] {
			continue
		}
		receipts, err := reader.QueryTurnTokens(ctx, turns.SessionID, hostAPIProfileID(ctx), turns.TurnIDs)
		if err != nil {
			return nil, fmt.Errorf("query turn usage for session %q: %w", turns.SessionID, err)
		}
		for _, receipt := range receipts {
			result = append(result, extensioncontract.SessionTurnUsage{
				SessionID: turns.SessionID, TurnID: receipt.TurnID, TotalTokens: receipt.TotalTokens,
			})
		}
	}
	return result, nil
}

func (h *HostAPIHandler) summarizeUsageWindows(
	ctx context.Context, rows []store.SessionInfo, windows []extensioncontract.SessionUsageWindow,
) (extensioncontract.SessionsUsageSummaryResult, error) {
	result := extensioncontract.SessionsUsageSummaryResult{
		Sessions: make([]extensioncontract.SessionUsageRow, 0, len(windows)), Complete: true,
	}
	if h.observer == nil {
		return result, unavailableRPCError(errors.New("observer is not configured"))
	}
	eligible := make(map[string]string, len(rows))
	for index := range rows {
		eligible[rows[index].ID] = rows[index].WorkspaceID
	}
	seen := make(map[string]bool, len(windows))
	for _, window := range windows {
		from, fromErr := time.Parse(time.RFC3339Nano, window.From)
		to, toErr := time.Parse(time.RFC3339Nano, window.To)
		if fromErr != nil || toErr != nil || !from.Before(to) || window.SessionID == "" || seen[window.SessionID] {
			return result, invalidParamsRPCError(
				errors.New("each usage window requires a distinct session and ordered timestamps"),
			)
		}
		seen[window.SessionID] = true
		workspace, allowed := eligible[window.SessionID]
		if !allowed {
			result.Complete = false
			continue
		}
		stats, err := h.observer.QueryTokenStats(ctx, store.TokenStatsQuery{
			SessionID: window.SessionID, ProfileID: hostAPIProfileID(ctx), WorkspaceID: workspace, From: from, To: to,
		})
		if err != nil {
			return result, fmt.Errorf("query usage window for session %q: %w", window.SessionID, err)
		}
		if len(stats) == 0 || stats[0].TotalTokens == nil {
			result.Complete = false
			continue
		}
		stat := stats[0]
		result.Complete = result.Complete && stat.ReceiptCoverageComplete
		result.Sessions = append(result.Sessions, extensioncontract.SessionUsageRow{SessionID: window.SessionID,
			Usage: extensioncontract.SessionUsage{TotalTokens: stat.TotalTokens, TurnCount: stat.TurnCount}})
	}
	return result, nil
}

func (h *HostAPIHandler) summarizeSessionUsage(ctx context.Context, rows []store.SessionInfo) (
	extensioncontract.SessionsUsageSummaryResult, error,
) {
	result := extensioncontract.SessionsUsageSummaryResult{
		Sessions: make([]extensioncontract.SessionUsageRow, 0, len(rows)), Complete: true,
	}
	for i := range rows {
		id := rows[i].ID
		usage, err := h.sessionUsage(ctx, id)
		if err != nil {
			return extensioncontract.SessionsUsageSummaryResult{}, err
		}
		result.Sessions = append(result.Sessions, extensioncontract.SessionUsageRow{SessionID: id, Usage: usage})
		result.Complete = result.Complete && usage.TotalTokens != nil
	}
	return result, nil
}

func (h *HostAPIHandler) sessionUsage(ctx context.Context, id string) (extensioncontract.SessionUsage, error) {
	if h.observer == nil {
		return extensioncontract.SessionUsage{}, errors.New("extension: observer is not configured")
	}
	stats, err := h.observer.QueryTokenStats(ctx, store.TokenStatsQuery{SessionID: id})
	if err != nil {
		return extensioncontract.SessionUsage{}, fmt.Errorf("extension: query session token stats: %w", err)
	}
	usage := observe.AggregateSessionTokenUsage(stats)
	return extensioncontract.SessionUsage{
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		TotalTokens:      usage.TotalTokens,
		TotalCost:        usage.TotalCost,
		CostCurrency:     usage.CostCurrency,
		CostStatus:       usage.CostStatus,
		CostSource:       usage.CostSource,
		TurnCount:        usage.TurnCount,
	}, nil
}

// sessionUsageTarget keeps the workspace binding for workspace-scoped sessions
// and admits a user-scope session only when it belongs to the caller's profile.
func (h *HostAPIHandler) sessionUsageTarget(
	ctx context.Context,
	workspaceRef string,
	sessionID string,
) (*session.Info, error) {
	if strings.TrimSpace(workspaceRef) != "" {
		return h.requireHostAPISessionWorkspace(ctx, workspaceRef, sessionID)
	}
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	id := strings.TrimSpace(sessionID)
	info, err := h.sessions.Status(ctx, id)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			return nil, notFoundRPCError("session", id, err)
		}
		return nil, err
	}
	if info == nil {
		return nil, notFoundRPCError("session", id, session.ErrSessionNotFound)
	}
	if strings.TrimSpace(info.WorkspaceID) != "" {
		return nil, invalidParamsRPCError(
			errors.New("workspace_id is required for a workspace-scoped session"),
		)
	}
	profileID := strings.TrimSpace(info.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	if profileID != hostAPIProfileID(ctx) {
		return nil, notFoundRPCError("session", id, session.ErrSessionNotFound)
	}
	return info, nil
}
