package session

import (
	"context"

	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/transcript"
)

const (
	runtimeActivityKindPromptStarted   = "prompt_started"
	runtimeActivityKindAgentWaiting    = "agent_waiting"
	runtimeActivityKindWarning         = "warning"
	runtimeActivityKindTimeout         = "timeout"
	runtimeActivityEvidenceStallReason = "stall_reason"
)

type promptActivitySupervisor struct {
	manager *Manager
	session *Session

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	turnID     string
	turnSource TurnSource
	startedAt  time.Time
	deadlineAt *time.Time
	config     compozyconfig.SessionSupervisionConfig
	events     chan acp.AgentEvent

	mu                    sync.Mutex
	activity              store.SessionActivityMeta
	lastStreamSave        time.Time
	unhealthy             bool
	unhealthyWarned       bool
	deadlineWarnAck       chan struct{}
	deadlineWarnEvent     acp.AgentEvent
	deadlineWarnPending   bool
	deadlineWarnDelivered bool
	closeOnce             sync.Once
}

func newPromptActivitySupervisor(
	ctx context.Context,
	manager *Manager,
	session *Session,
	turnState *promptTurnDispatchState,
	config compozyconfig.SessionSupervisionConfig,
) *promptActivitySupervisor {
	supervisorBase := context.WithoutCancel(store.WithoutMutationCommitGuard(ctx))
	supervisorCtx, cancel := context.WithCancel(supervisorBase)
	startedAt := time.Now().UTC()
	if manager != nil && manager.now != nil {
		startedAt = manager.now().UTC()
	}
	deadlineAt, hasDeadline := deadlineFromContext(ctx)
	if config.PromptDeadline > 0 {
		deadlineAt = startedAt.Add(config.PromptDeadline)
		hasDeadline = true
	}
	turnID := ""
	turnSource := TurnSourceUser
	if turnState != nil {
		turnID = strings.TrimSpace(turnState.turnID)
		turnSource = normalizeTurnSource(turnState.turnSource)
	}
	if turnSource == "" {
		turnSource = TurnSourceUser
	}

	return &promptActivitySupervisor{
		manager:    manager,
		session:    session,
		ctx:        supervisorCtx,
		cancel:     cancel,
		done:       make(chan struct{}),
		turnID:     turnID,
		turnSource: turnSource,
		startedAt:  startedAt,
		deadlineAt: deadlinePointer(deadlineAt, hasDeadline),
		config:     config,
		events:     make(chan acp.AgentEvent, 8),
		activity: store.SessionActivityMeta{
			TurnID:        turnID,
			TurnSource:    string(turnSource),
			TurnStartedAt: timePtr(startedAt),
		},
	}
}

func (s *promptActivitySupervisor) start() {
	if s == nil {
		return
	}
	s.touch(s.startedAt, runtimeActivityKindPromptStarted, "prompt started")
	go s.run()
}

func (s *promptActivitySupervisor) stop() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.cancel()
		<-s.done
	})
}

func (s *promptActivitySupervisor) eventsChannel() <-chan acp.AgentEvent {
	if s == nil {
		return nil
	}
	return s.events
}

func (s *promptActivitySupervisor) report(report acp.PromptActivityReport) {
	if s == nil {
		return
	}
	ts := report.Timestamp
	if ts.IsZero() {
		ts = s.now()
	}
	kind := strings.TrimSpace(report.Kind)
	if kind == "" {
		kind = runtimeActivityKindAgentWaiting
	}
	if kind == runtimeActivityKindAgentWaiting {
		s.recordWaitingHeartbeat(ts, report.Detail)
		return
	}
	s.touch(ts, kind, report.Detail)
}

func (s *promptActivitySupervisor) observeEvent(event acp.AgentEvent) {
	if s == nil {
		return
	}
	kind, detail, currentTool, toolCallID, clearTool := activityFromEvent(event)
	if kind == "" {
		return
	}
	s.touchWithTool(event.Timestamp, kind, detail, currentTool, toolCallID, clearTool)
}

// observeEventBatch updates live activity once per persisted batch.
// Every event still enters the ledger; intermediate metadata snapshots need no fsync.
func (s *promptActivitySupervisor) observeEventBatch(events []acp.AgentEvent) {
	var timestamp time.Time
	var kind, detail, currentTool, toolCallID string
	clearTool := false
	for _, event := range events {
		nextKind, nextDetail, nextTool, nextID, nextClear := activityFromEvent(event)
		if nextKind == "" {
			continue
		}
		timestamp, kind, detail = event.Timestamp, nextKind, nextDetail
		if nextClear {
			currentTool, toolCallID, clearTool = "", "", true
		}
		if strings.TrimSpace(nextTool) != "" {
			currentTool = nextTool
		}
		if strings.TrimSpace(nextID) != "" {
			toolCallID = nextID
		}
	}
	if kind != "" {
		s.touchWithTool(timestamp, kind, detail, currentTool, toolCallID, clearTool)
	}
}

func (s *promptActivitySupervisor) finish(now time.Time) {
	if s == nil || s.session == nil {
		return
	}
	if now.IsZero() {
		now = s.now()
	}
	s.session.clearRuntimeActivity(now)
	if err := s.manager.persistSessionMetadataOnly(s.session); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime activity clear failed", "turn_id", s.turnID, "error", err)
	}
	healthCtx, cancel := s.manager.detachedSessionHealthContext(s.ctx)
	defer cancel()
	if _, err := s.manager.persistSessionIdlePresence(healthCtx, s.session, now); err != nil {
		s.manager.sessionLogger(s.session).
			Warn("session: persist runtime idle health failed", "turn_id", s.turnID, "error", err)
	}
}

func (s *promptActivitySupervisor) emitRecoveredMarkerIfNeeded(reason string) {
	if s == nil || s.manager == nil || s.session == nil {
		return
	}
	if strings.TrimSpace(reason) == "" {
		return
	}
	s.manager.emitTranscriptMarker(
		s.ctx,
		s.session,
		s.turnID,
		transcript.MarkerSessionRecovered,
		"Runtime activity recovered.",
		map[string]any{runtimeActivityEvidenceStallReason: reason},
	)
}

func (s *promptActivitySupervisor) run() {
	defer close(s.done)
	defer close(s.events)

	interval := s.config.ActivityHeartbeatInterval
	if interval <= 0 {
		interval = compozyconfig.DefaultSessionSupervisionConfig().ActivityHeartbeatInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var deadlineTimer *time.Timer
	var deadlineCh <-chan time.Time
	if deadlineAt := cloneTimePointer(s.deadlineAt); deadlineAt != nil {
		wait := max(time.Until(deadlineAt.UTC()), 0)
		deadlineTimer = time.NewTimer(wait)
		deadlineCh = deadlineTimer.C
		defer deadlineTimer.Stop()
	}

	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-ticker.C:
			s.evaluate(now.UTC())
		case now := <-deadlineCh:
			s.handlePromptDeadline(now.UTC())
			return
		}
	}
}

func (s *promptActivitySupervisor) evaluate(now time.Time) {
	if s == nil {
		return
	}
	processUnhealthy := s.handleUnhealthyProcess(now, true)
	if !processUnhealthy && s.shouldEmitProgress(now) {
		s.emitRuntimeEvent(acp.EventTypeRuntimeProgress, s.progressText(now), now, nil)
	}
	s.promoteQueuedInputAfterLongTurn(now)
}

// promoteQueuedInputAfterLongTurn lets a turn past session.messaging.queue_promote_after take the
// queued messages from other sessions as injected steering.
func (s *promptActivitySupervisor) promoteQueuedInputAfterLongTurn(now time.Time) {
	if s.manager == nil || s.session == nil {
		return
	}
	if after := s.manager.messagingConfig().QueuePromoteAfter; after > 0 && now.Sub(s.startedAt) >= after {
		s.manager.schedulePromoteLongTurnQueuedInputs(s.session)
	}
}

func (s *promptActivitySupervisor) shouldEmitProgress(now time.Time) bool {
	if s.config.ProgressNotifyInterval <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	base := s.startedAt
	if s.activity.LastProgressAt != nil && !s.activity.LastProgressAt.IsZero() {
		base = s.activity.LastProgressAt.UTC()
	}
	if now.Sub(base) < s.config.ProgressNotifyInterval {
		return false
	}
	progressAt := now.UTC()
	s.activity.LastProgressAt = &progressAt
	s.activity.IdleSeconds = store.SessionActivityIdleSeconds(&s.activity, now)
	return true
}
