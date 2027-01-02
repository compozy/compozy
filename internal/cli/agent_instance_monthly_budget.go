package cli

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type monthlyBudgetClient interface {
	SetAgentInstanceMonthlyBudget(
		context.Context,
		string,
		contract.AgentInstanceMonthlyBudgetInput,
	) (contract.AgentInstanceResponse, error)
	ResumeGlobalMonthlyBudget(context.Context) (contract.GlobalMonthlyBudgetResponse, error)
}

func (c *daemonClient) SetAgentInstanceMonthlyBudget(
	ctx context.Context,
	id string,
	input contract.AgentInstanceMonthlyBudgetInput,
) (contract.AgentInstanceResponse, error) {
	var result contract.AgentInstanceResponse
	err := c.doJSON(
		ctx,
		http.MethodPatch,
		"/api/agent-instances/"+url.PathEscape(id),
		nil,
		contract.AgentInstanceUpdateRequest{MonthlyBudget: &input},
		&result,
	)
	return result, err
}

func (c *daemonClient) ResumeGlobalMonthlyBudget(ctx context.Context) (contract.GlobalMonthlyBudgetResponse, error) {
	var result contract.GlobalMonthlyBudgetResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent-instances/monthly-budget/resume", nil, nil, &result)
	return result, err
}

func monthlyBudgetRequested(cmd *cobra.Command) bool {
	return cmd.Flags().Changed("monthly-tokens") || cmd.Flags().Changed("monthly-usd")
}

func (options agentInstanceOptions) validateMonthlyBudget(cmd *cobra.Command) error {
	if options.resumeAll || !monthlyBudgetRequested(cmd) {
		return nil
	}
	flags := cmd.Flags()
	if flags.Changed("tokens") || flags.Changed("usd") || flags.Changed("clear") {
		return withCommandExitCode(2, cliErrorf("Set daily and monthly limits in separate commands."))
	}
	input := options.monthly
	if input.Tokens < 0 || input.USD < 0 || math.IsNaN(input.USD) || math.IsInf(input.USD, 0) {
		return withCommandExitCode(2, cliErrorf("Monthly limits must be finite and nonnegative."))
	}
	return nil
}

func (options agentInstanceOptions) updateMonthlyBudget(cmd *cobra.Command, base any, id string) error {
	client, ok := base.(monthlyBudgetClient)
	if !ok {
		return cliErrorf("The monthly budget service is unavailable.")
	}
	result, err := client.SetAgentInstanceMonthlyBudget(cmd.Context(), id, options.monthly)
	if err != nil {
		return err
	}
	return writeInstanceOutput(cmd, result, instanceText(&result.Instance))
}

func resumeAllAgentBudgets(cmd *cobra.Command, base any, action string) error {
	flags := cmd.Flags()
	if action != agentInstanceResumeAction || flags.Changed(workspaceSkillSource) || flags.Changed("global") ||
		flags.Changed("tokens") ||
		flags.Changed("usd") ||
		flags.Changed("clear") ||
		monthlyBudgetRequested(cmd) {
		return withCommandExitCode(2, cliErrorf("Use budget resume --all-agents without workspace or limit flags."))
	}
	client, ok := base.(monthlyBudgetClient)
	if !ok {
		return cliErrorf("The monthly budget service is unavailable.")
	}
	result, err := client.ResumeGlobalMonthlyBudget(cmd.Context())
	if err != nil {
		return err
	}
	return writeInstanceResult(
		cmd,
		result,
		func() string { return monthlyBudgetText(&result.GlobalMonthlyBudget, true) },
	)
}

func monthlyBudgetText(b *contract.AgentInstanceMonthlyBudget, global bool) string {
	if b == nil {
		return ""
	}
	label := humanLabel("Monthly budget")
	if global {
		label = humanLabel("Monthly budget for all agents")
	}
	var values []string
	if b.Tokens > 0 {
		values = append(
			values,
			fmt.Sprintf(humanLabel("%s of %s tokens"), humanNumber(b.UsedTokens), humanNumber(b.Tokens)),
		)
	}
	if b.USD > 0 {
		format := func(n float64) string { return instanceBudgetUSD(strconv.FormatFloat(n, 'f', -1, 64)) }
		amount := format(b.UsedUSD)
		if b.HasUnpricedUsage {
			amount = fmt.Sprintf(humanLabel("at least %s"), amount)
		}
		values = append(values, fmt.Sprintf(humanLabel("%s of %s"), amount, format(b.USD)))
	}
	if b.Paused {
		values = append(values, humanLabel("Autonomous work paused"))
	} else if b.Resumed {
		values = append(values, humanLabel("Autonomous work resumed"))
	}
	if len(values) == 0 {
		values = append(values, humanLabel("No monthly limit"))
	}
	return fmt.Sprintf("%s (%s)\t%s\n", label, b.Month, strings.Join(values, " / "))
}
