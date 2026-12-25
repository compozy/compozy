package hooks

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

const maxDispatchDepth = 3

type dispatchDepthContextKey struct{}
type dispatchChainContextKey struct{}

var ErrDispatchDepthExceeded = errors.New("hooks: dispatch depth exceeded")

func enterDispatch(ctx context.Context, event HookEvent) (context.Context, int, error) {
	depth := currentDispatchDepth(ctx) + 1
	if depth > maxDispatchDepth {
		return ctx, currentDispatchDepth(ctx), fmt.Errorf(
			"%w for event %q: depth %d exceeds max %d",
			ErrDispatchDepthExceeded,
			event,
			depth,
			maxDispatchDepth,
		)
	}

	nextChain := append(currentDispatchChain(ctx), event)
	nextCtx := context.WithValue(ctx, dispatchDepthContextKey{}, depth)
	nextCtx = context.WithValue(nextCtx, dispatchChainContextKey{}, nextChain)
	return nextCtx, depth, nil
}

// DispatchDepth reports how many nested hook dispatches led to ctx.
func DispatchDepth(ctx context.Context) int {
	return currentDispatchDepth(ctx)
}

// ContinueDispatch carries the dispatch chain of source into ctx, so detached work still counts
// toward the nesting limit. minDepth raises the level for a source that lost its chain. The work needs
// one free level: without it, the hooks that record its sessions cannot run.
func ContinueDispatch(ctx context.Context, source context.Context, minDepth int) (context.Context, error) {
	depth := max(currentDispatchDepth(source), minDepth)
	if depth >= maxDispatchDepth {
		return ctx, fmt.Errorf(
			"%w for detached work: depth %d leaves no level below max %d",
			ErrDispatchDepthExceeded,
			depth,
			maxDispatchDepth,
		)
	}
	next := context.WithValue(ctx, dispatchDepthContextKey{}, depth)
	return context.WithValue(next, dispatchChainContextKey{}, currentDispatchChain(source)), nil
}

func currentDispatchDepth(ctx context.Context) int {
	if ctx == nil {
		return 0
	}

	depth, ok := ctx.Value(dispatchDepthContextKey{}).(int)
	if !ok {
		return 0
	}
	return depth
}

func currentDispatchChain(ctx context.Context) []HookEvent {
	if ctx == nil {
		return nil
	}

	chain, ok := ctx.Value(dispatchChainContextKey{}).([]HookEvent)
	if !ok {
		return nil
	}
	if len(chain) == 0 {
		return nil
	}

	return slices.Clone(chain)
}
