package daemon

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	extractionAttempts      = 3
	extractionSourceTimeout = 24 * time.Hour
	extractionRetry         = 30 * time.Second
)

var errExtractionProvider = errors.New("extraction model call failed")

func (w *memoryUpkeep) warn(ctx context.Context, message, instanceID string, err error) {
	logger := w.logger
	if logger == nil {
		logger = slog.Default()
	}
	if instanceID != "" {
		logger = logger.With("instance_id", instanceID)
	}
	logger.WarnContext(ctx, message, "error", diagnostics.RedactAndBound(err.Error(), 2048))
}

func (w *memoryUpkeep) queue(
	ctx context.Context, owner memoryOwner, turn operatorTurn, memory, followUp bool,
) error {
	if err := persistExtraction(ctx, w.repo, owner, turn, memory, followUp); err != nil {
		return err
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return nil
}

func persistExtraction(
	ctx context.Context, repo *globaldb.InstanceRepo, owner memoryOwner, turn operatorTurn, memory, followUp bool,
) error {
	var extractors []string
	if memory {
		extractors = append(extractors, globaldb.ExtractMemory)
	}
	if followUp {
		extractors = append(extractors, globaldb.ExtractFollowUp)
	}
	if len(extractors) == 0 {
		return nil
	}
	return repo.EnqueueExtraction(ctx, globaldb.ExtractionTurn{
		InstanceID: owner.id, SessionID: turn.SessionID, TurnID: turn.TurnID,
		At: turn.At, Key: owner.key,
	}, extractors...)
}

// The wake signal only shortens the wait. Boot and timer ticks read the same durable state.
func (w *memoryUpkeep) runDue(ctx context.Context, now time.Time) time.Duration {
	batches, err := w.repo.PendingExtractions(ctx, memoryBatchSize)
	if err != nil {
		if ctx.Err() == nil {
			w.warn(ctx, "Could not read pending operator turns", "", err)
		}
		return extractionRetry
	}
	delay := 24 * time.Hour
	for _, batch := range batches {
		if ctx.Err() != nil {
			break
		}
		due := batch.RetryAt
		if due.IsZero() && batch.Extractor == globaldb.ExtractMemory && len(batch.Turns) < memoryBatchSize {
			due = batch.Turns[len(batch.Turns)-1].At.Add(memoryIdle)
		}
		if now.Before(due) {
			delay = min(delay, due.Sub(now))
			continue
		}
		delay = min(delay, w.processExtraction(ctx, batch, now))
	}
	return delay
}

func (w *memoryUpkeep) processExtraction(
	ctx context.Context, batch globaldb.ExtractionBatch, now time.Time,
) time.Duration {
	first := batch.Turns[0]
	instance, err := w.repo.Get(ctx, first.InstanceID)
	if err != nil {
		w.warn(ctx, "Could not read the extraction owner", first.InstanceID, err)
		return extractionRetry
	}
	if instance.ArchivedAt == nil && instance.State != instanceStateActive {
		return time.Minute
	}
	if batch.Extractor == globaldb.ExtractMemory && w.store == nil {
		return time.Minute
	}
	if instance.ArchivedAt == nil {
		err = w.extractBatch(ctx, &batch, now)
	}
	if ctx.Err() != nil {
		// Shutdown is not a failed model call. Leave this batch available on restart.
		return 0
	}
	var retryAt time.Time
	if err != nil {
		if !errors.Is(err, backgroundmodel.ErrDisabled) && !errors.Is(err, store.ErrDailyBudgetTurnBlocked) &&
			!errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) {
			message := "daemon: could not learn agent memory"
			if batch.Extractor == globaldb.ExtractFollowUp {
				message = "Follow-up extraction failed"
			}
			w.warn(ctx, message, first.InstanceID, err)
		}
		retryAt = extractionRetryAt(&batch, now, err)
	}
	if err := w.repo.FinishExtraction(ctx, batch, err == nil, retryAt); err != nil {
		w.warn(ctx, "Could not save the extraction result", first.InstanceID, err)
		return extractionRetry
	}
	if !retryAt.IsZero() {
		return retryAt.Sub(now)
	}
	// A later batch may already be due behind this one.
	return 0
}

// Only a rejected answer consumes the validation allowance. An outage can
// outlast any number of restarts without moving the cursor or exhausting it.
func extractionRetryAt(batch *globaldb.ExtractionBatch, now time.Time, err error) time.Time {
	switch {
	case errors.Is(err, session.ErrSessionNotFound),
		errors.Is(err, store.ErrSessionNotFound),
		errors.Is(err, agentmemory.ErrBudgetExceeded):
		return time.Time{}
	case errors.Is(err, store.ErrDailyBudgetTurnBlocked):
		return now.Add(time.Minute)
	case errors.Is(err, backgroundmodel.ErrInvalidResponse), errors.Is(err, agentmemory.ErrInvalidLearning),
		errors.Is(err, followups.ErrInvalid), errors.Is(err, followups.ErrQuoteMissing):
		batch.TransientFailures = 0
		batch.Attempts++
		if batch.Attempts >= extractionAttempts {
			return time.Time{}
		}
		return now.Add(extractionRetry << (batch.Attempts - 1))
	case errors.Is(err, errExtractionProvider) && !errors.Is(err, backgroundmodel.ErrDisabled):
		return now.Add(extractionBackoff(batch))
	default:
		// A recorder can lag the operator callback. Bound source and local failures
		// by the persisted turn time so restarting cannot extend the wait.
		deadline := batch.Turns[0].At.Add(extractionSourceTimeout)
		if !now.Before(deadline) {
			return time.Time{}
		}
		return now.Add(min(deadline.Sub(now), extractionBackoff(batch)))
	}
}

func extractionBackoff(batch *globaldb.ExtractionBatch) time.Duration {
	delay := extractionRetry
	for i := int64(0); i < batch.TransientFailures && delay < time.Hour; i++ {
		delay = min(delay*2, time.Hour)
	}
	if delay < time.Hour {
		batch.TransientFailures++
	}
	return delay
}

func (w *memoryUpkeep) extractBatch(ctx context.Context, batch *globaldb.ExtractionBatch, now time.Time) error {
	turns := make([]memoryTurn, 0, len(batch.Turns))
	for i, ref := range batch.Turns {
		turn, ok, err := w.read(ctx, ref.SessionID, ref.TurnID, ref.At)
		if err != nil {
			// Finish the readable prefix first. Never fail a neighboring turn
			// or advance its cursor because a different transcript disappeared.
			if i == 0 {
				batch.Turns = batch.Turns[:1]
				return err
			}
			batch.Turns = batch.Turns[:i]
			break
		}
		if !ok {
			continue
		}
		if batch.Extractor == globaldb.ExtractFollowUp {
			return w.followUp(ctx, ref.InstanceID, turn)
		}
		text := diagnostics.Redact(turn.Operator)
		turns = append(turns, memoryTurn{
			// A quota replay reads the input of its refused turn. One ID keeps one note, also after its removal.
			ID: cmp.Or(turn.InputTurnID, ref.TurnID), sessionID: ref.SessionID, Operator: text,
		})
	}
	if len(turns) == 0 {
		return nil
	}
	first := batch.Turns[0]
	if first.Key.Origin == "" {
		key, enabled, err := w.resolve(ctx, first.InstanceID)
		if err != nil || !enabled {
			return err
		}
		if err := w.repo.BindExtractionOrigin(ctx, batch, key); err != nil {
			return err
		}
		first.Key = key
	}
	return w.extract(ctx, memoryOwner{first.InstanceID, first.Key}, now, turns)
}

// Redact before truncation. The unabridged text remains the only valid source for a quote.
func memoryExcerpt(text string) string {
	const limit = 4000
	const gap = "\n[… omitted …]\n"
	chars := []rune(text)
	if len(chars) <= limit {
		return text
	}
	kept := limit - len([]rune(gap))
	head := kept / 2
	tail := kept - head
	return string(chars[:head]) + gap + string(chars[len(chars)-tail:])
}
