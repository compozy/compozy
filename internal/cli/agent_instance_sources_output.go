package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/heartbeat"
	sourcepkg "github.com/compozy/compozy/internal/heartbeat/source"
)

func sourceItemCount(n int64) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf(humanLabel("%s items"), humanNumber(n))
}

func instanceSourcesText(instance contract.AgentInstancePayload) string {
	if len(instance.Sources) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(humanLabel("Sources\n"))
	for _, source := range instance.Sources {
		fmt.Fprintf(&b, "  %s  %s  %s", source.ID, instanceSourceRef(source), humanLabel(source.Status))
		if source.Error != nil {
			fmt.Fprintf(&b, "  %s", heartbeatSourceErrorText(source.Error))
			if source.FailureStreak > 0 {
				b.WriteString(humanQuantity(source.FailureStreak, " (1 in a row)", " (%s in a row)"))
			}
		} else if source.Status == "ok" {
			fmt.Fprintf(&b, "  %s", sourceItemCount(source.LastItemCount))
			if polled, err := time.Parse(time.RFC3339, source.LastPolledAt); err == nil {
				fmt.Fprintf(&b, humanLabel("  polled %s"), polled.Format(cliClockLayout))
			}
		}
		for _, warning := range source.Warnings {
			fmt.Fprintf(&b, "  %s", warning)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func instanceSourceRef(source heartbeat.HeartbeatSourceStatus) string {
	if source.Script != "" {
		return "script " + source.Script
	}
	return source.Kind
}

func instanceCheckText(
	result contract.AgentInstanceCheckResponse,
	target string,
	states []heartbeat.HeartbeatSourceStatus,
) string {
	if result.Gate == "source_poll_in_flight" {
		return fmt.Sprintf(
			humanLabel("Not started: a source check is already running for %s (source_poll_in_flight)\n"),
			target,
		)
	}
	var b strings.Builder
	if len(result.Sources) == 0 {
		gate := humanLabel(result.Gate)
		if gate != result.Gate {
			gate += " (" + result.Gate + ")"
		}
		fmt.Fprintf(&b, "%s%s\n", gate, result.OccurrenceID)
	} else {
		wouldRun := "no"
		if result.Gate == "would_run" || result.OccurrenceID != "" {
			wouldRun = yesFlagName
		}
		fmt.Fprintf(&b, humanLabel("Would run: %s\nSources:\n"), humanLabel(wouldRun))
		refs := make(map[string]string, len(states))
		for _, state := range states {
			refs[state.ID] = instanceSourceRef(state)
		}
		for _, source := range result.Sources {
			fmt.Fprintf(
				&b,
				"  %s  %s  %s  %s  (%s ms)\n",
				source.ID,
				refs[source.ID],
				humanLabel(source.Result),
				sourceItemCount(int64(source.Items)),
				humanNumber(source.DurationMS),
			)
			if source.Error != nil {
				fmt.Fprintf(&b, "    %s\n", heartbeatSourceErrorText(source.Error))
			}
		}
		b.WriteString(humanLabel("Digest:\n"))
	}
	for _, item := range result.Digest {
		fmt.Fprintf(&b, "  %s  %s\n", item.Key, item.Summary)
	}
	if len(result.Cases) > 0 {
		b.WriteString("\n" + sourceCasesTable(result.Cases))
	}
	return b.String()
}

// sourceCasesTable shows how the items of a dry run group into cases.
func sourceCasesTable(items []heartbeat.SourceCase) string {
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		key, target := item.CaseKey, humanLabel("new")
		if key == "" {
			key = humanLabel("none")
		}
		if item.NewCase > 0 {
			target += " " + humanNumber(int64(item.NewCase))
		}
		if item.CaseID != "" {
			target = item.CaseID + " (" + humanLabel("existing") + ")"
		}
		rows = append(rows, []string{item.SourceID, item.ItemKey, key, target})
	}
	return humanColumns([]string{cliSourceHeader, cliItemHeader, "CASE KEY", "CASE"}, rows)
}

// Only exact daemon code and detail pairs are localized. Script stderr stays intact.
func heartbeatSourceErrorText(failure *sourcepkg.Error) string {
	if usePortuguese() {
		if detail, ok := portugueseOutput()[failure.Error()]; ok {
			return string(failure.Code) + ": " + detail
		}
	}
	return failure.Error()
}
