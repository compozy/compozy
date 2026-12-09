package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	taskpkg "github.com/compozy/compozy/internal/task"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) bellNotificationItems(
	c *gin.Context, observer attentionNotificationObserver, scope attention.Scope, actor taskpkg.ActorIdentity,
) ([]contract.AttentionNotificationPayload, error) {
	if h.Workspaces == nil || h.Loops == nil || h.Terminal == nil {
		return nil, errors.New("api: notification sources are unavailable")
	}
	ctx := c.Request.Context()
	labels, err := h.bellWorkspaceLabels(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.sessionNotificationItems(ctx)
	if err != nil {
		return nil, err
	}
	// One all-population read replaces a global plus per-workspace fan-out: each inbox
	// query re-prepares the catalog CTE, so the cost scaled with registered workspaces.
	// Identity and workspace come from the task row, and unregistered workspaces stay out.
	tasks, err := observer.TaskAttentionItems(ctx, observe.OverviewQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, Actor: actor, TaskScope: taskpkg.CatalogScopeAll,
	})
	if err != nil {
		return nil, err
	}
	for _, item := range tasks {
		if _, registered := labels[item.WorkspaceID]; item.WorkspaceID != "" && !registered {
			continue
		}
		items = append(items, contract.AttentionNotificationPayload{
			ID: item.NotificationID, Kind: "task", SourceID: item.TaskID, WorkspaceID: item.WorkspaceID,
			Title: item.Title, Detail: item.Kind, OccurredAt: item.OccurredAt,
		})
	}
	loops, err := h.loopNotificationItems(ctx, "")
	if err != nil {
		return nil, err
	}
	items = append(items, loops...)
	terminals, err := h.terminalNotificationItems(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range terminals {
		if _, registered := labels[item.WorkspaceID]; item.WorkspaceID == "" || registered {
			items = append(items, item)
		}
	}
	upgrades, err := h.migrationNotificationItems(ctx, labels)
	if err != nil {
		return nil, err
	}
	items = append(items, upgrades...)
	notices, err := h.queuedOperatorNotificationItems(ctx, scope, labels)
	if err != nil {
		return nil, err
	}
	items = append(items, notices...)
	failures, err := h.automationFailureNotificationItems(ctx, observer, scope, labels)
	if err != nil {
		return nil, err
	}
	items = append(items, failures...)
	mcpAuthGrants, err := h.mcpAuthGrantNotificationItems(ctx, labels)
	if err != nil {
		return nil, err
	}
	items = append(items, mcpAuthGrants...)
	applyBellWorkspaceLabels(items, labels)
	return items, nil
}

func applyBellWorkspaceLabels(items []contract.AttentionNotificationPayload, labels map[string]string) {
	for index := range items {
		if items[index].WorkspaceLabel != "" {
			continue
		}
		items[index].WorkspaceLabel = labels[items[index].WorkspaceID]
		if items[index].WorkspaceLabel == "" {
			items[index].WorkspaceLabel = items[index].WorkspaceID
			if items[index].WorkspaceID == "" {
				items[index].WorkspaceLabel = userScopeLabel
			}
		}
	}
}

func (h *BaseHandlers) sessionNotificationItems(ctx context.Context) ([]contract.AttentionNotificationPayload, error) {
	manager, ok := h.Sessions.(SessionPageManager)
	if !ok {
		return nil, errors.New("api: session notification source is unavailable")
	}
	queries := []session.ListQuery{
		{
			ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, AttentionOnly: true,
			Sort: session.ListSortAttention, Limit: session.MaxListLimit,
			SkipTotal: true, SkipDecorations: true,
		},
		{
			ReadScope: store.ReadScope{
				AllProfiles: true,
			},
			AllWorkspaces:   true,
			Badges:          []session.Badge{session.BadgeDone},
			Sort:            session.ListSortAttention,
			Limit:           session.MaxListLimit,
			SkipTotal:       true,
			SkipDecorations: true,
		},
	}
	items := make([]contract.AttentionNotificationPayload, 0)
	for _, query := range queries {
		rows, err := sessionNotificationQueryItems(ctx, manager, query)
		if err != nil {
			return nil, err
		}
		items = append(items, rows...)
	}
	return items, nil
}

func sessionNotificationQueryItems(
	ctx context.Context, manager SessionPageManager, query session.ListQuery,
) ([]contract.AttentionNotificationPayload, error) {
	items := make([]contract.AttentionNotificationPayload, 0)
	for {
		page, err := manager.ListPage(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, info := range page.Sessions {
			badge := session.BadgeForInfo(info)
			class := session.ClassForBadge(badge)
			if class == session.AttentionNone {
				continue
			}
			at := info.UpdatedAt
			if info.AttentionChangedAt != nil {
				at = *info.AttentionChangedAt
			}
			title := strings.TrimSpace(info.Name)
			if title == "" {
				title = info.ID
			}
			reason := string(badge)
			if info.LaterReturnedAt != nil {
				reason = session.LaterReturnReason
			}
			for _, interaction := range info.PendingInteractions {
				if interaction.Status == store.PendingInteractionStatusPending && interaction.Title != "" {
					reason = interaction.Title
					break
				}
			}
			items = append(items, contract.AttentionNotificationPayload{
				ID: attention.Identity(
					"session", info.ProfileID, info.WorkspaceID, info.ID, string(badge),
					strconv.FormatInt(sessionNotificationRevision(info), 10),
				),
				Kind: "session", SourceID: info.ID, WorkspaceID: info.WorkspaceID, Title: title,
				Detail: reason, Badge: string(badge), AgentName: info.AgentName, OccurredAt: at,
				SessionType: string(info.Type), InstanceID: info.InstanceID,
				Finished: class == session.AttentionFinished,
			})
		}
		if !page.HasMore {
			return items, nil
		}
		if page.NextCursor == "" || page.NextCursor == query.Cursor {
			return nil, errors.New("api: session notification cursor did not advance")
		}
		query.Cursor = page.NextCursor
	}
}

func loopNotificationKey(workspace, run, node string, generation, item int) string {
	return attention.Identity(workspace, run, node, strconv.Itoa(generation), strconv.Itoa(item))
}

func (h *BaseHandlers) loopNotificationItems(
	ctx context.Context, workspace string,
) ([]contract.AttentionNotificationPayload, error) {
	items := make([]contract.AttentionNotificationPayload, 0)
	requests := make(map[string]bool)
	query := LoopRequestListQuery{
		AllWorkspaces: true,
		ReadScope:     store.ReadScope{AllProfiles: true},
		State:         store.PendingInteractionStatusPending,
		Limit:         200,
	}
	for {
		page, err := h.Loops.ListLoopRequests(ctx, workspace, query)
		if err != nil {
			return nil, err
		}
		for _, request := range page.Items {
			key := loopNotificationKey(
				request.WorkspaceID,
				request.LoopRunID,
				request.NodeID,
				request.Generation,
				request.ItemIndex,
			)
			requests[key] = true
			items = append(items, contract.AttentionNotificationPayload{
				ID: attention.Identity(
					"loop-request",
					key,
					request.OpenedAt.UTC().Format(time.RFC3339Nano),
				),
				Kind:        "loop-request",
				SourceID:    key,
				WorkspaceID: request.WorkspaceID,
				Title:       request.NodeID,
				RunID:       request.LoopRunID,
				NodeID:      request.NodeID,
				ItemIndex:   request.ItemIndex,
				Generation:  request.Generation,
				LoopName:    request.LoopName,
				RequestKind: request.Kind,
				OccurredAt:  request.OpenedAt,
			})
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == query.Cursor {
			return nil, errors.New("api: loop request notification cursor did not advance")
		}
		query.Cursor = page.NextCursor
	}
	nodes, err := h.loopNodeNotificationItems(ctx, workspace, requests)
	if err != nil {
		return nil, err
	}
	items = append(items, nodes...)

	return items, nil
}

func (h *BaseHandlers) terminalNotificationItems(
	ctx context.Context,
) ([]contract.AttentionNotificationPayload, error) {
	items := make([]contract.AttentionNotificationPayload, 0)

	reader, ok := h.Terminal.(interface {
		InputRequestsAggregate(context.Context, store.ReadScope) ([]terminalpkg.PendingInputRequest, error)
	})
	if !ok {
		return nil, errors.New("terminal input aggregate unavailable")
	}
	requests, err := reader.InputRequestsAggregate(ctx, store.ReadScope{AllProfiles: true})
	if err != nil {
		return nil, err
	}
	for _, request := range requests {
		title := "Terminal input requested"
		if request.Redacted {
			title = "Private terminal input requested"
		}
		items = append(items, contract.AttentionNotificationPayload{
			ID: attention.Identity(
				"terminal-input",
				request.ProfileID,
				request.WorkspaceID,
				string(request.ID),
			),
			Kind:        "terminal-input",
			SourceID:    string(request.ID),
			WorkspaceID: request.WorkspaceID,
			TerminalID:  string(request.TerminalID),
			Title:       title,
			Detail:      request.Reason,
			AgentName:   request.Requester.ID,
			Redacted:    request.Redacted,
			OccurredAt:  request.RequestedAt,
		})
	}
	return items, nil
}

func (h *BaseHandlers) loopNodeNotificationItems(
	ctx context.Context, workspace string, requests map[string]bool,
) ([]contract.AttentionNotificationPayload, error) {
	items := make([]contract.AttentionNotificationPayload, 0)

	for _, state := range []string{"waiting", "attention"} {
		query := LoopNodeListQuery{
			AllWorkspaces: true,
			ReadScope:     store.ReadScope{AllProfiles: true},
			State:         state,
			Limit:         200,
		}
		for {
			page, err := h.Loops.ListLoopNodes(ctx, workspace, query)
			if err != nil {
				return nil, err
			}
			for _, node := range page.Items {
				key := loopNotificationKey(
					node.WorkspaceID,
					node.LoopRunID,
					node.NodeID,
					node.Generation,
					node.ItemIndex,
				)
				if requests[key] {
					continue
				}
				items = append(items, contract.AttentionNotificationPayload{
					ID: attention.Identity(
						"loop-node",
						key,
						state,
						node.StateAt.UTC().Format(time.RFC3339Nano),
					),
					Kind:        "loop-node",
					SourceID:    key,
					WorkspaceID: node.WorkspaceID,
					Title:       fmt.Sprintf("%s — %s", node.LoopName, node.NodeID),
					Detail:      state,
					RunID:       node.LoopRunID,
					NodeID:      node.NodeID,
					ItemIndex:   node.ItemIndex,
					Generation:  node.Generation,
					LoopName:    node.LoopName,
					OccurredAt:  node.StateAt,
				})
			}
			if page.NextCursor == "" {
				break
			}
			if page.NextCursor == query.Cursor {
				return nil, errors.New("api: loop node notification cursor did not advance")
			}
			query.Cursor = page.NextCursor
		}
	}
	return items, nil
}

// MarkSessionSeen advances the transport fence once without creating new attention.
// Normalize only that exact seen fence; subsequent source changes retain their own revision.
func sessionNotificationRevision(info *session.Info) int64 {
	revision := info.AttentionRevision
	if revision > 0 && info.LastSeenAt != nil && revision == info.LastSeenRevision &&
		info.LastSettledRevision < revision {
		return revision - 1
	}
	return revision
}
