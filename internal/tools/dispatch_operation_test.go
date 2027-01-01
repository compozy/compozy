package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/operations"
)

type operationRecorderProbe struct {
	operations.Recorder
	receipt operations.Receipt
}

func (p *operationRecorderProbe) Finish(_ context.Context, _ string, r operations.Receipt) error {
	p.receipt = r
	return nil
}

type operationReadRegistry struct {
	Registry
	views []ToolView
}

func (r operationReadRegistry) List(context.Context, Scope) ([]ToolView, error) {
	return r.views, nil
}

func TestForwardedOperationReadTool(t *testing.T) {
	t.Parallel()
	local, remote := validDescriptor(), validDescriptor()
	remote.ID = "compozy__remote_read"
	remote.ComputerMode = ComputerModeSource
	registry := operationReadRegistry{views: []ToolView{{Descriptor: local}, {Descriptor: remote}}}
	for i := range registry.views {
		registry.views[i].Decision.Callable = true
	}
	req := CallRequest{ForwardComputer: "computer-a", Input: json.RawMessage("{}")}
	if err := req.BindOperation(
		t.Context(),
		nil,
		operations.Operation{ID: "op"},
		remote,
		true,
		false,
		registry,
		Scope{},
	); err != nil {
		t.Fatal(err)
	}
	op := req.operation
	if got := op.readTool(t.Context(), op.op); got != string(remote.ID) {
		t.Fatalf("forwarded read tool = %q", got)
	}
	other := op.op
	other.Server = operationServer(remote, "computer-b")
	if got := op.readTool(t.Context(), other); got != "" {
		t.Fatalf("cross-computer read tool = %q", got)
	}
}

func TestOperationResponse(t *testing.T) {
	t.Parallel()
	invalid := NewToolError(ErrorCodeInvalidInput, "send", "invalid", errors.New("RPC error"))
	rejected := NewToolError(ErrorCodeBackendFailed, "send", "not accepted", ErrToolBackendFailed)
	lost := NewToolError(ErrorCodeBackendFailed, "send", "unreachable", io.ErrUnexpectedEOF)
	for _, tc := range []struct {
		name, structured string
		semantic         bool
		err              error
		state            operations.State
	}{
		{"confirmed", `{"receipt":"442"}`, false, nil, operations.Confirmed},
		{"error answer", `{"error":"rejected"}`, true, nil, operations.Failed},
		{"echoed resource", `{"id":"T-12","error":"invalid status"}`, true, nil, operations.Failed},
		{"created resource", `{"id":"T-13","error":"invalid status"}`, true, nil, operations.Uncertain},
		{"failed archive", `{"message_id":"442","archive":false}`, true, nil, operations.Uncertain},
		{"successful send", `{"sent":true}`, true, nil, operations.Uncertain},
		{"lost connection", "", false, io.ErrUnexpectedEOF, operations.Uncertain},
		{"timeout", "", false, ErrToolTimedOut, operations.Uncertain},
		{"upstream timeout", "", false, NewToolError(ErrorCodeTimedOut, "send", "timeout", ErrToolTimedOut), operations.Uncertain},
		{"upstream cancellation", "", false, NewToolError(ErrorCodeCanceled, "send", "canceled", ErrToolCanceled).WithPartialResult(ToolResult{Preview: "No response."}), operations.Uncertain},
		{"before connection", "", false, DefiniteToolFailure(io.ErrClosedPipe), operations.Failed},
		{"busy stdio slots", "", false, DefiniteToolFailure(ErrToolTimedOut), operations.Failed},
		{"typed invalid input", "", false, invalid, operations.Failed},
		{"received RPC error", "", false, DefiniteToolFailure(rejected), operations.Failed},
		{"lost backend reply", "", false, lost, operations.Uncertain},
		{"rejected arguments", "", false, ErrToolInvalidInput, operations.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &operationRecorderProbe{}
			op := operationCall{
				input:  json.RawMessage(`{"ticket":{"id":"T-12"}}`),
				op:     operations.Operation{ID: "op", ToolID: "send"},
				store:  recorder,
				effect: true,
			}
			answer := ToolResult{Structured: json.RawMessage(tc.structured)}
			if tc.semantic {
				answer.Metadata = map[string]json.RawMessage{"is_error": []byte("true")}
			}
			_, err := op.finish(t.Context(), answer, tc.err)
			if recorder.receipt.State != tc.state ||
				errors.Is(err, operations.ErrUncertain) != (tc.state == operations.Uncertain) {
				t.Fatalf("receipt %s error %v", recorder.receipt.State, err)
			}
			if tc.semantic && tc.state == operations.Uncertain {
				partial, ok := partialResultFromError(err)
				if !ok || string(partial.Structured) != tc.structured ||
					!operations.PartialEffect(recorder.receipt.Result) {
					t.Fatalf("lost the completed step: %s %v", recorder.receipt.Result, err)
				}
			}
		})
	}
}

func TestApprovedOperationResponse(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the original send uncertain when a retry fails", func(t *testing.T) {
		t.Parallel()
		for _, approval := range []string{"", "retry"} {
			for _, failure := range []error{nil, ErrToolUnavailable} {
				recorder := &operationRecorderProbe{}
				call := operationCall{
					effect: true,
					store:  recorder,
					op: operations.Operation{
						ID:         "original",
						ApprovalID: approval,
						ToolID:     "send",
						State:      operations.Uncertain,
						RepeatKey:  "same-key",
					},
				}
				answer := ToolResult{Metadata: map[string]json.RawMessage{"is_error": []byte("true")}}
				call.observeBackend(answer, failure)
				_, err := call.finish(t.Context(), answer, failure)
				if !errors.Is(err, operations.ErrUncertain) {
					t.Fatalf("retry %q error = %v", approval, err)
				}
				if approval != "" {
					if status, _ := approvalExecutionFailure(err); status != ApprovalUncertain {
						t.Fatalf("retry approval = %s", status)
					}
				} else if recorder.receipt.State != operations.Uncertain {
					t.Fatalf("retry state = %s", recorder.receipt.State)
				}
			}
		}
	})
	rejected := NewToolError(ErrorCodeConflict, "send", "recipient blocked", ErrToolConflict)
	partial := NewToolError(ErrorCodeBackendFailed, "send", "archive failed", ErrToolBackendFailed).
		WithPartialResult(ToolResult{Structured: json.RawMessage(`{"sent":true,"password":"secret-value"}`)})
	answer := ToolResult{
		Preview:  "invalid recipient domain",
		Metadata: map[string]json.RawMessage{"is_error": json.RawMessage("true")},
	}
	for _, tc := range []struct {
		name   string
		answer ToolResult
		cause  error
		status ApprovalExecutionStatus
	}{
		{"semantic answer", answer, nil, ApprovalFailed},
		{"typed failure", ToolResult{}, DefiniteToolFailure(rejected), ApprovalFailed},
		{"partial failure", ToolResult{}, DefiniteToolFailure(partial), ApprovalUncertain},
		{"lost reply", ToolResult{}, io.ErrUnexpectedEOF, ApprovalUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := operationCall{
				op:     operations.Operation{ID: "op", ApprovalID: "approval", ToolID: "send"},
				effect: true,
			}
			op.observeBackend(tc.answer, tc.cause)
			if tc.cause == nil {
				if err := op.recordResult(tc.answer, true); err != nil {
					t.Fatal(err)
				}
			}
			result, err := op.finish(t.Context(), tc.answer, tc.cause)
			if err == nil {
				t.Fatal("expected an execution error")
			}
			status, detail := approvalExecutionFailure(err)
			if status != tc.status || result.Preview != tc.answer.Preview {
				t.Fatalf("status %s, result %+v, error %v", status, result, err)
			}
			if errors.Is(tc.cause, ErrToolConflict) &&
				(!errors.Is(err, ErrToolConflict) || detail["message"] != "recipient blocked") {
				t.Fatalf("lost error: %v", detail)
			}
			_, hasPartial := partialResultFromError(tc.cause)
			if hasPartial && (!bytes.Contains(result.Structured, []byte(`"sent":true`)) ||
				bytes.Contains(result.Structured, []byte("secret-value"))) {
				t.Fatalf("partial result %s", result.Structured)
			}
		})
	}
}

func TestOperationCanceledAfterAnswer(t *testing.T) {
	t.Parallel()
	for _, semantic := range []bool{false, true} {
		recorder := &operationRecorderProbe{}
		op := operationCall{effect: true, store: recorder, op: operations.Operation{ID: "op"}}
		answer := ToolResult{Structured: json.RawMessage(`{"message_id":"442","password":"secret-value"}`)}
		want := operations.Confirmed
		if semantic {
			answer.Metadata = map[string]json.RawMessage{"is_error": []byte("true")}
			want = operations.Uncertain
		}
		op.observeBackend(answer, nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		target := &dispatchTarget{descriptor: validDescriptor()}
		req := CallRequest{ToolID: target.descriptor.ID, operation: &op}
		registry := &RuntimeRegistry{}
		result, err := registry.completeDispatch(ctx, Scope{}, target, req, time.Now(), answer)
		if err == nil {
			t.Fatal("expected cancellation")
		}
		_, err = op.finish(ctx, result, err)
		if err == nil || recorder.receipt.State != want || !bytes.Contains(recorder.receipt.Result, []byte("442")) ||
			bytes.Contains(recorder.receipt.Result, []byte("secret-value")) {
			t.Fatalf("receipt=%+v error=%v", recorder.receipt, err)
		}
	}
}

func TestConfirmedOperationPostCallFailure(t *testing.T) {
	t.Parallel()
	for _, approvalID := range []string{"", "approved"} {
		t.Run("Should preserve the receipt after a hook error "+approvalID, func(t *testing.T) {
			recorder := &operationRecorderProbe{}
			op := operationCall{
				store:  recorder,
				op:     operations.Operation{ID: "op", ApprovalID: approvalID},
				effect: true,
			}
			answer := ToolResult{Structured: json.RawMessage(`{"receipt":"mail-442","password":"secret-value"}`)}
			op.observeBackend(answer, nil)
			registry := &RuntimeRegistry{
				hooks: &recordingHookRunner{post: func(context.Context, CallRequest, ToolResult) (ToolResult, error) {
					return ToolResult{}, errors.New("hook failed")
				}},
			}
			target := &dispatchTarget{descriptor: validDescriptor()}
			req := CallRequest{ToolID: target.descriptor.ID, operation: &op}
			result, err := registry.completeDispatch(t.Context(), Scope{}, target, req, time.Now(), answer)
			result, err = op.finish(t.Context(), result, err)
			if !errors.Is(err, ErrToolDenied) || errors.Is(err, operations.ErrUncertain) {
				t.Fatalf("lost local error: %v", err)
			}
			receipt := string(recorder.receipt.Result)
			if approvalID != "" {
				status, _ := approvalExecutionFailure(err)
				if status != ApprovalCompleted || recorder.receipt.State != "" {
					t.Fatalf("split approval: %s %+v", status, recorder.receipt)
				}
				receipt = string(result.Structured)
			} else if recorder.receipt.State != operations.Confirmed {
				t.Fatalf("state = %s", recorder.receipt.State)
			}
			if !strings.Contains(receipt, "mail-442") || strings.Contains(receipt, "secret-value") {
				t.Fatalf("receipt %s", receipt)
			}
		})
	}
}

func TestDesktopAppReceipts(t *testing.T) {
	t.Parallel()
	recorder := &operationRecorderProbe{}
	operation := operationCall{
		op:     operations.Operation{ID: "op", ToolID: ToolIDNativeAppAct.String()},
		store:  recorder,
		effect: true,
	}
	answer := ToolResult{Preview: "Desktop app act", Structured: json.RawMessage(`{"snapshot":{"value":"private"}}`)}
	var saved []byte
	confirm := func(_ context.Context, receipt []byte) error {
		saved = receipt
		return nil
	}
	if err := confirmAutomationEffect(t.Context(), ToolIDNativeAppAct, confirm, answer); err != nil {
		t.Fatal(err)
	}
	cached, err := operationResult(operations.Operation{Receipt: saved})
	if err != nil || bytes.Contains(saved, []byte("private")) || string(cached.Structured) != `{"effect":"confirmed"}` {
		t.Fatalf("unexpected automation receipt: %v", err)
	}
	operation.observeBackend(answer, nil)
	result, err := operation.finish(t.Context(), answer, nil)
	if err != nil || !bytes.Equal(result.Structured, answer.Structured) ||
		bytes.Contains(recorder.receipt.Result, []byte("private")) {
		t.Fatalf("unexpected desktop receipt or result: %v", err)
	}
	partial := ToolResult{
		Structured: json.RawMessage(`{"effect_may_have_committed":true,"details":{"characters_sent":32}}`),
	}
	interruption := NewToolError("operator_active", ToolIDNativeAppAct, "interrupted", nil).WithPartialResult(partial)
	operation.observeBackend(ToolResult{}, interruption)
	_, err = operation.finish(t.Context(), ToolResult{}, interruption)
	if !errors.Is(err, interruption) || recorder.receipt.State != operations.Uncertain {
		t.Fatalf("interruption state = %s, error = %v", recorder.receipt.State, err)
	}
}
