package contract

type SettingsInspectionPattern struct {
	Argv []string `json:"argv"`
}

type SettingsAlwaysOnConfigPayload struct {
	MoveMaxPayloadBytes   int64                       `json:"move_max_payload_bytes"`
	MovePhaseTimeout      string                      `json:"move_phase_timeout"`
	Notices               bool                        `json:"notices"`
	SwarmEnabled          bool                        `json:"swarm_enabled"`
	SwarmMaxLiveMembers   int                         `json:"swarm_max_live_members"`
	InspectionBuiltins    []string                    `json:"inspection_builtins"`
	PushEnabled           bool                        `json:"push_enabled"`
	ReminderDelays        []string                    `json:"reminder_delays"`
	QuietHours            string                      `json:"quiet_hours"`
	MonthlyUSDLimit       float64                     `json:"monthly_usd_limit"`
	MonthlyTokenLimit     int64                       `json:"monthly_token_limit"`
	DeliveryCheck         bool                        `json:"delivery_check"`
	RoutineSuggestions    bool                        `json:"routine_suggestions"`
	MemoryTidy            bool                        `json:"memory_tidy"`
	NoticesPerDay         int                         `json:"notices_per_day"`
	AutoAcceptPerDay      int                         `json:"auto_accept_per_day"`
	CheckInTools          string                      `json:"check_in_tools"`
	CheckInMaxToolCalls   int                         `json:"check_in_max_tool_calls"`
	CheckInMaxWriteCalls  int                         `json:"check_in_max_write_calls"`
	CheckInAuditRetention string                      `json:"check_in_audit_retention"`
	UnattendedTurnLimit   int64                       `json:"unattended_turn_limit"`
	RotationThreshold     float64                     `json:"rotation_threshold"`
	HoldTimeout           string                      `json:"hold_timeout"`
	ApprovalTimeout       string                      `json:"approval_timeout"`
	MaxProposals          int                         `json:"max_proposals"`
	TriageTimeout         string                      `json:"triage_timeout"`
	MaxActiveInstances    int                         `json:"max_active_instances"`
	RepeatLimit           int                         `json:"repeat_limit"`
	Inspection            []SettingsInspectionPattern `json:"inspection"`
}

type SettingsAlwaysOnPatch struct {
	MoveMaxPayloadBytes   *int64                       `json:"move_max_payload_bytes,omitempty"`
	MovePhaseTimeout      *string                      `json:"move_phase_timeout,omitempty"`
	Notices               *bool                        `json:"notices,omitempty"`
	SwarmEnabled          *bool                        `json:"swarm_enabled,omitempty"`
	SwarmMaxLiveMembers   *int                         `json:"swarm_max_live_members,omitempty"`
	ReminderDelays        *[]string                    `json:"reminder_delays,omitempty"`
	QuietHours            *string                      `json:"quiet_hours,omitempty"`
	MonthlyUSDLimit       *float64                     `json:"monthly_usd_limit,omitempty"`
	MonthlyTokenLimit     *int64                       `json:"monthly_token_limit,omitempty"`
	DeliveryCheck         *bool                        `json:"delivery_check,omitempty"`
	RoutineSuggestions    *bool                        `json:"routine_suggestions,omitempty"`
	MemoryTidy            *bool                        `json:"memory_tidy,omitempty"`
	NoticesPerDay         *int                         `json:"notices_per_day,omitempty"`
	AutoAcceptPerDay      *int                         `json:"auto_accept_per_day,omitempty"`
	CheckInTools          *string                      `json:"check_in_tools,omitempty"`
	CheckInMaxToolCalls   *int                         `json:"check_in_max_tool_calls,omitempty"`
	CheckInMaxWriteCalls  *int                         `json:"check_in_max_write_calls,omitempty"`
	CheckInAuditRetention *string                      `json:"check_in_audit_retention,omitempty"`
	UnattendedTurnLimit   *int64                       `json:"unattended_turn_limit,omitempty"`
	RotationThreshold     *float64                     `json:"rotation_threshold,omitempty"`
	HoldTimeout           *string                      `json:"hold_timeout,omitempty"`
	ApprovalTimeout       *string                      `json:"approval_timeout,omitempty"`
	MaxProposals          *int                         `json:"max_proposals,omitempty"`
	TriageTimeout         *string                      `json:"triage_timeout,omitempty"`
	MaxActiveInstances    *int                         `json:"max_active_instances,omitempty"`
	RepeatLimit           *int                         `json:"repeat_limit,omitempty"`
	Inspection            *[]SettingsInspectionPattern `json:"inspection,omitempty"`
}

type SettingsAlwaysOnResponse struct {
	SettingsUserSectionResponseMetaPayload
	Config SettingsAlwaysOnConfigPayload `json:"config"`
}

type UpdateSettingsAlwaysOnRequest struct {
	Config           SettingsAlwaysOnPatch `json:"config"`
	ExpectedRevision string                `json:"expected_revision,omitempty"`
}
