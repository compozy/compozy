package daemon

import (
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/admission"
)

func TestDaemonDrainStatusRequiresClosedAdmissionAndSettledWork(t *testing.T) {
	t.Parallel()

	t.Run("Should wait for admitted work before it is visible in the execution stores", func(t *testing.T) {
		t.Parallel()

		d := &Daemon{}
		finish := admission.Track(&d.admission)
		defer func() { finish() }()
		if err := d.admission.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := d.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		pending, err := d.DrainStatus(t.Context())
		if err != nil || !pending.AdmissionClosed || pending.SafeToStop ||
			pending.ActiveSessionExecutions != 0 || pending.ActiveTaskClaims != 0 {
			t.Fatalf("drain with work in admission = %#v, %v, want closed and unsafe", pending, err)
		}
		finish()
		finish = func() {}
		settled, err := d.DrainStatus(t.Context())
		if err != nil || !settled.SafeToStop {
			t.Fatalf("drain after admitted work settles = %#v, %v, want safe to stop", settled, err)
		}
	})

	t.Run("Should keep boot unsafe and retain an update drain through readiness", func(t *testing.T) {
		t.Parallel()

		d := &Daemon{booting: true}
		ctx := d.admission.BeginBoot(t.Context())
		if err := d.DrainFor(ctx, "update"); err != nil {
			t.Fatal(err)
		}
		if err := d.admission.CheckRuntime(ctx); err != nil {
			t.Fatalf("boot recovery blocked by drain: %v", err)
		}
		if err := d.admission.CheckRuntime(t.Context()); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("unprivileged admission during boot drain = %v, want ErrDraining", err)
		}
		status, err := d.DrainStatus(ctx)
		if err != nil || !status.AdmissionClosed || status.SafeToStop ||
			status.AuthoritativeClaimsSettled || status.SessionExecutionSettled {
			t.Fatalf("booting daemon drain status = %#v, %v, want closed and unsettled", status, err)
		}

		d.booting = false
		d.admission.FinishBoot()
		if err := d.admission.CheckRuntime(ctx); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("admission after boot with a retained drain = %v, want ErrDraining", err)
		}
		status, err = d.DrainStatus(ctx)
		if err != nil || !status.AdmissionClosed || !status.SafeToStop {
			t.Fatalf("ready daemon drain status = %#v, %v, want closed and safe to stop", status, err)
		}
	})

	tests := []struct {
		name             string
		state            DrainState
		activeExecutions int
		activeClaims     int
		executionsKnown  bool
		claimsKnown      bool
		wantSafe         bool
	}{
		{
			name:            "Should report safe only after admission closes with no authoritative work",
			state:           DrainStateDraining,
			executionsKnown: true,
			claimsKnown:     true,
			wantSafe:        true,
		},
		{
			name:             "Should keep active session execution unsafe",
			state:            DrainStateDraining,
			activeExecutions: 1,
			executionsKnown:  true,
			claimsKnown:      true,
		},
		{
			name:            "Should keep active task claims unsafe",
			state:           DrainStateDraining,
			activeClaims:    1,
			executionsKnown: true,
			claimsKnown:     true,
		},
		{
			name:            "Should keep open admission unsafe even when work is settled",
			state:           DrainStateActive,
			executionsKnown: true,
			claimsKnown:     true,
		},
		{
			name:            "Should fail closed when work settlement cannot be observed",
			state:           DrainStateDraining,
			executionsKnown: false,
			claimsKnown:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status := composeDrainStatus(
				tc.state,
				tc.activeExecutions,
				tc.activeClaims,
				tc.executionsKnown,
				tc.claimsKnown,
			)
			if status.SafeToStop != tc.wantSafe {
				t.Fatalf("composeDrainStatus() = %#v, want safe_to_stop=%t", status, tc.wantSafe)
			}
			if status.AdmissionClosed != (tc.state == DrainStateDraining) {
				t.Fatalf("admission_closed = %t, want %t", status.AdmissionClosed, tc.state == DrainStateDraining)
			}
			if status.ActiveSessionExecutions != tc.activeExecutions {
				t.Fatalf("active_session_executions = %d, want %d", status.ActiveSessionExecutions, tc.activeExecutions)
			}
			if status.ActiveTaskClaims != tc.activeClaims {
				t.Fatalf("active_task_claims = %d, want %d", status.ActiveTaskClaims, tc.activeClaims)
			}
			if status.AuthoritativeClaimsSettled != (tc.claimsKnown && tc.activeClaims == 0) {
				t.Fatalf(
					"authoritative_claims_settled = %t, want %t",
					status.AuthoritativeClaimsSettled,
					tc.claimsKnown && tc.activeClaims == 0,
				)
			}
			if status.SessionExecutionSettled != (tc.executionsKnown && tc.activeExecutions == 0) {
				t.Fatalf(
					"session_execution_settled = %t, want %t",
					status.SessionExecutionSettled,
					tc.executionsKnown && tc.activeExecutions == 0,
				)
			}
		})
	}
}
