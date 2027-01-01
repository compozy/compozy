//go:build integration

package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/store/globaldb"

	"github.com/compozy/compozy/internal/acp"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/firsttask"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/service"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type restartLabSession struct {
	ID, ACPID, State, StopReason string
	Detail, Transition           string
	Failure                      *store.SessionFailure
	Partial, Finished            bool
	Continuations                int
	ShutdownWakes                int
	FollowUps                    int
	MonitorActive                bool
	Badge                        string
	PublicReads                  int
}

type restartLabProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

const (
	serviceBootFailureFixture = "fail-next-service-boot"
	restartAfterDrainTimeout  = "restart with an expired drain"
	stopAfterDrainTimeout     = "explicit stop with an expired drain"
)

// The systemd manager must own the ready replacement recorded in the restart journal.
func TestSystemdServiceRestart(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("COMPOZY_TEST_USER_SERVICE") != "1" {
		t.Skip("requires a disposable Linux user service manager")
	}

	for _, test := range []struct {
		name     string
		crash    bool
		failBoot bool
	}{
		{name: "Should publish the new main PID after an in-service restart"},
		{name: "Should recover an accepted restart after the old daemon crashes", crash: true},
		{name: "Should report a replacement failure before the logger opens", failBoot: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := testHomePaths(t)
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			wrapper := filepath.Join(home.HomeDir, "run-daemon")
			serviceLog := filepath.Join(home.LogsDir, "service-test.log")
			script := fmt.Sprintf(
				"#!/bin/sh\nexport %s=1 COMPOZY_TEST_SERVICE_SOCKET=%q COMPOZY_TEST_SERVICE_CRASH=%t\n"+
					"exec %q -test.run=^TestSystemdServiceDaemonProcess$ -test.timeout=0 >>%q 2>&1\n",
				systemdServiceHelperEnv, home.DaemonSocket, test.crash, binary, serviceLog,
			)
			if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			manager, err := service.New(home, wrapper)
			if err != nil {
				t.Fatal(err)
			}
			before, err := manager.Status(t.Context())
			if err != nil || before.Installed {
				t.Fatalf("disposable service precondition = %+v, %v", before, err)
			}
			t.Cleanup(func() {
				if _, err := manager.Uninstall(context.Background()); err != nil {
					t.Errorf("uninstall test service: %v", err)
				}
				if t.Failed() {
					log, err := os.ReadFile(serviceLog)
					if err != nil {
						t.Logf("read test service log: %v", err)
					} else {
						t.Logf("test service log:\n%s", log)
					}
				}
			})
			if _, err := manager.Install(t.Context()); err != nil {
				t.Fatal(err)
			}

			var old Info
			testutil.Eventually(t, "service daemon ready", time.Minute, func() bool {
				old, err = ReadInfo(home.DaemonInfo)
				return err == nil && old.ReadinessPhase == string(compozycontract.DaemonReadinessReady)
			})
			assertSystemdServiceMainPID(t, old.PID)
			if test.failBoot {
				if err := os.WriteFile(filepath.Join(home.HomeDir, serviceBootFailureFixture), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", home.DaemonSocket)
			}}
			t.Cleanup(transport.CloseIdleConnections)
			client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
			request, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"http://unix/api/settings/actions/restart",
				nil,
			)
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			var action compozycontract.RestartActionResponse
			decodeErr := json.UnmarshalRead(response.Body, &action)
			if err := errors.Join(
				decodeErr,
				response.Body.Close(),
			); err != nil ||
				response.StatusCode != http.StatusAccepted {
				t.Fatalf("restart response = %d, %+v, %v", response.StatusCode, action, err)
			}
			if test.crash {
				oldProcess, err := os.FindProcess(old.PID)
				if err != nil {
					t.Fatal(err)
				}
				if err := errors.Join(oldProcess.Kill(), oldProcess.Release()); err != nil {
					t.Fatalf("stop test daemon abruptly: %v", err)
				}
			}
			var operation RestartOperation
			testutil.Eventually(t, "managed restart complete", time.Minute, func() bool {
				operation, err = ReadRestartOperation(home, action.OperationID)
				return err == nil && operation.terminal()
			})
			if test.failBoot {
				if operation.Status != RestartStatusFailed || operation.OldPID != old.PID ||
					!strings.Contains(operation.FailureReason, "test service config is unavailable") {
					t.Fatalf("restart operation = %+v, want early boot failure", operation)
				}
				return
			}
			if operation.Status != RestartStatusReady || operation.OldPID != old.PID || operation.NewPID == old.PID {
				t.Fatalf("restart operation = %+v, old PID = %d", operation, old.PID)
			}
			status, err := manager.Status(t.Context())
			if err != nil || !status.Running {
				t.Fatalf("replacement service status = %+v, %v", status, err)
			}
			assertSystemdServiceMainPID(t, operation.NewPID)
		})
	}
}

func assertSystemdServiceMainPID(t *testing.T, pid int) {
	t.Helper()
	cmd := exec.CommandContext(
		t.Context(), "systemctl", "--user", "show", "--property=MainPID", "--value", "compozy.service",
	)
	cmd.Env = append(os.Environ(), fmt.Sprintf("XDG_RUNTIME_DIR=/run/user/%d", os.Getuid()))
	output, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != strconv.Itoa(pid) {
		t.Fatalf("systemd main PID = %s, %v, want %d", output, err, pid)
	}
}

func TestSystemdServiceDaemonProcess(t *testing.T) {
	if os.Getenv(systemdServiceHelperEnv) != "1" {
		return
	}
	socket := os.Getenv("COMPOZY_TEST_SERVICE_SOCKET")
	if socket == "" {
		t.Fatal("missing test service socket")
	}
	home, err := compozyconfig.ResolveHomePaths()
	if err != nil {
		t.Fatal(err)
	}
	home.DaemonSocket = socket
	cfg := testConfig(t, home)
	cfg.App.UpdateCheck = false
	cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
	d, err := New(WithHomePaths(home), WithConfig(&cfg), WithLogger(discardLogger()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home.HomeDir, serviceBootFailureFixture)); err == nil {
		d.loadConfig = func() (compozyconfig.Config, error) {
			return compozyconfig.Config{}, errors.New("test service config is unavailable")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	d.preflightReplacement = stubRestartPreflight(restartPreflightPassed)
	if os.Getenv("COMPOZY_TEST_SERVICE_CRASH") == "true" {
		// The test kills the main process after the restart endpoint returns.
		d.signalProcess = func(int, syscall.Signal) error { return nil }
	}
	d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		return nil, errors.New("test service must use its service manager")
	}
	if err := d.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// Invariant: real daemon replacement preserves three in-flight conversations, resumes each once,
// reaps their old processes, and never continues explicit stops. Fresh HTTP/UDS reads retain the
// transcript and never project failed. Owner: composition-root restart suite.
// Idle worker monitors also survive replacement without replay. The worker and parent both report waiting.
func TestDaemonRestartContinuesSessions(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("subprocess signal scenario requires Unix")
	}
	driver := acpmock.RequireDriver(t)
	for _, mode := range []string{"restart", restartAfterDrainTimeout, "crash", "stop", stopAfterDrainTimeout} {
		t.Run("Should recover concurrent sessions after "+mode, func(t *testing.T) {
			t.Parallel()
			explicitStop := mode == "stop" || mode == stopAfterDrainTimeout
			root := t.TempDir()
			restartLabFixture(t, root)
			first, original := startRestartLabDaemon(t, root, driver, mode, "first")
			t.Logf("before interruption: %+v", original)
			if len(original) != 5 {
				t.Fatalf("initial sessions = %#v", original)
			}
			if mode == "crash" {
				if err := first.cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				<-first.done
			} else {
				stopRestartLabDaemon(t, first)
			}
			for _, phase := range []string{"second", "third"} {
				next, restored := startRestartLabDaemon(t, root, driver, "stop", phase)
				t.Logf("%s public HTTP/UDS state: %+v", phase, restored)
				if len(restored) != len(original) {
					t.Fatalf("restored sessions = %#v", restored)
				}
				for i, got := range restored {
					want := original[i]
					if got.ID != want.ID || got.ACPID != want.ACPID || !got.Partial {
						t.Fatalf("lost conversation: original=%#v restored=%#v", want, got)
					}
					if i >= 3 {
						wantLive := phase == "second" && !explicitStop
						if got.Continuations != 0 || got.Finished || (got.State == "active") != wantLive ||
							(i == 4 && got.MonitorActive != wantLive) {
							t.Fatalf("idle monitor lineage lost or replayed: %#v", got)
						}
						if wantLive && got.Badge != string(session.BadgeWaiting) {
							t.Fatalf("session %s badge = %q, want waiting for the recovered monitor", got.ID, got.Badge)
						}
						continue
					}
					if explicitStop {
						if got.Continuations != 0 || got.Finished || got.StopReason != string(store.StopUserCanceled) {
							t.Fatalf("explicit stop resumed: %#v", got)
						}
					} else if got.Continuations != 1 || !got.Finished {
						t.Fatalf("restart did not finish exactly once: %#v", got)
					}
					if i == 0 && !explicitStop && got.ShutdownWakes != 1 {
						t.Fatalf("child shutdown wake was lost or duplicated: %#v", got)
					}
					if i == 1 && mode == restartAfterDrainTimeout && got.FollowUps != 1 {
						t.Fatalf("timed-out session lost or repeated queued work: %#v", got)
					}
					if i == 2 && !explicitStop && (got.FollowUps != 1 || (phase == "second" && !got.MonitorActive)) {
						t.Fatalf("spawned worker lost queued work or its monitor: %#v", got)
					}
				}
				stopRestartLabDaemon(t, next)
				records, err := acpmock.ReadDiagnostics(
					filepath.Join(root, "runtime", "logs", "acpmock", "restart-lab.jsonl"),
				)
				if err != nil {
					t.Fatal(err)
				}
				continued := 0
				for _, record := range records {
					if record.TurnName == "continued" {
						continued++
					}
				}
				wantContinued := 3
				if explicitStop {
					wantContinued = 0
				}
				if continued != wantContinued {
					t.Fatalf("actual ACP continuations after %s = %d, want %d", phase, continued, wantContinued)
				}
			}
		})
	}
}

func TestDaemonRestartReapsOrphanedACPProcesses(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires Unix process attribution")
	}
	for _, tc := range []struct {
		name  string
		scope workspacepkg.ScopeKind
	}{
		{name: "Should reap a verified Workspace-scope orphan", scope: workspacepkg.ScopeWorkspace},
		{name: "Should reap a verified User-scope orphan", scope: workspacepkg.ScopeUser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			driver := acpmock.RequireDriver(t)
			restartLabFixture(t, root)
			first := bootRestartLabDaemon(t, root, driver, nil)
			opts := session.CreateOpts{AgentName: "restart-lab", Scope: tc.scope, Type: session.SessionTypeUser}
			if tc.scope == workspacepkg.ScopeWorkspace {
				opts.Workspace = resolveDaemonWorkspace(t, first.workspaceResolver, filepath.Join(root, "project")).ID
			}
			active, err := first.sessions.Create(t.Context(), &opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := first.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			meta, err := store.ReadSessionMeta(active.MetaPath())
			if err != nil {
				t.Fatal(err)
			}
			if meta.WorkspaceID != opts.Workspace {
				t.Fatalf("recorded workspace = %q, want %q", meta.WorkspaceID, opts.Workspace)
			}
			launcher, owned, foreign, retained := startRestartLabOrphans(t, first.homePaths.HomeDir, &meta)
			if _, err := procutil.InspectProcess(launcher.PID); !errors.Is(err, procutil.ErrProcessIdentityGone) {
				t.Fatalf("fixture launcher has not exited: %v", err)
			}
			meta.State = string(session.StateActive)
			meta.RuntimeStatus = store.SessionRuntimeReady
			meta.StopReason, meta.StopDetail, meta.Failure = nil, "", nil
			meta.Liveness = &store.SessionLivenessMeta{
				SubprocessPID: launcher.PID, SubprocessStartedAt: &launcher.StartedAt,
			}
			pending := meta
			pending.State, pending.StopVerificationFailed = string(session.StateStopping), true
			pending.StopReason = new(store.StopAgentCrashed)
			pending.StopDetail = "process exit verification failed"
			pending.Failure = &store.SessionFailure{Kind: store.FailureProcess, Summary: pending.StopDetail}
			classified, changed := session.ClassifyInactiveMetaForRecovery(
				t.Context(), time.Now(), first.homePaths.HomeDir, &pending,
			)
			if changed || classified.State != pending.State || !classified.StopVerificationFailed ||
				classified.StopDetail != pending.StopDetail || classified.Failure == nil ||
				classified.Failure.Summary != pending.Failure.Summary {
				t.Fatalf("classification settled or altered a pending stop: %+v", classified)
			}
			if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
				t.Fatal(err)
			}

			next := bootRestartLabDaemon(t, root, driver, nil)
			settled, err := store.ReadSessionMeta(active.MetaPath())
			if err != nil {
				t.Fatal(err)
			}
			if settled.State != string(session.StateStopped) || settled.StopVerificationFailed {
				t.Fatalf(
					"recovered state = %s, exit verification failed = %t",
					settled.State,
					settled.StopVerificationFailed,
				)
			}
			observed, err := procutil.InspectProcess(owned.PID)
			if !errors.Is(err, procutil.ErrProcessIdentityGone) && (err != nil || !observed.Zombie) {
				t.Fatalf("owned PID %d remains after boot: %+v, %v", owned.PID, observed, err)
			}
			for _, want := range []procutil.ScannedProcess{foreign, retained} {
				observed, err := procutil.InspectProcess(want.PID)
				if err != nil || observed.Zombie || !observed.StartedAt.Equal(want.StartedAt) {
					t.Fatalf("protected PID %d did not survive: %+v, %v", want.PID, observed, err)
				}
			}

			if tc.scope == workspacepkg.ScopeUser {
				return
			}
			httpClient := &http.Client{Transport: &http.Transport{}}
			t.Cleanup(httpClient.CloseIdleConnections)
			harness := &e2etest.RuntimeHarness{
				HTTPBaseURL: fmt.Sprintf("http://%s:%d", next.config.HTTP.Host, next.config.HTTP.Port),
				HTTPClient:  httpClient,
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			path := "/api/workspaces/" + opts.Workspace + "/sessions/" + meta.ID + "/processes"
			var listed compozycontract.SessionProcessesResponse
			if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &listed); err != nil {
				t.Fatal(err)
			}
			contains := func(pid int) bool {
				return slices.ContainsFunc(listed.Items, func(item compozycontract.SessionProcessPayload) bool {
					return item.PID == pid
				})
			}
			if !listed.Supported || contains(owned.PID) || !contains(retained.PID) {
				t.Fatalf(
					"process inspection: owned PID=%d, retained PID=%d, response=%+v",
					owned.PID,
					retained.PID,
					listed,
				)
			}
		})
	}
}

func startRestartLabOrphans(t *testing.T, home string, meta *store.SessionMeta) (
	launcher, owned, foreign, retained procutil.ScannedProcess,
) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "children")
	env := append(os.Environ(), "COMPOZY_HOME="+home, "COMPOZY_SESSION_ID="+meta.ID,
		"COMPOZY_PROFILE_ID="+meta.ProfileID, "COMPOZY_WORKSPACE_ID="+meta.WorkspaceID)
	cmd := exec.CommandContext(t.Context(), "sh", "-c", `
		sleep 120 &
		owned=$!
		if [ -z "$COMPOZY_WORKSPACE_ID" ]; then
			COMPOZY_WORKSPACE_ID=other-workspace sleep 120 &
		else
			COMPOZY_PROFILE_ID=other-profile sleep 120 &
		fi
		foreign=$!
		printf '%s %s\n' "$owned" "$foreign" > "$1"
		wait`, "launcher", path)
	cmd.Env = env
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill fixture launcher: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Errorf("wait for fixture launcher: %v", err)
			}
		}
	}()
	launcher = restartLabProcessIdentity(t, cmd.Process.Pid)
	var children []string
	testutil.Eventually(t, "launcher child PIDs", 5*time.Second, func() bool {
		data, err := os.ReadFile(path)
		children = strings.Fields(string(data))
		return err == nil && len(children) == 2 && strings.HasSuffix(string(data), "\n")
	})
	owned = restartLabChildIdentity(t, children[0], launcher.PID)
	foreign = restartLabChildIdentity(t, children[1], launcher.PID)
	keep := exec.CommandContext(t.Context(), "sleep", "120")
	keep.Env = env
	procutil.ConfigureCommandProcessGroup(keep)
	if err := keep.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := keep.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill retained fixture: %v", err)
		}
		if err := keep.Wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Errorf("wait for retained fixture: %v", err)
			}
		}
	})
	return launcher, owned, foreign, restartLabProcessIdentity(t, keep.Process.Pid)
}

func restartLabChildIdentity(t *testing.T, value string, pgid int) procutil.ScannedProcess {
	t.Helper()
	pid, err := strconv.Atoi(value)
	if err != nil {
		t.Fatal(err)
	}
	process := restartLabProcessIdentity(t, pid)
	if process.PGID != pgid {
		t.Fatalf("child PGID = %d, want %d", process.PGID, pgid)
	}
	t.Cleanup(func() {
		if err := procutil.SignalScannedGroupMembers(
			context.Background(), []procutil.ScannedProcess{process}, syscall.SIGKILL,
		); err != nil {
			t.Errorf("kill fixture child: %v", err)
		}
	})
	return process
}

func restartLabProcessIdentity(t *testing.T, pid int) procutil.ScannedProcess {
	t.Helper()
	process, err := procutil.InspectProcess(pid)
	if err != nil || process.Zombie {
		t.Fatalf("inspect fixture PID %d: %+v, %v", pid, process, err)
	}
	return process
}

func restartLabFixture(t *testing.T, root string) {
	t.Helper()
	fixture := acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{{
		Name: "restart-lab", Provider: acpmock.ProviderName, Permissions: "approve-all",
		Turns: []acpmock.TurnFixture{
			{Name: "idle", Match: acpmock.TurnMatch{UserText: "idle restart lab work"},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Partial work preserved."}}},
			{Name: "in-flight", Match: acpmock.TurnMatch{UserText: "restart lab work"}, Steps: []acpmock.Step{
				{Kind: acpmock.StepKindAssistant, Text: "Partial work preserved."},
				{Kind: acpmock.StepKindDriverControl, DriverControl: &acpmock.DriverControlStep{
					Action: acpmock.DriverControlBlockUntilCancel}},
			}},
			{
				Name:  "continued",
				Match: acpmock.TurnMatch{UserTextContains: "The daemon restarted"},
				Steps: []acpmock.Step{
					{Kind: acpmock.StepKindAssistant, Text: "Restart work finished."},
				},
			},
			{Name: "child-wake", Match: acpmock.TurnMatch{UserTextContains: "Session wake: child session"},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Child status inspected."}}},
			{Name: "follow-up", Match: acpmock.TurnMatch{UserText: "queued follow-up"},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Queued work finished."}}},
		},
	}}}
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "fixture.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func startRestartLabDaemon(t *testing.T, root, driver, mode, phase string) (*restartLabProcess, []restartLabSession) {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(root, phase+".json")
	logFile, err := os.Create(filepath.Join(root, phase+".log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logFile.Close() })
	cmd := exec.Command(binary, "-test.run=^TestRestartSessionDaemonProcess$", "-test.timeout=90s")
	cmd.Env = append(os.Environ(), "COMPOZY_RESTART_LAB="+root, "COMPOZY_RESTART_MODE="+mode,
		"COMPOZY_RESTART_PHASE="+phase, "COMPOZY_TEST_ACPMOCK_DRIVER_BIN="+driver,
		"HOME="+root, "COMPOZY_HOME="+filepath.Join(root, "runtime"), "CODEX_HOME="+filepath.Join(root, ".codex"))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	process := &restartLabProcess{cmd: cmd, done: make(chan struct{})}
	go func() {
		process.err = cmd.Wait()
		close(process.done)
	}()
	t.Cleanup(func() {
		select {
		case <-process.done:
			return
		default:
		}
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-process.done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-process.done
		}
	})
	if helper := os.Getenv("COMPOZY_QA_PROCESS_HELPER"); helper != "" {
		pidFile := filepath.Join(
			os.Getenv("QA_OUTPUT_PATH"),
			"qa",
			"pids",
			fmt.Sprintf("daemon-%d.pid", cmd.Process.Pid),
		)
		output, err := exec.Command("python3", helper, "--pid", strconv.Itoa(cmd.Process.Pid), "--file", pidFile).
			CombinedOutput()
		if err != nil {
			t.Fatalf("register daemon: %v: %s", err, output)
		}
	}
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(ready)
		var report []restartLabSession
		if err == nil && json.Unmarshal(data, &report) == nil {
			return process, report
		}
		select {
		case <-ticker.C:
		case <-process.done:
			log, _ := os.ReadFile(logFile.Name())
			t.Fatalf("daemon exited before readiness (%s): %v: %s", phase, process.err, log)
		case <-deadline.C:
			log, _ := os.ReadFile(logFile.Name())
			t.Fatalf("daemon did not become ready (%s): %s", phase, log)
		}
	}
}

func stopRestartLabDaemon(t *testing.T, process *restartLabProcess) {
	t.Helper()
	if err := process.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	<-process.done
	if process.err != nil {
		t.Fatalf("daemon stop: %v", process.err)
	}
}

func bootRestartLabDaemon(t *testing.T, root, driver string, gate *restartLabTerminalGate) *Daemon {
	t.Helper()
	home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(root, "runtime"))
	if err != nil {
		t.Fatal(err)
	}
	home.DaemonSocket = shortSocketPath(t)
	registration, err := acpmock.Register(home, acpmock.RegisterOptions{
		FixturePath: filepath.Join(root, "fixture.json"), FixtureAgent: "restart-lab",
		DriverPath: driver,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := e2etest.SeedConfig(t, home, e2etest.ConfigSeedOptions{
		SocketPath: home.DaemonSocket, DefaultAgent: "restart-lab", DefaultProvider: acpmock.ProviderName,
		Providers: map[string]compozyconfig.ProviderConfig{
			acpmock.ProviderName: acpmock.ProviderConfig(registration.DriverPath),
		},
		PermissionMode: compozyconfig.PermissionModeApproveAll,
		Mutate: func(cfg *compozyconfig.Config) {
			cfg.UserScope.WorkDir = root
			cfg.Daemon.ShutdownGrace = time.Millisecond
			cfg.Session.Stop.CooperativeGrace = 100 * time.Millisecond
			cfg.Automation.Enabled = false
			cfg.Roles.AutoTitle.Enabled = false
			cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
			cfg.ProviderUsage.Enabled = false
			for name, provider := range compozyconfig.BuiltinProviders() {
				provider.Models.Discovery.Enabled = new(false)
				cfg.Providers[name] = provider
			}
		},
	})
	d, err := New(WithHomePaths(home), WithConfig(&cfg), WithLogger(discardLogger()))
	if err != nil {
		t.Fatal(err)
	}
	if gate != nil {
		factory := d.newSessionManager
		d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
			gate.EventHooks = deps.Hooks.Events
			deps.Hooks.Events = gate
			return factory(ctx, deps)
		}
	}
	if err := d.boot(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if gate != nil {
			// The subprocess exits with the blocked write and its open recorder.
			return
		}
		if err := d.Shutdown(context.Background()); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return d
}

// TestRestartSessionDaemonProcess runs the production composition root in a disposable process.
// Only the relaunch process launcher is replaced: the parent owns and verifies the replacement.
func TestRestartSessionDaemonProcess(t *testing.T) {
	root := os.Getenv("COMPOZY_RESTART_LAB")
	if root == "" {
		return
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	mode, phase := os.Getenv("COMPOZY_RESTART_MODE"), os.Getenv("COMPOZY_RESTART_PHASE")
	var gate *restartLabTerminalGate
	if (mode == restartAfterDrainTimeout || mode == stopAfterDrainTimeout) && phase == "first" {
		gate = &restartLabTerminalGate{entered: make(chan struct{})}
	}
	d := bootRestartLabDaemon(t, root, os.Getenv("COMPOZY_TEST_ACPMOCK_DRIVER_BIN"), gate)
	var err error
	if phase == "first" {
		workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(root, "project"))
		var ids []string
		for i := range 5 {
			var active *session.Session
			if i == 2 || i == 4 {
				parentIndex := 0
				if i == 4 {
					parentIndex = 3
				}
				active, err = d.sessions.(nativeSessionSpawner).Spawn(t.Context(), &session.SpawnOpts{
					ParentSessionID: ids[parentIndex], AgentName: "restart-lab", TTL: time.Hour,
					AutoStopOnParent: true, NotifyCreator: i == 2,
				})
			} else {
				active, err = d.sessions.Create(t.Context(), new(session.CreateOpts{
					AgentName: "restart-lab", Workspace: workspace.ID, Type: session.SessionTypeUser,
					DesiredSessionID: fmt.Sprintf("sess-restart-lab-%d", i),
				}))
			}
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, active.ID)
			message := "restart lab work"
			if i >= 3 {
				message = "idle restart lab work"
			}
			stream, err := d.sessions.Prompt(t.Context(), active.ID, message)
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				for range stream {
				}
			}()
			if i == 2 || i == 4 {
				if _, err := d.sessionMonitors.Create(t.Context(), monitorpkg.Spec{
					SessionID: active.ID, ProfileID: active.ProfileID, WorkspaceID: workspace.ID,
					Kind: monitorpkg.KindTimer, Delay: time.Hour, Description: "Inspect worker progress",
				}); err != nil {
					t.Fatal(err)
				}
			}
			if i == 2 || (i == 1 && gate != nil) {
				if _, err := d.sessions.SendPrompt(t.Context(), active.ID, session.SendPromptOpts{
					Message: "queued follow-up", Mode: session.BusyInputModeQueue,
					MessageID: "worker-follow-up", IdempotencyKey: "worker-follow-up",
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		data, err := json.Marshal(ids)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "session-ids.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	report := awaitRestartLabReport(t, d, phase)
	verifyRestartLabPublicState(t, d, report)
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, phase+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	<-signals
	switch mode {
	case restartAfterDrainTimeout, stopAfterDrainTimeout:
		stopRestartLabWithPendingWrite(t, d, gate, mode == restartAfterDrainTimeout)
	case "restart":
		d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
			return restartProcessStub{pid: os.Getpid()}, nil
		}
		d.signalProcess = func(int, syscall.Signal) error { return nil }
		d.preflightReplacement = stubRestartPreflight(restartPreflightUnavailable)
		if _, err := d.RequestRestart(t.Context()); err != nil {
			t.Fatal(err)
		}
	case "stop":
		manager := d.sessions.(*session.Manager)
		for _, item := range report {
			if active, found := manager.Get(item.ID); found && active.Info().State == session.StateActive {
				if err := manager.Stop(t.Context(), item.ID); err != nil {
					t.Fatalf("explicit stop of %s: %v", item.ID, err)
				}
			}
		}
	}
}

// Keep one interrupted turn inside its terminal write until the daemon process exits.
type restartLabTerminalGate struct {
	session.EventHooks
	entered chan struct{}
}

func (g *restartLabTerminalGate) DispatchEventPreRecord(
	ctx context.Context,
	payload hookspkg.EventPreRecordPayload,
) (hookspkg.EventPreRecordPayload, error) {
	if payload.SessionID == "sess-restart-lab-1" && payload.RecordType == acp.EventTypeDone {
		close(g.entered)
		select {}
	}
	return g.EventHooks.DispatchEventPreRecord(ctx, payload)
}

func stopRestartLabWithPendingWrite(t *testing.T, d *Daemon, gate *restartLabTerminalGate, restart bool) {
	t.Helper()
	d.mu.Lock()
	d.restartRequested = restart
	d.mu.Unlock()
	ctx := t.Context()
	run, started, targets, _, err := d.beginShutdownOperation(ctx, true)
	if err != nil || !started {
		t.Fatalf("begin restart shutdown: started=%t err=%v", started, err)
	}
	d.runShutdownOperation(ctx, shutdownReservedBudget+4*time.Second, run, targets)
	if !errors.Is(run.result, context.DeadlineExceeded) || !run.sessionShutdownIncomplete {
		t.Fatalf("restart shutdown with a blocked turn: %v", run.result)
	}
	select {
	case <-gate.entered:
	default:
		t.Fatal("the interrupted turn did not reach the blocked write")
	}
	registry, ok := targets.registry.(walCheckpointSource)
	if !ok {
		t.Fatal("test daemon did not use SQLite")
	}
	if err := registry.DB().PingContext(ctx); err != nil {
		t.Fatalf("storage closed before the prompt writer finished: %v", err)
	}
}

func awaitRestartLabReport(t *testing.T, d *Daemon, phase string) []restartLabSession {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("COMPOZY_RESTART_LAB"), "session-ids.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if phase != "first" {
		// Child completion can admit another parent wake between otherwise idle status reads.
		if err := d.sessions.(*session.Manager).WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		var report []restartLabSession
		ready := true
		for index, id := range ids {
			info, err := d.sessions.Status(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := d.sessions.Events(t.Context(), id, store.EventQuery{})
			if err != nil {
				t.Fatal(err)
			}
			item := restartLabSession{
				ID:         id,
				ACPID:      info.ACPSessionID,
				State:      string(info.State),
				StopReason: string(info.StopReason),
				Detail:     info.StopDetail, Transition: string(info.RuntimeTransition), Failure: info.Failure,
			}
			for _, watch := range d.sessionMonitors.List(id) {
				item.MonitorActive = item.MonitorActive || watch.Status == monitorpkg.StatusActive
			}
			for _, row := range rows {
				if row.Type == events.SessionRestartResumed {
					item.Continuations++
				}
				event, err := transcript.UnmarshalAgentEvent(row.Content)
				if err != nil {
					t.Fatal(err)
				}
				if event.Type == acp.EventTypeAgentMessage {
					item.Partial = item.Partial || strings.Contains(event.Text, "Partial work preserved.")
					item.Finished = item.Finished || strings.Contains(event.Text, "Restart work finished.")
					if event.Text == "Queued work finished." {
						item.FollowUps++
					}
				}
				if event.Type == acp.EventTypeSyntheticReentry && event.Synthetic != nil &&
					event.Synthetic.Reason == string(session.SpawnWakeReasonStopped) &&
					strings.Contains(event.Synthetic.Summary, "Daemon shutdown") {
					item.ShutdownWakes++
				}
			}
			prompting := d.sessions.(sessionPromptStateReader).IsPrompting(id)
			if !item.Partial || (index >= 3 && prompting) ||
				(index < 3 && phase != "first" && info.State == session.StateActive && (!item.Finished || prompting)) {
				ready = false
			}
			report = append(report, item)
		}
		if ready {
			return report
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("restart work did not settle: %#v", report)
		}
	}
}

// verifyRestartLabPublicState checks the projections consumed by the Web and CLI after each boot.
func verifyRestartLabPublicState(t *testing.T, d *Daemon, report []restartLabSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	httpClient := &http.Client{Transport: &http.Transport{}}
	udsClient := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", d.homePaths.DaemonSocket)
		},
	}}
	defer httpClient.CloseIdleConnections()
	defer udsClient.CloseIdleConnections()
	harness := &e2etest.RuntimeHarness{
		HTTPBaseURL: fmt.Sprintf("http://%s:%d", d.config.HTTP.Host, d.config.HTTP.Port),
		HTTPClient:  httpClient, UDSBaseURL: "http://unix", UDSClient: udsClient,
	}
	for i := range report {
		item := &report[i]
		info, err := d.sessions.Status(ctx, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/workspaces/" + info.WorkspaceID + "/sessions/" + item.ID
		for _, read := range []func(context.Context, string, string, any, any) error{
			harness.HTTPJSON, harness.UDSJSON,
		} {
			var detail compozycontract.SessionResponse
			if err := read(ctx, http.MethodGet, path, nil, &detail); err != nil {
				t.Fatal(err)
			}
			got := detail.Session
			if got.ID != item.ID || string(got.State) != item.State ||
				string(got.StopReason) != item.StopReason || got.Badge == session.BadgeFailed {
				t.Fatalf("public state differs: got=%+v internal=%+v", got, item)
			}
			if got.StopReason == store.StopUserCanceled {
				if got.Failure == nil || got.Failure.Kind != store.FailureCanceled {
					t.Fatalf("explicit stop lost cancellation diagnostic: %+v", got.Failure)
				}
			} else if got.Failure != nil {
				t.Fatalf("restart projected a failure: %+v", got.Failure)
			}
			if item.Badge != "" && item.Badge != string(got.Badge) {
				t.Fatalf(
					"public transports disagree for session %s: got=%s previous=%s",
					item.ID,
					got.Badge,
					item.Badge,
				)
			}
			item.Badge = string(got.Badge)
			var history compozycontract.SessionEventsResponse
			if err := read(ctx, http.MethodGet, path+"/events", nil, &history); err != nil {
				t.Fatal(err)
			}
			partial, finished, continuations := false, false, 0
			for _, row := range history.Events {
				if row.Type == events.SessionRestartResumed {
					continuations++
				}
				partial = partial || strings.Contains(string(row.Content), "Partial work preserved.")
				finished = finished || strings.Contains(string(row.Content), "Restart work finished.")
			}
			if partial != item.Partial || finished != item.Finished || continuations != item.Continuations {
				t.Fatalf("public history differs: partial=%t finished=%t continuations=%d expected=%+v",
					partial, finished, continuations, item)
			}
			item.PublicReads++
		}
	}
}

// TestBootMarksRestartOperationReadyAfterFreshDaemonInfo verifies real boot completes before readiness and reconciles abandoned restarts.
func TestBootMarksRestartOperationReadyAfterFreshDaemonInfo(t *testing.T) {
	t.Parallel()

	t.Run("Should persist the replacement process identity before marking restart ready", func(t *testing.T) {
		t.Parallel()

		homeDir := t.TempDir()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		homePaths.DaemonSocket = shortSocketPath(t)
		cfg := testConfig(t, homePaths)

		store := newRestartStore(homePaths, sequentialTime([]time.Time{
			time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
			time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
			time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
			time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
		}))
		operation, err := store.Create(RestartOperation{
			OperationID:        "restart-ready-integration",
			Status:             RestartStatusPending,
			OldPID:             5151,
			OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
			OldSocketPath:      homePaths.DaemonSocket,
			ActiveSessionCount: 1,
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		for _, status := range []RestartStatus{
			RestartStatusStopping,
			RestartStatusWaitingRelease,
			RestartStatusStarting,
		} {
			operation, err = store.Transition(operation.OperationID, restartTransition{status: status})
			if err != nil {
				t.Fatalf("Transition(%s) error = %v", status, err)
			}
		}

		abandoned := operation
		abandoned.OperationID = "restart-abandoned-observer"
		if _, err := store.Create(abandoned); err != nil {
			t.Fatalf("create abandoned observation: %v", err)
		}
		// Unreadable historical metadata must not prevent recovery of valid observations or boot.
		if err := os.WriteFile(
			filepath.Join(homePaths.RestartsDir, "corrupt-history.json"),
			[]byte("{"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		d, err := New(
			WithHomePaths(homePaths),
			WithConfig(&cfg),
			WithLogger(discardLogger()),
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		d.pid = func() int { return 9393 }
		replacementStartedAt := time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC)
		d.processStartedAt = func(int) (time.Time, error) {
			return replacementStartedAt, nil
		}
		d.getenv = func(key string) string {
			if key == RestartOperationEnvKey {
				return operation.OperationID
			}
			if key == "HOME" {
				return homePaths.HomeDir
			}
			return os.Getenv(key)
		}

		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: homePaths, OperationID: operation.OperationID,
			PollInterval: time.Millisecond, ReadyTimeout: time.Millisecond, ExitDrainWait: time.Millisecond})
		childExit := make(chan struct{})
		observed := make(chan error, 1)
		go func() {
			observed <- helper.waitForReady(t.Context(), store, operation.OperationID, restartProcessStub{
				pid: 9393, wait: func() error { <-childExit; return nil },
			})
		}()
		t.Cleanup(func() { close(childExit) })
		timer := time.NewTimer(15 * time.Millisecond)
		defer timer.Stop()
		select {
		case err := <-observed:
			t.Fatalf("restart stopped observing a live boot: %v", err)
		case <-timer.C:
		}
		pending, err := store.Get(operation.OperationID)
		if err != nil || pending.Status != RestartStatusStarting {
			t.Fatalf("pre-boot status = %#v, %v", pending, err)
		}
		if err := d.boot(testutil.Context(t)); err != nil {
			t.Fatalf("boot() error = %v", err)
		}
		t.Cleanup(func() {
			if err := d.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})

		completion := time.NewTimer(10 * time.Second)
		defer completion.Stop()
		select {
		case err := <-observed:
			if err != nil {
				t.Fatalf("observe completed boot: %v", err)
			}
		case <-completion.C:
			t.Fatal("restart observer did not complete")
		}
		reconciled, err := store.Get(abandoned.OperationID)
		if err != nil || reconciled.Status != RestartStatusFailed || reconciled.CompletedAt == nil {
			t.Fatalf("superseded restart = %#v, %v", reconciled, err)
		}

		persisted, err := store.Get(operation.OperationID)
		if err != nil {
			t.Fatalf("store.Get() error = %v", err)
		}
		if got, want := persisted.Status, RestartStatusReady; got != want {
			t.Fatalf("persisted.Status = %q, want %q", got, want)
		}
		if got, want := persisted.NewPID, 9393; got != want {
			t.Fatalf("persisted.NewPID = %d, want %d", got, want)
		}
		info, err := ReadInfo(homePaths.DaemonInfo)
		if err != nil {
			t.Fatalf("ReadInfo(daemon.json) error = %v", err)
		}
		if !info.StartedAt.Equal(replacementStartedAt) {
			t.Fatalf("replacement started_at = %v, want %v", info.StartedAt, replacementStartedAt)
		}
	})
}

type interruptedMemoryJournal struct {
	agentmemory.Ledger
	beforeWrite bool
}

func (l interruptedMemoryJournal) StageMemoryChange(key agentmemory.Key, r *agentmemory.Record) error {
	if err := l.Ledger.StageMemoryChange(key, r); err != nil {
		return err
	}
	if l.beforeWrite {
		return agentmemory.ErrConflict
	}
	return nil
}

func (l interruptedMemoryJournal) ApplyMemoryChange(agentmemory.Key, *agentmemory.Record) error {
	return agentmemory.ErrConflict
}

func TestDaemonRestartResumesOperatorTurnExtraction(t *testing.T) {
	// IT-029: the import receipt commits the agent. Only its new notes belong to the undo.
	for _, beforeWrite := range []bool{true, false} {
		t.Run(
			fmt.Sprintf("Should finish an import once after a stop with beforeWrite=%t", beforeWrite),
			func(t *testing.T) {
				t.Parallel()
				home := t.TempDir()
				repo := openDaemonTestGlobalDB(t).Instances()
				key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "imported"}
				now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
				mem := agentmemory.NewStore(home)
				mem.BindLedger(repo)
				before, err := mem.AddRule(key, "Preserve this rule")
				if err != nil {
					t.Fatal(err)
				}
				agentDir := filepath.Join(home, "agents", key.Agent)
				if err := os.MkdirAll(agentDir, 0o700); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(agentDir, "import.json")
				receipt, err := json.Marshal(
					map[string]any{"profile": key.ProfileID, "generation": "batch-one", "date": now},
				)
				if err != nil {
					t.Fatal(err)
				}
				mem.BindLedger(interruptedMemoryJournal{Ledger: repo, beforeWrite: beforeWrite})
				after := before.Content + "- 2026-12-29 · general · First\n- 2026-12-30 · general · Second\n"
				if err := mem.PublishImport(key, before.Content, after, "batch-one", func() error {
					return os.WriteFile(marker, receipt, 0o600)
				}); err != nil {
					t.Fatal(err)
				}
				restarted := agentmemory.NewStore(home)
				restarted.BindLedger(repo)
				versions, err := restarted.History(key)
				if err != nil || len(versions) != 3 {
					t.Fatalf("revisions: %v, %v", versions, err)
				}
				doc, err := restarted.Read(key)
				if err != nil || doc.Content != after || versions[2].Digest != doc.Digest || len(doc.Entries) != 2 {
					t.Fatalf("import: %+v, %v", doc, err)
				}
				for _, entry := range doc.Entries {
					if entry.Learned || len(entry.Sources) != 1 || entry.Sources[0].ImportID != "batch-one" {
						t.Fatalf("source: %+v", entry)
					}
				}
				changes, err := restarted.Changes(key)
				if err != nil || len(changes) != 2 || len(changes[0].After) != 2 || !changes[0].CanUndo {
					t.Fatalf("changes: %v, %v", changes, err)
				}
				if _, err := restarted.Add(key, now, "Global", "Later", ""); err != nil {
					t.Fatal(err)
				}
				got, err := restarted.Undo(key, changes[0].ID)
				if err != nil || got.Content != before.Content+"- 2026-12-30 · Global · Later\n" {
					t.Fatalf("undo: %+v, %v", got, err)
				}
				if extra, err := repo.ExtraMemorySources(key); err != nil || len(extra) != 0 {
					t.Fatalf("extra sources: %v, %v", extra, err)
				}
				if raw, err := os.ReadFile(marker); err != nil || !bytes.Equal(receipt, raw) {
					t.Fatal("undo changed the import receipt")
				}
			},
		)
	}
	t.Run("Should start with a damaged memory and recover other agents", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := t.TempDir()
		repo := openDaemonTestGlobalDB(t).Instances()
		memory := agentmemory.NewStore(home)
		memory.BindLedger(interruptedMemoryJournal{Ledger: repo})
		bad := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "broken"}
		good := bad
		good.Agent = "working"
		for _, key := range []agentmemory.Key{bad, good} {
			if _, err := memory.Add(
				key,
				time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC),
				"Global",
				"private note",
				"",
			); !errors.Is(
				err,
				agentmemory.ErrConflict,
			) {
				t.Fatalf("stop: %v", err)
			}
		}
		path := filepath.Join(home, "agent-memory", bad.ProfileID, bad.Origin, bad.Agent, "MEMORY.md")
		if err := os.Rename(path, path+".bak"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		var warnings bytes.Buffer
		state := &bootState{
			agentMemory: agentmemory.NewStore(home),
			logger:      slog.New(slog.NewTextHandler(&warnings, nil)),
		}
		bootMemoryJournal(ctx, state, repo)
		if !strings.Contains(warnings.String(), bad.Agent) || strings.Contains(warnings.String(), "private note") {
			t.Fatalf("recovery warning: %s", warnings.String())
		}
		if _, err := state.agentMemory.Read(bad); err == nil {
			t.Fatal("damaged file became readable")
		}
		if pending, err := repo.PendingMemoryKeys(ctx); err != nil || len(pending) != 1 || pending[0] != bad {
			t.Fatalf("pending keys: %v, %v", pending, err)
		}
		if history, err := state.agentMemory.Changes(good); err != nil || len(history) != 1 {
			t.Fatalf("other agent: %v, %v", history, err)
		}
	})
	// IT-029: reconcile a staged record against the files before an agent can read memory.
	for _, stop := range []string{"staged", "archive", "published", "editor"} {
		t.Run("Should reconcile a memory change after a stop at "+stop, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			home := t.TempDir()
			repo := openDaemonTestGlobalDB(t).Instances()
			key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "workspace-one", Agent: "coder"}
			now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
			memory := agentmemory.NewStore(home)
			memory.BindLedger(repo)
			for i := range 10 {
				text := fmt.Sprintf("Fact %d", min(i, 8))
				proposal := agentmemory.Learning{Action: "add", TurnID: strconv.Itoa(i), Text: text, Quote: text}
				if err := memory.Learn(key, now.AddDate(0, 0, i), "main", text, proposal, true); err != nil {
					t.Fatal(err)
				}
			}
			before, err := memory.Read(key)
			if err != nil {
				t.Fatal(err)
			}
			memory.BindLedger(interruptedMemoryJournal{Ledger: repo, beforeWrite: stop == "staged"})
			if err := memory.Tidy(ctx, key, now, nil); !errors.Is(err, agentmemory.ErrConflict) {
				t.Fatalf("stop = %v", err)
			}
			want := before.Content
			if stop == "editor" {
				want += "Personal edit\n"
			}
			if stop == "archive" || stop == "editor" {
				path := filepath.Join(home, "agent-memory", key.ProfileID, key.Origin, key.Agent, "MEMORY.md")
				if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			restarted := agentmemory.NewStore(home)
			restarted.BindLedger(repo)
			if err := restarted.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			pending, err := repo.PendingMemoryKeys(ctx)
			if err != nil || len(pending) != 0 {
				t.Fatalf("pending = %v, %v", pending, err)
			}
			doc, err := restarted.Read(key)
			if err != nil {
				t.Fatal(err)
			}
			archived, err := restarted.Archive(key)
			if err != nil {
				t.Fatal(err)
			}
			changes, err := restarted.Changes(key)
			if err != nil {
				t.Fatal(err)
			}
			if stop == "published" {
				if len(doc.Entries) != 9 || len(doc.Entries[8].Sources) != 2 || len(archived.Entries) != 1 ||
					len(changes) != 11 ||
					!changes[0].CanUndo {
					t.Fatalf("incomplete change: %+v", changes)
				}
				restored, err := restarted.Undo(key, changes[0].ID)
				if err != nil || restored.Content != before.Content || len(restored.Entries[8].Sources) != 1 {
					t.Fatalf("undo: %+v, %v", restored, err)
				}
				if _, err := restarted.Undo(key, changes[0].ID); !errors.Is(err, agentmemory.ErrAlreadyBack) {
					t.Fatalf("second undo = %v", err)
				}
			} else if doc.Content != want || archived.Content != "" || len(changes) != 10 {
				t.Fatalf("partial change: %+v, %+v", doc, archived)
			}
			other := key
			other.Origin = "workspace-two"
			if got, err := restarted.Changes(other); err != nil || len(got) != 0 {
				t.Fatalf("other scope: %v, %v", got, err)
			}
		})
	}
	t.Run("Should discard a stale memory plan after a concurrent edit", func(t *testing.T) {
		t.Parallel()
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		s := agentmemory.NewStore(t.TempDir())
		s.BindLedger(openDaemonTestGlobalDB(t).Instances())
		now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		for i := range 10 {
			if _, err := s.Add(key, now, "Global", fmt.Sprintf("Note %d", min(i, 8)), ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Tidy(
			t.Context(),
			key,
			now,
			func(context.Context, agentmemory.Key, []agentmemory.Candidate) ([]agentmemory.Pair, error) {
				_, err := s.Add(key, now, "Global", "Concurrent edit", "")
				return nil, err
			},
		); err != nil {
			t.Fatal(err)
		}
		doc, err := s.Read(key)
		if err != nil || len(doc.Entries) != 11 || !strings.Contains(doc.Content, "Concurrent edit") {
			t.Fatalf("lost update: %+v, %v", doc, err)
		}
	})
	t.Run("Should keep extraction pending until a compatible provider is selected", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		owner := registerExtractionOwner(t, db, key, "main")
		now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		turn := operatorTurn{SessionID: "main", TurnID: "turn", At: now.Add(-48 * time.Hour)}
		if err := persistExtraction(ctx, db.Instances(), owner, turn, false, true); err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.DefaultWithHome(testHomePaths(t))
		def := compozyconfig.AgentDef{Name: key.Agent, Provider: "agy", Prompt: "test"}
		role := compozyconfig.RoleConfig{Enabled: true}
		launches := 0
		w := &memoryUpkeep{
			repo: db.Instances(),
			read: func(context.Context, string, string, time.Time) (operatorTurn, bool, error) {
				return turn, true, nil
			},
			followUp: func(ctx context.Context, _ string, _ operatorTurn) error {
				_, err := selectBackgroundModel(ctx, &bootState{}, &cfg, role, &def,
					compozyconfig.ResolvedAgent{}, key.ProfileID, "")
				if err != nil {
					return errors.Join(errExtractionProvider, err)
				}
				launches++
				return nil
			},
		}
		for range 2 {
			delay := w.runDue(ctx, now)
			batches, err := db.Instances().PendingExtractions(ctx, memoryBatchSize)
			if err != nil || len(batches) != 1 || batches[0].Attempts != 0 || delay <= 0 || launches != 0 {
				t.Fatalf("pending=%+v delay=%v launches=%d err=%v", batches, delay, launches, err)
			}
			now = now.Add(delay)
		}
		role.Provider = "codex"
		w.runDue(ctx, now)
		if _, id, err := db.Instances().ExtractionCursor(ctx, owner.id, globaldb.ExtractFollowUp); err != nil ||
			id != turn.TurnID || launches != 1 {
			t.Fatalf("cursor=%q launches=%d err=%v", id, launches, err)
		}
	})
	t.Run("Should not repeat a model call when protected lines fill memory", func(t *testing.T) {
		batch := globaldb.ExtractionBatch{}
		if at := extractionRetryAt(&batch, time.Now(), agentmemory.ErrBudgetExceeded); !at.IsZero() {
			t.Fatalf("retry at %v", at)
		}
	})
	t.Run("Should skip a synthetic turn without waiting for agent text", func(t *testing.T) {
		read := func(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
			if !slices.Contains(q.Types, acp.EventTypeSyntheticReentry) {
				return nil, nil
			}
			return []store.SessionEvent{{Type: acp.EventTypeSyntheticReentry}}, nil
		}
		if _, ok, err := readOperatorTurn(t.Context(), read, "session", "scheduled", time.Now()); ok || err != nil {
			t.Fatalf("synthetic turn admitted=%v, error=%v", ok, err)
		}
	})
	t.Run("Should preserve operator evidence across a full page of streamed text", func(t *testing.T) {
		event := func(kind, text string, seq int64) store.SessionEvent {
			t.Helper()
			payload, err := transcript.MarshalAgentEvent(acp.AgentEvent{Type: kind, Text: text})
			if err != nil {
				t.Fatal(err)
			}
			return store.SessionEvent{Type: kind, Content: payload, Sequence: seq}
		}
		rows := []store.SessionEvent{event(acp.EventTypeUserMessage, "I will call Ana", 1)}
		for seq := int64(2); seq <= 501; seq++ {
			rows = append(rows, event(acp.EventTypeAgentMessage, "a ", seq))
		}
		read := func(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
			return rows[q.AfterSequence:min(len(rows), int(q.AfterSequence)+q.Limit)], nil
		}
		got, ok, err := readOperatorTurn(t.Context(), read, "session", "long", time.Now())
		if err != nil || !ok || got.Operator != "I will call Ana" || got.Reply != strings.Repeat("a ", 500) {
			t.Fatalf("long turn admitted=%v, reply length=%d, error=%v", ok, len(got.Reply), err)
		}
	})
	t.Run("Should preserve message boundaries without splitting streamed chunks", func(t *testing.T) {
		var rows []store.SessionEvent
		add := func(kind, id, text string) {
			t.Helper()
			content, err := transcript.MarshalAgentEvent(acp.AgentEvent{Type: kind, Text: text}.WithMessageID(id))
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, store.SessionEvent{Type: kind, Content: content})
		}
		add(acp.EventTypeUserMessage, "u", "Please check")
		add(acp.EventTypeUserMessage, "v", "the invoice")
		add(acp.EventTypeAgentMessage, "a", "Let me see if the file exists")
		add(acp.EventTypeToolCall, "", "")
		add(acp.EventTypeAgentMessage, "a", "I will ")
		add(acp.EventTypeAgentMessage, "a", "send the summary tomorrow.")
		add(acp.EventTypeAgentMessage, "b", "Thanks.")
		read := func(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
			if !slices.Contains(q.Types, acp.EventTypeToolCall) {
				t.Fatal("missing tool boundary")
			}
			return rows, nil
		}
		turn, ok, err := readOperatorTurn(t.Context(), read, "session", "turn", time.Now())
		if err != nil || !ok || turn.Operator != "Please check\nthe invoice" ||
			turn.Reply != "Let me see if the file exists\nI will send the summary tomorrow.\nThanks." {
			t.Fatalf("turn=%+v, err=%v", turn, err)
		}
	})
	t.Run("Should queue interrupted operator input once before synthetic continuation", func(t *testing.T) {
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		db, err := openDaemonTestGlobalDBAtPath(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		}()
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		owner := registerExtractionOwner(t, db, key, "main")
		info := &session.Info{ID: "main", InstanceID: owner.id, ProfileID: key.ProfileID}
		at := time.Now().Truncate(time.Millisecond)
		content, err := transcript.MarshalAgentEvent(
			acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: "I will send the invoice tomorrow."},
		)
		if err != nil {
			t.Fatal(err)
		}
		read := func(_ context.Context, id string, q store.EventQuery) ([]store.SessionEvent, error) {
			if id != "main" {
				t.Fatalf("unexpected session %s", id)
			}
			if q.TurnID == "" {
				return []store.SessionEvent{
					{Type: events.SessionRestartInterrupted, TurnID: "original", Timestamp: at.Add(time.Hour)},
				}, nil
			}
			if q.TurnID != "original" {
				t.Fatalf("unexpected turn %s", q.TurnID)
			}
			return []store.SessionEvent{
				{Type: acp.EventTypeUserMessage, TurnID: q.TurnID, Content: content, Timestamp: at},
			}, nil
		}
		capture := func() {
			t.Helper()
			if err := recoverInterruptedOperatorTurn(ctx, db.Instances(), info, read); err != nil {
				t.Fatal(err)
			}
		}
		capture()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db, err = openDaemonTestGlobalDBAtPath(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		capture()
		pending, err := db.Instances().PendingExtractions(ctx, memoryBatchSize)
		if err != nil || len(pending) != 2 {
			t.Fatalf("pending=%+v err=%v", pending, err)
		}
		for _, stream := range pending {
			if len(stream.Turns) != 1 || stream.Turns[0].TurnID != "original" || !stream.Turns[0].At.Equal(at) ||
				stream.Turns[0].SessionID != "main" {
				t.Fatalf("recovered stream: %+v", stream)
			}
		}
	})
	t.Run("Should queue an interrupted quota replay with the operator input of its refused turn", func(t *testing.T) {
		ctx := t.Context()
		db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		}()
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		owner := registerExtractionOwner(t, db, key, "main")
		info := &session.Info{ID: "main", InstanceID: owner.id, ProfileID: key.ProfileID}
		refusedAt := time.Now().Truncate(time.Millisecond).Add(-48 * time.Hour)
		interruptedAt := refusedAt.Add(48 * time.Hour)
		const promise, answer = "Send the invoice to Ana.", "I will send the invoice tomorrow."
		event := func(kind, turnID, text string, at time.Time) store.SessionEvent {
			t.Helper()
			content, err := transcript.MarshalAgentEvent(acp.AgentEvent{Type: kind, TurnID: turnID, Text: text})
			if err != nil {
				t.Fatal(err)
			}
			return store.SessionEvent{Type: kind, TurnID: turnID, Content: content, Timestamp: at}
		}
		// The replay turn has no input event. Its reader adds the input of the refused turn.
		read := func(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
			if q.TurnID == "" {
				return []store.SessionEvent{
					{Type: events.SessionRestartInterrupted, TurnID: "replay", Timestamp: interruptedAt},
				}, nil
			}
			if q.TurnID != "replay" {
				t.Fatalf("unexpected turn %s", q.TurnID)
			}
			return []store.SessionEvent{
				event(acp.EventTypeUserMessage, "refused", promise, refusedAt),
				event(acp.EventTypeAgentMessage, "replay", answer, interruptedAt),
			}, nil
		}
		if err := recoverInterruptedOperatorTurn(ctx, db.Instances(), info, read); err != nil {
			t.Fatal(err)
		}
		pending, err := db.Instances().PendingExtractions(ctx, memoryBatchSize)
		if err != nil || len(pending) != 2 {
			t.Fatalf("pending=%+v err=%v", pending, err)
		}
		for _, stream := range pending {
			if len(stream.Turns) != 1 || stream.Turns[0].TurnID != "replay" ||
				!stream.Turns[0].At.Equal(interruptedAt) {
				t.Fatalf("recovered stream: %+v", stream)
			}
		}
		turn, ok, err := readOperatorTurn(ctx, read, "main", "replay", interruptedAt)
		if err != nil || !ok || turn.TurnID != "replay" || turn.InputTurnID != "refused" ||
			turn.Operator != promise || turn.Reply != answer {
			t.Fatalf("turn=%+v admitted=%v err=%v", turn, ok, err)
		}
	})
	t.Run("Should retain separate facts from one quote across a partial replay", func(t *testing.T) {
		ctx := t.Context()
		home := t.TempDir()
		db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(home, store.GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		}()
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		owner := registerExtractionOwner(t, db, key, "main")
		memory := agentmemory.NewStore(home)
		memory.BindLedger(db.Instances())
		w := &memoryUpkeep{
			repo:    db.Instances(),
			store:   memory,
			resolve: func(context.Context, string) (agentmemory.Key, bool, error) { return key, true, nil },
		}
		const quote = "I live in Lisbon and I prefer short replies."
		text := "Start " + strings.Repeat("ç", 5000) + quote
		excerpt := memoryExcerpt(text)
		if len([]rune(excerpt)) > 4000 || !strings.HasPrefix(excerpt, "Start ") || !strings.HasSuffix(excerpt, quote) ||
			!strings.Contains(excerpt, "[… omitted …]") {
			t.Fatal("missing prompt boundaries")
		}
		turns := []memoryTurn{{ID: "turn", sessionID: "main", Operator: text}}
		notes := []agentmemory.Learning{
			{Action: "add", TurnID: "turn", Quote: quote, Text: "Lives in Lisbon"},
			{Action: "add", TurnID: "turn", Quote: quote, Text: "Prefers short replies"},
		}
		at := time.Now()
		for i, batch := range [][]agentmemory.Learning{notes[:1], notes, notes} {
			if err := w.applyMemoryProposals(ctx, owner, at.AddDate(0, 0, i), turns, batch); err != nil {
				t.Fatal(err)
			}
			doc, err := memory.Read(key)
			if err != nil || len(doc.Entries) != len(batch) {
				t.Fatalf("replay %d: %+v err=%v", i, doc, err)
			}
			for _, note := range batch {
				if !strings.Contains(doc.Content, note.Text) {
					t.Fatalf("missing note %s", note.Text)
				}
			}
		}
		const next = "I work in Porto and I prefer Portuguese."
		turns = append(turns, memoryTurn{ID: "another", sessionID: "main", Operator: next})
		more := []agentmemory.Learning{
			{Action: "add", TurnID: "another", Quote: next, Text: "Works in Porto"},
			{Action: "add", TurnID: "another", Quote: next, Text: "Prefers Portuguese"},
		}
		if err := w.applyMemoryProposals(ctx, owner, at, turns, more); err != nil {
			t.Fatal(err)
		}
		doc, err := memory.Read(key)
		if err != nil || len(doc.Entries) != 4 {
			t.Fatalf("notes from two statements=%+v err=%v", doc, err)
		}
		notes[0].Quote = "[… omitted …]"
		err = w.applyMemoryProposals(ctx, owner, at, turns, notes[:1])
		if !errors.Is(err, agentmemory.ErrInvalidLearning) {
			t.Fatalf("accepted synthetic gap as evidence: %v", err)
		}
	})
	t.Run("Should retry independent extractors after a restart and persist each result once", func(t *testing.T) {
		ctx := t.Context()
		home := t.TempDir()
		path := filepath.Join(home, store.GlobalDatabaseName)
		open := func() *globaldb.GlobalDB {
			t.Helper()
			db, err := openDaemonTestGlobalDBAtPath(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			return db
		}
		db := open()
		defer func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		}()
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		turn := operatorTurn{
			SessionID: "session-1",
			TurnID:    "turn1",
			At:        time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
			Operator:  "Use pnpm here. I will send the proposal to Ana tomorrow.",
		}
		owner := registerExtractionOwner(t, db, key, turn.SessionID)
		var logs bytes.Buffer
		var memoryCalls, followUpCalls, blocks int
		var budgetBlocked, offline bool
		const secret = "sk-abcdefghijklmnopqrstuvwxyz1234567890"
		runner := backgroundmodel.New(
			func(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Invocation, error) {
				if req.InstanceID != owner.id || req.Role != backgroundmodel.RoleBackground {
					t.Fatalf("unexpected model request for %q", req.InstanceID)
				}
				return backgroundmodel.Invocation{
					Execute: func(_ context.Context, prompt string) ([]byte, acp.AgentEvent, error) {
						if !strings.Contains(prompt, turn.Operator) {
							t.Fatal("missing original operator input")
						}
						if budgetBlocked {
							blocks++
							return nil, acp.AgentEvent{}, fmt.Errorf("admit: %w", &store.DailyBudgetTurnBlockedError{})
						}
						done := acp.AgentEvent{Type: acp.EventTypeDone}
						if turn.TurnID == "after-gap" {
							if string(req.Schema) == memorySchema {
								memoryCalls++
								return []byte(`{"notes":[]}`), done, nil
							}
							followUpCalls++
							return []byte(`{"items":[]}`), done, nil
						}
						switch string(req.Schema) {
						case memorySchema:
							memoryCalls++
							if turn.TurnID == "turn2" && memoryCalls == 5 {
								return []byte(
									`{"notes":[{"action":"add","turn_id":"turn2","quote":"Use pnpm here","text":"Use pnpm here","until":"bad-date","replace":""}]}`,
								), done, nil
							}
							if turn.TurnID == "turn3" {
								return []byte(
									`{"notes":[{"action":"add","turn_id":"turn3","quote":"Use Go here","text":"Use Go here","until":"","replace":""}]}`,
								), done, nil
							}
							if turn.TurnID == "turn1" && memoryCalls > 2 {
								return []byte(
									`{"notes":[{"action":"add","turn_id":"turn1","quote":"Use pnpm here","text":"Use pnpm here","until":"","replace":""}]}`,
								), done, nil
							}
						case extractionSchema:
							followUpCalls++
							if turn.TurnID == "turn2" && followUpCalls == 4 {
								return []byte(
									`{"items":[{"speaker":"person","owner":"person","kind":"commitment","quote":"I will call Ana","title":"Call Ana"}]}`,
								), done, nil
							}
							if turn.TurnID == "turn3" && !offline {
								return []byte(
									`{"items":[{"speaker":"person","owner":"person","kind":"commitment","quote":"I will call João","title":"Call João"}]}`,
								), done, nil
							}
							if turn.TurnID == "turn1" && followUpCalls > 1 {
								return []byte(
									`{"items":[{"speaker":"person","owner":"person","kind":"commitment","quote":"I will send the proposal to Ana tomorrow","date_quote":"tomorrow","title":"Send the proposal"}]}`,
								), done, nil
							}
						default:
							t.Fatal("unexpected extractor schema")
						}
						if turn.TurnID == "turn2" {
							if string(req.Schema) == extractionSchema && followUpCalls == 5 {
								done.PromptStopReason = acp.PromptStopReasonRefusal
								return nil, done, backgroundmodel.ErrInvalidResponse
							}
							return []byte(`{}`), done, nil
						}
						return nil, acp.AgentEvent{}, errors.New("model unavailable: token=" + secret)
					},
					Charge: func(context.Context, acp.AgentEvent) error { return nil },
				}, nil
			},
		)
		var records *followups.Service
		boot := func() *memoryUpkeep {
			memory := agentmemory.NewStore(home)
			repo := db.Instances()
			records = followups.NewService(repo)
			env := &instanceCheckEnvironment{
				definitions: instanceDefinitions{workspaces: &workspacepkg.Resolver{}},
			}
			env.instances = repo
			memory.BindLedger(repo)
			return &memoryUpkeep{
				store:   memory,
				repo:    repo,
				runner:  runner,
				wake:    make(chan struct{}, 1),
				logger:  slog.New(slog.NewTextHandler(&logs, nil)),
				resolve: func(_ context.Context, id string) (agentmemory.Key, bool, error) { return key, id == owner.id, nil },
				read: func(_ context.Context, sid, tid string, at time.Time) (operatorTurn, bool, error) {
					switch tid {
					case "deleted":
						return operatorTurn{}, false, fmt.Errorf("open: %w", session.ErrSessionNotFound)
					case "unrecorded":
						return operatorTurn{}, false, errOperatorTranscriptPending
					}
					if sid != turn.SessionID || tid != turn.TurnID || !at.Equal(turn.At) {
						t.Fatalf("unexpected turn %s/%s at %v", sid, tid, at)
					}
					return turn, true, nil
				},
				followUp: func(ctx context.Context, id string, source operatorTurn) error {
					return extractInstanceFollowUps(ctx, env, runner, records, id, source)
				},
			}
		}
		w := boot()
		restart := func() {
			t.Helper()
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db = open()
			w = boot()
		}
		check := func(extractor string, committed bool) {
			t.Helper()
			sid, tid, err := db.Instances().ExtractionCursor(ctx, owner.id, extractor)
			if !committed {
				if !errors.Is(err, sql.ErrNoRows) {
					t.Fatalf("%s cursor advanced before success: %s/%s, %v", extractor, sid, tid, err)
				}
				return
			}
			if err != nil || sid != turn.SessionID || tid != turn.TurnID {
				t.Fatalf("%s cursor = %s/%s, %v", extractor, sid, tid, err)
			}
		}
		step := func(now time.Time, wantMemory, wantFollowUp int) {
			t.Helper()
			w.runDue(ctx, now)
			if memoryCalls != wantMemory || followUpCalls != wantFollowUp {
				t.Fatalf(
					"at %v model calls = (%d, %d), want (%d, %d)",
					now,
					memoryCalls,
					followUpCalls,
					wantMemory,
					wantFollowUp,
				)
			}
		}
		record := func() {
			t.Helper()
			if err := w.recordOperatorTurn(ctx, owner.id, key.ProfileID, session.PromptRunIdentity{
				SessionID: turn.SessionID, TurnID: turn.TurnID, StartedAt: turn.At,
			}); err != nil {
				t.Fatal(err)
			}
		}
		// The process can stop before the recorder exposes the transcript.
		w.read = func(context.Context, string, string, time.Time) (operatorTurn, bool, error) {
			return operatorTurn{}, false, errOperatorTranscriptPending
		}
		w.resolve = func(context.Context, string) (agentmemory.Key, bool, error) {
			return agentmemory.Key{}, false, errors.New("catalog unavailable")
		}
		record()
		if !strings.Contains(logs.String(), "catalog unavailable") {
			t.Fatal("missing deferred owner warning")
		}
		logs.Reset()
		due := turn.At.Add(memoryIdle)
		restart()
		step(due, 1, 1)
		pending, err := db.Instances().PendingExtractions(ctx, memoryBatchSize)
		if err != nil || !slices.ContainsFunc(pending, func(b globaldb.ExtractionBatch) bool {
			return b.Extractor == globaldb.ExtractMemory && len(b.Turns) == 1 && b.Turns[0].Key == key
		}) {
			t.Fatalf("deferred owner did not persist: %+v, %v", pending, err)
		}
		check(globaldb.ExtractMemory, false)
		check(globaldb.ExtractFollowUp, false)
		if strings.Contains(logs.String(), secret) || !strings.Contains(logs.String(), "model unavailable") ||
			strings.Count(logs.String(), "level=WARN") != 2 {
			t.Fatal("extractor warnings must describe both failures and redact the provider secret")
		}
		restart()
		step(due.Add(29*time.Second), 1, 1)
		step(due.Add(30*time.Second), 2, 2)
		check(globaldb.ExtractMemory, false)
		check(globaldb.ExtractFollowUp, true)
		restart()
		step(due.Add(89*time.Second), 2, 2)
		step(due.Add(90*time.Second), 3, 2)
		restart()
		check(globaldb.ExtractMemory, true)
		check(globaldb.ExtractFollowUp, true)
		record()
		step(due.Add(24*time.Hour), 3, 2)
		doc, err := w.store.Read(key)
		if err != nil || len(doc.Entries) != 1 || doc.Entries[0].TurnID != turn.TurnID ||
			doc.Entries[0].SessionID != turn.SessionID {
			t.Fatalf("memory after restart = %+v, %v", doc, err)
		}
		items, err := records.List(ctx, followups.Filter{InstanceID: owner.id})
		if err != nil || len(items) != 1 || items[0].SourceTurnID != turn.TurnID ||
			items[0].SourceSessionID != turn.SessionID || items[0].DueAt == nil ||
			!items[0].DueAt.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("follow-ups after restart = %+v, %v", items, err)
		}
		// A turn with three invalid answers must never advance either cursor or start a new retry cycle.
		successful := turn
		turn.TurnID = "turn2"
		turn.At = turn.At.Add(48 * time.Hour)
		record()
		due = turn.At.Add(memoryIdle)
		step(due, 4, 3)
		restart()
		step(due.Add(30*time.Second), 5, 4)
		restart()
		step(due.Add(90*time.Second), 6, 5)
		restart()
		record()
		step(due.Add(24*time.Hour), 6, 5)
		turn = successful
		check(globaldb.ExtractMemory, true)
		check(globaldb.ExtractFollowUp, true)
		// A stop between the write and the cursor update can repeat an extraction on a later date.
		if err := w.extract(
			ctx,
			owner,
			due,
			[]memoryTurn{{ID: turn.TurnID, sessionID: turn.SessionID, Operator: turn.Operator}},
		); err != nil {
			t.Fatal(err)
		}
		if err := w.followUp(ctx, owner.id, turn); err != nil {
			t.Fatal(err)
		}
		replay, err := w.store.Read(key)
		if err != nil || replay.Content != doc.Content {
			t.Fatalf("memory changed on replay: %+v, %v", replay, err)
		}
		repeated, err := records.List(ctx, followups.Filter{InstanceID: owner.id})
		if err != nil || len(repeated) != 1 || repeated[0].ID != items[0].ID {
			t.Fatalf("follow-up changed on replay: %+v, %v", repeated, err)
		}

		// Operator input remains available during a daily pause. Only the worker must wait.
		turn.TurnID = "turn3"
		turn.At = due.Add(48 * time.Hour)
		turn.Operator = "Use Go here. I will call João."
		if paused, err := db.Instances().Pause(ctx, owner.id, "daily_budget"); err != nil || !paused.Changed {
			t.Fatalf("daily pause: %+v, %v", paused, err)
		}
		record()
		due = turn.At.Add(memoryIdle)
		beforeMemory, beforeFollowUp := memoryCalls, followUpCalls
		restart()
		step(due, beforeMemory, beforeFollowUp)
		if waiting, err := db.Instances().PendingExtractions(ctx, memoryBatchSize); err != nil || len(waiting) != 2 {
			t.Fatalf("daily pause lost pending extraction: %+v, %v", waiting, err)
		}
		if _, err := db.Instances().Resume(ctx, owner.id, 10, true); err != nil {
			t.Fatal(err)
		}
		// A monthly block leaves the instance active. Admission can wait through
		// more than three checks without spending a model call or a validation attempt.
		budgetBlocked = true
		for i := range 4 {
			step(due, beforeMemory, beforeFollowUp)
			restart()
			due = due.Add(time.Minute)
			pending, err := db.Instances().PendingExtractions(ctx, memoryBatchSize)
			if err != nil || len(pending) != 2 || blocks != (i+1)*2 {
				t.Fatalf("budget blocks = %d, pending = %+v, error = %v", blocks, pending, err)
			}
			for _, batch := range pending {
				if batch.Attempts != 0 || batch.TransientFailures != 0 || !batch.RetryAt.Equal(due) {
					t.Fatalf("budget consumed an attempt or changed the retry time: %+v", batch)
				}
			}
		}
		// A new main takes over while the original turn still waits for budget.
		const successor = "session-2"
		rotateExtractionOwner(t, db, owner, turn.SessionID, successor)
		restart()
		budgetBlocked, offline = false, true
		// Memory must finish while follow-up calls fail. Reopen the database
		// during the outage and check both sides of each retry deadline.
		delays := []time.Duration{
			30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute,
			16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour,
		}
		for i, delay := range delays {
			step(due, beforeMemory+1, beforeFollowUp+i+1)
			restart()
			check(globaldb.ExtractMemory, true)
			_, tid, err := db.Instances().ExtractionCursor(ctx, owner.id, globaldb.ExtractFollowUp)
			if err != nil || tid != successful.TurnID {
				t.Fatalf("follow-up cursor during outage = %q, %v", tid, err)
			}
			due = due.Add(delay)
			step(due.Add(-time.Millisecond), beforeMemory+1, beforeFollowUp+i+1)
		}
		offline = false
		step(due, beforeMemory+1, beforeFollowUp+len(delays)+1)
		restart()
		check(globaldb.ExtractMemory, true)
		check(globaldb.ExtractFollowUp, true)
		record()
		// Replaying even a turn older than the current cursor must not start a second extraction.
		for _, replayed := range []operatorTurn{successful, turn} {
			if err := w.queue(ctx, owner, replayed, true, true); err != nil {
				t.Fatal(err)
			}
		}
		restart()
		step(due.Add(24*time.Hour), beforeMemory+1, beforeFollowUp+len(delays)+1)
		recovered, err := w.store.Read(key)
		if err != nil || len(recovered.Entries) != 2 || !strings.Contains(recovered.Content, "Use Go here") {
			t.Fatalf("memory after budget reset = %+v, %v", recovered, err)
		}
		saved, err := records.List(ctx, followups.Filter{InstanceID: owner.id})
		if err != nil || len(saved) != 2 || !slices.ContainsFunc(saved, func(item followups.Item) bool {
			return item.SourceTurnID == turn.TurnID && item.SourceSessionID == turn.SessionID &&
				item.Title == "Call João" && item.Quote == "I will call João"
		}) {
			t.Fatalf("follow-ups after provider recovery = %+v, %v", saved, err)
		}
		otherKey := key
		otherKey.Agent = "another-agent"
		other := registerExtractionOwner(t, db, otherKey, "other-session")
		if err := w.followUp(ctx, other.id, turn); !errors.Is(err, followups.ErrConflict) {
			t.Fatalf("foreign session before model call: %v", err)
		}
		foreign := saved[0]
		foreign.InstanceID = other.id
		if _, _, err := db.Instances().InsertFollowUp(ctx, foreign); !errors.Is(err, followups.ErrConflict) {
			t.Fatalf("foreign session at commit: %v", err)
		}
		turn.SessionID = successor
		// The first turn lost its session. The next has no transcript. The
		// last shares their memory batch but must still reach both extractors.
		missingAt := due.Add(48 * time.Hour)
		for i, id := range []string{"deleted", "unrecorded", "after-gap"} {
			turn.At = missingAt.Add(time.Duration(i-1) * time.Minute)
			turn.TurnID = id
			if err := w.queue(ctx, owner, turn, true, true); err != nil {
				t.Fatal(err)
			}
		}
		beforeMemory, beforeFollowUp = memoryCalls, followUpCalls
		due = turn.At.Add(memoryIdle)
		restart()
		step(due, beforeMemory, beforeFollowUp)
		assertFront := func(id string, retryAt time.Time) {
			t.Helper()
			batches, err := db.Instances().PendingExtractions(ctx, memoryBatchSize)
			if err != nil || len(batches) != 2 {
				t.Fatalf("pending streams after transcript gap = %+v, %v", batches, err)
			}
			for _, b := range batches {
				if b.Turns[0].TurnID != id || !b.RetryAt.Equal(retryAt) || b.Attempts != 0 {
					t.Fatalf("expected %s at %v, got %+v", id, retryAt, b)
				}
			}
		}
		assertFront("unrecorded", time.Time{})
		step(due, beforeMemory, beforeFollowUp)
		restart()
		assertFront("unrecorded", due.Add(30*time.Second))
		deadline := missingAt.Add(24 * time.Hour)
		step(deadline.Add(-time.Second), beforeMemory, beforeFollowUp)
		restart()
		assertFront("unrecorded", deadline)
		step(deadline, beforeMemory, beforeFollowUp)
		restart()
		assertFront("after-gap", time.Time{})
		step(deadline, beforeMemory+1, beforeFollowUp+1)
		restart()
		check(globaldb.ExtractMemory, true)
		check(globaldb.ExtractFollowUp, true)
		step(deadline.Add(24*time.Hour), beforeMemory+1, beforeFollowUp+1)
	})
}

func rotateExtractionOwner(t *testing.T, db *globaldb.GlobalDB, owner memoryOwner, previous, successor string) {
	t.Helper()
	ctx := t.Context()
	if err := db.RegisterSession(ctx, &store.SessionInfo{
		ID: successor, AgentName: owner.key.Agent, ProfileID: owner.key.ProfileID,
		SessionType: "user", State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Instances().PublishRotation(ctx, agentinstance.RotationPublication{
		InstanceID: owner.id, PredecessorID: previous, SuccessorID: successor,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateSessionState(ctx, store.SessionStateUpdate{
		ID: previous, State: string(session.StateStopped), UpdatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ArchiveSessionTree(ctx, "", previous); err != nil {
		t.Fatal(err)
	}
}

// IT-027. Boot must settle an abandoned first task without another provider call.
func TestFirstTaskRestart(t *testing.T) {
	t.Parallel()
	restart := func(t *testing.T, workspace, task string) {
		t.Helper()
		ctx := t.Context()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		db, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		if workspace != "" {
			ws := workspacepkg.Workspace{ID: workspace, Name: "first", RootDir: t.TempDir()}
			if err := db.InsertWorkspace(ctx, ws); err != nil {
				t.Fatal(err)
			}
		}
		run := firsttask.Run{ID: "first-1", Profile: store.DefaultProfileID, Workspace: workspace,
			TaskID: task, Provider: "claude", Model: "model"}
		if err := db.FirstTasks().Insert(ctx, &run, "original"); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		d := newTestDaemon(t, home, &cfg)
		if err := d.boot(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := d.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		repo := d.registry.(interface {
			FirstTasks() *globaldb.FirstTaskRepo
		}).FirstTasks()
		got, err := repo.Find(ctx, run.Profile, workspace, "original")
		if err != nil || got.ID != run.ID || got.Workspace != workspace || got.State != "interrupted" ||
			got.Result != "" {
			t.Fatalf("recovered: %+v, %v", got, err)
		}
		if _, err := repo.Find(ctx, run.Profile, workspace, "other"); !errors.Is(err, firsttask.ErrNotFound) {
			t.Fatalf("replay: %v", err)
		}
	}
	t.Run("Should interrupt the running row and retain its idempotency key", func(t *testing.T) {
		t.Parallel()
		restart(t, "ws-first", "project-overview")
	})
	t.Run("Should interrupt a User run without replaying pasted text", func(t *testing.T) {
		t.Parallel()
		restart(t, "", "text-to-summary")
	})
}

// Simulate shutdown after the transaction commits and before the caller can start the next step.
type interruptedDeliveryStore struct {
	*globaldb.GlobalDB
	stopAt string
}

func (s interruptedDeliveryStore) TransitionDelivery(
	ctx context.Context,
	change store.DeliveryTransition,
) (bool, error) {
	saved, err := s.GlobalDB.TransitionDelivery(ctx, change)
	if saved && change.After.State == s.stopAt && change.After.Gap != "" {
		return false, errors.New("interrupted after delivery transition")
	}
	return saved, err
}

// A concurrent end-of-turn drain must also stop at the queue boundary.
func (s interruptedDeliveryStore) PeekNextSessionInput(
	ctx context.Context, id string, deferred ...string,
) (store.SessionInputQueueEntry, bool, error) {
	entry, found, err := s.GlobalDB.PeekNextSessionInput(ctx, id, deferred...)
	if s.stopAt == "queued" && found && entry.OwnerKind == store.SessionInputOwnerSynthetic {
		return store.SessionInputQueueEntry{}, false, nil
	}
	return entry, found, err
}

type restartDeliveryJudge struct{ resumed bool }

func (j restartDeliveryJudge) Run(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
	if j.resumed {
		if !strings.Contains(req.Prompt, `"previous_gap":"TestBilling did not run."`) {
			return backgroundmodel.Response{}, errors.New("missing gap after restart")
		}
		return backgroundmodel.Response{JSON: []byte(`{"state":"continue"}`)}, nil
	}
	return backgroundmodel.Response{
		JSON: []byte(
			`{"state":"continue","missing":"TestBilling did not run.","next_action":"Run TestBilling.","evidence":[1]}`,
		),
	}, nil
}

// IT-003: recover from each durable boundary with one correction and one report.
func TestDeliveryCheckRestart(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"due", "queued", "checking"} {
		t.Run("Should preserve the delivery gap after shutdown in "+phase, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			reply := []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "I updated the file."}}
			home, deps, resolved, diagnostics, d := newBoundedRebuildFixture(
				t,
				true,
				false,
				acpmock.TurnFixture{
					Name:  "request",
					Match: acpmock.TurnMatch{TurnSource: acp.PromptTurnSourceUser},
					Steps: []acpmock.Step{
						{
							Kind:       acpmock.StepKindToolCall,
							ToolCallID: "edit-1",
							Title:      "edit",
							ToolKind:   "edit",
							Status:     "completed",
						},
						reply[0],
					},
				},
				acpmock.TurnFixture{
					Name:  "correction",
					Match: acpmock.TurnMatch{TurnSource: acp.PromptTurnSourceSynthetic},
					Steps: reply,
				},
			)
			db := d.registry.(*globaldb.GlobalDB)
			now := time.Now().UTC()
			if err := db.InsertWorkspace(
				ctx,
				workspacepkg.Workspace{
					ID:        resolved.ID,
					Name:      resolved.Name,
					RootDir:   resolved.RootDir,
					CreatedAt: now,
					UpdatedAt: now,
				},
			); err != nil {
				t.Fatal(err)
			}
			m := newHarnessIntegrationManager(t, home, deps, resolved,
				session.NewACPDriverAdapter(acp.New(acp.WithProviderPreStarter(d.providerPreStarter))),
				session.WithHostedMCPLauncher(deps.HostedMCP), session.WithSessionCatalog(db),
				session.WithSessionInputQueueStore(interruptedDeliveryStore{db, phase}), session.WithEventLedger(db))
			t.Cleanup(func() {
				if err := m.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			main, err := m.Create(ctx, &session.CreateOpts{AgentName: "rebuild-agent", Workspace: resolved.ID})
			if err != nil {
				t.Fatal(err)
			}
			stopOnCleanup := func(manager *session.Manager) {
				t.Helper()
				t.Cleanup(func() {
					if _, active := manager.Get(main.ID); active {
						if err := manager.StopWithCause(
							testutil.Context(t),
							main.ID,
							session.CauseShutdown,
							"",
						); err != nil {
							t.Error(err)
						}
					}
				})
			}
			stopOnCleanup(m)
			instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
				ProfileID: main.ProfileID, AgentName: main.AgentName, WorkspaceID: resolved.ID,
				PermissionCeiling: string(mustWorkLogCeiling(t, main.Info().Workspace)), CreatedByKind: "human",
			}, main.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			bind := func(daemon *Daemon, manager *session.Manager, resumed bool) {
				t.Helper()
				if err := db.SetUnattendedTurnLimit(10); err != nil {
					t.Fatal(err)
				}
				manager.SetInstanceCeilingReader(instanceCeilingReader(db.Instances()))
				state := &bootState{
					cfg:             resolved.Config,
					registry:        db,
					sessions:        manager,
					logger:          discardLogger(),
					backgroundModel: restartDeliveryJudge{resumed},
				}
				state.cfg.Agents.AlwaysOn.DeliveryCheck = true
				daemon.bindDeliveryChecks(state, manager, db)
			}
			bind(d, m, false)
			sent, err := m.SendPrompt(ctx, main.ID, session.SendPromptOpts{
				Caller: session.PromptCaller{
					Kind:   "human",
					ID:     "operator",
					Source: "web",
				},
				Message:        "Change the file and run TestBilling.",
				MessageID:      "request",
				IdempotencyKey: "request",
				Mode:           session.BusyInputModeQueue,
			})
			if err != nil {
				t.Fatal(err)
			}
			if sent.Events == nil {
				t.Fatalf("expected a running operator turn, got %q", sent.Status)
			}
			drainHarnessIntegrationEvents(sent.Events)
			if err := m.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			before, err := db.DeliveryCheck(ctx, main.ID, "request")
			if err != nil || before.State != phase || before.Gap != "TestBilling did not run." ||
				before.NextAction != "Run TestBilling." || before.EvidenceJSON == "" {
				t.Fatalf("before restart: %+v, %v", before, err)
			}
			if err := m.StopWithCause(ctx, main.ID, session.CauseShutdown, ""); err != nil {
				t.Fatal(err)
			}
			if err := m.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			if err := d.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			restarted, newDeps := bootHarnessPolicyDaemon(t, home, &resolved.Config)
			t.Cleanup(func() {
				if err := restarted.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			db = restarted.registry.(*globaldb.GlobalDB)
			recovered := newInstanceQueueManager(t, home, newDeps, resolved, restarted)
			bind(restarted, recovered, true)
			stopOnCleanup(recovered)
			if _, err := recovered.Resume(ctx, main.ID); err != nil {
				t.Fatal(err)
			}
			recovered.RecoverDeliveryChecks()
			if err := recovered.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			after, err := db.DeliveryCheck(ctx, main.ID, "request")
			if err != nil || after.State != "blocked" || after.PublishedAt == 0 || after.Gap != before.Gap ||
				after.NextAction != before.NextAction || after.EvidenceJSON != before.EvidenceJSON {
				t.Fatalf("after restart: %+v, %v", after, err)
			}
			input, err := db.DeliveryInput(ctx, after)
			if err != nil || input.Status != store.SessionInputQueueStatusSent ||
				!strings.Contains(input.Text, before.Gap) {
				t.Fatalf("correction: %q, %v", input.Text, err)
			}
			rows, err := db.InstanceReports().
				ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10})
			if err != nil || len(rows) != 1 {
				t.Fatalf("reports=%+v error=%v", rows, err)
			}
			var payload compozycontract.AgentInstanceReportPayload
			if err := json.Unmarshal(
				rows[0].Payload,
				&payload,
			); err != nil || payload.Gap != before.Gap || payload.NextAction != before.NextAction ||
				payload.DeliveryState != "blocked" || len(payload.Evidence) != 1 {
				t.Fatalf("report=%+v error=%v", payload, err)
			}
			records, err := acpmock.ReadDiagnostics(diagnostics)
			if err != nil || len(acpmock.PromptDiagnostics(records)) != 2 {
				t.Fatalf("expected one request and one correction: %v, %v", records, err)
			}
		})
	}
}
