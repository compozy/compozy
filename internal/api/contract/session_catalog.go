package contract

import (
	"time"

	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/session"
)

const CapabilitySessionRows = "session_rows.v1"

// SessionRowsResponse omits list-specific labels and groups inaccessible IDs with unknown IDs.
type SessionRowsResponse struct {
	Sessions []SessionPayload `json:"sessions"`
	Missing  []string         `json:"missing"`
}

// SessionCatalogResponse wraps one bounded public session catalog page.
type SessionCatalogResponse struct {
	LabelBuckets         []store.SessionLabelBucket `json:"label_buckets,omitempty"`
	LabelCatalogRevision string                     `json:"label_catalog_revision,omitempty"`
	Sessions             []SessionPayload           `json:"sessions"`
	Page                 SessionCatalogPagePayload  `json:"page"`
	// Ancestors provides hierarchy context outside the ranked page when requested.
	Ancestors []SessionPayload `json:"ancestors,omitempty"`
	// InstanceThreads echoes the applied always-on thread mode; a daemon that
	// predates the instance_threads parameter omits it.
	InstanceThreads SessionCatalogInstanceThreads `json:"instance_threads,omitempty"`
}

// SessionCatalogInstanceThreads selects how a catalog read treats always-on
// instance threads: an always-on main session and the sessions nested under it.
type SessionCatalogInstanceThreads string

const (
	SessionCatalogInstanceThreadsInclude SessionCatalogInstanceThreads = "include"
	SessionCatalogInstanceThreadsExclude SessionCatalogInstanceThreads = "exclude"
	SessionCatalogInstanceThreadsOnly    SessionCatalogInstanceThreads = "only"
)

// SessionCatalogInstanceThreadsValues lists the supported instance thread modes.
func SessionCatalogInstanceThreadsValues() []string {
	return []string{
		string(SessionCatalogInstanceThreadsInclude),
		string(SessionCatalogInstanceThreadsExclude),
		string(SessionCatalogInstanceThreadsOnly),
	}
}

// SessionCatalogPagePayload preserves exact totals by default. Clients may opt
// out with skip_total=true to read bounded cursor pages without a catalog count.
type SessionCatalogPagePayload struct {
	Unit       string `json:"unit,omitempty"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
	Total      *int   `json:"total,omitzero"`
	// Working counts the sessions in Total whose badge is running, with the catalog facets'
	// working notion, under the same scope and filters. It is present whenever Total is,
	// except on a pinned-sort read, which counts pins rather than sessions.
	Working *int `json:"working,omitzero"`
	// NeedsYou counts the sessions in Total whose badge needs the operator, with the catalog
	// facets' needs-you notion, under the same scope, filters and presence rule as Working.
	NeedsYou *int `json:"needs_you,omitzero"`
	Limit    int  `json:"limit"`
}

// SessionCatalogEventPayload is a workspace-identified wake signal. Clients must
// reconcile the authoritative catalog snapshot instead of counting events.
type SessionCatalogEventPayload struct {
	Name                     string `json:"name,omitempty"`
	NameChanged              bool   `json:"name_changed,omitzero"`
	ExecutionLocationChanged bool   `json:"execution_location_changed,omitempty"`
	Kind                     string `json:"kind"`
	ProfileID                string `json:"profile_id"`
	ProfileName              string `json:"profile_name"`
	WorkspaceID              string `json:"workspace_id"`
	SessionID                string `json:"session_id"`
	SideSessionID            string `json:"side_session_id,omitempty"`
	// ActivityOnly says that a running turn only used a tool or made progress. A change of the
	// state or of the requests of a session has its own wake, so a client may read the row later.
	ActivityOnly bool `json:"activity_only,omitzero"`
}

// SessionAttentionEventPayload is the post-commit attention edge carried by the catalog stream.
// For a child Browser sign-in, SessionID identifies the parent and SourceSessionID identifies the child.
type SessionAttentionEventPayload struct {
	SessionID       string                 `json:"session_id"`
	SourceSessionID string                 `json:"source_session_id,omitempty"`
	ProfileID       string                 `json:"profile_id"`
	ProfileName     string                 `json:"profile_name"`
	WorkspaceID     string                 `json:"workspace_id"`
	From            session.Badge          `json:"from"`
	To              session.Badge          `json:"to"`
	Class           session.AttentionClass `json:"class"`
	At              time.Time              `json:"at"`
}

// SessionCatalogFacetsPayload counts the entire eligible scope, independently
// of the selected badge and text query used to page visible rows.
type SessionCatalogFacetsPayload struct {
	InstancesNeedingAttention int                       `json:"instances_needing_attention"`
	Board                     SessionBoardCountsPayload `json:"board"`
	All                       int                       `json:"all"`
	NeedsYou                  int                       `json:"needs_you"`
	Working                   int                       `json:"working"`
	Finished                  int                       `json:"finished"`
	Idle                      int                       `json:"idle"`
	TerminalApprovals         int                       `json:"terminal_approvals"`
}

type SessionWorkspaceFacetsPayload struct {
	WorkspaceID string                      `json:"workspace_id"`
	Facets      SessionCatalogFacetsPayload `json:"facets"`
}

type SessionProfileFacetsPayload struct {
	ProfileID string                      `json:"profile_id"`
	Facets    SessionCatalogFacetsPayload `json:"facets"`
}

type SessionCatalogFacetsResponse struct {
	LabelBuckets         []store.SessionLabelBucket      `json:"label_buckets,omitempty"`
	LabelCatalogRevision string                          `json:"label_catalog_revision,omitempty"`
	ByProfile            []SessionProfileFacetsPayload   `json:"by_profile"`
	Facets               SessionCatalogFacetsPayload     `json:"facets"`
	ByWorkspace          []SessionWorkspaceFacetsPayload `json:"by_workspace"`
	// Later counts the scope's sessions parked in Later regardless of the
	// request's `later` filter; omitted when none are parked.
	Later int `json:"later,omitempty"`
	// InstanceThreads echoes the applied always-on thread mode, like the page response.
	InstanceThreads SessionCatalogInstanceThreads `json:"instance_threads,omitempty"`
}
