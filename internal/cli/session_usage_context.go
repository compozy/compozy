package cli

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func sessionContextHuman(value contract.SessionContextPayload) string {
	if (value.State == "" || value.State == contract.SessionContextStateUnknown) && value.Injected == nil &&
		value.ClearedBy == nil {
		return ""
	}
	rows := []keyValue{{Label: authoredContextStateValue, Value: humanLabel(string(value.State))}}
	if value.ClearedBy != nil {
		rows = append(rows, keyValue{
			Label: "Cleared By",
			Value: fmt.Sprintf(humanLabel("%s · seq %d"), value.ClearedBy.CompactionID, value.ClearedBy.Sequence),
		})
	}
	if value.Used != nil {
		used := humanTokenCount(value.Used)
		if value.Size != nil {
			used += " / " + humanTokenCount(value.Size)
		}
		if value.Ratio != nil {
			used += fmt.Sprintf(" (%.0f%%)", *value.Ratio*100)
		}
		rows = append(rows, keyValue{Label: "Used", Value: used})
	}
	if value.SizeSource != "" {
		rows = append(rows, keyValue{Label: "Window Source", Value: humanLabel(value.SizeSource)})
	}
	if value.ReportedAt != nil {
		rows = append(
			rows,
			keyValue{
				Label: "Reported",
				Value: fmt.Sprintf(
					humanLabel("%s · seq %s · %s"),
					value.ReportedTurnID,
					formatInt64Ptr(value.Sequence),
					value.ReportedAt.Format(humanLabel("2006-01-02 15:04:05")),
				),
			},
		)
	}
	if value.Stale != nil && *value.Stale {
		rows = append(rows, keyValue{Label: "Freshness", Value: humanLabel("stale · as of ") + value.ReportedTurnID})
	}
	if value.Injected != nil {
		rows = append(
			rows,
			keyValue{
				Label: "CompozyOS Sent",
				Value: fmt.Sprintf(
					"≈ %s (%s)",
					humanNumber(value.Injected.Tokens),
					humanLabel(value.Injected.Estimate),
				),
			},
		)
		for _, row := range value.Injected.Rows {
			rows = append(
				rows,
				keyValue{Label: "  " + humanLabel(cmp.Or(row.Label, row.Key)), Value: sessionContextRowHuman(row)},
			)
		}
	}
	return renderHumanSection("Context", rows)
}

func sessionContextRowHuman(row contract.SessionContextRowPayload) string {
	quantity := humanNumber(row.Bytes) + " B"
	if row.Tokens != nil {
		quantity = "≈ " + humanTokenCount(row.Tokens)
	}
	pieces := []string{quantity, row.DeliveredTurnID}
	if row.OwnerKind == "startup_opaque" {
		pieces = append(pieces, humanLabel("included in the startup prompt"))
	}
	if row.Name != "" {
		pieces = append(pieces, row.Name)
	}
	if row.Kind == "binary" {
		pieces = append(pieces, humanLabel("binary, no estimate"))
	}
	if row.Delivery != "" {
		pieces = append(pieces, humanLabel(row.Delivery))
	}
	if row.Unchanged {
		pieces = append(
			pieces,
			fmt.Sprintf(humanLabel("unchanged since %s (last seen %s)"), row.DeliveredTurnID, row.LastSeenTurnID),
		)
	}
	if row.Stale {
		pieces = append(pieces, humanLabel("may have been summarized"))
	}
	return strings.Join(pieces, " · ")
}

func sessionUsageToon(record SessionUsageRecord, cost string) string {
	value := record.Context
	fields := []string{
		cliInputTokensKey,
		cliOutputTokensKey,
		"total_tokens",
		"total_cost",
		"cost_status",
		"cost_source",
		"turn_count",
		"cache_read_tokens",
		"cache_write_tokens",
		"context_state",
		sessionContextUsedKey,
		sessionContextSizeKey,
		"context_ratio",
		"context_size_source",
		"context_stale",
		"context_sequence",
		"context_reported_turn_id",
		"context_reported_at",
		"injected_estimate",
		"injected_tokens",
		"injected_stale",
		"cost_amount",
		sessionCostCurrencyKey,
	}
	injectedTokens, injectedStale, estimate, reportedAt := "", "", "", ""
	if value.ReportedAt != nil {
		reportedAt = value.ReportedAt.Format(time.RFC3339Nano)
	}
	if value.Injected != nil {
		estimate = value.Injected.Estimate
		injectedTokens = strconv.FormatInt(value.Injected.Tokens, 10)
		injectedStale = strconv.FormatBool(value.Injected.Stale)
	}
	stale := ""
	if value.Stale != nil {
		stale = strconv.FormatBool(*value.Stale)
	}
	values := []string{
		formatInt64Ptr(record.InputTokens),
		formatInt64Ptr(record.OutputTokens),
		formatInt64Ptr(record.TotalTokens),
		cost,
		string(record.CostStatus),
		string(record.CostSource),
		strconv.FormatInt(record.TurnCount, 10),
		formatInt64Ptr(record.CacheReadTokens),
		formatInt64Ptr(record.CacheWriteTokens),
		string(value.State),
		formatInt64Ptr(value.Used),
		formatInt64Ptr(value.Size),
		formatFloat64Ptr(value.Ratio),
		value.SizeSource,
		stale,
		formatInt64Ptr(value.Sequence),
		value.ReportedTurnID,
		reportedAt,
		estimate,
		injectedTokens,
		injectedStale,
		formatFloat64Ptr(record.TotalCost),
		record.CostCurrency,
	}
	if value.ClearedBy != nil {
		fields = append(fields, "context_cleared_by_compaction_id", "context_cleared_by_sequence")
		values = append(values, value.ClearedBy.CompactionID, strconv.FormatInt(value.ClearedBy.Sequence, 10))
	}
	return renderHumanBlocks(renderToonObject("session_usage", fields, values), sessionContextRowsToon(value.Injected))
}
