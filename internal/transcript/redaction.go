package transcript

import (
	"encoding/json"
	"slices"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	redactpkg "github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
)

const transcriptStdoutFieldKey = "stdout"

var structuralRedactor = redactpkg.New(redactpkg.Options{Disabled: true})

func redactTokenUsage(usage *acp.TokenUsage) *acp.TokenUsage {
	if usage == nil {
		return nil
	}
	redacted := *usage
	if usage.Meta != nil {
		redacted.Meta = nil
		raw, err := json.Marshal(usage.Meta)
		if err != nil {
			return &redacted
		}
		if err := json.Unmarshal(redactpkg.ClaimTokensJSON(raw), &redacted.Meta); err != nil {
			redacted.Meta = nil
		}
	}
	return &redacted
}

// RedactAgentEvent removes displayable secret material before an ACP event is
// stored, replayed, or streamed to a caller.
func RedactAgentEvent(event acp.AgentEvent) acp.AgentEvent {
	redacted := event
	redacted.Text = redactDisplayString(event.Text)
	redacted.Title = redactDisplayString(event.Title)
	redacted.ToolCallID = redactStructuralString(event.ToolCallID)
	redacted = redacted.WithProviderToolMetadata(
		redactStructuralString(event.ParentToolCallID()),
		redactStructuralString(event.ProviderToolName()),
		redactStructuralString(event.ToolStatus()),
	)
	redacted = redacted.WithToolDetail(
		redactStructuralString(event.ToolName()),
		redactRawMessage(event.ToolInput()),
		event.ToolError(),
		redactDisplayString(event.ToolErrorDetail()),
	).WithToolKind(redactStructuralString(event.ToolKind()))
	redacted.StopReason = redactStructuralString(event.StopReason)
	redacted.PromptStopReason = acp.PromptStopReason(redactStructuralString(string(event.PromptStopReason)))
	redacted.Action = redactStructuralString(event.Action)
	redacted.Resource = redactStructuralString(event.Resource)
	redacted.Decision = redactStructuralString(event.Decision)
	redacted = redacted.WithResolvedBy(redactStructuralString(event.ResolvedByValue())).
		WithResolver(store.SanitizeInteractionResolver(event.Resolver()))
	redacted.Error = redactDisplayString(event.Error)
	redacted.Failure = redactSessionFailure(event.Failure)
	redacted.ProviderError = redactProviderError(event.ProviderError)
	redacted.Synthetic = redactPromptSyntheticMeta(event.Synthetic)
	redacted = redacted.WithPromptOrigin(redactPromptOrigin(event.PromptOrigin()))
	redacted = redacted.WithGoalPromptMeta(redactGoalPromptMeta(event.GoalPromptMeta()))
	if commands := event.AvailableCommandSet(); commands != nil {
		redacted = redacted.WithAvailableCommands(commands.Values())
	}
	redacted.Runtime = redactRuntimeActivity(event.Runtime)
	redacted = redacted.WithPromptRuntime(event.PromptRuntimeSnapshot())
	redacted = redacted.WithAttachments(redactEventAttachments(event.Attachments()))
	redacted = redacted.WithBrowserAnnotations(redactRawMessage(event.BrowserAnnotations()))
	redacted = redacted.WithDelivery(redactDeliveryManifest(event.DeliveryManifest()))
	redacted.Usage = redactTokenUsage(event.Usage)
	redacted.Compaction = redactCompactionObservation(event.Compaction)
	redacted = redacted.WithNativeTask(redactNativeTaskObservation(event.NativeTask()))
	redacted.Raw = redactToolEventRaw(event.Type, event.Raw)
	return redacted
}

func redactCanonicalPayload(payload *canonicalEventPayload) {
	if payload == nil {
		return
	}
	payload.CompactionID = redactStructuralString(payload.CompactionID)
	payload.Status = redactStructuralString(payload.Status)
	payload.Summary = redactDisplayString(payload.Summary)
	if payload.Type == acp.EventTypeCompaction {
		payload.Summary = boundedCompactionSummary(payload.Summary)
	}
	payload.Text = redactDisplayString(payload.Text)
	payload.AuthoredText = redactDisplayString(payload.AuthoredText)
	payload.Title = redactDisplayString(payload.Title)
	payload.ToolName = redactStructuralString(payload.ToolName)
	payload.ToolCallID = redactStructuralString(payload.ToolCallID)
	payload.ParentToolCallID = redactStructuralString(payload.ParentToolCallID)
	payload.ProviderToolName = redactStructuralString(payload.ProviderToolName)
	payload.ToolInput = redactRawMessage(payload.ToolInput)
	payload.ToolResult = redactTranscriptToolResult(payload.ToolResult)
	payload.StopReason = redactStructuralString(payload.StopReason)
	payload.PromptStopReason = acp.PromptStopReason(redactStructuralString(string(payload.PromptStopReason)))
	payload.Action = redactStructuralString(payload.Action)
	payload.Resource = redactStructuralString(payload.Resource)
	payload.Decision = redactStructuralString(payload.Decision)
	payload.ResolvedBy = redactStructuralString(payload.ResolvedBy)
	payload.Resolver = store.SanitizeInteractionResolver(payload.Resolver)
	payload.Error = redactDisplayString(payload.Error)
	payload.Failure = redactSessionFailure(payload.Failure)
	payload.ProviderError = redactProviderError(payload.ProviderError)
	payload.Synthetic = redactPromptSyntheticMeta(payload.Synthetic)
	payload.Goal = redactGoalPromptMeta(payload.Goal)
	payload.Origin = redactPromptOrigin(payload.Origin)
	payload.Attachments = redactEventAttachments(payload.Attachments)
	payload.BrowserAnnotations = redactRawMessage(payload.BrowserAnnotations)
	payload.Runtime = redactRuntimeActivity(payload.Runtime)
	payload.Delivery = redactDeliveryManifest(payload.Delivery)
	payload.Usage = redactTokenUsage(payload.Usage)
	payload.Raw = redactToolEventRaw(payload.Type, payload.Raw)
}

func redactEventAttachments(attachments []acp.EventAttachment) []acp.EventAttachment {
	if len(attachments) == 0 {
		return nil
	}
	redacted := append([]acp.EventAttachment(nil), attachments...)
	for index := range redacted {
		redacted[index].Name = redactDisplayString(redacted[index].Name)
	}
	return redacted
}

func redactTranscriptEvent(parsed event) event {
	parsed.Text = redactDisplayString(parsed.Text)
	parsed.Attachments = redactEventAttachments(parsed.Attachments)
	parsed.BrowserAnnotations = redactRawMessage(parsed.BrowserAnnotations)
	parsed.StopReason = redactStructuralString(parsed.StopReason)
	parsed.Error = redactDisplayString(parsed.Error)
	parsed.Failure = redactSessionFailure(parsed.Failure)
	parsed.Runtime = redactRuntimeActivity(parsed.Runtime)
	parsed.Marker = redactMarker(parsed.Marker)
	parsed.ToolCallID = redactStructuralString(parsed.ToolCallID)
	parsed.ToolName = redactStructuralString(parsed.ToolName)
	parsed.ToolInput = redactRawMessage(parsed.ToolInput)
	parsed.ToolResult = redactTranscriptToolResult(parsed.ToolResult)
	return parsed
}

func redactMarker(marker *Marker) *Marker {
	if marker == nil {
		return nil
	}
	return new(marker.Normalize())
}

func redactTranscriptToolResult(result *ToolResult) *ToolResult {
	if result == nil {
		return nil
	}
	redacted := *result
	redacted.Stdout = redactDisplayString(redacted.Stdout)
	redacted.Stderr = redactDisplayString(redacted.Stderr)
	redacted.FilePath = redactStructuralString(redacted.FilePath)
	redacted.Content = redactDisplayString(redacted.Content)
	redacted.StructuredPatch = redactRawMessage(redacted.StructuredPatch)
	redacted.Error = redactDisplayString(redacted.Error)
	redacted.RawOutput = redactJSONWithImages(redacted.RawOutput, DecodeDeclaredToolImage)
	return &redacted
}

func redactSessionFailure(failure *store.SessionFailure) *store.SessionFailure {
	if failure == nil {
		return nil
	}
	redacted := failure.Normalize()
	redacted.Summary = redactDisplayString(redacted.Summary)
	redacted.CrashBundlePath = redactStructuralString(redacted.CrashBundlePath)
	return &redacted
}

func redactPromptSyntheticMeta(meta *acp.PromptSyntheticMeta) *acp.PromptSyntheticMeta {
	if meta == nil {
		return nil
	}
	redacted := meta.Normalize()
	redacted.TaskID = redactStructuralString(redacted.TaskID)
	redacted.TaskRunID = redactStructuralString(redacted.TaskRunID)
	redacted.WorkflowID = redactStructuralString(redacted.WorkflowID)
	redacted.CoordinatorSessionID = redactStructuralString(redacted.CoordinatorSessionID)
	redacted.Reason = redactDisplayString(redacted.Reason)
	redacted.Summary = redactDisplayString(redacted.Summary)
	redacted.WakeEventID = redactStructuralString(redacted.WakeEventID)
	redacted.Goal = redactGoalPromptMeta(redacted.Goal)
	return &redacted
}

func redactGoalPromptMeta(meta *acp.GoalPromptMeta) *acp.GoalPromptMeta {
	redacted := acp.CloneGoalPromptMeta(meta)
	if redacted == nil {
		return nil
	}
	redacted.RunID = redactStructuralString(redacted.RunID)
	redacted.NodeID = redactStructuralString(redacted.NodeID)
	redacted.PromptID = redactStructuralString(redacted.PromptID)
	return redacted
}

func redactRuntimeActivity(activity *acp.RuntimeActivity) *acp.RuntimeActivity {
	redacted := cloneRuntimeActivity(activity)
	if redacted == nil {
		return nil
	}
	redacted.TurnID = redactStructuralString(redacted.TurnID)
	redacted.TurnSource = redactStructuralString(redacted.TurnSource)
	redacted.LastActivityKind = redactStructuralString(redacted.LastActivityKind)
	redacted.LastActivityDetail = redactDisplayString(redacted.LastActivityDetail)
	redacted.CurrentTool = redactStructuralString(redacted.CurrentTool)
	redacted.ToolCallID = redactStructuralString(redacted.ToolCallID)
	return redacted
}

func redactToolEventRaw(kind string, raw json.RawMessage) json.RawMessage {
	if kind == acp.EventTypeToolResult || kind == acp.EventTypeToolCall {
		return redactJSONWithImages(raw, DecodeDeclaredToolImage)
	}
	return redactRawMessage(raw)
}

func redactRawMessage(raw json.RawMessage) json.RawMessage {
	return redactJSONWithImages(raw, nil)
}

func redactJSONWithImages(raw json.RawMessage, decodeImage redactpkg.ImageDecoder) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	if result, err := redactpkg.DisplayJSONWithImages(raw, decodeImage); err == nil {
		return result
	}
	redacted := diagnostics.Redact(string(raw))
	if json.Valid([]byte(redacted)) {
		return acp.CloneRawMessage(json.RawMessage(redacted))
	}
	return rawMessageFromValue(redacted)
}

func redactDisplayString(value string) string {
	return diagnostics.Redact(value)
}

func redactStructuralString(value string) string {
	return structuralRedactor.RedactString(value)
}

func redactProviderError(diagnostic *acp.ProviderErrorDiagnostic) *acp.ProviderErrorDiagnostic {
	redacted := acp.CloneProviderErrorDiagnostic(diagnostic)
	if redacted == nil {
		return nil
	}
	redacted.Code = redactStructuralString(redacted.Code)
	redacted.Provider = redactDisplayString(redacted.Provider)
	redacted.NextAction = acp.ProviderFailureAction(redactStructuralString(string(redacted.NextAction)))
	redacted.Guidance = redactDisplayString(redacted.Guidance)
	return redacted
}

func redactDeliveryManifest(manifest *acp.DeliveryManifest) *acp.DeliveryManifest {
	if manifest == nil {
		return nil
	}
	redacted := *manifest
	redacted.Spans = slices.Clone(manifest.Spans)
	for index := range redacted.Spans {
		redacted.Spans[index].Name = redactDisplayString(redacted.Spans[index].Name)
	}
	return &redacted
}

func redactCompactionObservation(observation *acp.CompactionObservation) *acp.CompactionObservation {
	if observation == nil {
		return nil
	}
	redacted := *observation
	redacted.CompactionID = redactStructuralString(redacted.CompactionID)
	redacted.Status = redactStructuralString(redacted.Status)
	redacted.Summary = boundedCompactionSummary(redactDisplayString(redacted.Summary))
	redacted.Error = redactDisplayString(redacted.Error)
	return &redacted
}
