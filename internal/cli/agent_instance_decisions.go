package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type instanceDecisionClient interface {
	agentInstancesClient
	doJSON(context.Context, string, string, url.Values, any, any) error
}

var _ instanceDecisionClient = (*daemonClient)(nil)

func instanceDecisionTarget(
	cmd *cobra.Command,
	deps commandDeps,
	options agentInstanceOptions,
	target string,
) (instanceDecisionClient, string, error) {
	base, err := clientFromDeps(deps)
	if err != nil {
		return nil, "", err
	}
	client, ok := base.(instanceDecisionClient)
	if !ok {
		return nil, "", cliErrorf("Action decisions are unavailable.")
	}
	cmd.SetContext(withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps)))
	scope, err := options.query(cmd, deps, base, configShowKey)
	if err != nil {
		return nil, "", err
	}
	id, err := resolveInstanceID(cmd, client, strings.TrimSpace(target), scope.Get(workspaceSkillSource))
	if err != nil {
		return nil, "", err
	}
	return client, "/api/agent-instances/" + url.PathEscape(id), nil
}

func decisionScopeFlags(cmd *cobra.Command, options *agentInstanceOptions) {
	cmd.Flags().String(workspaceSkillSource, "", "Workspace ID, name, or path")
	cmd.Flags().BoolVar(&options.global, "global", false, "Use the global scope")
	cmd.MarkFlagsMutuallyExclusive("global", workspaceSkillSource)
}

func newInstanceDecisionsCommand(deps commandDeps) *cobra.Command {
	var options agentInstanceOptions
	var since string
	cmd := &cobra.Command{
		Use:   "decisions <agent-or-instance>",
		Short: "Show action decisions and their reasons",
		Args:  exactOneNonBlankArg(),
	}
	decisionScopeFlags(cmd, &options)
	cmd.Flags().StringVar(&since, cliSinceKey, "", "Start time or duration for action decisions")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		start, err := checkInTimeFilter(cliSinceKey, since, deps.now)
		if err != nil {
			return err
		}
		client, path, err := instanceDecisionTarget(cmd, deps, options, args[0])
		if err != nil {
			return err
		}
		q := url.Values{listLimitField: {"100"}}
		if start != "" {
			q.Set(cliSinceKey, start)
		}
		var result contract.AgentInstanceDecisionsResponse
		for {
			var page contract.AgentInstanceDecisionsResponse
			if err := client.doJSON(cmd.Context(), http.MethodGet, path+"/decisions", q, nil, &page); err != nil {
				return err
			}
			if result.Decisions == nil {
				result.Decisions = page.Decisions
			} else {
				result.Decisions = append(result.Decisions, page.Decisions...)
			}
			if page.NextCursor == "" {
				break
			}
			if page.NextCursor == q.Get(cliCursorKey) {
				return cliErrorf("The decision cursor did not advance.")
			}
			q.Set(cliCursorKey, page.NextCursor)
		}
		return writeInstanceResult(cmd, result, func() string {
			if len(result.Decisions) == 0 {
				return humanLabel("No action decisions.\n")
			}
			var out strings.Builder
			out.WriteString(humanLabel("Time\tAction\tVerdict\tDecided by\tReason\n"))
			for _, d := range result.Decisions {
				fmt.Fprintf(
					&out,
					"%s\t%s\t%s\t%s\t%s\n",
					humanTime(d.CreatedAt),
					d.Summary,
					humanLabel(d.Verdict),
					humanLabel(d.DecidedBy),
					d.Reason,
				)
			}
			return out.String()
		})
	}
	return cmd
}

func newInstanceAlwaysAskCommand(deps commandDeps) *cobra.Command {
	list := &cobra.Command{
		Use:   "always-ask <agent-or-instance>",
		Short: "List always-ask rules",
		Args:  exactOneNonBlankArg(),
	}
	add := &cobra.Command{
		Use:   "add <agent-or-instance> <subject>",
		Short: "Add an always-ask rule",
		Args:  cobra.ExactArgs(2),
	}
	remove := &cobra.Command{
		Use:   "remove <agent-or-instance> <subject>",
		Short: "Remove an always-ask rule",
		Args:  cobra.ExactArgs(2),
	}
	for _, cmd := range []*cobra.Command{list, add, remove} {
		var options agentInstanceOptions
		decisionScopeFlags(cmd, &options)
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			method := http.MethodGet
			var body any
			if cmd != list {
				if agentIdentityEnvironmentPresent(deps) {
					return cliErrorf("Only the operator can change an always-ask rule.")
				}
				method = http.MethodPut
				if cmd == remove {
					method = http.MethodDelete
				}
				body = contract.AgentInstanceAlwaysAskRequest{Subject: args[1]}
			}
			client, path, err := instanceDecisionTarget(cmd, deps, options, args[0])
			if err != nil {
				return err
			}
			var result contract.AgentInstanceAlwaysAskResponse
			if err := client.doJSON(cmd.Context(), method, path+"/always-ask", nil, body, &result); err != nil {
				return err
			}
			return writeInstanceResult(cmd, result, func() string {
				if len(result.Subjects) == 0 {
					return humanLabel("No always-ask rules.\n")
				}
				return strings.Join(result.Subjects, "\n") + "\n"
			})
		}
	}
	list.AddCommand(add, remove)
	return list
}
