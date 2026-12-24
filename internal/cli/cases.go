package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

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
		Use:   "list",
		Short: "Find cases by signal, state or agent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := caseClientFromDeps(deps)
			if err != nil {
				return err
			}
			query := url.Values{
				"q":                    {search},
				"stage":                {stage},
				automationSessionIDKey: {sessionID},
				cliSinceKey:            {since},
				cliUntilKey:            {until},
				cliCursorKey:           {cursor},
				listLimitField:         {strconv.Itoa(limit)},
				"state":                states,
				"source":               sources,
				agentAgentKey:          agents,
				"workspace_ids":        workspaces,
			}
			page, err := client.ListCases(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: page, human: func() (string, error) {
				selection, _ := commandProfileReadSelection(cmd)
				var out strings.Builder
				for index := range page.Cases {
					c := &page.Cases[index]
					fmt.Fprintf(&out, "%s\t", c.ID)
					if selection.AllProfiles {
						fmt.Fprintf(&out, "%s\t", c.ProfileName)
					}
					fmt.Fprintf(&out, "%s\t%s\n", caseStateLabel(c), c.Title)
				}
				fmt.Fprintf(&out, "%s: %d\n", OutputHuman.label("Cases"), page.Total)
				if page.NoWorkTotal > 0 {
					fmt.Fprintf(
						&out,
						"%s: %d (--stage no_work)\n",
						OutputHuman.label("Signals with no work started"),
						page.NoWorkTotal,
					)
				}
				if page.NextCursor != "" {
					fmt.Fprintf(&out, "--cursor %s\n", page.NextCursor)
				}
				return out.String(), nil
			}, toon: func() (string, error) { return renderJSONPreview(page) }})
		},
	}
	f := cmd.Flags()
	f.StringVar(&search, "search", "", "Signal key, URL or title")
	f.StringVar(&stage, "stage", "", "worked, no_work or all; searches default to all")
	f.StringVar(&sessionID, "session", "", "Session that handled the case")
	f.StringVar(&since, cliSinceKey, "", "Inclusive update time in RFC3339")
	f.StringVar(&until, cliUntilKey, "", "Exclusive update time in RFC3339")
	f.StringVar(&cursor, cliCursorKey, "", "Continue a case page")
	f.IntVar(&limit, listLimitField, 50, "Maximum cases per page (1 to 100)")
	f.StringArrayVar(&states, "state", nil, "Case state; repeat to include several")
	f.StringArrayVar(&sources, "source", nil, "Source ID; repeat to include several")
	f.StringArrayVar(&agents, agentAgentKey, nil, "Agent name; repeat to include several")
	f.StringArrayVar(&workspaces, workspaceSkillSource, nil, "Workspace ID; repeat to include several")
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
				var out strings.Builder
				fmt.Fprintf(&out, "%s\n%s\n", value.Title, caseStateLabel(&value.Summary))
				fmt.Fprintf(
					&out,
					"%s: %d  %s: %d  %s: %d\n",
					OutputHuman.label("Sessions"),
					value.Counts.Sessions,
					OutputHuman.label("Attempts"),
					value.Counts.Attempts,
					OutputHuman.label("Failures"),
					value.Counts.Failures,
				)
				if value.Outcome != nil {
					writeCaseResult(&out, value.Outcome)
				}
				for _, step := range value.Steps {
					fmt.Fprintf(&out, "\n%s\n", step.Label)
					for _, attempt := range step.Attempts {
						fmt.Fprintf(&out, "  %s\t%s\t%s\n", attempt.ID, attempt.Status, attempt.Title)
					}
				}
				return out.String(), nil
			}, toon: func() (string, error) { return renderJSONPreview(value) }})
		},
	}
	cmd.Flags().StringVar(&selected, automationAttemptKey, "", "Include an accessible attempt")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func caseStateLabel(value *cases.Summary) string {
	switch value.State {
	case "in_progress":
		return OutputHuman.label("In progress")
	case "needs_operator":
		return OutputHuman.label("Needs you")
	case "stalled":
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
