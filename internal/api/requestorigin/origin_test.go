package requestorigin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestTargetAndOriginRegression(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, host, bound, origin  string
		forwarded, target, allowed bool
	}{
		{"loopback ipv4", "127.0.0.1:8080", "localhost:8080", "http://127.0.0.1:8080", false, true, true},
		{"loopback ipv6", "[::1]:8080", "localhost:8080", "http://[::1]:8080", false, true, true},
		{"default port", "localhost", "localhost:80", "http://localhost:80", false, true, true},
		{"different port", "localhost:8081", "localhost:8080", "http://localhost:8081", false, false, false},
		{"cross origin", "localhost:8080", "localhost:8080", "http://localhost:8081", false, true, false},
		{"app token foreign origin", "localhost:8080", "localhost:8080", "https://app.example", false, true, false},
		{"different scheme", "localhost", "localhost", "https://localhost", false, true, false},
		{"null", "localhost", "localhost", "null", false, true, false},
		{"forwarded target", "external.example", "localhost", "http://external.example", true, true, true},
		{"untrusted target", "external.example", "localhost", "http://external.example", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/", http.NoBody)
			r.Host = tc.host
			if got := RequestTargetAllowedForMode(r, tc.bound, tc.forwarded); got != tc.target {
				t.Fatalf("target = %v, want %v", got, tc.target)
			}
			_, got := ResolveAllowedOriginForTarget(tc.origin, "http", tc.host, tc.bound, tc.forwarded)
			if got != tc.allowed {
				t.Fatalf("origin allowed = %v, want %v", got, tc.allowed)
			}
		})
	}
}

func TestForwardedSchemeRequiresLoopbackPeer(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/", http.NoBody)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.RemoteAddr = "127.0.0.1:1234"
	if got := RequestSchemeForTarget(r, true); got != "https" {
		t.Fatalf("trusted scheme = %q", got)
	}
	r.RemoteAddr = "192.0.2.1:1234"
	if got := RequestSchemeForTarget(r, true); got != "http" {
		t.Fatalf("untrusted scheme = %q", got)
	}
}
