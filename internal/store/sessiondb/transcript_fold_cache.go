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
type cachedTranscriptFold struct {
	fold            *transcript.EntryFold
	verifiedThrough int64
}

type transcriptFoldCache struct {
	generation            int64
	lastCommittedSequence int64
	folds                 []cachedTranscriptFold
	staged                []*transcript.EntryFold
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

func (c *transcriptFoldCache) stage(fold *transcript.EntryFold) {
	// Preparation visits each entry once (an ID retry immediately follows
	// its candidate). Only the newest folds can survive commitAt.
	if len(c.staged) < maxCachedTranscriptFolds {
		c.staged = append(c.staged, nil)
	}
	copy(c.staged[1:], c.staged)
	c.staged[0] = fold
}

func takeMatchingStagedFold(folds *[]*transcript.EntryFold, identity transcript.EntryIdentity) *transcript.EntryFold {
	for index, fold := range *folds {
		if fold.Matches(identity) {
			*folds = slices.Delete(*folds, index, index+1)
			return fold
		}
	}
	return nil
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
	var err error
	fold := s.transcriptFolds.takeVerified(generation, nextSequence, identity)
	useDecoded := len(addedDecoded) == len(added)
	if fold == nil {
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

// A second writer can settle a call through an event assigned to another entry.
// Rebuild from the durable projection when the local event tail cannot prove freshness.
func (c *transcriptFoldCache) takeVerified(
	generation, nextSequence int64, identity transcript.EntryIdentity,
) *transcript.EntryFold {
	entry, ok := c.take(generation, identity)
	if !ok || entry.verifiedThrough == 0 || entry.verifiedThrough != nextSequence-1 {
		return nil
	}
	return entry.fold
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
