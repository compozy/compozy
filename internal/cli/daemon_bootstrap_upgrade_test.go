package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/spf13/cobra"
)

func TestDaemonBootstrapUpgrade(t *testing.T) {
	t.Run("Should emit proactive upgrade phase without counts when database upgrade is pending", func(t *testing.T) {
		original := probeBootstrapUpgradePending
		probeBootstrapUpgradePending = func(context.Context, string) (bool, store.MigrationPlanSummary, error) {
			return true, store.MigrationPlanSummary{DatabaseExists: true, Version: 236, HeadVersion: 239}, nil
		}
		t.Cleanup(func() { probeBootstrapUpgradePending = original })

		fixture := newBootstrapLockOwnerFixture(t)
		fixture.lockHeld = false
		fixture.recoverOnSpawn = 1

		events, err := fixture.run(t)
		if err != nil {
			t.Fatalf("bootstrap run error = %v", err)
		}
		var upgradeEvents []bootstrapEvent
		for _, event := range events {
			if event.Phase == bootstrapPhaseUpgrade {
				upgradeEvents = append(upgradeEvents, event)
			}
		}
		if len(upgradeEvents) != 1 {
			t.Fatalf("upgrade events = %#v, want 1", upgradeEvents)
		}
		if upgradeEvents[0].Status != bootstrapStatusStarted ||
			upgradeEvents[0].Percent != nil ||
			upgradeEvents[0].Completed != nil ||
			upgradeEvents[0].Total != nil {
			t.Fatalf("upgrade event = %#v, want indeterminate started event without counts", upgradeEvents[0])
		}
	})

	for _, tc := range []struct {
		name      string
		status    globaldb.UpgradeStatus
		wantClass bootstrapProbeClass
	}{
		{
			name: "Should fail immediately without retries on database_upgrade_disk_space",
			status: globaldb.UpgradeStatus{
				State:         globaldb.UpgradeStatusStateFailed,
				Code:          store.SQLiteUpgradeDiskSpace,
				RequiredBytes: 9_000_000_000,
				Path:          "/home/operator/.compozy",
				Step:          "disk_preflight",
			},
			wantClass: bootstrapProbeUpgradeDiskSpace,
		},
		{
			name: "Should fail immediately without retries on database_upgrade_failed",
			status: globaldb.UpgradeStatus{
				State: globaldb.UpgradeStatusStateFailed,
				Code:  store.SQLiteUpgradeFailed,
				Path:  "/home/operator/.compozy/compozy.db",
				Step:  "step_4_convert",
			},
			wantClass: bootstrapProbeUpgradeFailed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newBootstrapLockOwnerFixture(t)
			fixture.lockHeld = false
			if err := globaldb.WriteUpgradeStatus(
				bootstrapUpgradeStatusPath(fixture.homePaths),
				tc.status,
			); err != nil {
				t.Fatal(err)
			}

			events, err := fixture.run(t)
			if err == nil {
				t.Fatal("expected terminal upgrade failure")
			}
			if fixture.spawns != 1 {
				t.Fatalf("spawns = %d, want 1 (zero retries on terminal upgrade failure)", fixture.spawns)
			}
			if got := countBootstrapEvents(events, bootstrapPhaseStart, bootstrapStatusRetrying); got != 0 {
				t.Fatalf("retrying events = %d, want 0", got)
			}
			failed := events[len(events)-1]
			if failed.Phase != bootstrapPhaseFailed || failed.Status != bootstrapStatusFailed ||
				failed.Classification != tc.wantClass || failed.Upgrade == nil ||
				failed.Upgrade.Code != tc.status.Code ||
				failed.Upgrade.RequiredBytes != tc.status.RequiredBytes ||
				failed.Upgrade.Path != tc.status.Path ||
				failed.Upgrade.Step != tc.status.Step {
				t.Fatalf("final event = %#v, want typed upgrade failure %#v", failed, tc.status)
			}
		})
	}

	t.Run("Should retry database_in_use up to five times with typed retrying payload", func(t *testing.T) {
		fixture := newBootstrapLockOwnerFixture(t)
		fixture.lockHeld = false
		if err := globaldb.WriteUpgradeStatus(bootstrapUpgradeStatusPath(fixture.homePaths), globaldb.UpgradeStatus{
			State: globaldb.UpgradeStatusStateFailed,
			Code:  store.SQLiteUpgradeInUse,
			Path:  fixture.homePaths.DatabaseFile,
			Step:  "step_1_copy",
		}); err != nil {
			t.Fatal(err)
		}
		// Keep backoff tests fast by recovering on attempt 3.
		fixture.recoverOnSpawn = 3

		events, err := fixture.run(t)
		if err != nil {
			t.Fatalf("bootstrap run error = %v", err)
		}
		if fixture.spawns != 3 {
			t.Fatalf("spawns = %d, want 3", fixture.spawns)
		}
		retries := 0
		for _, event := range events {
			if event.Phase == bootstrapPhaseStart && event.Status == bootstrapStatusRetrying {
				retries++
				if event.Upgrade == nil || event.Upgrade.Code != store.SQLiteUpgradeInUse ||
					event.Classification != bootstrapProbeDatabaseInUse {
					t.Fatalf("retrying event = %#v, want database_in_use payload", event)
				}
			}
		}
		if retries != 2 {
			t.Fatalf("retry events = %d, want 2", retries)
		}
	})

	t.Run("Should emit upgrade phase when attaching to a live upgrading lock owner", func(t *testing.T) {
		fixture := newBootstrapLockOwnerFixture(t)
		fixture.bootAfterProbes = 2
		if err := globaldb.WriteUpgradeStatus(bootstrapUpgradeStatusPath(fixture.homePaths), globaldb.UpgradeStatus{
			State: globaldb.UpgradeStatusStateRunning,
			Step:  "step_4_convert",
			PID:   fixture.ownerPID,
		}); err != nil {
			t.Fatal(err)
		}

		events, err := fixture.run(t)
		if err != nil {
			t.Fatalf("bootstrap attach error = %v", err)
		}
		if got := countBootstrapEvents(events, bootstrapPhaseUpgrade, bootstrapStatusStarted); got != 1 {
			t.Fatalf("upgrade events = %d, want 1; events=%#v", got, events)
		}
	})

	t.Run("Should surface typed upgrade failure when an upgrading lock owner exits after failing", func(t *testing.T) {
		fixture := newBootstrapLockOwnerFixture(t)
		if err := globaldb.WriteUpgradeStatus(bootstrapUpgradeStatusPath(fixture.homePaths), globaldb.UpgradeStatus{
			State: globaldb.UpgradeStatusStateRunning,
			Step:  "step_4_convert",
			PID:   fixture.ownerPID,
		}); err != nil {
			t.Fatal(err)
		}
		baseInspect := fixture.deps.inspectDaemonLock
		inspections := 0
		fixture.deps.inspectDaemonLock = func(path string) (compozydaemon.LockOwner, error) {
			inspections++
			if inspections >= 2 {
				fixture.lockHeld = false
				fixture.ownerAlive = false
				_ = globaldb.WriteUpgradeStatus(bootstrapUpgradeStatusPath(fixture.homePaths), globaldb.UpgradeStatus{
					State: globaldb.UpgradeStatusStateFailed,
					Code:  store.SQLiteUpgradeFailed,
					Path:  fixture.homePaths.DatabaseFile,
					Step:  "step_4_convert",
				})
			}
			return baseInspect(path)
		}

		events, err := fixture.run(t)
		if err == nil {
			t.Fatal("expected typed upgrade failure on owner exit")
		}
		failed := events[len(events)-1]
		if failed.Phase != bootstrapPhaseFailed || failed.Upgrade == nil ||
			failed.Upgrade.Code != store.SQLiteUpgradeFailed || failed.Upgrade.Step != "step_4_convert" {
			t.Fatalf("final event = %#v, want typed step_4_convert failure", failed)
		}
	})

	t.Run(
		"Should show the session check of a replacement without the idle limit of a data upgrade",
		func(t *testing.T) {
			clock := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
			progress := contract.RestartProgress{
				Stage: globaldb.MigrationStageSessionRecovery, Completed: 1, Total: 4,
			}
			watch := newRestartProgressWatch(commandDeps{
				now:                         func() time.Time { return clock },
				restartMigrationIdleTimeout: time.Minute,
			}, nil)
			status := SettingsRestartStatusRecord{Status: contract.RestartOperationStarting, Progress: &progress}
			for range 2 {
				if err := watch.observe(status); err != nil {
					t.Fatalf("observe() of a session check error = %v, want no limit", err)
				}
				clock = clock.Add(30 * time.Minute)
			}
			var out bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&out)
			cmd.Flags().String(outputFlagName, string(OutputJSONL), "")
			if err := writeBootstrapMigrationProgress(cmd, progress); err != nil {
				t.Fatal(err)
			}
			var event bootstrapEvent
			if err := json.Unmarshal(out.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			if event.Stage != bootstrapStageMigrate || event.Migration != progress.Stage ||
				event.Percent == nil || *event.Percent != 25 || strings.Contains(event.Message, "Upgrading") {
				t.Fatalf("session check event = %#v, want 25%% of a check and no upgrade message", event)
			}
		},
	)

	t.Run("Should exempt live indeterminate database_upgrade from restart row-count stall", func(t *testing.T) {
		clock := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		deps := commandDeps{
			now:                         func() time.Time { return clock },
			processAlive:                func(pid int) bool { return pid == 9001 },
			restartMigrationIdleTimeout: time.Minute,
		}
		var observed []contract.RestartProgress
		watch := newRestartProgressWatch(deps, func(p contract.RestartProgress) {
			observed = append(observed, p)
		})
		status := SettingsRestartStatusRecord{
			NewPID:   9001,
			Progress: &contract.RestartProgress{Stage: globaldb.MigrationStageDatabaseUpgrade},
		}
		if err := watch.observe(status); err != nil {
			t.Fatalf("first observe() error = %v", err)
		}
		clock = clock.Add(30 * time.Minute)
		if err := watch.observe(status); err != nil {
			t.Fatalf("observe() after 30m indeterminate upgrade = %v, want nil", err)
		}
		if len(observed) != 1 {
			t.Fatalf("observed count = %d, want 1", len(observed))
		}

		// Verify writeBootstrapMigrationProgress emits indeterminate phase: "upgrade" without counts.
		var out bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&out)
		cmd.Flags().String(outputFlagName, string(OutputJSONL), "")
		if err := writeBootstrapMigrationProgress(cmd, *status.Progress); err != nil {
			t.Fatal(err)
		}
		var event bootstrapEvent
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &event); err != nil {
			t.Fatal(err)
		}
		if event.Phase != bootstrapPhaseUpgrade || event.Percent != nil ||
			event.Completed != nil || event.Total != nil {
			t.Fatalf("migration progress event = %#v, want indeterminate upgrade event", event)
		}
		if _, ok := errors.AsType[*bootstrapUpgradeFailure](errors.New("plain")); ok {
			t.Fatal("unexpected match")
		}
	})
}
