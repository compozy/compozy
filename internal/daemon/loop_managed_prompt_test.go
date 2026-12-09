package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

// stubGoalPromptStore serves the managed prompt port surface the binder exercises. Every other
// TurnStore method stays unimplemented through the embedded interface.
type stubGoalPromptStore struct {
	goalpkg.TurnStore

	prepareRequest goalpkg.PreparePromptRequest
	prepareTicket  goalpkg.PromptTicket
	prepareErr     error

	entry    store.SessionInputQueueEntry
	entryErr error

	run    looppkg.Run
	runErr error

	checkpoint goalpkg.Checkpoint
	loadErr    error
}

func (s *stubGoalPromptStore) PrepareGoalPrompt(
	_ context.Context,
	req goalpkg.PreparePromptRequest,
) (goalpkg.PromptTicket, error) {
	s.prepareRequest = req
	return s.prepareTicket, s.prepareErr
}

func (s *stubGoalPromptStore) GetSessionInputQueueEntryByID(
	context.Context,
	string,
) (store.SessionInputQueueEntry, error) {
	return s.entry, s.entryErr
}

func (s *stubGoalPromptStore) GetLoopRunByID(context.Context, looppkg.RunID) (looppkg.Run, error) {
	return s.run, s.runErr
}

func (s *stubGoalPromptStore) LoadCheckpoint(context.Context, goalpkg.TurnKey) (goalpkg.Checkpoint, error) {
	return s.checkpoint, s.loadErr
}

type stubManagedInputs struct {
	onNotify func()
	waitErr  error
	notified string
	canceled session.ManagedInputOwner
	waited   session.ManagedInputOwner
}

func (s *stubManagedInputs) NotifyManagedInputReady(sessionID string) {
	s.notified = sessionID
	if s.onNotify != nil {
		s.onNotify()
	}
}

func (s *stubManagedInputs) CancelManagedInputLease(owner session.ManagedInputOwner) bool {
	s.canceled = owner
	return true
}

func (s *stubManagedInputs) WaitManagedInputLease(
	_ context.Context,
	owner session.ManagedInputOwner,
) error {
	s.waited = owner
	return s.waitErr
}

func managedGoalProjectionFixture() (looppkg.ActionSessionBinding, looppkg.ActionPromptRequest) {
	binding := looppkg.ActionSessionBinding{
		WorkspaceID:  "ws-goal-projection",
		LoopRunID:    "run-goal-projection",
		SessionID:    "sess-goal-projection",
		Handle:       "handle-goal-projection",
		ControlEpoch: 1,
		BindingEpoch: 1,
	}
	request := looppkg.ActionPromptRequest{
		PromptID: "prompt-goal-projection",
		Kind:     "work",
		Message:  "Ship the release",
		Owner: looppkg.ActionPromptOwner{
			LoopRunID:    binding.LoopRunID,
			TaskRunID:    "task-run-goal-projection",
			Generation:   1,
			NodeID:       "converge",
			ItemIndex:    0,
			ControlEpoch: binding.ControlEpoch,
			BindingEpoch: binding.BindingEpoch,
		},
	}
	return binding, request
}

// Invariant: goal_report availability follows Goal prompt state, so the epoch advances exactly once
// per prompt transition (bind, settle, cancellation) and never while the prompt stays bound.
// Owner: daemon managed Goal binder; canonical managed prompt suite.
func TestLoopManagedPromptShouldInvalidateGoalToolProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should advance the epoch before waking the queue on prompt bind", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		binding, request := managedGoalProjectionFixture()
		prompts := &stubGoalPromptStore{
			prepareTicket: goalpkg.PromptTicket{
				QueueEntryID: "goalq_projection", PromptID: request.PromptID,
			},
		}
		invalidations := 0
		epochAtNotify := -1
		inputs := &stubManagedInputs{onNotify: func() { epochAtNotify = invalidations }}
		binder := &loopActionSessionBinder{
			prompts:          prompts,
			managedInputs:    inputs,
			goalToolsChanged: func() { invalidations++ },
		}

		ticket, err := binder.PrepareActionPrompt(ctx, binding, request)
		if err != nil {
			t.Fatalf("PrepareActionPrompt() error = %v", err)
		}
		if ticket.QueueEntryID != "goalq_projection" || ticket.PromptID != request.PromptID {
			t.Fatalf("PrepareActionPrompt() ticket = %#v", ticket)
		}
		if !strings.HasPrefix(prompts.prepareRequest.QueueEntryID, "goalq_") {
			t.Fatalf(
				"prepared queue entry = %q, want a deterministic goal queue id",
				prompts.prepareRequest.QueueEntryID,
			)
		}
		if invalidations != 1 {
			t.Fatalf("projection invalidations = %d, want 1", invalidations)
		}
		if epochAtNotify != 1 {
			t.Fatalf("epoch at managed-input wake = %d, want the advance to land first", epochAtNotify)
		}
		if inputs.notified != binding.SessionID {
			t.Fatalf("notified session = %q, want %q", inputs.notified, binding.SessionID)
		}
	})

	t.Run("Should leave the epoch unchanged when the prompt cannot be prepared", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		binding, request := managedGoalProjectionFixture()
		prepareErr := errors.New("prepare failed")
		invalidations := 0
		inputs := &stubManagedInputs{}
		binder := &loopActionSessionBinder{
			prompts:          &stubGoalPromptStore{prepareErr: prepareErr},
			managedInputs:    inputs,
			goalToolsChanged: func() { invalidations++ },
		}

		if _, err := binder.PrepareActionPrompt(ctx, binding, request); !errors.Is(err, prepareErr) {
			t.Fatalf("PrepareActionPrompt() error = %v, want %v", err, prepareErr)
		}
		if invalidations != 0 {
			t.Fatalf("projection invalidations = %d, want 0", invalidations)
		}
		if inputs.notified != "" {
			t.Fatalf("notified session = %q, want no wake", inputs.notified)
		}
	})

	t.Run("Should advance the epoch once when the prompt settles", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		_, request := managedGoalProjectionFixture()
		settledAt := time.Now().UTC()
		entry := store.SessionInputQueueEntry{
			PromptID:           request.PromptID,
			OwnerKind:          loopManagedGoalKind,
			TerminalAt:         &settledAt,
			TerminalKind:       string(looppkg.ActionPromptOutcomeCompleted),
			TerminalStopReason: "end_turn",
		}
		invalidations := 0
		binder := &loopActionSessionBinder{
			prompts:          &stubGoalPromptStore{entry: entry},
			managedInputs:    &stubManagedInputs{},
			goalToolsChanged: func() { invalidations++ },
		}

		result, err := binder.AwaitActionPrompt(ctx, looppkg.ActionPromptTicket{
			QueueEntryID: "goalq_projection", PromptID: request.PromptID,
		})
		if err != nil {
			t.Fatalf("AwaitActionPrompt() error = %v", err)
		}
		if result.Outcome != looppkg.ActionPromptOutcomeCompleted {
			t.Fatalf("AwaitActionPrompt() result = %#v", result)
		}
		if invalidations != 1 {
			t.Fatalf("projection invalidations = %d, want 1", invalidations)
		}
	})

	t.Run("Should advance the epoch when a fenced prompt settles", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		_, request := managedGoalProjectionFixture()
		entry := store.SessionInputQueueEntry{
			PromptID:        request.PromptID,
			OwnerKind:       loopManagedGoalKind,
			FenceKind:       string(looppkg.ActionPromptOutcomeControlFenced),
			FenceReasonCode: "goal_control_fenced",
		}
		invalidations := 0
		binder := &loopActionSessionBinder{
			prompts:          &stubGoalPromptStore{entry: entry},
			managedInputs:    &stubManagedInputs{},
			goalToolsChanged: func() { invalidations++ },
		}

		if _, err := binder.AwaitActionPrompt(ctx, looppkg.ActionPromptTicket{
			QueueEntryID: "goalq_projection", PromptID: request.PromptID,
		}); err != nil {
			t.Fatalf("AwaitActionPrompt() error = %v", err)
		}
		if invalidations != 1 {
			t.Fatalf("projection invalidations = %d, want 1", invalidations)
		}
	})

	t.Run("Should keep the epoch unchanged while the prompt is still bound", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(testutil.Context(t))
		cancel()
		_, request := managedGoalProjectionFixture()
		entry := store.SessionInputQueueEntry{PromptID: request.PromptID, OwnerKind: loopManagedGoalKind}
		invalidations := 0
		binder := &loopActionSessionBinder{
			prompts:          &stubGoalPromptStore{entry: entry},
			managedInputs:    &stubManagedInputs{},
			goalToolsChanged: func() { invalidations++ },
		}

		if _, err := binder.AwaitActionPrompt(ctx, looppkg.ActionPromptTicket{
			QueueEntryID: "goalq_projection", PromptID: request.PromptID,
		}); err == nil {
			t.Fatal("AwaitActionPrompt() error = nil, want the canceled context")
		}
		if invalidations != 0 {
			t.Fatalf("projection invalidations = %d, want 0", invalidations)
		}
	})

	t.Run("Should advance the epoch once after cancellation drains the prompt", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		binding, request := managedGoalProjectionFixture()
		owner := request.Owner
		checkpoint := goalpkg.Checkpoint{
			Key: goalpkg.TurnKey{
				WorkspaceID: binding.WorkspaceID,
				LoopRunID:   owner.LoopRunID,
				Generation:  owner.Generation,
				NodeID:      owner.NodeID,
				ItemIndex:   owner.ItemIndex,
			},
			ControlEpoch:  owner.ControlEpoch,
			BindingEpoch:  owner.BindingEpoch,
			TaskRunID:     owner.TaskRunID,
			QueueEntryID:  "goalq_projection",
			PromptID:      "prompt-goal-projection",
			PromptAttempt: owner.PromptAttempt,
			SessionID:     binding.SessionID,
		}
		invalidations := 0
		inputs := &stubManagedInputs{}
		binder := &loopActionSessionBinder{
			prompts: &stubGoalPromptStore{
				run:        looppkg.Run{WorkspaceID: binding.WorkspaceID, ID: owner.LoopRunID},
				checkpoint: checkpoint,
			},
			managedInputs:    inputs,
			goalToolsChanged: func() { invalidations++ },
		}

		if err := binder.CancelActionPrompts(ctx, owner); err != nil {
			t.Fatalf("CancelActionPrompts() error = %v", err)
		}
		if inputs.canceled.QueueEntryID != "goalq_projection" ||
			inputs.waited.QueueEntryID != "goalq_projection" {
			t.Fatalf("canceled/wait owners = %#v / %#v", inputs.canceled, inputs.waited)
		}
		if invalidations != 1 {
			t.Fatalf("projection invalidations = %d, want 1", invalidations)
		}
	})

	t.Run("Should keep the epoch unchanged when cancellation cannot drain", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		binding, request := managedGoalProjectionFixture()
		owner := request.Owner
		checkpoint := goalpkg.Checkpoint{
			Key: goalpkg.TurnKey{
				WorkspaceID: binding.WorkspaceID,
				LoopRunID:   owner.LoopRunID,
				Generation:  owner.Generation,
				NodeID:      owner.NodeID,
				ItemIndex:   owner.ItemIndex,
			},
			ControlEpoch: owner.ControlEpoch,
			BindingEpoch: owner.BindingEpoch,
			TaskRunID:    owner.TaskRunID,
			SessionID:    binding.SessionID,
		}
		invalidations := 0
		binder := &loopActionSessionBinder{
			prompts: &stubGoalPromptStore{
				run:        looppkg.Run{WorkspaceID: binding.WorkspaceID, ID: owner.LoopRunID},
				checkpoint: checkpoint,
			},
			managedInputs:    &stubManagedInputs{waitErr: errors.New("lease still live")},
			goalToolsChanged: func() { invalidations++ },
		}

		if err := binder.CancelActionPrompts(ctx, owner); err == nil {
			t.Fatal("CancelActionPrompts() error = nil, want the drain failure")
		}
		if invalidations != 0 {
			t.Fatalf("projection invalidations = %d, want 0", invalidations)
		}
	})
}
