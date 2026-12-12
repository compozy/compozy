package session

import (
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type AncestorScope string

const (
	AncestorScopeMatching AncestorScope = "matching"
	AncestorScopeThread   AncestorScope = "thread"
	workspaceFacetName                  = "workspace"
)

func (query *ListQuery) NormalizeFacets() error {
	ancestorScope := AncestorScope(strings.TrimSpace(string(query.AncestorScope)))
	switch ancestorScope {
	case "", AncestorScopeMatching:
		query.AncestorScope = ""
	case AncestorScopeThread:
		query.AncestorScope = ancestorScope
	default:
		return fmt.Errorf("%w: unsupported ancestor_scope %q", ErrListQueryInvalid, ancestorScope)
	}
	if query.Facets == nil {
		return nil
	}
	facets := *query.Facets
	if strings.TrimSpace(query.AgentName) != "" && len(facets.Agents) > 0 {
		return fmt.Errorf("%w: agent and agents cannot be combined", ErrListQueryInvalid)
	}
	for _, facet := range []struct {
		name   string
		values *[]string
		match  *store.SessionFacetMatch
		valid  func(string) bool
	}{
		{"kind", &facets.Kinds, &facets.KindMatch, validSessionKind},
		{"agents", &facets.Agents, &facets.AgentsMatch, nil},
		{sessionModelConfigKey, &facets.Models, &facets.ModelMatch, validSessionModelSelector},
		{workspaceFacetName, &query.WorkspaceIDs, &facets.WorkspaceMatch, nil},
	} {
		if err := normalizeSessionFacetMatch(facet.name, *facet.values, facet.match); err != nil {
			return err
		}
		if facet.name == workspaceFacetName || len(*facet.values) == 0 {
			continue
		}
		values := slices.Clone(*facet.values)
		for index, value := range values {
			value = strings.TrimSpace(value)
			if value == "" || (facet.valid != nil && !facet.valid(value)) {
				return fmt.Errorf("%w: invalid %s value %q", ErrListQueryInvalid, facet.name, value)
			}
			values[index] = value
		}
		slices.Sort(values)
		*facet.values = slices.Compact(values)
	}
	query.Facets = nil
	if facets.WorkspaceMatch == store.SessionFacetIsNot {
		scope, err := NormalizeWorkspaceIDs(facets.WorkspaceScopeIDs, query.AllWorkspaces)
		if err != nil {
			return err
		}
		facets.WorkspaceScopeIDs = scope
	}
	if len(facets.Kinds)+len(facets.Agents)+len(facets.Models) > 0 || facets.WorkspaceMatch != "" {
		query.Facets = &facets
	}
	return nil
}

func normalizeSessionFacetMatch(name string, values []string, target *store.SessionFacetMatch) error {
	match := store.SessionFacetMatch(strings.TrimSpace(string(*target)))
	switch match {
	case "", store.SessionFacetIs:
		*target = ""
	case store.SessionFacetIsNot:
		if len(values) > 0 {
			*target = match
			return nil
		}
	default:
		return fmt.Errorf("%w: unsupported %s_match %q", ErrListQueryInvalid, name, match)
	}
	if name == workspaceFacetName && match != "" && len(values) == 0 {
		return fmt.Errorf("%w: workspace_match requires workspace_ids", ErrListQueryInvalid)
	}
	*target = ""
	return nil
}

func validSessionKind(value string) bool {
	switch value {
	case store.SessionKindRoot, store.SessionKindChild, store.SessionKindSubagent, store.SessionKindAlwaysOn:
		return true
	default:
		return false
	}
}

func validSessionModelSelector(value string) bool {
	provider, model, found := strings.Cut(value, "/")
	return found && provider != "" && !strings.Contains(provider, "*") &&
		model != "" && !strings.HasPrefix(model, "/") && (model == "*" || !strings.Contains(model, "*"))
}

// CatalogWorkspaceIDs returns the positive workspace scope for related catalog reads.
func (query *ListQuery) CatalogWorkspaceIDs() []string {
	if query.Facets != nil && query.Facets.WorkspaceMatch == store.SessionFacetIsNot {
		return query.Facets.WorkspaceScopeIDs
	}
	return query.WorkspaceIDs
}

func (query *ListQuery) MatchesWorkspaceFacet(id string) bool {
	if query.Facets != nil && query.Facets.WorkspaceMatch == store.SessionFacetIsNot {
		return sessionMatchesWorkspaceIDs(id, query.Facets.WorkspaceScopeIDs) &&
			!sessionMatchesWorkspaceIDs(id, query.WorkspaceIDs)
	}
	return sessionMatchesWorkspaceIDs(id, query.WorkspaceIDs)
}

// MatchesAgentFacet applies either the legacy agent selector or the repeatable agent facet.
func (query *ListQuery) MatchesAgentFacet(name string) bool {
	if query.AgentName != "" && strings.TrimSpace(name) != query.AgentName {
		return false
	}
	facets := query.Facets
	return facets == nil || sessionFacetMatches(facets.Agents, facets.AgentsMatch, name)
}

func (query *ListQuery) matchesSessionFacets(info *Info) bool {
	facets := query.Facets
	if facets == nil {
		return true
	}
	return query.matchesSessionKindFacet(info) &&
		sessionModelFacetMatches(facets, info.Provider, info.Model)
}

func (query *ListQuery) matchesSessionKindFacet(info *Info) bool {
	facets := query.Facets
	return facets == nil || len(facets.Kinds) == 0 ||
		sessionFacetMatches(facets.Kinds, facets.KindMatch, query.sessionKind(info))
}

func (query *ListQuery) sessionKind(info *Info) string {
	if info.Lineage != nil && info.Lineage.SpawnRole == store.SubagentSpawnRole {
		return store.SessionKindSubagent
	}
	if owner, main := query.catalogMains[info.ID]; main &&
		owner.ProfileID == info.ProfileID && owner.WorkspaceID == info.WorkspaceID {
		return store.SessionKindAlwaysOn
	}
	if store.HierarchyParentSessionID(info.Lineage) != "" {
		return store.SessionKindChild
	}
	return store.SessionKindRoot
}

func sessionFacetMatches(values []string, mode store.SessionFacetMatch, value string) bool {
	return len(values) == 0 || slices.Contains(values, value) != (mode == store.SessionFacetIsNot)
}

func sessionModelFacetMatches(facets *store.SessionListFacets, provider, model string) bool {
	if len(facets.Models) == 0 {
		return true
	}
	matches := slices.Contains(facets.Models, provider+"/"+model) || slices.Contains(facets.Models, provider+"/*")
	return matches != (facets.ModelMatch == store.SessionFacetIsNot)
}
