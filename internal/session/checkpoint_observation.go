package session

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
)

// Keep the local cause and omit the filenames from filesystem errors.
func checkpointLogError(err error) string {
	if err == nil {
		return ""
	}
	if path, ok := errors.AsType[*os.PathError](err); ok {
		err = path.Err
	} else if link, ok := errors.AsType[*os.LinkError](err); ok {
		err = link.Err
	}
	return diagnostics.RedactAndBound(err.Error(), 512)
}

func checkpointOutcome(reason string) string {
	switch reason {
	case "":
		return telemetry.OutcomeOK
	case checkpointCaptureTimeout:
		return telemetry.CheckpointTimeout
	case checkpointDisabled,
		"user_scope",
		"managed_session",
		checkpointSharedWorkspace,
		"not_git_repo",
		"broad_directory":
		return telemetry.CheckpointSkipped
	default:
		return telemetry.OutcomeError
	}
}

func (m *Manager) logCapture(
	ctx context.Context,
	c *turnCheckpoint,
	row store.SessionCheckpoint,
	phase string,
	start time.Time,
	reason string,
	cause error,
) {
	end := time.Now()
	m.checkpoints.recordCapture(c.root, m.now(), reason, c.stats.QueueExpired || c.stats.Queue > 0)
	outcome := checkpointOutcome(reason)
	d := telemetry.CheckpointDurations{
		Prepare: end.Sub(start), Lock: c.stats.Lock, Discovery: c.stats.Discovery, Seed: c.stats.Seed,
		Inventory: c.stats.Inventory, Tree: c.stats.Tree, Pin: c.stats.Pin, Total: end.Sub(start),
	}
	if !c.shadowStart.IsZero() {
		d.Prepare = c.shadowStart.Sub(start)
		d.Finalize = end.Sub(c.shadowEnd)
	}
	telemetry.RecordCheckpointCapture(ctx, outcome, d)
	logger := m.logger.With(
		"session_id", c.session.ID, "message_id", row.MessageID, "phase", phase, "outcome", outcome,
		"duration_ms", d.Total.Milliseconds(), "prepare_ms", d.Prepare.Milliseconds(),
		"lock_ms", d.Lock.Milliseconds(), "queue_ms", c.stats.Queue.Milliseconds(),
		"discovery_ms", d.Discovery.Milliseconds(),
		"seed_ms", d.Seed.Milliseconds(), "inventory_ms", d.Inventory.Milliseconds(),
		"tree_ms", d.Tree.Milliseconds(), "tree_reused", c.stats.Reused,
		"pin_ms", d.Pin.Milliseconds(), "finalize_ms", d.Finalize.Milliseconds(),
	)
	if reason != "" {
		level := slog.LevelInfo
		if reason == "projection_unavailable" || reason == checkpointStorageFailed {
			level = slog.LevelWarn
		}
		logger.Log(
			ctx,
			level,
			checkpointCaptureDegraded,
			"reason",
			reason,
			"error",
			checkpointLogError(cause),
			"error_type",
			telemetry.Classify(cause),
		)
		return
	}
	logger.InfoContext(
		ctx,
		"session.checkpoint.captured",
		"files_changed",
		row.FilesChanged,
		"skipped_count",
		c.stats.SkippedCount,
	)
}

const checkpointHealthWindow = 15 * time.Minute

type checkpointHealth struct {
	recent [20]struct {
		at     time.Time
		failed bool
	}
	next int
}

func (h *checkpointHealth) record(now time.Time, reason string) {
	outcome := checkpointOutcome(reason)
	if outcome == telemetry.CheckpointSkipped {
		return
	}
	h.recent[h.next].at = now
	h.recent[h.next].failed = outcome != telemetry.OutcomeOK
	h.next = (h.next + 1) % len(h.recent)
}

// CheckpointCaptureCounts reports aggregate attempts without retaining checkout or session identities.
func (m *Manager) CheckpointCaptureCounts() (attempts, failures int) {
	c := m.checkpoints
	if c == nil {
		return 0, 0
	}
	cutoff := m.now().Add(-checkpointHealthWindow)
	c.captureMu.Lock()
	defer c.captureMu.Unlock()
	for _, sample := range &c.health.recent {
		if sample.at.After(cutoff) {
			attempts++
			if sample.failed {
				failures++
			}
		}
	}
	return attempts, failures
}
