package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// maxDeleteTreePasses bounds the re-walks that catch children created while a
// session tree was being deleted.
const maxDeleteTreePasses = 8

// ErrSessionTreeContainsCaller refuses a tree operation that would reach the
// session requesting it.
var ErrSessionTreeContainsCaller = errors.New("session: session tree contains the calling session")

// ArchiveTreeOptions shapes one tree archive.
type ArchiveTreeOptions struct {
	// Stop stops live members first. Without it, live side descendants may still
	// stop automatically; other live members refuse the archive.
	Stop bool
	// RefuseMember fails the archive, before anything stops, when this session
	// is in the tree at the moment the tree is fenced against adoption.
	RefuseMember string
	// StoppedOnly archives only a tree Archive stopped may take: nothing stops,
	// and the store re-checks every Archive stopped rule inside the transaction.
	StoppedOnly bool
}

// Tree is a session with its hierarchy descendants, shallowest first.
type Tree struct {
	Root        *Info
	Descendants []*Info
}

// Descendants returns the hierarchy descendants of one session: its children in
// the session list, recursively, within its workspace and profile.
func (m *Manager) Descendants(ctx context.Context, workspaceID string, sessionID string) ([]*Info, error) {
	treeStore, err := m.sessionTreeStore()
	if err != nil {
		return nil, err
	}
	rows, err := projectedSessionDescendants(ctx, treeStore, workspaceID, sessionID)
	if err != nil {
		return nil, err
	}
	root, err := m.durableSessionInfoForLifecycleTransition(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if root.WorkspaceID != strings.TrimSpace(workspaceID) {
		return nil, ErrSessionNotFound
	}
	rootHidden, err := m.sideFamilyMembership(ctx, root.ID, root.WorkspaceID, root.ProfileID, root.Lineage)
	if err != nil {
		return nil, err
	}
	visible := rows[:0]
	hidden := map[string]bool{root.ID: rootHidden}
	for i := range rows {
		row := &rows[i]
		parent := sessionTreeParent(row)
		hidden[row.ID] = isSideLineage(row.Lineage) || hidden[parent]
		if !hidden[row.ID] && (row.Lineage == nil || !IsInternalSpawnRole(row.Lineage.SpawnRole)) {
			visible = append(visible, *row)
		}
	}
	infos := sessionInfosFromCatalog(visible)
	m.decorateMCPAuthorities(ctx, infos, nil)
	return infos, nil
}

// ArchiveWithChildren archives a session with its hierarchy descendants in one
// transaction. With stop, live members stop through the normal user stop path
// first and a failed stop archives nothing. Without stop, live side descendants
// may still stop automatically; other live members refuse the whole archive.
func (m *Manager) ArchiveWithChildren(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	opts ArchiveTreeOptions,
) (*Tree, error) {
	if ctx == nil {
		return nil, errors.New("session: archive context is required")
	}
	sessionID = strings.TrimSpace(sessionID)
	ctx, releaseMove, err := m.guardMove(ctx, sessionID, moveWrite)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	treeStore, err := m.sessionTreeStore()
	if err != nil {
		return nil, err
	}
	if err := m.refuseReplacedSession(ctx, sessionID, false); err != nil {
		return nil, err
	}
	archiveTree := treeStore.ArchiveSessionTree
	if opts.StoppedOnly {
		stoppedStore, ok := m.sessionCatalog.(store.SessionArchiveStoppedStore)
		if !ok || stoppedStore == nil {
			return nil, ErrSessionArchiveUnavailable
		}
		archiveTree = stoppedStore.ArchiveStoppedSessionTree
	}
	var archived store.SessionTreeArchive
	archiveOnce := func(ctx context.Context) error {
		var err error
		archived, err = m.archiveTreeWithResumeGuard(
			ctx,
			treeStore,
			archiveTree,
			workspaceID,
			sessionID,
			opts.RefuseMember,
		)
		if refusal, ok := errors.AsType[*archiveRequiresStoppedError](err); ok && refusal.member != sessionID {
			refusal.tree = treeStore
		}
		return err
	}
	archiveWithIdleStop := func(ctx context.Context) error {
		return m.archiveIdleSubagent(ctx, workspaceID, sessionID, func() error { return archiveOnce(ctx) })
	}
	switch {
	case opts.StoppedOnly:
		err = archiveOnce(ctx)
	case opts.Stop:
		subagentRoot := m.isSubagentArchiveTarget(ctx, workspaceID, sessionID)
		mayStop := func(_ context.Context, member string) bool {
			return !subagentRoot || member != sessionID
		}
		err = m.archiveStoppingLiveMembers(ctx, sessionID, archiveWithIdleStop, mayStop)
	case m.isSubagentArchiveTarget(ctx, workspaceID, sessionID):
		err = archiveWithIdleStop(ctx)
	default:
		err = m.archiveStoppingSideMembers(ctx, sessionID, archiveWithIdleStop)
	}
	if err != nil {
		return nil, err
	}
	tree := &Tree{
		Root:        sessionInfoFromCatalog(&archived.Root),
		Descendants: sessionInfosFromCatalog(archived.Descendants),
	}
	// The archive is committed, so a failed watch release does not fail it.
	for _, member := range slices.Concat([]*Info{tree.Root}, tree.Descendants) {
		m.recordExpiredMoveRequest(ctx, member)
		if err := m.releaseArchivedSessionWatches(ctx, member.ID); err != nil {
			m.logger.Warn("session: release watches of archived member", "session_id", member.ID, "error", err)
		}
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, member))
		m.publishSubagentChildFields(ctx, member)
	}
	return tree, nil
}

// archiveTreeWithResumeGuard holds lifecycleMu, which adoption also holds, so
// the members it checks for resume runs are the members the store archives.
func (m *Manager) archiveTreeWithResumeGuard(
	ctx context.Context,
	treeStore store.SessionTreeStore,
	archiveTree func(context.Context, string, string) (store.SessionTreeArchive, error),
	workspaceID string,
	sessionID string,
	refuseMember string,
) (store.SessionTreeArchive, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	descendants, err := projectedSessionDescendants(ctx, treeStore, workspaceID, sessionID)
	if err != nil {
		return store.SessionTreeArchive{}, err
	}
	if err := m.guardInstanceMain(ctx, sessionID); err != nil {
		return store.SessionTreeArchive{}, err
	}
	for i := range descendants {
		if err := m.guardInstanceMain(ctx, descendants[i].ID); err != nil {
			return store.SessionTreeArchive{}, err
		}
	}
	if refuseMember != "" {
		if sessionID == refuseMember {
			return store.SessionTreeArchive{}, ErrSessionTreeContainsCaller
		}
		for i := range descendants {
			if descendants[i].ID == refuseMember {
				return store.SessionTreeArchive{}, ErrSessionTreeContainsCaller
			}
		}
	}
	m.resumeLifecycle.mu.Lock()
	defer m.resumeLifecycle.mu.Unlock()
	if m.resumeLifecycle.runs[sessionID] != nil {
		if m.isSubagentArchiveTarget(ctx, workspaceID, sessionID) {
			return store.SessionTreeArchive{}, store.ErrSubagentArchiveRequiresSettled
		}
		return store.SessionTreeArchive{}, newArchiveRequiresStoppedError(sessionID, nil)
	}
	for i := range descendants {
		if m.resumeLifecycle.runs[descendants[i].ID] != nil {
			return store.SessionTreeArchive{}, &archiveRequiresStoppedError{
				sessionID: sessionID,
				member:    descendants[i].ID,
			}
		}
	}
	archived, err := archiveTree(ctx, workspaceID, sessionID)
	if err != nil {
		return store.SessionTreeArchive{}, archiveStoreError(sessionID, err)
	}
	return archived, nil
}

// DeleteWithChildren deletes a session with its hierarchy descendants, deepest
// first, so a failure leaves every remaining session reachable from the root.
// Deletion is not atomic: it returns the sessions deleted before any failure.
func (m *Manager) DeleteWithChildren(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) ([]string, error) {
	var families []string
	opts := sessionDeleteOptions{onSideCommit: func(ids []string) {
		families = append(families, ids...)
	}}
	deleted, err := m.deleteWithChildren(ctx, workspaceID, sessionID, func(ctx context.Context, id string) error {
		return m.deleteSession(ctx, id, opts)
	})
	return mergeDeletedFamilies(deleted, families), err
}

func (m *Manager) deleteWithChildren(
	ctx context.Context, workspaceID, sessionID string, deleteOne func(context.Context, string) error,
) (_ []string, err error) {
	if ctx == nil {
		return nil, errors.New("session: tree delete context is required")
	}
	sessionID, err = normalizeStoredSessionID(sessionID)
	if err != nil {
		return nil, err
	}
	ctx, releaseMove, err := m.guardMove(ctx, sessionID, moveDelete)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	treeStore, err := m.sessionTreeStore()
	if err != nil {
		return nil, err
	}
	var stopAccepted bool
	defer func() {
		if stopAccepted && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) &&
			!errors.Is(err, ErrDeleteStopAccepted) {
			err = errors.Join(ErrDeleteStopAccepted, err)
		}
	}()
	for range maxDeleteTreePasses {
		deleted, accepted, err := m.tryDeleteTree(ctx, treeStore, workspaceID, sessionID, deleteOne)
		stopAccepted = stopAccepted || accepted
		if !errors.Is(err, errAdmittedSpawnsPending) {
			return deleted, err
		}
		if err := m.waitForAdmittedSpawnsContext(ctx); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("session: delete %q: %w", sessionID, ErrPromptInProgress)
}

func (m *Manager) tryDeleteTree(
	ctx context.Context, treeStore store.SessionTreeStore, workspaceID, sessionID string,
	deleteOne func(context.Context, string) error,
) ([]string, bool, error) {
	ctx, unlock, predecessors, err := m.lockDeleteTree(ctx, treeStore, workspaceID, sessionID)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	root, err := m.durableSessionInfoForLifecycleTransition(ctx, sessionID)
	if err != nil {
		return nil, false, err
	}
	if root.WorkspaceID != strings.TrimSpace(workspaceID) {
		return nil, false, ErrSessionNotFound
	}
	if err := m.refuseReplacedSession(ctx, sessionID, true); err != nil {
		return nil, false, err
	}
	if err := m.refuseOpenProfileMove(ctx, sessionID); err != nil {
		return nil, false, err
	}
	if err := m.guardInstanceMain(ctx, sessionID); err != nil {
		return nil, false, err
	}
	if isSideLineage(root.Lineage) {
		if err := deleteOne(ctx, sessionID); err != nil {
			return nil, errors.Is(err, ErrDeleteStopAccepted), err
		}
		return []string{sessionID}, true, nil
	}
	stopAccepted, err := m.stopDeleteTree(ctx, treeStore, workspaceID, sessionID)
	if err != nil {
		return nil, stopAccepted, err
	}
	deleted, err := deleteSessionTreeMembers(ctx, treeStore, workspaceID, sessionID, predecessors, deleteOne)
	return deleted, stopAccepted, err
}

func deleteSessionTreeMembers(
	ctx context.Context, treeStore store.SessionTreeStore, workspaceID, sessionID string,
	predecessors map[string]string, deleteOne func(context.Context, string) error,
) ([]string, error) {
	deleted := make([]string, 0)
	expected := make(map[string]bool)
	growthPasses := 0
	for {
		descendants, err := readDeleteTreeDescendants(ctx, treeStore, workspaceID, sessionID)
		if err != nil {
			return deleted, err
		}
		if len(descendants) == 0 {
			if err := deleteOne(ctx, sessionID); err != nil {
				return deleted, err
			}
			return append(deleted, sessionID), nil
		}
		if hasNewDeleteTreeMembers(descendants, expected) {
			if growthPasses == maxDeleteTreePasses {
				return deleted, fmt.Errorf("session: delete %q: the session tree kept growing", sessionID)
			}
			growthPasses++
		}
		clear(expected)
		for i := range slices.Backward(descendants) {
			if err := ctx.Err(); err != nil {
				return deleted, err
			}
			id := descendants[i].ID
			if err := deleteOne(ctx, id); err != nil {
				_, replaced := errors.AsType[*store.SessionReplacedError](err)
				if replaced || errors.Is(err, ErrSessionNotFound) {
					continue
				}
				return deleted, fmt.Errorf("session: delete child %q of %q: %w", id, sessionID, err)
			}
			deleted = append(deleted, id)
			if source := predecessors[id]; source != "" {
				// A restored predecessor can still belong to an ancestor in this pass.
				expected[source] = true
				for j := range i {
					expected[descendants[j].ID] = true
				}
				break
			}
		}
	}
}

func hasNewDeleteTreeMembers(descendants []store.SessionInfo, expected map[string]bool) bool {
	for i := range descendants {
		if !expected[descendants[i].ID] {
			return true
		}
	}
	return false
}

// stopDeleteTree stops the tree top-down and checks for new members after spawn admission drains.
func (m *Manager) stopDeleteTree(
	ctx context.Context,
	treeStore store.SessionTreeStore,
	workspaceID string,
	sessionID string,
) (bool, error) {
	seen := make(map[string]struct{})
	pending := []string{sessionID}
	stopAccepted := false
	for range maxDeleteTreePasses {
		for _, id := range pending {
			if err := ctx.Err(); err != nil {
				return stopAccepted, err
			}
			seen[id] = struct{}{}
			if _, active := m.Get(id); !active {
				continue
			}
			err := m.stopUnreplacedDeleteTreeSession(ctx, id)
			if _, replaced := errors.AsType[*store.SessionReplacedError](err); replaced && id != sessionID {
				continue
			}
			if errors.Is(err, ErrSessionNotFound) {
				continue
			}
			if err != nil {
				return stopAccepted, fmt.Errorf("session: stop %q before delete: %w", id, err)
			}
			stopAccepted = true
		}
		if err := m.checkAdmittedSpawns(ctx); err != nil {
			return stopAccepted, err
		}
		descendants, err := readDeleteTreeDescendants(ctx, treeStore, workspaceID, sessionID)
		if err != nil {
			return stopAccepted, err
		}
		pending = pending[:0]
		for i := range descendants {
			if _, done := seen[descendants[i].ID]; !done {
				pending = append(pending, descendants[i].ID)
			}
		}
		if len(pending) == 0 {
			return stopAccepted, nil
		}
	}
	return stopAccepted, fmt.Errorf("session: delete %q: the session tree kept growing", sessionID)
}

func (m *Manager) stopUnreplacedDeleteTreeSession(ctx context.Context, id string) error {
	ctx, releaseMove, err := m.guardMove(ctx, id, moveDelete)
	if err != nil {
		return err
	}
	defer releaseMove()
	ctx, unlock, err := m.lockUnreplacedSession(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return m.stopWithDeleteReceipt(ctx, id, CauseUserRequested, "session deleted")
}

func readDeleteTreeDescendants(
	ctx context.Context, treeStore store.SessionTreeStore, workspaceID, sessionID string,
) ([]store.SessionInfo, error) {
	descendants, err := projectedSessionDescendants(ctx, treeStore, workspaceID, sessionID)
	if err != nil {
		return nil, err
	}
	return independentDeleteDescendants(descendants), ctx.Err()
}

func (m *Manager) sessionTreeStore() (store.SessionTreeStore, error) {
	treeStore, ok := m.sessionCatalog.(store.SessionTreeStore)
	if !ok || treeStore == nil {
		return nil, ErrSessionArchiveUnavailable
	}
	return treeStore, nil
}

func sessionInfosFromCatalog(rows []store.SessionInfo) []*Info {
	infos := make([]*Info, 0, len(rows))
	for i := range rows {
		infos = append(infos, sessionInfoFromCatalog(&rows[i]))
	}
	return infos
}

func sessionTreeLockIDs(
	ctx context.Context, tree store.SessionTreeStore, workspaceID, rootID string,
) ([]string, error) {
	if ctx == nil {
		return nil, errors.New("session: mutation context is required")
	}
	descendants, err := projectedSessionDescendants(ctx, tree, workspaceID, rootID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 1, len(descendants)+1)
	ids[0] = rootID
	for i := range descendants {
		ids = append(ids, descendants[i].ID)
	}
	return ids, nil
}

func projectedSessionDescendants(
	ctx context.Context, tree store.SessionTreeStore, workspaceID, rootID string,
) ([]store.SessionInfo, error) {
	if projected, ok := tree.(interface {
		ListProjectedSessionDescendants(context.Context, string, string) ([]store.SessionInfo, error)
	}); ok {
		return projected.ListProjectedSessionDescendants(ctx, workspaceID, rootID)
	}
	return tree.ListSessionDescendants(ctx, workspaceID, rootID)
}

func sessionTreeParent(row *store.SessionInfo) string {
	if row.TreeParentID != "" {
		return row.TreeParentID
	}
	return store.HierarchyParentSessionID(row.Lineage)
}
