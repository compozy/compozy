package ingress

import "time"

// RateLimitError reports a spent budget and when the caller can try again.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string { return ErrRateLimited.Error() }

func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// DeliveryLimiter bounds webhook deliveries after their signature check. Refused requests and signed
// deliveries have separate budgets, so unsigned requests cannot stop the deliveries of a trigger.
type DeliveryLimiter struct {
	refused *RateLimiter
	signed  *RateLimiter
}

// NewDeliveryLimiter constructs a limiter that gives each budget maximum requests per window.
func NewDeliveryLimiter(maximum int, window time.Duration, now func() time.Time) *DeliveryLimiter {
	return &DeliveryLimiter{
		refused: NewRateLimiter(maximum, window, now),
		signed:  NewRateLimiter(maximum, window, now),
	}
}

// Refuse spends the budget of a source that sent a request without a valid signature.
func (l *DeliveryLimiter) Refuse(endpoint string, source string) error {
	if l == nil {
		return nil
	}
	return spendRateLimit(l.refused, endpoint, source)
}

// Admit spends the budget of one trigger for a signed delivery.
func (l *DeliveryLimiter) Admit(triggerID string) error {
	if l == nil {
		return nil
	}
	return spendRateLimit(l.signed, triggerID, "")
}

func spendRateLimit(limiter *RateLimiter, endpoint string, source string) error {
	allowed, retryAfter := limiter.Allow(endpoint, source)
	if allowed {
		return nil
	}
	return &RateLimitError{RetryAfter: retryAfter}
}
