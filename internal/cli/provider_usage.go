package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/spf13/cobra"
)

const providerUsageExperimental = "Experimental: provider usage output may change."

func newProviderUsageCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Inspect provider usage (experimental)",
		Long:  "Read and refresh profile-scoped provider usage.\n\n" + providerUsageExperimental,
	}
	cmd.AddCommand(newProviderUsageAction(deps, false), newProviderUsageAction(deps, true))
	return cmd
}

type providerUsageActionFlags struct {
	refresh      bool
	maxAge       time.Duration
	wait         time.Duration
	accounts     bool
	showAccounts bool
}

func newProviderUsageAction(deps commandDeps, refresh bool) *cobra.Command {
	action := agentListKey
	if refresh {
		action = cliRefreshAction
	}
	flags := providerUsageActionFlags{refresh: refresh, wait: 15 * time.Second}
	cmd := &cobra.Command{
		Use:   action + " [provider]",
		Short: strings.ToUpper(action[:1]) + action[1:] + " provider usage (experimental)",
		Args:  optionalProviderArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProviderUsageAction(cmd, deps, args, flags)
		},
	}
	if refresh {
		cmd.Flags().DurationVar(&flags.maxAge, "max-age", 0, "Minimum age since a successful collection")
		cmd.Flags().DurationVar(&flags.wait, "wait", 15*time.Second, "Wait for results (0s–30s)")
	} else {
		cmd.Flags().BoolVar(&flags.accounts, "accounts", false, "Show per-account limits for pooled providers")
		cmd.Flags().BoolVar(&flags.showAccounts, "show-accounts", false, "Show full account names for local operators")
	}
	return cmd
}

func runProviderUsageAction(
	cmd *cobra.Command, deps commandDeps, args []string, flags providerUsageActionFlags,
) error {
	if flags.wait < 0 || flags.wait > 30*time.Second {
		return &providerUsageCommandError{
			payload: contract.ErrorPayload{Error: "--wait must be between 0s and 30s", Code: "invalid_request"},
		}
	}
	if flags.maxAge < 0 {
		return &providerUsageCommandError{
			payload: contract.ErrorPayload{Error: "--max-age must be ≥ 0s", Code: "invalid_request"},
		}
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	usage, ok := client.(ProviderUsageClient)
	if !ok {
		return cliErrorf("provider usage client is unavailable")
	}
	provider := providerArgValue(args)
	var envelope contract.ProviderUsageEnvelope
	if flags.refresh {
		waitMS := flags.wait.Milliseconds()
		input := contract.ProviderUsageRefreshRequest{
			Intent:        "explicit",
			WaitMS:        &waitMS,
			MaxAgeSeconds: int64(flags.maxAge / time.Second),
		}
		if provider != "" {
			input.ProviderIDs = []string{provider}
		}
		envelope, err = usage.RefreshProviderUsage(cmd.Context(), input)
	} else {
		envelope, err = usage.ListProviderUsage(
			cmd.Context(),
			provider,
			ProviderUsageListOptions{ShowAccounts: flags.showAccounts},
		)
	}
	if err != nil {
		return providerUsageCLIError(err)
	}
	if flags.refresh && provider != "" {
		envelope.Targets = slices.DeleteFunc(envelope.Targets, func(target contract.ProviderUsageTarget) bool {
			return target.ProviderID != provider
		})
		envelope.Tray = nil
	}
	return writeCommandOutput(
		cmd,
		outputBundle{
			jsonValue: envelope,
			human: func() (string, error) {
				if !flags.refresh && flags.accounts {
					return renderProviderUsageAccounts(envelope, time.Now(), flags.showAccounts), nil
				}
				return renderProviderUsage(envelope, time.Now()), nil
			},
		},
	)
}

func renderProviderUsage(envelope contract.ProviderUsageEnvelope, now time.Time) string {
	if !envelope.Enabled {
		return humanLabel(
			"Provider usage is turned off. Enable it with: compozy config set provider_usage.enabled true",
		)
	}
	_, headers := humanTableLabels(
		"",
		[]string{cliProviderHeader, "STATUS", "TIGHTEST WINDOW", "USED", "RESETS IN", cliUpdatedHeader},
	)
	rows := [][]string{headers}
	for _, target := range envelope.Targets {
		status := target.Status
		if target.Refreshing {
			status = "refreshing"
		}
		row := []string{target.ProviderName, humanState("provider_usage.", status), "—", "—", "—", "—"}
		tightest := providerUsageTightestWindow(target.Windows)
		if tightest != nil {
			row[2] = providerUsageWindowLabel(tightest)
			row[3] = fmt.Sprintf("%g%%", *tightest.UsedPercent)
			if usePortuguese() {
				row[3] = portugueseAmount(row[3])
			}
			if tightest.ResetsAt != nil {
				row[4] = providerUsageDuration(tightest.ResetsAt.Sub(now))
			} else if tightest.ResetText != "" {
				row[4] = tightest.ResetText
			}
		}
		if target.MeasuredAt != nil {
			row[5] = fmt.Sprintf(humanLabel("%s ago"), providerUsageDuration(now.Sub(*target.MeasuredAt)))
		}
		rows = append(rows, row)
	}
	var b strings.Builder
	widths := humanTableColumnWidths(rows)
	for _, row := range rows {
		writeHumanTableRow(&b, row, widths)
	}
	b.WriteByte('\n')
	for _, target := range envelope.Targets {
		writeProviderUsageDetail(&b, target)
	}
	b.WriteString(humanLabel(providerUsageExperimental))
	return b.String()
}

func renderProviderUsageAccounts(envelope contract.ProviderUsageEnvelope, now time.Time, showAccounts bool) string {
	if !envelope.Enabled {
		return humanLabel(
			"Provider usage is turned off. Enable it with: compozy config set provider_usage.enabled true",
		)
	}
	_, headers := humanTableLabels(
		"",
		[]string{cliProviderHeader, "ACCOUNT", "PLAN", cliStateHeader, "TIGHTEST LIMIT", "USED", "RESETS IN"},
	)
	rows := [][]string{headers}
	for _, target := range envelope.Targets {
		for _, account := range target.Accounts {
			row := []string{
				target.ProviderName,
				cmp.Or(account.Label, account.ID),
				cmp.Or(account.Plan, "—"),
				humanState("provider_usage_account.", account.State),
				"—",
				"—",
				"—",
			}
			tightest := providerUsageTightestWindow(account.Windows)
			if tightest != nil {
				row[4] = providerUsageWindowLabel(tightest)
				row[5] = fmt.Sprintf("%g%%", *tightest.UsedPercent)
				if usePortuguese() {
					row[5] = portugueseAmount(row[5])
				}
				switch {
				case tightest.ResetsAt != nil:
					row[6] = providerUsageDuration(tightest.ResetsAt.Sub(now))
				case tightest.ResetText != "":
					row[6] = tightest.ResetText
				case account.AvailableAt != nil:
					row[6] = providerUsageDuration(account.AvailableAt.Sub(now))
				}
			} else if account.AvailableAt != nil {
				row[6] = providerUsageDuration(account.AvailableAt.Sub(now))
			}
			rows = append(rows, row)
		}
	}
	var b strings.Builder
	widths := humanTableColumnWidths(rows)
	for _, row := range rows {
		writeHumanTableRow(&b, row, widths)
	}
	b.WriteByte('\n')
	for _, target := range envelope.Targets {
		writeProviderUsageDetail(&b, target)
	}
	if !showAccounts {
		b.WriteString(humanLabel("Names are hidden. Use --show-accounts to show them."))
		b.WriteByte('\n')
	}
	b.WriteString(humanLabel(providerUsageExperimental))
	return b.String()
}

func writeProviderUsageDetail(output *strings.Builder, target contract.ProviderUsageTarget) {
	if target.Error == nil {
		return
	}
	if target.Source != nil && target.Source.Kind == string(providerusage.SourceKindProviderProxy) &&
		target.Error.Message != "" {
		fmt.Fprintf(output, "%s: %s\n", target.ProviderName, providerUsageMessage(target.Error.Message))
		return
	}
	if target.ProviderID == "agy" {
		switch providerusage.ErrorCode(target.Error.Code) {
		case providerusage.ErrorCodeProviderUnavailable, providerusage.ErrorCodeKeychainReadTimeout:
			fmt.Fprintf(output, "%s: %s\n", target.ProviderName, providerUsageMessage(target.Error.Message))
		}
	}
	if compozyconfig.ProviderUsageKeychainProvider(target.ProviderID) &&
		target.Error.Action == string(providerusage.ActionAllowKeychain) {
		message := providerUsageMessage(cmp.Or(target.Error.Message, "Needs Keychain access"))
		fmt.Fprintf(output,
			humanLabel("%s: %s. Allow it with: compozy config set provider_usage.providers.%s.keychain_access true\n"),
			target.ProviderName, message, target.ProviderID)
	}
}

func providerUsageDuration(d time.Duration) string {
	if d < time.Minute {
		return humanLabel("<1m")
	}
	if d < time.Hour {
		return fmt.Sprintf(humanLabel("%dm"), int(d/time.Minute))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf(humanLabel("%dh %dm"), int(d/time.Hour), int(d/time.Minute)%60)
	}
	return fmt.Sprintf(humanLabel("%sd %dh"), humanNumber(int64(d/(24*time.Hour))), int(d/time.Hour)%24)
}

func providerUsageTightestWindow(windows []contract.ProviderUsageWindow) *contract.ProviderUsageWindow {
	var tightest *contract.ProviderUsageWindow
	for i := range windows {
		window := &windows[i]
		if window.UsedPercent == nil {
			continue
		}
		if tightest == nil || *window.UsedPercent > *tightest.UsedPercent ||
			(*window.UsedPercent == *tightest.UsedPercent && window.ResetsAt != nil &&
				(tightest.ResetsAt == nil || window.ResetsAt.Before(*tightest.ResetsAt))) {
			tightest = window
		}
	}
	return tightest
}

// Collectors can combine localized periods with unmodified provider and model names.
func providerUsageWindowLabel(window *contract.ProviderUsageWindow) string {
	if !usePortuguese() {
		return window.Label
	}
	switch providerusage.WindowKind(window.Kind) {
	case providerusage.WindowKindModel:
		if window.ID == "weekly_opus" || strings.HasSuffix(window.ID, ":weekly") ||
			strings.HasSuffix(window.ID, ":session") {
			if period, name, ok := strings.Cut(window.Label, " · "); ok {
				return providerUsagePeriod(period) + " · " + name
			}
		}
		return window.Label
	case providerusage.WindowKindOther:
		if window.ID == "pool" {
			if avail, rest, ok := strings.Cut(window.Label, " of "); ok {
				if total, ok := strings.CutSuffix(rest, " available"); ok {
					return fmt.Sprintf(humanLabel("%s of %s available"), avail, total)
				}
			}
			return window.Label
		}
		if !strings.HasPrefix(window.ID, "window:") {
			return window.Label
		}
	}
	if index := strings.LastIndex(window.Label, " · "); index >= 0 && strings.HasPrefix(window.ID, "bucket:") {
		start := index + len(" · ")
		return window.Label[:start] + providerUsagePeriod(window.Label[start:])
	}
	return providerUsagePeriod(window.Label)
}

func providerUsagePeriod(label string) string {
	if translated, ok := portugueseOutput()["usage_period."+label]; ok {
		return translated
	}
	return label
}
