package globaldb

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// ListArchiveStoppedMembers reads every unarchived member of every candidate
// thread in one profile scope, with the facts that block archiving it.
func (g *SessionRepo) ListArchiveStoppedMembers(
	ctx context.Context,
	query store.ArchiveStoppedQuery,
) ([]store.ArchiveStoppedMember, error) {
	if err := g.checkReady(ctx, "list archive stopped members"); err != nil {
		return nil, err
	}
	profileID := strings.TrimSpace(query.ProfileID)
	if profileID == "" {
		return nil, errors.New("store: archive stopped requires a profile id")
	}
	members, err := listArchiveStoppedMembers(ctx, g.readQueries, profileID, strings.TrimSpace(query.WorkspaceID))
	if err != nil {
		return nil, fmt.Errorf("store: list archive stopped members: %w", err)
	}
	return members, nil
}

// ArchiveStoppedSessionTree archives one thread in the tree archive
// transaction after re-reading its members there: a thread that is no longer a
// candidate, or that a rule now blocks, is refused whole.
func (g *SessionRepo) ArchiveStoppedSessionTree(
	ctx context.Context,
	workspaceID string,
	rootID string,
) (store.SessionTreeArchive, error) {
	return g.archiveSessionTree(ctx, workspaceID, rootID, recheckArchiveStoppedTree)
}

// recheckArchiveStoppedTree keeps the unarchived members of a thread that still satisfies every rule.
func recheckArchiveStoppedTree(
	ctx context.Context,
	q *sqlcgen.Queries,
	root *store.SessionInfo,
	members []archiveTreeMember,
) ([]archiveTreeMember, error) {
	candidate, err := q.IsArchiveStoppedCandidate(ctx, sqlcgen.IsArchiveStoppedCandidateParams{
		RootID: root.ID, ProfileID: root.ProfileID, WorkspaceID: root.WorkspaceID,
	})
	if err != nil {
		return nil, err
	}
	if !candidate {
		return nil, fmt.Errorf("%w: %s", store.ErrArchiveStoppedNotCandidate, root.ID)
	}
	archivable := make([]archiveTreeMember, 0, len(members))
	facts := make([]store.ArchiveStoppedMember, 0, len(members))
	for i := range members {
		if members[i].Archived {
			continue
		}
		archivable = append(archivable, members[i])
		facts = append(facts, members[i].ArchiveStoppedMember)
	}
	if block := store.ArchiveStoppedThreadBlock(facts); block != store.ArchiveStoppedBlockNone {
		return nil, &store.ArchiveStoppedIneligibleError{RootID: root.ID, Block: block}
	}
	return archivable, nil
}

func listArchiveStoppedMembers(
	ctx context.Context,
	q *sqlcgen.Queries,
	profileID string,
	workspaceID string,
) ([]store.ArchiveStoppedMember, error) {
	rows, err := q.ListArchiveStoppedMembers(ctx, sqlcgen.ListArchiveStoppedMembersParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return nil, err
	}
	members := make([]store.ArchiveStoppedMember, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		members = append(members, store.ArchiveStoppedMember{
			RootID:       row.RootID,
			SessionID:    row.ID,
			WorkspaceID:  row.WorkspaceID,
			Name:         row.Name,
			State:        row.State,
			InstanceMain: row.InstanceMain,
			WaitingOnYou: row.WaitingOnYou,
			QueuedInput:  row.QueuedInput,
			Pinned:       row.Pinned,
			Later:        row.Later,
			Subagent:     row.Subagent,
		})
	}
	return members, nil
}

var _ store.SessionArchiveStoppedStore = (*SessionRepo)(nil)
