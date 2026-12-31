package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/store"
)

func TestProviderUsageResolverProfileAuthModeProxyBypass(t *testing.T) {
	t.Parallel()

	newResolver := func(t *testing.T) (*providerUsageResolver, *profile.Manager, compozyconfig.HomePaths) {
		t.Helper()
		upstream := proxytest.New(t)
		upstream.Set("/v8/management/credentials", proxytest.Response{
			Status: 200,
			Body:   `{"files":[{"provider":"claude","name":"acct","auth_index":"idx-1"}]}`,
		})
		home := testHomePaths(t)
		database := openDaemonTestGlobalDB(t)
		manager, err := profile.NewManager(profile.WithStore(database), profile.WithHomePaths(home))
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		cfg.ProviderProxy.Enabled = true
		cfg.ProviderProxy.BaseURL = upstream.URL
		cfg.ProviderProxy.ClientKeyRef = providerproxy.ClientRef
		cfg.ProviderProxy.ManagementKeyRef = providerproxy.ManagementRef
		cfg.ProviderProxy.Providers = map[string]string{"claude": providerproxy.RouteAutomatic}

		proxy := providerproxy.New(providerproxy.Options{
			Config:    cfg.ProviderProxy,
			Providers: cfg.Providers,
			Resolve: func(_ context.Context, ref string) (string, error) {
				switch ref {
				case providerproxy.ClientRef:
					return upstream.ClientKey, nil
				case providerproxy.ManagementRef:
					return upstream.ManagementKey, nil
				default:
					return "", nil
				}
			},
			Save: func(context.Context, compozyconfig.ProviderProxyConfig, map[string]string) error { return nil },
		})
		if _, err := proxy.Poll(t.Context()); err != nil {
			t.Fatalf("proxy.Poll() error = %v", err)
		}
		registry := providerUsageCollectors(time.Now, proxy, cfg.ProviderUsage.RefreshInterval)
		resolver := &providerUsageResolver{
			cfg:        cfg,
			home:       home,
			profiles:   manager,
			collectors: registry,
			proxy:      proxy,
		}
		return resolver, manager, home
	}

	findTarget := func(t *testing.T, targets []providerusage.Target, providerID string) providerusage.Target {
		t.Helper()
		for _, target := range targets {
			if target.ProviderID == providerID {
				return target
			}
		}
		t.Fatalf("provider %q missing from targets", providerID)
		return providerusage.Target{}
	}

	t.Run("Should keep default profile on proxy usage when machine-level proxy is enabled", func(t *testing.T) {
		t.Parallel()
		resolver, _, _ := newResolver(t)
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatalf("Targets(default) error = %v", err)
		}
		claude := findTarget(t, targets, "claude")
		if claude.CollectorID != providerusage.ProviderProxyCollectorID {
			t.Fatalf(
				"default claude CollectorID = %q, want %q",
				claude.CollectorID,
				providerusage.ProviderProxyCollectorID,
			)
		}
		if claude.Error != nil {
			t.Fatalf("default claude Error = %+v, want nil", claude.Error)
		}
	})

	for _, tc := range []struct {
		name        string
		profileName string
		overlay     string
	}{
		{
			name:        "Should bypass proxy usage for a profile bound_secret override while proxy stays enabled",
			profileName: "work-bound",
			overlay: strings.Join([]string{
				"[providers.claude]",
				`auth_mode = "bound_secret"`,
				"",
				"[[providers.claude.credential_slots]]",
				`name = "api_key"`,
				`target_env = "TEST_CLAUDE_API_KEY"`,
				`secret_ref = "env:TEST_CLAUDE_API_KEY"`,
				"required = true",
				"",
			}, "\n"),
		},
		{
			name:        "Should bypass proxy usage for a profile none auth override while proxy stays enabled",
			profileName: "work-none",
			overlay: strings.Join([]string{
				"[providers.claude]",
				`auth_mode = "none"`,
				"",
			}, "\n"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver, manager, home := newResolver(t)
			created, err := manager.Create(t.Context(), profile.CreateInput{Name: tc.profileName})
			if err != nil {
				t.Fatalf("Create(%q) error = %v", tc.profileName, err)
			}
			profileDir := filepath.Join(home.ProfilesDir, created.Name)
			if err := os.MkdirAll(profileDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(profileDir, compozyconfig.ConfigName),
				[]byte(tc.overlay),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			targets, err := resolver.Targets(t.Context(), created.ID)
			if err != nil {
				t.Fatalf("Targets(%q) error = %v", created.ID, err)
			}
			claude := findTarget(t, targets, "claude")
			if claude.CollectorID == providerusage.ProviderProxyCollectorID {
				t.Fatalf("profile %q claude unexpectedly selected proxy collector", tc.profileName)
			}
			if claude.Error == nil || claude.Error.Code != providerusage.ErrorCodeNoCollector {
				t.Fatalf("profile %q claude error = %+v, want no_collector", tc.profileName, claude.Error)
			}
		})
	}
}
