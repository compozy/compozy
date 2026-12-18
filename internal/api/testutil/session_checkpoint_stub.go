package testutil

import (
	"context"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
)

var _ core.SessionCheckpointReader = (*StubSessionManager)(nil)
var _ core.CheckoutRewindRecoverer = (*StubSessionManager)(nil)

func (s *StubSessionManager) ListCheckpoints(
	ctx context.Context, id string, opts session.ListCheckpointsOptions,
) (session.CheckpointsResult, error) {
	if s.ListCheckpointsFn == nil {
		return session.CheckpointsResult{}, session.ErrSessionNotFound
	}
	return s.ListCheckpointsFn(ctx, id, opts)
}

func (s *StubSessionManager) PreviewRewind(
	ctx context.Context, id string, opts session.PreviewRewindOptions,
) (session.RewindPreview, error) {
	if s.PreviewRewindFn == nil {
		return session.RewindPreview{}, session.ErrSessionNotFound
	}
	return s.PreviewRewindFn(ctx, id, opts)
}

func (s *StubSessionManager) RecoverCheckoutRewind(
	ctx context.Context, workspaceID, profileID, root, token string, acknowledge bool,
) (session.CheckoutRecoveryResult, error) {
	if s.RecoverCheckoutRewindFn == nil {
		return session.CheckoutRecoveryResult{}, session.ErrSessionNotFound
	}
	return s.RecoverCheckoutRewindFn(ctx, workspaceID, profileID, root, token, acknowledge)
}
