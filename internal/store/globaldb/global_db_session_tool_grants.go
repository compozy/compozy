package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.SessionToolGrantStore = (*SessionRepo)(nil)

func (g *SessionRepo) ListSessionToolGrants(
	ctx context.Context, sessionID string, activeOnly bool,
) ([]store.SessionToolGrant, error) {
	if err := g.checkReady(ctx, "list session tool grants"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionToolGrants(ctx, sqlcgen.ListSessionToolGrantsParams{
		SessionID: sessionID, ActiveOnly: activeOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("store: list session tool grants: %w", err)
	}
	result := make([]store.SessionToolGrant, 0, len(rows))
	for _, row := range rows {
		created, err := store.ParseTimestamp(row.CreatedAt)
		if err != nil {
			return nil, err
		}
		revoked, err := parseOptionalSessionInputTimestamp(row.RevokedAt)
		if err != nil {
			return nil, err
		}
		result = append(result, store.SessionToolGrant{
			ID: row.ID, Publisher: row.Publisher, Pattern: row.ToolPattern, Source: row.Source,
			CreatedAt: created, RevokedAt: revoked,
		})
	}
	return result, nil
}

func (g *SessionRepo) RevokeSessionToolGrant(
	ctx context.Context, sessionID, id string,
) (store.SessionToolGrantRevocation, error) {
	if err := g.checkReady(ctx, "revoke session tool grant"); err != nil {
		return store.SessionToolGrantRevocation{}, err
	}
	var result store.SessionToolGrantRevocation
	err := g.withImmediateTransaction(ctx, "revoke session tool grant", func(exec globalSQLExecutor) error {
		row, err := sqlcgen.New(exec).RevokeSessionToolGrant(ctx, sqlcgen.RevokeSessionToolGrantParams{
			SessionID: sessionID, ID: id, RevokedAt: nullableSessionTime(g.now()),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrSessionToolGrantNotFound
		}
		if err != nil {
			return fmt.Errorf("store: revoke session tool grant: %w", err)
		}
		revoked, err := store.ParseTimestamp(row.RevokedAt.String)
		if err != nil {
			return err
		}
		result = store.SessionToolGrantRevocation{
			ID: row.ID, Publisher: row.Publisher, Pattern: row.ToolPattern, RevokedAt: revoked,
		}
		return nil
	})
	return result, err
}

func writePromptToolGrants(
	ctx context.Context, queries *sqlcgen.Queries, sessionID, receiptID string, now time.Time,
	plan store.PromptToolGrantPlan,
) (*store.SessionToolGrantResult, error) {
	if plan.RestrictedCommand != "" {
		return &store.SessionToolGrantResult{Reason: "session_policy"}, nil
	}
	var result *store.SessionToolGrantResult
	for _, grant := range plan.Grants {
		id, inserted, err := insertSessionToolGrant(ctx, queries, sessionID, receiptID, now, grant)
		if err != nil {
			return nil, err
		}
		if inserted && result == nil {
			result = &store.SessionToolGrantResult{Applied: true, GrantID: id}
		}
	}
	return result, nil
}

func insertSessionToolGrant(
	ctx context.Context, queries *sqlcgen.Queries, sessionID, receiptID string, now time.Time,
	grant store.SessionToolGrant,
) (string, bool, error) {
	id, err := store.NewID("")
	if err != nil {
		return "", false, err
	}
	id = "tg_" + id
	affected, err := queries.InsertSessionToolGrant(ctx, sqlcgen.InsertSessionToolGrantParams{
		ID: id, SessionID: sessionID, Publisher: grant.Publisher, ToolPattern: grant.Pattern,
		Source: grant.Source, ReceiptID: receiptID, CreatedAt: store.FormatTimestamp(now),
	})
	if err != nil {
		return "", false, fmt.Errorf("store: insert session tool grant: %w", err)
	}
	return id, affected == 1, nil
}

func applyQueuedPromptToolGrants(
	ctx context.Context, exec globalSQLExecutor, admission *store.SessionPromptAdmission,
	req *store.SessionPromptAdmissionRequest, receipt *store.SessionPromptAdmissionResult,
) error {
	if !admission.HumanIngress || admission.AppIngress {
		return nil
	}
	result, err := writePromptToolGrants(
		ctx, sqlcgen.New(exec), admission.SessionID, admission.ID, req.Now, req.ToolGrantPlan,
	)
	receipt.ToolGrant = result
	return err
}

// registerSessionWithDelegatedGrant decides consent under the same write lock as revocation.
func (g *SessionRepo) registerSessionWithDelegatedGrant(
	ctx context.Context, exec globalSQLExecutor, row *store.SessionInfo,
) error {
	grant := row.ChildToolGrant
	if row.Annotation == nil || row.Lineage == nil || row.Lineage.Kind != store.LineageKindProvenance ||
		row.Annotation.Namespace != grant.Grant.Publisher {
		return errors.New("store: invalid session tool grant delegation")
	}
	queries := sqlcgen.New(exec)
	allowed, err := queries.HasActiveSessionToolGrant(ctx, sqlcgen.HasActiveSessionToolGrantParams{
		SessionID: row.Lineage.ParentSessionID, Publisher: grant.Grant.Publisher,
		ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID,
	})
	if err != nil {
		return fmt.Errorf("store: check parent session tool grant: %w", err)
	}
	grant.Applied = false
	if allowed {
		row.AnnotationIntent = grant.AppliedAnnotationIntent
	}
	if err := g.registerSession(ctx, exec, row); err != nil || !allowed {
		return err
	}
	_, grant.Applied, err = insertSessionToolGrant(ctx, queries, row.ID, grant.ReceiptID, row.CreatedAt, grant.Grant)
	return err
}
