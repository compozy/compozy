package heartbeat

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
)

type CheckSettingsStore interface {
	SetChecks(context.Context, string, bool, time.Duration) (agentinstance.Instance, error)
}

func (s *CheckService) SetChecks(ctx context.Context, id string, enabled bool) (agentinstance.Instance, error) {
	storage, ok := s.store.(CheckSettingsStore)
	if !ok {
		return agentinstance.Instance{}, errors.New("heartbeat: check settings unavailable")
	}
	cadence := s.config.Interval
	if enabled {
		target, err := s.environment.ResolveCheck(ctx, id)
		if err != nil {
			return agentinstance.Instance{}, err
		}
		cadence = s.checkInterval(&target.Policy)
	}
	return storage.SetChecks(ctx, id, enabled, cadence)
}

func (s *CheckService) checkInterval(policy *ResolvedPolicy) time.Duration {
	if policy.Preferences.MinInterval > 0 {
		return policy.Preferences.MinInterval
	}
	return s.config.Interval
}

func (s *CheckService) checkBackoff(cadence time.Duration, state InstanceWakeState, hasSources bool) time.Duration {
	if state.FailureStreak > 0 {
		return CheckBackoff(cadence, s.config.MaxInterval, state.FailureStreak)
	}
	if hasSources {
		return cadence
	}
	maximum := s.config.MaxInterval
	if s.config.QuietBackoffCap > 0 {
		maximum = s.config.QuietBackoffCap
	}
	return CheckBackoff(cadence, maximum, state.QuietStreak/3)
}

func CheckBackoff(interval, maximum time.Duration, streak int64) time.Duration {
	maximum = max(interval, maximum)
	delay := interval
	for streak > 0 && delay < maximum {
		if delay > maximum/2 {
			return maximum
		}
		delay *= 2
		streak--
	}
	return delay
}

func (s *CheckService) checkGate(target *CheckTarget, dryRun bool, now time.Time) (string, error) {
	if !s.config.Enabled {
		return "heartbeat_disabled", nil
	}
	if (!dryRun && target.Instance.State != "active") || target.Instance.ArchivedAt != nil ||
		!target.Instance.ChecksEnabled {
		return "heartbeat_disabled", nil
	}
	if target.Gate != "" {
		return target.Gate, nil
	}
	if !target.Policy.Enabled {
		return "policy_disabled", nil
	}
	if allowed, reason, err := target.Policy.Preferences.AllowsAtDetailed(now); err != nil {
		return "", err
	} else if !allowed {
		return reason, nil
	}
	if target.MainPrompting {
		return "session_prompt_active", nil
	}
	return "", nil
}

// eventWakeAt returns the earliest time a waiting event may wake the agent after a refused check.
// A time gate opens at its first allowed minute. A busy session, and a check without news that the
// event arrived too late for, are tried again at the minimum interval. Every other refusal needs a
// change, so it waits for the normal interval.
func (s *CheckService) eventWakeAt(target *CheckTarget, instanceID, reason string, now time.Time) time.Time {
	delay := s.checkInterval(&target.Policy)
	switch reason {
	case string(WakeReasonQuietWindow), string(WakeReasonOutsideActiveDays):
		delay = 0
	case string(WakeReasonSessionPromptActive),
		string(WakeReasonDigestEmpty), string(WakeReasonDigestUnchanged):
		delay = s.config.MinInterval
	}
	return NextAllowedCheckTime(now, delay, instanceID, target.Policy.Preferences)
}

func (s *CheckService) skipTarget(
	ctx context.Context, state InstanceWakeState, target *CheckTarget, req SkipRequest, dryRun, busyOverride bool,
) (CheckResult, error) {
	if dryRun || (req.ManualCheck && req.Reason != checkHookCancelled) {
		return CheckResult{Gate: req.Reason}, nil
	}
	req.Deferred = state.Deferred
	req.InstanceID = state.InstanceID
	req.ExpectedDue = state.NextWakeAt
	req.ExpiresAt = req.Now.Add(s.config.Retention)
	if busyOverride {
		req.NextWakeAt = NextCheckTime(req.Now, s.config.MinInterval, state.InstanceID)
	} else {
		prefs := target.Policy.Preferences
		cadence := s.checkBackoff(s.checkInterval(&target.Policy), state, len(prefs.Context.Sources) > 0)
		req.NextWakeAt = NextAllowedCheckTime(req.Now, cadence, state.InstanceID, prefs)
		req.EventWakeAt = s.eventWakeAt(target, state.InstanceID, req.Reason, req.Now)
	}
	_, err := s.store.Skip(ctx, req)
	return CheckResult{Gate: req.Reason}, err
}
