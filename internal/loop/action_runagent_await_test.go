package loop

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

type awaitTestObserver struct {
	lists   [][]ActionSubagentSummary
	updates chan ActionSubagentUpdate
	stopped bool
	calls   int
}

func (f *awaitTestObserver) ListHostSubagents(_ context.Context, _ WorkspaceID, _ string) ([]ActionSubagentSummary, error) {
	i := min(f.calls, len(f.lists)-1)
	f.calls++
	return f.lists[i], nil
}
func (f *awaitTestObserver) SubscribeHostSubagents(_ context.Context, _ string) (<-chan ActionSubagentUpdate, func(), error) {
	return f.updates, func() {}, nil
}
func (f *awaitTestObserver) IsSessionStopped(_ context.Context, _ string) (bool, error) {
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
			got, complete, timedOut, err := (&RunAgentActionExecutor{subagentAwaiter: f}).awaitSubagents(ctx, t.Context(), "", "parent")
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
	raw, err := mergeSubagentAwaitOutput(ActionPromptResult{Text: "ignored", TokensUsed: 99}, json.RawMessage(`{"answer":42,"subagents":"old"}`), []ActionSubagentSummary{{ID: "a", Status: "completed", TokensUsed: 7, Terminal: true, Completed: true}}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"answer": float64(42), "subagents": []any{map[string]any{"id": "a", "status": "completed", "tokens_used": float64(7)}}, "subagents_complete": true, "await_timed_out": false}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("output = %#v, want %#v", got, want)
	}
}
