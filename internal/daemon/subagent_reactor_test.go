package daemon

import (
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// Invariant: settled usage prefers the durable row and only reports observed child totals.
func TestSubagentSettledUsage(t *testing.T) {
	t.Parallel()
	child := "child"
	total := int64(12)
	additionalTotal := int64(7)
	conflictingTotal := int64(19)
	for _, tc := range []struct {
		name  string
		row   store.SessionSubagent
		obs   Observer
		want  *int64
		tools *int64
	}{
		{
			name: "Should prefer durable usage",
			// The child total conflicts with the durable row, so an implementation
			// that prefers observed totals would fail instead of passing unseen.
			row: store.SessionSubagent{
				ChildSessionID: &child, Usage: &store.SubagentUsage{TotalTokens: 9, ToolUses: 2},
			},
			obs:  &fakeObserver{tokenStats: []store.TokenStats{{TotalTokens: &conflictingTotal}}},
			want: new(int64(9)), tools: new(int64(2)),
		},
		{
			name: "Should aggregate child token totals", row: store.SessionSubagent{ChildSessionID: &child},
			obs: &fakeObserver{tokenStats: []store.TokenStats{{TotalTokens: &total}, {TotalTokens: &additionalTotal}}}, want: new(int64(19)),
		},
		{name: "Should omit usage without an observer", row: store.SessionSubagent{ChildSessionID: &child}},
		{
			name: "Should omit usage after an observer error", row: store.SessionSubagent{ChildSessionID: &child},
			obs: &fakeObserver{tokenErr: errors.New("unavailable")},
		},
		{name: "Should omit usage for empty child totals", row: store.SessionSubagent{ChildSessionID: &child}, obs: &fakeObserver{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := (subagentSettledBridge{state: &bootState{observer: tc.obs}}).settledUsage(t.Context(), &tc.row)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("usage = %#v, want nil", got)
				}
				return
			}
			if got == nil || got.TotalTokens == nil || *got.TotalTokens != *tc.want ||
				(tc.tools == nil && got.ToolUses != nil) || (tc.tools != nil && (got.ToolUses == nil || *got.ToolUses != *tc.tools)) {
				t.Fatalf("usage = %#v", got)
			}
		})
	}
}
