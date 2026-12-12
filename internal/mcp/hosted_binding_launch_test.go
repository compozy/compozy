package mcp

import (
	"context"
	"errors"
	"testing"
)

func TestHostedServiceBindRunLaunchPresence(t *testing.T) {
	t.Parallel()

	t.Run("Should report missing launch record instead of silently succeeding", func(t *testing.T) {
		t.Parallel()
		service := &HostedService{}

		err := service.BindRun(context.Background(), "session-without-launch", "run-1", 1)
		if !errors.Is(err, ErrHostedLaunchMissing) {
			t.Fatalf("BindRun() error = %v, want ErrHostedLaunchMissing", err)
		}
	})

	t.Run("Should install run identity when launch exists", func(t *testing.T) {
		t.Parallel()
		service := &HostedService{
			launches: map[string]*hostedLaunchRecord{
				"sess": {},
			},
		}

		if err := service.BindRun(context.Background(), "sess", "run-ok", 7); err != nil {
			t.Fatalf("BindRun() error = %v, want nil", err)
		}
		launch := service.launches["sess"]
		if launch.runID != "run-ok" || launch.generation != 7 {
			t.Fatalf("launch identity = %q/%d, want run-ok/7", launch.runID, launch.generation)
		}
	})

	t.Run("Should reject incomplete identity before touching launches", func(t *testing.T) {
		t.Parallel()
		service := &HostedService{}

		if err := service.BindRun(context.Background(), "", "run-1", 1); err == nil {
			t.Fatal("BindRun() with empty session error = nil, want error")
		}
		if err := service.BindRun(context.Background(), "sess", "run-1", 0); err == nil {
			t.Fatal("BindRun() with zero generation error = nil, want error")
		}
	})
}
