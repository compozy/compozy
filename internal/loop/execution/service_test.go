package execution

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
)

type testClock struct {
	mu      sync.Mutex
	current time.Time
}

func newTestClock(start time.Time) *testClock {
	return &testClock{current: start.UTC()}
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current
}

func (c *testClock) advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current = c.current.Add(delta)
}

type recordingHooks struct {
	mu            sync.Mutex
	events        []hooks.HookEvent
	rawPayloads   []string
	preClaimDeny  string
	preClaimCalls int
	inTxCheck     func() bool
	preClaimInTx  bool
}

var _ HookDispatcher = (*recordingHooks)(nil)

func (h *recordingHooks) record(event hooks.HookEvent, payload any) {
	raw, _ := json.Marshal(payload)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, event)
	h.rawPayloads = append(h.rawPayloads, string(raw))
}

func (h *recordingHooks) DispatchLoopExecutionEnqueued(
	_ context.Context,
	p hooks.LoopExecutionEnqueuedPayload,
) (hooks.LoopExecutionEnqueuedPayload, error) {
	h.record(hooks.HookLoopExecutionEnqueued, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionPreClaim(
	_ context.Context,
	p hooks.LoopExecutionPreClaimPayload,
) (hooks.LoopExecutionPreClaimPayload, error) {
	h.mu.Lock()
	h.preClaimCalls++
	if h.inTxCheck != nil && h.inTxCheck() {
		h.preClaimInTx = true
	}
	deny := h.preClaimDeny
	h.mu.Unlock()
	h.record(hooks.HookLoopExecutionPreClaim, p)
	if deny != "" {
		p.Denied = true
		p.DenyReason = deny
	}
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionClaimed(
	_ context.Context,
	p hooks.LoopExecutionClaimedPayload,
) (hooks.LoopExecutionClaimedPayload, error) {
	h.record(hooks.HookLoopExecutionClaimed, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionLeaseExtended(
	_ context.Context,
	p hooks.LoopExecutionLeaseExtendedPayload,
) (hooks.LoopExecutionLeaseExtendedPayload, error) {
	h.record(hooks.HookLoopExecutionLeaseExtended, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionLeaseExpired(
	_ context.Context,
	p hooks.LoopExecutionLeaseExpiredPayload,
) (hooks.LoopExecutionLeaseExpiredPayload, error) {
	h.record(hooks.HookLoopExecutionLeaseExpired, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionLeaseRecovered(
	_ context.Context,
	p hooks.LoopExecutionLeaseRecoveredPayload,
) (hooks.LoopExecutionLeaseRecoveredPayload, error) {
	h.record(hooks.HookLoopExecutionLeaseRecovered, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionReleased(
	_ context.Context,
	p hooks.LoopExecutionReleasedPayload,
) (hooks.LoopExecutionReleasedPayload, error) {
	h.record(hooks.HookLoopExecutionReleased, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionCompleted(
	_ context.Context,
	p hooks.LoopExecutionTerminalPayload,
) (hooks.LoopExecutionTerminalPayload, error) {
	h.record(hooks.HookLoopExecutionCompleted, p)
	return p, nil
}

func (h *recordingHooks) DispatchLoopExecutionFailed(
	_ context.Context,
	p hooks.LoopExecutionTerminalPayload,
) (hooks.LoopExecutionTerminalPayload, error) {
	h.record(hooks.HookLoopExecutionFailed, p)
	return p, nil
}

type inMemoryStore struct {
	mu               sync.Mutex
	inTx             bool
	executions       map[string]Execution
	idempotency      map[string]string
	terminalCommands map[string]TerminalCommand
	tracker          SettlementTracker
	liveLoops        map[string]bool
	progress         []coordinatorProgressEvent
}

type coordinatorProgressEvent struct {
	loopRunID string
	at        time.Time
}

var (
	_ Store                 = (*inMemoryStore)(nil)
	_ LoopRunLivenessReader = (*inMemoryStore)(nil)
)

func newInMemoryStore() *inMemoryStore {
	return &inMemoryStore{
		executions:       make(map[string]Execution),
		idempotency:      make(map[string]string),
		terminalCommands: make(map[string]TerminalCommand),
		liveLoops:        make(map[string]bool),
	}
}

func (s *inMemoryStore) isInTx() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inTx
}

func (s *inMemoryStore) WithExecutionMutation(_ context.Context, _ string, fn Mutation) error {
	s.mu.Lock()
	s.inTx = true
	defer func() {
		s.inTx = false
		s.mu.Unlock()
	}()
	return fn(&inMemoryTx{store: s})
}

func (s *inMemoryStore) ReadExecutionLease(_ context.Context, key Key) (Lease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLeaseLocked(key)
}

func (s *inMemoryStore) readLeaseLocked(key Key) (Lease, error) {
	exec, ok := s.executions[key.ExecutionID]
	if !ok {
		return Lease{}, ErrNotFound
	}
	if exec.ProfileID != key.ReadScope.ProfileID ||
		exec.WorkspaceID != key.WorkspaceID ||
		exec.LoopRunID != key.RunID {
		return Lease{}, ErrNotFound
	}
	return exec.Lease(), nil
}

func (s *inMemoryStore) GetExecution(_ context.Context, id string) (Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exec, ok := s.executions[id]
	if !ok {
		return Execution{}, ErrNotFound
	}
	return exec, nil
}

func (s *inMemoryStore) ReserveExecutionSettlement(
	ctx context.Context,
	admission SettlementAdmission,
) (func(), error) {
	return s.tracker.Reserve(ctx, admission, s.ReadExecutionLease)
}

func (s *inMemoryStore) RecoverExpiredExecutions(
	_ context.Context,
	req ExpiredLeaseRecovery,
) ([]ExpiredLeaseRecoveryResult, error) {
	var results []ExpiredLeaseRecoveryResult
	if err := s.tracker.WithRecoveryLock(func(reserved map[string]string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id := range s.executions {
			exec := s.executions[id]
			if !exec.Status.ActiveLease() || exec.LeaseUntil.After(req.Now) {
				continue
			}
			if hash, ok := reserved[exec.ID]; ok && hash == exec.ClaimTokenHash {
				continue
			}
			prevStatus := exec.Status
			prevSession := exec.SessionID
			prevLease := exec.LeaseUntil
			prevHash := exec.ClaimTokenHash
			exec.SessionID = ""
			exec.ClaimTokenHash = ""
			exec.ClaimedBy = actor.Ref{}
			exec.LeaseUntil = time.Time{}
			exhausted := false
			switch {
			case exec.Kind.IsCoordinator():
				exec.Status = StatusQueued
			case exec.Attempt+exec.RecoveryCount < exec.MaxAttempts:
				exec.RecoveryCount++
				exec.Status = StatusQueued
			default:
				exec.Status = StatusNeedsAttention
				exec.Error = LeaseRecoveryExhaustedReason
				exec.EndedAt = req.Now
				exhausted = true
			}
			s.executions[id] = exec
			results = append(results, ExpiredLeaseRecoveryResult{
				Execution:              exec,
				PreviousStatus:         prevStatus,
				PreviousSessionID:      prevSession,
				PreviousLeaseUntil:     prevLease,
				PreviousClaimTokenHash: prevHash,
				Reason:                 req.Reason,
				Exhausted:              exhausted,
			})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return results, nil
}

func (s *inMemoryStore) ListLoopExecutions(_ context.Context, q Query) (List, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var records []Record
	for id := range s.executions {
		exec := s.executions[id]
		if !q.ReadScope.Matches(exec.ProfileID) {
			continue
		}
		if q.RunID != "" && exec.LoopRunID != q.RunID {
			continue
		}
		records = append(records, exec.ToRecord())
	}
	return List{Executions: records, Page: Page{Total: int64(len(records)), Limit: q.Limit}}, nil
}

func (s *inMemoryStore) GetLoopExecution(_ context.Context, key Key) (Detail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exec, ok := s.executions[key.ExecutionID]
	if !ok || !key.ReadScope.Matches(exec.ProfileID) || exec.LoopRunID != key.RunID {
		return Detail{}, ErrNotFound
	}
	return exec.ToDetail(), nil
}

func (s *inMemoryStore) ReadLoopExecutionResult(
	_ context.Context,
	key Key,
	offset, limit int64,
) (ResultPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exec, ok := s.executions[key.ExecutionID]
	if !ok || !key.ReadScope.Matches(exec.ProfileID) {
		return ResultPage{}, ErrNotFound
	}
	if !exec.HasResult() {
		return ResultPage{}, ErrResultNotFound
	}
	return PageResult(exec.Result, offset, limit)
}

func (s *inMemoryStore) SummarizeLoopExecutions(_ context.Context, _ SummaryQuery) (Summary, error) {
	return Summary{}, nil
}

func (s *inMemoryStore) ReserveTerminalCommand(
	_ context.Context,
	command TerminalCommand,
) (TerminalCommand, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.terminalCommands[command.ExecutionID()]; ok {
		return existing, false, nil
	}
	s.terminalCommands[command.ExecutionID()] = command
	return command, true, nil
}

func (s *inMemoryStore) AdvanceTerminalCommandPhase(
	_ context.Context,
	command TerminalCommand,
	phase TerminalCommandPhase,
	updatedAt time.Time,
) (TerminalCommand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.terminalCommands[command.ExecutionID()]
	if !ok {
		return TerminalCommand{}, ErrNotFound
	}
	next, err := existing.Advance(phase, updatedAt)
	if err != nil {
		return TerminalCommand{}, err
	}
	s.terminalCommands[command.ExecutionID()] = next
	return next, nil
}

func (s *inMemoryStore) ReleaseTerminalCommand(_ context.Context, command TerminalCommand) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.terminalCommands, command.ExecutionID())
	return nil
}

func (s *inMemoryStore) ConsumeTerminalCommand(
	_ context.Context,
	command TerminalCommand,
) (TerminalCommandSettlement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.terminalCommands[command.ExecutionID()]; !ok {
		return TerminalCommandSettlement{}, ErrNotFound
	}
	exec, ok := s.executions[command.ExecutionID()]
	if !ok {
		return TerminalCommandSettlement{}, ErrNotFound
	}
	switch command.Kind() {
	case TerminalCommandCompleted:
		exec.Status = StatusCompleted
		exec.SetResult(command.ResultPayload())
	case TerminalCommandFailed:
		exec.Status = StatusFailed
		if f := command.FailureIntent(); f != nil {
			exec.Error = f.Error
		}
	case TerminalCommandCanceled:
		exec.Status = StatusCanceled
	case TerminalCommandNeedsAttention:
		exec.Status = StatusNeedsAttention
		exec.Error = command.Diagnostic()
	}
	exec.EndedAt = command.CommandAt()
	exec.ClaimTokenHash = ""
	exec.LeaseUntil = time.Time{}
	s.executions[exec.ID] = exec
	delete(s.terminalCommands, command.ExecutionID())
	return TerminalCommandSettlement{Command: command, Execution: exec}, nil
}

func (s *inMemoryStore) ListTerminalCommands(_ context.Context) ([]TerminalCommand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TerminalCommand, 0, len(s.terminalCommands))
	for _, cmd := range s.terminalCommands {
		out = append(out, cmd)
	}
	return out, nil
}

func (s *inMemoryStore) CoordinatedLoopRunLive(_ context.Context, loopRunID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	live, ok := s.liveLoops[loopRunID]
	if !ok {
		return true, nil
	}
	return live, nil
}

func (s *inMemoryStore) setLoopRunLive(loopRunID string, live bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.liveLoops[loopRunID] = live
}

func (s *inMemoryStore) progressLoopRunIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.progress))
	for _, p := range s.progress {
		out = append(out, p.loopRunID)
	}
	return out
}

func (s *inMemoryStore) waitForProgressAt(t *testing.T, at time.Time) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		reached := len(s.progress) > 0 && !s.progress[len(s.progress)-1].at.Before(at)
		s.mu.Unlock()
		if reached {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("coordinator lease was not renewed at %s", at)
}

type inMemoryTx struct {
	store *inMemoryStore
}

func (t *inMemoryTx) ReadExecutionLease(_ context.Context, key Key) (Lease, error) {
	return t.store.readLeaseLocked(key)
}

func (t *inMemoryTx) ReserveExecution(_ context.Context, r Reservation) (Reserved, error) {
	if r.IdempotencyKey != "" {
		idemKey := r.IdempotencyKey + "|" + string(r.Origin.Kind) + "|" + r.Origin.Ref
		if existingID, ok := t.store.idempotency[idemKey]; ok {
			key := r.Key
			key.ExecutionID = existingID
			return Reserved{Key: key, Existing: true}, nil
		}
		t.store.idempotency[idemKey] = r.ExecutionID
	}
	var nodePtr *string
	if r.NodeID != "" {
		nodePtr = new(r.NodeID)
	}
	t.store.executions[r.ExecutionID] = Execution{
		ID: r.ExecutionID, ProfileID: r.ReadScope.ProfileID, WorkspaceID: r.WorkspaceID,
		LoopRunID: r.RunID, LoopName: r.LoopName, Kind: r.Kind, Generation: r.Generation,
		NodeID: nodePtr, ItemIndex: r.ItemIndex, Attempt: r.Attempt, CellEpoch: r.CellEpoch,
		GoalControlEpoch: r.GoalControlEpoch, Status: StatusQueued, MaxAttempts: r.MaxAttempts,
		PreviousExecutionID: r.PreviousExecutionID, AgentName: r.AgentName, Origin: r.Origin,
		IdempotencyKey: r.IdempotencyKey, Priority: r.Priority, Metadata: r.Metadata,
		QueuedAt: r.QueuedAt,
	}
	return Reserved{Key: r.Key}, nil
}

func (t *inMemoryTx) ClaimExecution(_ context.Context, m *ClaimMutation) error {
	exec := t.store.executions[m.Previous().ExecutionID]
	if exec.Kind.IsCoordinator() {
		for id := range t.store.executions {
			other := t.store.executions[id]
			if other.ID != exec.ID && other.Kind.IsCoordinator() && other.Status.ActiveLease() {
				return ErrActiveCoordinatorLease
			}
		}
	}
	exec.Status = StatusClaimed
	exec.ClaimTokenHash = m.ClaimTokenHash()
	exec.ClaimedBy = actor.Ref{Kind: m.Principal().Actor.Kind, Ref: m.Principal().Actor.Ref}
	exec.ClaimedAt = m.At()
	exec.HeartbeatAt = m.At()
	exec.LeaseUntil = m.LeaseUntil()
	t.store.executions[exec.ID] = exec
	return nil
}

func (t *inMemoryTx) StartExecution(_ context.Context, m StartMutation) error {
	exec := t.store.executions[m.Previous().ExecutionID]
	exec.Status = m.Status()
	if m.Status() == StatusRunning {
		exec.StartedAt = m.At()
	}
	t.store.executions[exec.ID] = exec
	return nil
}

func (t *inMemoryTx) BindExecutionSession(_ context.Context, m SessionBindingMutation) error {
	exec := t.store.executions[m.Previous().ExecutionID]
	exec.SessionID = m.SessionID()
	t.store.executions[exec.ID] = exec
	return nil
}

func (t *inMemoryTx) HeartbeatExecution(_ context.Context, m HeartbeatMutation) error {
	exec := t.store.executions[m.Previous().ExecutionID]
	exec.HeartbeatAt = m.At()
	exec.LeaseUntil = m.LeaseUntil()
	exec.TokensUsed = m.TokensUsed()
	t.store.executions[exec.ID] = exec
	if exec.Kind.IsCoordinator() {
		t.store.progress = append(t.store.progress, coordinatorProgressEvent{
			loopRunID: exec.LoopRunID,
			at:        m.At(),
		})
	}
	return nil
}

func (t *inMemoryTx) SettleExecution(_ context.Context, m *TerminalMutation) error {
	exec := t.store.executions[m.Previous().ExecutionID]
	exec.Status = m.Status()
	exec.TokensUsed = m.TokensUsed()
	exec.EndedAt = m.At()
	exec.ClaimTokenHash = ""
	exec.LeaseUntil = time.Time{}
	if m.Status() == StatusCompleted {
		exec.SetResult(m.Result())
	} else {
		exec.Error = m.Failure().Error
	}
	t.store.executions[exec.ID] = exec
	return nil
}

func (t *inMemoryTx) ListSessionExecutionLeases(_ context.Context, rel SessionRelease) ([]Lease, error) {
	var out []Lease
	for id := range t.store.executions {
		exec := t.store.executions[id]
		if exec.ProfileID == rel.ReadScope.ProfileID &&
			exec.WorkspaceID == rel.WorkspaceID &&
			exec.SessionID == rel.SessionID &&
			exec.Status.ActiveLease() {
			out = append(out, exec.Lease())
		}
	}
	return out, nil
}

func (t *inMemoryTx) ReleaseExecution(_ context.Context, m ReleaseMutation) error {
	exec := t.store.executions[m.Previous().ExecutionID]
	exec.Status = StatusQueued
	exec.SessionID = ""
	exec.ClaimTokenHash = ""
	exec.ClaimedBy = actor.Ref{}
	exec.LeaseUntil = time.Time{}
	t.store.executions[exec.ID] = exec
	return nil
}

func (t *inMemoryTx) RecoverExecutionOnBoot(_ context.Context, m BootRecoveryMutation) (Execution, error) {
	exec := t.store.executions[m.Previous().ExecutionID]
	switch m.Action() {
	case BootRecoveryRequeue:
		exec.Status = StatusQueued
		exec.SessionID = ""
		exec.ClaimTokenHash = ""
		exec.ClaimedBy = actor.Ref{}
		exec.LeaseUntil = time.Time{}
		exec.StartedAt = time.Time{}
	case BootRecoveryMarkRunning:
		exec.Status = StatusRunning
		exec.StartedAt = m.StartedAt()
	}
	t.store.executions[exec.ID] = exec
	return exec, nil
}

func mustDaemonActor(t *testing.T) actor.Context {
	t.Helper()
	ctx, err := actor.DeriveDaemonContext("loop", "daemon.loop")
	if err != nil {
		t.Fatalf("DeriveDaemonContext() error = %v", err)
	}
	return ctx
}

func workerReservation(id string, at time.Time) Reservation {
	return Reservation{
		ReadScope:      actor.ReadScope{ProfileID: "profile-a"},
		WorkspaceID:    "ws-1",
		RunID:          "loop-run-1",
		ExecutionID:    id,
		Kind:           KindWorker,
		Generation:     new(int64(1)),
		NodeID:         "implement",
		ItemIndex:      new(int64(0)),
		Attempt:        1,
		CellEpoch:      1,
		MaxAttempts:    2,
		Origin:         actor.Origin{Kind: actor.OriginKindDaemon, Ref: "loop"},
		IdempotencyKey: "idem:" + id,
		Metadata:       jsontext.Value(`{"step":"implement"}`),
		QueuedAt:       at,
		LoopName:       "delivery",
		AgentName:      "codex",
	}
}

func TestServiceLifecycleAndHooks(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should enforce reservation schema invariants for coordinator, worker, and goal segments",
		func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
			coordBad := workerReservation("exec-coord", now)
			coordBad.Kind = KindCoordinator
			if _, err := coordBad.Normalize(); !errors.Is(err, ErrValidation) {
				t.Fatalf("coordinator with cell fields error = %v, want ErrValidation", err)
			}

			workerBad := workerReservation("exec-worker", now)
			workerBad.GoalControlEpoch = new(int64(1))
			if _, err := workerBad.Normalize(); !errors.Is(err, ErrValidation) {
				t.Fatalf("worker with goal_control_epoch error = %v, want ErrValidation", err)
			}

			goalBad := workerReservation("exec-goal", now)
			goalBad.Kind = KindGoalSegment
			if _, err := goalBad.Normalize(); !errors.Is(err, ErrValidation) {
				t.Fatalf("goal_segment without goal_control_epoch error = %v, want ErrValidation", err)
			}

			tooMany := workerReservation("exec-attempts", now)
			tooMany.MaxAttempts = 11
			if _, err := tooMany.Normalize(); !errors.Is(err, ErrValidation) {
				t.Fatalf("max_attempts=11 error = %v, want ErrValidation", err)
			}
		})

	t.Run("Should run pre_claim outside tx, never leak claim tokens to hooks, and settle cleanly", func(t *testing.T) {
		t.Parallel()

		store := newInMemoryStore()
		clock := newTestClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
		hookSink := &recordingHooks{inTxCheck: store.isInTx}
		svc, err := NewService(WithStore(store), WithClock(clock.now), WithHookDispatcher(hookSink))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		principal := mustDaemonActor(t)

		res := workerReservation("exec-1", clock.now())
		reserved, err := svc.Reserve(t.Context(), res, principal)
		if err != nil || reserved.Existing {
			t.Fatalf("Reserve() = %#v, %v; want fresh reservation", reserved, err)
		}
		// Duplicate idempotency key does not emit a second enqueued hook.
		dup, err := svc.Reserve(t.Context(), res, principal)
		if err != nil || !dup.Existing {
			t.Fatalf("Reserve(duplicate) = %#v, %v; want Existing=true", dup, err)
		}

		claim, err := svc.Claim(t.Context(), ClaimRequest{
			Key:           res.Key,
			CellEpoch:     res.CellEpoch,
			LeaseDuration: time.Minute,
		}, principal)
		if err != nil {
			t.Fatalf("Claim() error = %v", err)
		}
		if hookSink.preClaimInTx {
			t.Fatal("pre_claim hook ran inside writer transaction, want outside tx")
		}
		fence := Fence{Key: res.Key, ClaimToken: claim.ClaimToken, CellEpoch: res.CellEpoch}
		if _, err := svc.StartAction(t.Context(), fence, principal); err != nil {
			t.Fatalf("StartAction() error = %v", err)
		}
		if err := svc.BindSession(t.Context(), fence, "sess-1"); err != nil {
			t.Fatalf("BindSession() error = %v", err)
		}
		clock.advance(10 * time.Second)
		hb, err := svc.Heartbeat(t.Context(), fence, Usage{TokensUsed: 120, LeaseDuration: time.Minute})
		if err != nil || hb.TokensUsed != 120 {
			t.Fatalf("Heartbeat() = %#v, %v; want tokens=120", hb, err)
		}
		state, err := svc.Complete(t.Context(), fence, Completion{
			Result:     json.RawMessage(`{"ok":true}`),
			TokensUsed: 50, // lower than heartbeat -> monotonic max keeps 120
		}, principal)
		if err != nil || state.Status != StatusCompleted {
			t.Fatalf("Complete() = %#v, %v; want completed", state, err)
		}
		stored, err := svc.GetExecution(t.Context(), "exec-1")
		if err != nil || stored.TokensUsed != 120 {
			t.Fatalf("GetExecution() tokens = %d, err = %v; want monotonic 120", stored.TokensUsed, err)
		}
		for _, payload := range hookSink.rawPayloads {
			if strings.Contains(payload, claim.ClaimToken) {
				t.Fatalf("hook payload leaked raw claim token: %s", payload)
			}
		}
		wantEvents := []hooks.HookEvent{
			hooks.HookLoopExecutionEnqueued,
			hooks.HookLoopExecutionPreClaim,
			hooks.HookLoopExecutionClaimed,
			hooks.HookLoopExecutionLeaseExtended,
			hooks.HookLoopExecutionCompleted,
		}
		if len(hookSink.events) != len(wantEvents) {
			t.Fatalf("hook events = %v, want %v", hookSink.events, wantEvents)
		}
		for i, want := range wantEvents {
			if hookSink.events[i] != want {
				t.Fatalf("hook[%d] = %q, want %q", i, hookSink.events[i], want)
			}
		}
	})

	t.Run("Should enforce pre_claim denial without mutating state", func(t *testing.T) {
		t.Parallel()

		store := newInMemoryStore()
		clock := newTestClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
		hookSink := &recordingHooks{preClaimDeny: "quota paused"}
		svc, err := NewService(WithStore(store), WithClock(clock.now), WithHookDispatcher(hookSink))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		principal := mustDaemonActor(t)
		res := workerReservation("exec-denied", clock.now())
		if _, err := svc.Reserve(t.Context(), res, principal); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		if _, err := svc.Claim(t.Context(), ClaimRequest{Key: res.Key, CellEpoch: 1}, principal); !errors.Is(
			err,
			ErrPermissionDenied,
		) {
			t.Fatalf("Claim(denied) error = %v, want ErrPermissionDenied", err)
		}
		exec, err := svc.GetExecution(t.Context(), "exec-denied")
		if err != nil || exec.Status != StatusQueued {
			t.Fatalf("denied execution status = %q, err = %v; want queued", exec.Status, err)
		}
	})

	t.Run("Should keep coordinator 64 KiB control limit independent and reject raw tokens first", func(t *testing.T) {
		t.Parallel()

		store := newInMemoryStore()
		clock := newTestClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
		svc, err := NewService(
			WithStore(store),
			WithClock(clock.now),
			WithActionResultMaxBytes(64), // small action limit; control limit stays 64 KiB
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		principal := mustDaemonActor(t)
		res := workerReservation("exec-control", clock.now())
		if _, err := svc.Reserve(t.Context(), res, principal); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		claim, err := svc.Claim(t.Context(), ClaimRequest{Key: res.Key, CellEpoch: 1}, principal)
		if err != nil {
			t.Fatalf("Claim() error = %v", err)
		}
		fence := Fence{Key: res.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1}

		// Raw claim token in control payload must be rejected (ErrValidation), never silently redacted.
		rawToken, err := actor.NewClaimToken()
		if err != nil {
			t.Fatalf("NewClaimToken() error = %v", err)
		}
		leaked := json.RawMessage(`{"kind":"loop_action","payload":{"secret":"` + rawToken + `"}}`)
		if _, err := svc.Complete(t.Context(), fence, Completion{
			Result:         leaked,
			ControlPending: true,
		}, principal); !errors.Is(err, ErrValidation) {
			t.Fatalf("Complete(raw token in control) error = %v, want ErrValidation", err)
		}

		// Oversized control payload (> 64 KiB) fails with ErrPayloadTooLarge.
		oversized := json.RawMessage(`{"kind":"loop_action","payload":{"blob":"` +
			strings.Repeat("x", MaxControlResultBytes+16) + `"}}`)
		if _, err := svc.Complete(t.Context(), fence, Completion{
			Result:         oversized,
			ControlPending: true,
		}, principal); !errors.Is(err, ErrPayloadTooLarge) {
			t.Fatalf("Complete(oversized control) error = %v, want ErrPayloadTooLarge", err)
		}

		// Control payload larger than action limit (64B) but within 64 KiB succeeds.
		validControl := json.RawMessage(`{"kind":"loop_action","payload":{"note":"` +
			strings.Repeat("a", 200) + `"}}`)
		state, err := svc.Complete(t.Context(), fence, Completion{
			Result:         validControl,
			ControlPending: true,
			TokensUsed:     77,
		}, principal)
		if err != nil || state.Status != StatusCompleted {
			t.Fatalf("Complete(valid control) = %#v, %v; want completed", state, err)
		}
	})

	t.Run("Should release fenced and session leases and recover expired or boot leases", func(t *testing.T) {
		t.Parallel()

		store := newInMemoryStore()
		clock := newTestClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
		hookSink := &recordingHooks{}
		svc, err := NewService(WithStore(store), WithClock(clock.now), WithHookDispatcher(hookSink))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		principal := mustDaemonActor(t)

		res := workerReservation("exec-rel", clock.now())
		if _, err := svc.Reserve(t.Context(), res, principal); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		claim, err := svc.Claim(t.Context(), ClaimRequest{
			Key:           res.Key,
			CellEpoch:     1,
			LeaseDuration: time.Minute,
		}, principal)
		if err != nil {
			t.Fatalf("Claim() error = %v", err)
		}
		fence := Fence{Key: res.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1}
		if err := svc.BindSession(t.Context(), fence, "sess-rel"); err != nil {
			t.Fatalf("BindSession() error = %v", err)
		}
		releasedKeys, err := svc.ReleaseSession(t.Context(), SessionRelease{
			ReadScope:   res.ReadScope,
			WorkspaceID: res.WorkspaceID,
			SessionID:   "sess-rel",
			Reason:      "session closed",
		}, principal)
		if err != nil || len(releasedKeys) != 1 || releasedKeys[0] != res.Key {
			t.Fatalf("ReleaseSession() = %#v, %v; want 1 released key", releasedKeys, err)
		}

		// Re-claim, reserve settlement, verify expired recovery skips reserved execution.
		claim2, err := svc.Claim(t.Context(), ClaimRequest{
			Key:           res.Key,
			CellEpoch:     1,
			LeaseDuration: time.Minute,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(reclaim) error = %v", err)
		}
		fence2 := Fence{Key: res.Key, ClaimToken: claim2.ClaimToken, CellEpoch: 1}
		releaseSettlement, err := svc.ReserveSettlement(t.Context(), fence2, clock.now(), principal)
		if err != nil {
			t.Fatalf("ReserveSettlement() error = %v", err)
		}
		if _, dupErr := svc.ReserveSettlement(t.Context(), fence2, clock.now(), principal); !errors.Is(
			dupErr,
			ErrSettlementInProgress,
		) {
			t.Fatalf("ReserveSettlement(dup) error = %v, want ErrSettlementInProgress", dupErr)
		}
		clock.advance(2 * time.Minute)
		recovered, err := svc.RecoverExpired(t.Context(), ExpiredLeaseRecovery{Reason: "lease_timeout"}, principal)
		if err != nil || len(recovered) != 0 {
			t.Fatalf("RecoverExpired(while settlement reserved) = %#v, %v; want none", recovered, err)
		}
		releaseSettlement()

		// First expiration requeues (attempt 1 + recovery 0 < max_attempts 2 -> recovery_count 1).
		recovered, err = svc.RecoverExpired(t.Context(), ExpiredLeaseRecovery{Reason: "lease_timeout"}, principal)
		if err != nil || len(recovered) != 1 || recovered[0].Exhausted || recovered[0].Execution.RecoveryCount != 1 {
			t.Fatalf("RecoverExpired(first) = %#v, %v; want requeued recovery_count=1", recovered, err)
		}

		// Boot recovery: mark_running requires bound session; requeue works from claimed.
		claim3, err := svc.Claim(t.Context(), ClaimRequest{
			Key:           res.Key,
			CellEpoch:     1,
			LeaseDuration: time.Minute,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(3) error = %v", err)
		}
		if _, err := svc.RecoverOnBoot(t.Context(), BootRecoveryRequest{
			Key:    res.Key,
			Action: BootRecoveryMarkRunning,
			Reason: "daemon_restart",
		}, principal); !errors.Is(err, ErrInvalidStatusTransition) {
			t.Fatalf("RecoverOnBoot(mark_running without session) error = %v, want ErrInvalidStatusTransition", err)
		}
		if err := svc.BindSession(t.Context(), Fence{
			Key: res.Key, ClaimToken: claim3.ClaimToken, CellEpoch: 1,
		}, "sess-boot"); err != nil {
			t.Fatalf("BindSession(boot) error = %v", err)
		}
		bootExec, err := svc.RecoverOnBoot(t.Context(), BootRecoveryRequest{
			Key:    res.Key,
			Action: BootRecoveryMarkRunning,
			Reason: "daemon_restart",
		}, principal)
		if err != nil || bootExec.Status != StatusRunning {
			t.Fatalf("RecoverOnBoot(mark_running) = %#v, %v; want running", bootExec, err)
		}
		if _, err := svc.RecoverOnBoot(t.Context(), BootRecoveryRequest{
			Key:    res.Key,
			Action: BootRecoveryFail,
			Reason: "daemon_restart",
		}, principal); !errors.Is(err, ErrValidation) {
			t.Fatalf("RecoverOnBoot(fail) error = %v, want ErrValidation", err)
		}

		// Goal segments can requeue from starting or running on boot so daemon restart recovers unbound Goal leases.
		for _, tc := range []struct {
			name   string
			execID string
			status Status
		}{
			{name: "starting", execID: "exec-goal-boot-starting", status: StatusStarting},
			{name: "running", execID: "exec-goal-boot-running", status: StatusRunning},
		} {
			goalRes := workerReservation(tc.execID, clock.now())
			goalRes.Kind = KindGoalSegment
			goalRes.GoalControlEpoch = new(int64(1))
			if _, err := svc.Reserve(t.Context(), goalRes, principal); err != nil {
				t.Fatalf("Reserve(%s) error = %v", tc.name, err)
			}
			goalClaim, err := svc.Claim(t.Context(), ClaimRequest{
				Key:           goalRes.Key,
				CellEpoch:     1,
				LeaseDuration: time.Minute,
			}, principal)
			if err != nil {
				t.Fatalf("Claim(%s) error = %v", tc.name, err)
			}
			goalFence := Fence{Key: goalRes.Key, ClaimToken: goalClaim.ClaimToken, CellEpoch: 1}
			if tc.status == StatusRunning {
				if _, err := svc.StartAction(t.Context(), goalFence, principal); err != nil {
					t.Fatalf("StartAction(%s) error = %v", tc.name, err)
				}
			} else {
				if err := store.WithExecutionMutation(t.Context(), "mark starting", func(tx mutationStore) error {
					current, readErr := tx.ReadExecutionLease(t.Context(), goalRes.Key)
					if readErr != nil {
						return readErr
					}
					return tx.StartExecution(t.Context(), StartMutation{
						previous: current,
						status:   StatusStarting,
						at:       clock.now(),
					})
				}); err != nil {
					t.Fatalf("StartExecution(%s) error = %v", tc.name, err)
				}
			}
			requeuedGoal, err := svc.RecoverOnBoot(t.Context(), BootRecoveryRequest{
				Key:    goalRes.Key,
				Action: BootRecoveryRequeue,
				Reason: "daemon_restart",
			}, principal)
			if err != nil || requeuedGoal.Status != StatusQueued || !requeuedGoal.StartedAt.IsZero() {
				t.Fatalf(
					"RecoverOnBoot(goal %s requeue) = %#v, %v; want queued with cleared started_at",
					tc.name,
					requeuedGoal,
					err,
				)
			}
		}
	})
}
