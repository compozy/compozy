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
}

func (facets *SessionListFacets) MatchesKind(kind string) bool {
	return facets == nil || len(facets.Kinds) == 0 ||
		slices.Contains(facets.Kinds, kind) != (facets.KindMatch == SessionFacetIsNot)
}
