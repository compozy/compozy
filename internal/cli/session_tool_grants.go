package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

const toolGrantSourceColumn = "source"

type sessionToolGrantClient interface {
	ListSessionToolGrants(context.Context, string) (contract.SessionToolGrantListResponse, error)
	RevokeSessionToolGrant(context.Context, string, string) (store.SessionToolGrantRevocation, error)
}

func newSessionToolGrantCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "tool-grant", Short: "Manage a session's tool grants"}
	cmd.AddCommand(&cobra.Command{
		Use: sessionIDListUsage, Short: "List active and revoked tool grants", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := sessionToolGrantClientFromDeps(deps)
			if err != nil {
				return err
			}
			result, err := client.ListSessionToolGrants(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			row := func(grant store.SessionToolGrant) []string {
				revoked := ""
				if grant.RevokedAt != nil {
					revoked = grant.RevokedAt.Format(time.RFC3339)
				}
				return []string{grant.ID, grant.Publisher, grant.Pattern, grant.Source, revoked}
			}
			return writeCommandOutput(cmd, listBundle(result, result.Grants, "Session Tool Grants",
				[]string{"ID", "PUBLISHER", "PATTERN", "SOURCE", "REVOKED AT"}, "grants",
				[]string{"id", "publisher", "pattern", toolGrantSourceColumn, "revoked_at"}, row, row))
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use: "revoke <session-id> <grant-id>", Short: "Revoke a session tool grant", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return revokeSessionToolGrantCommand(cmd, deps, args[0], args[1])
		},
	})
	return cmd
}

func sessionToolGrantClientFromDeps(deps commandDeps) (sessionToolGrantClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	service, ok := client.(sessionToolGrantClient)
	if !ok {
		return nil, errors.New("cli: session tool grant client is unavailable")
	}
	return service, nil
}

func revokeSessionToolGrantCommand(cmd *cobra.Command, deps commandDeps, sessionID, id string) error {
	client, err := sessionToolGrantClientFromDeps(deps)
	if err != nil {
		return err
	}
	result, err := client.RevokeSessionToolGrant(cmd.Context(), sessionID, id)
	if err != nil {
		return err
	}
	message := func() string {
		subject := result.ID
		// Enrich human output with the immutable metadata on the revoked row.
		if list, err := client.ListSessionToolGrants(cmd.Context(), sessionID); err == nil {
			for _, grant := range list.Grants {
				if grant.ID == result.ID {
					subject = fmt.Sprintf("%s (%s from %s)", result.ID, grant.Pattern, grant.Publisher)
					break
				}
			}
		}
		return fmt.Sprintf("Revoked %s. It applies from the next tool resolution.", subject)
	}
	return writeCommandOutput(cmd, simpleAppTokenOutput(result, message, message))
}

func (c *daemonClient) ListSessionToolGrants(
	ctx context.Context, sessionID string,
) (contract.SessionToolGrantListResponse, error) {
	var result contract.SessionToolGrantListResponse
	path, err := c.sessionScopedPath(ctx, sessionID, "/tool-grants")
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &result)
	return result, err
}

func (c *daemonClient) RevokeSessionToolGrant(
	ctx context.Context, sessionID, id string,
) (store.SessionToolGrantRevocation, error) {
	var result store.SessionToolGrantRevocation
	id, err := requirePathValue("grant id", id)
	if err != nil {
		return result, err
	}
	path, err := c.sessionScopedPath(ctx, sessionID, "/tool-grants/"+url.PathEscape(id))
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, http.MethodDelete, path, nil, nil, &result)
	return result, err
}
