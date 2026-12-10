package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ mcpauth.GrantRejectionStore = (*VaultRepo)(nil)

// RejectMCPAuthGrant atomically deletes a grant and records its redacted rejection.
func (g *VaultRepo) RejectMCPAuthGrant(
	ctx context.Context, target mcpauth.Target, failure mcpauth.RefreshFailure,
) (*mcpauth.GrantRejection, error) {
	if err := g.checkReady(ctx, "reject MCP OAuth grant"); err != nil {
		return nil, err
	}
	target = target.Normalize()
	if err := target.Validate(); err != nil {
		return nil, err
	}
	var rejection *mcpauth.GrantRejection
	err := store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		rejection = nil
		deleted, err := g.deleteMCPAuthTokenTx(ctx, tx, target)
		if err != nil || !deleted {
			return err
		}
		rejection, err = insertMCPAuthGrantRejection(ctx, sqlcgen.New(tx), target, failure)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rejection, nil
}

func insertMCPAuthGrantRejection(
	ctx context.Context, q *sqlcgen.Queries, target mcpauth.Target, failure mcpauth.RefreshFailure,
) (*mcpauth.GrantRejection, error) {
	profileID, workspaceID, err := mcpAuthNoticeScope(ctx, q, target)
	if err != nil {
		return nil, err
	}
	notify := profileID != ""
	if notify && workspaceID != "" {
		muted, err := q.IsAttentionWorkspaceMuted(ctx, sqlcgen.IsAttentionWorkspaceMutedParams{
			ProfileID: profileID, WorkspaceID: workspaceID,
		})
		if err != nil {
			return nil, fmt.Errorf("store: read MCP OAuth notice workspace mute: %w", err)
		}
		notify = !muted
	}
	id, err := store.NewID("mcpgrant")
	if err != nil {
		return nil, err
	}
	if err := q.InsertMCPAuthGrantRejection(ctx, sqlcgen.InsertMCPAuthGrantRejectionParams{
		ID:                    id,
		Scope:                 string(target.Scope),
		ScopeID:               target.WorkspaceID,
		Owner:                 target.Owner,
		ServerName:            target.ServerName,
		ProfileID:             sql.NullString{String: profileID, Valid: profileID != ""},
		WorkspaceID:           workspaceID,
		Notify:                notify,
		DefinitionFingerprint: failure.DefinitionFingerprint(),
		FailureClass:          failure.Class,
		HttpStatus:            int64(failure.HTTPStatus),
		OauthError:            failure.OAuthError,
		Attempts:              int64(failure.Attempts),
		OccurredAt:            store.FormatTimestamp(failure.OccurredAt),
	}); err != nil {
		return nil, fmt.Errorf("store: record MCP OAuth grant rejection: %w", err)
	}
	return &mcpauth.GrantRejection{
		ID:          id,
		Target:      target,
		ProfileID:   profileID,
		WorkspaceID: workspaceID,
		Notify:      notify,
		Failure:     failure,
	}, nil
}

func mcpAuthNoticeScope(ctx context.Context, q *sqlcgen.Queries, target mcpauth.Target) (string, string, error) {
	var workspaceID, profileName string
	switch target.Scope {
	case mcpauth.ScopeUser:
		return store.DefaultProfileID, "", nil
	case mcpauth.ScopeWorkspace:
		return store.DefaultProfileID, target.WorkspaceID, nil
	case mcpauth.ScopeProfile:
		profileName = target.WorkspaceID
	case mcpauth.ScopeWorkspaceProfile:
		workspaceID, profileName, _ = strings.Cut(target.WorkspaceID, "@pf:")
	}
	id, err := q.GetMCPAuthNoticeProfile(ctx, profileName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", workspaceID, nil
	}
	if err != nil {
		return "", "", fmt.Errorf("store: resolve MCP OAuth notice profile: %w", err)
	}
	return id, workspaceID, nil
}

func (g *VaultRepo) GetMCPAuthGrantFailure(
	ctx context.Context,
	target mcpauth.Target,
) (*mcpauth.RefreshFailure, error) {
	if err := g.checkReady(ctx, "read MCP OAuth grant rejection"); err != nil {
		return nil, err
	}
	// RejectMCPAuthGrant stores the normalized target, so an implicit manual owner reads the same row.
	target = target.Normalize()
	row, err := g.readQueries.GetMCPAuthGrantRejection(ctx, sqlcgen.GetMCPAuthGrantRejectionParams{
		Scope: string(target.Scope), ScopeID: target.WorkspaceID, Owner: target.Owner, ServerName: target.ServerName,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read MCP OAuth grant rejection: %w", err)
	}
	rejection, err := decodeMCPAuthGrantRejection(row)
	if err != nil {
		return nil, err
	}
	return &rejection.Failure, nil
}

func (g *VaultRepo) ListMCPAuthGrantNotices(ctx context.Context) ([]mcpauth.GrantRejection, error) {
	if err := g.checkReady(ctx, "list MCP OAuth grant notices"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListMCPAuthGrantNotices(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list MCP OAuth grant notices: %w", err)
	}
	notices := make([]mcpauth.GrantRejection, 0, len(rows))
	for _, row := range rows {
		notice, err := decodeMCPAuthGrantRejection(row)
		if err != nil {
			return nil, err
		}
		notices = append(notices, notice)
	}
	return notices, nil
}

func decodeMCPAuthGrantRejection(row sqlcgen.McpAuthGrantRejection) (mcpauth.GrantRejection, error) {
	at, err := store.ParseTimestamp(row.OccurredAt)
	if err != nil {
		return mcpauth.GrantRejection{}, fmt.Errorf("store: decode MCP OAuth grant rejection timestamp: %w", err)
	}
	return mcpauth.GrantRejection{
		ID: row.ID, Target: mcpauth.Target{
			Scope: mcpauth.Scope(row.Scope), WorkspaceID: row.ScopeID, Owner: row.Owner, ServerName: row.ServerName,
		},
		ProfileID: row.ProfileID.String, WorkspaceID: row.WorkspaceID, Notify: row.Notify,
		Failure: mcpauth.BindRefreshFailure(mcpauth.RefreshFailure{
			Class: row.FailureClass, HTTPStatus: int(row.HttpStatus), OAuthError: row.OauthError,
			GrantRejected: true, Attempts: int(row.Attempts), OccurredAt: at,
		}, row.DefinitionFingerprint),
	}, nil
}

func deleteMCPAuthGrantRejection(ctx context.Context, q *sqlcgen.Queries, target mcpauth.Target) error {
	if err := q.DeleteMCPAuthGrantRejection(ctx, sqlcgen.DeleteMCPAuthGrantRejectionParams{
		Scope: string(target.Scope), ScopeID: target.WorkspaceID, Owner: target.Owner, ServerName: target.ServerName,
	}); err != nil {
		return fmt.Errorf("store: settle MCP OAuth grant rejection: %w", err)
	}
	return nil
}
