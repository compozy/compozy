package cloudclient

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// endpointGroup names the endpoints that wait together under Cloud rate limits.
type endpointGroup uint8

const (
	everyEndpoint endpointGroup = iota
	publicEndpoints
	signInEndpoints
	deviceFlowContinuationEndpoints
	accountEndpoints
	computerEndpoints
	hostedTunnelEndpoints
	pushEndpoints
)

func groupOf(path string) endpointGroup {
	switch {
	case path == "/v1/device-flow/token", path == "/v1/devices/enroll":
		return deviceFlowContinuationEndpoints
	case strings.HasPrefix(path, "/v1/device-flow"):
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
	failure := b.waits[group]
	if failure != nil && now.Before(failure.RetryAt) {
		return failure
	}
	// An issued grant has a deadline. Only its own responses can postpone its completion.
	if group != deviceFlowContinuationEndpoints {
		failure = b.waits[everyEndpoint]
		if failure != nil && now.Before(failure.RetryAt) {
			return failure
		}
	}
	return nil
}

// extend records the wait. Tunnel and device flow continuation responses affect only their groups.
func (b *requestBackoff) extend(group endpointGroup, failure *Failure) {
	if failure.Status != http.StatusTooManyRequests && group != hostedTunnelEndpoints &&
		group != deviceFlowContinuationEndpoints {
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
