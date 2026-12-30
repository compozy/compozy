package core

import (
	"database/sql"
	"errors"
	"strconv"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

// instanceUpdateBatch remembers the instance updates of catalog events that arrived together.
// The stream drains the batch before it reads any payload, so the first payload is current for the batch.
type instanceUpdateBatch struct {
	origins map[string]string
	written map[string]struct{}
}

func newInstanceUpdateBatch() *instanceUpdateBatch {
	return &instanceUpdateBatch{origins: map[string]string{}, written: map[string]struct{}{}}
}

func (h *BaseHandlers) writeInstanceCatalogEvent(
	c *gin.Context,
	writer FlushWriter,
	event session.CatalogEvent,
	actor workspaceaccess.ActorRef,
	batch *instanceUpdateBatch,
) error {
	api := h.AgentInstances
	if api == nil {
		return nil
	}
	id, err := batch.instanceID(c, api, event)
	if err != nil || id == "" {
		return err
	}
	if _, written := batch.written[id]; written {
		return nil
	}
	instance, err := api.Store.Get(c.Request.Context(), id)
	if errors.Is(err, agentinstance.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// A descendant can belong to another workspace; its stream must not reveal the owner's instance.
	if instance.ProfileID != event.ProfileID || instance.WorkspaceID != event.WorkspaceID {
		return nil
	}
	if err := api.Authority.Authorize(c.Request.Context(), actor, instance, "list"); err != nil {
		if errors.Is(err, agentinstance.ErrForbidden) {
			return nil
		}
		return err
	}
	payload, err := api.Payload(c.Request.Context(), instance)
	if err != nil {
		return err
	}
	if err := WriteSSE(
		writer,
		SSEMessage{ID: strconv.FormatInt(event.Sequence, 10), Name: "agent_instance.updated", Data: payload},
	); err != nil {
		return err
	}
	batch.written[id] = struct{}{}
	return nil
}

// instanceID resolves the instance of one event and reads each session origin once per batch.
func (b *instanceUpdateBatch) instanceID(
	c *gin.Context,
	api *AgentInstanceAPI,
	event session.CatalogEvent,
) (string, error) {
	if event.InstanceID != "" || event.SessionID == "" || api.Authority.Callers == nil {
		return event.InstanceID, nil
	}
	if id, found := b.origins[event.SessionID]; found {
		return id, nil
	}
	id, err := api.Authority.Callers.OriginatingInstanceID(c.Request.Context(), event.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		id, err = "", nil
	}
	if err != nil {
		return "", err
	}
	b.origins[event.SessionID] = id
	return id, nil
}
