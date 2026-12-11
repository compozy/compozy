package daemon

import (
	"context"
	"fmt"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/store"
)

// Measure resolution only. No collector or native command runs, and the
// provider environment, home and credential source are all fixture-owned.
func BenchmarkProviderUsageTargets(b *testing.B) {
	for _, aliases := range []int{0, 12} {
		b.Run(fmt.Sprintf("aliases-%d", aliases), func(b *testing.B) {
			home, err := config.ResolveHomePathsFrom(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			cfg := config.DefaultWithHome(home)
			cfg.ProviderUsage = config.DefaultProviderUsageConfig()
			builtins := config.BuiltinProviders()
			for i := range aliases {
				provider := builtins["openrouter"]
				if i%2 == 0 {
					provider.EnvPolicy = config.ProviderEnvPolicyIsolated
				}
				cfg.Providers[fmt.Sprintf("team-%02d", i)] = provider
			}
			env := []string{"HOME=" + home.HomeDir, "PATH=" + home.HomeDir, "EXAMPLE_TOKEN=filtered"}
			for i := range 96 {
				env = append(env, fmt.Sprintf("FIXTURE_%03d=value", i))
			}
			r := &providerUsageResolver{
				cfg: cfg, home: home, baseEnv: env, secrets: benchmarkUsageSecrets{},
				collectors: providerusage.Registry{"openrouter": providerusage.NewOpenRouterCollector()},
			}
			ctx := b.Context()
			targets, err := r.Targets(ctx, store.DefaultProfileID)
			if err != nil || len(targets) != len(builtins)+aliases {
				b.Fatalf("resolved %d targets, want %d, err = %v", len(targets), len(builtins)+aliases, err)
			}
			routed := 0
			for _, target := range targets {
				if target.RouteFingerprint != "" && target.Route.BoundSecrets["api_key"] == "fixture" {
					routed++
				}
			}
			if routed != aliases+1 {
				b.Fatalf("resolved %d bound routes, want %d", routed, aliases+1)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.Targets(ctx, store.DefaultProfileID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

type benchmarkUsageSecrets struct{}

var _ modelcatalog.ProviderSecretResolver = benchmarkUsageSecrets{}

func (benchmarkUsageSecrets) ResolveRef(context.Context, string) (string, error) {
	return "fixture", nil
}
