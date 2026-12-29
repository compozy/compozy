package daemon

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/terminal"
)

func startCredentialEngine(ctx context.Context, state *bootState, cleanup *bootCleanup, opts credential.Options) error {
	if state.terminals != nil {
		opts.Prompt = state.terminals.CredentialPrompt
	}
	// Only prompts with a credential request need a store read on resolution.
	var requested sync.Map
	push := state.runtimeWorkers.push
	afterCommit := opts.AfterCommit
	opts.AfterCommit = func(ctx context.Context, c credential.Change) {
		if r := c.Request; r != nil && r.InputRequestID != "" && r.Status == credential.RequestPending {
			requested.Store(r.InputRequestID, struct{}{})
		} else if r != nil && r.Reason == "prompt_closed" {
			requested.Delete(r.InputRequestID)
		}
		if c.Request != nil && push != nil {
			push.NotifyCredentials()
		}
		if afterCommit != nil {
			afterCommit(ctx, c)
		}
	}
	engine := credential.New(opts)
	// Recovery can change a claimed grant. Publish neither consumer until it commits.
	if _, err := engine.Sweep(ctx, true, ""); err != nil {
		return err
	}
	if state.terminals != nil {
		// resolveInputRequestsOnClose also emits InputProvided on exit and explicit close.
		state.terminals.Observe(func(ctx context.Context, event terminal.Event) {
			if event.Kind != terminal.EventKindInputProvided || event.Detail == nil ||
				!event.Detail.Redacted || event.Detail.RequestID == "" {
				return
			}
			if _, ok := requested.LoadAndDelete(string(event.Detail.RequestID)); !ok {
				return
			}
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err := engine.PromptClosed(cleanup, string(event.Detail.RequestID)); err != nil {
				state.logger.ErrorContext(ctx, "credential prompt closure failed")
			}
		})
		if err := terminal.WithCredentialLeaser(engine)(state.terminals); err != nil {
			return err
		}
	}
	state.deps.Credentials = engine
	connectStopWaitCanceler(state, engine)
	// The daemon cancels other workers while sessions can still use terminals.
	workerCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	worker := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.credentials = worker
	cleanup.add(func(ctx context.Context) error {
		return shutdownTerminalCredentials(ctx, state.terminals, worker)
	})
	finish, ok := worker.Begin()
	if !ok {
		cancel()
		return context.Canceled
	}
	go func() { defer finish(); engine.Run(workerCtx) }()
	return nil
}

// connectStopWaitCanceler ends the questions and credential requests that a stop makes obsolete.
func connectStopWaitCanceler(state *bootState, engine *credential.Engine) {
	if manager, ok := state.sessions.(interface {
		SetStopWaitCanceler(func(context.Context, string) error)
	}); ok {
		clarify := state.clarify
		manager.SetStopWaitCanceler(func(ctx context.Context, id string) error {
			if clarify != nil {
				clarify.CancelSession(id)
			}
			return engine.CancelSessionRequests(ctx, id)
		})
	}
}

func shutdownTerminalCredentials(ctx context.Context, terminals *terminal.Service, worker *ownedWorkerGroup) error {
	var err error
	if terminals != nil {
		err = errors.Join(terminals.Shutdown(ctx), terminals.WaitCredentialDeliveries(ctx))
	}
	if worker == nil {
		return err
	}
	// The terminals can spend the caller deadline. The worker still gets a short join.
	join, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	return errors.Join(err, stopOwnedWorker(join, "credentials", worker))
}
