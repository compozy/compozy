package protocol

import "encoding/json"

// SessionPanelManifest declares an experimental session panel resource.
type SessionPanelManifest struct {
	ID          string           `json:"id"                     toml:"id"`
	Kind        string           `json:"kind,omitempty"         toml:"kind,omitempty"`
	Title       string           `json:"title"                  toml:"title"`
	Icon        string           `json:"icon"                   toml:"icon"`
	Activation  *PanelActivation `json:"activation"             toml:"activation"`
	Program     bool             `json:"program,omitzero"       toml:"program,omitempty"`
	Source      PanelSource      `json:"source"                 toml:"source"`
	DefaultSize string           `json:"default_size,omitempty" toml:"default_size,omitempty"`
}

type PanelActivation struct {
	Annotation PanelAnnotationMatch `json:"annotation" toml:"annotation"`
}

type PanelAnnotationMatch struct {
	Namespace string   `json:"namespace" toml:"namespace"`
	Kinds     []string `json:"kinds"     toml:"kinds"`
}

type PanelSource struct {
	Tool string `json:"tool" toml:"tool"`
}

type PanelSessionContext struct {
	ID         string          `json:"id"`
	Workspace  string          `json:"workspace"`
	ProfileID  string          `json:"profile_id"`
	Annotation PanelAnnotation `json:"annotation"`
}

type PanelAnnotation struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Fold      bool   `json:"fold"`
}

type PanelHostCapabilities struct {
	ProtocolVersion int      `json:"protocol_version"`
	Blocks          []string `json:"blocks"`
	Capabilities    []string `json:"capabilities"`
}

type PanelBadgeParams struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
	Panel       string `json:"panel"`
	Count       int    `json:"count"`
	Tone        string `json:"tone"`
	OpenOnce    bool   `json:"open_once,omitzero"`
}

// Panel is the v1 host-rendered tree. Block members are selected by type.
type Panel struct {
	ProtocolVersion int          `json:"protocol_version,omitzero"`
	Requires        []string     `json:"requires,omitempty"`
	Header          *PanelBlock  `json:"header,omitempty"`
	Tabs            []PanelTab   `json:"tabs,omitempty"`
	Blocks          []PanelBlock `json:"blocks,omitempty"`
	Focus           *PanelFocus  `json:"focus,omitempty"`
	// Presentation selects a host layout for the whole tree. An older host ignores it.
	Presentation PanelPresentation `json:"presentation,omitempty"`
	// Warnings are the first lines of the headless text.
	Warnings []string `json:"warnings,omitempty"`
	// Detail is the part of one open member. Part is any other open part.
	Detail *PanelPart `json:"detail,omitempty"`
	Part   *PanelPart `json:"part,omitempty"`
}

// PanelFocus moves the host to a numbered feed entry in a root tab.
type PanelFocus struct {
	Tab string `json:"tab"`
	Ref int64  `json:"ref"`
}

type PanelBlock struct {
	Type            string                     `json:"type,omitempty"`
	ID              string                     `json:"id,omitempty"`
	Fallback        *PanelBlock                `json:"fallback,omitempty"`
	Title           string                     `json:"title,omitempty"`
	Subtitle        string                     `json:"subtitle,omitempty"`
	State           *PanelState                `json:"state,omitempty"`
	Actions         []PanelAction              `json:"actions,omitempty"`
	Menu            []PanelAction              `json:"menu,omitempty"`
	Tool            string                     `json:"tool,omitempty"`
	Input           map[string]json.RawMessage `json:"input,omitempty"`
	Confirm         *PanelConfirmation         `json:"confirm,omitempty"`
	Action          *PanelAction               `json:"action,omitempty"`
	Tabs            []PanelTab                 `json:"tabs,omitempty"`
	Blocks          []PanelBlock               `json:"blocks,omitempty"`
	Collapsed       bool                       `json:"collapsed,omitzero"`
	Tone            string                     `json:"tone,omitempty"`
	Text            string                     `json:"text,omitempty"`
	Hint            string                     `json:"hint,omitempty"`
	Primary         []PanelBlock               `json:"primary,omitempty"`
	Secondary       []PanelBlock               `json:"secondary,omitempty"`
	Metrics         []PanelMetric              `json:"metrics,omitempty"`
	Segments        []PanelSegment             `json:"segments,omitempty"`
	Total           float64                    `json:"total,omitzero"`
	Label           string                     `json:"label,omitempty"`
	Groups          []PanelRowGroup            `json:"groups,omitempty"`
	Roster          bool                       `json:"roster,omitzero"`
	Window          *PanelWindow               `json:"window,omitempty"`
	Items           []PanelItem                `json:"items,omitempty"`
	UnreadFrom      *int64                     `json:"unread_from,omitempty"`
	Filters         []PanelFilter              `json:"filters,omitempty"`
	Search          bool                       `json:"search,omitzero"`
	Rail            bool                       `json:"rail,omitzero"`
	Lanes           []PanelNode                `json:"lanes,omitempty"`
	Spans           []PanelSpan                `json:"spans,omitempty"`
	Marks           []PanelMark                `json:"marks,omitempty"`
	Range           *PanelRange                `json:"range,omitempty"`
	Replay          bool                       `json:"replay,omitzero"`
	Playhead        *int64                     `json:"playhead,omitempty"`
	Nodes           []PanelNode                `json:"nodes,omitempty"`
	Edges           []PanelEdge                `json:"edges,omitempty"`
	TableLabel      string                     `json:"table_label,omitempty"`
	Series          []PanelMediaSeries         `json:"series,omitempty"`
	Before          *PanelMedia                `json:"before,omitempty"`
	After           *PanelMedia                `json:"after,omitempty"`
	Fields          []PanelField               `json:"fields,omitempty"`
	Submit          *PanelSubmit               `json:"submit,omitempty"`
	Placeholder     string                     `json:"placeholder,omitempty"`
	Mentions        []string                   `json:"mentions,omitempty"`
	Sessions        []string                   `json:"sessions,omitempty"`
	Attention       *PanelAttention            `json:"attention,omitempty"`
	Stages          []PanelStage               `json:"stages,omitempty"`
	Loops           []PanelLoop                `json:"loops,omitempty"`
	Summary         string                     `json:"summary,omitempty"`
	CriticalOnly    bool                       `json:"critical_only,omitzero"`
	Unit            string                     `json:"unit,omitempty"`
	Limit           *float64                   `json:"limit,omitempty"`
	Complete        *bool                      `json:"complete,omitempty"`
	MissingSources  []string                   `json:"missing_sources,omitempty"`
	Live            bool                       `json:"live,omitzero"`
	FormattedTotal  string                     `json:"formatted_total,omitempty"`
	FormattedLimit  string                     `json:"formatted_limit,omitempty"`
	TableFallback   bool                       `json:"table_fallback,omitzero"`
	Entries         []PanelLogEntry            `json:"entries,omitempty"`
	Arcs            []PanelLaneArc             `json:"arcs,omitempty"`
	Milestones      []PanelMilestone           `json:"milestones,omitempty"`
	Branch          string                     `json:"branch,omitempty"`
	Head            string                     `json:"head,omitempty"`
	Commits         []PanelCommit              `json:"commits,omitempty"`
	Columns         []PanelNode                `json:"columns,omitempty"`
	Files           []PanelFileEdits           `json:"files,omitempty"`
	Actors          []PanelActor               `json:"actors,omitempty"`
	Findings        []PanelFinding             `json:"findings,omitempty"`
	TotalDurationMS *int64                     `json:"total_duration_ms,omitempty"`
	From            *PanelStop                 `json:"from,omitempty"`
	To              *PanelStop                 `json:"to,omitempty"`
	Progress        *float64                   `json:"progress,omitempty"`
	Status          string                     `json:"status,omitempty"`
	Badge           string                     `json:"badge,omitempty"`
	Meta            string                     `json:"meta,omitempty"`
	Link            *PanelLink                 `json:"link,omitempty"`
	// Role names the purpose of the block in the presentation. A host ignores a role that it does not know.
	Role string `json:"role,omitempty"`
	// Outcome, Proof, Links, StartedAt and EndedAt describe the run on a header block.
	Outcome   string      `json:"outcome,omitempty"`
	Proof     string      `json:"proof,omitempty"`
	Links     []PanelLink `json:"links,omitempty"`
	StartedAt string      `json:"started_at,omitempty"`
	EndedAt   string      `json:"ended_at,omitempty"`
	Truncated bool        `json:"truncated,omitzero"`
	Part      string      `json:"part,omitempty"`
	Next      string      `json:"next,omitempty"`
}

// PanelAttention is filled by the daemon on headless reads.
type PanelAttention struct {
	Pending             []PanelAttentionItem `json:"pending,omitempty"`
	UnavailableSessions int                  `json:"unavailable_sessions,omitzero"`
}

type PanelAttentionItem struct {
	SessionID     string   `json:"session_id"`
	InteractionID string   `json:"interaction_id"`
	Kind          string   `json:"kind"`
	Text          string   `json:"text,omitempty"`
	Choices       []string `json:"choices,omitempty"`
}

type PanelTab struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Badge  *int         `json:"badge,omitempty"`
	Blocks []PanelBlock `json:"blocks"`
	// Deferred tells the host to show a loading state until the operator selects the tab.
	Deferred bool `json:"deferred,omitzero"`
	Unread   bool `json:"unread,omitzero"`
}

type PanelState struct {
	Word string `json:"word"`
	Tone string `json:"tone"`
	Code string `json:"code,omitempty"`
}

type PanelMetric struct {
	Label string          `json:"label"`
	Value json.RawMessage `json:"value"`
	Hint  string          `json:"hint,omitempty"`
	ID    string          `json:"id,omitempty"`
}

type PanelSegment struct {
	Value     float64 `json:"value"`
	Tone      string  `json:"tone"`
	Label     string  `json:"label"`
	ID        string  `json:"id,omitempty"`
	Formatted string  `json:"formatted,omitempty"`
	Secondary string  `json:"secondary,omitempty"`
}

type PanelRowGroup struct {
	Title     string     `json:"title"`
	Count     int        `json:"count"`
	Collapsed bool       `json:"collapsed,omitzero"`
	Rows      []PanelRow `json:"rows"`
	ID        string     `json:"id,omitempty"`
	Kind      string     `json:"kind,omitempty"`
}

type PanelRow struct {
	ID             string           `json:"id"`
	Title          string           `json:"title"`
	Subtitle       string           `json:"subtitle,omitempty"`
	Tags           []string         `json:"tags,omitempty"`
	SessionID      string           `json:"session_id,omitempty"`
	SecondaryState string           `json:"secondary_state,omitempty"`
	Children       []PanelRow       `json:"children,omitempty"`
	Actions        []PanelAction    `json:"actions,omitempty"`
	Detail         []PanelBlock     `json:"detail,omitempty"`
	Session        *PanelRowSession `json:"session,omitempty"`
	// Status is one word of the team presentation: needs_you, failed, working, waiting, idle, ready, finished,
	// closed or restarting. A ready member has no turn yet. An idle member began and now stands still.
	// For another word, a host shows SecondaryState as the state.
	Status     string      `json:"status,omitempty"`
	Group      string      `json:"group,omitempty"`
	Since      string      `json:"since,omitempty"`
	Headline   string      `json:"headline,omitempty"`
	Cause      *PanelCause `json:"cause,omitempty"`
	WaitingFor []string    `json:"waiting_for,omitempty"`
	Model      string      `json:"model,omitempty"`
	Tokens     *int64      `json:"tokens,omitempty"`
	Parent     string      `json:"parent,omitempty"`
	Handled    bool        `json:"handled,omitzero"`
	Code       string      `json:"code,omitempty"`
	Part       string      `json:"part,omitempty"`
}

// PanelRowSession is filled by the daemon on headless reads.
type PanelRowSession struct {
	Available    bool   `json:"available"`
	State        string `json:"state,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	WorktreeID   string `json:"worktree_id,omitempty"`
	LastActivity string `json:"last_activity,omitempty"`
}

type PanelWindow struct {
	First      int64 `json:"first"`
	Last       int64 `json:"last"`
	Total      int64 `json:"total"`
	HasEarlier bool  `json:"has_earlier"`
}

type PanelItem struct {
	Key        string         `json:"key,omitempty"`
	Number     *int64         `json:"number,omitempty"`
	Author     string         `json:"author,omitempty"`
	Kind       string         `json:"kind,omitempty"`
	Time       string         `json:"time,omitempty"`
	Spans      []PanelSpan    `json:"spans,omitempty"`
	Media      []PanelMedia   `json:"media,omitempty"`
	ID         string         `json:"id,omitempty"`
	Text       string         `json:"text,omitempty"`
	Since      string         `json:"since,omitempty"`
	Actions    []PanelAction  `json:"actions,omitempty"`
	Label      string         `json:"label,omitempty"`
	Status     string         `json:"status,omitempty"`
	StartMS    *int64         `json:"start_ms,omitempty"`
	DurationMS *int64         `json:"duration_ms,omitempty"`
	Duration   string         `json:"duration,omitempty"`
	Detail     string         `json:"detail,omitempty"`
	RepairNote string         `json:"repair_note,omitempty"`
	Excerpt    string         `json:"excerpt,omitempty"`
	Headline   string         `json:"headline,omitempty"`
	To         []string       `json:"to,omitempty"`
	ReplyTo    int64          `json:"reply_to,omitzero"`
	Receipts   []PanelReceipt `json:"receipts,omitempty"`
	Via        string         `json:"via,omitempty"`
	Count      int            `json:"count,omitzero"`
	First      int64          `json:"first,omitzero"`
	Last       int64          `json:"last,omitzero"`
	Truncated  bool           `json:"truncated,omitzero"`
	Part       string         `json:"part,omitempty"`
}

type PanelFilter struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type PanelNode struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	ShortLabel string     `json:"short_label,omitempty"`
	SessionID  string     `json:"session_id,omitempty"`
	Subtitle   string     `json:"subtitle,omitempty"`
	Group      string     `json:"group,omitempty"`
	Status     string     `json:"status,omitempty"`
	Owner      string     `json:"owner,omitempty"`
	Badge      *int       `json:"badge,omitempty"`
	Critical   bool       `json:"critical,omitzero"`
	Meta       string     `json:"meta,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	Link       *PanelLink `json:"link,omitempty"`
}

type PanelSpan struct {
	Type       string   `json:"type,omitempty"`
	Text       string   `json:"text,omitempty"`
	Name       string   `json:"name,omitempty"`
	Ref        string   `json:"ref,omitempty"`
	ID         string   `json:"id,omitempty"`
	URL        string   `json:"url,omitempty"`
	Lane       string   `json:"lane,omitempty"`
	From       int64    `json:"from,omitzero"`
	To         int64    `json:"to,omitzero"`
	Tone       string   `json:"tone,omitempty"`
	Label      string   `json:"label,omitempty"`
	ShortLabel string   `json:"short_label,omitempty"`
	Status     string   `json:"status,omitempty"`
	DurationMS *int64   `json:"duration_ms,omitempty"`
	Deps       []string `json:"deps,omitempty"`
	Owner      string   `json:"owner,omitempty"`
	Detail     string   `json:"detail,omitempty"`
	Rounds     *int     `json:"rounds,omitempty"`
	Model      string   `json:"model,omitempty"`
	Tokens     *int64   `json:"tokens,omitempty"`
}

type PanelMark struct {
	Lane  string `json:"lane"`
	At    int64  `json:"at"`
	Ref   string `json:"ref"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
	Tone  string `json:"tone,omitempty"`
	// To lists the lanes of the readers.
	To       []string `json:"to,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Headline string   `json:"headline,omitempty"`
	ReplyTo  int64    `json:"reply_to,omitzero"`
	Part     string   `json:"part,omitempty"`
}

type PanelRange struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type PanelEdge struct {
	From     string  `json:"from"`
	To       string  `json:"to"`
	Weight   float64 `json:"weight"`
	Critical bool    `json:"critical,omitzero"`
	Since    string  `json:"since,omitempty"`
	Ref      string  `json:"ref,omitempty"`
	// Part is the reference of the messages between the two nodes.
	Part string `json:"part,omitempty"`
}

type PanelMediaSeries struct {
	ID    string       `json:"id"`
	Title string       `json:"title"`
	Items []PanelMedia `json:"items"`
	// Originals lists full-size asset IDs in the same order as Items.
	Originals []string `json:"originals,omitempty"`
}

type PanelMedia struct {
	Asset   string `json:"asset"`
	Caption string `json:"caption,omitempty"`
	Meta    string `json:"meta,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Time    string `json:"time,omitempty"`
}

type PanelField struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Label    string          `json:"label"`
	Required bool            `json:"required,omitzero"`
	Options  []string        `json:"options,omitempty"`
	Default  json.RawMessage `json:"default,omitempty"`
}

type PanelSubmit struct {
	Action PanelAction `json:"action"`
	Field  string      `json:"field,omitempty"`
}

type PanelAction struct {
	ID      string                     `json:"id"`
	Label   string                     `json:"label"`
	Tool    string                     `json:"tool"`
	Input   map[string]json.RawMessage `json:"input"`
	Fields  []string                   `json:"fields,omitempty"`
	Confirm *PanelConfirmation         `json:"confirm,omitempty"`
	Tone    string                     `json:"tone,omitempty"`
}

type PanelConfirmation struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	ActionLabel string `json:"action_label"`
}

// PanelSourceResult is the structured result of a session panel source tool.
type PanelSourceResult struct {
	Tree *Panel `json:"tree"`
	More bool   `json:"more"`
}
