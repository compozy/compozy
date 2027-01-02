package contract

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"

	"github.com/compozy/compozy/internal/heartbeat"
)

type AgentInstanceNextWake struct {
	Kind        string `json:"kind"`
	At          string `json:"at,omitempty"`
	Description string `json:"description"`
}

type TriageRemediation struct {
	Code               string   `json:"code"`
	CurrentProvider    string   `json:"current_provider"`
	SuggestedProviders []string `json:"suggested_providers"`
}

type AgentInstanceTeam struct {
	SwarmID string `json:"swarm_id,omitempty"`
	Live    int64  `json:"live"`
	Limit   int    `json:"limit"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
}

type AgentInstancePayload struct {
	LimitFallback       *LimitFallbackPayload             `json:"limit_fallback,omitempty"`
	Team                *AgentInstanceTeam                `json:"team,omitempty"`
	MonthlyBudget       *AgentInstanceMonthlyBudget       `json:"monthly_budget,omitempty"`
	GlobalMonthlyBudget *AgentInstanceMonthlyBudget       `json:"global_monthly_budget,omitempty"`
	AutoMemoryEnabled   bool                              `json:"auto_memory_enabled"`
	FollowUpsEnabled    bool                              `json:"follow_ups_enabled"`
	TriageRemediation   *TriageRemediation                `json:"triage_remediation,omitempty"`
	DailyBudget         *AgentInstanceDailyBudgetLimits   `json:"daily_budget,omitempty"`
	DailyBudgetUsage    *AgentInstanceDailyBudgetUsage    `json:"daily_budget_usage,omitempty"`
	AuthorityStatus     string                            `json:"authority_status"`
	Sources             []heartbeat.HeartbeatSourceStatus `json:"sources"`
	UnattendedTurns     int64                             `json:"unattended_turns"`
	UnattendedTurnLimit int64                             `json:"unattended_turn_limit"`
	HeldWakes           int64                             `json:"held_wakes"`
	NextWake            *AgentInstanceNextWake            `json:"next_wake,omitempty"`
	Created             bool                              `json:"created"`
	ChecksEnabled       bool                              `json:"checks_enabled"`
	// SkillAutoApprove is the operator-only per-instance skill auto-approve toggle.
	SkillAutoApprove     bool           `json:"skill_auto_approve"`
	LastWakeAt           string         `json:"last_wake_at"`
	NextWakeAt           string         `json:"next_wake_at"`
	QuietStreak          int64          `json:"quiet_streak"`
	FailureStreak        int64          `json:"failure_streak"`
	FatigueLimit         int            `json:"fatigue_limit"`
	Label                string         `json:"label"`
	Provider             string         `json:"provider"`
	ResolvedAppearance   map[string]any `json:"resolved_appearance"`
	Scope                string         `json:"scope"`
	Activity             string         `json:"activity"`
	Now                  string         `json:"now"`
	AttentionDismissible bool           `json:"attention_dismissible"`
	NeedsAttention       bool           `json:"needs_attention"`
	ID                   string         `json:"id"`
	ProfileID            string         `json:"profile_id"`
	ProfileName          string         `json:"profile_name"`
	AgentName            string         `json:"agent_name"`
	WorkspaceID          string         `json:"workspace_id"`
	State                string         `json:"state"`
	PauseReason          string         `json:"pause_reason"`
	OwnerGeneration      int64          `json:"owner_generation,omitempty"`
	MovedToComputerID    string         `json:"moved_to_computer_id,omitempty"`
	MovedToComputerName  string         `json:"moved_to_computer_name,omitempty"`
	MoveID               string         `json:"move_id,omitempty"`
	MainSessionID        string         `json:"main_session_id"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
}

// AgentInstanceDailyBudgetUsage reports the known USD subtotal separately from
// unpriced receipts. Admission still uses exact decimal arithmetic, not this projection.
type AgentInstanceDailyBudgetUsage struct {
	Day              string `json:"day"`
	Tokens           int64  `json:"tokens"`
	KnownUSD         string `json:"known_usd"`
	HasUnpricedUsage bool   `json:"has_unpriced_usage"`
}

// AgentInstanceDailyBudgetLimits is the public optional ceiling projection.
// Unlike the store-domain type, its name is stable in generated client SDKs.
type AgentInstanceDailyBudgetLimits struct {
	Tokens *int64   `json:"tokens,omitempty"`
	USD    *float64 `json:"usd,omitempty"`
}
type AgentInstanceResponse struct {
	Instance AgentInstancePayload `json:"instance"`
}
type AgentInstancePeer struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       string `json:"scope"`
	State       string `json:"state"`
	// Accepts lists the input forms the peer's definition declares.
	Accepts []string `json:"accepts,omitempty"`
}

type AgentInstanceListResponse struct {
	Peers              []AgentInstancePeer    `json:"peers,omitempty"`
	PeersNote          string                 `json:"peers_note,omitempty"`
	MaxActiveInstances int                    `json:"max_active_instances"`
	ActiveCount        int64                  `json:"active_count"`
	Instances          []AgentInstancePayload `json:"instances"`
	NextCursor         string                 `json:"next_cursor"`
}
type AgentInstanceCreateRequest struct {
	Agent     string `json:"agent"`
	Workspace string `json:"workspace"`
}
type AgentInstanceAdoptRequest struct {
	Agent     string `json:"agent"`
	SessionID string `json:"session_id"`
}
type AgentInstanceDayCardsResponse struct {
	Today    string                  `json:"today,omitempty"`
	DayCards []agentinstance.DayCard `json:"day_cards"`
}

type AgentInstanceReportPayload struct {
	DayCard         *agentinstance.DayCard               `json:"day_card,omitempty"`
	DayCardRef      *agentinstance.DayCardRef            `json:"day_card_ref,omitempty"`
	Items           []heartbeat.BriefingItem             `json:"items,omitempty"`
	Gap             string                               `json:"gap,omitempty"`
	NextAction      string                               `json:"next_action,omitempty"`
	Evidence        []agentinstance.DeliveryEvidenceStep `json:"evidence,omitempty"`
	DeliveryState   string                               `json:"delivery_state,omitempty"`
	RequestID       string                               `json:"request_id,omitempty"`
	OriginSessionID string                               `json:"origin_session_id,omitempty"`
	agentinstance.ReadAudit
	Summary       *agentinstance.CheckSummary         `json:"summary,omitempty"`
	Dispositions  []agentinstance.ProposalDisposition `json:"dispositions"`
	Diagnostics   []string                            `json:"diagnostics,omitempty"`
	OccurrenceID  string                              `json:"occurrence_id,omitempty"`
	PicksTracked  bool                                `json:"picks_tracked"`
	Picks         []agentinstance.Pick                `json:"picks"`
	ToolCalls     agentinstance.CheckInToolSummary    `json:"tool_calls"`
	Source        *AgentInstanceReportSource          `json:"source,omitempty"`
	Action        string                              `json:"action,omitempty"`
	Resource      string                              `json:"resource,omitempty"`
	SkillReviewID string                              `json:"skill_review_id,omitempty"`
	ID            string                              `json:"id"`
	Kind          string                              `json:"kind"`
	State         string                              `json:"state"`
	Proposals     []AgentInstanceProposal             `json:"proposals,omitempty"`
	Reason        string                              `json:"reason,omitempty"`
	Detail        string                              `json:"detail,omitempty"`
	SessionID     string                              `json:"session_id,omitempty"`
	Tool          string                              `json:"tool,omitempty"`
	ExpiredBy     string                              `json:"expired_by,omitempty"`
	Cause         string                              `json:"cause,omitempty"`
	Since         string                              `json:"since,omitempty"`
	CreatedAt     time.Time                           `json:"created_at"`
}
type AgentInstanceReportsResponse struct {
	Reports    []AgentInstanceReportPayload `json:"reports"`
	NextCursor string                       `json:"next_cursor"`
}

type AgentInstanceProposal struct {
	Kind             string                        `json:"kind,omitempty"`
	Fact             string                        `json:"fact,omitempty"`
	ActionText       string                        `json:"action_text,omitempty"`
	NextStep         string                        `json:"next_step,omitempty"`
	Confidence       string                        `json:"confidence,omitempty"`
	HeldUntil        *time.Time                    `json:"held_until,omitempty"`
	GroupKey         string                        `json:"group_key,omitempty"`
	Action           *AgentInstanceProposalAction  `json:"action,omitempty"`
	AutoAcceptStatus AutoAcceptStatus              `json:"auto_accept_status"`
	Sources          []AgentInstanceProposalSource `json:"sources,omitempty"`
	Title            string                        `json:"title"`
	Body             string                        `json:"body"`
	ItemKeys         []string                      `json:"item_keys"`
}

type AgentInstanceCheckRequest struct {
	DryRun        bool                         `json:"dry_run,omitempty"`
	Mode          string                       `json:"mode,omitempty"`
	Instruction   *string                      `json:"instruction,omitempty"`
	RequiredReads []heartbeat.RequiredReadSpec `json:"required_reads,omitempty"`
}

func (r AgentInstanceCheckRequest) Options() (heartbeat.CheckRequest, error) {
	options := heartbeat.CheckRequest{Mode: r.Mode, DryRun: r.DryRun, RequiredReads: r.RequiredReads}
	if err := options.Normalize(); err != nil {
		return options, err
	}
	if r.Instruction != nil {
		if options.Mode != heartbeat.CheckModeReadPreview {
			return options, heartbeat.ErrPreviewFields
		}
		options.Instruction = *r.Instruction
	}
	return options, nil
}

type AgentInstanceCheckResponse struct {
	State        string                          `json:"state,omitempty"`
	Preview      bool                            `json:"preview,omitempty"`
	Sources      []HeartbeatSourceOutcomePayload `json:"sources,omitempty"`
	Gate         string                          `json:"gate,omitempty"`
	OccurrenceID string                          `json:"occurrence_id,omitempty"`
	Digest       []AgentInstanceCheckDigest      `json:"digest"`
	// Cases says, on a dry run, which case each open source item would join.
	Cases []heartbeat.SourceCase `json:"cases,omitempty"`
}
type AgentInstanceCheckDigest struct {
	Source  *AgentInstanceProposalSource `json:"source,omitempty"`
	Key     string                       `json:"key"`
	Summary string                       `json:"summary"`
}

// AgentInstanceUpdateRequest changes exactly one of its fields per request.
type AgentInstanceUpdateRequest struct {
	MonthlyBudget     *AgentInstanceMonthlyBudgetInput `json:"monthly_budget,omitempty"`
	AutoMemoryEnabled *bool                            `json:"auto_memory_enabled,omitempty"`
	FollowUpsEnabled  *bool                            `json:"follow_ups_enabled,omitempty"`
	ChecksEnabled     *bool                            `json:"checks_enabled,omitempty"`
	DailyBudget       *AgentInstanceDailyBudgetInput   `json:"daily_budget,omitempty"`
	// SkillAutoApprove turns skill auto-approve on (operator only) or off.
	SkillAutoApprove *bool `json:"skill_auto_approve,omitempty"`
}

// AgentInstanceMonthlyBudgetInput replaces the pair. Zero or an absent field removes that limit.
type AgentInstanceMonthlyBudgetInput struct {
	Tokens int64   `json:"tokens,omitempty"`
	USD    float64 `json:"usd,omitempty"`
}

type AgentInstanceMonthlyBudget struct {
	Tokens           int64   `json:"tokens"`
	USD              float64 `json:"usd"`
	Month            string  `json:"month"`
	UsedTokens       int64   `json:"used_tokens"`
	UsedUSD          float64 `json:"used_usd"`
	HasUnpricedUsage bool    `json:"has_unpriced_usage"`
	Paused           bool    `json:"paused"`
	Resumed          bool    `json:"resumed"`
	Notified         bool    `json:"notified"`
}

type GlobalMonthlyBudgetResponse struct {
	GlobalMonthlyBudget AgentInstanceMonthlyBudget `json:"global_monthly_budget"`
}

// AgentInstanceDailyBudgetInput is a strict full replacement: omitted or null
// dimensions become unrestricted. Unknown fields are rejected so a typo can
// never silently clear an existing safety limit.
type AgentInstanceDailyBudgetInput struct {
	Tokens *int64   `json:"tokens,omitempty"`
	USD    *float64 `json:"usd,omitempty"`
}

func (input *AgentInstanceDailyBudgetInput) UnmarshalJSON(raw []byte) error {
	type budgetAlias AgentInstanceDailyBudgetInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var replacement budgetAlias
	if err := decoder.Decode(&replacement); err != nil {
		return err
	}
	*input = AgentInstanceDailyBudgetInput(replacement)
	return nil
}

func (input AgentInstanceDailyBudgetInput) Limits() agentinstance.DailyBudgetLimits {
	return agentinstance.DailyBudgetLimits{Tokens: input.Tokens, USD: input.USD}
}

type AgentInstanceOccurrenceResponse struct {
	agentinstance.ReadAudit
	Preview          bool                            `json:"preview,omitempty"`
	PreviewProposals []agentinstance.PreviewProposal `json:"preview_proposals"`
	PreviewSummary   *agentinstance.CheckSummary     `json:"preview_summary,omitempty"`
	ToolCalls        []agentinstance.CheckInToolCall `json:"tool_calls"`
	State            string                          `json:"state"`
	Result           string                          `json:"result,omitempty"`
	Reason           string                          `json:"reason,omitempty"`
	ReportID         string                          `json:"report_id,omitempty"`
}

type AgentInstanceAwayResponse struct {
	LastSeenAt    *time.Time                   `json:"last_seen_at"`
	QuietCheckIns int                          `json:"quiet_check_ins"`
	Reports       []AgentInstanceReportPayload `json:"reports"`
}

type AgentInstanceSeenResponse struct {
	LastSeenAt time.Time `json:"last_seen_at"`
}

type AgentInstanceCheckInPayload struct {
	Sources     []agentinstance.CheckInSource `json:"sources"`
	QuietReason string                        `json:"quiet_reason"`
	Evidence    string                        `json:"evidence"`
	CalledModel bool                          `json:"called_model"`
	agentinstance.ReadAudit
	Proposals    agentinstance.CheckInProposalSummary `json:"proposals"`
	OccurrenceID string                               `json:"occurrence_id"`
	ToolsStatus  string                               `json:"tools_status"`
	ToolCalls    []agentinstance.CheckInToolCall      `json:"tool_calls"`
	ID           string                               `json:"id"`
	Result       string                               `json:"result"`
	Reason       string                               `json:"reason"`
	Detail       string                               `json:"detail,omitempty"`
	CreatedAt    time.Time                            `json:"created_at"`
}

type AgentInstanceCheckInsResponse struct {
	CheckIns   []AgentInstanceCheckInPayload `json:"check_ins"`
	NextCursor string                        `json:"next_cursor"`
}

// AgentInstanceProposalSource identifies daemon-observed input to a proactive proposal.
type AgentInstanceProposalSource struct {
	SourceID   string `json:"source_id,omitempty"`
	SourceRef  string `json:"source_ref,omitempty"`
	ItemKey    string `json:"item_key,omitempty"`
	URL        string `json:"url,omitempty"`
	Kind       string `json:"kind"`
	EventID    string `json:"event_id"`
	TriggerID  string `json:"trigger_id"`
	RunID      string `json:"run_id"`
	ReceivedAt string `json:"received_at"`
}

// AgentInstanceReportSource is daemon-owned provenance for an event-derived proposal.
type AgentInstanceReportSource struct {
	SourceID    string `json:"source_id,omitempty"`
	SourceRef   string `json:"source_ref,omitempty"`
	ItemKey     string `json:"item_key,omitempty"`
	URL         string `json:"url,omitempty"`
	Kind        string `json:"kind"`
	TriggerName string `json:"trigger_name"`
	Event       string `json:"event"`
	Summary     string `json:"summary,omitempty"`
}

type AgentInstanceSnoozeRequest struct {
	Proposal *int   `json:"proposal"`
	Until    string `json:"until"`
}

type AgentInstanceDispositionResponse struct {
	Disposition agentinstance.ProposalDisposition `json:"disposition"`
}

type AgentInstanceUnsnoozeResponse struct {
	Cleared bool `json:"cleared"`
}

type AgentInstancePickRequest struct {
	Proposal *int `json:"proposal"`
}
type AgentInstancePickResponse struct {
	Pick agentinstance.Pick `json:"pick"`
}

type AgentInstanceProposalAction struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	AutoAccept bool   `json:"auto_accept"`
}

type AutoAcceptStatus string

const (
	AutoAcceptPicked     AutoAcceptStatus = "picked"
	AutoAcceptLimit      AutoAcceptStatus = "limit"
	AutoAcceptQueueFull  AutoAcceptStatus = "queue_full"
	AutoAcceptUnapproved AutoAcceptStatus = "unapproved"
	AutoAcceptNoMain     AutoAcceptStatus = "no_main"
	AutoAcceptInactive   AutoAcceptStatus = "inactive"
	AutoAcceptNone       AutoAcceptStatus = "none"
)
