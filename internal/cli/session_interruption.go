package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/spf13/cobra"
)

func newSessionContinueInterruptedCommand(deps commandDeps) *cobra.Command {
	var restartID string
	cmd := &cobra.Command{
		Use:   "continue-interrupted [session-id]",
		Short: "Continue a turn that a daemon restart interrupted",
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("restart") {
				return cobra.NoArgs(cmd, args)
			}
			return exactOneNonBlankArg()(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			ctx := withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps))
			if cmd.Flags().Changed("restart") {
				if err := prepareProfileReadSelection(
					cmd,
					deps,
					optionalProfileResolutionClient(client),
					client,
				); err != nil {
					return err
				}
				return continueRestartTurns(
					withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps)),
					cmd,
					client,
					restartID,
				)
			}
			info, err := client.GetSession(ctx, strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			if info.Restart == nil || info.Restart.InterruptionID == "" {
				return errors.New(humanLabel("This session has no interrupted work."))
			}
			result, err := client.ContinueInterruptedSession(ctx, info.ID, info.Restart.InterruptionID)
			if err != nil {
				return continueInterruptedError(cmd, err)
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return fmt.Sprintf(humanLabel("Continuing session %s."), result.SessionID), nil
			}})
		},
	}
	cmd.Flags().StringVar(&restartID, "restart", "", "Continue interrupted turns in the newest restart report")
	return cmd
}

func (c *daemonClient) ContinueInterruptedSession(
	ctx context.Context,
	id, interruptionID string,
) (contract.ContinueInterruptedResponse, error) {
	var result contract.ContinueInterruptedResponse
	path := "/api/sessions/" + url.PathEscape(id) + "/continue-interrupted"
	err := c.doJSON(
		ctx,
		http.MethodPost,
		path,
		nil,
		contract.ContinueInterruptedRequest{InterruptionID: interruptionID},
		&result,
	)
	return result, err
}

func continueInterruptedError(cmd *cobra.Command, err error) error {
	api, ok := errors.AsType[*daemonAPIError](err)
	if !ok {
		return err
	}
	switch api.payload.Code {
	case session.StaleInterruptionCode, session.NothingInterruptedCode, session.ContinueRefusedCode:
		format, formatErr := resolveOutputFormat(cmd)
		if formatErr != nil || format != OutputHuman {
			return api
		}
		message := humanLabel(api.Error())
		if api.payload.Details["reason"] == "directory_missing" {
			message += "\n" + humanLabel("Restore the directory, then try again. To start over, send a new message.")
		}
		return errors.New(message)
	default:
		return err
	}
}
