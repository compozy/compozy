package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type agentReadModelsClient interface {
	AgentActivity(context.Context, string, int) (agentinstance.Activity, error)
	InstanceAway(context.Context, string) (contract.AgentInstanceAwayResponse, error)
	InstanceSeen(context.Context, string) (contract.AgentInstanceSeenResponse, error)
	InstanceCheckIns(context.Context, string, url.Values) (contract.AgentInstanceCheckInsResponse, error)
}

var _ agentReadModelsClient = (*daemonClient)(nil)

func (c *daemonClient) AgentActivity(ctx context.Context, name string, days int) (agentinstance.Activity, error) {
	var result agentinstance.Activity
	err := c.doJSON(
		ctx,
		http.MethodGet,
		"/api/agents/"+url.PathEscape(name)+"/activity",
		url.Values{"days": {strconv.Itoa(days)}},
		nil,
		&result,
	)
	return result, err
}
func (c *daemonClient) InstanceAway(ctx context.Context, id string) (contract.AgentInstanceAwayResponse, error) {
	var result contract.AgentInstanceAwayResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-instances/"+url.PathEscape(id)+"/away", nil, nil, &result)
	return result, err
}
func (c *daemonClient) InstanceSeen(ctx context.Context, id string) (contract.AgentInstanceSeenResponse, error) {
	var result contract.AgentInstanceSeenResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent-instances/"+url.PathEscape(id)+"/away", nil, nil, &result)
	return result, err
}

func (c *daemonClient) InstanceCheckIns(
	ctx context.Context,
	id string,
	query url.Values,
) (contract.AgentInstanceCheckInsResponse, error) {
	var result contract.AgentInstanceCheckInsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-instances/"+url.PathEscape(id)+"/check-ins", query, nil, &result)
	return result, err
}

func newAgentActivityCommand(deps commandDeps) *cobra.Command {
	var days int
	cmd := &cobra.Command{Use: "activity <agent>", Short: "Show agent activity", Args: exactOneNonBlankArg()}
	cmd.Flags().IntVar(&days, "days", 30, "Number of days (1-365)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if days < 1 || days > 365 {
			return cliErrorf("cli: --days must be from 1 to 365")
		}
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(agentReadModelsClient)
		if !ok {
			return cliErrorf("cli: agent activity unavailable")
		}
		result, err := client.AgentActivity(cmd.Context(), args[0], days)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string {
			return fmt.Sprintf(
				humanLabel("Projects: %s\nReport days: %s\n"),
				OutputHuman.count(len(result.CostByProject)),
				OutputHuman.count(len(result.ReportsByDay)),
			)
		})
	}
	return cmd
}

func writeInstanceRead(cmd *cobra.Command, base any, action, id string, query url.Values) error {
	client, ok := base.(agentReadModelsClient)
	if !ok {
		return cliErrorf("cli: instance reads unavailable")
	}
	switch action {
	case agentInstanceAwayAction:
		result, err := client.InstanceAway(cmd.Context(), id)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string {
			return fmt.Sprintf(
				humanLabel("Quiet check-ins: %s\nReports: %s\n"),
				OutputHuman.count(result.QuietCheckIns),
				OutputHuman.count(len(result.Reports)),
			)
		})
	case agentInstanceMarkSeenAction:
		result, err := client.InstanceSeen(cmd.Context(), id)
		if err != nil {
			return err
		}
		return writeInstanceOutput(cmd, result, humanLabel("Instance marked as seen.\n"))
	default:
		result, err := client.InstanceCheckIns(cmd.Context(), id, query)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return instanceCheckInsText(result) })
	}
}

func instanceCheckInsText(result contract.AgentInstanceCheckInsResponse) string {
	var text strings.Builder
	fmt.Fprintln(&text, humanLabel("WHEN\tOUTCOME\tTOOLS\tPROPOSALS"))
	for _, check := range result.CheckIns {
		var writes, denied, failures int64
		for _, call := range check.ToolCalls {
			if call.Access == "write" && call.Decision == "allowed" {
				writes++
			}
			if call.Decision == "allowed" && call.Outcome == automationErrorKey {
				failures++
			}
			if call.Decision == "denied" {
				denied++
			}
		}
		fmt.Fprintf(
			&text,
			"%s\t%s\t%s (%s, %s)\t%s, %s\n",
			humanTimestamp(check.CreatedAt),
			humanCheckResult(check.Result),
			OutputHuman.count(len(check.ToolCalls)),
			humanQuantity(writes, "1 write", "%s writes"),
			humanQuantity(denied, "1 denied", "%s denied"),
			humanQuantity(check.Proposals.AutoAccepted, "1 auto-accepted", "%s auto-accepted"),
			fmt.Sprintf(humanLabel("%s waiting"), humanNumber(check.Proposals.Waiting)),
		)
		for _, d := range check.Proposals.Dispositions {
			fmt.Fprintf(
				&text,
				humanLabel("  Proposal %s %s\n"),
				OutputHuman.count(d.ProposalIndex+1),
				proposalDispositionText(d),
			)
		}
		fmt.Fprintf(&text, "  %s\n", humanQuantity(failures, "1 error", "%s errors"))
		text.WriteString(readAuditText(check.ReadAudit, check.ToolCalls))
	}
	return text.String()
}
