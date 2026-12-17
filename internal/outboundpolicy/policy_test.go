package outboundpolicy

import (
	"net/url"
	"testing"
)

func mustPolicyURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}
	return u
}

func TestPolicyBlocksIPv4CompatibleLoopbackAndLinkLocal(t *testing.T) {
	p := New(false)
	for _, raw := range []string{
		"https://[::127.0.0.1]/",
		"https://[::7f00:1]/",
		"https://[::169.254.169.254]/",
		"https://[::a9fe:a9fe]/",
	} {
		if err := p.ValidateURL(mustPolicyURL(t, raw)); err == nil {
			t.Fatalf("ValidateURL(%s) = nil, want destination blocked", raw)
		}
	}
}

func TestPolicyKeepsIPv4MappedPublicAndBlocksMappedLoopback(t *testing.T) {
	p := New(false)
	if err := p.ValidateURL(mustPolicyURL(t, "https://[::ffff:127.0.0.1]/")); err == nil {
		t.Fatal("IPv4-mapped loopback must be blocked after Unmap")
	}
	if err := p.ValidateURL(mustPolicyURL(t, "https://[::ffff:8.8.8.8]/")); err != nil {
		t.Fatalf("IPv4-mapped public address must remain allowed, got %v", err)
	}
}
