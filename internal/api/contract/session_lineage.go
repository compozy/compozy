package contract

import (
	"time"

	"github.com/compozy/compozy/internal/store"
)

// SessionDerivationPayload summarizes how a continued, forked, or moved session was seeded.
type SessionDerivationPayload struct {
	ForkedFromMoved bool              `json:"forked_from_moved,omitzero"`
	Kind            store.LineageKind `json:"kind"`
	SourceSessionID string            `json:"source_session_id"`
	ReplaceSource   bool              `json:"replace_source,omitempty"`
	Seed            string            `json:"seed"`
	NativeState     string            `json:"native_state,omitempty"`
	NativeForkError string            `json:"native_fork_error,omitempty"`
	FirstPrompt     string            `json:"first_prompt"`
	// FirstMessage is present on a side chat until its agent gets the first message. The transcript
	// has no entry for this message. No prompt in progress means that the agent did not get it.
	FirstMessage *SessionFirstMessagePayload `json:"first_message,omitzero"`
	// InheritedMessageCount counts visible entries in the direct source at the derive cut.
	InheritedMessageCount *int `json:"inherited_message_count,omitzero"`
	// Replay counts describe the bounded replay, including the fallback for native forks.
	ReplayMessageCount *int `json:"replay_message_count,omitzero"`
	ReplayOmittedCount *int `json:"replay_omitted_count,omitzero"`
	// CopyOmittedCount counts transcript items omitted by the move copy budget.
	CopyOmittedCount *int `json:"copy_omitted_count,omitzero"`
}

// SessionFirstMessagePayload is the first message of a side chat before its agent gets it.
type SessionFirstMessagePayload struct {
	Text        string                `json:"text,omitempty"`
	Attachments []PromptAttachmentRef `json:"attachments,omitempty"`
}

// SessionLineagePayloadWithSpawnDefault converts durable session lineage metadata into
// the safe public payload used across daemon read surfaces. It projects an unset
// max_children as defaultMaxChildren, the configured session.spawn.max_children.
// A non-positive value selects store.DefaultSpawnMaxChildren.
func SessionLineagePayloadWithSpawnDefault(
	lineage *store.SessionLineage,
	defaultMaxChildren int,
) *SessionLineagePayload {
	if lineage == nil {
		return nil
	}
	normalized := store.NormalizeSessionLineage("", lineage)
	if normalized.EffectiveMCPServers != nil {
		normalized.PermissionPolicy.MCPServers = normalized.EffectiveMCPServers
	}
	// Project the enforced budget: a stored zero means "unset" and agents read it literally.
	budget := store.EffectiveSessionSpawnBudget(normalized.SpawnBudget, defaultMaxChildren)
	payload := &SessionLineagePayload{
		ParentSessionID:  normalized.ParentSessionID,
		RootSessionID:    normalized.RootSessionID,
		SpawnDepth:       normalized.SpawnDepth,
		SpawnRole:        normalized.SpawnRole,
		Kind:             normalized.Kind,
		OriginMessageID:  normalized.OriginMessageID,
		OriginAgentName:  normalized.OriginAgentName,
		TTLExpiresAt:     cloneContractTimePtr(normalized.TTLExpiresAt),
		AutoStopOnParent: normalized.AutoStopOnParent,
		NotifyCreator:    normalized.NotifyCreator,
		SpawnBudget: SpawnBudgetPayload{
			MaxChildren:           budget.MaxChildren,
			MaxDepth:              budget.MaxDepth,
			TTLSeconds:            budget.TTLSeconds,
			MaxActivePerWorkspace: budget.MaxActivePerWorkspace,
		},
		PermissionPolicy: SpawnPermissionPolicyPayload{
			Tools:          append([]string(nil), normalized.PermissionPolicy.Tools...),
			Skills:         append([]string(nil), normalized.PermissionPolicy.Skills...),
			MCPServers:     append([]string(nil), normalized.PermissionPolicy.MCPServers...),
			WorkspacePaths: append([]string(nil), normalized.PermissionPolicy.WorkspacePaths...),
		},
	}
	return NormalizeSessionLineagePayload(payload)
}

func cloneContractTimePtr(source *time.Time) *time.Time {
	if source == nil {
		return nil
	}
	return new(source.UTC())
}
