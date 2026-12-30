package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newInstanceOperationsCommand(deps commandDeps) *cobra.Command {
	var options agentInstanceOptions
	var state string
	list := &cobra.Command{
		Use:   "operations <agent-or-instance>",
		Short: "List external actions",
		Args:  exactOneNonBlankArg(),
	}
	decisionScopeFlags(list, &options)
	list.Flags().StringVar(&state, cliOutputStateKey, "", "Filter by operation state")
	list.RunE = func(cmd *cobra.Command, args []string) error {
		client, path, err := instanceDecisionTarget(cmd, deps, options, args[0])
		if err != nil {
			return err
		}
		var out contract.AgentInstanceOperationsResponse
		if err := client.doJSON(
			cmd.Context(),
			http.MethodGet,
			path+"/operations",
			url.Values{cliOutputStateKey: {state}},
			nil,
			&out,
		); err != nil {
			return err
		}
		return writeInstanceResult(cmd, out, func() string {
			if len(out.Operations) == 0 {
				return humanLabel("No external actions.\n")
			}
			var b strings.Builder
			for _, op := range out.Operations {
				fmt.Fprintf(
					&b,
					"%s\t%s\t%s\t%s\t%s\t%s\n",
					op.ID,
					humanLabel(op.State),
					op.ToolID,
					op.Target,
					op.Content,
					op.ReadTool,
				)
			}
			return b.String()
		})
	}
	list.AddCommand(newResolveOperationCommand(deps))
	return list
}

func newResolveOperationCommand(deps commandDeps) *cobra.Command {
	var sent, notSent bool
	resolve := &cobra.Command{
		Use:   "resolve <operation-id>",
		Short: "Record the actual result of an external action",
		Args:  exactOneNonBlankArg(),
	}
	resolve.Flags().BoolVar(&sent, "sent", false, "Confirm that the action occurred")
	resolve.Flags().BoolVar(&notSent, "not-sent", false, "Confirm that the action did not occur")
	resolve.MarkFlagsMutuallyExclusive("sent", "not-sent")
	resolve.RunE = func(cmd *cobra.Command, args []string) error {
		if sent == notSent {
			return cliErrorf("Specify --sent or --not-sent.")
		}
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(instanceDecisionClient)
		if !ok {
			return cliErrorf("Operations are unavailable.")
		}
		ctx := withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps))
		path := "/api/agent-instances/@operation/operations/" + url.PathEscape(args[0]) + "/resolve"
		var result contract.ExternalOperation
		if err := client.doJSON(
			ctx,
			http.MethodPost,
			path,
			nil,
			contract.ResolveOperationRequest{Sent: &sent},
			&result,
		); err != nil {
			return err
		}
		return writeInstanceResult(
			cmd,
			result,
			func() string { return result.ID + "\t" + humanLabel(result.State) + "\n" },
		)
	}
	return resolve
}
