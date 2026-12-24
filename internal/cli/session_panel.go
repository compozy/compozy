package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/spf13/cobra"
)

type sessionPanelClient interface {
	ListSessionPanels(context.Context, string) (sessionpanel.PanelListResponse, error)
	ReadSessionPanel(
		context.Context,
		string,
		string,
		sessionpanel.PanelReadQuery,
	) (sessionpanel.PanelReadResponse, error)
}

func newSessionPanelCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "panel", Short: "Read extension session panels (experimental)"}
	cmd.AddCommand(&cobra.Command{
		Use: sessionIDListUsage, Short: "List a session's panels", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := panelClient(deps)
			if err != nil {
				return err
			}
			value, err := client.ListSessionPanels(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, listBundle(
				value,
				value.Panels,
				"Session Panels",
				[]string{"ID", "TITLE", "EXTENSION", "HEALTHY"},
				"panels",
				[]string{
					"id",
					cliOutputTitleKey,
					"extension",
					"healthy",
				},
				OutputHuman.sessionPanelRow,
				OutputToon.sessionPanelRow,
			))
		},
	})
	cmd.AddCommand(newSessionPanelReadCommand(deps))
	return cmd
}

func (format OutputFormat) sessionPanelRow(item sessionpanel.PanelDescriptor) []string {
	return []string{item.ID, item.Title, item.Extension, format.label(strconv.FormatBool(item.Healthy))}
}

func panelClient(deps commandDeps) (sessionPanelClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	panels, ok := client.(sessionPanelClient)
	if !ok {
		return nil, cliErrorf("cli: session panel client is unavailable")
	}
	return panels, nil
}

func newSessionPanelReadCommand(deps commandDeps) *cobra.Command {
	var query sessionpanel.PanelReadQuery
	cmd := &cobra.Command{
		Use: "read <session-id> <panel>", Short: "Read a panel as structured data and text", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := panelClient(deps)
			if err != nil {
				return err
			}
			// The default limit belongs to a tab read. The daemon refuses a limit with a part.
			if query.Part != "" && !cmd.Flags().Changed("limit") {
				query.Limit = 0
			}
			value, err := client.ReadSessionPanel(cmd.Context(), args[0], args[1], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, simpleAppTokenOutput(value,
				func() string { return humanSessionPanelText(value) }, func() string { return value.Text }))
		},
	}
	cmd.Flags().StringVar(&query.Tab, "tab", "", "Select one panel tab")
	cmd.Flags().Int64Var(&query.After, "after", 0, "Read after this collection sequence")
	cmd.Flags().IntVar(&query.Limit, "limit", 50, "Maximum collection items")
	cmd.Flags().StringVar(&query.Part, "part", "", "Read one part of the panel")
	cmd.Flags().StringVar(&query.Cursor, "cursor", "", "Continue the part from its next value")
	return cmd
}

func humanSessionPanelText(value sessionpanel.PanelReadResponse) string {
	if !usePortuguese() || value.Tree == nil {
		return value.Text
	}
	format := sessionpanel.TextFormat{
		Label: humanLabel, Number: portugueseAmount, SessionState: humanSessionState, Quantity: humanQuantity,
	}
	return format.Render(value.Tree)
}

func (c *daemonClient) ListSessionPanels(ctx context.Context, id string) (sessionpanel.PanelListResponse, error) {
	var value sessionpanel.PanelListResponse
	path, err := c.sessionScopedPath(ctx, id, "/panels")
	if err != nil {
		return value, err
	}
	err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &value)
	return value, err
}

func (c *daemonClient) ReadSessionPanel(
	ctx context.Context, id, panel string, query sessionpanel.PanelReadQuery,
) (sessionpanel.PanelReadResponse, error) {
	var value sessionpanel.PanelReadResponse
	panel, err := requirePathValue("panel", panel)
	if err != nil {
		return value, err
	}
	path, err := c.sessionScopedPath(ctx, id, "/panels/"+url.PathEscape(panel))
	if err != nil {
		return value, err
	}
	err = c.doJSON(ctx, http.MethodGet, path, sessionPanelReadParams(query), nil, &value)
	return value, err
}

func sessionPanelReadParams(query sessionpanel.PanelReadQuery) url.Values {
	params := url.Values{}
	if query.Cursor != "" {
		params.Set("cursor", query.Cursor)
	}
	if query.Part != "" {
		params.Set("part", query.Part)
	}
	if query.Part == "" || query.Tab != "" {
		params.Set("tab", query.Tab)
	}
	if query.Part == "" || query.After != 0 {
		params.Set("after", strconv.FormatInt(query.After, 10))
	}
	if query.Part == "" || query.Limit != 0 {
		params.Set(listLimitField, strconv.Itoa(query.Limit))
	}
	return params
}

type sessionPanelAPIError struct {
	payload contract.SessionPanelErrorResponse
}

func (e *sessionPanelAPIError) Error() string {
	return e.payload.Error.Code + ": " + e.payload.Error.Message
}
func (e *sessionPanelAPIError) cliExitCode() int { return 1 }

func parseSessionPanelAPIError(_ int, _ string, body []byte) (bool, error) {
	var payload contract.SessionPanelErrorResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return false, nil
	}
	switch payload.Error.Code {
	case "panel_not_found", "panel_failed", "panel_open_timeout", "extension_unavailable", "protocol_mismatch":
		payload.Error.Message = redactToolDiagnostic(payload.Error.Message)
		return true, &sessionPanelAPIError{payload: payload}
	default:
		return false, nil
	}
}

func renderSessionPanelExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	panel, ok := errors.AsType[*sessionPanelAPIError](err)
	if !ok || panel.Error() != err.Error() {
		return "", false
	}
	failure := panel.payload.Error
	message := sessionPanelMessage(failure)
	if message == failure.Message {
		return "", false
	}
	return humanLabel(humanErrorPrefix) + failure.Code + ": " + message, true
}

// The daemon supplies some identifiers only in the error message.
// Translate exact host templates and leave extension diagnostics intact.
func sessionPanelMessage(failure sessionpanel.PanelError) string {
	source := failure.Message
	switch failure.Code {
	case "panel_not_found":
		if source == "panel not found" {
			return humanLabel(source)
		}
		const pattern = "session %s has no panel %q"
		var id, panel string
		if _, err := fmt.Sscanf(source, pattern, &id, &panel); err == nil && fmt.Sprintf(pattern, id, panel) == source {
			return fmt.Sprintf(humanLabel(pattern), id, panel)
		}
	case "extension_unavailable":
		const pattern = "extension %q is unavailable"
		var extension string
		if _, err := fmt.Sscanf(source, pattern, &extension); err == nil && fmt.Sprintf(pattern, extension) == source {
			return fmt.Sprintf(humanLabel(pattern), extension)
		}
	case "protocol_mismatch":
		const pattern = "panel protocol v%d is incompatible with v%d"
		var requested, host int
		if _, err := fmt.Sscanf(
			source,
			pattern,
			&requested,
			&host,
		); err == nil &&
			fmt.Sprintf(pattern, requested, host) == source {
			return fmt.Sprintf(humanLabel(pattern), requested, host)
		}
	case "panel_open_timeout", "panel_failed":
		if source == "panel open exceeded 5 seconds" || source == "session panel request failed" {
			return humanLabel(source)
		}
	}
	return source
}
