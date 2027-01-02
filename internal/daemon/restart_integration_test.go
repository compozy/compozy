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
	"net/http/httptest"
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

	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/credential"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/store/globaldb"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/service"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/update"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type restartLabSession struct {
	Restart                      *session.RestartStatus
	ID, ACPID, State, StopReason string
	Detail, Transition           string
	Failure                      *store.SessionFailure
	Partial, Finished            bool
	Continuations                int
	Starts                       int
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
	forcedStopBeforeCapture   = "forced stop before capture"
	cancelBeforeStop          = "cancel a session before daemon stop"
	canceledRestartSession    = "sess-restart-lab-canceled"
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
	for _, source := range []string{"intent", "receipt"} {
		t.Run("Should require manual recovery after a forced stop with a CLI "+source+" (IT-006)", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			next, original := bootAfterForcedStop(t, root, driver, source)
			verifyForcedStopTerminals(t, next)
			ctx := t.Context()
			id := original[1].ID
			db := next.registry.(*globaldb.GlobalDB)
			row, err := db.SessionInterruption(ctx, id, "")
			if err != nil || row == nil || row.State != store.InterruptionNeedsYou ||
				row.Reason != store.RestartOperatorStop {
				t.Fatalf("forced stop interruption = %+v, %v", row, err)
			}
			info, err := next.sessions.Status(ctx, id)
			if err != nil || info.State != session.StateStopped || info.Restart == nil ||
				!info.Restart.CanContinue || info.Restart.Reason != store.RestartOperatorStop {
				t.Fatalf("forced stop status = %+v, %v", info, err)
			}
			attempts := func(want int) {
				t.Helper()
				rows, err := next.sessions.Events(ctx, id, store.EventQuery{Type: events.SessionRestartAttempt})
				if err != nil || len(rows) != want {
					t.Fatalf("starts = %d, want %d, %v", len(rows), want, err)
				}
			}
			attempts(0)
			continueRestartLabTurn(t, next, root, forcedStopBeforeCapture)
			if err := next.sessions.(*session.Manager).WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			attempts(1)
			after, err := db.SessionInterruption(ctx, id, row.ID)
			if err != nil || after == nil || after.State != store.InterruptionContinued {
				t.Fatalf("manual continuation = %+v, %v", after, err)
			}
		})
	}
	for _, mode := range []string{"restart", restartAfterDrainTimeout, "system", "crash", "stop", stopAfterDrainTimeout} {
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
						if got.Restart == nil || got.Restart.State != session.RestartStateInterrupted ||
							got.Restart.Reason != "operator_stop" ||
							!got.Restart.CanContinue {
							t.Fatalf("IT-006: explicit daemon stop lost interruption after %s: %+v", phase, got.Restart)
						}
						if got.Continuations != 0 || got.Finished || got.StopReason != string(store.StopUserCanceled) {
							t.Fatalf("explicit stop resumed: %#v", got)
						}
					} else if got.Continuations != 1 || !got.Finished {
						t.Fatalf("restart did not finish exactly once: %#v", got)
					}
					// Session 2 is the only child that requests creator wakes. Its continuation settles the shutdown.
					if i == 2 && !explicitStop && restored[0].ShutdownWakes != 0 {
						t.Fatalf("continued child %s sent a shutdown wake to its parent: %#v", got.ID, restored[0])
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

func bootAfterForcedStop(t *testing.T, root, driver, source string) (*Daemon, []restartLabSession) {
	t.Helper()
	ctx := t.Context()
	restartLabFixture(t, root)
	first, original := startRestartLabDaemon(t, root, driver, forcedStopBeforeCapture, "first")
	home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(root, "runtime"))
	if err != nil {
		t.Fatal(err)
	}
	target, err := ReadInfo(home.DaemonInfo)
	if err != nil || target.PID != first.cmd.Process.Pid {
		t.Fatalf("disposable daemon = %+v, %v", target, err)
	}
	release, err := HoldStopIntent(ctx, home.DaemonInfo, target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			if err := release(); err != nil {
				t.Error(err)
			}
		}
	}()
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-first.done
	if source == "receipt" {
		if err := WriteInfo(StopReceiptPath(home.DaemonInfo, target), target); err != nil {
			t.Fatal(err)
		}
		err = release()
		release = nil
		if err != nil {
			t.Fatal(err)
		}
	}
	return bootRestartLabDaemon(t, root, driver, nil), original
}

func startForcedStopTerminals(t *testing.T, d *Daemon, workspace, cwd string) {
	t.Helper()
	// The disposable daemon owns the only writer to cat's stdin. A forced exit closes it.
	result, err := d.terminals.Exec(t.Context(), terminalpkg.ExecRequest{
		Actor: terminalpkg.Actor{
			Kind:      terminalpkg.ActorKindHuman,
			ID:        terminalpkg.OperatorActorID,
			ProfileID: store.DefaultProfileID,
		},
		WS:          workspace,
		Cwd:         cwd,
		Command:     "cat",
		Restartable: true,
		YieldMs:     250,
	})
	if err != nil || result.TerminalID == nil || !result.StillRunning {
		t.Fatalf("live command = %+v, %v", result, err)
	}
	// Leave the second command between its durable reservation and process creation.
	db := d.registry.(*globaldb.GlobalDB)
	if err := db.ReserveTerminalRun(t.Context(), terminalpkg.Record{
		ID: terminalpkg.ID(fmt.Sprintf("term-%012x", os.Getpid())), Run: 1,
		WorkspaceID: workspace, ProfileID: store.DefaultProfileID,
		InstanceID: "before", OwnerKind: "operator", Mode: terminalpkg.ModePipe, Cwd: cwd,
		StartedAt: time.Now(), SeqLimit: terminalpkg.SequenceBlock, Restartable: true,
		LaunchJSON: `{"argv":["cat"],"restartable_set":true}`,
	}); err != nil {
		t.Fatal(err)
	}
}

func verifyForcedStopTerminals(t *testing.T, d *Daemon) {
	t.Helper()
	ctx := t.Context()
	db := d.registry.(*globaldb.GlobalDB)
	rows, err := db.ListEndedTerminalRecords(ctx, terminalpkg.RecordScope{AllWorkspaces: true, AllProfiles: true})
	if err != nil || len(rows) != 2 {
		t.Fatalf("ended commands = %+v, %v", rows, err)
	}
	for _, row := range rows {
		if row.Run != 1 || row.Window == nil || row.Window.LostAt.IsZero() ||
			row.Window.LostAt.After(d.restartHistory.StoppedThrough) {
			t.Fatalf("run after forced stop = %+v, stop boundary = %v", row, d.restartHistory.StoppedThrough)
		}
		testutil.Eventually(t, "blocked automatic start for "+string(row.ID), 10*time.Second, func() bool {
			info, err := d.terminals.Get(ctx, row.WorkspaceID, row.ProfileID, row.ID)
			return err == nil && info.Run == 1 && info.Ended != nil && info.Ended.CanRunAgain &&
				info.Relaunch != nil && info.Relaunch.State == terminalpkg.RelaunchStopped &&
				info.Relaunch.Reason == store.RestartOperatorStop
		})
		actor := terminalpkg.Actor{
			Kind:      terminalpkg.ActorKindHuman,
			ID:        terminalpkg.OperatorActorID,
			ProfileID: row.ProfileID,
		}
		run, err := d.terminals.Relaunch(ctx, row.RunRef, actor)
		if err != nil || run.ID != row.ID || run.Run != 2 {
			t.Fatalf("Run again = %+v, %v", run, err)
		}
	}
}

// Stop the disposable process after SQLite commits the claim and before the selector can dispatch it.
type restartClaimGate struct {
	*globaldb.GlobalDB
	ready   string
	before  func(context.Context, string) error
	replace func(context.Context, string) error
}

// Keep the first batch behind the two requests that inspect their own session.
type restartUpgradeGate struct {
	*globaldb.GlobalDB
	release <-chan struct{}
}

func (g *restartUpgradeGate) UncheckedInterruptions(ctx context.Context) ([]store.SessionInterruption, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-g.release:
		return g.GlobalDB.UncheckedInterruptions(ctx)
	}
}

func (g *restartClaimGate) EnqueueAdmittedSessionInput(
	ctx context.Context,
	req store.SessionPromptAdmissionRequest,
	input store.SessionInputQueueInsert,
) (store.SessionPromptAdmission, store.SessionInputQueueEntry, int, bool, error) {
	if g.before != nil {
		if req.Interruption != nil && req.SessionID == "sess-restart-lab-1" {
			if err := g.before(ctx, req.SessionID); err != nil {
				return store.SessionPromptAdmission{}, store.SessionInputQueueEntry{}, 0, false, err
			}
		}
		return g.GlobalDB.EnqueueAdmittedSessionInput(ctx, req, input)
	}
	admission, entry, position, created, err := g.GlobalDB.EnqueueAdmittedSessionInput(ctx, req, input)
	if err == nil && created && req.Interruption != nil && req.SessionID == "sess-restart-lab-1" {
		if g.replace != nil {
			return admission, entry, position, created, g.replace(ctx, req.SessionID)
		}
		if err := os.WriteFile(g.ready, []byte("[]"), 0o600); err != nil {
			return admission, entry, position, created, err
		}
		<-ctx.Done()
		return admission, entry, position, created, ctx.Err()
	}
	return admission, entry, position, created, err
}

func TestDaemonRestartClaimRecovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the isolated daemon requires Unix signals")
	}
	driver := acpmock.RequireDriver(t)
	t.Run("Should record readiness with a drain lease acquired during boot (IT-005)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		t.Setenv("COMPOZY_RESTART_PHASE", "drain")
		d := bootRestartLabDaemon(t, root, driver, nil)
		ctx := t.Context()
		db := d.registry.(*globaldb.GlobalDB)
		testutil.Eventually(t, "restart ready during drain", 5*time.Second, func() bool {
			var ready string
			err := db.ReadDB().
				QueryRowContext(ctx, "SELECT ready_at FROM daemon_restarts ORDER BY rowid DESC LIMIT 1").
				Scan(&ready)
			return err == nil && ready != ""
		})
		opts := session.CreateOpts{
			AgentName: "restart-lab",
			Scope:     workspacepkg.ScopeUser,
			Type:      session.SessionTypeUser,
		}
		if _, err := d.sessions.Create(ctx, &opts); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("create during drain = %v", err)
		}
		if err := d.Undrain(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := d.sessions.Create(ctx, &opts); err != nil {
			t.Fatal(err)
		}
		// The lab cleanup must also join maintenance under a closed gate.
		if err := d.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should continue after the working directory returns (IT-003)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		cwd := filepath.Join(root, "project", "target")
		if err := os.MkdirAll(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		first, _ := startRestartLabDaemon(t, root, driver, "restart", "first")
		stopRestartLabDaemon(t, first)
		if err := os.Rename(cwd, cwd+".missing"); err != nil {
			t.Fatal(err)
		}
		next, report := startRestartLabDaemon(t, root, driver, "stop", "repair")
		stopRestartLabDaemon(t, next)
		if len(report) != 5 || !report[1].Finished || report[1].Continuations != 1 || report[4].Continuations != 0 {
			t.Fatalf("directory repair = %+v", report)
		}
	})
	t.Run("Should run only the human message when it replaces the committed claim (IT-004)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		first, _ := startRestartLabDaemon(t, root, driver, "stop", "first")
		stopRestartLabDaemon(t, first)
		next, report := startRestartLabDaemon(t, root, driver, "stop", "replace")
		stopRestartLabDaemon(t, next)
		if len(report) != 5 || report[1].Finished || report[1].Continuations != 0 || report[1].FollowUps != 1 {
			t.Fatalf("human replacement = %+v", report)
		}
	})
	t.Run("Should run the committed queue entry exactly once after SIGKILL (IT-004)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		first, _ := startRestartLabDaemon(t, root, driver, "restart", "first")
		stopRestartLabDaemon(t, first)
		claimed, _ := startRestartLabDaemon(t, root, driver, "crash", "claim")
		if err := claimed.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		<-claimed.done
		next, report := startRestartLabDaemon(t, root, driver, "stop", "recovered")
		stopRestartLabDaemon(t, next)
		if len(report) != 5 || !report[1].Finished || report[1].Continuations != 1 {
			t.Fatalf("recovered continuation = %+v", report)
		}
	})
	t.Run("Should continue one upgraded turn during a concurrent status read (IT-005)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		first, original := startRestartLabDaemon(t, root, driver, "restart", "first")
		stopRestartLabDaemon(t, first)
		const id = "sess-restart-lab-1"
		paths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(root, "runtime"))
		if err != nil {
			t.Fatal(err)
		}
		db, err := globaldb.OpenGlobalDB(t.Context(), paths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		var turn string
		err = db.DB().
			QueryRowContext(t.Context(), "SELECT turn_id FROM session_interruptions WHERE session_id = ? AND state = 'held'", id).
			Scan(&turn)
		if err == nil {
			_, err = db.DB().ExecContext(t.Context(), `UPDATE session_interruptions SET
 id = 'upgrade-' || session_id, turn_id = '', restart_id = '', state = 'unchecked', reason = ''
 WHERE session_id = ? AND turn_id = ?`, id, turn)
		}
		if err := errors.Join(err, db.Close(t.Context())); err != nil {
			t.Fatal(err)
		}
		next, report := startRestartLabDaemon(t, root, driver, "stop", "upgrade-auto")
		stopRestartLabDaemon(t, next)
		if len(report) != len(original) || !report[1].Finished || report[1].Continuations != 1 ||
			report[1].Starts != 1 {
			t.Fatalf("upgraded session = %+v", report)
		}
		db, err = globaldb.OpenGlobalDB(t.Context(), paths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		var continued int
		err = db.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM daemon_restart_items
 WHERE kind = 'turn' AND session_id = ? AND item_id = ? AND outcome = 'continued'`, id, turn).Scan(&continued)
		if err != nil || continued != 1 {
			t.Fatalf("continued report items = %d, %v", continued, err)
		}
	})
	t.Run("Should check the wait and the new message before the upgrade batch (IT-005)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		first, _ := startRestartLabDaemon(t, root, driver, "stop", "first")
		stopRestartLabDaemon(t, first)
		next, report := startRestartLabDaemon(t, root, driver, "stop", "upgrade")
		stopRestartLabDaemon(t, next)
		if len(report) != 5 || report[0].Continuations != 0 || report[0].Restart == nil ||
			report[0].Restart.Reason != "operator_stop" || report[1].Continuations != 0 ||
			report[1].FollowUps != 1 || report[1].Restart != nil {
			t.Fatalf("upgrade before the batch = %+v", report)
		}
	})
	t.Run("Should continue one session once after two boots following an operator stop (IT-006)", func(t *testing.T) {
		root := t.TempDir()
		restartLabFixture(t, root)
		first, _ := startRestartLabDaemon(t, root, driver, cancelBeforeStop, "first")
		stopRestartLabDaemon(t, first)
		second, original := startRestartLabDaemon(t, root, driver, "stop", "second")
		stopRestartLabDaemon(t, second)
		if len(original) != 5 || original[1].Continuations != 0 || original[1].Restart == nil ||
			original[1].Restart.Reason != "operator_stop" {
			t.Fatalf("stop was lost: %+v", original)
		}
		third, report := startRestartLabDaemon(t, root, driver, "stop", "continue")
		stopRestartLabDaemon(t, third)
		if len(report) != 5 || !report[1].Finished || report[1].Continuations != 1 || report[0].Continuations != 0 {
			t.Fatalf("manual continuation = %+v", report)
		}
	})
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
			{Name: "open-terminal", Match: acpmock.TurnMatch{UserText: "open a background terminal"},
				Steps: []acpmock.Step{
					{Kind: acpmock.StepKindCommand, Command: "cat", LeaveRunning: true},
					{Kind: acpmock.StepKindAssistant, Text: "Terminal started."},
				}},
			{Name: "answer-restart", Match: acpmock.TurnMatch{RawUserTextContains: "The operator answered: BRL"},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "The refund uses BRL."}}},
			{Name: "inspect", Match: acpmock.TurnMatch{UserTextContains: "inspect restart changes"},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Inspected."}}},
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
			{
				Name:  "replacement",
				Match: acpmock.TurnMatch{UserTextContains: "The daemon restart interrupted an earlier turn."},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Queued work finished."}},
			},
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
	return bootRestartLabWithPolicy(t, root, driver, gate, true, "")
}

func bootRestartLabWithPolicy(
	t *testing.T,
	root, driver string,
	gate *restartLabTerminalGate,
	autoContinue bool,
	executable string,
) *Daemon {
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
			cfg.Session.Restart.AutoContinue = autoContinue
			cfg.Daemon.ShutdownGrace = time.Millisecond
			if executable == "" {
				cfg.Session.Stop.CooperativeGrace = 100 * time.Millisecond
			} else {
				cfg.Session.Stop = compozyconfig.DefaultSessionStopConfig()
			}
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
	if executable != "" {
		d.executable = func() (string, error) { return executable, nil }
	}
	if stage := os.Getenv("COMPOZY_TEST_NOTE_KILL"); stage != "" {
		factory := d.newSessionManager
		d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
			deps.SessionInputQueue = &restartNoteCrashGate{
				GlobalDB: deps.SessionInputQueue.(*globaldb.GlobalDB),
				stage:    stage,
			}
			return factory(ctx, deps)
		}
	}
	if os.Getenv("COMPOZY_RESTART_PHASE") == "drain" {
		factory := d.udsFactory
		d.udsFactory = func(ctx context.Context, deps RuntimeDeps) (Server, error) {
			if err := d.Drain(ctx); err != nil {
				return nil, err
			}
			return factory(ctx, deps)
		}
	}
	var releaseUpgrade chan struct{}
	if phase := os.Getenv(
		"COMPOZY_RESTART_PHASE",
	); phase == "claim" || phase == "replace" || phase == "upgrade" ||
		phase == "upgrade-auto" {
		if phase == "upgrade" {
			releaseUpgrade = make(chan struct{})
			defer close(releaseUpgrade)
		}
		factory := d.newSessionManager
		d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
			db, ok := deps.SessionInputQueue.(*globaldb.GlobalDB)
			if !ok {
				return nil, fmt.Errorf("unexpected queue store %T", deps.SessionInputQueue)
			}
			if phase == "upgrade" {
				deps.SessionInputQueue = &restartUpgradeGate{GlobalDB: db, release: releaseUpgrade}
				return factory(ctx, deps)
			}
			claim := &restartClaimGate{GlobalDB: db, ready: filepath.Join(root, "claim.json")}
			if phase == "upgrade-auto" {
				deps.SessionInputQueue = claim
				manager, err := factory(ctx, deps)
				if err != nil {
					return nil, err
				}
				claim.before = func(ctx context.Context, id string) error {
					info, err := manager.Status(ctx, id)
					if err != nil {
						return err
					}
					if info.Restart == nil || info.Restart.TurnID == "" ||
						info.Restart.State != session.RestartStateContinuing {
						return fmt.Errorf("upgrade lost the turn during admission: %+v", info.Restart)
					}
					return nil
				}
				return manager, nil
			}
			if phase == "replace" {
				claim.replace = func(ctx context.Context, id string) error {
					_, err := d.sessions.SendPrompt(ctx, id, session.SendPromptOpts{
						Caller: session.PromptCaller{Kind: "human"}, Message: "Use the new instructions.",
						MessageID: "replacement", IdempotencyKey: "replacement", Mode: session.BusyInputModeQueue,
					})
					return err
				}
			}
			deps.SessionInputQueue = claim
			return factory(ctx, deps)
		}
	}
	if gate != nil {
		factory := d.newSessionManager
		d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
			gate.EventHooks = deps.Hooks.Events
			deps.Hooks.Events = gate
			return factory(ctx, deps)
		}
	}
	bootCtx, cancelBoot := context.WithCancel(t.Context())
	t.Cleanup(cancelBoot)
	deadline := time.AfterFunc(time.Minute, cancelBoot)
	started := time.Now()
	err = d.boot(bootCtx)
	deadline.Stop()
	t.Logf("Restart lab boot took %s", time.Since(started))
	if err != nil {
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
	if releaseUpgrade != nil {
		checkRestartLabUpgrade(t, d)
	}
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
		if mode == forcedStopBeforeCapture {
			startForcedStopTerminals(t, d, workspace.ID, filepath.Join(root, "project"))
		}
		if mode == cancelBeforeStop {
			cancelRestartLabSession(t, d, workspace.ID)
		}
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
				var cwd string
				if target := filepath.Join(root, "project", "target"); i == 1 {
					if _, statErr := os.Stat(target); statErr == nil {
						cwd = target
					}
				}
				active, err = d.sessions.Create(t.Context(), new(session.CreateOpts{
					AgentName: "restart-lab", Workspace: workspace.ID, Type: session.SessionTypeUser, CWD: cwd,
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
	if phase == "continue" || phase == "replace" || phase == "repair" {
		continueRestartLabTurn(t, d, root, phase)
	}
	report := awaitRestartLabReport(t, d, phase)
	if mode == "question" {
		openRestartLabQuestion(t, d, report[0].ID, time.Minute)
		active, ok := d.sessions.(*session.Manager).Get(report[0].ID)
		if !ok {
			t.Fatal("missing active session")
		}
		_, err := d.registry.(*globaldb.GlobalDB).CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			SessionID:         active.ID,
			TurnID:            active.CurrentTurnID(),
			InteractionID:     "refund-write",
			ProviderRequestID: "refund-write",
			Title:             "Write refund",
			Kind:              store.PendingInteractionKindPermission,
			CreatedAt:         time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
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
	case "restart", "question":
		d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
			return restartProcessStub{pid: os.Getpid()}, nil
		}
		d.signalProcess = func(int, syscall.Signal) error { return nil }
		d.preflightReplacement = stubRestartPreflight(restartPreflightUnavailable)
		if _, err := d.RequestRestart(t.Context()); err != nil {
			t.Fatal(err)
		}
		// The signal stub cannot trigger Run. Shut down before the test context cancels the open question.
		if err := d.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	case "stop", cancelBeforeStop:
		release, err := HoldStopIntent(t.Context(), d.homePaths.DaemonInfo, d.info)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := release(); err != nil {
				t.Error(err)
			}
		}()
		if err := d.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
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
	d.operatorStop = !restart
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
				if phase == "upgrade-auto" && index == 1 && row.Type == events.SessionRestartAttempt {
					item.Starts++
				}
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
			settled := item.Finished
			if (phase == "replace" || phase == "upgrade") && index == 1 {
				settled = item.FollowUps == 1
			}
			if !item.Partial || (index >= 3 && prompting) ||
				(index < 3 && phase != "first" && info.State == session.StateActive && (!settled || prompting)) {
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

func cancelRestartLabSession(t *testing.T, d *Daemon, workspace string) {
	t.Helper()
	ctx := t.Context()
	active, err := d.sessions.Create(ctx, &session.CreateOpts{
		AgentName:        "restart-lab",
		Workspace:        workspace,
		Type:             session.SessionTypeUser,
		DesiredSessionID: canceledRestartSession,
	})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := d.sessions.Prompt(ctx, active.ID, "restart lab work")
	if err != nil {
		t.Fatal(err)
	}
	for event := range stream {
		if event.Type == acp.EventTypeAgentMessage {
			if err := d.sessions.(*session.Manager).Stop(ctx, active.ID); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal("the session ended before cancellation")
}

func checkRestartLabUpgrade(t *testing.T, d *Daemon) {
	t.Helper()
	const waiting, replaced = "sess-restart-lab-0", "sess-restart-lab-1"
	ctx := t.Context()
	db := d.registry.(*globaldb.GlobalDB)
	// Use the real interrupted event histories with the placeholders from the migration.
	result, err := db.DB().ExecContext(ctx, `UPDATE session_interruptions SET
 id = 'upgrade-' || session_id, turn_id = '', restart_id = '', state = 'unchecked', reason = ''
 WHERE session_id IN (?, ?) AND state = 'needs_you'`, waiting, replaced)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 2 {
		t.Fatalf("unchecked migration rows = %d, %v", n, err)
	}
	manager := d.sessions.(*session.Manager)
	wait, err := manager.WaitForBadge(ctx, session.WaitRequest{
		SessionID: waiting, Until: []session.Badge{session.BadgeIdle}, Timeout: time.Millisecond,
	})
	if err != nil || wait.Outcome != session.WaitResultTimeout {
		t.Fatalf("wait on interrupted session = %+v, %v", wait, err)
	}
	row, err := db.SessionInterruption(ctx, waiting, "")
	if err != nil || row == nil || row.State != "needs_you" || row.Reason != "operator_stop" {
		t.Fatalf("wait did not classify the interruption: %+v, %v", row, err)
	}
	row, err = db.SessionInterruption(ctx, replaced, "")
	if err != nil || row == nil || row.State != "unchecked" {
		t.Fatalf("wait checked an unrelated session: %+v, %v", row, err)
	}
	receipt, err := manager.SendPrompt(ctx, replaced, session.SendPromptOpts{
		Caller: session.PromptCaller{Kind: "human"}, Message: "Use the new instructions.",
		MessageID: "upgrade-message", IdempotencyKey: "upgrade-message", Mode: session.BusyInputModeQueue,
	})
	if err != nil || receipt.MessageID != "upgrade-message" {
		t.Fatalf("new message receipt = %+v, %v", receipt, err)
	}
	if receipt.Events != nil {
		for range receipt.Events {
		}
	}
	if turn, err := db.SupersededTurn(ctx, replaced); err != nil || turn == "" {
		t.Fatalf("missing superseded turn: %q, %v", turn, err)
	}
}

func continueRestartLabTurn(t *testing.T, d *Daemon, root, phase string) {
	t.Helper()
	const id = "sess-restart-lab-1"
	ctx := t.Context()
	if phase == "continue" {
		canceled, err := d.sessions.Status(ctx, canceledRestartSession)
		if err != nil || canceled.State != session.StateStopped || canceled.StopReason != store.StopUserCanceled ||
			canceled.Restart != nil || session.BadgeForInfo(canceled) != session.BadgeStopped {
			t.Fatalf("individual cancellation after two boots = %+v, %v", canceled, err)
		}
	}
	info, err := d.sessions.Status(ctx, id)
	if err != nil || info.Restart == nil {
		t.Fatalf("read interruption: %+v, %v", info, err)
	}
	if phase == "repair" {
		report := awaitRestartLabReport(t, d, phase)
		verifyRestartLabPublicState(t, d, report)
		if info.Restart.Reason != "directory_missing" || info.Restart.CanContinue ||
			info.Restart.MissingPath != filepath.Join(root, "project", "target") ||
			report[1].Restart == nil || report[1].Restart.MissingPath != info.Restart.MissingPath {
			t.Fatalf("missing directory = %+v", info.Restart)
		}
		scope := toolspkg.Scope{Operator: true, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID}
		for _, index := range []int{1, 4} {
			row := report[index]
			result, err := d.toolRegistry.Call(ctx, scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionStatus, Input: []byte(fmt.Sprintf(`{"session_id":%q}`, row.ID)),
			})
			if err != nil {
				t.Fatal(err)
			}
			var native compozycontract.SessionResponse
			if err := json.Unmarshal(result.Structured, &native); err != nil {
				t.Fatal(err)
			}
			if native.Session.ID != row.ID || string(native.Session.Badge) != row.Badge ||
				(index == 1 && (native.Session.Restart == nil || native.Session.Restart.Reason != info.Restart.Reason)) {
				t.Fatalf("native status = %+v, HTTP and UDS = %+v", native.Session, row)
			}
		}
		cwd := filepath.Join(root, "project", "target")
		if err := os.Rename(cwd+".missing", cwd); err != nil {
			t.Fatal(err)
		}
		restored, err := d.sessions.Status(ctx, id)
		if err != nil || restored.Restart == nil || !restored.Restart.CanContinue ||
			restored.Restart.Reason != "" || restored.Restart.MissingPath != "" {
			t.Fatalf("restored directory = %+v, %v", restored, err)
		}
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}
	defer client.CloseIdleConnections()
	harness := e2etest.RuntimeHarness{
		HTTPBaseURL: fmt.Sprintf("http://%s:%d", d.config.HTTP.Host, d.config.HTTP.Port), HTTPClient: client,
	}
	req := compozycontract.ContinueInterruptedRequest{InterruptionID: info.Restart.InterruptionID}
	var result compozycontract.ContinueInterruptedResponse
	requests := 2
	if phase == "replace" {
		requests = 1
	}
	for range requests {
		err := harness.HTTPJSON(ctx, http.MethodPost, "/api/sessions/"+id+"/continue-interrupted", req, &result)
		if err != nil || result.SessionID != id || result.Status != "continuing" {
			t.Fatalf("Continue = %+v, %v", result, err)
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
			native := compactSession(&got)
			if (got.Restart == nil) != (info.Restart == nil) ||
				(info.Restart != nil && (native.Restart == nil || native.Restart.State != info.Restart.State || native.Restart.Reason != info.Restart.Reason || native.Restart.InterruptionID != info.Restart.InterruptionID)) {
				t.Fatalf("IT-003: restart status differs for %s: %+v vs %+v", item.ID, got.Restart, info.Restart)
			}
			item.Restart = got.Restart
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

func TestDaemonRestartResumesOperatorTurnExtraction(t *testing.T) {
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

type restartTerminalWorkspace struct{ root string }

func (w restartTerminalWorkspace) Resolve(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{ID: id, WorkspaceID: id, RootDir: w.root}, nil
}

func (w restartTerminalWorkspace) AuthorizeTerminalExec(
	_ context.Context,
	req terminalpkg.ExecRequest,
	_ terminalpkg.CommandClassification,
) (string, error) {
	if req.Worktree != "tree" || req.Cwd != w.root {
		return "", terminalpkg.ErrPolicyDenied
	}
	return "approved_once", nil
}

func (w restartTerminalWorkspace) manager(
	t *testing.T,
	records terminalpkg.RecordStore,
	options ...terminalpkg.Option,
) *terminalpkg.Service {
	t.Helper()
	base := []terminalpkg.Option{
		terminalpkg.WithWorkspaceResolver(w), terminalpkg.WithRecordStore(records),
		terminalpkg.WithJournal(nativeTerminalJournalStub{}), terminalpkg.WithExecAuthorizer(w),
		terminalpkg.WithWorktreeRootResolver(func(_ context.Context, ws, profile, ref string) (string, func(), error) {
			if ws != bridgeTestWorkspace || profile != store.DefaultProfileID || ref != "tree" {
				return "", nil, terminalpkg.ErrWorktreeNotFound
			}
			return w.root, func() {}, nil
		}),
	}
	manager, err := terminalpkg.NewManager(append(base, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.RecoverRecords(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := manager.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return manager
}

func restartTerminalWindow(t *testing.T, manager *terminalpkg.Service, id terminalpkg.ID) *windowmanager.Manager {
	t.Helper()
	windows := newBridgeTestManager(t, windowmanager.NewMemoryRepository())
	attachRestartWindows(t, manager, windows)
	snapshot, err := windows.Snapshot(t.Context(), bridgeTestWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	_, err = windows.Execute(t.Context(), windowmanager.CommandRequest{
		WorkspaceID: bridgeTestWorkspace, ExpectedRevision: snapshot.Revision,
		Actor: windowmanager.Actor{Kind: "system", ID: "test"},
		Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
			App:         "terminal",
			InstanceKey: new(string(id)),
			Route: windowmanager.RouteIntent{
				Pathname: "/terminal/" + string(id),
				Search:   windowmanager.RouteSearch{},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return windows
}

func attachRestartWindows(t *testing.T, m *terminalpkg.Service, windows *windowmanager.Manager) {
	t.Helper()
	worker := attachTerminalWindowBridge(
		t.Context(),
		m,
		&staticWindowManagerProvider{manager: windows},
		discardLogger(),
	)
	t.Cleanup(func() {
		if err := stopOwnedWorker(context.Background(), "restart windows", worker); err != nil {
			t.Error(err)
		}
	})
}

func waitForRestartOutput(t *testing.T, handle terminalpkg.Handle, pattern string) {
	t.Helper()
	result, err := handle.Wait(
		t.Context(),
		terminalpkg.WaitCondition{Until: "match", Pattern: pattern, TimeoutMs: 5000},
	)
	if err != nil || result.Reason != "match" {
		t.Fatalf("terminal output = %v, %v", result, err)
	}
}

func TestTerminalRestartContinuity(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix shell jobs")
	}
	operator := terminalpkg.Actor{Kind: terminalpkg.ActorKindHuman, ID: "operator", ProfileID: store.DefaultProfileID}
	t.Run("Should keep PTY and pipe output until dismissal [IT-010, IT-014]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openDaemonTestGlobalDB(t)
		ws := restartTerminalWorkspace{root: t.TempDir()}
		before := ws.manager(t, db)
		shell, err := before.Open(ctx, terminalpkg.OpenRequest{WS: bridgeTestWorkspace, Actor: operator, Shell: "sh"})
		if err != nil {
			t.Fatal(err)
		}
		windows := restartTerminalWindow(t, before, shell.Info().ID)
		original, err := windows.Snapshot(ctx, bridgeTestWorkspace)
		if err != nil {
			t.Fatal(err)
		}
		if err := shell.Write(ctx, operator, []byte("printf 'pty-ready\\n'\r")); err != nil {
			t.Fatal(err)
		}
		waitForRestartOutput(t, shell, "pty-ready")
		pipe, err := before.OpenPipe(
			ctx,
			terminalpkg.PipeRequest{
				WS:    bridgeTestWorkspace,
				Actor: operator,
				Argv:  []string{"sh", "-c", "echo pipe-ready; exec sleep 30"},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		waitForRestartOutput(t, pipe, "pipe-ready")
		before.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
		if err := before.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		after := ws.manager(t, db)
		attachRestartWindows(t, after, windows)
		for id, marker := range map[terminalpkg.ID]string{shell.Info().ID: "pty-ready", pipe.Info().ID: "pipe-ready"} {
			handle, err := after.Handle(ctx, bridgeTestWorkspace, operator.ProfileID, id)
			if err != nil {
				t.Fatal(err)
			}
			info := handle.Info()
			if info.Ended == nil || info.Ended.Reason != "daemon_restarted" || info.Ended.Output != "saved" {
				t.Fatalf("ended=%+v", info.Ended)
			}
			output, err := handle.Screen(ctx, terminalpkg.ReadOptions{View: "tail"})
			if err != nil || !output.Ended || !output.Untrusted || !strings.Contains(output.Content, marker) {
				t.Fatalf("saved output=%v, %v", output, err)
			}
		}
		kept, err := windows.Snapshot(ctx, bridgeTestWorkspace)
		if err != nil || len(kept.Windows) != 1 || kept.Revision != original.Revision {
			t.Fatalf("window changed after shutdown: %v", err)
		}
		ref := terminalpkg.RunRef{
			ID:          shell.Info().ID,
			WorkspaceID: bridgeTestWorkspace,
			ProfileID:   operator.ProfileID,
			Run:         1,
		}
		if err := after.Dismiss(ctx, ref, operator); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ReadTerminalOutput(ctx, ref); !errors.Is(err, terminalpkg.ErrNotFound) {
			t.Fatalf("dismissed output: %v", err)
		}
		if _, err := after.Handle(
			ctx,
			ref.WorkspaceID,
			ref.ProfileID,
			ref.ID,
		); !errors.Is(
			err,
			terminalpkg.ErrNotFound,
		) {
			t.Fatalf("dismissed handle: %v", err)
		}
		snapshot, err := windows.Snapshot(ctx, bridgeTestWorkspace)
		if err != nil || len(snapshot.Windows) != 0 {
			t.Fatalf("dismissed window=%v, %v", snapshot.Windows, err)
		}
	})
	t.Run("Should bound slow output writes while processes ignore hangup [IT-013]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openDaemonTestGlobalDB(t)
		slow := slowTerminalTails{RecordStore: db}
		manager := restartTerminalWorkspace{root: t.TempDir()}.manager(t, slow)
		for range 10 {
			h, err := manager.OpenPipe(
				ctx,
				terminalpkg.PipeRequest{
					WS:    bridgeTestWorkspace,
					Actor: operator,
					Argv:  []string{"sh", "-c", "trap '' HUP TERM; echo ready; exec sleep 30"},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			waitForRestartOutput(t, h, "ready")
		}
		start := time.Now()
		manager.CaptureRestart(ctx, terminalpkg.SystemStopped)
		if time.Since(start) > time.Second {
			t.Fatal("tail writes exceeded the shared deadline")
		}
		stop, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := manager.Shutdown(stop); err != nil {
			t.Fatal(err)
		}
		rows, err := db.ListEndedTerminalRecords(
			ctx,
			terminalpkg.RecordScope{WorkspaceID: bridgeTestWorkspace, ProfileID: operator.ProfileID},
		)
		if err != nil || len(rows) != 10 {
			t.Fatalf("records=%d, %v", len(rows), err)
		}
		for _, row := range rows {
			if row.OutputState != "not_saved" {
				t.Fatalf("late write=%s", row.OutputState)
			}
		}
	})
}

type slowTerminalTails struct{ terminalpkg.RecordStore }

func (slowTerminalTails) SaveTerminalOutputTail(
	ctx context.Context,
	_ terminalpkg.RunRef,
	_ terminalpkg.OutputTail,
) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestTerminalCrashBoundaries(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix process termination")
	}
	const crashEnv = "COMPOZY_TEST_TERMINAL_CRASH_PATH"
	if path := os.Getenv(crashEnv); path != "" {
		db, err := openDaemonTestGlobalDBAtPath(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		record := terminalpkg.Record{
			ID:          "term-00000000abcd",
			Run:         1,
			WorkspaceID: bridgeTestWorkspace,
			ProfileID:   store.DefaultProfileID,
			InstanceID:  "crashing",
			Mode:        terminalpkg.ModePipe,
			OwnerKind:   "operator",
			StartedAt:   time.Now(),
			SeqLimit:    terminalpkg.SequenceBlock,
		}
		if err := db.ReserveTerminalRun(t.Context(), record); err != nil {
			t.Fatal(err)
		}
		stage := os.Getenv("COMPOZY_TEST_TERMINAL_CRASH_STAGE")
		if stage != "reserved" {
			cmd := exec.CommandContext(t.Context(), "sh", "-c", "echo started >> starts")
			cmd.Dir = filepath.Dir(path)
			cmd.Env = append(os.Environ(), "COMPOZY_TERMINAL_RUN=term-00000000abcd:1")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if stage == "live" {
				ok, err := db.AdvanceTerminalRun(
					t.Context(),
					record.RunRef,
					terminalpkg.Launching,
					terminalpkg.Live,
					terminalpkg.RunChange{PID: cmd.Process.Pid, ProcessStartedAt: time.Now()},
				)
				if err != nil || !ok {
					t.Fatalf("activation=%v, %v", ok, err)
				}
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
		}
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal(self.Kill())
	}
	for _, stage := range []string{"reserved", "started", "live"} {
		t.Run("Should recover one ended record after SIGKILL at "+stage+" [IT-011]", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, store.GlobalDatabaseName)
			cloneDaemonTestStoreSeed(t, path)
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, binary, "-test.run=^TestTerminalCrashBoundaries$")
			child.Env = append(os.Environ(), crashEnv+"="+path, "COMPOZY_TEST_TERMINAL_CRASH_STAGE="+stage)
			out, err := child.CombinedOutput()
			if err == nil || ctx.Err() != nil || child.ProcessState == nil || child.ProcessState.ExitCode() != -1 {
				t.Fatalf("child exit=%v, %s", err, out)
			}
			db, err := openDaemonTestGlobalDBAtPath(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			manager := restartTerminalWorkspace{root: root}.manager(t, db)
			rows, err := manager.List(ctx, bridgeTestWorkspace, store.ReadScope{ProfileID: store.DefaultProfileID})
			if err != nil || len(rows) != 1 || rows[0].Ended == nil || rows[0].Ended.Output != "not_saved" ||
				rows[0].Ended.Reason != "daemon_crashed" ||
				len(manager.LiveTerminals()) != 0 {
				t.Fatalf("recovery=%+v, %v", rows, err)
			}
			starts, err := os.ReadFile(filepath.Join(root, "starts"))
			if stage == "reserved" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("reservation started a process: %v", err)
				}
			} else if err != nil || string(starts) != "started\n" {
				t.Fatalf("process starts: %q, %v", starts, err)
			}
		})
	}
}

type restartCredentialApproval struct {
	terminalpkg.CredentialLeaser
	requests int
}

func (a *restartCredentialApproval) ResolveUse(
	_ context.Context,
	_ credential.Caller,
	_ credential.Destination,
	fields []credential.FieldBinding,
) (credential.Use, []credential.Field, credential.Prompt, error) {
	if len(fields) == 1 && fields[0].Env == "API_KEY" {
		a.requests++
	}
	return credential.Use{}, nil, credential.Prompt{}, credential.ErrApprovalRequired
}

func TestTerminalRunAgain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix shell commands")
	}
	for _, tc := range []struct {
		name                                    string
		stopActor, stopDetail                   string
		grant, revoke, deleted, archived, ended bool
	}{
		{name: "Should use the original grant for one of two operator clicks after restart", grant: true},
		{name: "Should wait for approval without consuming the saved run"},
		{name: "Should request new access after revocation", grant: true, revoke: true},
		{
			name: "Should request new access after an explicit daemon stop", grant: true,
			stopActor: "daemon", stopDetail: "daemon stopped by user",
		},
		{name: "Should refuse a deleted credential owner", deleted: true},
		{name: "Should refuse an archived credential owner", archived: true},
		{
			name: "Should refuse an operator session stop", ended: true,
			stopActor: "human", stopDetail: "daemon stopped by user",
		},
		{name: "Should refuse another daemon stop reason", stopActor: "daemon", stopDetail: "spawn_reaper", ended: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a := newTerminalApprovals(t, t.TempDir(), bridgeTestWorkspace, &credentialProbe{root: root}, nil)
			const script = `test -n "$KEY" && echo started >> starts; exec sleep 30`
			fields := []credential.FieldBinding{{Ref: "op://Agents/Demo/key", Env: "KEY"}}
			dest := credential.Destination{
				Command: &credential.Command{Command: "sh", Args: []string{"-c", script}, Cwd: root},
			}
			var grant credential.Grant
			if tc.grant {
				grant = a.approve(t, a.request(t, dest, fields), credential.ScopeSession)
			}
			row := terminalpkg.Record{
				ID: "term-000000000009", WorkspaceID: bridgeTestWorkspace,
				ProfileID: a.caller.ProfileID, Run: 1,
				SessionID: a.caller.SessionID, HomeSessionID: a.caller.SessionID, OwnerRef: a.caller.SessionID,
				OwnerKind: "session", Cwd: root, WorktreeID: "tree", Mode: terminalpkg.ModePipe,
				InstanceID: "before", StartedAt: a.now(), SeqLimit: terminalpkg.SequenceBlock,
			}
			recipe, err := json.Marshal(map[string]any{"argv": []string{"sh", "-c", script}, "credentials": fields})
			if err != nil {
				t.Fatal(err)
			}
			row.LaunchJSON = string(recipe)
			if err := a.db.ReserveTerminalRun(ctx, row); err != nil {
				t.Fatal(err)
			}
			ws := restartTerminalWorkspace{root: root}
			stop := store.StopShutdown
			if tc.stopActor != "" {
				stop = store.StopUserCanceled
			}
			if _, err := a.db.DB().ExecContext(ctx, `UPDATE sessions
				SET state='stopped', stop_reason=?, stop_actor=?, stop_detail=? WHERE id=?`,
				stop, tc.stopActor, tc.stopDetail, row.SessionID); err != nil {
				t.Fatal(err)
			}
			_, _, _, err = a.engine.ResolveUse(ctx, a.caller, dest, fields)
			if !errors.Is(err, credential.ErrSessionRequired) {
				t.Fatalf("ordinary credential use with a stopped owner = %v", err)
			}
			available := !tc.deleted && !tc.archived && !tc.ended
			options := []terminalpkg.Option{
				restartCommandPolicy(),
				terminalpkg.WithCredentialLeaser(a.engine),
				// An unbound bridge rejects any extra command permission request.
				terminalpkg.WithExecAuthorizer(newTerminalPermissionBridge()),
			}
			starter := &missingRestartExecutable{failures: 1}
			if !available {
				// A rejected click must not reach the process starter.
				options = append(options, terminalpkg.WithPTY(starter))
			}
			m := ws.manager(t, a.db, options...)
			opened := make(chan terminalpkg.Actor, 2)
			m.Observe(func(_ context.Context, event terminalpkg.Event) {
				if event.Kind == terminalpkg.EventKindOpened {
					opened <- event.Actor
				}
			})
			if tc.revoke {
				if err := a.engine.Revoke(ctx, a.actor, grant.GrantID); err != nil {
					t.Fatal(err)
				}
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{TransportName: "httpapi", Terminal: m})
			router := gin.New()
			router.POST("/api/workspaces/:workspace_id/terminals/:id/run-again", handlers.RunTerminalAgain)
			click := func() *httptest.ResponseRecorder {
				response := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(ctx, http.MethodPost,
					"/api/workspaces/workspace-a/terminals/term-000000000009/run-again", strings.NewReader(`{"run":1}`))
				req.Header.Set("Content-Type", "application/json")
				router.ServeHTTP(response, req)
				return response
			}
			if tc.deleted {
				if _, err := m.Get(ctx, row.WorkspaceID, row.ProfileID, row.ID); err != nil {
					t.Fatalf("terminal before session deletion: %v", err)
				}
				if err := a.db.DeleteSession(ctx, a.caller.SessionID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.archived {
				if _, err := a.db.SetSessionArchived(ctx, row.WorkspaceID, row.SessionID, true); err != nil {
					t.Fatal(err)
				}
			}
			info, readErr := m.Get(ctx, row.WorkspaceID, row.ProfileID, row.ID)
			list, listErr := m.List(ctx, row.WorkspaceID, store.ReadScope{ProfileID: row.ProfileID})
			stage := "planned"
			if tc.stopActor == "daemon" && available {
				stage = store.RestartOperatorStop
			}
			policy := restartCommandReport(t, a.db, row.ID, stage)
			d := &Daemon{}
			d.registry = a.db
			scope := toolspkg.Scope{Operator: true, ProfileID: row.ProfileID}
			report, err := d.RestartReport(ctx, scope, policy.RestartID, 20, "")
			if tc.deleted {
				if !errors.Is(readErr, terminalpkg.ErrNotFound) || info != nil {
					t.Fatalf("terminal after session deletion: %v, %v", info, readErr)
				}
				if listErr != nil || len(list) != 0 {
					t.Fatalf("terminal list after session deletion: %v, %v", list, listErr)
				}
				// A report entry written after deletion has no run or action.
				if err != nil || len(report.Items) != 1 || report.Items[0].ID != string(row.ID) ||
					report.Items[0].Run != 0 || report.Items[0].CanRunAgain != nil {
					t.Fatalf("restart report after session deletion: %v, %v", report, err)
				}
				response := click()
				if response.Code != http.StatusNotFound || starter.failures != 1 || len(m.LiveTerminals()) != 0 {
					t.Fatalf("deleted owner returned HTTP %d, start attempts = %d", response.Code, 1-starter.failures)
				}
				return
			}
			reason := ""
			if !available {
				reason = credential.ErrOwnerUnavailable.Code
			}
			if readErr != nil || info == nil || info.Ended == nil || info.Ended.CanRunAgain != available ||
				info.Ended.NotRunnableReason != reason {
				t.Fatalf("credential owner on read: %v, %v", info, readErr)
			}
			if listErr != nil || len(list) != 1 || list[0].Ended == nil || list[0].Ended.CanRunAgain != available ||
				list[0].Ended.NotRunnableReason != reason {
				t.Fatalf("credential owner in list: %v, %v", list, listErr)
			}
			if err != nil || len(report.Items) != 1 || report.Items[0].CanRunAgain == nil ||
				*report.Items[0].CanRunAgain != available || report.Items[0].Reason != reason {
				t.Fatalf("credential owner in report: %v, %v", report, err)
			}
			if !available {
				response := click()
				if response.Code != http.StatusConflict ||
					!strings.Contains(response.Body.String(), credential.ErrOwnerUnavailable.Code) ||
					starter.failures != 1 || len(m.LiveTerminals()) != 0 {
					t.Fatalf(
						"unavailable owner returned HTTP %d, start attempts = %d",
						response.Code,
						1-starter.failures,
					)
				}
				return
			}
			if stage == store.RestartOperatorStop {
				a.history(t, grant, credential.GrantEnded, 0)
			}
			needsApproval := !tc.grant || tc.revoke || stage == store.RestartOperatorStop
			if needsApproval {
				for range 2 {
					response := click()
					assertTerminalCredentialAbsent(t, "approval response", response.Body.Bytes())
					if response.Code != http.StatusForbidden ||
						!strings.Contains(response.Body.String(), credential.ErrApprovalPending.Code) ||
						len(m.LiveTerminals()) != 0 {
						t.Fatalf("pending request returned HTTP %d", response.Code)
					}
				}
				pending, _, err := a.engine.List(
					ctx,
					credential.Filter{Session: row.SessionID, Profile: row.ProfileID, Limit: 10},
				)
				if err != nil || len(pending) != 1 || pending[0].WorkspaceID != row.WorkspaceID {
					t.Fatalf("pending credential requests = %d, %v", len(pending), err)
				}
				grant = a.approve(t, pending[0], credential.ScopeSession)
				decided, err := a.engine.Read(ctx, pending[0].RequestID, a.caller)
				if err != nil || decided.WakeState != credential.WakeNone || len(m.LiveTerminals()) != 0 {
					t.Fatalf("operator approval caused a wake or a launch: %q, %v", decided.WakeState, err)
				}
			}
			responses := make(chan *httptest.ResponseRecorder, 2)
			for range 2 {
				go func() { responses <- click() }()
			}
			first, second := <-responses, <-responses
			if second.Code == http.StatusOK {
				first, second = second, first
			}
			assertTerminalCredentialAbsent(t, "success", first.Body.Bytes())
			assertTerminalCredentialAbsent(t, "conflict", second.Body.Bytes())
			if first.Code != http.StatusOK || second.Code != http.StatusConflict ||
				!strings.Contains(first.Body.String(), `"run":2`) ||
				!strings.Contains(second.Body.String(), "terminal_run_changed") ||
				len(opened) != 1 {
				t.Fatalf("two clicks returned HTTP %d and %d, starts = %d", first.Code, second.Code, len(opened))
			}
			if actor := <-opened; actor.Kind != terminalpkg.ActorKindHuman || actor.ID != terminalpkg.OperatorActorID ||
				actor.SessionID != "" {
				t.Fatal("the saved credential owner replaced the operator")
			}
			testutil.Eventually(t, "one process received the credential", 5*time.Second, func() bool {
				data, err := os.ReadFile(filepath.Join(root, "starts"))
				return err == nil && string(data) == "started\n"
			})
			row.Run++
			saved, err := a.db.GetTerminalLaunch(ctx, row.RunRef)
			if err != nil {
				t.Fatal(err)
			}
			assertTerminalCredentialAbsent(t, "saved command", []byte(saved))
			if use := a.history(t, grant, credential.GrantActive, 1)[0]; use.Result != string(credential.Delivered) ||
				use.SessionID != row.SessionID || use.TerminalID != string(row.ID) {
				t.Fatal("credential history does not match the original session and terminal")
			}
			if !needsApproval {
				operator := terminalpkg.Actor{
					Kind:      terminalpkg.ActorKindHuman,
					ID:        terminalpkg.OperatorActorID,
					ProfileID: row.ProfileID,
				}
				if _, err := m.SetRestartable(ctx, row.RunRef, operator, true); err != nil {
					t.Fatal(err)
				}
				m.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
				if err := m.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
				after := ws.manager(t, a.db, restartCommandPolicy(), terminalpkg.WithCredentialLeaser(a.engine))
				ready := make(chan struct{})
				close(ready)
				if err := after.StartRelaunch(ctx, ready, terminalpkg.RelaunchBoot{}); err != nil {
					t.Fatal(err)
				}
				testutil.Eventually(t, "automatic start with the owner at rest", 10*time.Second, func() bool {
					data, err := os.ReadFile(filepath.Join(root, "starts"))
					return err == nil && string(data) == "started\nstarted\n" && len(after.LiveTerminals()) == 1
				})
				a.history(t, grant, credential.GrantActive, 2)
			}
		})
	}
	t.Run(
		"Should preserve the worktree through HTTP and native calls and request fresh access [IT-012]",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ws := restartTerminalWorkspace{root: root}
			db := newTerminalApprovals(t, t.TempDir(), bridgeTestWorkspace, &credentialProbe{root: root}, nil).db
			scope := toolspkg.Scope{
				WorkspaceID: bridgeTestWorkspace,
				ProfileID:   store.DefaultProfileID,
				SessionID:   "session-a",
				AgentName:   "agent-a",
				RunID:       "run-a",
				Generation:  4,
			}
			for i := range 3 {
				r := terminalpkg.Record{
					ID:            terminalpkg.ID(fmt.Sprintf("term-%012d", i)),
					WorkspaceID:   bridgeTestWorkspace,
					ProfileID:     scope.ProfileID,
					Run:           1,
					Mode:          terminalpkg.ModePipe,
					InstanceID:    "before",
					WorktreeID:    "tree",
					Cwd:           root,
					OwnerKind:     "session",
					SessionID:     scope.SessionID,
					HomeSessionID: scope.SessionID,
					OwnerRef:      scope.SessionID,
					LaunchJSON:    `{"argv":["sh","-c","pwd; exec sleep 30"]}`,
					StartedAt:     time.Now(),
					SeqLimit:      terminalpkg.SequenceBlock,
				}
				if i == 2 {
					r.LaunchJSON = `{"argv":["echo"],"credentials":[{"Ref":"op://vault/item/password","Env":"API_KEY"}]}`
				}
				if err := db.ReserveTerminalRun(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			approval := &restartCredentialApproval{}
			m := ws.manager(t, db, terminalpkg.WithCredentialLeaser(approval))
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{TransportName: "udsapi", Terminal: m})
			router := gin.New()
			router.POST("/api/workspaces/:workspace_id/terminals/:id/run-again", handlers.RunTerminalAgain)
			response := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				ctx,
				http.MethodPost,
				"/api/workspaces/workspace-a/terminals/term-000000000000/run-again",
				strings.NewReader(`{"run":1}`),
			)
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, req)
			if response.Code != http.StatusOK {
				t.Fatalf("run again HTTP %d: %s", response.Code, response.Body)
			}
			native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
				Terminals: func() terminalpkg.Manager { return m },
				Sessions: &apitest.StubSessionManager{
					StatusFn: func(context.Context, string) (*session.Info, error) {
						return &session.Info{ID: scope.SessionID, AgentName: scope.AgentName, RuntimeGeneration: 4}, nil
					},
					ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
						return session.PromptRunIdentity{
							WorkspaceID: scope.WorkspaceID,
							ProfileID:   scope.ProfileID,
							SessionID:   scope.SessionID,
							RunID:       scope.RunID,
							Generation:  4,
						}, nil
					},
				},
			}}
			call := func(n int) error {
				_, err := native.terminalRunAgain(
					ctx,
					scope,
					toolspkg.CallRequest{
						ToolID:     toolspkg.ToolIDTerminalRunAgain,
						SessionID:  scope.SessionID,
						RunID:      scope.RunID,
						Generation: scope.Generation,
						AgentName:  scope.AgentName,
						Input:      []byte(fmt.Sprintf(`{"terminal_id":"term-%012d","run":1}`, n)),
					},
				)
				return err
			}
			// UT-013. Both requests name run 1. Only one may start a successor.
			results := make(chan error, 2)
			for range 2 {
				go func() { results <- call(1) }()
			}
			left, right := <-results, <-results
			if left == nil {
				left, right = right, left
			}
			failure, ok := errors.AsType[*toolspkg.ToolError](left)
			if right != nil || !ok || failure.Code != toolspkg.ErrorCode(terminalpkg.ErrorCodeRunChanged) ||
				len(m.LiveTerminals()) != 2 {
				t.Fatalf("concurrent run again: %v, %v", left, right)
			}
			for i := range 2 {
				id := terminalpkg.ID(fmt.Sprintf("term-%012d", i))
				info, err := m.Get(ctx, scope.WorkspaceID, scope.ProfileID, id)
				if err != nil || info.ID != id || info.Run != 2 || info.Cwd != root || info.Owner == nil ||
					info.Owner.SessionID != scope.SessionID {
					t.Fatalf("run=%+v, %v", info, err)
				}
				if _, err := m.Close(
					ctx,
					scope.WorkspaceID,
					id,
					terminalpkg.Actor{Kind: terminalpkg.ActorKindHuman, ProfileID: scope.ProfileID},
					terminalpkg.SignalHUP,
				); err == nil {
					t.Fatal("old client closed successor")
				}
			}
			if err := call(2); err == nil || approval.requests != 1 {
				t.Fatalf("credential requests=%d, err=%v", approval.requests, err)
			}
		},
	)
}

func TestScheduledRestartHandoff(t *testing.T) {
	t.Parallel()
	scope := toolspkg.Scope{Operator: true, AllProfiles: true}
	t.Run("Should keep waiting for a key after the final terminal snapshot (UT-043, IT-042)", func(t *testing.T) {
		t.Parallel()
		s, _ := newScheduleFixture(t)
		d, ctx := s.d, t.Context()
		ws := restartTerminalWorkspace{root: t.TempDir()}
		d.terminals = ws.manager(t, openDaemonTestGlobalDB(t))
		actor := terminalpkg.Actor{Kind: terminalpkg.ActorKindHuman, ID: "operator", ProfileID: store.DefaultProfileID}
		shell, err := d.terminals.Open(ctx, terminalpkg.OpenRequest{WS: bridgeTestWorkspace, Actor: actor, Shell: "sh"})
		if err != nil {
			t.Fatal(err)
		}
		d.pid = func() int { return 5151 }
		signals := 0
		d.signalProcess = func(int, syscall.Signal) error { signals++; return nil }
		req, err := d.ScheduleRestart(ctx, compozycontract.ScheduleRestartRequest{Action: "restart"}, scope)
		if err != nil {
			t.Fatal(err)
		}
		// liveTerminalImpact reads the clock after LiveTerminals copies the last snapshot.
		var typed bool
		d.preflightReplacement = func(context.Context, restartPreflightRequest) restartPreflightOutcome {
			d.now = func() time.Time {
				if !typed {
					typed = true
					if err := shell.Write(ctx, actor, []byte("x")); err != nil {
						t.Fatal(err)
					}
				}
				return time.Now().UTC()
			}
			return restartPreflightOutcome{status: restartPreflightPassed}
		}
		if err := s.tick(ctx, d.startedAt); err != nil {
			t.Fatal(err)
		}
		row, err := s.db.ReadScheduledRestart(ctx, req.ID)
		if err != nil || row == nil || row.State != scheduleWaiting || row.OperationID != "" ||
			!typed || signals != 0 || d.IsDraining() || d.restartInProgress() {
			t.Fatalf(
				"schedule = %+v, typed = %v, signals = %d, draining = %v, error = %v",
				row,
				typed,
				signals,
				d.IsDraining(),
				err,
			)
		}
		if _, err := newRestartStore(d.homePaths, d.now).Get(req.ID); !errors.Is(err, ErrRestartOperationNotFound) {
			t.Fatalf("restart journal after refused commit: %v", err)
		}
		d.preflightReplacement = nil
		resume := shell.Info().LastOperatorInputAt.Add(typingGrace)
		d.now = func() time.Time { return resume }
		if err := s.tick(ctx, d.startedAt); err != nil || signals != 1 {
			t.Fatalf("restart after the typing interval: signals = %d, error = %v", signals, err)
		}
	})

	t.Run("Should finish the turn before a single restart and follow the replacement (IT-041)", func(t *testing.T) {
		t.Parallel()
		s, sessions := newScheduleFixture(t)
		ctx := t.Context()
		sessions.infos = []*session.Info{{ID: "sess-test", Prompting: true}}
		s.d.pid = func() int { return 5151 }
		signals := 0
		s.d.signalProcess = func(int, syscall.Signal) error { signals++; return nil }
		req, err := s.d.ScheduleRestart(ctx, compozycontract.ScheduleRestartRequest{Action: "restart"}, scope)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.tick(ctx, s.d.startedAt); err != nil || signals != 0 || s.d.IsDraining() || len(req.WaitsFor) != 1 {
			t.Fatalf("busy = %+v, signals %d, %v", req, signals, err)
		}
		sessions.infos[0].Prompting = false
		if err := s.tick(ctx, s.d.startedAt); err != nil || signals != 1 || !s.d.IsDraining() {
			t.Fatalf("idle signals = %d, %v", signals, err)
		}
		journal := newRestartStore(s.d.homePaths, s.d.now)
		op, err := journal.Get(req.ID)
		if err != nil || op.CorrelationID != req.ID || op.Status != RestartStatusStopping {
			t.Fatalf("accepted = %+v, %v", op, err)
		}
		for _, status := range []RestartStatus{RestartStatusWaitingRelease, RestartStatusStarting} {
			if _, err := journal.Transition(op.OperationID, restartTransition{status: status}); err != nil {
				t.Fatal(err)
			}
		}
		next := newTestDaemon(t, s.d.homePaths, &s.d.config)
		getenv := next.getenv
		next.getenv = func(key string) string {
			if key == RestartOperationEnvKey {
				return op.OperationID
			}
			return getenv(key)
		}
		next.pid = func() int { return 9393 }
		next.processStartedAt = func(int) (time.Time, error) { return time.Now().UTC(), nil }
		if err := next.boot(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := next.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service, err := next.scheduler()
		if err != nil {
			t.Fatal(err)
		}
		row, err := service.db.ReadScheduledRestart(ctx, req.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.State == "applying" {
			if err := service.followRestart(ctx, row); err != nil && !errors.Is(err, core.ErrScheduleChanged) {
				t.Fatal(err)
			}
		}
		end, err := next.ScheduledRestart(ctx, req.ID, scope)
		if err != nil || end.State != "applied" || signals != 1 || sessions.infos[0].Prompting {
			t.Fatalf("replacement = %+v, %v", end, err)
		}
	})
	for _, mode := range []string{"new turn", "in flight", "forced undrain", "operator drain", "preflight failure", "restart now", "cancel"} {
		t.Run("Should fence the stop at "+mode+" (IT-042, IT-044)", func(t *testing.T) {
			t.Parallel()
			s, sessions := newScheduleFixture(t)
			ctx := t.Context()
			d := s.d
			d.pid = func() int { return 5151 }
			signals := 0
			d.signalProcess = func(int, syscall.Signal) error { signals++; return nil }
			sessions.infos = []*session.Info{{ID: "s", Prompting: mode == "restart now"}}
			req, err := d.ScheduleRestart(ctx, compozycontract.ScheduleRestartRequest{Action: "restart"}, scope)
			if err != nil {
				t.Fatal(err)
			}
			answer := func(value compozycontract.RestartAnswer) {
				if _, err := d.AnswerScheduledRestart(
					ctx,
					req.ID,
					compozycontract.ScheduledRestartAnswer{Answer: value, Revision: req.Revision},
					scope,
				); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "restart now" {
				answer("restart_now")
			}
			d.preflightReplacement = func(context.Context, restartPreflightRequest) restartPreflightOutcome {
				if !d.IsDraining() {
					t.Fatal("preflight with open admission")
				}
				switch mode {
				case "forced undrain":
					if err := d.Undrain(ctx); err != nil {
						t.Fatal(err)
					}
					sessions.infos[0].Prompting = true
				case "new turn":
					sessions.infos[0].Prompting = true
				case "in flight":
					t.Cleanup(admission.Track(&d.admission))
				case "operator drain":
					if err := d.Drain(ctx); err != nil {
						t.Fatal(err)
					}
				case "cancel":
					answer("cancel")
				case "preflight failure":
					return restartPreflightOutcome{status: restartPreflightFailed, reason: "invalid settings"}
				}
				return restartPreflightOutcome{status: restartPreflightPassed}
			}
			if err := s.tick(ctx, d.startedAt); err != nil {
				t.Fatal(err)
			}
			row, err := s.db.ReadScheduledRestart(ctx, req.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "restart now" {
				if signals != 1 || !d.IsDraining() || row.State != "applying" ||
					!errors.Is(d.Undrain(ctx), admission.ErrCommitted) {
					t.Fatalf("immediate = %+v, signals %d", row, signals)
				}
				return
			}
			want := "waiting"
			if mode == "cancel" {
				want = "canceled"
			}
			if mode == "preflight failure" {
				want = "failed"
				if row.Failure != "preflight_failed" {
					t.Fatalf("failure = %s", row.Failure)
				}
			}
			if signals != 0 || d.IsDraining() != (mode == "operator drain") || row.State != want {
				t.Fatalf("schedule = %+v, signals %d, gate %v", row, signals, d.IsDraining())
			}
		})
	}
}

type scheduleAppPlanner struct{ settingsUpdateManager }

func (scheduleAppPlanner) PlanOperation(
	_ context.Context,
	actor update.Actor,
	targets []update.Target,
	holder update.Holder,
) (update.OperationRequest, error) {
	return update.OperationRequest{
		RequestedBy: actor,
		Targets:     targets,
		Holder:      holder,
		App:         &update.AppOperationState{Phase: update.PhasePending},
		Deadline:    time.Now().Add(time.Hour),
	}, nil
}

func scheduleTransition(
	t *testing.T,
	j *update.OperationStore,
	op *update.Operation,
	tr update.Transition,
) *update.Operation {
	t.Helper()
	gen := ""
	if op.Holder != nil {
		gen = op.Holder.ExecutorGeneration
	}
	tr.Actor = update.ActorDaemon
	next, err := j.Transition(t.Context(), op.ID, gen, op.Revision, tr)
	if err != nil {
		t.Fatalf("transition %s to %s: %v", tr.Kind, tr.Phase, err)
	}
	return next
}

func stageScheduleApp(t *testing.T, j *update.OperationStore, op *update.Operation) *update.Operation {
	t.Helper()
	op = scheduleTransition(
		t,
		j,
		op,
		update.Transition{Kind: update.TransitionPhase, Phase: update.PhaseStaged, Target: update.TargetApp},
	)
	return scheduleTransition(t, j, op, update.Transition{Kind: update.TransitionWaitForApp, Target: update.TargetApp})
}

func finishScheduleApp(t *testing.T, j *update.OperationStore, op *update.Operation, holder update.Holder) {
	t.Helper()
	op = scheduleTransition(
		t,
		j,
		op,
		update.Transition{Kind: update.TransitionAcquireLease, Target: update.TargetApp, Holder: &holder},
	)
	op = scheduleTransition(t, j, op, update.Transition{Kind: update.TransitionVerifyApp, Target: update.TargetApp})
	for _, phase := range []update.OperationPhase{update.PhaseApplying, update.PhaseInstallerHandoff, update.PhaseRestarted, update.PhaseVerified} {
		op = scheduleTransition(
			t,
			j,
			op,
			update.Transition{Kind: update.TransitionPhase, Target: update.TargetApp, Phase: phase},
		)
	}
}

// A disposable writer dies at a selected durability boundary. No deferred cleanup can publish the missing link.
func TestScheduledRestartCrashWriter(t *testing.T) {
	root := os.Getenv("COMPOZY_TEST_SCHEDULE_HOME")
	if root == "" {
		return
	}
	paths, err := compozyconfig.ResolveHomePathsFrom(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	mode := os.Getenv("COMPOZY_TEST_SCHEDULE_CUT")
	row, err := db.ReadScheduledRestart(ctx, "")
	if err != nil || row == nil {
		t.Fatalf("read schedule: %v", err)
	}
	if mode != "waiting" {
		row.State = "applying"
		if ok, err := db.AdvanceScheduledRestart(ctx, *row); err != nil || !ok {
			t.Fatalf("apply: %v", err)
		}
		row.Revision++
		j, err := update.NewOperationStore(paths, nil)
		if err != nil {
			t.Fatal(err)
		}
		started, err := procutil.StartedAt(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		holder := update.Holder{
			PID:                os.Getpid(),
			PIDStartTime:       started,
			ExecutorGeneration: "writer",
			LeaseExpiresAt:     time.Now().Add(time.Minute),
			Surface:            update.ActorDaemon,
		}
		op, err := j.Acquire(
			ctx,
			update.OperationRequest{
				RequestedBy:   update.ActorWeb,
				Targets:       []update.Target{update.TargetApp},
				App:           &update.AppOperationState{Phase: update.PhasePending},
				CorrelationID: row.ID,
				Holder:        holder,
				Deadline:      time.Now().Add(time.Hour),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		op = stageScheduleApp(t, j, op)
		if mode == "accepted" {
			row.OperationID = op.ID
			if ok, err := db.AdvanceScheduledRestart(ctx, *row); err != nil || !ok {
				t.Fatalf("link: %v", err)
			}
		}
		if mode == "completed" {
			finishScheduleApp(t, j, op, holder)
		}
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

func TestScheduledUpdateRecovery(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"waiting", "accepted", "unlinked", "completed"} {
		t.Run("Should recover an app-only update after SIGKILL at "+cut+" (IT-043, IT-044)", func(t *testing.T) {
			t.Parallel()
			s, sessions := newScheduleFixture(t)
			ctx := t.Context()
			s.manager = scheduleAppPlanner{s.manager}
			d := s.d
			pid := d.pid()
			posts := 0
			d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
				posts++
				if d.IsDraining() {
					t.Fatal("app handoff closed admission")
				}
				return restartProcessStub{pid: pid}, nil
			}
			req, err := d.ScheduleRestart(
				ctx,
				compozycontract.ScheduleRestartRequest{
					Action:  "update",
					Targets: []compozycontract.SettingsUpdateTarget{"app"},
				},
				toolspkg.Scope{Operator: true, AllProfiles: true},
			)
			if err != nil {
				t.Fatal(err)
			}
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			childCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(childCtx, binary, "-test.run=^TestScheduledRestartCrashWriter$")
			cmd.Env = append(
				os.Environ(),
				"COMPOZY_TEST_SCHEDULE_HOME="+d.homePaths.HomeDir,
				"COMPOZY_TEST_SCHEDULE_CUT="+cut,
			)
			out, err := cmd.CombinedOutput()
			exit, ok := errors.AsType[*exec.ExitError](err)
			if !ok || childCtx.Err() != nil || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("writer: %v %s", err, out)
			}
			boot := time.Now().UTC()
			if cut == "waiting" {
				sessions.infos = []*session.Info{{ID: "s", Prompting: true}}
				if err := s.tick(ctx, boot); err != nil || posts != 0 || d.IsDraining() {
					t.Fatalf("waiting: %d, %v", posts, err)
				}
				sessions.infos = nil
			}
			if err := s.tick(ctx, boot); err != nil {
				t.Fatal(err)
			}
			j := s.manager.OperationStore()
			op, err := j.Correlated(ctx, req.ID)
			if err != nil || op == nil || !slices.Equal(op.Targets, []update.Target{update.TargetApp}) {
				t.Fatalf("operation = %+v, %v", op, err)
			}
			if cut == "waiting" {
				op = stageScheduleApp(t, j, op)
			}
			if cut != "completed" {
				if err := s.tick(ctx, boot); err != nil {
					t.Fatal(err)
				}
				row, err := s.db.ReadScheduledRestart(ctx, req.ID)
				if err != nil || row.State != "applying" || row.OperationID != op.ID ||
					op.Waiting != update.WaitingForApp ||
					d.IsDraining() {
					t.Fatalf("staged = %+v, %v", row, err)
				}
				holder, err := newDaemonUpdateHolder(d, update.ActorDaemon)
				if err != nil {
					t.Fatal(err)
				}
				finishScheduleApp(t, j, op, holder)
			}
			if err := s.tick(ctx, boot); err != nil {
				t.Fatal(err)
			}
			row, err := s.db.ReadScheduledRestart(ctx, req.ID)
			want := 0
			if cut == "waiting" {
				want = 1
			}
			if err != nil || row.State != "applied" || row.OperationID != op.ID ||
				!slices.Equal(row.Targets, []string{"app"}) ||
				posts != want ||
				d.pid() != pid ||
				d.IsDraining() {
				t.Fatalf("end = %+v, dispatches %d, err %v", row, posts, err)
			}
		})
	}
}

func TestScheduledSwapExecutorLoss(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"prepare", "commit"} {
		t.Run("Should reopen admission after executor loss at "+phase+" (IT-044)", func(t *testing.T) {
			t.Parallel()
			s, _ := newScheduleFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "cat")
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			start, err := procutil.StartedAt(cmd.Process.Pid)
			if err != nil {
				t.Fatal(err)
			}
			row, err := s.d.ScheduleRestart(
				ctx,
				compozycontract.ScheduleRestartRequest{
					Action:  "update",
					Targets: []compozycontract.SettingsUpdateTarget{"runtime"},
				},
				toolspkg.Scope{Operator: true, AllProfiles: true},
			)
			if err != nil {
				t.Fatal(err)
			}
			holder := update.Holder{
				PID:                cmd.Process.Pid,
				PIDStartTime:       start,
				Surface:            update.ActorDaemon,
				ExecutorGeneration: "test-swap",
				LeaseExpiresAt:     time.Now().Add(time.Minute),
			}
			j := s.manager.OperationStore()
			op, err := j.Acquire(
				ctx,
				update.OperationRequest{
					RequestedBy:   update.ActorWeb,
					Targets:       []update.Target{update.TargetRuntime},
					Runtime:       &update.RuntimeOperationState{Phase: update.PhasePending},
					CorrelationID: row.ID,
					Holder:        holder,
					Deadline:      time.Now().Add(time.Hour),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			for _, step := range []update.OperationPhase{update.PhaseDownloading, update.PhaseVerifying} {
				op = scheduleTransition(
					t,
					j,
					op,
					update.Transition{Kind: update.TransitionPhase, Target: update.TargetRuntime, Phase: step},
				)
			}
			raw, err := s.db.ReadScheduledRestart(ctx, row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.recordUpdate(ctx, raw, op); err != nil {
				t.Fatal(err)
			}
			req := update.SwapRequest{
				OperationID:   op.ID,
				CorrelationID: row.ID,
				Generation:    holder.ExecutorGeneration,
				Step:          "prepare",
			}
			if got, err := s.swapStep(ctx, req); err != nil || got != "preflight" || !s.d.IsDraining() {
				t.Fatalf("prepare = %s, %v", got, err)
			}
			req.Step = "commit"
			stale := req
			stale.Generation = "old"
			if _, err := s.swapStep(ctx, stale); !errors.Is(err, update.ErrExecutorFenced) {
				t.Fatalf("stale = %v", err)
			}
			stale = req
			stale.CorrelationID = "another"
			if _, err := s.swapStep(ctx, stale); !errors.Is(err, update.ErrExecutorFenced) {
				t.Fatalf("foreign = %v", err)
			}
			if phase == "commit" {
				for range 2 {
					if got, err := s.swapStep(ctx, req); err != nil || got != "committed" {
						t.Fatalf("commit = %s, %v", got, err)
					}
				}
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatal("expected executor death")
			}
			if err := s.tick(ctx, s.d.startedAt); err != nil {
				t.Fatal(err)
			}
			end, err := s.db.ReadScheduledRestart(ctx, row.ID)
			if err != nil || end.State != "failed" || s.d.IsDraining() {
				t.Fatalf("end = %+v, %v", end, err)
			}
		})
	}
}

func TestDaemonRestartNote(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires Unix process attribution")
	}
	if path := os.Getenv("COMPOZY_TEST_NOTE_LISTENER"); path != "" {
		address := os.Getenv("TEST_DETACHED_ADDRESS")
		if address == "" {
			address = "127.0.0.1:0"
		}
		listener, err := net.Listen("tcp4", address)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := listener.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := os.WriteFile(path, []byte(listener.Addr().String()), 0o600); err != nil {
			t.Fatal(err)
		}
		select {
		case <-t.Context().Done():
		case <-time.After(time.Minute):
		}
		return
	}
	driver := acpmock.RequireDriver(t)
	if root := os.Getenv("COMPOZY_TEST_NOTE_CRASH_ROOT"); root != "" {
		d := bootRestartLabDaemon(t, root, driver, nil)
		active := createRestartNoteOwner(t, d, root)
		if err := d.sessions.(*session.Manager).RecordCanceledPermission(
			t.Context(),
			active.ID,
			"permission-1",
		); err != nil {
			t.Fatal(err)
		}
		runRestartNotePrompt(t, d, active.ID, "inspect restart changes")
		t.Fatal("the daemon did not stop at the requested boundary")
	}
	t.Run("Should keep an idle session idle and report a detached listener once (IT-020, IT-021)", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		restartLabFixture(t, root)
		first := bootRestartLabDaemon(t, root, driver, nil)
		active := createRestartNoteOwner(t, first, root)
		ctx := t.Context()
		// ACP opens the terminal with the actual run identity. The owner is idle at shutdown.
		runRestartNotePrompt(t, first, active.ID, "open a background terminal")
		manager := first.sessions.(*session.Manager)
		if _, err := manager.SessionPresence(ctx, active.ID, "", true); err != nil {
			t.Fatal(err)
		}
		terminals, err := first.terminals.List(ctx, active.WorkspaceID, store.ReadScope{ProfileID: active.ProfileID})
		if err != nil || len(terminals) != 1 || terminals[0].Exit != nil || terminals[0].Ended != nil {
			t.Fatalf("expected one running terminal, got %d, %v", len(terminals), err)
		}
		id := string(terminals[0].ID)
		pid, port := startRestartNoteListener(t, first, active, id)
		if err := first.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		next := bootRestartLabDaemon(t, root, driver, nil)
		info, err := next.sessions.Status(ctx, active.ID)
		if err != nil || info.State != session.StateStopped || session.BadgeForInfo(info) != session.BadgeIdle {
			t.Fatalf("idle session after boot = %+v, %v", info, err)
		}
		_, err = next.sessions.Resume(ctx, active.ID)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			runRestartNotePrompt(t, next, active.ID, "inspect restart changes")
		}
		records, err := acpmock.ReadDiagnostics(filepath.Join(root, "runtime", "logs", "acpmock", "restart-lab.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		var prompts []string
		for _, r := range records {
			if r.TurnName != "" && r.TurnName != "open-terminal" {
				prompts = append(prompts, r.Prompt)
			}
		}
		const header = "[COMPOZY RESTART NOTE - NOT USER INPUT]"
		if len(prompts) != 2 || strings.Count(prompts[0], header) != 1 || strings.Contains(prompts[1], header) {
			t.Fatalf("wanted one note on the first of two prompts, got %d prompts", len(prompts))
		}
		for _, want := range []string{"Terminal " + id + " ended", fmt.Sprintf("Process %d is still alive", pid), "port " + port} {
			if !strings.Contains(prompts[0], want) {
				t.Errorf("first prompt lacks %q", want)
			}
		}
		if _, err := procutil.InspectProcess(pid); err != nil {
			t.Fatalf("listener did not survive: %v", err)
		}
	})
	for _, tc := range []struct{ stage, want string }{{"attached", "pending"}, {"completed", "delivered"}} {
		t.Run("Should reconcile an attached note after SIGKILL at "+tc.stage+" (IT-022)", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			restartLabFixture(t, root)
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "-test.run=^TestDaemonRestartNote$")
			cmd.Env = append(os.Environ(), "COMPOZY_TEST_NOTE_CRASH_ROOT="+root, "COMPOZY_TEST_NOTE_KILL="+tc.stage,
				"COMPOZY_TEST_ACPMOCK_DRIVER_BIN="+driver, "HOME="+root, "COMPOZY_HOME="+filepath.Join(root, "runtime"))
			var log bytes.Buffer
			cmd.Stdout, cmd.Stderr = &log, &log
			cmd.WaitDelay = 2 * time.Second
			if err := cmd.Run(); err == nil || ctx.Err() != nil || cmd.ProcessState == nil ||
				cmd.ProcessState.ExitCode() != -1 {
				t.Fatalf("daemon crash = %v, %s", err, log.String())
			}
			d := bootRestartLabWithPolicy(t, root, driver, nil, false, "")
			var got string
			if err := d.registry.(*globaldb.GlobalDB).DB().QueryRowContext(t.Context(),
				"SELECT state FROM session_restart_notes WHERE session_id = 'sess-restart-note' AND items_json LIKE '%permission-1%'").
				Scan(&got); err != nil || got != tc.want {
				t.Fatalf("note after SIGKILL = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func createRestartNoteOwner(t *testing.T, d *Daemon, root string) *session.Session {
	t.Helper()
	ws := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(root, "project"))
	active, err := d.sessions.Create(t.Context(), &session.CreateOpts{
		Workspace:        ws.ID,
		AgentName:        "restart-lab",
		Type:             session.SessionTypeUser,
		DesiredSessionID: "sess-restart-note",
	})
	if err != nil {
		t.Fatal(err)
	}
	return active
}

func runRestartNotePrompt(t *testing.T, d *Daemon, id, message string) {
	t.Helper()
	stream, err := d.sessions.Prompt(t.Context(), id, message)
	if err != nil {
		t.Fatal(err)
	}
	for event := range stream {
		if event.Type == acp.EventTypeError || event.ToolError() {
			t.Fatalf("restart prompt: %s %s", event.Error, event.ToolErrorDetail())
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := d.sessions.(*session.Manager).WaitForPromptDrains(ctx); err != nil {
		t.Fatal(err)
	}
}

type restartNoteCrashGate struct {
	*globaldb.GlobalDB
	stage string
}

func (g *restartNoteCrashGate) AttachRestartNotes(ctx context.Context, turn store.RestartNoteTurn) ([]string, error) {
	notes, err := g.GlobalDB.AttachRestartNotes(ctx, turn)
	if err == nil && len(notes) > 0 && g.stage == "attached" {
		return nil, killRestartNoteLab()
	}
	return notes, err
}

func (g *restartNoteCrashGate) SettleRestartNotes(
	ctx context.Context,
	turn store.RestartNoteTurn,
	completed bool,
) error {
	if completed && g.stage == "completed" {
		return killRestartNoteLab()
	}
	return g.GlobalDB.SettleRestartNotes(ctx, turn, completed)
}

func killRestartNoteLab() error {
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	return process.Kill()
}

func startRestartNoteListener(t *testing.T, d *Daemon, active *session.Session, terminalID string) (int, string) {
	t.Helper()
	p, port := startDetachedRestartListener(t, "COMPOZY_SESSION_ID="+active.ID,
		"COMPOZY_HOME="+d.homePaths.HomeDir, "COMPOZY_PROFILE_ID="+active.ProfileID,
		"COMPOZY_WORKSPACE_ID="+active.WorkspaceID, "COMPOZY_TERMINAL_RUN="+terminalID+":1")
	obs := restartListenerObservation(p, terminalID, sessionprocess.Owner{
		SessionID: active.ID, ProfileID: active.ProfileID, WorkspaceID: active.WorkspaceID,
	})
	if err := d.registry.(*globaldb.GlobalDB).SaveProcessObservations(
		t.Context(),
		[]sessionprocess.Observation{obs},
		nil,
	); err != nil {
		t.Fatal(err)
	}
	return p.PID, port
}

func startDetachedRestartListener(t *testing.T, env ...string) (procutil.ScannedProcess, string) {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "listener")
	cmd := exec.CommandContext(context.WithoutCancel(t.Context()), binary, "-test.run=^TestDaemonRestartNote$")
	cmd.Env = append(os.Environ(), "COMPOZY_TEST_NOTE_LISTENER="+path)
	cmd.Env = append(cmd.Env, env...)
	procutil.ConfigureCommandSession(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		if err := cmd.Wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Error(err)
			}
		}
	})
	var port string
	testutil.Eventually(t, "detached listener", 5*time.Second, func() bool {
		addr, readErr := os.ReadFile(path)
		if readErr != nil {
			return false
		}
		_, value, splitErr := net.SplitHostPort(string(addr))
		port = value
		return splitErr == nil && port != ""
	})
	p := restartLabProcessIdentity(t, cmd.Process.Pid)
	if p.PGID != p.PID {
		t.Fatal("the listener did not leave the process group")
	}
	return p, port
}

func restartListenerObservation(
	p procutil.ScannedProcess,
	terminalID string,
	owner sessionprocess.Owner,
) sessionprocess.Observation {
	return sessionprocess.Observation{
		PID:         p.PID,
		StartedAt:   p.StartedAt,
		KernelToken: p.KernelToken,
		TerminalID:  terminalID,
		TerminalRun: 1,
		PGID:        p.PGID,
		FirstSeen:   p.StartedAt,
		Attribution: "lineage",
		Owner:       owner,
	}
}

const restartCommandTest = "-test.run=^TestTerminalCommandRecovery$"

func TestTerminalCommandRecovery(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix process identity")
	}
	if address := os.Getenv("TEST_RESTART_LISTEN"); address != "" {
		serveRestartCommand(t, address)
		return
	}
	if root := os.Getenv("TEST_RESTART_CRASH"); root != "" {
		crashRestartCommand(t, root)
		return
	}
	for _, tc := range []struct {
		name, stage string
		run         int
	}{
		{"Should restore the same listener after a planned restart [IT-060]", "planned", 2},
		{"Should restore the same listener after SIGKILL [IT-060]", "live", 2},
		{"Should count a reservation interrupted by SIGKILL once [IT-063]", "starting", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			workspace := restartTerminalWorkspace{root: root}
			port := freeTCPPort(t)
			var db *globaldb.GlobalDB
			if tc.stage == "planned" {
				db = openDaemonTestGlobalDB(t)
				before := workspace.manager(t, db, restartCommandPolicy())
				startMarkedCommand(t, before, root, port)
				before.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
				if err := before.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
			} else {
				db = runRestartCrashChild(t, root, port, tc.stage)
			}
			after := workspace.manager(t, db, restartCommandPolicy())
			rows, err := db.ListEndedTerminalRecords(
				ctx,
				terminalpkg.RecordScope{AllProfiles: true, AllWorkspaces: true},
			)
			if err != nil || len(rows) != 1 || rows[0].Run != tc.run-1 {
				t.Fatalf("lost command: %+v, %v", rows, err)
			}
			row := rows[0]
			policy := restartCommandReport(t, db, row.ID, tc.stage)
			ready := make(chan struct{})
			if err := after.StartRelaunch(ctx, ready, policy); err != nil {
				t.Fatal(err)
			}
			if len(after.LiveTerminals()) != 0 {
				t.Fatal("started before readiness")
			}
			info, err := after.Get(ctx, row.WorkspaceID, row.ProfileID, row.ID)
			if err != nil || info.Ended == nil || info.Ended.CanRunAgain ||
				info.Ended.NotRunnableReason != "relaunch_active" {
				t.Fatalf("pending terminal: %+v, %v", info, err)
			}
			d := &Daemon{}
			d.registry = db
			scope := toolspkg.Scope{Operator: true, ProfileID: row.ProfileID}
			report, err := d.RestartReport(ctx, scope, policy.RestartID, 20, "")
			if err != nil || len(report.Items) != 1 || report.Items[0].Run != row.Run ||
				report.Items[0].CanRunAgain == nil || *report.Items[0].CanRunAgain {
				t.Fatalf("pending restart report: %+v, %v", report, err)
			}
			close(ready)
			if tc.stage == "starting" {
				if row.PID != 0 || row.Window.Attempts != 1 || row.EndReason != terminalpkg.DaemonCrashed {
					t.Fatalf("interrupted reservation: %+v", row)
				}
				testutil.Eventually(t, "unverified start in the restart report", 10*time.Second, func() bool {
					var reason string
					err := db.ReadDB().QueryRowContext(ctx, `SELECT reason FROM daemon_restart_items
						WHERE restart_id = ? AND kind = 'terminal' AND item_id = ?`, policy.RestartID, row.ID).Scan(&reason)
					return err == nil && reason == "previous_process_uncertain"
				})
				info, err := after.Get(ctx, row.WorkspaceID, row.ProfileID, row.ID)
				if err != nil || info.Run != row.Run || info.Ended == nil || !info.Ended.CanRunAgain ||
					info.Relaunch == nil || info.Relaunch.Reason != "previous_process_uncertain" || len(after.LiveTerminals()) != 0 {
					t.Fatalf("unverified process: %+v, %v", info, err)
				}
				actor := terminalpkg.Actor{
					Kind:      terminalpkg.ActorKindHuman,
					ID:        terminalpkg.OperatorActorID,
					ProfileID: row.ProfileID,
				}
				started, err := after.Relaunch(ctx, row.RunRef, actor)
				if err != nil || started.Run != tc.run {
					t.Fatalf("manual start: %+v, %v", started, err)
				}
				testutil.Eventually(t, "only the original and manual runs started", 10*time.Second, func() bool {
					data, err := os.ReadFile(filepath.Join(root, "starts"))
					return err == nil && string(data) == fmt.Sprintf("%s:1\n%s:3\n", row.ID, row.ID)
				})
				return
			}
			waitRestartCommand(t, after, row.ID, tc.run, port)
			testutil.Eventually(t, "terminal restart report", 5*time.Second, func() bool {
				counts, err := db.RestartCounts(ctx, policy.RestartID)
				return err == nil && counts.Relaunched == 1 && counts.Pending == 0
			})
			current, err := db.ListEndedTerminalRecords(
				ctx,
				terminalpkg.RecordScope{
					ID:            row.ID,
					WorkspaceID:   row.WorkspaceID,
					ProfileID:     row.ProfileID,
					IncludeActive: true,
				},
			)
			if err != nil || len(current) != 1 || current[0].Window.Attempts != tc.run-1 ||
				len(after.LiveTerminals()) != 1 {
				t.Fatalf("attempts: %+v, %v", current, err)
			}
			data, err := os.ReadFile(filepath.Join(root, "starts"))
			if err != nil || string(data) != fmt.Sprintf("%s:1\n%s:%d\n", row.ID, row.ID, tc.run) {
				t.Fatalf("starts: %q, %v", data, err)
			}
		})
	}
}

func restartCommandReport(
	t *testing.T,
	db *globaldb.GlobalDB,
	id terminalpkg.ID,
	stage string,
) terminalpkg.RelaunchBoot {
	t.Helper()
	ctx := t.Context()
	const restartID = "rst-terminal"
	kind := "crash"
	if stage == "planned" || stage == store.RestartOperatorStop {
		kind = stage
	}
	if err := db.OpenRestart(ctx, store.DaemonRestart{ID: restartID, Kind: kind}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutRestartItem(ctx, store.DaemonRestartItem{
		RestartID: restartID, Kind: "terminal", ItemID: string(id),
		WorkspaceID: bridgeTestWorkspace, ProfileID: store.DefaultProfileID, SessionID: "session-a",
		Outcome: store.RestartItemPending,
	}); err != nil {
		t.Fatal(err)
	}
	state := &bootState{registry: db, restartID: restartID, logger: slog.Default()}
	return terminalpkg.RelaunchBoot{RestartID: restartID, Report: terminalRestartReporter(state)}
}

func restartCommandPolicy() terminalpkg.Option {
	return terminalpkg.WithRelaunchPolicy(
		func(_ context.Context, ref terminalpkg.RunRef, owner string) (terminalpkg.RelaunchAuthority, error) {
			if ref.WorkspaceID != bridgeTestWorkspace || ref.ProfileID != store.DefaultProfileID ||
				owner != "session-a" {
				return terminalpkg.RelaunchAuthority{}, terminalpkg.ErrSessionScope
			}
			return terminalpkg.RelaunchAuthority{Agent: "agent-a", Policy: "ask"}, nil
		},
	)
}

func serveRestartCommand(t *testing.T, address string) {
	t.Helper()
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
	}()
	file, err := os.OpenFile("starts", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := fmt.Fprintln(file, os.Getenv("COMPOZY_TERMINAL_RUN"))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		conn, err := listener.Accept()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if _, err := os.Stat("handoff"); err == nil && strings.HasSuffix(os.Getenv("COMPOZY_TERMINAL_RUN"), ":1") {
				if err := listener.Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile("released", nil, 0o600); err != nil {
					t.Fatal(err)
				}
				<-time.After(time.Until(deadline))
				return
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func startMarkedCommand(t *testing.T, manager *terminalpkg.Service, root string, port int) {
	t.Helper()
	startRestartFixture(t, manager, root, port, &terminalpkg.ReadyCheck{Port: port})
}

func startRestartFixture(
	t *testing.T,
	manager *terminalpkg.Service,
	root string,
	port int,
	ready *terminalpkg.ReadyCheck,
) {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	result, err := manager.Exec(t.Context(), terminalpkg.ExecRequest{
		Actor: terminalpkg.Actor{
			Kind:       terminalpkg.ActorKindAgent,
			ID:         "agent-a",
			ProfileID:  store.DefaultProfileID,
			SessionID:  "session-a",
			RunID:      "prompt-a",
			Generation: 1,
		},
		WS:          bridgeTestWorkspace,
		Worktree:    "tree",
		Cwd:         root,
		Command:     binary,
		Args:        []string{restartCommandTest},
		Env:         map[string]string{"TEST_RESTART_LISTEN": address},
		YieldMs:     250,
		Restartable: true,
		Ready:       ready,
	})
	if err != nil || result.TerminalID == nil {
		t.Fatalf("start server: %+v, %v", result, err)
	}
	testutil.Eventually(t, "original listener", 5*time.Second, func() bool {
		raw, err := os.ReadFile(filepath.Join(root, "starts"))
		return err == nil && string(raw) == string(*result.TerminalID)+":1\n"
	})
}

func waitRestartCommand(t *testing.T, manager *terminalpkg.Service, id terminalpkg.ID, run, port int) {
	t.Helper()
	testutil.Eventually(t, "listener of the new run", 20*time.Second, func() bool {
		info, err := manager.Get(t.Context(), bridgeTestWorkspace, store.DefaultProfileID, id)
		if err != nil || info.Relaunch == nil {
			return false
		}
		if info.Relaunch.State == terminalpkg.RelaunchStopped {
			t.Fatalf("start blocked: %+v", info.Relaunch)
		}
		return info.ID == id && info.Run == run && info.BoundRun == nil && info.Relaunch.Port == port &&
			info.Relaunch.State == terminalpkg.RelaunchReady
	})
}

type restartCommandCrashStore struct{ *globaldb.GlobalDB }

func (s restartCommandCrashStore) ReserveTerminalRun(ctx context.Context, row terminalpkg.Record) error {
	if err := s.GlobalDB.ReserveTerminalRun(ctx, row); err != nil {
		return err
	}
	if row.Run == 2 && row.Relaunch != nil && row.Relaunch.State == terminalpkg.RelaunchStarting {
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			return err
		}
		return self.Kill()
	}
	return nil
}

func crashRestartCommand(t *testing.T, root string) {
	t.Helper()
	ctx := t.Context()
	db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(root, store.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	ws := restartTerminalWorkspace{root: root}
	before := ws.manager(t, db, restartCommandPolicy())
	port, err := strconv.Atoi(os.Getenv("TEST_RESTART_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	startMarkedCommand(t, before, root, port)
	if os.Getenv("TEST_RESTART_STAGE") == "live" {
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal(self.Kill())
	}
	before.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
	if err := before.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	after := ws.manager(t, restartCommandCrashStore{db}, restartCommandPolicy())
	ready := make(chan struct{})
	close(ready)
	if err := after.StartRelaunch(ctx, ready, terminalpkg.RelaunchBoot{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
	}
	t.Fatal("did not reach the second reservation")
}

func runRestartCrashChild(t *testing.T, root string, port int, stage string) *globaldb.GlobalDB {
	t.Helper()
	path := filepath.Join(root, store.GlobalDatabaseName)
	cloneDaemonTestStoreSeed(t, path)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, binary, restartCommandTest)
	child.Env = append(
		os.Environ(),
		"TEST_RESTART_CRASH="+root,
		"TEST_RESTART_PORT="+strconv.Itoa(port),
		"TEST_RESTART_STAGE="+stage,
	)
	out, err := child.CombinedOutput()
	if err == nil || ctx.Err() != nil || child.ProcessState == nil || child.ProcessState.ExitCode() != -1 {
		t.Fatalf("crash: %v, %s", err, out)
	}
	db, err := openDaemonTestGlobalDBAtPath(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestTerminalRecoveryPortOwnership(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix process identity")
	}
	for _, tc := range []struct {
		name, reason                     string
		other, recorded, noPort, foreign bool
	}{
		{name: "Should end a detached listener with recorded identity [IT-061]", recorded: true},
		{name: "Should leave an unrelated listener alive [IT-062]", reason: "port_in_use", foreign: true},
		{name: "Should leave a listener of a sibling terminal alive [IT-062]", reason: "port_in_use", other: true, recorded: true},
		{name: "Should refuse a listener with only a marker [IT-064]", reason: "previous_process_uncertain"},
		{name: "Should refuse an unverified marker without a port [IT-064]", reason: "previous_process_uncertain", noPort: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, db := t.Context(), openDaemonTestGlobalDB(t)
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ws := restartTerminalWorkspace{root: root}
			before := ws.manager(t, db, restartCommandPolicy())
			port := freeTCPPort(t)
			var check *terminalpkg.ReadyCheck
			if !tc.noPort {
				check = &terminalpkg.ReadyCheck{Port: port}
			}
			startRestartFixture(t, before, root, port, check)
			live := before.LiveTerminals()
			if len(live) != 1 {
				t.Fatalf("live: %v", live)
			}
			id := live[0].ID
			listenerID := string(id)
			if tc.other {
				listenerID = "term-bbbbbb000001"
			}
			var env []string
			if !tc.foreign {
				env = []string{"COMPOZY_SESSION_ID=session-a", "COMPOZY_TERMINAL_RUN=" + listenerID + ":1"}
			}
			if err := os.WriteFile(filepath.Join(root, "handoff"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, "original server released its port", 5*time.Second, func() bool {
				_, err := os.Stat(filepath.Join(root, "released"))
				return err == nil
			})
			env = append(env, "TEST_DETACHED_ADDRESS=127.0.0.1:"+strconv.Itoa(port))
			p, address := startDetachedRestartListener(t, env...)
			owner := sessionprocess.Owner{
				SessionID:   "session-a",
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: bridgeTestWorkspace,
			}
			if tc.recorded {
				obs := restartListenerObservation(p, listenerID, owner)
				if err := db.SaveProcessObservations(ctx, []sessionprocess.Observation{obs}, nil); err != nil {
					t.Fatal(err)
				}
			}
			before.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
			if err := before.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			held, err := strconv.Atoi(address)
			if err != nil {
				t.Fatal(err)
			}
			if tc.noPort {
				held = 0
			}
			after := ws.manager(t, db, restartCommandPolicy())
			policy := restartCommandReport(t, db, id, "planned")
			ready := make(chan struct{})
			close(ready)
			if err := after.StartRelaunch(ctx, ready, policy); err != nil {
				t.Fatal(err)
			}
			if tc.reason == "" {
				waitRestartCommand(t, after, id, 2, port)
				if current, err := procutil.InspectProcess(
					p.PID,
				); err == nil && !current.Zombie &&
					current.KernelToken == p.KernelToken {
					t.Fatal("previous listener is still alive")
				}
				return
			}
			testutil.Eventually(t, "blocked start", 10*time.Second, func() bool {
				info, err := after.Get(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
				return err == nil && info.Run == 1 && info.Relaunch != nil &&
					info.Relaunch.State == terminalpkg.RelaunchStopped &&
					info.Relaunch.Reason == tc.reason &&
					info.Relaunch.Port == held
			})
			testutil.Eventually(t, "blocked command in the restart report", 5*time.Second, func() bool {
				var outcome, reason string
				err := db.ReadDB().QueryRowContext(ctx, `SELECT outcome, reason FROM daemon_restart_items
					WHERE restart_id = ? AND kind = 'terminal' AND item_id = ?`, policy.RestartID, id).Scan(&outcome, &reason)
				return err == nil && outcome == "ended" && reason == tc.reason
			})
			if got := restartLabProcessIdentity(
				t,
				p.PID,
			); got.KernelToken != p.KernelToken ||
				len(after.LiveTerminals()) != 0 {
				t.Fatal("the unrelated process or the terminal changed")
			}
		})
	}
}

type restartAttemptJournal struct {
	nativeTerminalJournalStub
	rows chan terminalpkg.CommandRow
}

func (j restartAttemptJournal) RecordQueued(ctx context.Context, _ terminalpkg.Info, row terminalpkg.CommandRow) error {
	select {
	case j.rows <- row:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type missingRestartExecutable struct{ failures int }

func (s *missingRestartExecutable) Start(ctx context.Context, spec terminalpkg.ProcSpec) (terminalpkg.Proc, error) {
	if s.failures > 0 {
		s.failures--
		return nil, &terminalpty.StartError{Err: os.ErrNotExist}
	}
	return terminalpty.New().Start(ctx, spec)
}

func restartWithMissingExecutable(
	t *testing.T,
	failures int,
) (*terminalpkg.Service, *globaldb.GlobalDB, terminalpkg.ID) {
	t.Helper()
	ctx, db := t.Context(), openDaemonTestGlobalDB(t)
	ws := restartTerminalWorkspace{root: t.TempDir()}
	before := ws.manager(t, db)
	result, err := before.Exec(ctx, terminalpkg.ExecRequest{
		WS:          bridgeTestWorkspace,
		YieldMs:     250,
		Restartable: true,
		Actor: terminalpkg.Actor{
			Kind:      terminalpkg.ActorKindHuman,
			ID:        terminalpkg.OperatorActorID,
			ProfileID: store.DefaultProfileID,
		},
		Command: "sh",
		Args:    []string{"-c", "echo original; exec sleep 90"},
		Ready:   &terminalpkg.ReadyCheck{Pattern: "waiting-for-readiness"},
	})
	if err != nil || result.TerminalID == nil {
		t.Fatalf("initial command: %+v, %v", result, err)
	}
	id := *result.TerminalID
	h, err := before.Handle(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
	if err != nil {
		t.Fatal(err)
	}
	waitForRestartOutput(t, h, "original")
	before.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
	if err := before.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	after := ws.manager(t, db, terminalpkg.WithPTY(&missingRestartExecutable{failures: failures}))
	ready := make(chan struct{})
	close(ready)
	if err := after.StartRelaunch(ctx, ready, terminalpkg.RelaunchBoot{}); err != nil {
		t.Fatal(err)
	}
	return after, db, id
}

func TestTerminalRelaunchFailures(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix shell commands")
	}
	t.Run("Should retain the original output after three failures before process creation", func(t *testing.T) {
		t.Parallel()
		after, _, id := restartWithMissingExecutable(t, 3)
		ctx := t.Context()
		testutil.Eventually(t, "third failed start", 55*time.Second, func() bool {
			info, err := after.Get(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
			return err == nil && info.Run == 4 && info.Relaunch != nil && info.Relaunch.Reason == "attempt_limit"
		})
		h, err := after.Handle(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
		if err != nil {
			t.Fatal(err)
		}
		if ended := h.Info().Ended; ended == nil || !ended.CanRunAgain || ended.Output != "saved" {
			t.Fatalf("ended = %+v", ended)
		}
		for _, run := range []int{0, 1} {
			got, err := h.Screen(ctx, terminalpkg.ReadOptions{Run: run})
			if err != nil || got.Run != 1 || !strings.Contains(got.Content, "original") {
				t.Fatalf("read %d = %+v, %v", run, got, err)
			}
		}
	})
	t.Run("Should discard old output when a retry starts but crashes before readiness", func(t *testing.T) {
		t.Parallel()
		after, db, id := restartWithMissingExecutable(t, 1)
		ctx := t.Context()
		testutil.Eventually(t, "live retry", 20*time.Second, func() bool {
			info, err := after.Get(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
			return err == nil && info.Run == 3 && info.State == "running"
		})
		live, err := after.Handle(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := live.Screen(ctx, terminalpkg.ReadOptions{Run: 1})
		if err != nil || saved.Run != 1 || !strings.Contains(saved.Content, "original") {
			t.Fatalf("saved output before the crash = %+v, %v", saved, err)
		}
		failed, err := live.Screen(ctx, terminalpkg.ReadOptions{Run: 2})
		if err != nil || failed.Run != 2 || failed.Content != "" {
			t.Fatalf("failed run before the crash = %+v, %v", failed, err)
		}
		if _, err := db.EndTerminalRuns(ctx, "", terminalpkg.DaemonCrashed, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := after.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		recovered := restartTerminalWorkspace{root: t.TempDir()}.manager(t, db)
		h, err := recovered.Handle(ctx, bridgeTestWorkspace, store.DefaultProfileID, id)
		if err != nil {
			t.Fatal(err)
		}
		if ended := h.Info().Ended; ended == nil || ended.Output != "not_saved" || ended.Clipped {
			t.Fatalf("ended = %+v", ended)
		}
		got, err := h.Screen(ctx, terminalpkg.ReadOptions{})
		if err != nil || got.Run != 3 || got.Content != "" {
			t.Fatalf("unsaved run = %+v, %v", got, err)
		}
		if _, err := h.Screen(ctx, terminalpkg.ReadOptions{Run: 1}); !errors.Is(err, terminalpkg.ErrNotFound) {
			t.Fatalf("run 1 after the live retry = %v", err)
		}
	})
	t.Run("Should save each failed run and reset attempts on Run again [UT-063]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openDaemonTestGlobalDB(t)
		ws := restartTerminalWorkspace{root: t.TempDir()}
		operator := terminalpkg.Actor{
			Kind:      terminalpkg.ActorKindHuman,
			ID:        terminalpkg.OperatorActorID,
			ProfileID: store.DefaultProfileID,
		}
		before := ws.manager(t, db)
		result, err := before.Exec(ctx, terminalpkg.ExecRequest{
			WS:          bridgeTestWorkspace,
			Actor:       operator,
			Command:     "sh",
			YieldMs:     250,
			Restartable: true,
			Args: []string{
				"-c",
				`if test -f fail; then sleep 1; echo "$COMPOZY_TERMINAL_RUN"; exit 1; fi; exec sleep 90`,
			},
		})
		if err != nil || result.TerminalID == nil {
			t.Fatalf("start: %+v, %v", result, err)
		}
		before.CaptureRestart(ctx, terminalpkg.DaemonRestarted)
		if err := before.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws.root, "fail"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		journal := restartAttemptJournal{rows: make(chan terminalpkg.CommandRow, 4)}
		after := ws.manager(t, db, terminalpkg.WithJournal(journal))
		scope := terminalpkg.RecordScope{
			ID:            *result.TerminalID,
			ProfileID:     operator.ProfileID,
			WorkspaceID:   bridgeTestWorkspace,
			IncludeActive: true,
		}
		ready := make(chan struct{})
		close(ready)
		if err := after.StartRelaunch(ctx, ready, terminalpkg.RelaunchBoot{}); err != nil {
			t.Fatal(err)
		}
		var lost, first time.Time
		for attempt, timeout := range []time.Duration{12 * time.Second, 16 * time.Second, 42 * time.Second} {
			run := attempt + 2
			testutil.Eventually(t, fmt.Sprintf("output from run %d", run), timeout, func() bool {
				rows, err := db.ListEndedTerminalRecords(ctx, scope)
				if err != nil || len(rows) != 1 || rows[0].Run != run || rows[0].EndReason != terminalpkg.DidNotStart {
					return false
				}
				row := rows[0]
				tail, err := db.ReadTerminalOutput(ctx, row.RunRef)
				if err != nil || !strings.Contains(string(tail.Bytes), fmt.Sprintf("%s:%d", row.ID, run)) {
					return false
				}
				if attempt == 0 {
					lost, first = row.Window.LostAt, row.Window.FirstAttempt
				}
				if row.Window.Attempts != attempt+1 || !row.Window.LostAt.Equal(lost) ||
					!row.Window.FirstAttempt.Equal(first) ||
					row.Relaunch == nil {
					t.Fatalf("attempt %d: %+v", attempt+1, row.Window)
				}
				if attempt < 2 {
					return row.Relaunch.State == terminalpkg.RelaunchPending
				}
				return row.Relaunch.State == terminalpkg.RelaunchStopped && row.Relaunch.Reason == "attempt_limit" &&
					len(after.LiveTerminals()) == 0
			})
			entry := testutil.Receive(t, "journal entry for the failed start", 5*time.Second, journal.rows)
			if entry.TerminalID == nil || *entry.TerminalID != scope.ID || entry.ExitCause != "exited" ||
				entry.ExitCode == nil || *entry.ExitCode != 1 {
				t.Fatalf("run %d: terminal=%v cause=%q code=%v", run, entry.TerminalID, entry.ExitCause, entry.ExitCode)
			}
		}
		if err := os.Remove(filepath.Join(ws.root, "fail")); err != nil {
			t.Fatal(err)
		}
		ref := terminalpkg.RunRef{ID: scope.ID, WorkspaceID: scope.WorkspaceID, ProfileID: scope.ProfileID, Run: 4}
		testutil.Eventually(t, "failed command left the live registry", 5*time.Second, func() bool {
			info, err := after.Get(ctx, ref.WorkspaceID, ref.ProfileID, ref.ID)
			return err == nil && info.Ended != nil && info.Ended.CanRunAgain
		})
		if info, err := after.Relaunch(ctx, ref, operator); err != nil || info.Run != 5 {
			t.Fatalf("manual start: %+v, %v", info, err)
		}
		rows, err := db.ListEndedTerminalRecords(ctx, scope)
		if err != nil || len(rows) != 1 || rows[0].Window.Attempts != 0 || !rows[0].Window.FirstAttempt.IsZero() {
			t.Fatalf("manual start: %+v, %v", rows, err)
		}
	})
}

type reportContinuationRecorder struct {
	*fakeSessionManager
	calls []session.InterruptionClaim
}

func (r *reportContinuationRecorder) ClaimInterruption(
	_ context.Context,
	c session.InterruptionClaim,
) (session.ClaimResult, error) {
	r.calls = append(r.calls, c)
	if c.SessionID == "sess-refused" {
		return session.ClaimResult{}, &session.InterruptionError{
			Code:   session.ContinueRefusedCode,
			Reason: "directory_missing",
		}
	}
	return session.ClaimResult{Status: "continuing"}, nil
}

func reportDaemon(t *testing.T, db *globaldb.GlobalDB) (*Daemon, *reportContinuationRecorder) {
	t.Helper()
	recorder := &reportContinuationRecorder{fakeSessionManager: &fakeSessionManager{}}
	d := &Daemon{}
	d.registry, d.sessions = db, recorder
	return d, recorder
}

func TestDaemonRestartReports(t *testing.T) {
	t.Parallel()
	t.Run("Should scope the history, report pages, and actions before counts and claims (IT-050)", func(t *testing.T) {
		t.Parallel()
		paths := testHomePaths(t)
		db := openReportStore(t, paths)
		d, recorder := reportDaemon(t, db)
		other := reportOtherProfile(t, db, paths)
		const id = "rst-report"
		openReport(t, db, id)
		putReportItem(t, db, id, store.DefaultProfileID, "turn", "turn-done", "continued", "")
		putReportItem(t, db, id, store.DefaultProfileID, "process", "1729", "continued", "survived")
		reportInterruption(t, db, id, store.DefaultProfileID, "sess-refused")
		reportInterruption(t, db, id, other, "sess-private")
		settleReport(t, db, id, time.Now())
		notice := reportNotices(t, db, store.DefaultProfileID, 1)[0]
		if notice.Resource != id || notice.Action != "restart_report" ||
			!strings.Contains(notice.Body, "Needs you: 1. Continued: 1.") {
			t.Fatalf("notice=%+v", notice)
		}
		router := gin.New()
		core.RegisterScheduledRestartRoutes(router.Group("/api"), &core.BaseHandlers{DrainController: d})
		request := func(method, suffix string, out any) {
			t.Helper()
			w := httptest.NewRecorder()
			router.ServeHTTP(
				w,
				httptest.NewRequestWithContext(t.Context(), method, compozycontract.DaemonRestartsPath+suffix, nil),
			)
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "sess-private") {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		var history compozycontract.RestartHistory
		request(http.MethodGet, "?limit=1", &history)
		if len(history.Restarts) != 1 || history.Restarts[0].Counts.NeedsYou != 1 ||
			history.Restarts[0].Counts.Continued != 1 ||
			history.Restarts[0].Hidden.Items != 1 {
			t.Fatalf("history=%+v", history)
		}
		var report compozycontract.RestartReport
		request(http.MethodGet, "/"+id+"?limit=1", &report)
		if len(report.Items) != 1 || report.Items[0].SessionID != "sess-refused" ||
			report.Items[0].SessionName != "Payments" ||
			report.NextCursor == "" ||
			report.Hidden.Items != 1 ||
			report.Counts != history.Restarts[0].Counts {
			t.Fatalf("first=%+v", report)
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{RestartReports: d}}
		scope := toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID}
		raw, err := native.daemonRestarts(
			t.Context(),
			scope,
			toolspkg.CallRequest{Input: []byte(`{"restart_id":"rst-report","limit":1}`)},
		)
		if err != nil {
			t.Fatal(err)
		}
		var nativePage compozycontract.RestartReport
		if err := json.Unmarshal(
			raw.Structured,
			&nativePage,
		); err != nil || nativePage.NextCursor != report.NextCursor || nativePage.Counts != report.Counts || len(nativePage.Items) != 1 ||
			nativePage.Items[0].ID != report.Items[0].ID {
			t.Fatalf("native report=%+v err=%v", nativePage, err)
		}
		scope.WorkspaceID = "other"
		if _, err := d.RestartReport(
			t.Context(),
			scope,
			id,
			1,
			report.NextCursor,
		); !errors.Is(
			err,
			core.ErrRestartPage,
		) {
			t.Fatalf("cross-workspace cursor: %v", err)
		}
		var next compozycontract.RestartReport
		request(http.MethodGet, "/"+id+"?cursor="+report.NextCursor, &next)
		if len(next.Items) != 2 || next.NextCursor != "" || next.Counts != report.Counts {
			t.Fatalf("second=%+v", next)
		}
		var result compozycontract.RestartContinueResponse
		request(http.MethodPost, "/"+id+"/continue", &result)
		if len(result.Results) != 1 || result.Results[0].Status != "refused" ||
			result.Results[0].Reason != "directory_missing" ||
			len(recorder.calls) != 1 ||
			recorder.calls[0].InterruptionID != "int-sess-refused" {
			t.Fatalf("results=%+v claims=%+v", result, recorder.calls)
		}
		row, err := db.SessionInterruption(t.Context(), "sess-refused", "")
		if err != nil || row == nil {
			t.Fatalf("interruption=%+v err=%v", row, err)
		}
		row.State = store.InterruptionClaimed
		if err := db.ProjectInterruption(t.Context(), store.InterruptionUpdate{SessionInterruption: *row}); err != nil {
			t.Fatal(err)
		}
		var pending compozycontract.RestartReport
		request(http.MethodGet, "/"+id, &pending)
		var refreshed compozycontract.RestartHistory
		request(http.MethodGet, "", &refreshed)
		if len(refreshed.Restarts) != 1 || refreshed.Restarts[0].Counts != pending.Counts ||
			pending.Counts.NeedsYou != 0 ||
			pending.Counts.Pending != 1 {
			t.Fatalf("claimed report=%+v history=%+v", pending, refreshed)
		}
		for _, item := range pending.Items {
			if item.InterruptionID == row.ID && (item.Outcome != "pending" || item.CanContinue || item.Reason != "") {
				t.Fatalf("claimed=%+v", item)
			}
		}
	})
}

func TestRestartReportWriter(t *testing.T) {
	path := os.Getenv("COMPOZY_TEST_REPORT_DB")
	if path == "" {
		return
	}
	db, err := globaldb.OpenGlobalDB(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	openReport(t, db, "rst-first")
	reportInterruption(t, db, "rst-first", store.DefaultProfileID, "sess-earlier")
	at := time.Now().UTC()
	if err := db.MarkRestartReady(t.Context(), "rst-first", at); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("COMPOZY_TEST_REPORT_CUT") == "after" {
		if err := db.SettleRestart(t.Context(), "rst-first", at); err != nil {
			t.Fatal(err)
		}
	}
	if err := killRestartNoteLab(); err != nil {
		t.Fatal(err)
	}
}

func TestRestartReportRecovery(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"before", "after"} {
		t.Run(
			"Should recover a SIGKILL "+cut+" the notice transaction and keep earlier work (IT-051)",
			func(t *testing.T) {
				t.Parallel()
				paths := testHomePaths(t)
				bin, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, bin, "-test.run=^TestRestartReportWriter$")
				cmd.Env = append(
					os.Environ(),
					"COMPOZY_TEST_REPORT_DB="+paths.DatabaseFile,
					"COMPOZY_TEST_REPORT_CUT="+cut,
				)
				out, err := cmd.CombinedOutput()
				exit, ok := errors.AsType[*exec.ExitError](err)
				if !ok || ctx.Err() != nil || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatalf("writer: %v %s", err, out)
				}
				db := openReportStore(t, paths)
				d, recorder := reportDaemon(t, db)
				now := time.Now().UTC()
				if err := db.RecoverRestartDecision(t.Context(), now); err != nil {
					t.Fatal(err)
				}
				first := reportNotices(t, db, store.DefaultProfileID, 1)[0]
				if first.Resource != "rst-first" {
					t.Fatalf("notice=%+v", first)
				}
				if err := db.RecoverRestartDecision(t.Context(), now); err != nil {
					t.Fatal(err)
				}
				openReport(t, db, "rst-latest")
				reportInterruption(t, db, "rst-latest", store.DefaultProfileID, "sess-latest")
				settleReport(t, db, "rst-latest", now.Add(time.Minute))
				latest := reportNotices(t, db, store.DefaultProfileID, 1)[0]
				if latest.NotificationID != first.NotificationID || latest.Resource != "rst-latest" ||
					!strings.Contains(latest.Body, "Needs you: 2.") ||
					!latest.At.After(first.At) {
					t.Fatalf("notice=%+v", latest)
				}
				scope := toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID}
				report, err := d.RestartReport(t.Context(), scope, latest.Resource, 20, "")
				if err != nil || report.Earlier.NeedsYou != 1 || report.Counts.NeedsYou != 1 || len(report.Items) != 2 {
					t.Fatalf("report=%+v err=%v", report, err)
				}
				old, err := d.ContinueRestart(t.Context(), scope, first.Resource)
				if err != nil || len(old.Results) != 1 || old.Results[0].Status != "stale" || len(recorder.calls) != 0 {
					t.Fatalf("old=%+v claims=%+v err=%v", old, recorder.calls, err)
				}
				result, err := d.ContinueRestart(t.Context(), scope, latest.Resource)
				if err != nil || len(result.Results) != 2 || len(recorder.calls) != 2 ||
					recorder.calls[0].SessionID == recorder.calls[1].SessionID {
					t.Fatalf("results=%+v claims=%+v err=%v", result, recorder.calls, err)
				}
				owner := reportScope(store.DefaultProfileID)
				snapshot, _, err := db.CaptureAttentionSnapshot(t.Context(), owner, []string{latest.NotificationID})
				if err != nil {
					t.Fatal(err)
				}
				if err := db.AcknowledgeAttentionSnapshot(
					t.Context(),
					owner,
					snapshot,
					latest.NotificationID,
				); err != nil {
					t.Fatal(err)
				}
				openReport(t, db, "rst-new")
				reportInterruption(t, db, "rst-new", store.DefaultProfileID, "sess-new")
				settleReport(t, db, "rst-new", now.Add(2*time.Minute))
				newest := reportNotices(t, db, store.DefaultProfileID, 1)[0]
				if newest.NotificationID == first.NotificationID || newest.Resource != "rst-new" {
					t.Fatalf("new notice=%+v", newest)
				}
			},
		)
	}
}

func openRestartLabQuestion(t *testing.T, d *Daemon, id string, timeout time.Duration) store.PendingInteraction {
	t.Helper()
	manager := d.sessions.(*session.Manager)
	active, ok := manager.Get(id)
	if !ok {
		t.Fatal("session missing before question")
	}
	scope := toolspkg.Scope{
		SessionID:   id,
		WorkspaceID: active.WorkspaceID,
		ProfileID:   active.ProfileID,
		AgentName:   "restart-lab",
	}
	d.clarify.timeout = timeout
	askClarificationWithContext(t.Context(), d.clarify, scope, toolspkg.ClarifyQuestion{
		Question: "Which currency?", Mode: toolspkg.ClarifyModeBlocking,
	})
	var question store.PendingInteraction
	testutil.Eventually(t, "persist a blocking question", 5*time.Second, func() bool {
		rows, err := manager.PendingInteractions(t.Context(), id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Kind != store.PendingInteractionKindClarify {
			return false
		}
		question = rows[0]
		return true
	})
	return question
}

func TestDaemonRestartQuestions(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix process signals")
	}
	driver := acpmock.RequireDriver(t)
	t.Run("Should retain a native question when the agent finishes after a tool error (IT-030)", func(t *testing.T) {
		t.Parallel()
		testRestartNativeQuestion(t, driver)
	})
	for _, mode := range []string{"restart", "SIGKILL"} {
		t.Run("Should preserve and answer a question after "+mode+" (IT-030)", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			restartLabFixture(t, root)
			first, report := startRestartLabDaemon(t, root, driver, "question", "first")
			id := report[0].ID
			if mode == "SIGKILL" {
				if err := first.cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				<-first.done
			} else {
				stopRestartLabDaemon(t, first)
			}
			next := bootRestartLabDaemon(t, root, driver, nil)
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			db := next.registry.(*globaldb.GlobalDB)
			info, err := next.sessions.Status(ctx, id)
			if err != nil || info.State != session.StateStopped ||
				session.BadgeForInfo(info) != session.BadgeWaitingForInput {
				t.Fatalf("session before answer = %+v, %v", info, err)
			}
			rows, err := db.ListPendingInteractions(ctx, id, nil)
			if err != nil || len(rows) != 1 || rows[0].Status != store.PendingInteractionStatusOrphaned ||
				rows[0].ExpiresAt == nil {
				t.Fatalf("open questions = %+v, %v", rows, err)
			}
			if len(info.PendingInteractions) != 1 ||
				info.PendingInteractions[0].InteractionID != rows[0].InteractionID ||
				info.PendingInteractions[0].ProviderRequestID != rows[0].ProviderRequestID {
				t.Fatalf("session detail lost the open question: %+v", info.PendingInteractions)
			}
			assertRestartQuestionItem(t, db, id, rows[0].TurnID, "needs_you")
			scope := toolspkg.Scope{
				Operator:    true,
				SessionID:   id,
				WorkspaceID: info.WorkspaceID,
				ProfileID:   info.ProfileID,
			}
			answerStarted := time.Now()
			answer, err := next.clarify.Answer(
				ctx,
				scope,
				rows[0].ProviderRequestID,
				toolspkg.ClarifyAnswerRequest{Text: "BRL"},
			)
			t.Logf("Restart answer including provider startup took %s", time.Since(answerStarted))
			if err != nil || answer.ResolvedAnswer != "BRL" {
				t.Fatalf("answer = %+v, %v", answer, err)
			}
			testutil.Eventually(t, "observe the question answer in ACP", 10*time.Second, func() bool {
				records, err := acpmock.ReadDiagnostics(
					filepath.Join(root, "runtime", "logs", "acpmock", "restart-lab.jsonl"),
				)
				if err != nil {
					return false
				}
				var prompts []string
				for _, record := range records {
					if record.TurnName == "answer-restart" {
						prompts = append(prompts, record.Prompt)
					}
				}
				if len(prompts) == 0 {
					return false
				}
				if len(prompts) != 1 || strings.Count(prompts[0], "[COMPOZY RESTART NOTE - NOT USER INPUT]") != 1 ||
					!strings.Contains(
						prompts[0],
						"You asked: Which currency?",
					) || !strings.Contains(prompts[0], "The operator answered: BRL") ||
					!strings.Contains(prompts[0], "Request it again if you still need it.") {
					t.Fatalf("restart answer prompts = %q", prompts)
				}
				return true
			})
			if err := next.sessions.(*session.Manager).WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			assertRestartQuestionItem(t, db, id, rows[0].TurnID, "continued")
		})
	}
	t.Run(
		"Should honor the original deadline across two boots and exclude personal cancellations (IT-032)",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			root := t.TempDir()
			restartLabFixture(t, root)
			first := bootRestartLabDaemon(t, root, driver, nil)
			active := createRestartNoteOwner(t, first, root)
			startRestartQuestionPrompt(t, first, active.ID)
			question := openRestartLabQuestion(t, first, active.ID, 12*time.Second)
			const canceledID = "sess-canceled-question"
			_, err := first.sessions.Create(
				ctx,
				&session.CreateOpts{Workspace: active.WorkspaceID, AgentName: "restart-lab",
					Type: session.SessionTypeUser, DesiredSessionID: canceledID},
			)
			if err != nil {
				t.Fatal(err)
			}
			startRestartQuestionPrompt(t, first, canceledID)
			canceled := openRestartLabQuestion(t, first, canceledID, time.Minute)
			if err := first.sessions.(*session.Manager).Stop(ctx, canceledID); err != nil {
				t.Fatal(err)
			}
			if err := first.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			second := bootRestartLabDaemon(t, root, driver, nil)
			db := second.registry.(*globaldb.GlobalDB)
			rows, err := db.ListPendingInteractions(ctx, active.ID, nil)
			if err != nil || len(rows) != 1 || rows[0].InteractionID != question.InteractionID ||
				rows[0].ExpiresAt == nil || !rows[0].ExpiresAt.Equal(*question.ExpiresAt) {
				t.Fatalf("first recovery = %+v, %v", rows, err)
			}
			if pending, err := db.ListPendingInteractions(ctx, canceledID, nil); err != nil || len(pending) != 0 {
				t.Fatalf("canceled session regained a question: %+v, %v", pending, err)
			}
			if _, err := second.clarify.Answer(ctx, toolspkg.Scope{
				Operator: true, SessionID: canceledID, WorkspaceID: active.WorkspaceID, ProfileID: active.ProfileID,
			}, canceled.ProviderRequestID, toolspkg.ClarifyAnswerRequest{Text: "BRL"}); !errors.Is(err, toolspkg.ErrClarifyCanceled) {
				t.Fatalf("answer after a personal stop = %v", err)
			}
			if err := second.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			third := bootRestartLabDaemon(t, root, driver, nil)
			testutil.Eventually(t, "the original question to expire", 18*time.Second, func() bool {
				info, err := third.sessions.Status(ctx, active.ID)
				return err == nil && info.Restart != nil && info.Restart.Reason == store.RestartQuestionExpired &&
					info.Restart.CanContinue
			})
			db = third.registry.(*globaldb.GlobalDB)
			expired, err := db.ListPendingInteractions(ctx, active.ID, []string{store.PendingInteractionStatusTimedOut})
			if err != nil || len(expired) != 1 || expired[0].InteractionID != question.InteractionID {
				t.Fatalf("expired question = %+v, %v", expired, err)
			}
			assertRestartQuestionItem(t, db, active.ID, question.TurnID, "needs_you")
		},
	)
}

// The provider treats a tool error as a result, writes another message and ends its turn.
// A shutdown must stop the provider before it can receive that result.
func testRestartNativeQuestion(t *testing.T, driver string) {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	restartLabFixture(t, root)
	path := filepath.Join(root, "fixture.json")
	fixture, err := acpmock.LoadFixture(path)
	if err != nil {
		t.Fatal(err)
	}
	agent := &fixture.Agents[0]
	agent.Turns = append(agent.Turns, acpmock.TurnFixture{
		Name: "native-question", Match: acpmock.TurnMatch{UserText: "ask for currency"},
		Steps: []acpmock.Step{
			{Kind: acpmock.StepKindNativeToolCall, ToolCallID: "currency", ToolID: string(toolspkg.ToolIDClarify),
				RawInput: []byte(`{"question":"Which currency?","mode":"blocking"}`)},
			{Kind: acpmock.StepKindAssistant, Text: "Currency call returned."},
		},
	})
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	executable := e2etest.BuildCompozyBinary(t)
	first := bootRestartLabWithPolicy(t, root, driver, nil, true, executable)
	active := createRestartNoteOwner(t, first, root)
	stream, err := first.sessions.Prompt(ctx, active.ID, "ask for currency")
	if err != nil {
		t.Fatal(err)
	}
	delivered := make(chan bool, 1)
	go func() {
		returned := false
		for event := range stream {
			returned = returned || strings.Contains(event.Text, "Currency call returned.")
		}
		delivered <- returned
	}()
	db := first.registry.(*globaldb.GlobalDB)
	var question store.PendingInteraction
	testutil.Eventually(t, "the provider to ask for currency", 15*time.Second, func() bool {
		rows, err := db.ListPendingInteractions(ctx, active.ID, nil)
		if err != nil || len(rows) != 1 || rows[0].Kind != store.PendingInteractionKindClarify {
			return false
		}
		question = rows[0]
		return true
	})
	first.mu.Lock()
	first.restartRequested = true
	first.mu.Unlock()
	started := time.Now()
	if err := first.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("shutdown with a blocked native question took %s (cooperative grace %s)",
		time.Since(started), compozyconfig.DefaultSessionStopConfig().CooperativeGrace)
	select {
	case returned := <-delivered:
		if returned {
			t.Fatal("the provider received the question result during shutdown")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the provider stream did not close")
	}
	next := bootRestartLabWithPolicy(t, root, driver, nil, true, executable)
	answer, err := next.clarify.Answer(ctx, toolspkg.Scope{
		Operator: true, SessionID: active.ID, WorkspaceID: active.WorkspaceID, ProfileID: active.ProfileID,
	}, question.ProviderRequestID, toolspkg.ClarifyAnswerRequest{Text: "BRL"})
	if err != nil || answer.ResolvedAnswer != "BRL" {
		t.Fatalf("native answer = %+v, %v", answer, err)
	}
	testutil.Eventually(t, "the provider to use the recovered answer", 10*time.Second, func() bool {
		rows, err := next.sessions.Events(ctx, active.ID, store.EventQuery{Type: acp.EventTypeAgentMessage})
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			event, err := transcript.UnmarshalAgentEvent(row.Content)
			if err == nil && strings.Contains(event.Text, "The refund uses BRL.") {
				return true
			}
		}
		return false
	})
}

func startRestartQuestionPrompt(t *testing.T, d *Daemon, id string) {
	t.Helper()
	stream, err := d.sessions.Prompt(t.Context(), id, "restart lab work")
	if err != nil {
		t.Fatal(err)
	}
	for event := range stream {
		if event.Type == acp.EventTypeAgentMessage {
			go func() {
				for range stream {
				}
			}()
			return
		}
	}
	t.Fatal("prompt ended before the question")
}

func assertRestartQuestionItem(t *testing.T, db *globaldb.GlobalDB, id, turn, want string) {
	t.Helper()
	var count int
	var kind, outcome string
	err := db.DB().QueryRowContext(t.Context(), `SELECT count(*),kind,outcome FROM daemon_restart_items
 WHERE session_id=? AND item_id=? AND kind IN ('turn','question')`, id, turn).Scan(&count, &kind, &outcome)
	if err != nil || count != 1 || kind != "question" || outcome != want {
		t.Fatalf("restart item = %d %q %q, %v", count, kind, outcome, err)
	}
}
