package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newSessionContinueInterruptedCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "continue-interrupted <session-id>",
		Short: "Continue a turn that a daemon restart interrupted",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			info, err := client.GetSession(cmd.Context(), strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			if info.Restart == nil || info.Restart.InterruptionID == "" {
				return errors.New(humanLabel("This session has no interrupted work."))
			}
			result, err := client.ContinueInterruptedSession(cmd.Context(), info.ID, info.Restart.InterruptionID)
			if err != nil {
				if localizedCommand(cmd) && humanLabel(err.Error()) != err.Error() {
					return errors.New(humanLabel(err.Error()))
				}
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return fmt.Sprintf(humanLabel("Continuing session %s."), result.SessionID), nil
			}})
		},
	}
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
