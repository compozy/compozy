package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/compozy/compozy/internal/cases"
	"github.com/spf13/cobra"
)

type caseHistoryClient interface {
	GetCaseAttempts(context.Context, string, url.Values) (cases.AttemptsPage, error)
	GetCaseEvents(context.Context, string, url.Values) (cases.EventsPage, error)
}

func (c *daemonClient) GetCaseAttempts(ctx context.Context, id string, q url.Values) (cases.AttemptsPage, error) {
	var page cases.AttemptsPage
	err := c.doJSON(ctx, http.MethodGet, cliCasesPath+url.PathEscape(id)+"/attempts", q, nil, &page)
	return page, err
}

func (c *daemonClient) GetCaseEvents(ctx context.Context, id string, q url.Values) (cases.EventsPage, error) {
	var page cases.EventsPage
	err := c.doJSON(ctx, http.MethodGet, cliCasesPath+url.PathEscape(id)+cliEventsPath, q, nil, &page)
	return page, err
}

func caseHistoryClientFromDeps(deps commandDeps) (caseHistoryClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	reader, ok := client.(caseHistoryClient)
	if !ok {
		return nil, cliErrorf("cli: case reads are unavailable")
	}
	return reader, nil
}

func newCaseAttemptsCommand(deps commandDeps) *cobra.Command {
	var step, selected, cursor string
	var limit int
	cmd := &cobra.Command{
		Use:   "attempts <id>",
		Short: "Read attempts of a case step",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := caseHistoryClientFromDeps(deps)
			if err != nil {
				return err
			}
			page, err := client.GetCaseAttempts(cmd.Context(), args[0], url.Values{
				"step_id":       {step},
				cliAttemptIDKey: {selected},
				cliCursorKey:    {cursor},
				listLimitField:  {strconv.Itoa(limit)},
			})
			if err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				outputBundle{
					jsonValue: page,
					toon:      func() (string, error) { return renderJSONPreview(page) },
					human:     func() (string, error) { return caseAttemptsText(&page), nil },
				},
			)
		},
	}
	cmd.Flags().StringVar(&step, "step", "", "Step identifier")
	cmd.Flags().StringVar(&selected, automationAttemptKey, "", "Include an accessible attempt")
	cmd.Flags().StringVar(&cursor, cliCursorKey, "", "Snapshot continuation")
	cmd.Flags().IntVar(&limit, listLimitField, 20, "Page size, 1 to 100")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func newCaseEventsCommand(deps commandDeps) *cobra.Command {
	var kinds []string
	var cursor, from string
	var limit int
	cmd := &cobra.Command{
		Use:   "events <id>",
		Short: "Read case events in time order",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := caseHistoryClientFromDeps(deps)
			if err != nil {
				return err
			}
			page, err := client.GetCaseEvents(
				cmd.Context(),
				args[0],
				url.Values{
					cliKindKey:     kinds,
					cliCursorKey:   {cursor},
					cliFromKey:     {from},
					listLimitField: {strconv.Itoa(limit)},
				},
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				outputBundle{
					jsonValue: page,
					toon:      func() (string, error) { return renderJSONPreview(page) },
					human:     func() (string, error) { return caseEventsText(&page), nil },
				},
			)
		},
	}
	cmd.Flags().StringArrayVar(&kinds, "kind", nil, "Event kinds to include")
	cmd.Flags().StringVar(&from, "from", "start", "Start at the oldest or newest page")
	cmd.Flags().StringVar(&cursor, cliCursorKey, "", "Snapshot continuation")
	cmd.Flags().IntVar(&limit, listLimitField, 50, "Page size, 1 to 100")
	configureProfileReadCommand(cmd, deps)
	return cmd
}
