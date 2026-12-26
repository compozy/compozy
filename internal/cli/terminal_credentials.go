package cli

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/spf13/cobra"
)

const terminalCredentialWait = 55 * time.Second

type terminalCredentialClient interface {
	terminalCredentialCapability(context.Context) (bool, error)
	answerTerminalCredential(context.Context, string, string, string, string) error
}

var _ terminalCredentialClient = (*daemonClient)(nil)

func (c *daemonClient) terminalCredentialCapability(ctx context.Context) (bool, error) {
	var identity contract.RuntimeIdentityPayload
	if err := c.doJSON(ctx, http.MethodGet, "/api/status/identity", nil, nil, &identity); err != nil {
		if api, ok := errors.AsType[*daemonAPIError](err); ok && api.statusCode == http.StatusNotFound {
			return false, nil
		}
		if api, ok := errors.AsType[*terminalAPIError](err); ok && api.statusCode == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}
	return slices.Contains(identity.Capabilities, contract.CapabilityCredentials), nil
}

func (c *daemonClient) answerTerminalCredential(ctx context.Context, workspace, id, requestID, ref string) error {
	path := terminalInputRequestPath(workspace, id, requestID) + "/answer"
	var response contract.TerminalInputAnswerResponse
	if err := c.doJSONWithWait(
		ctx,
		terminalCredentialWait,
		http.MethodPost,
		path,
		nil,
		contract.TerminalAnswerInputRequest{
			Credential: &contract.CredentialRef{Ref: ref},
		},
		&response,
	); err != nil {
		return err
	}
	if !response.Delivered || !response.Redacted {
		return terminalInvalidRequest("The terminal did not confirm credential delivery.", nil)
	}
	return nil
}

func requireTerminalCredentials(ctx context.Context, client TerminalAgentClient) (terminalCredentialClient, error) {
	target, ok := client.(terminalCredentialClient)
	if ok {
		supported, err := target.terminalCredentialCapability(ctx)
		if err != nil {
			return nil, err
		}
		if supported {
			return target, nil
		}
	}
	return nil, newTerminalTransportError(
		credential.ErrUnsupported.Code,
		"This computer has an older CompozyOS. Update it. The CLI did not send the command or read stdin.",
		credential.ErrUnsupported,
	)
}

func terminalBindingError() error {
	return newTerminalTransportError(
		credential.ErrBindingInvalid.Code,
		terminalpkg.CredentialMessage(credential.ErrBindingInvalid),
		credential.ErrBindingInvalid,
	)
}

func terminalCredentialFields(
	cmd *cobra.Command,
	client TerminalAgentClient,
	bindings, stdin []string,
) ([]contract.CredentialBinding, error) {
	if !cmd.Flags().Changed("credential") && !cmd.Flags().Changed("credential-stdin") {
		return nil, nil
	}
	if _, err := requireTerminalCredentials(cmd.Context(), client); err != nil {
		return nil, err
	}
	fields := make([]contract.CredentialBinding, 0, len(bindings)+len(stdin))
	for _, binding := range bindings {
		name, ref, ok := strings.Cut(binding, "=")
		if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(ref) == "" {
			return nil, terminalBindingError()
		}
		fields = append(fields, contract.CredentialBinding{Ref: ref, Env: name})
	}
	if len(stdin) > 1 {
		return nil, terminalBindingError()
	}
	for _, ref := range stdin {
		if strings.TrimSpace(ref) == "" {
			return nil, terminalBindingError()
		}
		fields = append(fields, contract.CredentialBinding{Ref: ref, Stdin: true})
	}
	return fields, nil
}

func respondWithTerminalCredential(
	cmd *cobra.Command,
	client TerminalAgentClient,
	workspace, id, requestID string,
	refs []string,
) error {
	target, err := requireTerminalCredentials(cmd.Context(), client)
	if err != nil {
		return err
	}
	if len(refs) != 1 || strings.TrimSpace(refs[0]) == "" || cmd.Flags().Changed("reject") ||
		cmd.Flags().Changed("reason") {
		return terminalBindingError()
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		requests, err := client.ListTerminalInputRequests(
			cmd.Context(),
			workspace,
			TerminalInputRequestQuery{TerminalID: id},
		)
		if err != nil {
			return err
		}
		for _, p := range requests.Pending {
			if string(p.TerminalID) == id && p.Source == terminalpkg.InputSourceDetected {
				requestID = string(p.ID)
				break
			}
		}
		if requestID == "" {
			return newTerminalTransportError(
				credential.ErrPromptMissing.Code,
				terminalpkg.CredentialMessage(credential.ErrPromptMissing),
				credential.ErrPromptMissing,
			)
		}
	}
	if err := target.answerTerminalCredential(cmd.Context(), workspace, id, requestID, refs[0]); err != nil {
		return err
	}
	return writeCommandOutput(cmd, outputBundle{
		jsonValue: map[string]any{
			terminalRequestIDKey: requestID,
			cliOutcomeKey:        terminalOutcomeAnswered,
			"delivered":          true,
			"redacted":           true,
		},
		human: func() (string, error) { return humanLabel("The terminal received the credential."), nil },
	})
}
