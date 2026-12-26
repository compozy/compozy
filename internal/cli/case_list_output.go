package cli

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cases"
)

const cliEmptyCell = "-"

func caseListText(page *cases.Page, search string, allProfiles bool, now time.Time) string {
	var out strings.Builder
	if len(page.Cases) > 0 {
		out.WriteString(caseListTable(page.Cases, allProfiles, now))
		out.WriteByte('\n')
	}
	noWork := caseNoWorkText(page.NoWorkTotal)
	switch {
	case page.Total == 0 && search != "":
		fmt.Fprintf(&out, humanLabel("No cases match \"%s\".\n"), search)
		if noWork != "" {
			fmt.Fprintln(&out, noWork)
		}
	case noWork != "":
		fmt.Fprintf(&out, "%s. %s\n", caseQuantity(page.Total, "1 case", "%s cases"), noWork)
	default:
		fmt.Fprintln(&out, caseQuantity(page.Total, "1 case", "%s cases"))
	}
	if page.NextCursor != "" {
		fmt.Fprintf(&out, "--cursor %s\n", page.NextCursor)
	}
	return out.String()
}

func caseListTable(items []cases.Summary, allProfiles bool, now time.Time) string {
	headers := []string{"CASE", cliStateHeader, "TITLE", cliSourceHeader, "AGENT", "FAILURES", cliUpdatedHeader}
	if allProfiles {
		headers = append(headers[:1], append([]string{"PROFILE"}, headers[1:]...)...)
	}
	rows := make([][]string, 0, len(items))
	for index := range items {
		c := &items[index]
		title, source, agent := c.Title, cmp.Or(c.Origin.SourceID, c.Origin.Label, cliEmptyCell), cliEmptyCell
		if !c.Origin.Accessible && title == "" {
			title, source = humanLabel("Origin not accessible"), cliEmptyCell
		}
		if c.LastAgent != nil {
			agent = cmp.Or(c.LastAgent.AgentName, cliEmptyCell)
		}
		row := []string{c.ID}
		if allProfiles {
			row = append(row, c.ProfileName)
		}
		rows = append(rows, append(row,
			caseStateLabel(c), title, source, agent,
			humanNumber(int64(c.Counts.Failures)), caseAge(c.UpdatedAt, now),
		))
	}
	return humanColumns(headers, singleLineHumanTableRows(rows))
}

func caseNoWorkText(total int) string {
	switch total {
	case 0:
		return ""
	case 1:
		return humanLabel("1 signal with no work started: add --stage no_work to list it.")
	default:
		return fmt.Sprintf(
			humanLabel("%s signals with no work started: add --stage no_work to list them."),
			humanNumber(int64(total)),
		)
	}
}

// caseQuantity picks the singular in both languages.
func caseQuantity(count int, one, many string) string {
	if count == 1 {
		return humanLabel(one)
	}
	return fmt.Sprintf(humanLabel(many), humanNumber(int64(count)))
}

func caseAge(raw string, now time.Time) string {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	age := now.Sub(at)
	switch {
	case age >= time.Hour && age < 2*time.Hour:
		return humanLabel("1 hour ago")
	case age >= 24*time.Hour && age < 48*time.Hour:
		return humanLabel("1 day ago")
	default:
		return accountTokenAge(age)
	}
}

// caseLength writes a span the way the case surfaces read it: "38 min", "1 h 42 min", "2 d 3 h".
func caseLength(span time.Duration) string {
	switch {
	case span < time.Minute:
		return humanNumber(int64(span/time.Second)) + " s"
	case span <= time.Hour:
		return humanNumber(int64(span/time.Minute)) + " min"
	case span < 24*time.Hour:
		return fmt.Sprintf("%d h %d min", span/time.Hour, span%time.Hour/time.Minute)
	default:
		return fmt.Sprintf("%s d %d h", humanNumber(int64(span/(24*time.Hour))), span%(24*time.Hour)/time.Hour)
	}
}

// caseSpan is empty when an end is missing: an open or unrecorded span never gets a length.
func caseSpan(startedAt, endedAt string) string {
	start, startErr := time.Parse(time.RFC3339Nano, startedAt)
	end, endErr := time.Parse(time.RFC3339Nano, endedAt)
	if startErr != nil || endErr != nil || end.Before(start) {
		return ""
	}
	return caseLength(end.Sub(start))
}
