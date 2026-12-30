package acp

import (
	"encoding/json"
	"strings"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
)

type agentEventPayload struct {
	toolIdentity             *toolmeta.ToolIdentity
	toolIdentityEnriched     bool
	toolPresentation         *toolmeta.ToolPresentationSnapshot
	providerMCPServer        string
	providerMCPSource        string
	providerToolCallID       string
	originalDenialActor      string
	expiresAt                *time.Time
	parentToolCallID         string
	providerToolName         string
	toolStatus               string
	providerToolAsync        bool
	subagentCard             json.RawMessage
	sessionMessageCard       json.RawMessage
	browserToolResult        json.RawMessage
	origin                   *PromptOriginMeta
	goal                     *GoalPromptMeta
	delivery                 *DeliveryManifest
	eventID                  string
	messageID                string
	requestID                string
	resolvedBy               string
	resolver                 *store.InteractionResolver
	toolName                 string
	toolKind                 string
	toolInput                json.RawMessage
	toolErrorDetail          string
	toolFailed               bool
	toolPrechecked           bool
	toolResultUpdate         bool
	hasTool                  bool
	canonicalUsageProjection bool
	providerUsageMissing     bool
	promptRuntime            *PromptRuntime
	availableCommands        *AvailableCommandSet
	skillInvocations         []commandpkg.Invocation
	mentions                 []mention.Mention
	attachments              []EventAttachment
	browserAnnotations       json.RawMessage
	nativeTask               *NativeTaskObservation
}

// EventAttachment is durable attachment metadata carried by an agent event.
type EventAttachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MIMEType string `json:"mime_type"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
	Kind     string `json:"kind"`
	Width    int    `json:"width,omitzero"`
	Height   int    `json:"height,omitzero"`
}

// Setters replace whole fields and getters isolate mutable values, so the header can share them.
func (e AgentEvent) clonePayload() *agentEventPayload {
	if e.payload == nil {
		return &agentEventPayload{}
	}
	return new(*e.payload)
}

// Keep the temporary header on the stack for text deltas with no optional fields.
func normalizeAgentEventPayload(payload *agentEventPayload) *agentEventPayload {
	if payload == nil || payload.eventID == "" && payload.messageID == "" && payload.requestID == "" &&
		payload.resolvedBy == "" && !payload.hasProviderToolFacts() &&
		len(payload.subagentCard) == 0 &&
		len(payload.sessionMessageCard) == 0 &&
		len(payload.browserToolResult) == 0 &&
		!payload.hasTool && !payload.toolPrechecked && !payload.toolResultUpdate && !payload.hasStructuredFacts() {
		return nil
	}
	return new(*payload)
}

func (payload *agentEventPayload) hasStructuredFacts() bool {
	return payload.expiresAt != nil || payload.resolver != nil ||
		payload.promptRuntime != nil || payload.availableCommands != nil ||
		payload.delivery != nil || payload.goal != nil || payload.origin != nil ||
		payload.nativeTask != nil || payload.canonicalUsageProjection || payload.providerUsageMissing ||
		len(payload.skillInvocations) > 0 || len(payload.browserAnnotations) > 0 ||
		len(payload.mentions) > 0 || len(payload.attachments) > 0
}

func (payload *agentEventPayload) hasProviderToolFacts() bool {
	return payload.toolIdentityEnriched || payload.providerMCPServer != "" ||
		payload.providerToolCallID != "" || payload.originalDenialActor != "" ||
		payload.parentToolCallID != "" ||
		payload.providerToolName != "" ||
		payload.toolStatus != "" ||
		payload.providerToolAsync
}

// WithAvailableCommands returns an event carrying an isolated replacement command set.
func (e AgentEvent) WithAvailableCommands(commands []store.SessionAdvertisedCommand) AgentEvent {
	payload := e.clonePayload()
	payload.availableCommands = NewAvailableCommandSet(commands)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// AvailableCommandSet returns the optional replacement command set.
func (e AgentEvent) AvailableCommandSet() *AvailableCommandSet {
	if e.payload == nil || e.payload.availableCommands == nil {
		return nil
	}
	return NewAvailableCommandSet(*e.payload.availableCommands)
}

// WithSkillInvocations returns an event carrying isolated admitted slash metadata.
func (e AgentEvent) WithSkillInvocations(invocations []commandpkg.Invocation) AgentEvent {
	if len(invocations) == 0 && len(e.currentPayload().skillInvocations) == 0 {
		return e
	}
	payload := e.clonePayload()
	payload.skillInvocations = append([]commandpkg.Invocation(nil), invocations...)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// SkillInvocations returns an isolated copy of admitted slash metadata.
func (e AgentEvent) SkillInvocations() []commandpkg.Invocation {
	if e.payload == nil {
		return nil
	}
	return append([]commandpkg.Invocation(nil), e.payload.skillInvocations...)
}

// WithMentions returns an event carrying isolated verified mention metadata.
func (e AgentEvent) WithMentions(mentions []mention.Mention) AgentEvent {
	if len(mentions) == 0 && len(e.currentPayload().mentions) == 0 {
		return e
	}
	payload := e.clonePayload()
	payload.mentions = append([]mention.Mention(nil), mentions...)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// Mentions returns an isolated copy of verified mention metadata.
func (e AgentEvent) Mentions() []mention.Mention {
	if e.payload == nil {
		return nil
	}
	return append([]mention.Mention(nil), e.payload.mentions...)
}

func (e AgentEvent) WithBrowserAnnotations(raw json.RawMessage) AgentEvent {
	if len(raw) == 0 && len(e.currentPayload().browserAnnotations) == 0 {
		return e
	}
	payload := e.clonePayload()
	payload.browserAnnotations = CloneRawMessage(raw)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

func (e AgentEvent) BrowserAnnotations() json.RawMessage {
	if e.payload == nil {
		return nil
	}
	return CloneRawMessage(e.payload.browserAnnotations)
}

// WithAttachments returns an event carrying isolated attachment metadata.
func (e AgentEvent) WithAttachments(attachments []EventAttachment) AgentEvent {
	if len(attachments) == 0 && len(e.currentPayload().attachments) == 0 {
		return e
	}
	payload := e.clonePayload()
	payload.attachments = append([]EventAttachment(nil), attachments...)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// Attachments returns an isolated copy of attachment metadata.
func (e AgentEvent) Attachments() []EventAttachment {
	if e.payload == nil {
		return nil
	}
	return append([]EventAttachment(nil), e.payload.attachments...)
}

// WithEventID returns an event carrying its stable durable event identity.
func (e AgentEvent) WithEventID(eventID string) AgentEvent {
	payload := e.clonePayload()
	payload.eventID = strings.TrimSpace(eventID)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// EventIDValue returns the stable durable identity reserved for the event.
func (e *AgentEvent) EventIDValue() string {
	if e == nil || e.payload == nil {
		return ""
	}
	return e.payload.eventID
}

// WithMessageID returns an event carrying the normalized authored-message identity.
func (e AgentEvent) WithMessageID(messageID string) AgentEvent {
	payload := e.clonePayload()
	payload.messageID = strings.TrimSpace(messageID)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// MessageIDValue returns the normalized identity for an authored user message.
func (e *AgentEvent) MessageIDValue() string {
	if e == nil || e.payload == nil {
		return ""
	}
	return e.payload.messageID
}

// WithRequestID returns an event carrying its externally addressable request identity.
func (e AgentEvent) WithRequestID(requestID string) AgentEvent {
	requestID = strings.TrimSpace(requestID)
	if e.Type != EventTypePermission && requestID == e.currentPayload().requestID {
		return e
	}
	payload := e.clonePayload()
	payload.requestID = requestID
	// The ACP emitter builds the receipt before assigning its request ID.
	if e.Type == EventTypePermission && len(e.Raw) > 0 {
		var receipt struct {
			ProviderToolCallID  string `json:"provider_tool_call_id"`
			OriginalDenialActor string `json:"original_denial_actor"`
		}
		if json.Unmarshal(e.Raw, &receipt) == nil {
			payload.providerToolCallID = receipt.ProviderToolCallID
			payload.originalDenialActor = receipt.OriginalDenialActor
		}
	}
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// RequestIDValue returns the externally addressable request identity.
func (e AgentEvent) RequestIDValue() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.requestID
}

// WithTool returns an event carrying an isolated optional tool payload.
func (e AgentEvent) WithTool(name string, input json.RawMessage, failed bool) AgentEvent {
	return e.WithToolDetail(name, input, failed, "")
}

// WithToolDetail returns an event carrying isolated tool metadata and an optional result error.
func (e AgentEvent) WithToolDetail(
	name string,
	input json.RawMessage,
	failed bool,
	errorDetail string,
) AgentEvent {
	if name == "" && len(input) == 0 && !failed && errorDetail == "" && !e.currentPayload().hasTool {
		return e
	}
	payload := e.clonePayload()
	payload.toolName = name
	payload.toolInput = CloneRawMessage(input)
	payload.toolFailed = failed || errorDetail != ""
	payload.toolErrorDetail = errorDetail
	payload.hasTool = name != "" || len(input) > 0 || failed || errorDetail != ""
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// WithToolPrechecked marks tool admission as already enforced at the ACP boundary.
func (e AgentEvent) WithToolPrechecked() AgentEvent {
	payload := e.clonePayload()
	payload.toolPrechecked = true
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ToolPrechecked reports whether tool admission was already enforced.
func (e AgentEvent) ToolPrechecked() bool {
	return e.payload != nil && e.payload.toolPrechecked
}

// WithToolResultUpdate marks additional output after completion was already observed.
func (e AgentEvent) WithToolResultUpdate() AgentEvent {
	payload := e.clonePayload()
	payload.toolResultUpdate = true
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ToolResultUpdate reports whether this event only enriches an earlier completion.
func (e AgentEvent) ToolResultUpdate() bool {
	return e.payload != nil && e.payload.toolResultUpdate
}

// WithToolKind returns an event carrying the normalized tool kind.
func (e AgentEvent) WithToolKind(kind string) AgentEvent {
	kind = strings.TrimSpace(kind)
	if current := e.currentPayload(); kind == current.toolKind && (kind == "" || current.hasTool) {
		return e
	}
	payload := e.clonePayload()
	payload.toolKind = kind
	payload.hasTool = payload.hasTool || payload.toolKind != ""
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ToolName returns the optional tool name.
func (e AgentEvent) ToolName() string {
	if e.payload == nil || !e.payload.hasTool {
		return ""
	}
	return e.payload.toolName
}

// ToolKind returns the optional normalized tool kind.
func (e AgentEvent) ToolKind() string {
	if e.payload == nil || !e.payload.hasTool {
		return ""
	}
	return e.payload.toolKind
}

// ToolInput returns an isolated copy of the optional tool input.
func (e AgentEvent) ToolInput() json.RawMessage {
	if e.payload == nil || !e.payload.hasTool {
		return nil
	}
	return CloneRawMessage(e.payload.toolInput)
}

// ToolError reports whether the optional tool result failed.
func (e AgentEvent) ToolError() bool {
	return e.payload != nil && e.payload.hasTool && e.payload.toolFailed
}

// ToolErrorDetail returns the optional tool-result failure detail.
func (e AgentEvent) ToolErrorDetail() string {
	if e.payload == nil || !e.payload.hasTool {
		return ""
	}
	return e.payload.toolErrorDetail
}

// HasToolPayload reports whether typed tool metadata is present on the event.
func (e AgentEvent) HasToolPayload() bool {
	return e.payload != nil && e.payload.hasTool
}

// WithDelivery returns an event carrying an isolated confirmed delivery receipt.
func (e AgentEvent) WithDelivery(manifest *DeliveryManifest) AgentEvent {
	if manifest == nil && e.currentPayload().delivery == nil {
		return e
	}
	payload := e.clonePayload()
	payload.delivery = cloneDeliveryManifest(manifest)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// DeliveryManifest returns an isolated receipt, when present.
func (e AgentEvent) DeliveryManifest() *DeliveryManifest {
	if e.payload == nil {
		return nil
	}
	return cloneDeliveryManifest(e.payload.delivery)
}

func (e AgentEvent) WithGoalPromptMeta(goal *GoalPromptMeta) AgentEvent {
	if goal == nil && e.currentPayload().goal == nil {
		return e
	}
	payload := e.clonePayload()
	payload.goal = CloneGoalPromptMeta(goal)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

func (e AgentEvent) GoalPromptMeta() *GoalPromptMeta {
	if e.payload == nil {
		return nil
	}
	return CloneGoalPromptMeta(e.payload.goal)
}

func (e AgentEvent) WithPromptOrigin(origin *PromptOriginMeta) AgentEvent {
	if origin == nil && e.currentPayload().origin == nil {
		return e
	}
	payload := e.clonePayload()
	payload.origin = ClonePromptOriginMeta(origin)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}
func (e AgentEvent) PromptOrigin() *PromptOriginMeta {
	if e.payload == nil {
		return nil
	}
	return ClonePromptOriginMeta(e.payload.origin)
}

// WithToolIdentity freezes both a descriptor hit and a completed miss.
func (e AgentEvent) WithToolIdentity(
	id toolmeta.ToolIdentity,
	presentation *toolmeta.ToolPresentationSnapshot,
) AgentEvent {
	payload := e.clonePayload()
	id.Target = safeToolPreview(id.Target)
	id.MCPServer, id.MCPTool = redact.String(id.MCPServer), redact.String(id.MCPTool)
	payload.toolIdentity, payload.toolIdentityEnriched = &id, true
	payload.toolPresentation = nil
	if presentation != nil {
		snapshot := *presentation
		snapshot.Preview = safeToolPreview(snapshot.Preview)
		if snapshot.Source != toolmeta.PresentationSourceDescriptor ||
			toolmeta.ValidateDescriptorMetadata(snapshot.Label, "") != nil {
			snapshot.Label = ""
		}
		payload.toolPresentation = &snapshot
	}
	e.payload = payload
	return e
}

// The codec can restore snapshots that predate the current descriptor validation.
func safeToolPreview(value string) string {
	const maxRunes = 256
	value = strings.Join(strings.Fields(redact.String(value)), " ")
	if len(value) > maxRunes {
		runes := []rune(value)
		return string(runes[:min(len(runes), maxRunes)])
	}
	return value
}

func (e AgentEvent) ToolIdentityEnriched() bool {
	return e.payload != nil && e.payload.toolIdentityEnriched
}

func (e AgentEvent) ToolIdentity() toolmeta.ToolIdentity {
	if e.ToolIdentityEnriched() {
		return *e.payload.toolIdentity
	}
	if e.Type == EventTypePermission {
		return toolmeta.ToolIdentity{
			Outcome: toolmeta.PermissionOutcome(e.Decision, e.ResolvedByValue(), e.OriginalDenialActor()),
		}
	}
	return toolmeta.ToolIdentity{}
}

func (e AgentEvent) ToolPresentation() *toolmeta.ToolPresentationSnapshot {
	if e.payload == nil || e.payload.toolPresentation == nil {
		return nil
	}
	return new(*e.payload.toolPresentation)
}

func (e AgentEvent) ProviderMCPServer() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.providerMCPServer
}
