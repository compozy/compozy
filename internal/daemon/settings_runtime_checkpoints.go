package daemon

import (
	"errors"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/settings"
)

func (a daemonSettingsRuntimeApplier) applySessionCheckpoints(previous, next *config.Config) *settings.ApplyFailure {
	if previous.Session.Checkpoints == next.Session.Checkpoints {
		return nil
	}
	setter, ok := a.state.sessions.(interface {
		SetSessionCheckpoints(config.SessionCheckpointsConfig) error
	})
	var err error
	if !ok {
		err = errors.New("daemon: session checkpoint configuration is unavailable")
	} else {
		err = setter.SetSessionCheckpoints(next.Session.Checkpoints)
	}
	if err == nil {
		return nil
	}
	failure := configApplyFailure("session.checkpoints", "Session checkpoint configuration failed", err)
	return &failure
}
