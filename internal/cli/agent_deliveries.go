package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type deliveryClient interface {
	doJSON(context.Context, string, string, url.Values, any, any) error
}

var _ deliveryClient = (*daemonClient)(nil)

func newAgentDeliveriesCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deliveries <agent>",
		Short: "List files and pull requests from an agent",
		Args:  exactOneNonBlankArg(),
	}
	var limit int
	cmd.Flags().IntVar(&limit, listLimitField, 50, "Number of deliveries per page (1-100)")
	flags := []string{workspaceFlagName, cliKindKey, "proof", cliSinceKey, cliUntilKey, cliCursorKey}
	cmd.Flags().String(workspaceFlagName, "", "Project name or ID")
	cmd.Flags().String(cliKindKey, "", "Filter by file, report or pull_request")
	cmd.Flags().String("proof", "", "Filter by proven or declared")
	cmd.Flags().String(cliSinceKey, "", "Start time in RFC 3339, 7d, 30d or all")
	cmd.Flags().String(cliUntilKey, "", "Exclusive end time in RFC 3339")
	cmd.Flags().String(cliCursorKey, "", "Cursor from the previous page")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if limit < 1 || limit > 100 {
			return agentoutput.ErrFilter
		}
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(deliveryClient)
		if !ok {
			return cliErrorf("Agent deliveries are unavailable.")
		}
		q := url.Values{listLimitField: {strconv.Itoa(limit)}}
		if usePortuguese() {
			q.Set("locale", cliPortuguese)
		}
		for _, name := range flags {
			if cmd.Flags().Changed(name) {
				q.Set(name, strings.TrimSpace(cmd.Flags().Lookup(name).Value.String()))
			}
		}
		var result contract.AgentDeliveriesResponse
		path := "/api/agents/" + url.PathEscape(args[0]) + "/deliveries"
		if err := client.doJSON(cmd.Context(), http.MethodGet, path, q, nil, &result); err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return formatAgentDeliveries(&result) })
	}
	return cmd
}

func formatAgentDeliveries(page *contract.AgentDeliveriesResponse) string {
	var buf strings.Builder
	w := tabwriter.NewWriter(&buf, 0, 4, 2, ' ', 0)
	fmt.Fprintf(&buf, humanLabel("Files since %s")+"\n", page.FilesSince)
	fmt.Fprintln(w, humanLabel("WHEN\tTYPE\tTITLE\tPROOF\tSESSIONS"))
	for i := range page.Items {
		item := &page.Items[i]
		proof := page.Labels.Declared
		if item.Proof == agentoutput.Proven {
			proof = page.Labels.Proven
		}
		fmt.Fprintf(
			w,
			"%s\t%s\t%s\t%s\t%d\n",
			item.LastAt,
			item.Kind,
			strings.Join(strings.Fields(item.Title), " "),
			proof,
			item.SessionCount,
		)
	}
	if err := w.Flush(); err != nil {
		return err.Error()
	}
	if page.NextCursor != "" {
		fmt.Fprintf(&buf, "--cursor %s\n", page.NextCursor)
	}
	return buf.String()
}
