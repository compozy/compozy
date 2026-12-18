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

// NavGuard applies static policy before any hook sees a request. Origins includes
// each bound listener, the hosted endpoints and the desktop product origin.
type NavGuard struct {
	Origins    []string
	LookupIP   func(context.Context, string, string) ([]netip.Addr, error)
	Dispatcher HookDispatcher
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
	if err := g.CheckURL(ctx, req.URL, req.TopLevel); err != nil {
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
			slog.WarnContext(ctx, "Browser navigation hook failed", "hook_name", h.Name, "required", h.Required)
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
		return g.CheckURL(ctx, u.Opaque, topLevel)
	case schemeHTTP, schemeHTTPS, "ws", "wss":
	default:
		return navigationBlocked()
	}
	return g.checkEndpoint(ctx, u)
}

func (g NavGuard) checkEndpoint(ctx context.Context, u *url.URL) error {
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
		if localHost(protected) && g.localAlias(ctx, host) {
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

func (g NavGuard) localAlias(ctx context.Context, host string) bool {
	if localHost(host) {
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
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
		if ip.Unmap().IsLoopback() || ip.Unmap().IsUnspecified() {
			return true
		}
	}
	return false
}
