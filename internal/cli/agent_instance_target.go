package cli

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func resolveInstanceID(cmd *cobra.Command, client agentInstancesClient, target, workspace string) (string, error) {
	restore := cmd.Name() == agentInstanceUnarchiveAction
	if strings.HasPrefix(target, "ainst-") {
		proposal := cmd.Name() == proposalPick || cmd.Name() == proposalDismiss || cmd.Name() == proposalSnooze ||
			cmd.Name() == proposalUnsnooze || cmd.Name() == proposalKindsCommand ||
			(cmd.Parent() != nil && cmd.Parent().Name() == proposalKindsCommand)
		decision := cmd.Name() == "operations" || cmd.Name() == "decisions" || cmd.Name() == "always-ask" ||
			cmd.Name() == suspiciousContentCommand || (cmd.Parent() != nil && cmd.Parent().Name() == suspiciousContentCommand) ||
			(cmd.Parent() != nil && cmd.Parent().Name() == "always-ask")
		controls := cmd.Parent() != nil &&
			(cmd.Parent().Name() == followUpsCommand || cmd.Parent().Name() == autoMemoryCommand)
		if (restore || proposal || decision || controls) &&
			(cmd.Flags().Changed(workspaceSkillSource) || cmd.Flags().Changed("global")) {
			current, err := client.MutateAgentInstance(cmd.Context(), target, configShowKey)
			if err != nil {
				return "", err
			}
			if cmp.Or(current.Instance.WorkspaceID, "@user") != workspace {
				return "", cliErrorf("cli: the instance belongs to another workspace")
			}
		}
		return target, nil
	}
	matches, err := matchingAgentInstances(cmd, client, target, workspace, restore)
	if err != nil {
		return "", err
	}
	if restore && len(matches) == 0 {
		// A repeated restore can resolve the original, now live, instance.
		matches, err = matchingAgentInstances(cmd, client, target, workspace, false)
		if err != nil {
			return "", err
		}
	}
	switch len(matches) {
	case 0:
		return "", cliErrorf("cli: instance for agent %q not found", target)
	case 1:
		return matches[0].ID, nil
	}
	if restore {
		return "", cliErrorf("cli: multiple archives match agent %q. Specify an instance ID", target)
	}
	// An all-profiles read can find the agent in several profiles; never pick one silently.
	owners := make([]string, 0, len(matches))
	for _, match := range matches {
		owners = append(owners, fmt.Sprintf("%s (%s)", match.ID, cmp.Or(match.ProfileName, match.ProfileID)))
	}
	return "", cliErrorf("cli: agent %q has instances in several profiles: %s; pass an instance ID or --profile",
		target, strings.Join(owners, ", "),
	)
}

func matchingAgentInstances(
	cmd *cobra.Command, client agentInstancesClient, target, workspace string, archived bool,
) ([]contract.AgentInstancePayload, error) {
	query := url.Values{workspaceSkillSource: {workspace}, agentAgentKey: {target}, listLimitField: {"100"}}
	if archived {
		query.Set("state", "archived")
	}
	matches := make([]contract.AgentInstancePayload, 0, 1)
	for {
		result, err := client.ListAgentInstances(cmd.Context(), query)
		if err != nil {
			return nil, err
		}
		for _, instance := range result.Instances {
			if instance.AgentName == target {
				matches = append(matches, instance)
				if archived && len(matches) > 1 {
					return matches, nil
				}
			}
		}
		if result.NextCursor == "" {
			break
		}
		query.Set(cliCursorKey, result.NextCursor)
	}
	return matches, nil
}
