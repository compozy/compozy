package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// reparentNode is one session whose lineage a reparent reads or rewrites. Active
// sessions are rewritten in memory and on disk; inactive ones through metadata.
type reparentNode struct {
	id          string
	workspaceID string
	profileID   string
	sessionType Type
	lineage     store.SessionLineage
	active      *Session
	meta        store.SessionMeta
}

type reparentChange struct {
	node    *reparentNode
	lineage store.SessionLineage
	// sessionType replaces the stored type when set; only a take-over sets it.
	sessionType Type
}

// reparentTarget is the source session's new lineage and, for a take-over, its new type.
type reparentTarget struct {
	lineage     store.SessionLineage
	sessionType Type
}

// loadReparentNode resolves one session inside workspaceID. The caller holds
// m.lifecycleMu, so an inactive session cannot activate underneath it.
func (m *Manager) loadReparentNode(ctx context.Context, id string, workspaceID string) (reparentNode, error) {
	if active, ok := m.Get(id); ok {
		active.mu.RLock()
		node := reparentNode{
			id:          active.ID,
			workspaceID: strings.TrimSpace(active.WorkspaceID),
			profileID:   strings.TrimSpace(active.ProfileID),
			sessionType: normalizeSessionType(active.Type),
			lineage:     *store.NormalizeSessionLineage(active.ID, active.Lineage),
			active:      active,
		}
		active.mu.RUnlock()
		if node.workspaceID != workspaceID {
			return reparentNode{}, fmt.Errorf("%w: %s", ErrSessionNotFound, id)
		}
		return node, nil
	}
	if m.isPending(id) {
		return reparentNode{}, fmt.Errorf("%w: %s is starting", ErrSessionNotActive, id)
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return reparentNode{}, err
	}
	if strings.TrimSpace(meta.WorkspaceID) != workspaceID {
		return reparentNode{}, fmt.Errorf("%w: %s", ErrSessionNotFound, id)
	}
	return reparentNode{
		id:          meta.ID,
		workspaceID: strings.TrimSpace(meta.WorkspaceID),
		profileID:   strings.TrimSpace(meta.ProfileID),
		sessionType: normalizeSessionType(Type(meta.SessionType)),
		lineage:     *store.NormalizeSessionLineage(meta.ID, meta.Lineage),
		meta:        meta,
	}, nil
}

// collectReparentSubtree returns every session below root, following the raw
// lineage parent pointers (spawn, provenance, continue, fork, and recovery).
func (m *Manager) collectReparentSubtree(ctx context.Context, root *reparentNode) ([]reparentNode, error) {
	nodes := make([]reparentNode, 0)
	visited := map[string]struct{}{root.id: {}}
	queue := []string{root.id}
	for len(queue) > 0 {
		parentID := queue[0]
		queue = queue[1:]
		rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
			ReadScope:       store.ReadScope{AllProfiles: true},
			ParentSessionID: parentID,
		})
		if err != nil {
			return nil, fmt.Errorf("session: list children of %q: %w", parentID, err)
		}
		for i := range rows {
			id := strings.TrimSpace(rows[i].ID)
			if _, seen := visited[id]; seen {
				continue
			}
			if strings.TrimSpace(rows[i].WorkspaceID) != root.workspaceID {
				return nil, reparentRefusal(ReparentRefusalCrossWorkspace, root.id,
					"sessions with descendants in another workspace cannot be reparented")
			}
			visited[id] = struct{}{}
			queue = append(queue, id)
			node, err := m.loadReparentNode(ctx, id, root.workspaceID)
			if errors.Is(err, ErrSessionNotFound) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("session: load descendant %q: %w", id, err)
			}
			nodes = append(nodes, node)
		}
	}
	return nodes, nil
}

// Promotion makes each hidden predecessor a direct child of its successor.
// Only that owner can move the predecessor as part of its subtree.
func (m *Manager) guardReparentDescendants(ctx context.Context, source *reparentNode, nodes []reparentNode) error {
	repo, canReadChain := m.sessionCatalog.(store.OwnedSideChainStore)
	owners := make(map[string]string)
	for i := range nodes {
		node := &nodes[i]
		err := m.refuseReplacedSession(ctx, node.id, false)
		if err == nil {
			continue
		}
		replaced, ok := errors.AsType[*store.SessionReplacedError](err)
		parent := node.lineage.ParentSessionID
		if !ok || !canReadChain || !isSideLineage(&node.lineage) || parent != replaced.SuccessorID ||
			node.profileID != source.profileID {
			return err
		}
		if owners[node.id] == parent {
			continue
		}
		chain, lookupErr := repo.OwnedSideChain(ctx, source.workspaceID, parent)
		if lookupErr != nil {
			return lookupErr
		}
		if chain.ParentID != "" || chain.ProfileID != node.profileID {
			return err
		}
		for _, id := range chain.Predecessors {
			owners[id] = chain.OwnerID
		}
		if owners[node.id] != parent {
			return err
		}
	}
	return nil
}

// applyReparent writes the source's new lineage and re-roots its subtree: every
// descendant takes the source's new root and shifts its depth by the same delta.
// Metadata is written first and rolled back when the catalog transaction fails.
func (m *Manager) applyReparent(
	ctx context.Context,
	source *reparentNode,
	target reparentTarget,
) (*Info, error) {
	lineageStore, err := m.sessionLineageStore()
	if err != nil {
		return nil, err
	}
	descendants, err := m.collectReparentSubtree(ctx, source)
	if err != nil {
		return nil, err
	}
	if err := m.guardReparentDescendants(ctx, source, descendants); err != nil {
		return nil, err
	}
	changes, err := planReparentChanges(source, target, descendants)
	if err != nil {
		return nil, err
	}

	unlock := lockReparentActiveSessions(changes)
	defer unlock()

	now := m.now()
	rollbacks := make([]func() error, 0, len(changes))
	rollback := func(cause error) error {
		for _, undo := range slices.Backward(rollbacks) {
			if rollbackErr := undo(); rollbackErr != nil {
				cause = errors.Join(cause, fmt.Errorf("session: roll back reparent: %w", rollbackErr))
			}
		}
		return cause
	}
	updates := make([]store.SessionLineageUpdate, 0, len(changes))
	for i := range changes {
		undo, err := m.writeReparentLineage(&changes[i], now)
		if err != nil {
			return nil, rollback(err)
		}
		rollbacks = append(rollbacks, undo)
		updates = append(updates, store.SessionLineageUpdate{
			SessionID: changes[i].node.id,
			Lineage:   changes[i].lineage,
			UpdatedAt: now,
		})
	}
	if target.sessionType != "" {
		// Publishing a user row before the lineage commit would allow a label
		// edit on a temporary root even if the take-over later rolls back.
		info := sessionInfoFromMeta(&source.meta)
		if err := m.recoverCatalogWorktree(ctx, &source.meta, info); err != nil {
			return nil, rollback(err)
		}
		projection := &store.SessionTakeOver{Row: sessionCatalogInfoFromRuntime(info)}
		if identity := creationIdentityFromMeta(&source.meta); identity != nil && m.creationStore != nil {
			if err := m.persistCreationProfile(ctx, &source.meta, *identity); err != nil {
				return nil, rollback(err)
			}
			projection.Identity = identity
		}
		updates[0].TakeOver = projection
	}
	if err := lineageStore.UpdateSessionLineages(ctx, source.workspaceID, updates); err != nil {
		return nil, rollback(fmt.Errorf("session: persist reparent lineage: %w", err))
	}

	var result *Info
	for i := range changes {
		info := reparentNodeInfo(changes[i].node)
		if i == 0 {
			result = m.reparentResultInfo(ctx, changes[i].node, info)
		}
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, info))
	}
	return result, nil
}

func planReparentChanges(
	source *reparentNode,
	target reparentTarget,
	descendants []reparentNode,
) ([]reparentChange, error) {
	lineage := target.lineage
	delta := lineage.SpawnDepth - source.lineage.SpawnDepth
	changes := make([]reparentChange, 0, len(descendants)+1)
	changes = append(changes, reparentChange{node: source, lineage: lineage, sessionType: target.sessionType})
	for i := range descendants {
		next := descendants[i].lineage
		next.RootSessionID = lineage.RootSessionID
		next.SpawnDepth += delta
		changes = append(changes, reparentChange{node: &descendants[i], lineage: next})
	}
	for i := range changes {
		change := &changes[i]
		if err := store.ValidateSessionLineage(change.node.id, &change.lineage); err != nil {
			return nil, fmt.Errorf("%w: reparent lineage for %q: %w", ErrValidation, change.node.id, err)
		}
	}
	return changes, nil
}

// lockReparentActiveSessions holds persistMu of every active session in the
// change set, in session-id order, so no concurrent persist interleaves.
func lockReparentActiveSessions(changes []reparentChange) func() {
	active := make([]*Session, 0, len(changes))
	for i := range changes {
		if session := changes[i].node.active; session != nil {
			active = append(active, session)
		}
	}
	slices.SortFunc(active, func(a, b *Session) int { return cmp.Compare(a.ID, b.ID) })
	for _, session := range active {
		session.persistMu.Lock()
	}
	return func() {
		for _, session := range slices.Backward(active) {
			session.persistMu.Unlock()
		}
	}
}

func (m *Manager) writeReparentLineage(change *reparentChange, now time.Time) (func() error, error) {
	node := change.node
	if active := node.active; active != nil {
		if change.sessionType != "" {
			return nil, fmt.Errorf("session: change type of running session %q: %w", node.id, ErrValidation)
		}
		active.mu.Lock()
		defer active.mu.Unlock()
		previousMeta := active.metaLocked()
		previousLineage := store.CloneSessionLineage(active.Lineage)
		previousUpdatedAt := active.UpdatedAt
		active.Lineage = store.CloneSessionLineage(&change.lineage)
		active.UpdatedAt = now
		meta := active.metaLocked()
		if err := store.WriteSessionMeta(active.metaPath, &meta); err != nil {
			active.Lineage = previousLineage
			active.UpdatedAt = previousUpdatedAt
			// A directory sync can fail after the new file is visible.
			return nil, fmt.Errorf(
				"session: persist reparent for %q: %w",
				node.id,
				errors.Join(err, store.WriteSessionMeta(active.metaPath, &previousMeta)),
			)
		}
		return func() error {
			active.mu.Lock()
			defer active.mu.Unlock()
			active.Lineage = previousLineage
			active.UpdatedAt = previousUpdatedAt
			return store.WriteSessionMeta(active.metaPath, &previousMeta)
		}, nil
	}

	previousMeta := node.meta
	node.meta.Lineage = store.CloneSessionLineage(&change.lineage)
	node.meta.UpdatedAt = now
	if change.sessionType != "" {
		node.meta.SessionType = string(change.sessionType)
		node.sessionType = change.sessionType
	}
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, node.id))
	restore := func() error {
		node.meta = previousMeta
		node.sessionType = normalizeSessionType(Type(previousMeta.SessionType))
		return store.WriteSessionMeta(metaPath, &previousMeta)
	}
	if err := store.WriteSessionMeta(metaPath, &node.meta); err != nil {
		return nil, fmt.Errorf("session: persist reparent for %q: %w", node.id, errors.Join(err, restore()))
	}
	return restore, nil
}

func reparentNodeInfo(node *reparentNode) *Info {
	if node.active != nil {
		return node.active.Info()
	}
	return sessionInfoFromMeta(&node.meta)
}

func (m *Manager) reparentResultInfo(ctx context.Context, node *reparentNode, info *Info) *Info {
	if node.active != nil {
		return info
	}
	result := m.sessionInfoFromMeta(ctx, &node.meta)
	if err := m.populateCatalogMetadata(ctx, result); err != nil {
		m.logger.WarnContext(ctx, "session: read archive metadata after reparent failed",
			"session_id", node.id, "error", err)
	}
	return result
}
