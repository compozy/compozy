package daemon

import (
	"context"
	"errors"
	"testing"

	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
)

func TestHostedMCPLauncherAdapterBindRun(t *testing.T) {
	t.Parallel()

	t.Run("Should map a missing mcp launch to the session sentinel", func(t *testing.T) {
		t.Parallel()
		adapter := hostedMCPLauncherAdapter{service: &mcppkg.HostedService{}}

		err := adapter.BindRun(context.Background(), "sess-no-launch", "run-1", 1)
		if !errors.Is(err, session.ErrHostedRunLaunchMissing) {
			t.Fatalf("BindRun() error = %v, want session.ErrHostedRunLaunchMissing", err)
		}
		if errors.Is(err, mcppkg.ErrHostedLaunchMissing) {
			t.Fatalf("mapped error should not expose the mcp sentinel directly: %v", err)
		}
	})

	t.Run("Should report disabled when the service is absent", func(t *testing.T) {
		t.Parallel()
		adapter := hostedMCPLauncherAdapter{}

		if err := adapter.BindRun(context.Background(), "sess", "run", 1); !errors.Is(err, mcppkg.ErrHostedDisabled) {
			t.Fatalf("BindRun() error = %v, want ErrHostedDisabled", err)
		}
	})
}
