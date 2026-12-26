package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	"github.com/spf13/cobra"
)

const (
	credentialAPIPath    = "/api/credentials/"
	credentialHistoryKey = "history"
	credentialListKey    = "list"
	credentialConfirmKey = "confirm"
	credentialRemovedKey = "removed"
	credentialStatusKey  = "status"
)

type credentialClient interface {
	doJSON(context.Context, string, string, url.Values, any, any) error
	doJSONWithWait(context.Context, time.Duration, string, string, url.Values, any, any) error
	agentSessionClient
}

func credentialCapability(ctx context.Context, client credentialClient) (bool, error) {
	var identity contract.RuntimeIdentityPayload
	if err := client.doJSON(ctx, http.MethodGet, "/api/status/identity", nil, nil, &identity); err != nil {
		if api, ok := errors.AsType[*daemonAPIError](err); ok && api.statusCode == http.StatusNotFound {
			return false, nil
		}
		if api, ok := errors.AsType[*terminalAPIError](err); ok && api.statusCode == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}
	return slices.Contains(identity.Capabilities, contract.CapabilityCredentials), nil
}

func credentialConnection(
	cmd *cobra.Command,
	deps commandDeps,
	operator bool,
) (credentialClient, context.Context, error) {
	ctx := cmd.Context()
	if operator && agentIdentityEnvironmentPresent(deps) {
		return nil, ctx, credential.ErrOperatorOnly
	}
	base, err := clientFromDeps(deps)
	if err != nil {
		return nil, ctx, err
	}
	client, ok := base.(credentialClient)
	if !ok {
		return nil, ctx, credential.ErrUnsupported
	}
	supported, err := credentialCapability(ctx, client)
	if err != nil {
		return nil, ctx, err
	}
	if !supported {
		return nil, ctx, credential.ErrUnsupported
	}
	return client, withClientAgentCredentials(ctx, agentCredentialsFromEnv(deps)), nil
}
func credentialOutput(cmd *cobra.Command, data any, lines []string) error {
	return writeCommandOutput(
		cmd,
		outputBundle{jsonValue: data, human: func() (string, error) { return strings.Join(lines, "\n"), nil }},
	)
}

func newCredentialCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "credential", Short: "Request and manage access to credentials"}
	devices := &cobra.Command{Use: "approver", Short: "Manage approval devices"}
	root.AddCommand(newCredentialRequestCommand(deps), devices)
	root.AddCommand(newCredentialSourceCommand(deps), newCredentialListCommand(deps))
	for _, spec := range []struct {
		parent     *cobra.Command
		name, help string
		args       cobra.PositionalArgs
		operator   bool
	}{
		{root, "status [request-id]", "Show requests and active access", cobra.MaximumNArgs(1), false},
		{root, "cancel <request-id>", "Cancel a request of this session", cobra.ExactArgs(1), false},
		{root, "deny <request-id>", "Deny a request", cobra.ExactArgs(1), true},
		{root, "grants", "List active access", cobra.NoArgs, false},
		{root, "revoke <grant-id>", "Revoke access", cobra.ExactArgs(1), true},
		{root, credentialHistoryKey, "List credential uses", cobra.NoArgs, true},
		{devices, credentialListKey, "List approval devices", cobra.NoArgs, true},
		{devices, "confirm <key-id>", "Confirm the first device on this computer", cobra.ExactArgs(1), true},
		{devices, "remove <key-id>", "Remove an approval device", cobra.ExactArgs(1), true},
	} {
		var code, session, since string
		command := &cobra.Command{
			Use:   spec.name,
			Short: spec.help,
			Args:  spec.args,
			RunE: func(cmd *cobra.Command, args []string) error {
				client, ctx, err := credentialConnection(cmd, deps, spec.operator)
				if err != nil {
					return err
				}
				var id string
				if len(args) > 0 {
					id = url.PathEscape(args[0])
				}
				switch cmd.Name() {
				case credentialListKey:
					return listCredentialApprovers(ctx, cmd, client)
				case credentialConfirmKey:
					return confirmCredentialApprover(ctx, cmd, client, id, code)
				case "remove", "revoke":
					collection := "grants"
					if cmd.Name() == "remove" {
						collection = "approvers"
					}
					path := credentialAPIPath + collection + "/" + id
					if err := client.doJSON(ctx, "DELETE", path, nil, nil, nil); err != nil {
						return err
					}
					return credentialOutput(cmd, map[string]string{credentialRemovedKey: id}, []string{id})
				case "deny", "cancel", credentialStatusKey:
					if id == "" {
						return credentialLists(ctx, cmd, client, credentialStatusKey, "", "")
					}
					method, path := "GET", credentialAPIPath+"requests/"+id
					if cmd.Name() != credentialStatusKey {
						method = "POST"
						path += "/" + cmd.Name()
					}
					var out contract.CredentialRequestResponse
					if err := client.doJSON(ctx, method, path, nil, nil, &out); err != nil {
						return err
					}
					return credentialOutput(cmd, out, []string{credentialRequestLine(out.Request)})
				default:
					return credentialLists(ctx, cmd, client, cmd.Name(), session, since)
				}
			},
		}
		switch command.Name() {
		case credentialConfirmKey:
			command.Flags().StringVar(&code, "code", "", "Comparison code on the device")
		case credentialHistoryKey:
			command.Flags().StringVar(&session, "session", "", "Session ID")
			command.Flags().StringVar(&since, "since", "", "Time period, such as 7d")
		}
		spec.parent.AddCommand(command)
	}
	return root
}
func listCredentialApprovers(ctx context.Context, cmd *cobra.Command, client credentialClient) error {
	var out contract.CredentialApproversResponse
	if err := client.doJSON(ctx, "GET", credentialAPIPath+"approvers", nil, nil, &out); err != nil {
		return err
	}
	var lines []string
	for _, k := range out.Approvers {
		code := k.Code
		if len(code) == 12 {
			code = code[:4] + "-" + code[4:8] + "-" + code[8:]
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %q  %s", k.KeyID, k.State, k.Name, code))
	}
	return credentialOutput(cmd, out, lines)
}

func confirmCredentialApprover(
	ctx context.Context,
	cmd *cobra.Command,
	client credentialClient,
	id, code string,
) error {
	if code == "" {
		return cliErrorf("--code is required")
	}
	var out contract.CredentialApproverResponse
	if err := client.doJSON(
		ctx,
		"POST",
		credentialAPIPath+"approvers/"+id+"/confirm",
		nil,
		contract.ConfirmCredentialApproverRequest{Code: code},
		&out,
	); err != nil {
		return err
	}
	return credentialOutput(
		cmd,
		out,
		[]string{
			fmt.Sprintf(
				humanLabel(
					"%q can approve credential requests. Add a second device in case you lose this one.",
				),
				out.Approver.Name,
			),
		},
	)
}

func credentialRequestLine(r contract.CredentialRequest) string {
	return fmt.Sprintf("%s  %s  %s  %s", r.RequestID, r.SessionID, r.Status, r.ExpiresAt.Format(time.RFC3339))
}

// credentialFieldNames quotes each name, because a vault item can have any characters in its title.
func credentialFieldNames(fields []contract.CredentialGrantField) string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = strconv.Quote(field.Item + "/" + field.Label)
	}
	return strings.Join(names, ", ")
}

func credentialListFilters(query url.Values, session, since string) error {
	if session != "" {
		query.Set("session", session)
	}
	if since != "" {
		if days, ok := strings.CutSuffix(since, "d"); ok {
			n, err := strconv.Atoi(days)
			if err != nil || n < 1 || n > 90 {
				return cliErrorf("--since requires 1 to 90 days")
			}
			since = strconv.Itoa(n*24) + "h"
		}
		d, err := time.ParseDuration(since)
		if err != nil || d <= 0 {
			return cliErrorf("--since requires a positive duration")
		}
		query.Set("since", time.Now().Add(-d).UTC().Format(time.RFC3339))
	}
	return nil
}

func pendingCredentialRequests(
	ctx context.Context,
	client credentialClient,
	query url.Values,
) ([]contract.CredentialRequest, error) {
	rows := []contract.CredentialRequest{}
	query.Set(credentialStatusKey, credential.RequestPending)
	for {
		var page contract.CredentialRequestsResponse
		if err := client.doJSON(ctx, "GET", credentialAPIPath+"requests", query, nil, &page); err != nil {
			return nil, err
		}
		rows = append(rows, page.Requests...)
		if page.NextCursor == "" {
			break
		}
		query.Set("cursor", page.NextCursor)
	}
	query.Del("cursor")
	query.Del(credentialStatusKey)
	return rows, nil
}

func credentialLists(
	ctx context.Context,
	cmd *cobra.Command,
	client credentialClient,
	kind, session, since string,
) error {
	data := map[string]any{}
	var lines []string
	query := url.Values{}
	if err := credentialListFilters(query, session, since); err != nil {
		return err
	}

	if kind == credentialStatusKey {
		rows, err := pendingCredentialRequests(ctx, client, query)
		if err != nil {
			return err
		}
		data["requests"] = rows
		for _, r := range rows {
			lines = append(lines, credentialRequestLine(r))
		}
	}
	if kind == credentialHistoryKey {
		rows := []contract.CredentialUse{}
		for {
			var page contract.CredentialUsesResponse
			if err := client.doJSON(ctx, "GET", credentialAPIPath+"uses", query, nil, &page); err != nil {
				return err
			}
			rows = append(rows, page.Uses...)
			if page.NextCursor == "" {
				break
			}
			query.Set("cursor", page.NextCursor)
		}
		data["uses"] = rows
		for _, u := range rows {
			line := fmt.Sprintf(
				"%s  %s  %s  %q  %s  %s",
				u.UsedAt.Format(time.RFC3339),
				u.SessionID,
				credentialFieldNames(u.Fields),
				u.Destination,
				u.Result,
				u.ErrorCode,
			)
			lines = append(lines, line)
		}
	} else {
		rows := []contract.CredentialGrant{}
		for {
			var page contract.CredentialGrantsResponse
			if err := client.doJSON(ctx, "GET", credentialAPIPath+"grants", query, nil, &page); err != nil {
				return err
			}
			rows = append(rows, page.Grants...)
			if page.NextCursor == "" {
				break
			}
			query.Set("cursor", page.NextCursor)
		}
		data["grants"] = rows
		for _, g := range rows {
			line := fmt.Sprintf(
				"%s  %s  %s  %s  %d  %s",
				g.GrantID,
				g.SessionID,
				credentialFieldNames(g.Fields),
				g.Scope,
				g.Uses,
				g.ExpiresAt.Format(time.RFC3339),
			)
			lines = append(lines, line)
		}
	}
	return credentialOutput(cmd, data, lines)
}

func bindCredentialRequest(
	cmd *cobra.Command,
	req *contract.CreateCredentialRequest,
	args, bindings []string,
	stdin string,
) error {
	if req.TerminalID != "" {
		if len(args) != 0 || len(bindings) != 1 || stdin != "" {
			return credential.ErrBindingInvalid
		}
		req.Credentials = []contract.CredentialBinding{{Ref: bindings[0], Prompt: true}}
	} else {
		if len(args) == 0 || cmd.ArgsLenAtDash() != 0 {
			return credential.ErrBindingInvalid
		}
		req.Command, req.Args = args[0], args[1:]
		for _, value := range bindings {
			key, ref, ok := strings.Cut(value, "=")
			if !ok || key == "" || ref == "" {
				return credential.ErrBindingInvalid
			}
			req.Credentials = append(req.Credentials, contract.CredentialBinding{Ref: ref, Env: key})
		}
		if stdin != "" {
			req.Credentials = append(req.Credentials, contract.CredentialBinding{Ref: stdin, Stdin: true})
		}
	}
	return nil
}

func newCredentialRequestCommand(deps commandDeps) *cobra.Command {
	var req contract.CreateCredentialRequest
	var env, bindings []string
	var stdin string
	var duration time.Duration
	cmd := &cobra.Command{
		Use:   "request [flags] -- [command] [args...]",
		Short: "Request access for a command or hidden prompt",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, ctx, err := credentialConnection(cmd, deps, false)
			if err != nil {
				return err
			}
			if !agentIdentityEnvironmentPresent(deps) {
				return credential.ErrSessionRequired
			}
			caller, err := resolveAgentCallerFromEnv(ctx, deps, client, "credential.request")
			if err != nil {
				return err
			}
			req.Env, err = terminalEnvironment(env)
			if err != nil {
				return err
			}
			if duration < 0 || duration%time.Second != 0 {
				return credential.ErrBindingInvalid
			}
			req.DurationSeconds = int64(duration / time.Second)
			if err := bindCredentialRequest(cmd, &req, args, bindings, stdin); err != nil {
				return err
			}
			path := "/api/workspaces/" + url.PathEscape(
				caller.Session.WorkspaceID,
			) + "/sessions/" + url.PathEscape(
				caller.Session.ID,
			) + "/credential-requests"
			var out contract.CreateCredentialResponse
			if err := client.doJSONWithWait(ctx, 20*time.Second, "POST", path, nil, req, &out); err != nil {
				return err
			}
			if out.Request != nil {
				return credentialOutput(cmd, out, []string{credentialRequestLine(*out.Request)})
			}
			if out.Grant == nil {
				return credential.ErrApprovalRequired
			}
			return credentialOutput(cmd, out, []string{out.Status + "  " + out.Grant.GrantID})
		},
	}
	flags := cmd.Flags()
	flags.StringArrayVar(&bindings, "credential", nil, "Bind NAME=ref or specify a prompt reference")
	flags.StringVar(&stdin, "credential-stdin", "", "Field reference for standard input")
	flags.StringVar(&req.Purpose, "purpose", "", "Reason for access")
	flags.StringVar(&req.TerminalID, "terminal", "", "Terminal with a hidden prompt")
	flags.DurationVar(&duration, "for", 0, "Suggested access duration")
	flags.StringVar(&req.Cwd, "cwd", "", "Working directory")
	flags.StringVar(&req.Worktree, "worktree", "", "Worktree ID or name")
	flags.StringArrayVar(&env, "env", nil, "Set an environment variable as K=V")
	flags.BoolVar(&req.Visible, "visible", false, "Show the terminal")
	mustMarkFlagRequired(cmd, "purpose")
	return cmd
}
