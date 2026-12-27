package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	credentialSourcePath = credentialAPIPath + "source"
	credentialItemsPath  = credentialAPIPath + "items"
	sourceWait           = 20 * time.Second
)

func newCredentialSourceCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: cliSourceKey, Short: "Manage the 1Password connection"}
	var check, stdin, reset bool
	connect := &cobra.Command{
		Use: "connect", Short: "Connect or replace a 1Password service account", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !stdin {
				return cliErrorf("--token-stdin is required")
			}
			return changeCredentialSource(cmd, deps, true, reset)
		},
	}
	connect.Flags().BoolVar(&stdin, "token-stdin", false, "Read the service account token from standard input")
	connect.Flags().BoolVar(&reset, "reset-approvers", false,
		"Remove all approval devices and connections on this computer and end all access")
	disconnect := &cobra.Command{
		Use: "disconnect", Short: "Remove the 1Password connection and end access", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return changeCredentialSource(cmd, deps, false, false) },
	}
	status := &cobra.Command{
		Use: credentialStatusKey, Short: "Show vaults and the last connection check", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, ctx, err := credentialConnection(cmd, deps, true)
			if err != nil {
				return err
			}
			if check {
				var out contract.CheckCredentialSourceResponse
				err = client.doJSONWithWait(
					ctx,
					sourceWait,
					http.MethodPost,
					credentialSourcePath+"/check",
					nil,
					struct{}{},
					&out,
				)
				if err != nil {
					return err
				}
				return credentialOutput(cmd, out, sourceLines(&out.Source))
			}
			out, err := readCredentialSource(ctx, client)
			if err != nil {
				return err
			}
			return credentialOutput(cmd, out, sourceLines(out.Source))
		},
	}
	status.Flags().BoolVar(&check, "check", false, "Check the connection with 1Password now")
	for _, command := range []*cobra.Command{connect, disconnect, status} {
		configureSingleProfileCommand(command, deps)
		root.AddCommand(command)
	}
	return root
}

func readCredentialSource(ctx context.Context, client credentialClient) (contract.CredentialSourceResponse, error) {
	var out contract.CredentialSourceResponse
	err := client.doJSON(ctx, http.MethodGet, credentialSourcePath, nil, nil, &out)
	return out, err
}

func sourceRevision(s *contract.CredentialSource) string {
	if s == nil {
		return ""
	}
	return s.Revision
}

func changeCredentialSource(cmd *cobra.Command, deps commandDeps, connect, reset bool) error {
	client, ctx, err := credentialConnection(cmd, deps, true)
	if err != nil {
		return err
	}
	before, err := readCredentialSource(ctx, client)
	if err != nil {
		return err
	}
	var out contract.PutCredentialSourceResponse
	if connect {
		raw, readErr := readOptionalCommandInput(ctx, cmd.InOrStdin(), nil)
		if readErr != nil || strings.TrimSpace(raw) == "" {
			return cliErrorf("Supply the service account token on standard input.")
		}
		req := contract.PutCredentialSourceRequest{Token: strings.TrimRight(raw, "\r\n"), ResetApprovers: reset}
		err = client.doJSONWithWait(ctx, sourceWait, http.MethodPut, credentialSourcePath, nil, req, &out)
	} else {
		err = client.doJSON(ctx, http.MethodDelete, credentialSourcePath, nil, nil, nil)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// Only observe the saved revision. The client must never replay the token.
		after, readErr := readCredentialSource(ctx, client)
		if readErr == nil && sourceRevision(before.Source) != sourceRevision(after.Source) {
			return credentialOutput(cmd, after, sourceLines(after.Source))
		}
	}
	if err != nil {
		return err
	}
	if !connect {
		return credentialOutput(cmd, struct{}{}, []string{humanLabel("Disconnected from 1Password.")})
	}
	lines := sourceLines(&out.Source)
	if slices.Contains(out.Warnings, "write_permission") {
		lines = append(lines, humanLabel("This account can write to a vault. Use a read-only account."))
	}
	return credentialOutput(cmd, out, lines)
}

func sourceLines(s *contract.CredentialSource) []string {
	if s == nil {
		return []string{humanLabel("1Password is not connected.")}
	}
	lines := []string{humanLabel("Connected to 1Password.")}
	for _, v := range s.Vaults {
		lines = append(lines, fmt.Sprintf(humanLabel("Vault %s (%d items)"), v.Name, v.Items))
	}
	lines = append(lines, fmt.Sprintf(humanLabel("Last check: %s"), s.CheckedAt.Local().Format(time.RFC3339)))
	if s.LastErrorCode != "" {
		lines = append(lines, fmt.Sprintf(humanLabel("Last error: %s"), s.LastErrorCode))
	}
	return lines
}

func newCredentialListCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list [op://vault/item]",
		Short: "List 1Password items or the fields of one item",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, ctx, err := credentialConnection(cmd, deps, false)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				var out contract.CredentialItemsResponse
				if err := client.doJSONWithWait(
					ctx,
					sourceWait,
					http.MethodGet,
					credentialItemsPath,
					nil,
					nil,
					&out,
				); err != nil {
					return err
				}
				lines := []string{humanLabel("VAULT  ITEM  REFERENCE")}
				for _, item := range out.Items {
					lines = append(lines, fmt.Sprintf("%s  %s  %s", item.Vault, item.Item, item.Ref))
				}
				return credentialOutput(cmd, out, lines)
			}
			query := url.Values{vaultRefKey: {args[0]}}
			var out contract.CredentialFieldsResponse
			if err := client.doJSONWithWait(
				ctx,
				sourceWait,
				http.MethodGet,
				credentialItemsPath+"/fields",
				query,
				nil,
				&out,
			); err != nil {
				return err
			}
			lines := []string{humanLabel("FIELD  KIND  REFERENCE")}
			for _, f := range out.Fields {
				kind := humanLabel(f.Kind)
				if f.Kind == "one_time_code" {
					kind = humanLabel("one-time code")
				}
				lines = append(lines, fmt.Sprintf("%s  %s  %s", f.Label, kind, f.Ref))
			}
			return credentialOutput(cmd, out, lines)
		},
	}
	configureSingleProfileCommand(cmd, deps)
	return cmd
}
