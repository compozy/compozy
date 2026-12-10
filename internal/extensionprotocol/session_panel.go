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
}

// PanelFocus moves the host to a numbered feed entry in a root tab.
type PanelFocus struct {
	Tab string `json:"tab"`
	Ref int64  `json:"ref"`
}

type PanelBlock struct {
	Type        string                     `json:"type,omitempty"`
	ID          string                     `json:"id,omitempty"`
	Fallback    *PanelBlock                `json:"fallback,omitempty"`
	Title       string                     `json:"title,omitempty"`
	Subtitle    string                     `json:"subtitle,omitempty"`
	State       *PanelState                `json:"state,omitempty"`
	Actions     []PanelAction              `json:"actions,omitempty"`
	Menu        []PanelAction              `json:"menu,omitempty"`
	Tool        string                     `json:"tool,omitempty"`
	Input       map[string]json.RawMessage `json:"input,omitempty"`
	Confirm     *PanelConfirmation         `json:"confirm,omitempty"`
	Action      *PanelAction               `json:"action,omitempty"`
	Tabs        []PanelTab                 `json:"tabs,omitempty"`
	Blocks      []PanelBlock               `json:"blocks,omitempty"`
	Collapsed   bool                       `json:"collapsed,omitzero"`
	Tone        string                     `json:"tone,omitempty"`
	Text        string                     `json:"text,omitempty"`
	Hint        string                     `json:"hint,omitempty"`
	Primary     []PanelBlock               `json:"primary,omitempty"`
	Secondary   []PanelBlock               `json:"secondary,omitempty"`
	Metrics     []PanelMetric              `json:"metrics,omitempty"`
	Segments    []PanelSegment             `json:"segments,omitempty"`
	Total       float64                    `json:"total,omitzero"`
	Label       string                     `json:"label,omitempty"`
	Groups      []PanelRowGroup            `json:"groups,omitempty"`
	Roster      bool                       `json:"roster,omitzero"`
	Window      *PanelWindow               `json:"window,omitempty"`
	Items       []PanelItem                `json:"items,omitempty"`
	UnreadFrom  *int64                     `json:"unread_from,omitempty"`
	Filters     []PanelFilter              `json:"filters,omitempty"`
	Search      bool                       `json:"search,omitzero"`
	Rail        bool                       `json:"rail,omitzero"`
	Lanes       []PanelNode                `json:"lanes,omitempty"`
	Spans       []PanelSpan                `json:"spans,omitempty"`
	Marks       []PanelMark                `json:"marks,omitempty"`
	Range       *PanelRange                `json:"range,omitempty"`
	Replay      bool                       `json:"replay,omitzero"`
	Playhead    *int64                     `json:"playhead,omitempty"`
	Nodes       []PanelNode                `json:"nodes,omitempty"`
	Edges       []PanelEdge                `json:"edges,omitempty"`
	TableLabel  string                     `json:"table_label,omitempty"`
	Series      []PanelMediaSeries         `json:"series,omitempty"`
	Before      *PanelMedia                `json:"before,omitempty"`
	After       *PanelMedia                `json:"after,omitempty"`
	Fields      []PanelField               `json:"fields,omitempty"`
	Submit      *PanelSubmit               `json:"submit,omitempty"`
	Placeholder string                     `json:"placeholder,omitempty"`
	Mentions    []string                   `json:"mentions,omitempty"`
	Sessions    []string                   `json:"sessions,omitempty"`
	Attention   *PanelAttention            `json:"attention,omitempty"`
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
}

type PanelState struct {
	Word string `json:"word"`
	Tone string `json:"tone"`
}

type PanelMetric struct {
	Label string          `json:"label"`
	Value json.RawMessage `json:"value"`
	Hint  string          `json:"hint,omitempty"`
}

type PanelSegment struct {
	Value float64 `json:"value"`
	Tone  string  `json:"tone"`
	Label string  `json:"label"`
}

type PanelRowGroup struct {
	Title     string     `json:"title"`
	Count     int        `json:"count"`
	Collapsed bool       `json:"collapsed,omitzero"`
	Rows      []PanelRow `json:"rows"`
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
	Key     string        `json:"key,omitempty"`
	Number  *int64        `json:"number,omitempty"`
	Author  string        `json:"author,omitempty"`
	Kind    string        `json:"kind,omitempty"`
	Time    string        `json:"time,omitempty"`
	Spans   []PanelSpan   `json:"spans,omitempty"`
	Media   []PanelMedia  `json:"media,omitempty"`
	ID      string        `json:"id,omitempty"`
	Text    string        `json:"text,omitempty"`
	Since   string        `json:"since,omitempty"`
	Actions []PanelAction `json:"actions,omitempty"`
}

type PanelFilter struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type PanelNode struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	SessionID string `json:"session_id,omitempty"`
}

type PanelSpan struct {
	Type string `json:"type,omitempty"`
	Text string `json:"text,omitempty"`
	Name string `json:"name,omitempty"`
	Ref  string `json:"ref,omitempty"`
	ID   string `json:"id,omitempty"`
	URL  string `json:"url,omitempty"`
	Lane string `json:"lane,omitempty"`
	From int64  `json:"from,omitzero"`
	To   int64  `json:"to,omitzero"`
	Tone string `json:"tone,omitempty"`
}

type PanelMark struct {
	Lane string `json:"lane"`
	At   int64  `json:"at"`
	Ref  string `json:"ref"`
}

type PanelRange struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type PanelEdge struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Weight float64 `json:"weight"`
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
