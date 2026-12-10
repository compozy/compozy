package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// Keep slack below the daemon's 10 requests per second and 20-request burst.
// A smaller additional budget for reconciliation leaves capacity for interactive work.
const (
	hostRequestInterval       = time.Second / 9
	hostRequestBurst          = 16
	backgroundRequestInterval = 250 * time.Millisecond
	backgroundRequestBurst    = 4
	maxHostRequestAttempts    = 3
)

type hostRequestBudget struct {
	all, background hostRequestBucket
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
	for attempt := 0; attempt < maxHostRequestAttempts; attempt++ {
		if h.background {
			if err := h.budget.background.wait(ctx, backgroundRequestInterval, backgroundRequestBurst); err != nil {
				return value, err
			}
		}
		if err := h.budget.all.wait(ctx, hostRequestInterval, hostRequestBurst); err != nil {
			return value, err
		}
		value, err = request()
		delay, retry := hostBackpressure(err)
		if !retry || attempt == maxHostRequestAttempts-1 {
			return value, err
		}
		if waitErr := waitForHostBudget(ctx, delay); waitErr != nil {
			return value, errors.Join(err, waitErr)
		}
	}
	return value, err
}

func hostBackpressure(err error) (time.Duration, bool) {
	rpc, ok := errors.AsType[*sdk.RPCError](err)
	if !ok || rpc.Code != extensionpkg.HostAPIRateLimitedCode {
		return 0, false
	}
	var data struct {
		Code         string `json:"code"`
		RetryAfterMS *int64 `json:"retry_after_ms"`
	}
	if json.Unmarshal(rpc.Data, &data) != nil || data.RetryAfterMS == nil ||
		(data.Code != "" && data.Code != "rate_limited") {
		return 0, false
	}
	ms := max(int64(1), min(*data.RetryAfterMS, int64((time.Duration(1<<63-1))/time.Millisecond)))
	return time.Duration(ms) * time.Millisecond, true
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
