package cli

import (
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/spf13/cobra"
)

func editConfigValue(
	cmd *cobra.Command,
	deps commandDeps,
	home compozyconfig.HomePaths,
	root string,
	target compozyconfig.WriteTarget,
	path []string,
	edit func(*compozyconfig.OverlayEditor) error,
) error {
	if target.Scope() != compozyconfig.WriteScopeWorkspace || agentIdentityEnvironmentPresent(deps) {
		_, err := compozyconfig.EditConfigOverlay(home, root, target, edit)
		return err
	}

	// A local edit can repair an invalid file. Without the previous value, require manual review.
	before, loadErr := compozyconfig.LoadForHome(home, compozyconfig.WithWorkspaceRoot(root))
	after, err := compozyconfig.EditConfigOverlay(home, root, target, edit)
	if err != nil {
		return err
	}
	for _, item := range after.ProjectDeclarations(root) {
		if !item.MatchesConfigPath(path) {
			continue
		}
		for _, old := range before.ProjectDeclarations(root) {
			if old.ID == item.ID && old.Digest == item.Digest {
				return nil
			}
		}
		if loadErr != nil || !approveSavedDeclaration(cmd, deps, root, item) {
			const warning = "CompozyOS saved the change. Review the project approval in Settings."
			_, err = fmt.Fprintln(cmd.ErrOrStderr(), commandLabel(cmd, warning))
			return err
		}
		break
	}
	return nil
}

func approveSavedDeclaration(
	cmd *cobra.Command,
	deps commandDeps,
	root string,
	item compozyconfig.ProjectDeclaration,
) bool {
	workspace, ok := commandWorkspaceResolution(cmd)
	if !ok || workspace.ID == "" || workspace.Root != root {
		return false
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return false
	}
	approvals, ok := client.(projectApprovalsClient)
	if !ok {
		return false
	}
	profile, err := resolveConfigWriteProfile(cmd, deps)
	if err != nil {
		return false
	}
	_, err = approvals.ChangeProjectApproval(cmd.Context(), item.ID, contract.ProjectDeclarationApprovalRequest{
		WorkspaceID: workspace.ID, Profile: profile, Digest: item.Digest,
	}, false)
	return err == nil
}
