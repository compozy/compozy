package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type agentQuietClient interface {
	InstanceQuietCheckIns(context.Context, url.Values) (contract.QuietCheckInsResponse, error)
}

var _ agentQuietClient = (*daemonClient)(nil)

func (c *daemonClient) InstanceQuietCheckIns(
	ctx context.Context,
	query url.Values,
) (contract.QuietCheckInsResponse, error) {
	var result contract.QuietCheckInsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-instances/quiet-check-ins", query, nil, &result)
	return result, err
}

func newAgentInstanceQuietCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   cliQuietKey,
		Short: "Read recorded quiet check-ins grouped by agent and reason",
		Args:  cobra.NoArgs,
	}
	for _, name := range []string{cliInstanceKey, workspaceSkillSource, cliSinceKey, cliUntilKey, cliReasonKey} {
		cmd.Flags().String(name, "", "Filter by "+name)
	}
	cmd.Flags().Lookup(cliSinceKey).Usage = "From a date, a time or a duration such as 24h"
	cmd.Flags().Lookup(cliUntilKey).Usage = "Before a date, a time or a duration such as 24h"
	cmd.Flags().Lookup(workspaceSkillSource).Usage = "Filter by workspace ID, name or path"
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		bindInstanceCaller(cmd, deps)
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(agentQuietClient)
		if !ok {
			return cliErrorf("cli: quiet check-ins unavailable")
		}
		query := url.Values{}
		for _, name := range []string{cliInstanceKey, workspaceSkillSource, cliSinceKey, cliUntilKey, cliReasonKey} {
			value, err := cmd.Flags().GetString(name)
			if err != nil {
				return err
			}
			value, err = checkInTimeFilter(name, value, deps.now)
			if err != nil {
				return err
			}
			if value != "" && name == workspaceSkillSource {
				resolved, err := resolveWorkspaceCandidate(cmd.Context(), cmd, base, value, workspaceResolutionFlag)
				if err != nil {
					return err
				}
				value = resolved.ID
			}
			if value != "" {
				query.Set(name, value)
			}
		}
		result, err := client.InstanceQuietCheckIns(cmd.Context(), query)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return instanceQuietText(result) })
	}
	return cmd
}

var quietReasonLabels = map[string]string{
	"source_failed":         "Source failed",
	"outside_active_window": "Outside active hours",
	"not_run":               "Did not run",
	"nothing_changed":       "Nothing changed",
	"nothing_found":         "Nothing found",
}

func instanceQuietText(result contract.QuietCheckInsResponse) string {
	var text strings.Builder
	fmt.Fprintln(&text, humanLabel("AGENT\tREASON\tCOUNT\tFIRST\tLAST\tSOURCES"))
	for _, group := range result.Groups {
		var sources []string
		for _, item := range group.Sources {
			if item.Error != nil {
				sources = append(sources, item.SourceID+": "+string(item.Error.Code))
			}
		}
		reason := humanLabel(
			quietReasonLabels[group.Reason],
		)
		if reason == "" {
			reason = group.Reason
		}
		if group.RawReason != "" {
			reason += ": " + group.RawReason
		}
		if group.Evidence == "unknown" {
			reason += " (" + humanLabel("Source results not recorded") + ")"
		}
		fmt.Fprintf(
			&text,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			group.AgentName,
			reason,
			humanNumber(group.Count),
			quietClock(group.FirstAt),
			quietClock(group.LastAt),
			strings.Join(sources, ", "),
		)
	}
	fmt.Fprintln(&text)
	if result.HistoryFrom != "" {
		fmt.Fprintf(&text, humanLabel("History starts on %s. "), quietHistoryDate(result.HistoryFrom))
	} else {
		fmt.Fprint(&text, humanLabel("No recorded heartbeats. "))
	}
	switch len(result.SourceFailures) {
	case 0:
		fmt.Fprint(&text, humanLabel("No source failed in this period."))
	case 1:
		fmt.Fprint(&text, humanLabel("1 source failed in this period."))
	default:
		fmt.Fprintf(
			&text,
			humanLabel("%s sources failed in this period."),
			OutputHuman.count(len(result.SourceFailures)),
		)
	}
	if result.UnknownTotal > 0 {
		fmt.Fprintf(&text, humanLabel(" Unrecorded source results: %s."), humanNumber(result.UnknownTotal))
	}
	fmt.Fprintln(&text)
	return text.String()
}

func checkInTimeFilter(name, value string, now func() time.Time) (string, error) {
	if name != cliSinceKey && name != cliUntilKey || value == "" {
		return value, nil
	}
	at, err := parseCheckInTime(value, now)
	if err != nil {
		return "", fmt.Errorf("--%s: %w", name, err)
	}
	if at.IsZero() {
		return "", nil
	}
	return at.UTC().Format(time.RFC3339Nano), nil
}

// parseCheckInTime also reads a plain date, as the start of that day where the operator is.
func parseCheckInTime(value string, now func() time.Time) (time.Time, error) {
	if day, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(value), time.Local); err == nil {
		return day.UTC(), nil
	}
	return parseSinceFlag(value, now)
}

func quietClock(raw string) string {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	return at.Local().Format(cliClockLayout)
}

func quietHistoryDate(raw string) string {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	if usePortuguese() {
		return at.Local().Format("02/01")
	}
	return at.Local().Format("02 Jan")
}
