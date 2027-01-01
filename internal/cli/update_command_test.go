package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/procutil"
	compozyupdate "github.com/compozy/compozy/internal/update"
)

// Invariant: update commands preserve the frozen multi-format and mutation contract.
// Owning layer: CLI update command boundary.
// Canonical suite: TestUpdateCommandContract.
func TestUpdateCommandContract(t *testing.T) {
	t.Run("Should reproduce the frozen multi-target check transcript byte for byte", func(t *testing.T) {
		t.Parallel()

		state := compozyupdate.MultiState{
			Aggregate: compozyupdate.StatusAvailable,
			Runtime: compozyupdate.RuntimeTrackState{
				Status: compozyupdate.StatusAvailable, InstallMethod: "desktop-app", Managed: false,
				CurrentVersion: "0.5.0", LatestVersion: "0.5.1",
				ReleaseURL:      "https://github.com/compozy/compozy/releases/tag/v0.5.1",
				DaemonRestarted: false, Message: "CompozyOS runtime 0.5.1 is available.",
			},
			App: &compozyupdate.AppTrackState{
				Status: compozyupdate.StatusAvailable, Running: true,
				CurrentVersion: "0.5.0", LatestVersion: "0.5.1",
				Message: "CompozyOS app 0.5.1 is available.",
			},
		}
		deps := newTestDeps(t, &stubClient{})
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			return stubUpdateManager{
				checkAllFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
					return state, &compozyupdate.Release{Version: "0.5.1"}, nil
				},
			}, nil
		}

		stdout, machineProgress, err := executeRootCommand(t, deps, "update", "--check", "-o", "json")
		if err != nil || machineProgress != "" {
			t.Fatalf("executeRootCommand() = %q, %v; want no progress for a script", machineProgress, err)
		}
		const want = "{\n" +
			"  \"status\": \"available\",\n" +
			"  \"runtime\": {\n" +
			"    \"status\": \"available\",\n" +
			"    \"install_method\": \"desktop-app\",\n" +
			"    \"managed\": false,\n" +
			"    \"current_version\": \"0.5.0\",\n" +
			"    \"latest_version\": \"0.5.1\",\n" +
			"    \"release_url\": \"https://github.com/compozy/compozy/releases/tag/v0.5.1\",\n" +
			"    \"daemon_restarted\": false,\n" +
			"    \"message\": \"CompozyOS runtime 0.5.1 is available.\"\n" +
			"  },\n" +
			"  \"app\": {\n" +
			"    \"status\": \"available\",\n" +
			"    \"running\": true,\n" +
			"    \"current_version\": \"0.5.0\",\n" +
			"    \"latest_version\": \"0.5.1\",\n" +
			"    \"message\": \"CompozyOS app 0.5.1 is available.\"\n" +
			"  }\n" +
			"}\n"
		if stdout != want {
			t.Fatalf("update --check JSON =\n%s\nwant byte-identical:\n%s", stdout, want)
		}

		human, progress, err := executeRootCommand(t, deps, "update", "--check")
		if err != nil {
			t.Fatalf("executeRootCommand(human) error = %v", err)
		}
		if progress != "Checking for updates.\n" {
			t.Fatalf("update --check stderr = %q, want one progress line", progress)
		}
		toon, _, err := executeRootCommand(t, deps, "update", "--check", "-o", "toon")
		if err != nil {
			t.Fatalf("executeRootCommand(toon) error = %v", err)
		}
		assertOrderedSubstrings(t, human, []string{
			"Status", "available", "Runtime", "0.5.0", "0.5.1", "desktop-app", "App", "running", "Release",
		})
		assertOrderedSubstrings(t, toon, []string{
			"update{status,runtime,app,release}", "available", "0.5.0", "0.5.1", "desktop-app", "running",
		})
	})

	t.Run("Should emit the nested multi-target check record", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			return stubUpdateManager{
				checkFn: func(_ context.Context, opts compozyupdate.CheckOptions) (compozyupdate.State, *compozyupdate.Release, error) {
					if !opts.ForceRefresh {
						t.Fatal("CheckOptions.ForceRefresh = false, want true")
					}
					return compozyupdate.State{
						Supported: true, InstallMethod: string(compozyupdate.InstallMethodDirectBinary),
						CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0", Available: true,
						Status: compozyupdate.StatusAvailable, ReleaseURL: "https://example.test/v1.1.0",
						Message: "CompozyOS runtime v1.1.0 is available.",
					}, &compozyupdate.Release{Version: "v1.1.0"}, nil
				},
			}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "update", "--check", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		var record updateRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(update) error = %v", err)
		}
		if record.Status != compozyupdate.StatusAvailable || record.Runtime.Status != compozyupdate.StatusAvailable ||
			record.Runtime.CurrentVersion != "v1.0.0" || record.Runtime.LatestVersion != "v1.1.0" ||
			record.Runtime.Managed || record.Runtime.InstallMethod != "direct-binary" {
			t.Fatalf("update record = %#v, want nested available runtime", record)
		}
	})

	t.Run("Should show the standalone runtime when the app state cannot be read", func(t *testing.T) {
		t.Parallel()
		deps := newTestDeps(t, &stubClient{})
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			return stubUpdateManager{
				checkAllFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
					state := compozyupdate.ProjectMultiState(compozyupdate.State{
						InstallMethod:  string(compozyupdate.InstallMethodDirectBinary),
						Status:         compozyupdate.StatusAvailable,
						CurrentVersion: "v1.1.0",
						LatestVersion:  "v1.2.0",
					}, nil, nil)
					return state, &compozyupdate.Release{Version: "v1.2.0"},
						&compozyupdate.TargetError{
							Target: compozyupdate.TargetApp,
							Err:    errors.New("unreadable app state"),
						}
				},
			}, nil
		}
		stdout, progress, err := executeRootCommand(t, deps, "update", "--check", "-o", "json")
		if err != nil || progress != "" {
			t.Fatalf("update --check = %q, %v", progress, err)
		}
		var record updateRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatal(err)
		}
		if record.Status != compozyupdate.StatusAvailable || record.Runtime.LatestVersion != "v1.2.0" ||
			record.App != nil {
			t.Fatalf("update record = %+v, want only the promoted runtime", record)
		}
	})

	t.Run("Should reject combining check and cancel", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), "update", "--check", "--cancel")
		assertErrorContains(t, err, "cannot be combined")
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"Should reject both update guards", []string{"--if-idle", "--drain"}, "cannot be combined"},
		{"Should reject a guard with check", []string{"--check", "--if-idle"}, "only for applying updates"},
		{"Should reject a guard with cancel", []string{"--cancel", "--drain"}, "only for applying updates"},
		{"Should require drain for a drain timeout", []string{"--drain-timeout", "1s"}, "requires --drain"},
		{"Should reject a zero drain timeout", []string{"--drain", "--drain-timeout", "0s"}, "greater than zero"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), append([]string{"update"}, tc.args...)...)
			assertErrorContains(t, err, tc.want)
		})
	}

	for _, tc := range []struct {
		name       string
		flag       string
		start      DrainStatusRecord
		settle     bool
		booting    bool
		manualRace bool
		openOnPlan bool
		statusErr  error
		wantErr    string
		wantDrain  bool
		wantResume bool
	}{
		{
			name: "Should skip an unsafe update without changing admission",
			flag: "--if-idle", start: DrainStatusRecord{ActiveSessionExecutions: 1},
			wantErr: "active session executions: 1",
		},
		{
			name: "Should apply an idle-gated update from a safe snapshot",
			flag: "--if-idle", start: DrainStatusRecord{AdmissionClosed: true, SafeToStop: true},
		},
		{
			name: "Should recheck admission after preparing the update",
			flag: "--if-idle", start: DrainStatusRecord{AdmissionClosed: true, SafeToStop: true},
			openOnPlan: true, wantErr: "admission closed: false",
		},
		{
			name: "Should wait for the daemon to settle and then stage the update",
			flag: "--drain", start: DrainStatusRecord{ActiveTaskClaims: 1},
			settle: true, wantDrain: true, wantResume: true,
		},
		{
			name: "Should explicitly drain during boot and wait for readiness",
			flag: "--drain", start: DrainStatusRecord{AdmissionClosed: true},
			booting: true, settle: true, wantDrain: true, wantResume: true,
		},
		{
			name:      "Should leave admission unchanged when an older daemon lacks drain status",
			flag:      "--drain",
			start:     DrainStatusRecord{AdmissionClosed: true, ActiveTaskClaims: 1},
			statusErr: errors.New("GET /api/drain returned 404"),
			wantErr:   "GET /api/drain returned 404",
		},
		{
			name: "Should restore admission when drain times out",
			flag: "--drain", start: DrainStatusRecord{ActiveTaskClaims: 1},
			wantErr: "context deadline exceeded", wantDrain: true, wantResume: true,
		},
		{
			name: "Should preserve an existing drain when the wait times out",
			flag: "--drain", start: DrainStatusRecord{AdmissionClosed: true, ActiveTaskClaims: 1},
			wantErr: "context deadline exceeded", wantDrain: true,
		},
		{
			name: "Should preserve a manual drain that wins the race to close admission",
			flag: "--drain", start: DrainStatusRecord{ActiveTaskClaims: 1},
			manualRace: true, wantErr: "context deadline exceeded", wantDrain: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			admission := tc.start
			var drained, resumed, polled bool
			var drainOwner string
			store := newCLIUpdateOperationStore(t)
			var deps commandDeps
			client := &stubClient{
				getDrainStatusFn: func(context.Context) (DrainStatusRecord, error) {
					if tc.statusErr != nil {
						return DrainStatusRecord{}, tc.statusErr
					}
					if drained {
						operation, err := store.Read(t.Context())
						if err != nil || operation != nil {
							t.Fatalf(
								"update is recoverable before drain has settled: operation=%#v err=%v",
								operation,
								err,
							)
						}
						polled = true
						if tc.settle {
							homePaths, err := deps.resolveHome()
							if err != nil {
								t.Fatal(err)
							}
							lock, err := acquireDaemonStartUpdateLock(daemonStartUpdateLockPath(homePaths))
							if err != nil {
								t.Fatalf("runtime mutation lock unavailable during drain wait: %v", err)
							}
							if err := lock.Release(); err != nil {
								t.Fatal(err)
							}
							admission.ActiveTaskClaims = 0
							admission.SafeToStop = true
						}
					}
					return admission, nil
				},
				drainFn: func(_ context.Context, owner string) (DrainStatusRecord, error) {
					if owner == "" {
						t.Fatal("guarded drain has no owner")
					}
					drained = true
					if !tc.manualRace && (!admission.AdmissionClosed || tc.booting) {
						drainOwner = owner
					}
					admission.AdmissionClosed = true
					return admission, nil
				},
				undrainFn: func(ctx context.Context, owner string) (DrainStatusRecord, error) {
					if err := ctx.Err(); err != nil {
						return DrainStatusRecord{}, err
					}
					if owner == "" {
						t.Fatal("guarded cleanup has no owner")
					}
					if owner != drainOwner {
						return admission, nil
					}
					resumed = true
					admission.AdmissionClosed = false
					admission.SafeToStop = false
					return admission, nil
				},
			}
			deps = newTestDeps(t, client)
			deps.now = time.Now
			deps.pollInterval = time.Millisecond
			deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
				return stubUpdateManager{
					operationStore: store,
					checkAllFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
						return compozyupdate.MultiState{
							Aggregate: compozyupdate.StatusAvailable,
							App:       &compozyupdate.AppTrackState{Status: compozyupdate.StatusAvailable},
						}, nil, nil
					},
					planFn: func(
						_ context.Context, actor compozyupdate.Actor, targets []compozyupdate.Target, holder compozyupdate.Holder,
					) (compozyupdate.OperationRequest, error) {
						if tc.openOnPlan {
							admission.AdmissionClosed = false
							admission.SafeToStop = false
						}
						return compozyupdate.OperationRequest{
							RequestedBy: actor, Targets: targets, Holder: holder, Deadline: deps.now().Add(time.Minute),
							App: &compozyupdate.AppOperationState{
								FromVersion: "v1.0.0",
								ToVersion:   "v1.1.0",
								ReleaseTag:  "v1.1.0",
								Asset:       "app.zip",
								Digest:      "sha256:app",
								AttemptID:   "attempt-1",
								Phase:       compozyupdate.PhasePending,
							},
						}, nil
					},
				}, nil
			}
			args := []string{"update", tc.flag, "-o", "json"}
			if tc.flag == "--drain" && tc.wantErr != "" {
				args = append(args, "--drain-timeout", "100ms")
			}
			stdout, _, err := executeRootCommand(t, deps, args...)
			operation, readErr := store.Read(t.Context())
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.wantErr != "" {
				assertErrorContains(t, err, tc.wantErr)
				if operation != nil {
					t.Fatalf("unsafe update left an active operation: %#v", operation)
				}
			} else if err != nil || operation == nil || operation.App == nil || operation.App.Phase != compozyupdate.PhaseStaged {
				t.Fatalf("guarded update = %s, %v, operation %#v; want staged app", stdout, err, operation)
			}
			if drained != tc.wantDrain || resumed != tc.wantResume || (tc.settle && !polled) {
				t.Fatalf(
					"drained=%t resumed=%t polled=%t, want drain=%t resume=%t",
					drained,
					resumed,
					polled,
					tc.wantDrain,
					tc.wantResume,
				)
			}
			if tc.manualRace && !admission.AdmissionClosed {
				t.Fatal("timeout reopened the operator drain")
			}
		})
	}

	t.Run("Should decline cancel while an executor lease is live", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})
		store := newCLIUpdateOperationStore(t)
		operation := acquireCLIUpdateOperation(t, store, []compozyupdate.Target{compozyupdate.TargetRuntime})
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			return stubUpdateManager{operationStore: store}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "update", "--cancel", "-o", "json")
		if !errors.Is(err, compozyupdate.ErrOperationNotCancelable) {
			t.Fatalf("executeRootCommand() error = %v, want ErrOperationNotCancelable", err)
		}
		var record updateCancelRecord
		if decodeErr := json.Unmarshal([]byte(stdout), &record); decodeErr != nil {
			t.Fatalf("json.Unmarshal(cancel) error = %v", decodeErr)
		}
		if record.Status != compozyupdate.StatusBlocked || record.OperationID != operation.ID || record.Holder == nil {
			t.Fatalf("cancel record = %#v, want blocked holder", record)
		}
	})

	t.Run("Should cancel a dormant staged app operation", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})
		store := newCLIUpdateOperationStore(t)
		operation := acquireCLIUpdateOperation(t, store, []compozyupdate.Target{compozyupdate.TargetApp})
		staged, err := store.Transition(
			t.Context(),
			operation.ID,
			operation.Holder.ExecutorGeneration,
			operation.Revision,
			compozyupdate.Transition{
				Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorCLI,
				Target: compozyupdate.TargetApp, Phase: compozyupdate.PhaseStaged, Percent: 100,
			},
		)
		if err != nil {
			t.Fatalf("Transition(staged) error = %v", err)
		}
		_, err = store.Transition(t.Context(), staged.ID, staged.Holder.ExecutorGeneration, staged.Revision,
			compozyupdate.Transition{
				Kind: compozyupdate.TransitionWaitForApp, Actor: compozyupdate.ActorCLI,
				Target: compozyupdate.TargetApp, Percent: -1,
			})
		if err != nil {
			t.Fatalf("Transition(waiting) error = %v", err)
		}
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			return stubUpdateManager{operationStore: store}, nil
		}

		stdout, _, err := executeRootCommand(t, deps, "update", "--cancel", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		var record updateCancelRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(cancel) error = %v", err)
		}
		if record.Status != compozyupdate.StatusCanceled || record.OperationID != operation.ID {
			t.Fatalf("cancel record = %#v, want canceled operation", record)
		}
	})
}

func TestRestartProgressLines(t *testing.T) {
	t.Parallel()

	t.Run("Should print each stage once for each ten percent", func(t *testing.T) {
		t.Parallel()

		var lines []string
		deps := commandDeps{progress: func(pattern string, values ...any) {
			lines = append(lines, fmt.Sprintf(pattern, values...))
		}}
		report := deps.reportRestartProgress()
		report(contract.RestartProgress{Stage: "schema"})
		for _, completed := range []int64{0, 5, 12, 13, 100} {
			report(contract.RestartProgress{Stage: "events", Completed: completed, Total: 100})
		}
		want := []string{
			"Upgrading CompozyOS data.", "Upgrading CompozyOS data (0%).",
			"Upgrading CompozyOS data (12%).", "Upgrading CompozyOS data (100%).",
		}
		if !slices.Equal(lines, want) {
			t.Fatalf("progress lines = %q, want %q", lines, want)
		}
	})
}

func TestUpdateErrorLanguage(t *testing.T) {
	t.Run("Should translate schedule failures and preserve machine codes", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for code, want := range map[string]string{
			"preflight_failed": "verificação de inicialização",
			"restart_failed":   "reiniciar o daemon",
			"update_failed":    "atualização falhou",
			"unknown":          "operação agendada não foi concluída",
		} {
			if got := scheduleFailureText(OutputHuman, code); !strings.Contains(got, want) {
				t.Fatalf("human failure for %q = %q", code, got)
			}
			if got := scheduleFailureText(OutputToon, code); got != code {
				t.Fatalf("machine failure for %q = %q", code, got)
			}
		}
	})

	t.Run("Should explain incompatible update flags before contacting the daemon", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "update", "--check", "--cancel")
		assertErrorContains(t, err, "--check and --cancel cannot be combined")
		if got, ok := renderHumanExecutionError(
			err,
		); !ok ||
			!strings.Contains(got, "não combine --check com --cancel") {
			t.Fatalf("human error = %q", got)
		}
	})
	t.Run("Should localize drain counts in the human report and retain the raw error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &stubClient{
			getDrainStatusFn: func(context.Context) (DrainStatusRecord, error) {
				return DrainStatusRecord{AdmissionClosed: true, ActiveSessionExecutions: 1234, ActiveTaskClaims: 5}, nil
			},
		}
		err := requireUpdateDrainSafe(t.Context(), client)
		assertErrorContains(t, err, "admission closed: true, active session executions: 1234")
		record := failedUpdateRecord(updateRecord{}, err, compozyupdate.TargetRuntime)
		out, renderErr := updateBundle(record, err).human()
		if renderErr != nil || !strings.Contains(out, "admissão fechada: sim") ||
			!strings.Contains(out, "execuções de sessão ativas: 1.234") || !strings.Contains(out, "update --drain") {
			t.Fatalf("report = %q, error = %v", out, renderErr)
		}
		if record.Runtime.Message != err.Error() {
			t.Fatalf("raw error = %q, record = %q", err, record.Runtime.Message)
		}
	})
	t.Run("Should keep a runtime error verbatim before the translated restart hint", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := updateRecoveryError("pending", "Runtime update recovery failed.", true)
		if got, ok := renderHumanExecutionError(err); !ok || !strings.Contains(got, "pending Execute") ||
			!strings.Contains(got, "compozy daemon stop && compozy daemon start") {
			t.Fatalf("restart hint = %q", got)
		}
	})
}

func TestUpdateReportLanguage(t *testing.T) {
	t.Run("Should translate human update reports and retain versions and raw status values", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := updateRecord{
			Status: compozyupdate.StatusAvailable,
			Runtime: compozyupdate.RuntimeTrackState{
				CurrentVersion: "0.9.0", LatestVersion: "0.9.1", InstallMethod: "direct-binary",
				Message: "A newer CompozyOS release is available on the active channel.",
			},
			App: &compozyupdate.AppTrackState{CurrentVersion: "0.9.0", Running: true},
		}
		bundle := updateBundle(record, nil)
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"disponível", "0.9.0 → 0.9.1 (binário avulso)", "0.9.0 (em execução)",
			"Há uma nova versão do CompozyOS no canal ativo.",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("missing %q in %q", want, human)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "available,0.9.0 → 0.9.1 (direct-binary),0.9.0 (running)") {
			t.Fatalf("TOON = %q, error = %v", toon, err)
		}
		record.Runtime.Message = "waiting"
		if got, err := updateBundle(record, nil).human(); err != nil || !strings.Contains(got, "waiting") {
			t.Fatalf("external detail = %q, error = %v", got, err)
		}
	})
	t.Run("Should show the manual step in both languages only if the command cannot update", func(t *testing.T) {
		const releaseURL = "https://github.com/compozy/compozy/releases/tag/v1.1.0"
		const packageCommand = "Use `sudo dnf install https://github.com/compozy/compozy/releases/download/v1.1.0/compozy.rpm`."
		windowsAdvice := compozyupdate.ManualDirectBinaryRecommendation(releaseURL, "windows")
		for _, tc := range []struct {
			name     string
			language string
			runtime  compozyupdate.RuntimeTrackState
			label    string
			want     string
		}{
			{
				name: "Should print the package command", language: "en",
				runtime: compozyupdate.RuntimeTrackState{
					Status: compozyupdate.StatusAvailable, Managed: true, Recommendation: packageCommand,
				},
				label: "Recommendation:", want: packageCommand,
			},
			{
				name: "Should keep the package command in Portuguese", language: cliPortuguese,
				runtime: compozyupdate.RuntimeTrackState{
					Status: compozyupdate.StatusAvailable, Managed: true, Recommendation: packageCommand,
				},
				label: "Recomendação:", want: packageCommand,
			},
			{
				name: "Should translate the text around the link and the file", language: cliPortuguese,
				runtime: compozyupdate.RuntimeTrackState{
					Status: compozyupdate.StatusUnsupported, Recommendation: windowsAdvice,
				},
				label: "Recomendação:",
				want: "Baixe em " + releaseURL +
					" o arquivo da versão mais recente do CompozyOS para Windows e substitua `compozy.exe` manualmente.",
			},
			{
				name: "Should omit the step of a runtime that updates itself", language: "en",
				runtime: compozyupdate.RuntimeTrackState{
					Status: compozyupdate.StatusAvailable, Recommendation: "Run `compozy update`.",
				},
				label: "Recommendation:",
			},
			{
				name: "Should omit the step of a current runtime", language: "en",
				runtime: compozyupdate.RuntimeTrackState{
					Status: compozyupdate.StatusUpToDate, Managed: true, Recommendation: packageCommand,
				},
				label: "Recommendation:",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("COMPOZY_LANG", tc.language)
				out, err := updateBundle(updateRecord{Runtime: tc.runtime}, nil).human()
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(out, tc.label) != (tc.want != "") || !strings.Contains(out, tc.want) {
					t.Fatalf("report = %q, want %q with %q", out, tc.label, tc.want)
				}
			})
		}
	})
	t.Run("Should preserve the operation ID and executor PID when cancellation is refused", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		op := compozyupdate.Operation{
			ID:     "waiting",
			Holder: &compozyupdate.Holder{PID: 4321, Surface: compozyupdate.ActorCLI},
		}
		result := updateCancelBundle(updateCancelRecord{
			Status: compozyupdate.StatusBlocked, OperationID: op.ID, Holder: op.Holder,
			Message: updateCancelDeclinedMessage(&op, true),
		})
		human, err := result.human()
		if err != nil || !strings.Contains(human, "A operação waiting ainda está em execução (PID 4321 em cli)") {
			t.Fatalf("cancel output = %q, error = %v", human, err)
		}
		toon, err := result.toon()
		if err != nil || !strings.Contains(toon, "Operation waiting has a live executor (pid 4321 via cli)") {
			t.Fatalf("TOON = %q, error = %v", toon, err)
		}
	})
}

// Invariant: terminal update records report the actual affected track and outcome.
// Owning layer: CLI update projection.
// Canonical suite: TestUpdateTerminalProjection.
func TestUpdateTerminalProjection(t *testing.T) {
	t.Run("Should refresh the app-owned runtime from the local daemon after verified app install", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name            string
			runtimeVersion  string
			staged          bool
			starting        bool
			unavailable     bool
			stalled         bool
			incompatible    bool
			restarted       bool
			reusedPID       bool
			absent          bool
			corruptBaseline bool
			snapshotTimeout bool
			wantErr         string
		}{
			{name: "Should observe the bundled runtime and a replaced daemon", runtimeVersion: "v1.1.0", restarted: true},
			{name: "Should recognize a new daemon start even when the PID is reused", runtimeVersion: "v1.1.0", restarted: true, reusedPID: true},
			{name: "Should preserve a newer compatible runtime", runtimeVersion: "v1.2.0"},
			{name: "Should not claim a restart when no daemon was initially running", runtimeVersion: "v1.1.0", absent: true},
			{name: "Should observe the new runtime when previous daemon discovery is corrupt", runtimeVersion: "v1.1.0", corruptBaseline: true},
			{name: "Should wait for an incompatible stable runtime to be replaced for a beta app", runtimeVersion: "v0.3.0", incompatible: true, wantErr: "cli: bundled runtime did not become ready before the update deadline: context deadline exceeded"},
			{name: "Should wait for the new daemon to report running", runtimeVersion: "v1.1.0", starting: true},
			{name: "Should keep a closed app staged without claiming runtime completion", staged: true},
			{name: "Should report a runtime observation failure after app success", unavailable: true, wantErr: "daemon snapshot failed"},
			{name: "Should report the update deadline when the runtime snapshot request is interrupted", snapshotTimeout: true, wantErr: "cli: bundled runtime did not become ready before the update deadline: context deadline exceeded"},
			{name: "Should not report completion while the old runtime remains active", stalled: true, wantErr: "cli: bundled runtime did not become ready before the update deadline: context deadline exceeded"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				targetVersion, fromVersion := "v1.1.0", "v1.0.0"
				if tc.incompatible {
					targetVersion, fromVersion = "v0.3.0-beta.38", "v0.3.0-beta.37"
				}
				deps := newTestDeps(t, &stubClient{}).withDefaults()
				paths, err := deps.resolveHome()
				if err != nil {
					t.Fatal(err)
				}
				info := compozydaemon.Info{
					PID: os.Getpid(), Port: 2123, StartedAt: mustProcessStartedAt(t),
				}
				previousInfo := info
				if tc.restarted {
					if tc.reusedPID {
						previousInfo.StartedAt = info.StartedAt.Add(-time.Hour)
					} else {
						previousInfo.PID++
					}
				}
				// Process liveness is the unit I/O boundary; discovery and HTTP status remain real.
				deps.processAlive = func(int) bool { return true }
				deps.processMatchesStartTime = func(int, time.Time) bool { return true }
				var requests, statusRequests atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
					if request.URL.Path == "/api/status" {
						status := daemonRunningStatus
						version := tc.runtimeVersion
						if version == "" {
							version = targetVersion
						}
						minAppVersion := targetVersion
						if tc.incompatible {
							minAppVersion = "v0.3.0"
						}
						if statusRequests.Add(1) < 3 && tc.starting {
							status = "starting"
						}
						if err := jsonv2.MarshalWrite(writer, StatusRecord{Daemon: DaemonStatus{
							Status: status, Version: version, PID: info.PID, StartedAt: info.StartedAt,
							Socket: paths.DaemonSocket, HTTPPort: info.Port, MinAppVersion: minAppVersion,
						}}); err != nil {
							t.Errorf("write daemon status: %v", err)
						}
						return
					}
					if request.Method != http.MethodGet || request.URL.Path != "/api/settings/update" {
						t.Errorf("unexpected daemon request: %s %s", request.Method, request.URL.Path)
						http.NotFound(writer, request)
						return
					}
					attempt := requests.Add(1)
					if tc.snapshotTimeout {
						<-request.Context().Done()
						return
					}
					if tc.unavailable {
						http.Error(writer, "daemon snapshot failed", http.StatusInternalServerError)
						return
					}
					currentVersion := tc.runtimeVersion
					status := contract.SettingsUpdateStatusKind(compozyupdate.StatusUpToDate)
					if attempt == 1 || tc.stalled {
						currentVersion = fromVersion
						status = contract.SettingsUpdateStatusKind(compozyupdate.StatusAvailable)
					}
					if err := jsonv2.MarshalWrite(
						writer,
						SettingsUpdateRecord{Runtime: contract.SettingsUpdateRuntimePayload{
							Status: status, InstallMethod: contract.SettingsUpdateInstallDesktopApp,
							CurrentVersion: currentVersion, LatestVersion: targetVersion,
							Message: "Current daemon runtime.",
						}},
					); err != nil {
						t.Errorf("write daemon snapshot: %v", err)
					}
				}))
				t.Cleanup(server.Close)
				client := testDaemonHTTPClient(t, server)
				deps.newClient = func(target ClientTarget) (DaemonClient, error) {
					if target.kind != clientTargetLocal || target.socketPath != paths.DaemonSocket {
						t.Fatalf("runtime observation target = %#v, want this home's local daemon", target)
					}
					return client, nil
				}
				deps.now = func() time.Time { return time.Now().UTC() }
				deps.pollInterval = time.Millisecond
				updateRuntime := newCLIUpdateRuntime(deps, paths)
				base := updateRecord{
					Runtime: compozyupdate.RuntimeTrackState{
						Status:         compozyupdate.StatusAvailable,
						InstallMethod:  string(compozyupdate.InstallMethodDesktopApp),
						CurrentVersion: fromVersion,
						LatestVersion:  targetVersion,
						Message:        "Old runtime snapshot.",
					},
					App: &compozyupdate.AppTrackState{
						Status: compozyupdate.StatusAvailable, Running: !tc.staged,
						CurrentVersion: fromVersion, LatestVersion: targetVersion,
					},
				}
				request := compozyupdate.OperationRequest{
					Targets: []compozyupdate.Target{compozyupdate.TargetApp},
					App:     &compozyupdate.AppOperationState{ToVersion: targetVersion, AttemptID: "attempt-1"},
				}
				if !tc.absent {
					if err := compozydaemon.WriteInfo(paths.DaemonInfo, previousInfo); err != nil {
						t.Fatal(err)
					}
				}
				if tc.corruptBaseline {
					if err := os.WriteFile(paths.DaemonInfo, []byte("{"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				updateRuntime.captureDaemonBeforeAppUpdate(request, base.Runtime)
				if err := compozydaemon.WriteInfo(paths.DaemonInfo, info); err != nil {
					t.Fatal(err)
				}
				archived := &compozyupdate.Operation{App: &compozyupdate.AppOperationState{
					ToVersion: targetVersion, AttemptID: "attempt-1", Phase: compozyupdate.PhaseVerified,
				}}
				if tc.staged {
					archived = nil
				}
				timeout := time.Second
				if tc.stalled || tc.incompatible || tc.snapshotTimeout {
					timeout = 200 * time.Millisecond
				}
				// Only the runtime observation uses this budget. Both daemon records are fixtures.
				request.Deadline = time.Now().Add(time.Second)
				ctx, cancel := context.WithTimeout(t.Context(), timeout)
				defer cancel()
				record, err := updateRuntime.finalizeUpdateRecord(ctx, base, request, nil, archived, nil)
				if tc.staged {
					if err != nil || record.Status != compozyupdate.StatusStaged || record.Runtime != base.Runtime ||
						requests.Load() != 0 {
						t.Fatalf("staged record = %#v, %v, requests = %d", record, err, requests.Load())
					}
					return
				}
				if tc.unavailable || tc.stalled || tc.incompatible || tc.snapshotTimeout {
					assertErrorContains(t, err, tc.wantErr)
					if record.Status != compozyupdate.StatusFailed ||
						record.Runtime.Status != compozyupdate.StatusFailed || record.Runtime.CurrentVersion != fromVersion ||
						record.App.Status != compozyupdate.StatusUpdated {
						t.Fatalf(
							"unconfirmed runtime record = %#v, %v, want explicit runtime failure and verified app",
							record,
							err,
						)
					}
					return
				}
				if err != nil || record.Status != compozyupdate.StatusUpdated ||
					record.Runtime.Status != compozyupdate.StatusUpToDate || record.Runtime.CurrentVersion != tc.runtimeVersion ||
					record.Runtime.LatestVersion != targetVersion || record.Runtime.DaemonRestarted != tc.restarted ||
					record.Runtime.Message != "Current daemon runtime." || record.App.Status != compozyupdate.StatusUpdated ||
					requests.Load() < 2 {
					t.Fatalf(
						"completed record = %#v, %v, requests = %d, want observed runtime %s",
						record,
						err,
						requests.Load(),
						tc.runtimeVersion,
					)
				}
				if tc.starting && statusRequests.Load() < 3 {
					t.Fatalf("daemon status requests = %d, want readiness after starting", statusRequests.Load())
				}
			})
		}
	})

	t.Run("Should report runtime-first success and a staged closed app", func(t *testing.T) {
		t.Parallel()

		record := updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{
				Status: compozyupdate.StatusAvailable, CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0",
			},
			App: &compozyupdate.AppTrackState{
				Status: compozyupdate.StatusAvailable, CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0",
			},
		}
		got := completedUpdateRecord(record, compozyupdate.OperationRequest{
			Runtime: &compozyupdate.RuntimeOperationState{
				ToVersion: "v1.1.0",
			},
			App: &compozyupdate.AppOperationState{
				ToVersion: "v1.1.0", AttemptID: "attempt-1",
			},
		}, nil)
		if got.Status != compozyupdate.StatusStaged || got.Runtime.Status != compozyupdate.StatusUpdated ||
			!got.Runtime.DaemonRestarted || got.App == nil || got.App.Status != compozyupdate.StatusStaged {
			t.Fatalf("completedUpdateRecord() = %#v, want updated runtime and staged app", got)
		}
	})

	t.Run("Should keep app-only failures and blocks off the runtime track", func(t *testing.T) {
		t.Parallel()

		base := updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusUpToDate},
			App:     &compozyupdate.AppTrackState{Status: compozyupdate.StatusAvailable},
		}
		failed := failedUpdateRecord(base, errors.New("app planning failed"), compozyupdate.TargetApp)
		if failed.Status != compozyupdate.StatusFailed || failed.Runtime.Status != compozyupdate.StatusUpToDate ||
			failed.App == nil || failed.App.Status != compozyupdate.StatusFailed || failed.App.LastError != "app planning failed" {
			t.Fatalf("failedUpdateRecord(app) = %#v, want app-only failure", failed)
		}

		blocked := blockedUpdateRecord(
			base,
			&compozyupdate.Operation{Holder: &compozyupdate.Holder{PID: 4242}},
			compozyupdate.TargetApp,
		)
		if blocked.Status != compozyupdate.StatusBlocked || blocked.Runtime.Status != compozyupdate.StatusUpToDate ||
			blocked.App == nil || blocked.App.Status != compozyupdate.StatusBlocked ||
			!strings.Contains(blocked.App.Message, "holder pid 4242") {
			t.Fatalf("blockedUpdateRecord(app) = %#v, want app-only block with holder", blocked)
		}
	})

	t.Run("Should derive planning failures and live blocks from the actual app target", func(t *testing.T) {
		t.Parallel()

		base := updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusAvailable},
			App:     &compozyupdate.AppTrackState{Status: compozyupdate.StatusAvailable},
		}
		failed := failedUpdateRecord(
			base,
			&compozyupdate.TargetError{Target: compozyupdate.TargetApp, Err: errors.New("app asset is unavailable")},
			compozyupdate.TargetRuntime,
			compozyupdate.TargetApp,
		)
		if failed.Runtime.Status != compozyupdate.StatusAvailable || failed.App == nil ||
			failed.App.Status != compozyupdate.StatusFailed {
			t.Fatalf("targeted failure = %#v, want app-only failure", failed)
		}

		blocked := blockedUpdateRecord(base, &compozyupdate.Operation{
			ActiveTarget: compozyupdate.TargetApp,
			Holder:       &compozyupdate.Holder{PID: 4242},
		}, compozyupdate.TargetRuntime, compozyupdate.TargetApp)
		if blocked.Runtime.Status != compozyupdate.StatusAvailable || blocked.App == nil ||
			blocked.App.Status != compozyupdate.StatusBlocked {
			t.Fatalf("targeted block = %#v, want app-only block", blocked)
		}
	})

	t.Run("Should emit a terminal app failure when completion times out without an archive", func(t *testing.T) {
		t.Parallel()

		base := updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusUpdated},
			App: &compozyupdate.AppTrackState{
				Status: compozyupdate.StatusAvailable, Running: true,
				CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0",
			},
		}
		record, err := (&cliUpdateRuntime{}).finalizeUpdateRecord(
			t.Context(),
			base,
			compozyupdate.OperationRequest{App: &compozyupdate.AppOperationState{
				ToVersion: "v1.1.0", AttemptID: "attempt-1",
			}},
			nil,
			nil,
			errors.New("desktop app update did not complete before its deadline"),
		)
		assertErrorContains(t, err, "did not complete before its deadline")
		if record.Status != compozyupdate.StatusFailed || record.App == nil ||
			record.App.Status != compozyupdate.StatusFailed || record.Operation != nil {
			t.Fatalf("timeout record = %#v, want terminal app failure", record)
		}
	})

	t.Run("Should wait for a running app and report its archived verified outcome", func(t *testing.T) {
		t.Parallel()

		artifact := []byte("verified app installer")
		digest := sha256.Sum256(artifact)
		store := newCLIUpdateOperationStore(t)
		operation := acquireCLIUpdateOperationWithAppDigest(
			t,
			store,
			[]compozyupdate.Target{compozyupdate.TargetApp},
			"sha256:"+hex.EncodeToString(digest[:]),
		)
		staged, err := store.Transition(
			t.Context(), operation.ID, operation.Holder.ExecutorGeneration, operation.Revision,
			compozyupdate.Transition{
				Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorCLI,
				Target: compozyupdate.TargetApp, Phase: compozyupdate.PhaseStaged, Percent: 100,
			},
		)
		if err != nil {
			t.Fatalf("Transition(staged) error = %v", err)
		}
		waiting, err := store.Transition(
			t.Context(), staged.ID, staged.Holder.ExecutorGeneration, staged.Revision,
			compozyupdate.Transition{
				Kind: compozyupdate.TransitionWaitForApp, Actor: compozyupdate.ActorCLI,
				Target: compozyupdate.TargetApp, Percent: -1,
			},
		)
		if err != nil {
			t.Fatalf("Transition(waiting) error = %v", err)
		}

		appRequest := *waiting.App
		appRequest.Phase = compozyupdate.PhasePending
		request := compozyupdate.OperationRequest{
			RequestedBy: compozyupdate.ActorShell,
			Targets:     []compozyupdate.Target{compozyupdate.TargetApp},
			App:         &appRequest,
			Holder: compozyupdate.Holder{
				PID: os.Getpid(), PIDStartTime: mustProcessStartedAt(t), Surface: compozyupdate.ActorShell,
				ExecutorGeneration: "shell-generation", LeaseExpiresAt: time.Now().UTC().Add(time.Minute),
			},
			Deadline: time.Now().UTC().Add(time.Minute),
		}
		current, transitionErr := store.Acquire(t.Context(), request)
		for _, phase := range []compozyupdate.OperationPhase{
			compozyupdate.PhaseApplying,
			compozyupdate.PhaseInstallerHandoff,
			compozyupdate.PhaseRestarted,
		} {
			if transitionErr != nil {
				break
			}
			current, transitionErr = store.Transition(
				t.Context(), current.ID, current.Holder.ExecutorGeneration, current.Revision,
				compozyupdate.Transition{
					Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorShell,
					Target: compozyupdate.TargetApp, Phase: phase, Percent: 100,
				},
			)
		}
		if transitionErr != nil {
			t.Fatalf("shell simulator error = %v", transitionErr)
		}
		artifactPath := filepath.Join(t.TempDir(), "app.zip")
		if err := os.WriteFile(artifactPath, artifact, 0o600); err != nil {
			t.Fatalf("WriteFile(app artifact) error = %v", err)
		}
		if err := store.VerifyAppArtifact(
			t.Context(), current.ID, current.Holder.ExecutorGeneration, current.Revision, "attempt-1", artifactPath,
		); err != nil {
			t.Fatalf("VerifyAppArtifact() error = %v", err)
		}
		current, transitionErr = store.Read(t.Context())
		if transitionErr == nil {
			_, transitionErr = store.Transition(
				t.Context(), current.ID, current.Holder.ExecutorGeneration, current.Revision,
				compozyupdate.Transition{
					Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorShell,
					Target: compozyupdate.TargetApp, Phase: compozyupdate.PhaseVerified, Percent: 100,
				},
			)
		}
		if transitionErr != nil {
			t.Fatalf("Transition(verified) error = %v", transitionErr)
		}

		deps := newTestDeps(t, &stubClient{})
		deps.pollInterval = time.Millisecond
		deps.now = func() time.Time { return time.Now().UTC() }
		archived, err := waitForAppUpdateCompletion(
			t.Context(), deps, store, operation.ID, time.Now().UTC().Add(time.Second),
		)
		if err != nil {
			t.Fatalf("waitForAppUpdateCompletion() error = %v", err)
		}
		record := applyArchivedAppOutcome(updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusUpdated},
			App: &compozyupdate.AppTrackState{
				Status: compozyupdate.StatusStaged, CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0",
			},
		}, archived)
		if record.Status != compozyupdate.StatusUpdated || record.App == nil ||
			record.App.Status != compozyupdate.StatusUpdated || record.App.CurrentVersion != "v1.1.0" ||
			record.App.Message != "CompozyOS app is restarting on v1.1.0." {
			t.Fatalf("verified app record = %#v, want frozen updated outcome", record)
		}
	})
}

func TestSettingsRestartTimeout(t *testing.T) {
	t.Run("Should enforce the restart timeout floor", func(t *testing.T) {
		t.Parallel()

		timeout := settingsRestartTimeout(commandDeps{startTimeout: 15 * time.Second, stopTimeout: 15 * time.Second})
		if timeout != defaultSettingsRestartTimeout {
			t.Fatalf("settingsRestartTimeout() = %s, want %s", timeout, defaultSettingsRestartTimeout)
		}
	})

	t.Run("Should extend the timeout above the floor", func(t *testing.T) {
		t.Parallel()

		timeout := settingsRestartTimeout(commandDeps{startTimeout: 25 * time.Second, stopTimeout: 25 * time.Second})
		if timeout != 55*time.Second {
			t.Fatalf("settingsRestartTimeout() = %s, want 55s", timeout)
		}
	})

	t.Run("Should report a stopped wait as canceled and not as a timeout", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := waitForSettingsRestart(ctx, commandDeps{pollInterval: time.Hour}, &stubClient{}, "restart", nil)
		if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "timeout") {
			t.Fatalf("waitForSettingsRestart() error = %v, want a canceled wait", err)
		}
	})
}

func assertOrderedSubstrings(t *testing.T, output string, values []string) {
	t.Helper()
	position := 0
	for _, value := range values {
		index := strings.Index(output[position:], value)
		if index < 0 {
			t.Fatalf("output %q does not contain %q after byte %d", output, value, position)
		}
		position += index + len(value)
	}
}

// TestLocalRestartStatusDuringBoot verifies offline journal status and the missing-record remote fallback.
func TestLocalRestartStatusDuringBoot(t *testing.T) {
	t.Parallel()
	t.Run("Should use remote status when the local record is missing", func(t *testing.T) {
		t.Parallel()
		want := SettingsRestartStatusRecord{
			OperationID: "remote-restart",
			Status:      "ready",
			NewPID:      42,
		}
		called := false
		client := localRestartStatusClient{homePaths: mustTestHomePaths(t), remote: &stubClient{
			getSettingsRestartStatusFn: func(_ context.Context, operationID string) (SettingsRestartStatusRecord, error) {
				called = true
				if operationID != want.OperationID {
					t.Fatalf("remote operation ID = %q, want %q", operationID, want.OperationID)
				}
				return want, nil
			},
		}}
		got, err := client.GetSettingsRestartStatus(t.Context(), want.OperationID)
		if err != nil || !called || got != want {
			t.Fatalf("remote restart status = %#v, %v, called = %v", got, err, called)
		}
	})
	for _, phase := range []compozydaemon.RestartStatus{compozydaemon.RestartStatusStarting, compozydaemon.RestartStatusFailed, compozydaemon.RestartStatusReady} {
		t.Run("Should read durable "+string(phase)+" while the API is unavailable", func(t *testing.T) {
			t.Parallel()
			paths := mustTestHomePaths(t)
			if err := os.MkdirAll(paths.RestartsDir, 0o700); err != nil {
				t.Fatal(err)
			}
			record := compozydaemon.RestartOperation{
				OperationID:   "offline-restart",
				Status:        phase,
				OldPID:        1,
				OldStartedAt:  fixedTestNow,
				OldSocketPath: paths.DaemonSocket,
				StartedAt:     fixedTestNow,
				UpdatedAt:     fixedTestNow,
			}
			if phase == compozydaemon.RestartStatusStarting {
				record.Progress = &compozydaemon.RestartProgress{
					Phase: compozydaemon.RestartPhaseMigrating, Stage: "telemetry_relocation",
					Completed: 1024, Total: 2048, UpdatedAt: fixedTestNow,
				}
			}
			if phase == compozydaemon.RestartStatusFailed {
				record.FailureReason = "replacement exited"
				record.CompletedAt = new(fixedTestNow)
			}
			if phase == compozydaemon.RestartStatusReady {
				record.NewPID = 2
				record.CompletedAt = new(fixedTestNow)
			}
			data, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(paths.RestartsDir, record.OperationID+".json"),
				data,
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			client := localRestartStatusClient{homePaths: paths, remote: &stubClient{}}
			got, err := client.GetSettingsRestartStatus(t.Context(), record.OperationID)
			if err != nil || string(got.Status) != string(phase) || got.FailureReason != record.FailureReason ||
				got.NewPID != record.NewPID {
				t.Fatalf("local restart status = %#v, %v", got, err)
			}
			if record.Progress == nil {
				if got.Progress != nil {
					t.Fatalf("local restart progress = %#v, want none", got.Progress)
				}
				return
			}
			want := contract.RestartProgress{
				Phase: contract.RestartProgressMigrating, Stage: "telemetry_relocation",
				Completed: 1024, Total: 2048, UpdatedAt: fixedTestNow,
			}
			if got.Progress == nil || *got.Progress != want {
				t.Fatalf("local restart progress = %#v, want %#v", got.Progress, want)
			}
		})
	}
}

func TestRecoveredUpdateOutcome(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve staged app details from the recovering executor", func(t *testing.T) {
		t.Parallel()
		operation := &compozyupdate.Operation{
			App: &compozyupdate.AppOperationState{
				Phase:     compozyupdate.PhaseStaged,
				ToVersion: "v1.1.0",
				AttemptID: "recovered-attempt",
			},
		}
		base := updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusUpToDate},
			App: &compozyupdate.AppTrackState{
				CurrentVersion: "v1.0.0",
				Status:         compozyupdate.StatusAvailable,
				Message:        "available",
				LastError:      "old error",
			},
		}
		record, err := recoveredUpdateRecord(base, operation)
		if err != nil || record.Status != compozyupdate.StatusStaged || record.App.LatestVersion != "v1.1.0" ||
			record.App.AttemptID != "recovered-attempt" ||
			record.App.LastError != "" ||
			!strings.Contains(record.App.Message, "next launch") {
			t.Fatalf("staged recovery = %#v, %v", record, err)
		}
	})
	for _, tc := range []struct {
		name    string
		runtime *compozyupdate.RuntimeOperationState
		app     *compozyupdate.AppOperationState
	}{
		{name: "Should report a canceled runtime without recommending restart", runtime: &compozyupdate.RuntimeOperationState{Phase: compozyupdate.PhaseDownloading}},
		{name: "Should report a canceled staged app without claiming staged success", app: &compozyupdate.AppOperationState{Phase: compozyupdate.PhaseStaged}},
		{name: "Should preserve a finalized runtime when the pending app is canceled", runtime: &compozyupdate.RuntimeOperationState{Phase: compozyupdate.PhaseFinalized, ToVersion: "v1.1.0", DaemonRestarted: true}, app: &compozyupdate.AppOperationState{Phase: compozyupdate.PhaseStaged}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			record, err := recoveredUpdateRecord(
				updateRecord{App: &compozyupdate.AppTrackState{}},
				&compozyupdate.Operation{Outcome: "canceled", Runtime: tc.runtime, App: tc.app},
			)
			if err != nil || record.Status != compozyupdate.StatusCanceled ||
				strings.Contains(record.Runtime.Message, "compozy daemon stop") {
				t.Fatalf("canceled recovery = %#v, %v", record, err)
			}
			if tc.runtime != nil && tc.runtime.Phase == compozyupdate.PhaseFinalized &&
				(record.Runtime.Status != compozyupdate.StatusUpdated || record.Runtime.CurrentVersion != "v1.1.0") {
				t.Fatalf("lost completed runtime: %#v", record.Runtime)
			}
			if tc.app != nil && record.App.Status != compozyupdate.StatusCanceled {
				t.Fatalf("app status = %s", record.App.Status)
			}
		})
	}

	for _, tc := range []struct {
		name        string
		phase       compozyupdate.OperationPhase
		restarted   bool
		wantStatus  compozyupdate.Status
		wantMessage string
		wantErr     bool
	}{
		{name: "Should report the successful recovering executor", phase: compozyupdate.PhaseFinalized, restarted: true, wantStatus: compozyupdate.StatusUpdated, wantMessage: "no manual daemon restart"},
		{name: "Should report recovery failure and manual restart", phase: compozyupdate.PhaseFailed, wantStatus: compozyupdate.StatusFailed, wantMessage: "compozy daemon stop && compozy daemon start", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			operation := &compozyupdate.Operation{
				Runtime: &compozyupdate.RuntimeOperationState{
					Phase:           tc.phase,
					ToVersion:       "v0.4.5",
					DaemonRestarted: tc.restarted,
				},
				LastError: "replacement failed readiness",
			}
			record, err := recoveredUpdateRecord(updateRecord{}, operation)
			if (err != nil) != tc.wantErr || record.Status != tc.wantStatus ||
				!strings.Contains(record.Runtime.Message, tc.wantMessage) {
				t.Fatalf("recovered outcome = %#v, %v", record, err)
			}
			if tc.wantErr && !strings.Contains(err.Error(), operation.LastError) {
				t.Fatalf("lost recovery cause: %v", err)
			}
		})
	}
}

func TestFencedUpdateCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should follow holderless staged and canceled outcomes after a conflict", func(t *testing.T) {
		t.Parallel()
		store := newCLIUpdateOperationStore(t)
		operation := acquireCLIUpdateOperation(t, store, []compozyupdate.Target{compozyupdate.TargetApp})
		acquired := operation
		for _, transition := range []compozyupdate.Transition{
			{Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorCLI, Target: compozyupdate.TargetApp, Phase: compozyupdate.PhaseStaged, Percent: 100},
			{Kind: compozyupdate.TransitionWaitForApp, Actor: compozyupdate.ActorCLI, Target: compozyupdate.TargetApp, Percent: -1},
		} {
			var err error
			operation, err = store.Transition(t.Context(), operation.ID, "generation-1", operation.Revision, transition)
			if err != nil {
				t.Fatal(err)
			}
		}
		if confirmed, err := updateRecoveryConfirmed(t.Context(), store, acquired); err != nil || !confirmed {
			t.Fatalf("staged recovery = %v, %v", confirmed, err)
		}
		deps := newTestDeps(t, &stubClient{})
		deps.now = time.Now
		deps.pollInterval = time.Millisecond
		reads := 0
		manager := stubUpdateManager{
			operationStore: store,
			appRunningFn:   func() (bool, error) { reads++; return reads == 1, nil },
		}
		cmd := newRootCommand(deps)
		cmd.SetContext(t.Context())
		if err := cmd.PersistentFlags().Set(outputFlagName, "json"); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		cmd.SetOut(&output)
		base := updateRecord{
			Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusUpToDate},
			App:     &compozyupdate.AppTrackState{Running: true, CurrentVersion: "v1.0.0"},
		}
		if err := reportRecoveredUpdate(cmd, deps, manager, operation, base); err != nil {
			t.Fatal(err)
		}
		var record updateRecord
		if err := json.Unmarshal(output.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if reads < 2 || record.Status != compozyupdate.StatusStaged || record.App.Running ||
			record.App.CurrentVersion != "v1.0.0" ||
			record.App.AttemptID != "attempt-1" {
			t.Fatalf("recovery = %#v, reads = %d", record, reads)
		}
		_, err := store.Transition(
			t.Context(),
			operation.ID,
			"",
			operation.Revision,
			compozyupdate.Transition{
				Kind:    compozyupdate.TransitionCancel,
				Actor:   compozyupdate.ActorCLI,
				Target:  compozyupdate.TargetApp,
				Percent: -1,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if confirmed, err := updateRecoveryConfirmed(t.Context(), store, acquired); err != nil || !confirmed {
			t.Fatalf("canceled recovery = %v, %v", confirmed, err)
		}
		output.Reset()
		if err := reportRecoveredUpdate(cmd, deps, manager, acquired, base); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(output.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record.Status != compozyupdate.StatusCanceled || record.App.Status != compozyupdate.StatusCanceled {
			t.Fatalf("canceled outcome = %#v", record)
		}
	})
	t.Run("Should transfer the detached coordinator to its own kernel identity", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" {
			t.Skip("Linux kernel identity")
		}
		store := newCLIUpdateOperationStore(t)
		operation := acquireCLIUpdateOperation(t, store, []compozyupdate.Target{compozyupdate.TargetRuntime})
		holder := *operation.Holder
		previousOwner := exec.CommandContext(t.Context(), "sleep", "30")
		if err := previousOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = previousOwner.Process.Kill(); _ = previousOwner.Wait() })
		holder.PID = previousOwner.Process.Pid
		var err error
		holder.PIDStartTime, err = procutil.StartedAt(holder.PID)
		if err != nil {
			t.Fatal(err)
		}
		holder.ProcessToken, err = procutil.ProcessToken(holder.PID)
		if err != nil {
			t.Fatal(err)
		}
		operation, err = store.Transition(
			t.Context(),
			operation.ID,
			holder.ExecutorGeneration,
			operation.Revision,
			compozyupdate.Transition{
				Kind:    compozyupdate.TransitionRenewLease,
				Actor:   compozyupdate.ActorDaemon,
				Target:  compozyupdate.TargetRuntime,
				Holder:  &holder,
				Percent: -1,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		deps := newTestDeps(t, &stubClient{})
		deps.now = time.Now
		probeErr := errors.New("release probe reached")
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			return stubUpdateManager{
				operationStore: store,
				resolveFn:      func(context.Context, string) (*compozyupdate.Release, error) { return nil, probeErr },
			}, nil
		}
		if err := runDaemonUpdateCoordinator(
			t.Context(),
			deps,
			operation.ID,
			holder.ExecutorGeneration,
		); !errors.Is(err, probeErr) ||
			errors.Is(err, compozyupdate.ErrExecutorFenced) {
			t.Fatalf("detached coordinator = %v", err)
		}
	})

	for _, tc := range []struct {
		name       string
		runErr     error
		superseded bool
	}{
		{name: "Should print the persisted recovery failure instead of executor fenced", runErr: compozyupdate.ErrExecutorFenced},
		{name: "Should preserve an explicit fence joined with a revision conflict", runErr: errors.Join(compozyupdate.ErrExecutorFenced, compozyupdate.ErrOperationConflict)},
		{name: "Should report the replacement executor outcome after a revision conflict", runErr: compozyupdate.ErrOperationConflict, superseded: true},
		{name: "Should retain same executor revision conflicts as failures", runErr: compozyupdate.ErrOperationConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := newCLIUpdateOperationStore(t)
			deps := newTestDeps(t, &stubClient{})
			now := time.Now().UTC()
			deps.now = func() time.Time { return now }
			var acquired *compozyupdate.Operation
			deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
				return stubUpdateManager{
					operationStore: store,
					checkAllFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
						return compozyupdate.MultiState{
							Runtime: compozyupdate.RuntimeTrackState{
								Status:         compozyupdate.StatusAvailable,
								CurrentVersion: "v1.0.0",
								LatestVersion:  "v1.1.0",
							},
						}, nil, nil
					},
					planFn: func(_ context.Context, _ compozyupdate.Actor, targets []compozyupdate.Target, holder compozyupdate.Holder) (compozyupdate.OperationRequest, error) {
						return compozyupdate.OperationRequest{
							RequestedBy: compozyupdate.ActorCLI,
							Targets:     targets,
							Holder:      holder,
							Deadline:    deps.now().Add(time.Hour),
							Runtime: &compozyupdate.RuntimeOperationState{
								FromVersion:   "v1.0.0",
								ToVersion:     "v1.1.0",
								ReleaseTag:    "v1.1.0",
								Asset:         "runtime.tar.gz",
								Digest:        "sha256:runtime",
								InstallMethod: compozyupdate.InstallMethodDirectBinary,
								Phase:         compozyupdate.PhasePending,
							},
						}, nil
					},
					acquireFn: func(ctx context.Context, request compozyupdate.OperationRequest) (*compozyupdate.Operation, error) {
						var err error
						acquired, err = store.Acquire(ctx, request)
						return acquired, err
					},
					resolveFn: func(ctx context.Context, _ string) (*compozyupdate.Release, error) {
						if tc.superseded {
							holder := *acquired.Holder
							stale := holder
							stale.PID = 1 << 30
							stale.ProcessToken = ""
							var err error
							acquired, err = store.Transition(
								ctx,
								acquired.ID,
								holder.ExecutorGeneration,
								acquired.Revision,
								compozyupdate.Transition{
									Kind:    compozyupdate.TransitionRenewLease,
									Actor:   compozyupdate.ActorDaemon,
									Target:  compozyupdate.TargetRuntime,
									Holder:  &stale,
									Percent: -1,
								},
							)
							if err != nil {
								return nil, err
							}
							holder.ExecutorGeneration += "-replacement"
							acquired, err = store.Transition(
								ctx,
								acquired.ID,
								"",
								acquired.Revision,
								compozyupdate.Transition{
									Kind:    compozyupdate.TransitionRecover,
									Actor:   compozyupdate.ActorDaemon,
									Target:  compozyupdate.TargetRuntime,
									Holder:  &holder,
									Percent: -1,
								},
							)
							if err != nil {
								return nil, err
							}
						}
						_, err := store.Transition(
							ctx,
							acquired.ID,
							acquired.Holder.ExecutorGeneration,
							acquired.Revision,
							compozyupdate.Transition{
								Kind:      compozyupdate.TransitionPhase,
								Actor:     compozyupdate.ActorDaemon,
								Target:    compozyupdate.TargetRuntime,
								Phase:     compozyupdate.PhaseFailed,
								Percent:   -1,
								LastError: "recovery readiness failed",
							},
						)
						if err != nil {
							return nil, err
						}
						return nil, tc.runErr
					},
				}, nil
			}
			stdout, _, err := executeRootCommand(t, deps, "update", "-o", "json")
			if !errors.Is(tc.runErr, compozyupdate.ErrExecutorFenced) &&
				errors.Is(tc.runErr, compozyupdate.ErrOperationConflict) && !tc.superseded {
				if !errors.Is(err, compozyupdate.ErrOperationConflict) ||
					strings.Contains(stdout, "recovery readiness failed") {
					t.Fatalf("same executor conflict = %v, output = %s", err, stdout)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "recovery readiness failed") ||
				strings.Contains(err.Error(), "executor fenced") {
				t.Fatalf("error = %v, output = %s", err, stdout)
			}
			var record updateRecord
			if err := json.Unmarshal([]byte(stdout), &record); err != nil {
				t.Fatal(err)
			}
			if record.Status != compozyupdate.StatusFailed ||
				!strings.Contains(record.Runtime.Message, "compozy daemon stop && compozy daemon start") {
				t.Fatalf("recovered output = %#v", record)
			}
		})
	}
}

func scheduledAppDeps(t *testing.T, server *httptest.Server) commandDeps {
	t.Helper()
	deps := newTestDeps(t, testDaemonHTTPClient(t, server))
	deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
		return stubUpdateManager{
			checkAllFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
				return compozyupdate.MultiState{
					App: &compozyupdate.AppTrackState{Status: compozyupdate.StatusAvailable},
				}, nil, nil
			},
		}, nil
	}
	return deps
}

func TestWhenIdleCommandContract(t *testing.T) {
	t.Parallel()
	t.Run("Should reject conflicting idle options before any request (UT-045)", func(t *testing.T) {
		t.Parallel()
		deps := newTestDeps(t, &stubClient{})
		deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
			t.Fatal("unexpected update request")
			return nil, nil
		}
		for _, flag := range []string{"--if-idle", "--drain", "--check", "--cancel"} {
			_, _, err := executeRootCommand(t, deps, "update", "--when-idle", flag)
			if err == nil || !strings.Contains(err.Error(), "--when-idle") {
				t.Fatalf("conflict with %s = %v", flag, err)
			}
		}
	})
	t.Run("Should refuse an old daemon without a mutation (UT-048)", func(t *testing.T) {
		t.Parallel()
		var reads, writes atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == contract.ScheduledRestartsPath {
				reads.Add(1)
			} else {
				writes.Add(1)
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)
		deps := scheduledAppDeps(t, server)
		for _, args := range [][]string{{"daemon", "restart", "--when-idle"}, {"update", "--when-idle"}} {
			_, _, err := executeRootCommand(t, deps, args...)
			if err == nil || !strings.Contains(err.Error(), "when_idle_unsupported") {
				t.Fatalf("old daemon = %v", err)
			}
		}
		if reads.Load() != 2 || writes.Load() != 0 {
			t.Fatalf("reads = %d, mutations = %d", reads.Load(), writes.Load())
		}
	})
}
