package agentinstance

// Metrics counts live paused instances and held inputs within one profile and workspace.
type Metrics struct {
	Operations           map[string]int64            `json:"compozy_operations_total"`
	HeldActions          map[string]int64            `json:"compozy_held_actions"`
	HeldActionAgeSeconds float64                     `json:"compozy_held_action_age_seconds"`
	ActionDecisions      map[string]map[string]int64 `json:"compozy_action_decisions_total"`
	FollowUps            map[string]int64            `json:"compozy_follow_ups_total"`
	ReadPreviews         map[string]int64            `json:"compozy_instance_read_previews_total"`
	RepeatStops          int64                       `json:"compozy_repeat_stops_total"`
	IncompleteReads      int64                       `json:"compozy_instance_incomplete_reads_total"`
	Dispositions         map[string]int64            `json:"compozy_instance_proposal_dispositions_total"`
	CheckInToolCalls     map[string]map[string]int64 `json:"heartbeat_check_in_tool_calls_total"`
	Picks                map[string]int64            `json:"agent_instance_picks_total"`
	PauseCounts          map[string]int64            `json:"pause_counts"`
	HeldInputCount       int64                       `json:"held_input_count"`
}
