package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sse"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const transcriptCommandFullRefreshInterval = 15 * time.Second

type transcriptStreamState struct {
	patches               *transcriptRevisions
	subagentUpdates       <-chan session.SubagentUpdate
	cursor                int64
	usageCursor           int64
	generation            int64
	epoch                 int64
	commandRevision       string
	commandCheckedAt      time.Time
	commandFingerprint    uint64
	commandFingerprintSet bool
}

func (h *BaseHandlers) streamTranscriptSessionEvents(
	c *gin.Context, writer FlushWriter, sessionID string, info *session.Info,
	query store.EventQuery, initial []store.SessionEvent, options sessionStreamOptions,
	subscription sessionEventStreamSubscription,
) {
	defer subscription.cancelIfActive()
	updates, cancel, err := h.subscribeSubagents(c.Request.Context(), sessionID)
	if err != nil {
		h.writeTranscriptStreamError(writer, err)
		return
	}
	defer cancel()

	state, err := h.initializeTranscriptStream(
		c.Request.Context(), writer, sessionID, info, query.AfterSequence, query.Limit, options, initial,
	)
	if err != nil {
		h.writeTranscriptStreamError(writer, fmt.Errorf("initialize transcript stream: %w", err))
		return
	}
	state.subagentUpdates = updates
	if err := h.writeSubagentsSnapshot(c.Request.Context(), writer, sessionID, info); err != nil {
		h.writeTranscriptStreamError(writer, err)
		return
	}
	state, err = h.updateTranscriptCommands(c.Request.Context(), writer, sessionID, state)
	if err != nil {
		h.writeTranscriptStreamError(writer, err)
		return
	}
	if info != nil && info.State == session.StateStopped {
		h.logSSEWriteFailure("session_stopped", h.writeSessionStoppedEvent(writer, info))
		return
	}
	if subscription.active() {
		h.pushAndStreamSessionTranscript(c, writer, sessionID, info, state, query.Limit, subscription)
		return
	}
	h.pollAndStreamSessionTranscript(c, writer, sessionID, info, state, query.Limit)
}

func (h *BaseHandlers) initializeTranscriptStream(
	ctx context.Context, writer FlushWriter, sessionID string, info *session.Info,
	cursor int64, limit int, options sessionStreamOptions, namedEvents []store.SessionEvent,
) (transcriptStreamState, error) {
	var usageCursor int64
	if cursor != 0 {
		var err error
		usageCursor, err = h.writeUsageChangedEvents(ctx, writer, sessionID, cursor, namedEvents)
		if err != nil {
			return transcriptStreamState{}, err
		}
	}
	if err := h.writeGoalSnapshotChangedEvents(ctx, writer, sessionID, cursor, namedEvents); err != nil {
		return transcriptStreamState{}, err
	}
	var patches *transcriptRevisions
	if options.partsPatch {
		patches = &transcriptRevisions{}
	}
	if cursor == 0 {
		return h.snapshotTranscriptStream(ctx, writer, sessionID, info, limit, "", patches)
	}

	first, err := h.queryTranscriptChangesPage(ctx, patches, sessionID, info, cursor, limit)
	if err != nil {
		return transcriptStreamState{}, err
	}
	reason := transcriptReconnectResetReason(
		cursor,
		options.expectedEpoch,
		options.expectedGeneration,
		first.Epoch,
		first.Generation,
		first.MaxSequence,
	)
	if reason == "" && first.MinSequence > cursor {
		reason = contract.TranscriptSnapshotReasonCursorExpired
	}
	if reason != "" {
		return h.snapshotTranscriptStream(ctx, writer, sessionID, info, limit, reason, patches)
	}

	nextCursor, generation, err := h.writeTranscriptChangePages(
		ctx,
		writer,
		sessionID,
		info,
		cursor,
		limit,
		&first,
		patches,
	)
	if errors.Is(err, errTranscriptEpochChanged) {
		return h.snapshotTranscriptStream(
			ctx,
			writer,
			sessionID,
			info,
			limit,
			contract.TranscriptSnapshotReasonEpochMismatch,
			patches,
		)
	}
	if err == nil && nextCursor == cursor && len(first.Entries) == 0 {
		err = h.writeTranscriptDeltaPage(ctx, writer, sessionID, info, first, nextCursor, patches)
	}
	return transcriptStreamState{
		patches:     patches,
		cursor:      nextCursor,
		usageCursor: usageCursor,
		generation:  generation,
		epoch:       first.Epoch,
	}, err
}

func (h *BaseHandlers) refreshTranscriptStream(
	ctx context.Context, writer FlushWriter, sessionID string, info *session.Info,
	state transcriptStreamState, limit int, namedEvents []store.SessionEvent,
) (transcriptStreamState, *session.Info, error) {
	state, err := h.refreshTranscriptCommands(ctx, writer, sessionID, state)
	if err != nil {
		return state, info, err
	}
	if err := h.writeGoalSnapshotChangedEvents(ctx, writer, sessionID, state.cursor, namedEvents); err != nil {
		return state, info, err
	}
	latest, err := h.transcriptStreamSessionStatus(ctx, sessionID)
	if err != nil {
		return state, info, fmt.Errorf("query transcript stream status: %w", err)
	}
	if latest != nil {
		info = latest
	}
	reset := func(reason string) (transcriptStreamState, *session.Info, error) {
		next, resetErr := h.snapshotTranscriptStream(ctx, writer, sessionID, info, limit, reason, state.patches)
		return preserveTranscriptStreamCommandState(next, state), info, resetErr
	}
	if latest != nil && latest.TranscriptEpoch != state.epoch {
		return reset(contract.TranscriptSnapshotReasonEpochMismatch)
	}

	first, err := h.queryTranscriptChangesPage(ctx, state.patches, sessionID, info, state.cursor, limit)
	if err != nil {
		return state, info, err
	}
	switch {
	case first.Epoch != state.epoch:
		return reset(contract.TranscriptSnapshotReasonEpochMismatch)
	case first.Generation != state.generation:
		return reset(contract.TranscriptSnapshotReasonGenerationMismatch)
	case state.cursor > first.MaxSequence:
		return reset(contract.TranscriptSnapshotReasonSequenceReset)
	case state.cursor > 0 && first.MinSequence > state.cursor:
		return reset(contract.TranscriptSnapshotReasonCursorExpired)
	}

	nextCursor, generation, err := h.writeTranscriptChangePages(
		ctx,
		writer,
		sessionID,
		info,
		state.cursor,
		limit,
		&first,
		state.patches,
	)
	if errors.Is(err, errTranscriptEpochChanged) {
		return reset(contract.TranscriptSnapshotReasonEpochMismatch)
	}
	if err != nil {
		return state, info, err
	}
	usageCursor, err := h.writeUsageChangedEvents(ctx, writer, sessionID, state.usageCursor, namedEvents)
	if err != nil {
		return state, info, err
	}
	state.usageCursor = usageCursor
	state.cursor = nextCursor
	state.generation = generation
	return state, info, nil
}

func preserveTranscriptStreamCommandState(next, prev transcriptStreamState) transcriptStreamState {
	next.subagentUpdates = prev.subagentUpdates
	next.commandRevision = prev.commandRevision
	next.commandCheckedAt = prev.commandCheckedAt
	next.commandFingerprint = prev.commandFingerprint
	next.commandFingerprintSet = prev.commandFingerprintSet
	return next
}

func (h *BaseHandlers) transcriptStreamSessionStatus(ctx context.Context, sessionID string) (*session.Info, error) {
	if stored, ok := h.Sessions.(interface {
		StoredStatus(context.Context, string) (*session.Info, error)
	}); ok {
		return stored.StoredStatus(ctx, sessionID)
	}
	return h.Sessions.Status(ctx, sessionID)
}

func (h *BaseHandlers) transcriptCommandFingerprint(sessionID string) (uint64, bool) {
	if reader, ok := h.Sessions.(interface {
		SessionCommandStateFingerprint(string) (uint64, bool)
	}); ok {
		return reader.SessionCommandStateFingerprint(sessionID)
	}
	return 0, false
}

func (h *BaseHandlers) refreshTranscriptCommands(
	ctx context.Context, writer FlushWriter, sessionID string, state transcriptStreamState,
) (transcriptStreamState, error) {
	fp, hasFP := h.transcriptCommandFingerprint(sessionID)
	if hasFP && state.commandFingerprintSet && fp != state.commandFingerprint {
		return h.updateTranscriptCommands(ctx, writer, sessionID, state)
	}
	if time.Since(state.commandCheckedAt) < time.Second {
		return state, nil
	}
	return h.maybeUpdateTranscriptCommands(ctx, writer, sessionID, state)
}

func (h *BaseHandlers) maybeUpdateTranscriptCommands(
	ctx context.Context, writer FlushWriter, sessionID string, state transcriptStreamState,
) (transcriptStreamState, error) {
	fp, hasFP := h.transcriptCommandFingerprint(sessionID)
	if hasFP && state.commandFingerprintSet && fp == state.commandFingerprint &&
		time.Since(state.commandCheckedAt) < transcriptCommandFullRefreshInterval {
		return state, nil
	}
	return h.updateTranscriptCommands(ctx, writer, sessionID, state)
}

func (h *BaseHandlers) updateTranscriptCommands(
	ctx context.Context, writer FlushWriter, sessionID string, state transcriptStreamState,
) (transcriptStreamState, error) {
	fp, hasFP := h.transcriptCommandFingerprint(sessionID)
	revision, err := h.writeSessionCommandsChanged(ctx, writer, sessionID, state.commandRevision)
	if err != nil {
		return state, err
	}
	state.commandRevision = revision
	state.commandCheckedAt = time.Now()
	state.commandFingerprint = fp
	state.commandFingerprintSet = hasFP
	return state, nil
}

func (h *BaseHandlers) snapshotTranscriptStream(
	ctx context.Context, writer FlushWriter, sessionID string, info *session.Info, limit int, reason string,
	patches *transcriptRevisions,
) (transcriptStreamState, error) {
	snapshot, err := h.writeTranscriptSnapshot(ctx, writer, sessionID, info, limit, reason, patches)
	return transcriptStreamState{
		patches:     patches,
		cursor:      snapshot.cursor,
		usageCursor: snapshot.cursor,
		generation:  snapshot.generation,
		epoch:       snapshot.epoch,
	}, err
}

func (h *BaseHandlers) pollAndStreamSessionTranscript(
	c *gin.Context, writer FlushWriter, sessionID string, info *session.Info,
	state transcriptStreamState, limit int,
) {
	ticker := time.NewTicker(h.PollInterval)
	defer ticker.Stop()
	keepAlive := time.NewTicker(sessionStreamKeepAliveInterval)
	defer keepAlive.Stop()
	commandRefresh := time.NewTicker(time.Second)
	defer commandRefresh.Stop()

	currentInfo := info
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case update, ok := <-state.subagentUpdates:
			if !h.streamSubagentUpdate(writer, sessionID, &update, ok) {
				return
			}
		case <-keepAlive.C:
			if !h.writeKeepAlive(writer) {
				return
			}
		case <-commandRefresh.C:
			updated, err := h.maybeUpdateTranscriptCommands(c.Request.Context(), writer, sessionID, state)
			if err != nil {
				h.writeTranscriptStreamError(writer, err)
				return
			}
			state = updated
		case <-ticker.C:
			var err error
			state, currentInfo, err = h.refreshTranscriptStream(
				c.Request.Context(), writer, sessionID, currentInfo, state, limit, nil,
			)
			if err != nil {
				h.writeTranscriptStreamError(writer, err)
				return
			}
			if currentInfo != nil && currentInfo.State == session.StateStopped {
				h.logSSEWriteFailure("session_stopped", h.writeSessionStoppedEvent(writer, currentInfo))
				return
			}
		}
	}
}

func (h *BaseHandlers) pushAndStreamSessionTranscript(
	c *gin.Context, writer FlushWriter, sessionID string, info *session.Info,
	state transcriptStreamState, limit int, subscription sessionEventStreamSubscription,
) {
	keepAlive := time.NewTicker(sessionStreamKeepAliveInterval)
	defer keepAlive.Stop()
	commandRefresh := time.NewTicker(time.Second)
	defer commandRefresh.Stop()
	pace := sse.NewTranscriptPace()
	defer pace.Stop()
	var pending *store.SessionEvent
	currentInfo := info
	refresh := func() (keepStreaming bool) {
		event := pending
		pending = nil
		flushTranscriptFrame(pace, writer, func(frame FlushWriter) {
			state, currentInfo, keepStreaming = h.refreshTranscriptWake(
				c.Request.Context(), frame, sessionID, currentInfo, state, limit, event,
			)
		})
		return keepStreaming
	}
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case update, ok := <-state.subagentUpdates:
			if !h.streamSubagentUpdate(writer, sessionID, &update, ok) {
				return
			}
		case <-keepAlive.C:
			if !h.writeKeepAlive(writer) {
				return
			}
		case <-commandRefresh.C:
			updated, err := h.maybeUpdateTranscriptCommands(c.Request.Context(), writer, sessionID, state)
			if err != nil {
				h.writeTranscriptStreamError(writer, err)
				return
			}
			state = updated
		case <-pace.Due():
			if err := h.drainTranscriptWakes(
				writer,
				sessionID,
				state.cursor,
				pending,
				subscription.events,
			); err != nil {
				return
			}
			if !refresh() {
				return
			}
		case event, ok := <-subscription.events:
			if !ok {
				if pending != nil && !refresh() {
					return
				}
				h.logSessionStreamSubscriptionClosed(
					c.Request.Context(),
					sessionID,
					currentInfo,
					contract.SessionStreamFrameTranscript,
					state.cursor,
				)
				subscription.cancelIfActive()
				h.pollAndStreamSessionTranscript(c, writer, sessionID, currentInfo, state, limit)
				return
			}
			immediate, err := h.prepareTranscriptWake(writer, sessionID, state.cursor, event)
			if err != nil {
				return
			}
			pending = &event
			if !immediate {
				pace.Schedule()
			} else if !refresh() {
				return
			}
		}
	}
}

// prepareTranscriptWake reports whether the frame of this wake must not wait.
func (h *BaseHandlers) prepareTranscriptWake(
	writer FlushWriter, sessionID string, cursor int64, event store.SessionEvent,
) (bool, error) {
	if event.Type == contract.SessionStreamEventConsumerDegraded {
		return true, h.writeConsumerDegraded(writer, sessionID, cursor, event)
	}
	return acp.IsUrgentStreamEvent(event.Type), nil
}

func (h *BaseHandlers) refreshTranscriptWake(
	ctx context.Context, writer FlushWriter, sessionID string, info *session.Info,
	state transcriptStreamState, limit int, event *store.SessionEvent,
) (transcriptStreamState, *session.Info, bool) {
	for {
		previous := state
		var err error
		state, info, err = h.refreshTranscriptStream(ctx, writer, sessionID, info, state, limit, nil)
		if err != nil {
			h.writeTranscriptStreamError(writer, err)
			return state, info, false
		}
		if event == nil || state.cursor >= event.Sequence || state.generation != previous.generation ||
			state.epoch != previous.epoch {
			break
		}
		if state.cursor <= previous.cursor {
			h.writeTranscriptStreamError(
				writer,
				fmt.Errorf("transcript did not reach durable wake watermark %d", event.Sequence),
			)
			return state, info, false
		}
	}

	if (event != nil && event.Type == session.EventTypeSessionStopped) ||
		(info != nil && info.State == session.StateStopped) {
		h.logSSEWriteFailure("session_stopped", h.writeSessionStoppedEvent(writer, info))
		return state, info, false
	}
	return state, info, true
}

func (h *BaseHandlers) writeTranscriptStreamError(writer FlushWriter, err error) {
	if errors.Is(err, session.ErrSessionNotFound) {
		return
	}
	h.writeSSEBestEffort(writer, SSEMessage{Name: sessionStreamErrorKey, Data: ErrorPayloadForError(err)})
}
