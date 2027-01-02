package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newInstanceDayCardsCommand(deps commandDeps) *cobra.Command {
	var options agentInstanceOptions
	cmd := &cobra.Command{
		Use:   "day-cards <agent-or-instance>",
		Short: "Show daily briefings",
		Args:  exactOneNonBlankArg(),
	}
	decisionScopeFlags(cmd, &options)
	cmd.Flags().IntVar(&options.limit, listLimitField, agentinstance.DefaultDayCardLimit, "Number of day cards (1-90)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if options.limit < 1 || options.limit > agentinstance.MaxDayCardLimit {
			return cliErrorf("The day card limit must be from 1 to 90.")
		}
		client, path, err := instanceDecisionTarget(cmd, deps, options, args[0])
		if err != nil {
			return err
		}
		query := url.Values{listLimitField: {strconv.Itoa(options.limit)}}
		var result contract.AgentInstanceDayCardsResponse
		if err := client.doJSON(cmd.Context(), http.MethodGet, path+"/day-cards", query, nil, &result); err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return dayCardsText(result.DayCards) })
	}
	return cmd
}

func dayCardsText(cards []agentinstance.DayCard) string {
	if len(cards) == 0 {
		return humanLabel("No day cards.\n")
	}
	var out strings.Builder
	for _, card := range cards {
		fmt.Fprintf(
			&out,
			"%s   %s %d   %s %s\n",
			card.Day,
			humanLabel("revision"),
			card.Revision,
			humanLabel("checked"),
			humanTime(card.CheckedAt),
		)
		for _, section := range card.Sections {
			fmt.Fprintf(&out, "  %s  %s\n", section.JobID, section.Title)
			if section.Incomplete {
				fmt.Fprintf(&out, "    %s\n", humanLabel("Incomplete reading"))
			}
			if len(section.Items) == 0 {
				fmt.Fprintf(&out, "    %s\n", section.Body)
			}
			for _, item := range section.Items {
				state := item.State
				if !item.NewAt.IsZero() {
					state = "new"
				}
				fmt.Fprintf(&out, "    %s  %s\n", humanLabel(state), item.Title)
			}
		}
	}
	return out.String()
}
