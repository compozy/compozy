package ingress

import (
	"hash/fnv"
	"strings"
	"sync"
	"time"
)

const maxTrackedIngressBudgets = 8192

type ingressRateBucket struct {
	started time.Time
	count   int
}

// RateLimiter bounds public requests independently for each endpoint and transport source.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[uint64]ingressRateBucket
	// pruneAt is the first instant at which a tracked bucket can have expired.
	pruneAt time.Time
	maximum int
	window  time.Duration
	now     func() time.Time
}

// NewRateLimiter constructs a bounded fixed-window limiter.
func NewRateLimiter(maximum int, window time.Duration, now func() time.Time) *RateLimiter {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &RateLimiter{
		buckets: make(map[uint64]ingressRateBucket),
		maximum: maximum,
		window:  window,
		now:     now,
	}
}

// Allow consumes one request budget and returns retry guidance when denied.
func (l *RateLimiter) Allow(endpoint string, source string) (bool, time.Duration) {
	if l == nil || l.maximum <= 0 || l.window <= 0 {
		return true, 0
	}
	fingerprint := ingressRateFingerprint(endpoint, source)
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	bucket, tracked := l.buckets[fingerprint]
	if !tracked || now.Sub(bucket.started) >= l.window {
		if !tracked && !l.reserveBucket(now) {
			return false, max(l.pruneAt.Sub(now), time.Second)
		}
		l.buckets[fingerprint] = ingressRateBucket{started: now, count: 1}
		return true, 0
	}
	if bucket.count >= l.maximum {
		return false, max(l.window-now.Sub(bucket.started), time.Second)
	}
	bucket.count++
	l.buckets[fingerprint] = bucket
	return true, 0
}

// reserveBucket makes room for a new key. It never evicts an active counter, because endpoint churn
// could then reset the budget of another sender.
func (l *RateLimiter) reserveBucket(now time.Time) bool {
	if len(l.buckets) >= maxTrackedIngressBudgets && !now.Before(l.pruneAt) {
		l.pruneAt = now.Add(l.window)
		for key, bucket := range l.buckets {
			expiresAt := bucket.started.Add(l.window)
			if !expiresAt.After(now) {
				delete(l.buckets, key)
			} else if expiresAt.Before(l.pruneAt) {
				l.pruneAt = expiresAt
			}
		}
	}
	return len(l.buckets) < maxTrackedIngressBudgets
}

func ingressRateFingerprint(endpoint string, source string) uint64 {
	normalizedEndpoint := strings.TrimSpace(endpoint)
	if normalizedEndpoint == "" {
		normalizedEndpoint = "unknown-endpoint"
	}
	normalizedSource := strings.TrimSpace(source)
	if normalizedSource == "" {
		normalizedSource = "unknown-source"
	}
	hasher := fnv.New64a()
	if _, err := hasher.Write([]byte(normalizedEndpoint)); err != nil {
		panic("hash.Hash.Write must not fail: " + err.Error())
	}
	if _, err := hasher.Write([]byte{0}); err != nil {
		panic("hash.Hash.Write must not fail: " + err.Error())
	}
	if _, err := hasher.Write([]byte(normalizedSource)); err != nil {
		panic("hash.Hash.Write must not fail: " + err.Error())
	}
	return hasher.Sum64()
}
