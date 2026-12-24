package cookiesite

import "testing"

func TestOf(t *testing.T) {
	t.Parallel()

	t.Run("Should group hosts by registrable domain", func(t *testing.T) {
		t.Parallel()
		for host, want := range map[string]string{
			"github.com":       "github.com",
			".github.com":      "github.com",
			"API.GitHub.com":   "github.com",
			"a.b.example.com":  "example.com",
			"shop.example.uk":  "example.uk",
			"a.example.co.uk":  "example.co.uk",
			"user.github.io":   "user.github.io",
			"a.user.github.io": "user.github.io",
			"github.io":        "github.io",
			"localhost":        "localhost",
			"127.0.0.1":        "127.0.0.1",
			"[::1]":            "[::1]",
			"":                 "",
		} {
			if got := Of(host); got != want {
				t.Errorf("Of(%q) = %q, want %q", host, got, want)
			}
		}
	})
}
