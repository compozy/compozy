package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// SessionCatalogAttentionRank is the stable attention-class component of a catalog cursor.
type SessionCatalogAttentionRank int

const (
	SessionCatalogAttentionRankNeedsYou SessionCatalogAttentionRank = iota
	SessionCatalogAttentionRankFinished
	SessionCatalogAttentionRankNone
)

// SessionManualRootRank is the manual-sort folder rank of sessions outside
// any folder; it orders the workspace root after every folder.
const SessionManualRootRank = 1_000_000_000

// SessionManualUnplacedPosition is the manual-sort position of a session
// without a placement; unplaced sessions lead their container.
const SessionManualUnplacedPosition = -1

// SessionCatalogPosition is the stable keyset anchor used by bounded catalog reads.
type SessionCatalogPosition struct {
	LabelPrefix    string               `json:"label_prefix,omitempty"`
	LabelDisplaced []string             `json:"label_displaced,omitempty"`
	LabelTuple     string               `json:"label_tuple,omitempty"`
	LabelAnchor    string               `json:"label_anchor,omitempty"`
	LabelVersion   string               `json:"label_version,omitempty"`
	LabelKey       *SessionLabelSortKey `json:"label_key,omitempty"`
	Name           *string              `json:"name,omitzero"`
	NavigatorBand  *int                 `json:"navigator_band,omitzero"`
	// ManualFolderRank and ManualPosition anchor the manual sort; see
	// SessionManualRootRank for sessions outside any folder.
	ManualFolderRank *int `json:"manual_folder_rank,omitzero"`
	ManualPosition   *int `json:"manual_position,omitzero"`
	// PinPosition and PinRootID anchor the pinned sort at a pin: rows a pin carries share its
	// anchor, so the cursor never lands inside a subtree.
	PinPosition   *int                        `json:"pin_position,omitzero"`
	PinRootID     string                      `json:"pin_root_id,omitzero"`
	AttentionRank SessionCatalogAttentionRank `json:"attention_rank"`
	PrimaryAt     time.Time                   `json:"primary_at"`
	SecondaryAt   time.Time                   `json:"secondary_at"`
	CreatedAt     time.Time                   `json:"created_at"`
	ID            string                      `json:"id"`
}

// Validate ensures the keyset anchor is complete.
func (p SessionCatalogPosition) Validate() error {
	if p.NavigatorBand != nil && (*p.NavigatorBand < 0 || *p.NavigatorBand > 3) {
		return fmt.Errorf("store: session catalog navigator band is invalid")
	}
	if p.AttentionRank < SessionCatalogAttentionRankNeedsYou ||
		p.AttentionRank > SessionCatalogAttentionRankNone {
		return fmt.Errorf("store: session catalog attention rank is invalid: %d", p.AttentionRank)
	}
	if p.PrimaryAt.IsZero() || p.SecondaryAt.IsZero() || p.CreatedAt.IsZero() || strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("store: session catalog position is incomplete")
	}
	return nil
}

// SessionCatalogOverlay contains the live rows that replace durable matches for one read.
type SessionCatalogOverlay struct {
	// Only the attention summary needs a separate projection for work outside subagents.
	WorkingSignals SessionInstanceSignals
	// FacetIDs removes durable copies of live sessions while retaining their pending approvals.
	FacetIDs    []string
	LabelLive   []LabelLiveRow
	LabelHidden []string
}

// SessionCatalogPageQuery describes one bounded durable-catalog read through one
// explicit profile or the AllProfiles aggregate. Cursor decoding and
// active-session overlay belong to the session manager.
type SessionCatalogPageQuery struct {
	InstanceSignals    SessionInstanceSignals
	Labels             *LabelQuery
	Overlay            *SessionCatalogOverlay
	AnnotationFilter   *SessionAnnotationFilter
	Facets             *SessionListFacets
	DefaultBranches    map[string][]string
	RepositoryKeys     map[string]string
	Columns            []string
	HideChildren       bool
	ExcludeVerdictOnly bool
	// ExcludeFinishedAutomation hides settled automation-run session families.
	ExcludeFinishedAutomation bool
	// ExcludeAutomation hides every automation job or trigger run family the
	// operator has not prompted, whatever its state.
	ExcludeAutomation bool
	SkipTotal         bool
	// SearchTitleAgent selects the visible-title and agent search instead of the default fields.
	SearchTitleAgent bool
	AttentionOnly    bool
	Resumable        bool
	Subagents        string
	ReadScope        ReadScope
	WorkspaceIDs     []string
	WorkspaceID      string
	WorktreeID       string
	Folder           string
	State            string
	SessionType      string
	AgentName        string
	ParentSessionID  string
	RootSessionID    string
	// ExcludeRootSessionID leaves out that session and every session rooted at it.
	ExcludeRootSessionID string
	LineageKind          LineageKind
	Search               string
	Badges               []string
	Archive              SessionArchiveFilter
	Later                SessionLaterFilter
	Pinned               SessionPinnedFilter
	Sort                 string
	Limit                int
	After                *SessionCatalogPosition
	ExcludeIDs           []string
	ExcludeSessionTypes  []string
	ExcludeSpawnRoles    []string
}

// SessionInstanceThreads selects how a catalog read treats always-on instance threads.
type SessionInstanceThreads string

const (
	SessionInstanceThreadsInclude SessionInstanceThreads = ""
	SessionInstanceThreadsExclude SessionInstanceThreads = "exclude"
	SessionInstanceThreadsOnly    SessionInstanceThreads = "only"
)

// Valid reports whether the selector is a supported catalog read mode.
func (t SessionInstanceThreads) Valid() bool {
	switch t {
	case SessionInstanceThreadsInclude, SessionInstanceThreadsExclude, SessionInstanceThreadsOnly:
		return true
	default:
		return false
	}
}

// Validate ensures the durable query is bounded and its anchor is usable.
func (q SessionCatalogPageQuery) Validate() error {
	for _, column := range q.Columns {
		switch column {
		case SessionBoardNeedsYou, SessionBoardWorking, SessionBoardWaiting, SessionBoardInReview, SessionBoardDone:
		default:
			return fmt.Errorf("store: unsupported board column %q", column)
		}
	}
	switch q.Subagents {
	case "", SubagentsInclude, SubagentsExclude, SubagentsOnly:
	default:
		return fmt.Errorf("store: unsupported subagents filter %q", q.Subagents)
	}
	if err := q.ReadScope.Validate(); err != nil {
		return err
	}
	if q.Folder != "" && (q.WorkspaceID == "" || q.ReadScope.AllProfiles) {
		return fmt.Errorf("store: session catalog folder requires one workspace and profile")
	}
	if q.Limit <= 0 {
		return fmt.Errorf("store: session catalog page limit must be positive")
	}
	if err := q.Archive.Validate(); err != nil {
		return err
	}
	if err := q.Later.Validate(); err != nil {
		return err
	}
	if err := q.Pinned.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(q.Sort) == "pinned" && q.Pinned != SessionPinnedOnly {
		return fmt.Errorf("store: session catalog pinned sort requires the pinned=only filter")
	}
	if !q.LineageKind.Valid() {
		return fmt.Errorf("store: unsupported session lineage kind filter %q", q.LineageKind)
	}
	if q.Facets != nil && !q.Facets.InstanceThreads.Valid() {
		return fmt.Errorf("store: unsupported instance threads filter %q", q.Facets.InstanceThreads)
	}
	return q.validateCursor()
}

func (q SessionCatalogPageQuery) validateCursor() error {
	// The cursor clause dispatches on the trimmed key, so the guards read the same key.
	if q.After != nil && q.After.LabelVersion != "" && q.Labels.Enabled() {
		return q.After.Validate()
	}
	sort := strings.TrimSpace(q.Sort)
	if q.After != nil && sort == "pinned" &&
		(q.After.PinPosition == nil || strings.TrimSpace(q.After.PinRootID) == "") {
		return fmt.Errorf("store: session catalog pinned cursor key is required")
	}
	if q.After != nil && sort == "name" && q.After.Name == nil {
		return fmt.Errorf("store: name cursor key is required")
	}
	if q.After != nil && sort == "navigator" && q.After.NavigatorBand == nil {
		return fmt.Errorf("store: navigator cursor band is required")
	}
	if q.After != nil && sort == "manual" && (q.After.ManualFolderRank == nil || q.After.ManualPosition == nil) {
		return fmt.Errorf("store: manual cursor keys are required")
	}
	if q.After != nil {
		if err := q.After.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// SessionCatalogPage is one bounded durable-catalog result. Total is counted
// before the keyset anchor and excludes IDs owned by the active overlay.
type SessionCatalogPage struct {
	Labels LabelPage
	// OverlayMains identifies live candidates that are current always-on mains.
	OverlayMains map[string]SessionCatalogMainOwner
	Sessions     []SessionInfo
	Total        int
	// Working counts the rows in Total whose catalog badge is running, the facets' working
	// notion. It is counted with Total, so a pinned-sort read or SkipTotal leaves it zero.
	Working int
	// NeedsYou counts the rows in Total whose catalog badge needs the operator, the facets'
	// needs-you notion, counted with Total like Working.
	NeedsYou int
	// PinnedRootIDs lists every pin a pinned-sort read counts in Total; it is empty for other sorts.
	PinnedRootIDs []string
	// FolderMemberIDs identifies excluded overlay rows carried by the selected folder,
	// or by any folder for a root request. The overlay applies the same partition.
	FolderMemberIDs map[string]struct{}
}

// ExpireCatalogState changes only a private read projection. The scheduler owns the durable Later transition.
func (s *SessionInfo) ExpireCatalogState(now time.Time) {
	if expiry := s.AttachExpiresAtValue(); expiry != nil && !expiry.After(now) {
		s.SetAttach("", nil)
	}
	if later := s.LaterState(); later != nil && later.ReturnAt != nil && !later.ReturnAt.After(now) {
		s.Attention.Later = nil
	}
}

type SessionCatalogMainOwner struct {
	ProfileID   string
	WorkspaceID string
}

// SessionCatalogPager exposes the bounded catalog read used by public session lists.
type SessionCatalogPager interface {
	PageSessions(ctx context.Context, query SessionCatalogPageQuery) (SessionCatalogPage, error)
}

// SessionCatalogAncestorReader reads scoped parents by exact ID outside the page cursor.
type SessionCatalogAncestorReader interface {
	SessionCatalogAncestors(ctx context.Context, query SessionCatalogPageQuery, ids []string) ([]SessionInfo, error)
}

// SessionInstanceThreadMember is one always-on instance thread member and the
// workspace and profile its thread keeps.
type SessionInstanceThreadMember struct {
	ID          string
	WorkspaceID string
	ProfileID   string
}

// SessionInstanceThreadReader names which live sessions belong to an always-on
// instance thread, so rows overlaid on a page follow the durable InstanceThreads rule.
type SessionInstanceThreadReader interface {
	InstanceThreadMembers(
		ctx context.Context, mainIDs []string, candidateIDs []string,
	) ([]SessionInstanceThreadMember, error)
}

// SessionAutomationRunCandidate is one live hierarchy member the
// ExcludeAutomation rule classifies. InitiatorID and FamilyRootID classify a
// session whose row is not saved yet; an empty FamilyRootID names the session
// itself. Forks and continuations are top-level sessions and never candidates.
type SessionAutomationRunCandidate struct {
	ID           string
	InitiatorID  string
	FamilyRootID string
}

// SessionAutomationRunReader names which live sessions belong to an automation
// job or trigger run family the operator has not prompted, so live rows follow
// the durable ExcludeAutomation rule.
type SessionAutomationRunReader interface {
	AutomationRunSessionIDs(ctx context.Context, candidates []SessionAutomationRunCandidate) ([]string, error)
}

// SessionWorkspaceClause keeps an explicit User selection distinct from an unfiltered catalog.
func SessionWorkspaceClause(value string) Clause {
	if strings.TrimSpace(value) == workspaceaccess.UserSelector {
		return Clause{sql: "workspace_id = ?", arg: "", ok: true, hasArg: true}
	}
	return StringClause("workspace_id", value)
}

const (
	SubagentsInclude = "include"
	SubagentsExclude = "exclude"
	SubagentsOnly    = "only"
)

// MatchesSubagentFilter keeps work from another computer visible because its parent has no local row.
func MatchesSubagentFilter(filter string, lineage *SessionLineage, startedByKind string) bool {
	subagent := lineage != nil && lineage.SpawnRole == SubagentSpawnRole
	switch filter {
	case SubagentsExclude:
		return !subagent || startedByKind == "computer"
	case SubagentsOnly:
		return subagent
	default:
		return true
	}
}
