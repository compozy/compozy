package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workref"
	"github.com/gin-gonic/gin"
)

const (
	sessionStreamErrorKey = "error"
)

var errRawStreamStopped = errors.New("raw stream stopped")
var errRawGapRead = errors.New("raw stream gap read failed")

type sessionStreamOptions struct {
	partsPatch         bool
	frameMode          string
	expectedEpoch      *int64
	expectedGeneration *int64
}

func parseSessionStreamOptions(c *gin.Context) (sessionStreamOptions, error) {
	frameMode := strings.TrimSpace(c.Query("frames"))
	if frameMode == "" {
		frameMode = contract.SessionStreamFrameTranscript
	}
	switch frameMode {
	case contract.SessionStreamFrameRaw, contract.SessionStreamFrameTranscript:
	default:
		return sessionStreamOptions{}, fmt.Errorf("invalid frames query: %q", frameMode)
	}

	if replay, supplied := c.GetQuery("replay"); supplied {
		return sessionStreamOptions{}, fmt.Errorf("replay query is no longer supported: %q", strings.TrimSpace(replay))
	}
	expectedEpoch, err := parseSessionStreamExpected(c, "epoch", frameMode)
	if err != nil {
		return sessionStreamOptions{}, err
	}
	expectedGeneration, err := parseSessionStreamExpected(c, "generation", frameMode)
	if err != nil {
		return sessionStreamOptions{}, err
	}

	return sessionStreamOptions{
		frameMode:          frameMode,
		partsPatch:         frameMode == contract.SessionStreamFrameTranscript && c.Query("parts_patch") == "true",
		expectedEpoch:      expectedEpoch,
		expectedGeneration: expectedGeneration,
	}, nil
}

func parseSessionStreamExpected(c *gin.Context, name string, frameMode string) (*int64, error) {
	if frameMode == contract.SessionStreamFrameRaw {
		return nil, nil
	}
	raw, ok := c.GetQuery(name)
	if !ok {
		return nil, nil
	}
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("invalid %s query: value is required when supplied", name)
	}
	value, err := ParseOptionalInt64(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid %s query: %w", name, err)
	}
	if value < 0 {
		return nil, fmt.Errorf("invalid %s query: value must be non-negative", name)
	}
	return &value, nil
}

func parseLastEventID(lastEventID string, transportName string) (int64, error) {
	trimmed := strings.TrimSpace(lastEventID)
	if trimmed == "" {
		return 0, nil
	}

	after, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid Last-Event-ID %q: %w", transportName, trimmed, err)
	}
	if after < 0 {
		return 0, fmt.Errorf("%s: invalid Last-Event-ID %q: sequence must be non-negative", transportName, trimmed)
	}
	return after, nil
}

func (h *BaseHandlers) streamSessionWithMode(
	c *gin.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	query store.EventQuery,
	initial []store.SessionEvent,
	options sessionStreamOptions,
	subscription sessionEventStreamSubscription,
) {
	switch options.frameMode {
	case contract.SessionStreamFrameRaw:
		h.streamRawSessionEvents(c, writer, sessionID, info, query, initial, subscription)
	default:
		h.streamTranscriptSessionEvents(c, writer, sessionID, info, query, initial, options, subscription)
	}
}

func (h *BaseHandlers) streamRawSessionEvents(
	c *gin.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	query store.EventQuery,
	initial []store.SessionEvent,
	subscription sessionEventStreamSubscription,
) {
	defer subscription.cancelIfActive()

	afterSequence, terminal, err := h.writeRawCatchUp(c.Request.Context(), writer, sessionID, info, query, initial)
	if err != nil {
		h.writeTranscriptStreamError(writer, err)
		return
	}
	// A retained stop belongs to a past runtime after resume. The current
	// lifecycle also catches a stop that settled while replay was draining.
	latest, err := h.Sessions.Status(c.Request.Context(), sessionID)
	if err != nil {
		h.writeTranscriptStreamError(writer, err)
		return
	}
	if latest != nil {
		info = latest
	}
	if info != nil && session.IsTerminalState(info.State) {
		if !terminal {
			h.logSSEWriteFailure("session_stopped", h.writeSessionStoppedEvent(writer, info))
		}
		return
	}

	pollQuery := query
	pollQuery.Limit = defaultSessionReadLimit
	pollQuery.Forward = true
	if subscription.active() {
		h.pushAndStreamSessionEvents(c, writer, sessionID, info, pollQuery, afterSequence, subscription)
		return
	}
	h.pollAndStreamSessionEvents(c, writer, sessionID, info, pollQuery, afterSequence)
}

func (h *BaseHandlers) writeRawCatchUp(
	ctx context.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	query store.EventQuery,
	page []store.SessionEvent,
) (int64, bool, error) {
	cursor := query.AfterSequence
	terminal := false
	for {
		if err := ctx.Err(); err != nil {
			return cursor, terminal, err
		}
		next, err := h.writeSessionEventBatch(ctx, writer, page, info)
		if err != nil {
			return cursor, terminal, err
		}
		for _, event := range page {
			terminal = terminal || event.Type == session.EventTypeSessionStopped
		}
		if len(page) > 0 && next <= cursor {
			return cursor, terminal, fmt.Errorf("raw catch-up cursor did not advance beyond %d", cursor)
		}
		cursor = max(cursor, next)
		if query.Limit <= 0 || len(page) < query.Limit || len(page) == 0 {
			return cursor, terminal, nil
		}
		query.AfterSequence, query.Forward = cursor, true
		page, err = h.Sessions.Events(ctx, sessionID, query)
		if err != nil {
			return cursor, terminal, err
		}
	}
}

func (h *BaseHandlers) writeSessionEventBatch(
	ctx context.Context,
	writer FlushWriter,
	events []store.SessionEvent,
	info *session.Info,
) (int64, error) {
	payloadInfo := info
	if !h.IncludeSessionWorkspaceInSSE {
		payloadInfo = nil
	}
	var afterSequence int64
	for _, event := range events {
		afterSequence = event.Sequence
		if err := WriteSSE(writer, SSEMessage{
			ID:   strconv.FormatInt(event.Sequence, 10),
			Name: event.Type,
			Data: SessionEventPayloadFromEvent(sessionEventFor(ctx, event), payloadInfo),
		}); err != nil {
			return afterSequence, err
		}
	}
	return afterSequence, nil
}

func (h *BaseHandlers) writeRawSequenceGap(
	ctx context.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	query store.EventQuery,
	cursor, throughSequence int64,
) (int64, error) {
	for cursor < throughSequence {
		query.AfterSequence = cursor
		query.Limit = int(min(int64(query.Limit), throughSequence-cursor))
		page, err := h.Sessions.Events(ctx, sessionID, query)
		if err != nil {
			return cursor, errors.Join(errRawGapRead, err)
		}
		end := 0
		stopped := false
		for end < len(page) && page[end].Sequence <= throughSequence {
			stopped = page[end].Type == session.EventTypeSessionStopped
			end++
			if stopped {
				break
			}
		}
		next, err := h.writeSessionEventBatch(ctx, writer, page[:end], info)
		if err != nil {
			return cursor, err
		}
		if stopped {
			return next, errRawStreamStopped
		}
		if end < len(page) || len(page) < query.Limit {
			return throughSequence, nil
		}
		if next <= cursor {
			return cursor, fmt.Errorf("raw sequence gap did not advance beyond %d", cursor)
		}
		cursor = next
	}
	return cursor, nil
}

func (h *BaseHandlers) writeSessionStoppedEvent(writer FlushWriter, latest *session.Info) error {
	if latest == nil || !session.IsTerminalState(latest.State) {
		return nil
	}

	workspaceID, workspacePath := h.streamWorkspaceFields(latest)
	return WriteSSE(writer, SSEMessage{
		Name: session.EventTypeSessionStopped,
		Data: contract.SessionEventPayload{
			SessionID:     latest.ID,
			Type:          session.EventTypeSessionStopped,
			WorkspaceID:   workspaceID,
			WorkspacePath: workspacePath,
			StopReason:    latest.StopReason,
			StopDetail:    latest.StopDetail,
			Failure:       SessionFailurePayloadFromStore(latest.Failure),
			Timestamp:     latest.UpdatedAt,
		},
	})
}

func (h *BaseHandlers) pollAndStreamSessionEvents(
	c *gin.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	pollQuery store.EventQuery,
	afterSequence int64,
) {
	ticker := time.NewTicker(h.PollInterval)
	defer ticker.Stop()
	keepAlive := time.NewTicker(sessionStreamKeepAliveInterval)
	defer keepAlive.Stop()

	currentInfo := info
	streamDone := h.StreamDoneChannel()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-streamDone:
			return
		case <-keepAlive.C:
			if !h.writeKeepAlive(writer) {
				return
			}
		case <-ticker.C:
			if sessionStreamStopped(c.Request.Context(), streamDone) {
				return
			}
			var done bool
			afterSequence, currentInfo, done = h.pollSessionStreamTick(
				c,
				writer,
				sessionID,
				currentInfo,
				pollQuery,
				afterSequence,
			)
			if done || sessionStreamStopped(c.Request.Context(), streamDone) {
				return
			}
		}
	}
}

func (h *BaseHandlers) pushAndStreamSessionEvents(
	c *gin.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	pollQuery store.EventQuery,
	afterSequence int64,
	subscription sessionEventStreamSubscription,
) {
	keepAlive := time.NewTicker(sessionStreamKeepAliveInterval)
	defer keepAlive.Stop()

	currentInfo := info
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case <-keepAlive.C:
			if !h.writeKeepAlive(writer) {
				return
			}
		case event, ok := <-subscription.events:
			if !ok {
				h.logSessionStreamSubscriptionClosed(
					c.Request.Context(), sessionID, currentInfo, contract.SessionStreamFrameRaw, afterSequence,
				)
				subscription.cancelIfActive()
				h.pollAndStreamSessionEvents(c, writer, sessionID, currentInfo, pollQuery, afterSequence)
				return
			}
			if event.Type == contract.SessionStreamEventConsumerDegraded {
				if err := h.writeConsumerDegraded(writer, sessionID, afterSequence, event); err != nil {
					return
				}
				subscription.cancelIfActive()
				h.pollAndStreamSessionEvents(c, writer, sessionID, currentInfo, pollQuery, afterSequence)
				return
			}
			if event.Sequence <= afterSequence {
				continue
			}
			if event.Sequence > afterSequence+1 {
				h.logSessionStreamSequenceGap(
					c.Request.Context(),
					sessionID,
					currentInfo,
					contract.SessionStreamFrameRaw,
					afterSequence,
					event.Sequence,
				)
				// Concurrent writers can publish ahead of an already committed prompt batch.
				var err error
				afterSequence, err = h.writeRawSequenceGap(
					c.Request.Context(), writer, sessionID, currentInfo, pollQuery, afterSequence, event.Sequence-1,
				)
				if errors.Is(err, errRawStreamStopped) {
					return
				}
				if errors.Is(err, errRawGapRead) {
					subscription.cancelIfActive()
					h.pollAndStreamSessionEvents(c, writer, sessionID, currentInfo, pollQuery, afterSequence)
					return
				}
				if err != nil {
					h.writeTranscriptStreamError(writer, err)
					return
				}
			}
			nextSequence, err := h.writeSessionEventBatch(
				c.Request.Context(), writer, []store.SessionEvent{event}, currentInfo,
			)
			if err != nil {
				return
			}
			afterSequence = max(afterSequence, nextSequence)
			if event.Type == session.EventTypeSessionStopped {
				return
			}
		}
	}
}

func (h *BaseHandlers) streamWorkspaceFields(info *session.Info) (string, string) {
	if info == nil || !h.IncludeSessionWorkspaceInSSE {
		return "", ""
	}
	ref := workref.NewPath(info.WorkspaceID, info.Workspace)
	return ref.WorkspaceID, ref.WorkspacePath
}
