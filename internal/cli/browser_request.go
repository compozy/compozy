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
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/spf13/cobra"
)

type browserTransport interface {
	workspaceLookupClient
	doJSON(context.Context, string, string, url.Values, any, any) error
	doJSONWithWait(context.Context, time.Duration, string, string, url.Values, any, any) error
	doRequest(context.Context, string, string, any) (*http.Response, error)
	doRequestWithCredentials(
		context.Context, string, string, url.Values, any, string, agentidentity.Credentials,
	) (*http.Response, error)
}

func browserClientForOperation(deps commandDeps, op string) (browserTransport, error) {
	operator := browser.OperatorOperation(op) || browserRetiredImport(op) ||
		op == browserLoginResolveOp || op == browserLoginsChangeOp
	if operator && agentIdentityEnvironmentPresent(deps) {
		return nil, cliErrorf("browser_operator_only")
	}
	base, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	client, ok := base.(browserTransport)
	if !ok {
		return nil, cliErrorf("the browser client is unavailable")
	}
	return client, nil
}

func warnBrowserDeprecation(cmd *cobra.Command, spec browserCommandSpec) {
	if spec.profileScoped() && cmd.Flags().Changed(workspaceFlagName) {
		warning := commandLabel(
			cmd,
			"--workspace is deprecated. Omit it before v0.8.15. Browser data belongs to the CompozyOS profile.",
		)
		cmd.PrintErrln(warning)
	}
	if browserRetiredImport(spec.op) {
		cmd.PrintErrln(commandLabel(cmd, browserRetiredImportWarning))
	}
}

func runBrowserOperation(
	cmd *cobra.Command,
	deps commandDeps,
	spec browserCommandSpec,
	args []string,
	workspace, out string,
) error {
	warnBrowserDeprecation(cmd, spec)
	spec, err := selectBrowserOperation(cmd, deps, spec, args)
	if err != nil {
		return err
	}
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
	if spec.op == browserArtifactOp {
		return browserDownload(cmd, client, strings.Replace(path, ":id", url.PathEscape(args[0]), 1), out)
	}
	params, query, err := browserArguments(cmd, spec, args)
	if err != nil {
		return err
	}

	if spec.op == statusCommandKey && ws != "" {
		query.Set("workspace_id", ws)
	}
	path, err = browserRequestPath(cmd, spec.op, path, args)
	if err != nil {
		return err
	}
	switch spec.op {
	case browserVaultDeleteOp:
		query.Set("ref", args[0])
	case browserDownloadOp:
		return browserDownload(cmd, client, strings.Replace(path, ":download_id", url.PathEscape(args[1]), 1), out)
	case browserJournalExportOp:
		if query.Get("format") == "" {
			query.Set("format", "markdown-zip")
		}
		return browserJournalDownload(cmd, client, path, out, query)
	case browserUploadsOp:
		chooser, err := cmd.Flags().GetString("chooser-id")
		if err != nil {
			return err
		}
		return browserUpload(cmd, client, path, chooser, args[1:])
	}
	wait := browserOperationWait(cmd, spec.op)
	var raw json.RawMessage
	if err := client.doJSONWithWait(cmd.Context(), wait, spec.method, path, query, params, &raw); err != nil {
		return err
	}
	return browserResponseOutput(cmd, client, spec.op, path, query, raw)
}

// The daemon uses these waits when the command sets none.
const (
	browserActionWait     = 10 * time.Second
	browserNavigationWait = 30 * time.Second
	browserInstallWait    = 45 * time.Second
	browserLongestWait    = 24 * time.Hour
)

// browserOperationWait returns how long the daemon can work on the operation before it answers.
func browserOperationWait(cmd *cobra.Command, op string) time.Duration {
	timeout := cmd.Flags().Lookup("timeout-ms")
	if timeout != nil {
		wait, err := time.ParseDuration(timeout.Value.String() + "ms")
		if err != nil || wait > browserLongestWait {
			return browserLongestWait
		}
		if wait > 0 {
			return wait
		}
	}
	switch op {
	case openCommandKey, browserReopenOp, browserNavigateOp:
		return browserNavigationWait
	case installCommandKey:
		return browserInstallWait
	}
	if timeout != nil {
		return browserActionWait
	}
	return 0
}

func browserResponseOutput(
	cmd *cobra.Command, client browserTransport, op, path string, query url.Values, raw json.RawMessage,
) error {
	if op == cliListVerb {
		return browserListOutput(cmd, client, path, query, raw)
	}
	if op == browserTrustOp {
		return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
			var result browser.TrustedCertificate
			if err := json.Unmarshal(raw, &result); err != nil {
				return "", err
			}
			var tab browser.TabSnapshot
			tabPath := strings.TrimSuffix(path, "/certificate-trust")
			if err := client.doJSON(
				cmd.Context(),
				http.MethodGet,
				tabPath,
				nil,
				nil,
				&tab,
			); err != nil ||
				tab.BrowserProfile == "" {
				return fmt.Sprintf(humanLabel("Trusted %s."), result.Origin), nil
			}
			return fmt.Sprintf(
				humanLabel("Trusted %s for the browser profile %q."),
				result.Origin,
				tab.BrowserProfile,
			), nil
		}})
	}
	return browserOperationOutput(cmd, op, raw)
}

func resolveBrowserWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	client browserTransport,
	spec browserCommandSpec,
	workspace string,
) (string, error) {
	if !strings.Contains(spec.path, ":workspace_id") && (spec.op != statusCommandKey || workspace == "") {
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
		return workspaceaccess.UserSelector, nil
	}
	return resolved.ID, nil
}

func bindBrowserCaller(cmd *cobra.Command, deps commandDeps, client browserTransport, ws string) error {
	if !agentIdentityEnvironmentPresent(deps) {
		return nil
	}
	sessionClient, ok := client.(agentSessionClient)
	if !ok {
		return cliErrorf("the client cannot verify the agent identity")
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
	if op == browserControlOp {
		args = args[1:]
	}
	if len(args) > 0 {
		path = strings.Replace(path, ":tab_id", url.PathEscape(args[0]), 1)
	}
	if strings.Contains(path, ":id") {
		slug, err := cmd.Flags().GetString("browser-profile")
		if err != nil {
			return "", err
		}
		if slug == "" && op == browserProfileImportOp {
			slug = "default"
		}
		if slug == "" || slug == "." || slug == ".." || strings.Contains(slug, "/") {
			return "", cliErrorf("specify a browser profile with --browser-profile")
		}
		path = strings.Replace(path, ":id", url.PathEscape(slug), 1)
	}
	if len(args) > 1 {
		path = strings.Replace(path, ":req_id", url.PathEscape(args[1]), 1)
	}

	return path, nil
}

func browserArguments(cmd *cobra.Command, spec browserCommandSpec, args []string) (any, url.Values, error) {
	fields := map[string]any{}
	query := url.Values{}
	for name := range strings.FieldsSeq(spec.fields) {
		flag := strings.ReplaceAll(name, "_", "-")
		f := cmd.Flags().Lookup(flag)
		if !f.Changed {
			continue
		}
		s := f.Value.String()
		switch name {
		case "challenge":
			name = "challenge_id"
		case browserSessionFlag:
			name = automationSessionIDKey
		case "after":
			name = "after_tab_id"
		}
		if spec.method == http.MethodGet {
			if name == browserTabField {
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
				return nil, nil, cliErrorf("invalid JSON for --%s", flag)
			}
			fields[name] = json.RawMessage(s)
		}
	}
	if spec.method != http.MethodPost && spec.method != http.MethodPut && spec.method != http.MethodPatch {
		return nil, query, nil
	}
	applyBrowserArguments(fields, spec.op, args)
	return fields, query, nil
}

func applyBrowserArguments(fields map[string]any, op string, args []string) {
	switch op {
	case browserBulkCloseOp:
		if len(args) > 0 {
			fields["tab_ids"] = args
		}
	case browserReopenOp:
		if len(args) == 0 && fields[automationSessionIDKey] == nil {
			fields[automationSessionIDKey] = ""
		}
	case cliRuntimeKey:
		fields[cliRuntimeKey] = args[1]
		if fields[cliOutputScopeKey] == nil {
			fields[cliOutputScopeKey] = "profile"
		}
	case browserProfileCreateOp:
		fields["id"] = fields[browserProfileField]
		delete(fields, browserProfileField)
	case browserProfileImportOp, browserProfileClearOp:
		delete(fields, browserProfileField)
	case browserVaultPutOp:
		fields["ref"] = args[0]
		fields["allowed_origins"] = fields[browserAllowOriginField]
		delete(fields, browserAllowOriginField)
	case browserControlOp:
		fields["action"] = args[0]
	case openCommandKey:
		if len(args) > 0 {
			fields["url"] = args[0]
		}
	case browserNavigateOp:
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
		return cliErrorf("specify a destination with --out")
	}
	resp, err := client.doRequest(cmd.Context(), http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer mergeResponseBodyCloseError(&err, resp, http.MethodGet, path)
	return saveBrowserResponse(cmd, resp, out)
}

func saveBrowserResponse(cmd *cobra.Command, resp *http.Response, out string) error {
	if resp.StatusCode != http.StatusOK {
		return readAPIError(resp)
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	if err := errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(out))
	}
	data, err := json.Marshal(map[string]any{cliPathKey: out, "bytes": n})
	if err != nil {
		return err
	}
	return browserOutput(cmd, data)
}
