package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/firsttask"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func bootFirstTasks(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	provider, ok := state.registry.(interface {
		FirstTasks() *globaldb.FirstTaskRepo
	})
	if !ok {
		return nil
	}
	repo := provider.FirstTasks()
	if err := repo.Interrupt(ctx); err != nil {
		return fmt.Errorf("daemon: interrupt first tasks: %w", err)
	}
	runner, ok := state.sessions.(firsttask.Runner)
	if !ok {
		return nil
	}
	var suggestions firsttask.Suggestions
	if candidate, ok := state.registry.(firsttask.Suggestions); ok {
		suggestions = candidate
	}
	service := firsttask.New(repo, runner, suggestions)
	state.runtimeWorkers.firstTasks = service
	state.deps.FirstTasks = service
	cleanup.add(service.Shutdown)
	return nil
}
