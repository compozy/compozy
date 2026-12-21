package browser

import "time"

type JournalListRequest struct {
	BeforeID   string        `json:"-"`
	BeforeTime int64         `json:"-"`
	Outcome    ActionOutcome `json:"outcome,omitempty"`
	ActorKind  ActorKind     `json:"actor_kind,omitempty"`
	Q          string        `json:"q,omitempty"`
	TabID      string        `json:"tab_id"`
	SessionID  string        `json:"session_id"`
	Kind       string        `json:"kind"`
	Cursor     string        `json:"cursor"`
	Since      time.Time     `json:"since"`
	Until      time.Time     `json:"until"`
	Limit      int           `json:"limit"`
}
type JournalEntry struct {
	WorkspaceID string         `json:"workspace_id,omitempty"`
	ActorKind   ActorKind      `json:"actor_kind,omitempty"`
	ActorLabel  string         `json:"actor_label,omitempty"`
	SessionID   string         `json:"session_id,omitempty"`
	TabTitle    string         `json:"tab_title,omitempty"`
	DurationMS  int64          `json:"duration_ms,omitempty"`
	Detail      *JournalDetail `json:"detail,omitempty"`
	Outcome     ActionOutcome  `json:"outcome,omitempty"`
	ErrorCode   ErrorCode      `json:"error_code,omitempty"`
	ID          string         `json:"id"`
	TabID       string         `json:"tab_id"`
	Kind        string         `json:"kind"`
	Summary     string         `json:"summary"`
	URL         string         `json:"url"`
	ArtifactID  string         `json:"artifact_id"`
	CreatedAt   time.Time      `json:"created_at"`
}
type JournalDetail struct {
	Action     string `json:"action,omitempty"`
	TargetRole string `json:"target_role,omitempty"`
	TargetName string `json:"target_name,omitempty"`
}
type JournalFacet struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}
type JournalFacets struct {
	Total    int            `json:"total,omitempty"`
	Outcomes []JournalFacet `json:"outcomes"`
	Tabs     []JournalFacet `json:"tabs"`
	Sessions []JournalFacet `json:"sessions"`
	Kinds    []JournalFacet `json:"kinds"`
	Actors   []JournalFacet `json:"actors"`
}
type RecentVisit struct {
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	VisitedAt time.Time `json:"visited_at"`
}
type RecentVisits struct {
	Visits []RecentVisit `json:"visits"`
}
type JournalPage struct {
	Entries    []JournalEntry `json:"entries"`
	NextCursor string         `json:"next_cursor"`
}
type JournalExportRequest struct {
	JournalListRequest
	Format string `json:"format"`
}
type JournalExport struct {
	Format    string   `json:"format"`
	Content   []byte   `json:"bundle_base64"`
	Artifacts []string `json:"artifacts"`
}
