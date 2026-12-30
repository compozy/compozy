package heartbeat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/store"
)

type CheckTarget struct {
	FollowUpReads               *FollowUpReads
	Preview                     bool
	RequiredReads               []RequiredReadSpec
	Scheduled                   *ScheduledEvent
	TriageProvider, TriageModel string
	AgentProvider, AgentModel   string
	AgentReasoningEffort        string
	ReadOnlyTools               map[string][]string
	DefinitionDir, RootDir      string
	UntrustedScripts            bool
	Instance                    agentinstance.Instance
	Policy                      ResolvedPolicy
	Scope                       CollectorScope
	Gate                        string
	MainPrompting               bool
}
type CheckEnvironment interface {
	ResolveCheck(context.Context, string) (CheckTarget, error)
	BeforeCheck(context.Context, *CheckTarget, string) (string, error)
	Collect(context.Context, string, CollectorScope, []string, string, string) (CheckDigest, error)
}
type TriageOutcome struct {
	agentinstance.ReadAudit
	ToolsStatus            string
	Result, Reason, Detail string
	DeniedCalls            int64
	Report                 *agentinstance.ReportInput
	// NoSession reports that the bound session ID has no session.
	NoSession bool
}

// ErrTriageSessionNotFound reports that a bound session ID has no session.
var ErrTriageSessionNotFound = errors.New("heartbeat: triage session not found")

type TriageDispatcher interface {
	// Dispatch calls bind twice for the same ID. Reserve before session creation.
	// Confirm after startup and before the first prompt. Stop on either error.
	Dispatch(context.Context, *CheckTarget, CheckDigest, func(string) error) (TriageOutcome, error)
	// Stop returns ErrTriageSessionNotFound when the ID has no session.
	Stop(context.Context, string) error
}
type CheckConfig struct {
	FollowUpTools                                          FollowUpToolCatalog
	ContentHeld                                            func(context.Context, contentscan.Item)
	FollowUpChanged                                        func(context.Context, followups.Item)
	WakeSnoozes                                            func(context.Context, time.Time) error
	AutoAcceptPerDay, QueueCap                             int
	Sources                                                compozyconfig.HeartbeatSourcesConfig
	UnattendedTurnLimit                                    int64
	QuietBackoffCap                                        time.Duration
	FatigueLimit                                           int
	Enabled                                                bool
	Interval, MinInterval, MaxInterval, Retention, Timeout time.Duration
	MaxConcurrent, BatchSize                               int
	// AgentSlotAvailable reports whether the agent limit permits a timer check; nil means yes.
	AgentSlotAvailable func() bool
}
type CheckResult struct {
	Preview      bool            `json:"preview,omitempty"`
	State        string          `json:"state,omitempty"`
	Sources      []SourceOutcome `json:"sources,omitempty"`
	Cases        []SourceCase    `json:"cases,omitempty"`
	Gate         string          `json:"gate,omitempty"`
	Digest       *CheckDigest    `json:"digest,omitempty"`
	OccurrenceID string          `json:"occurrence_id,omitempty"`
}
type checkRun struct {
	preview    bool
	occurrence string
	cancel     context.CancelFunc
}

type CheckService struct {
	sourcePollCounts   map[string]int64
	sourcePollDuration int64
	collecting         map[string]context.CancelFunc
	pollSem            chan struct{}
	recoveryMu         sync.Mutex
	afterPicks         func(context.Context, []agentinstance.Pick) error
	afterPause         func(context.Context, agentinstance.Instance) error
	running            map[string]checkRun
	store              InstanceWakeStore
	environment        CheckEnvironment
	dispatcher         TriageDispatcher
	config             CheckConfig
	now                func() time.Time
	ctx                context.Context
	cancel             context.CancelFunc
	mu                 sync.Mutex
	ready, closed      bool
	pending            map[string]pendingFinish
	wg                 sync.WaitGroup
}

func NewCheckService(
	ctx context.Context,
	storage InstanceWakeStore,
	environment CheckEnvironment,
	dispatcher TriageDispatcher,
	config CheckConfig,
	now func() time.Time,
) (*CheckService, error) {
	if ctx == nil || storage == nil || environment == nil || dispatcher == nil || now == nil || config.Interval <= 0 ||
		config.MaxInterval <= 0 ||
		config.Retention <= 0 ||
		config.Timeout <= 0 ||
		config.MaxConcurrent < 1 ||
		config.BatchSize < 1 || config.UnattendedTurnLimit < 0 {
		return nil, errors.New("heartbeat: incomplete check service configuration")
	}
	if config.MinInterval <= 0 {
		config.MinInterval = compozyconfig.DefaultHeartbeatConfig().MinInterval
	}
	if config.Sources.IsZero() {
		config.Sources = compozyconfig.DefaultHeartbeatSourcesConfig()
	}
	if err := config.Sources.Validate(); err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(ctx)
	return &CheckService{
		collecting: map[string]context.CancelFunc{}, pollSem: make(chan struct{}, config.Sources.MaxConcurrentPolls),
		store:       storage,
		environment: environment,
		dispatcher:  dispatcher,
		config:      config,
		now:         now,
		ctx:         lifetime,
		cancel:      cancel,
		pending:     map[string]pendingFinish{},
		running:     map[string]checkRun{},
	}, nil
}

// Tick runs the checks that are due. A result that cannot be saved does not hold the other agents.
func (s *CheckService) Tick(ctx context.Context) error {
	failures := []error{s.recoverUnready(ctx)}
	if s.config.WakeSnoozes != nil {
		failures = append(failures, s.config.WakeSnoozes(ctx, s.now()))
	}
	failures = append(failures, s.flush(ctx))
	due, err := s.store.Due(ctx, s.now(), s.config.BatchSize)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, state := range due {
		if _, err := s.check(ctx, state, false, false); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *CheckService) Check(ctx context.Context, id string, dryRun bool) (CheckResult, error) {
	return s.CheckWithOptions(ctx, CheckRequest{InstanceID: id, DryRun: dryRun})
}
func (s *CheckService) check(ctx context.Context, state InstanceWakeState, manual, dryRun bool) (CheckResult, error) {
	s.mu.Lock()
	ready := s.ready && !s.closed
	_, collecting := s.collecting[state.InstanceID]
	active := s.running[state.InstanceID].preview
	previews := 0
	for _, run := range s.running {
		if run.preview {
			previews++
		}
	}
	s.mu.Unlock()
	if active {
		return CheckResult{Gate: checkNoSlot}, nil
	}
	if collecting && !dryRun {
		return CheckResult{Gate: checkSourcePollInFlight}, nil
	}
	if !ready {
		return CheckResult{}, errors.New("heartbeat: checks are not running")
	}
	target, err := s.environment.ResolveCheck(ctx, state.InstanceID)
	if err != nil {
		target.Instance.ID = state.InstanceID
		return CheckResult{}, s.rescheduleCheckFailure(
			ctx,
			state,
			manual || dryRun,
			s.config.Interval,
			s.hasSourcesAfterResolveFailure(ctx, &target),
			err,
			PollBatch{},
		)
	}
	if manual && !dryRun && target.Instance.State == "paused" {
		return CheckResult{}, agentinstance.ErrPaused
	}
	inflight, err := s.store.Inflight(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	if state.OccurrenceID != "" || len(inflight)+previews >= s.config.MaxConcurrent ||
		(!manual && !dryRun && s.config.AgentSlotAvailable != nil && !s.config.AgentSlotAvailable()) {
		return CheckResult{Gate: checkNoSlot}, nil
	}
	return s.checkTarget(ctx, state, &target, manual, dryRun)
}

func (s *CheckService) checkTarget(
	ctx context.Context,
	state InstanceWakeState,
	target *CheckTarget,
	manual, dryRun bool,
) (CheckResult, error) {
	now := s.now()
	cadence := s.checkInterval(&target.Policy)
	if skipped, err := s.skipInitialCheck(ctx, state, target, manual, cadence, now); skipped {
		return CheckResult{Gate: "cooldown_active"}, err
	}
	gate, err := s.checkGate(target, dryRun, now)
	if err != nil {
		return CheckResult{}, err
	}
	scheduled, err := s.pendingScheduled(ctx, state.InstanceID, gate, dryRun, now)
	if err != nil {
		return CheckResult{}, err
	}
	skip := func(reason, detail string) (CheckResult, error) {
		return s.skipTarget(ctx, state, target, SkipRequest{
			ManualCheck: manual, Reason: reason, Detail: diagnostics.RedactAndBound(detail, 300), Now: now,
		}, dryRun, scheduled != nil)
	}
	if scheduled != nil {
		if target.MainPrompting || gate == string(WakeReasonSessionPromptActive) {
			return skip(string(WakeReasonSessionPromptActive), "")
		}
		return s.checkScheduled(ctx, state, target, scheduled, manual, dryRun)
	}
	if gate != "" {
		return skip(gate, "")
	}
	source := checkTimerSource
	if manual {
		source = checkManualSource
	}
	if !dryRun && len(target.Policy.Preferences.Context.Sources) == 0 {
		if env, ok := s.environment.(interface {
			ReconcileSourcePolicy(context.Context, *CheckTarget) error
		}); ok {
			if err := env.ReconcileSourcePolicy(ctx, target); err != nil {
				return CheckResult{}, s.rescheduleCheckFailure(ctx, state, manual, cadence, false, err, PollBatch{})
			}
		}
		reason, err := s.environment.BeforeCheck(ctx, target, source)
		if err != nil {
			return CheckResult{}, s.rescheduleCheckFailure(
				ctx,
				state,
				manual || dryRun,
				cadence,
				len(target.Policy.Preferences.Context.Sources) > 0,
				err,
				PollBatch{},
			)
		}
		if reason != "" {
			return skip(checkHookCancelled, reason)
		}
	}
	if len(target.Policy.Preferences.Context.Sources) > 0 {
		return s.collectSources(ctx, state, target, manual, dryRun)
	}
	return s.collectTarget(ctx, state, target, manual, dryRun, PollBatch{})
}

func (s *CheckService) collectTarget(
	ctx context.Context,
	state InstanceWakeState,
	target *CheckTarget,
	manual, dryRun bool,
	batch PollBatch,
) (CheckResult, error) {
	now := s.now()
	cadence := s.checkInterval(&target.Policy)
	var err error
	source := checkTimerSource
	if manual {
		source = checkManualSource
	}
	target.Scope.Now = now
	target.Scope.AutomationCursor = state.AutomationCursor
	if state.LastDigestAt != "" {
		target.Scope.LastCompletedAt, err = store.ParseTimestamp(state.LastDigestAt)
		if err != nil {
			return CheckResult{}, err
		}
	}
	digest, err := s.environment.Collect(
		ctx,
		state.InstanceID,
		target.Scope,
		target.Policy.Preferences.Context.Include,
		target.Policy.Digest,
		target.Policy.GuidanceMarkdown,
	)
	if err != nil {
		return CheckResult{}, s.rescheduleCheckFailure(
			ctx,
			state,
			manual || dryRun,
			cadence,
			len(target.Policy.Preferences.Context.Sources) > 0,
			err,
			batch,
		)
	}
	if !dryRun {
		if err := s.appendReleasedContent(ctx, state.InstanceID, &digest); err != nil {
			return CheckResult{}, err
		}
	}
	if len(batch.Sources) > 0 || digest.releaseID != "" {
		if err := AppendSourceDigest(&digest, batch, s.config.Sources.FailureThreshold); err != nil {
			return CheckResult{}, err
		}
	}
	if gate := s.checkDigestGate(target, &digest, state, manual, now); gate != "" {
		return s.skipCollectedTarget(ctx, state, target, manual, dryRun, batch, gate)
	}
	if dryRun {
		grouped, err := s.sourceCases(ctx, state.InstanceID, batch)
		if err != nil {
			return CheckResult{}, err
		}
		return CheckResult{Gate: "would_run", Digest: &digest, Sources: batch.Outcomes(), Cases: grouped}, nil
	}
	if batch.HasMore() {
		cadence = s.config.MinInterval
	}
	return s.admitCheck(ctx, target, digest, AdmitRequest{
		SourcesAsked: batch.Asked,
		ExpectedDue:  state.NextWakeAt, Sources: batch.Sources, InstanceID: state.InstanceID, Now: now,
		NextWakeAt:  NextAllowedCheckTime(now, cadence, state.InstanceID, target.Policy.Preferences),
		ManualCheck: manual, MaxConcurrent: s.config.MaxConcurrent,
	}, source)
}

func (s *CheckService) rescheduleCheckFailure(
	ctx context.Context,
	state InstanceWakeState,
	passive bool,
	cadence time.Duration,
	hasSources bool,
	cause error,
	batch PollBatch,
) error {
	if passive {
		return cause
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.config.Timeout)
	defer cancel()
	now := s.now()
	_, err := s.store.Skip(cleanupCtx, SkipRequest{
		SourcesAsked: batch.Asked,
		Sources:      batch.Sources,
		Deferred:     state.Deferred,
		InstanceID:   state.InstanceID,
		ExpectedDue:  state.NextWakeAt,
		Reason:       "triage_failed",
		Detail:       "The check could not be prepared; retry scheduled.",
		Now:          now,
		NextWakeAt:   NextCheckTime(now, s.checkBackoff(cadence, state, hasSources), state.InstanceID),
		EventWakeAt:  NextCheckTime(now, cadence, state.InstanceID),
		ExpiresAt:    now.Add(s.config.Retention),
	})
	return errors.Join(cause, err)
}

func (s *CheckService) needsFollowUpRead(items []followups.Item, now time.Time) bool {
	for _, item := range items {
		if item.LastCheckAt == nil || item.LastCheckError != "" || item.SnoozedUntil != nil ||
			(item.DueAt != nil && item.NudgedGeneration < item.DeadlineGeneration) ||
			now.Sub(*item.LastCheckAt) >= s.config.MaxInterval {
			return true
		}
	}
	return false
}

func (s *CheckService) checkDigestGate(
	target *CheckTarget,
	digest *CheckDigest,
	state InstanceWakeState,
	manual bool,
	now time.Time,
) string {
	hasSources := len(target.Policy.Preferences.Context.Sources) > 0
	if len(digest.Items) == 0 && (hasSources || strings.TrimSpace(target.Policy.GuidanceMarkdown) == "") {
		return "digest_empty"
	}
	if digest.releaseID == "" && !s.needsFollowUpRead(digest.FollowUps, now) && (hasSources || !manual) &&
		digest.Fingerprint == state.LastDigest &&
		(hasSources || now.Sub(target.Scope.LastCompletedAt) < s.config.MaxInterval) {
		return "digest_unchanged"
	}
	return ""
}

func (s *CheckService) skipInitialCheck(
	ctx context.Context,
	state InstanceWakeState,
	target *CheckTarget,
	manual bool,
	cadence time.Duration,
	now time.Time,
) (bool, error) {
	if manual || state.NextWakeAt != "" || state.LastWakeAt != "" {
		return false, nil
	}
	firstCheck := target.Instance.CreatedAt.Add(cadence)
	allowed, err := target.Policy.Preferences.AllowsAt(firstCheck)
	if err != nil {
		return true, err
	}
	if !allowed {
		firstCheck = NextAllowedCheckTime(
			target.Instance.CreatedAt,
			cadence,
			state.InstanceID,
			target.Policy.Preferences,
		)
	}
	if !firstCheck.After(now) {
		return false, nil
	}
	_, err = s.store.Skip(ctx, SkipRequest{
		Deferred:    state.Deferred,
		InstanceID:  state.InstanceID,
		ExpectedDue: state.NextWakeAt,
		Reason:      "cooldown_active",
		Now:         now,
		NextWakeAt:  firstCheck,
		ExpiresAt:   now.Add(s.config.Retention),
	})
	return true, err
}

func (s *CheckService) skipCollectedTarget(
	ctx context.Context,
	state InstanceWakeState,
	target *CheckTarget,
	manual, dryRun bool,
	batch PollBatch,
	reason string,
) (CheckResult, error) {
	now := s.now()
	cadence := s.checkInterval(&target.Policy)
	result := CheckResult{Gate: reason, Sources: batch.Outcomes()}
	if dryRun {
		var err error
		result.Cases, err = s.sourceCases(ctx, state.InstanceID, batch)
		return result, err
	}
	if manual && len(batch.Sources) == 0 {
		return result, nil
	}
	delay := s.checkBackoff(cadence, state, len(target.Policy.Preferences.Context.Sources) > 0)
	if batch.HasMore() {
		delay = s.config.MinInterval
	}
	_, err := s.store.Skip(
		ctx,
		SkipRequest{
			Deferred:     state.Deferred,
			ManualCheck:  manual,
			InstanceID:   state.InstanceID,
			ExpectedDue:  state.NextWakeAt,
			Reason:       reason,
			Now:          now,
			NextWakeAt:   NextAllowedCheckTime(now, delay, state.InstanceID, target.Policy.Preferences),
			EventWakeAt:  s.eventWakeAt(target, state.InstanceID, reason, now),
			ExpiresAt:    now.Add(s.config.Retention),
			Sources:      batch.Sources,
			SourcesAsked: batch.Asked,
		},
	)
	return result, err
}
