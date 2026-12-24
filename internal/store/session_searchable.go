package store

import (
	"context"
	"time"
)

// SearchableSession is one stored session inside a search scope.
type SearchableSession struct {
	ID         string
	Title      string
	AgentName  string
	ActivityAt time.Time
	// WorkspaceID is empty for work outside a project.
	WorkspaceID string
	Archived    bool
	Later       bool
	// Permitted is false for a session that only the facets or the labels leave out. It can still be
	// the top-level session of another one.
	Permitted bool
	// TitleMatch is true when the catalog search finds every word.
	TitleMatch bool
}

// SessionThreadEdge names the session that another one came from.
type SessionThreadEdge struct {
	ParentID string
	Kind     LineageKind
}

// SearchableSessions is the complete population of one search scope, without a limit.
type SearchableSessions struct {
	Sessions []SearchableSession
	// Edges and Successors have only identifiers, also of sessions outside the scope.
	Edges      map[string]SessionThreadEdge
	Successors map[string]string
	// OverlayMains identifies live candidates that are current always-on mains.
	OverlayMains map[string]SessionCatalogMainOwner
	// LabelMembers has the stored and live sessions that the labels select. It is nil without labels.
	LabelMembers map[string]struct{}
	// ProjectNames has every registered project by workspace ID, also projects outside the scope.
	ProjectNames map[string]string
}

// SearchableSessionReader reads every session of a scope for the text search.
type SearchableSessionReader interface {
	SearchableSessions(ctx context.Context, query SessionCatalogPageQuery) (SearchableSessions, error)
}

// SearchShelf keeps the scope and the shelves of a catalog query, and drops what selects single
// sessions inside them.
func (q SessionCatalogPageQuery) SearchShelf() SessionCatalogPageQuery {
	shelf := SessionCatalogPageQuery{
		ReadScope: q.ReadScope, WorkspaceID: q.WorkspaceID, WorkspaceIDs: q.WorkspaceIDs,
		Archive: q.Archive, Later: q.Later, Sort: q.Sort, Limit: q.Limit,
		ExcludeIDs: q.ExcludeIDs, ExcludeSpawnRoles: q.ExcludeSpawnRoles, ExcludeVerdictOnly: q.ExcludeVerdictOnly,
	}
	shelf.Facets = q.Facets.WorkspaceOnly()
	return shelf
}

// WorkspaceOnly keeps the project selection of the facets.
func (facets *SessionListFacets) WorkspaceOnly() *SessionListFacets {
	if facets == nil || facets.WorkspaceMatch == "" {
		return nil
	}
	return &SessionListFacets{WorkspaceMatch: facets.WorkspaceMatch, WorkspaceScopeIDs: facets.WorkspaceScopeIDs}
}
