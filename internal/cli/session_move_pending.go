package cli

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
)

func (c *daemonClient) ConfirmComputerMove(
	ctx context.Context,
	id string,
	body contract.ConfirmComputerMoveRequest,
) (contract.ComputerMoveStatusResponse, error) {
	var response contract.ComputerMoveStatusResponse
	err := c.doJSONWithClient(
		ctx,
		http.MethodPost,
		computerMovesAPI+"/"+url.PathEscape(id)+"/confirm",
		nil,
		body,
		&response,
		c.streamHTTPClient(),
	)
	return response, err
}

func (c *daemonClient) DismissComputerMove(
	ctx context.Context,
	id string,
	body contract.DismissComputerMoveRequest,
) (contract.DismissComputerMoveResponse, error) {
	var response contract.DismissComputerMoveResponse
	err := c.doJSONWithClient(
		ctx,
		http.MethodPost,
		computerMovesAPI+"/requests/"+url.PathEscape(id)+"/dismiss",
		nil,
		body,
		&response,
		c.streamHTTPClient(),
	)
	return response, err
}

func newComputerMoveConfirmCommand(deps commandDeps) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "confirm <move-id>",
		Short: "Confirm the updated list of writers",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := moveClient(localComputerMoveDeps(deps))
			if err != nil {
				return err
			}
			return runConfirmComputerMove(cmd, client, args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Approve the updated list of writers")
	return cmd
}

func runConfirmComputerMove(cmd *cobra.Command, client computerMoveClient, id string, yes bool) error {
	ctx := cmd.Context()
	reader := bufio.NewReader(cmd.InOrStdin())
	out := cmd.ErrOrStderr()
	for {
		move, err := client.GetComputerMove(ctx, id)
		if err != nil {
			return err
		}
		if move.PendingReason != "writers_changed" || move.Writers == nil {
			return cliErrorf("this move is not waiting for writer confirmation")
		}
		input := contract.ConfirmComputerMoveRequest{
			WritersRevision: move.Writers.Revision, ConfirmedWriters: make([]string, 0, len(move.Writers.Current)),
		}
		fmt.Fprintf(out, commandLabel(cmd, "Writers (revision %d)\n"), input.WritersRevision)
		for _, writer := range move.Writers.Current {
			fmt.Fprintf(out, commandLabel(cmd, "Stops     %s · %s\n"), writer.Name, writer.Command)
			input.ConfirmedWriters = append(input.ConfirmedWriters, writer.ID)
		}
		if !yes {
			fmt.Fprint(out, commandLabel(cmd, "Confirm these writers? [y/N] "))
			if err := readMoveConfirmation(cmd, reader, commandLabel(cmd, "writer confirmation declined")); err != nil {
				return err
			}
		}
		result, err := client.ConfirmComputerMove(ctx, id, input)
		if sessionWaitAPIErrorCode(err) == "move_writers_changed" {
			yes = false
			continue
		}
		if err != nil {
			return err
		}
		return writeCommandOutput(cmd, computerMoveStatusBundle(&result))
	}
}

func newComputerMoveDismissCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "dismiss <request-id>",
		Short: "Dismiss an agent's move proposal",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			input := contract.DismissComputerMoveRequest{}
			if deps.computerTarget != nil {
				if selected, ok := deps.computerTarget(); ok {
					input.Computer = selected
				}
			}
			client, err := moveClient(localComputerMoveDeps(deps))
			if err != nil {
				return err
			}
			result, err := client.DismissComputerMove(cmd.Context(), args[0], input)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{
				jsonValue: result,
				human:     func() (string, error) { return humanLabel("Move request dismissed."), nil },
			})
		},
	}
}

func localComputerMoveDeps(deps commandDeps) commandDeps {
	deps.computerTarget = nil
	return deps
}
