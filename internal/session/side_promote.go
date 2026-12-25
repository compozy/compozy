package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type PromoteSideResult struct {
	Session               *Info
	FormerParentSessionID string
}

func (m *Manager) PromoteSide(ctx context.Context, workspace, profile, id string) (PromoteSideResult, error) {
	var result PromoteSideResult
	if ctx == nil || m == nil {
		return result, fmt.Errorf("%w: manager and context are required", ErrValidation)
	}
	repo, ok := m.sessionCatalog.(store.SessionSidePromotionStore)
	if !ok {
		return result, ErrSideUnavailable
	}
	id, err := normalizeStoredSessionID(id)
	if err != nil {
		return result, err
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return result, err
	}
	defer releaseMove()
	locked, release, chain, err := m.lockSideTarget(ctx, workspace, profile, "", id)
	if errors.Is(err, ErrNotSide) {
		return m.retrySidePromotion(ctx, repo, workspace, profile, id)
	}
	if err != nil {
		return result, err
	}
	defer release()
	ctx = locked
	if err := m.requireReparentActor(ctx, id, chain.ParentID); err != nil {
		return result, err
	}
	record, err := m.commitSidePromotion(ctx, repo, chain)
	if err != nil {
		return result, err
	}
	if err := m.appendSidePromotion(ctx, &record); err != nil {
		return result, err
	}
	m.finishSidePromotion(&record)
	info, err := m.StoredStatus(ctx, id)
	if err != nil {
		return result, err
	}
	return PromoteSideResult{Session: info, FormerParentSessionID: chain.ParentID}, nil
}

func (m *Manager) commitSidePromotion(
	ctx context.Context,
	repo store.SessionSidePromotionStore,
	chain store.OwnedSideChain,
) (store.SidePromotionRecord, error) {
	var result store.SidePromotionRecord
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return result, err
	}
	defer m.lifecycleMu.Unlock()
	changes, err := m.promotionNodes(ctx, chain.WorkspaceID, chain.ProfileID, chain.MemberIDs())
	if err != nil {
		return result, err
	}
	unlock := lockReparentActiveSessions(changes)
	defer unlock()
	owner := changes[0].node
	generation := owner.meta.RuntimeGeneration
	if owner.active != nil {
		generation = owner.active.Meta().RuntimeGeneration
	}
	record, err := repo.PromoteSessionSideTx(ctx, chain, generation)
	if errors.Is(err, store.ErrSessionArchived) {
		return result, ErrSessionArchived
	}
	if errors.Is(err, store.ErrSessionNotFound) {
		return result, ErrSessionNotFound
	}
	if err != nil {
		return result, err
	}
	for i := range record.Members {
		m.pendingSidePromotions.Store(record.Members[i].ID, chain.OwnerID)
	}
	err = m.applySidePromotion(changes, &record)
	return record, err
}

func (m *Manager) promotionNodes(
	ctx context.Context,
	workspace, profile string,
	ids []string,
) ([]reparentChange, error) {
	changes := make([]reparentChange, len(ids))
	for i, id := range ids {
		node, err := m.loadReparentNode(ctx, id, workspace)
		if err != nil {
			return nil, err
		}
		if node.profileID != profile {
			return nil, ErrSessionNotFound
		}
		changes[i].node = &node
	}
	return changes, nil
}

// The catalog has committed. Repair every member even when one metadata write fails.
func (m *Manager) applySidePromotion(changes []reparentChange, record *store.SidePromotionRecord) error {
	var failures error
	for i := range changes {
		node := changes[i].node
		row := &record.Members[i]
		if node.id != row.ID {
			return ErrSideFamilyChanged
		}
		line := store.NormalizeSessionLineage(row.ID, row.Lineage)
		var promotion *store.SessionSidePromotion
		if i == 0 {
			promotion = record.Promotion.Clone()
		}
		if err := syncPromotedMember(node, line, promotion, m.homePaths.SessionsDir); err != nil {
			failures = errors.Join(failures, fmt.Errorf("persist promoted member %s: %w", node.id, err))
		}
	}
	return failures
}

func syncPromotedMember(
	node *reparentNode,
	line *store.SessionLineage,
	p *store.SessionSidePromotion,
	dir string,
) error {
	meta := node.meta
	if node.active != nil {
		node.active.mu.Lock()
		defer node.active.mu.Unlock()
		meta = node.active.metaLocked()
	}
	if p != nil && meta.SidePromotion != nil {
		p.NoticeDeliveredGeneration = meta.SidePromotion.NoticeDeliveredGeneration
	}
	previous := store.NormalizeSessionLineage(meta.ID, meta.Lineage)
	changed := previous.Kind != line.Kind || previous.ParentSessionID != line.ParentSessionID ||
		previous.RootSessionID != line.RootSessionID || previous.SpawnDepth != line.SpawnDepth ||
		previous.OriginAgentName != line.OriginAgentName || previous.OriginMessageID != line.OriginMessageID ||
		previous.AutoStopOnParent != line.AutoStopOnParent
	if p != nil {
		changed = changed || meta.SidePromotion == nil || !meta.SidePromotion.PromotedAt.Equal(p.PromotedAt) ||
			meta.SidePromotion.FormerParentSessionID != p.FormerParentSessionID ||
			meta.SidePromotion.GenerationAtPromotion != p.GenerationAtPromotion
		meta.SidePromotion = p
	}
	if !changed && node.active == nil {
		return nil
	}
	// Preserve runtime-specific lineage fields that the catalog does not project.
	previous.Kind, previous.ParentSessionID, previous.RootSessionID = line.Kind, line.ParentSessionID, line.RootSessionID
	previous.SpawnDepth, previous.AutoStopOnParent = line.SpawnDepth, line.AutoStopOnParent
	previous.OriginAgentName, previous.OriginMessageID = line.OriginAgentName, line.OriginMessageID
	meta.Lineage = previous
	if node.active != nil {
		node.active.Lineage = store.CloneSessionLineage(previous)
		node.active.sidePromotion = meta.SidePromotion.Clone()
	}
	return store.WriteSessionMeta(store.SessionMetaFile(filepath.Join(dir, node.id)), &meta)
}

func (m *Manager) appendSidePromotion(ctx context.Context, record *store.SidePromotionRecord) error {
	owner := &record.Members[0]
	eventID := "side-promoted:" + owner.ID
	existing, err := m.Events(ctx, owner.ID, store.EventQuery{ID: eventID, Limit: 1})
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		if existing[0].Type != "session.side.promoted" {
			return fmt.Errorf("session: unexpected event for promotion %q", eventID)
		}
		return nil
	}
	content, err := json.Marshal(record.Promotion)
	if err != nil {
		return err
	}
	_, _, err = m.appendDurableSessionEvent(ctx, owner.ID, store.SessionEvent{
		ID: eventID, TurnID: eventID, SessionID: owner.ID, AgentName: owner.AgentName,
		Type: "session.side.promoted", Timestamp: record.Promotion.PromotedAt, Content: string(content),
	})
	return err
}

func (m *Manager) finishSidePromotion(record *store.SidePromotionRecord) {
	owner := &record.Members[0]
	m.publishSessionCatalogEvent(CatalogEvent{
		Name:          CatalogEventNameSide,
		Kind:          CatalogEventUpserted,
		WorkspaceID:   owner.WorkspaceID,
		ProfileID:     owner.ProfileID,
		SessionID:     record.Promotion.FormerParentSessionID,
		SideSessionID: owner.ID,
	})
	visible := map[string]bool{owner.ID: true}
	for i := range record.Members {
		row := &record.Members[i]
		m.pendingSidePromotions.Delete(row.ID)
		if i != 0 && (row.Lineage == nil || isSideLineage(row.Lineage) || !visible[row.Lineage.ParentSessionID]) {
			continue
		}
		visible[row.ID] = true
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, sessionInfoFromCatalog(row)))
	}
}

func (m *Manager) retrySidePromotion(
	ctx context.Context, repo store.SessionSidePromotionStore, workspace, profile, id string,
) (PromoteSideResult, error) {
	var result PromoteSideResult
	records, err := repo.SessionSidePromotions(ctx, id)
	if err != nil {
		return result, err
	}
	if len(records) != 1 || len(records[0].Members) == 0 || records[0].Members[0].ID != id {
		return result, ErrNotSide
	}
	record := &records[0]
	owner := &record.Members[0]
	if owner.WorkspaceID != workspace || owner.ProfileID != profile {
		return result, ErrSessionNotFound
	}
	parent := record.Promotion.FormerParentSessionID
	ctx, release, err := m.lockConversationOperations(ctx, []string{id, parent})
	if err != nil {
		return result, err
	}
	defer release()
	if err := m.refuseReplacedSession(ctx, id, false); err != nil {
		return result, err
	}
	if err := m.refuseOpenProfileMove(ctx, id); err != nil {
		return result, err
	}
	if err := m.requireReparentActor(ctx, id, parent); err != nil {
		return result, err
	}
	if err := m.recoverSidePromotion(ctx, repo, record, true); err != nil {
		return result, err
	}
	info, err := m.StoredStatus(ctx, id)
	if err != nil {
		return result, err
	}
	return PromoteSideResult{Session: info, FormerParentSessionID: parent}, nil
}

func (m *Manager) reconcilePromotedSide(ctx context.Context, id string) error {
	repo, ok := m.sessionCatalog.(store.SessionSidePromotionStore)
	if !ok {
		return nil
	}
	records, err := repo.SessionSidePromotions(ctx, id)
	if err != nil {
		return err
	}
	for i := range records {
		record := &records[i]
		if err := m.recoverSidePromotion(ctx, repo, record, id != ""); err != nil {
			if id != "" || ctx.Err() != nil {
				return err
			}
			owner := record.Members[0].ID
			for j := range record.Members {
				m.pendingSidePromotions.Store(record.Members[j].ID, owner)
			}
			m.logger.WarnContext(ctx, "session: deferred side promotion recovery", "session_id", owner, "error", err)
		}
	}
	return ctx.Err()
}

func (m *Manager) recoverSidePromotion(ctx context.Context, repo store.SessionSidePromotionStore,
	record *store.SidePromotionRecord, publish bool,
) error {
	if err := m.repairPromotionMetadata(ctx, repo, record); err != nil {
		return err
	}
	if err := m.appendSidePromotion(ctx, record); err != nil {
		return err
	}
	if publish {
		m.finishSidePromotion(record)
	}
	return nil
}

func (m *Manager) repairPromotionMetadata(
	ctx context.Context,
	repo store.SessionSidePromotionStore,
	record *store.SidePromotionRecord,
) error {
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return err
	}
	defer m.lifecycleMu.Unlock()
	// Adoption can change the lineage after discovery. Only apply the current catalog snapshot.
	expected := &record.Members[0]
	current, err := repo.SessionSidePromotions(ctx, expected.ID)
	if err != nil {
		return err
	}
	if len(current) != 1 || len(current[0].Members) == 0 || current[0].Members[0].ID != expected.ID ||
		current[0].Members[0].WorkspaceID != expected.WorkspaceID || current[0].Members[0].ProfileID != expected.ProfileID ||
		current[0].Promotion.FormerParentSessionID != record.Promotion.FormerParentSessionID {
		return ErrSessionNotFound
	}
	*record = current[0]
	ids := make([]string, len(record.Members))
	for i := range record.Members {
		ids[i] = record.Members[i].ID
	}
	owner := &record.Members[0]
	changes, err := m.promotionNodes(ctx, owner.WorkspaceID, owner.ProfileID, ids)
	if err != nil {
		return err
	}
	unlock := lockReparentActiveSessions(changes)
	defer unlock()
	return m.applySidePromotion(changes, record)
}

func (m *Manager) repairPendingPromotion(ctx context.Context, id string) error {
	value, ok := m.pendingSidePromotions.Load(strings.TrimSpace(id))
	if !ok {
		return nil
	}
	owner, ok := value.(string)
	if !ok || owner == "" {
		return fmt.Errorf("session: invalid pending promotion owner for %q", id)
	}
	locked, release, err := m.lockConversationOperations(ctx, []string{owner})
	if err != nil {
		return err
	}
	defer release()
	if _, pending := m.pendingSidePromotions.Load(owner); !pending {
		return nil
	}
	return m.reconcilePromotedSide(locked, owner)
}

const promotionNotice = `<compozy_side_promoted>
This conversation is now an independent session. The previous side chat instructions no longer apply.
</compozy_side_promoted>`

func promotedPrompt(meta *store.SessionMeta, delivery PromptDelivery, message string) (string, int64) {
	p := meta.SidePromotion
	if delivery != PromptDeliveryNormal || p == nil || meta.RuntimeGeneration == 0 ||
		meta.RuntimeGeneration != p.GenerationAtPromotion || p.NoticeDeliveredGeneration != 0 {
		return message, 0
	}
	return promotionNotice + "\n\n" + message, meta.RuntimeGeneration
}

func (m *Manager) consumePromotionNotice(s *Session, generation int64) {
	if generation == 0 {
		return
	}
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	s.mu.Lock()
	if s.sidePromotion == nil || s.RuntimeGeneration != generation ||
		s.sidePromotion.GenerationAtPromotion != generation {
		s.mu.Unlock()
		return
	}
	s.sidePromotion.NoticeDeliveredGeneration = generation
	s.mu.Unlock()
	if err := m.writeMeta(s); err != nil {
		m.logger.Error("session: persist promotion notice", "session_id", s.ID, "error", err)
	}
}
