package builtin

import (
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestBrowserToolScopes(t *testing.T) {
	t.Parallel()
	for want, verbs := range map[remoteproto.Scope][]string{
		remoteproto.ScopeBrowserR: {"status", "list", "get", "snapshot", "wait", "logs", "journal", "profiles"},
		remoteproto.ScopeBrowserW: {"open", "close", "navigate", "control", "act", "save_screenshot", "request_login", "evaluate"},
		"":                        {"engine_install", "import", "vault_policy", "unknown"},
	} {
		for _, verb := range verbs {
			t.Run("Should restrict browser_"+verb, func(t *testing.T) {
				t.Parallel()
				if got, ok := RemoteToolScope("compozy__browser_" + verb); got != want || ok != (want != "") {
					t.Fatalf("scope = %q, allowed = %v", got, ok)
				}
			})
		}
	}
}
