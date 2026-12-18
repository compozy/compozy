package config

import (
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestBrowserRemoteScopeCeiling(t *testing.T) {
	t.Parallel()
	t.Run("Should retain an explicit remote ceiling verbatim [UT-047]", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultWithHome(HomePaths{})
		if !slices.Equal(cfg.Remote.MaxScopes, remoteproto.DefaultScopes(true)) {
			t.Fatalf("default ceiling = %v", cfg.Remote.MaxScopes)
		}
		overlay, err := loadConfigOverlayBytes(
			[]byte(`remote.max_scopes=["sessions:operate","browsers:read"]`),
			"user.toml",
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := overlay.Apply(&cfg); err != nil {
			t.Fatal(err)
		}
		if err := cfg.Remote.Validate(); err != nil ||
			!slices.Equal(
				cfg.Remote.MaxScopes,
				[]remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeBrowserR},
			) {
			t.Fatalf("explicit ceiling = %v, error = %v", cfg.Remote.MaxScopes, err)
		}
	})
}
