package core

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"

	"github.com/compozy/compozy/internal/diagnostics"
	eventspkg "github.com/compozy/compozy/internal/events"

	"github.com/compozy/compozy/internal/session"

	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/workref"
)

// SessionFailurePayloadFromStore converts a stored failure diagnostic into the
// shared API payload.
func SessionFailurePayloadFromStore(failure *store.SessionFailure) *contract.SessionFailurePayload {
	if failure == nil {
		return nil
	}
	normalized := failure.Normalize()
	if normalized.IsZero() {
		return nil
	}
	return &contract.SessionFailurePayload{
		Kind:            normalized.Kind,
		ReasonCode:      normalized.ReasonCode,
		Summary:         diagnostics.RedactAndBound(normalized.Summary, maxDiagnosticPayloadBytes),
		CrashBundlePath: diagnostics.RedactAndBound(normalized.CrashBundlePath, maxDiagnosticPayloadBytes),
	}
}

// SessionEventPayloadFromEvent converts a session event into the shared payload.
func SessionEventPayloadFromEvent(event store.SessionEvent, info *session.Info) contract.SessionEventPayload {
	ref := workref.NewPath(sessionWorkspaceFromInfo(info))
	metadata := decodeSessionEventMetadata(event)
	payload := contract.SessionEventPayload{
		ID:               event.ID,
		SessionID:        event.SessionID,
		Sequence:         event.Sequence,
		TurnID:           event.TurnID,
		Type:             event.Type,
		AgentName:        event.AgentName,
		WorkspaceID:      ref.WorkspaceID,
		WorkspacePath:    ref.WorkspacePath,
		EventCorrelation: sessionEventCorrelation(event),
		Content:          PayloadJSON(transcript.DisplayEventContent(event)),
		Goal:             metadata.goal,
		Origin:           metadata.origin,
		SyntheticKind:    metadata.syntheticKind,
		ProviderError:    metadata.providerError,
		Timestamp:        event.Timestamp,
	}
	if info != nil && info.Lineage != nil {
		// The page reads only the family identity, so skip the clone of the permission policy.
		identity := *info.Lineage
		identity.PermissionPolicy = store.SessionPermissionPolicy{}
		lineage := store.NormalizeSessionLineage(event.SessionID, &identity)
		payload.ParentSessionID = lineage.ParentSessionID
		payload.RootSessionID = lineage.RootSessionID
		payload.SpawnDepth = lineage.SpawnDepth
	}
	if info != nil && event.Type == session.EventTypeSessionStopped {
		payload.StopReason = info.StopReason
		payload.StopDetail = info.StopDetail
		payload.Failure = SessionFailurePayloadFromStore(info.Failure)
	}
	return payload
}

// SessionRepairPayloadFromResult converts a session repair report into the shared payload.
func SessionRepairPayloadFromResult(result *session.RepairResult) contract.SessionRepairPayload {
	if result == nil {
		return contract.SessionRepairPayload{}
	}

	issues := make([]contract.SessionRepairIssuePayload, 0, len(result.Issues))
	for _, issue := range result.Issues {
		issues = append(issues, contract.SessionRepairIssuePayload{
			Code:     issue.Code,
			Severity: issue.Severity,
			TurnID:   issue.TurnID,
			EventID:  issue.EventID,
			Detail:   issue.Detail,
		})
	}

	actions := make([]contract.SessionRepairActionPayload, 0, len(result.Actions))
	for _, action := range result.Actions {
		actions = append(actions, contract.SessionRepairActionPayload{
			Code:       action.Code,
			TurnID:     action.TurnID,
			EventID:    action.EventID,
			ToolCallID: action.ToolCallID,
			ToolName:   action.ToolName,
			Persisted:  action.Persisted,
		})
	}

	return contract.SessionRepairPayload{
		SessionID: result.SessionID,
		Issues:    issues,
		Actions:   actions,
		Persisted: result.Persisted,
	}
}

// TokenUsagePayloadFromUsage converts token usage info into the shared payload.
func TokenUsagePayloadFromUsage(usage *acp.TokenUsage) *contract.TokenUsagePayload {
	if usage == nil {
		return nil
	}

	payload := &contract.TokenUsagePayload{
		Meta: usage.Meta,

		TurnID:           usage.TurnID,
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		TotalTokens:      usage.TotalTokens,
		ThoughtTokens:    usage.ThoughtTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		ContextUsed:      usage.ContextUsed,
		ContextSize:      usage.ContextSize,
		CostAmount:       usage.CostAmount,
		CostCurrency:     usage.CostCurrency,
		Timestamp:        usage.Timestamp,
	}
	if usage.Sequence > 0 {
		payload.Sequence = new(usage.Sequence)
	}
	return payload
}

// LogEventPayloadFromSummary converts an event summary into the shared logs payload.
func LogEventPayloadFromSummary(event store.EventSummary) contract.LogEventPayload {
	return contract.LogEventPayload{
		ID:               event.ID,
		ProfileID:        event.ProfileID,
		ProfileName:      event.ProfileName,
		ProfileColor:     event.ProfileColor,
		ProfileIcon:      event.ProfileIcon,
		ProfileEmoji:     event.ProfileEmoji,
		ProfileArchived:  event.ProfileArchived,
		SessionID:        event.SessionID,
		WorkspaceID:      event.WorkspaceID,
		Type:             event.Type,
		AgentName:        event.AgentName,
		Provider:         event.Provider,
		Component:        eventspkg.ComponentFor(event.Type),
		Outcome:          logEventOutcome(event),
		Content:          event.ContentValue(),
		EventCorrelation: event.Normalize(),
		ParentSessionID:  event.ParentSessionID,
		RootSessionID:    event.RootSessionID,
		SpawnDepth:       event.SpawnDepth,
		Summary:          event.Summary,
		Timestamp:        event.Timestamp,
	}
}

func logEventOutcome(event store.EventSummary) string {
	outcome := strings.TrimSpace(event.Outcome)
	if outcome != "" {
		return outcome
	}
	return string(eventspkg.OutcomeFor(event.Type))
}

func sessionEventCorrelation(event store.SessionEvent) store.EventCorrelation {
	decoded, err := decodeSessionEventCorrelation(event.Content)
	if err != nil {
		slog.Warn(
			"api: decode session event correlation failed",
			"event_id",
			strings.TrimSpace(event.ID),
			"session_id",
			strings.TrimSpace(event.SessionID),
			"type",
			strings.TrimSpace(event.Type),
			"turn_id",
			strings.TrimSpace(event.TurnID),
			"error",
			err,
		)
		return store.EventCorrelation{}
	}
	return decoded.Normalize()
}

type sessionEventCorrelationPayload struct {
	WorktreeID           string `json:"worktree_id"`
	TaskID               string `json:"task_id"`
	RunID                string `json:"run_id"`
	WorkflowID           string `json:"workflow_id"`
	ClaimTokenHash       string `json:"claim_token_hash"`
	LeaseUntil           string `json:"lease_until"`
	CoordinatorSessionID string `json:"coordinator_session_id"`
	SchedulerReason      string `json:"scheduler_reason"`
	HookEvent            string `json:"hook_event"`
	HookName             string `json:"hook_name"`
	ActorKind            string `json:"actor_kind"`
	ActorID              string `json:"actor_id"`
	ReleaseReason        string `json:"release_reason"`
}

func decodeSessionEventCorrelation(payload string) (store.EventCorrelation, error) {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return store.EventCorrelation{}, nil
	}

	var decoded sessionEventCorrelationPayload
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		return store.EventCorrelation{}, fmt.Errorf("api: unmarshal session event correlation: %w", err)
	}

	leaseUntil, err := parseSessionEventCorrelationTimestamp(decoded.LeaseUntil)
	if err != nil {
		return store.EventCorrelation{}, fmt.Errorf("api: parse session event lease_until: %w", err)
	}

	return store.EventCorrelation{
		WorktreeID:           decoded.WorktreeID,
		TaskID:               decoded.TaskID,
		RunID:                decoded.RunID,
		WorkflowID:           decoded.WorkflowID,
		ClaimTokenHash:       decoded.ClaimTokenHash,
		LeaseUntil:           leaseUntil,
		CoordinatorSessionID: decoded.CoordinatorSessionID,
		SchedulerReason:      decoded.SchedulerReason,
		HookEvent:            decoded.HookEvent,
		HookName:             decoded.HookName,
		ActorKind:            decoded.ActorKind,
		ActorID:              decoded.ActorID,
		ReleaseReason:        decoded.ReleaseReason,
	}, nil
}

func parseSessionEventCorrelationTimestamp(value string) (*time.Time, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return nil, err
	}
	normalized := parsed.UTC()
	return &normalized, nil
}

type sessionEventMetadata struct {
	origin        *contract.PromptOriginMeta
	goal          *contract.GoalPromptMeta
	providerError *acp.ProviderErrorDiagnostic
	syntheticKind string
}

// decodeSessionEventMetadata reads every envelope-derived field from one decode of the content.
func decodeSessionEventMetadata(event store.SessionEvent) sessionEventMetadata {
	decoded, err := transcript.UnmarshalAgentEvent(event.Content)
	if err != nil {
		return sessionEventMetadata{}
	}
	metadata := sessionEventMetadata{
		origin:        promptOriginPayload(decoded.PromptOrigin()),
		goal:          goalPromptMetaPayload(decoded.GoalPromptMeta()),
		syntheticKind: decoded.Synthetic.InputKind(),
	}
	if event.Type == acp.EventTypeError {
		metadata.providerError = decoded.ProviderError
	}
	return metadata
}

type displayTranscriptReader interface {
	TranscriptPage(context.Context, string, transcript.PageQuery) (transcript.Page, error)
}

type cachedDisplayEntry struct {
	turnID        string
	startSequence int64
	endSequence   int64
	partsByCallID map[string]transcript.UIMessagePart
}

func newCachedDisplayEntry(turnID string, entry transcript.Entry) cachedDisplayEntry {
	partsByCallID := make(map[string]transcript.UIMessagePart, len(entry.Message.Parts))
	for _, part := range entry.Message.Parts {
		if part.ToolCallID != "" {
			partsByCallID[part.ToolCallID] = part
		}
	}
	return cachedDisplayEntry{
		turnID:        turnID,
		startSequence: entry.StartSequence,
		endSequence:   entry.Sequence,
		partsByCallID: partsByCallID,
	}
}

func entryTurnID(entry transcript.Entry) string {
	if len(entry.Message.Metadata) > 0 {
		var meta struct {
			TurnID string `json:"turn_id"`
		}
		if json.Unmarshal(entry.Message.Metadata, &meta) == nil && strings.TrimSpace(meta.TurnID) != "" {
			return strings.TrimSpace(meta.TurnID)
		}
	}
	return strings.TrimSpace(entry.Message.ID)
}

func (c *cachedDisplayEntry) lookup(
	event store.SessionEvent, callID string,
) (transcript.UIMessagePart, bool) {
	if callID == "" || event.Sequence < c.startSequence || event.Sequence > c.endSequence {
		return transcript.UIMessagePart{}, false
	}
	if strings.TrimSpace(event.TurnID) != c.turnID {
		return transcript.UIMessagePart{}, false
	}
	part, ok := c.partsByCallID[callID]
	return part, ok
}

// EnrichDisplayEventPage resolves only the assignments on the selected page.
// A retained event remains readable when its projection is absent or archived.
func EnrichDisplayEventPage(
	ctx context.Context, reader displayTranscriptReader, sessionID string, events []store.SessionEvent,
) []store.SessionEvent {
	var result []store.SessionEvent
	var cached []cachedDisplayEntry
	for i, event := range events {
		if event.Type != acp.EventTypeToolCall && event.Type != acp.EventTypeToolResult {
			continue
		}
		if result == nil {
			result = slices.Clone(events)
		}
		display := transcript.NewDisplayToolEvent(event)
		var parts []transcript.UIMessagePart
		if reader != nil && !event.Archived && event.Sequence > 0 && ctx.Err() == nil {
			callID := display.ToolCallID()
			for idx := range cached {
				if part, ok := cached[idx].lookup(event, callID); ok {
					parts = []transcript.UIMessagePart{part}
					break
				}
			}
			if parts == nil {
				page, err := reader.TranscriptPage(
					ctx,
					sessionID,
					transcript.PageQuery{AssignedSequence: event.Sequence, PartHeaders: true, Limit: 1},
				)
				if err == nil && len(page.Entries) == 1 {
					entry := page.Entries[0]
					parts = entry.Message.Parts
					turnID := strings.TrimSpace(event.TurnID)
					if turnID == "" || entryTurnID(entry) == turnID {
						cached = append(cached, newCachedDisplayEntry(turnID, entry))
					}
				}
			}
		}
		result[i].Content = display.Content(parts)
	}
	if result == nil {
		return events
	}
	return result
}
