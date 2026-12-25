package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
)

// Invariant: a finished command event drain leaves the registry, so a
// long-running daemon holds one entry per running drain instead of one entry
// per invocation.
func TestCommandEventDrainReleasesFinishedDrains(t *testing.T) {
	t.Parallel()

	t.Run("Should drop a finished drain from the registry", func(t *testing.T) {
		t.Parallel()
		drain := NewCommandEventDrain()
		events := make(chan acp.AgentEvent)
		drain.Start(events)
		close(events)
		if err := waitForDrainRegistrySize(drain, 0); err != nil {
			t.Fatalf("drain registry did not release the finished drain: %v", err)
		}
	})

	t.Run("Should keep the registry bounded across many finished drains", func(t *testing.T) {
		t.Parallel()
		drain := NewCommandEventDrain()
		for range 50 {
			events := make(chan acp.AgentEvent)
			drain.Start(events)
			close(events)
		}
		if err := waitForDrainRegistrySize(drain, 0); err != nil {
			t.Fatalf("drain registry kept one entry per finished invocation: %v", err)
		}
	})

	t.Run("Should hold a running drain until its events close", func(t *testing.T) {
		t.Parallel()
		drain := NewCommandEventDrain()
		events := make(chan acp.AgentEvent)
		drain.Start(events)
		if err := waitForDrainRegistrySize(drain, 1); err != nil {
			t.Fatalf("drain registry lost the running drain: %v", err)
		}
		close(events)
		if err := waitForDrainRegistrySize(drain, 0); err != nil {
			t.Fatalf("drain registry did not release the finished drain: %v", err)
		}
	})
}

// Invariant: a transport that starts again reuses the same handlers, so the
// command event drain registry must reopen and drain the events of accepted
// commands instead of leaving them unread.
func TestCommandEventDrainReopensAfterShutdown(t *testing.T) {
	t.Parallel()

	t.Run("Should accept drains again after the shutdown", func(t *testing.T) {
		t.Parallel()
		drain := NewCommandEventDrain()
		if err := drain.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		drain.reset()
		events := make(chan acp.AgentEvent)
		drain.Start(events)
		if err := waitForDrainRegistrySize(drain, 1); err != nil {
			t.Fatalf("reopened registry refused the drain: %v", err)
		}
		close(events)
		if err := waitForDrainRegistrySize(drain, 0); err != nil {
			t.Fatalf("reopened registry did not release the finished drain: %v", err)
		}
	})
}

// Invariant: the transport shutdown bridge reopens every stream owner, so the
// session command surface keeps reading command events after a restart.
func TestSetStreamDoneReopensCommandEventDrains(t *testing.T) {
	t.Parallel()

	t.Run("Should drain command events after the transport starts again", func(t *testing.T) {
		t.Parallel()
		handlers := NewBaseHandlers(&BaseHandlerConfig{})
		if err := handlers.ShutdownCommandEventDrains(context.Background()); err != nil {
			t.Fatalf("ShutdownCommandEventDrains() error = %v", err)
		}
		handlers.SetStreamDone(make(chan struct{}))
		events := make(chan acp.AgentEvent)
		handlers.commandEventDrains.Start(events)
		if err := waitForDrainRegistrySize(handlers.commandEventDrains, 1); err != nil {
			t.Fatalf("restarted transport refused the command event drain: %v", err)
		}
		close(events)
		if err := waitForDrainRegistrySize(handlers.commandEventDrains, 0); err != nil {
			t.Fatalf("restarted transport did not release the finished drain: %v", err)
		}
	})
}

// waitForDrainRegistrySize waits until the registry holds the expected number
// of running drains.
func waitForDrainRegistrySize(drain *CommandEventDrain, want int) error {
	deadline := time.Now().Add(5 * time.Second)
	size := 0
	for time.Now().Before(deadline) {
		drain.mu.Lock()
		size = len(drain.done)
		drain.mu.Unlock()
		if size == want {
			return nil
		}
		time.Sleep(time.Millisecond)
	}
	return fmt.Errorf("drain registry holds %d drains, want %d", size, want)
}
