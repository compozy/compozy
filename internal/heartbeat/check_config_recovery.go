package heartbeat

import (
	"context"
	"errors"
	"time"
)

type configRecoveryStore interface {
	ConfigRejectedWakeIDs(context.Context, string, int) ([]string, error)
	RecoverConfigRejectedWake(context.Context, string, time.Time) error
}

func (s *CheckService) RecoverConfiguration(ctx context.Context, matches func(CheckTarget) (bool, error)) error {
	storage, ok := s.store.(configRecoveryStore)
	if !ok {
		return nil
	}
	var failures []error
	for after := ""; ; {
		ids, err := storage.ConfigRejectedWakeIDs(ctx, after, 100)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, id := range ids {
			after = id
			target, err := s.environment.ResolveCheck(ctx, id)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			if target.Gate != "" || !target.Policy.Enabled {
				continue
			}
			if matches != nil {
				matched, err := matches(target)
				if err != nil {
					return errors.Join(append(failures, err)...)
				}
				if !matched {
					continue
				}
			}
			// Recovery has no jitter so the retry is due within one resolved cadence.
			next := s.now().Add(s.checkInterval(&target.Policy))
			if err := storage.RecoverConfigRejectedWake(ctx, id, next); err != nil {
				failures = append(failures, err)
			}
		}
		if len(ids) < 100 {
			return errors.Join(failures...)
		}
	}
}

// Triage can use a different provider from the main session.
func (s *CheckService) TriageProvider(ctx context.Context, id string) string {
	target, err := s.environment.ResolveCheck(ctx, id)
	if err != nil {
		return ""
	}
	return target.TriageProvider
}
