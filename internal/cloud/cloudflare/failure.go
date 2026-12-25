// SPDX-License-Identifier: FSL-1.1-MIT

package cloudflare

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

const (
	// Cloudflare refuses all API requests of the account for up to five minutes after the limit.
	defaultRateLimitWait = time.Minute
	maxRateLimitWait     = 5 * time.Minute
)

// RequestError reports a request that Cloudflare did not accept. Its text has no URL and no credential.
type RequestError struct {
	// Status is zero when no complete answer arrived.
	Status int
	cause  error
}

func (e *RequestError) Error() string {
	if e.Status == 0 {
		return "no valid answer from Cloudflare"
	}
	return fmt.Sprintf("unexpected HTTP %d from Cloudflare", e.Status)
}

func (e *RequestError) Unwrap() error { return e.cause }

// ErrorClass names the failure for logs and metrics.
func (e *RequestError) ErrorClass() string {
	if e.Status == 0 {
		return "cloudflare_unreachable"
	}
	return "cloudflare_" + strconv.Itoa(e.Status)
}

// Temporary reports whether the same request can succeed later with no change.
func Temporary(err error) bool {
	failure, ok := errors.AsType[*RequestError](err)
	return ok && (failure.Status == 0 || failure.Status == http.StatusTooManyRequests ||
		failure.Status >= http.StatusInternalServerError)
}

// RateLimited reports whether Cloudflare refuses the requests of the complete account.
func RateLimited(err error) bool {
	failure, ok := errors.AsType[*RequestError](err)
	return ok && failure.Status == http.StatusTooManyRequests
}

func rateLimitWait(header string) time.Duration {
	seconds, err := strconv.Atoi(header)
	if err != nil || seconds < 0 {
		return defaultRateLimitWait
	}
	return min(time.Duration(seconds)*time.Second, maxRateLimitWait)
}

// limited reports whether an earlier answer still refuses the requests of the account.
func (c *Client) limited() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now().Before(c.limitedUntil)
}

func (c *Client) limit(wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.limitedUntil = c.now().Add(wait)
}
