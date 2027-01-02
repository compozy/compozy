package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/spf13/cobra"
)

type nativeAppCommand struct {
	use, help, method, path string
	count                   int
}

type nativeAppOptions struct {
	workspace, agent, access, text string
	input                          nativeapps.Input
}

func newNativeAppsCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "native-apps", Short: "Manage access to desktop apps"}
	for _, spec := range []nativeAppCommand{
		{nativeapps.OpStatus, "Show desktop app availability", http.MethodGet, nativeapps.OpStatus, 0},
		{nativeapps.OpList, "List desktop app permissions", http.MethodGet, nativeapps.GrantsPath, 0},
		{"allow <app_id>", "Permit one desktop app", http.MethodPut, nativeapps.GrantsPath, 1},
		{"revoke <app_id>", "Remove one desktop app permission", http.MethodDelete, nativeapps.GrantsPath, 1},
		{"windows <app_id>", "List windows of a permitted app", http.MethodGet, nativeapps.OpWindows, 1},
		{"open <app_id>", "Open a permitted desktop app", http.MethodPost, nativeapps.OpOpen, 1},
		{"snapshot <app_id> <window_id>", "Read a permitted window", http.MethodPost, nativeapps.OpSnapshot, 2},
		{"act <app_id> <window_id> <snapshot_id> <action>", "Act on a permitted window",
			http.MethodPost, nativeapps.OpAct, 4},
		{nativeapps.OpStop, "Stop desktop input", http.MethodPost, nativeapps.OpStop, 0},
	} {
		cmd := &cobra.Command{Use: spec.use, Short: spec.help, Args: cobra.ExactArgs(spec.count)}
		var options nativeAppOptions
		options.bind(cmd, spec)
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			return options.run(cmd, args, deps, spec)
		}
		root.AddCommand(cmd)
	}
	return root
}

func (o *nativeAppOptions) bind(cmd *cobra.Command, spec nativeAppCommand) {
	in := &o.input
	flags := cmd.Flags()
	flags.StringVar(&o.workspace, workspaceFlagName, "", "Workspace ID, name or path")
	flags.StringVar(&o.agent, agentAgentKey, "", "Agent name")
	if spec.method == http.MethodPut {
		flags.StringVar(&o.access, "access", "", "Permission level (read or control)")
		mustMarkFlagRequired(cmd, "access")
	}
	switch spec.path {
	case nativeapps.OpSnapshot:
		flags.BoolVar(&in.IncludeImage, "include-image", false, "Include a window image")
	case nativeapps.OpAct:
		flags.StringVar(&o.text, "text", "", "Text to send")
		flags.StringVar(&in.ElementID, "element-id", "", "Element ID from the snapshot")
		flags.StringVar(&in.Key, cliKeyKey, "", "Key to press")
		flags.StringArrayVar(&in.Menu, "menu", nil, "Menu item in path order")
		flags.StringVar(&in.Direction, "direction", "", "Scroll direction")
		flags.IntVar(&in.Amount, "amount", 0, "Scroll amount")
	}
}

func (o *nativeAppOptions) request(spec nativeAppCommand, ws string, args []string) (url.Values, any) {
	in := o.input
	query := url.Values{}
	if ws != "" {
		query.Set(cliWorkspaceIDKey, ws)
	}
	if o.agent != "" {
		query.Set(workspaceAgentNameKey, o.agent)
	}
	var body any
	if len(args) > 0 {
		in.AppID = args[0]
	}
	if len(args) > 1 {
		in.WindowID = args[1]
	}
	if len(args) == 4 {
		in.SnapshotID, in.Action = args[2], args[3]
	}
	switch spec.method {
	case http.MethodPut:
		body = nativeapps.PermissionRequest{AppID: in.AppID, Access: o.access}
	case http.MethodPost:
		body = in
	default:
		if in.AppID != "" {
			query.Set("app_id", in.AppID)
		}
	}
	return query, body
}

func (o *nativeAppOptions) listProfile(spec nativeAppCommand, deps commandDeps) bool {
	return spec.path == nativeapps.GrantsPath && spec.method == http.MethodGet &&
		o.agent == "" && o.workspace == "" && !agentIdentityEnvironmentPresent(deps)
}

func (o *nativeAppOptions) run(cmd *cobra.Command, args []string, deps commandDeps, spec nativeAppCommand) error {
	if spec.method == http.MethodPut || spec.method == http.MethodDelete || spec.path == nativeapps.OpStop {
		if agentIdentityEnvironmentPresent(deps) {
			return cliErrorf("Only the operator can change desktop app access or stop input.")
		}
	}
	client, err := browserClientForOperation(deps, "native-apps")
	if err != nil {
		return err
	}
	ws := ""
	allAgents := o.listProfile(spec, deps)
	if o.workspace != "" || !allAgents && spec.path != nativeapps.OpStatus && spec.path != nativeapps.OpStop {
		ws, err = resolveDesktopWorkspace(cmd, deps, client, o.workspace)
		if err != nil {
			return err
		}
	}
	if err := bindBrowserCaller(cmd, deps, client, ws); err != nil {
		return err
	}
	if cmd.Flags().Changed("text") {
		o.input.Text = &o.text
	}
	query, body := o.request(spec, ws, args)
	var raw json.RawMessage
	if err := client.doJSONWithWait(
		cmd.Context(),
		5*time.Minute+10*time.Second,
		spec.method,
		"/api/native-apps/"+spec.path,
		query,
		body,
		&raw,
	); err != nil {
		if e, ok := errors.AsType[*nativeapps.Error](err); ok {
			if format, formatErr := resolveOutputFormat(
				cmd,
			); formatErr == nil &&
				(format == OutputJSON || format == OutputJSONL) {
				return err
			}
			return cliErrorf("%s: %s", e.Code, humanLabel(e.Message))
		}
		return err
	}
	if spec.path != nativeapps.GrantsPath {
		return browserOutput(cmd, raw)
	}
	return writeCommandOutput(
		cmd,
		outputBundle{jsonValue: raw, human: func() (string, error) { return formatNativeGrants(raw, allAgents) }},
	)
}

func formatNativeGrants(raw json.RawMessage, allAgents bool) (string, error) {
	var response nativeapps.Result
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", err
	}
	var buf strings.Builder
	w := tabwriter.NewWriter(&buf, 0, 4, 2, ' ', 0)
	header := humanLabel("APP\tID\tACCESS")
	if allAgents {
		header = humanLabel("AGENT\tWORKSPACE\tAPP\tID\tACCESS")
	}
	if _, err := fmt.Fprintln(w, header); err != nil {
		return "", err
	}
	for _, app := range response.Grants {
		if allAgents {
			if _, err := fmt.Fprintf(w, "%s\t%s\t", app.AgentName, app.WorkspaceID); err != nil {
				return "", err
			}
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", app.DisplayName, app.AppID, app.Access); err != nil {
			return "", err
		}
	}
	if err := w.Flush(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func parseNativeAppError(_ int, _ string, body []byte) (bool, error) {
	var response nativeapps.Result
	if json.Unmarshal(body, &response) != nil || response.Error == nil {
		return false, nil
	}
	switch response.Error.Code {
	case nativeapps.Active, nativeapps.Stale, nativeapps.NotAllowed, nativeapps.Unavailable:
		return true, response.Error
	}
	return false, nil
}
