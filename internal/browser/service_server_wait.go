package browser

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type localEndpoint struct {
	host, port string
	addresses  []string
}

// Connect to literals even for *.localhost. Never resolve an untrusted name.
func loopbackEndpoint(u *url.URL) (localEndpoint, bool) {
	if u == nil || u.Scheme != "http" && u.Scheme != schemeHTTPS || u.User != nil {
		return localEndpoint{}, false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == schemeHTTPS {
			port = "443"
		}
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return localEndpoint{}, false
	}
	point := localEndpoint{host: host, port: port}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		point.addresses = []string{net.JoinHostPort("127.0.0.1", port), net.JoinHostPort("::1", port)}
	} else if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() && !ip.Is4In6() && ip.Zone() == "" {
		point.addresses = []string{net.JoinHostPort(ip.String(), port)}
	} else {
		return localEndpoint{}, false
	}
	return point, true
}

type serverRetry struct {
	tab      *liveTab
	life     int64
	revision uint64
	target   string
	probe    func(context.Context) bool
	since    time.Time
	cancel   context.CancelFunc
}

type retryKey struct{}

func (t *liveTab) endServerWaitLocked(outcome string) {
	if w := t.nav.wait; w != nil {
		w.cancel()
		t.nav.wait = nil
		t.info.WaitingForServer = nil
		slog.Info(
			"browser.server_wait.ended",
			fieldTabID,
			t.id,
			"outcome",
			outcome,
			"waited_ms",
			time.Since(w.since).Milliseconds(),
		)
	}
}

func (t *liveTab) updateServerWaitLocked() {
	refused := t.info.LoadError != nil && t.info.LoadError.Code == loadConnectionRefused
	if w := t.nav.wait; w != nil && (!refused || w.revision != t.info.NavigationID || w.target != t.nav.retryURL) {
		t.endServerWaitLocked("replaced")
	}
	if t.nav.wait != nil || !refused || t.nav.waited == t.info.NavigationID ||
		t.manager == nil || t.media.life == nil || t.media.life.Err() != nil || t.info.VaultTainted {
		return
	}
	target := t.nav.retryURL
	u, err := url.Parse(target)
	point, ok := loopbackEndpoint(u)
	if err != nil || !ok || strings.Contains(target, redacted) {
		return
	}
	since := t.nav.retrySince
	if since.IsZero() {
		since = time.Now()
	}
	t.nav.waited = t.info.NavigationID
	deadline := since.Add(10 * time.Minute)
	if !deadline.After(time.Now()) {
		return
	}
	ctx, cancel := context.WithDeadline(t.media.life, deadline)
	w := &serverRetry{
		tab:      t,
		life:     t.info.Life,
		revision: t.info.NavigationID,
		target:   target,
		probe:    point.available,
		since:    since,
		cancel:   cancel,
	}
	t.nav.wait = w
	t.info.WaitingForServer = &ServerWait{Address: net.JoinHostPort(point.host, point.port), Since: since}
	t.workers.Go(func() { w.run(ctx) })
}

func (w *serverRetry) currentLocked(t *liveTab) bool {
	return w.tab == t && t.nav.wait == w && w.life == t.info.Life && w.revision == t.info.NavigationID &&
		t.nav.retryURL == w.target && t.info.LoadError != nil && time.Now().Before(w.since.Add(10*time.Minute))
}

func (w *serverRetry) run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	t := w.tab
	t.mu.Lock()
	probe := w.probe
	t.mu.Unlock()
	outcome := "timeout"
	defer func() {
		t.mu.Lock()
		if t.nav.wait != w {
			t.mu.Unlock()
			return
		}
		t.endServerWaitLocked(outcome)
		t.mu.Unlock()
		t.notifyNavigation()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !probe(ctx) {
				continue
			}
			t.mu.Lock()
			current := w.currentLocked(t)
			t.mu.Unlock()
			if !current || ctx.Err() != nil {
				return
			}
			m := t.manager
			m.mu.Lock()
			ready := m.tabs[t.id] == t && t.ready && !t.closing && !m.closed && m.unloads[t.pageKey()] == nil
			m.mu.Unlock()
			if !ready {
				continue
			}
			actor := t.navigationActor(t.systemActor())

			work := context.WithValue(t.media.life, retryKey{}, w)
			if _, err := m.Navigate(
				work,
				actor,
				t.id,
				NavigateRequest{URL: w.target, Readiness: readinessNone},
			); err == nil {
				outcome = "connected"
				return
			}
			// A control change, annotation, or DevTools can temporarily refuse admission.
			t.mu.Lock()
			current = w.currentLocked(t)
			t.mu.Unlock()
			if !current {
				return
			}
		}
	}
}

func (p localEndpoint) available(ctx context.Context) bool {
	d := net.Dialer{Timeout: 400 * time.Millisecond}
	for _, address := range p.addresses {
		c, err := d.DialContext(ctx, "tcp", address)
		if err == nil {
			return c.Close() == nil
		}
	}
	return false
}

func (t *liveTab) navigationActor(free Actor) Actor {
	c := t.control
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Owner != Unclaimed {
		return c.owner
	}
	return free
}
