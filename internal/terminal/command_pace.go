package terminal

import (
	"context"
	"errors"
	"time"
)

// Each slot records the next start time. A long-running command cannot hold a slot.
type commandPace struct {
	slots     chan time.Time
	maxWait   time.Duration
	pressured func() bool
}

// WithAgentCommandPacing spaces agent commands during host pressure. Interactive shells bypass this limit.
func WithAgentCommandPacing(burst int, maxWait time.Duration, pressured func() bool) Option {
	return func(m *Service) error {
		if burst < 1 || maxWait <= 0 || pressured == nil {
			return errors.New("terminal: command pacing requires a positive burst, a wait limit and a pressure source")
		}
		slots := make(chan time.Time, burst)
		for range burst {
			slots <- time.Time{}
		}
		m.commandPace = &commandPace{slots: slots, maxWait: maxWait, pressured: pressured}
		return nil
	}
}

func (p *commandPace) wait(ctx context.Context, actor Actor) error {
	if p == nil || actor.Kind != ActorKindAgent || !p.pressured() {
		return nil
	}
	budget, cancel := context.WithTimeout(ctx, p.maxWait)
	defer cancel()
	var next time.Time
	select {
	case <-budget.Done():
		return context.Cause(ctx)
	case next = <-p.slots:
	}
	defer func() { p.slots <- next }()
	if delay := time.Until(next); delay > 0 && p.pressured() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-budget.Done():
			return context.Cause(ctx)
		}
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	// Admit at most one burst per minimum command yield while the machine is saturated.
	next = time.Now().Add(minimumExecYield)
	return nil
}
