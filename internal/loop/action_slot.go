package loop

import "context"

type actionSlotContextKey struct{}

// ActionSlot is the place that one running action holds in the concurrency limit of its runtime.
// Only the goroutine that executes the action uses it.
type ActionSlot interface {
	// Release gives the place back. It has no effect when the action does not hold one.
	Release()
	// Acquire waits for a place. It returns at once when the action already holds one.
	Acquire(context.Context) error
}

// ContextWithActionSlot attaches the place of the running action to ctx.
func ContextWithActionSlot(ctx context.Context, slot ActionSlot) context.Context {
	if ctx == nil || slot == nil {
		return ctx
	}
	return context.WithValue(ctx, actionSlotContextKey{}, slot)
}

// ReleaseActionSlot lets other actions run while the current action only waits.
// The action calls AcquireActionSlot before it continues to work.
func ReleaseActionSlot(ctx context.Context) {
	if slot, ok := ctx.Value(actionSlotContextKey{}).(ActionSlot); ok {
		slot.Release()
	}
}

// AcquireActionSlot takes the place back that ReleaseActionSlot gave to other actions.
func AcquireActionSlot(ctx context.Context) error {
	slot, ok := ctx.Value(actionSlotContextKey{}).(ActionSlot)
	if !ok {
		return nil
	}
	return slot.Acquire(ctx)
}
