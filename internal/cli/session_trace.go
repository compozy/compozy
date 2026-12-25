package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/spf13/cobra"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

const (
	traceSinceFlag = "since"
	traceUntilFlag = "until"
)

// sessionTraceRow is one table line. The turn cells are blank after the first call of a turn.
type sessionTraceRow struct {
	turn  transcript.TraceTurn
	call  *transcript.TraceCall
	first bool
}

// sessionTracePage has the cursors for --before and --after. HasMore reports more changes after NextAfter.
type sessionTracePage struct {
	NextBefore string `json:"next_before,omitempty"`
	NextAfter  string `json:"next_after,omitempty"`
	HasMore    bool   `json:"has_more"`
}

func newSessionTraceCommand(deps commandDeps) *cobra.Command {
	query := transcript.TraceQuery{}
	var since, until string
	cmd := &cobra.Command{
		Use: "trace <id>", Short: "List the turns and tool calls of a session with their times",
		Long: "List the turns and tool calls of a session with their times. " +
			"The answer does not have the input or the output of a call.",
		Example: "  compozy session trace sess_1234 --limit 50\n" +
			"  compozy session trace sess_1234 --since 2026-01-15T09:00:00Z -o json",
		Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, bound := range []struct {
				flag, raw string
				target    *time.Time
			}{{traceSinceFlag, since, &query.Since}, {traceUntilFlag, until, &query.Until}} {
				if bound.raw == "" {
					continue
				}
				value, err := time.Parse(time.RFC3339Nano, bound.raw)
				if err != nil {
					return cliErrorf("--%s must be an RFC 3339 time", bound.flag)
				}
				*bound.target = value.UTC()
			}
			if err := query.Validate(); err != nil {
				return &cliContextError{label: err.Error()}
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			result, err := client.GetSessionTrace(cmd.Context(), args[0], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionTraceBundle(result))
		},
	}
	flags := cmd.Flags()
	flags.IntVar(&query.Limit, "limit", transcript.DefaultTraceLimit, "Maximum calls (1 to 1000)")
	flags.StringVar(&query.Before, "before", "", "Return older calls from a next_before cursor")
	flags.StringVar(&query.After, "after", "", "Return changed calls from a next_after cursor")
	flags.StringVar(&since, traceSinceFlag, "", "Return calls that started at or after an RFC 3339 time")
	flags.StringVar(&until, traceUntilFlag, "", "Return calls that started before an RFC 3339 time")
	return cmd
}

// GetSessionTrace reads one page of turns and tool calls without their input and output.
func (c *daemonClient) GetSessionTrace(
	ctx context.Context, id string, query transcript.TraceQuery,
) (contract.SessionTraceResponse, error) {
	var result contract.SessionTraceResponse
	path, err := c.sessionReadPath(ctx, id, "/trace")
	if err != nil {
		return result, err
	}
	values := url.Values{listLimitField: {strconv.Itoa(query.Limit)}}
	for name, value := range map[string]string{"before": query.Before, "after": query.After} {
		if value != "" {
			values.Set(name, value)
		}
	}
	for name, value := range map[string]time.Time{traceSinceFlag: query.Since, traceUntilFlag: query.Until} {
		if !value.IsZero() {
			values.Set(name, value.Format(time.RFC3339Nano))
		}
	}
	err = c.doJSON(ctx, http.MethodGet, path, values, nil, &result)
	return result, err
}

func sessionTraceBundle(result contract.SessionTraceResponse) outputBundle {
	var rows []sessionTraceRow
	for _, turn := range result.Turns {
		if len(turn.Calls) == 0 {
			rows = append(rows, sessionTraceRow{turn: turn, first: true})
		}
		for index := range turn.Calls {
			rows = append(rows, sessionTraceRow{turn: turn, call: &turn.Calls[index], first: index == 0})
		}
	}
	bundle := listBundle(
		result,
		rows,
		"",
		[]string{"TURN", "START", "LENGTH", "TOKENS", "CALL", cliStatusHeader, "TOOK"},
		"calls",
		[]string{
			sessionTurnIDKey, "started_at", "length", observeTokensLabel,
			"call_id", toolToolKey, "target", "status", "call_started_at", "took",
		},
		sessionTraceHumanRow,
		sessionTraceToonRow,
	)
	bundle.jsonl = func(cmd *cobra.Command) error { return writeJSONLines(cmd, result.Turns) }
	page := sessionTracePage{NextBefore: result.NextBefore, NextAfter: result.NextAfter, HasMore: result.HasMore}
	return withListPageOutput(
		bundle,
		page,
		[]keyValue{
			{Label: "Older Cursor", Value: stringOrDash(page.NextBefore)},
			{Label: "Newer Cursor", Value: stringOrDash(page.NextAfter)},
			{Label: listHasMoreLabel, Value: humanBool(page.HasMore)},
		},
		[]string{"next_before", "next_after", listHasMoreField},
		[]string{page.NextBefore, page.NextAfter, strconv.FormatBool(page.HasMore)},
	)
}

func sessionTraceHumanRow(row sessionTraceRow) []string {
	cells := []string{"", "", "", "", "", "", ""}
	if row.first {
		cells[0] = row.turn.TurnID
		cells[1] = row.turn.StartedAt.UTC().Format(time.TimeOnly)
		cells[2] = traceLength(row.turn.StartedAt, row.turn.EndedAt)
		cells[3] = traceTokens(row.turn.Tokens)
	}
	if row.call != nil {
		cells[4] = row.call.Tool
		if row.call.Target != "" {
			cells[4] += " " + row.call.Target
		}
		cells[5] = OutputHuman.label(string(row.call.Status))
		cells[6] = traceLength(row.call.StartedAt, row.call.EndedAt)
	}
	return cells
}

func sessionTraceToonRow(row sessionTraceRow) []string {
	tokens := ""
	if row.turn.Tokens != nil {
		tokens = strconv.FormatInt(*row.turn.Tokens, 10)
	}
	cells := []string{
		row.turn.TurnID, formatTime(row.turn.StartedAt), traceLength(row.turn.StartedAt, row.turn.EndedAt), tokens,
		"", "", "", "", "", "",
	}
	if row.call != nil {
		copy(cells[4:], []string{
			row.call.ID, row.call.Tool, row.call.Target, string(row.call.Status),
			formatTime(row.call.StartedAt), traceLength(row.call.StartedAt, row.call.EndedAt),
		})
	}
	return cells
}

func traceTokens(tokens *int64) string {
	if tokens == nil {
		return ""
	}
	locale := language.English
	if usePortuguese() {
		locale = language.BrazilianPortuguese
	}
	return message.NewPrinter(locale).Sprintf("%d", *tokens)
}

// traceLength shows tenths below ten seconds, because most calls are short.
func traceLength(start time.Time, end *time.Time) string {
	if end == nil {
		return ""
	}
	length := max(end.Sub(start), 0)
	if length < 10*time.Second {
		return strconv.FormatFloat(length.Seconds(), 'f', 1, 64) + "s"
	}
	return length.Round(time.Second).String()
}
