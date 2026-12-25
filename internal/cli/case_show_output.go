package cli

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cases"
)

func caseShowText(value *cases.Case, now time.Time) string {
	var out strings.Builder
	title := value.Title
	if title == "" && !value.Origin.Accessible {
		title = humanLabel("Origin not accessible")
	}
	fmt.Fprintf(&out, "%s\n%s\n%s\n", caseLine(title), caseResultLine(value), caseTotalsLine(value, now))
	writeCasePath(&out, value)
	fmt.Fprintf(&out, "\n%s: compozy case events %s\n", humanLabel("Details"), value.ID)
	return out.String()
}

// caseLine keeps source and agent text on its own line, without terminal control characters.
func caseLine(text string) string {
	return singleLineHumanTableRows([][]string{{text}})[0][0]
}

func caseResultLine(value *cases.Case) string {
	state := caseStateLabel(&value.Summary)
	outcome := value.Outcome
	if outcome == nil {
		return state
	}
	parts := []string{state + "."}
	if outcome.Kind == "pull_request" && outcome.Artifact != nil {
		parts = append(parts, fmt.Sprintf(
			humanLabel("Pull request %s is %s."),
			outcome.Artifact.Ref, humanState("pull_request.", outcome.Artifact.State),
		))
	} else if label := caseResultLabel(outcome); label != state {
		parts = append(parts, label+".")
	}
	if by := caseStatedBy(outcome.StatedBy); by != "" {
		parts = append(parts, by+".")
	}
	return caseLine(strings.Join(parts, " "))
}

func caseStatedBy(actor string) string {
	switch actor {
	case "":
		return ""
	case "forge":
		return humanLabel("Stated by the forge")
	case caseOperator:
		return humanLabel("Stated by you")
	case "origin":
		return humanLabel("Stated by the source")
	case "agent":
		return humanLabel("Stated by the agent")
	default:
		return humanLabel("Stated by") + " " + actor
	}
}

func caseTotalsLine(value *cases.Case, now time.Time) string {
	end := value.ClosedAt
	if end == "" {
		end = now.UTC().Format(time.RFC3339Nano)
	}
	totals := []string{
		fmt.Sprintf(humanLabel("Open for %s"), cmp.Or(caseSpan(value.OpenedAt, end), humanLabel(cliUnknownLabel))),
		caseQuantity(value.Counts.Sessions, "1 session", "%s sessions"),
		caseQuantity(value.Counts.Failures, "1 failure", "%s failures"),
		caseQuantity(value.Counts.Gaps, "1 missing record", "%s missing records"),
	}
	return strings.Join(totals, " · ")
}

func casePathTitle(kind string) string {
	switch kind {
	case "main":
		return humanLabel("Main path")
	case "current":
		return humanLabel("Current path")
	default:
		return humanLabel("Last path tried")
	}
}
