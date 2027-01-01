package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newInstanceGoalsCommand(deps commandDeps) *cobra.Command {
	var options agentInstanceOptions
	var offset int
	cmd := &cobra.Command{
		Use:   "goals <agent-or-instance>",
		Short: "List Goals from the main chat",
		Args:  exactOneNonBlankArg(),
	}
	decisionScopeFlags(cmd, &options)
	cmd.Flags().IntVar(&options.limit, listLimitField, 50, "Page size (1-100)")
	cmd.Flags().IntVar(&offset, listOffsetField, 0, "Continue at the returned next_offset")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if options.limit < 1 || options.limit > 100 {
			return cliErrorf("cli: --limit must be from 1 to 100")
		}
		if offset < 0 {
			return cliErrorf("cli: --offset cannot be negative")
		}
		client, path, err := instanceDecisionTarget(cmd, deps, options, args[0])
		if err != nil {
			return err
		}
		query := url.Values{listLimitField: {strconv.Itoa(options.limit)}, listOffsetField: {strconv.Itoa(offset)}}
		var page contract.AgentInstanceGoalsResponse
		if err := client.doJSON(cmd.Context(), http.MethodGet, path+"/goals", query, nil, &page); err != nil {
			return err
		}
		return writeInstanceResult(cmd, page, func() string {
			if len(page.Goals) == 0 {
				return humanLabel("No linked Goals.\n")
			}
			var out strings.Builder
			for i := range page.Goals {
				out.WriteString(renderHumanSection("Goal", goalSnapshotRows(&page.Goals[i])))
			}
			if page.NextOffset != nil {
				fmt.Fprintf(&out, "%s: %d\n", humanLabel("Next Offset"), *page.NextOffset)
			}
			return out.String()
		})
	}
	return cmd
}
