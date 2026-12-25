package cases

import "encoding/json/jsontext"

type Origin struct {
	Kind, Label                        string
	ProfileID, WorkspaceID             string
	SourceID, SourceRef, AgentInstance string
}

type SignalSighting struct {
	Key, CaseKey, Title, Summary, URL string
	Attributes                        jsontext.Value
	Resolved                          bool
}

type Signal struct {
	Untrusted     bool           `json:"untrusted"`
	Truncated     bool           `json:"truncated,omitempty"`
	Key           string         `json:"key"`
	Title         string         `json:"title"`
	Summary       string         `json:"summary,omitempty"`
	URL           string         `json:"url,omitempty"`
	Attributes    jsontext.Value `json:"attributes,omitempty"`
	FirstSeenAt   string         `json:"first_seen_at"`
	LastSeenAt    string         `json:"last_seen_at"`
	State         string         `json:"state,omitempty"`
	StateEvidence string         `json:"state_evidence,omitempty"`
	Outcome       *Outcome       `json:"outcome,omitempty"`
}

type CaseOrigin struct {
	Kind            string   `json:"kind"`
	SourceID        string   `json:"source_id"`
	Label           string   `json:"label"`
	Accessible      bool     `json:"accessible"`
	SourceRef       string   `json:"source_ref,omitempty"`
	AgentInstanceID string   `json:"agent_instance_id,omitempty"`
	Signals         []Signal `json:"signals"`
}

type SessionRef struct {
	Accessible  bool   `json:"accessible"`
	SessionID   string `json:"session_id,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	Title       string `json:"title,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
}

type Relation struct {
	Kind     string `json:"kind"`
	To       string `json:"to"`
	Evidence string `json:"evidence"`
	Rule     string `json:"rule,omitempty"`
}

type AttemptError struct {
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail"`
}

type WaitingFor struct {
	Kind  string `json:"kind"`
	Title string `json:"title,omitempty"`
	Since string `json:"since"`
}

// Wait is a settled request to the operator. The request itself stays in the session.
type Wait struct {
	Kind      string `json:"kind"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
}

type Stated struct {
	Kind string `json:"kind"`
	By   string `json:"by"`
	At   string `json:"at"`
	Note string `json:"note,omitempty"`
}

type Attempt struct {
	Truncated         bool          `json:"truncated,omitempty"`
	ID                string        `json:"id"`
	StepID            string        `json:"step_id"`
	Session           *SessionRef   `json:"session"`
	TurnID            string        `json:"turn_id,omitempty"`
	IdempotencyKey    string        `json:"idempotency_key,omitempty"`
	Title             string        `json:"title"`
	Status            string        `json:"status"`
	WaitingOn         string        `json:"waiting_on,omitempty"`
	WaitingFor        *WaitingFor   `json:"waiting_for,omitempty"`
	Waits             []Wait        `json:"waits,omitempty"`
	StartedAt         string        `json:"started_at,omitempty"`
	EndedAt           string        `json:"ended_at,omitempty"`
	Asked             string        `json:"asked,omitempty"`
	Returned          string        `json:"returned,omitempty"`
	Error             *AttemptError `json:"error,omitempty"`
	SignalKeys        []string      `json:"signal_keys,omitempty"`
	SignalEvidence    string        `json:"signal_evidence,omitempty"`
	SharedWithCaseIDs []string      `json:"shared_with_case_ids,omitempty"`
	NativeSubagents   int           `json:"native_subagents,omitempty"`
	Relation          *Relation     `json:"relation,omitempty"`
	Stated            *Stated       `json:"stated,omitempty"`
}

type Step struct {
	ID              string         `json:"id"`
	Kind            string         `json:"kind"`
	Label           string         `json:"label"`
	Accessible      *bool          `json:"accessible,omitempty"`
	AgentName       string         `json:"agent_name,omitempty"`
	Role            string         `json:"role,omitempty"`
	OnMainPath      bool           `json:"on_main_path"`
	ChosenAttemptID string         `json:"chosen_attempt_id,omitempty"`
	Period          int            `json:"period,omitempty"`
	AttachedTo      *string        `json:"attached_to"`
	Attempts        []Attempt      `json:"attempts"`
	AttemptsTotal   int            `json:"attempts_total"`
	NextCursor      string         `json:"next_cursor,omitempty"`
	StatusTotals    map[string]int `json:"status_totals"`
	WaitingOperator int            `json:"waiting_operator"`
	FirstStartedAt  string         `json:"first_started_at,omitempty"`
	LastEndedAt     string         `json:"last_ended_at,omitempty"`
	RelationCounts  map[string]int `json:"relation_counts,omitempty"`
	WorstStatus     string         `json:"worst_status"`
}

type Artifact struct {
	Ref   string `json:"ref"`
	State string `json:"state"`
}

type Outcome struct {
	Kind      string    `json:"kind"`
	Strength  int       `json:"strength"`
	Label     string    `json:"label,omitempty"`
	Artifact  *Artifact `json:"artifact,omitempty"`
	URL       string    `json:"url,omitempty"`
	At        string    `json:"at,omitempty"`
	AttemptID string    `json:"attempt_id,omitempty"`
	Note      string    `json:"note,omitempty"`
	StatedBy  string    `json:"stated_by"`
	Evidence  string    `json:"evidence"`
}

type Counts struct {
	Sessions        int `json:"sessions"`
	Attempts        int `json:"attempts"`
	Failures        int `json:"failures"`
	Retries         int `json:"retries"`
	Again           int `json:"again"`
	Stalls          int `json:"stalls"`
	WaitingOperator int `json:"waiting_operator"`
	Gaps            int `json:"gaps"`
}

type AgentRef struct {
	AgentName string `json:"agent_name"`
	Role      string `json:"role,omitempty"`
}

type Period struct {
	Index       int    `json:"index"`
	StartedAt   string `json:"started_at"`
	EndedAt     string `json:"ended_at,omitempty"`
	OutcomeKind string `json:"outcome_kind,omitempty"`
	// ResolvedAt is when a stated or source result first closed the period. EndedAt is the later sighting that
	// opened the next one.
	ResolvedAt        string `json:"resolved_at,omitempty"`
	ResolvedAttemptID string `json:"resolved_attempt_id,omitempty"`
}

type SeenAgain struct {
	Count  int    `json:"count"`
	LastAt string `json:"last_at"`
}

type BatchCase struct {
	CaseID string `json:"case_id"`
	Title  string `json:"title"`
	State  string `json:"state"`
}

type Batch struct {
	SignalCount int         `json:"signal_count"`
	Cases       []BatchCase `json:"cases"`
}

// Owner labels the profile of a case. It is empty when the reader cannot see the origin.
type Owner struct {
	ProfileID    string `json:"profile_id,omitempty"`
	ProfileName  string `json:"profile_name,omitempty"`
	ProfileColor string `json:"profile_color,omitempty"`
	ProfileIcon  string `json:"profile_icon,omitempty"`
	ProfileEmoji string `json:"profile_emoji,omitempty"`
}

type Summary struct {
	Owner
	ID            string         `json:"id"`
	CaseKey       string         `json:"case_key"`
	KeyEvidence   string         `json:"key_evidence"`
	Title         string         `json:"title"`
	State         string         `json:"state"`
	NeedsOperator bool           `json:"needs_operator"`
	Origin        CaseOrigin     `json:"origin"`
	WorkspaceIDs  []string       `json:"workspace_ids"`
	OpenedAt      string         `json:"opened_at"`
	UpdatedAt     string         `json:"updated_at"`
	ClosedAt      string         `json:"closed_at,omitempty"`
	CurrentStepID string         `json:"current_step_id,omitempty"`
	LastAgent     *AgentRef      `json:"last_agent,omitempty"`
	Worked        bool           `json:"worked"`
	PathKind      string         `json:"path_kind"`
	MainPath      []string       `json:"main_path"`
	Outcome       *Outcome       `json:"outcome,omitempty"`
	OtherOutcomes []Outcome      `json:"other_outcomes,omitempty"`
	Periods       []Period       `json:"periods,omitempty"`
	SeenAgain     *SeenAgain     `json:"seen_again,omitempty"`
	Batch         *Batch         `json:"batch,omitempty"`
	Counts        Counts         `json:"counts"`
	SignalsTotal  int            `json:"signals_total,omitempty"`
	MatchedSignal *MatchedSignal `json:"matched_signal,omitempty"`
	// SessionAttemptID is the latest attempt of the session that a catalog read is narrowed to.
	SessionAttemptID string `json:"session_attempt_id,omitempty"`
}

type MatchedSignal struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

type Case struct {
	Summary
	Steps  []Step  `json:"steps"`
	Graph  Graph   `json:"graph"`
	Links  []Link  `json:"links"`
	Gaps   []Gap   `json:"gaps"`
	Events []Event `json:"events"`
	// Idle are the folded stretches of the Lanes view.
	Idle []IdleStretch `json:"idle,omitempty"`
}

type Event struct {
	ID        string   `json:"id"`
	At        string   `json:"at,omitempty"`
	Kind      string   `json:"kind"`
	StepID    string   `json:"step_id,omitempty"`
	AttemptID string   `json:"attempt_id,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	SignalKey string   `json:"signal_key,omitempty"`
	StatedBy  string   `json:"stated_by,omitempty"`
	Outcome   *Outcome `json:"outcome,omitempty"`
	Evidence  string   `json:"evidence"`
}

type Sender struct {
	ProfileID string      `json:"-"`
	Session   *SessionRef `json:"session"`
	Title     string      `json:"title"`
}

type Link struct {
	ID          string  `json:"id"`
	From        string  `json:"from"`
	To          string  `json:"to"`
	Kind        string  `json:"kind"`
	Evidence    string  `json:"evidence"`
	SourceField string  `json:"source_field,omitempty"`
	Rule        string  `json:"rule,omitempty"`
	At          string  `json:"at,omitempty"`
	Sender      *Sender `json:"sender,omitempty"`
}

type Gap struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Between has the attempt that asked, or an empty string, and the attempt that misses the record.
	Between []string `json:"between,omitempty"`
	At      string   `json:"at,omitempty"`
	Detail  string   `json:"detail,omitempty"`
}
