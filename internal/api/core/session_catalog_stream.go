package core

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const sessionCatalogChangedEvent = "session_catalog_changed"

// sessionCatalogStreamBatchLimit bounds one drain, so a busy stream still reaches its keep-alive and done checks.
const sessionCatalogStreamBatchLimit = 64

// StreamSessionCatalog emits workspace-identified wake signals for catalog reconciliation.
func (h *BaseHandlers) StreamSessionCatalog(c *gin.Context) {
	if !h.requireOperatorOrGrantedAgent(c, "session catalog stream") {
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	subscriber, ok := h.Sessions.(SessionCatalogEventSubscriber)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session catalog stream is required"))
		return
	}
	scope, err := h.parseSessionCatalogScope(c)
	if err != nil {
		if isProfileDomainError(err) {
			respondProfileError(c, err)
		} else {
			h.respondError(c, http.StatusBadRequest, err)
		}
		return
	}
	// A background stream from another computer cannot acknowledge operator notices.
	principal, remote := remotehost.PrincipalFromContext(c.Request.Context())
	scope.ExcludeOperatorNotifications = remote && (!principal.Browser || principal.Mobile())
	events, cancel, err := subscriber.SubscribeSessionCatalogEvents(c.Request.Context(), scope)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	owners, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		cancel()
		respondProfileError(c, err)
		return
	}

	writer, closeStream, ok := h.prepareEventStream(c)
	if !ok {
		cancel()
		return
	}
	defer closeStream()
	if h.SessionProcesses != nil {
		defer h.SessionProcesses.Acquire()()
	}
	defer cancel()
	if err := WriteSSEComment(writer, "session catalog stream ready"); err != nil {
		h.logSSEWriteFailure(sessionCatalogChangedEvent, err)
		return
	}

	h.streamSessionCatalogEvents(c, writer, events, owners, actor)
}

func (h *BaseHandlers) streamSessionCatalogEvents(
	c *gin.Context,
	writer FlushWriter,
	events <-chan session.CatalogEvent,
	owners map[string]profileOwnerIdentity,
	actor workspaceaccess.ActorRef,
) {
	state := &sessionCatalogStreamState{owners: owners}
	keepAlive := newSSEKeepAlive()
	defer keepAlive.Stop()
	for {
		select {
		case <-keepAlive.C:
			if err := WriteSSEComment(writer, sessionStreamKeepAliveComment); err != nil {
				return
			}
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case event, open := <-events:
			if !open {
				return
			}
			// One instance payload per batch keeps bursts of tool events from repeating its reads.
			state.instances = newInstanceUpdateBatch()
			for _, batched := range drainSessionCatalogEvents(event, events) {
				if !h.writeSessionCatalogEvent(c, writer, batched, actor, state) {
					return
				}
			}
		}
	}
}

// sessionCatalogStreamState keeps the profile owners of one stream and the instance updates of its current batch.
type sessionCatalogStreamState struct {
	owners    map[string]profileOwnerIdentity
	instances *instanceUpdateBatch
}

// drainSessionCatalogEvents returns the first event with the events already buffered behind it.
func drainSessionCatalogEvents(first session.CatalogEvent, events <-chan session.CatalogEvent) []session.CatalogEvent {
	batch := []session.CatalogEvent{first}
	for len(batch) < sessionCatalogStreamBatchLimit {
		select {
		case event, open := <-events:
			if !open {
				return batch
			}
			batch = append(batch, event)
		default:
			return batch
		}
	}
	return batch
}

// writeSessionCatalogEvent writes one catalog event and reports whether the stream can continue.
func (h *BaseHandlers) writeSessionCatalogEvent(
	c *gin.Context,
	writer FlushWriter,
	event session.CatalogEvent,
	actor workspaceaccess.ActorRef,
	state *sessionCatalogStreamState,
) bool {
	if event.Name == session.CatalogEventNameMessage {
		if err := h.writeCatalogMessage(c, writer, actor, event); err != nil {
			h.logSSEWriteFailure(contract.SessionMessageEvent, err)
			return false
		}
		return true
	}
	if event.Name == session.CatalogEventNameMCPAuthGrantRejected && !actor.Operator {
		return true
	}
	owner, found := state.owners[event.ProfileID]
	if !found {
		owners, err := h.profileOwnerIdentities(c.Request.Context())
		if err != nil {
			h.logSSEWriteFailure(sessionCatalogChangedEvent, err)
			return false
		}
		state.owners = owners
		owner, found = owners[event.ProfileID]
	}
	if !found {
		h.logSSEWriteFailure(
			sessionCatalogChangedEvent,
			fmt.Errorf("profile owner %q not found", event.ProfileID),
		)
		return false
	}
	event.ProfileName = owner.Name
	if err := h.writeInstanceCatalogEvent(c, writer, event, actor, state.instances); err != nil {
		h.logSSEWriteFailure("agent_instance.updated", err)
		return false
	}
	if event.InstanceID != "" {
		return true
	}
	name, data := sessionCatalogSSEMessage(event)
	if err := WriteSSE(writer, SSEMessage{
		ID:   strconv.FormatInt(event.Sequence, 10),
		Name: name,
		Data: data,
	}); err != nil {
		h.logSSEWriteFailure(name, err)
		return false
	}
	return true
}

func (h *BaseHandlers) parseSessionCatalogScope(c *gin.Context) (session.CatalogScope, error) {
	readScope, allWorkspaces, workspaceID, err := h.parseSessionCatalogReadScope(c)
	if err != nil {
		return session.CatalogScope{}, err
	}
	cursor := eventStreamCursor(c)
	afterSequence, err := parseLastEventID(cursor, h.transportName())
	if err != nil {
		return session.CatalogScope{}, err
	}
	replay := cursor != ""
	if allWorkspaces {
		return session.CatalogScope{
			ReadScope:     readScope,
			AllWorkspaces: true,
			Replay:        replay,
			ReplayAfter:   afterSequence,
		}, nil
	}
	return session.CatalogScope{
		ReadScope:   readScope,
		WorkspaceID: workspaceID,
		Replay:      replay,
		ReplayAfter: afterSequence,
	}, nil
}

func (h *BaseHandlers) parseSessionCatalogReadScope(
	c *gin.Context,
) (store.ReadScope, bool, string, error) {
	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		return store.ReadScope{}, false, "", err
	}
	allWorkspaces, workspaceID, err := h.parseSessionCatalogWorkspace(c)
	if err != nil {
		return store.ReadScope{}, false, "", err
	}
	return readScope, allWorkspaces, workspaceID, nil
}

func (h *BaseHandlers) parseSessionCatalogWorkspace(c *gin.Context) (bool, string, error) {
	allWorkspaces, err := parseBoolQuery(c, "all_workspaces")
	if err != nil {
		return false, "", err
	}
	workspaceRef := strings.TrimSpace(c.Query("workspace_id"))
	if routeRef := c.Param("workspace_id"); routeRef != "" {
		if workspaceRef != "" && workspaceRef != routeRef {
			return false, "", fmt.Errorf("%w: conflicting workspace_id", session.ErrCatalogScopeInvalid)
		}
		workspaceRef = routeRef
	}
	if (workspaceRef != "") == allWorkspaces {
		return false, "", fmt.Errorf(
			"%w: choose exactly one workspace_id or all_workspaces=true",
			session.ErrCatalogScopeInvalid,
		)
	}
	if allWorkspaces {
		return true, "", nil
	}
	if workspaceRef == workspaceaccess.UserSelector {
		return false, workspaceaccess.UserSelector, nil
	}
	workspaceID, err := h.lookupWorkspaceID(c.Request.Context(), workspaceRef)
	if err != nil {
		return false, "", fmt.Errorf("api: resolve session catalog workspace: %w", err)
	}
	return false, workspaceID, nil
}

func sessionCatalogSSEMessage(event session.CatalogEvent) (string, any) {
	if event.Name == session.CatalogEventNameMCPAuthGrantRejected && event.MCPAuthGrantRejection != nil {
		notice := *event.MCPAuthGrantRejection
		payload, title, body := mcpAuthGrantNoticePayload(notice)
		return string(event.Name), contract.MCPAuthGrantRejectedEventPayload{
			OccurrenceID: notice.ID, ProfileID: event.ProfileID, ProfileName: event.ProfileName,
			WorkspaceID: notice.WorkspaceID, Title: title, Body: body, At: notice.Failure.OccurredAt, MCPAuth: payload,
		}
	}
	if event.Name == session.CatalogEventNameOperatorNotification && event.OperatorNotification != nil {
		notification := event.OperatorNotification
		return string(session.CatalogEventNameOperatorNotification), contract.OperatorNotificationEventPayload{
			Kind: notification.Kind, Action: notification.Action, Resource: notification.Resource,
			NotificationID: notification.NotificationID,
			SessionID:      notification.SessionID, ProfileID: event.ProfileID, ProfileName: event.ProfileName,
			WorkspaceID: notification.WorkspaceID,
			Title:       notification.Title, Body: notification.Body, At: notification.At,
		}
	}
	if event.Name == session.CatalogEventNameAttention && event.Attention != nil {
		return string(session.CatalogEventNameAttention), contract.SessionAttentionEventPayload{
			SessionID: event.Attention.SessionID, SourceSessionID: event.Attention.SourceSessionID,
			ProfileID: event.ProfileID, ProfileName: event.ProfileName,
			WorkspaceID: event.Attention.WorkspaceID,
			From:        event.Attention.From, To: event.Attention.To,
			Class: event.Attention.Class, At: event.Attention.At,
		}
	}
	if event.Name == session.CatalogEventNameSide {
		return string(event.Name), sessionCatalogEventPayload(event)
	}
	return sessionCatalogChangedEvent, sessionCatalogEventPayload(event)
}

func sessionCatalogEventPayload(event session.CatalogEvent) contract.SessionCatalogEventPayload {
	name := ""
	if event.Name == session.CatalogEventNameSide {
		name = string(event.Name)
	}
	return contract.SessionCatalogEventPayload{
		Name:                     name,
		NameChanged:              event.NameChanged,
		ExecutionLocationChanged: event.ExecutionLocationChanged,
		ActivityOnly:             event.TurnProgress,
		Kind:                     string(event.Kind),
		ProfileID:                event.ProfileID,
		ProfileName:              event.ProfileName,
		WorkspaceID:              event.WorkspaceID,
		SessionID:                event.SessionID,
		SideSessionID:            event.SideSessionID,
	}
}
