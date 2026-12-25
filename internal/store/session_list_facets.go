package store

import "slices"

type SessionFacetMatch string

const (
	SessionFacetIs    SessionFacetMatch = "is"
	SessionFacetIsNot SessionFacetMatch = "is_not"
)

const (
	SessionKindRoot     = "root"
	SessionKindChild    = "child"
	SessionKindSubagent = "subagent"
	SessionKindAlwaysOn = "always_on"
)

type SessionListFacets struct {
	Kinds          []string          `json:"kind,omitempty"`
	KindMatch      SessionFacetMatch `json:"kind_match,omitempty"`
	Agents         []string          `json:"agents,omitempty"`
	AgentsMatch    SessionFacetMatch `json:"agents_match,omitempty"`
	Models         []string          `json:"model,omitempty"`
	ModelMatch     SessionFacetMatch `json:"model_match,omitempty"`
	WorkspaceMatch SessionFacetMatch `json:"workspace_match,omitempty"`
	// WorkspaceScopeIDs bounds the population before negating a project selection.
	WorkspaceScopeIDs []string `json:"workspace_scope_ids,omitempty"`
	// InstanceThreads removes (exclude) or keeps only (only) the sessions of the
	// threads seeded by InstanceThreadMainIDs; empty includes them. The session
	// layer sets both on the durable query only, so cursors never carry them.
	// They live here because SessionCatalogPageQuery is passed by value and sits
	// at the hugeParam size limit.
	InstanceThreads       SessionInstanceThreads `json:"-"`
	InstanceThreadMainIDs []string               `json:"-"`
}

func (facets *SessionListFacets) MatchesKind(kind string) bool {
	return facets == nil || len(facets.Kinds) == 0 ||
		slices.Contains(facets.Kinds, kind) != (facets.KindMatch == SessionFacetIsNot)
}
