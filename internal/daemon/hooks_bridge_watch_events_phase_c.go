package daemon

import (
	"context"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

type eventRecordWatchObserver interface {
	OnEventPostRecord(context.Context, hookspkg.EventPostRecordPayload) error
}

func (n *hooksNotifier) AddEventRecordWatchObserver(observer eventRecordWatchObserver) {
	if n == nil || observer == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.eventRecordWatchHooks = append(n.eventRecordWatchHooks, observer)
}

func (n *hooksNotifier) eventRecordWatchObservers() []eventRecordWatchObserver {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return append([]eventRecordWatchObserver(nil), n.eventRecordWatchHooks...)
}

func dispatchEventPostRecordWithWatchObservers(
	ctx context.Context,
	notifier *hooksNotifier,
	payload hookspkg.EventPostRecordPayload,
) (hookspkg.EventPostRecordPayload, error) {
	result, err := notifier.dispatchRuntime(
		ctx,
		hookspkg.HookEventPostRecord,
		payload,
		hookRuntime.DispatchEventPostRecord,
	)
	notifier.notifyEventPostRecordObservers(ctx, result)
	return result, err
}

func (n *hooksNotifier) notifyEventPostRecordObservers(
	ctx context.Context,
	payload hookspkg.EventPostRecordPayload,
) {
	for _, observer := range n.eventRecordWatchObservers() {
		notifyObserver(
			ctx,
			n,
			observer,
			payload,
			"event record",
			[]any{watchEventsPayloadSessionIDKey, payload.SessionID, "sequence", payload.Sequence},
			func(
				ctx context.Context,
				observer eventRecordWatchObserver,
				payload hookspkg.EventPostRecordPayload,
			) error {
				return observer.OnEventPostRecord(ctx, payload)
			},
		)
	}
}
