package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	core "github.com/compozy/compozy/internal/api/core"
)

// Invariant: the session command surface's background event drain has an owner
// and a completion handle, so the transport's shutdown joins it instead of
// leaving an untracked goroutine behind.
func TestCommandEventDrainOwnership(t *testing.T) {
	t.Parallel()

	t.Run("Should join the running drains on shutdown", func(t *testing.T) {
		t.Parallel()
		drain := core.NewCommandEventDrain()
		events := make(chan acp.AgentEvent)
		drain.Start(events)

		shutdown := make(chan error, 1)
		go func() {
			shutdown <- drain.Shutdown(context.Background())
		}()
		select {
		case err := <-shutdown:
			t.Fatalf("Shutdown() returned before the drain ended: %v", err)
		case <-time.After(50 * time.Millisecond):
		}

		close(events)
		select {
		case err := <-shutdown:
			if err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Shutdown() did not join the finished drain")
		}
	})

	t.Run("Should stop accepting drains after the shutdown", func(t *testing.T) {
		t.Parallel()
		drain := core.NewCommandEventDrain()
		if err := drain.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		events := make(chan acp.AgentEvent)
		drain.Start(events)
		close(events)
		if err := drain.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
	})
}
