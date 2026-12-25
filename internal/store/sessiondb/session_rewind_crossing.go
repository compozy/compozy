package sessiondb

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

func (s *SessionDB) archiveRewindRange(
	ctx context.Context, tx *store.WriteTx, request store.EventArchiveRequest,
) (int64, error) {
	queries := sqlcgen.New(tx)
	keys, err := queries.ListRewindCrossingEntries(ctx, request.FromSequence)
	if err != nil {
		return 0, fmt.Errorf("store: inspect rewind boundary: %w", err)
	}
	if len(keys) > 1 {
		return 0, store.ErrConversationRewindTargetInvalid
	}
	count, err := queries.ArchiveRewindSuffix(ctx, request.FromSequence)
	if err != nil {
		return 0, fmt.Errorf("store: archive rewind suffix: %w", err)
	}
	count, err = finishTranscriptArchive(ctx, queries, request, count)
	if err != nil || len(keys) == 0 {
		return count, err
	}
	// The archive hides late tool results before the fold reads the retained events.
	if err := s.rebuildRewindAssistant(ctx, tx, keys[0], request.FromSequence); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *SessionDB) rebuildRewindAssistant(ctx context.Context, tx *store.WriteTx, key string, cut int64) error {
	identity, found, err := (projectionSQLResolver{db: tx}).EntryIdentity(ctx, key)
	if err != nil {
		return err
	}
	if !found || identity.Kind != transcript.EntryKindAssistant {
		return store.ErrConversationRewindTargetInvalid
	}
	events, err := loadAssignedEvents(ctx, tx, s.owner.SessionID, key)
	if err != nil {
		return err
	}
	if len(events) == 0 || events[0].Sequence != identity.StartSequence {
		return store.ErrConversationRewindTargetInvalid
	}
	if slices.ContainsFunc(events, func(event store.SessionEvent) bool {
		return event.Sequence >= cut && event.Type != store.SessionReplySentEvent
	}) {
		return store.ErrConversationRewindTargetInvalid
	}
	identity.UpdatedSequence = events[len(events)-1].Sequence
	identity.Complete = true
	entry, err := transcript.ProjectAssignedEntry(events, identity)
	if err != nil {
		return fmt.Errorf("store: rebuild retained assistant entry: %w", err)
	}
	if err := persistProjectionEntry(ctx, tx, identity, entry); err != nil {
		return err
	}
	queries := sqlcgen.New(tx)
	if err := queries.DeleteTranscriptToolRoutesForEntry(ctx, key); err != nil {
		return fmt.Errorf("store: remove discarded tool routes: %w", err)
	}
	projector, err := transcript.NewProjector(transcript.ProjectionState{Version: transcript.ProjectionVersion}, nil)
	if err != nil {
		return err
	}
	for _, event := range events {
		if _, err := projector.Assign(ctx, event); err != nil {
			return fmt.Errorf("store: recover retained tool routes: %w", err)
		}
	}
	for toolKey := range projector.ToolRoutes() {
		owner, exists, err := (projectionSQLResolver{db: tx}).ToolEntryIdentity(ctx, toolKey)
		if err != nil {
			return err
		}
		if exists && owner.StartSequence > identity.StartSequence {
			continue
		}
		if err := queries.UpsertTranscriptToolRoute(ctx, sqlcgen.UpsertTranscriptToolRouteParams{
			EntryKey: key, ToolKey: toolKey,
		}); err != nil {
			return fmt.Errorf("store: save retained tool route: %w", err)
		}
	}
	return nil
}
