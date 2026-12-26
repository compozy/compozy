package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

const (
	statusUnavailable          = "unavailable"
	checkpointFileReady        = "ready"
	checkpointFilesFailed      = "failed"
	checkpointFilesUnavailable = "files_unavailable"
	checkpointCaptureDegraded  = "session.checkpoint.capture_degraded"
)

type CheckpointDependencies struct {
	Config config.SessionCheckpointsConfig
	// ProbeBudget caps each baseline after a timeout. Nonpositive values use 500 ms.
	ProbeBudget time.Duration
	// ProbeWindow sets how long the checkout uses the reduced budget. Nonpositive values use 30 seconds.
	ProbeWindow   time.Duration
	Reservations  CheckoutReservationRegistry
	History       store.CheckoutHistory
	Recovery      store.CheckoutRecoveryRepository
	LiveProcesses func(context.Context) (sessionprocess.Snapshot, error)
}

type checkpointServices struct {
	probeBudget time.Duration
	probeWindow time.Duration
	captureMu   sync.Mutex
	capturing   map[string]int
	slowUntil   map[string]time.Time
	// settling holds the ended turns whose files are not on record yet.
	settling map[*turnCheckpoint]chan struct{}
	sweep    *sessioncheckpoint.RefOwners
	// emptySessions belongs to the one active retention pass.
	emptySessions map[string]store.SessionFilesStamp
	settings      atomic.Pointer[config.SessionCheckpointsConfig]
	shadow        *sessioncheckpoint.Store
	reservations  CheckoutReservationRegistry
	history       store.CheckoutHistory
	recovery      store.CheckoutRecoveryRepository
	liveProcesses func(context.Context) (sessionprocess.Snapshot, error)
}

func WithSessionCheckpoints(d CheckpointDependencies) Option {
	if d.ProbeBudget <= 0 {
		d.ProbeBudget = checkpointProbeBudget
	}
	if d.ProbeWindow <= 0 {
		d.ProbeWindow = checkpointProbeWindow
	}
	return func(m *Manager) {
		if d.Reservations == nil {
			d.Reservations = NewCheckoutReservationRegistry()
		}
		m.checkpoints = &checkpointServices{
			shadow:        sessioncheckpoint.NewStore(m.homePaths.CheckpointsDir),
			probeBudget:   d.ProbeBudget,
			probeWindow:   d.ProbeWindow,
			reservations:  d.Reservations,
			history:       d.History,
			recovery:      d.Recovery,
			liveProcesses: d.LiveProcesses,
		}
		m.checkpoints.settings.Store(&d.Config)
	}
}

func (m *Manager) SetSessionCheckpoints(cfg config.SessionCheckpointsConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if m.checkpoints == nil {
		return errors.New("session: checkpoint storage is unavailable")
	}
	m.checkpoints.settings.Store(&cfg)
	return nil
}

func checkpointOptions(cfg *config.SessionCheckpointsConfig) sessioncheckpoint.CaptureOptions {
	return sessioncheckpoint.CaptureOptions{
		Timeout:               cfg.CaptureTimeout,
		MaxUntrackedFileBytes: cfg.MaxUntrackedFileBytes,
	}
}

type turnCheckpoint struct {
	once    sync.Once
	release func()
	session *Session
	root    string
	turnID  string
	row     store.SessionCheckpoint
	options sessioncheckpoint.CaptureOptions
	stats   sessioncheckpoint.CaptureStats
}

func (m *Manager) reserveTurnCheckout(ctx context.Context, s *Session, turn *promptTurnDispatchState) error {
	if m.checkpoints == nil {
		return nil
	}
	meta := s.Meta()
	cwd := meta.CWDValue()
	if cwd == "" {
		return nil
	}
	root, err := checkoutPath(cwd)
	if err != nil {
		return err
	}
	// Each turn that can write files passes here. The files of the previous turn must be on record
	// before this turn can change them.
	if err := m.awaitTurnRecord(ctx, s.ID); err != nil {
		return err
	}
	release, err := m.enterCheckout(ctx, cwd)
	if err != nil {
		return err
	}
	endCapture := m.checkpoints.trackCapture(s.ID)
	finish, err := m.beginCheckoutTurn(ctx, s.ID, cwd)
	if err != nil {
		endCapture()
		release()
		return err
	}
	turn.checkpoint = &turnCheckpoint{
		release: func() {
			defer release()
			defer endCapture()
			finish()
		},
		session: s,
		root:    root,
		turnID:  turn.turnID,
		options: checkpointOptions(m.checkpoints.settings.Load()),
	}
	return nil
}

func (m *Manager) captureTurnCheckpoint(ctx context.Context, turn *promptTurnDispatchState, req *promptRequest) {
	c := turn.checkpoint
	if c == nil || turn.managed != nil || req.turnSource == TurnSourceSynthetic ||
		req.delivery != PromptDeliveryNormal {
		return
	}
	s := c.session
	repo, ok := s.recorderHandle().(store.CheckpointRepository)
	if !ok {
		return
	}
	start := time.Now()
	budget := m.checkpoints.baselineBudget(c.root, m.now(), c.options.Timeout)
	capture, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	row, found, err := repo.CheckpointForTurn(capture, c.turnID)
	if err != nil || !found {
		if errors.Is(capture.Err(), context.DeadlineExceeded) {
			m.checkpoints.recordCapture(c.root, m.now(), checkpointCaptureTimeout)
		}
		m.logger.WarnContext(
			ctx,
			checkpointCaptureDegraded,
			"session_id",
			s.ID,
			"turn_id",
			c.turnID,
			"phase",
			"baseline",
			"reason",
			"projection_unavailable",
			"error", err,
		)
		return
	}
	if row.BaselineTreeOID != "" || row.FileState == "pruned" {
		return
	}
	cause := m.captureBaseline(capture, c, &row)
	err = capture.Err()
	if err == nil {
		err = repo.SaveCheckpoint(capture, row)
	}
	if err != nil {
		if capture.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			m.logCapture(ctx, c, row, "baseline", start, checkpointCaptureTimeout, errors.Join(err, cause))
			m.queueCheckpointTimeout(ctx, repo, row)
			return
		}
		m.logger.WarnContext(
			ctx,
			checkpointCaptureDegraded,
			"session_id",
			s.ID,
			"message_id",
			row.MessageID,
			"phase",
			"baseline",
			"reason",
			"storage_failed",
			"error", err,
		)
		return
	}
	c.row = row
	m.logCapture(ctx, c, row, "baseline", start, row.UnavailableReason, cause)
	s.mu.Lock()
	s.currentCheckpoint = c
	s.mu.Unlock()
}

// A slow writer cannot extend the provider dispatch deadline. Queue a
// degraded snapshot behind any admitted save on the same session writer.
func (m *Manager) queueCheckpointTimeout(
	ctx context.Context,
	repo store.CheckpointRepository,
	row store.SessionCheckpoint,
) {
	failed := store.SessionCheckpoint{
		MessageID: row.MessageID, TurnID: row.TurnID, Sequence: row.Sequence,
		CreatedAt: row.CreatedAt, UpdatedAt: m.now().UTC(),
		FileState: checkpointFilesFailed, UnavailableReason: checkpointCaptureTimeout,
	}
	m.startTrackedPromptTask(func() {
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		if err := repo.SaveCheckpoint(persist, failed); err != nil {
			m.logger.WarnContext(
				persist,
				checkpointCaptureDegraded,
				"message_id",
				failed.MessageID,
				"reason",
				"storage_failed",
				"error", err,
			)
		}
	})
}

func (m *Manager) captureBaseline(capture context.Context, c *turnCheckpoint, row *store.SessionCheckpoint) error {
	var cause error
	s := c.session
	meta := s.Meta()
	row.FileState, row.UnavailableReason = statusUnavailable, ""
	row.SkippedPathsJSON, row.BaselineIgnoreRulesJSON, row.ChangedFilesJSON = "[]", "[]", "[]"
	row.CreatedAt = m.now().UTC()
	switch {
	case !m.checkpoints.settings.Load().Enabled:
		row.UnavailableReason = "disabled"
	case meta.WorkspaceID == "":
		row.UnavailableReason = "user_scope"
	case s.Info().Type != SessionTypeUser:
		row.UnavailableReason = "managed_session"
	default:
		if err := m.awaitCheckoutRecords(capture, c.root); err != nil {
			cause = fmt.Errorf("session: wait for previous checkout records: %w", err)
			row.FileState, row.UnavailableReason = checkpointFilesFailed, checkpointFailure(capture, err)
			break
		}
		row.CreatedAt = m.now().UTC()
		if blocked, err := m.baselineWriterConflict(capture, c, row.CreatedAt); err != nil {
			cause = fmt.Errorf("session: check writers before baseline capture: %w", err)
			row.FileState, row.UnavailableReason = checkpointFilesFailed, checkpointFailure(capture, err)
			break
		} else if blocked {
			row.CheckoutRoot, row.UnavailableReason = c.root, "shared_workspace"
			break
		}
		identity := captureCheckoutIdentity(capture, meta.CWDValue())
		result, captureErr := m.checkpoints.shadow.CaptureBaseline(
			capture,
			meta.CWDValue(),
			sessioncheckpoint.BaselineRef(s.ID, row.MessageID),
			c.options,
		)
		c.stats = result.Stats
		switch {
		case captureErr != nil:
			cause = fmt.Errorf("session: capture baseline tree: %w", captureErr)
			row.FileState, row.UnavailableReason = checkpointFilesFailed, checkpointFailure(capture, captureErr)
		case result.UnavailableReason != "":
			row.UnavailableReason = result.UnavailableReason
		default:
			if _, err := verifiedCheckpointIdentity(capture, result.CheckoutRoot, identity); err != nil {
				cause = fmt.Errorf("session: verify checkout identity after baseline capture: %w", err)
				row.UnavailableReason = "checkout_unavailable"
			} else if blocked, err := m.baselineWriterConflict(capture, c, row.CreatedAt); err != nil {
				cause = fmt.Errorf("session: check writers after baseline capture: %w", err)
				row.FileState, row.UnavailableReason = checkpointFilesFailed, checkpointFailure(capture, err)
			} else if blocked {
				row.UnavailableReason = "shared_workspace"
			} else {
				row.FileState = checkpointFileReady
				row.CheckoutIdentityJSON = identity
			}
			row.CheckoutRoot, row.HeadSHA = result.CheckoutRoot, result.HeadSHA
			row.BaselineTreeOID, row.BaselineRef = result.TreeOID, result.RefName
			row.SkippedPathsJSON = checkpointStrings(result.SkippedPaths)
			row.BaselineIgnoreRulesJSON = checkpointStrings(result.BaselineIgnoreRules)
		}
	}
	row.UpdatedAt = m.now().UTC()
	return cause
}

// Check before Git starts and again after it finishes. The interval includes writers that
// entered and left during capture. Restore also checks for changes after this fence.
func (m *Manager) baselineWriterConflict(ctx context.Context, c *turnCheckpoint, since time.Time) (bool, error) {
	if m.checkpoints.history == nil {
		return false, nil
	}
	rows, err := m.checkpoints.history.ListCheckoutActivity(ctx, since)
	if err != nil {
		return false, fmt.Errorf("session: read checkout activity: %w", err)
	}
	for _, row := range rows {
		if row.SessionID != c.session.ID && (row.WriterOpen || !row.ReadOnlyProven) &&
			CheckoutPathsOverlap(c.root, row.CheckoutRoot) {
			return true, nil
		}
	}
	return false, nil
}

func checkpointFailure(ctx context.Context, err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return checkpointCaptureTimeout
	}
	return "capture_failed"
}

func checkpointStrings(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	b, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(b)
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
	m.checkpoints.recordCapture(c.root, m.now(), reason)
	logger := m.logger.With(
		"session_id", c.session.ID, "message_id", row.MessageID, "phase", phase,
		"duration_ms", time.Since(start).Milliseconds(),
		"discovery_ms", c.stats.DiscoveryMS, "seed_ms", c.stats.SeedMS,
		"inventory_ms", c.stats.InventoryMS, "tree_ms", c.stats.TreeMS, "tree_reused", c.stats.Reused,
	)
	if reason != "" {
		logger.InfoContext(ctx, checkpointCaptureDegraded, "reason", reason, "error", cause)
		return
	}
	var skipped []string
	if err := json.Unmarshal([]byte(row.SkippedPathsJSON), &skipped); err != nil {
		return
	}
	logger.InfoContext(
		ctx,
		"session.checkpoint.captured",
		"files_changed",
		row.FilesChanged,
		"skipped_count",
		len(skipped),
	)
}

// recordTurnFiles pins the checkout at the end of a turn and counts the changes since its baseline.
func (m *Manager) recordTurnFiles(c *turnCheckpoint) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.fallbackLifecycleContext()), c.options.Timeout)
	defer cancel()
	c.stats = sessioncheckpoint.CaptureStats{}
	err := m.captureAfter(ctx, c)
	reason := ""
	if err != nil {
		reason = checkpointFailure(ctx, err)
	}
	m.logCapture(ctx, c, c.row, "after", start, reason, err)
}

func (m *Manager) captureAfter(ctx context.Context, c *turnCheckpoint) error {
	row := &c.row
	repo, ok := c.session.recorderHandle().(store.CheckpointRepository)
	if !ok {
		return errTranscriptProjectionUnavailable
	}
	if _, err := verifiedCheckpointIdentity(ctx, row.CheckoutRoot, row.CheckoutIdentityJSON); err != nil {
		return err
	}
	shadow := m.checkpoints.shadow
	result, err := shadow.CaptureAfter(
		ctx,
		row.CheckoutRoot,
		sessioncheckpoint.AfterRef(c.session.ID, row.MessageID),
		c.options,
	)
	c.stats = result.Stats
	if err != nil {
		return err
	}
	if result.TreeOID == "" || result.CheckoutRoot != row.CheckoutRoot {
		return ErrRewindCheckoutMismatch
	}
	if _, err := verifiedCheckpointIdentity(ctx, row.CheckoutRoot, row.CheckoutIdentityJSON); err != nil {
		return err
	}
	row.AfterTreeOID, row.AfterRef = result.TreeOID, result.RefName
	row.UpdatedAt = m.now().UTC()
	if err := repo.SaveCheckpoint(ctx, *row); err != nil {
		return err
	}
	stats, err := shadow.DiffTrees(ctx, row.CheckoutRoot, row.BaselineTreeOID, row.AfterTreeOID)
	if err != nil {
		return err
	}
	files, err := json.Marshal(stats.Files)
	if err != nil {
		return err
	}
	row.FilesChanged = int64(stats.FilesChanged)
	row.Insertions = int64(stats.Insertions)
	row.Deletions = int64(stats.Deletions)
	if len(stats.Files) > 0 {
		row.ChangedFilesJSON = string(files)
	}
	row.UpdatedAt = m.now().UTC()
	return repo.SaveCheckpoint(ctx, *row)
}
