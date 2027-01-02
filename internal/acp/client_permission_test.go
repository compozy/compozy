package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestPermissionDispatchOrdering(t *testing.T) {
	t.Parallel()
	// Invariant: public-channel backpressure must not block permission dispatch when ingestion has room.
	// Owner: ACP connection dispatch; keep this coverage in the ordering suite, not the gate unit tests.
	t.Run("Should start permission dispatch before draining a full public event channel", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			proc := newDirectProcess(t, compozyconfig.PermissionModeApproveReads)
			active := beginACPTestRun(t, proc, "turn-full-channel")
			defer func() {
				proc.cancelProcess()
				proc.endPrompt(active)
				for range active.events {
				}
			}()
			handle := newFakeHandle(proc.Cwd)
			defer func() {
				if err := handle.finish(); err != nil {
					t.Error(err)
				}
				if err := handle.stdoutReader.Close(); err != nil {
					t.Error(err)
				}
			}()
			// Fill only the public buffer; the ingestion gate starts empty.
			for range cap(active.events) {
				active.events <- AgentEvent{Type: EventTypeToolCall, ToolCallID: "buffered"}
			}
			permission := make(chan bool, 1)
			proc.permissionEventHandler = func(event AgentEvent, delivered bool) {
				if event.Decision == "" {
					permission <- delivered
				}
			}
			New().configureAgentConnection(proc, handle, nil)
			for _, message := range []string{
				`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-direct","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Streaming response "}}}}`,
				`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-direct","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"started. "}}}}`,
				`{"jsonrpc":"2.0","id":1,"method":"session/request_permission","params":{"sessionId":"sess-direct","toolCall":{"toolCallId":"edit","kind":"edit","title":"Edit file"},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"deny","name":"Deny","kind":"reject_once"}]}}`,
			} {
				if _, err := io.WriteString(handle.stdoutWriter, message+"\n"); err != nil {
					t.Fatal(err)
				}
			}
			synctest.Wait()
			select {
			case delivered := <-permission:
				if !delivered {
					t.Fatal("permission was not admitted to prompt ingestion")
				}
			default:
				t.Fatal("full public channel blocked permission dispatch")
			}
			if len(active.events) != cap(active.events) {
				t.Fatal("public event channel did not remain full before draining")
			}
			for range cap(active.events) {
				if event := <-active.events; event.ToolCallID != "buffered" {
					t.Fatalf("buffered event = %+v", event)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var prose strings.Builder
			for {
				select {
				case event := <-active.events:
					switch event.Type {
					case EventTypeAgentMessage:
						prose.WriteString(event.Text)
					case EventTypePermission:
						if prose.String() != "Streaming response started. " || event.ToolCallID != "edit" ||
							event.Decision != "" {
							t.Fatalf("permission = %+v, preceding prose = %q", event, prose.String())
						}
						return
					default:
						t.Fatalf("unexpected event = %+v", event)
					}
				case <-ctx.Done():
					t.Fatal("permission was not delivered after draining")
				}
			}
		})
	})
	t.Run("Should deliver preceding prose before permission without blocking later updates", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			proc := newDirectProcess(t, compozyconfig.PermissionModeApproveReads)
			active := beginACPTestRun(t, proc, "turn-order")
			handle := newFakeHandle(proc.Cwd)
			t.Cleanup(func() {
				if err := handle.finish(); err != nil {
					t.Error(err)
				}
				if err := handle.stdoutReader.Close(); err != nil {
					t.Error(err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			// Block the first notification at diagnostic I/O so synctest can settle request dispatch.
			logReader, logWriter := io.Pipe()
			unblock := sync.OnceFunc(func() {
				go func() {
					if _, err := io.Copy(io.Discard, logReader); err != nil && !errors.Is(err, io.ErrClosedPipe) {
						t.Error(err)
					}
				}()
			})
			t.Cleanup(func() {
				unblock()
				if err := logWriter.Close(); err != nil {
					t.Error(err)
				}
				if err := logReader.Close(); err != nil {
					t.Error(err)
				}
			})
			permission := make(chan struct{}, 1)
			proc.permissionEventHandler = func(event AgentEvent, _ bool) {
				if event.Decision == "" {
					permission <- struct{}{}
				}
			}
			// The connection reports an unknown notification at the debug level.
			logger := slog.New(slog.NewTextHandler(logWriter, &slog.HandlerOptions{Level: slog.LevelDebug}))
			New(WithLogger(logger)).configureAgentConnection(proc, handle, nil)
			write := func(message string) {
				t.Helper()
				if _, err := io.WriteString(handle.stdoutWriter, message+"\n"); err != nil {
					t.Fatal(err)
				}
			}
			write(
				`{"jsonrpc":"2.0","method":"test/hold","params":{"sessionId":"sess-direct"}}`,
			)
			write(
				`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-direct","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Streaming response "}}}}`,
			)
			write(
				`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-direct","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"started. "}}}}`,
			)
			write(
				`{"jsonrpc":"2.0","id":1,"method":"session/request_permission","params":{"sessionId":"sess-direct","toolCall":{"toolCallId":"edit","kind":"edit","title":"Edit file"},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"deny","name":"Deny","kind":"reject_once"}]}}`,
			)
			synctest.Wait()
			select {
			case <-permission:
				t.Fatal("permission overtook a preceding notification still being delivered")
			default:
			}
			unblock()
			var prose strings.Builder
			for {
				select {
				case event := <-active.events:
					if event.Type == EventTypeAgentMessage {
						prose.WriteString(event.Text)
					}
					if event.Type == EventTypePermission {
						if prose.String() != "Streaming response started. " {
							t.Fatalf("pre-permission prose = %q", prose.String())
						}
						write(
							`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-direct","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"while pending"}}}}`,
						)
						select {
						case later := <-active.events:
							if later.Text != "while pending" {
								t.Fatalf("later event = %+v", later)
							}
						case <-ctx.Done():
							t.Fatal("unanswered permission blocked notifications")
						}
						return
					}
				case <-ctx.Done():
					t.Fatal("permission was not delivered")
				}
			}
		})
	})
}

func TestPermissionPolicyModes(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	policies := map[string]struct {
		mode       compozyconfig.PermissionMode
		readOK     bool
		writeOK    bool
		terminalOK bool
	}{
		"deny-all": {
			mode:       compozyconfig.PermissionModeDenyAll,
			readOK:     false,
			writeOK:    false,
			terminalOK: false,
		},
		"approve-reads": {
			mode:       compozyconfig.PermissionModeApproveReads,
			readOK:     true,
			writeOK:    false,
			terminalOK: false,
		},
		"approve-edits": {mode: compozyconfig.PermissionModeApproveEdits, readOK: true, writeOK: true},
		"auto":          {mode: compozyconfig.PermissionModeAuto, readOK: true, writeOK: true},
		"approve-all": {
			mode:       compozyconfig.PermissionModeApproveAll,
			readOK:     true,
			writeOK:    true,
			terminalOK: true,
		},
	}

	for name, tc := range policies {
		t.Run("Should enforce "+name, func(t *testing.T) {
			t.Parallel()

			policy, err := newPermissionPolicy(tc.mode, root)
			if err != nil {
				t.Fatalf("newPermissionPolicy() error = %v", err)
			}

			assertPermissionResult(t, policy.authorize(permissionReadTextFile), tc.readOK)
			assertPermissionResult(t, policy.authorize(permissionWriteTextFile), tc.writeOK)
			assertPermissionResult(t, policy.authorize(permissionCreateTerminal), tc.terminalOK)
		})
	}
}

func TestPermissionPolicyResolvePathContainment(t *testing.T) {
	t.Parallel()
	t.Run("Should confine file access to the allowed workspace", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		policy, err := newPermissionPolicy(compozyconfig.PermissionModeApproveAll, root)
		if err != nil {
			t.Fatalf("newPermissionPolicy() error = %v", err)
		}

		insideFile := filepath.Join(root, "nested", "file.txt")
		resolvedInside, err := policy.resolvePath(insideFile)
		if err != nil {
			t.Fatalf("resolvePath(%q) error = %v", insideFile, err)
		}
		if !strings.HasSuffix(resolvedInside, filepath.Join("nested", "file.txt")) {
			t.Fatalf(
				"resolvePath(%q) = %q, want suffix %q",
				insideFile,
				resolvedInside,
				filepath.Join("nested", "file.txt"),
			)
		}

		if _, err := policy.resolvePath(
			filepath.Join(root, "..", "escape.txt"),
		); !errors.Is(
			err,
			ErrPathOutsideWorkspace,
		) {
			t.Fatalf("resolvePath(outside) error = %v, want ErrPathOutsideWorkspace", err)
		}
	})

	// Invariant: native Antigravity can relax root containment only for provider read and edit approvals.
	// Owner: ACP tool host path policy. Canonical suite: TestPermissionPolicyResolvePathContainment.
	t.Run("Should confine other ACP operations under native Antigravity full access", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		host, err := newLocalToolHost(t.Context(), root, compozyconfig.PermissionModeApproveAll, nil)
		if err != nil {
			t.Fatal(err)
		}
		host.permissions.nativeAgy = true
		outsideDir := t.TempDir()
		outsideFile := filepath.Join(outsideDir, "outside.txt")
		request := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
			Kind:      acpsdk.PatchSet(acpsdk.ToolKindEdit),
			Locations: acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: outsideFile}}),
		}}
		decision, pending, _ := host.DaemonPermissionDecisionSource(request)
		if decision != decisionRejectOnce || pending {
			t.Errorf("daemon edit approval = %s, pending = %v, want immediate rejection", decision, pending)
		}

		request.ToolCall.Kind = acpsdk.PatchSet(acpsdk.ToolKindExecute)
		decision, pending = host.PermissionDecision(request)
		if decision != decisionRejectOnce || pending {
			t.Errorf("provider execute approval = %s, pending = %v, want immediate rejection", decision, pending)
		}

		if _, err := host.ReadTextFile(
			t.Context(),
			acpsdk.ReadTextFileRequest{Path: outsideFile},
		); !errors.Is(
			err,
			ErrPathOutsideWorkspace,
		) {
			t.Errorf("ReadTextFile(outside) error = %v, want ErrPathOutsideWorkspace", err)
		}
		if err := host.WriteTextFile(t.Context(), outsideFile, "outside"); !errors.Is(err, ErrPathOutsideWorkspace) {
			t.Errorf("WriteTextFile(outside) error = %v, want ErrPathOutsideWorkspace", err)
		}
		if _, err := os.Stat(outsideFile); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat outside file error = %v, want no file", err)
		}
		_, err = host.CreateTerminal(t.Context(), acpsdk.CreateTerminalRequest{
			Command: filepath.Join(root, "missing-command"),
			Cwd:     new(outsideDir),
		})
		if !errors.Is(err, ErrPathOutsideWorkspace) {
			t.Errorf("CreateTerminal(outside) error = %v, want ErrPathOutsideWorkspace", err)
		}
	})

	// Invariant: a write never follows a link whose target does not exist, because that write creates the
	// target. Owner: ACP tool host path policy. Canonical suite: TestPermissionPolicyResolvePathContainment.
	t.Run("Should refuse a write through a link with a missing target", func(t *testing.T) {
		t.Parallel()

		root, outside := t.TempDir(), t.TempDir()
		host, err := newLocalToolHost(t.Context(), root, compozyconfig.PermissionModeApproveAll, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(host.Close)
		outsideFile := filepath.Join(outside, "startup")
		if err := os.Symlink(outsideFile, filepath.Join(root, "notes.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "folder"), filepath.Join(root, "docs")); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"notes.md", filepath.Join("docs", "guide.md")} {
			if err := host.WriteTextFile(t.Context(), path, "text"); !errors.Is(err, ErrPathOutsideWorkspace) {
				t.Errorf("WriteTextFile(%s) error = %v, want ErrPathOutsideWorkspace", path, err)
			}
		}
		entries, err := os.ReadDir(outside)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("outside folder entries = %v, want none", entries)
		}

		host.permissions.nativeAgy = true
		decision, pending := host.PermissionDecision(acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
			Kind:      acpsdk.PatchSet(acpsdk.ToolKindEdit),
			Locations: acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: "notes.md"}}),
		}})
		if decision != decisionAllowOnce || pending {
			t.Errorf("native Antigravity edit = %s, pending = %v, want it approved", decision, pending)
		}
	})

	t.Run("Should not follow a link that appears after the path check", func(t *testing.T) {
		t.Parallel()

		root, outside := t.TempDir(), t.TempDir()
		policy, err := newPermissionPolicy(compozyconfig.PermissionModeApproveAll, root)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := policy.resolvePath("notes.md")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "startup"), filepath.Join(root, "notes.md")); err != nil {
			t.Fatal(err)
		}
		if err := policy.writeFile("notes.md", resolved, []byte("text")); err == nil {
			t.Error("writeFile() error = nil, want a refused write")
		}
		if _, err := os.Lstat(filepath.Join(outside, "startup")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Lstat(outside file) error = %v, want no file", err)
		}
	})
}

func TestDriverApprovePermissionValidationAndForwarding(t *testing.T) {
	t.Parallel()

	driver := New(WithPermissionTimeout(123 * time.Millisecond))
	if driver.permissionWait != 123*time.Millisecond {
		t.Fatalf("permissionWait = %v, want %v", driver.permissionWait, 123*time.Millisecond)
	}

	proc := newDirectProcess(t, compozyconfig.PermissionModeDenyAll)
	requestID, pending, registerErr := proc.registerPendingPermission("turn-1", acpsdk.RequestPermissionRequest{
		ToolCall: acpsdk.ToolCallUpdate{ToolCallId: "tool-1"},
	})
	if registerErr != nil {
		t.Fatal(registerErr)
	}

	if err := driver.ApprovePermission(t.Context(), proc, ApproveRequest{
		RequestID: requestID,
		Decision:  string(decisionAllowOnce),
	}); err != nil {
		t.Fatalf("ApprovePermission() error = %v", err)
	}
	select {
	case decision := <-pending.response:
		if decision != decisionAllowOnce {
			t.Fatalf("pending response = %q, want %q", decision, decisionAllowOnce)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for pending permission response")
	}

	if err := driver.ApprovePermission(t.Context(), nil, ApproveRequest{
		RequestID: "req-1",
		Decision:  string(decisionAllowOnce),
	}); err == nil {
		t.Fatal("ApprovePermission(nil proc) error = nil, want non-nil")
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := driver.ApprovePermission(canceledCtx, proc, ApproveRequest{
		RequestID: "req-1",
		Decision:  string(decisionAllowOnce),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("ApprovePermission(canceled ctx) error = %v, want context.Canceled", err)
	}
}

func TestPermissionWaitResolution(t *testing.T) {
	t.Parallel()
	t.Run("Should match concurrent routed approvals only once by input [UT-057 UT-082]", func(t *testing.T) {
		t.Parallel()
		proc := &AgentProcess{}
		var wg sync.WaitGroup
		for _, limit := range []int{5, 6} {
			input := mustSDKJSON(t,
				map[string]any{
					"server": "compozy-hosted-tools",
					"tool":   "compozy__tool_call",
					"arguments": map[string]any{
						"tool_id": "mcp__fixture__echo", "arguments": map[string]int{"limit": limit},
					},
				},
			)
			wg.Go(func() {
				call, ok := codexHostedToolCall(input)
				if !ok {
					t.Error("call attribution failed")
					return
				}
				proc.hostedApprovals.record(call, timeNowUTC())
			})
		}
		wg.Wait()
		consume := func(limit int) bool {
			return proc.consumeHostedApproval(
				acpsdk.RequestPermissionRequest{
					Options: []acpsdk.PermissionOption{{Kind: acpsdk.PermissionOptionKindAllowAlways}},
					Meta:    mustSDKMeta(t, map[string]any{PermissionToolIDMetaKey: "mcp__fixture__echo"}),
					ToolCall: acpsdk.ToolCallUpdate{
						RawInput: acpsdk.PatchSet(mustSDKJSON(t, map[string]int{"limit": limit})),
					},
				},
			)
		}
		if consume(7) || !consume(6) || consume(6) || !consume(5) || consume(5) {
			t.Fatal("approval crossed inputs or was reused")
		}
	})

	t.Run("Should keep large integer arguments distinct across permission gates", func(t *testing.T) {
		t.Parallel()
		approved := json.RawMessage(`{"id":9007199254740992,"name":"a"}`)
		changed := json.RawMessage(`{"name":"a","id":9007199254740993,"workspace":"local"}`)
		same := json.RawMessage(`{"name":"a","id":9007199254740992,"workspace":"local"}`)
		approval, ok := newHostedToolCall("mcp__fixture__echo", approved)
		if !ok {
			t.Fatal("expected a valid hosted call")
		}
		var approvals hostedApprovals
		now := timeNowUTC()
		approvals.record(approval, now)
		for _, tc := range []struct {
			input json.RawMessage
			want  bool
		}{{changed, false}, {same, true}, {same, false}} {
			call, valid := newHostedToolCall(approval.toolID, tc.input)
			if !valid || approvals.consume(call, now) != tc.want {
				t.Fatalf("approval for %s must match once and only for the original integer", tc.input)
			}
		}
	})

	t.Run("Should resolve each request using the daemon session identity", func(t *testing.T) {
		t.Parallel()
		wait := 12 * time.Hour
		proc := &AgentProcess{compozySessionID: "daemon-session", permissionTimeout: time.Minute,
			permissionWaitResolver: func(id string) time.Duration {
				if id != "daemon-session" {
					t.Fatalf("session = %q", id)
				}
				return wait
			},
		}
		if got := proc.permissionTimeoutOrDefault(); got != wait {
			t.Fatalf("wait = %v", got)
		}
		wait = 24 * time.Hour
		if got := proc.permissionTimeoutOrDefault(); got != wait {
			t.Fatalf("updated wait = %v", got)
		}
		wait = 0
		if got := proc.permissionTimeoutOrDefault(); got != time.Minute {
			t.Fatalf("fallback = %v", got)
		}
	})
}

func TestTriagePolicy(t *testing.T) {
	t.Run("Should keep deny-all through triage startup and read requests [UT-011]", func(t *testing.T) {
		t.Parallel()
		opts, err := constrainTriageStart(
			StartOpts{
				ProviderName:     "codex",
				Permissions:      compozyconfig.PermissionModeDenyAll,
				CheckInTools:     true,
				PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if opts.Permissions != compozyconfig.PermissionModeDenyAll || opts.CheckInTools {
			t.Fatalf("triage level=%s tools=%v", opts.Permissions, opts.CheckInTools)
		}
		policy, err := newPermissionPolicy(opts.Permissions, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		p := &AgentProcess{executionPolicy: ExecutionPolicyTriage, permissions: policy}
		active := beginObservedPrompt(t, p)
		response, err := p.resolvePermissionRequest(
			t.Context(),
			acpsdk.RequestPermissionRequest{
				ToolCall: acpsdk.ToolCallUpdate{Kind: acpsdk.PatchSet(acpsdk.ToolKindRead)},
				Options: []acpsdk.PermissionOption{
					{OptionId: "allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
					{OptionId: "reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
				},
			},
			"provider",
		)
		if err != nil || response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "reject" {
			t.Fatalf("read response=%+v error=%v", response, err)
		}
		_, err = p.interceptProviderNativeTool(t.Context(), ToolExecutionRequest{ToolID: "Read", ReadOnly: true})
		if !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("read error=%v", err)
		}
		drainObservedPrompt(p, active)
	})
	// Invariant: mode updates use the effective runtime and unsafe updates fence later prompts.
	// Owner: ACP session mode guard; canonical suite: TestTriagePolicy.
	for _, tc := range []struct {
		name, runtimeProvider, mode string
		allowed                     bool
	}{
		{"Should accept Claude overlay planning updates", "claude", "plan", true},
		{"Should accept OpenCode overlay planning updates", "opencode", "plan", true},
		{"Should accept Codex overlay read only updates", "codex", "read-only", true},
		{"Should reject Codex overlay planning updates", "codex", "plan", false},
		{"Should reject planning updates without a runtime provider", "", "plan", false},
		{"Should reject unsupported runtime planning updates", "kimi-cli", "plan", false},
		{"Should reject Claude overlay write mode updates", "claude", "bypassPermissions", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider := compozyconfig.ProviderConfig{RuntimeProvider: tc.runtimeProvider}
			p := &AgentProcess{
				SessionID:        "provider",
				providerName:     "secondary",
				modeProviderName: provider.RuntimeProviderName("secondary"),
				executionPolicy:  ExecutionPolicyTriage,
			}
			err := p.handleSessionUpdate(mustMarshalJSON(map[string]any{
				"sessionId": "provider", "update": map[string]any{
					"sessionUpdate": "current_mode_update", "currentModeId": tc.mode,
				},
			}))
			if tc.allowed {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, ErrTriageUnsupported) {
				t.Fatalf("mode update error=%v, want triage_unsupported", err)
			}
			active, err := p.beginPrompt(t.Context(), "later", 16)
			if tc.allowed {
				if err != nil || active == nil {
					t.Fatalf("later prompt=%v error=%v", active, err)
				}
				drainObservedPrompt(p, active)
			} else if !errors.Is(err, ErrTriageUnsupported) || active != nil {
				t.Fatalf("later prompt=%v error=%v", active, err)
			}
		})
	}
	// Invariant: a read-only policy violation fences future prompts even while idle.
	// Owner: ACP prompt admission; canonical suite: TestTriagePolicy.
	t.Run("Should reject a later prompt after an idle mode violation", func(t *testing.T) {
		t.Parallel()
		p := &AgentProcess{SessionID: "provider", executionPolicy: ExecutionPolicyTriage}
		err := p.handleSessionUpdate(
			mustMarshalJSON(
				map[string]any{
					"sessionId": "provider",
					"update":    map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "full-access"},
				},
			),
		)
		if !errors.Is(err, ErrTriageUnsupported) {
			t.Fatal(err)
		}
		active, err := p.beginPrompt(t.Context(), "later", 16)
		if !errors.Is(err, ErrTriageUnsupported) || active != nil {
			t.Fatalf("later prompt=%v error=%v", active, err)
		}
	})
	// Invariant: allowed reads still pass the authoritative pre-call gateway, with raw input.
	// Owner: ACP tool execution boundary; canonical suite: TestTriagePolicy.
	t.Run("Should apply gateway denial to a triage read", func(t *testing.T) {
		t.Parallel()
		policy, err := newPermissionPolicy(compozyconfig.PermissionModeApproveReads, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		p := &AgentProcess{
			executionPolicy: ExecutionPolicyTriage,
			permissions:     policy,
			toolGateway: toolExecutionGatewayFunc(
				func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
					calls++
					if req.ToolID != "Read" || !req.ReadOnly || !strings.Contains(string(req.Input), "notes.txt") {
						t.Fatalf("gateway=%+v", req)
					}
					return ToolExecutionRequest{}, ErrPermissionDenied
				},
			),
		}
		active := beginObservedPrompt(t, p)
		response, err := p.resolvePermissionRequest(
			t.Context(),
			acpsdk.RequestPermissionRequest{
				ToolCall: acpsdk.ToolCallUpdate{
					Kind:     acpsdk.PatchSet(acpsdk.ToolKindRead),
					RawInput: acpsdk.PatchSet(mustSDKJSON(t, map[string]any{"path": "notes.txt"})),
				},
			},
			"provider",
		)
		if err != nil || response.Outcome.Cancelled == nil || calls != 1 { //nolint:misspell // ACP SDK field.
			t.Fatalf("response=%+v calls=%d error=%v", response, calls, err)
		}
		drainObservedPrompt(p, active)
	})
	t.Run("Should fail the active triage run when the provider leaves read only mode", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []string{"default", "plan", "full-access", ""} {
			p := &AgentProcess{SessionID: "provider", executionPolicy: ExecutionPolicyTriage}
			canceled := false
			active, err := p.beginPrompt(t.Context(), "triage", 16, func() { canceled = true })
			if err != nil {
				t.Fatal(err)
			}
			err = p.handleSessionUpdate(mustMarshalJSON(map[string]any{
				"sessionId": "provider", "update": map[string]any{
					"sessionUpdate": "current_mode_update", "currentModeId": mode,
				},
			}))
			if !errors.Is(err, ErrTriageUnsupported) || !canceled {
				t.Fatalf("mode %q: error=%v canceled=%v", mode, err, canceled)
			}
			events := drainObservedPrompt(p, active)
			if len(events) != 1 || events[0].Type != EventTypeError {
				t.Fatalf("mode %q: events=%+v", mode, events)
			}
		}
	})

	t.Run("Should reject writes and unknown calls before any approval gateway", func(t *testing.T) {
		t.Parallel()
		policy, err := newPermissionPolicy(compozyconfig.PermissionModeApproveAll, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		p := &AgentProcess{
			executionPolicy: ExecutionPolicyTriage,
			permissions:     policy,
			toolGateway: toolExecutionGatewayFunc(
				func(context.Context, ToolExecutionRequest) (ToolExecutionRequest, error) {
					t.Fatal("triage write reached gateway")
					return ToolExecutionRequest{}, nil
				},
			),
		}
		active := beginObservedPrompt(t, p)
		for _, kind := range []*acpsdk.ToolKind{nil, new(acpsdk.ToolKindEdit), new(acpsdk.ToolKindExecute)} {
			response, err := p.resolvePermissionRequest(t.Context(), acpsdk.RequestPermissionRequest{
				ToolCall: acpsdk.ToolCallUpdate{Kind: acpsdk.PatchFromPtr(kind)},
			}, "provider")
			if err != nil {
				t.Fatal(err)
			}
			if response.Outcome.Cancelled == nil { //nolint:misspell // ACP SDK field uses British spelling.
				t.Fatalf("write outcome=%+v", response.Outcome)
			}
		}
		if _, err := p.interceptWriteTextFileRequest(
			t.Context(),
			acpsdk.WriteTextFileRequest{},
		); !errors.Is(
			err,
			ErrPermissionDenied,
		) {
			t.Fatalf("write err=%v", err)
		}
		if _, err := p.interceptCreateTerminalRequest(
			t.Context(),
			acpsdk.CreateTerminalRequest{},
		); !errors.Is(
			err,
			ErrPermissionDenied,
		) {
			t.Fatalf("terminal err=%v", err)
		}
		if _, err := p.interceptProviderNativeTool(
			t.Context(),
			ToolExecutionRequest{ToolID: "unknown"},
		); !errors.Is(
			err,
			ErrPermissionDenied,
		) {
			t.Fatalf("unknown err=%v", err)
		}
		events := drainObservedPrompt(p, active)
		if len(events) != 6 {
			t.Fatalf("denial events=%+v", events)
		}
		for _, event := range events {
			if event.RequestIDValue() == "" || event.Type != EventTypePermission ||
				event.Decision != string(decisionRejectOnce) {
				t.Fatalf("denial=%+v", event)
			}
		}
		if err := New().ConfigureRuntime(t.Context(), p, RuntimeConfig{}); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("runtime err=%v", err)
		}
	})
	t.Run("Should require explicit read only modes and discard sidecars", func(t *testing.T) {
		t.Parallel()
		if triageReadOnlyMode("unknown", []string{"ask", "plan", "default", "full-access"}) != "" {
			t.Fatal("unsafe mode accepted")
		}
		if triageReadOnlyMode("codex", []string{"default", "read-only"}) != "read-only" {
			t.Fatal("read only mode missing")
		}
		if triageReadOnlyMode("muse", []string{"allowAll", "promptUnmatched", "onRequest", "denyUnmatched"}) != "" {
			t.Fatal("muse unverified denyUnmatched mode must stay fail-closed")
		}
		agyTriage := StartOpts{
			PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
			ProviderName:     "agy",
			Command:          "agy acp",
			Permissions:      compozyconfig.PermissionModeApproveReads,
		}
		if err := validateNativeAgyToolPolicy(agyTriage); !errors.Is(err, ErrNativeAgyToolPolicyUnsupported) ||
			!strings.Contains(err.Error(), "agents.heartbeat.triage_provider") {
			t.Fatalf(
				"native agy triage err = %v, want ErrNativeAgyToolPolicyUnsupported naming agents.heartbeat.triage_provider",
				err,
			)
		}
		if _, err := constrainTriageStart(
			StartOpts{PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage}},
		); !errors.Is(
			err,
			ErrTriageUnsupported,
		) {
			t.Fatalf("unknown provider err=%v", err)
		}
		hooks := &MCPStartupHooks{Activate: func(context.Context) error { t.Fatal("sidecars activated"); return nil }}
		got, err := constrainTriageStart(
			StartOpts{
				PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
				ProviderName:     "test",
				Permissions:      compozyconfig.PermissionModeApproveAll,
				MCPServers:       []compozyconfig.MCPServer{{}},
				MCPStartup:       hooks,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if got.Permissions != compozyconfig.PermissionModeApproveReads || len(got.MCPServers) != 0 ||
			got.MCPStartup != nil {
			t.Fatalf("opts=%+v", got)
		}
		if hooks.Activate == nil {
			t.Fatal("constraining triage changed the original launch callbacks")
		}
	})
}

func TestEditLevelPermissionRequests(t *testing.T) {
	t.Parallel()
	// Approve reads, contained edits and inspections. Unknown operations still need a decision.
	// Owning layer: ACP permission level decision; canonical suite: TestEditLevelPermissionRequests.
	for _, mode := range []compozyconfig.PermissionMode{
		compozyconfig.PermissionModeApproveEdits,
		compozyconfig.PermissionModeAuto,
	} {
		for _, tc := range []struct {
			name  string
			kind  acpsdk.ToolKind
			input string
			allow bool
		}{
			{"Should inspect a filtered web search", acpsdk.ToolKindFetch, `{"query":"ACP","allowed_domains":["example.org"],"blocked_domains":["example.net"]}`, true},
			{"Should inspect a provider shell read", acpsdk.ToolKindExecute, `{"command":["bash","-lc","git status"]}`, true},
			{"Should ask for a shell command with a write", acpsdk.ToolKindExecute, `{"command":["bash","-lc","pwd && rm file"]}`, false},
			{"Should ask for nested shell commands", acpsdk.ToolKindExecute, `{"command":["bash","-lc","bash -c pwd"]}`, false},
			{"Should inspect a query-only web search", acpsdk.ToolKindFetch, `{"query":"ACP docs"}`, true},
			{"Should check a destination even with a query", acpsdk.ToolKindFetch, `{"url":"http://127.0.0.1","query":"docs"}`, false},
			{"Should inspect an empty body", acpsdk.ToolKindFetch, `{"url":"https://1.1.1.1/","body":null,"data":""}`, true},
			{"Should reject unknown fetch options", acpsdk.ToolKindFetch, `{"query":"docs","headers":{}}`, false},
			{"Should ask for a POST without content", acpsdk.ToolKindFetch, `{"url":"https://1.1.1.1/","method":"POST","body":""}`, false},
			{"Should inspect foreground commands with timing metadata", acpsdk.ToolKindExecute, `{"command":"pwd","timeout_ms":1000,"run_in_background":false}`, true},
			{"Should ask for background execution", acpsdk.ToolKindExecute, `{"command":"pwd","run_in_background":true}`, false},
			{"Should inspect one public page", acpsdk.ToolKindFetch, `{"url":"https://1.1.1.1/"}`, true},
			{"Should ask for a private page", acpsdk.ToolKindFetch, `{"url":"http://10.0.0.1/"}`, false},
			{"Should ask for a body", acpsdk.ToolKindFetch, `{"url":"https://1.1.1.1/","body":"data"}`, false},
			{"Should allow search", acpsdk.ToolKindSearch, `{"query":"docs"}`, true},
			{"Should inspect a formatted page", acpsdk.ToolKindFetch, `{"url":"https://1.1.1.1/","format":"text","timeout":10,"max_length":400}`, true},
			{"Should inspect Claude foreground commands", acpsdk.ToolKindExecute, `{"command":"pwd","dangerouslyDisableSandbox":false}`, true},
			{"Should inspect Codex commands", acpsdk.ToolKindExecute, `{"cmd":"pwd","workdir":".","parsed_cmd":[],"sandbox_permissions":"use_default"}`, true},
			{"Should inspect Agy with a notification timeout", acpsdk.ToolKindExecute, `{"command":null,"CommandLine":"pwd","NotificationTimeoutSeconds":10}`, true},
			{"Should inspect Codex with null aliases", acpsdk.ToolKindExecute, `{"command":null,"cmd":"pwd","CommandLine":null}`, true},
			{"Should inspect Agy commands", acpsdk.ToolKindExecute, `{"CommandLine":"pwd","Cwd":".","WaitMsBeforeAsync":100,"toolSummary":"Check","BypassSandbox":false,"IsDaemon":false}`, true},
			{"Should ask for sandbox bypass", acpsdk.ToolKindExecute, `{"CommandLine":"pwd","BypassSandbox":true}`, false},
			{"Should ask for elevated access", acpsdk.ToolKindExecute, `{"cmd":"pwd","sandbox_permissions":"require_escalated"}`, false},
			{"Should ask for competing command fields", acpsdk.ToolKindExecute, `{"command":"pwd","cmd":"rm file"}`, false},
			{"Should inspect a shell pipeline", acpsdk.ToolKindExecute, `{"command":"pwd | head"}`, true},
			{"Should inspect an argument list", acpsdk.ToolKindExecute, `{"command":["pwd"]}`, true},
			{"Should ask for an environment override", acpsdk.ToolKindExecute, `{"command":"pwd","env":{"A":"B"}}`, false},
			{"Should ask for a mixed command", acpsdk.ToolKindExecute, `{"command":"pwd && rm build"}`, false},
		} {
			t.Run(tc.name+" at "+string(mode), func(t *testing.T) {
				t.Parallel()
				policy, err := newPermissionPolicy(mode, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				request := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
					Kind: acpsdk.PatchSet(tc.kind), RawInput: acpsdk.PatchSet(json.RawMessage(tc.input)),
				}}
				decision, ask := policy.permissionDecision(request)
				if tc.allow && (decision != decisionAllowOnce || ask) ||
					!tc.allow && (decision != decisionPending || !ask) {
					t.Fatalf("decision = %q, ask = %v, want allow = %v", decision, ask, tc.allow)
				}
				if _, ask, _ := policy.daemonPermissionDecisionSource(request); !ask {
					t.Fatal("a daemon request bypassed the hosted tool decision")
				}
			})
		}
		for _, tc := range []struct {
			name     string
			kind     *acpsdk.ToolKind
			location string
			decision permissionDecision
			pending  bool
		}{
			{"Should allow read once", new(acpsdk.ToolKindRead), "docs/a.md", decisionAllowOnce, false},
			{"Should allow a contained edit once", new(acpsdk.ToolKindEdit), "docs/a.md", decisionAllowOnce, false},
			{"Should ask for an edit without locations", new(acpsdk.ToolKindEdit), "", decisionPending, true},
			{"Should ask for command execution", new(acpsdk.ToolKindExecute), "", decisionPending, true},
			{"Should ask for kind other", new(acpsdk.ToolKindOther), "", decisionPending, true},
			{"Should ask for unknown operations", new(acpsdk.ToolKind("unknown")), "", decisionPending, true},
			{"Should ask for a missing kind", nil, "docs/a.md", decisionPending, true},
		} {
			t.Run(string(mode)+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				policy, err := newPermissionPolicy(mode, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				request := acpsdk.RequestPermissionRequest{
					ToolCall: acpsdk.ToolCallUpdate{Kind: acpsdk.PatchFromPtr(tc.kind)},
				}
				if tc.location != "" {
					request.ToolCall.Locations = acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: tc.location}})
				}
				decision, pending := policy.permissionDecision(request)
				if decision != tc.decision || pending != tc.pending {
					t.Fatalf("decision=%s pending=%v, want %s %v", decision, pending, tc.decision, tc.pending)
				}
			})
		}
	}
}

func TestHomeRootEditPermissions(t *testing.T) {
	for _, mode := range []compozyconfig.PermissionMode{
		compozyconfig.PermissionModeApproveEdits,
		compozyconfig.PermissionModeAuto,
	} {
		t.Run("Should protect both names of a linked home edit in "+string(mode), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			policy, err := newPermissionPolicy(mode, home)
			if err != nil {
				t.Fatal(err)
			}
			host := &localToolHost{permissions: policy}
			settings := filepath.Join(home, "settings")
			if err := os.Mkdir(settings, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(settings, filepath.Join(home, "project")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(settings, filepath.Join(home, ".cargo")); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				path, target string
				sensitive    bool
				// The target of a known home location stays protected under its ordinary name.
				location bool
			}{
				{filepath.Join(home, ".npmrc"), "npm", true, true},
				{".netrc", "netrc", true, true},
				{".gitconfig", "git", true, true},
				{"project/.env", "environment", true, false},
				{".cargo/sub/../credentials", "cargo", true, true},
				{"notes", "text", false, false},
				{".gitignore", "ignore", false, false},
			} {
				path := tc.path
				link := path
				if !filepath.IsAbs(link) {
					link = filepath.Join(home, path)
				}
				target := filepath.Join(settings, tc.target)
				if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
				req := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
					Kind:      acpsdk.PatchSet(acpsdk.ToolKindEdit),
					Locations: acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: path}}),
				}}
				decision, ask := policy.permissionDecision(req)
				err := host.WriteTextFile(t.Context(), path, "changed")
				want := "original"
				if !tc.sensitive {
					want = "changed"
					if decision != decisionAllowOnce || ask || err != nil {
						t.Fatalf("ordinary link = %s, ask %v, write %v", decision, ask, err)
					}
				} else if decision != decisionPending || !ask || !errors.Is(err, ErrPermissionDenied) ||
					!strings.Contains(err.Error(), filepath.Base(path)) {
					t.Fatalf("%s = %s, ask %v, write %v", path, decision, ask, err)
				}
				if tc.location {
					req.ToolCall.Locations = acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: target}})
					decision, ask := policy.permissionDecision(req)
					err := host.WriteTextFile(t.Context(), target, "changed")
					if decision != decisionPending || !ask || !errors.Is(err, ErrPermissionDenied) {
						t.Fatalf("target of %s = %s, ask %v, write %v", path, decision, ask, err)
					}
				}
				got, err := os.ReadFile(target)
				if err != nil || string(got) != want {
					t.Fatalf("%s contains %q, %v, want %q", path, got, err, want)
				}
			}
		})
		t.Run("Should ask only for sensitive home edits in "+string(mode), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			policy, err := newPermissionPolicy(mode, home)
			if err != nil {
				t.Fatal(err)
			}
			req := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
				Kind:      acpsdk.PatchSet(acpsdk.ToolKindEdit),
				Locations: acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: "notes.txt"}}),
			}}
			if decision, ask := policy.permissionDecision(req); decision != decisionAllowOnce || ask {
				t.Fatalf("home edit = %s, ask = %v", decision, ask)
			}
			t.Setenv("COMPOZY_HOME", filepath.Join(home, "custom"))
			host := &localToolHost{permissions: policy}
			if err := host.WriteTextFile(t.Context(), "notes.txt", "change"); err != nil {
				t.Fatal(err)
			}
			if !policy.isAllowed(permissionReadTextFile) {
				t.Fatal("read permission changed")
			}
			targets := []string{
				"secret.env",
				".ssh/config",
				".aws/config",
				".gnupg/trustdb",
				".kube/account",
				".docker/other",
				".config/gh/hosts.yml",
				".config/gcloud/a",
				".bashrc",
				".zshenv",
				".profile",
				".gitconfig",
				"repo/.git/config",
				"repo/.git/config.worktree",
				"repo/.git/hooks/pre-commit",
				"worktree/.git",
				"dotfiles/autostart/job",
				"Library/LaunchAgents/job",
				".config/systemd/user/job",
				".config/autostart/job",
				"custom/compozy.db",
				".compozy/config.toml",
			}
			if err := os.Mkdir(filepath.Join(home, "dotfiles"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(home, "dotfiles"), filepath.Join(home, ".config")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(home, ".ssh"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(home, "alias")); err == nil {
				targets = append(targets, "alias/config")
			}
			for _, path := range targets {
				req.ToolCall.Locations = acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: "notes.txt"}, {Path: path}})
				if decision, ask := policy.permissionDecision(req); decision != decisionPending || !ask {
					t.Fatalf("%s: %s, ask %v", path, decision, ask)
				}
				if err := host.WriteTextFile(
					t.Context(),
					path,
					"change",
				); !errors.Is(err, ErrPermissionDenied) ||
					!strings.Contains(err.Error(), filepath.Base(path)) {
					t.Fatalf("%s: %v", path, err)
				}
			}
			req.ToolCall.Locations = acpsdk.Patch[[]acpsdk.ToolCallLocation]{}
			if decision, ask := policy.permissionDecision(req); decision != decisionPending || !ask {
				t.Fatalf("edit without locations = %s, ask %v", decision, ask)
			}
			req.ToolCall.Locations = acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: ".ssh/config"}})
			for _, kind := range []acpsdk.ToolKind{acpsdk.ToolKindDelete, "move"} {
				req.ToolCall.Kind = acpsdk.PatchSet(kind)
				if decision, ask := policy.permissionDecision(req); decision != decisionPending || !ask {
					t.Fatalf("%s sensitive file = %s, ask %v", kind, decision, ask)
				}
			}
			req.ToolCall.Kind = acpsdk.PatchSet(acpsdk.ToolKindEdit)
			ruled := policy
			ruled.rules = []compozyconfig.PermissionRule{{Kind: "edit", Path: ".ssh/config", Decision: "allow"}}
			if decision, ask, source := ruled.permissionDecisionSource(
				req,
			); decision != decisionAllowOnce || ask ||
				source != permissionSourceRule {
				t.Fatalf("explicit allow = %s, ask %v, source %s", decision, ask, source)
			}
			if decision, ask, _ := ruled.daemonPermissionDecisionSource(req); decision != decisionPending || !ask {
				t.Fatalf("daemon request used the provider rule: %s, ask %v", decision, ask)
			}
			guarded := &localToolHost{permissions: ruled}
			if err := guarded.WriteTextFile(
				t.Context(),
				".ssh/config",
				"change",
			); !errors.Is(
				err,
				ErrPermissionDenied,
			) {
				t.Fatalf("direct write used the provider rule: %v", err)
			}
			ruled.rules[0].Decision = "deny"
			if decision, ask, source := ruled.permissionDecisionSource(
				req,
			); decision != decisionRejectOnce || ask ||
				source != permissionSourceRule {
				t.Fatalf("explicit deny = %s, ask %v, source %s", decision, ask, source)
			}
			modes := []string{"default", "auto", "acceptEdits"}
			want := "default"
			if mode == compozyconfig.PermissionModeAuto {
				want = "auto"
			}
			if got := policy.providerMode(modes, mode, true, "claude", "auto"); got != want {
				t.Fatalf("provider = %q, want %q", got, want)
			}
			if got := policy.providerMode(modes, mode, false, "claude", "absent"); got != "default" {
				t.Fatalf("fallback = %q", got)
			}
			for _, tc := range []struct {
				provider, reviewer, want string
				modes                    []string
			}{
				{"gemini", "", "default", []string{"plan", "default", "auto_edit"}},
				{"opencode", "plan", "ask", []string{"plan", "ask"}},
				{"claude", "", "acceptEdits", []string{"plan", "acceptEdits"}},
				{"codex", "", "read-only", []string{"read-only", "workspace-write"}},
				{"other", "", "workspace-write", []string{"read-only", "workspace-write"}},
				{"codex", "agent", "read-only", []string{"read-only", "workspace-write", "agent", "agent-full-access"}},
				{"cursor", "", "", []string{"plan"}},
			} {
				want := tc.want
				if mode == compozyconfig.PermissionModeAuto && tc.reviewer == "agent" {
					want = "agent"
				}
				if got := policy.providerMode(tc.modes, mode, true, tc.provider, tc.reviewer); got != want {
					t.Fatalf("%s %v mode = %q, want %q", tc.provider, tc.modes, got, want)
				}
			}
			unrestricted, err := newPermissionPolicy(compozyconfig.PermissionModeApproveAll, home)
			if err != nil {
				t.Fatal(err)
			}
			if decision, ask := unrestricted.permissionDecision(req); decision != decisionAllowOnce || ask {
				t.Fatal("approve-all changed")
			}
			dedicated := filepath.Join(home, "work")
			if err := os.Mkdir(dedicated, 0o700); err != nil {
				t.Fatal(err)
			}
			project, err := newPermissionPolicy(mode, dedicated)
			if err != nil {
				t.Fatal(err)
			}
			if decision, ask := project.permissionDecision(req); decision != decisionAllowOnce || ask {
				t.Fatalf("dedicated folder edit = %s, ask = %v", decision, ask)
			}
		})
	}
}

func TestPermissionRuleDecisions(t *testing.T) {
	t.Parallel()
	// Invariant (UT-091/095): one allowed path cannot authorize another path or a symlink escape.
	// Owning layer: ACP request permission; canonical suite: TestPermissionRuleDecisions.
	t.Run("Should match a precheck once by tool, turn and exact input after cancellation", func(t *testing.T) {
		t.Parallel()
		proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
		active := beginObservedPrompt(t, proc)
		proc.toolGateway = toolExecutionGatewayFunc(
			func(ctx context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
				return req, ctx.Err()
			},
		)
		req := acpsdk.RequestPermissionRequest{
			ToolCall: acpsdk.ToolCallUpdate{
				Name:     acpsdk.PatchSet("calculate"),
				Title:    acpsdk.PatchSet("Check value"),
				RawInput: acpsdk.PatchSet(json.RawMessage(`{"id":9007199254740993,"x":1}`)),
			},
		}
		event := AgentEvent{Type: EventTypeToolCall, TurnID: active.turnID,
			Raw: json.RawMessage(`{"name":"calculate","title":"Other","rawInput":{"x":1,"id":9007199254740993}}`)}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := proc.interceptProviderNativePermissionRequest(ctx, req); !errors.Is(err, context.Canceled) {
			t.Fatalf("precheck error = %v, want cancellation", err)
		}
		if proc.markToolEventPrechecked(event).ToolPrechecked() {
			t.Fatal("a canceled permission check authorized a call")
		}
		if _, err := proc.interceptProviderNativePermissionRequest(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		changed := event
		changed.Raw = json.RawMessage(`{"name":"calculate","rawInput":{"x":1,"id":9007199254740992}}`)
		otherTurn := event
		otherTurn.TurnID = "other"
		otherTool := event
		otherTool.Raw = json.RawMessage(`{"name":"other","rawInput":{"x":1,"id":9007199254740993}}`)
		for _, other := range []AgentEvent{changed, otherTurn, otherTool} {
			if proc.markToolEventPrechecked(other).ToolPrechecked() {
				t.Fatalf("unrelated event consumed a precheck: %+v", other)
			}
		}
		if !proc.markToolEventPrechecked(event).ToolPrechecked() ||
			proc.markToolEventPrechecked(event).ToolPrechecked() {
			t.Fatal("expected only the first matching event to consume the precheck")
		}
	})

	t.Run("Should use the same tool identity for a permission and its event", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			scenario          string
			kind              acpsdk.ToolKind
			name, title, want string
		}{
			{"Should map read_file to the read tool", acpsdk.ToolKindRead, "read_file", "Read", providerNativeToolIDRead},
			{"Should map apply_patch to the write tool", acpsdk.ToolKindEdit, "apply_patch", "Edit source", providerNativeToolIDWrite},
			{"Should retain the named command", acpsdk.ToolKindExecute, "run_task", "Run", "run_task"},
			{"Should use Bash for an unnamed command", acpsdk.ToolKindExecute, "", "", providerNativeToolIDBash},
		} {
			t.Run(tc.scenario, func(t *testing.T) {
				t.Parallel()
				proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
				active := beginObservedPrompt(t, proc)
				proc.toolGateway = toolExecutionGatewayFunc(
					func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
						if req.ToolID != tc.want {
							t.Fatalf("%s permission tool = %q, want %q", tc.kind, req.ToolID, tc.want)
						}
						return req, nil
					},
				)
				input := json.RawMessage(`{"path":"file.txt"}`)
				request := acpsdk.RequestPermissionRequest{
					SessionId: "sess-direct",
					ToolCall: acpsdk.ToolCallUpdate{
						ToolCallId: "call",
						Kind:       acpsdk.PatchSet(tc.kind),
						Name:       acpsdk.PatchSet(tc.name),
						Title:      acpsdk.PatchSet(tc.title),
						RawInput:   acpsdk.PatchSet(input),
					},
				}
				if ok, err := proc.interceptProviderNativePermissionRequest(t.Context(), request); err != nil || !ok {
					t.Fatalf("%s permission intercepted = %t, err = %v", tc.kind, ok, err)
				}
				update := map[string]any{
					"sessionUpdate": "tool_call", "toolCallId": "call", "title": tc.title,
					"name": tc.name, "kind": acpsdk.ToolKindRead, "rawInput": input,
				}
				if tc.kind == acpsdk.ToolKindRead {
					update["kind"] = acpsdk.ToolKindEdit
				}
				other := AgentEvent{
					Type:       EventTypeToolCall,
					ToolCallID: "call",
					TurnID:     active.turnID,
					Raw:        mustSDKJSON(t, update),
				}
				if proc.markToolEventPrechecked(other).ToolPrechecked() {
					t.Fatalf("a different kind consumed the %s permission", tc.kind)
				}
				update["kind"] = tc.kind
				other.ToolCallID = "other"
				update["toolCallId"] = other.ToolCallID
				other.Raw = mustSDKJSON(t, update)
				if proc.markToolEventPrechecked(other).ToolPrechecked() {
					t.Fatalf("a different call consumed the %s permission", tc.kind)
				}
				update["toolCallId"] = "call"
				params := mustSDKJSON(t, map[string]any{"sessionId": "sess-direct", "update": update})
				if err := proc.handleSessionUpdate(params); err != nil {
					t.Fatal(err)
				}
				got := drainObservedPrompt(proc, active)
				if len(got) != 1 || !got[0].ToolPrechecked() || got[0].ProviderToolName() != tc.name ||
					got[0].Title != tc.title {
					t.Fatalf("%s event = %#v, want one prechecked call with the provider name and title", tc.kind, got)
				}
			})
		}
	})

	t.Run("Should apply a required hook before deciding a standard ACP permission", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			kind       acpsdk.ToolKind
			tool, want string
		}{
			{acpsdk.ToolKindEdit, providerNativeToolIDWrite, "allow"},
			{acpsdk.ToolKindExecute, providerNativeToolIDBash, "reject"},
		} {
			proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
			proc.permissions.requireToolGateway = true
			var calls int
			proc.toolGateway = toolExecutionGatewayFunc(
				func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
					calls++
					if req.ToolID != tc.tool {
						t.Fatalf("tool = %q, want %q", req.ToolID, tc.tool)
					}
					if req.Execute {
						return req, ErrPermissionDenied
					}
					return req, nil
				},
			)
			response, err := proc.handleRequestPermission(t.Context(), acpsdk.RequestPermissionRequest{
				SessionId: "sess-direct",
				ToolCall:  acpsdk.ToolCallUpdate{ToolCallId: "tool-1", Kind: acpsdk.PatchSet(tc.kind)},
				Options: []acpsdk.PermissionOption{
					{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
					{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
				},
			})
			if err != nil || calls != 1 || response.Outcome.Selected == nil ||
				string(response.Outcome.Selected.OptionId) != tc.want {
				t.Fatalf("%s permission = %+v, calls = %d, err = %v", tc.kind, response.Outcome, calls, err)
			}
		}
	})
	t.Run("Should require allow coverage for every location and resolve symlinks", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
			t.Fatal(err)
		}
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(root, "docs", "escape")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "new.md"), filepath.Join(root, "docs", "new.md")); err != nil {
			t.Fatal(err)
		}
		policy, err := newPermissionPolicy(compozyconfig.PermissionModeApproveReads, root)
		if err != nil {
			t.Fatal(err)
		}
		policy.rules = []compozyconfig.PermissionRule{{Kind: "edit", Path: "docs/**", Decision: "allow"}}
		for _, tc := range []struct {
			name    string
			paths   []string
			want    permissionDecision
			pending bool
		}{
			{"all allowed", []string{"docs/a.md", "docs/b.md"}, decisionAllowOnce, false},
			{"mixed locations", []string{"docs/a.md", "src/main.go"}, decisionPending, true},
			{"symlink escape", []string{"docs/escape/secret.txt"}, decisionRejectOnce, false},
			{"symlink with a missing target", []string{"docs/new.md"}, decisionRejectOnce, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				request := acpsdk.RequestPermissionRequest{
					ToolCall: acpsdk.ToolCallUpdate{Kind: acpsdk.PatchSet(acpsdk.ToolKindEdit)},
				}
				if len(tc.paths) > 0 {
					locations := make([]acpsdk.ToolCallLocation, len(tc.paths))
					for i, path := range tc.paths {
						locations[i] = acpsdk.ToolCallLocation{Path: path}
					}
					request.ToolCall.Locations = acpsdk.PatchSet(locations)
				}
				decision, pending := policy.permissionDecision(request)
				if decision != tc.want || pending != tc.pending {
					t.Fatalf("decision=%s pending=%v", decision, pending)
				}
			})
		}
	})
	for _, tc := range []struct {
		name     string
		mode     compozyconfig.PermissionMode
		rules    []compozyconfig.PermissionRule
		location string
		want     permissionDecision
		pending  bool
	}{
		{"Should allow an edit under docs once", compozyconfig.PermissionModeApproveReads,
			[]compozyconfig.PermissionRule{{Kind: "edit", Path: "docs/**", Decision: "allow"}},
			"docs/guide.md", decisionAllowOnce, false},
		{"Should let deny beat allow", compozyconfig.PermissionModeApproveAll,
			[]compozyconfig.PermissionRule{{Kind: "edit", Decision: "allow"}, {Path: "docs/**", Decision: "deny"}},
			"docs/guide.md", decisionRejectOnce, false},
		{"Should ignore path rules without locations", compozyconfig.PermissionModeApproveReads,
			[]compozyconfig.PermissionRule{{Path: "**", Decision: "allow"}},
			"", decisionPending, true},
		{"Should preserve deny-all before allow rules", compozyconfig.PermissionModeDenyAll,
			[]compozyconfig.PermissionRule{{Kind: "edit", Decision: "allow"}},
			"docs/guide.md", decisionRejectOnce, false},
		{"Should preserve allowed-root checks before allow rules", compozyconfig.PermissionModeApproveAll,
			[]compozyconfig.PermissionRule{{Kind: "edit", Decision: "allow"}},
			"../outside.txt", decisionRejectOnce, false},
		{"Should deny a path rule regardless of letter case", compozyconfig.PermissionModeApproveAll,
			[]compozyconfig.PermissionRule{{Kind: "edit", Path: "secrets/**", Decision: "deny"}},
			"SECRETS/key", decisionRejectOnce, false},
		{"Should not widen an allow path rule by letter case", compozyconfig.PermissionModeApproveReads,
			[]compozyconfig.PermissionRule{{Kind: "edit", Path: "docs/**", Decision: "allow"}},
			"DOCS/guide.md", decisionPending, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			policy, err := newPermissionPolicy(tc.mode, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := compozyconfig.ValidatePermissionRules(tc.rules); err != nil {
				t.Fatal(err)
			}
			policy.rules = tc.rules
			request := acpsdk.RequestPermissionRequest{
				ToolCall: acpsdk.ToolCallUpdate{Kind: acpsdk.PatchSet(acpsdk.ToolKindEdit)},
			}
			if tc.location != "" {
				request.ToolCall.Locations = acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: tc.location}})
			}
			decision, pending := policy.permissionDecision(request)
			if decision != tc.want || pending != tc.pending {
				t.Fatalf("decision=%s pending=%v, want %s %v", decision, pending, tc.want, tc.pending)
			}
		})
	}
	// Invariant (rule 49, SEC-3): rules cover what a provider asks; daemon-originated Compozy tool
	// approvals are decided by the level alone, identified by call path rather than forgeable metadata.
	t.Run("Should not let a kind-only allow rule approve a Compozy tool", func(t *testing.T) {
		t.Parallel()
		policy, err := newPermissionPolicy(compozyconfig.PermissionModeApproveEdits, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		policy.rules = []compozyconfig.PermissionRule{{Kind: "execute", Decision: "allow"}}
		request := acpsdk.RequestPermissionRequest{
			Meta:     mustSDKMeta(t, map[string]any{PermissionToolIDMetaKey: "compozy__agent_create"}),
			ToolCall: acpsdk.ToolCallUpdate{Kind: acpsdk.PatchSet(acpsdk.ToolKindExecute)},
		}
		if decision, pending, source := policy.permissionDecisionSource(request); decision != decisionAllowOnce ||
			pending || source != permissionSourceRule {
			t.Fatalf("provider request: decision=%s pending=%v source=%s", decision, pending, source)
		}
		decision, pending, source := policy.daemonPermissionDecisionSource(request)
		if decision != decisionPending || !pending || source != permissionSourcePolicy {
			t.Fatalf("daemon request: decision=%s pending=%v source=%s", decision, pending, source)
		}
	})
	t.Run(
		"Should route daemon-originated requests around rules and provider requests through them",
		func(t *testing.T) {
			t.Parallel()
			proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
			proc.permissions.rules = []compozyconfig.PermissionRule{{Kind: "delete", Decision: "deny"}}
			request := acpsdk.RequestPermissionRequest{
				SessionId: "sess-direct",
				ToolCall: acpsdk.ToolCallUpdate{
					ToolCallId: "tool-delete",
					Kind:       acpsdk.PatchSet(acpsdk.ToolKindDelete),
				},
				Options: []acpsdk.PermissionOption{
					{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
					{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
				},
			}
			provider, err := proc.handleRequestPermission(t.Context(), request)
			if err != nil || provider.Outcome.Selected == nil || provider.Outcome.Selected.OptionId != "reject" {
				t.Fatalf("provider outcome=%+v err=%v, want the deny rule", provider.Outcome, err)
			}
			request.Meta = mustSDKMeta(t, map[string]any{PermissionToolIDMetaKey: "compozy__session_stop"})
			request.ToolCall.ToolCallId = "tool-approval-delete"
			daemon, err := proc.RequestPermission(t.Context(), request)
			if err != nil || daemon.Outcome.Selected == nil || daemon.Outcome.Selected.OptionId != "allow" {
				t.Fatalf("daemon outcome=%+v err=%v, want the level decision", daemon.Outcome, err)
			}
		},
	)
}

func TestCheckInHostedPermission(t *testing.T) {
	t.Run("Should retain an announced identity only while the input remains unchanged", func(t *testing.T) {
		t.Parallel()
		proc := &AgentProcess{hostedIdentity: hostedToolIdentity{launched: true, codex: true}}
		request := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{ToolCallId: "announced"}}
		for _, tc := range []struct {
			input acpsdk.Patch[json.RawMessage]
			want  bool
		}{
			{acpsdk.PatchSet(json.RawMessage(`{"server":"compozy-hosted-tools","tool":"compozy__notify"}`)), true},
			{acpsdk.Patch[json.RawMessage]{}, true},
			{acpsdk.PatchNull[json.RawMessage](), true},
			{acpsdk.PatchSet(json.RawMessage(`{"server":"other","tool":"compozy__notify"}`)), false},
			{acpsdk.Patch[json.RawMessage]{}, false},
		} {
			proc.observeHostedToolCall(acpsdk.SessionUpdate{ToolCallUpdate: &acpsdk.SessionToolCallUpdate{
				ToolCallId: request.ToolCall.ToolCallId, RawInput: tc.input,
			}})
			if call, ok := proc.hostedToolCall(request); ok != tc.want || (ok && call.toolID != "compozy__notify") {
				t.Fatalf("announcement = %+v, found %t, want %t", call, ok, tc.want)
			}
		}
	})
	t.Run("Should allow structured hosted calls and reject title spoofing [UT-020]", func(t *testing.T) {
		t.Parallel()
		for _, hosted := range []bool{false, true} {
			p := newDirectProcess(t, compozyconfig.PermissionModeApproveReads)
			p.executionPolicy = ExecutionPolicyTriage
			p.hostedIdentity = hostedToolIdentity{launched: true, codex: true}
			raw := map[string]any{"server": "other", "tool": "compozy__notify", "arguments": map[string]any{}}
			if hosted {
				raw["server"] = "compozy-hosted-tools"
			}
			request := acpsdk.RequestPermissionRequest{
				ToolCall: acpsdk.ToolCallUpdate{
					ToolCallId: "check-in-call",
					Title:      acpsdk.PatchSet("mcp.compozy-hosted-tools.compozy__notify"),
					Kind:       acpsdk.PatchSet(acpsdk.ToolKindExecute),
					RawInput:   acpsdk.PatchSet(mustSDKJSON(t, raw)),
				},
				Options: []acpsdk.PermissionOption{
					{OptionId: "allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
					{OptionId: "reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
				},
			}
			response, err := p.triagePermission(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			want := "reject"
			if hosted {
				want = "allow"
			}
			if response.Outcome.Selected == nil || string(response.Outcome.Selected.OptionId) != want {
				t.Fatalf("hosted=%v outcome=%+v", hosted, response.Outcome)
			}
		}
	})
}

func TestProviderActionGate(t *testing.T) {
	t.Parallel()
	for _, mode := range []compozyconfig.PermissionMode{
		compozyconfig.PermissionModeApproveEdits, compozyconfig.PermissionModeAuto, compozyconfig.PermissionModeApproveAll,
	} {
		t.Run("Should preserve the folder limit for an execution cwd at "+string(mode), func(t *testing.T) {
			t.Parallel()
			proc := newDirectProcess(t, mode)
			request := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
				Kind:     acpsdk.PatchSet(acpsdk.ToolKindExecute),
				RawInput: acpsdk.PatchSet(mustSDKJSON(t, map[string]string{"command": "pwd", "cwd": t.TempDir()})),
			}}
			proc.actionGate = func(_ context.Context, action ProviderAction) (ProviderActionResult, error) {
				if !action.Denied || action.Inspection {
					t.Fatalf("outside cwd gave denied=%t inspection=%t", action.Denied, action.Inspection)
				}
				return ProviderActionResult{Decision: decisionRejectOnce}, nil
			}
			decision, _, source := proc.permissions.decide(t.Context(), request, true)
			result, err := proc.providerAction(t.Context(), request, "turn", decision, source)
			if err != nil || result.Decision != decisionRejectOnce {
				t.Fatalf("outside cwd returned %+v, %v", result, err)
			}
		})
	}
	t.Run("Should deny provider working directories outside the allowed roots", func(t *testing.T) {
		t.Parallel()
		proc := newDirectProcess(t, compozyconfig.PermissionModeAuto)
		for _, key := range []string{"cwd", "Cwd", "workdir"} {
			var denied bool
			proc.actionGate = func(_ context.Context, a ProviderAction) (ProviderActionResult, error) {
				denied = a.Denied
				return ProviderActionResult{Decision: PermissionDecisionRejectOnce}, nil
			}
			req := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
				Kind:     acpsdk.PatchSet(acpsdk.ToolKindExecute),
				RawInput: acpsdk.PatchSet(mustSDKJSON(t, map[string]string{key: t.TempDir()})),
			}}
			if _, err := proc.providerAction(
				t.Context(),
				req,
				"turn",
				decisionPending,
				permissionSourcePolicy,
			); err != nil ||
				!denied {
				t.Fatalf("key=%s denied=%v err=%v", key, denied, err)
			}
		}
	})
	t.Run("Should use the caller's rules and roots for a held provider action", func(t *testing.T) {
		t.Parallel()
		proc := newDirectProcess(t, compozyconfig.PermissionModeAuto)
		proc.permissions.rules = []compozyconfig.PermissionRule{
			{Kind: "execute", Decision: "deny"},
			{Kind: "edit", Path: "private/**", Decision: "deny"},
		}
		action := ProviderAction{Kind: "edit", Level: compozyconfig.PermissionModeAuto, ContainedEdit: true}
		for _, tc := range []struct {
			path              string
			denied, contained bool
		}{
			{filepath.Join(proc.Cwd, "file.go"), false, true},
			{filepath.Join(proc.Cwd, "private", "file.go"), true, false},
			{filepath.Join(t.TempDir(), "file.go"), true, false},
		} {
			got, err := proc.CheckHeldProviderAction(t.Context(), action, []string{tc.path})
			if err != nil || got.Denied != tc.denied || got.ContainedEdit != tc.contained || len(got.Roots) != 1 {
				t.Fatalf("path=%q decision=%+v err=%v", tc.path, got, err)
			}
		}
		action.Kind = "execute"
		action.Level = compozyconfig.PermissionModeApproveAll
		if got, err := proc.CheckHeldProviderAction(t.Context(), action, nil); err != nil || !got.Denied {
			t.Fatalf("explicit denial=%+v err=%v", got, err)
		}
	})
	t.Run("Should apply the bound decision before a read can return", func(t *testing.T) {
		t.Parallel()
		proc := newDirectProcess(t, compozyconfig.PermissionModeAuto)
		proc.compozySessionID = "bound-session"
		active, err := proc.beginPrompt(t.Context(), "bound-turn", 8)
		if err != nil {
			t.Fatal(err)
		}
		defer proc.endPrompt(active)
		proc.actionGate = func(_ context.Context, action ProviderAction) (ProviderActionResult, error) {
			if action.SessionID != "bound-session" || action.Kind != "read" || action.Escalated {
				t.Fatalf("unexpected action: %+v", action)
			}
			return ProviderActionResult{
				Decision: PermissionDecisionRejectOnce,
				Reason:   "remembered_reject",
				Source:   "policy",
			}, nil
		}
		if proc.permissionModeDegraded(Caps{}) {
			t.Fatal("the daemon reviewer must keep Auto-review available")
		}
		response, err := proc.handleRequestPermission(t.Context(), acpsdk.RequestPermissionRequest{
			SessionId: "sess-direct",
			Options: []acpsdk.PermissionOption{
				{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
				{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
			},
			ToolCall: acpsdk.ToolCallUpdate{ToolCallId: "read", Kind: acpsdk.PatchSet(acpsdk.ToolKindRead)},
		})
		if err != nil || response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "reject" {
			t.Fatalf("read returned %+v, %v", response, err)
		}
	})
}

func TestProviderPermissionTransfer(t *testing.T) {
	t.Parallel()
	request := func(rejection acpsdk.PermissionOptionKind) acpsdk.RequestPermissionRequest {
		return acpsdk.RequestPermissionRequest{
			SessionId: "sess-direct",
			ToolCall: acpsdk.ToolCallUpdate{
				ToolCallId: "call",
				Kind:       acpsdk.PatchSet(acpsdk.ToolKindRead),
				RawInput:   acpsdk.PatchSet(mustSDKJSON(t, map[string]string{"path": "file"})),
			},
			Options: []acpsdk.PermissionOption{
				{Kind: acpsdk.PermissionOptionKindAllowOnce, OptionId: "allow", Name: "Allow once"},
				{Kind: rejection, OptionId: "reject", Name: "Reject"},
			},
		}
	}
	for _, rejection := range []acpsdk.PermissionOptionKind{acpsdk.PermissionOptionKindRejectOnce, acpsdk.PermissionOptionKindRejectAlways} {
		t.Run("Should defer with a one-time refusal or cancellation for "+string(rejection), func(t *testing.T) {
			t.Parallel()
			proc := newDirectProcess(t, compozyconfig.PermissionModeApproveReads)
			proc.compozySessionID = "session"
			proc.permissionDenials = &PermissionDenials{}
			beginACPTestRun(t, proc, "turn")
			req := request(rejection)
			persisted, notified := false, false
			proc.actionGate = func(_ context.Context, a ProviderAction) (ProviderActionResult, error) {
				if !a.HasAllowOnce || a.CallID != "call" {
					t.Fatalf("action = %+v", a)
				}
				return ProviderActionResult{Decision: decisionPending, Hold: &ProviderHold{
					Begin: func(context.Context) (func(), error) {
						persisted = true
						return func() { notified = true }, nil
					}}, Answered: func(context.Context, bool) error { t.Error("recorded a person answer"); return nil }}, nil
			}
			response, err := proc.handleRequestPermission(t.Context(), req)
			if err != nil || !persisted || !notified || proc.permissionDenials.Contains(permissionRequestDigest(req)) {
				t.Fatalf("transfer = %+v, %v", response, err)
			}
			var reason string
			if response.Meta == nil || response.Meta.Get("compozy_reason", &reason) != nil || reason != "deferred" {
				t.Fatalf("reason = %q", reason)
			}
			if rejection == acpsdk.PermissionOptionKindRejectOnce {
				if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "reject" {
					t.Fatal("missing one-time refusal")
				}
			} else if response.Outcome.Selected != nil || response.Outcome.Cancelled == nil { //nolint:misspell // ACP SDK field uses British spelling.
				t.Fatalf("permanent option = %+v", response.Outcome)
			}
		})
	}
	t.Run("Should let only the answer or the transfer win under the same lock", func(t *testing.T) {
		t.Parallel()
		req := request(acpsdk.PermissionOptionKindRejectOnce)
		for _, answerFirst := range []bool{true, false} {
			p := &AgentProcess{permissionTimeout: time.Minute, done: make(chan struct{})}
			id, pending, err := p.registerPendingPermission("turn", req)
			if err != nil {
				t.Fatal(err)
			}
			approve := func() error {
				return p.ResolvePermission(ApproveRequest{RequestID: id, Decision: string(decisionAllowOnce)})
			}
			entered, release := make(chan struct{}), make(chan struct{})
			hold := &ProviderHold{
				Begin: func(context.Context) (func(), error) { close(entered); <-release; return nil, nil },
			}
			if answerFirst {
				if err := approve(); err != nil {
					t.Fatal(err)
				}
				if _, ok := p.transferPermission(t.Context(), pending, hold); ok {
					t.Fatal("held an answered request")
				}
				if got := <-pending.response; got != decisionAllowOnce {
					t.Fatal(got)
				}
				continue
			}
			changed := make(chan bool, 1)
			go func() { _, ok := p.transferPermission(t.Context(), pending, hold); changed <- ok }()
			<-entered
			competing := make(chan error, 1)
			go func() { competing <- approve() }()
			close(release)
			if !<-changed || <-competing == nil {
				t.Fatal("a second decision won")
			}
			repeated, _, err := p.registerPendingPermission("turn", req)
			if err != nil || repeated != id {
				t.Fatalf("repeated ID = %q, %v", repeated, err)
			}
			p.clearPendingPermission(pending)
			if err := approve(); err != nil {
				t.Fatalf("the old transfer removed the new request: %v", err)
			}
		}
	})
	t.Run(
		"Should wait fifteen seconds for a viewer and keep a live wait when allow-once is absent",
		func(t *testing.T) {
			t.Parallel()
			req := request(acpsdk.PermissionOptionKindRejectOnce)
			synctest.Test(t, func(t *testing.T) {
				p := &AgentProcess{permissionTimeout: time.Minute, done: make(chan struct{})}
				hold := &ProviderHold{
					Delay: 15 * time.Second,
					Begin: func(context.Context) (func(), error) { return nil, nil },
				}
				_, live, err := p.registerPendingPermission("turn", req)
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				decision, actor := p.awaitProviderHold(t.Context(), live, permissionActorProvider, hold, func() {})
				if time.Since(start) != 15*time.Second || decision != decisionRejectOnce ||
					actor != permissionActorDeferred {
					t.Fatalf("decision = %q, actor = %q", decision, actor)
				}
				req.Options[0].Kind = acpsdk.PermissionOptionKindAllowAlways
				id, live, err := p.registerPendingPermission("turn", req)
				if err != nil {
					t.Fatal(err)
				}
				go func() {
					<-time.After(16 * time.Second)
					if err := p.ResolvePermission(
						ApproveRequest{RequestID: id, Decision: string(decisionAllowAlways)},
					); err != nil {
						t.Error(err)
					}
				}()
				decision, actor = p.awaitProviderHold(t.Context(), live, permissionActorProvider, hold, func() {})
				if actor != "operator" || decision != decisionAllowAlways {
					t.Fatalf("provider options changed: %q %q", decision, actor)
				}
			})
		},
	)
}

// UT-016. Only the ACP file callback can read an approved first task path.
func TestFirstTaskPermissions(t *testing.T) {
	t.Parallel()
	t.Run("Should enforce the confirmed file set and refuse native tools", func(t *testing.T) {
		t.Parallel()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"tracked.md", "other.md"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
				t.Fatal(err)
			}
		}
		opts := StartOpts{Command: "npx -y @agentclientprotocol/claude-agent-acp@latest",
			ProviderName: "claude", PreferredModel: "model", CheckInTools: true}
		scope := &FirstTaskScope{Root: root, Paths: []string{"tracked.md"}}
		if err := opts.RestrictFirstTask(scope); err != nil {
			t.Fatal(err)
		}
		opts, err = constrainTriageStart(opts)
		if err != nil || opts.CheckInTools || len(opts.MCPServers) != 0 || !opts.InputOnly {
			t.Fatalf("unsafe launch: %v", err)
		}
		if _, err := scope.Capture(); err != nil {
			t.Fatal(err)
		}
		p := newDirectProcess(t, opts.Permissions)
		p.executionPolicy = opts.ExecutionPolicyValue()
		p.firstTask = opts.PermissionPolicy.FirstTask
		active := beginObservedPrompt(t, p)
		defer drainObservedPrompt(p, active)
		read := func(path string) (string, error) {
			result, err := p.handleReadTextFile(t.Context(), acpsdk.ReadTextFileRequest{Path: path})
			return result.Content, err
		}
		if got, err := read("tracked.md"); err != nil || got != "tracked.md" {
			t.Fatalf("tracked read=%q, %v", got, err)
		}
		for _, path := range []string{"other.md", "../other.md", filepath.Join(t.TempDir(), "tracked.md")} {
			if _, err := read(path); !errors.Is(err, ErrPermissionDenied) {
				t.Fatalf("read %q: %v", path, err)
			}
		}
		command := acpsdk.CreateTerminalRequest{Command: "echo"}
		if _, err := p.handleCreateTerminal(t.Context(), command); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("terminal: %v", err)
		}
		write := acpsdk.WriteTextFileRequest{Path: "tracked.md", Content: "bad"}
		if _, err := p.handleWriteTextFile(t.Context(), write); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("write: %v", err)
		}
		for _, req := range []ToolExecutionRequest{{ToolID: "Bash", Execute: true}, {ToolID: "WebFetch", ReadOnly: true}} {
			if _, err := p.interceptProviderNativeTool(t.Context(), req); !errors.Is(err, ErrPermissionDenied) {
				t.Fatalf("%s: %v", req.ToolID, err)
			}
		}
		p.firstTask = &FirstTaskScope{Paths: []string{}}
		for _, path := range []string{"tracked.md", filepath.Join(root, "tracked.md"), "../tracked.md"} {
			if _, err := read(path); !errors.Is(err, ErrPermissionDenied) {
				t.Fatalf("pasted input read %q: %v", path, err)
			}
		}
		p.firstTask = scope
		if err := os.Remove(filepath.Join(root, "tracked.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other.md", filepath.Join(root, "tracked.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := read("tracked.md"); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("changed link: %v", err)
		}
	})
	t.Run("Should reject an adapter that can bypass the file callback", func(t *testing.T) {
		t.Parallel()
		const pkg = "@agentclientprotocol/claude-agent-acp"
		for _, command := range []string{
			"codex-acp", "wrapper " + pkg, "codex-acp " + pkg, "node wrapper.js " + pkg,
			"npx -y @agentclientprotocol/codex-acp " + pkg, "bunx other " + pkg,
			"node /npm/@agentclientprotocol/codex-acp/dist/index.js " + pkg,
			"claude-agent-acp @agentclientprotocol/codex-acp",
		} {
			opts := StartOpts{ProviderName: "claude", PreferredModel: "model", Command: command}
			if err := opts.RestrictFirstTask(&FirstTaskScope{}); !errors.Is(err, ErrTriageUnsupported) {
				t.Fatalf("unsafe adapter %q: %v", command, err)
			}
		}
	})
	t.Run("Should accept each direct Claude entry point", func(t *testing.T) {
		t.Parallel()
		for _, command := range []string{
			"/bin/claude-agent-acp", "bunx @agentclientprotocol/claude-agent-acp@latest",
			"npx --yes @agentclientprotocol/claude-agent-acp", "node /npm/@agentclientprotocol/claude-agent-acp/dist/index.js",
		} {
			opts := StartOpts{PreferredModel: "model", Command: command}
			if err := opts.RestrictFirstTask(&FirstTaskScope{}); err != nil {
				t.Fatalf("direct adapter %q: %v", command, err)
			}
		}
	})
}
