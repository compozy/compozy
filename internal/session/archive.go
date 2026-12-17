package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

var (
	// ErrSessionArchived reports that a runtime action requires restoring the session first.
	ErrSessionArchived = errors.New("session: session is archived")
	// ErrSessionArchiveRequiresStopped reports an archive request for a live session.
	ErrSessionArchiveRequiresStopped = errors.New("session: session must be stopped before archiving")
	// ErrSessionArchiveUnavailable reports that archive persistence is not configured.
	ErrSessionArchiveUnavailable = errors.New("session: archive store is unavailable")
	// ErrSessionArchiveStopFailed reports that archive-with-stop could not stop
	// the session, which therefore stays unarchived.
	ErrSessionArchiveStopFailed = errors.New("session: stop before archiving failed")
)

// Archive hides stopped sessions and stops settled subagents whose child sessions are idle.
func (m *Manager) Archive(ctx context.Context, workspaceID string, sessionID string) (*Info, error) {
	sessionID = strings.TrimSpace(sessionID)
	ctx, releaseMove, err := m.guardMove(ctx, sessionID, moveWrite)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	var info *Info
	attempt := func() error {
		var err error
		info, err = m.setArchived(ctx, workspaceID, sessionID, true)
		return err
	}
	err = m.archiveStoppingSideMembers(ctx, sessionID, func() error {
		return m.archiveIdleSubagent(ctx, workspaceID, sessionID, attempt)
	})
	return info, err
}

// archiveRequiresStoppedError keeps the public refusal text while naming the
// archive-family member whose live state blocked the archive.
type archiveRequiresStoppedError struct {
	sessionID string
	member    string
}

func (e *archiveRequiresStoppedError) Error() string {
	return ErrSessionArchiveRequiresStopped.Error() + ": " + e.sessionID
}

func (e *archiveRequiresStoppedError) Unwrap() error {
	return ErrSessionArchiveRequiresStopped
}

func newArchiveRequiresStoppedError(sessionID string, cause error) error {
	member := sessionID
	if live, ok := errors.AsType[*store.SessionArchiveLiveMemberError](cause); ok && live.SessionID != "" {
		member = live.SessionID
	}
	return &archiveRequiresStoppedError{sessionID: sessionID, member: member}
}

// ArchiveWithStop archives a session in one daemon-owned operation: every live
// member of its archive family is stopped through the normal user stop path,
// which cancels active turns and cascades to subagents, and the family is then
// archived. Completed subagents whose sessions the reaper has not stopped yet
// are stopped here too. A stopped family archives exactly as Archive does. A
// failed stop leaves the session unarchived and reports ErrSessionArchiveStopFailed.
func (m *Manager) ArchiveWithStop(ctx context.Context, workspaceID string, sessionID string) (*Info, error) {
	sessionID = strings.TrimSpace(sessionID)
	if m.isSubagentArchiveTarget(ctx, workspaceID, sessionID) {
		return m.Archive(ctx, workspaceID, sessionID)
	}
	var info *Info
	err := m.archiveStoppingLiveMembers(ctx, sessionID, func() error {
		var archiveErr error
		info, archiveErr = m.Archive(ctx, workspaceID, sessionID)
		return archiveErr
	}, nil)
	return info, err
}

// archiveStoppingLiveMembers repeats archive, stopping the live member each
// refusal names, until it stops refusing.
func (m *Manager) archiveStoppingLiveMembers(
	ctx context.Context,
	sessionID string,
	archive func() error,
	mayStop func(string) bool,
) error {
	stopped := make(map[string]bool)
	for {
		err := archive()
		refusal, ok := errors.AsType[*archiveRequiresStoppedError](err)
		if !ok || (mayStop != nil && !mayStop(refusal.member)) {
			return err
		}
		// Each member is stopped at most once, so a member that stays live after
		// its stop fails the request instead of looping.
		if stopped[refusal.member] {
			return fmt.Errorf("%w: %s: %w", ErrSessionArchiveStopFailed, sessionID, err)
		}
		stopped[refusal.member] = true
		// A member that finalized after the archive attempt is no longer live, so
		// its missing runtime is not a stop failure; the next attempt decides.
		guard := &stopGuard{check: m.archiveStopGuard, guardHookPatch: true, tryRecoveredConversation: true}
		_, stopErr := m.guardedStopWithCauseReceipt(ctx, refusal.member, CauseUserRequested, "", guard, nil)
		if _, replaced := errors.AsType[*store.SessionReplacedError](stopErr); replaced && refusal.member != sessionID {
			continue
		}
		if stopErr != nil && !errors.Is(stopErr, ErrSessionNotFound) && !errors.Is(stopErr, errStopDeclinedEnded) {
			return fmt.Errorf("%w: %s: %w", ErrSessionArchiveStopFailed, sessionID, stopErr)
		}
	}
}

func (m *Manager) archiveStopGuard(ctx context.Context, info *Info) error {
	return m.refuseReplacedSession(ctx, info.ID, false)
}

// Unarchive restores a session to the default catalog. It waits for a move to
// another profile of the same session, which archives the source while it runs.
func (m *Manager) Unarchive(ctx context.Context, workspaceID string, sessionID string) (*Info, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	if ctx == nil {
		return m.setArchived(ctx, workspaceID, sessionID, false)
	}
	ctx, releaseMove, err := m.guardMove(ctx, sessionID, moveWrite)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	lockedCtx, unlock, err := m.lockProfileMove(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	meta, err := m.readSessionMetaReadOnly(lockedCtx, sessionID)
	if err != nil {
		return nil, err
	}
	if meta.WorkspaceID != workspaceID {
		return m.setArchived(lockedCtx, workspaceID, sessionID, false)
	}
	if _, configured := m.creationStore.(store.SessionProfileMoveStore); configured {
		if err := m.settleOpenProfileMove(lockedCtx, sessionID); err != nil {
			return nil, err
		}
	}
	return m.unarchiveProfileMoveFamily(lockedCtx, workspaceID, sessionID)
}

func (m *Manager) setArchived(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	archived bool,
) (*Info, error) {
	if ctx == nil {
		return nil, errors.New("session: archive context is required")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session: archive workspace and session ids are required")
	}
	if !archived {
		if err := m.requireSideParentUnarchived(ctx, sessionID); err != nil {
			return nil, err
		}
	}
	archiveStore, ok := m.sessionCatalog.(store.SessionArchiveStore)
	if !ok || archiveStore == nil {
		return nil, ErrSessionArchiveUnavailable
	}
	stored, err := m.setSessionArchivedWithResumeGuard(
		ctx,
		archiveStore,
		workspaceID,
		sessionID,
		archived,
	)
	if err != nil {
		return nil, archiveStoreError(sessionID, err)
	}
	if archived {
		if err := m.releaseArchivedSessionWatches(ctx, sessionID); err != nil {
			return nil, err
		}
	}
	info := sessionInfoFromCatalog(&stored)
	if archived {
		m.recordExpiredMoveRequest(ctx, info)
	}
	m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, info))
	m.publishSideFamily(ctx, workspaceID, sessionID)
	m.publishSubagentChildFields(ctx, info)
	return info, nil
}

func (m *Manager) isSubagentArchiveTarget(ctx context.Context, workspaceID, sessionID string) bool {
	if ctx == nil {
		return false
	}
	meta, err := m.readSessionMetaReadOnly(ctx, strings.TrimSpace(sessionID))
	return err == nil && meta.WorkspaceID == strings.TrimSpace(workspaceID) && isSubagentLineage(meta.Lineage)
}

// The store alone decides whether the roster qualifies for an idle stop.
func (m *Manager) archiveIdleSubagent(
	ctx context.Context, workspaceID, sessionID string, attempt func() error,
) error {
	err := attempt()
	if !errors.Is(err, store.ErrSubagentArchiveNeedsIdleStop) {
		return err
	}
	guard := &stopGuard{
		idleOnly: true, guardHookPatch: true, tryRecoveredConversation: true,
		check: func(ctx context.Context, info *Info) error {
			if !isSubagentLineage(info.Lineage) || info.WorkspaceID != strings.TrimSpace(workspaceID) {
				return ErrSessionNotFound
			}
			if info.State == StateStarting {
				return store.ErrSubagentArchiveRequiresSettled
			}
			return m.archiveStopGuard(ctx, info)
		},
	}
	_, err = m.guardedStopWithCauseReceipt(ctx, sessionID, CauseUserRequested, "", guard, nil)
	switch {
	case errors.Is(err, store.ErrSubagentArchiveRequiresSettled):
		return err
	case err != nil && !errors.Is(err, ErrSessionNotFound) && !errors.Is(err, errStopDeclinedEnded):
		return fmt.Errorf("%w: %s: %w", ErrSessionArchiveStopFailed, sessionID, err)
	}
	err = attempt()
	if errors.Is(err, store.ErrSubagentArchiveNeedsIdleStop) {
		return store.ErrSubagentArchiveRequiresSettled
	}
	return err
}

func archiveStoreError(sessionID string, err error) error {
	if move, ok := errors.AsType[*store.SessionArchiveMoveBlock](err); ok {
		return checkMoveOperation(&store.SessionMove{
			MoveID: move.MoveID, Role: move.Role, Phase: move.Phase,
			TargetComputerID: move.TargetComputerID, TargetComputerName: move.TargetComputerName,
		}, moveWrite)
	}
	switch {
	case errors.Is(err, store.ErrSessionArchiveRequiresStopped):
		return newArchiveRequiresStoppedError(sessionID, err)
	case errors.Is(err, store.ErrSessionArchived):
		return fmt.Errorf("%w: %s", ErrSessionArchived, sessionID)
	default:
		return err
	}
}

func (m *Manager) releaseArchivedSessionWatches(ctx context.Context, sessionID string) error {
	service := m.ReplyWatches()
	if service == nil {
		return nil
	}
	service.OnTargetGone(ctx, sessionID)
	return service.OnSenderGone(ctx, sessionID)
}

func (m *Manager) setSessionArchivedWithResumeGuard(
	ctx context.Context,
	archiveStore store.SessionArchiveStore,
	workspaceID string,
	sessionID string,
	archived bool,
) (store.SessionInfo, error) {
	if !archived {
		release, err := m.enterUnarchiveCheckouts(ctx, workspaceID, sessionID)
		if err != nil {
			return store.SessionInfo{}, err
		}
		defer release()
		return archiveStore.SetSessionArchived(ctx, workspaceID, sessionID, false)
	}

	if err := m.refuseReplacedSession(ctx, sessionID, false); err != nil {
		return store.SessionInfo{}, err
	}
	if err := m.guardInstanceMain(ctx, sessionID); err != nil {
		return store.SessionInfo{}, err
	}
	m.resumeLifecycle.mu.Lock()
	defer m.resumeLifecycle.mu.Unlock()
	if m.resumeLifecycle.runs[sessionID] != nil {
		if m.isSubagentArchiveTarget(ctx, workspaceID, sessionID) {
			return store.SessionInfo{}, store.ErrSubagentArchiveRequiresSettled
		}
		return store.SessionInfo{}, newArchiveRequiresStoppedError(sessionID, nil)
	}
	return archiveStore.SetSessionArchived(ctx, workspaceID, sessionID, true)
}

// populateCatalogMetadata fills the archive and Later state of a stopped session.
func (m *Manager) populateCatalogMetadata(ctx context.Context, info *Info) error {
	if info == nil || info.State != StateStopped {
		return nil
	}
	archiveStore, ok := m.sessionCatalog.(store.SessionArchiveStore)
	if !ok || archiveStore == nil {
		return nil
	}
	archivedAt, err := archiveStore.SessionArchivedAt(ctx, info.WorkspaceID, info.ID)
	if err != nil {
		return fmt.Errorf("session: read archive metadata for %q: %w", info.ID, err)
	}
	info.ArchivedAt = cloneTimePointer(archivedAt)
	return m.populateLaterMetadata(ctx, info)
}

func (m *Manager) requireSessionUnarchived(ctx context.Context, workspaceID string, sessionID string) error {
	archiveStore, ok := m.sessionCatalog.(store.SessionArchiveStore)
	if !ok || archiveStore == nil {
		return nil
	}
	archivedAt, err := archiveStore.SessionArchivedAt(ctx, workspaceID, sessionID)
	if err != nil {
		return fmt.Errorf("session: read archive metadata for %q: %w", sessionID, err)
	}
	if archivedAt != nil {
		return fmt.Errorf("%w: %s", ErrSessionArchived, sessionID)
	}
	return nil
}
