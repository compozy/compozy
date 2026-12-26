package extensionpkg

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
)

const (
	// forgeCapabilitiesTTL bounds how long a capability answer is reused for one remote set. A provider
	// restart or a changed provider set changes the cache key, so a stale winner is never reused.
	forgeCapabilitiesTTL = 10 * time.Minute
	// forgeRateLimitFallback holds a rate-limited provider when it named no reset time, as GitHub
	// advises for secondary limits without Retry-After.
	forgeRateLimitFallback = time.Minute
)

// forgeQuota is the daemon-wide forge read budget. Every forge read goes through the Manager, so a
// provider that reported a rate limit is not called again by any reader until its reset.
type forgeQuota struct {
	mu           sync.Mutex
	capabilities map[string]forgeCapabilitiesEntry
	limited      map[string]time.Time
	lookups      map[string]chan struct{}
}

type forgeCapabilitiesEntry struct {
	response extensioncontract.ForgeCapabilitiesResponse
	until    time.Time
}

func forgeCapabilitiesKey(generation string, remotes []string) string {
	return generation + "\x00" + strings.Join(remotes, "\n")
}

func forgeProviderGeneration(name string, startedAt time.Time) string {
	return name + "@" + strconv.FormatInt(startedAt.UnixNano(), 10)
}

func (q *forgeQuota) cachedCapabilities(
	key string,
	now time.Time,
) (extensioncontract.ForgeCapabilitiesResponse, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.capabilities[key]
	if !ok || !now.Before(entry.until) {
		return extensioncontract.ForgeCapabilitiesResponse{}, false
	}
	return cloneForgeCapabilities(entry.response), true
}

func (q *forgeQuota) storeCapabilities(
	key string,
	response extensioncontract.ForgeCapabilitiesResponse,
	now time.Time,
) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.capabilities == nil {
		q.capabilities = make(map[string]forgeCapabilitiesEntry)
	}
	for cached, entry := range q.capabilities {
		if !now.Before(entry.until) {
			delete(q.capabilities, cached)
		}
	}
	q.capabilities[key] = forgeCapabilitiesEntry{
		response: cloneForgeCapabilities(response), until: now.Add(forgeCapabilitiesTTL),
	}
}

// statusOrigin binds rename evidence to the selected provider before the status RPC.
// Other live candidate sets may contradict that selection but cannot supply a missing origin.
func (q *forgeQuota) statusOrigin(
	key string,
	remotes []string,
	selected extensioncontract.ForgeCapabilitiesResponse,
	now time.Time,
) extensioncontract.ForgeCapabilitiesResponse {
	if len(remotes) != 1 || strings.ContainsAny(remotes[0], "\r\n") || selected.HeadOwner != "" {
		return extensioncontract.ForgeCapabilitiesResponse{}
	}
	// An unchanged remote cannot be a rename. Avoid scanning the cache for ordinary status reads.
	if strings.TrimSuffix(remotes[0], ".git") == strings.TrimSuffix(selected.ServedRemote, ".git") {
		return extensioncontract.ForgeCapabilitiesResponse{}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for k, entry := range q.capabilities {
		if !strings.HasPrefix(k, key+"\n") || !now.Before(entry.until) {
			continue
		}
		v := entry.response
		if !v.Available || !v.Served || v.HeadOwner != "" {
			continue
		}
		if v.Winner != selected.Winner || v.Provider != selected.Provider ||
			v.ServedRemote != selected.ServedRemote || v.BaseRepository != selected.BaseRepository {
			return extensioncontract.ForgeCapabilitiesResponse{}
		}
	}
	return selected
}

// limitedUntil reports the reset time while provider is rate-limited.
func (q *forgeQuota) limitedUntil(provider string, now time.Time) (time.Time, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	until, ok := q.limited[provider]
	if !ok {
		return time.Time{}, false
	}
	if !now.Before(until) {
		delete(q.limited, provider)
		return time.Time{}, false
	}
	return until, true
}

// limit records a rate limit and returns the time the provider may be called again. A later reset
// wins, so a short secondary-limit hint never shortens a known primary reset.
func (q *forgeQuota) limit(provider string, retryAfter *time.Time, now time.Time) time.Time {
	until := now.Add(forgeRateLimitFallback)
	if retryAfter != nil && retryAfter.After(now) {
		until = retryAfter.UTC()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.limited == nil {
		q.limited = make(map[string]time.Time)
	}
	if current, ok := q.limited[provider]; ok && current.After(until) {
		return current
	}
	q.limited[provider] = until
	return until
}

func forgeRateLimitedError(until time.Time) error {
	return &ForgeProviderError{cause: extensioncontract.ForgeCauseRateLimited, RetryAfter: &until}
}

func cloneForgeCapabilities(
	response extensioncontract.ForgeCapabilitiesResponse,
) extensioncontract.ForgeCapabilitiesResponse {
	response.TemplatePaths = append([]string(nil), response.TemplatePaths...)
	if response.RetryAfter != nil {
		response.RetryAfter = new(*response.RetryAfter)
	}
	return response
}

// acquireCapabilities serializes misses for one key. Waiters retain their own cancellation;
// after admission they recheck the cache populated by the preceding caller.
func (q *forgeQuota) acquireCapabilities(ctx context.Context, key string) (func(), error) {
	for {
		q.mu.Lock()
		if q.lookups == nil {
			q.lookups = make(map[string]chan struct{})
		}
		pending, busy := q.lookups[key]
		if !busy {
			pending = make(chan struct{})
			q.lookups[key] = pending
			q.mu.Unlock()
			return func() {
				q.mu.Lock()
				delete(q.lookups, key)
				close(pending)
				q.mu.Unlock()
			}, nil
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-pending:
		}
	}
}
