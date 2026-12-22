package tunnelfixture

import (
	"net/http/httptest"
	"testing"
)

// Served is a fixture on a test HTTP server.
type Served struct {
	*Fixture
	// URL is the outer origin, for example http://127.0.0.1:41234.
	URL string
}

// Serve starts a fixture on a plain-HTTP test server and closes it at test cleanup.
func Serve(t testing.TB, opts Options) *Served {
	t.Helper()
	fixture, err := New(opts)
	if err != nil {
		t.Fatalf("create tunnel fixture: %v", err)
	}
	server := httptest.NewServer(fixture.Handler())
	t.Cleanup(server.Close)
	return &Served{Fixture: fixture, URL: server.URL}
}
