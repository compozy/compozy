package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	"github.com/spf13/cobra"
)

type browserCommandSpec struct {
	op, use, short, method, path, fields string
}

var browserCommands = []browserCommandSpec{
	{
		"runtime",
		"runtime <tab_id> <runtime>",
		"Switch the browser runtime for a profile.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/runtime",
		"scope",
	},
	{
		"servers",
		"servers",
		"List local servers for this workspace.",
		"GET",
		"/api/workspaces/:workspace_id/browser-servers",
		"",
	},
	{"profiles", "list", "List browser profiles.", "GET", "/api/workspaces/:workspace_id/browser-profiles", ""},
	{
		"profile-create",
		"create",
		"Create a named browser profile.",
		"POST",
		"/api/workspaces/:workspace_id/browser-profiles",
		"browser_profile name",
	},
	{
		"profile-clear",
		"clear",
		"Clear data for a browser profile.",
		"POST",
		"/api/workspaces/:workspace_id/browser-profiles/:id/clear",
		"browser_profile",
	},
	{
		"profile-delete",
		"delete",
		"Delete a named browser profile.",
		"DELETE",
		"/api/workspaces/:workspace_id/browser-profiles/:id",
		"browser_profile",
	},
	{
		"import-sources",
		"import-sources",
		"List available browser import sources.",
		"GET",
		"/api/browser/import-sources",
		"",
	},
	{
		"profile-import",
		"import",
		"Confirm a browser cookie selection or redeem its consent.",
		"POST",
		"/api/workspaces/:workspace_id/browser-profiles/:id/import",
		"browser_profile source source_profile host_filter confirm import_consent_id",
	},
	{
		"journal-list",
		"list",
		"List browser journal entries.",
		"GET",
		"/api/workspaces/:workspace_id/browser-journal",
		"tab session_id kind since until cursor limit",
	},
	{
		"journal-export",
		"export",
		"Save a browser journal archive.",
		"GET",
		"/api/workspaces/:workspace_id/browser-journal/export",
		"tab session_id kind since until format",
	},
	{
		"request-login",
		"request <tab_id>",
		"Ask the operator to sign in.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests",
		"reason expected_url_pattern timeout_seconds",
	},
	{
		"login-get",
		"status <tab_id> <request_id>",
		"Read a login request.",
		"GET",
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id",
		"",
	},
	{
		"login-ack",
		"ack <tab_id> <request_id>",
		"Acknowledge a login request.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/ack",
		"",
	},
	{
		"login-resolve",
		"resolve <tab_id> <request_id>",
		"Resolve a login request.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/resolve",
		"outcome",
	},
	{
		"vault-policies",
		"list",
		"List Vault origin policies.",
		"GET",
		"/api/workspaces/:workspace_id/browser-vault-policies",
		"",
	},
	{
		"vault-put",
		"set <ref>",
		"Allow a Vault reference on specific origins.",
		"PUT",
		"/api/workspaces/:workspace_id/browser-vault-policies",
		"allow_origin",
	},
	{
		"vault-delete",
		"delete <ref>",
		"Delete a Vault origin policy.",
		"DELETE",
		"/api/workspaces/:workspace_id/browser-vault-policies",
		"",
	},
	{
		"uploads",
		"upload <tab_id> <file> [files...]",
		"Upload files to a pending file chooser.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/uploads",
		"chooser_id",
	},
	{
		"download",
		"download <tab_id> <download_id>",
		"Save a browser download.",
		"GET",
		"/api/workspaces/:workspace_id/browsers/:tab_id/downloads/:download_id",
		"",
	},
	{
		"status",
		"status",
		"Read the Chromium installation state and active tab count.",
		"GET",
		"/api/browser/engine",
		"",
	},
	{
		"open",
		"open [url]",
		"Open a browser tab in this workspace. Use ephemeral for a private tab.",
		"POST",
		"/api/workspaces/:workspace_id/browsers",
		"browser_profile ephemeral runtime viewport reveal reuse_existing",
	},
	{
		"list",
		"list",
		"List browser tabs in this workspace and profile.",
		"GET",
		"/api/workspaces/:workspace_id/browsers",
		"cursor limit",
	},
	{
		"get",
		"get <tab_id>",
		"Read tab state, pending dialogs and file choosers.",
		"GET",
		"/api/workspaces/:workspace_id/browsers/:tab_id",
		"",
	},
	{
		"close",
		"close <tab_id>",
		"Close the specified browser tab.",
		"DELETE",
		"/api/workspaces/:workspace_id/browsers/:tab_id",
		"",
	},
	{
		"navigate",
		"navigate <tab_id> [url]",
		"Navigate a tab, reload it, or move through its history.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/navigate",
		"direction reload readiness timeout_ms",
	},
	{
		"control",
		"control <take|release> <tab_id>",
		"Take or release control of this tab.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/control",
		"",
	},
	{
		"snapshot",
		"snapshot <tab_id>",
		"Read visible text and element references. Include an image without saving an artifact.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/snapshot",
		"include_image max_bytes",
	},
	{
		"save_screenshot",
		"screenshot <tab_id>",
		"Save a PNG artifact for a persistent tab. Private tabs cannot save screenshots.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/screenshot",
		"",
	},
	{
		"act",
		"act <tab_id>",
		"Interact with a tab. Use a reference from a current snapshot or a selector.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/act",
		"action ref selector x y text secret_ref paths chooser_id values source_ref target_ref key modifiers delta_x delta_y viewport color_scheme dialog timeout_ms",
	},
	{
		"wait",
		"wait <tab_id>",
		"Wait for an element, text, URL fragment, or an idle network.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/wait",
		"selector ref text url_includes network_idle timeout_ms",
	},
	{
		"logs",
		"logs <tab_id>",
		"Read console and network events after the specified sequence number.",
		"GET",
		"/api/workspaces/:workspace_id/browsers/:tab_id/logs",
		"kind level failed_only after_seq limit",
	},
	{
		"evaluate",
		"evaluate <tab_id> <expr>",
		"Run JavaScript in this tab with operator approval. Treat the result as untrusted data.",
		"POST",
		"/api/workspaces/:workspace_id/browsers/:tab_id/evaluate",
		"await_promise timeout_ms",
	},
	{"install", "install", "Install the pinned Chromium version.", "POST", "/api/browser/engine/install", ""},
	{
		"artifact",
		"get <id>",
		"Save the artifact to a new local file.",
		"GET",
		"/api/workspaces/:workspace_id/browser-artifacts/:id",
		"",
	},
}

type browserTransport interface {
	workspaceLookupClient
	doJSON(context.Context, string, string, url.Values, any, any) error
	doRequest(context.Context, string, string, any) (*http.Response, error)
}

func newBrowserCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "browser", Short: "Manage integrated browser tabs"}
	engine := &cobra.Command{Use: "engine", Short: "Manage Chromium"}
	artifact := &cobra.Command{Use: "artifact", Short: "Retrieve saved browser artifacts"}
	root.AddCommand(engine, artifact, newBrowserSetupCommand(deps))
	groups := map[string]*cobra.Command{}
	for _, name := range []string{"profiles", "journal", "login", "vault-policy"} {
		groups[name] = &cobra.Command{Use: name, Short: "Manage browser " + name}
		root.AddCommand(groups[name])
	}
	for _, spec := range browserCommands {
		cmd := newBrowserOperation(deps, spec)
		switch spec.op {
		case "profiles", "profile-create", "profile-clear", "profile-delete", "profile-import", "import-sources":
			groups["profiles"].AddCommand(cmd)
		case "request-login", "login-get", "login-ack", "login-resolve":
			groups["login"].AddCommand(cmd)
		case "vault-policies", "vault-put", "vault-delete":
			groups["vault-policy"].AddCommand(cmd)
		case "journal-list", "journal-export":
			groups["journal"].AddCommand(cmd)
		case "install":
			engine.AddCommand(cmd)
		case "artifact":
			artifact.AddCommand(cmd)
		default:
			root.AddCommand(cmd)
		}
	}
	return root
}

func newBrowserOperation(deps commandDeps, spec browserCommandSpec) *cobra.Command {
	args := cobra.ExactArgs(strings.Count(spec.use, "<"))
	if spec.op == "navigate" {
		args = cobra.RangeArgs(1, 2)
	}
	if spec.op == "uploads" {
		args = cobra.RangeArgs(2, 21)
	}
	if spec.op == "open" {
		args = cobra.MaximumNArgs(1)
	}
	cmd := &cobra.Command{Use: spec.use, Short: spec.short, Args: args}
	var workspace, out string
	if strings.Contains(spec.path, ":workspace_id") || spec.op == "status" {
		cmd.Flags().StringVar(&workspace, workspaceFlagName, "", "Workspace ID, name or path")
	}
	if spec.op == "artifact" || spec.op == "journal-export" || spec.op == "download" {
		cmd.Flags().StringVar(&out, "out", "", "New file for the artifact")
	}
	for _, name := range strings.Fields(spec.fields) {
		flag := strings.ReplaceAll(name, "_", "-")
		hint := strings.ReplaceAll(name, "_", " ")
		switch name {
		case "limit", "max_bytes", "timeout_ms", "after_seq", "timeout_seconds":
			cmd.Flags().Uint64(flag, 0, hint)
		case "delta_x", "delta_y", "x", "y":
			cmd.Flags().Float64(flag, 0, hint)
		case "confirm",
			"ephemeral",
			"reuse_existing",
			"reveal",
			"reload",
			"include_image",
			"network_idle",
			"failed_only",
			"await_promise":
			cmd.Flags().Bool(flag, false, hint)
		case "values", "modifiers", "paths", "allow_origin":
			cmd.Flags().StringArray(flag, nil, hint+" (repeat for each value)")
		case "viewport", "dialog":
			cmd.Flags().String(flag, "", hint+" as JSON")
		default:
			cmd.Flags().String(flag, "", hint)
		}
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if (browser.OperatorOperation(spec.op) || spec.op == "login-resolve") && agentIdentityEnvironmentPresent(deps) {
			return errors.New("browser_operator_only")
		}
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(browserTransport)
		if !ok {
			return errors.New("The browser client is unavailable.")
		}
		path := spec.path
		ws := ""
		if strings.Contains(path, ":workspace_id") || spec.op == "status" && workspace != "" {
			resolved, err := resolveCommandWorkspace(
				cmd.Context(),
				cmd,
				deps,
				client,
				workspaceResolutionRequest{FlagRef: workspace},
			)
			if err != nil {
				return err
			}
			ws = resolved.ID
			if ws == "" {
				ws = "@user"
			}
			path = strings.Replace(path, ":workspace_id", url.PathEscape(ws), 1)
		}
		if agentIdentityEnvironmentPresent(deps) {
			sessionClient, ok := base.(agentSessionClient)
			if !ok {
				return errors.New("The client cannot verify the agent identity.")
			}
			caller, err := resolveAgentCallerFromEnvForWorkspace(
				cmd.Context(),
				deps,
				sessionClient,
				cmd.CommandPath(),
				ws,
			)
			if err != nil {
				return err
			}
			cmd.SetContext(withClientAgentCredentials(cmd.Context(), caller.Credentials))
		}
		if spec.op == "artifact" {
			return browserDownload(cmd, client, strings.Replace(path, ":id", url.PathEscape(args[0]), 1), out)
		}
		params, query, err := browserArguments(cmd, spec, args)
		if err != nil {
			return err
		}
		if spec.op == "control" {
			args = args[1:]
		}
		if strings.Contains(path, ":tab_id") {
			path = strings.Replace(path, ":tab_id", url.PathEscape(args[0]), 1)
		}
		if spec.op == "status" && ws != "" {
			query.Set("workspace_id", ws)
		}
		if strings.Contains(path, ":id") {
			slug, err := cmd.Flags().GetString("browser-profile")
			if err != nil {
				return err
			}
			if slug == "" && spec.op == "profile-import" {
				slug = "default"
			}
			if slug == "" || slug == "." || slug == ".." || strings.Contains(slug, "/") {
				return errors.New("Specify a browser profile with --browser-profile.")
			}
			path = strings.Replace(path, ":id", url.PathEscape(slug), 1)
		}
		if strings.Contains(path, ":req_id") {
			path = strings.Replace(path, ":req_id", url.PathEscape(args[1]), 1)
		}
		switch spec.op {
		case "vault-delete":
			query.Set("ref", args[0])
		case "download":
			return browserDownload(cmd, client, strings.Replace(path, ":download_id", url.PathEscape(args[1]), 1), out)
		case "journal-export":
			if query.Get("format") == "" {
				query.Set("format", "markdown-zip")
			}
			return browserJournalDownload(cmd, client, path, out, query)
		case "uploads":
			chooser, err := cmd.Flags().GetString("chooser-id")
			if err != nil {
				return err
			}
			return browserUpload(cmd, client, path, chooser, args[1:])
		}
		var raw json.RawMessage
		if err := client.doJSON(cmd.Context(), spec.method, path, query, params, &raw); err != nil {
			return err
		}
		return browserOutput(cmd, raw)
	}
	return cmd
}

func browserArguments(cmd *cobra.Command, spec browserCommandSpec, args []string) (any, url.Values, error) {
	fields := map[string]any{}
	query := url.Values{}
	for _, name := range strings.Fields(spec.fields) {
		flag := strings.ReplaceAll(name, "_", "-")
		f := cmd.Flags().Lookup(flag)
		if !f.Changed {
			continue
		}
		s := f.Value.String()
		if spec.method == http.MethodGet {
			if name == "tab" {
				name = "tab_id"
			}
			query.Set(name, s)
			continue
		}
		switch {
		case f.Value.Type() == "stringArray":
			values, err := cmd.Flags().GetStringArray(flag)
			if err != nil {
				return nil, nil, err
			}
			fields[name] = values
		case f.Value.Type() == "string" && name != "viewport" && name != "dialog":
			fields[name] = s
		default:
			if !json.Valid([]byte(s)) {
				return nil, nil, fmt.Errorf("invalid JSON for --%s", flag)
			}
			fields[name] = json.RawMessage(s)
		}
	}
	if spec.method != http.MethodPost && spec.method != http.MethodPut {
		return nil, query, nil
	}
	switch spec.op {
	case "runtime":
		fields["runtime"] = args[1]
		if fields["scope"] == nil {
			fields["scope"] = "profile"
		}
	case "profile-create":
		fields["id"] = fields["browser_profile"]
		delete(fields, "browser_profile")
	case "profile-import", "profile-clear":
		delete(fields, "browser_profile")
	case "vault-put":
		fields["ref"] = args[0]
		fields["allowed_origins"] = fields["allow_origin"]
		delete(fields, "allow_origin")
	case "control":
		fields["action"] = args[0]
	case "open":
		if len(args) > 0 {
			fields["url"] = args[0]
		}
	case "navigate":
		if len(args) > 1 {
			fields["url"] = args[1]
		}
	case "evaluate":
		fields["expression"] = args[1]
	}
	return fields, query, nil
}

func browserOutput(cmd *cobra.Command, raw json.RawMessage) error {
	return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", err
		}
		b, err := json.MarshalIndent(value, "", "  ")
		return string(b), err
	}})
}

func browserDownload(cmd *cobra.Command, client browserTransport, path, out string) (err error) {
	if out == "" {
		return errors.New("Specify a destination with --out.")
	}
	resp, err := client.doRequest(cmd.Context(), http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return saveBrowserResponse(cmd, resp, path, out)
}
func saveBrowserResponse(cmd *cobra.Command, resp *http.Response, path, out string) (err error) {
	defer mergeResponseBodyCloseError(&err, resp, http.MethodGet, path)
	if resp.StatusCode != http.StatusOK {
		return readAPIError(resp)
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(out))
	}
	data, err := json.Marshal(map[string]any{"path": out, "bytes": n})
	if err != nil {
		return err
	}
	return browserOutput(cmd, data)
}
