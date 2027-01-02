package cli

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

// bindInstanceCaller marks an agent shell and sends the caller identity. A check-in source script has
// COMPOZY_AGENT without COMPOZY_SESSION_ID. It sends only the shell marker, so the daemon lets it read and
// refuses its changes and operator decisions. A session ID is always sent as an identity, so the daemon
// validates it and refuses the ID of a deleted or ended session.
func bindInstanceCaller(cmd *cobra.Command, deps commandDeps) {
	ctx := withClientAgentShell(cmd.Context(), deps)
	credentials := agentCredentialsFromEnv(deps)
	if credentials.SessionID == "" {
		credentials = agentidentity.Credentials{}
	}
	cmd.SetContext(withClientAgentCredentials(ctx, credentials))
}

func requiresInstanceScopeCheck(cmd *cobra.Command) bool {
	if !cmd.Flags().Changed(workspaceSkillSource) && !cmd.Flags().Changed("global") {
		return false
	}
	switch cmd.Name() {
	case instanceMoveCommand,
		agentInstanceUnarchiveAction,
		proposalPick,
		proposalDismiss,
		proposalSnooze,
		proposalUnsnooze,
		proposalKindsCommand,
		"operations",
		"decisions",
		"goals",
		"always-ask",
		suspiciousContentCommand:
		return true
	}
	if parent := cmd.Parent(); parent != nil {
		switch parent.Name() {
		case proposalKindsCommand, suspiciousContentCommand, "always-ask", followUpsCommand, autoMemoryCommand:
			return true
		}
	}
	return false
}

func resolveInstanceID(cmd *cobra.Command, client agentInstancesClient, target, workspace string) (string, error) {
	restore := cmd.Name() == agentInstanceUnarchiveAction
	if strings.HasPrefix(target, "ainst-") {
		if requiresInstanceScopeCheck(cmd) {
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
	for i := range matches {
		match := &matches[i]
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
		for i := range result.Instances {
			if result.Instances[i].AgentName == target {
				matches = append(matches, result.Instances[i])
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
