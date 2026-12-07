package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
)

type awaitTestObserver struct {
	lists         [][]ActionSubagentSummary
	listErrors    []error
	updates       chan ActionSubagentUpdate
	stopped       bool
	calls         int
	subscriptions int
	stops         int
}

func (f *awaitTestObserver) ListHostSubagents(
	_ context.Context,
	_ WorkspaceID,
	_ string,
) ([]ActionSubagentSummary, error) {
	i := f.calls
	f.calls++
	if i < len(f.listErrors) && f.listErrors[i] != nil {
		return nil, f.listErrors[i]
	}
	if len(f.lists) == 0 {
		return nil, nil
	}
	return f.lists[min(i, len(f.lists)-1)], nil
}

func (f *awaitTestObserver) SubscribeHostSubagents(
	_ context.Context,
	_ string,
) (<-chan ActionSubagentUpdate, func(), error) {
	f.subscriptions++
	return f.updates, func() {}, nil
}
func (f *awaitTestObserver) IsSessionStopped(_ context.Context, _ string) (bool, error) {
	f.stops++
	return f.stopped, nil
}

func TestAwaitSubagentsStates(t *testing.T) {
	running := ActionSubagentSummary{ID: "child", Status: "running", TokensUsed: 3}
	done := ActionSubagentSummary{ID: "child", Status: "completed", TokensUsed: 4, Terminal: true, Completed: true}
	failed := ActionSubagentSummary{ID: "child", Status: "failed", Terminal: true}
	for _, tc := range []struct {
		name                               string
		lists                              [][]ActionSubagentSummary
		update, stopped, timeout, complete bool
		wantStatus                         string
	}{
		{name: "empty", lists: [][]ActionSubagentSummary{{}}, complete: true},
		{name: "settled", lists: [][]ActionSubagentSummary{{running}, {done}}, update: true, complete: true, wantStatus: "completed"},
		{name: "failed", lists: [][]ActionSubagentSummary{{failed}}, wantStatus: "failed"},
		{name: "timeout", lists: [][]ActionSubagentSummary{{running}}, timeout: true, wantStatus: "running"},
		{name: "stopped session relists after restart", lists: [][]ActionSubagentSummary{{running}, {done}}, stopped: true, complete: true, wantStatus: "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &awaitTestObserver{lists: tc.lists, updates: make(chan ActionSubagentUpdate, 1), stopped: tc.stopped}
			if tc.update {
				f.updates <- ActionSubagentUpdate{}
			}
			ctx := t.Context()
			if tc.timeout {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Millisecond)
				defer cancel()
			}
			got, complete, timedOut, err := (&RunAgentActionExecutor{subagentAwaiter: f}).awaitSubagents(
				ctx,
				t.Context(),
				"",
				"parent",
				f,
			)
			if err != nil || complete != tc.complete || timedOut != tc.timeout {
				t.Fatalf("await = %v, %v, %v", complete, timedOut, err)
			}
			if tc.wantStatus != "" && (len(got) != 1 || got[0].Status != tc.wantStatus) {
				t.Fatalf("subagents = %#v", got)
			}
		})
	}
}

func TestMergeSubagentAwaitStructuredOutput(t *testing.T) {
	raw, err := mergeSubagentAwaitOutput(
		ActionPromptResult{Text: "ignored", TokensUsed: 99},
		json.RawMessage(`{"answer":9007199254740993}`),
		[]ActionSubagentSummary{{ID: "a", Status: "completed", TokensUsed: 7, Terminal: true, Completed: true}},
		true,
		false,
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"answer":9007199254740993`)) {
		t.Fatalf("output = %s, want exact integer", raw)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"answer":             float64(9007199254740993),
		"subagents":          []any{map[string]any{"id": "a", "status": "completed", "tokens_used": float64(7)}},
		"subagents_complete": true,
		"await_timed_out":    false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("output = %#v, want %#v", got, want)
	}
}

func TestMergeSubagentAwaitStructuredOutputShouldHandleNull(t *testing.T) {
	raw, err := mergeSubagentAwaitOutput(
		ActionPromptResult{}, json.RawMessage(`null`), nil, false, true, "",
	)
	if err != nil {
		t.Fatalf("mergeSubagentAwaitOutput() error = %v", err)
	}
	var output runAgentAwaitOutput
	if err := json.Unmarshal(raw, &output); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if output.SubagentsComplete || !output.AwaitTimedOut {
		t.Fatalf("aggregate = %#v, want incomplete timed-out output", output)
	}
}

func TestAwaitSubagentsShouldRemainIncompleteWhenNoListSucceeds(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	awaiter := &awaitTestObserver{
		updates:    make(chan ActionSubagentUpdate),
		listErrors: []error{errors.New("unavailable"), errors.New("unavailable")},
	}
	_, complete, timedOut, err := (&RunAgentActionExecutor{}).awaitSubagents(
		ctx, t.Context(), "", "parent", awaiter,
	)
	if err != nil {
		t.Fatalf("awaitSubagents() error = %v", err)
	}
	if complete || timedOut {
		t.Fatalf("awaitSubagents() = complete:%v timed_out:%v, want false:false", complete, timedOut)
	}
}

func TestRunAgentExecuteWithoutAwaitSubagentsPreservesPromptResult(t *testing.T) {
	t.Parallel()

	binder := &internalSessionBinder{
		binding: ActionSessionBinding{SessionID: "sess-default"},
		results: []ActionPromptResult{{
			Text: "agent result", EventStartSeq: 2, EventEndSeq: 3, TokensUsed: 7,
		}},
	}
	awaiter := &awaitTestObserver{}
	executor := &RunAgentActionExecutor{binder: binder, subagentAwaiter: awaiter}

	got, err := executor.Execute(t.Context(), dsl.Node{
		ID: "agent",
		Params: dsl.NodeParams{
			"agent":  "planner",
			"prompt": "Summarize the work",
		},
	}, ActionExecutionInput{WorkspaceID: "ws-default"})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	want := rawFromPromptResult(
		binder.binding,
		ActionPromptResult{Text: "agent result", EventStartSeq: 2, EventEndSeq: 3, TokensUsed: 7},
		nil,
		ResolvedRuntime{},
	)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Execute() = %#v, want %#v", got, want)
	}
	if awaiter.calls != 0 || awaiter.subscriptions != 0 || awaiter.stops != 0 {
		t.Fatalf(
			"awaiter calls = list:%d subscribe:%d stopped:%d, want none",
			awaiter.calls,
			awaiter.subscriptions,
			awaiter.stops,
		)
	}
}

func TestRunAgentExecuteWithAwaitSubagentsAddsAwaitMetadata(t *testing.T) {
	t.Parallel()

	binder := &internalSessionBinder{
		binding: ActionSessionBinding{SessionID: "sess-await"},
		results: []ActionPromptResult{{Text: "agent result", TokensUsed: 7}},
	}
	awaiter := &awaitTestObserver{
		lists: [][]ActionSubagentSummary{{{
			ID: "child", Status: "completed", TokensUsed: 4, Terminal: true, Completed: true,
		}}},
		updates: make(chan ActionSubagentUpdate),
	}
	resolverCalls := 0
	executor := &RunAgentActionExecutor{
		binder: binder,
		subagentAwaiterResolver: func() ActionSubagentAwaiter {
			resolverCalls++
			return awaiter
		},
	}

	got, err := executor.Execute(t.Context(), dsl.Node{
		ID: "agent",
		Params: dsl.NodeParams{
			"agent":           "planner",
			"prompt":          "Summarize the work",
			"await_subagents": true,
		},
	}, ActionExecutionInput{WorkspaceID: "ws-await"})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got.Text != "agent result" {
		t.Fatalf("Text = %q, want agent result", got.Text)
	}
	var output runAgentAwaitOutput
	if err := json.Unmarshal(got.Structured, &output); err != nil {
		t.Fatalf("json.Unmarshal(Structured) error = %v", err)
	}
	if output.SessionID != "sess-await" {
		t.Fatalf("SessionID = %q, want sess-await (plain payload stays additive)", output.SessionID)
	}
	if !reflect.DeepEqual(output.Subagents, []ActionSubagentSummary{{
		ID: "child", Status: "completed", TokensUsed: 4,
	}}) {
		t.Fatalf("Subagents = %#v", output.Subagents)
	}
	if !output.SubagentsComplete || output.AwaitTimedOut {
		t.Fatalf(
			"await metadata = complete:%v timed_out:%v, want true:false",
			output.SubagentsComplete,
			output.AwaitTimedOut,
		)
	}
	if resolverCalls != 1 {
		t.Fatalf("awaiter resolver calls = %d, want 1", resolverCalls)
	}
}

func TestRunAgentExecuteWithAwaitSubagentsRejectsRootArrayOutputSchema(t *testing.T) {
	t.Parallel()

	binder := &internalSessionBinder{
		binding: ActionSessionBinding{SessionID: "sess-await-array"},
		results: []ActionPromptResult{{Structured: json.RawMessage(`[{"answer":"done"}]`)}},
	}
	awaiter := &awaitTestObserver{
		lists:   [][]ActionSubagentSummary{{}},
		updates: make(chan ActionSubagentUpdate),
	}
	executor := &RunAgentActionExecutor{binder: binder, subagentAwaiter: awaiter}

	_, err := executor.Execute(t.Context(), dsl.Node{
		ID: "agent",
		Params: dsl.NodeParams{
			"agent": "planner", "prompt": "Summarize the work", "await_subagents": true,
			"output_schema": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		},
	}, ActionExecutionInput{WorkspaceID: "ws-await"})
	if !errors.Is(err, ErrActionInvalidOutput) {
		t.Fatalf("Execute() error = %v, want ErrActionInvalidOutput", err)
	}
	if !strings.Contains(err.Error(), "requires structured output to be a JSON object") {
		t.Fatalf("Execute() error = %v, want JSON-object guidance", err)
	}
}
