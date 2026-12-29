package acp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpwire"
	"github.com/compozy/compozy/internal/toolruntime"
)

func TestACPHelperProcess(_ *testing.T) {
	if os.Getenv(testHelperEnvKey) != "1" {
		return
	}

	scenario := os.Getenv(testHelperScenarioKey)
	if strings.HasPrefix(scenario, "auth_raw_") {
		runRawAuthHelperProcess(
			scenario,
			os.Getenv(testHelperFileKey),
			strings.TrimSpace(os.Getenv(testHelperCaptureKey)),
		)
		return
	}

	agent := &helperACPAgent{
		ready:    make(chan struct{}),
		scenario: os.Getenv(testHelperScenarioKey),
		filePath: os.Getenv(testHelperFileKey),
	}
	input := io.Reader(os.Stdin)
	var captureFile *os.File
	capturePath := strings.TrimSpace(os.Getenv(testHelperCaptureKey))
	if capturePath != "" {
		var err error
		captureFile, err = os.Create(capturePath)
		if err != nil {
			if _, printErr := fmt.Fprintf(os.Stderr, "create capture file: %v\n", err); printErr != nil {
				os.Exit(1)
			}
			os.Exit(1)
		}
		input = io.TeeReader(os.Stdin, captureFile)
	}

	output := io.Writer(os.Stdout)
	if scenario == "compaction_usage" && agent.filePath == "totals" {
		output = acpwire.WithPromptUsage(output)
	}
	conn := acpsdk.NewAgentSideConnection(agent, output, input)
	agent.conn = conn
	close(agent.ready)
	<-conn.Done()
	if captureFile != nil {
		if err := captureFile.Close(); err != nil {
			if _, printErr := fmt.Fprintf(os.Stderr, "close capture file: %v\n", err); printErr != nil {
				os.Exit(1)
			}
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func TestACPWrapperProcess(_ *testing.T) {
	if os.Getenv(testWrapperEnvKey) != "1" {
		return
	}

	bin, err := os.Executable()
	if err != nil {
		if _, printErr := fmt.Fprintf(os.Stderr, "resolve test binary: %v\n", err); printErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}

	cmd := exec.CommandContext(context.Background(), bin, "-test.run=TestACPHelperProcess")
	cmd.Env = append([]string(nil), os.Environ()...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		if _, printErr := fmt.Fprintf(os.Stderr, "start wrapped helper: %v\n", err); printErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}

	if pidFile := strings.TrimSpace(os.Getenv(testWrapperPIDFileEnvKey)); pidFile != "" {
		if writeErr := os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); writeErr != nil {
			if _, printErr := fmt.Fprintf(os.Stderr, "write pid file: %v\n", writeErr); printErr != nil {
				os.Exit(1)
			}
			if killErr := cmd.Process.Kill(); killErr != nil {
				if _, printErr := fmt.Fprintf(os.Stderr, "kill wrapped helper: %v\n", killErr); printErr != nil {
					os.Exit(1)
				}
			}
			os.Exit(1)
		}
	}

	if err := cmd.Wait(); err != nil {
		if _, printErr := fmt.Fprintf(os.Stderr, "wrapped helper exited: %v\n", err); printErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}

	os.Exit(0)
}

func TestDriverRejectsUninitializedProcessState(t *testing.T) {
	t.Parallel()

	driver := New()

	t.Run("Should prompt requires connection", func(t *testing.T) {
		t.Parallel()

		proc := &AgentProcess{SessionID: "session-1"}
		events, err := driver.Prompt(t.Context(), proc, PromptRequest{
			TurnID:  "turn-1",
			Message: "hello",
		})
		if err == nil {
			t.Fatalf("Prompt() error = nil, want %v", errProcessConnectionUninitialized)
		}
		if !errors.Is(err, errProcessConnectionUninitialized) {
			t.Fatalf("Prompt() error = %v, want %v", err, errProcessConnectionUninitialized)
		}
		if events != nil {
			t.Fatalf("Prompt() events = %v, want nil", events)
		}
	})

	t.Run("Should cancel requires connection and does not panic", func(t *testing.T) {
		t.Parallel()

		proc := &AgentProcess{SessionID: "session-1"}
		var (
			err    error
			panicV any
		)
		func() {
			defer func() {
				panicV = recover()
			}()
			err = driver.Cancel(t.Context(), proc)
		}()

		if panicV != nil {
			t.Fatalf("Cancel() panicked: %v", panicV)
		}
		if !errors.Is(err, errProcessConnectionUninitialized) {
			t.Fatalf("Cancel() error = %v, want %v", err, errProcessConnectionUninitialized)
		}
	})

	t.Run("Should stop requires lifecycle", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()

		err := driver.Stop(ctx, &AgentProcess{})
		if err == nil {
			t.Fatalf("Stop() error = nil, want %v", errProcessLifecycleUninitialized)
		}
		if !errors.Is(err, errProcessLifecycleUninitialized) {
			t.Fatalf("Stop() error = %v, want %v", err, errProcessLifecycleUninitialized)
		}
	})
}

func TestAgentProcessExitLifecycle(t *testing.T) {
	t.Run("Should close retained stdout before joining ACP child work", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			handle := newFakeHandle(t.TempDir())
			t.Cleanup(func() {
				if err := handle.stdoutWriter.Close(); err != nil {
					t.Errorf("close retained stdout writer: %v", err)
				}
			})
			close(handle.done)
			processCtx, cancelProcess := context.WithCancel(t.Context())
			defer cancelProcess()
			proc := &AgentProcess{
				handle: handle, processCtx: processCtx, cancelProcess: cancelProcess,
				done: make(chan struct{}),
			}
			New().configureAgentConnection(proc, handle, nil)
			run, ok := proc.beginChildTask()
			if !ok {
				t.Fatal("beginChildTask() rejected initial work")
			}
			proc.startReservedChildTask(run, func() { <-proc.conn.Done() })
			proc.waitForExit(t.Context(), defaultProcessRecordTimeout)
			select {
			case <-proc.Done():
			default:
				t.Fatal("process Done remained open after output drain")
			}
			if err := proc.Wait(); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Wait() error = %v, want output drain deadline", err)
			}
			if _, err := handle.stdoutWriter.Write([]byte("late output")); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("write after process completion error = %v, want closed pipe", err)
			}
		})
	})

	t.Run("Should log a closed connection at DEBUG with its session", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			handle := newFakeHandle(t.TempDir())
			processCtx, cancelProcess := context.WithCancel(t.Context())
			defer cancelProcess()
			proc := &AgentProcess{
				handle: handle, processCtx: processCtx, cancelProcess: cancelProcess,
				done: make(chan struct{}), compozySessionID: "sess-closed",
			}
			var logs strings.Builder
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			New(WithLogger(logger)).configureAgentConnection(proc, handle, nil)
			if err := handle.finish(); err != nil {
				t.Fatal(err)
			}
			<-proc.conn.Done()
			synctest.Wait()
			for _, fragment := range []string{"level=DEBUG", `msg="connection closed"`, "session_id=sess-closed"} {
				if !strings.Contains(logs.String(), fragment) {
					t.Fatalf("connection log = %q, want %s", logs.String(), fragment)
				}
			}
		})
	})

	t.Run("Should surface a process crash", func(t *testing.T) {
		t.Parallel()

		driver := New()
		proc := startHelperProcess(t, driver, "crash_on_prompt", "", StartOpts{})

		eventsCh, err := driver.Prompt(testutil.Context(t), proc, PromptRequest{
			TurnID:  "turn-crash",
			Message: "trigger crash",
		})
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}

		events := collectEvents(t, eventsCh)
		if len(events) == 0 || events[len(events)-1].Type != EventTypeError {
			t.Fatalf("Prompt() last event = %#v, want error", events)
		}

		waitErr := waitForProcess(t, proc)
		if waitErr == nil {
			t.Fatal("Wait() error = nil, want process crash")
		}
	})

	t.Run("Should close Done only after accepted child work stops", func(t *testing.T) {
		t.Parallel()

		processCtx, cancelProcess := context.WithCancel(testutil.Context(t))
		proc := &AgentProcess{
			processCtx:    processCtx,
			cancelProcess: cancelProcess,
			done:          make(chan struct{}),
		}
		started := make(chan struct{})
		release := make(chan struct{})
		finished := make(chan struct{})
		run, ok := proc.beginChildTask()
		if !ok {
			t.Fatal("beginChildTask() rejected initial work")
		}
		proc.startReservedChildTask(run, func() {
			close(started)
			<-release
			close(finished)
		})
		<-started

		go proc.waitForExit(testutil.Context(t), defaultProcessRecordTimeout)
		select {
		case <-proc.Done():
			t.Fatal("Done() closed before child work stopped")
		default:
		}

		close(release)
		<-proc.Done()
		select {
		case <-finished:
		default:
			t.Fatal("Done() closed before child finalizer returned")
		}
		if _, admitted := proc.beginChildTask(); admitted {
			t.Fatal("beginChildTask() admitted work after Done()")
		}
	})
}

func TestDriverCancelPreservesTurnScope(t *testing.T) {
	t.Parallel()

	t.Run("Should leave a completed turn and the next turn untouched", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "late-cancel.jsonl")
		proc := startHelperProcess(t, driver, "echo_prompt", "", StartOpts{
			Env: helperEnvWithCapture("echo_prompt", "", captureFile),
		})
		t.Cleanup(func() {
			stopProcess(t, driver, proc)
		})

		firstEvents, err := driver.Prompt(t.Context(), proc, PromptRequest{
			TurnID:  "turn-before-late-cancel",
			Message: "before late cancel",
		})
		if err != nil {
			t.Fatalf("Prompt(first turn) error = %v", err)
		}
		collectEvents(t, firstEvents)

		if err := driver.Cancel(t.Context(), proc); err != nil {
			t.Fatalf("Cancel(after completed turn) error = %v", err)
		}
		if got := len(captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionCancel)); got != 0 {
			t.Fatalf("session/cancel notifications after late cancel = %d, want 0", got)
		}

		secondEvents, err := driver.Prompt(t.Context(), proc, PromptRequest{
			TurnID:  "turn-after-late-cancel",
			Message: "after late cancel",
		})
		if err != nil {
			t.Fatalf("Prompt(next turn) error = %v", err)
		}
		events := collectEvents(t, secondEvents)
		if len(events) == 0 || events[0].Type != EventTypeAgentMessage || events[0].Text != "after late cancel" {
			t.Fatalf("Prompt(next turn) events = %#v, want echoed agent message", events)
		}
	})

	t.Run("Should cancel an active turn locally without canceling the session", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "active-cancel.jsonl")
		proc := startHelperProcess(t, driver, "block_prompt_until_cancel", "", StartOpts{
			Env: helperEnvWithCapture("block_prompt_until_cancel", "", captureFile),
		})
		t.Cleanup(func() {
			stopProcess(t, driver, proc)
		})

		eventsCh, err := driver.Prompt(t.Context(), proc, PromptRequest{
			TurnID:  "turn-active-cancel",
			Message: "block until canceled",
		})
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		startCtx, cancelStart := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancelStart()
		select {
		case event := <-eventsCh:
			if event.Type != EventTypeAgentMessage || event.Text != "blocking" {
				t.Fatalf("first prompt event = %#v, want blocking agent message", event)
			}
		case <-startCtx.Done():
			t.Fatal("Prompt() did not start before test context expired")
		}

		if err := driver.Cancel(t.Context(), proc); err != nil {
			t.Fatalf("Cancel(active turn) error = %v", err)
		}
		collectEvents(t, eventsCh)
		if got := len(captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionCancel)); got != 0 {
			t.Fatalf("session/cancel notifications after active cancel = %d, want 0", got)
		}
	})
}

func TestStopManagedProcessRespectsContext(t *testing.T) {
	t.Run("Should honor caller deadline and reap the managed process", func(t *testing.T) {
		t.Parallel()

		driver := New(WithStopTimeout(5 * time.Second))
		managed, err := subprocess.Launch(t.Context(), subprocess.LaunchConfig{
			Command:          "sh",
			Args:             []string{"-c", "sleep 30"},
			DisableTransport: true,
			ShutdownTimeout:  time.Second,
		})
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}

		identityStartedAt, err := procutil.StartedAt(managed.PID())
		if err != nil {
			t.Fatal(err)
		}
		proc := &AgentProcess{
			managed:   managed,
			StartedAt: identityStartedAt,
			done:      make(chan struct{}),
		}
		go proc.waitForExit(context.Background(), defaultProcessRecordTimeout)
		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if shutdownErr := managed.Shutdown(cleanupCtx); shutdownErr != nil {
				t.Errorf("managed.Shutdown() error = %v", shutdownErr)
			}
			select {
			case <-proc.Done():
			case <-cleanupCtx.Done():
				t.Errorf("process did not exit during cleanup: %v", cleanupCtx.Err())
			}
		})

		stopCtx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		defer cancel()

		startedAt := time.Now()
		err = driver.Stop(stopCtx, proc)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Stop() error = %v, want context deadline exceeded", err)
		}
		if elapsed := time.Since(startedAt); elapsed > time.Second {
			t.Fatalf("Stop() elapsed = %v, want <= 1s", elapsed)
		}
		select {
		case <-proc.Done():
		default:
			t.Fatal("Stop() returned before forced process cleanup completed")
		}
	})
}

func TestRegisterAgentProcessRetainsRegistryWithoutAgentPID(t *testing.T) {
	t.Run("Should keep registry available for terminal tracking before an agent PID exists", func(t *testing.T) {
		t.Parallel()

		registry := toolruntime.NewRegistry(nil)
		driver := &Driver{processRegistry: registry}
		process := &AgentProcess{PID: 0}

		if err := driver.registerAgentProcess(t.Context(), process); err != nil {
			t.Fatalf("registerAgentProcess(PID=0) error = %v", err)
		}
		if process.processRegistry != registry {
			t.Fatalf("process.processRegistry = %p, want %p", process.processRegistry, registry)
		}
		if process.processRecord != nil {
			t.Fatalf("process.processRecord = %#v, want nil for PID-less agent", process.processRecord)
		}
	})
}

// Invariant: initial process registration follows startup cancellation and its budget.
// Owner: ACP process lifecycle; canonical suite: client_process_lifecycle_test.go.
func TestRegisterAgentProcessUsesStartupContext(t *testing.T) {
	t.Parallel()
	for _, canceled := range []bool{false, true} {
		name := "Should retain the startup budget for the initial checkpoint"
		if canceled {
			name = "Should honor startup cancellation during the initial checkpoint"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &failingToolRuntimeStore{
				upsertFn: func(ctx context.Context, _ toolruntime.ProcessRecord) error { return ctx.Err() },
			}
			driver := New(
				WithProcessRegistry(toolruntime.NewRegistry(store)),
				WithProcessRecordTimeout(time.Nanosecond),
			)
			ctx, cancel := context.WithCancel(testutil.Context(t))
			defer cancel()
			if canceled {
				cancel()
			}
			process := &AgentProcess{PID: os.Getpid(), SessionID: "register-startup", Command: "test-agent"}
			err := driver.registerAgentProcess(ctx, process)
			if canceled {
				if !errors.Is(err, context.Canceled) || process.processRecord != nil {
					t.Fatalf(
						"registerAgentProcess() error = %v, handle = %v, want canceled without a handle",
						err,
						process.processRecord,
					)
				}
				return
			}
			if err != nil || process.processRecord == nil {
				t.Fatalf(
					"registerAgentProcess() error = %v, handle = %v, want successful checkpoint",
					err,
					process.processRecord,
				)
			}
		})
	}
}

func TestProcessRecordContext(t *testing.T) {
	t.Run("Should detach cancellation while preserving a bounded deadline", func(t *testing.T) {
		t.Parallel()

		parent, cancelParent := context.WithCancel(t.Context())
		cancelParent()

		ctx, cancel := processRecordContext(parent, 25*time.Millisecond)
		defer cancel()
		if err := ctx.Err(); err != nil {
			t.Fatalf("processRecordContext() err = %v, want detached from parent cancellation", err)
		}
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("processRecordContext() deadline missing")
		}
		if remaining := time.Until(deadline); remaining <= 0 || remaining > time.Second {
			t.Fatalf("processRecordContext() remaining deadline = %s, want bounded positive deadline", remaining)
		}
	})
}

func TestCheckpointProcessOwnerWrapsCheckpointErrors(t *testing.T) {
	t.Run("Should add ACP context while preserving checkpoint root error", func(t *testing.T) {
		t.Parallel()

		root := errors.New("checkpoint failed")
		registry := toolruntime.NewRegistry(&failingToolRuntimeStore{updateErr: root})
		handle, err := registry.Register(t.Context(), toolruntime.RegisterConfig{
			Source:  toolruntime.ProcessSourceACPAgent,
			Owner:   toolruntime.ProcessOwner{SessionID: "old-session"},
			Command: "agent",
		})
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		process := &AgentProcess{
			SessionID:     "new-session",
			processRecord: handle,
		}

		err = process.checkpointProcessOwner(t.Context())
		if !errors.Is(err, root) || !strings.Contains(err.Error(), "checkpoint process owner") {
			t.Fatalf("checkpointProcessOwner() error = %v, want ACP context wrapping root", err)
		}
	})
}

func TestACPControlRequestDeadlines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		options []Option
		method  string
		want    time.Duration
	}{
		{name: "Should budget cold session creation separately", method: acpsdk.AgentMethodSessionNew, want: 90 * time.Second},
		{name: "Should budget session loading separately", method: acpsdk.AgentMethodSessionLoad, want: 90 * time.Second},
		{name: "Should budget session resume separately", method: acpsdk.AgentMethodSessionResume, want: 90 * time.Second},
		{name: "Should retain the ordinary control budget", method: acpsdk.AgentMethodInitialize, want: 30 * time.Second},
		{name: "Should preserve an explicitly configured thirty second budget", options: []Option{WithControlTimeout(30 * time.Second)}, method: acpsdk.AgentMethodSessionNew, want: 30 * time.Second},
		{name: "Should preserve an explicit load override", options: []Option{WithControlTimeout(45 * time.Second)}, method: acpsdk.AgentMethodSessionLoad, want: 45 * time.Second},
		{name: "Should preserve an explicit resume override", options: []Option{WithControlTimeout(45 * time.Second)}, method: acpsdk.AgentMethodSessionResume, want: 45 * time.Second},
		{name: "Should resolve nonpositive overrides to method defaults", options: []Option{WithControlTimeout(-time.Second)}, method: acpsdk.AgentMethodSessionNew, want: 90 * time.Second},
		{name: "Should resolve nonpositive load overrides to method defaults", options: []Option{WithControlTimeout(-time.Second)}, method: acpsdk.AgentMethodSessionLoad, want: 90 * time.Second},
		{name: "Should resolve nonpositive resume overrides to method defaults", options: []Option{WithControlTimeout(-time.Second)}, method: acpsdk.AgentMethodSessionResume, want: 90 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			driver := New(tc.options...)
			process := &AgentProcess{controlTimeout: driver.controlTimeout}
			if got := process.controlRequestTimeout(tc.method); got != tc.want {
				t.Fatalf("control timeout = %s, want %s", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name, scenario, method, resume, model string
		wantLoadTimeout                       bool
	}{
		{name: "Should bound initialize", scenario: "stall_initialize", method: acpsdk.AgentMethodInitialize},
		{name: "Should bound session creation", scenario: "stall_new", method: acpsdk.AgentMethodSessionNew},
		{name: "Should bound session loading", scenario: "stall_load", method: acpsdk.AgentMethodSessionLoad,
			resume: "existing", wantLoadTimeout: true},
		{name: "Should bound session mode negotiation", scenario: "stall_mode", method: acpsdk.AgentMethodSessionSetMode},
		{name: "Should bound session option negotiation", scenario: "stall_config", method: acpsdk.AgentMethodSessionSetConfigOption,
			model: "other-model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			driver := New(WithControlTimeout(500*time.Millisecond), WithStopTimeout(time.Second), WithStartAttempts(2))
			renewals := 0
			proc, err := driver.Start(
				t.Context(),
				StartOpts{
					AgentName:       "silent-agent",
					Command:         helperCommand(t),
					Cwd:             t.TempDir(),
					Env:             helperEnv(tc.scenario, ""),
					ResumeSessionID: tc.resume,
					Permissions:     compozyconfig.PermissionModeApproveAll,
					PreferredModel:  tc.model,
					MCPStartup: &MCPStartupHooks{Renew: func(context.Context) ([]compozyconfig.MCPServer, error) {
						renewals++
						return []compozyconfig.MCPServer{{Name: "hosted", Command: "replacement"}}, nil
					}},
				},
			)
			if (tc.scenario == "stall_new" && renewals != 1) || (tc.scenario != "stall_new" && renewals != 0) {
				t.Fatalf("hosted launch renewals for %s = %d", tc.method, renewals)
			}
			if proc != nil || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), tc.method) {
				t.Fatalf("Start() = %v, %v, want stage deadline", proc, err)
			}
			if got := IsLoadSessionTimeout(err); got != tc.wantLoadTimeout {
				t.Fatalf("IsLoadSessionTimeout() = %v, want %v; error = %v", got, tc.wantLoadTimeout, err)
			}
		})
	}
	t.Run("Should preserve caller cancellation", func(t *testing.T) {
		t.Parallel()
		driver := New(WithControlTimeout(time.Minute))
		proc := startHelperProcess(t, driver, "echo_prompt", "", StartOpts{})
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := proc.sendControlRequest[acpsdk.NewSessionResponse](ctx,
			acpsdk.AgentMethodSessionNew,
			acpsdk.NewSessionRequest{},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("control call error = %v, want canceled", err)
		}
	})
	t.Run("Should allow prompts to outlive the control budget", func(t *testing.T) {
		t.Parallel()
		driver := New(WithControlTimeout(200 * time.Millisecond))
		proc := startHelperProcess(t, driver, "block_prompt_until_cancel", "", StartOpts{})
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		events, err := driver.Prompt(t.Context(), proc, PromptRequest{TurnID: "long-turn", Message: "wait"})
		if err != nil {
			t.Fatal(err)
		}
		if event := <-events; event.Text != "blocking" {
			t.Fatalf("prompt event = %#v", event)
		}
		timer := time.NewTimer(2 * driver.controlTimeout)
		defer timer.Stop()
		select {
		case event, ok := <-events:
			t.Fatalf("prompt terminated during control budget: %#v, %t", event, ok)
		case <-timer.C:
		}
		if err := driver.Cancel(t.Context(), proc); err != nil {
			t.Fatal(err)
		}
		collectEvents(t, events)
	})
}
