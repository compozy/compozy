package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	proposalPick     = "pick"
	proposalSnooze   = "snooze"
	proposalDismiss  = "dismiss"
	proposalUnsnooze = "unsnooze"
)

type agentInstanceProposalClient interface {
	agentInstancesClient
	changeInstanceProposal(context.Context, string, string, string, any, any) error
}

func (c *daemonClient) changeInstanceProposal(
	ctx context.Context,
	id, report, verb string,
	request, response any,
) error {
	path := "/api/agent-instances/" + url.PathEscape(id) + "/reports/" + url.PathEscape(report) + "/" + verb
	return c.doJSON(ctx, http.MethodPost, path, nil, request, response)
}

func newAgentInstanceProposalCommand(deps commandDeps, verb, short string) *cobra.Command {
	var options agentInstanceOptions
	var until string
	cmd := &cobra.Command{
		Use: verb + " <agent-or-instance> <report-id> <n>", Short: short + " (1-based index)", Args: cobra.ExactArgs(3),
	}
	cmd.Flags().String(workspaceSkillSource, "", "Workspace ID, name, or path")
	cmd.Flags().BoolVar(&options.global, "global", false, "Use the global scope")
	cmd.MarkFlagsMutuallyExclusive("global", workspaceSkillSource)
	if verb == proposalSnooze {
		cmd.Flags().StringVar(&until, "until", "", "Required RFC3339 time in the next 90 days")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		// The local client does not send agent credentials.
		if agentIdentityEnvironmentPresent(deps) {
			if verb == proposalPick {
				return proposalInputError(
					agentinstance.ErrProposalPickOperatorOnly,
					"only the operator can pick a proposal",
				)
			}
			return proposalInputError(
				agentinstance.ErrDispositionOperatorOnly,
				"only the operator can change a proposal",
			)
		}
		index, err := strconv.Atoi(args[2])
		if err != nil || index < 1 {
			return proposalInputError(agentinstance.ErrProposalRange, "use a positive 1-based index")
		}
		if verb == proposalSnooze {
			if _, err := time.Parse(time.RFC3339Nano, until); err != nil {
				return proposalInputError(agentinstance.ErrInvalidSnoozeTime, "specify --until with an RFC3339 time")
			}
		}
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(agentInstanceProposalClient)
		if !ok {
			return errors.New("agent instance proposals unavailable")
		}
		query, err := options.query(cmd, deps, base, configShowKey)
		var id string
		if err == nil {
			id, err = resolveInstanceID(cmd, client, args[0], query.Get(workspaceSkillSource))
		}
		if err == nil {
			err = runProposalCommand(cmd, client, id, args[1], index, until)
		}
		if verb == proposalPick {
			return err
		}
		return withCommandExitCode(1, err)
	}
	return cmd
}

func proposalInputError(cause error, message string) error {
	return &daemonAPIError{payload: contract.ErrorPayload{Code: cause.Error(), Error: cause.Error() + ": " + message}}
}

func runProposalCommand(
	cmd *cobra.Command,
	client agentInstanceProposalClient,
	id, report string,
	index int,
	until string,
) error {
	verb := cmd.Name()
	request := contract.AgentInstancePickRequest{Proposal: new(index - 1)}
	switch verb {
	case proposalPick:
		var response contract.AgentInstancePickResponse
		if err := client.changeInstanceProposal(cmd.Context(), id, report, verb, request, &response); err != nil {
			return err
		}
		return writeInstanceOutput(cmd, response, fmt.Sprintf("Picked proposal %d (%s)\n", index, response.Pick.State))
	case proposalUnsnooze:
		var response contract.AgentInstanceUnsnoozeResponse
		if err := client.changeInstanceProposal(cmd.Context(), id, report, verb, request, &response); err != nil {
			return err
		}
		return writeInstanceOutput(
			cmd,
			response,
			fmt.Sprintf("Proposal %d snooze cleared: %t\n", index, response.Cleared),
		)
	default:
		var body any = request
		if verb == proposalSnooze {
			body = contract.AgentInstanceSnoozeRequest{Proposal: request.Proposal, Until: until}
		}
		var response contract.AgentInstanceDispositionResponse
		if err := client.changeInstanceProposal(cmd.Context(), id, report, verb, body, &response); err != nil {
			return err
		}
		state := proposalDispositionText(response.Disposition)
		return writeInstanceOutput(cmd, response, fmt.Sprintf("Proposal %d %s\n", index, state))
	}
}

func proposalDispositionText(d agentinstance.ProposalDisposition) string {
	state := string(d.State)
	if d.SnoozedUntil != nil {
		state += " until " + d.SnoozedUntil.Format(time.RFC3339Nano)
	}
	return state
}
