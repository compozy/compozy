package loop

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

// ClearInlineGoal hides the newest session-origin Goal and stops it first when still live.
func (s *service) ClearInlineGoal(
	ctx context.Context,
	ws WorkspaceID,
	originSessionID string,
	principal actor.Context,
) error {
	if strings.TrimSpace(string(ws)) == "" || strings.TrimSpace(originSessionID) == "" {
		return fmt.Errorf("%w: inline Goal clear identity is incomplete", ErrValidation)
	}
	if err := principal.Validate(); err != nil {
		return fmt.Errorf("%w: inline Goal clear actor: %w", ErrValidation, err)
	}
	if err := authorizeActorMutationScope(principal); err != nil {
		return err
	}
	clearStore, ok := s.store.(InlineGoalClearStore)
	if !ok {
		return fmt.Errorf("%w: inline Goal clear store is unavailable", ErrActionDependencyMissing)
	}
	clearedAt := s.now().UTC()
	result, err := clearStore.ClearInlineGoal(ctx, InlineGoalClearStoreRequest{
		WorkspaceID:     ws,
		OriginSessionID: strings.TrimSpace(originSessionID),
		Actor:           principal,
		ClearedAt:       clearedAt,
	})
	if err != nil {
		return err
	}
	if !result.Terminalized {
		return nil
	}
	s.revokeGoalPromptLeases(ctx, result.RevokedPromptLeases, TransitionCauseGoalClear)
	s.dispatchCoordinatorTerminal(ctx, result.Run, TransitionCauseGoalClear, clearedAt)
	return nil
}
