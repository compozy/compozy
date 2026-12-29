package cli

import (
	"encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

type computerPromptInput struct {
	Computer       string                                  `json:"computer"`
	SessionID      string                                  `json:"session_id"`
	Message        string                                  `json:"message"`
	MessageID      string                                  `json:"message_id"`
	IdempotencyKey string                                  `json:"idempotency_key"`
	Mode           contract.PromptMode                     `json:"mode,omitempty"`
	ExpectedTurnID string                                  `json:"expected_turn_id,omitempty"`
	Runtime        *contract.PromptRuntimeSelectionPayload `json:"runtime,omitzero"`
	Attachments    []string                                `json:"attachments,omitempty"`
	InReplyTo      string                                  `json:"in_reply_to,omitempty"`
	Supersede      bool                                    `json:"supersede,omitzero"`
}

func (flags *sessionPromptCommandFlags) promptClient(
	cmd *cobra.Command, deps commandDeps,
) (DaemonClient, string, error) {
	var computer string
	if deps.computerTarget != nil && agentIdentityEnvironmentPresent(deps) {
		if target, selected := deps.computerTarget(); selected {
			caller := agentCredentialsFromEnv(deps)
			if caller.SessionID == "" {
				return nil, "", errFromSessionAutoOutsideSession
			}
			from := strings.TrimSpace(flags.fromSession)
			if from != "" && from != fromSessionAuto && from != caller.SessionID {
				return nil, "", cliErrorf("cli: with --computer, omit --from-session or use --from-session auto")
			}
			// The local daemon checks the caller and forwards the tool. The operator bridge cannot do this.
			computer = target
			deps.computerTarget = nil
		}
	}
	if computer == "" && flags.steer &&
		(cmd.Flags().Changed(fromSessionFlagName) || cmd.Flags().Changed("in-reply-to") || flags.supersede) {
		return nil, "", cliErrorf("cli: --from-session, --in-reply-to, and --supersede apply only to submitted prompts")
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, "", err
	}
	if err := prepareProfileReadSelection(cmd, deps, optionalProfileResolutionClient(client), client); err != nil {
		return nil, "", err
	}
	return client, computer, nil
}

func (flags *sessionPromptCommandFlags) invokeComputerPrompt(
	cmd *cobra.Command, deps commandDeps, client toolInvocationClient, computer string, args []string,
	runtime *contract.PromptRuntimeSelectionPayload, messageID, idempotencyKey string,
) error {
	input := computerPromptInput{
		Computer: computer, SessionID: args[0], Message: args[1], MessageID: messageID, IdempotencyKey: idempotencyKey,
		ExpectedTurnID: strings.TrimSpace(flags.expectedTurnID), Runtime: runtime, Attachments: flags.attachmentPaths,
		InReplyTo: strings.TrimSpace(flags.inReplyTo), Supersede: flags.supersede,
	}
	switch {
	case flags.queue:
		input.Mode = contract.PromptModeQueue
	case flags.interrupt:
		input.Mode = contract.PromptModeInterrupt
	case flags.steer:
		input.Mode = contract.PromptModeSteer
	}
	body, err := json.Marshal(input)
	if err != nil {
		return wrapCLIError("cli: encode the session prompt", err)
	}
	caller := agentCredentialsFromEnv(deps)
	ctx := withClientAgentCredentials(withClientAgentShell(cmd.Context(), deps), caller)
	response, err := client.InvokeTool(ctx, toolspkg.ToolIDSessionPrompt.String(), ToolInvokeRequest{
		SessionID: caller.SessionID, AgentName: caller.AgentName, Input: body,
	})
	if err != nil {
		return err
	}
	var record SessionPromptRecord
	if err := json.Unmarshal(response.Result.Structured, &record); err != nil {
		return wrapCLIError("cli: decode the session prompt result", err)
	}
	if record.Prompt.Status == "" {
		return cliErrorf("cli: the session prompt result has no status")
	}
	// The target scopes both IDs to the sender. A retry must use the pair from this shell.
	if record.Prompt.MessageID != messageID || record.Prompt.IdempotencyKey != idempotencyKey {
		record.TargetMessageID, record.TargetIdempotencyKey = record.Prompt.MessageID, record.Prompt.IdempotencyKey
		record.Prompt.MessageID, record.Prompt.IdempotencyKey = messageID, idempotencyKey
	}
	return writeCommandOutput(cmd, sessionPromptCommandBundle(record, deps.computerTarget))
}
