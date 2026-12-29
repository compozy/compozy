package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
)

const (
	checkpointDisabled         = "disabled"
	checkpointSharedWorkspace  = "shared_workspace"
	checkpointStorageFailed    = "storage_failed"
	statusUnavailable          = "unavailable"
	checkpointFileReady        = "ready"
	checkpointFilesFailed      = "failed"
	checkpointFilesUnavailable = "files_unavailable"
	checkpointCaptureDegraded  = "session.checkpoint.capture_degraded"
)

type CheckpointDependencies struct {
	Config config.SessionCheckpointsConfig
	// CaptureConcurrency limits simultaneous snapshots. Nonpositive values use the store default.
	CaptureConcurrency int
	// ProbeBudget caps each baseline after a timeout. Nonpositive values use 500 ms.
	ProbeBudget time.Duration
	// ProbeWindow sets how long the checkout uses the reduced budget. Nonpositive values use 30 seconds.
	ProbeWindow time.Duration
	// WriterCloseRetryDelays sets the delay before each retry. An empty slice uses the default schedule.
	WriterCloseRetryDelays []time.Duration

	Reservations  CheckoutReservationRegistry
	History       store.CheckoutHistory
	Recovery      store.CheckoutRecoveryRepository
	LiveProcesses func(context.Context) (sessionprocess.Snapshot, error)
}

type checkpointServices struct {
	probeBudget              time.Duration
	probeWindow              time.Duration
	writerCloseRetryDelays   []time.Duration
	writerCloseRetryLifetime func() (context.Context, context.CancelFunc)
	captureMu                sync.Mutex
	capturing                map[string]int
	slowUntil                map[string]time.Time
	health                   checkpointHealth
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
	delays := slices.Clone(d.WriterCloseRetryDelays)
	if len(delays) == 0 {
		delays = []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second}
	}
	return func(m *Manager) {
		if d.Reservations == nil {
			d.Reservations = NewCheckoutReservationRegistry()
		}
		m.checkpoints = &checkpointServices{
			shadow: sessioncheckpoint.NewStore(
				m.homePaths.CheckpointsDir, sessioncheckpoint.WithCaptureConcurrency(d.CaptureConcurrency),
			),
			probeBudget:            d.ProbeBudget,
			probeWindow:            d.ProbeWindow,
			writerCloseRetryDelays: delays,
			// Resolve the parent context after the manager applies all options.
			writerCloseRetryLifetime: sync.OnceValues(func() (context.Context, context.CancelFunc) {
				return context.WithCancel(m.fallbackLifecycleContext())
			}),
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
	once                   sync.Once
	release                func()
	session                *Session
	root                   string
	turnID                 string
	row                    store.SessionCheckpoint
	options                sessioncheckpoint.CaptureOptions
	stats                  sessioncheckpoint.CaptureStats
	shadowStart, shadowEnd time.Time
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
		reason := "projection_unavailable"
		if errors.Is(capture.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			reason = checkpointCaptureTimeout
		}
		m.logCapture(ctx, c, row, "baseline", start, reason, err)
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
		m.logCapture(ctx, c, row, "baseline", start, checkpointStorageFailed, err)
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
				checkpointStorageFailed,
				"error", checkpointLogError(err),
				"error_type", telemetry.Classify(err),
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
		row.UnavailableReason = checkpointDisabled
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
			row.CheckoutRoot, row.UnavailableReason = c.root, checkpointSharedWorkspace
			break
		}
		identity := captureCheckoutIdentity(capture, meta.CWDValue())
		c.shadowStart = time.Now()
		result, captureErr := m.checkpoints.shadow.CaptureBaseline(
			capture,
			meta.CWDValue(),
			sessioncheckpoint.BaselineRef(s.ID, row.MessageID),
			c.options,
		)
		c.shadowEnd, c.stats = time.Now(), result.Stats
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
				row.UnavailableReason = checkpointSharedWorkspace
			} else {
				row.FileState = checkpointFileReady
				row.CheckoutIdentityJSON = identity
			}
			row.CheckoutRoot, row.HeadSHA = result.CheckoutRoot, result.HeadSHA
			row.BaselineTreeOID, row.BaselineRef = result.TreeOID, result.RefName
			row.SkippedPathsJSON = result.SkippedPathsJSON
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

// recordTurnFiles pins the checkout at the end of a turn and counts the changes since its baseline.
func (m *Manager) recordTurnFiles(c *turnCheckpoint) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.fallbackLifecycleContext()), c.options.Timeout)
	defer cancel()
	c.stats = sessioncheckpoint.CaptureStats{}
	c.shadowStart, c.shadowEnd = time.Time{}, time.Time{}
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
	c.shadowStart = time.Now()
	result, err := shadow.CaptureAfter(
		ctx,
		row.CheckoutRoot,
		sessioncheckpoint.AfterRef(c.session.ID, row.MessageID),
		c.options,
	)
	c.shadowEnd, c.stats = time.Now(), result.Stats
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
	stats, err := shadow.DiffTurn(ctx, row.BaselineTreeOID, row.SkippedPathsJSON, result)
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
	row.ChangedFilesJSON = "[]"
	if len(stats.Files) > 0 {
		row.ChangedFilesJSON = string(files)
	}
	row.UpdatedAt = m.now().UTC()
	return repo.SaveCheckpoint(ctx, *row)
}
