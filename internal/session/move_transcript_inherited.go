package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (s *MoveService) prependInheritedMoveTranscript(
	ctx context.Context, copied *movedTranscript, child *store.SessionMeta,
) error {
	if child.Derivation == nil {
		return nil
	}
	// Agent replacement displays the earlier ranges of each predecessor. Other
	// derived sessions display only the range they inherited from their direct source.
	followPredecessors := child.Derivation.ReplaceSource
	seen := map[string]bool{child.ID: true}
	for child.ImportedContext != nil && child.Derivation != nil {
		sourceID := child.ImportedContext.SourceSessionID
		localCopy := child.Lineage != nil && child.Lineage.Kind == store.LineageKindMove
		if localCopy {
			// The move installed both the frozen transcript and its attachments under this local session.
			sourceID = child.ID
		} else if sourceID == "" || seen[sourceID] {
			return nil
		}
		info := &Info{ID: child.ID, WorkspaceID: child.WorkspaceID, ProfileID: child.ProfileID}
		read, err := s.prependMoveTranscriptPages(
			copied,
			sourceID,
			func(query transcript.PageQuery) (transcript.Page, error) {
				page, _, err := s.manager.InheritedTranscript(ctx, info, query)
				return page, err
			},
		)
		if !read && errors.Is(err, ErrInheritedTranscriptUnavailable) {
			return nil
		}
		if err != nil || !followPredecessors || localCopy {
			return err
		}
		predecessor, err := s.manager.readSessionMetaReadOnly(ctx, sourceID)
		if errors.Is(err, ErrSessionNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !sameTranscriptOwner(&predecessor, child.WorkspaceID, child.ProfileID) {
			return nil
		}
		seen[sourceID] = true
		child = &predecessor
	}
	return nil
}
