package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/transcript"
)

// maxCachedTranscriptFolds bounds retained builders per session. Appends almost
// always extend the active assistant entry; the second slot absorbs late tool
// results routed to the entry the active one replaced.
const maxCachedTranscriptFolds = 2

// transcriptFoldCache keeps incremental assistant-entry reductions between
// appends. It is owned by the session writer goroutine and needs no lock.
// Folds touched by a write attempt are staged and published only after that
// transaction commits; a fold taken by a failed attempt is discarded. Reuse is
// also fenced by generation, which changes atomically on archive, clear, and rewind.
// cachedTranscriptFold holds one cached entry reduction with the sequence it
// was verified through.
type cachedTranscriptFold struct {
	fold            transcript.EntryFolder
	verifiedThrough int64
}

type transcriptFoldCache struct {
	generation            int64
	lastCommittedSequence int64
	folds                 []cachedTranscriptFold
	staged                []transcript.EntryFolder
}

func (c *transcriptFoldCache) reset() {
	c.generation = 0
	c.lastCommittedSequence = 0
	c.folds = nil
	c.staged = nil
}

// begin starts one write attempt, dropping folds staged by a failed attempt.
func (c *transcriptFoldCache) begin() {
	c.staged = nil
}

// abort discards staged folds and clears the sequential-commit fast path after an aborted write.
func (c *transcriptFoldCache) abort() {
	c.staged = nil
	c.lastCommittedSequence = 0
	for i := range c.folds {
		c.folds[i].verifiedThrough = 0
	}
}

// commit publishes the folds staged by the committed write without updating sequence tracking.
func (c *transcriptFoldCache) commit() {
	c.commitAt(c.generation, 0, 0)
}

// commitAt publishes the folds staged by the committed write and records its committed sequence range.
// Untouched folds advance their verified prefix only when no external sequence gap occurred since
// their previously verified sequence, preventing stale reuse after interleaved multi-handle writes.
func (c *transcriptFoldCache) commitAt(generation int64, firstSequence int64, lastSequence int64) {
	prevLastCommitted := c.lastCommittedSequence
	contiguous := c.generation == generation &&
		prevLastCommitted > 0 &&
		firstSequence == prevLastCommitted+1 &&
		lastSequence >= firstSequence
	if c.generation != generation {
		c.folds = nil
		c.generation = generation
	}
	if contiguous {
		for i := range c.folds {
			if c.folds[i].verifiedThrough == prevLastCommitted {
				c.folds[i].verifiedThrough = lastSequence
			}
		}
	}
	c.lastCommittedSequence = max(lastSequence, 0)
	stagedVerified := max(lastSequence, 0)
	nextFolds := make([]cachedTranscriptFold, 0, min(len(c.staged)+len(c.folds), maxCachedTranscriptFolds))
	for _, fold := range c.staged {
		if len(nextFolds) >= maxCachedTranscriptFolds {
			break
		}
		nextFolds = append(nextFolds, cachedTranscriptFold{
			fold:            fold,
			verifiedThrough: stagedVerified,
		})
	}
	for _, entry := range c.folds {
		if len(nextFolds) >= maxCachedTranscriptFolds {
			break
		}
		nextFolds = append(nextFolds, entry)
	}
	c.folds = nextFolds
	c.staged = nil
}

func (c *transcriptFoldCache) take(
	generation int64,
	identity transcript.EntryIdentity,
) (cachedTranscriptFold, bool) {
	if c.generation != generation {
		c.reset()
		c.generation = generation
		return cachedTranscriptFold{}, false
	}
	if fold := takeMatchingStagedFold(&c.staged, identity); fold != nil {
		return cachedTranscriptFold{fold: fold}, true
	}
	return takeMatchingCachedFold(&c.folds, identity)
}

func (c *transcriptFoldCache) stage(fold transcript.EntryFolder) {
	// Preparation visits each entry once (an ID retry immediately follows
	// its candidate). Only the newest folds can survive commitAt.
	c.staged = append([]transcript.EntryFolder{fold}, c.staged...)
	if len(c.staged) > maxCachedTranscriptFolds {
		c.staged = c.staged[:maxCachedTranscriptFolds]
	}
}

// holdsSurfaceFold reports whether the cache keeps an incremental surface fold.
func (c *transcriptFoldCache) holdsSurfaceFold() bool {
	for _, fold := range c.folds {
		if _, ok := fold.fold.(*transcript.SurfaceFold); ok {
			return true
		}
	}
	return false
}

func takeMatchingStagedFold(
	folds *[]transcript.EntryFolder,
	identity transcript.EntryIdentity,
) transcript.EntryFolder {
	for index, fold := range *folds {
		if fold.Matches(identity) {
			*folds = slices.Delete(*folds, index, index+1)
			return fold
		}
	}
	return nil
}

// storedToolDecisions reads the durable tool outcomes of one entry. A refusal saved
// by another handle belongs to the tool it settled, so the reused fold takes it again.
func (s *SessionDB) storedToolDecisions(
	ctx context.Context,
	tx projectionDB,
	identity transcript.EntryIdentity,
) []transcript.ToolDecision {
	terminal, err := terminalTools(ctx, tx, identity.Key)
	if err != nil {
		return nil
	}
	decisions := make([]transcript.ToolDecision, 0, len(terminal))
	for _, tool := range terminal {
		outcome := toolmeta.ToolOutcome(tool.Outcome)
		switch outcome {
		case toolmeta.OutcomeDeclined, toolmeta.OutcomeTimedOut, toolmeta.OutcomeCanceled:
			decisions = append(decisions, transcript.ToolDecision{CallID: tool.CallID, Outcome: outcome})
		}
	}
	return decisions
}

func takeMatchingCachedFold(
	folds *[]cachedTranscriptFold,
	identity transcript.EntryIdentity,
) (cachedTranscriptFold, bool) {
	for index, entry := range *folds {
		if entry.fold.Matches(identity) {
			*folds = slices.Delete(*folds, index, index+1)
			return entry, true
		}
	}
	return cachedTranscriptFold{}, false
}

func (s *SessionDB) prepareFoldedEntry(
	ctx context.Context,
	tx projectionDB,
	generation int64,
	nextSequence int64,
	identity transcript.EntryIdentity,
	added []store.SessionEvent,
	addedDecoded []*transcript.DecodedEvent,
	decisions []transcript.ToolDecision,
) (*transcript.Entry, int, []sqlcgen.UpsertTranscriptEntryPartParams, error) {
	cached, err := s.extendCachedFold(ctx, tx, generation, nextSequence, identity)
	if err != nil {
		return nil, 0, nil, err
	}
	fold, ok := cached.fold.(*transcript.EntryFold)
	useDecoded := len(addedDecoded) == len(added)
	if ok && fold != nil && cached.verifiedThrough != nextSequence-1 {
		// Another handle wrote to this entry since the fold was verified, so it may
		// miss a permission refusal: the receipt can be assigned to another entry.
		// The stored outcomes are read again before a later result overwrites the
		// saved refusal. A verified fold keeps its decisions: the scan would repeat
		// on every append of a growing turn.
		decisions = append(decisions, s.storedToolDecisions(ctx, tx, identity)...)
	}
	if !ok || fold == nil {
		if identity.StartSequence < nextSequence {
			// Assigned events omit split receipts. Recover their durable outcomes after eviction or reopen.
			terminal, err := terminalTools(ctx, tx, identity.Key)
			if err != nil {
				return nil, 0, nil, err
			}
			for _, tool := range terminal {
				outcome := toolmeta.ToolOutcome(tool.Outcome)
				switch outcome {
				case toolmeta.OutcomeDeclined, toolmeta.OutcomeTimedOut, toolmeta.OutcomeCanceled:
					decisions = append(decisions, transcript.ToolDecision{CallID: tool.CallID, Outcome: outcome})
				}
			}
		}
		var merged []store.SessionEvent
		fold, merged, err = s.restorePartFold(ctx, tx, identity, added)
		if err != nil {
			return nil, 0, nil, err
		}
		if len(merged) != len(added) {
			useDecoded = false
			added = merged
		}
	}
	var changes []transcript.ProjectedPartChange
	if useDecoded {
		changes, err = fold.AppendDecodedPartChanges(addedDecoded, decisions...)
	} else {
		changes, err = fold.AppendPartChanges(added, decisions...)
	}
	if err != nil {
		return nil, 0, nil, fmt.Errorf("store: extend prepared transcript entry %q: %w", identity.Key, err)
	}
	s.transcriptFolds.stage(fold)
	message, count := fold.PartHeader()
	if count == 0 {
		return nil, 0, nil, nil
	}
	parts, err := prepareProjectionParts(identity.Key, identity.UpdatedSequence, changes)
	return &transcript.Entry{Message: message}, count, parts, err
}

// prepareSurfaceEntry folds a surface entry incrementally. A surface update
// folds only the durable messages that arrived since the last one, instead of
// re-folding the whole revision history.
func (s *SessionDB) prepareSurfaceEntry(
	ctx context.Context,
	tx projectionDB,
	generation int64,
	nextSequence int64,
	identity transcript.EntryIdentity,
	added []store.SessionEvent,
) (*transcript.Entry, error) {
	cached, err := s.extendCachedFold(ctx, tx, generation, nextSequence, identity)
	if err != nil {
		return nil, err
	}
	fold, ok := cached.fold.(*transcript.SurfaceFold)
	if !ok || fold == nil {
		// A cache miss rebuilds the fold from the durable history of the entry
		// and folds the appended messages with it.
		fold, err = s.restoreSurfaceFold(ctx, tx, identity, added)
		if err != nil {
			return nil, err
		}
	} else if err := fold.Append(added); err != nil {
		return nil, fmt.Errorf("store: extend surface transcript entry %q: %w", identity.Key, err)
	}
	s.transcriptFolds.stage(fold)
	entry, err := fold.Render(identity)
	if err != nil {
		return nil, fmt.Errorf("store: prepare surface transcript entry %q: %w", identity.Key, err)
	}
	return entry, nil
}

func (s *SessionDB) extendCachedFold(
	ctx context.Context,
	tx projectionDB,
	generation int64,
	nextSequence int64,
	identity transcript.EntryIdentity,
) (cachedTranscriptFold, error) {
	entry, ok := s.transcriptFolds.take(generation, identity)
	if !ok || entry.fold == nil {
		return cachedTranscriptFold{}, nil
	}
	// When this specific fold is already verified through nextSequence-1 in this generation,
	// no external handle could have appended missed events for its entry.
	if entry.verifiedThrough > 0 && entry.verifiedThrough == nextSequence-1 {
		return entry, nil
	}
	fold := entry.fold
	queries := sqlcgen.New(tx)
	rows, err := queries.ListEventsForTranscriptEntryAfter(ctx, sqlcgen.ListEventsForTranscriptEntryAfterParams{
		TranscriptEntryKey: identity.Key,
		AfterSequence:      fold.LastSequence(),
	})
	if err != nil {
		return cachedTranscriptFold{}, fmt.Errorf(
			"store: query new events for transcript entry %q: %w",
			identity.Key,
			err,
		)
	}
	tail := make([]store.SessionEvent, 0, len(rows))
	for _, row := range rows {
		event, err := sessionEventFromSQLC(
			row.ID, row.Sequence, row.TurnID, row.Type, row.AgentName,
			row.Content, row.Archived, row.Timestamp, s.owner.SessionID,
		)
		if err != nil {
			return cachedTranscriptFold{}, err
		}
		tail = append(tail, event)
	}
	if err := fold.Append(tail); err != nil {
		return cachedTranscriptFold{}, nil
	}
	return entry, nil
}

// restoreSurfaceFold rebuilds a surface fold from the durable history of its
// entry, so a cache miss folds the same messages the live path folded.
func (s *SessionDB) restoreSurfaceFold(
	ctx context.Context,
	tx projectionDB,
	identity transcript.EntryIdentity,
	added []store.SessionEvent,
) (*transcript.SurfaceFold, error) {
	fold, err := transcript.NewSurfaceFold(identity)
	if err != nil {
		return nil, fmt.Errorf("store: start surface transcript entry %q: %w", identity.Key, err)
	}
	events, err := loadAssignedEvents(ctx, tx, s.owner.SessionID, identity.Key)
	if err != nil {
		return nil, err
	}
	if err := fold.Append(append(events, added...)); err != nil {
		return nil, fmt.Errorf("store: restore surface transcript entry %q: %w", identity.Key, err)
	}
	return fold, nil
}

func (s *SessionDB) restorePartFold(
	ctx context.Context,
	tx projectionDB,
	identity transcript.EntryIdentity,
	added []store.SessionEvent,
) (*transcript.EntryFold, []store.SessionEvent, error) {
	fold, err := transcript.NewEntryPartFold(identity)
	if err != nil {
		return nil, nil, fmt.Errorf("store: start transcript entry %q: %w", identity.Key, err)
	}
	count, err := sqlcgen.New(tx).GetTranscriptEntryPartCount(ctx, identity.Key)
	if errors.Is(err, sql.ErrNoRows) {
		return fold, added, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("store: read transcript entry %q part count: %w", identity.Key, err)
	}
	events, err := loadAssignedEvents(ctx, tx, s.owner.SessionID, identity.Key)
	if err != nil {
		return nil, nil, err
	}
	// An inline snapshot needs its full set of part rows on the first new write.
	if count == 0 {
		return fold, append(events, added...), nil
	}
	if err := fold.Append(events); err != nil {
		return nil, nil, fmt.Errorf("store: restore transcript entry %q: %w", identity.Key, err)
	}
	return fold, added, nil
}

func terminalTools(ctx context.Context, db projectionDB, key string) ([]sqlcgen.ListTranscriptTerminalToolsRow, error) {
	return sqlcgen.New(db).ListTranscriptTerminalTools(ctx, sqlcgen.ListTranscriptTerminalToolsParams{
		EntryKey: key, HeaderField: partHeaderField,
	})
}

func (r projectionSQLResolver) ToolSettled(ctx context.Context, key, callID string) (bool, error) {
	rows, err := terminalTools(ctx, r.db, key)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.CallID == callID {
			return true, nil
		}
	}
	return false, nil
}
