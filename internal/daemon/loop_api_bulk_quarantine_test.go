package daemon

import (
	"errors"
	"slices"
	"testing"

	looppkg "github.com/compozy/compozy/internal/loop"
)

func TestLoopBulkNodeIDsDomain(t *testing.T) {
	t.Parallel()

	t.Run("Should return nil when node_ids is empty", func(t *testing.T) {
		t.Parallel()
		got, err := loopBulkNodeIDsDomain(nil)
		if err != nil || got != nil {
			t.Fatalf("loopBulkNodeIDsDomain(nil) = (%v, %v), want (nil, nil)", got, err)
		}
	})

	t.Run("Should trim and deduplicate explicit node_ids preserving order", func(t *testing.T) {
		t.Parallel()
		got, err := loopBulkNodeIDsDomain([]string{" build ", "deploy", "build", " verify"})
		if err != nil {
			t.Fatalf("loopBulkNodeIDsDomain() error = %v", err)
		}
		want := []looppkg.NodeID{"build", "deploy", "verify"}
		if !slices.Equal(got, want) {
			t.Fatalf("loopBulkNodeIDsDomain() = %v, want %v", got, want)
		}
	})

	t.Run("Should reject blank entries instead of widening to all nodes", func(t *testing.T) {
		t.Parallel()
		if got, err := loopBulkNodeIDsDomain([]string{"build", "   "}); !errors.Is(err, looppkg.ErrValidation) {
			t.Fatalf("loopBulkNodeIDsDomain() = (%v, %v), want ErrValidation", got, err)
		}
	})
}
