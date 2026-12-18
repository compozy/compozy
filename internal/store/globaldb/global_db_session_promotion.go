package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.SessionSidePromotionStore = (*SessionRepo)(nil)

func (g *GlobalDB) SessionSidePromotions(ctx context.Context, target string) ([]store.SidePromotionRecord, error) {
	if !g.hasSideStore() {
		return nil, nil
	}
	return g.SessionRepo.SessionSidePromotions(ctx, target)
}

func (g *GlobalDB) PromoteSessionSideTx(
	ctx context.Context, expected store.OwnedSideChain, generation int64,
) (store.SidePromotionRecord, error) {
	if !g.hasSideStore() {
		return store.SidePromotionRecord{}, store.ErrSessionSideUnavailable
	}
	return g.SessionRepo.PromoteSessionSideTx(ctx, expected, generation)
}

func (g *SessionRepo) PromoteSessionSideTx(
	ctx context.Context,
	expected store.OwnedSideChain,
	generation int64,
) (store.SidePromotionRecord, error) {
	var result store.SidePromotionRecord
	if err := g.checkReady(ctx, "promote side chat"); err != nil {
		return result, err
	}
	err := g.withImmediateTransaction(ctx, "promote side chat", func(exec globalSQLExecutor) error {
		owner, err := sessionInWorkspace(ctx, exec, expected.WorkspaceID, expected.OwnerID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && owner.ProfileID != expected.ProfileID {
			return store.ErrSessionNotFound
		}
		if err != nil {
			return err
		}
		if owner.Lineage == nil || owner.Lineage.Kind != store.LineageKindSide {
			return store.ErrSessionNotSide
		}
		if owner.ArchivedAt != nil {
			return store.ErrSessionArchived
		}
		q := sqlcgen.New(exec)
		if err := guardSessionReplacement(ctx, q, owner.ID, false); err != nil {
			return err
		}
		chain, err := readOwnedSideChain(ctx, exec, expected.WorkspaceID, expected.OwnerID)
		if err != nil {
			return err
		}
		if !chain.Equal(expected) {
			return store.ErrSessionSideFamilyChanged
		}
		promotion := store.SessionSidePromotion{
			FormerParentSessionID: chain.ParentID,
			PromotedAt:            g.now().UTC(),
			GenerationAtPromotion: generation,
		}
		if err := rewritePromotedFamily(ctx, exec, chain, promotion); err != nil {
			return err
		}
		result, err = readPromotedMembers(ctx, exec, chain, promotion)
		return err
	})
	if err != nil {
		return store.SidePromotionRecord{}, err
	}
	return result, nil
}

func rewritePromotedFamily(
	ctx context.Context,
	exec globalSQLExecutor,
	chain store.OwnedSideChain,
	promotion store.SessionSidePromotion,
) error {
	q := sqlcgen.New(exec)
	at := store.FormatTimestamp(promotion.PromotedAt)
	// The chain lists each parent before its children. Carry its delta down its own subtree.
	deltas := make(map[string]int)
	params := make([]sqlcgen.UpdateSessionLineageHierarchyParams, 0, 1+len(chain.Predecessors)+len(chain.Subagents))
	for _, id := range slices.Concat([]string{chain.OwnerID}, chain.Predecessors, chain.Subagents) {
		row, err := sessionInWorkspace(ctx, exec, chain.WorkspaceID, id)
		if err != nil {
			return err
		}
		line := store.NormalizeSessionLineage(id, row.Lineage)
		prior := line.SpawnDepth
		switch {
		case id == chain.OwnerID:
			line.Kind = store.LineageKindRoot
			line.ParentSessionID, line.OriginAgentName, line.OriginMessageID = "", "", ""
			line.AutoStopOnParent = false
			line.SpawnDepth = 0
		case line.Kind == store.LineageKindSide:
			line.ParentSessionID = chain.OwnerID
			line.SpawnDepth = 1
		default:
			delta, ok := deltas[line.ParentSessionID]
			if !ok {
				return store.ErrSessionSideFamilyChanged
			}
			line.SpawnDepth += delta
		}
		line.RootSessionID = chain.OwnerID
		deltas[id] = line.SpawnDepth - prior
		if err := store.ValidateSessionLineage(id, line); err != nil {
			return fmt.Errorf("promote member %s: %w", id, err)
		}
		params = append(params, sqlcgen.UpdateSessionLineageHierarchyParams{
			ID:          id,
			WorkspaceID: chain.WorkspaceID,
			UpdatedAt:   at,
			LineageKind: string(line.Kind),
			ParentSessionID: nullableSessionString(
				line.ParentSessionID,
			),
			RootSessionID:    nullableSessionString(line.RootSessionID),
			AutoStopOnParent: line.AutoStopOnParent,
			SpawnDepth:       int64(line.SpawnDepth),
		})
	}
	before, err := labelLineageRoots(ctx, exec, chain.WorkspaceID, params)
	if err != nil {
		return err
	}
	for _, p := range params {
		n, err := q.UpdateSessionLineageHierarchy(ctx, p)
		if err != nil {
			return err
		}
		if n != 1 {
			return store.ErrSessionNotFound
		}
	}
	if err := q.ClearPromotedSessionOrigin(ctx, chain.OwnerID); err != nil {
		return err
	}
	n, err := q.RecordSessionSidePromotion(ctx, sqlcgen.RecordSessionSidePromotionParams{
		ChildSessionID:       chain.OwnerID,
		PromotedAt:           nullableSessionString(at),
		PromotedFromParentID: nullableSessionString(chain.ParentID),
		PromotedGeneration:   sql.NullInt64{Int64: promotion.GenerationAtPromotion, Valid: true},
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("store: expected one side receipt for %q, found %d", chain.OwnerID, n)
	}
	return reconcileLabelLineage(ctx, exec, chain.WorkspaceID, params, before)
}

func readPromotedMembers(
	ctx context.Context,
	exec globalSQLExecutor,
	chain store.OwnedSideChain,
	promotion store.SessionSidePromotion,
) (store.SidePromotionRecord, error) {
	result := store.SidePromotionRecord{Promotion: promotion}
	for _, id := range slices.Concat([]string{chain.OwnerID}, chain.Predecessors, chain.Subagents) {
		row, err := sessionInWorkspace(ctx, exec, chain.WorkspaceID, id)
		if err != nil {
			return store.SidePromotionRecord{}, err
		}
		if row.ProfileID != chain.ProfileID {
			return store.SidePromotionRecord{}, store.ErrSessionNotFound
		}
		result.Members = append(result.Members, row)
	}
	return result, nil
}

func (g *SessionRepo) SessionSidePromotions(ctx context.Context, target string) ([]store.SidePromotionRecord, error) {
	if err := g.checkReady(ctx, "read side promotions"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionSidePromotions(ctx, target)
	if err != nil {
		return nil, err
	}
	result := make([]store.SidePromotionRecord, 0, len(rows))
	for _, row := range rows {
		at, err := store.ParseTimestamp(row.PromotedAt.String)
		if err != nil {
			return nil, err
		}
		chain, err := readSideFamily(ctx, g.readDB, row.WorkspaceID, row.ChildSessionID, true)
		if err != nil {
			return nil, err
		}
		record, err := readPromotedMembers(ctx, g.readDB, chain, store.SessionSidePromotion{
			FormerParentSessionID: row.PromotedFromParentID.String,
			PromotedAt:            at,
			GenerationAtPromotion: row.PromotedGeneration.Int64,
		})
		if err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, nil
}
