package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	// sessionSearchSnippetWidth keeps one result on one line of a wide terminal.
	sessionSearchSnippetWidth = 72
	// sessionSearchSnippetLead is the text that stays in front of the first match.
	sessionSearchSnippetLead = 24

	sessionSearchSnippetKey = "snippet"
	sessionSearchTargetsKey = "targets"

	sessionSearchFromFilter   = "from"
	sessionSearchBeforeFilter = "before"
	sessionSearchAfterFilter  = "after"
	sessionSearchShelfFilter  = "is"
)

// sessionSearchAllRow is one result of any group. Only one of the matches is present.
type sessionSearchAllRow struct {
	group   string
	session *contract.SessionPayload
	title   string
	count   int
	child   *contract.SessionSearchChild
	message *contract.SessionSearchMatch
	target  *contract.SessionSearchTargetMatch
	result  any
}

func sessionSearchAllRows(result *contract.SessionSearchResponse) []sessionSearchAllRow {
	rows := make([]sessionSearchAllRow, 0, len(result.Sessions)+len(result.Messages)+len(result.Targets))
	for index := range result.Sessions {
		item := &result.Sessions[index]
		// The title of a child is the reason of its row, so its row shows that title and no message.
		title, message := item.Session.Name, (*contract.SessionSearchMatch)(nil)
		if item.Child == nil {
			title, message = joinSearchSegments(item.TitleSegments), item.Match
		}
		rows = append(rows, sessionSearchAllRow{
			group: configShellSessionsKey, session: &item.Session, title: title,
			count: item.MatchCount, child: item.Child, message: message, result: item,
		})
	}
	for index := range result.Messages {
		item := &result.Messages[index]
		rows = append(rows, sessionSearchAllRow{
			group: sessionMessagesKey, session: &item.Session, title: item.Session.Name,
			count: item.MatchCount, message: &item.Match, result: item,
		})
	}
	for index := range result.Targets {
		item := &result.Targets[index]
		rows = append(rows, sessionSearchAllRow{
			group: sessionSearchTargetsKey, session: &item.Session, title: item.Session.Name,
			count: item.MatchCount, target: &item.Match, result: item,
		})
	}
	return rows
}

func sessionSearchAllBundle(
	result *contract.SessionSearchResponse, projects map[string]string, now func() time.Time,
) outputBundle {
	rows := sessionSearchAllRows(result)
	bundle := listBundle(
		result,
		rows,
		sessionSearchAllTitle(result, rows),
		[]string{sessionSessionValue, cliTitleValue, "Project", sessionStateValue, "Match"},
		"results",
		[]string{
			windowGroupKey, sessionSessionIDKey, cliOutputTitleKey, cliWorkspaceIDKey, sessionStateKey, "match_count",
			"match_session_id", sessionSequenceKey, "author", "at", sessionSearchSnippetKey,
		},
		func(row sessionSearchAllRow) []string {
			return []string{
				row.session.ID, stringOrDash(row.title), aggregateProjectName(projects, row.session.WorkspaceID),
				humanSessionState(row.shelf()), row.humanMatch(now()),
			}
		},
		sessionSearchAllRow.toon,
	)
	bundle.json = func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, result) }
	bundle.jsonl = func(cmd *cobra.Command) error {
		for index := range rows {
			if err := writeJSONLine(cmd, struct {
				Group  string `json:"group"`
				Result any    `json:"result"`
			}{Group: rows[index].group, Result: rows[index].result}); err != nil {
				return err
			}
		}
		return writeJSONLine(cmd, struct {
			Group     string                             `json:"group"`
			Query     contract.SessionSearchQuery        `json:"query"`
			Truncated contract.SessionSearchTruncated    `json:"truncated"`
			Index     contract.SessionSearchIndexSummary `json:"index"`
		}{Group: cliSummaryKey, Query: result.Query, Truncated: result.Truncated, Index: result.Index})
	}
	table := bundle.human
	bundle.human = func() (string, error) {
		text, err := table()
		if err != nil {
			return "", err
		}
		return strings.Join(append([]string{text}, sessionSearchAllNotes(result)...), "\n"), nil
	}
	return bundle
}

func sessionSearchAllTitle(result *contract.SessionSearchResponse, rows []sessionSearchAllRow) string {
	messages := 0
	for index := range rows {
		if rows[index].target == nil {
			messages += rows[index].count
		}
	}
	title := humanLabel("Session Search") + " (" +
		profileCountLabel(OutputHuman, len(rows), "session", configShellSessionsKey) + ", " +
		profileCountLabel(OutputHuman, messages, cliOutputMessageKey, sessionMessagesKey) + ")"
	if result.Truncated.Sessions || result.Truncated.Messages || result.Truncated.Targets {
		title += humanLabel(" (more results omitted; add a word or a filter, or increase --limit up to 50)")
	}
	return title
}

// sessionSearchAllNotes tells why an answer can have fewer results than the person expects.
func sessionSearchAllNotes(result *contract.SessionSearchResponse) []string {
	var notes []string
	for _, filter := range result.Query.Filters {
		label := ""
		switch filter.Status {
		case contract.SessionSearchFilterUnknownValue:
			label = "The filter %s:%s matches nothing with that name."
		case contract.SessionSearchFilterInvalidValue:
			label = "The filter %s:%s has a value that the search cannot use."
		default:
			continue
		}
		note := fmt.Sprintf(humanLabel(label), filter.Key, filter.Value)
		if filter.Status == contract.SessionSearchFilterInvalidValue {
			note += sessionSearchFilterForm(filter.Key)
		}
		notes = append(notes, note)
	}
	if result.Index.State != contract.SessionSearchIndexReady {
		notes = append(notes, fmt.Sprintf(
			humanLabel("Some messages can be missing. Text index: %s, %s of %s sessions."),
			humanLabel(string(result.Index.State)),
			humanNumber(result.Index.IndexedSessions), humanNumber(result.Index.TotalSessions),
		))
	}
	return notes
}

// sessionSearchFilterForm tells which values a filter takes. A name filter takes any text.
func sessionSearchFilterForm(key string) string {
	switch key {
	case sessionSearchBeforeFilter, sessionSearchAfterFilter:
		return " " + humanLabel("Use a date as YYYY-MM-DD, or an age such as 7d or 2w.")
	case sessionSearchFromFilter:
		return " " + humanLabel("Use me or agent.")
	case sessionSearchShelfFilter:
		return " " + humanLabel("Use archived, later or active.")
	default:
		return ""
	}
}

// shelf names where the session is. The state of its process matters only on the active shelf.
func (row sessionSearchAllRow) shelf() string {
	switch {
	case row.session.ArchivedAt != nil:
		return cliArchivedKey
	case row.session.Later != nil:
		return sessionSearchLaterFlag
	default:
		return string(row.session.State)
	}
}

func (row sessionSearchAllRow) humanMatch(now time.Time) string {
	switch {
	case row.message != nil:
		return strings.Join([]string{
			row.author(), humanShortDate(row.message.At, now), clipSearchSnippet(row.message.Segments),
		}, " · ")
	case row.target != nil:
		action := humanLabel(string(row.target.Action))
		if row.target.Uses > 1 {
			action += " ×" + humanNumber(int64(row.target.Uses))
		}
		return strings.Join([]string{
			action, humanShortDate(row.target.At, now), row.target.Target,
		}, " · ")
	case row.child != nil:
		return row.child.AgentName + " · " + joinSearchSegments(row.child.TitleSegments)
	default:
		return stringOrDash("")
	}
}

func (row sessionSearchAllRow) author() string {
	switch row.message.Author {
	case contract.SessionSearchAuthorOperator:
		return humanLabel("You")
	case contract.SessionSearchAuthorAgent:
		if row.message.AgentName != "" {
			return row.message.AgentName
		}
		return row.session.AgentName
	case contract.SessionSearchAuthorSession:
		if row.message.SenderTitle != "" {
			return row.message.SenderTitle
		}
		return humanLabel(sessionSessionValue)
	default:
		return humanLabel("Automation")
	}
}

func (row sessionSearchAllRow) toon() []string {
	cells := []string{
		row.group, row.session.ID, row.title, row.session.WorkspaceID, row.shelf(), strconv.Itoa(row.count),
	}
	switch {
	case row.message != nil:
		return append(cells, row.message.SessionID, strconv.FormatInt(row.message.Sequence, 10),
			string(row.message.Author), formatTime(row.message.At), row.message.Snippet)
	case row.target != nil:
		return append(cells, row.target.SessionID, strconv.FormatInt(row.target.Sequence, 10),
			string(row.target.Action), formatTime(row.target.At), row.target.Target)
	case row.child != nil:
		return append(cells, row.child.SessionID, "", "", "", joinSearchSegments(row.child.TitleSegments))
	default:
		return append(cells, row.session.ID, "", "", "", row.title)
	}
}

func joinSearchSegments(segments []contract.SessionSearchSegment) string {
	var text strings.Builder
	for _, segment := range segments {
		text.WriteString(segment.Text)
	}
	return text.String()
}

// clipSearchSnippet keeps the first match visible when the snippet is wider than its column.
func clipSearchSnippet(segments []contract.SessionSearchSegment) string {
	const mark = "…"
	text := []rune(joinSearchSegments(segments))
	if len(text) <= sessionSearchSnippetWidth {
		return string(text)
	}
	start := 0
	for _, segment := range segments {
		if segment.Hit {
			break
		}
		start += len([]rune(segment.Text))
	}
	start = min(max(0, start-sessionSearchSnippetLead), len(text)-sessionSearchSnippetWidth)
	clipped := strings.TrimSpace(string(text[start : start+sessionSearchSnippetWidth]))
	if start > 0 {
		clipped = mark + strings.TrimPrefix(clipped, mark)
	}
	if start+sessionSearchSnippetWidth < len(text) {
		clipped = strings.TrimSuffix(clipped, mark) + mark
	}
	return clipped
}

func humanShortDate(value, now time.Time) string {
	value, now = value.UTC(), now.UTC()
	layout := "Jan 02"
	if usePortuguese() {
		layout = "02/01"
	}
	if value.Year() == now.Year() {
		return value.Format(layout)
	}
	if usePortuguese() {
		return value.Format(layout + "/2006")
	}
	return value.Format(layout + ", 2006")
}
