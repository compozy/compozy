package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var errVerdictPromptFailed = errors.New("prompt failed")

type verdictTestManager struct {
	recordingHostAPISessionManager
	mu                sync.Mutex
	creates           []session.CreateOpts
	prompts           []session.PromptOpts
	stopped, archived int
	events            chan acp.AgentEvent
	promptErr         error
	stopErr           error
	archiveErr        error
	entered           chan struct{}
}

func (m *verdictTestManager) Create(_ context.Context, opts *session.CreateOpts) (*session.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.creates = append(m.creates, *opts)
	return &session.Session{ID: "verdict", WorkspaceID: opts.Workspace}, nil
}

func (m *verdictTestManager) PromptWithOpts(
	_ context.Context,
	_ string,
	opts session.PromptOpts,
) (<-chan acp.AgentEvent, error) {
	m.mu.Lock()
	m.prompts = append(m.prompts, opts)
	m.mu.Unlock()
	if m.entered != nil {
		m.entered <- struct{}{}
	}
	return m.events, m.promptErr
}
func (m *verdictTestManager) CancelPrompt(context.Context, string) (session.PromptCancelResult, error) {
	return session.PromptCancelResult{}, nil
}
func (m *verdictTestManager) StopWithCause(context.Context, string, session.StopCause, string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped++
	return m.stopErr
}
func (m *verdictTestManager) Archive(context.Context, string, string) (*session.Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.archived++
	return &session.Info{}, m.archiveErr
}
func verdictEvents(events ...acp.AgentEvent) chan acp.AgentEvent {
	ch := make(chan acp.AgentEvent, len(events))
	for _, event := range events {
		ch <- event
	}
	close(ch)
	return ch
}

func TestHostAPISessionsVerdict(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant("judge", []string{"sessions/verdict"}, nil)
	env.grant("denied", nil, nil)
	m := &verdictTestManager{}
	env.handler.sessions = m
	params := map[string]any{"agent": "coder", "prompt": "review", "contract": "contract"}
	t.Run("consent", func(t *testing.T) {
		_, err := env.call(t, "denied", "sessions/verdict", params)
		assertRPCErrorCode(t, err, CapabilityDeniedCode)
		if len(m.creates) != 0 {
			t.Fatal("denied call created a session")
		}
	})
	t.Run("runtime policy", func(t *testing.T) {
		env.handler.verdictPolicy = func(
			_ context.Context,
			opts *session.CreateOpts,
			_ string,
		) error {
			opts.Provider = "policy-provider"
			opts.Model = "policy-model"
			opts.RuntimeMode = session.RuntimeModeVerdictOnly
			return nil
		}
		t.Cleanup(func() { env.handler.verdictPolicy = nil })
		m.events = verdictEvents()
		if _, err := env.call(t, "judge", "sessions/verdict", params); err != nil {
			t.Fatal(err)
		}
		created := m.creates[len(m.creates)-1]
		if created.Provider != "policy-provider" || created.Model != "policy-model" ||
			created.RuntimeMode != session.RuntimeModeVerdictOnly ||
			created.Permissions != config.PermissionModeDenyAll {
			t.Fatalf("policy creation: %+v", created)
		}
		env.handler.verdictPolicy = func(
			context.Context, *session.CreateOpts, string,
		) error {
			return errors.New("runtime not allowed")
		}
		before := len(m.creates)
		_, err := env.call(t, "judge", "sessions/verdict", params)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		if len(m.creates) != before {
			t.Fatal("policy denial created a session")
		}
	})
	t.Run("validation", func(t *testing.T) {
		before := len(m.creates)
		for _, p := range []map[string]any{
			{"prompt": "x"}, {"agent": "x"},
			{"agent": "x", "prompt": strings.Repeat("x", 1<<20+1)},
			{"agent": "x", "prompt": "x", "timeout_ms": -1},
			{"agent": "x", "prompt": "x", "timeout_ms": 1800001},
			{"agent": "x", "prompt": "x", "max_tokens": -1},
		} {
			_, err := env.call(t, "judge", "sessions/verdict", p)
			assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		}
		if len(m.creates) != before {
			t.Fatal("invalid call created a session")
		}
	})
	t.Run("provenance", func(t *testing.T) {
		env.handler.toolInvocations = hostAPIToolInvocations{
			invocations: map[string]hostAPIToolInvocation{
				"foreign": {instance: GlobalInstanceKey("other"), sessionID: "parent"},
				"valid":   {instance: GlobalInstanceKey("judge"), sessionID: "parent"},
			},
		}
		before := len(m.creates)
		for _, id := range []string{"unknown", "foreign"} {
			_, err := env.call(
				t,
				"judge",
				"sessions/verdict",
				map[string]any{"agent": "coder", "prompt": "x", "invocation_id": id},
			)
			assertRPCErrorCode(t, err, HostAPINotFoundCode)
		}
		if len(m.creates) != before {
			t.Fatal("invalid provenance created a session")
		}
		m.events = verdictEvents()
		_, err := env.call(
			t,
			"judge",
			"sessions/verdict",
			map[string]any{"agent": "coder", "prompt": "x", "invocation_id": "valid"},
		)
		if err != nil {
			t.Fatal(err)
		}
		created := m.creates[len(m.creates)-1]
		if created.ProvenanceParentSessionID != "parent" {
			t.Fatalf("creation: %+v", created)
		}
		if created.ProvenanceInvocationID != "valid" {
			t.Fatalf("invocation provenance: %+v", created)
		}
	})
	t.Run("result and creation", func(t *testing.T) {
		beforePrompt, beforeStop, beforeArchive := len(m.prompts), m.stopped, m.archived
		m.events = verdictEvents(
			acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "a"},
			acp.AgentEvent{
				Type:  acp.EventTypeAgentMessage,
				Text:  "b",
				Usage: &acp.TokenUsage{TotalTokens: new(int64(4))},
			},
		)
		result, err := env.call(t, "judge", "sessions/verdict", params)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(encoded, &fields); err != nil {
			t.Fatal(err)
		}
		if _, ok := fields["duration_ms"]; !ok {
			t.Fatal("duration_ms missing")
		}
		if len(m.prompts) != beforePrompt+1 || m.stopped != beforeStop+1 || m.archived != beforeArchive+1 {
			t.Fatal("expected one prompt and successful teardown")
		}
		var got extensioncontract.SessionsVerdictResult
		decodeResult(t, result, &got)
		if got.Text != "ab" || got.Tokens == nil || *got.Tokens != 4 || !got.TokensReported ||
			got.Status != "completed" ||
			got.StopReason != "completed" ||
			got.DurationMS < 0 {
			t.Fatalf("result: %+v", got)
		}
		c := m.creates[len(m.creates)-1]
		p := m.prompts[len(m.prompts)-1]
		if c.Type != session.SessionTypeSystem || c.RuntimeMode != session.RuntimeModeVerdictOnly ||
			c.Permissions != config.PermissionModeDenyAll ||
			c.Origin.Kind != workspaceaccess.ActorExtension ||
			c.Origin.ID != "judge" ||
			c.PromptOverlay != "contract" ||
			c.ContractOverlay != "contract" ||
			p.Message != "review" ||
			p.TurnSource != session.TurnSourceUser {
			t.Fatalf("create: %+v prompt: %+v", c, p)
		}
	})
	t.Run("no usage and budget", func(t *testing.T) {
		m.events = verdictEvents()
		result, err := env.call(t, "judge", "sessions/verdict", params)
		if err != nil {
			t.Fatal(err)
		}
		var got extensioncontract.SessionsVerdictResult
		decodeResult(t, result, &got)
		if got.Tokens != nil || got.TokensReported {
			t.Fatalf("result: %+v", got)
		}
		m.events = verdictEvents(acp.AgentEvent{Usage: &acp.TokenUsage{TotalTokens: new(int64(5))}})
		result, err = env.call(
			t,
			"judge",
			"sessions/verdict",
			map[string]any{"agent": "coder", "prompt": "x", "max_tokens": 4},
		)
		if err != nil {
			t.Fatal(err)
		}
		decodeResult(t, result, &got)
		if got.Status != "budget_exceeded" || got.StopReason != "budget" {
			t.Fatalf("result: %+v", got)
		}
	})
	t.Run("teardown", func(t *testing.T) {
		for _, mode := range []string{"error", "cancel", "timeout"} {
			beforeStop, beforeArchive := m.stopped, m.archived
			m.events = make(chan acp.AgentEvent)
			m.entered = make(chan struct{}, 1)
			m.promptErr = nil
			m.stopErr, m.archiveErr = nil, nil
			ctx, cancel := context.WithCancel(t.Context())
			p := map[string]any{"agent": "coder", "prompt": "x"}
			if mode == "timeout" {
				p["timeout_ms"] = 1
			}
			if mode == "error" {
				m.promptErr = errVerdictPromptFailed
			}
			if mode == "cancel" {
				go func() {
					select {
					case <-m.entered:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			_, err := env.callWithContext(ctx, t, "judge", "sessions/verdict", p)
			cancel()
			switch mode {
			case "error":
				if !errors.Is(err, errVerdictPromptFailed) {
					t.Fatalf("%s: error = %v", mode, err)
				}
			case "cancel":
				assertRPCErrorCode(t, err, HostAPICanceledCode)
			case "timeout":
				assertRPCErrorCode(t, err, HostAPIDeadlineExceededCode)
			}
			if m.stopped != beforeStop+1 || m.archived != beforeArchive+1 {
				t.Fatalf("%s: cleanup %d %d", mode, m.stopped, m.archived)
			}
		}
	})
	t.Run("degraded teardown preserves text", func(t *testing.T) {
		m.entered = nil
		m.events = verdictEvents(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "answer"})
		m.stopErr = errors.New("stop failed")
		m.archiveErr = errors.New("archive failed")
		result, err := env.call(t, "judge", "sessions/verdict", params)
		if err != nil {
			t.Fatal(err)
		}
		var got extensioncontract.SessionsVerdictResult
		decodeResult(t, result, &got)
		if got.Text != "answer" || got.Status != "completed_degraded" ||
			!strings.Contains(got.StopError, "stop failed") ||
			!strings.Contains(got.ArchiveError, "archive failed") {
			t.Fatalf("result: %+v", got)
		}
		m.stopErr, m.archiveErr = nil, nil
	})
	t.Run("concurrency", func(t *testing.T) {
		m.promptErr = nil
		m.events = make(chan acp.AgentEvent)
		m.entered = make(chan struct{}, 2)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 2)
		for range 2 {
			go func() { _, err := env.callWithContext(ctx, t, "judge", "sessions/verdict", params); done <- err }()
		}
		defer func() { cancel(); <-done; <-done }()
		for range 2 {
			select {
			case <-m.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("calls did not enter")
			}
		}
		third := make(chan error, 1)
		go func() { _, err := env.callWithContext(ctx, t, "judge", "sessions/verdict", params); third <- err }()
		thirdReceived := false
		defer func() {
			if !thirdReceived {
				cancel()
				<-third
			}
		}()
		select {
		case err := <-third:
			thirdReceived = true
			assertRPCErrorCode(t, err, HostAPIRateLimitedCode)
			if data := decodeRPCData(t, err); data["reason"] != "resource_exhausted" {
				t.Fatalf("backpressure data: %v", data)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatal("third call queued")
		}
	})
}

// recordingVerdictMCP detects attempts to launch hosted MCP for a verdict session.
type recordingVerdictMCP struct {
	calls int
	armed bool
}

func (m *recordingVerdictMCP) Launch(context.Context, session.HostedMCPLaunchRequest) (config.MCPServer, error) {
	if m.armed {
		m.calls++
		return config.MCPServer{}, errors.New("unexpected hosted MCP launch")
	}
	return config.MCPServer{}, nil
}
func (*recordingVerdictMCP) ArmLaunch(context.Context, string) error              { return nil }
func (*recordingVerdictMCP) WaitForBind(context.Context, string) error            { return nil }
func (*recordingVerdictMCP) BindRun(context.Context, string, string, int64) error { return nil }
func (*recordingVerdictMCP) ReleaseRun(string, string, int64)                     {}
func (*recordingVerdictMCP) CancelLaunch(string)                                  {}
func (*recordingVerdictMCP) ReleaseSession(string)                                {}

func TestHostAPIVerdictRealSessionManager(t *testing.T) {
	mcp := &recordingVerdictMCP{}
	env := newHostAPITestEnv(t, func(cfg *hostAPITestEnvConfig) { cfg.hostedMCP = mcp })
	env.grant("judge", []string{"sessions/verdict", "sessions/usage"}, nil)
	author := env.createSession(t)
	mcp.armed = true
	env.driver.usage = &acp.TokenUsage{TotalTokens: new(int64(7))}
	env.handler.observer = usageTestObserver{hostAPIObserver: env.observer, stats: []store.TokenStats{
		{InputTokens: new(int64(10)), TotalTokens: new(int64(10)), TurnCount: 1},
		{InputTokens: new(int64(3)), TotalTokens: new(int64(3)), TurnCount: 1},
	}}
	result, err := env.callFromWorkspace(
		t,
		"judge",
		"sessions/verdict",
		map[string]any{"agent": "coder", "prompt": "review"},
	)
	if err != nil {
		t.Fatal(err)
	}
	var verdict extensioncontract.SessionsVerdictResult
	decodeResult(t, result, &verdict)
	if verdict.Text != "ack: review" || !verdict.TokensReported || verdict.Tokens == nil || *verdict.Tokens != 7 {
		t.Fatalf("verdict: %+v", verdict)
	}
	info, err := env.sessions.Status(t.Context(), verdict.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if info.State != session.StateStopped || info.ArchivedAt == nil {
		t.Fatalf("session: %+v", info)
	}
	if mcp.calls != 0 {
		t.Fatalf("hosted MCP launches = %d, want 0", mcp.calls)
	}
	result, err = env.call(
		t,
		"judge",
		"sessions/usage",
		map[string]string{"workspace_id": env.workspaceID, "session_id": author.ID},
	)
	if err != nil {
		t.Fatal(err)
	}
	var usage extensioncontract.SessionUsage
	decodeResult(t, result, &usage)
	if usage.TotalTokens == nil || *usage.TotalTokens != 13 || usage.TurnCount != 2 {
		t.Fatalf("usage: %+v", usage)
	}
}
