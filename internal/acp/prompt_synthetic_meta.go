package acp

import (
	"slices"
	"strings"
)

const PromptSyntheticKindAutomationAct = "automation_act"

const PromptSyntheticKindSessionReply = "session_reply"

// PromptSyntheticKindMonitor attributes daemon wakes emitted by fired session monitors.
const PromptSyntheticKindMonitor = "monitor"

// PromptSyntheticKindSessionChild attributes the result notifications of child sessions to their creator.
const PromptSyntheticKindSessionChild = "session_child"

// PromptReplyMeta records which watches a reply answers and whether a follow-up is pending.
type PromptReplyMeta struct {
	ReplyInterim  bool     `json:"reply_interim,omitzero"`
	ReplyWatchIDs []string `json:"reply_watch_ids,omitempty"`
}

// PromptSyntheticMeta captures stable daemon-owned metadata for one synthetic prompt turn.
type PromptSyntheticMeta struct {
	*PromptReplyMeta `json:",inline"`

	Hop                  int             `json:"hop,omitzero"`
	ChildWorkspaceID     string          `json:"child_workspace_id,omitempty"`
	ReplyTruncated       bool            `json:"reply_truncated,omitzero"`
	Kind                 string          `json:"kind,omitempty"`
	SubagentIDs          []string        `json:"subagent_ids,omitempty"`
	TaskID               string          `json:"task_id,omitempty"`
	TaskRunID            string          `json:"task_run_id,omitempty"`
	WorkflowID           string          `json:"workflow_id,omitempty"`
	ClaimTokenHash       string          `json:"claim_token_hash,omitempty"`
	CoordinatorSessionID string          `json:"coordinator_session_id,omitempty"`
	ChildSessionID       string          `json:"child_session_id,omitempty"`
	ChildComputerID      string          `json:"child_computer_id,omitempty"`
	ChildComputerName    string          `json:"child_computer_name,omitempty"`
	ChildTitle           string          `json:"child_title,omitempty"`
	ChildAgentName       string          `json:"child_agent_name,omitempty"`
	Badge                string          `json:"badge,omitempty"`
	Reason               string          `json:"reason,omitempty"`
	Summary              string          `json:"summary,omitempty"`
	OriginSessionID      string          `json:"origin_session_id,omitempty"`
	RequestID            string          `json:"request_id,omitempty"`
	WakeEventID          string          `json:"wake_event_id,omitempty"`
	PolicySnapshotID     string          `json:"policy_snapshot_id,omitempty"`
	PolicyDigest         string          `json:"policy_digest,omitempty"`
	ConfigDigest         string          `json:"config_digest,omitempty"`
	Goal                 *GoalPromptMeta `json:"goal,omitempty"`
}

// InputKind labels child notifications that predate explicit synthetic kinds by
// their structured child identity. It leaves the persisted delivery policy intact.
func (m *PromptSyntheticMeta) InputKind() string {
	if m == nil {
		return ""
	}
	if strings.TrimSpace(m.Kind) == "" && strings.TrimSpace(m.ChildSessionID) != "" {
		return PromptSyntheticKindSessionChild
	}
	return strings.TrimSpace(m.Kind)
}

// Normalize returns a trimmed copy of the synthetic metadata.
func (m PromptSyntheticMeta) Normalize() PromptSyntheticMeta {
	normalized := PromptSyntheticMeta{
		Hop:                  m.Hop,
		ChildWorkspaceID:     strings.TrimSpace(m.ChildWorkspaceID),
		ReplyTruncated:       m.ReplyTruncated,
		Kind:                 strings.TrimSpace(m.Kind),
		SubagentIDs:          append([]string(nil), m.SubagentIDs...),
		TaskID:               strings.TrimSpace(m.TaskID),
		TaskRunID:            strings.TrimSpace(m.TaskRunID),
		WorkflowID:           strings.TrimSpace(m.WorkflowID),
		ClaimTokenHash:       strings.TrimSpace(m.ClaimTokenHash),
		CoordinatorSessionID: strings.TrimSpace(m.CoordinatorSessionID),
		ChildSessionID:       strings.TrimSpace(m.ChildSessionID),
		ChildComputerID:      strings.TrimSpace(m.ChildComputerID),
		ChildComputerName:    strings.TrimSpace(m.ChildComputerName),
		ChildTitle:           strings.TrimSpace(m.ChildTitle),
		ChildAgentName:       strings.TrimSpace(m.ChildAgentName),
		Badge:                strings.TrimSpace(m.Badge),
		Reason:               strings.TrimSpace(m.Reason),
		Summary:              strings.TrimSpace(m.Summary),
		OriginSessionID:      strings.TrimSpace(m.OriginSessionID),
		RequestID:            strings.TrimSpace(m.RequestID),
		WakeEventID:          strings.TrimSpace(m.WakeEventID),
		PolicySnapshotID:     strings.TrimSpace(m.PolicySnapshotID),
		PolicyDigest:         strings.TrimSpace(m.PolicyDigest),
		ConfigDigest:         strings.TrimSpace(m.ConfigDigest),
		Goal:                 CloneGoalPromptMeta(m.Goal),
	}
	if normalized.Kind == PromptSyntheticKindSessionReply && m.PromptReplyMeta != nil {
		ids := m.ReplyWatchIDs
		if len(ids) == 1 && ids[0] == normalized.WakeEventID {
			ids = nil
		}
		if m.ReplyInterim || len(ids) > 0 {
			normalized.PromptReplyMeta = &PromptReplyMeta{
				ReplyInterim:  m.ReplyInterim,
				ReplyWatchIDs: slices.Clone(ids),
			}
		}
	}
	return normalized
}

// IsZero reports whether the synthetic metadata carries any fields.
func (m PromptSyntheticMeta) IsZero() bool {
	n := m.Normalize()
	text := strings.Join([]string{
		n.ChildWorkspaceID, n.Kind, n.TaskID, n.TaskRunID, n.WorkflowID, n.ClaimTokenHash,
		n.CoordinatorSessionID, n.ChildSessionID, n.ChildComputerID, n.ChildComputerName, n.ChildTitle,
		n.ChildAgentName, n.Badge, n.Reason, n.Summary, n.WakeEventID, n.PolicySnapshotID, n.PolicyDigest,
		n.OriginSessionID, n.RequestID, n.ConfigDigest,
	}, "")
	return text == "" && !n.ReplyTruncated && n.Hop == 0 && len(n.SubagentIDs) == 0 && n.Goal == nil
}

// Validate ensures the synthetic metadata carries the minimum wake-up identity.
func (m PromptSyntheticMeta) Validate() error {
	normalized := m.Normalize()
	if normalized.Hop < 0 || normalized.Hop > MaxSessionMessageHops {
		return invalidPromptMetadata("acp: invalid synthetic prompt hop")
	}
	if normalized.Kind != PromptSyntheticKindSessionReply && normalized.Hop != 0 {
		return invalidPromptMetadata("acp: only session replies carry a synthetic hop")
	}
	if normalized.Reason == "" {
		return invalidPromptMetadata("acp: synthetic prompt metadata requires a reason")
	}
	if normalized.Goal != nil {
		return normalized.Goal.Validate()
	}
	return nil
}
