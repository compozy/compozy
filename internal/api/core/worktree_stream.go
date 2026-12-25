package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

const (
	worktreeCatalogChangedEvent = "worktree_catalog_changed"
	worktreeReplayLimit         = 500
	worktreeStreamMaxBackoff    = time.Second
)

func (h *BaseHandlers) StreamWorktreeCatalog(c *gin.Context) {
	subscriber, ok := h.Worktrees.(WorktreeCatalogEventSubscriber)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: worktree catalog stream is required"))
		return
	}
	events, cancel, err := subscriber.SubscribeWorktreeCatalogEvents(c.Request.Context())
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	writer, closeStream, ok := h.prepareEventStream(c)
	if !ok {
		cancel()
		return
	}
	defer closeStream()
	defer cancel()
	if err := WriteSSEComment(writer, "worktree catalog stream ready"); err != nil {
		h.logSSEWriteFailure(worktreeCatalogChangedEvent, err)
		return
	}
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
			if err := WriteSSE(writer, SSEMessage{
				Name: worktreeCatalogChangedEvent,
				Data: contract.WorktreeCatalogEventPayload{
					Kind: string(event.Kind), WorkspaceID: event.WorkspaceID, WorktreeID: event.WorktreeID,
					Error: event.Error,
				},
			}); err != nil {
				h.logSSEWriteFailure(worktreeCatalogChangedEvent, err)
				return
			}
		}
	}
}

func (h *BaseHandlers) StreamWorktree(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	if h.Observer == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: observer is required"))
		return
	}
	inspection, err := h.Worktrees.Inspect(c.Request.Context(), scope.RegistryID, id)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	worktreeID := inspection.Worktree.ID
	afterSequence, err := h.parseWorktreeAfterSequence(c)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	writer, err := PrepareSSE(c)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	if err := WriteSSEComment(writer, "worktree stream ready"); err != nil {
		h.logSSEWriteFailure("worktree_stream", err)
		return
	}
	// Read the ledger head before initial replay so every row at or below scan is
	// visible to that replay and subsequent polls can skip QueryEvents while idle.
	scan, headErr := h.Observer.EventSequenceHead(c.Request.Context())
	headAvailable := headErr == nil
	query := store.EventSummaryQuery{
		ReadScope:   store.ReadScope{AllProfiles: true},
		WorkspaceID: scope.RegistryID, WorktreeID: worktreeID, AfterSequence: afterSequence, Limit: worktreeReplayLimit,
	}
	afterSequence, ok = h.replayWorktreeEvents(c, writer, query)
	if !ok {
		return
	}
	if headAvailable {
		scan = max(afterSequence, scan)
	}
	h.pollWorktreeEvents(c, writer, query, afterSequence, scan, headAvailable)
}

func (h *BaseHandlers) pollWorktreeEvents(
	c *gin.Context,
	writer FlushWriter,
	query store.EventSummaryQuery,
	afterSequence int64,
	scan int64,
	headAvailable bool,
) {
	baseInterval := h.PollInterval
	if baseInterval <= 0 {
		baseInterval = defaultPollInterval
	}
	maxInterval := max(baseInterval, worktreeStreamMaxBackoff)
	currentInterval := baseInterval
	timer := time.NewTimer(currentInterval)
	defer timer.Stop()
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
		case <-timer.C:
			head, pollHeadErr := h.Observer.EventSequenceHead(c.Request.Context())
			if pollHeadErr == nil && headAvailable && head <= scan {
				currentInterval = min(currentInterval*2, maxInterval)
				timer.Reset(currentInterval)
				continue
			}
			if pollHeadErr == nil {
				headAvailable = true
				query.AfterSequence = max(afterSequence, scan)
			} else {
				headAvailable = false
				query.AfterSequence = afterSequence
			}
			nextAfter, replayOK := h.replayWorktreeEvents(c, writer, query)
			if !replayOK {
				return
			}
			advanced := nextAfter > afterSequence || (pollHeadErr == nil && head > scan)
			afterSequence = nextAfter
			if pollHeadErr == nil {
				scan = max(afterSequence, head)
			}
			if advanced {
				currentInterval = baseInterval
			} else {
				currentInterval = min(currentInterval*2, maxInterval)
			}
			timer.Reset(currentInterval)
		}
	}
}

func (h *BaseHandlers) replayWorktreeEvents(
	c *gin.Context,
	writer FlushWriter,
	query store.EventSummaryQuery,
) (int64, bool) {
	cursor := query.AfterSequence
	for {
		query.AfterSequence = cursor
		events, err := h.Observer.QueryEvents(c.Request.Context(), query)
		if err != nil {
			h.writeSSEBestEffort(writer, SSEMessage{Name: handlersErrorKey, Data: ErrorPayloadForError(err)})
			return cursor, false
		}
		for _, event := range events {
			if event.Sequence <= cursor {
				continue
			}
			payload := event.ContentValue()
			if len(payload) == 0 {
				payload = json.RawMessage("{}")
			}
			if err := WriteSSE(writer, SSEMessage{
				ID: strconv.FormatInt(event.Sequence, 10), Name: event.Type, Data: payload,
			}); err != nil {
				h.logSSEWriteFailure(event.Type, err)
				return cursor, false
			}
			cursor = event.Sequence
		}
		if len(events) < query.Limit {
			return cursor, true
		}
	}
}

func (h *BaseHandlers) parseWorktreeAfterSequence(c *gin.Context) (int64, error) {
	raw := strings.TrimSpace(c.Query("after_sequence"))
	if lastEventID := strings.TrimSpace(c.GetHeader("Last-Event-ID")); lastEventID != "" {
		raw = lastEventID
	}
	if raw == "" {
		return 0, nil
	}
	sequence, err := parseLastEventID(raw, h.transportName())
	if err != nil {
		return 0, fmt.Errorf("invalid worktree stream cursor: %w", err)
	}
	return sequence, nil
}

var _ WorktreeCatalogEventSubscriber = (*worktree.Service)(nil)
