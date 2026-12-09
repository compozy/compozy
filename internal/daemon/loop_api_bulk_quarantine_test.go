package daemon

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func TestLoopBulkNodeIDsDomain(t *testing.T) {
	t.Parallel()

	t.Run("Should return nil and hasNodeIDs=false when node_ids is omitted", func(t *testing.T) {
		t.Parallel()
		got, hasNodeIDs, err := loopBulkNodeIDsDomain(nil)
		if err != nil || got != nil || hasNodeIDs {
			t.Fatalf("loopBulkNodeIDsDomain(nil) = (%v, %t, %v), want (nil, false, nil)", got, hasNodeIDs, err)
		}
	})

	t.Run("Should reject explicit null node_ids at JSON decode", func(t *testing.T) {
		t.Parallel()
		var req contract.LoopBulkNodeReasonRequest
		if err := json.Unmarshal([]byte(`{"reason":"retired_watch_event","node_ids":null}`), &req); err == nil {
			t.Fatalf("json.Unmarshal(reason node_ids:null) = %+v, want error", req)
		}
		var amendReq contract.LoopBulkNodeAmendRequest
		if err := json.Unmarshal(
			[]byte(`{"reason":"retired_watch_event","node_ids":null,"events":[{"kind":"loop.execution.completed"}]}`),
			&amendReq,
		); err == nil {
			t.Fatalf("json.Unmarshal(amend node_ids:null) = %+v, want error", amendReq)
		}
	})

	t.Run("Should reject explicit empty node_ids instead of widening to all nodes", func(t *testing.T) {
		t.Parallel()
		var req contract.LoopBulkNodeReasonRequest
		if err := json.Unmarshal([]byte(`{"reason":"retired_watch_event","node_ids":[]}`), &req); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if req.NodeIDs == nil {
			t.Fatal("decoded explicit empty node_ids as nil, want non-nil empty slice")
		}
		got, hasNodeIDs, err := loopBulkNodeIDsDomain(req.NodeIDs)
		if !errors.Is(err, looppkg.ErrValidation) || !hasNodeIDs || got != nil {
			t.Fatalf(
				"loopBulkNodeIDsDomain([]string{}) = (%v, %t, %v), want (nil, true, ErrValidation)",
				got, hasNodeIDs, err,
			)
		}

		var amendReq contract.LoopBulkNodeAmendRequest
		if err := json.Unmarshal([]byte(`{"reason":"retired_watch_event","node_ids":[]}`), &amendReq); err != nil {
			t.Fatalf("json.Unmarshal(amend) error = %v", err)
		}
		if amendReq.NodeIDs == nil {
			t.Fatal("decoded explicit empty amend node_ids as nil, want non-nil empty slice")
		}
		if _, hasAmendIDs, amendErr := loopBulkNodeIDsDomain(amendReq.NodeIDs); !errors.Is(
			amendErr, looppkg.ErrValidation,
		) || !hasAmendIDs {
			t.Fatalf(
				"loopBulkNodeIDsDomain(amend []) = (%t, %v), want (true, ErrValidation)",
				hasAmendIDs, amendErr,
			)
		}
	})

	t.Run("Should treat omitted node_ids in JSON as nil without narrowing", func(t *testing.T) {
		t.Parallel()
		var req contract.LoopBulkNodeReasonRequest
		if err := json.Unmarshal([]byte(`{"reason":"retired_watch_event"}`), &req); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		got, hasNodeIDs, err := loopBulkNodeIDsDomain(req.NodeIDs)
		if err != nil || got != nil || hasNodeIDs {
			t.Fatalf("loopBulkNodeIDsDomain(omitted) = (%v, %t, %v), want (nil, false, nil)", got, hasNodeIDs, err)
		}
	})

	t.Run("Should trim and deduplicate explicit node_ids preserving order", func(t *testing.T) {
		t.Parallel()
		got, hasNodeIDs, err := loopBulkNodeIDsDomain([]string{" build ", "deploy", "build", " verify"})
		if err != nil {
			t.Fatalf("loopBulkNodeIDsDomain() error = %v", err)
		}
		want := []looppkg.NodeID{"build", "deploy", "verify"}
		if !hasNodeIDs || !slices.Equal(got, want) {
			t.Fatalf("loopBulkNodeIDsDomain() = (%v, %t), want (%v, true)", got, hasNodeIDs, want)
		}
	})

	t.Run("Should reject blank entries instead of widening to all nodes", func(t *testing.T) {
		t.Parallel()
		if got, hasNodeIDs, err := loopBulkNodeIDsDomain([]string{"build", "   "}); !errors.Is(
			err, looppkg.ErrValidation,
		) || !hasNodeIDs {
			t.Fatalf(
				"loopBulkNodeIDsDomain() = (%v, %t, %v), want (nil, true, ErrValidation)",
				got, hasNodeIDs, err,
			)
		}
	})
}
