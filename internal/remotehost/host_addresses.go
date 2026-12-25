package remotehost

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/config"
)

const (
	// maxPublishedAddresses is the limit of Compozy Cloud for one computer.
	maxPublishedAddresses = 16
	publishRetryBase      = 5 * time.Second
	publishRetryMax       = 2 * time.Minute
)

// publishedAddresses orders the cloud updates of one run, so an old address list cannot replace a new one.
type publishedAddresses struct {
	wake chan struct{}

	mu   sync.Mutex
	sent []string // The last list that the cloud accepted. It is nil before the first one.
	off  bool     // Remote access is off at the cloud, so a late address list has no use.
}

// updateRemoteAccess changes the access state at the cloud together with the direct addresses.
func (h *Host) updateRemoteAccess(ctx context.Context, run *hostRun, enabled bool, addresses []string) error {
	addresses = publishable(addresses)
	run.published.mu.Lock()
	defer run.published.mu.Unlock()
	if err := h.cloud.UpdateRemoteAccess(ctx, run.control.id, run.control.key, enabled, addresses); err != nil {
		return err
	}
	run.published.sent, run.published.off = addresses, !enabled
	return nil
}

// publishLoop tells the cloud about the direct addresses that change without a change of the settings.
func (h *Host) publishLoop(run *hostRun) {
	delay := publishRetryBase
	var retry <-chan time.Time
	for {
		select {
		case <-run.ctx.Done():
			return
		case <-run.published.wake:
			if retry != nil {
				continue // The pending retry reads the current addresses.
			}
		case <-retry:
		}
		retry = nil
		changed, err := h.publishDirectAddresses(run)
		if err == nil {
			delay = publishRetryBase
			if changed {
				// The addresses can change during the request.
				run.published.notify()
			}
			continue
		}
		if run.ctx.Err() != nil {
			return
		}
		wait := max(delay, cloudclient.RetryDelay(h.opts.Now(), err))
		if delay == publishRetryBase {
			h.opts.Logger.WarnContext(run.ctx, "Could not publish the direct addresses of this computer",
				"code", hostFailureCode(err), "retry_in", wait)
		}
		retry = time.After(wait)
		delay = min(delay*2, publishRetryMax)
	}
}

// publishDirectAddresses sends the direct addresses that the cloud does not have yet. It leaves the access state
// unchanged, because the account owner can turn off remote access at the cloud.
func (h *Host) publishDirectAddresses(run *hostRun) (bool, error) {
	cfg := run.ingressConfig.Load()
	if cfg == nil || !cfg.Direct.Enabled || run.unlinked.Load() {
		return false, nil
	}
	addresses := publishable(run.listeners.addresses(ListenerDirect))
	run.published.mu.Lock()
	defer run.published.mu.Unlock()
	if run.published.off || (run.published.sent != nil && slices.Equal(run.published.sent, addresses)) {
		return false, nil
	}
	if err := h.cloud.PublishDirectAddresses(run.ctx, run.control.id, run.control.key, addresses); err != nil {
		return false, err
	}
	run.published.sent = addresses
	return true, nil
}

func (p *publishedAddresses) notify() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func publishable(addresses []string) []string {
	return append([]string{}, addresses[:min(len(addresses), maxPublishedAddresses)]...)
}

// followNetwork applies the current network addresses to the listeners of a run.
func (h *Host) followNetwork(run *hostRun) {
	// A change of the settings holds mu while it waits for this worker. The next minute tries again.
	if !h.mu.TryLock() {
		return
	}
	defer h.mu.Unlock()
	if h.run != run || run.unlinked.Load() {
		return
	}
	h.refreshListenersLocked(run, h.config)
}

func (h *Host) refreshListenersLocked(run *hostRun, cfg config.RemoteConfig) {
	desired, err := h.listenerAddresses(cfg)
	if err != nil {
		h.opts.Logger.WarnContext(run.ctx, "Could not read the network addresses of this computer", "error", err)
		return
	}
	h.reportListenFaultsLocked(run, run.listeners.refresh(run.ctx, h.opts.Logger, desired, h.opts.Now(), run.handler))
	if run.hosted.Load() == nil {
		h.restartHostedRoute(run)
	}
	run.published.notify()
}

// reportListenFaultsLocked logs each address one time when it stops and one time when it works again.
func (h *Host) reportListenFaultsLocked(run *hostRun, failed map[listenAddress]error) {
	faults := make(map[listenAddress]RemoteDiagnosis, len(failed))
	for address, err := range failed {
		faults[address] = startDiagnosis(err)
		if run.listenFaults[address] != faults[address] {
			h.opts.Logger.WarnContext(run.ctx, "A remote access address is not available",
				"route", address.kind.Route(), "address", address.address, "error", err)
		}
	}
	for address := range run.listenFaults {
		if _, still := faults[address]; !still {
			h.opts.Logger.InfoContext(run.ctx, "A remote access address is available again",
				"route", address.kind.Route(), "address", address.address)
		}
	}
	run.listenFaults = faults
}

// hostedFaultLocked explains a hosted route that is on without a listener.
func (r *hostRun) hostedFaultLocked() *RemoteDiagnosis {
	for address, fault := range r.listenFaults {
		if address.kind == ListenerHosted {
			return &fault
		}
	}
	return nil
}
