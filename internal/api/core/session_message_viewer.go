package core

import (
	"context"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const senderComputer = "computer"

// SessionMessageViewer shares the attribution rules for messages and session creators.
// Only a single page can reuse decisions. Each stream event checks access again.
type SessionMessageViewer struct {
	Actor              workspaceaccess.ActorRef
	Policy             workspaceaccess.Policy
	access             map[workspaceaccess.TargetRef]bool
	aggregateReceivers bool
}

func (v SessionMessageViewer) readable(ctx context.Context, workspace, profile string) bool {
	if v.Actor.Operator {
		return true
	}
	if v.Policy == nil || v.Actor.SessionID == "" {
		return false
	}
	target := workspaceaccess.ScopeTarget(workspace, profile)
	if allowed, known := v.access[target]; known {
		return allowed
	}
	decision, err := v.Policy.Authorize(
		ctx,
		workspaceaccess.Request{Actor: v.Actor, Target: target, ReadOnly: true, Seam: workspaceaccess.SeamCatalog},
	)
	allowed := err == nil && decision.Allowed
	if v.access != nil {
		v.access[target] = allowed
	}
	return allowed
}

func (v SessionMessageViewer) visible(ctx context.Context, kind, workspace, profile, receiver string) bool {
	switch kind {
	case acp.PromptOriginKindSession:
		return v.readable(ctx, workspace, profile)
	case senderComputer, "device":
		return (v.Actor.Operator && v.Actor.Kind == workspaceaccess.ActorHuman) ||
			(v.Actor.Kind == workspaceaccess.ActorAgentSession && receiver != "" && v.Actor.SessionID == receiver)
	default:
		return false
	}
}

// StartedBy excludes remote creators from every agent payload, including the new session.
func (v SessionMessageViewer) StartedBy(ctx context.Context, source store.SessionStartedBy) *contract.SessionStartedBy {
	if source.Kind == "" {
		return nil
	}
	if !v.visible(ctx, source.Kind, source.WorkspaceID, source.ProfileID, "") {
		return &contract.SessionStartedBy{Hidden: true}
	}
	result := &contract.SessionStartedBy{
		Kind:         source.Kind,
		ComputerName: source.ComputerName,
		SessionID:    source.SessionID,
		WorkspaceID:  source.WorkspaceID,
		ProfileID:    source.ProfileID,
		Title:        source.Title,
	}
	if source.Kind == senderComputer {
		result.ComputerID = source.ComputerID
	}
	return result
}

func (v SessionMessageViewer) project(
	ctx context.Context,
	r *store.SessionMessageReceipt,
	profile string,
) (contract.SessionMessagePayload, bool) {
	receiver := workspaceaccess.ScopeTarget(r.ReceiverWorkspaceID, profile)
	if !v.aggregateReceivers && !workspaceaccess.DispatchDecision(ctx, v.Actor.SessionID, receiver).Allowed &&
		!v.readable(ctx, r.ReceiverWorkspaceID, profile) {
		return contract.SessionMessagePayload{}, false
	}
	item := contract.SessionMessagePayload{
		ID: r.ItemID, Kind: r.Kind, CreatedAt: r.CreatedAt,
		To:   contract.SessionMessageReceiver{SessionID: r.ReceiverSessionID, WorkspaceID: r.ReceiverWorkspaceID},
		From: contract.SessionMessageSender{Hidden: true},
	}
	known := r.SenderKind != acp.PromptOriginKindSession || strings.TrimSpace(r.SenderProfileID) != ""
	if known && v.visible(ctx, r.SenderKind, r.SenderWorkspaceID, r.SenderProfileID, r.ReceiverSessionID) {
		item.From = contract.SessionMessageSender{
			Kind:         r.SenderKind,
			ComputerName: r.SenderComputerName,
			SessionID:    r.SenderSessionID,
			WorkspaceID:  r.SenderWorkspaceID,
			Title:        r.SenderTitle,
			AgentName:    r.SenderAgentName,
		}
		if r.SenderKind == senderComputer {
			item.From.ComputerID = r.SenderComputerID
		}
	}
	return item, true
}

func (h *BaseHandlers) writeCatalogMessage(
	c *gin.Context,
	writer FlushWriter,
	actor workspaceaccess.ActorRef,
	event session.CatalogEvent,
) error {
	r := event.Message
	if r == nil || r.ReceiverSessionID != event.SessionID || r.ReceiverWorkspaceID != event.WorkspaceID {
		return nil
	}
	viewer := SessionMessageViewer{Actor: actor, Policy: h.WorkspaceAccess}
	item, ok := viewer.project(c.Request.Context(), r, event.ProfileID)
	if !ok {
		return nil
	}
	return WriteSSE(
		writer,
		SSEMessage{ID: strconv.FormatInt(event.Sequence, 10), Name: contract.SessionMessageEvent, Data: item},
	)
}
