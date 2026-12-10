package swarm

import (
	"context"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// The Host API shares its request budget across all methods for an extension.
// Leave room for foreground tools while sweeping large rosters in the background.
const reconcileRequestInterval = 200 * time.Millisecond

type reconcileHost struct {
	sessionHost
	permits <-chan time.Time
}

func (h reconcileHost) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-h.permits:
		return ctx.Err()
	}
}

func (h reconcileHost) AnnotateSession(
	ctx context.Context, params contracts.SessionsAnnotateParams,
) (contracts.SessionsAnnotateResult, error) {
	if err := h.wait(ctx); err != nil {
		return contracts.SessionsAnnotateResult{}, err
	}
	return h.sessionHost.AnnotateSession(ctx, params)
}

func (h reconcileHost) ListAnnotatedSessions(
	ctx context.Context, params contracts.SessionsListParams,
) (contracts.SessionsAnnotatedListResult, error) {
	if err := h.wait(ctx); err != nil {
		return contracts.SessionsAnnotatedListResult{}, err
	}
	return h.sessionHost.ListAnnotatedSessions(ctx, params)
}

func (h reconcileHost) PromptSession(
	ctx context.Context, params contracts.SessionsPromptParams,
) (contracts.SessionPromptResult, error) {
	if err := h.wait(ctx); err != nil {
		return contracts.SessionPromptResult{}, err
	}
	return h.sessionHost.PromptSession(ctx, params)
}

func (h reconcileHost) SessionPromptStatus(
	ctx context.Context, params contracts.SessionPromptStatusParams,
) (contracts.SessionPromptStatusResult, error) {
	if err := h.wait(ctx); err != nil {
		return contracts.SessionPromptStatusResult{}, err
	}
	return h.sessionHost.SessionPromptStatus(ctx, params)
}

func (h reconcileHost) Request(ctx context.Context, method sdk.HostAPIMethod, params, result any) error {
	if err := h.wait(ctx); err != nil {
		return err
	}
	return h.sessionHost.Request(ctx, method, params, result)
}
