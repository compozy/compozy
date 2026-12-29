package cli

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

// updateBudget is an explicit full replacement. Reading an old pair of limits
// and writing it back after changing one field would silently discard another
// operator's concurrent change. Require both flags, including 'off' for a
// dimension that must remain unlimited; --clear removes both.
func (options agentInstanceOptions) updateBudget(
	cmd *cobra.Command, base any, id string,
) error {
	if cmd.Flags().Changed("monthly-tokens") || cmd.Flags().Changed("monthly-usd") {
		return options.updateMonthlyBudget(cmd, base, id)
	}
	setTokens, setUSD := cmd.Flags().Changed("tokens"), cmd.Flags().Changed("usd")
	if options.clearBudget && (setTokens || setUSD) {
		return cliErrorf("cli: cannot combine --clear with --tokens or --usd")
	}
	if !options.clearBudget && (!setTokens || !setUSD) {
		return cliErrorf("cli: specify both --tokens and --usd (use 'off' for an unlimited dimension), or --clear")
	}
	budgetClient, ok := base.(agentInstanceBudgetClient)
	if !ok {
		return cliErrorf("cli: instance daily budget settings unavailable")
	}
	var input contract.AgentInstanceDailyBudgetInput
	if !options.clearBudget {
		if setTokens {
			value := strings.TrimSpace(options.budgetTokens)
			if strings.EqualFold(value, "off") {
				input.Tokens = nil
			} else {
				limit, err := strconv.ParseInt(value, 10, 64)
				if err != nil || limit < 0 {
					return cliErrorf("cli: --tokens must be a non-negative integer or 'off'")
				}
				input.Tokens = &limit
			}
		}
		if setUSD {
			value := strings.TrimSpace(options.budgetUSD)
			if strings.EqualFold(value, "off") {
				input.USD = nil
			} else {
				limit, err := strconv.ParseFloat(value, 64)
				if err != nil || limit < 0 || math.IsNaN(limit) || math.IsInf(limit, 0) {
					return cliErrorf("cli: invalid USD cap; use a finite non-negative number or 'off'")
				}
				input.USD = &limit
			}
		}
	}
	result, err := budgetClient.SetAgentInstanceDailyBudget(cmd.Context(), id, input)
	if err != nil {
		return err
	}
	return writeInstanceOutput(cmd, result, instanceText(result.Instance))
}

func instanceBudgetText(
	limits *contract.AgentInstanceDailyBudgetLimits,
	usage *contract.AgentInstanceDailyBudgetUsage,
) string {
	if limits == nil {
		return ""
	}
	tokens := humanLabel("unlimited tokens")
	if limits.Tokens != nil {
		tokens = humanQuantity(*limits.Tokens, "1 token", "%s tokens")
	}
	cost := humanLabel("$unlimited estimated USD")
	if limits.USD != nil {
		cost = instanceBudgetUSD(strconv.FormatFloat(*limits.USD, 'f', -1, 64))
	}
	result := fmt.Sprintf(humanLabel("Daily budget: %s / %s\n"), tokens, cost)
	if usage == nil {
		return result
	}
	day := humanDateOnly(usage.Day)
	result += fmt.Sprintf(humanLabel("Today (%s): %s / %s"), day,
		humanQuantity(usage.Tokens, "1 token", "%s tokens"), instanceBudgetUSD(usage.KnownUSD))
	if usage.HasUnpricedUsage {
		result += humanLabel(" (some usage unpriced)")
	}
	return result + "\n"
}

func instanceBudgetUSD(value string) string {
	if usePortuguese() {
		value = portugueseAmount(value)
	}
	return fmt.Sprintf(humanLabel("$%s estimated USD"), value)
}
