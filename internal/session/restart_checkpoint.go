package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	daemonRestartedReason     = "daemon_restarted"
	restartContinuationKind   = "restart_continuation"
	restartInterruptedEvent   = events.SessionRestartInterrupted
	restartAttemptEvent       = events.SessionRestartAttempt
	restartAttemptFailedEvent = events.SessionRestartAttemptFailed
	restartResumedEvent       = events.SessionRestartResumed
	restartSkippedEvent       = events.SessionRestartSkipped
	restartContinueMessage    = "The daemon restarted while your previous turn was running. " +
		"Check terminals, background processes, and provider-side state before you rely on them. " +
		"Continue the interrupted work. " +
		"Verify the current state before repeating actions: a tool call without a recorded result may already have " +
		"completed. Do not assume that an interrupted action had no effect."
)

func (m *Manager) recordRestartBoundary(active *Session, req promptRequest) error {
	meta := active.Meta()
	digest, err := restartPolicyDigest(active.AgentDefinition())
	if err != nil {
		return err
	}
	checkpoint := restartCheckpointFromMeta(&meta, req.turnID)
	checkpoint.Runtime = storeSessionRuntimeSelection(effectiveRuntimeFromMeta(&meta))
	checkpoint.Delivery, checkpoint.PolicyDigest = string(req.delivery), digest
	active.mu.Lock()
	checkpoint.MaxAttempts = active.restartConfig.MaxAttempts
	checkpoint.WindowNanos = active.restartConfig.Window.Nanoseconds()
	// Prompt setup can still fail. startPromptActivity retires the prior settlement.
	if active.restartBoundary != nil {
		checkpoint.NoticeDeliveredFor = active.restartBoundary.NoticeDeliveredFor
	}
	active.restartBoundary = store.CloneSessionRestartCheckpoint(&checkpoint)
	active.mu.Unlock()
	return m.persistSessionMetadataOnly(active)
}

func restartCheckpointFromMeta(meta *store.SessionMeta, turnID string) store.SessionRestartCheckpoint {
	_, revision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	return store.SessionRestartCheckpoint{TurnID: turnID, Route: store.CloneSessionAcceptedRoute(meta.AcceptedRoute),
		RuntimeRevision: revision,
		Permissions:     meta.EffectivePermissionsValue(), WorktreeID: meta.WorktreeIDValue(), CWD: meta.CWDValue()}
}

func restartPolicyDigest(agent compozyconfig.AgentDef) (string, error) {
	policy := struct {
		Permissions, WorkspaceAccess string
		Tools, Toolsets, DenyTools   []string
		Skills                       compozyconfig.AgentSkillsConfig
		MCPServers                   []compozyconfig.MCPServer
	}{Permissions: agent.Permissions, WorkspaceAccess: agent.WorkspaceAccess,
		Tools: agent.Tools, Toolsets: agent.Toolsets, DenyTools: agent.DenyTools,
		Skills: agent.Skills, MCPServers: agent.MCPServers}
	data, err := json.Marshal(policy, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("session: fingerprint restart policy: %w", err)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func restartEventID(turnID, eventType string) string {
	digest := sha256.Sum256([]byte(turnID + ":" + eventType))
	return "ev_restart_" + hex.EncodeToString(digest[:16])
}

func (m *Manager) appendRestartEvent(
	ctx context.Context,
	meta *store.SessionMeta,
	eventType string,
	checkpoint store.SessionRestartCheckpoint,
	text string,
) error {
	if eventType == restartInterruptedEvent && checkpoint.InterruptedAt.IsZero() {
		checkpoint.InterruptedAt = m.now().UTC()
	}
	id, err := m.restartWriteID(ctx, meta, eventType, checkpoint)
	if err != nil || id == "" {
		return err
	}
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		return fmt.Errorf("session: encode restart checkpoint: %w", err)
	}
	event := acp.AgentEvent{SessionID: meta.ID, TurnID: checkpoint.TurnID, Type: eventType,
		Timestamp: m.now().UTC(), Text: text, Raw: raw}
	content, err := marshalAgentEvent(event)
	if err != nil {
		return err
	}
	persisted, inserted, err := m.appendDurableSessionEvent(ctx, meta.ID, store.SessionEvent{
		ID: id, SessionID: meta.ID, TurnID: checkpoint.TurnID,
		Type: eventType, AgentName: meta.AgentName, Content: content, Timestamp: event.Timestamp,
	})
	if err != nil && !inserted {
		return fmt.Errorf("session: persist restart checkpoint: %w", err)
	}
	if err != nil {
		// The commit succeeded. Publish it once even if recorder cleanup failed.
		m.logger.WarnContext(ctx, "session: close restart event recorder", "session_id", meta.ID, "error", err)
	}
	if !inserted && eventType == restartSkippedEvent {
		_, err := m.repairRestartRefusal(ctx, meta.ID, checkpoint.TurnID)
		return err
	}
	if err := m.projectRestartEvent(ctx, meta, eventType, checkpoint); err != nil {
		return err
	}
	if inserted {
		if eventType == restartSkippedEvent && checkpoint.Reason == restartSupersededReason {
			if active, ok := m.Get(meta.ID); ok {
				active.restartNoticeRead.Store(false)
			}
		}
		m.publishSessionEventByID(ctx, meta.ID, persisted)
		if eventType == restartSkippedEvent {
			m.PublishSessionCatalogChanged(ctx, meta.ID)
			m.notifyRestartRefusal(ctx, meta, checkpoint)
		}
	}
	return nil
}

func (m *Manager) recordRestartRefusal(
	ctx context.Context, meta *store.SessionMeta, boundary *store.SessionRestartCheckpoint, reason string,
) error {
	var checkpoint store.SessionRestartCheckpoint
	if boundary != nil {
		checkpoint = *boundary
	}
	if checkpoint.TurnID == "" {
		turnID, err := m.idleRestartTurnID(ctx, meta)
		if err != nil {
			return err
		}
		checkpoint.TurnID = turnID
	}
	checkpoint.Reason = reason
	return m.appendRestartEvent(ctx, meta, restartSkippedEvent, checkpoint,
		"Session remains stopped after daemon restart: "+strings.ReplaceAll(reason, "_", " ")+".")
}

// Reuse the stop identity on each reconciliation. Never attach idle recovery to a completed prompt.
func (m *Manager) idleRestartTurnID(ctx context.Context, meta *store.SessionMeta) (string, error) {
	stops, err := m.Events(ctx, meta.ID, store.EventQuery{Type: EventTypeSessionStopped, Limit: 1})
	if err != nil {
		return "", err
	}
	if len(stops) > 0 {
		turnID := stops[0].TurnID
		if turnID != "" && (meta.RestartBoundary == nil || turnID != meta.RestartBoundary.TurnID) {
			return turnID, nil
		}
		return "turn-" + stops[0].ID, nil
	}
	return "turn-" + restartEventID(meta.ID, meta.UpdatedAt.UTC().Format(time.RFC3339Nano)), nil
}

func decodeRestartCheckpoint(event store.SessionEvent) (store.SessionRestartCheckpoint, error) {
	agent, err := transcript.UnmarshalAgentEvent(event.Content)
	if err != nil {
		return store.SessionRestartCheckpoint{}, err
	}
	var checkpoint store.SessionRestartCheckpoint
	if err := json.Unmarshal(agent.Raw, &checkpoint); err != nil {
		return store.SessionRestartCheckpoint{}, fmt.Errorf("session: decode restart checkpoint: %w", err)
	}
	if checkpoint.TurnID == "" || checkpoint.TurnID != event.TurnID {
		return store.SessionRestartCheckpoint{}, fmt.Errorf("session: restart checkpoint turn mismatch")
	}
	if checkpoint.InterruptedAt.IsZero() && event.Type == restartInterruptedEvent {
		checkpoint.InterruptedAt = event.Timestamp
	}
	return checkpoint, nil
}

func (m *Manager) latestRestartBoundary(
	ctx context.Context,
	meta *store.SessionMeta,
) (store.SessionRestartCheckpoint, bool, error) {
	rows, err := m.Events(ctx, meta.ID, store.EventQuery{Types: []string{
		acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry,
	}, Limit: 1, Archive: store.EventArchiveUnarchived})
	if err != nil || len(rows) == 0 {
		return store.SessionRestartCheckpoint{}, false, err
	}
	row := rows[0]
	if checkpoint := meta.RestartBoundary; checkpoint != nil && checkpoint.TurnID == row.TurnID {
		return *store.CloneSessionRestartCheckpoint(checkpoint), true, nil
	}
	boundaryTurnID := ""
	if meta.RestartBoundary != nil {
		boundaryTurnID = meta.RestartBoundary.TurnID
	}
	turnID, err := m.latestReplayTurn(ctx, meta.ID, row.TurnID, boundaryTurnID)
	if err != nil {
		return store.SessionRestartCheckpoint{}, false, err
	}
	if checkpoint := meta.RestartBoundary; checkpoint != nil {
		return *store.CloneSessionRestartCheckpoint(checkpoint), checkpoint.TurnID == turnID, nil
	}
	checkpoint := restartCheckpointFromMeta(meta, turnID)
	input, err := transcript.UnmarshalAgentEvent(row.Content)
	if err != nil {
		return store.SessionRestartCheckpoint{}, false, err
	}
	if strings.HasPrefix(strings.TrimSpace(input.Text), "/") {
		checkpoint.Delivery = string(PromptDeliveryMaintenance)
	}
	return checkpoint, true, nil
}

func (m *Manager) restartTurnTerminal(ctx context.Context, meta *store.SessionMeta, turnID string) (bool, error) {
	rows, err := m.Events(ctx, meta.ID, store.EventQuery{TurnID: turnID,
		Types: []string{acp.EventTypeDone, acp.EventTypeError}, Limit: 1})
	if err != nil || len(rows) == 0 || rows[0].Type != acp.EventTypeDone ||
		!isDaemonShutdownStop(sessionMetaStopReason(meta), meta.StopActor, meta.StopDetail) {
		return len(rows) > 0, err
	}
	event, err := transcript.UnmarshalAgentEvent(rows[0].Content)
	if err != nil || !restartShutdownTerminal(event) {
		return true, err
	}
	return restartTurnCanceled(ctx, m, meta.ID, turnID)
}

func restartShutdownTerminal(event acp.AgentEvent) bool {
	return event.PromptStopReason == acp.PromptStopReasonCancelled ||
		event.StopReason == string(acp.PromptStopReasonCancelled) ||
		event.StopReason == string(store.StopShutdown)
}

func (m *Manager) restartEventExists(ctx context.Context, id, turnID, eventType string) (bool, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{ID: restartEventID(turnID, eventType), Limit: 1})
	return len(rows) > 0, err
}

// An instance continuation can be admitted to the queue before a second shutdown.
// Only the selector can dispatch it. A completed turn needs no operator review.
func (m *Manager) restartInterruptionHold(
	ctx context.Context, meta *store.SessionMeta,
) (blocked, needsReview bool, err error) {
	if meta.RestartBoundary == nil {
		return false, false, nil
	}
	turnID := meta.RestartBoundary.TurnID
	if repo := m.interruptions(); repo != nil {
		row, err := repo.SessionInterruption(ctx, meta.ID, interruptionID(meta.ID, turnID))
		if err != nil {
			return true, false, err
		}
		if row != nil && (row.State == store.InterruptionClaimed ||
			row.State == store.InterruptionClosed && row.Reason == restartSupersededReason) {
			return false, false, nil
		}
	}
	interrupted, err := m.restartEventExists(ctx, meta.ID, turnID, restartInterruptedEvent)
	if err != nil || !interrupted {
		return false, false, err
	}
	skips, err := m.Events(ctx, meta.ID, store.EventQuery{ID: restartEventID(turnID, restartSkippedEvent), Limit: 1})
	if err != nil {
		return true, false, err
	}
	if len(skips) != 0 {
		checkpoint, err := decodeRestartCheckpoint(skips[0])
		blocked := checkpoint.Reason != restartTurnCompletedReason
		return blocked, blocked, err
	}
	resumed, err := m.restartEventExists(ctx, meta.ID, turnID, restartResumedEvent)
	if err != nil || !resumed {
		return true, false, err
	}
	instance, err := m.inInstanceLineage(ctx, meta.ID)
	return !instance, false, err
}

func restartTurnCanceled(ctx context.Context, reader extensionSessionEventReader, id, turnID string) (bool, error) {
	var before int64
	for {
		rows, err := reader.Events(ctx, id, store.EventQuery{TurnID: turnID, Type: events.TranscriptMarkerCreated,
			Limit: 100, BeforeSequence: before})
		if err != nil || len(rows) == 0 {
			return false, err
		}
		for _, row := range rows {
			event, err := transcript.UnmarshalAgentEvent(row.Content)
			if err != nil {
				return false, err
			}
			if event.Title == transcript.MarkerPromptCancel {
				return true, nil
			}
			if event.Title == transcript.MarkerPromptInterrupted {
				marker, ok := transcript.ParseMarker(event.Raw)
				if ok && marker.Evidence[transcriptMarkerEvidenceSourceKey] == repeatStoppedSource {
					return true, nil
				}
			}
		}
		before = rows[0].Sequence
	}
}

// ShutdownOutcome associates a continuation decision with the latest daemon stop.
type ShutdownOutcome struct {
	StopID    string
	Pending   bool
	Continued bool
	Refusal   string
}

func shutdownStopWindow(
	ctx context.Context,
	reader extensionSessionEventReader,
	id string,
) (string, int64, int64, error) {
	stops, err := reader.Events(ctx, id, store.EventQuery{
		Type: EventTypeSessionStopped, Limit: 2, Archive: store.EventArchiveUnarchived,
	})
	if err != nil || len(stops) == 0 {
		return "", 0, 0, err
	}
	stop := stops[len(stops)-1]
	event, err := transcript.UnmarshalAgentEvent(stop.Content)
	if err != nil || event.StopReason != string(store.StopShutdown) {
		return "", 0, 0, err
	}
	var previous int64
	if len(stops) == 2 {
		previous = stops[0].Sequence
	}
	return stop.ID, stop.Sequence, previous, nil
}

// ReadShutdownOutcome reads bounded receipts for the current shutdown cycle.
func ReadShutdownOutcome(ctx context.Context, reader extensionSessionEventReader, id string) (ShutdownOutcome, error) {
	stopID, sequence, previous, err := shutdownStopWindow(ctx, reader, id)
	result := ShutdownOutcome{StopID: stopID}
	if err != nil {
		return result, err
	}
	rows, err := reader.Events(ctx, id, store.EventQuery{
		Types:         []string{restartInterruptedEvent, restartSkippedEvent, restartResumedEvent},
		SequenceFloor: previous, Limit: 1, Archive: store.EventArchiveUnarchived,
	})
	if err != nil || len(rows) == 0 {
		return result, err
	}
	latest := rows[0]
	if latest.Type == restartInterruptedEvent {
		// Cancellation can persist the decision before interruption capture.
		decisions, err := reader.Events(ctx, id, store.EventQuery{
			TurnID: latest.TurnID, Types: []string{restartResumedEvent, restartSkippedEvent},
			SequenceFloor: previous, Limit: 1, Archive: store.EventArchiveUnarchived,
		})
		if err != nil {
			return result, err
		}
		if len(decisions) == 0 {
			canceled, err := restartTurnCanceled(ctx, reader, id, latest.TurnID)
			result.Pending = !canceled
			if canceled {
				result.Refusal = restartTurnCanceledReason
			}
			return result, err
		}
		latest = decisions[0]
	} else if latest.Sequence <= sequence {
		// A decision between stops can settle the previous shutdown. Only the
		// current interruption ties a pre-stop decision to this shutdown.
		interruptions, err := reader.Events(ctx, id, store.EventQuery{
			Type: restartInterruptedEvent, SequenceFloor: previous, BeforeSequence: sequence,
			Limit: 1, Archive: store.EventArchiveUnarchived,
		})
		if err != nil || len(interruptions) == 0 || interruptions[0].TurnID != latest.TurnID {
			return result, err
		}
	}
	if latest.Type == restartResumedEvent {
		result.Continued = true
		return result, nil
	}
	checkpoint, err := decodeRestartCheckpoint(latest)
	if err != nil {
		return result, err
	}
	if checkpoint.Reason != restartTurnCompletedReason {
		result.Refusal = checkpoint.Reason
	}
	return result, nil
}

func (m *Manager) notifyRestartRefusal(
	ctx context.Context,
	meta *store.SessionMeta,
	checkpoint store.SessionRestartCheckpoint,
) {
	switch checkpoint.Reason {
	case "turn_canceled", restartTurnCompletedReason, restartUserStopReason, "stop_not_shutdown":
		return
	}
	info := sessionInfoFromMeta(meta)
	if !isPublicSessionCatalogInfo(info) || isInternalVerificationSession(info) {
		return
	}
	bellOnly := isChildOrSubagentSession(info)
	if m.attentionWorkspaceMutes == nil || (bellOnly && m.operatorNoticeOutbox == nil) {
		return
	}
	digest := sha256.Sum256([]byte(info.ID + ":" + checkpoint.TurnID))
	notice := OperatorNotification{
		NotificationID: "ntf_" + hex.EncodeToString(digest[:16]), At: m.now().UTC(),
		Kind: "warning", Action: "review_restart", Resource: notificationDetail(checkpoint.Reason),
		SessionID: info.ID, ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID,
		Title: "Interrupted by CompozyOS restart.", Body: "Automatic continuation paused. Review this session.",
	}
	deliver := func(ctx context.Context) error {
		hidden, err := m.sideFamilyMembership(ctx, info.ID, info.WorkspaceID, info.ProfileID, info.Lineage)
		if err != nil || hidden {
			return err
		}
		return m.deliverRestartNotice(ctx, notice, bellOnly)
	}
	if err := deliver(ctx); err == nil {
		return
	}
	// The refusal already settled the turn. Retry only its warning with the same identity.
	m.startTrackedPromptTask(func() {
		retryCtx := m.resumeLifecycle.retryCtx
		delay := defaultSubagentRecoveryRetryDelay
		for waitForQueuedInputRetry(retryCtx, delay) {
			if err := deliver(retryCtx); err == nil {
				return
			}
			delay = min(2*delay, subagentWakeMaxRetryDelay)
		}
	})
}

func (m *Manager) deliverRestartNotice(ctx context.Context, notice OperatorNotification, bellOnly bool) error {
	if !bellOnly {
		_, err := m.deliverOperatorNotification(ctx, notice, notice.SessionID, false)
		return err
	}
	// A child appears in the bell without a desktop alert.
	muted, err := m.attentionWorkspaceMuted(ctx, notice.ProfileID, notice.WorkspaceID)
	if err != nil || muted {
		return err
	}
	return m.operatorNoticeOutbox.EnqueueOperatorNotice(ctx, notice)
}

func (m *Manager) restartWriteID(
	ctx context.Context,
	meta *store.SessionMeta,
	kind string,
	cp store.SessionRestartCheckpoint,
) (string, error) {
	if kind == restartAttemptEvent || kind == restartAttemptFailedEvent {
		return m.newRepairEventID()
	}
	if kind == restartSkippedEvent {
		if found, err := m.repairRestartRefusal(ctx, meta.ID, cp.TurnID); found || err != nil {
			return "", err
		}
	} else {
		exists, err := m.restartEventExists(ctx, meta.ID, cp.TurnID, kind)
		if err != nil {
			return "", err
		}
		if exists {
			if kind == restartInterruptedEvent {
				return "", m.projectRestartEvent(ctx, meta, kind, cp)
			}
			return "", nil
		}
	}
	return restartEventID(cp.TurnID, kind), nil
}
