package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/cases"
)

const (
	caseOperator  = mcpHomeOperator
	caseDelegated = "delegated"
	caseResumed   = "resumed"
	caseStalled   = "stalled"
)

func caseAttemptsText(page *cases.AttemptsPage) string {
	var out strings.Builder
	if len(page.Attempts) > 0 {
		rows := make([][]string, 0, len(page.Attempts))
		for i := range page.Attempts {
			rows = append(rows, caseAttemptRow(&page.Attempts[i], page.Attempts))
		}
		headers := []string{cliStatusHeader, "STARTED", "DURATION", "SESSION", "NOTE"}
		out.WriteString(humanColumns(headers, singleLineHumanTableRows(rows)))
	}
	if page.Total > len(page.Attempts) || len(page.Attempts) == 0 {
		fmt.Fprintf(
			&out, humanLabel("%s of %s attempts.\n"),
			humanNumber(int64(len(page.Attempts))), humanNumber(int64(page.Total)),
		)
	}
	if page.NextCursor != "" {
		fmt.Fprintf(&out, "--cursor %s\n", page.NextCursor)
	}
	return out.String()
}

func caseAttemptRow(a *cases.Attempt, page []cases.Attempt) []string {
	status := caseStatusLabel(a.Status)
	if a.WaitingOn == caseOperator {
		status = humanLabel("Needs you")
	}
	started, sessionID := cliEmptyCell, cliEmptyCell
	if a.StartedAt != "" {
		started = quietClock(a.StartedAt)
	}
	if a.Session != nil && a.Session.Accessible {
		sessionID = cmp.Or(a.Session.SessionID, cliEmptyCell)
	}
	notes := []string{}
	if a.Error != nil {
		detail := a.Error.Detail
		if a.Error.Code != "" {
			detail = a.Error.Code + ": " + detail
		}
		notes = append(notes, detail)
	}
	if a.Relation != nil {
		notes = append(notes, caseRelationText(a.Relation, page))
	}
	duration := cmp.Or(caseSpan(a.StartedAt, a.EndedAt), humanLabel(cliUnknownLabel))
	return []string{status, started, duration, sessionID, strings.Join(notes, "; ")}
}

func caseStatusLabel(status string) string {
	switch status {
	case "queued":
		return humanLabel("Queued")
	case "running":
		return humanLabel("Running")
	case "waiting":
		return humanLabel("Waiting")
	case bootstrapStatusCompleted:
		return humanLabel("Completed")
	case cliStatusFailed:
		return humanLabel("Failed")
	case "canceled":
		return humanLabel("Canceled")
	case "interrupted":
		return humanLabel("Interrupted")
	case caseStalled:
		return humanLabel("Stuck")
	default:
		return humanLabel(cliUnknownLabel)
	}
}

// caseRelationText names the earlier attempt by its start time when it is on the same page.
func caseRelationText(relation *cases.Relation, page []cases.Attempt) string {
	target := fmt.Sprintf(humanLabel("attempt %s"), relation.To)
	index := slices.IndexFunc(page, func(a cases.Attempt) bool { return a.ID == relation.To })
	if index >= 0 && page[index].StartedAt != "" {
		target = fmt.Sprintf(humanLabel("the attempt at %s"), quietClock(page[index].StartedAt))
	}
	var label string
	switch relation.Kind {
	case "retry":
		label = "Retry of %s"
	case "again":
		label = "Asked again after %s"
	case caseResumed:
		label = "Continued %s"
	default:
		label = "Separate work from %s"
	}
	text := fmt.Sprintf(humanLabel(label), target)
	if relation.Evidence == "derived" {
		text += " (" + humanLabel("derived") + ": " + relation.Rule + ")"
	}
	return text
}

func caseEventsText(page *cases.EventsPage) string {
	var out strings.Builder
	if len(page.Events) > 0 {
		rows := make([][]string, 0, len(page.Events))
		for i := range page.Events {
			e := &page.Events[i]
			at := cliEmptyCell
			if e.At != "" {
				at = quietClock(e.At)
			}
			rows = append(rows, []string{at, caseEventLabel(e.Kind), caseEventWhat(e)})
		}
		out.WriteString(humanColumns([]string{"TIME", cliEventHeader, "WHAT"}, singleLineHumanTableRows(rows)))
		out.WriteByte('\n')
	}
	fmt.Fprintln(&out, caseEventsFooter(page.Total, page.TotalUnfiltered))
	if page.NextCursor != "" {
		fmt.Fprintf(&out, "--cursor %s\n", page.NextCursor)
	}
	return out.String()
}

func caseEventsFooter(total, unfiltered int) string {
	if total == unfiltered {
		return caseQuantity(total, "1 event.", "%s events.")
	}
	shown := fmt.Sprintf(humanLabel("%s of %s events."), humanNumber(int64(total)), humanNumber(int64(unfiltered)))
	return shown + " " + caseQuantity(unfiltered-total, "1 is hidden by --kind.", "%s are hidden by --kind.")
}

var caseEventLabels = map[string]string{
	"signal_collected": "Signal found",
	"proposed":         "Proposed",
	"picked":           "Accepted",
	caseDelegated:      "Asked",
	"prompted":         "Got a message",
	"returned":         "Replied",
	"failed":           "Failed",
	"retried":          "Retried",
	caseStalled:        "Stuck",
	caseResumed:        "Continued",
	"waiting_operator": "Needs you",
	cliOutcomeKey:      "Result",
	"withdrawn":        "Result withdrawn",
	"interrupted":      "Interrupted",
	"canceled":         "Canceled",
}

func caseEventLabel(kind string) string {
	if label, ok := caseEventLabels[kind]; ok {
		return humanLabel(label)
	}
	return kind
}

func caseEventWhat(e *cases.Event) string {
	switch {
	case e.Summary != "":
		return e.Summary
	case e.Outcome != nil:
		return caseResultLabel(e.Outcome)
	default:
		return e.SignalKey
	}
}
