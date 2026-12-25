package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/compozy/compozy/internal/cases"
)

func writeCasePath(out *strings.Builder, value *cases.Case) {
	var lines strings.Builder
	table := tabwriter.NewWriter(&lines, 0, 0, 2, ' ', 0)
	number := 0
	for _, id := range value.MainPath {
		step := caseStep(value, id)
		if step == nil {
			continue
		}
		number++
		cells := singleLineHumanTableRows([][]string{casePathRow(value, step)})[0]
		// Only an agent row ends its description, so the long origin line does not push the notes away.
		end := ""
		if len(cells) == 3 {
			end = "\t"
		}
		// A strings.Builder never fails.
		fmt.Fprintf(table, "  %d\t%s%s\n", number, strings.Join(cells, "\t"), end)
	}
	_ = table.Flush() // A strings.Builder never fails.
	if number == 0 && len(value.Gaps) == 0 {
		return
	}
	fmt.Fprintf(out, "\n%s\n", casePathTitle(value.PathKind))
	for line := range strings.Lines(lines.String()) {
		fmt.Fprintln(out, strings.TrimRight(line, " \n"))
	}
	for _, gap := range value.Gaps {
		fmt.Fprintf(out, "  !  %s\n", caseGapText(value, gap))
	}
}

func caseStep(value *cases.Case, end string) *cases.Step {
	for i := range value.Steps {
		step := &value.Steps[i]
		if step.ID == end || slices.ContainsFunc(step.Attempts, func(a cases.Attempt) bool { return a.ID == end }) {
			return step
		}
	}
	return nil
}

// casePathRow is the name and the description of one stop of the path, and the note of an agent stop.
func casePathRow(value *cases.Case, step *cases.Step) []string {
	switch step.Kind {
	case "origin":
		return []string{cmp.Or(step.Label, value.Origin.SourceID, cliEmptyCell), caseOriginText(value)}
	case cliOutcomeKey:
		return caseOutcomeRow(value.Outcome, step)
	}
	name := cmp.Or(step.Label, step.AgentName, humanLabel("A step you can't open"))
	index := slices.IndexFunc(step.Attempts, func(a cases.Attempt) bool { return a.ID == step.ChosenAttemptID })
	if index < 0 {
		return []string{name, "", ""}
	}
	attempt := &step.Attempts[index]
	link := caseEntryLink(value, step, attempt)
	notes := []string{}
	if link != nil && link.Evidence == "derived" && link.Rule != "" {
		notes = append(notes, humanLabel("derived")+": "+link.Rule)
	}
	if behind := caseFailuresBehind(value, step, attempt); behind > 0 {
		notes = append(notes, caseQuantity(behind, "1 failed attempt behind it", "%s failed attempts behind it"))
	}
	return []string{name, caseEntryText(value, step, link, attempt), strings.Join(notes, "; ")}
}

func caseOriginText(value *cases.Case) string {
	if !value.Origin.Accessible {
		return humanLabel("Origin not accessible")
	}
	signals := value.Origin.Signals
	if len(signals) == 0 {
		return fmt.Sprintf(humanLabel("started at %s"), quietClock(value.OpenedAt))
	}
	parts := []string{
		signals[0].Key,
		fmt.Sprintf(humanLabel("first seen %s"), quietClock(signals[0].FirstSeenAt)),
	}
	if value.Batch != nil {
		parts = append(parts, fmt.Sprintf(
			humanLabel("in a batch of %s signals"), humanNumber(int64(value.Batch.SignalCount)),
		))
	}
	return strings.Join(parts, ", ")
}

func caseOutcomeRow(outcome *cases.Outcome, step *cases.Step) []string {
	if outcome == nil {
		return []string{cmp.Or(step.Label, humanLabel("Result")), ""}
	}
	if outcome.Kind == "pull_request" && outcome.Artifact != nil {
		state := humanState("pull_request.", outcome.Artifact.State)
		return []string{humanLabel("Pull request"), outcome.Artifact.Ref + ", " + state}
	}
	return []string{caseResultLabel(outcome), caseStatedBy(outcome.StatedBy)}
}

// caseEntryLink is what first brought the session of this stop into the case. A later message to the same
// session is a resume and never replaces it.
func caseEntryLink(value *cases.Case, step *cases.Step, chosen *cases.Attempt) *cases.Link {
	entry := chosen.ID
	for current := chosen; current != nil && current.Relation != nil && current.Relation.Kind == caseResumed; {
		entry = current.Relation.To
		index := slices.IndexFunc(step.Attempts, func(a cases.Attempt) bool { return a.ID == entry })
		current = nil
		if index >= 0 && step.Attempts[index].ID != chosen.ID {
			current = &step.Attempts[index]
		}
	}
	var fallback *cases.Link
	for i := range value.Links {
		link := &value.Links[i]
		if link.Kind == "returned" || link.Kind == "collected" {
			continue
		}
		to, from := caseStep(value, link.To), caseStep(value, link.From)
		if to == nil || to.ID != step.ID || from != nil && from.ID == step.ID {
			continue
		}
		if link.To == entry {
			return link
		}
		if fallback == nil {
			fallback = link
		}
	}
	return fallback
}

// caseEntryText says how the session of this stop came into the case and when, then how its shown attempt ended.
func caseEntryText(value *cases.Case, step *cases.Step, link *cases.Link, attempt *cases.Attempt) string {
	started := quietClock(attempt.StartedAt)
	if link != nil {
		for i := range step.Attempts {
			if step.Attempts[i].ID == link.To {
				started = quietClock(step.Attempts[i].StartedAt)
			}
		}
	}
	var text string
	switch {
	case link == nil:
		text = fmt.Sprintf(humanLabel("started at %s"), started)
	case link.Kind == "picked":
		text = fmt.Sprintf(humanLabel("picked at %s"), started)
	default:
		text = caseRequestText(value, link, started)
	}
	switch {
	case attempt.WaitingOn == caseOperator:
		return text + ", " + strings.ToLower(humanLabel("Needs you"))
	case attempt.Status != bootstrapStatusCompleted:
		return text + ", " + strings.ToLower(caseStatusLabel(attempt.Status))
	case link != nil && link.Kind == caseDelegated && attempt.EndedAt != "":
		return text + ", " + fmt.Sprintf(humanLabel("replied at %s"), quietClock(attempt.EndedAt))
	default:
		return text
	}
}

func caseRequestText(value *cases.Case, link *cases.Link, started string) string {
	from := ""
	if step := caseStep(value, link.From); step != nil {
		from = cmp.Or(step.Label, humanLabel("A step you can't open"))
	}
	switch {
	case link.Kind == caseDelegated && from != "":
		return fmt.Sprintf(humanLabel("asked by %s"), from)
	case link.Kind == "prompted" && from != "":
		return fmt.Sprintf(humanLabel("got a message from %s"), from)
	default:
		return fmt.Sprintf(humanLabel("started at %s"), started)
	}
}

// caseFailuresBehind counts the failed attempts of the group that the stop folds, its attached steps included.
func caseFailuresBehind(value *cases.Case, step *cases.Step, chosen *cases.Attempt) int {
	total := step.StatusTotals[cliStatusFailed]
	for i := range value.Steps {
		if attached := value.Steps[i].AttachedTo; attached != nil && *attached == step.ID {
			total += value.Steps[i].StatusTotals[cliStatusFailed]
		}
	}
	if chosen.Status == cliStatusFailed || chosen.Stated != nil && chosen.Stated.Kind == "rejected" {
		total--
	}
	return total
}

func caseGapText(value *cases.Case, gap cases.Gap) string {
	var text string
	switch gap.Kind {
	case "session_deleted":
		text = humanLabel("Missing record: session deleted")
	case "journal_cleared":
		text = humanLabel("Missing record: details were cleared")
	case "link_missing":
		text = fmt.Sprintf(humanLabel("Missing record: what started %s"), caseGapAgent(value, gap))
	case "creator_missing":
		text = humanLabel("Missing record: who created this session")
	case "event_expired":
		text = humanLabel("Missing record: events expired")
	case "access_denied":
		text = humanLabel("Missing record: a step you can't open")
	default:
		text = humanLabel("Missing record: this was never stored")
	}
	at, err := time.Parse(time.RFC3339Nano, gap.At)
	if err != nil {
		return text
	}
	layout := "2 Jan"
	if usePortuguese() {
		layout = "02/01"
	}
	return fmt.Sprintf(humanLabel("%s on %s"), text, at.Local().Format(layout))
}

// caseGapAgent names the step of the attempt that has no record of its start.
func caseGapAgent(value *cases.Case, gap cases.Gap) string {
	attempt := ""
	if len(gap.Between) == 2 {
		attempt = gap.Between[1]
	}
	for i := range value.Steps {
		step := &value.Steps[i]
		if step.Label != "" && attempt != "" &&
			slices.ContainsFunc(step.Attempts, func(a cases.Attempt) bool { return a.ID == attempt }) {
			return step.Label
		}
	}
	return humanLabel("a step")
}
