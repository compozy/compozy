package store

import "context"

// SessionCatalogRelationsQuery scopes page relationship metadata independently of row filters.
type SessionCatalogRelationsQuery struct {
	AnnotatedRootIDs []string
	// ActiveColumns overrides durable board columns. Empty entries exclude live shadows.
	ActiveColumns   map[string]string
	DefaultBranches map[string][]string
	WorkspaceID     string
	WorkspaceIDs    []string
	ReadScope       ReadScope
	SessionIDs      []string
	ParentIDs       []string
	ActiveIDs       []string
	// ContinuedSourceIDs are the sources of the page's continued sessions; each resolves
	// to the parent its continuation chain started under (ContinuedTreeParents).
	ContinuedSourceIDs []string
	RepositoryKeys     map[string]string
}

type SessionCatalogRelations struct {
	Annotated          map[string]SessionBoardCounts
	Children           map[string]SessionBoardCounts
	ParentTitles       map[string]string
	ReplacementParents map[string]string
	// ContinuedTreeParents maps a continued session's source to the hierarchy parent of
	// the first session in its continue chain; a chain that began top-level is absent.
	ContinuedTreeParents map[string]string
}

type SessionCatalogRelationReader interface {
	SessionCatalogRelations(context.Context, SessionCatalogRelationsQuery) (SessionCatalogRelations, error)
}
