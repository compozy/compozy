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

	"github.com/compozy/compozy/internal/diagnostics"
)

// NavGuard applies static policy before any hook sees a request. Origins includes
// each bound listener, the hosted endpoints and the desktop product origin.
type NavGuard struct {
	Origins        []string
	LookupIP       func(context.Context, string, string) ([]netip.Addr, error)
	interfaceAddrs func() ([]net.Addr, error)
	Dispatcher     HookDispatcher
}

func HookChainDeadline(matching []NavigationHook) time.Duration {
	const limit = 30 * time.Second
	total := time.Second
	for _, h := range matching {
		if h.Timeout >= limit-total {
			return limit
		}
		total += max(h.Timeout, 0)
	}
	return total
}

func navigationBlocked() error {
	return failure(ErrorCodeNavigationBlocked, "The browser blocked this request.")
}

func (g NavGuard) Check(ctx context.Context, req NavigationRequest, matching []NavigationHook) error {
	if err := g.checkURL(ctx, req.URL, req.TopLevel, true); err != nil {
		return err
	}
	chain, cancel := context.WithTimeout(ctx, HookChainDeadline(matching))
	defer cancel()
	for _, h := range matching {
		allow, err := g.dispatch(chain, h, req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.WarnContext(
				ctx,
				"Browser navigation hook failed",
				"hook_name",
				h.Name,
				"required",
				h.Required,
				"cause",
				diagnostics.FailureReason(err),
			)
			if h.Required {
				return navigationBlocked()
			}
			continue
		}
		if !allow {
			return navigationBlocked()
		}
	}
	return ctx.Err()
}

func (g NavGuard) dispatch(parent context.Context, h NavigationHook, req NavigationRequest) (bool, error) {
	if g.Dispatcher == nil {
		return false, navigationBlocked()
	}
	ctx := parent
	if h.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parent, h.Timeout)
		defer cancel()
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	allow, err := g.Dispatcher.PreNavigate(ctx, h, req)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return allow, err
}

func (g NavGuard) CheckURL(ctx context.Context, raw string, topLevel bool) error {
	return g.checkURL(ctx, raw, topLevel, false)
}

func (g NavGuard) checkURL(ctx context.Context, raw string, topLevel, dispatch bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return navigationBlocked()
	}
	switch u.Scheme {
	case "data":
		if topLevel {
			return navigationBlocked()
		}
		return nil
	case "about":
		if u.Opaque == "blank" || u.Opaque == "srcdoc" {
			return nil
		}
		return navigationBlocked()
	case "blob":
		if !strings.HasPrefix(u.Opaque, "http:") && !strings.HasPrefix(u.Opaque, "https:") {
			return navigationBlocked()
		}
		return g.checkURL(ctx, u.Opaque, topLevel, dispatch)
	case schemeHTTP, schemeHTTPS, "ws", "wss":
	default:
		return navigationBlocked()
	}
	return g.checkEndpoint(ctx, u, dispatch)
}

func (g NavGuard) checkEndpoint(ctx context.Context, u *url.URL, dispatch bool) error {
	host, port := endpoint(u)
	if host == "" || port == "" || strings.ContainsAny(u.Host, "\\%") {
		return navigationBlocked()
	}
	for _, rawOrigin := range g.Origins {
		origin, err := url.Parse(rawOrigin)
		if err != nil || origin.Hostname() == "" {
			return navigationBlocked()
		}
		protected, protectedPort := endpoint(origin)
		if port != protectedPort {
			continue
		}
		if host == protected {
			return navigationBlocked()
		}
		bound, err := netip.ParseAddr(protected)
		if err != nil && !localHost(protected) {
			continue
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			if g.protectedIP(bound, ip) {
				return navigationBlocked()
			}
			continue
		}
		// Fetch cannot pin Chromium to our DNS answer. Only literals can reach a listener port.
		if dispatch || g.localAlias(ctx, host, bound) {
			return navigationBlocked()
		}
	}
	return nil
}

func endpoint(u *url.URL) (string, string) {
	host := strings.TrimRight(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.Unmap().String()
	}
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case schemeHTTPS, "wss":
			port = "443"
		case schemeHTTP, "ws":
			port = "80"
		}
	} else {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "", ""
		}
		port = strconv.FormatUint(n, 10)
	}
	return host, port
}

func localHost(host string) bool {
	if host == localhostName || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.Unmap().IsLoopback() || ip.Unmap().IsUnspecified())
}

func (g NavGuard) protectedIP(bound, ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip == bound || ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	if !bound.IsUnspecified() {
		return false
	}
	list := g.interfaceAddrs
	if list == nil {
		list = net.InterfaceAddrs
	}
	addrs, err := list()
	if err != nil {
		return true
	}
	for _, addr := range addrs {
		if network, ok := addr.(*net.IPNet); ok {
			if local, ok := netip.AddrFromSlice(network.IP); ok && local.Unmap() == ip {
				return true
			}
		}
	}
	return false
}

func (g NavGuard) checkResponse(ctx context.Context, raw, remote string) error {
	if remote == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return navigationBlocked()
	}
	_, port := endpoint(u)
	ip, err := netip.ParseAddr(strings.Trim(remote, "[]"))
	if port == "" || err != nil {
		return navigationBlocked()
	}
	u.Host = net.JoinHostPort(ip.Unmap().String(), port)
	return g.checkEndpoint(ctx, u, false)
}

func (g NavGuard) localAlias(ctx context.Context, host string, bound netip.Addr) bool {
	if localHost(host) {
		return true
	}
	// Chromium accepts hexadecimal, octal and abbreviated IPv4 literals.
	// Never let a DNS lookup treat these as unrelated hostnames.
	last := host[strings.LastIndexByte(host, '.')+1:]
	if strings.HasPrefix(last, "0x") || strings.Trim(last, "0123456789") == "" {
		return true
	}
	lookup := g.LookupIP
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ips, err := lookup(lookupCtx, "ip", host)
	if err != nil || len(ips) == 0 {
		return true
	}
	for _, ip := range ips {
		if g.protectedIP(bound, ip) {
			return true
		}
	}
	return false
}
