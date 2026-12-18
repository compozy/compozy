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

type browserTransport interface {
	workspaceLookupClient
	doJSON(context.Context, string, string, url.Values, any, any) error
	doRequest(context.Context, string, string, any) (*http.Response, error)
}

func browserClientForOperation(deps commandDeps, op string) (browserTransport, error) {
	if (browser.OperatorOperation(op) || op == "login-resolve") && agentIdentityEnvironmentPresent(deps) {
		return nil, errors.New("browser_operator_only")
	}
	base, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	client, ok := base.(browserTransport)
	if !ok {
		return nil, errors.New("The browser client is unavailable.")
	}
	return client, nil
}

func runBrowserOperation(
	cmd *cobra.Command,
	deps commandDeps,
	spec browserCommandSpec,
	args []string,
	workspace, out string,
) error {
	client, err := browserClientForOperation(deps, spec.op)
	if err != nil {
		return err
	}

	ws, err := resolveBrowserWorkspace(cmd, deps, client, spec, workspace)
	if err != nil {
		return err
	}
	if err := bindBrowserCaller(cmd, deps, client, ws); err != nil {
		return err
	}
	path := strings.Replace(spec.path, ":workspace_id", url.PathEscape(ws), 1)
	if spec.op == "artifact" {
		return browserDownload(cmd, client, strings.Replace(path, ":id", url.PathEscape(args[0]), 1), out)
	}
	params, query, err := browserArguments(cmd, spec, args)
	if err != nil {
		return err
	}

	if spec.op == "status" && ws != "" {
		query.Set("workspace_id", ws)
	}
	path, err = browserRequestPath(cmd, spec.op, path, args)
	if err != nil {
		return err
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

func resolveBrowserWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	client browserTransport,
	spec browserCommandSpec,
	workspace string,
) (string, error) {
	if !strings.Contains(spec.path, ":workspace_id") && (spec.op != "status" || workspace == "") {
		return "", nil
	}
	resolved, err := resolveCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: workspace},
	)
	if err != nil {
		return "", err
	}
	if resolved.ID == "" {
		return "@user", nil
	}
	return resolved.ID, nil
}

func bindBrowserCaller(cmd *cobra.Command, deps commandDeps, client browserTransport, ws string) error {
	if !agentIdentityEnvironmentPresent(deps) {
		return nil
	}
	sessionClient, ok := client.(agentSessionClient)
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
	return nil
}

func browserRequestPath(cmd *cobra.Command, op, path string, args []string) (string, error) {
	if op == "control" {
		args = args[1:]
	}
	if strings.Contains(path, ":tab_id") {
		path = strings.Replace(path, ":tab_id", url.PathEscape(args[0]), 1)
	}
	if strings.Contains(path, ":id") {
		slug, err := cmd.Flags().GetString("browser-profile")
		if err != nil {
			return "", err
		}
		if slug == "" && op == "profile-import" {
			slug = "default"
		}
		if slug == "" || slug == "." || slug == ".." || strings.Contains(slug, "/") {
			return "", errors.New("Specify a browser profile with --browser-profile.")
		}
		path = strings.Replace(path, ":id", url.PathEscape(slug), 1)
	}
	if strings.Contains(path, ":req_id") {
		path = strings.Replace(path, ":req_id", url.PathEscape(args[1]), 1)
	}

	return path, nil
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
	applyBrowserArguments(fields, spec.op, args)
	return fields, query, nil
}

func applyBrowserArguments(fields map[string]any, op string, args []string) {
	switch op {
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
