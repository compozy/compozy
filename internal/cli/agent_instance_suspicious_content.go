package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const suspiciousContentCommand = "suspicious-content"

func newInstanceSuspiciousContentCommand(deps commandDeps) *cobra.Command {
	list := &cobra.Command{
		Use:   suspiciousContentCommand + " <agent-or-instance>",
		Short: "Show held check-in items",
		Args:  exactOneNonBlankArg(),
	}
	release := &cobra.Command{
		Use:   "release <agent-or-instance> <item-id>",
		Short: "Give a held item to the agent once",
		Args:  cobra.ExactArgs(2),
	}
	dismiss := &cobra.Command{
		Use: "dismiss <agent-or-instance> <item-id>", Short: "Discard a held item", Args: cobra.ExactArgs(2),
	}
	for _, command := range []*cobra.Command{list, release, dismiss} {
		var options agentInstanceOptions
		decisionScopeFlags(command, &options)
		command.RunE = func(cmd *cobra.Command, args []string) error {
			if cmd != list {
				if agentIdentityEnvironmentPresent(deps) {
					return proposalInputError(
						errors.New("person_only"),
						commandLabel(cmd, "Only the operator can release or dismiss a held item."),
					)
				}
				if strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" ||
					args[1] == "." || args[1] == ".." || strings.Contains(args[1], "/") {
					return cliErrorf("Specify an agent or instance and a valid held item ID.")
				}
			}
			client, path, err := instanceDecisionTarget(cmd, deps, options, args[0])
			if err != nil {
				return err
			}
			path += "/suspicious-content"
			if cmd == list {
				var result contract.SuspiciousContentListResponse
				if err := client.doJSON(cmd.Context(), http.MethodGet, path, nil, nil, &result); err != nil {
					return err
				}
				return writeInstanceResult(cmd, result, func() string { return suspiciousContentText(result.Items) })
			}
			path += "/" + url.PathEscape(args[1]) + "/release"
			request := contract.SuspiciousContentReleaseRequest{Decision: cmd.Name()}
			var result contract.SuspiciousContentReleaseResponse
			if err := client.doJSON(cmd.Context(), http.MethodPost, path, nil, request, &result); err != nil {
				return err
			}
			return writeInstanceResult(cmd, result, func() string {
				if result.Item.State == "dismissed" {
					return humanLabel("Item discarded.\n")
				}
				return humanLabel("Item released for the next check-in.\n")
			})
		}
	}
	list.AddCommand(release, dismiss)
	return list
}

func suspiciousContentText(items []contract.SuspiciousContentItem) string {
	if len(items) == 0 {
		return humanLabel("No held items.\n")
	}
	var out strings.Builder
	out.WriteString(humanLabel("ID\tSource\tRule\tRedacted text\n"))
	for _, item := range items {
		// Quote external data so controls cannot alter the terminal or add rows.
		fmt.Fprintf(&out, "%s\t%q\t%q\t%s\n", item.ID, item.Source, item.Rule, strconv.Quote(item.ContentRedacted))
	}
	return out.String()
}
