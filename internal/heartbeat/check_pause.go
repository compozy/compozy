package heartbeat

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/agentinstance"
)

func (s *CheckService) SetPickHandler(handler func(context.Context, []agentinstance.Pick) error) {
	s.afterPicks = handler
}

func (s *CheckService) SetPauseHandler(handler func(context.Context, agentinstance.Instance) error) {
	s.afterPause = handler
}

func (s *CheckService) finish(ctx context.Context, req *FinishRequest) error {
	if req.Preview {
		return s.finishPreview(ctx, req)
	}
	settled := *req
	if err := s.refreshScheduledActions(ctx, &settled); err != nil {
		return err
	}
	result, err := s.store.Finish(ctx, &settled)
	if err != nil {
		return err
	}
	recordFollowUpAnswers(ctx, req.FollowUps, result.FollowUps)
	if s.config.FollowUpChanged != nil {
		for _, i := range result.FollowUps {
			s.config.FollowUpChanged(ctx, i)
		}
	}
	if len(result.Picks) > 0 && s.afterPicks != nil {
		if err := s.afterPicks(ctx, result.Picks); err != nil {
			slog.WarnContext(ctx, "agent.instance.pick.effects_failed", "instance_id", req.InstanceID, "error", err)
		}
	}
	if result.Paused == nil || s.afterPause == nil {
		return nil
	}
	// Instance maintenance retries effects from persisted instance state, including after restart.
	return s.afterPause(ctx, *result.Paused)
}

// Do not transfer approval from the triage snapshot to an action edited during the check.
func (s *CheckService) refreshScheduledActions(ctx context.Context, req *FinishRequest) error {
	if !req.Scheduled || req.DeliveryMode != CheckModeScheduled || len(req.Actions) == 0 {
		return nil
	}
	current, err := s.environment.ResolveCheck(ctx, req.InstanceID)
	if err != nil {
		return err
	}
	req.Actions = current.Policy.Frontmatter.Actions
	digest, err := AuthorityDigest(current.Policy.Frontmatter.CheckIns,
		AuthorityActions(req.Actions), current.ReadOnlyTools)
	if err != nil {
		return err
	}
	if current.Gate != "" || !current.Policy.Enabled || digest != req.AuthorityDigest ||
		current.DefinitionDir != req.DefinitionDir {
		req.AuthorityDigest = ""
	}
	return nil
}
