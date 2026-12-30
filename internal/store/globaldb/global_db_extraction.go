package globaldb

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	ExtractMemory   = "memory"
	ExtractFollowUp = "follow_up"
)

// ExtractionTurn references a transcript. Keep the original memory scope across catalog changes.
type ExtractionTurn struct {
	InstanceID, SessionID, TurnID string
	At                            time.Time
	Key                           agentmemory.Key
	seq                           int64
}

type ExtractionBatch struct {
	Extractor         string
	Turns             []ExtractionTurn
	Attempts          int64 // Invalid answers only.
	TransientFailures int64
	RetryAt           time.Time
}

func (r *InstanceRepo) EnqueueExtraction(ctx context.Context, turn ExtractionTurn, extractors ...string) error {
	return r.executeWriteQuery(ctx, "queue operator turn", func(ctx context.Context, q *sqlcgen.Queries) error {
		for _, extractor := range extractors {
			if err := q.EnqueueExtraction(ctx, sqlcgen.EnqueueExtractionParams{
				InstanceID: turn.InstanceID, Extractor: extractor,
				SessionID: turn.SessionID, TurnID: turn.TurnID, TurnAt: turn.At.UnixMilli(),
				ProfileID: turn.Key.ProfileID, Origin: turn.Key.Origin, AgentName: turn.Key.Agent,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// PendingExtractions reads one ordered batch per stream. A retry keeps its original batch.
func (r *InstanceRepo) PendingExtractions(ctx context.Context, memoryLimit int64) ([]ExtractionBatch, error) {
	streams, err := r.readQueries.ListExtractionStreams(ctx)
	if err != nil {
		return nil, err
	}
	batches := make([]ExtractionBatch, 0, len(streams))
	for _, stream := range streams {
		limit := int64(1)
		if stream.Extractor == ExtractMemory {
			limit = memoryLimit
		}
		rows, err := r.readQueries.ListExtractionBatch(ctx, sqlcgen.ListExtractionBatchParams{
			InstanceID: stream.InstanceID, Extractor: stream.Extractor, BatchSize: limit,
		})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			continue
		}
		first := rows[0]
		batch := ExtractionBatch{
			Extractor: stream.Extractor, Attempts: first.Attempts,
			TransientFailures: first.TransientFailures,
		}
		if first.NextAttemptAt != 0 {
			batch.RetryAt = time.UnixMilli(first.NextAttemptAt)
		}
		for _, row := range rows {
			key := agentmemory.Key{ProfileID: row.ProfileID, Origin: row.Origin, Agent: row.AgentName}
			if row.NextAttemptAt != first.NextAttemptAt || row.Attempts != first.Attempts ||
				row.TransientFailures != first.TransientFailures || (len(batch.Turns) > 0 && batch.Turns[0].Key != key) {
				break
			}
			batch.Turns = append(batch.Turns, ExtractionTurn{
				InstanceID: row.InstanceID, SessionID: row.SessionID, TurnID: row.TurnID,
				At: time.UnixMilli(row.TurnAt), Key: key, seq: row.Seq,
			})
		}
		batches = append(batches, batch)
	}
	return batches, nil
}

// FinishExtraction advances the cursor only when all writes succeeded. An exhausted
// batch retains its failed receipt so it cannot block the next operator turn.
func (r *InstanceRepo) FinishExtraction(
	ctx context.Context, batch ExtractionBatch, success bool, retryAt time.Time,
) error {
	if len(batch.Turns) == 0 || batch.Turns[0].seq <= 0 || batch.Turns[len(batch.Turns)-1].seq < batch.Turns[0].seq {
		return errors.New("store: invalid extraction batch")
	}
	last := batch.Turns[len(batch.Turns)-1]
	arg := sqlcgen.SetExtractionOutcomeParams{
		InstanceID: last.InstanceID, Extractor: batch.Extractor, FirstSeq: batch.Turns[0].seq, LastSeq: last.seq,
		Attempts: batch.Attempts, TransientFailures: batch.TransientFailures, State: "failed",
	}
	if success {
		arg.State = "complete"
	} else if !retryAt.IsZero() {
		arg.State = globalDBStatusPending
		arg.NextAttemptAt = retryAt.UnixMilli()
	}
	return r.executeWriteQuery(ctx, "save extraction result", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := q.SetExtractionOutcome(ctx, arg); err != nil || !success {
			return err
		}
		return q.AdvanceExtractionCursor(ctx, sqlcgen.AdvanceExtractionCursorParams{
			InstanceID: last.InstanceID, Extractor: batch.Extractor, LastSeq: last.seq,
			SessionID: last.SessionID, TurnID: last.TurnID,
		})
	})
}

func (r *InstanceRepo) ExtractionCursor(ctx context.Context, instanceID, extractor string) (string, string, error) {
	row, err := r.readQueries.GetExtractionCursor(ctx, sqlcgen.GetExtractionCursorParams{
		InstanceID: instanceID, Extractor: extractor,
	})
	return row.SessionID, row.TurnID, err
}

// BindExtractionOrigin fixes the first resolved memory scope before any model call.
func (r *InstanceRepo) BindExtractionOrigin(ctx context.Context, batch *ExtractionBatch, key agentmemory.Key) error {
	first := batch.Turns[0]
	return r.executeWriteQuery(ctx, "bind extraction origin", func(ctx context.Context, q *sqlcgen.Queries) error {
		n, err := q.BindExtractionOrigin(ctx, sqlcgen.BindExtractionOriginParams{
			Origin: key.Origin, InstanceID: first.InstanceID, ProfileID: key.ProfileID, AgentName: key.Agent,
			FirstSeq: first.seq, LastSeq: batch.Turns[len(batch.Turns)-1].seq,
		})
		if err != nil {
			return err
		}
		if n != int64(len(batch.Turns)) {
			return errors.New("store: extraction owner changed")
		}
		return nil
	})
}
