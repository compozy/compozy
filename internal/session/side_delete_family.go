package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type DeleteSideFamilyResult struct {
	DeletedSessionID      string
	DeletedSubagentIDs    []string
	DeletedPredecessorIDs []string
}

type SideDeletePartialError struct {
	Phase      string
	DeletedIDs []string
	FailedID   string
	Cause      error
}

func (e *SideDeletePartialError) Error() string {
	if e.Phase == "rollback_failed" {
		return "The catalog kept all members. CompozyOS could not restore all session files."
	}
	if e.Phase == "post_commit_cleanup" {
		return "The side chat was deleted. Cleanup failed for one member."
	}
	return "The side chat deletion failed. The catalog kept all members."
}
func (e *SideDeletePartialError) Unwrap() error        { return e.Cause }
func (e *SideDeletePartialError) Is(target error) bool { return target == ErrSideDeletePartial }

func (m *Manager) DeleteSideFamily(
	ctx context.Context,
	workspace, profile, parent, id, expected string,
) (DeleteSideFamilyResult, error) {
	if strings.TrimSpace(expected) == "" {
		return DeleteSideFamilyResult{}, fmt.Errorf("%w: expected_family_revision is required", ErrValidation)
	}
	return m.deleteSideFamily(ctx, workspace, profile, parent, id, expected, nil)
}

func (m *Manager) deleteSideFamily(
	ctx context.Context, workspace, profile, parent, id, expected string, onCommit func([]string),
) (DeleteSideFamilyResult, error) {
	var result DeleteSideFamilyResult
	if ctx == nil || m == nil {
		return result, fmt.Errorf("%w: manager and context are required", ErrValidation)
	}
	if strings.TrimSpace(parent) == "" {
		return result, ErrNotSide
	}
	target, err := normalizeStoredSessionID(id)
	if err != nil {
		return result, err
	}
	ctx, release, chain, err := m.lockSideTarget(ctx, workspace, profile, parent, target)
	if err != nil {
		return result, err
	}
	defer release()
	if actor := actingSessionID(ctx); actor != "" && slices.Contains(chain.MemberIDs(), actor) {
		return result, fmt.Errorf("%w: you cannot delete a family that includes your session", ErrValidation)
	}
	if expected != "" && m.sideFamilyRevision(chain, nil) != expected {
		return result, ErrSideFamilyChanged
	}
	if err := m.deleteSession(
		ctx,
		target,
		sessionDeleteOptions{sideFamily: &chain, onSideCommit: onCommit, expectedFamilyRevision: expected},
	); err != nil {
		return result, err
	}
	return DeleteSideFamilyResult{DeletedSessionID: target,
		DeletedSubagentIDs:    append([]string{}, chain.Subagents...),
		DeletedPredecessorIDs: append([]string{}, chain.Predecessors...)}, nil
}

// Conversation locks stabilize membership and resume. Reserve prompt admission
// under each session mutex before checking the reviewed activity a second time.
func (m *Manager) reserveSideDeletePrompts(chain *store.OwnedSideChain) func() {
	var reserved []*Session
	for _, id := range chain.MemberIDs() {
		if live, ok := m.Get(id); ok {
			live.mu.Lock()
			live.sideDeleteReserved = true
			live.mu.Unlock()
			reserved = append(reserved, live)
		}
	}
	return func() {
		for _, live := range reserved {
			live.mu.Lock()
			live.sideDeleteReserved = false
			live.mu.Unlock()
		}
	}
}

// The same catalog ownership set drives the preview, confirmation and transaction.
func (m *Manager) sideFamilyRevision(chain store.OwnedSideChain, preview *Info) string {
	digest := sha256.New()
	// SHA-256 writes to memory and never returns a write error.
	fmt.Fprintf(digest, "%q %q %q %q\n", chain.WorkspaceID, chain.ProfileID, chain.ParentID, chain.OwnerID)
	for kind, ids := range [][]string{{chain.OwnerID}, chain.Predecessors, chain.Subagents, chain.Helpers} {
		members := slices.Clone(ids)
		slices.Sort(members)
		for _, id := range members {
			state, prompting := StateStopped, false
			if preview != nil && id == chain.OwnerID {
				state, prompting = preview.State, preview.Prompting
			} else if live, ok := m.Get(id); ok {
				info := live.Info()
				state, prompting = info.State, info.Prompting
			} else if m.isPending(id) {
				state = StateStarting
			}
			// SHA-256 writes to memory and never returns a write error.
			fmt.Fprintf(digest, "%d %q %q %t\n", kind, id, state, prompting)
		}
	}
	return fmt.Sprintf("rev_%x", digest.Sum(nil))
}

func (m *Manager) projectSideFamilies(ctx context.Context, infos []*Info) error {
	repo, ok := m.sessionCatalog.(store.OwnedSideChainStore)
	if !ok && len(infos) > 0 {
		return ErrSideUnavailable
	}
	ids := make([]string, 0, len(infos))
	for _, info := range infos {
		chain, err := repo.OwnedSideChain(ctx, info.WorkspaceID, info.ID)
		if _, replaced := errors.AsType[*store.SessionReplacedError](
			err,
		); replaced ||
			errors.Is(err, store.ErrSessionNotFound) {
			return ErrSideFamilyChanged
		}
		if err != nil {
			return err
		}
		if chain.ProfileID != info.ProfileID || !isSideLineage(info.Lineage) ||
			chain.ParentID != info.Lineage.ParentSessionID {
			return ErrSideFamilyChanged
		}
		info.OwnedSubagentCount = len(chain.Subagents)
		info.DeleteFamilyRevision = m.sideFamilyRevision(chain, info)
		ids = append(ids, info.ID)
	}
	if service := m.subagentService(); service != nil && len(ids) > 0 {
		summaries, err := service.Summaries(ctx, ids)
		if err != nil {
			return err
		}
		for _, info := range infos {
			info.SideSubagentSummary = summaries[info.ID]
		}
	}
	return nil
}
