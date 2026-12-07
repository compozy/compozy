package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/version"
)

// authTestEnv builds a helper-peer environment without duplicating HOME or the
// helper keys, so the record file observes exactly the configured home.
func authTestEnv(
	t *testing.T,
	scenario string,
	recordPath string,
	capturePath string,
	home string,
) []string {
	t.Helper()

	drop := map[string]bool{
		"HOME": true, "USERPROFILE": true,
		testHelperEnvKey: true, testHelperScenarioKey: true,
		testHelperFileKey: true, testHelperCaptureKey: true,
		testWrapperEnvKey: true, "COMPOZY_TEST_AUTH_MARKER": true,
	}
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		if key, _, ok := strings.Cut(entry, "="); ok && drop[key] {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		testHelperEnvKey+"=1",
		testHelperScenarioKey+"="+scenario,
		testHelperFileKey+"="+recordPath,
		"HOME="+home,
		"COMPOZY_TEST_AUTH_MARKER=marker-value",
	)
	if strings.TrimSpace(capturePath) != "" {
		env = append(env, testHelperCaptureKey+"="+capturePath)
	}
	return env
}

func authTestRequest(
	t *testing.T,
	scenario string,
	home string,
	recordPath string,
	capturePath string,
) (AuthenticationRequest, string) {
	t.Helper()

	if strings.TrimSpace(home) == "" {
		home = t.TempDir()
	}
	cwd := t.TempDir()
	return AuthenticationRequest{
		AgentName: "auth-probe",
		Command:   helperCommand(t),
		Cwd:       cwd,
		Env:       authTestEnv(t, scenario, recordPath, capturePath, home),
		MethodID:  "oauth-personal",
	}, cwd
}

func readAuthRecord(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", path, err)
	}
	lines := make([]string, 0)
	for line := range strings.SplitSeq(string(data), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

func authRecordHas(lines []string, prefix string) (string, bool) {
	for _, line := range lines {
		if value, ok := strings.CutPrefix(line, prefix); ok {
			return value, true
		}
	}
	return "", false
}

// captureAuthSequence returns the client-to-peer method names in send order.
func captureAuthSequence(t *testing.T, capturePath string) []string {
	t.Helper()

	data, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", capturePath, err)
	}
	sequence := make([]string, 0)
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var envelope capturedRequestEnvelope
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			t.Fatalf("json.Unmarshal(captured envelope) error = %v", err)
		}
		sequence = append(sequence, envelope.Method)
	}
	return sequence
}

func assertAuthSequence(t *testing.T, got, want []string) {
	t.Helper()

	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("request sequence = %v, want %v", got, want)
	}
}

// authPeerGone asserts the helper process exited instead of lingering as an
// orphan. The exit record line proves clean stdin-close shutdown; the PID
// check also covers peers killed out of a blocked call.
func authPeerGone(t *testing.T, recordPath string) {
	t.Helper()

	lines := readAuthRecord(t, recordPath)
	pidValue, ok := authRecordHas(lines, "pid ")
	if !ok {
		t.Fatal("record file does not contain helper pid")
	}
	var pid int
	if _, err := fmt.Sscanf(pidValue, "%d", &pid); err != nil || pid <= 0 {
		t.Fatalf("parse helper pid %q: %v", pidValue, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper process %d still running", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type syncWriter struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestAuthenticateCleanLoginOrdering(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dir := t.TempDir()
	recordPath := filepath.Join(dir, "record.log")
	capturePath := filepath.Join(dir, "capture.jsonl")
	home := filepath.Join(dir, "operator-home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	output := &syncWriter{}
	req, _ := authTestRequest(t, "auth_raw_login_clean", home, recordPath, capturePath)
	req.InteractiveOutput = output

	if err := Authenticate(ctx, req); err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	assertAuthSequence(t, captureAuthSequence(t, capturePath), []string{
		"initialize", "session/new", "authenticate", "session/new", "session/close",
	})
	authenticate := captureRequestParams(t, capturePath, "authenticate")
	if got := string(authenticate["methodId"]); got != `"oauth-personal"` {
		t.Fatalf("authenticate methodId = %s, want %q", got, "oauth-personal")
	}
	// The readiness probe is prompt/tool-free: session/new carries an empty MCP
	// list (not null) and no hosted tools, and no prompt, load, mode, config,
	// filesystem, terminal, or permission traffic may appear.
	for _, params := range captureRequestParamsForMethod(t, capturePath, "session/new") {
		for key := range params {
			switch key {
			case "cwd", "mcpServers", "additional_dirs", "_meta":
			default:
				t.Fatalf("session/new param %q carries unexpected surface", key)
			}
		}
		raw, err := json.Marshal(params["mcpServers"])
		if err != nil {
			t.Fatalf("marshal mcpServers error = %v", err)
		}
		if string(raw) != "[]" {
			t.Fatalf("session/new mcpServers = %s, want empty list", raw)
		}
	}
	lines := readAuthRecord(t, recordPath)
	if _, ok := authRecordHas(lines, "exit"); !ok {
		t.Fatal("helper did not exit after Authenticate")
	}
	if got := output.String(); !strings.Contains(got, "auth peer starting login_clean") {
		t.Fatalf("interactive output = %q, want live peer progress", got)
	}
	authPeerGone(t, recordPath)
}

func TestAuthenticateRepeatedLoginSkipsConsent(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dir := t.TempDir()
	recordPath := filepath.Join(dir, "record.log")
	capturePath := filepath.Join(dir, "capture.jsonl")
	req, _ := authTestRequest(t, "auth_raw_login_ready", "", recordPath, capturePath)

	if err := Authenticate(ctx, req); err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	assertAuthSequence(t, captureAuthSequence(t, capturePath), []string{
		"initialize", "session/new", "session/close",
	})
}

func TestAuthenticateWithoutAdvertisedClose(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dir := t.TempDir()
	recordPath := filepath.Join(dir, "record.log")
	capturePath := filepath.Join(dir, "capture.jsonl")
	req, _ := authTestRequest(t, "auth_raw_login_no_close", "", recordPath, capturePath)

	if err := Authenticate(ctx, req); err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	assertAuthSequence(t, captureAuthSequence(t, capturePath), []string{
		"initialize", "session/new", "authenticate", "session/new",
	})
	authPeerGone(t, recordPath)
}

func TestAuthenticateMethodSafety(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		scenario string
		methodID string
		reason   AuthMethodUnavailableReason
		wantAuth bool
	}{
		{
			name:     "Should authenticate the omitted-type agent method",
			scenario: "auth_raw_login_clean",
			methodID: "oauth-personal",
			wantAuth: true,
		},
		{
			name:     "Should authenticate the explicit agent type",
			scenario: "auth_raw_method_agent_type",
			methodID: "oauth-personal",
			wantAuth: true,
		},
		{
			name:     "Should refuse the absent method without authenticating",
			scenario: "auth_raw_method_absent",
			methodID: "oauth-personal",
			reason:   AuthMethodUnavailableAbsent,
		},
		{
			name:     "Should refuse the terminal method without authenticating",
			scenario: "auth_raw_method_terminal",
			methodID: "oauth-personal",
			reason:   AuthMethodUnavailableTerminal,
		},
		{
			name:     "Should refuse the unknown method without authenticating",
			scenario: "auth_raw_method_unknown",
			methodID: "oauth-personal",
			reason:   AuthMethodUnavailableUnknown,
		},
		{
			name:     "Should refuse the known non-agent method without authenticating",
			scenario: "auth_raw_method_env_var",
			methodID: "oauth-personal",
			reason:   AuthMethodUnavailableUnknown,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			dir := t.TempDir()
			recordPath := filepath.Join(dir, "record.log")
			capturePath := filepath.Join(dir, "capture.jsonl")
			req, _ := authTestRequest(t, tt.scenario, "", recordPath, capturePath)
			req.MethodID = tt.methodID

			err := Authenticate(ctx, req)
			sequence := captureAuthSequence(t, capturePath)
			for _, method := range sequence {
				if method == "authenticate" && !tt.wantAuth {
					t.Fatalf("authenticate was sent for %s %q", tt.scenario, tt.methodID)
				}
			}
			if tt.wantAuth {
				if err != nil {
					t.Fatalf("Authenticate() error = %v", err)
				}
				if !strings.Contains(strings.Join(sequence, ","), "authenticate") {
					t.Fatalf("authenticate missing from %v", sequence)
				}
				return
			}
			unavailable, ok := errors.AsType[*AuthMethodUnavailableError](err)
			if !ok {
				t.Fatalf("Authenticate() error = %v, want AuthMethodUnavailableError", err)
			}
			if unavailable.Reason != tt.reason {
				t.Fatalf("unavailable reason = %q, want %q", unavailable.Reason, tt.reason)
			}
			if strings.Contains(err.Error(), "tok-fake-secret-0") {
				t.Fatalf("method error leaks peer output: %v", err)
			}
			authPeerGone(t, recordPath)
		})
	}
}

func TestAuthenticateRejectsUnshapedMethod(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		methodID string
		wantErr  string
	}{
		{"Should reject an empty method", "", "acp: auth method is required"},
		{"Should reject a whitespace-only method", "   ", "acp: auth method is required"},
		{"Should reject an untrimmed method", "oauth-personal\n", "acp: auth method must be trimmed"},
		{"Should reject control characters", "oauth\x00personal", "acp: auth method must not contain control characters"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := AuthenticationRequest{MethodID: tt.methodID}
			err := Authenticate(t.Context(), req)
			assertACPErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestAuthenticationSteerCapability(t *testing.T) {
	t.Parallel()
	t.Run("Should retain steering announced during authentication initialization", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		req, _ := authTestRequest(
			t,
			"auth_raw_login_ready",
			"",
			filepath.Join(dir, "record"),
			filepath.Join(dir, "capture"),
		)
		opts, err := normalizeAuthStartOpts(req.SessionInspectionRequest)
		if err != nil {
			t.Fatal(err)
		}
		driver := New()
		proc, err := driver.launchAgentProcess(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		if _, err := initializeAuthSession(t.Context(), proc, opts.AgentName); err != nil {
			t.Fatal(err)
		}
		caps := proc.CapsSnapshot()
		if caps.AgentName != "Synthetic ACP" || caps.AgentVersion != "1.5.18" {
			t.Fatalf("runtime identity = %q %q", caps.AgentName, caps.AgentVersion)
		}
		params := captureRequestParams(t, filepath.Join(dir, "capture"), "initialize")
		var client acpsdk.Implementation
		if err := json.Unmarshal(params["clientInfo"], &client); err != nil {
			t.Fatal(err)
		}
		if client.Name != "compozy" || client.Version != version.Current().Version ||
			client.Title == nil || *client.Title != "CompozyOS" {
			t.Fatalf("client identity = %+v", client)
		}
		if got := proc.CapsSnapshot().SteerCapability; got != "steer_ext" {
			t.Fatalf("steering=%q, want steer_ext", got)
		}
	})
}

func TestProbeAuthentication(t *testing.T) {
	t.Parallel()

	t.Run("Should report ready without authenticating", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dir := t.TempDir()
		recordPath := filepath.Join(dir, "record.log")
		capturePath := filepath.Join(dir, "capture.jsonl")
		req, _ := authTestRequest(t, "auth_raw_login_ready", "", recordPath, capturePath)

		if err := ProbeAuthentication(ctx, req.SessionInspectionRequest); err != nil {
			t.Fatalf("ProbeAuthentication() error = %v", err)
		}
		assertAuthSequence(t, captureAuthSequence(t, capturePath), []string{
			"initialize", "session/new", "session/close",
		})
		for _, params := range captureRequestParamsForMethod(t, capturePath, "session/new") {
			raw, err := json.Marshal(params["mcpServers"])
			if err != nil {
				t.Fatalf("marshal mcpServers error = %v", err)
			}
			if string(raw) != "[]" {
				t.Fatalf("session/new mcpServers = %s, want empty list", raw)
			}
		}
		authPeerGone(t, recordPath)
	})

	t.Run("Should surface auth-required without authenticating", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dir := t.TempDir()
		recordPath := filepath.Join(dir, "record.log")
		capturePath := filepath.Join(dir, "capture.jsonl")
		req, _ := authTestRequest(t, "auth_raw_login_clean", "", recordPath, capturePath)

		err := ProbeAuthentication(ctx, req.SessionInspectionRequest)
		if !IsAuthRequiredError(err) {
			t.Fatalf("ProbeAuthentication() error = %v, want auth-required", err)
		}
		assertAuthSequence(t, captureAuthSequence(t, capturePath), []string{
			"initialize", "session/new",
		})
		authPeerGone(t, recordPath)
	})
}

func TestAuthenticateInterruptedLoginCleansUp(t *testing.T) {
	t.Parallel()

	t.Run("Should join cleanup after cancellation", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		recordPath := filepath.Join(dir, "record.log")
		capturePath := filepath.Join(dir, "capture.jsonl")
		req, _ := authTestRequest(t, "auth_raw_login_block", "", recordPath, capturePath)
		ctx, cancel := context.WithCancel(testutil.Context(t))
		done := make(chan error, 1)
		go func() { done <- Authenticate(ctx, req) }()
		time.Sleep(500 * time.Millisecond)
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Authenticate() error = %v, want cancellation", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("Authenticate() did not settle after cancellation")
		}
		authPeerGone(t, recordPath)
	})

	t.Run("Should join cleanup after caller timeout", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		recordPath := filepath.Join(dir, "record.log")
		capturePath := filepath.Join(dir, "capture.jsonl")
		req, _ := authTestRequest(t, "auth_raw_login_block", "", recordPath, capturePath)
		ctx, cancel := context.WithTimeout(testutil.Context(t), 2*time.Second)
		defer cancel()
		start := time.Now()
		err := Authenticate(ctx, req)
		if err == nil {
			t.Fatal("Authenticate() error = nil, want timeout")
		}
		if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			t.Fatalf("Authenticate() error = %v, want deadline", err)
		}
		if elapsed := time.Since(start); elapsed > 25*time.Second {
			t.Fatalf("Authenticate() took %v, want cleanup within the stop budget", elapsed)
		}
		authPeerGone(t, recordPath)
	})
}

func TestAuthenticateRefusesInboundWork(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	dir := t.TempDir()
	recordPath := filepath.Join(dir, "record.log")
	capturePath := filepath.Join(dir, "capture.jsonl")
	isolatedHome := filepath.Join(dir, "isolated-home")
	if err := os.MkdirAll(isolatedHome, 0o755); err != nil {
		t.Fatal(err)
	}
	req, _ := authTestRequest(t, "auth_raw_login_refuse", isolatedHome, recordPath, capturePath)

	if err := Authenticate(ctx, req); err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	lines := readAuthRecord(t, recordPath)
	if home, ok := authRecordHas(lines, "home "); !ok || home != "HOME="+isolatedHome {
		t.Fatalf("helper home = %q, want isolated %q", home, isolatedHome)
	}
	if marker, ok := authRecordHas(lines, "env COMPOZY_TEST_AUTH_MARKER="); !ok ||
		marker != "marker-value" {
		t.Fatalf("helper marker = %q, want exact launch environment", marker)
	}
	refusals := map[string]string{}
	for _, line := range lines {
		if !strings.HasPrefix(line, "inbound ") {
			continue
		}
		if method, result, ok := strings.Cut(strings.TrimPrefix(line, "inbound "), " "); ok {
			refusals[method] = result
		}
	}
	for _, method := range []string{"fs/read_text_file", "fs/write_text_file", "terminal/create"} {
		result, ok := refusals[method]
		if !ok {
			t.Fatalf("no inbound record for %s", method)
		}
		if !strings.HasPrefix(result, "error=") {
			t.Fatalf("inbound %s = %q, want error refusal", method, result)
		}
	}
	permission, ok := refusals["session/request_permission"]
	if !ok {
		t.Fatal("no inbound record for session/request_permission")
	}
	if !strings.HasPrefix(permission, "result=") || strings.Contains(permission, "allow") {
		t.Fatalf("permission refusal = %q, want reject without allow", permission)
	}
	artifact, ok := authRecordHas(lines, "artifact ")
	if !ok {
		t.Fatal("refusal probe did not declare its artifact path")
	}
	if _, err := os.Stat(strings.TrimSpace(artifact)); !os.IsNotExist(err) {
		t.Fatalf("refused write created artifact %q", artifact)
	}
	authPeerGone(t, recordPath)
}

func TestIsAuthRequiredError(t *testing.T) {
	t.Parallel()

	if IsAuthRequiredError(nil) {
		t.Fatal("IsAuthRequiredError(nil) = true, want false")
	}
	if IsAuthRequiredError(errors.New("boom")) {
		t.Fatal("IsAuthRequiredError(boom) = true, want false")
	}
	required := fmt.Errorf(
		"acp: create authentication session: %w",
		&acpsdk.RequestError{Code: -32000, Message: "authentication required"},
	)
	if !IsAuthRequiredError(required) {
		t.Fatal("IsAuthRequiredError(wrapped -32000) = false, want true")
	}
	other := fmt.Errorf(
		"acp: create authentication session: %w",
		&acpsdk.RequestError{Code: -32603, Message: "boom"},
	)
	if IsAuthRequiredError(other) {
		t.Fatal("IsAuthRequiredError(wrapped -32603) = true, want false")
	}
}

// Invariant: disposable native sessions remove only their own files after process exit. Owner: ACP probes.
func TestAgyProbeFileCleanup(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"authentication", "login", "inspection", "model discovery"} {
		t.Run("Should remove native files after "+kind+" exits", func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" {
				t.Skip("native shell fixture requires Unix")
			}
			home := t.TempDir()
			record := filepath.Join(t.TempDir(), "record")
			req, cwd := authTestRequest(t, "auth_raw_probe_files", home, record, "")
			executable := filepath.Join(t.TempDir(), "agy")
			if err := os.WriteFile(executable, []byte("#!/bin/sh\nexec "+helperCommand(t)+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			req.Command = fmt.Sprintf("%q acp", executable)
			var err error
			switch kind {
			case "authentication":
				err = ProbeAuthentication(t.Context(), req.SessionInspectionRequest)
			case "login":
				err = Authenticate(t.Context(), req)
			case "inspection":
				_, err = InspectSessionConfigOptions(t.Context(), req.SessionInspectionRequest)
			case "model discovery":
				_, err = InspectSessionModels(t.Context(), req.SessionInspectionRequest)
			}
			if err != nil {
				t.Fatal(err)
			}
			authPeerGone(t, record)
			for _, relative := range authProbeFilePaths(authProbeSessionID) {
				if _, err := os.Stat(
					filepath.Join(home, ".gemini", "antigravity-cli", relative),
				); !errors.Is(
					err,
					os.ErrNotExist,
				) {
					t.Fatalf("probe file %s remains: %v", relative, err)
				}
			}
			if _, err := os.Stat(cwd); err != nil {
				t.Fatalf("caller cwd removed: %v", err)
			}
		})
	}
}

func TestAgyProbeFileCleanupBoundaries(t *testing.T) {
	t.Parallel()
	type cleanupCase struct {
		name       string
		command    string
		id         string
		bound      string
		resumed    string
		running    bool
		ordinary   bool
		wantRemove bool
	}
	tests := []cleanupCase{
		{name: "Should remove an owned UUID", id: authProbeSessionID, wantRemove: true},
		{name: "Should preserve a foreign UUID", id: "87654321-4321-4321-8321-cba987654321"},
		{name: "Should refuse a non UUID", id: "../escape"},
		{name: "Should preserve a bound session", id: authProbeSessionID, bound: "compozy-session"},
		{name: "Should preserve a resumed session", id: authProbeSessionID, resumed: authProbeSessionID},
		{name: "Should preserve files while the process runs", id: authProbeSessionID, running: true},
		{name: "Should preserve ordinary sessions", id: authProbeSessionID, ordinary: true},
		{name: "Should preserve non native sessions", id: authProbeSessionID, command: "other acp"},
	}
	for _, flag := range []string{"--gemini-dir", "--gemini_dir", "--app-data-dir", "--app_data_dir", "--cli_dir_name"} {
		for _, value := range []string{" custom", "=custom"} {
			tests = append(tests, cleanupCase{
				name:    "Should refuse custom location " + flag + value,
				command: "agy acp " + flag + value, id: authProbeSessionID,
			})
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			if err := writeAuthProbeFiles(home); err != nil {
				t.Fatal(err)
			}
			command := tt.command
			if command == "" {
				command = "agy acp"
			}
			files := newAgyProbeFiles(StartOpts{
				Command: command, Inspection: !tt.ordinary, CompozySessionID: tt.bound, ResumeSessionID: tt.resumed,
				Env:      []string{"HOME=" + home, "USERPROFILE=" + home},
				Launcher: newLocalLauncher(testDiscardLogger(), defaultStopTimeout, 0),
			})
			files.recordCreatedSession(tt.id)
			proc := &AgentProcess{discardedProbe: files, done: make(chan struct{}), logger: testDiscardLogger()}
			if !tt.running {
				close(proc.done)
			}
			proc.cleanupDiscardedProbe()
			for _, relative := range authProbeFilePaths(authProbeSessionID) {
				_, err := os.Stat(filepath.Join(home, ".gemini", "antigravity-cli", relative))
				if tt.wantRemove && !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("file remains: %s: %v", relative, err)
				}
				if !tt.wantRemove && err != nil {
					t.Fatalf("unowned file removed: %s: %v", relative, err)
				}
			}
		})
	}
}

func TestAgyProbeCleanupRefusesSymlink(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve redirected files and log the cleanup failure", func(t *testing.T) {
		t.Parallel()
		home, target := t.TempDir(), t.TempDir()
		if err := writeAuthProbeFiles(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(target, ".gemini"), filepath.Join(home, ".gemini")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		var logs strings.Builder
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		files := newAgyProbeFiles(StartOpts{
			Command:    "agy acp",
			Inspection: true,
			Env: []string{
				"HOME=" + home,
				"USERPROFILE=" + home,
			},
			Launcher: newLocalLauncher(logger, defaultStopTimeout, 0),
		})
		files.recordCreatedSession(authProbeSessionID)
		proc := &AgentProcess{discardedProbe: files, done: make(chan struct{}), logger: logger}
		close(proc.done)
		proc.cleanupDiscardedProbe()
		for _, relative := range authProbeFilePaths(authProbeSessionID) {
			if _, err := os.Stat(filepath.Join(target, ".gemini", "antigravity-cli", relative)); err != nil {
				t.Fatal(err)
			}
		}
		if !strings.Contains(logs.String(), "level=DEBUG") || !strings.Contains(logs.String(), "cleanup failed") {
			t.Fatalf("cleanup diagnostic missing: %s", logs.String())
		}
	})
}

func TestAgyProbeDirectoryHandle(t *testing.T) {
	t.Parallel()
	t.Run("Should keep deletion in the opened directory after replacement", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		for _, name := range []string{"brain", "replacement"} {
			path := filepath.Join(home, name, authProbeSessionID)
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "note"), []byte("synthetic"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		root, err := os.OpenRoot(home)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := root.Close(); err != nil {
				t.Error(err)
			}
		})
		brain, err := openAgyProbeDirectory(root, "brain")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := brain.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := os.Rename(filepath.Join(home, "brain"), filepath.Join(home, "original")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(home, "replacement"), filepath.Join(home, "brain")); err != nil {
			t.Fatal(err)
		}
		if err := brain.RemoveAll(authProbeSessionID); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(home, "original", authProbeSessionID)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("owned tree remains: %v", err)
		}
		if _, err := os.Stat(filepath.Join(home, "brain", authProbeSessionID, "note")); err != nil {
			t.Fatalf("replacement tree changed: %v", err)
		}
	})
}

// Invariant: forced probe stops remove owned files once, after supervised exit. Owner: ACP lifecycle.
func TestAgyProbeForcedStopCleanup(t *testing.T) {
	t.Parallel()
	t.Run("Should remove files after forced termination", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("native shell fixture requires Unix")
		}
		home := t.TempDir()
		req, _ := authTestRequest(t, "auth_raw_probe_files", home, filepath.Join(t.TempDir(), "record"), "")
		executable := filepath.Join(t.TempDir(), "agy")
		if err := os.WriteFile(executable, []byte("#!/bin/sh\nexec "+helperCommand(t)+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		req.Command = fmt.Sprintf("%q acp", executable)
		opts, err := normalizeAuthStartOpts(req.SessionInspectionRequest)
		if err != nil {
			t.Fatal(err)
		}
		driver := New()
		proc, err := driver.launchAgentProcess(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		if _, err := initializeAuthSession(t.Context(), proc, opts.AgentName); err != nil {
			t.Fatal(err)
		}
		if err := createAuthProbeSession(t.Context(), proc, opts.AgentName); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := driver.Stop(ctx, proc); !errors.Is(err, context.Canceled) {
			t.Fatalf("Stop = %v, want cancellation", err)
		}
		for _, relative := range authProbeFilePaths(authProbeSessionID) {
			if _, err := os.Stat(
				filepath.Join(home, ".gemini", "antigravity-cli", relative),
			); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Fatalf("probe file remains: %s: %v", relative, err)
			}
		}
		if err := writeAuthProbeFiles(home); err != nil {
			t.Fatal(err)
		}
		proc.cleanupDiscardedProbe()
		path := filepath.Join(home, ".gemini", "antigravity-cli", "conversations", authProbeSessionID+".db")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("cleanup ran twice: %v", err)
		}
	})
}

func TestAgyProbeExitedLeaderCleanup(t *testing.T) {
	t.Parallel()
	t.Run("Should clean after an exited leader completes supervision", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("process identity fixture requires Unix")
		}
		driver := New()
		original := startHelperProcess(t, driver, "echo_prompt", "", StartOpts{})
		stopProcess(t, driver, original)
		home := t.TempDir()
		if err := writeAuthProbeFiles(home); err != nil {
			t.Fatal(err)
		}
		pending := &AgentProcess{
			PID: original.PID, StartedAt: original.StartedAt, done: make(chan struct{}), logger: testDiscardLogger(),
			discardedProbe: &agyProbeFiles{home: home, sessionIDs: []string{authProbeSessionID}},
		}
		if err := driver.forceStoppedProcess(pending); err != nil {
			t.Fatal(err)
		}
		pending.cleanupDiscardedProbe()
		path := filepath.Join(home, ".gemini", "antigravity-cli", "conversations", authProbeSessionID+".db")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("cleanup preceded supervision: %v", err)
		}
		pending.waitForExit(t.Context(), time.Second)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("probe file remains: %v", err)
		}
	})
}
