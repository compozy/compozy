package cloudclient

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// endpointGroup names the endpoints that wait together. The cloud counts sign-ins per network and writes per
// account, so a limit on one group says nothing about the others.
type endpointGroup uint8

const (
	everyEndpoint endpointGroup = iota
	publicEndpoints
	signInEndpoints
	accountEndpoints
	computerEndpoints
	hostedTunnelEndpoints
	pushEndpoints
)

func groupOf(path string) endpointGroup {
	switch {
	case strings.HasPrefix(path, "/v1/device-flow"), path == "/v1/devices/enroll":
		return signInEndpoints
	case path == "/v1/gate-policy", strings.HasPrefix(path, "/.well-known/"):
		return publicEndpoints
	case path == remoteproto.BrowserRedemptionPath:
		return computerEndpoints
	case !strings.HasPrefix(path, "/v1/computers"):
		return accountEndpoints
	case strings.HasSuffix(path, "/tunnel"):
		return hostedTunnelEndpoints
	case strings.Contains(path, "/notifications"):
		return pushEndpoints
	default:
		return computerEndpoints
	}
}

// requestBackoff holds the last wait that the cloud asked for in each group.
type requestBackoff struct {
	mu    sync.Mutex
	waits map[endpointGroup]*Failure
}

// active returns the failure that still blocks a request of group, or nil.
func (b *requestBackoff) active(group endpointGroup, now time.Time) *Failure {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, key := range [...]endpointGroup{group, everyEndpoint} {
		if failure := b.waits[key]; failure != nil && now.Before(failure.RetryAt) {
			return failure
		}
	}
	return nil
}

// extend records the wait of failure. An unavailable cloud stops every group. The hosted tunnel endpoints also answer
// for Cloudflare, so their failure stops only them.
func (b *requestBackoff) extend(group endpointGroup, failure *Failure) {
	if failure.Status != http.StatusTooManyRequests && group != hostedTunnelEndpoints {
		group = everyEndpoint
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if last := b.waits[group]; last != nil && !failure.RetryAt.After(last.RetryAt) {
		return
	}
	if b.waits == nil {
		b.waits = make(map[endpointGroup]*Failure)
	}
	b.waits[group] = failure
}
