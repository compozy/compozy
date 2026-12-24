//go:build integration

package daemon

import (
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/heartbeat/source"
)

func TestHeartbeatSourceResolvedCursor(t *testing.T) {
	h := newHeartbeatSourceRuntime(t, true, false)
	h.writeReply(t, source.Result{Items: []source.Item{{Key: "unknown", Title: "Resolved", Status: "resolved"}},
		State: []byte(`{"cursor":7}`)})
	h.tick(t, 1)
	h.advance(t)
	h.tick(t, 2)
	inputs := h.inputs(t)
	if len(inputs) != 2 || string(inputs[1].State) != `{"cursor":7}` {
		t.Fatalf("resolved cursor did not advance: %+v", inputs)
	}
	if !slices.Contains(inputs[0].Features, "case_key") || !slices.Contains(inputs[0].Features, "status") {
		t.Fatalf("missing feature negotiation: %+v", inputs[0].Features)
	}
	var count int
	if err := h.db.DB().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM cases").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("unknown resolution opened %d cases", count)
	}
	if err := h.db.DB().
		QueryRowContext(t.Context(), "SELECT COUNT(*) FROM sessions WHERE session_type='triage'").
		Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("resolved-only batch started %d model sessions", count)
	}
}
