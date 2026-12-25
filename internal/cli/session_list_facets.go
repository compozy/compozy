package cli

import (
	"net/url"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

type sessionListFacetFlags struct {
	kinds, agents, models, workspaceIDs                []string
	kindMatch, agentsMatch, modelMatch, workspaceMatch string
	includeAncestors                                   bool
	ancestorScope                                      string
}

func (f *sessionListFacetFlags) registerFacets(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringArrayVar(
		&f.kinds,
		cliKindKey,
		nil,
		"Filter by session kind (root|child|subagent|always_on), repeatable",
	)
	flags.StringVar(&f.kindMatch, "kind-match", "", "Session kind match mode (is|is_not)")
	flags.StringArrayVar(&f.agents, cliAgentsKey, nil, "Filter by exact agent definition name, repeatable")
	flags.StringVar(&f.agentsMatch, "agents-match", "", "Agent match mode (is|is_not)")
	flags.StringArrayVar(&f.models, agentModelKey, nil, "Filter by provider/model or provider/*, repeatable")
	flags.StringVar(&f.modelMatch, "model-match", "", "Model match mode (is|is_not)")
	flags.StringArrayVar(
		&f.workspaceIDs,
		"workspace-ids",
		nil,
		"Filter by project ID or @user with --all-workspaces, repeatable",
	)
	flags.StringVar(
		&f.workspaceMatch,
		"workspace-match",
		"",
		"Project match mode (is|is_not); requires --all-workspaces and --workspace-ids",
	)
	flags.BoolVar(&f.includeAncestors, "include-ancestors", false, "Include thread ancestors outside the page")
	flags.StringVar(
		&f.ancestorScope,
		"ancestor-scope",
		"",
		"Ancestor visibility with --include-ancestors (matching|thread)",
	)
}

func (f *sessionListFlags) validateFacets(cmd *cobra.Command) error {
	switch {
	case cmd.Flags().Changed("agent") && cmd.Flags().Changed(cliAgentsKey):
		return cliErrorf("cli: --agent and --agents are mutually exclusive")
	case cmd.Flags().Changed("workspace-match") && len(trimNonEmptyStrings(f.workspaceIDs)) == 0:
		return cliErrorf("cli: --workspace-match requires --workspace-ids")
	case len(trimNonEmptyStrings(f.workspaceIDs)) != 0 && !f.allWorkspaces:
		return cliErrorf("cli: --workspace-ids requires --all-workspaces")
	default:
		return nil
	}
}

func (f *sessionListFacetFlags) hasFacetFlags() bool {
	return len(f.kinds)+len(f.agents)+len(f.models)+len(f.workspaceIDs) != 0 ||
		f.kindMatch != "" || f.agentsMatch != "" || f.modelMatch != "" || f.workspaceMatch != "" ||
		f.includeAncestors || f.ancestorScope != ""
}

func (f *sessionListFacetFlags) listFacets() *store.SessionListFacets {
	if !f.hasFacetFlags() {
		return nil
	}
	return &store.SessionListFacets{
		Kinds: trimNonEmptyStrings(f.kinds), KindMatch: store.SessionFacetMatch(f.kindMatch),
		Agents: trimNonEmptyStrings(f.agents), AgentsMatch: store.SessionFacetMatch(f.agentsMatch),
		Models: trimNonEmptyStrings(f.models), ModelMatch: store.SessionFacetMatch(f.modelMatch),
		WorkspaceMatch: store.SessionFacetMatch(f.workspaceMatch),
	}
}

func appendSessionListFacetValues(values url.Values, query *SessionListQuery) {
	for _, id := range query.WorkspaceIDs {
		values.Add("workspace_ids", id)
	}
	if query.IncludeAncestors {
		values.Set("include_ancestors", "true")
	}
	setTrimmedValue(values, "ancestor_scope", query.AncestorScope)
	if facets := query.Facets; facets != nil {
		for _, facet := range []struct {
			name   string
			values []string
			match  store.SessionFacetMatch
		}{
			{cliKindKey, facets.Kinds, facets.KindMatch},
			{cliAgentsKey, facets.Agents, facets.AgentsMatch},
			{agentModelKey, facets.Models, facets.ModelMatch},
		} {
			for _, value := range facet.values {
				values.Add(facet.name, value)
			}
			matchName := facet.name + "_match"
			setTrimmedValue(values, matchName, string(facet.match))
		}
		setTrimmedValue(values, "workspace_match", string(facets.WorkspaceMatch))
	}
}

func sessionListAncestorBundle(page SessionListPage, headers []string, row func(SessionRecord) []string) outputBundle {
	if len(page.Ancestors) == 0 {
		empty := func() (string, error) { return "", nil }
		return outputBundle{human: empty, toon: empty}
	}
	bundle := listBundle(
		nil,
		page.Ancestors,
		"Ancestors",
		headers,
		"ancestors",
		sessionListToonFields(),
		row,
		sessionListToonRow,
	)
	toon := bundle.toon
	bundle.toon = func() (string, error) {
		content, err := toon()
		return "\n" + content, err
	}
	return bundle
}

// sessionListTerminalHeaders names the columns that tell a person which session needs an action.
// Health and labels have a value only when the caller asks for them. --wide shows all columns.
func sessionListTerminalHeaders(allProjects bool) []string {
	place := sessionWorkspaceValue
	if allProjects {
		place = cliProjectHeader
	}
	return []string{
		"ID", sessionNameValue, sessionAgentValue, sessionStateValue, sessionBadgeValue, place,
		"Health State", extensionHealthValue, sessionUpdatedValue, "Labels",
	}
}

func writeSessionListAncestors(cmd *cobra.Command, rows []SessionRecord) error {
	for index := range rows {
		if err := writeJSONLine(cmd, struct {
			Type    string         `json:"type"`
			Session *SessionRecord `json:"session"`
		}{Type: "ancestor", Session: &rows[index]}); err != nil {
			return err
		}
	}
	return nil
}

func decorateSessionListBundle(bundle outputBundle, page SessionListPage, ancestors outputBundle) outputBundle {
	bundle.jsonl = func(cmd *cobra.Command) error {
		if err := writeProfileResolutionFrame(cmd); err != nil {
			return err
		}
		for index := range page.Sessions {
			if err := writeJSONLine(cmd, &page.Sessions[index]); err != nil {
				return err
			}
		}
		if err := writeSessionListAncestors(cmd, page.Ancestors); err != nil {
			return err
		}
		return writeJSONLine(cmd, struct {
			Type string                            `json:"type"`
			Page contract.CountedCursorPagePayload `json:"page"`
		}{Type: listPageRecordType, Page: page.Page})
	}
	baseHuman := bundle.human
	bundle.human = func() (string, error) {
		if ancestors.layout != nil {
			*ancestors.layout = *bundle.layout
		}
		table, err := baseHuman()
		if err != nil {
			return "", err
		}
		contextRows, err := ancestors.human()
		if err != nil {
			return "", err
		}
		return renderHumanBlocks(table, contextRows, sessionPageHuman(page.Page)), nil
	}
	baseToon := bundle.toon
	bundle.toon = func() (string, error) {
		itemsToon, err := baseToon()
		if err != nil {
			return "", err
		}
		pageToon := renderToonObject(
			listPageRecordType,
			[]string{
				listReturnedField,
				listTotalField,
				listLimitField,
				listHasMoreField,
				listNextCursorField,
			},
			[]string{
				strconv.Itoa(len(page.Sessions)), strconv.Itoa(page.Page.Total), strconv.Itoa(page.Page.Limit),
				strconv.FormatBool(page.Page.HasMore), page.Page.NextCursor,
			},
		)
		contextRows, err := ancestors.toon()
		if err != nil {
			return "", err
		}
		return itemsToon + contextRows + "\n" + pageToon, nil
	}
	return bundle
}
