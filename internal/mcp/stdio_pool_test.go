package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	stdioPoolHelperEnv       = "COMPOZY_MCP_STDIO_POOL_HELPER"
	stdioPoolLaunchLogEnv    = "COMPOZY_MCP_STDIO_POOL_LAUNCH_LOG"
	stdioPoolStartDelayEnv   = "COMPOZY_MCP_STDIO_POOL_START_DELAY"
	stdioPoolCrashOnStartEnv = "COMPOZY_MCP_STDIO_POOL_CRASH_ON_START"
	stdioPoolSecretEnv       = "COMPOZY_MCP_STDIO_POOL_SECRET"
	stdioPoolSecretSource    = "COMPOZY_MCP_STDIO_POOL_SECRET_SOURCE"
	stdioPoolSecretValue     = "pool-secret-value-7f3a"
	stdioPoolCrashMessage    = "crash"
	stdioPoolHangMessage     = "hang"
	stdioPoolSocketEnv       = "COMPOZY_MCP_STDIO_POOL_SOCKET"
	stdioPoolSocketName      = "service.sock"
	stdioPoolSocketFailure   = "fixture could not connect to its socket"
	stdioPoolChildEnv        = "COMPOZY_MCP_STDIO_POOL_CHILD"
	stdioPoolChildArg        = "--child"
)

func TestStdioSessionPool(t *testing.T) {
	t.Run("Should reuse a saved catalog until the first call after restart", testSavedCatalogStdioRestart)
	t.Run("Should recycle only after stdio response deadlines and back off by target", func(t *testing.T) {
		t.Parallel()

		// Invariant: only a deadline owned by the RPC increments the pool's failure history.
		// Owner: stdio executor and pool; canonical suite: TestStdioSessionPool.
		synctest.Test(t, func(t *testing.T) {
			var logs bytes.Buffer
			pool := &StdioSessionPool{cfg: normalizeStdioPoolConfig(StdioPoolConfig{
				Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
			})}
			target := mcpauth.Target{ServerName: "slow-fixture", Scope: mcpauth.ScopeUser}
			spec := mcpStdioSpec{slot: "fixture", target: target, digest: "fixture-v1"}
			slot := &stdioSlot{target: target}
			session := &stdioSession{slot: slot, digest: spec.digest, sem: make(chan struct{}, 1)}
			slot.current = session
			pool.slots = map[string]*stdioSlot{spec.slot: slot}

			executor := &CallExecutor{timeout: 5 * time.Second}
			exchange := func(callerBudget, admissionDelay time.Duration) {
				caller, cancel := context.WithTimeout(t.Context(), callerBudget)
				defer cancel()
				ctx, cancelCall := executor.callContext(caller)
				defer cancelCall()
				time.Sleep(admissionDelay)
				session.inFlight++
				lease := &stdioLease{pool: pool, session: session}
				client := &managedMCPClient{
					release: lease.release, ping: func(context.Context) error { return nil },
				}
				rpc, cancelRPC := exchangeContext(ctx, client, 3*time.Second)
				defer cancelRPC()
				<-rpc.Done()
				client.observeExchange(rpc, rpc.Err())
				if err := closeMCPClient(client); err != nil {
					t.Fatalf("closeMCPClient() = %v", err)
				}
			}
			for range 2 * stdioRetireAfterTimeouts {
				exchange(100*time.Millisecond, 0)
				exchange(10*time.Second, 4*time.Second)
			}
			if got, err := pool.sessionFor(spec); err != nil || got != session {
				t.Fatalf("sessionFor() after caller deadlines = %p, %v, want existing child", got, err)
			}
			for range stdioRetireAfterTimeouts {
				exchange(4*time.Second, 0)
			}
			if _, err := pool.sessionFor(spec); err == nil || !strings.Contains(err.Error(), "backing off") {
				t.Fatalf("sessionFor() after response deadlines = %v, want cooldown", err)
			}
			for _, want := range []string{
				"mcp: recycling unresponsive stdio server", `"server":"slow-fixture"`, `"scope":"user"`,
			} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("retirement log missing %q", want)
				}
			}
		})
	})

	// Invariant: a tool call counts against the child only when its own limit ends and the child is silent.
	// Owner: stdio executor and pool; canonical suite: TestStdioSessionPool.
	for _, tc := range []struct {
		name          string
		callerTimeout time.Duration
		cancel        bool
		ping          error
		want          stdioExchangeOutcome
		alive         bool
	}{
		{name: "Should count a tool limit when the child does not answer a ping", callerTimeout: 2 * time.Second,
			ping: context.DeadlineExceeded, want: stdioExchangeTimedOut},
		{name: "Should not count a slow tool when the child answers a ping", callerTimeout: 2 * time.Second,
			want: stdioExchangeSucceeded, alive: true},
		{name: "Should accept a refused ping as a sign of life", callerTimeout: 2 * time.Second,
			ping: &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "unknown method"},
			want: stdioExchangeSucceeded, alive: true},
		{name: "Should exclude the caller deadline", callerTimeout: 100 * time.Millisecond},
		{name: "Should exclude caller cancellation", callerTimeout: 2 * time.Second, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				caller, cancel := context.WithTimeout(t.Context(), tc.callerTimeout)
				defer cancel()
				ctx, budget := startToolCallBudget(caller, "slow-fixture", time.Second)
				defer budget.stop()
				client := &managedMCPClient{
					release: func(stdioExchangeOutcome) {}, ping: func(context.Context) error { return tc.ping },
				}
				if tc.cancel {
					cancel()
				}
				<-ctx.Done()
				if alive := observeToolExchange(ctx, client, ctx.Err()); alive != tc.alive {
					t.Fatalf("observeToolExchange() = %t, want %t", alive, tc.alive)
				}
				if client.exchange != tc.want {
					t.Fatalf(
						"tool exchange = %v, want %v, context cause %v",
						client.exchange,
						tc.want,
						context.Cause(ctx),
					)
				}
			})
		})
	}

	// Invariant: long tool calls hold the call slots only, so discovery continues and a call that cannot
	// start names the reason. Owner: stdio pool admission; canonical suite: TestStdioSessionPool.
	t.Run("Should report a busy server and still admit discovery", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			pool := &StdioSessionPool{cfg: normalizeStdioPoolConfig(StdioPoolConfig{})}
			spec := mcpStdioSpec{
				slot: "fixture", target: mcpauth.Target{ServerName: "busy-fixture"}, digest: "fixture-v1",
			}
			slot := &stdioSlot{target: spec.target}
			session := &stdioSession{
				slot: slot, digest: spec.digest, sem: make(chan struct{}, 1), ready: make(chan struct{}),
			}
			close(session.ready)
			slot.current = session
			pool.slots = map[string]*stdioSlot{spec.slot: slot}

			running, err := pool.acquire(t.Context(), spec, time.Minute)
			if err != nil {
				t.Fatalf("acquire(first call) error = %v", err)
			}
			_, err = pool.acquire(t.Context(), spec, time.Minute)
			requireReason(t, err, toolspkg.ReasonCallTimedOut)
			busy, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || !strings.Contains(busy.PublicMessage, "did not start") ||
				!strings.Contains(busy.PublicMessage, "max_concurrent_calls") {
				t.Fatalf("busy error = %#v, want the call slot explanation", err)
			}
			for range stdioRetireAfterTimeouts {
				discovery, err := pool.acquire(t.Context(), spec, 0)
				if err != nil {
					t.Fatalf("acquire(discovery) error = %v", err)
				}
				discovery.release(stdioExchangeTimedOut)
			}
			if got, err := pool.sessionFor(spec); err != nil || got != session {
				t.Fatalf("sessionFor() = %p, %v, want the busy child kept", got, err)
			}
			running.release(stdioExchangeSucceeded)
			next, err := pool.acquire(t.Context(), spec, time.Minute)
			if err != nil {
				t.Fatalf("acquire(after release) error = %v", err)
			}
			next.release(stdioExchangeSucceeded)
		})
	})

	t.Run("Should keep a child that answers a ping after its tool calls reach their limit", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		descriptor := requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		limited := fixture.server
		limited.ToolTimeout = "50ms"
		executor := fixture.executorFor(t, limited)
		for range stdioRetireAfterTimeouts {
			_, err := executor.CallTool(testContext(t), descriptor.Source, toolspkg.MCPToolCallRequest{
				ToolID: descriptor.ID, RawToolName: descriptor.RawName,
				Input: json.RawMessage(`{"message":"` + stdioPoolHangMessage + `"}`),
			})
			requireReason(t, err, toolspkg.ReasonCallTimedOut)
		}
		result := callMCPTool(t, fixture.executor, descriptor, json.RawMessage(`{"message":"still here"}`))
		if result.Preview != "echo: still here" {
			t.Fatalf("CallTool().Preview = %q, want echo: still here", result.Preview)
		}
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want the slow child kept", got)
		}
	})

	t.Run("Should name the start limit of a child that does not finish its start", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{ConnectTimeout: 50 * time.Millisecond}, map[string]string{
			stdioPoolStartDelayEnv: "1s",
		})
		_, err := fixture.executor.ListTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonCallTimedOut)
		if !strings.Contains(err.Error(), "[mcp.stdio].connect_timeout") {
			t.Fatalf("start timeout error = %v, want the setting that changes the limit", err)
		}
	})

	t.Run("Should keep an off server from starting for discovery or invocation", func(t *testing.T) {
		t.Parallel()
		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		disabled := fixture.server
		disabled.Disabled = new(true)
		executor := fixture.executorFor(t, disabled)

		_, err := executor.DiscoverTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonSourceDisabled)
		_, err = executor.CallTool(testContext(t), fixture.source(), toolspkg.MCPToolCallRequest{
			ToolID: "mcp__pooled__echo", RawToolName: "echo", Input: json.RawMessage(`{"message":"ignored"}`),
		})
		requireReason(t, err, toolspkg.ReasonSourceDisabled)
		if launches := fixture.launches(); launches != 0 {
			t.Fatalf("off stdio server started %d times", launches)
		}
	})

	t.Run("Should reuse one stdio child for discovery and concurrent tool calls", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		descriptor := requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		var wg sync.WaitGroup
		errs := make(chan error, 12)
		for index := range 12 {
			wg.Go(func() {
				result, err := fixture.executor.CallTool(testContext(t), descriptor.Source, toolspkg.MCPToolCallRequest{
					ToolID:      descriptor.ID,
					RawToolName: descriptor.RawName,
					Input:       json.RawMessage(fmt.Sprintf(`{"message":"call-%d"}`, index)),
				})
				if err == nil && result.Preview != fmt.Sprintf("echo: call-%d", index) {
					err = fmt.Errorf("result.Preview = %q", result.Preview)
				}
				errs <- err
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("CallTool() error = %v", err)
			}
		}
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want 1 for discovery plus 12 calls", got)
		}
	})

	t.Run("Should answer cached discovery without relaunching an idle-closed child", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{IdleTimeout: 100 * time.Millisecond}, nil)
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		fixture.waitForNoSession(t)
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want cached discovery to skip relaunch", got)
		}
	})

	t.Run("Should report a crashed child during backoff instead of cached tools", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{backoffInitial: time.Minute}, nil)
		fixture.crash(t)
		_, err := fixture.executor.ListTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonMCPUnreachable)
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want no relaunch during backoff", got)
		}
	})

	t.Run("Should not mark a failed server healthy from cached discovery", func(t *testing.T) {
		t.Parallel()

		registry := NewRuntimeHealthRegistry()
		healthKey := RuntimeHealthKey{InstanceName: "kit", BundleGeneration: "generation-a", ServerName: "pooled"}
		fixture := newStdioPoolFixture(t, StdioPoolConfig{backoffInitial: 100 * time.Millisecond}, nil)
		executor, err := NewMCPCallExecutor(
			ServerResolverFunc(func(context.Context, toolspkg.SourceRef, string) (ResolvedServer, error) {
				return ResolvedServer{
					Server: fixture.server, Target: fixture.target(), HealthKey: healthKey,
				}, nil
			}),
			WithDefinitionDigestKey([]byte("test installation key")),
			WithStdioSessionPool(fixture.pool),
			WithRuntimeHealthRegistry(registry),
			WithSecretLookup(stdioPoolSecretLookup),
		)
		if err != nil {
			t.Fatalf("NewMCPCallExecutor() error = %v", err)
		}
		fixture.executor = executor
		fixture.crash(t)
		if registry.Ready(healthKey) {
			t.Fatal("runtime health Ready() = true after the child crashed")
		}
		time.Sleep(200 * time.Millisecond)
		requireMCPDescriptor(t, executor, fixture.server.Name, "mcp__pooled__echo")
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want cached discovery after backoff", got)
		}
		if registry.Ready(healthKey) {
			t.Fatal("runtime health Ready() = true after cached discovery, want the crash retained")
		}
	})

	t.Run("Should keep a slow first launch alive past the caller deadline", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, map[string]string{
			stdioPoolStartDelayEnv: "600ms",
		})
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err := fixture.executor.ListTools(ctx, fixture.source())
		requireReason(t, err, toolspkg.ReasonCallTimedOut)

		tools, err := fixture.executor.ListTools(testContext(t), fixture.source())
		if err != nil || len(tools) != 1 {
			t.Fatalf("ListTools() after slow start = %d tools, error %v; want the pending launch", len(tools), err)
		}
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want the slow launch reused", got)
		}
	})

	t.Run("Should back off after a child exits instead of relaunching per call", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{backoffInitial: 2 * time.Second}, nil)
		descriptor := requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		crash := toolspkg.MCPToolCallRequest{
			ToolID: descriptor.ID, RawToolName: descriptor.RawName,
			Input: json.RawMessage(`{"message":"` + stdioPoolCrashMessage + `"}`),
		}
		if _, err := fixture.executor.CallTool(testContext(t), descriptor.Source, crash); err == nil {
			t.Fatal("CallTool(crash) error = nil, want child exit failure")
		}
		fixture.waitForNoSession(t)
		echo := toolspkg.MCPToolCallRequest{
			ToolID: descriptor.ID, RawToolName: descriptor.RawName, Input: json.RawMessage(`{"message":"again"}`),
		}
		_, err := fixture.executor.CallTool(testContext(t), descriptor.Source, echo)
		requireReason(t, err, toolspkg.ReasonMCPUnreachable)
		if !strings.Contains(err.Error(), "backing off") {
			t.Fatalf("CallTool() during backoff error = %v, want backoff diagnostic", err)
		}
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches during backoff = %d, want 1", got)
		}

		deadline := time.Now().Add(15 * time.Second)
		for {
			_, err := fixture.executor.CallTool(testContext(t), descriptor.Source, echo)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("CallTool() after backoff error = %v", err)
			}
			time.Sleep(100 * time.Millisecond)
		}
		if got := fixture.launches(); got != 2 {
			t.Fatalf("stdio launches after backoff = %d, want one relaunch", got)
		}
	})

	t.Run("Should keep a redacted stderr tail for a child that fails to start", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, map[string]string{stdioPoolCrashOnStartEnv: "1"})
		_, err := fixture.executor.ListTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonMCPUnreachable)
		_, err = fixture.executor.ListTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonMCPUnreachable)
		if got := fixture.launches(); got != 1 {
			t.Fatalf("stdio launches = %d, want the failed start backed off", got)
		}
		tail := fixture.pool.StderrTail(fixture.target())
		if !strings.Contains(tail, "fixture crashed on start") || !strings.Contains(tail, "fixture booting") {
			t.Fatalf("StderrTail() = %q, want the child's stderr", tail)
		}
		encodedSecret := hex.EncodeToString([]byte(stdioPoolSecretValue))
		if strings.Contains(tail, stdioPoolSecretValue) || strings.Contains(tail, encodedSecret) {
			t.Fatalf("StderrTail() = %q, leaked the resolved secret_env value after the request ended", tail)
		}
	})

	t.Run("Should launch a repaired definition without waiting out the old backoff", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{backoffInitial: time.Minute}, map[string]string{
			stdioPoolCrashOnStartEnv: "1",
		})
		_, err := fixture.executor.ListTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonMCPUnreachable)
		repaired := fixture.server
		repaired.Env = cloneStringMap(repaired.Env)
		delete(repaired.Env, stdioPoolCrashOnStartEnv)
		requireMCPDescriptor(t, fixture.executorFor(t, repaired), repaired.Name, "mcp__pooled__echo")
		if got := fixture.launches(); got != 2 {
			t.Fatalf("stdio launches = %d, want the repaired definition launched once", got)
		}
	})

	t.Run("Should connect to an explicit socket outside the isolated home", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the fixture models Unix socket discovery under HOME")
		}
		// Keep the fixture path short enough for macOS Unix sockets.
		home, err := os.MkdirTemp("/tmp", "compozy-mcp-test-")
		if err != nil {
			t.Fatalf("create fixture home: %v", err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(home); err != nil {
				t.Errorf("remove fixture home: %v", err)
			}
		})
		t.Setenv("HOME", home)
		socket := filepath.Join(home, stdioPoolSocketName)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
		if err != nil {
			t.Fatalf("listen on fixture socket: %v", err)
		}
		t.Cleanup(func() {
			if err := listener.Close(); err != nil {
				t.Errorf("close fixture socket: %v", err)
			}
		})

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, map[string]string{stdioPoolSocketEnv: "1"})
		_, err = fixture.executor.ListTools(testContext(t), fixture.source())
		requireReason(t, err, toolspkg.ReasonMCPUnreachable)
		if tail := fixture.pool.StderrTail(fixture.target()); !strings.Contains(tail, stdioPoolSocketFailure) {
			t.Fatalf("StderrTail() = %q, want the child socket failure", tail)
		}

		configured := fixture.server
		configured.Args = append(slices.Clone(configured.Args), "--", "--socket", socket)
		executor := fixture.executorFor(t, configured)
		descriptor := requireMCPDescriptor(t, executor, configured.Name, "mcp__pooled__echo")
		result := callMCPTool(t, executor, descriptor, json.RawMessage(`{"message":"connected"}`))
		if result.Preview != "echo: connected" {
			t.Fatalf("CallTool().Preview = %q, want echo: connected", result.Preview)
		}
	})

	t.Run("Should replace the child when the server definition changes", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		changed := fixture.server
		changed.Env = cloneStringMap(changed.Env)
		changed.Env["COMPOZY_MCP_STDIO_POOL_REVISION"] = "2"
		executor := fixture.executorFor(t, changed)
		requireMCPDescriptor(t, executor, changed.Name, "mcp__pooled__echo")
		if got := fixture.launches(); got != 2 {
			t.Fatalf("stdio launches = %d, want a relaunch for the changed definition", got)
		}
		fixture.waitForHomes(t, 1)
	})

	t.Run("Should relaunch the child when a resolved secret value rotates", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		executor := fixture.executorWithSecret(t, fixture.server, stdioPoolSecretValue+"-rotated")
		requireMCPDescriptor(t, executor, fixture.server.Name, "mcp__pooled__echo")
		if got := fixture.launches(); got != 2 {
			t.Fatalf("stdio launches = %d, want a relaunch for the rotated secret", got)
		}
		fixture.waitForHomes(t, 1)
	})

	// Invariant: the home of an isolated server lives as long as its declaration, not as long as its child.
	// Owner: stdio pool; canonical suite: TestStdioSessionPool.
	t.Run("Should give the next child the home of an idle-closed child", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{IdleTimeout: 100 * time.Millisecond}, nil)
		descriptor := requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		signIn := filepath.Join(fixture.home(t), "config", "sign-in")
		if err := os.WriteFile(signIn, []byte("kept"), 0o600); err != nil {
			t.Fatalf("write fixture sign-in: %v", err)
		}
		fixture.waitForNoSession(t)
		callMCPTool(t, fixture.executor, descriptor, json.RawMessage(`{"message":"again"}`))
		if got := fixture.launches(); got != 2 {
			t.Fatalf("stdio launches = %d, want a second child", got)
		}
		if data, err := os.ReadFile(signIn); err != nil || string(data) != "kept" {
			t.Fatalf("sign-in after the second launch = %q, %v", data, err)
		}
		fixture.waitForHomes(t, 1)
	})

	t.Run("Should remove the home of a deleted server after its child ends", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		if err := fixture.pool.RemoveHome(fixture.target()); err != nil {
			t.Fatalf("RemoveHome() error = %v", err)
		}
		fixture.waitForNoSession(t)
		fixture.waitForHomes(t, 0)
	})

	t.Run("Should sweep only old homes without a declared server", func(t *testing.T) {
		t.Parallel()

		homesDir := t.TempDir()
		pool, err := NewStdioSessionPool(StdioPoolConfig{Root: t.TempDir(), HomesDir: homesDir})
		if err != nil {
			t.Fatalf("NewStdioSessionPool() error = %v", err)
		}
		t.Cleanup(func() {
			if err := pool.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		declared := userMCPExecutorTarget("declared")
		old := time.Now().Add(-2 * stdioHomeRetention)
		homes := make(map[string]string)
		for name, usedAt := range map[string]time.Time{"declared": old, "deleted": old, "recent": time.Now()} {
			home, err := stdioHomeDir(homesDir, userMCPExecutorTarget(name))
			if err != nil {
				t.Fatalf("stdioHomeDir(%s) error = %v", name, err)
			}
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(home, usedAt, usedAt); err != nil {
				t.Fatal(err)
			}
			homes[name] = home
		}
		if removed, err := pool.SweepOrphanHomes(); err != nil {
			t.Fatalf("SweepOrphanHomes() = %d, %v", removed, err)
		}
		removed, err := pool.SweepUnusedHomes([]mcpauth.Target{declared})
		if err != nil || removed != 1 {
			t.Fatalf("SweepUnusedHomes() = %d, %v, want the old home of the deleted server", removed, err)
		}
		for name, home := range homes {
			if _, err := os.Stat(home); (err != nil) != (name == "deleted") {
				t.Fatalf("home %s after the sweep = %v", name, err)
			}
		}
	})

	t.Run("Should stop children on close", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
		requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
		if err := fixture.pool.Close(testContext(t)); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		fixture.waitForNoSession(t)
		_, err := fixture.executor.ListTools(testContext(t), fixture.source())
		if err == nil {
			t.Fatal("ListTools() after Close error = nil, want closed pool")
		}
	})

	// Invariant: the stop of a stdio server leaves no process that the server started.
	// Owner: stdio launch; canonical suite: TestStdioSessionPool.
	for _, tc := range []struct {
		name string
		stop func(*testing.T, *stdioPoolFixture)
	}{
		{
			name: "Should stop the child that a pooled server leaves behind",
			stop: func(t *testing.T, fixture *stdioPoolFixture) {
				requireMCPDescriptor(t, fixture.executor, fixture.server.Name, "mcp__pooled__echo")
				if err := fixture.pool.Close(testContext(t)); err != nil {
					t.Fatalf("Close() error = %v", err)
				}
			},
		},
		{
			name: "Should stop the child that a server for one call leaves behind",
			stop: func(t *testing.T, fixture *stdioPoolFixture) {
				executor := newTestMCPExecutor(t, fixture.server, WithSecretLookup(stdioPoolSecretLookup))
				requireMCPDescriptor(t, executor, fixture.server.Name, "mcp__pooled__echo")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listen for the child: %v", err)
			}
			t.Cleanup(func() {
				if err := listener.Close(); err != nil {
					t.Errorf("close child listener: %v", err)
				}
			})
			fixture := newStdioPoolFixture(t, StdioPoolConfig{}, map[string]string{
				stdioPoolChildEnv: listener.Addr().String(),
			})
			tc.stop(t, fixture)

			// The server waited for this connection before it served its first request.
			child, err := listener.Accept()
			if err != nil {
				t.Fatalf("accept the child: %v", err)
			}
			t.Cleanup(func() {
				if err := child.Close(); err != nil {
					t.Errorf("close child connection: %v", err)
				}
			})
			if err := child.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
				t.Fatalf("set child deadline: %v", err)
			}
			if _, err := child.Read(make([]byte, 1)); errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatal("the child still runs after its server stopped")
			}
		})
	}

	t.Run("Should point package caches at the persistent pool root", func(t *testing.T) {
		t.Parallel()

		fixture := newStdioPoolFixture(t, StdioPoolConfig{}, map[string]string{stdioEnvHelperEnv: "1"})
		fixture.server.Args = []string{"-test.run=^TestMCPStdioHelperProcess$"}
		executor := fixture.executorFor(t, fixture.server)
		descriptor := requireMCPDescriptor(t, executor, fixture.server.Name, "mcp__pooled__echo")
		for key, want := range map[string]string{
			"npm_config_cache": filepath.Join(fixture.root, "npm"),
			"UV_CACHE_DIR":     filepath.Join(fixture.root, "uv"),
		} {
			result := callMCPTool(t, executor, descriptor, json.RawMessage(`{"message":"`+key+`"}`))
			encoded := strings.TrimPrefix(result.Preview, "env: ")
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatalf("decode %s preview %q: %v", key, result.Preview, err)
			}
			if string(decoded) != want {
				t.Fatalf("%s = %q, want %q", key, decoded, want)
			}
		}
	})

	t.Run("Should sweep orphaned homes left by an earlier daemon", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		orphan := filepath.Join(root, "homes", mcpStdioHomeNamePrefix+"0011223344556677-orphan")
		if err := os.MkdirAll(filepath.Join(orphan, "cache"), 0o700); err != nil {
			t.Fatalf("create orphan home: %v", err)
		}
		pool, err := NewStdioSessionPool(StdioPoolConfig{Root: root})
		if err != nil {
			t.Fatalf("NewStdioSessionPool() error = %v", err)
		}
		t.Cleanup(func() {
			if err := pool.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		removed, err := pool.SweepOrphanHomes()
		if err != nil {
			t.Fatalf("SweepOrphanHomes() error = %v", err)
		}
		if removed < 1 {
			t.Fatalf("SweepOrphanHomes() removed = %d, want the orphan", removed)
		}
		if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("orphan home stat error = %v, want removed", err)
		}
	})
}

func TestStdioStderrRing(t *testing.T) {
	t.Run("Should keep only the newest bytes and redact launch secrets", func(t *testing.T) {
		t.Parallel()

		ring := newStdioStderrRing(64, []string{"s3cr3t-token"})
		for index := range 20 {
			if _, err := fmt.Fprintf(ring, "line %02d token=s3cr3t-token\n", index); err != nil {
				t.Fatalf("Write() error = %v", err)
			}
		}
		tail := ring.Tail()
		if strings.Contains(tail, "s3cr3t-token") || strings.Contains(tail, "line 00") {
			t.Fatalf("Tail() = %q, want redacted newest lines only", tail)
		}
		if !strings.Contains(tail, "line 19") {
			t.Fatalf("Tail() = %q, want the newest line", tail)
		}
	})
}

func TestMCPStdioPoolHelperProcess(t *testing.T) {
	t.Run("Should serve the pooled stdio fixture when requested", func(t *testing.T) {
		if os.Getenv(stdioPoolHelperEnv) != "1" {
			return
		}
		if address := os.Getenv(stdioPoolChildEnv); address != "" {
			if flag.Arg(0) == stdioPoolChildArg {
				os.Exit(holdStdioPoolChild(t.Context(), address))
			}
			if err := startStdioPoolChild(t.Context()); err != nil {
				os.Exit(26)
			}
		}
		if path := os.Getenv(stdioPoolLaunchLogEnv); path != "" {
			file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				os.Exit(4)
			}
			if _, err := file.WriteString("launch\n"); err != nil {
				os.Exit(4)
			}
			if err := file.Close(); err != nil {
				os.Exit(4)
			}
		}
		secret := os.Getenv(stdioPoolSecretEnv)
		_, _ = fmt.Fprintf(os.Stderr, "fixture booting token=%s encoded=%x\n", secret, secret)
		if delay, err := time.ParseDuration(os.Getenv(stdioPoolStartDelayEnv)); err == nil {
			time.Sleep(delay)
		}
		if os.Getenv(stdioPoolCrashOnStartEnv) == "1" {
			_, _ = fmt.Fprintln(os.Stderr, "fixture crashed on start")
			os.Exit(23)
		}
		if os.Getenv(stdioPoolSocketEnv) == "1" {
			socket := filepath.Join(os.Getenv("HOME"), stdioPoolSocketName)
			if flag.Arg(0) == "--socket" {
				socket = flag.Arg(1)
			}
			dialer := net.Dialer{Timeout: time.Second}
			conn, err := dialer.DialContext(t.Context(), "unix", socket)
			if err != nil {
				if _, err := fmt.Fprintln(os.Stderr, stdioPoolSocketFailure); err != nil {
					os.Exit(4)
				}
				os.Exit(25)
			}
			if err := conn.Close(); err != nil {
				os.Exit(4)
			}
		}
		server := newFakeSDKServer(
			func(ctx context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
				var input struct {
					Message string `json:"message"`
				}
				if err := json.Unmarshal(req.Params.Arguments, &input); err != nil {
					return nil, fmt.Errorf("decode echo input: %w", err)
				}
				switch input.Message {
				case stdioPoolCrashMessage:
					os.Exit(24)
				case stdioPoolHangMessage:
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return &mcpsdk.CallToolResult{
					Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "echo: " + input.Message}},
				}, nil
			},
		)
		server.AddReceivingMiddleware(withTestMCPListTTL)
		if err := server.Run(context.Background(), &mcpsdk.StdioTransport{}); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	})
}

// startStdioPoolChild starts a child that ignores the end of the input of its server. It returns
// after the child connected to the test.
func startStdioPoolChild(ctx context.Context) error {
	child := exec.CommandContext(
		ctx, os.Args[0], "-test.run=^TestMCPStdioPoolHelperProcess$", "--", stdioPoolChildArg,
	)
	stdout, err := child.StdoutPipe()
	if err != nil {
		return err
	}
	if err := child.Start(); err != nil {
		return err
	}
	_, err = stdout.Read(make([]byte, 1))
	return err
}

// holdStdioPoolChild keeps one connection open until the test closes it.
func holdStdioPoolChild(ctx context.Context, address string) int {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return 27
	}
	if _, err := os.Stdout.WriteString("+"); err != nil {
		return 28
	}
	if _, err := conn.Read(make([]byte, 1)); err != nil {
		return 0
	}
	return 29
}

type stdioPoolFixture struct {
	pool      *StdioSessionPool
	executor  *CallExecutor
	server    compozyconfig.MCPServer
	root      string
	launchLog string
}

func newStdioPoolFixture(t *testing.T, cfg StdioPoolConfig, env map[string]string) *stdioPoolFixture {
	t.Helper()

	root := t.TempDir()
	cfg.Root = root
	pool, err := NewStdioSessionPool(cfg)
	if err != nil {
		t.Fatalf("NewStdioSessionPool() error = %v", err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	launchLog := filepath.Join(t.TempDir(), "launches.log")
	serverEnv := map[string]string{stdioPoolHelperEnv: "1", stdioPoolLaunchLogEnv: launchLog}
	maps.Copy(serverEnv, env)
	fixture := &stdioPoolFixture{
		pool: pool,
		server: compozyconfig.MCPServer{
			Name:      "pooled",
			Transport: compozyconfig.MCPServerTransportStdio,
			Command:   os.Args[0],
			Args:      []string{"-test.run=^TestMCPStdioPoolHelperProcess$"},
			Env:       serverEnv,
			SecretEnv: map[string]string{stdioPoolSecretEnv: "env:" + stdioPoolSecretSource},
		},
		root:      root,
		launchLog: launchLog,
	}
	fixture.executor = fixture.executorFor(t, fixture.server)
	return fixture
}

func (f *stdioPoolFixture) executorFor(t *testing.T, server compozyconfig.MCPServer) *CallExecutor {
	t.Helper()

	return f.executorWithSecret(t, server, stdioPoolSecretValue)
}

func (f *stdioPoolFixture) executorWithSecret(
	t *testing.T,
	server compozyconfig.MCPServer,
	secret string,
) *CallExecutor {
	t.Helper()

	return newTestMCPExecutor(t, server, WithStdioSessionPool(f.pool), WithSecretLookup(func(key string) string {
		if key == stdioPoolSecretSource {
			return secret
		}
		return ""
	}))
}

func stdioPoolSecretLookup(key string) string {
	if key == stdioPoolSecretSource {
		return stdioPoolSecretValue
	}
	return ""
}

// crash discovers the fixture's tool, makes the child exit mid-call, and waits for the pool to notice.
func (f *stdioPoolFixture) crash(t *testing.T) {
	t.Helper()

	descriptor := requireMCPDescriptor(t, f.executor, f.server.Name, "mcp__pooled__echo")
	_, err := f.executor.CallTool(testContext(t), descriptor.Source, toolspkg.MCPToolCallRequest{
		ToolID: descriptor.ID, RawToolName: descriptor.RawName,
		Input: json.RawMessage(`{"message":"` + stdioPoolCrashMessage + `"}`),
	})
	if err == nil {
		t.Fatal("CallTool(crash) error = nil, want child exit failure")
	}
	f.waitForNoSession(t)
}

func (f *stdioPoolFixture) source() toolspkg.SourceRef {
	return toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: f.server.Name, RawServerName: f.server.Name}
}

func (f *stdioPoolFixture) target() mcpauth.Target {
	return userMCPExecutorTarget(f.server.Name)
}

func (f *stdioPoolFixture) launches() int {
	data, err := os.ReadFile(f.launchLog)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "launch\n")
}

func (f *stdioPoolFixture) homes(t *testing.T) []os.DirEntry {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(f.root, "homes"))
	if err != nil {
		t.Fatalf("read stdio homes: %v", err)
	}
	return entries
}

func (f *stdioPoolFixture) home(t *testing.T) string {
	t.Helper()

	home, err := stdioHomeDir(filepath.Join(f.root, "homes"), f.target())
	if err != nil {
		t.Fatalf("stdioHomeDir() error = %v", err)
	}
	return home
}

func (f *stdioPoolFixture) waitForHomes(t *testing.T, want int) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for {
		entries := f.homes(t)
		if len(entries) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stdio homes = %d, want %d", len(entries), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (f *stdioPoolFixture) waitForNoSession(t *testing.T) {
	t.Helper()

	key, err := f.target().Key()
	if err != nil {
		t.Fatalf("target key: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		f.pool.mu.Lock()
		slot := f.pool.slots[key]
		live := slot != nil && slot.current != nil
		f.pool.mu.Unlock()
		if !live {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("stdio session still live, want it ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
