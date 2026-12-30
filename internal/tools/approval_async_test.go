package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	storepkg "github.com/compozy/compozy/internal/store"
)

func TestAsyncApprovalCoordinator(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the uncertain operation identity on a refused twin", func(t *testing.T) {
		t.Parallel()
		failure := NewToolError(
			ErrorCodeOperationUncertain,
			"send",
			"Check operation op-442 with mail_list.",
			ErrToolConflict,
		)
		dispatcher := &recordingApprovalDispatcher{err: failure}
		coordinator := newTestApprovalCoordinator(t, newMemoryApprovalStore(), dispatcher)
		request := testApprovalRequest("refused-twin")
		request.ContainsSecretArguments = false
		ticket, err := coordinator.Begin(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		if err := coordinator.Resolve(approvalContext(t), ticket.ApprovalID, ApprovalApproved); err != nil {
			t.Fatal(err)
		}
		status := waitForApprovalStatus(t, coordinator, ticket.ApprovalID, ApprovalFailed)
		var detail struct {
			Code    ErrorCode
			Message string
		}
		if err := json.Unmarshal(
			status.Error,
			&detail,
		); err != nil || detail.Code != failure.Code || detail.Message != failure.Message ||
			dispatcher.calls() != 1 {
			t.Fatalf("refused approval: %s, %v", status.Error, err)
		}
	})
	t.Run("Should reject secret-bearing arguments before persistence", func(t *testing.T) {
		t.Parallel()
		store := newMemoryApprovalStore()
		coordinator := newTestApprovalCoordinator(t, store, &recordingApprovalDispatcher{})
		_, err := coordinator.Begin(t.Context(), testApprovalRequest("secret-invocation"))
		if !errors.Is(err, ErrCannotDeferSecrets) {
			t.Fatalf("Begin(secret) error = %v, want ErrCannotDeferSecrets", err)
		}
		if got := store.count(); got != 0 {
			t.Fatalf("persisted approvals = %d, want 0", got)
		}
	})

	t.Run("Should reject an approval without a profile", func(t *testing.T) {
		t.Parallel()
		approvalStore := newMemoryApprovalStore()
		coordinator := newTestApprovalCoordinator(t, approvalStore, &recordingApprovalDispatcher{})
		request := testApprovalRequest("missing-profile")
		request.ProfileID = ""
		_, err := coordinator.Begin(t.Context(), request)
		if err == nil || !strings.Contains(err.Error(), "profile_id is required") {
			t.Fatalf("Begin(missing profile) error = %v, want profile_id is required", err)
		}
		if got := approvalStore.count(); got != 0 {
			t.Fatalf("persisted approvals = %d, want 0", got)
		}
	})

	t.Run("Should hide and preserve approvals from a foreign profile", func(t *testing.T) {
		t.Parallel()
		approvalStore := newMemoryApprovalStore()
		coordinator := newTestApprovalCoordinator(t, approvalStore, &recordingApprovalDispatcher{})
		request := testApprovalRequest("foreign-profile")
		request.ContainsSecretArguments = false
		ticket, err := coordinator.Begin(t.Context(), request)
		if err != nil {
			t.Fatalf("Begin() error = %v", err)
		}
		foreignContext := WithApprovalProfile(t.Context(), "01ARZ3NDEKTSV4RRFFQ69G5FAV")
		if _, err := coordinator.Status(foreignContext, ticket.ApprovalID); !errors.Is(err, ErrApprovalNotFound) {
			t.Fatalf("Status(foreign profile) error = %v, want ErrApprovalNotFound", err)
		}
		if err := coordinator.Cancel(foreignContext, ticket.ApprovalID); !errors.Is(err, ErrApprovalNotFound) {
			t.Fatalf("Cancel(foreign profile) error = %v, want ErrApprovalNotFound", err)
		}
		status, err := coordinator.Status(approvalContext(t), ticket.ApprovalID)
		if err != nil {
			t.Fatalf("Status(owner) error = %v", err)
		}
		if status.ApprovalStatus != ApprovalPending {
			t.Fatalf("owner approval status = %q, want %q", status.ApprovalStatus, ApprovalPending)
		}
	})

	t.Run("Should resolve once and dispatch an approved invocation exactly once [E2E-024]", func(t *testing.T) {
		t.Parallel()
		store := newMemoryApprovalStore()
		releaseDispatch := make(chan struct{}, 1)
		t.Cleanup(func() {
			select {
			case releaseDispatch <- struct{}{}:
			default:
			}
		})
		dispatcher := &recordingApprovalDispatcher{
			result: json.RawMessage(`{"ok":true}`), release: releaseDispatch,
		}
		coordinator := newTestApprovalCoordinator(t, store, dispatcher)
		request := testApprovalRequest("invocation-one")
		request.ContainsSecretArguments = false
		ticket, err := coordinator.Begin(t.Context(), request)
		if err != nil {
			t.Fatalf("Begin() error = %v", err)
		}
		if err := coordinator.Resolve(approvalContext(t), ticket.ApprovalID, ApprovalApproved); err != nil {
			t.Fatalf("Resolve(approved) error = %v", err)
		}
		claimed, err := coordinator.Status(approvalContext(t), ticket.ApprovalID)
		if err != nil {
			t.Fatalf("Status(claimed) error = %v", err)
		}
		if claimed.ProfileID != storepkg.DefaultProfileID || claimed.ExecutionStatus != ApprovalDispatching ||
			!claimed.ResumeFence {
			t.Fatalf("Status(claimed) = %#v, want fenced dispatch before Resolve returns", claimed)
		}
		releaseDispatch <- struct{}{}
		if err := coordinator.Resolve(approvalContext(t), ticket.ApprovalID, ApprovalApproved); !errors.Is(
			err,
			ErrApprovalTerminal,
		) {
			t.Fatalf("Resolve(duplicate) error = %v, want ErrApprovalTerminal", err)
		}
		status := waitForApprovalStatus(t, coordinator, ticket.ApprovalID, ApprovalCompleted)
		if string(status.Result) != `{"ok":true}` || !status.ResumeFence {
			t.Fatalf("Status() = %#v, want fenced completed result", status)
		}
		if got := dispatcher.calls(); got != 1 {
			t.Fatalf("dispatch calls = %d, want 1", got)
		}
	})

	t.Run("Should recover ambiguous dispatches as uncertain without replay", func(t *testing.T) {
		t.Parallel()
		store := newMemoryApprovalStore()
		now := time.Now().UTC()
		store.seed(&ApprovalStatus{
			ApprovalID: "apr_dispatching", ProfileID: storepkg.DefaultProfileID,
			WorkspaceID: "workspace-a", InvocationID: "invocation-a",
			Target: ApprovalTarget{Kind: ApprovalTargetTool, ToolID: "compozy__test"}, Args: json.RawMessage(`{}`),
			ApprovalStatus: ApprovalApproved, ExecutionStatus: ApprovalDispatching,
			RequestedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute), ResumeFence: true,
		})
		store.seed(&ApprovalStatus{
			ApprovalID: "apr_expired", ProfileID: storepkg.DefaultProfileID,
			WorkspaceID: "workspace-a", InvocationID: "invocation-b",
			Target: ApprovalTarget{Kind: ApprovalTargetTool, ToolID: "compozy__test"}, Args: json.RawMessage(`{}`),
			ApprovalStatus: ApprovalPending, RequestedAt: now.Add(-time.Minute), ExpiresAt: now.Add(-time.Second),
		})
		dispatcher := &recordingApprovalDispatcher{}
		coordinator := newTestApprovalCoordinator(t, store, dispatcher)
		if err := coordinator.Recover(t.Context()); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}
		dispatching, err := coordinator.Status(approvalContext(t), "apr_dispatching")
		if err != nil {
			t.Fatalf("Status(dispatching) error = %v", err)
		}
		expired, err := coordinator.Status(approvalContext(t), "apr_expired")
		if err != nil {
			t.Fatalf("Status(expired) error = %v", err)
		}
		if dispatching.ExecutionStatus != ApprovalUncertain || expired.ApprovalStatus != ApprovalTimedOut {
			t.Fatalf("recovered statuses = %#v / %#v", dispatching, expired)
		}
		if got := dispatcher.calls(); got != 0 {
			t.Fatalf("dispatch calls after recovery = %d, want 0", got)
		}
	})

	t.Run("Should complete denial and timeout without dispatch [IT-009][IT-010][E2E-024]", func(t *testing.T) {
		t.Parallel()

		t.Run("Should deny and close the pending completion", func(t *testing.T) {
			t.Parallel()
			store := newMemoryApprovalStore()
			dispatcher := &recordingApprovalDispatcher{}
			coordinator := newTestApprovalCoordinator(t, store, dispatcher)
			request := testApprovalRequest("invocation-denied")
			request.ContainsSecretArguments = false
			ticket, err := coordinator.Begin(t.Context(), request)
			if err != nil {
				t.Fatalf("Begin() error = %v", err)
			}
			if err := coordinator.Resolve(approvalContext(t), ticket.ApprovalID, ApprovalDenied); err != nil {
				t.Fatalf("Resolve(denied) error = %v", err)
			}
			select {
			case <-ticket.Completion:
			case <-time.After(time.Second):
				t.Fatal("denied approval did not close completion")
			}
			status, err := coordinator.Status(approvalContext(t), ticket.ApprovalID)
			if err != nil || status.ApprovalStatus != ApprovalDenied || dispatcher.calls() != 0 {
				t.Fatalf("denied status = %#v, error = %v, dispatches = %d", status, err, dispatcher.calls())
			}
		})

		t.Run("Should time out and close the pending completion", func(t *testing.T) {
			t.Parallel()
			store := newMemoryApprovalStore()
			dispatcher := &recordingApprovalDispatcher{}
			coordinator := newTestApprovalCoordinator(t, store, dispatcher)
			request := testApprovalRequest("invocation-timeout")
			request.ContainsSecretArguments = false
			request.ExpiresAt = time.Now().UTC().Add(50 * time.Millisecond)
			ticket, err := coordinator.Begin(t.Context(), request)
			if err != nil {
				t.Fatalf("Begin() error = %v", err)
			}
			select {
			case <-ticket.Completion:
			case <-time.After(2 * time.Second):
				t.Fatal("timed-out approval did not close completion")
			}
			status, err := coordinator.Status(approvalContext(t), ticket.ApprovalID)
			if err != nil || status.ApprovalStatus != ApprovalTimedOut || dispatcher.calls() != 0 {
				t.Fatalf("timeout status = %#v, error = %v, dispatches = %d", status, err, dispatcher.calls())
			}
		})
	})

	t.Run("Should resolve a late disconnected-client dispatch exactly once [IT-010]", func(t *testing.T) {
		t.Parallel()
		store := newMemoryApprovalStore()
		dispatcher := &recordingApprovalDispatcher{err: errors.New("client disconnected")}
		coordinator := newTestApprovalCoordinator(t, store, dispatcher)
		request := testApprovalRequest("invocation-disconnected")
		request.ContainsSecretArguments = false
		request.Target = ApprovalTarget{Kind: ApprovalTargetClientOp, Payload: json.RawMessage(`{"client":"gone"}`)}
		ticket, err := coordinator.Begin(t.Context(), request)
		if err != nil {
			t.Fatalf("Begin() error = %v", err)
		}
		if err := coordinator.Resolve(approvalContext(t), ticket.ApprovalID, ApprovalApproved); err != nil {
			t.Fatalf("Resolve(approved) error = %v", err)
		}
		status := waitForApprovalStatus(t, coordinator, ticket.ApprovalID, ApprovalFailed)
		if dispatcher.calls() != 1 || !strings.Contains(string(status.Error), "client disconnected") {
			t.Fatalf("late dispatch = calls %d status %#v", dispatcher.calls(), status)
		}
		if err := coordinator.Resolve(approvalContext(t), ticket.ApprovalID, ApprovalApproved); !errors.Is(
			err,
			ErrApprovalTerminal,
		) {
			t.Fatalf("duplicate Resolve() error = %v, want terminal", err)
		}
	})
}

func newTestApprovalCoordinator(
	t *testing.T,
	store ApprovalPendingStore,
	dispatcher ApprovalDispatcher,
) ApprovalCoordinator {
	t.Helper()
	coordinator, err := NewApprovalCoordinator(store, dispatcher)
	if err != nil {
		t.Fatalf("NewApprovalCoordinator() error = %v", err)
	}
	t.Cleanup(func() {
		if err := coordinator.Close(); err != nil {
			t.Errorf("ApprovalCoordinator.Close() error = %v", err)
		}
	})
	return coordinator
}

func testApprovalRequest(invocationID string) ApprovalRequest {
	return ApprovalRequest{
		ProfileID:   storepkg.DefaultProfileID,
		WorkspaceID: "workspace-a", InvocationID: invocationID,
		Target: ApprovalTarget{Kind: ApprovalTargetTool, ToolID: "compozy__test"},
		Args:   json.RawMessage(`{"value":1}`), ExpiresAt: time.Now().UTC().Add(time.Hour),
		ContainsSecretArguments: true,
	}
}

func approvalContext(t *testing.T) context.Context {
	t.Helper()
	return WithApprovalProfile(t.Context(), storepkg.DefaultProfileID)
}

func waitForApprovalStatus(
	t *testing.T,
	coordinator ApprovalCoordinator,
	approvalID string,
	want ApprovalExecutionStatus,
) ApprovalStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, err := coordinator.Status(approvalContext(t), approvalID)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if status.ExecutionStatus == want {
			return status
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("approval %q did not reach %q", approvalID, want)
	return ApprovalStatus{}
}

type recordingApprovalDispatcher struct {
	mu      sync.Mutex
	count   int
	result  json.RawMessage
	err     error
	release <-chan struct{}
}

func (d *recordingApprovalDispatcher) DispatchApproval(
	_ context.Context,
	_ *ApprovalStatus,
) (json.RawMessage, error) {
	d.mu.Lock()
	d.count++
	result := append(json.RawMessage(nil), d.result...)
	err := d.err
	release := d.release
	d.mu.Unlock()
	if release != nil {
		<-release
	}
	return result, err
}

func (d *recordingApprovalDispatcher) calls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.count
}

type memoryApprovalStore struct {
	mu      sync.Mutex
	records map[string]ApprovalStatus
}

func newMemoryApprovalStore() *memoryApprovalStore {
	return &memoryApprovalStore{records: make(map[string]ApprovalStatus)}
}

func (s *memoryApprovalStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

func (s *memoryApprovalStore) seed(status *ApprovalStatus) {
	s.mu.Lock()
	s.records[status.ApprovalID] = cloneApprovalStatus(status)
	s.mu.Unlock()
}

func (s *memoryApprovalStore) CreateApproval(
	_ context.Context,
	approvalID string,
	request ApprovalRequest,
	requestedAt time.Time,
) (ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := ApprovalStatus{
		ApprovalID:     approvalID,
		ProfileID:      request.ProfileID,
		WorkspaceID:    request.WorkspaceID,
		InvocationID:   request.InvocationID,
		CommandID:      request.CommandID,
		Target:         request.Target,
		Args:           request.Args,
		ApprovalStatus: ApprovalPending,
		RequestedAt:    requestedAt,
		ExpiresAt:      request.ExpiresAt,
	}
	s.records[approvalID] = cloneApprovalStatus(&status)
	return cloneApprovalStatus(&status), nil
}

func (s *memoryApprovalStore) GetApproval(_ context.Context, approvalID string) (ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status, ok := s.records[approvalID]
	if !ok {
		return ApprovalStatus{}, ErrApprovalNotFound
	}
	return cloneApprovalStatus(&status), nil
}

func (s *memoryApprovalStore) ResolveApproval(
	_ context.Context,
	approvalID string,
	outcome ApprovalOutcome,
	resolvedAt time.Time,
) (ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status, ok := s.records[approvalID]
	if !ok {
		return ApprovalStatus{}, ErrApprovalNotFound
	}
	if status.ApprovalStatus != ApprovalPending {
		return ApprovalStatus{}, ErrApprovalTerminal
	}
	status.ApprovalStatus = outcome
	status.ResolvedAt = &resolvedAt
	if outcome == ApprovalApproved {
		status.ExecutionStatus = ApprovalDispatching
		status.ResumeFence = true
	}
	s.records[approvalID] = status
	return cloneApprovalStatus(&status), nil
}

func (s *memoryApprovalStore) CompleteApprovalExecution(
	_ context.Context,
	approvalID string,
	executionStatus ApprovalExecutionStatus,
	result json.RawMessage,
	errorPayload json.RawMessage,
	executedAt time.Time,
) (ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status, ok := s.records[approvalID]
	if !ok {
		return ApprovalStatus{}, ErrApprovalNotFound
	}
	if status.ExecutionStatus != ApprovalDispatching || !status.ResumeFence {
		return ApprovalStatus{}, ErrApprovalDispatchFenced
	}
	status.ExecutionStatus = executionStatus
	status.Result = result
	status.Error = errorPayload
	status.ExecutedAt = &executedAt
	s.records[approvalID] = cloneApprovalStatus(&status)
	return cloneApprovalStatus(&status), nil
}

func (s *memoryApprovalStore) ExpireApprovals(
	_ context.Context,
	now time.Time,
) ([]ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var expired []ApprovalStatus
	for id := range s.records {
		status := s.records[id]
		if status.ApprovalStatus == ApprovalPending && !status.ExpiresAt.After(now) {
			status.ApprovalStatus = ApprovalTimedOut
			status.ResolvedAt = &now
			s.records[id] = status
			expired = append(expired, cloneApprovalStatus(&status))
		}
	}
	return expired, nil
}

func (s *memoryApprovalStore) RecoverDispatchingApprovals(
	_ context.Context,
	now time.Time,
) ([]ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var recovered []ApprovalStatus
	for id := range s.records {
		status := s.records[id]
		if status.ApprovalStatus == ApprovalApproved && status.ExecutionStatus == ApprovalDispatching {
			status.ExecutionStatus = ApprovalUncertain
			status.ExecutedAt = &now
			s.records[id] = status
			recovered = append(recovered, cloneApprovalStatus(&status))
		}
	}
	return recovered, nil
}

func (s *memoryApprovalStore) ListPendingApprovals(_ context.Context) ([]ApprovalStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var pending []ApprovalStatus
	for id := range s.records {
		status := s.records[id]
		if status.ApprovalStatus == ApprovalPending {
			pending = append(pending, cloneApprovalStatus(&status))
		}
	}
	return pending, nil
}

func TestHeldApprovalInputs(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should refuse a credential in a normal field, terminal input and an unbound session [UT-007]",
		func(t *testing.T) {
			t.Parallel()
			store := newMemoryApprovalStore()
			dispatcher := &recordingApprovalDispatcher{}
			coordinator := newTestApprovalCoordinator(t, store, dispatcher)
			request := testApprovalRequest("held-invocation")
			request.Origin = ApprovalOriginHostedTool
			request.SessionID, request.InstanceID = "session", "instance"
			request.ContainsSecretArguments = false
			for _, input := range []string{
				`{"nested":[{"password":"value"}]}`,
				`{"note":"Authorization: Bearer abcdef0123456789abcdef0123456789"}`,
				`{"rows":[{"api\u005fkey":null}]}`,
			} {
				request.Args = json.RawMessage(input)
				if _, err := coordinator.Begin(approvalContext(t), request); !errors.Is(err, ErrCannotDeferSecrets) {
					t.Fatalf("credential check: %v", err)
				}
			}
			request.Args = json.RawMessage(`{"query":"read"}`)
			request.Target.ToolID = ToolIDTerminalRequestInput
			if _, err := coordinator.Begin(approvalContext(t), request); !errors.Is(err, ErrApprovalInvalid) {
				t.Fatalf("terminal input: %v", err)
			}
			request.Target.ToolID = "compozy__test"
			request.InstanceID = ""
			if _, err := coordinator.Begin(approvalContext(t), request); !errors.Is(err, ErrApprovalInvalid) {
				t.Fatalf("unbound session: %v", err)
			}
			if store.count() != 0 || dispatcher.calls() != 0 {
				t.Fatal("an ineligible request reached the store or dispatcher")
			}
		},
	)
	t.Run("Should normalize object order without rounding distinct integers", func(t *testing.T) {
		t.Parallel()
		digest := func(raw string) string {
			t.Helper()
			value, err := HeldInputDigest(json.RawMessage(raw))
			if err != nil {
				t.Fatal(err)
			}
			return value
		}
		a := digest(`{"key":9007199254740992,"note":"abc"}`)
		if a != digest(`{ "note": "abc", "key": 9007199254740992 }`) ||
			a == digest(`{"key":9007199254740993,"note":"abc"}`) {
			t.Fatal("held digest lost input identity")
		}
	})
	t.Run("Should reject self decisions and unauthorized cancellations", func(t *testing.T) {
		t.Parallel()
		store := newMemoryApprovalStore()
		store.seed(
			&ApprovalStatus{
				ApprovalID:     "apr_owner",
				ProfileID:      storepkg.DefaultProfileID,
				SessionID:      "owner",
				Origin:         ApprovalOriginHostedTool,
				ApprovalStatus: ApprovalPending,
				ExpiresAt:      time.Now().Add(time.Hour),
			},
		)
		coordinator, err := NewApprovalCoordinator(store, &recordingApprovalDispatcher{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := coordinator.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, resolution := range []ApprovalResolution{
			{Outcome: ApprovalApproved, DecidedBy: "session:owner"},
			{Outcome: ApprovalDenied, DecidedBy: "session:owner"},
			{Outcome: ApprovalCanceled, DecidedBy: "session:other"},
		} {
			if err := coordinator.ResolveWith(
				approvalContext(t),
				"apr_owner",
				resolution,
			); !errors.Is(
				err,
				ErrApprovalUnauthorized,
			) {
				t.Fatalf("decision %+v: %v", resolution, err)
			}
		}
		row, err := coordinator.Status(approvalContext(t), "apr_owner")
		if err != nil || row.ApprovalStatus != ApprovalPending {
			t.Fatalf("request changed: %+v %v", row, err)
		}
	})
}

func TestApprovalEdits(t *testing.T) {
	t.Parallel()
	const input = `{"to":"old@example.org","copy":["other@example.org"],"nested":{"a/b~c":"value"},"subject":"hello","body":"text","counter":9007199254740993}`
	fields := []EditableField{
		{Path: "/to", Kind: "email_list"},
		{Path: "/copy", Kind: "email_list"},
		{Path: "/nested/a~1b~0c", Kind: "text"},
		{
			Path: "/subject",
			Kind: "text",
		},
		{Path: "/body", Kind: "multiline"},
		{Path: "/missing", Kind: "text"},
		{Path: "/counter", Kind: "text"},
	}
	t.Run(
		"Should refuse an invalid change before the decision and preserve the pending input [UT-006]",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				path, value string
				secret      bool
			}{
				{"/cc", `"other@example.org"`, false},
				{"/missing", `"value"`, false},
				{"/to", `42`, false}, {"/to", `"incomplete@"`, false}, {"/to", `["new@example.org"]`, false},
				{"/copy", `"old@example.org"`, false}, {"/copy", `["new@example.org","invalid"]`, false},
				{"/copy", `[]`, false}, {"/copy", `[null]`, false}, {"/copy/0", `"new@example.org"`, false},
				{"/subject", `"line\nbreak"`, false}, {"/body", `null`, false}, {"/counter", `"number"`, false},
				{"/body", `"Authorization: Bearer abcdef0123456789abcdef0123456789"`, true},
			} {
				args, err := applyApprovalEdits(
					json.RawMessage(input),
					fields,
					map[string]json.RawMessage{tc.path: json.RawMessage(tc.value)},
				)
				if args != nil {
					t.Fatalf("field %q accepted or misclassified: %v", tc.path, err)
				}
				edit, ok := errors.AsType[*ApprovalEditError](err)
				if !ok || edit.Path != tc.path ||
					!errors.Is(err, ErrApprovalInvalid) ||
					errors.Is(err, ErrCannotDeferSecrets) != tc.secret {
					t.Fatalf("field %q accepted or misclassified: %v", tc.path, err)
				}
			}
		},
	)
	t.Run("Should accept only existing array elements and unambiguous pointers", func(t *testing.T) {
		t.Parallel()
		const raw = `{"messages":[{"body":"old"}]}`
		update := func(path string) (json.RawMessage, error) {
			return applyApprovalEdits(json.RawMessage(raw), []EditableField{{Path: path, Kind: "text"}},
				map[string]json.RawMessage{path: json.RawMessage(`"new"`)})
		}
		for _, path := range []string{"/messages/01/body", "/messages/00/body", "/messages/-/body", "/messages/1/body", "/messages/0/body~2", ""} {
			if _, err := update(path); !errors.Is(err, ErrApprovalInvalid) {
				t.Fatalf("accepted malformed path %q: %v", path, err)
			}
		}
		final, err := update("/messages/0/body")
		if err != nil || string(final) != `{"messages":[{"body":"new"}]}` {
			t.Fatalf("updated array: %s (%v)", final, err)
		}
	})
	t.Run("Should preserve other values and validate the final version before approval", func(t *testing.T) {
		t.Parallel()
		status := ApprovalStatus{
			Origin:         ApprovalOriginHostedTool,
			ApprovalStatus: ApprovalPending,
			EditableInput:  fields,
			Target:         ApprovalTarget{Kind: ApprovalTargetTool, ToolID: "mail"},
			Args:           json.RawMessage(input),
		}
		digest, err := HeldInputDigest(status.Args)
		if err != nil {
			t.Fatal(err)
		}
		status.InputDigest = digest
		edits := map[string]json.RawMessage{
			"/to": json.RawMessage(
				`"new@example.org"`,
			),
			"/copy":           json.RawMessage(`["first@example.org","second@example.org"]`),
			"/nested/a~1b~0c": json.RawMessage(`"changed"`),
			"/body":           json.RawMessage(`"first\nsecond"`),
		}
		resolution := ApprovalResolution{Outcome: ApprovalApproved, Edits: edits, DecidedBy: "human"}
		validatorErr := errors.New("invalid schema")
		coordinator := &asyncApprovalCoordinator{}
		if err := coordinator.prepareApprovalEdit(
			t.Context(),
			&status,
			&resolution,
		); !errors.Is(
			err,
			ErrApprovalInvalid,
		) {
			t.Fatalf("missing validator: %v", err)
		}
		calls := 0
		WithApprovalEditValidator(func(_ context.Context, current *ApprovalStatus, final json.RawMessage) error {
			calls++
			if string(current.Args) != input || !strings.Contains(string(final), "new@example.org") ||
				strings.Contains(string(final), "old@example.org") {
				t.Fatal("schema check did not receive both versions")
			}
			return validatorErr
		})(coordinator)
		if err := coordinator.prepareApprovalEdit(
			t.Context(),
			&status,
			&resolution,
		); !errors.Is(err, ErrApprovalInvalid) ||
			!errors.Is(err, validatorErr) {
			t.Fatalf("schema error: %v", err)
		}
		if args, _, _ := resolution.EditedInput(); args != nil {
			t.Fatal("invalid version was prepared")
		}
		validatorErr = nil
		if err := coordinator.prepareApprovalEdit(t.Context(), &status, &resolution); err != nil {
			t.Fatal(err)
		}
		args, previous, final := resolution.EditedInput()
		expected := json.RawMessage(
			`{"to":"new@example.org","copy":["first@example.org","second@example.org"],"nested":{"a/b~c":"changed"},"subject":"hello","body":"first\nsecond","counter":9007199254740993}`,
		)
		want, err := HeldInputDigest(expected)
		if err != nil || calls != 2 || previous != digest || final != want || string(status.Args) != input ||
			!strings.Contains(string(args), "9007199254740993") {
			t.Fatalf("approval changed unrelated fields: %s (%v)", args, err)
		}
	})
	t.Run("Should reject an edit with a permanent grant, a refusal, or a provider request", func(t *testing.T) {
		t.Parallel()
		store := newMemoryApprovalStore()
		dispatcher := &recordingApprovalDispatcher{}
		coordinator, err := NewApprovalCoordinator(
			store,
			dispatcher,
			WithApprovalEditValidator(func(context.Context, *ApprovalStatus, json.RawMessage) error {
				t.Fatal("invalid approval reached schema validation")
				return nil
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := coordinator.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, tc := range []struct {
			origin  ApprovalOrigin
			outcome ApprovalOutcome
			always  bool
		}{
			{ApprovalOriginHostedTool, ApprovalApproved, true}, {ApprovalOriginHostedTool, ApprovalDenied, false},
			{ApprovalOriginProviderRequest, ApprovalApproved, false}, {ApprovalOriginPalette, ApprovalApproved, false},
		} {
			store.seed(
				&ApprovalStatus{
					ApprovalID: "apr_edit",
					Origin:     tc.origin,
					ProfileID:  storepkg.DefaultProfileID,
					Target:     ApprovalTarget{Kind: ApprovalTargetTool},
					Args: json.RawMessage(
						input,
					),
					EditableInput:  fields,
					ApprovalStatus: ApprovalPending,
					ExpiresAt:      time.Now().Add(time.Hour),
				},
			)
			err := coordinator.ResolveWith(approvalContext(t), "apr_edit", ApprovalResolution{
				Outcome:     tc.outcome,
				AllowAlways: tc.always,
				Edits:       map[string]json.RawMessage{"/to": json.RawMessage(`"new@example.org"`)},
			})
			if !errors.Is(err, ErrApprovalInvalid) {
				t.Fatalf("unexpected decision: %v", err)
			}
			row, err := coordinator.Status(approvalContext(t), "apr_edit")
			if err != nil || row.ApprovalStatus != ApprovalPending || string(row.Args) != input ||
				dispatcher.calls() != 0 {
				t.Fatalf("invalid approval changed the row: %+v %v", row, err)
			}
		}
	})
}
