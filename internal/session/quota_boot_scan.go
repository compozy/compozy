package session

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	quotaBootScanRetryInitial = time.Second
	quotaBootScanRetryMaximum = 30 * time.Second
)

// quotaBootScan owns the timer that repeats an incomplete boot scan of quota waits.
type quotaBootScan struct {
	mu           sync.Mutex
	stopped      bool
	timer        *time.Timer
	retryInitial time.Duration
}

func (s *quotaBootScan) initialDelay() time.Duration {
	if s.retryInitial > 0 {
		return s.retryInitial
	}
	return quotaBootScanRetryInitial
}

// quotaBootScanDue names the stopped sessions that a scan must read. A nil sessions map with all set
// means that the list of sessions itself is not known yet. exitErrs marks sessions retrying a live
// process exit rather than daemon boot recovery, preserving the exit cause for reopen failure logs.
type quotaBootScanDue struct {
	all      bool
	sessions map[string]struct{}
	exitErrs map[string]error
}

func (d quotaBootScanDue) empty() bool {
	return !d.all && len(d.sessions) == 0
}

func (d quotaBootScanDue) includes(sessionID string) bool {
	if d.all {
		return true
	}
	_, ok := d.sessions[sessionID]
	return ok
}

// recoverQuotaWaitSessionsForBoot registers stopped sessions with pending quota wait rows at the
// release gate without starting provider processes until permits arrive. A session that cannot be read
// is not registered. It keeps its rows and waits, and the scan reads it again after a bounded delay.
func (m *Manager) recoverQuotaWaitSessionsForBoot(ctx context.Context) {
	if m == nil || m.inputQueue == nil {
		return
	}
	left, err := m.scanStoppedQuotaWaits(ctx, quotaBootScanDue{all: true}, false)
	if left.empty() {
		return
	}
	delay := m.quotaBootScan.initialDelay()
	m.logger.WarnContext(ctx, "session: quota wait boot recovery is incomplete",
		"sessions", len(left.sessions), "all_sessions", left.all, "retry_in", delay, "error", err)
	m.scheduleQuotaBootScan(left, delay)
}

func (m *Manager) scheduleQuotaBootScan(due quotaBootScanDue, delay time.Duration) {
	s := &m.quotaBootScan
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || m.fallbackLifecycleContext().Err() != nil {
		return
	}
	s.timer = time.AfterFunc(delay, func() {
		m.startTrackedPromptTask(func() { m.repeatQuotaBootScan(due, delay) })
	})
}

func (m *Manager) repeatQuotaBootScan(due quotaBootScanDue, delay time.Duration) {
	s := &m.quotaBootScan
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	ctx := m.fallbackLifecycleContext()
	if stopped || ctx.Err() != nil {
		return
	}
	left, err := m.scanStoppedQuotaWaits(ctx, due, true)
	if left.empty() {
		m.logger.InfoContext(ctx, "session: quota wait boot recovery completed")
		return
	}
	delay = min(2*delay, quotaBootScanRetryMaximum)
	m.logger.DebugContext(ctx, "session: quota wait boot recovery is still incomplete",
		"sessions", len(left.sessions), "all_sessions", left.all, "retry_in", delay, "error", err)
	m.scheduleQuotaBootScan(left, delay)
}

func (m *Manager) stopQuotaBootScan() {
	s := &m.quotaBootScan
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// scanStoppedQuotaWaits registers the due sessions and returns those that it could not read. It lists the
// stopped sessions in each pass, so a session that was opened, archived or deleted since is left alone.
func (m *Manager) scanStoppedQuotaWaits(
	ctx context.Context, due quotaBootScanDue, repeated bool,
) (quotaBootScanDue, error) {
	stoppedIDs, err := m.inputQueue.ListStoppedQuotaWaitSessionIDs(ctx)
	if err != nil {
		return due, fmt.Errorf("session: list stopped quota wait sessions: %w", err)
	}
	failed := make(map[string]struct{})
	var failedExitErrs map[string]error
	providers := make(map[string]struct{})
	var errs []error
	for _, sessionID := range stoppedIDs {
		if !due.includes(sessionID) {
			continue
		}
		if _, live := m.Get(sessionID); live {
			continue
		}
		if crashErr, isExit := due.exitErrs[sessionID]; isExit {
			if err := m.reconcileStoppedQuotaWaitExit(ctx, sessionID, crashErr, nil); err != nil {
				failed[sessionID] = struct{}{}
				if failedExitErrs == nil {
					failedExitErrs = make(map[string]error)
				}
				failedExitErrs[sessionID] = crashErr
				errs = append(errs, err)
			}
			continue
		}
		provider, err := m.recoverShutdownQuotaWaitSession(ctx, sessionID)
		if err != nil {
			failed[sessionID] = struct{}{}
			errs = append(errs, err)
			continue
		}
		if provider != "" {
			providers[provider] = struct{}{}
		}
		if repeated {
			m.refreshQuotaWaitSessionByID(ctx, sessionID)
		}
	}
	for provider := range providers {
		// Discovery is not a pool change, so it does not reset the reopen failures of other sessions.
		m.evaluateQuotaPools(provider, false)
	}
	return quotaBootScanDue{sessions: failed, exitErrs: failedExitErrs}, errors.Join(errs...)
}

// recoverShutdownQuotaWaitSession registers one stopped session at the release gate during daemon
// boot recovery. It returns the provider to evaluate, or an error when the state of the session
// could not be read or its continue wait could not be canceled under auto_continue = false.
func (m *Manager) recoverShutdownQuotaWaitSession(ctx context.Context, sessionID string) (string, error) {
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil {
		return "", fmt.Errorf("session: read quota waits of %q at boot: %w", sessionID, err)
	}
	if len(waits) == 0 {
		return "", nil
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("session: read quota wait metadata of %q at boot: %w", sessionID, err)
	}
	workspace, err := m.resolveResumeWorkspace(ctx, &meta)
	if err != nil {
		return "", fmt.Errorf("session: resolve workspace %q for quota wait boot recovery of %q: %w",
			meta.WorkspaceID, sessionID, err)
	}
	keepOnly := !workspace.Config.Session.Restart.AutoContinue
	if keepOnly {
		canceled, cancelErr := m.inputQueue.CancelQuotaWaits(ctx, sessionID, store.SessionInputQuotaWaitModeContinue)
		if cancelErr != nil {
			return "", fmt.Errorf("session: cancel continue quota wait of %q at boot: %w", sessionID, cancelErr)
		}
		for i := range canceled {
			m.logCanceledQuotaWait(ctx, nil, &canceled[i], "automatic resume off")
		}
		waits, err = m.inputQueue.PendingQuotaWaits(ctx, sessionID)
		if err != nil {
			return "", fmt.Errorf("session: read kept quota waits of %q at boot: %w", sessionID, err)
		}
		if len(waits) == 0 {
			return "", nil
		}
	}
	wait, key, notBefore, entryIDs := quotaWaitGateRegistration(waits)
	if wait == nil {
		return "", nil
	}
	if wait.Attempt >= quotaGateMaxRefusals {
		m.unregisterQuotaGateSession(sessionID)
		return "", nil
	}
	if !keepOnly && m.registerLimitWait(ctx, sessionID, wait, waits[0].ID, true) {
		return "", nil
	}
	m.registerQuotaGateWait(sessionID, key, wait.WaitStartedAt, notBefore, keepOnly, true, entryIDs...)
	if keepOnly {
		return "", nil
	}
	return key.provider, nil
}

func quotaWaitGateRegistration(
	waits []store.SessionInputQueueEntry,
) (*store.SessionInputQuotaWait, quotaGateKey, time.Time, []string) {
	if len(waits) == 0 || waits[0].QuotaWait == nil {
		return nil, quotaGateKey{}, time.Time{}, nil
	}
	wait := waits[0].QuotaWait
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = wait.NotBefore.UTC()
	}
	entryIDs := make([]string, 0, len(waits))
	for i := range waits {
		if waits[i].ID != "" {
			entryIDs = append(entryIDs, waits[i].ID)
		}
	}
	return wait, key, notBefore, entryIDs
}
