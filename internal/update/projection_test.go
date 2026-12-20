package update

import (
	"reflect"
	"testing"
)

func TestUpdateProjectionContracts(t *testing.T) {
	t.Run("Should preserve the archived app error and the English fallback for older journals", func(t *testing.T) {
		t.Parallel()
		const paused = "Automatic app update checks are paused after the previous install failed. Retry manually."
		const timeout = "The app update download timed out. Retry the update."
		for _, tc := range []struct{ detail, want string }{
			{timeout, timeout},
			{"", "The previous app install did not complete."},
		} {
			app := &AppTrackState{CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0"}
			archived := &Operation{LastError: tc.detail, App: &AppOperationState{
				ToVersion: "v1.1.0", Phase: PhaseFailed, ConsecutiveFailures: 1,
			}}
			applyArchivedAppFailure(app, archived, false)
			if app.Status != StatusFailed || app.Message != paused || app.LastError != tc.want {
				t.Fatalf("app = %#v, want paused checks with error %q", app, tc.want)
			}
			if archived.LastError != tc.detail {
				t.Fatalf("archived detail changed to %q", archived.LastError)
			}
		}
	})

	t.Run("Should offer a newer app release after an older installation failed", func(t *testing.T) {
		t.Parallel()
		app := &AppTrackState{CurrentVersion: "v1.0.0", LatestVersion: "v1.2.0", Status: StatusAvailable}
		archived := &Operation{LastError: "old failure", App: &AppOperationState{
			ToVersion: "v1.1.0", Phase: PhaseFailed, ConsecutiveFailures: 1,
		}}
		applyArchivedAppFailure(app, archived, false)
		if app.Status != StatusAvailable || app.LatestVersion != "v1.2.0" || app.LastError != "" {
			t.Fatalf("app = %#v, want newer available release", app)
		}
		app.LatestVersion = "v1.1.0"
		applyArchivedAppFailure(app, archived, false)
		if app.Status != StatusFailed || app.LastError != "old failure" {
			t.Fatalf("app = %#v, want same-release failure retained", app)
		}
	})
	t.Run("Should apply the frozen live and terminal aggregate precedence", func(t *testing.T) {
		t.Parallel()

		if got := AggregateLiveStatus(StatusAvailable, StatusApplying); got != StatusApplying {
			t.Fatalf("AggregateLiveStatus() = %q, want %q", got, StatusApplying)
		}
		if got := AggregateLiveStatus(StatusStaged, StatusBlocked, StatusFailed); got != StatusFailed {
			t.Fatalf("AggregateLiveStatus() = %q, want %q", got, StatusFailed)
		}
		if got := AggregateTerminalStatus(StatusAvailable, StatusUpdated, StatusStaged); got != StatusStaged {
			t.Fatalf("AggregateTerminalStatus() = %q, want %q", got, StatusStaged)
		}
		if got := AggregateTerminalStatus(StatusUpToDate, StatusUnsupported); got != StatusUpToDate {
			t.Fatalf("AggregateTerminalStatus() = %q, want %q", got, StatusUpToDate)
		}
	})

	t.Run("Should preserve every runtime and operation field in the live projection", func(t *testing.T) {
		t.Parallel()

		operation := &Operation{
			SchemaVersion: OperationSchemaVersion,
			ID:            "op-1",
			RequestedBy:   ActorDaemon,
			Revision:      7,
			Targets:       []Target{TargetRuntime, TargetApp},
			ActiveTarget:  TargetRuntime,
			Percent:       42,
			Runtime: &RuntimeOperationState{
				FromVersion: "v1", ToVersion: "v2",
				InstallMethod: InstallMethodDesktopApp,
				Phase:         PhaseDownloading,
			},
			App:       &AppOperationState{AttemptID: "attempt-1", Phase: PhasePending},
			Holder:    new(operationTestHolder("generation-1", testOperationNow)),
			StartedAt: testOperationNow,
		}
		state := ProjectMultiState(State{
			Status: StatusAvailable, InstallMethod: string(InstallMethodDesktopApp),
			CurrentVersion: "v1", LatestVersion: "v2", ReleaseURL: "https://example.test/v2",
			Recommendation: "recommendation", RestoredVersion: "v0", DaemonRestarted: true,
			Message: "runtime message", LastError: "runtime error",
		}, &AppTrackState{
			Status: StatusAvailable, Running: true, CurrentVersion: "v1", LatestVersion: "v2",
			ReleaseURL: "https://example.test/v2", Message: "app message",
		}, operation)

		want := MultiState{
			Aggregate: StatusApplying,
			Operation: &OperationView{
				ID: "op-1", Revision: 7, Targets: []Target{TargetRuntime, TargetApp},
				ActiveTarget: TargetRuntime, Phase: PhaseDownloading, Percent: 42,
				Holder: cloneHolder(operation.Holder), Waiting: WaitingNone, StartedAt: testOperationNow,
			},
			Runtime: RuntimeTrackState{
				Status: StatusApplying, InstallMethod: string(InstallMethodDesktopApp),
				Managed: false, CurrentVersion: "v1", LatestVersion: "v2",
				ReleaseURL: "https://example.test/v2", Recommendation: "recommendation",
				RestoredVersion: "v0", DaemonRestarted: true,
				Message: "runtime message", LastError: "runtime error",
			},
			App: &AppTrackState{
				Status: StatusAvailable, Running: true, CurrentVersion: "v1", LatestVersion: "v2",
				ReleaseURL: "https://example.test/v2", Message: "app message",
			},
		}
		if !reflect.DeepEqual(state, want) {
			t.Fatalf("ProjectMultiState() = %#v, want %#v", state, want)
		}
	})

	t.Run("Should project archived runtime rollback truth", func(t *testing.T) {
		t.Parallel()

		runtime := State{Status: StatusAvailable, CurrentVersion: "v1.0.0"}
		applyArchivedRuntimeOutcome(&runtime, &Operation{
			LastError: "replacement health check failed",
			Runtime: &RuntimeOperationState{
				FromVersion: "v1.0.0", ToVersion: "v1.1.0",
				Phase:           PhaseRolledBack,
				DaemonRestarted: true,
			},
		})
		if runtime.Status != StatusFailed || runtime.RestoredVersion != "v1.0.0" ||
			!runtime.DaemonRestarted || runtime.LastError != "replacement health check failed" {
			t.Fatalf("archived rollback projection = %#v, want complete rollback truth", runtime)
		}
	})
}

func TestOperationPhaseToUIPhase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		target  Target
		phase   OperationPhase
		percent int
		want    UIPhase
	}{
		{name: "runtime download", target: TargetRuntime, phase: PhaseDownloading, percent: 10, want: UIPhaseDownload},
		{name: "runtime verify", target: TargetRuntime, phase: PhaseVerifying, percent: -1, want: UIPhaseVerify},
		{name: "runtime install", target: TargetRuntime, phase: PhaseSwapping, percent: -1, want: UIPhaseInstall},
		{name: "runtime start", target: TargetRuntime, phase: PhaseRestarting, percent: -1, want: UIPhaseStart},
		{
			name:    "runtime ready check",
			target:  TargetRuntime,
			phase:   PhaseHealthChecking,
			percent: -1,
			want:    UIPhaseReadyCheck,
		},
		{name: "runtime ready", target: TargetRuntime, phase: PhaseFinalized, percent: 100, want: UIPhaseReady},
		{name: "app download", target: TargetApp, phase: PhaseApplying, percent: 50, want: UIPhaseDownload},
		{name: "app verify", target: TargetApp, phase: PhaseApplying, percent: 100, want: UIPhaseVerify},
		{name: "app install", target: TargetApp, phase: PhaseInstallerHandoff, percent: -1, want: UIPhaseInstall},
		{name: "app start", target: TargetApp, phase: PhaseRestarted, percent: -1, want: UIPhaseStart},
		{name: "app ready", target: TargetApp, phase: PhaseVerified, percent: 100, want: UIPhaseReady},
	}
	for _, test := range tests {
		t.Run("Should map "+test.name, func(t *testing.T) {
			t.Parallel()
			got, ok := PhaseForUI(test.target, test.phase, test.percent)
			if !ok || got != test.want {
				t.Fatalf(
					"PhaseForUI(%q, %q, %d) = %q/%t, want %q/true",
					test.target,
					test.phase,
					test.percent,
					got,
					ok,
					test.want,
				)
			}
		})
	}
}

// TestRecoveredRuntimeProjection verifies recovered versions clear obsolete rollback presentation without rewriting history.
func TestRecoveredRuntimeProjection(t *testing.T) {
	t.Parallel()
	for _, current := range []string{"v1.1.0", "1.2.0"} {
		t.Run("Should clear historical rollback after recovery to "+current, func(t *testing.T) {
			t.Parallel()
			state := State{Status: StatusUpToDate, CurrentVersion: current, Message: "current"}
			archived := &Operation{LastError: "old failure", Runtime: &RuntimeOperationState{
				FromVersion: "v1.0.0", ToVersion: "v1.1.0", Phase: PhaseRolledBack,
			}}
			applyArchivedRuntimeOutcome(&state, archived)
			if state.Status != StatusUpToDate || state.LastError != "" || state.RestoredVersion != "" {
				t.Fatalf("recovered projection = %#v", state)
			}
		})
	}
}
