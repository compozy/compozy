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

type agentSkillInstallConflictsClient interface {
	ListAgentSkillInstallConflicts(context.Context, url.Values) (contract.AgentSkillInstallConflictsResponse, error)
	ResolveAgentSkillInstallConflict(
		context.Context, url.Values, string, string,
	) (contract.AgentSkillInstallConflictResolveResponse, error)
}

func (c *daemonClient) ListAgentSkillInstallConflicts(
	ctx context.Context,
	query url.Values,
) (contract.AgentSkillInstallConflictsResponse, error) {
	var result contract.AgentSkillInstallConflictsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-skill-install-conflicts", query, nil, &result)
	return result, err
}

func (c *daemonClient) ResolveAgentSkillInstallConflict(
	ctx context.Context,
	query url.Values,
	opID, keep string,
) (contract.AgentSkillInstallConflictResolveResponse, error) {
	var result contract.AgentSkillInstallConflictResolveResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent-skill-install-conflicts/"+url.PathEscape(opID)+"/resolve",
		query, contract.AgentSkillInstallConflictResolveRequest{Keep: keep}, &result)
	return result, err
}

func newAgentSkillInstallConflictCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{
		Use:   "install-conflict",
		Short: "Resolve skills changed while the daemon was replacing them (operator only)",
	}
	list := &cobra.Command{
		Use: agentListKey, Short: "List skills with an unresolved install conflict", Args: cobra.NoArgs,
	}
	addWorkspaceFlag(list)
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		client, query, err := agentSkillInstallConflictsScope(cmd, deps)
		if err != nil {
			return err
		}
		result, err := client.ListAgentSkillInstallConflicts(cmd.Context(), query)
		if err != nil {
			return err
		}
		return writeInstanceResult(
			cmd,
			result,
			func() string { return agentSkillInstallConflictTable(result.Conflicts) },
		)
	}
	var keep string
	resolve := &cobra.Command{
		Use:   "resolve <op-id>",
		Short: "Keep the current or the previous version of a conflicted skill",
		Args:  exactOneNonBlankArg(),
	}
	addWorkspaceFlag(resolve)
	resolve.Flags().StringVar(&keep, "keep", "", "current (the edited version) or previous")
	resolve.RunE = func(cmd *cobra.Command, args []string) error {
		if keep != "current" && keep != "previous" {
			return cliErrorf("--keep must be current or previous")
		}
		client, query, err := agentSkillInstallConflictsScope(cmd, deps)
		if err != nil {
			return err
		}
		result, err := client.ResolveAgentSkillInstallConflict(cmd.Context(), query, args[0], keep)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return agentSkillInstallConflictResolvedText(result) })
	}
	root.AddCommand(list, resolve)
	return root
}

func agentSkillInstallConflictsScope(
	cmd *cobra.Command,
	deps commandDeps,
) (agentSkillInstallConflictsClient, url.Values, error) {
	base, err := clientFromDeps(deps)
	if err != nil {
		return nil, nil, err
	}
	client, ok := base.(agentSkillInstallConflictsClient)
	if !ok {
		return nil, nil, cliErrorf("cli: skill install conflicts unavailable")
	}
	scope, err := agentQueryFromCommand(cmd, deps, base)
	if err != nil {
		return nil, nil, err
	}
	query := url.Values{}
	if scope.Workspace != "" {
		query.Set("workspace", scope.Workspace)
	}
	return client, query, nil
}

func agentSkillInstallConflictTable(conflicts []contract.AgentSkillInstallConflictPayload) string {
	rows := make([][]string, 0, len(conflicts))
	for _, conflict := range conflicts {
		since := ""
		if conflict.Since != nil {
			since = humanTimestamp(conflict.Since.UTC())
		}
		rows = append(
			rows,
			[]string{
				conflict.OpID,
				conflict.Skill,
				humanState("skill_conflict.", conflict.Action),
				humanLabel(conflict.State),
				since,
			},
		)
	}
	var text strings.Builder
	text.WriteString(renderHumanTable("", []string{"OP", "SKILL", "ACTION", cliStateHeader, "SINCE"}, rows) + "\n")
	for _, conflict := range conflicts {
		if conflict.RetainedCopy != "" {
			fmt.Fprintf(&text, "%s: %s\n", conflict.OpID, agentSkillRetainedCopyText(conflict.RetainedCopy))
		}
	}
	return text.String()
}

func agentSkillRetainedCopyText(path string) string {
	return fmt.Sprintf(humanLabel("another edited copy found during the conflict is kept in %s/."), path)
}

func agentSkillInstallConflictResolvedText(result contract.AgentSkillInstallConflictResolveResponse) string {
	if result.AlreadyResolved {
		return fmt.Sprintf(humanLabel("%s was already resolved with --keep %s.\n"), result.OpID, result.Keep)
	}
	text := fmt.Sprintf(humanLabel("Kept the current %s and discarded the previous copy.\n"), result.Skill)
	if result.Keep == "previous" {
		text = fmt.Sprintf(
			humanLabel("Restored the previous %s. The edited copy is in %s/.\n"),
			result.Skill,
			result.KeptCopy,
		)
	}
	if result.RetainedCopy != "" {
		text += humanLabel("Also, ") + agentSkillRetainedCopyText(result.RetainedCopy) + "\n"
	}
	return text
}
