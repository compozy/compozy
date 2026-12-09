package auth

import "context"

// GrantRejection identifies one ended grant and its operator delivery scope.
type GrantRejection struct {
	ID          string
	Target      Target
	ProfileID   string
	WorkspaceID string
	Notify      bool
	Failure     RefreshFailure
}

// GrantRejectionStore commits a rejection only when it removes a credential.
// Saving a replacement token or deleting authorization state clears the rejection.
type GrantRejectionStore interface {
	RejectMCPAuthGrant(context.Context, Target, RefreshFailure) (*GrantRejection, error)
	GetMCPAuthGrantFailure(context.Context, Target) (*RefreshFailure, error)
}

// BindRefreshFailure restores the definition binding on a persisted refresh failure.
func BindRefreshFailure(failure RefreshFailure, definition string) RefreshFailure {
	failure.definition = definition
	return failure
}

// DefinitionFingerprint returns the binding of this record to the rejected server definition.
func (f RefreshFailure) DefinitionFingerprint() string { return f.definition }

// SetGrantRejectionNotifier wires the daemon-owned live delivery callback before refresh workers start.
func (g *MutationGeneration) SetGrantRejectionNotifier(notify func(GrantRejection)) {
	g.notifyGrantRejection = notify
}

func (s *Service) deleteRejectedGrant(
	ctx context.Context,
	target Target,
	failure RefreshFailure,
) (*GrantRejection, error) {
	if store, ok := s.store.(GrantRejectionStore); ok {
		return store.RejectMCPAuthGrant(ctx, target, failure)
	}
	return nil, s.store.DeleteMCPAuthToken(ctx, target)
}

func (s *Service) statusRefreshFailure(ctx context.Context, cfg ServerConfig, status Status) (Status, error) {
	failure, err := s.generation.lastRefreshFailure(cfg.Target)
	if err != nil {
		return status, err
	}
	if failure == nil && !status.TokenPresent {
		if store, ok := s.store.(GrantRejectionStore); ok {
			failure, err = store.GetMCPAuthGrantFailure(ctx, cfg.Target)
		}
	}
	return withRefreshFailure(status, failureForDefinition(cfg, failure)), err
}
