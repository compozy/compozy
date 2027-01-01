package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/worktree"
)

type computerProjectClient interface {
	workspaceLookupClient
	AddComputerProject(context.Context, remoteproto.ComputerID, string) (contract.AddComputerProjectResponse, error)
}

var _ computerProjectClient = (*daemonClient)(nil)

func (c *daemonClient) AddComputerProject(
	ctx context.Context, id remoteproto.ComputerID, workspaceID string,
) (contract.AddComputerProjectResponse, error) {
	var result contract.AddComputerProjectResponse
	req := contract.AddComputerProjectRequest{WorkspaceID: workspaceID}
	err := c.doJSONWithWait(
		ctx,
		worktree.MoveProjectTimeout,
		http.MethodPost,
		computerResourcePath(id)+"/projects",
		nil,
		req,
		&result,
	)
	return result, err
}

func newComputerAddProjectCommand(deps commandDeps) *cobra.Command {
	var workspace string
	cmd := &cobra.Command{
		Use:   "add-project <name|id>",
		Short: "Add a local project to a linked computer",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := computerClientFromDeps(deps)
			if err != nil {
				return err
			}
			projects, ok := client.(computerProjectClient)
			if !ok {
				return cliErrorf("daemon client does not support adding projects")
			}
			ctx := cmd.Context()
			project, err := resolveWorkspaceCandidate(ctx, cmd, projects, workspace, workspaceResolutionFlag)
			if err != nil {
				return err
			}
			computer, err := resolveComputer(ctx, client, args[0])
			if err != nil {
				return err
			}
			result, err := projects.AddComputerProject(ctx, computer.ID, project.ID)
			if err != nil {
				return withCommandExitCode(1, err)
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return addedProjectText(project.Name, result), nil
			}})
		},
	}
	cmd.Flags().StringVar(&workspace, workspaceFlagName, "", "Project name or ID")
	mustMarkFlagRequired(cmd, workspaceFlagName)
	return cmd
}

func addedProjectText(project string, result contract.AddComputerProjectResponse) string {
	var lines []string
	switch {
	case result.Created == nil:
		lines = append(
			lines,
			fmt.Sprintf(
				humanLabel("%s is on %s at %s. Update CompozyOS on %s to see what is missing."),
				project,
				result.Name,
				result.Path,
				result.Name,
			),
		)
	case *result.Created:
		lines = append(lines, fmt.Sprintf(humanLabel("Added %s to %s at %s."), project, result.Name, result.Path))
	default:
		lines = append(lines, fmt.Sprintf(humanLabel("%s already has %s at %s."), result.Name, project, result.Path))
	}
	if result.Missing != nil {
		for _, item := range *result.Missing {
			label := "Still missing: agent %s is unavailable on %s."
			switch item.State {
			case "provider_unavailable":
				label = "Still missing: %s is not signed in on %s."
			case "model_unavailable":
				label = "Still missing: model %s is unavailable on %s."
			}
			lines = append(lines, fmt.Sprintf(humanLabel(label), item.Name, result.Name))
		}
	}
	if result.Preference == 0 {
		lines = append(lines, fmt.Sprintf(humanLabel("%s is set to Manual only. Auto does not use it."), result.Name))
	}
	return strings.Join(lines, "\n")
}
