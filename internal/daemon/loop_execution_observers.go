package daemon

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/hooks"
)

const daemonExecutionIDKey = "execution_id"

type loopExecutionEnqueuedObserver interface {
	OnLoopExecutionEnqueued(context.Context, hooks.LoopExecutionEnqueuedPayload) error
}

func (n *hooksNotifier) AddLoopExecutionEnqueuedObserver(observer loopExecutionEnqueuedObserver) {
	if n == nil || observer == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.loopExecutionEnqueuedHooks = append(n.loopExecutionEnqueuedHooks, observer)
}

func (n *hooksNotifier) executionEnqueuedObservers() []loopExecutionEnqueuedObserver {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return slices.Clone(n.loopExecutionEnqueuedHooks)
}

func (n *hooksNotifier) notifyLoopExecutionEnqueuedObservers(
	ctx context.Context,
	payload hooks.LoopExecutionEnqueuedPayload,
) {
	for _, observer := range n.executionEnqueuedObservers() {
		notifyObserver(
			ctx,
			n,
			observer,
			payload,
			"execution enqueued",
			[]any{daemonExecutionIDKey, payload.ExecutionID, daemonLoopRunIDKey, payload.LoopRunID},
			func(
				ctx context.Context,
				observer loopExecutionEnqueuedObserver,
				payload hooks.LoopExecutionEnqueuedPayload,
			) error {
				return observer.OnLoopExecutionEnqueued(ctx, payload)
			},
		)
	}
}

type loopExecutionTerminalObserver interface {
	OnLoopExecutionTerminal(context.Context, hooks.LoopExecutionTerminalPayload) error
}

func (n *hooksNotifier) AddLoopExecutionTerminalObserver(observer loopExecutionTerminalObserver) {
	if n == nil || observer == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.loopExecutionTerminalHooks = append(n.loopExecutionTerminalHooks, observer)
}

func (n *hooksNotifier) executionTerminalObservers() []loopExecutionTerminalObserver {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return slices.Clone(n.loopExecutionTerminalHooks)
}

func (n *hooksNotifier) notifyLoopExecutionTerminalObservers(
	ctx context.Context,
	payload hooks.LoopExecutionTerminalPayload,
) {
	for _, observer := range n.executionTerminalObservers() {
		notifyObserver(
			ctx,
			n,
			observer,
			payload,
			"execution terminal",
			[]any{daemonExecutionIDKey, payload.ExecutionID, daemonLoopRunIDKey, payload.LoopRunID},
			func(
				ctx context.Context,
				observer loopExecutionTerminalObserver,
				payload hooks.LoopExecutionTerminalPayload,
			) error {
				return observer.OnLoopExecutionTerminal(ctx, payload)
			},
		)
	}
}
