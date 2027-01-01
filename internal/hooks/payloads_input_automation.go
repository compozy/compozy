package hooks

import (
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/mention"
)

// InputAttachmentMetadata is the byte-free attachment view exposed to hooks.
type InputAttachmentMetadata struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	MIME  string `json:"mime"`
	Bytes int64  `json:"bytes"`
	Kind  string `json:"kind"`
}

// InputPreSubmitPayload is delivered before prompt submission.
type InputPreSubmitPayload struct {
	PayloadBase
	SessionContext
	TurnContext
	InputClass    string                    `json:"input_class,omitempty"`
	Message       string                    `json:"message,omitempty"`
	ContextBlocks []ContextBlock            `json:"context_blocks,omitempty"`
	Attachments   []InputAttachmentMetadata `json:"attachments,omitempty"`
	Mentions      []InputMentionMetadata    `json:"mentions,omitempty"`
}

// InputMentionKind is the closed mention kind vocabulary exposed to hooks.
type InputMentionKind string

const (
	InputMentionKindFile    InputMentionKind = "file"
	InputMentionKindFolder  InputMentionKind = "folder"
	InputMentionKindSession InputMentionKind = "session"
)

// InputMentionKindValues returns the mention kind wire vocabulary in declaration order.
func InputMentionKindValues() []string {
	return []string{
		string(InputMentionKindFile),
		string(InputMentionKindFolder),
		string(InputMentionKindSession),
	}
}

// InputMentionMetadata is the verified @-mention view exposed to hooks. Target is
// relative to the session working directory (folders end in "/") or a session id;
// offsets are UTF-16 code units in Message, end exclusive.
type InputMentionMetadata struct {
	Kind   InputMentionKind `json:"kind"`
	Token  string           `json:"token"`
	Target string           `json:"target"`
	Label  string           `json:"label"`
	Start  int              `json:"start"`
	End    int              `json:"end"`
}

// InputMentionsFromDomain converts verified mentions into the hook wire DTO.
func InputMentionsFromDomain(mentions []mention.Mention) []InputMentionMetadata {
	if len(mentions) == 0 {
		return nil
	}
	items := make([]InputMentionMetadata, 0, len(mentions))
	for _, item := range mentions {
		items = append(items, InputMentionMetadata{
			Kind: InputMentionKind(item.Kind), Token: item.Token, Target: item.Target,
			Label: item.Label, Start: item.Start, End: item.End,
		})
	}
	return items
}

// InputPreSubmitPatch mutates or denies the submitted input.
type InputPreSubmitPatch struct {
	ControlPatch
	Message       *string        `json:"message,omitempty"`
	ContextBlocks []ContextBlock `json:"context_blocks,omitempty"`
}

// PromptPayload is delivered after prompt assembly.
type PromptPayload struct {
	PayloadBase
	SessionContext
	TurnContext
	InputClass    string         `json:"input_class,omitempty"`
	Prompt        string         `json:"prompt,omitempty"`
	ContextBlocks []ContextBlock `json:"context_blocks,omitempty"`
}

// PromptPatch mutates or denies the assembled prompt.
type PromptPatch struct {
	ControlPatch
	Prompt        *string        `json:"prompt,omitempty"`
	ContextBlocks []ContextBlock `json:"context_blocks,omitempty"`
}

// EventRecordPayload is shared by event pre/post-record hooks.
type EventRecordPayload struct {
	PayloadBase
	SessionContext
	TurnContext
	RecordType string          `json:"record_type,omitempty"`
	Sequence   int64           `json:"sequence,omitempty"`
	Content    json.RawMessage `json:"content,omitempty"`
}

// EventPreRecordPayload is delivered before an event record is written.
type EventPreRecordPayload = EventRecordPayload

// EventPostRecordPayload is delivered after an event record is written.
type EventPostRecordPayload = EventRecordPayload

// EventRecordPatch captures the optional observation patch surface for event hooks.
type EventRecordPatch struct {
	Labels map[string]string `json:"labels,omitempty"`
}

// EventPreRecordPatch is the pre-record patch surface.
type EventPreRecordPatch = EventRecordPatch

// EventPostRecordPatch is the post-record patch surface.
type EventPostRecordPatch = EventRecordPatch

// AutomationSchedulePayload carries the serializable schedule shape exposed to automation hooks.
type AutomationSchedulePayload struct {
	Mode     string `json:"mode,omitempty"`
	Expr     string `json:"expr,omitempty"`
	Interval string `json:"interval,omitempty"`
	Time     string `json:"time,omitempty"`
}

// AutomationJobPreFirePayload is delivered before a job fire dispatches.
type AutomationJobPreFirePayload struct {
	ProfileID   string                     `json:"profile_id,omitempty"`
	JobID       string                     `json:"job_id"`
	JobName     string                     `json:"job_name,omitempty"`
	AgentName   string                     `json:"agent_name,omitempty"`
	WorkspaceID string                     `json:"workspace_id,omitempty"`
	Prompt      string                     `json:"prompt,omitempty"`
	Schedule    *AutomationSchedulePayload `json:"schedule,omitempty"`
	Payload     map[string]any             `json:"payload,omitempty"`
	Attempt     int                        `json:"attempt,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationJobPreFirePayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

// AutomationJobPrecheckedPayload reports counts without source content.
type AutomationJobPrecheckedPayload struct {
	ProfileID     string `json:"profile_id,omitempty"`
	JobID         string `json:"job_id"`
	JobName       string `json:"job_name,omitempty"`
	AgentName     string `json:"agent_name,omitempty"`
	WorkspaceID   string `json:"workspace_id,omitempty"`
	RunID         string `json:"run_id,omitempty"`
	Result        string `json:"result"`
	ChangeCount   int    `json:"change_count"`
	FilteredCount int    `json:"filtered_count"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationJobPrecheckedPayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

// AutomationJobPostFirePayload is delivered after a job fire hands off to a session.
type AutomationJobPostFirePayload struct {
	ProfileID   string `json:"profile_id,omitempty"`
	JobID       string `json:"job_id"`
	JobName     string `json:"job_name,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationJobPostFirePayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

// AutomationTriggerPreFirePayload is delivered before a trigger fire dispatches.
type AutomationTriggerPreFirePayload struct {
	ProfileID   string         `json:"profile_id,omitempty"`
	TriggerID   string         `json:"trigger_id"`
	TriggerName string         `json:"trigger_name,omitempty"`
	Event       string         `json:"event,omitempty"`
	AgentName   string         `json:"agent_name,omitempty"`
	WorkspaceID string         `json:"workspace_id,omitempty"`
	Prompt      string         `json:"prompt,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
	Attempt     int            `json:"attempt,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationTriggerPreFirePayload) HookProfileID() string {
	return strings.TrimSpace(p.ProfileID)
}

// AutomationTriggerPostFirePayload is delivered after a trigger fire hands off to a session.
type AutomationTriggerPostFirePayload struct {
	ProfileID   string `json:"profile_id,omitempty"`
	TriggerID   string `json:"trigger_id"`
	TriggerName string `json:"trigger_name,omitempty"`
	Event       string `json:"event,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationTriggerPostFirePayload) HookProfileID() string {
	return strings.TrimSpace(p.ProfileID)
}

// AutomationRunCompletedPayload is delivered after an automation run finishes successfully.
type AutomationRunCompletedPayload struct {
	ProfileID   string `json:"profile_id,omitempty"`
	RunID       string `json:"run_id"`
	JobID       string `json:"job_id,omitempty"`
	TriggerID   string `json:"trigger_id,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationRunCompletedPayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

// AutomationRunFailedPayload is delivered after an automation run fails.
type AutomationRunFailedPayload struct {
	ProfileID   string `json:"profile_id,omitempty"`
	RunID       string `json:"run_id"`
	JobID       string `json:"job_id,omitempty"`
	TriggerID   string `json:"trigger_id,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Error       string `json:"error,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	WillRetry   bool   `json:"will_retry,omitempty"`
}

// HookProfileID returns the durable owner used to isolate profile-scoped declarations.
func (p AutomationRunFailedPayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

// AutomationFirePatch mutates or cancels one automation pre-fire dispatch.
type AutomationFirePatch struct {
	Prompt *string `json:"prompt,omitempty"`
	Cancel bool    `json:"cancel,omitempty"`
}

// AutomationObservationPatch is the no-op patch surface for async automation observation hooks.
type AutomationObservationPatch struct{}
