package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/compozy/compozy/internal/cases"
	"github.com/spf13/cobra"
)

type caseClient interface {
	ListCases(context.Context, url.Values) (cases.Page, error)
	GetCase(context.Context, string, string) (cases.Case, error)
}

func (c *daemonClient) ListCases(ctx context.Context, query url.Values) (cases.Page, error) {
	var page cases.Page
	err := c.doJSON(ctx, http.MethodGet, "/api/cases", query, nil, &page)
	return page, err
}

func (c *daemonClient) GetCase(ctx context.Context, id, selected string) (cases.Case, error) {
	var result cases.Case
	err := c.doJSON(
		ctx,
		http.MethodGet,
		cliCasesPath+url.PathEscape(id),
		url.Values{cliAttemptIDKey: {selected}},
		nil,
		&result,
	)
	return result, err
}

func caseClientFromDeps(deps commandDeps) (caseClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	reader, ok := client.(caseClient)
	if !ok {
		return nil, cliErrorf("cli: case reads are unavailable")
	}
	return reader, nil
}

func newCaseCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "case", Short: "Follow an alert through its work and result"}
	cmd.AddCommand(newCaseListCommand(deps), newCaseShowCommand(deps))
	cmd.AddCommand(newCaseAttemptsCommand(deps), newCaseEventsCommand(deps), newCaseConcludeCommand(deps))
	return cmd
}

func newCaseListCommand(deps commandDeps) *cobra.Command {
	var search, stage, sessionID, since, until, cursor string
	var states, sources, agents, workspaces []string
	var limit int
	cmd := &cobra.Command{
		Use:   cliListVerb,
		Short: "Find cases by signal, state or agent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := caseClientFromDeps(deps)
			if err != nil {
				return err
			}
			workspaceIDs, err := caseWorkspaceIDs(cmd, deps, workspaces)
			if err != nil {
				return err
			}
			sinceAt, err := checkInTimeFilter(cliSinceKey, since, deps.now)
			if err != nil {
				return err
			}
			untilAt, err := checkInTimeFilter(cliUntilKey, until, deps.now)
			if err != nil {
				return err
			}
			query := url.Values{
				"q":                    {search},
				"stage":                {stage},
				automationSessionIDKey: {sessionID},
				cliSinceKey:            {sinceAt},
				cliUntilKey:            {untilAt},
				cliCursorKey:           {cursor},
				listLimitField:         {strconv.Itoa(limit)},
				cliOutputStateKey:      states,
				"source":               sources,
				agentAgentKey:          agents,
				"workspace_ids":        workspaceIDs,
			}
			page, err := client.ListCases(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: page, human: func() (string, error) {
				selection, _ := commandProfileReadSelection(cmd)
				return caseListText(&page, search, selection.AllProfiles, deps.now()), nil
			}, toon: func() (string, error) { return renderJSONPreview(page) }})
		},
	}
	f := cmd.Flags()
	f.StringVar(&search, "search", "", "Signal key, URL or title")
	f.StringVar(&stage, "stage", "", "worked, no_work or all; searches default to all")
	f.StringVar(&sessionID, "session", "", "Session that handled the case")
	f.StringVar(&since, cliSinceKey, "", "Updated at or after a date, a time or a duration such as 24h")
	f.StringVar(&until, cliUntilKey, "", "Updated before a date, a time or a duration such as 24h")
	f.StringVar(&cursor, cliCursorKey, "", "Continue a case page")
	f.IntVar(&limit, listLimitField, 50, "Maximum cases per page (1 to 100)")
	f.StringArrayVar(&states, cliOutputStateKey, nil, "Case state; repeat to include several")
	f.StringArrayVar(&sources, "source", nil, "Source ID; repeat to include several")
	f.StringArrayVar(&agents, agentAgentKey, nil, "Agent name; repeat to include several")
	f.StringArrayVar(&workspaces, workspaceSkillSource, nil, "Workspace ID, name or path; repeat to include several")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func newCaseShowCommand(deps commandDeps) *cobra.Command {
	var selected string
	cmd := &cobra.Command{
		Use:   "show <id>",
		Short: "Show what happened to an alert",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := caseClientFromDeps(deps)
			if err != nil {
				return err
			}
			value, err := client.GetCase(cmd.Context(), args[0], selected)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: value, human: func() (string, error) {
				return caseShowText(&value, deps.now()), nil
			}, toon: func() (string, error) { return renderJSONPreview(value) }})
		},
	}
	cmd.Flags().StringVar(&selected, automationAttemptKey, "", "Include an accessible attempt")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

// caseWorkspaceIDs resolves each reference the way the other commands name a workspace. They are filters, so
// they do not replace the workspace that the command itself resolved.
func caseWorkspaceIDs(cmd *cobra.Command, deps commandDeps, refs []string) ([]string, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		resolved, err := resolveWorkspaceCandidate(cmd.Context(), nil, client, ref, workspaceResolutionFlag)
		if err != nil {
			return nil, err
		}
		ids = append(ids, resolved.ID)
	}
	return ids, nil
}

func caseStateLabel(value *cases.Summary) string {
	switch value.State {
	case "in_progress":
		return OutputHuman.label("In progress")
	case "needs_operator":
		return OutputHuman.label("Needs you")
	case caseStalled:
		return OutputHuman.label("Stuck")
	case "delivered":
		return OutputHuman.label("Delivered")
	case "resolved":
		return OutputHuman.label("Resolved")
	case "no_action":
		return OutputHuman.label("No action needed")
	case cliStatusFailed:
		return OutputHuman.label("Failed")
	case "regressed":
		return OutputHuman.label("Came back")
	case "settled":
		if value.Outcome != nil {
			return OutputHuman.label("Ended, result unclear")
		}
		if !value.Worked {
			return OutputHuman.label("No work started")
		}
		return OutputHuman.label("Ended, no result recorded")
	default:
		return OutputHuman.label(cliUnknownLabel)
	}
}
