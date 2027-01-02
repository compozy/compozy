package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const proposalKindsCommand = "proposal-kinds"

type proposalKindsClient interface {
	agentInstancesClient
	proposalKinds(context.Context, string, string) (contract.AgentInstanceProposalKindsResponse, error)
}

var _ proposalKindsClient = (*daemonClient)(nil)

func (c *daemonClient) proposalKinds(
	ctx context.Context, id, release string,
) (contract.AgentInstanceProposalKindsResponse, error) {
	var result contract.AgentInstanceProposalKindsResponse
	path := "/api/agent-instances/" + url.PathEscape(id) + "/proposal-kinds"
	method := http.MethodGet
	if release != "" {
		method = http.MethodPost
		path += "/" + url.PathEscape(release) + "/release"
	}
	err := c.doJSON(ctx, method, path, nil, nil, &result)
	return result, err
}

func newAgentInstanceProposalKindsCommand(deps commandDeps) *cobra.Command {
	list := &cobra.Command{
		Use:   proposalKindsCommand + " <agent-or-instance>",
		Short: "Show pick rates and holds for each proposal kind",
		Args:  exactOneNonBlankArg(),
	}
	release := &cobra.Command{
		Use:   "release <agent-or-instance> <kind>",
		Short: "End the hold on a proposal kind",
		Args:  cobra.ExactArgs(2),
	}
	for _, command := range []*cobra.Command{list, release} {
		var options agentInstanceOptions
		command.Flags().String(workspaceSkillSource, "", "Workspace ID, name, or path")
		command.Flags().BoolVar(&options.global, "global", false, "Use the global scope")
		command.MarkFlagsMutuallyExclusive("global", workspaceSkillSource)
		command.RunE = func(cmd *cobra.Command, args []string) error {
			kind := ""
			if command == release {
				if agentIdentityEnvironmentPresent(deps) {
					return proposalInputError(
						agentinstance.ErrDispositionOperatorOnly,
						commandLabel(cmd, "only the operator can change a proposal"),
					)
				}
				kind = strings.TrimSpace(args[1])
				if kind == "" || kind == "." || kind == ".." {
					return cliErrorf("Specify a proposal kind")
				}
			}
			base, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			client, ok := base.(proposalKindsClient)
			if !ok {
				return cliErrorf("agent instance proposals unavailable")
			}
			cmd.SetContext(withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps)))
			query, err := options.query(cmd, deps, base, configShowKey)
			if err != nil {
				return err
			}
			id, err := resolveInstanceID(cmd, client, strings.TrimSpace(args[0]), query.Get(workspaceSkillSource))
			if err != nil {
				return err
			}
			result, err := client.proposalKinds(cmd.Context(), id, kind)
			if err != nil {
				return err
			}
			return writeInstanceResult(cmd, result, func() string { return proposalKindsText(result) })
		}
	}
	list.AddCommand(release)
	return list
}

func proposalKindsText(result contract.AgentInstanceProposalKindsResponse) string {
	var text strings.Builder
	if len(result.Kinds) == 0 {
		text.WriteString(humanLabel("No proposal kinds.\n"))
	} else {
		text.WriteString(humanLabel("Kind\tSeen\tPicked\tPick rate\tHeld until\tReleased at\tIgnored\tReason\n"))
	}
	for _, item := range result.Kinds {
		rate := strconv.FormatFloat(item.PickRate*100, 'f', 1, 64)
		if usePortuguese() {
			rate = portugueseAmount(rate)
		}
		fmt.Fprintf(
			&text,
			"%s\t%s\t%s\t%s%%\t%s\t%s\t%s\t%s\n",
			item.Kind,
			humanNumber(int64(item.Seen)),
			humanNumber(int64(item.Picked)),
			rate,
			humanTimePtr(
				item.HeldUntil,
			),
			humanTimePtr(item.ReleasedAt),
			humanNumber(int64(item.Ignored)),
			humanLabel(item.HoldReason),
		)
	}
	today := humanNumber(int64(result.NoticesToday))
	if result.NoticesPerDay == 0 {
		fmt.Fprintf(&text, humanLabel("Notices today: %s (no limit)\n"), today)
	} else {
		fmt.Fprintf(&text, humanLabel("Notices today: %s of %s\n"), today, humanNumber(int64(result.NoticesPerDay)))
	}
	return text.String()
}
