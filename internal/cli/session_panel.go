package cli

import (
	"context"
	"encoding/json"
	"errors"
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
			row := func(item sessionpanel.PanelDescriptor) []string {
				return []string{item.ID, item.Title, item.Extension, strconv.FormatBool(item.Healthy)}
			}
			return writeCommandOutput(cmd, listBundle(value, value.Panels, "Session Panels",
				[]string{"ID", "TITLE", "EXTENSION", "HEALTHY"}, "panels",
				[]string{"id", cliOutputTitleKey, "extension", "healthy"}, row, row))
		},
	})
	cmd.AddCommand(newSessionPanelReadCommand(deps))
	return cmd
}

func panelClient(deps commandDeps) (sessionPanelClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	panels, ok := client.(sessionPanelClient)
	if !ok {
		return nil, errors.New("cli: session panel client is unavailable")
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
			value, err := client.ReadSessionPanel(cmd.Context(), args[0], args[1], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, simpleAppTokenOutput(value,
				func() string { return value.Text }, func() string { return value.Text }))
		},
	}
	cmd.Flags().StringVar(&query.Tab, "tab", "", "Select one panel tab")
	cmd.Flags().Int64Var(&query.After, "after", 0, "Read after this collection sequence")
	cmd.Flags().IntVar(&query.Limit, "limit", 50, "Maximum collection items")
	return cmd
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
	params := url.Values{
		"tab": {query.Tab}, "after": {strconv.FormatInt(query.After, 10)}, listLimitField: {strconv.Itoa(query.Limit)},
	}
	err = c.doJSON(ctx, http.MethodGet, path, params, nil, &value)
	return value, err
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
