package core

import (
	"context"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/session"
)

// orphanProbeSource reports no retained rows.
type orphanProbeSource struct{}

func (orphanProbeSource) RetainedOrphanedSessions(
	context.Context,
) ([]session.OrphanedSessionSummary, error) {
	return nil, nil
}

func TestDoctorPayloadWrapsOrphanedProbeRegistrationError(t *testing.T) {
	// Invariant: a failed orphaned-probe registration names the probe, so the
	// doctor failure says which probe could not be registered.
	// Owner: doctor payload composition; canonical suite: doctor payload.
	t.Run("Should name the orphaned probe when its registration fails", func(t *testing.T) {
		t.Parallel()

		registry := doctor.NewRegistry()
		// Register the orphaned probe id first, so the payload's registration collides.
		if err := registry.Register(&doctor.ProbeFunc{
			ProbeID:       doctor.OrphanedSessionsProbeID,
			ProbeCategory: contract.CategorySession,
			RunFunc: func(context.Context, *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
				return nil, nil
			},
		}); err != nil {
			t.Fatalf("Register(seed) error = %v", err)
		}
		err := registerOrphanedSessionsProbe(registry, orphanProbeSource{})
		if err == nil {
			t.Fatal("registerOrphanedSessionsProbe() error = nil, want the duplicate probe id")
		}
		if !strings.Contains(err.Error(), doctor.OrphanedSessionsProbeID) {
			t.Fatalf("registerOrphanedSessionsProbe() error = %v, want the orphaned probe id", err)
		}
	})

	t.Run("Should register the orphaned probe when the source serves it", func(t *testing.T) {
		t.Parallel()

		registry := doctor.NewRegistry()
		if err := registerOrphanedSessionsProbe(registry, orphanProbeSource{}); err != nil {
			t.Fatalf("registerOrphanedSessionsProbe() error = %v", err)
		}
		if len(registry.Probes()) != 1 {
			t.Fatalf("probes = %d, want the orphaned probe registered", len(registry.Probes()))
		}
	})
}
