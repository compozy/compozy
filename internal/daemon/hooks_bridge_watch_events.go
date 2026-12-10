package daemon

import (
	"context"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

type loopNodeTerminalObserver interface {
	OnLoopNodeTerminal(context.Context, hookspkg.LoopNodeTerminalPayload) error
}

type automationRunWatchObserver interface {
	OnAutomationRunCompleted(context.Context, hookspkg.AutomationRunCompletedPayload) error
	OnAutomationRunFailed(context.Context, hookspkg.AutomationRunFailedPayload) error
}

func (n *hooksNotifier) AddLoopNodeTerminalObserver(observer loopNodeTerminalObserver) {
	if n == nil || observer == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.loopNodeTerminalHooks = append(n.loopNodeTerminalHooks, observer)
}

func (n *hooksNotifier) AddAutomationRunWatchObserver(observer automationRunWatchObserver) {
	if n == nil || observer == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.automationRunWatchHooks = append(n.automationRunWatchHooks, observer)
}

func (n *hooksNotifier) loopNodeTerminalObservers() []loopNodeTerminalObserver {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return append([]loopNodeTerminalObserver(nil), n.loopNodeTerminalHooks...)
}

func (n *hooksNotifier) automationRunWatchObservers() []automationRunWatchObserver {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return append([]automationRunWatchObserver(nil), n.automationRunWatchHooks...)
}

func dispatchLoopNodeTerminalWithWatchObservers(
	ctx context.Context,
	notifier *hooksNotifier,
	payload hookspkg.LoopNodeTerminalPayload,
) (hookspkg.LoopNodeTerminalPayload, error) {
	result, err := notifier.dispatchRuntime(
		ctx,
		hookspkg.HookLoopNodeTerminal,
		payload,
		hookRuntime.DispatchLoopNodeTerminal,
	)
	notifier.notifyLoopNodeTerminalObservers(ctx, result)
	return result, err
}

func (n *hooksNotifier) notifyLoopNodeTerminalObservers(
	ctx context.Context,
	payload hookspkg.LoopNodeTerminalPayload,
) {
	for _, observer := range n.loopNodeTerminalObservers() {
		notifyObserver(
			ctx,
			n,
			observer,
			payload,
			"loop node terminal",
			[]any{daemonLoopRunIDKey, payload.LoopRunID, watchEventsPayloadNodeIDKey, payload.NodeID},
			func(
				ctx context.Context,
				observer loopNodeTerminalObserver,
				payload hookspkg.LoopNodeTerminalPayload,
			) error {
				return observer.OnLoopNodeTerminal(ctx, payload)
			},
		)
	}
}
