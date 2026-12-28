package swarm

import (
	"context"
	"errors"
	"sync"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// Keep slack below the daemon's 10 requests per second and 20-request burst.
// A smaller additional budget for reconciliation leaves capacity for interactive work.
type hostPacingOptions struct {
	interval           time.Duration
	burst              int
	backgroundInterval time.Duration
	backgroundBurst    int
	attempts           int
}

func defaultHostPacing() hostPacingOptions {
	return hostPacingOptions{
		interval: time.Second / 9, burst: 16, backgroundInterval: 250 * time.Millisecond,
		backgroundBurst: 4, attempts: 3,
	}
}

func (o hostPacingOptions) resolved() hostPacingOptions {
	defaults := defaultHostPacing()
	o.interval = positiveOption(o.interval, defaults.interval)
	o.burst = positiveOption(o.burst, defaults.burst)
	o.backgroundInterval = positiveOption(o.backgroundInterval, defaults.backgroundInterval)
	o.backgroundBurst = positiveOption(o.backgroundBurst, defaults.backgroundBurst)
	o.attempts = positiveOption(o.attempts, defaults.attempts)
	return o
}

type hostRequestBudget struct {
	all, background hostRequestBucket
	policy          hostPacingOptions
}

type hostRequestBucket struct {
	mu     sync.Mutex
	last   time.Time
	credit time.Duration
}

func (b *hostRequestBucket) wait(ctx context.Context, interval time.Duration, burst int) error {
	capacity := interval * time.Duration(burst)
	for ctx.Err() == nil {
		b.mu.Lock()
		now := time.Now()
		if b.last.IsZero() {
			b.credit = capacity
		} else {
			b.credit = min(capacity, b.credit+now.Sub(b.last))
		}
		b.last = now
		delay := interval - b.credit
		if delay <= 0 {
			b.credit -= interval
		}
		b.mu.Unlock()
		if delay <= 0 {
			return ctx.Err()
		}
		if err := waitForHostBudget(ctx, delay); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func waitForHostBudget(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

type pacedHost struct {
	sessionHost
	budget     *hostRequestBudget
	background bool
}

func runPacedHostRequest[T any](ctx context.Context, h pacedHost, request func() (T, error)) (value T, err error) {
	policy := h.budget.policy.resolved()
	for attempt := 0; attempt < policy.attempts; attempt++ {
		if h.background {
			if err := h.budget.background.wait(ctx, policy.backgroundInterval, policy.backgroundBurst); err != nil {
				return value, errors.Join(sdk.ErrCanceledBeforeDispatch, err)
			}
		}
		if err := h.budget.all.wait(ctx, policy.interval, policy.burst); err != nil {
			return value, errors.Join(sdk.ErrCanceledBeforeDispatch, err)
		}
		value, err = request()
		delay, retry := hostBackpressure(err)
		if !retry || attempt == policy.attempts-1 {
			return value, err
		}
		if waitErr := waitForHostBudget(ctx, delay); waitErr != nil {
			return value, errors.Join(err, waitErr)
		}
	}
	return value, err
}

func hostBackpressure(err error) (time.Duration, bool) {
	delay, limited := sdk.RetryAfter(err)
	return delay, limited && delay > 0
}

func (h pacedHost) AnnotateSession(
	ctx context.Context, params contracts.SessionsAnnotateParams,
) (contracts.SessionsAnnotateResult, error) {
	return runPacedHostRequest(ctx, h, func() (contracts.SessionsAnnotateResult, error) {
		return h.sessionHost.AnnotateSession(ctx, params)
	})
}

func (h pacedHost) CreateChildSession(
	ctx context.Context, params contracts.SessionsChildCreateParams,
) (contracts.SessionsChildCreateResult, error) {
	return runPacedHostRequest(ctx, h, func() (contracts.SessionsChildCreateResult, error) {
		return h.sessionHost.CreateChildSession(ctx, params)
	})
}

func (h pacedHost) ListAnnotatedSessions(
	ctx context.Context, params contracts.SessionsListParams,
) (contracts.SessionsAnnotatedListResult, error) {
	return runPacedHostRequest(ctx, h, func() (contracts.SessionsAnnotatedListResult, error) {
		return h.sessionHost.ListAnnotatedSessions(ctx, params)
	})
}

func (h pacedHost) PromptSession(
	ctx context.Context, params contracts.SessionsPromptParams,
) (contracts.SessionPromptResult, error) {
	return runPacedHostRequest(ctx, h, func() (contracts.SessionPromptResult, error) {
		return h.sessionHost.PromptSession(ctx, params)
	})
}

func (h pacedHost) SessionPromptStatus(
	ctx context.Context, params contracts.SessionPromptStatusParams,
) (contracts.SessionPromptStatusResult, error) {
	return runPacedHostRequest(ctx, h, func() (contracts.SessionPromptStatusResult, error) {
		return h.sessionHost.SessionPromptStatus(ctx, params)
	})
}

func (h pacedHost) Request(ctx context.Context, method sdk.HostAPIMethod, params, result any) error {
	_, err := runPacedHostRequest(ctx, h, func() (struct{}, error) {
		return struct{}{}, h.sessionHost.Request(ctx, method, params, result)
	})
	return err
}
