package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/modelcatalog"
)

const sequenceHeader = "SEQ"

func sessionUsageTurnsBundle(value contract.SessionUsageTurnsResponse) outputBundle {
	headers := []string{
		"TURN",
		sequenceHeader,
		"TIME",
		"USED / SIZE",
		"IN",
		"OUT",
		"CACHE R",
		"CACHE W",
		"COST",
		"COMPOZY",
	}
	return outputBundle{
		jsonValue: value,
		human: func() (string, error) {
			return renderHumanTable("Session Usage Turns", headers, sessionUsageTurnRows(value)), nil
		},
		toon: func() (string, error) { return sessionUsageTurnsToon(value) },
	}
}

func sessionUsageTurnRows(value contract.SessionUsageTurnsResponse) [][]string {
	type orderedRow struct {
		sequence int64
		values   []string
	}
	ordered := make([]orderedRow, 0, len(value.Turns)+len(value.Compactions))
	for _, turn := range value.Turns {
		row := sessionUsageTurnRow(turn)
		ordered = append(ordered, orderedRow{sequence: turn.Sequence, values: row})
	}
	for _, marker := range value.Compactions {
		description := fmt.Sprintf(humanLabel("Agent compaction · %s · %s · %s · %s / %s"),
			marker.CompactionID, humanLabel(marker.Trigger), humanLabel(marker.Status),
			humanTokenCount(marker.ContextUsed), humanTokenCount(marker.ContextSize))
		if marker.ContextAfter != nil {
			description += " → " + humanNumber(marker.ContextAfter.Used)
			if marker.ContextAfter.Size != nil {
				description += " / " + humanTokenCount(marker.ContextAfter.Size)
			}
		}
		ordered = append(
			ordered,
			orderedRow{
				sequence: marker.Sequence,
				values: []string{
					marker.TurnID,
					strconv.FormatInt(marker.Sequence, 10),
					marker.At.Format("15:04:05"),
					description,
					"",
					"",
					"",
					"",
					"",
					"",
				},
			},
		)
	}
	slices.SortStableFunc(ordered, func(a, b orderedRow) int { return cmp.Compare(a.sequence, b.sequence) })
	rows := make([][]string, 0, len(ordered))
	for _, row := range ordered {
		rows = append(rows, row.values)
	}
	return rows
}

func sessionUsageTurnRow(turn contract.SessionUsageTurnPayload) []string {
	row := []string{turn.TurnID, strconv.FormatInt(turn.Sequence, 10), "-", "-", "-", "-", "-", "-", "-", "-"}
	if usage := turn.Usage; usage != nil {
		if !usage.Timestamp.IsZero() {
			row[2] = usage.Timestamp.Format("15:04:05")
		}
		if usage.ContextUsed != nil {
			row[3] = humanTokenCount(usage.ContextUsed)
			if usage.ContextSize != nil {
				row[3] += " / " + humanTokenCount(usage.ContextSize)
			}
		}
		row[4] = stringOrDash(humanTokenCount(usage.InputTokens))
		row[5] = stringOrDash(humanTokenCount(usage.OutputTokens))
		row[6] = stringOrDash(humanTokenCount(usage.CacheReadTokens))
		row[7] = stringOrDash(humanTokenCount(usage.CacheWriteTokens))
		row[8] = stringOrDash(
			OutputHuman.costProvenance(
				usage.CostAmount,
				formatStringPtr(usage.CostCurrency),
				modelcatalog.CostStatusActual,
			),
		)
	}
	if delivery := turn.Injected; delivery != nil {
		if row[2] == "-" {
			row[2] = delivery.SentAt.Format("15:04:05")
		}
		row[9] = "≈ " + humanNumber(delivery.Tokens)
		unchanged := len(delivery.Spans) > 0
		for _, span := range delivery.Spans {
			unchanged = unchanged && span.Unchanged
		}
		if unchanged {
			row[9] += humanLabel(" (unchanged)")
		}
	}
	return row
}
