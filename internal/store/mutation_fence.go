package store

import (
	"context"
	"sync"
)

// MutationCommitFence revalidates an authenticated mutation at its commit boundary.
type MutationCommitFence func(context.Context) error

type mutationCommitFenceContextKey struct{}
type mutationCommitGuardContextKey struct{}

// MutationCommitGuard serializes the last authorization check with the durable commit.
type MutationCommitGuard func(context.Context) (release func(), err error)

func ContextWithMutationCommitGuard(ctx context.Context, guard MutationCommitGuard) context.Context {
	return context.WithValue(ctx, mutationCommitGuardContextKey{}, guard)
}

// ContextWithMutationCommitGuardCheck runs a check after the current guard grants commit access.
func ContextWithMutationCommitGuardCheck(ctx context.Context, check MutationCommitFence) context.Context {
	guard, ok := ctx.Value(mutationCommitGuardContextKey{}).(MutationCommitGuard)
	return ContextWithMutationCommitGuard(ctx, func(ctx context.Context) (func(), error) {
		release := func() {}
		if ok && guard != nil {
			var err error
			release, err = guard(ctx)
			if err != nil {
				return nil, err
			}
		}
		if err := check(ctx); err != nil {
			release()
			return nil, err
		}
		return release, nil
	})
}

// TrackMutationCommitGuard signals when the writer acquires a commit guard.
// The writer must check for cancellation after the signal and before committing.
func TrackMutationCommitGuard(ctx context.Context) (context.Context, <-chan struct{}) {
	if ctx == nil {
		return nil, nil
	}
	guard, ok := ctx.Value(mutationCommitGuardContextKey{}).(MutationCommitGuard)
	if !ok || guard == nil {
		return ctx, nil
	}
	acquired := make(chan struct{})
	signal := sync.OnceFunc(func() { close(acquired) })
	return ContextWithMutationCommitGuard(ctx, func(ctx context.Context) (func(), error) {
		release, err := guard(ctx)
		if err == nil {
			signal()
		}
		return release, err
	}), acquired
}

// WithoutMutationCommitGuard marks work that has passed into runtime ownership.
func WithoutMutationCommitGuard(ctx context.Context) context.Context {
	return ContextWithMutationCommitGuard(ctx, nil)
}

// ContextWithMutationCommitFence carries a commit-time authorization check through service layers.
func ContextWithMutationCommitFence(ctx context.Context, fence MutationCommitFence) context.Context {
	if ctx == nil || fence == nil {
		return ctx
	}
	return context.WithValue(ctx, mutationCommitFenceContextKey{}, fence)
}

// WithoutMutationCommitFence marks work that a durable commit already authorized. Later commits
// belong to the runtime, so the fence of the first request does not apply to them.
func WithoutMutationCommitFence(ctx context.Context) context.Context {
	return context.WithValue(ctx, mutationCommitFenceContextKey{}, MutationCommitFence(nil))
}

func validateMutationCommitFence(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	fence, ok := ctx.Value(mutationCommitFenceContextKey{}).(MutationCommitFence)
	if !ok || fence == nil {
		return nil
	}
	return fence(ctx)
}
