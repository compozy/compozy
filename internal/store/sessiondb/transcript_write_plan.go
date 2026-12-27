package sessiondb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

var errTranscriptChanged = errors.New("store: transcript changed while preparing append")

// transcriptWritePlan holds prepared rows and an optional related mutation. Event assignment,
// reduction and JSON encoding run on a read snapshot, before BEGIN IMMEDIATE.
type transcriptWritePlan struct {
	before       transcript.ProjectionState
	after        transcript.ProjectionState
	nextSequence int64
	events       []store.SessionEvent
	contents     []storedContent
	blobs        []sqlcgen.InsertContentBlobParams
	entryKeys    []string
	entries      []preparedTranscriptEntry
	toolRoutes   map[string]string
	existing     bool
	mutate       func(context.Context, *sqlcgen.Queries) error
}

type preparedTranscriptEntry struct {
	published bool
	row       sqlcgen.UpsertTranscriptEntryParams
	parts     []sqlcgen.UpsertTranscriptEntryPartParams
}

func (s *SessionDB) writeProjectedEvents(
	ctx context.Context, events []store.SessionEvent, ifAbsent bool,
) ([]store.SessionEvent, bool, error) {
	return s.writeProjectedEventsWithMutation(ctx, events, ifAbsent, nil, nil)
}

func (s *SessionDB) writeProjectedEventsWithMutation(
	ctx context.Context, events []store.SessionEvent, ifAbsent bool,
	prepare func(context.Context, *sqlcgen.Queries, []store.SessionEvent) error,
	mutate func(context.Context, *sqlcgen.Queries) error,
) ([]store.SessionEvent, bool, error) {
	for ctx.Err() == nil {
		s.transcriptFolds.begin()
		plan, err := s.prepareTranscriptWrite(ctx, events, ifAbsent, prepare)
		if err == nil && plan.existing {
			return plan.events, false, nil
		}
		if err == nil {
			plan.mutate = mutate
			err = s.commitTranscriptWrite(ctx, plan)
		}
		if err == nil {
			lastSequence := plan.nextSequence + int64(len(plan.events)) - 1
			s.transcriptFolds.commitAt(plan.after.Generation, plan.nextSequence, lastSequence)
			return plan.events, true, nil
		}
		// A second handle can append, archive, clear or rewind between preparation
		// and publication. Discard the speculative folds and prepare a new snapshot.
		s.transcriptFolds.abort()
		if !errors.Is(err, errTranscriptChanged) {
			return nil, false, err
		}
	}
	return nil, false, ctx.Err()
}

func (s *SessionDB) prepareTranscriptWrite(
	ctx context.Context, events []store.SessionEvent, ifAbsent bool,
	prepare func(context.Context, *sqlcgen.Queries, []store.SessionEvent) error,
) (plan transcriptWritePlan, err error) {
	tx, err := s.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return plan, fmt.Errorf("store: begin transcript preparation: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if ifAbsent {
		if existingPlan, found, err := s.existingBatch(ctx, tx, events); err != nil || found {
			return existingPlan, err
		}
	}
	plan.before, plan.nextSequence, err = loadTranscriptWriteHead(ctx, tx)
	if err != nil {
		return plan, err
	}
	projector, err := transcript.NewProjector(plan.before, projectionSQLResolver{db: tx})
	if err != nil {
		return plan, err
	}
	plan.events = slices.Clone(events)
	if prepare != nil {
		if err := prepare(ctx, sqlcgen.New(tx), plan.events); err != nil {
			return plan, err
		}
	}
	plan.entryKeys = make([]string, len(events))
	assigned := make(map[string][]store.SessionEvent)
	assignedDecoded := make(map[string][]*transcript.DecodedEvent)
	affected := make(map[string]struct{})
	for i := range plan.events {
		event := &plan.events[i]
		event.Sequence = plan.nextSequence + int64(i)
		if event.Archived {
			continue
		}
		assignment, err := projector.Assign(ctx, *event)
		if err != nil {
			return plan, err
		}
		key := assignment.Entry.Key
		plan.entryKeys[i] = key
		assigned[key] = append(assigned[key], *event)
		if assignment.Decoded != nil {
			assignedDecoded[key] = append(assignedDecoded[key], assignment.Decoded)
		}
		affected[key] = struct{}{}
		if owner := assignment.DecisionEntryKey; owner != "" {
			affected[owner] = struct{}{}
		}
		for _, completed := range assignment.CompletedKeys {
			affected[completed] = struct{}{}
		}
	}
	plan.entries, err = s.prepareTranscriptEntries(
		ctx, tx, projector, plan.nextSequence, affected, assigned, assignedDecoded,
	)
	if err != nil {
		return plan, err
	}
	if err := plan.encodeContents(ctx, sqlcgen.New(tx)); err != nil {
		return plan, err
	}
	plan.after = projector.State()
	plan.toolRoutes = projector.ToolRoutes()
	return plan, nil
}

func (s *SessionDB) existingBatch(
	ctx context.Context, db projectionDB, events []store.SessionEvent,
) (transcriptWritePlan, bool, error) {
	existing, missing, err := s.findIdenticalBatch(ctx, db, events)
	if err != nil {
		return transcriptWritePlan{}, false, err
	}
	switch {
	case missing == 0:
		return transcriptWritePlan{events: existing, existing: true}, true, nil
	case missing < len(events):
		// Part of the batch is already durable. Inserting the rest would
		// duplicate a boundary the replayed fold cannot reconstruct.
		return transcriptWritePlan{}, false, fmt.Errorf(
			"%w: batch partially exists at %q",
			ErrEventIdentityCollision,
			events[0].ID,
		)
	}
	return transcriptWritePlan{}, false, nil
}

func (s *SessionDB) findIdenticalBatch(
	ctx context.Context, db projectionDB, events []store.SessionEvent,
) ([]store.SessionEvent, int, error) {
	existing := make([]store.SessionEvent, 0, len(events))
	missing := 0
	for _, event := range events {
		found, isExisting, err := s.findIdenticalEvent(ctx, db, event)
		if err != nil {
			return nil, 0, err
		}
		if !isExisting {
			missing++
			continue
		}
		existing = append(existing, found)
	}
	return existing, missing, nil
}

func (s *SessionDB) findIdenticalEvent(
	ctx context.Context, db projectionDB, event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	// Check the answer in the same snapshot as the append. The commit fence
	// repeats this check if another handle clears or rewinds the conversation.
	if event.Type == store.SessionReplySentEvent {
		if err := checkReplyAnswer(ctx, db, event); err != nil {
			return store.SessionEvent{}, false, err
		}
	}
	row, err := sqlcgen.New(db).GetEventByID(ctx, event.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionEvent{}, false, nil
	}
	if err != nil {
		return store.SessionEvent{}, false, err
	}
	existing, err := sessionEventFromSQLC(row.ID, row.Sequence, row.TurnID, row.Type,
		row.AgentName, row.Content, row.Archived, row.Timestamp, s.owner.SessionID)
	if err != nil {
		return store.SessionEvent{}, false, err
	}
	if !isStoredEvent(row.ContentEncoding, existing, event) {
		return store.SessionEvent{}, false, fmt.Errorf("%w: %s", ErrEventIdentityCollision, event.ID)
	}
	// An equal identity proves the original bytes, also when the blob of the row is lost.
	existing.Content = event.Content
	return existing, true, nil
}

// isStoredEvent compares an event with the stored form of a row. The references of a row identify
// the original bytes. Its restored text does not, because it can hold the notice of a lost blob.
func isStoredEvent(encoding int64, stored, candidate store.SessionEvent) bool {
	if encoding == contentReferenced {
		literals := longEventLiterals(candidate.Type, candidate.Content)
		if len(literals) == 0 {
			// Text that already looks like a reference is not the content that the reference replaced.
			return false
		}
		candidate.Content = referenceContentLiterals(candidate.Content, literals)
	}
	return sessionEventsHaveIdenticalIdentity(stored, candidate)
}

func checkReplyAnswer(ctx context.Context, db projectionDB, event store.SessionEvent) error {
	var reply store.SessionReplySent
	if err := json.Unmarshal([]byte(event.Content), &reply); err != nil {
		return fmt.Errorf("store: decode reply marker: %w", err)
	}
	entry, found, err := (projectionSQLResolver{db: db}).ReplySourceEntryIdentity(ctx, reply.AnswerID)
	if err != nil {
		return err
	}
	if !found || entry.Kind != transcript.EntryKindAssistant || entry.TurnID != event.TurnID {
		return store.ErrReplyAnswerGone
	}
	return nil
}

func (s *SessionDB) prepareTranscriptEntries(
	ctx context.Context, db projectionDB, projector *transcript.Projector, nextSequence int64,
	affected map[string]struct{}, assigned map[string][]store.SessionEvent,
	assignedDecoded map[string][]*transcript.DecodedEvent,
) ([]preparedTranscriptEntry, error) {
	identities := make([]transcript.EntryIdentity, 0, len(affected))
	for key := range affected {
		identity, ok := projector.Identity(key)
		if !ok {
			return nil, fmt.Errorf("%w: missing affected identity %q", transcript.ErrProjectionCorrupt, key)
		}
		identities = append(identities, identity)
	}
	slices.SortFunc(identities, func(a, b transcript.EntryIdentity) int {
		return cmp.Compare(a.StartSequence, b.StartSequence)
	})
	entries := make([]preparedTranscriptEntry, 0, len(identities))
	reserved := make(map[string]struct{})
	for _, identity := range identities {
		candidate := identity
		if candidate.MessageID == "" {
			candidate.MessageID = candidate.BaseMessageID
		}
		entry, err := s.prepareAssignedEntry(
			ctx, db, projector.State().Generation, nextSequence, candidate,
			assigned[identity.Key], assignedDecoded[identity.Key], projector.Decisions(identity.Key),
		)
		if err != nil {
			return nil, err
		}
		// A provisional row can still acquire its first visible message here.
		entry.published = identity.MessageID != ""
		if entry.row.MessageJson.Valid && identity.MessageID == "" {
			identity.MessageID, err = allocateProjectionMessageID(
				ctx,
				db,
				identity.Key,
				identity.BaseMessageID,
				reserved,
			)
			if err != nil {
				return nil, err
			}
			if identity.MessageID != candidate.MessageID {
				entry, err = s.prepareAssignedEntry(
					ctx,
					db,
					projector.State().Generation,
					nextSequence,
					identity,
					assigned[identity.Key],
					assignedDecoded[identity.Key], projector.Decisions(identity.Key),
				)
				if err != nil {
					return nil, err
				}
			}
		}
		if identity.MessageID != "" {
			reserved[identity.MessageID] = struct{}{}
		}
		entry.row.MessageID = identity.MessageID
		entries = append(entries, entry)
	}
	return entries, nil
}

func (s *SessionDB) prepareAssignedEntry(
	ctx context.Context, db projectionDB, generation int64, nextSequence int64,
	identity transcript.EntryIdentity, added []store.SessionEvent, addedDecoded []*transcript.DecodedEvent,
	decisions []transcript.ToolDecision,
) (preparedTranscriptEntry, error) {
	if identity.Kind == transcript.EntryKindAssistant || identity.Kind == transcript.EntryKindComponent {
		entry, count, parts, err := s.prepareFoldedEntry(
			ctx, db, generation, nextSequence, identity, added, addedDecoded, decisions,
		)
		if err != nil {
			return preparedTranscriptEntry{}, err
		}
		row, err := prepareProjectionEntry(&s.projectionEncoder, identity, entry)
		row.PartCount = int64(count)
		return preparedTranscriptEntry{row: row, parts: parts}, err
	}
	if identity.Kind == transcript.EntryKindSurface {
		entry, err := s.prepareSurfaceEntry(ctx, db, generation, nextSequence, identity, added)
		if err != nil {
			return preparedTranscriptEntry{}, err
		}
		row, err := prepareProjectionEntry(&s.projectionEncoder, identity, entry)
		return preparedTranscriptEntry{row: row}, err
	}
	events, err := loadAssignedEvents(ctx, db, s.owner.SessionID, identity.Key)
	if err != nil {
		return preparedTranscriptEntry{}, err
	}
	entry, err := transcript.ProjectAssignedEntry(append(events, added...), identity)
	if err != nil {
		return preparedTranscriptEntry{}, fmt.Errorf("store: prepare transcript entry %q: %w", identity.Key, err)
	}
	row, err := prepareProjectionEntry(&s.projectionEncoder, identity, entry)
	return preparedTranscriptEntry{row: row}, err
}

// A plain append preserves the published message ID and turn index.
func (entry *preparedTranscriptEntry) write(ctx context.Context, queries *sqlcgen.Queries, plainAppend bool) error {
	if !plainAppend || !entry.published {
		return queries.UpsertTranscriptEntry(ctx, entry.row)
	}
	row := &entry.row
	n, err := queries.UpdateTranscriptEntryContents(ctx, sqlcgen.UpdateTranscriptEntryContentsParams{
		EntryKey:        row.EntryKey,
		UpdatedSequence: row.UpdatedSequence,
		Complete:        row.Complete,
		MessageJson:     row.MessageJson,
		EventType:       row.EventType,
		MarkerJson:      row.MarkerJson,
		PartCount:       row.PartCount,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("%w: updated %d rows for published entry", transcript.ErrProjectionCorrupt, n)
	}
	return nil
}

func (s *SessionDB) commitTranscriptWrite(ctx context.Context, plan transcriptWritePlan) error {
	return store.ExecuteWriteOperation(
		ctx,
		s.db,
		"append session events and transcript",
		func(ctx context.Context, tx *store.WriteTx) error {
			state, next, err := loadTranscriptWriteHead(ctx, tx)
			if err != nil {
				return err
			}
			if state != plan.before || next != plan.nextSequence {
				return errTranscriptChanged
			}
			queries := sqlcgen.New(tx)
			if plan.mutate != nil {
				if err := plan.mutate(ctx, queries); err != nil {
					return err
				}
			}
			for _, blob := range plan.blobs {
				if err := queries.InsertContentBlob(ctx, blob); err != nil {
					return fmt.Errorf("store: insert content blob: %w", err)
				}
			}
			for i, event := range plan.events {
				if err := insertSessionEvent(ctx, queries, event, plan.contents[i], plan.entryKeys[i]); err != nil {
					return err
				}
			}
			for _, entry := range plan.entries {
				if err := entry.write(ctx, queries, plan.mutate == nil); err != nil {
					return fmt.Errorf("store: write prepared transcript entry %q: %w", entry.row.EntryKey, err)
				}
				for _, part := range entry.parts {
					if err := queries.UpsertTranscriptEntryPart(ctx, part); err != nil {
						return fmt.Errorf("store: write part of transcript entry %q: %w", entry.row.EntryKey, err)
					}
				}
			}
			for toolKey, entryKey := range plan.toolRoutes {
				if err := queries.UpsertTranscriptToolRoute(ctx, sqlcgen.UpsertTranscriptToolRouteParams{
					ToolKey: toolKey, EntryKey: entryKey,
				}); err != nil {
					return fmt.Errorf("store: upsert transcript tool route %q: %w", toolKey, err)
				}
			}
			// A related mutation may have changed the routing state independently.
			if plan.mutate == nil && plan.before == plan.after {
				return nil
			}
			return persistProjectionState(ctx, tx, plan.after)
		},
	)
}
