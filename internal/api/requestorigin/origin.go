package requestorigin

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

func ResolveAllowedOriginForTarget(
	origin string,
	requestScheme string,
	requestHost string,
	boundHost string,
	allowForwardedTarget bool,
) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}

	originSpec, ok := canonicalOriginFromURL(parsed)
	if !ok {
		return "", false
	}

	requestSpec, ok := canonicalOriginFromHost(requestHost, requestScheme, "")
	if !ok {
		return "", false
	}

	if originSpec.canonical == requestSpec.canonical && allowForwardedTarget {
		return origin, true
	}
	boundSpec, ok := canonicalOriginFromHost(boundHost, requestSpec.scheme, requestSpec.port)
	if !ok || !requestTargetCompatible(requestSpec, boundSpec) {
		return "", false
	}
	switch {
	case originSpec.canonical == requestSpec.canonical:
		return origin, true
	case !boundSpec.wildcard && originSpec.canonical == boundSpec.canonical:
		return origin, true
	default:
		return "", false
	}
}

func HasBrowserRequestMetadata(request *http.Request) bool {
	if request == nil {
		return false
	}
	return strings.TrimSpace(request.Header.Get("Origin")) != "" ||
		strings.TrimSpace(request.Header.Get("Sec-Fetch-Site")) != ""
}

func RequestTargetAllowedForMode(request *http.Request, boundHost string, allowForwardedTarget bool) bool {
	if request == nil {
		return false
	}
	requestSpec, ok := canonicalOriginFromHost(request.Host, RequestSchemeForTarget(request, allowForwardedTarget), "")
	if !ok {
		return false
	}
	if allowForwardedTarget {
		return true
	}
	boundSpec, ok := canonicalOriginFromHost(boundHost, requestSpec.scheme, requestSpec.port)
	return ok && requestTargetCompatible(requestSpec, boundSpec)
}

func requestTargetCompatible(requestSpec canonicalOrigin, boundSpec canonicalOrigin) bool {
	if requestSpec.scheme != boundSpec.scheme || requestSpec.port != boundSpec.port {
		return false
	}
	switch {
	case boundSpec.wildcard:
		return true
	case boundSpec.loopback:
		return requestSpec.loopback
	default:
		return requestSpec.hostname == boundSpec.hostname
	}
}

type canonicalOrigin struct {
	scheme    string
	hostname  string
	port      string
	canonical string
	loopback  bool
	wildcard  bool
}

const (
	defaultRequestScheme = "http"
	secureRequestScheme  = "https"
)

func RequestSchemeForTarget(r *http.Request, allowForwardedTarget bool) string {
	if r == nil {
		return defaultRequestScheme
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if allowForwardedTarget && err == nil && net.ParseIP(peer).IsLoopback() {
		forwarded := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
		if forwarded == secureRequestScheme || forwarded == defaultRequestScheme {
			return forwarded
		}
	}
	if r.TLS != nil {
		return secureRequestScheme
	}
	if scheme := strings.TrimSpace(r.URL.Scheme); scheme != "" {
		return strings.ToLower(scheme)
	}
	return defaultRequestScheme
}

func canonicalOriginFromURL(parsed *url.URL) (canonicalOrigin, bool) {
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	hostname := CanonicalHost(parsed.Hostname())
	port := normalizePort(scheme, parsed.Port())
	if scheme == "" || hostname == "" || port == "" {
		return canonicalOrigin{}, false
	}

	return canonicalOrigin{
		scheme:    scheme,
		hostname:  hostname,
		port:      port,
		canonical: scheme + "://" + net.JoinHostPort(hostname, port),
		loopback:  IsLoopbackHost(hostname),
		wildcard:  IsWildcardHost(hostname),
	}, true
}

func canonicalOriginFromHost(host string, scheme string, fallbackPort string) (canonicalOrigin, bool) {
	trimmedHost := strings.TrimSpace(host)
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if trimmedHost == "" || scheme == "" {
		return canonicalOrigin{}, false
	}

	hostname := CanonicalHost(trimmedHost)
	port := ""
	if parsedHost, parsedPort, err := net.SplitHostPort(trimmedHost); err == nil {
		hostname = CanonicalHost(parsedHost)
		port = parsedPort
	}
	if hostname == "" {
		return canonicalOrigin{}, false
	}

	port = normalizePort(scheme, firstNonEmptyString(port, fallbackPort))
	if port == "" {
		return canonicalOrigin{}, false
	}

	return canonicalOrigin{
		scheme:    scheme,
		hostname:  hostname,
		port:      port,
		canonical: scheme + "://" + net.JoinHostPort(hostname, port),
		loopback:  IsLoopbackHost(hostname),
		wildcard:  IsWildcardHost(hostname),
	}, true
}

func normalizePort(scheme string, port string) string {
	trimmed := strings.TrimSpace(port)
	if trimmed != "" {
		return trimmed
	}

	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func CanonicalHost(value string) string {
	host := strings.TrimSpace(value)
	if host == "" {
		return ""
	}
	if strings.Contains(host, "://") {
		if parsed, err := url.Parse(host); err == nil {
			host = parsed.Hostname()
		}
	} else if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	return strings.Trim(strings.TrimSpace(host), "[]")
}

func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func IsWildcardHost(host string) bool {
	switch host {
	case "", "0.0.0.0", "::":
		return true
	default:
		return false
	}
}
