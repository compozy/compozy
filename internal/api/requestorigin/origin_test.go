package requestorigin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestTargetAndOriginRegression(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, host, bound, origin string
		target, allowed           bool
	}{
		{"loopback ipv4", "127.0.0.1:8080", "localhost:8080", "http://127.0.0.1:8080", true, true},
		{"loopback ipv6", "[::1]:8080", "localhost:8080", "http://[::1]:8080", true, true},
		{"default port", "localhost", "localhost:80", "http://localhost:80", true, true},
		{"different port", "localhost:8081", "localhost:8080", "http://localhost:8081", false, false},
		{"cross origin", "localhost:8080", "localhost:8080", "http://localhost:8081", true, false},
		{"app token foreign origin", "localhost:8080", "localhost:8080", "https://app.example", true, false},
		{"different scheme", "localhost", "localhost", "https://localhost", true, false},
		{"null", "localhost", "localhost", "null", true, false},
		{"untrusted target", "external.example", "localhost", "http://external.example", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/", http.NoBody)
			r.Host = tc.host
			if got := RequestTargetAllowedForMode(r, tc.bound); got != tc.target {
				t.Fatalf("target = %v, want %v", got, tc.target)
			}
			_, got := ResolveAllowedOriginForTarget(tc.origin, "http", tc.host, tc.bound)
			if got != tc.allowed {
				t.Fatalf("origin allowed = %v, want %v", got, tc.allowed)
			}
		})
	}
}

// Invariant: a header that any client can write never changes the scheme of a request.
func TestRequestSchemeIgnoresForwardedHeader(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/", http.NoBody)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.RemoteAddr = "127.0.0.1:1234"
	if got := RequestSchemeForTarget(r); got != "http" {
		t.Fatalf("scheme = %q, want http", got)
	}
}
