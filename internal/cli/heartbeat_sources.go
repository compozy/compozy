package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/spf13/cobra"
)

const heartbeatAgentNotFoundCode = "agent_not_found"

type heartbeatSourcesClient interface {
	HeartbeatSources(context.Context, string, AgentQuery) (contract.HeartbeatSourceCatalogPayload, error)
	HeartbeatScriptApproval(context.Context, string, string, AgentQuery, string, bool) error
}

var _ heartbeatSourcesClient = (*daemonClient)(nil)

func (c *daemonClient) HeartbeatSources(
	ctx context.Context,
	name string,
	query AgentQuery,
) (contract.HeartbeatSourceCatalogPayload, error) {
	var result contract.HeartbeatSourceCatalogPayload
	err := c.doJSON(
		ctx,
		http.MethodGet,
		"/api/agents/"+url.PathEscape(name)+"/heartbeat/sources",
		agentValues(query),
		nil,
		&result,
	)
	if failure, ok := errors.AsType[*daemonAPIError](err); ok && failure.payload.Code == heartbeatAgentNotFoundCode {
		if query.Workspace != "" {
			return result, heartbeatFailure(
				heartbeatAgentNotFoundCode,
				"agent %q not found in %s",
				name,
				query.Workspace,
			)
		}
		return result, heartbeatFailure(heartbeatAgentNotFoundCode, "agent %q not found", name)
	}
	return result, err
}

func (c *daemonClient) HeartbeatScriptApproval(
	ctx context.Context,
	name, script string,
	query AgentQuery,
	hash string,
	revoke bool,
) error {
	method := http.MethodPost
	if revoke {
		method = http.MethodDelete
	}
	return c.doJSON(
		ctx,
		method,
		"/api/agents/"+url.PathEscape(name)+"/heartbeat/scripts/"+url.PathEscape(script)+"/approve",
		agentValues(query),
		contract.HeartbeatScriptApprovalRequest{SHA256: hash},
		nil,
	)
}
func newAgentHeartbeatSourcesCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sources <agent>",
		Short: "List available check-in sources",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			sources, ok := client.(heartbeatSourcesClient)
			if !ok {
				return cliErrorf("check-in source client unavailable")
			}
			query, err := agentQueryFromCommand(cmd, deps, client)
			if err != nil {
				return err
			}
			catalog, err := sources.HeartbeatSources(cmd.Context(), args[0], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: catalog, human: func() (string, error) {
				text, err := heartbeatSourceCatalogText(catalog)
				if err != nil {
					return "", err
				}
				return text + heartbeatSourceStateText(cmd, client, args[0], query.Workspace), nil
			}})
		},
	}
	addWorkspaceFlag(cmd)
	for _, revoke := range []bool{false, true} {
		cmd.AddCommand(newHeartbeatScriptApprovalCommand(deps, revoke))
	}
	return cmd
}

func heartbeatSourceCatalogText(catalog contract.HeartbeatSourceCatalogPayload) (string, error) {
	var b strings.Builder
	table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, humanLabel("KIND\tTITLE\tFROM"))
	if len(catalog.Kinds) == 0 {
		fmt.Fprintln(table, humanLabel("(none)"))
	}
	for _, kind := range catalog.Kinds {
		fmt.Fprintf(table, humanLabel("%s\t%s\textension %s\n"), kind.Kind, kind.Title, kind.Extension)
	}
	if err := table.Flush(); err != nil {
		return "", err
	}
	fmt.Fprintln(table, humanLabel("SCRIPT\tEXECUTABLE\tAPPROVED"))
	if len(catalog.Scripts) == 0 {
		fmt.Fprintln(table, humanLabel("(none)"))
	}
	for _, script := range catalog.Scripts {
		fmt.Fprintf(table, "%s\t%s\t%s\n", script.Name, humanBool(script.Executable), humanBool(script.Approved))
	}
	if err := table.Flush(); err != nil {
		return "", err
	}
	state := "enabled"
	if !catalog.ScriptsEnabled {
		state = daemonDisabledKey
	}
	fmt.Fprintf(
		&b,
		humanLabel("Scripts: %s · Limits: %s, %s per check\n"),
		humanState("scripts.", state),
		humanQuantity(int64(catalog.Limits.MaxPerAgent), "1 source", "%s sources"),
		humanQuantity(int64(catalog.Limits.MaxItems), "1 item", "%s items"),
	)
	return b.String(), nil
}

func newHeartbeatScriptApprovalCommand(deps commandDeps, revoke bool) *cobra.Command {
	verb := loopApproveKey
	if revoke {
		verb = authorityRevokeAction
	}
	var yes bool
	var hash string
	cmd := &cobra.Command{
		Use:   verb + " <agent> <script>",
		Short: verb + " a check-in script (operator only)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if agentIdentityEnvironmentPresent(deps) {
				return heartbeatFailure(
					"source_approval_operator_only",
					"only the operator can approve or revoke source scripts",
				)
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			sources, ok := client.(heartbeatSourcesClient)
			if !ok {
				return cliErrorf("check-in source client unavailable")
			}
			query, err := agentQueryFromCommand(cmd, deps, client)
			if err != nil {
				return err
			}
			if !revoke {
				hash, err = reviewHeartbeatScript(cmd, sources, args[0], args[1], query, hash)
				if err != nil {
					return err
				}
			}
			if !yes {
				confirmed, err := confirmHeartbeatScriptApproval(cmd, revoke)
				if err != nil {
					return err
				}
				if !confirmed {
					return nil
				}
			}
			if err := sources.HeartbeatScriptApproval(
				cmd.Context(),
				args[0],
				args[1],
				query,
				hash,
				revoke,
			); err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				outputBundle{
					jsonValue: map[string]string{"script": args[1], "action": verb},
					human: func() (string, error) {
						return heartbeatScriptApprovalText(args[1], hash, revoke), nil
					},
				},
			)
		},
	}
	addWorkspaceFlag(cmd)
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the operation")
	if !revoke {
		cmd.Flags().StringVar(&hash, "sha256", "", "Expected script hash")
	}
	return cmd
}

func reviewHeartbeatScript(
	cmd *cobra.Command,
	sources heartbeatSourcesClient,
	agent, name string,
	query AgentQuery,
	hash string,
) (string, error) {
	catalog, err := sources.HeartbeatSources(cmd.Context(), agent, query)
	if err != nil {
		return "", err
	}
	found := false
	for _, script := range catalog.Scripts {
		if script.Name == name {
			found = true
			if hash != "" && hash != script.SHA256 {
				return "", heartbeatFailure(
					"source_script_changed",
					"%s is %s, not %s", name, script.SHA256, hash,
				)
			}
			if hash == "" {
				hash = script.SHA256
			}
			if _, err := fmt.Fprintf(
				cmd.ErrOrStderr(),
				"Script %s (%s)\n  %s\n",
				script.Name,
				agent,
				script.SHA256,
			); err != nil {
				return "", err
			}
			if script.LastModified != nil {
				if _, err := fmt.Fprint(cmd.ErrOrStderr(), heartbeatScriptReviewText(cmd, script)); err != nil {
					return "", err
				}
			}
		}
	}
	if !found {
		return "", cliErrorf("source_script_missing: script is not in the catalog")
	}
	return hash, nil
}

func heartbeatScriptReviewText(cmd *cobra.Command, script contract.HeartbeatSourceScriptPayload) string {
	if localizedCommand(cmd) {
		return fmt.Sprintf(
			humanLabel("  %s, last modified %s\n"),
			humanQuantity(
				int64(script.LineCount),
				"1 line",
				"%s lines",
			),
			script.LastModified.Format("02/01/2006 15:04"),
		)
	}
	return fmt.Sprintf(
		"  %d lines, last modified %s\n",
		script.LineCount,
		script.LastModified.Format("2006-01-02 15:04"),
	)
}

func heartbeatScriptApprovalText(script, hash string, revoke bool) string {
	if revoke {
		return humanLabel("Revoked approval for ") + script + "\n"
	}
	return fmt.Sprintf(humanLabel("Approved %s (%s)\n"), script, hash)
}

func confirmHeartbeatScriptApproval(cmd *cobra.Command, revoke bool) (bool, error) {
	if !supportBundleInputIsTerminal(cmd.InOrStdin()) {
		return false, cliErrorf("script approval requires --yes when stdin is not interactive")
	}
	prompt := "Approve this exact file to run on check-ins? [y/N] "
	if revoke {
		prompt = "Revoke approval for this script? [y/N] "
	}
	if _, err := fmt.Fprint(cmd.ErrOrStderr(), commandLabel(cmd, prompt)); err != nil {
		return false, err
	}
	line, err := readPromptAnswer(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
	if err != nil {
		return false, err
	}
	return heartbeatApprovalAnswer(cmd, line), nil
}

func heartbeatApprovalAnswer(cmd *cobra.Command, answer string) bool {
	answer = strings.TrimSpace(answer)
	return strings.EqualFold(answer, "y") || localizedCommand(cmd) && strings.EqualFold(answer, "s")
}

type heartbeatCLIError struct {
	cause  *source.Error
	label  string
	values []any
}

func heartbeatFailure(code, label string, values ...any) error {
	return &heartbeatCLIError{
		cause: source.Failure(code, fmt.Sprintf(label, values...)), label: label, values: values,
	}
}

func (e *heartbeatCLIError) Error() string { return e.cause.Error() }
func (e *heartbeatCLIError) Unwrap() error { return e.cause }

func renderHeartbeatExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	failure, ok := errors.AsType[*heartbeatCLIError](err)
	if !ok || err.Error() != failure.Error() {
		return "", false
	}
	detail := fmt.Sprintf(humanLabel(failure.label), failure.values...)
	return humanLabel(humanErrorPrefix) + source.Failure(string(failure.cause.Code), detail).Error(), true
}
