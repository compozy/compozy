package protocol

type PanelStage struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Status   string   `json:"status"`
	Meta     string   `json:"meta,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Duration string   `json:"duration,omitempty"`
	Progress *float64 `json:"progress,omitempty"`
}

type PanelLoop struct {
	ID      string   `json:"id"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Count   int      `json:"count"`
	Label   string   `json:"label,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
	Failed  bool     `json:"failed,omitzero"`
}

type PanelLogEntry struct {
	ID        string   `json:"id"`
	Action    string   `json:"action"`
	Actor     string   `json:"actor,omitempty"`
	Subject   string   `json:"subject,omitempty"`
	After     string   `json:"after,omitempty"`
	Quote     string   `json:"quote,omitempty"`
	At        *int64   `json:"at,omitempty"`
	TimeLabel string   `json:"time_label,omitempty"`
	Status    string   `json:"status,omitempty"`
	Group     string   `json:"group,omitempty"`
	Thread    string   `json:"thread,omitempty"`
	Merges    []string `json:"merges,omitempty"`
	Detail    string   `json:"detail,omitempty"`
}

type PanelLaneArc struct {
	ID       string `json:"id"`
	FromLane string `json:"from_lane"`
	ToLane   string `json:"to_lane"`
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	Label    string `json:"label,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type PanelMilestone struct {
	ID    string `json:"id"`
	Lane  string `json:"lane"`
	At    int64  `json:"at"`
	Label string `json:"label"`
	Code  string `json:"code,omitempty"`
}

type PanelCommit struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	Status          string `json:"status"`
	SHA             string `json:"sha,omitempty"`
	SourceSHA       string `json:"source_sha,omitempty"`
	SourceBranch    string `json:"source_branch,omitempty"`
	BaseCommitID    string `json:"base_commit_id,omitempty"`
	ConflictsWithID string `json:"conflicts_with_id,omitempty"`
	Tag             string `json:"tag,omitempty"`
	Trailer         string `json:"trailer,omitempty"`
	At              *int64 `json:"at,omitempty"`
	TimeLabel       string `json:"time_label,omitempty"`
	Files           *int   `json:"files,omitempty"`
	Added           *int   `json:"added,omitempty"`
	Removed         *int   `json:"removed,omitempty"`
	ConflictCount   *int   `json:"conflict_count,omitempty"`
	ConflictSummary string `json:"conflict_summary,omitempty"`
	Body            string `json:"body,omitempty"`
}

type PanelFileEdits struct {
	Path       string          `json:"path"`
	Edits      []PanelFileEdit `json:"edits"`
	ResolvedBy string          `json:"resolved_by,omitempty"`
	Recorded   bool            `json:"recorded,omitzero"`
}

type PanelFileEdit struct {
	ColumnID string     `json:"column_id"`
	Lines    PanelRange `json:"lines"`
	Summary  string     `json:"summary,omitempty"`
}

type PanelActor struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	Role      string `json:"role,omitempty"`
	Step      string `json:"step,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

type PanelFinding struct {
	ID           string `json:"id"`
	ActorID      string `json:"actor_id"`
	Severity     string `json:"severity"`
	Disposition  string `json:"disposition"`
	Title        string `json:"title"`
	Summary      string `json:"summary,omitempty"`
	RepairStatus string `json:"repair_status,omitempty"`
	Location     string `json:"location,omitempty"`
	OverlapKey   string `json:"overlap_key,omitempty"`
	Evidence     string `json:"evidence,omitempty"`
	Ref          string `json:"ref,omitempty"`
	TimeLabel    string `json:"time_label,omitempty"`
}

type PanelStop struct {
	Code  string `json:"code"`
	Label string `json:"label,omitempty"`
}

// PanelLink is a navigation destination without a tool binding.
type PanelLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}
