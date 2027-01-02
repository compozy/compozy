//go:build integration

package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/gin-gonic/gin"
)

type daemonQuotaClock struct {
	mu  sync.Mutex
	now time.Time
}

func newDaemonQuotaClock(start time.Time) *daemonQuotaClock {
	return &daemonQuotaClock{now: start.UTC()}
}

func (c *daemonQuotaClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *daemonQuotaClock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

const (
	quotaTestClaudeModel      = "claude-sonnet-5"
	claudeModelsJSON          = `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"}]}`
	openClaudeCredentialsJSON = `{"files":[{"provider":"claude","name":"claude-acct","auth_index":"fixture-index","id_token":{"chatgpt_account_id":"fixture-private"}}]}`
)

func waitingClaudeCredentialsJSON(retryAt time.Time) string {
	return fmt.Sprintf(
		`{"files":[{"provider":"claude","name":"claude-acct","auth_index":"fixture-index","quota_blocked":true,"cooldowns":[{"scope":"credential","reason":"quota","retry_at":%q}]}]}`,
		retryAt.UTC().Format(time.RFC3339),
	)
}

func registerQuotaMockAgent(
	t *testing.T,
	home compozyconfig.HomePaths,
	agent acpmock.AgentFixture,
) acpmock.Registration {
	t.Helper()
	if agent.Provider == "claude" {
		if agent.Model == "" {
			agent.Model = quotaTestClaudeModel
		}
		if len(agent.ConfigOptions) == 0 {
			agent.ConfigOptions = []acpmock.SessionConfigOptionFixture{
				{
					ID:       "model",
					Name:     "Model",
					Category: "model",
					Current:  quotaTestClaudeModel,
					Values: []acpmock.SessionConfigOptionValueFixture{
						{Value: quotaTestClaudeModel, Label: "Claude Sonnet 5"},
					},
				},
				{
					ID:       "effort",
					Name:     "Effort",
					Category: "thought_level",
					Current:  "high",
					Values: []acpmock.SessionConfigOptionValueFixture{
						{Value: "high", Label: "High"},
					},
				},
			}
		}
	}
	fixture := acpmock.Fixture{
		Version: acpmock.FixtureVersion,
		Agents:  []acpmock.AgentFixture{agent},
	}
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatalf("marshal fixture error = %v", err)
	}
	fixturePath := filepath.Join(t.TempDir(), agent.Name+"_fixture.json")
	if err := os.WriteFile(fixturePath, raw, 0o600); err != nil {
		t.Fatalf("write fixture error = %v", err)
	}
	reg, err := acpmock.Register(home, acpmock.RegisterOptions{
		FixturePath:  fixturePath,
		FixtureAgent: agent.Name,
		AgentName:    agent.Name,
		ProviderName: agent.Provider,
	})
	if err != nil {
		t.Fatalf("acpmock.Register() error = %v", err)
	}
	return reg
}

func seedQuotaWaitConfig(
	t *testing.T,
	home compozyconfig.HomePaths,
	reg acpmock.Registration,
	mutate func(*compozyconfig.Config),
) compozyconfig.Config {
	t.Helper()
	return e2etest.SeedConfig(t, home, e2etest.ConfigSeedOptions{
		SocketPath: home.DaemonSocket,
		Providers: map[string]compozyconfig.ProviderConfig{
			"claude": {
				Command:       reg.Command,
				DisplayName:   "Claude",
				Harness:       compozyconfig.ProviderHarnessACP,
				AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
				AuthStatusCmd: "false",
				AuthLoginCmd:  "claude auth login",
				Models: compozyconfig.ProviderModelsConfig{
					Default: quotaTestClaudeModel,
					Reasoning: compozyconfig.ProviderReasoningConfig{
						Apply: compozyconfig.ReasoningApplyACPOption,
					},
				},
			},
		},
		Mutate: func(cfg *compozyconfig.Config) {
			cfg.Automation.Enabled = false
			cfg.Roles.AutoTitle.Enabled = false
			cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
			cfg.ProviderUsage.Enabled = false
			if mutate != nil {
				mutate(cfg)
			}
		},
	})
}

func bootQuotaWaitDaemon(
	t *testing.T,
	ctx context.Context,
	home compozyconfig.HomePaths,
	cfg *compozyconfig.Config,
	clock *daemonQuotaClock,
) *Daemon {
	t.Helper()
	if _, err := os.Stat(home.DatabaseFile); errors.Is(err, os.ErrNotExist) {
		if err := daemonTestStoreSeed.Clone(home.DatabaseFile); err != nil {
			t.Fatalf("daemon store seed Clone() error = %v", err)
		}
	} else if err != nil {
		t.Fatalf("os.Stat(%q) error = %v", home.DatabaseFile, err)
	}
	if cfg != nil {
		cfg.Daemon.Load.AdmissionThreshold = 0
	}
	d, err := New(
		WithHomePaths(home),
		WithConfig(cfg),
		WithLogger(discardLogger()),
		WithNow(clock.Now),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	d.getenv = func(key string) string {
		if key == "HOME" {
			return home.HomeDir
		}
		return os.Getenv(key)
	}
	d.preflightReplacement = stubRestartPreflight(restartPreflightUnavailable)
	if err := d.boot(ctx); err != nil {
		t.Fatalf("d.boot() error = %v", err)
	}
	return d
}

func reloadAndBootQuotaWaitDaemon(
	t *testing.T,
	ctx context.Context,
	home compozyconfig.HomePaths,
	clock *daemonQuotaClock,
	mutate func(*compozyconfig.Config),
) *Daemon {
	t.Helper()
	reloaded, err := compozyconfig.LoadForHome(home)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}
	reloaded.Automation.Enabled = false
	reloaded.Roles.AutoTitle.Enabled = false
	reloaded.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
	reloaded.ProviderUsage.Enabled = false
	if mutate != nil {
		mutate(&reloaded)
	}
	return bootQuotaWaitDaemon(t, ctx, home, &reloaded, clock)
}

func shutdownQuotaWaitDaemonForRestart(t *testing.T, ctx context.Context, d *Daemon, label string) {
	t.Helper()
	d.mu.Lock()
	d.restartRequested = true
	d.mu.Unlock()
	if err := d.Shutdown(ctx); err != nil {
		t.Fatalf("%s.Shutdown() error = %v", label, err)
	}
}

type quotaRestartTarget struct {
	label     string
	sessionID string
	wantText  string
}

func waitForQuotaRestartCompletion(
	t *testing.T,
	ctx context.Context,
	d *Daemon,
	manager *session.Manager,
	label string,
	budget time.Duration,
	targets ...quotaRestartTarget,
) {
	t.Helper()
	check := func() []string {
		var failures []string
		for _, target := range targets {
			waits := pendingQuotaWaitsForDaemon(t, ctx, d, target.sessionID)
			if len(waits) != 0 {
				failures = append(failures, fmt.Sprintf("%s.pending_waits=%d (want 0)", target.label, len(waits)))
			}
			if !quotaHasAgentText(quotaStoredEvents(t, ctx, manager, target.sessionID), target.wantText) {
				failures = append(failures, fmt.Sprintf("%s.has_text(%q)=false", target.label, target.wantText))
			}
		}
		return failures
	}
	deadline := time.NewTimer(testutil.Scaled(t, budget))
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if len(check()) == 0 {
			return
		}
		select {
		case <-deadline.C:
			failures := check()
			if len(failures) == 0 {
				return
			}
			t.Fatalf(
				"timed out waiting for %s: failed [%s] (%s)",
				label,
				strings.Join(failures, "; "),
				quotaRestartDiagnostics(ctx, manager, targets),
			)
		case <-ticker.C:
		}
	}
}

func quotaRestartDiagnostics(
	ctx context.Context,
	manager *session.Manager,
	targets []quotaRestartTarget,
) string {
	parts := make([]string, 0, len(targets))
	for _, target := range targets {
		info, err := manager.StoredStatus(ctx, target.sessionID)
		if err != nil {
			parts = append(parts, fmt.Sprintf("%s status_err=%v", target.label, err))
			continue
		}
		if info == nil {
			parts = append(parts, fmt.Sprintf("%s status=nil", target.label))
			continue
		}
		_, live := manager.Get(target.sessionID)
		parts = append(parts, fmt.Sprintf(
			"%s state=%s stop_reason=%s live=%t",
			target.label,
			info.State,
			info.StopReason,
			live,
		))
	}
	return strings.Join(parts, ", ")
}

func connectQuotaProxy(
	t *testing.T,
	ctx context.Context,
	d *Daemon,
	upstream *proxytest.Server,
) {
	t.Helper()
	upstream.Set("/v1/models", proxytest.Response{
		Status: 200,
		Body:   claudeModelsJSON,
	})
	status, err := d.providerUsage.proxy.Connect(ctx, providerproxy.ConnectRequest{
		BaseURL:       upstream.URL,
		ClientKey:     upstream.ClientKey,
		ManagementKey: upstream.ManagementKey,
		Providers:     map[string]string{"claude": "automatic"},
	})
	if err != nil {
		t.Fatalf("proxy.Connect() error = %v", err)
	}
	if status.State != providerproxy.StateConnected {
		t.Fatalf("proxy state = %q, want %q", status.State, providerproxy.StateConnected)
	}
}

func pendingQuotaWaitsForDaemon(
	t *testing.T,
	ctx context.Context,
	d *Daemon,
	sessionID string,
) []store.SessionInputQueueEntry {
	t.Helper()
	qStore, ok := d.registry.(store.SessionInputQuotaWaitStore)
	if !ok {
		t.Fatal("daemon registry does not implement store.SessionInputQuotaWaitStore")
	}
	rows, err := qStore.ListPendingQuotaWaitInputsForSession(ctx, sessionID)
	if err != nil {
		t.Fatalf("ListPendingQuotaWaitInputsForSession(%q) error = %v", sessionID, err)
	}
	return rows
}

func drainPromptEvents(events <-chan acp.AgentEvent) []acp.AgentEvent {
	var out []acp.AgentEvent
	for ev := range events {
		out = append(out, ev)
	}
	return out
}

func quotaStoredEvents(
	t *testing.T,
	ctx context.Context,
	manager *session.Manager,
	sessionID string,
) []store.SessionEvent {
	t.Helper()
	evs, err := manager.Events(ctx, sessionID, store.EventQuery{Limit: 200})
	if err != nil {
		t.Fatalf("manager.Events(%q) error = %v", sessionID, err)
	}
	return evs
}

func quotaEventHasMarker(events []store.SessionEvent, kind, textSubstr string) bool {
	for _, ev := range events {
		if ev.Type != eventspkg.TranscriptMarkerCreated {
			continue
		}
		var agentEv acp.AgentEvent
		if err := json.Unmarshal([]byte(ev.Content), &agentEv); err != nil {
			continue
		}
		markerKind := agentEv.Title
		markerText := agentEv.Text
		if marker, ok := transcript.ParseMarker(agentEv.Raw); ok {
			markerKind = marker.Kind
			if marker.Summary != "" {
				markerText = marker.Summary
			}
		}
		if kind != "" && markerKind != kind {
			continue
		}
		if textSubstr != "" && !strings.Contains(markerText, textSubstr) {
			continue
		}
		return true
	}
	return false
}

func quotaEventFindMarker(events []store.SessionEvent, kind string) (transcript.Marker, bool) {
	for _, ev := range events {
		if ev.Type != eventspkg.TranscriptMarkerCreated {
			continue
		}
		var agentEv acp.AgentEvent
		if err := json.Unmarshal([]byte(ev.Content), &agentEv); err != nil {
			continue
		}
		if marker, ok := transcript.ParseMarker(agentEv.Raw); ok && marker.Kind == kind {
			return marker, true
		}
	}
	return transcript.Marker{}, false
}

func quotaEventErrorDiagnostics(events []store.SessionEvent) []*acp.ProviderErrorDiagnostic {
	var out []*acp.ProviderErrorDiagnostic
	for _, ev := range events {
		if ev.Type != acp.EventTypeError {
			continue
		}
		agentEv, err := transcript.UnmarshalAgentEvent(ev.Content)
		if err != nil || agentEv.ProviderError == nil {
			continue
		}
		out = append(out, agentEv.ProviderError)
	}
	return out
}

func quotaCountEventType(events []store.SessionEvent, eventType string) int {
	n := 0
	for _, ev := range events {
		if ev.Type == eventType {
			n++
		}
	}
	return n
}

func quotaHasAgentText(events []store.SessionEvent, substr string) bool {
	for _, ev := range events {
		if ev.Type != acp.EventTypeAgentMessage {
			continue
		}
		if strings.Contains(ev.Content, substr) {
			return true
		}
	}
	return false
}

// Invariant: refusal after partial output continues cleanly once, repeat refusal backs off and waits again,
// two queued messages preserve order along with attachments/mentions/skills, and Don't continue writes Not sent.
// Owner: daemon provider proxy wiring, session quota wait, and input queue (IT-004).
func TestProviderProxyQuotaWaitRefusalReplayAndContinue(t *testing.T) {
	t.Run(
		"Should continue after partial output, back off on repeat refusal, preserve attachment mention skill order, and record Not sent [IT-004]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			gateFile := filepath.Join(t.TempDir(), "allow-continue")
			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it004",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "You are a quota wait test agent.",
				ProvidersCapability: true,
				PromptImages:        true,
				EmbeddedContext:     true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "partial-then-429",
						Match: acpmock.TurnMatch{UserTextContains: "partial-work"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "partial progress saved"},
							{Kind: acpmock.StepKindToolCall, ToolCallID: "tc-1", Title: "edit schema"},
							{
								Kind: acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{
									Action:          acpmock.DriverControlFailPrompt,
									ErrorCode:       -32003,
									ErrorMessage:    "HTTP 429 rate limit exceeded",
									WhenPathMissing: gateFile,
								},
							},
						},
					},
					{
						Name:  "continue-after-quota",
						Match: acpmock.TurnMatch{UserTextContains: "Quota is available again"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "finished after quota"},
						},
					},
					{
						Name:  "first-msg",
						Match: acpmock.TurnMatch{UserTextContains: "first-queued"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "first completed"},
						},
					},
					{
						Name:  "second-msg",
						Match: acpmock.TurnMatch{UserTextContains: "second-rich"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "second completed"},
						},
					},
					{
						Name:  "cancel-msg",
						Match: acpmock.TurnMatch{UserTextContains: "abandon-me"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "should not run"},
						},
					},
				},
			})

			workspaceDir := filepath.Join(t.TempDir(), "workspace")
			if err := os.MkdirAll(filepath.Join(workspaceDir, ".agents", "skills", "hello-skill"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(workspaceDir, "notes.txt"),
				[]byte("important context"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			skillBody := "---\nname: hello-skill\ndescription: Quota replay test skill\n---\nFollow hello-skill."
			if err := os.WriteFile(
				filepath.Join(workspaceDir, ".agents", "skills", "hello-skill", "SKILL.md"),
				[]byte(skillBody),
				0o600,
			); err != nil {
				t.Fatal(err)
			}

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			reopens := start.Add(20 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(reopens),
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, workspaceDir)
			manager := d.sessions.(*session.Manager)

			// (a) Partial output + unresulted tool call before rate limit -> continues once when pool reopens.
			sPartial, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName,
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			})
			if err != nil {
				t.Fatalf("Create(partial) error = %v", err)
			}
			stream, err := manager.Prompt(ctx, sPartial.ID, "partial-work")
			if err != nil {
				t.Fatalf("Prompt(partial) error = %v", err)
			}
			_ = drainPromptEvents(stream)

			waits := pendingQuotaWaitsForDaemon(t, ctx, d, sPartial.ID)
			if len(waits) != 1 || waits[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeContinue {
				t.Fatalf("partial waits = %+v, want 1 continue row", waits)
			}
			partialPayloads := core.SessionPayloadsFromInfos([]*session.Info{sPartial.Info()}, 0)
			if len(partialPayloads) != 1 || partialPayloads[0].QuotaWait == nil ||
				partialPayloads[0].QuotaWait.State != session.QuotaWaitStateWaiting ||
				partialPayloads[0].QuotaWait.MessageWaiting {
				t.Fatalf("partial SessionPayload.QuotaWait = %+v, want waiting + message_waiting=false",
					partialPayloads[0].QuotaWait)
			}

			if err := os.WriteFile(gateFile, []byte("ok"), 0o600); err != nil {
				t.Fatal(err)
			}
			clock.Advance(20 * time.Minute)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(open) error = %v", err)
			}

			waitForConditionWithin(t, "partial session continues and finishes", 10*time.Second, func() bool {
				return !sPartial.IsPrompting() &&
					len(pendingQuotaWaitsForDaemon(t, ctx, d, sPartial.ID)) == 0 &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, manager, sPartial.ID), "finished after quota")
			})
			partialEvents := quotaStoredEvents(t, ctx, manager, sPartial.ID)
			if got := quotaCountEventType(partialEvents, "user_message"); got != 1 {
				t.Fatalf("user_message count = %d, want 1", got)
			}
			if !quotaHasAgentText(partialEvents, "partial progress saved") {
				t.Fatal("partial output was not preserved in transcript")
			}
			if !quotaEventHasMarker(
				partialEvents,
				transcript.MarkerProviderQuotaWait,
				"Waited 20m for quota, then continued",
			) {
				t.Fatal("missing waited marker in transcript")
			}
			if diags := quotaEventErrorDiagnostics(partialEvents); len(diags) != 1 || !diags[0].QuotaWait {
				t.Fatalf("partial refusal diagnostics = %+v, want 1 with quota_wait=true", diags)
			}

			// (b) Two messages on waiting pool (first hits repeat refusal attempt 2 with +1m backoff;
			// second has attachment + @mention + /skill) -> both wait and run in order when pool reopens.
			reopens2 := clock.Now().Add(30 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(reopens2),
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(waiting) error = %v", err)
			}

			sOrder, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName,
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			})
			if err != nil {
				t.Fatalf("Create(order) error = %v", err)
			}
			stream1, err := manager.Prompt(ctx, sOrder.ID, "first-queued")
			if err != nil {
				t.Fatalf("Prompt(first-queued) error = %v", err)
			}
			_ = drainPromptEvents(stream1)

			waits1 := pendingQuotaWaitsForDaemon(t, ctx, d, sOrder.ID)
			if len(waits1) != 1 || waits1[0].QuotaWait.Attempt != 1 ||
				waits1[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay {
				t.Fatalf("waits after 1st refusal = %+v, want 1 replay row attempt=1", waits1)
			}
			orderPayloads := core.SessionPayloadsFromInfos([]*session.Info{sOrder.Info()}, 0)
			if len(orderPayloads) != 1 || orderPayloads[0].QuotaWait == nil ||
				orderPayloads[0].QuotaWait.State != session.QuotaWaitStateWaiting ||
				!orderPayloads[0].QuotaWait.MessageWaiting {
				t.Fatalf("order SessionPayload.QuotaWait = %+v, want waiting + message_waiting=true",
					orderPayloads[0].QuotaWait)
			}

			// Persist a real PNG attachment for message 2.
			attStore, err := attachmentspkg.OpenFilesystemAttachmentStore(ctx, attachmentspkg.FilesystemStoreConfig{
				Root: home.SessionAttachmentsDir,
				Retention: attachmentspkg.AttachmentRetention{
					MaxCount: 100,
					MaxBytes: 16 << 20,
					MaxAge:   24 * time.Hour,
				},
				Limits: attachmentspkg.StoreLimits{
					MaxFileBytes: 1 << 20,
					AllowedMIME:  []string{"image/png"},
				},
			})
			if err != nil {
				t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
			}
			var pngBuf bytes.Buffer
			if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			attRef, err := attStore.Put(ctx, attachmentspkg.PutRequest{
				WorkspaceID: workspace.ID,
				SessionID:   sOrder.ID,
				Name:        "capture.png",
				Data:        pngBuf.Bytes(),
			})
			if err != nil {
				t.Fatalf("attStore.Put() error = %v", err)
			}

			// Advance the fake clock so the follow-up message has a strictly later enqueued_at than the
			// replay row's WaitStartedAt instead of tying on timestamp and breaking ties by random row ID.
			clock.Advance(time.Second)
			// Second operator message triggers replay attempt 2 (still 429 while pool is waiting -> attempt=2, not_before=+1m)
			// and queues behind the replay row with its attachment, mention, and skill intact.
			if _, err := manager.SendPrompt(ctx, sOrder.ID, session.SendPromptOpts{
				Message:       "second-rich @notes.txt /hello-skill",
				AllowCommands: true,
				Attachments:   []session.AttachmentMeta{session.AttachmentMetaFromRef(attRef)},
				Caller:        session.PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			}); err != nil {
				t.Fatalf("SendPrompt(second-rich) error = %v", err)
			}
			waitForConditionWithin(t, "first message hits repeat refusal attempt 2", 10*time.Second, func() bool {
				rows := pendingQuotaWaitsForDaemon(t, ctx, d, sOrder.ID)
				return len(rows) == 1 && rows[0].QuotaWait.Attempt == 2 && rows[0].QuotaWait.NotBefore != nil &&
					!sOrder.IsPrompting()
			})

			// Advance past 1m backoff, reopen pool with 200 -> both messages run in strict order (first then second).
			clock.Advance(2 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(reopen) error = %v", err)
			}

			waitForConditionWithin(t, "both messages complete in order", 10*time.Second, func() bool {
				evs := quotaStoredEvents(t, ctx, manager, sOrder.ID)
				return !sOrder.IsPrompting() &&
					quotaHasAgentText(evs, "first completed") &&
					quotaHasAgentText(evs, "second completed")
			})

			records, err := acpmock.ReadDiagnostics(reg.DiagnosticsPath)
			if err != nil {
				t.Fatalf("ReadDiagnostics() error = %v", err)
			}
			var orderTurns []string
			var secondPromptText string
			for _, rec := range acpmock.PromptDiagnostics(records) {
				if rec.TurnName == "first-msg" || rec.TurnName == "second-msg" {
					orderTurns = append(orderTurns, rec.TurnName)
					if rec.TurnName == "second-msg" {
						secondPromptText = rec.Prompt
					}
				}
			}
			if !slices.Equal(orderTurns, []string{"first-msg", "second-msg"}) {
				t.Fatalf("executed turn order = %v, want [first-msg second-msg]", orderTurns)
			}
			if !strings.Contains(secondPromptText, "notes.txt") || !strings.Contains(secondPromptText, "hello-skill") {
				t.Fatalf("second prompt lost mention or skill: %q", secondPromptText)
			}
			orderEvents := quotaStoredEvents(t, ctx, manager, sOrder.ID)
			foundAttachment := false
			for _, ev := range orderEvents {
				if ev.Type == "user_message" && strings.Contains(ev.Content, attRef.ID) {
					foundAttachment = true
					break
				}
			}
			if !foundAttachment {
				t.Fatalf("second user_message lost attachment %q", attRef.ID)
			}
			if diags := quotaEventErrorDiagnostics(orderEvents); len(diags) != 2 ||
				!diags[0].QuotaWait || !diags[1].QuotaWait {
				t.Fatalf("repeat refusal diagnostics = %+v, want 2 with quota_wait=true", diags)
			}

			// (c) Don't continue after two refusals writes Not sent marker with original user_turn_id and keeps user message.
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(clock.Now().Add(30 * time.Minute)),
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(waiting-cancel) error = %v", err)
			}
			sCancel, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName,
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			streamC, err := manager.Prompt(ctx, sCancel.ID, "abandon-me")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(streamC)
			// Trigger a second refusal on the replayed message before clicking Don't continue:
			// pause /v1/messages so we deterministically observe continuing, switch pool back to waiting, then return 429.
			attempt2Hit := make(chan struct{})
			releaseAttempt2 := make(chan struct{})
			var attempt2HitOnce, releaseAttempt2Once sync.Once
			release2 := func() { releaseAttempt2Once.Do(func() { close(releaseAttempt2) }) }
			defer release2()
			upstream.SetHandler("/v1/messages", func(*http.Request) proxytest.Response {
				attempt2HitOnce.Do(func() { close(attempt2Hit) })
				<-releaseAttempt2
				return proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`}
			})
			clock.Advance(31 * time.Minute)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(open-for-second-refusal) error = %v", err)
			}
			select {
			case <-attempt2Hit:
			case <-time.After(10 * time.Second):
				t.Fatal("timed out waiting for sCancel second attempt to reach proxy")
			}
			contPayloads := core.SessionPayloadsFromInfos([]*session.Info{sCancel.Info()}, 0)
			if len(contPayloads) != 1 || contPayloads[0].QuotaWait == nil ||
				contPayloads[0].QuotaWait.State != session.QuotaWaitStateContinuing ||
				!contPayloads[0].QuotaWait.MessageWaiting {
				t.Fatalf("sCancel SessionPayload.QuotaWait during replay = %+v, want continuing + message_waiting=true",
					contPayloads[0].QuotaWait)
			}
			// Poll pool back to waiting before releasing the 429 so refusal 2 re-enters quota wait at attempt 2.
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(clock.Now().Add(30 * time.Minute)),
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(waiting-for-second-refusal) error = %v", err)
			}
			release2()
			waitForConditionWithin(t, "sCancel hits second refusal", 10*time.Second, func() bool {
				rows := pendingQuotaWaitsForDaemon(t, ctx, d, sCancel.ID)
				return len(rows) == 1 && rows[0].QuotaWait.Attempt == 2 && !sCancel.IsPrompting()
			})
			res, err := manager.CancelQuotaWait(ctx, sCancel.ID)
			if err != nil || !res.Canceled || !res.CanceledReplay {
				t.Fatalf("CancelQuotaWait() = (%+v, %v), want CanceledReplay=true", res, err)
			}
			cancelEvs := quotaStoredEvents(t, ctx, manager, sCancel.ID)
			if !quotaEventHasMarker(cancelEvs, transcript.MarkerPromptNotSent, "Not sent") {
				t.Fatal("missing 'Not sent' marker after CancelQuotaWait on replay")
			}
			if quotaCountEventType(cancelEvs, "user_message") != 1 {
				t.Fatal("user_message was not preserved after CancelQuotaWait")
			}
			var origCancelTurnID string
			for _, ev := range cancelEvs {
				if ev.Type == "user_message" {
					origCancelTurnID = ev.TurnID
					break
				}
			}
			marker, ok := quotaEventFindMarker(cancelEvs, transcript.MarkerPromptNotSent)
			if !ok || marker.Evidence["user_turn_id"] != origCancelTurnID {
				t.Fatalf("prompt_not_sent marker = (%+v, ok=%t), want user_turn_id=%q",
					marker.Evidence, ok, origCancelTurnID)
			}
			if marker.Evidence["source_turn_id"] == origCancelTurnID {
				t.Fatalf("expected source_turn_id to reflect second refusal turn, got original %q", origCancelTurnID)
			}
			if diags := quotaEventErrorDiagnostics(cancelEvs); len(diags) != 2 ||
				!diags[0].QuotaWait || !diags[1].QuotaWait {
				t.Fatalf("cancel refusal diagnostics = %+v, want 2 with quota_wait=true", diags)
			}
		},
	)
}

// Invariant: supervision cancels a silent turn on a waiting pool after 2 minutes (persisting wait row first)
// while leaving a turn with an active running tool call untouched.
// Owner: daemon supervision loop and session silent quota detection (IT-005).
func TestProviderProxyQuotaWaitSilentTurnSupervision(t *testing.T) {
	t.Run(
		"Should cancel silent turn after 2m on waiting pool and never cancel a running tool call [IT-005]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it005",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Silent stall test agent.",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "silent-stall",
						Match: acpmock.TurnMatch{UserTextContains: "silent-stall"},
						Steps: []acpmock.Step{
							{
								Kind: acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{
									Action: acpmock.DriverControlBlockUntilCancel,
								},
							},
						},
					},
					{
						Name:  "running-tool",
						Match: acpmock.TurnMatch{UserTextContains: "running-tool"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindToolCall, ToolCallID: "tc-busy", Title: "compiling project"},
							{
								Kind: acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{
									Action: acpmock.DriverControlBlockUntilCancel,
								},
							},
						},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(start.Add(time.Hour)),
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)

			sSilent, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			sTool, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}

			silentCh, err := manager.Prompt(ctx, sSilent.ID, "silent-stall")
			if err != nil {
				t.Fatal(err)
			}
			toolCh, err := manager.Prompt(ctx, sTool.ID, "running-tool")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = manager.CancelPrompt(testutil.Context(t), sTool.ID)
				_ = drainPromptEvents(toolCh)
			})

			waitForConditionWithin(t, "silent and tool sessions prompting", 10*time.Second, func() bool {
				if !sSilent.IsPrompting() || !sTool.IsPrompting() {
					return false
				}
				return quotaCountEventType(quotaStoredEvents(t, ctx, manager, sTool.ID), acp.EventTypeToolCall) >= 1
			})

			// 1 minute elapsed -> neither session should be cancelled.
			clock.Advance(time.Minute)
			if err := manager.Supervise(ctx, clock.Now()); err != nil {
				t.Fatalf("Supervise(1m) error = %v", err)
			}
			if !sSilent.IsPrompting() || len(pendingQuotaWaitsForDaemon(t, ctx, d, sSilent.ID)) != 0 {
				t.Fatal("silent session was cancelled before 2m threshold")
			}
			if !sTool.IsPrompting() || len(pendingQuotaWaitsForDaemon(t, ctx, d, sTool.ID)) != 0 {
				t.Fatal("running tool session was cancelled before 2m threshold")
			}

			// 3 minutes elapsed -> silent session is cancelled with a wait row; running tool session stays active.
			clock.Advance(2 * time.Minute)
			if err := manager.Supervise(ctx, clock.Now()); err != nil {
				t.Fatalf("Supervise(3m) error = %v", err)
			}
			_ = drainPromptEvents(silentCh)

			if waits := pendingQuotaWaitsForDaemon(t, ctx, d, sSilent.ID); len(waits) != 1 {
				t.Fatalf("silent session pending waits = %+v, want 1", waits)
			}
			if !sTool.IsPrompting() {
				t.Fatal("running tool session was wrongly cancelled by silent quota supervision")
			}
			if waits := pendingQuotaWaitsForDaemon(t, ctx, d, sTool.ID); len(waits) != 0 {
				t.Fatalf("running tool session pending waits = %+v, want 0", waits)
			}
		},
	)
}

// Invariant: restarting a real daemon preserves quota wait rows without launching processes while waiting,
// resumes through the release gate when the pool is open, preserves attempt counts through the 5th refusal,
// handles the crash window with at most one resume, and honors session.restart.auto_continue=false.
// Owner: daemon boot/shutdown lifecycle and session quota boot recovery (IT-006).
func TestProviderProxyQuotaWaitRealDaemonRestart(t *testing.T) {
	setHomeRestartAutoContinue := func(t *testing.T, home compozyconfig.HomePaths, enabled bool) {
		t.Helper()
		target, err := compozyconfig.ResolveConfigWriteTarget(home, "", compozyconfig.WriteScopeUser, "")
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
		}
		if _, err := compozyconfig.EditConfigOverlay(
			home,
			"",
			target,
			func(editor *compozyconfig.OverlayEditor) error {
				return editor.SetValue([]string{"session", "restart", "auto_continue"}, enabled)
			},
		); err != nil {
			t.Fatalf("EditConfigOverlay(auto_continue=%t) error = %v", enabled, err)
		}
	}
	registerDaemonCleanup := func(t *testing.T, d *Daemon) {
		t.Helper()
		t.Cleanup(func() {
			if err := d.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
	}

	t.Run(
		"Should recover waiting and open pools across real daemon restart without eager launch, preserve attempts, and honor auto_continue=false [IT-006]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it006",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Restart recovery test agent.",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "any-turn",
						Match: acpmock.TurnMatch{UserTextContains: "restart"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "completed after restart"}},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			upstream := proxytest.New(t)
			reopens := start.Add(time.Hour)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(reopens),
			})

			// Daemon 1: create waiting session, crash-window session, attempt-3 session, and auto_continue=false sessions.
			workspaceDir := filepath.Join(t.TempDir(), "workspace")
			d1 := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			registerDaemonCleanup(t, d1)
			connectQuotaProxy(t, ctx, d1, upstream)
			workspace := resolveDaemonWorkspace(t, d1.workspaceResolver, workspaceDir)
			m1 := d1.sessions.(*session.Manager)

			// (a) Waiting session across restart while pool is still waiting.
			sWait, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			ch1, err := m1.Prompt(ctx, sWait.ID, "restart-wait-still-closed")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(ch1)
			hitsAfterD1 := upstream.Hits("/v1/messages")
			if hitsAfterD1 != 1 {
				t.Fatalf("hits after d1 = %d, want 1", hitsAfterD1)
			}
			routeID := d1.providerUsage.proxy.ActiveRouteID("claude")
			runtimeRouteIDBefore := d1.providerUsage.proxy.ActiveRuntimeRouteID("claude")
			if routeID == "" || runtimeRouteIDBefore == "" || routeID == runtimeRouteIDBefore {
				t.Fatalf(
					"unexpected route IDs on d1: durable=%q runtime=%q",
					routeID,
					runtimeRouteIDBefore,
				)
			}
			waitsBeforeRotate := pendingQuotaWaitsForDaemon(t, ctx, d1, sWait.ID)
			if len(waitsBeforeRotate) != 1 || waitsBeforeRotate[0].QuotaWait == nil ||
				waitsBeforeRotate[0].QuotaWait.RouteID != routeID {
				t.Fatalf("persisted wait row = %+v, want durable RouteID %q", waitsBeforeRotate, routeID)
			}

			// (d) Crash-window session: durable wait row persisted before terminal event -> at most 1 resume on restart.
			sCrash, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			qStore1 := d1.registry.(store.SessionInputQuotaWaitStore)
			if _, _, err := qStore1.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID:        "in-crash-window",
				SessionID: sCrash.ID,
				MessageID: store.QuotaWaitMessageID("turn-crash-src"),
				Text:      "restart-crash-window",
				Mode:      store.SessionInputQueueModeQueue,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-crash-src",
					Provider:      "claude",
					RouteID:       routeID,
					WaitStartedAt: start.Add(time.Second),
					RefusedAt:     start.Add(time.Second),
					Attempt:       1,
				},
				Now: start.Add(time.Second),
			}); err != nil {
				t.Fatal(err)
			}

			// Rotate client key before restart: durable RouteID stays unchanged so persisted wait rows survive,
			// while RuntimeRouteID advances and cached provider sign-in verdicts are dropped.
			claudeAuthCfg := compozyconfig.ProviderConfig{
				Command:  "claude-agent-acp",
				AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			}
			d1.providerAuthVerdicts.Record(
				"claude",
				claudeAuthCfg,
				nil,
				providers.Classification{State: providers.ProviderAuthStateAuthenticated},
				clock.Now(),
			)
			if !d1.providerAuthVerdicts.Known("claude", claudeAuthCfg, nil) {
				t.Fatal("expected cached sign-in verdict before client key rotation")
			}
			const rotatedIT006Key = "rotated-it006-client-key"
			upstream.SetClientKey(rotatedIT006Key)
			rotatedStatus, err := d1.providerUsage.proxy.Connect(ctx, providerproxy.ConnectRequest{
				BaseURL:       upstream.URL,
				ClientKey:     rotatedIT006Key,
				KeysFromVault: true,
			})
			if err != nil || rotatedStatus.State != providerproxy.StateConnected {
				t.Fatalf("Connect(rotated key) = (%+v, %v), want connected", rotatedStatus, err)
			}
			if got := d1.providerUsage.proxy.ActiveRouteID("claude"); got != routeID {
				t.Fatalf("durable ActiveRouteID changed after key rotation: %q != %q", got, routeID)
			}
			if got := d1.providerUsage.proxy.ActiveRuntimeRouteID("claude"); got == "" ||
				got == runtimeRouteIDBefore {
				t.Fatalf(
					"ActiveRuntimeRouteID did not advance after key rotation: %q (before=%q)",
					got,
					runtimeRouteIDBefore,
				)
			}
			if d1.providerAuthVerdicts.Known("claude", claudeAuthCfg, nil) {
				t.Fatal("client key rotation did not drop cached provider sign-in verdict")
			}

			// Shutdown Daemon 1 as a daemon restart so sessions record stop_reason=shutdown.
			shutdownQuotaWaitDaemonForRestart(t, ctx, d1, "d1")

			// Daemon 2: boots while pool is STILL waiting -> must NOT launch any provider process!
			d2 := reloadAndBootQuotaWaitDaemon(t, ctx, home, clock, nil)
			registerDaemonCleanup(t, d2)
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("d2 Poll(waiting) error = %v", err)
			}
			if got := d2.providerUsage.proxy.ActiveRouteID("claude"); got != routeID {
				t.Fatalf("d2 durable ActiveRouteID = %q, want %q", got, routeID)
			}
			if got := upstream.Hits("/v1/messages"); got != hitsAfterD1 {
				t.Fatalf("d2 launched provider while pool was waiting: hits=%d want=%d", got, hitsAfterD1)
			}
			m2 := d2.sessions.(*session.Manager)
			if _, live := m2.Get(sWait.ID); live {
				t.Fatal("sWait was eagerly reopened while pool was still waiting")
			}

			// Open pool on Daemon 2 -> both sWait and sCrash reopen via gate and finish once each.
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			clock.Advance(time.Hour)
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("d2 Poll(open) error = %v", err)
			}
			waitForQuotaRestartCompletion(
				t,
				ctx,
				d2,
				m2,
				"sWait and sCrash complete after pool opens on d2",
				15*time.Second,
				quotaRestartTarget{label: "sWait", sessionID: sWait.ID, wantText: "completed after restart"},
				quotaRestartTarget{label: "sCrash", sessionID: sCrash.ID, wantText: "completed after restart"},
			)
			if got := upstream.Hits("/v1/messages"); got != hitsAfterD1+2 {
				t.Fatalf("hits after d2 reopen = %d, want %d (at most 1 resume each)", got, hitsAfterD1+2)
			}

			// (b) Restart while pool is ALREADY open + (c) attempt 3 preserved through 5th refusal + auto_continue=false.
			// Switch back to waiting to seed sOpenBoot, sAttempt3, sAutoCont, sAutoRep before shutting down d2.
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(clock.Now().Add(time.Hour)),
			})
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			sOpenBoot, err := m2.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chOpen, err := m2.Prompt(ctx, sOpenBoot.ID, "restart-when-open")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chOpen)

			sAttempt3, err := m2.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			sAutoCont, err := m2.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			sAutoRep, err := m2.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			qStore2 := d2.registry.(store.SessionInputQuotaWaitStore)
			routeID2 := d2.providerUsage.proxy.ActiveRouteID("claude")
			now2 := clock.Now()
			if _, _, err := qStore2.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-attempt3", SessionID: sAttempt3.ID, MessageID: store.QuotaWaitMessageID("turn-att3"),
				Text: "restart-attempt-3", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-att3",
					Provider: "claude", RouteID: routeID2, WaitStartedAt: now2, RefusedAt: now2, Attempt: 3,
				},
				Now: now2,
			}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := qStore2.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-auto-cont", SessionID: sAutoCont.ID, TurnID: "turn-auto-cont-res",
				MessageID: store.QuotaWaitMessageID("turn-auto-cont"), Text: "continue work",
				Mode: store.SessionInputQueueModeQueue, OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID:    "run-auto-cont",
					Metadata: json.RawMessage(`{"kind":"provider_quota_resume","reason":"provider_quota_reopened"}`),
				},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-auto-cont",
					Provider: "claude", RouteID: routeID2, WaitStartedAt: now2, RefusedAt: now2, Attempt: 1,
				},
				Now: now2,
			}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := qStore2.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-auto-rep", SessionID: sAutoRep.ID, MessageID: store.QuotaWaitMessageID("turn-auto-rep"),
				Text: "restart-auto-replay", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-auto-rep",
					Provider: "claude", RouteID: routeID2, WaitStartedAt: now2, RefusedAt: now2, Attempt: 1,
				},
				Now: now2,
			}); err != nil {
				t.Fatal(err)
			}

			shutdownQuotaWaitDaemonForRestart(t, ctx, d2, "d2")

			// Daemon 3: boots with auto_continue=false written to home config to verify continue dropped & replay kept.
			setHomeRestartAutoContinue(t, home, false)
			d3 := reloadAndBootQuotaWaitDaemon(t, ctx, home, clock, nil)
			registerDaemonCleanup(t, d3)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d3, sAutoCont.ID); len(rows) != 0 {
				t.Fatalf("continue row survived auto_continue=false restart: %+v", rows)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d3, sAutoRep.ID); len(rows) != 1 {
				t.Fatalf("replay row lost on auto_continue=false restart: %+v", rows)
			}
			// Verify attempt-3 row preserved its attempt count across real daemon restart.
			if rows := pendingQuotaWaitsForDaemon(
				t,
				ctx,
				d3,
				sAttempt3.ID,
			); len(rows) != 1 ||
				rows[0].QuotaWait.Attempt != 3 {
				t.Fatalf("attempt 3 row after restart = %+v, want attempt=3", rows)
			}
			// Cancel sAutoRep and sAttempt3 on d3 before testing open-pool boot on d4.
			m3 := d3.sessions.(*session.Manager)
			if _, err := m3.CancelQuotaWait(ctx, sAutoRep.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := m3.CancelQuotaWait(ctx, sAttempt3.ID); err != nil {
				t.Fatal(err)
			}
			shutdownQuotaWaitDaemonForRestart(t, ctx, d3, "d3")

			// Daemon 4: restore auto_continue=true and open pool before boot -> sOpenBoot resumes automatically!
			setHomeRestartAutoContinue(t, home, true)
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			clock.Advance(time.Hour)
			d4 := reloadAndBootQuotaWaitDaemon(t, ctx, home, clock, nil)
			registerDaemonCleanup(t, d4)
			if _, err := d4.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			m4 := d4.sessions.(*session.Manager)
			waitForQuotaRestartCompletion(
				t,
				ctx,
				d4,
				m4,
				"sOpenBoot resumes on open-pool restart",
				10*time.Second,
				quotaRestartTarget{label: "sOpenBoot", sessionID: sOpenBoot.ID, wantText: "completed after restart"},
			)
		},
	)

	t.Run(
		"Should recover quota waits across non-restart shutdown and crash, honor operator stops, and honor auto_continue=false [IT-006]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it006-shutdown",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Non-restart shutdown and crash quota wait agent.",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "any-turn",
						Match: acpmock.TurnMatch{UserTextContains: "shutdown"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "completed after daemon stop"}},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			upstream := proxytest.New(t)
			reopens := start.Add(time.Hour)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(reopens),
			})

			workspaceDir := filepath.Join(t.TempDir(), "workspace")
			d1 := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			registerDaemonCleanup(t, d1)
			connectQuotaProxy(t, ctx, d1, upstream)
			workspace := resolveDaemonWorkspace(t, d1.workspaceResolver, workspaceDir)
			m1 := d1.sessions.(*session.Manager)

			// (1) Waiting session stopped by a non-restart daemon shutdown (restartRequested=false).
			sWait, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chWait, err := m1.Prompt(ctx, sWait.ID, "shutdown-wait-survives")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chWait)

			// (2) Waiting session whose daemon crashes abruptly without running Shutdown.
			sCrash, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chCrash, err := m1.Prompt(ctx, sCrash.ID, "shutdown-crash-survives")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chCrash)
			crashMetaPath := store.SessionMetaFile(filepath.Join(home.SessionsDir, sCrash.ID))
			crashMeta, err := store.ReadSessionMeta(crashMetaPath)
			if err != nil {
				t.Fatalf("ReadSessionMeta(sCrash) error = %v", err)
			}

			// (3a) Operator stops a live waiting session -> row removed, never resumes.
			sOpStopped, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chOp, err := m1.Prompt(ctx, sOpStopped.ID, "shutdown-operator-stopped")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chOp)
			if err := m1.Stop(ctx, sOpStopped.ID); err != nil {
				t.Fatalf("m1.Stop(sOpStopped) error = %v", err)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d1, sOpStopped.ID); len(rows) != 0 {
				t.Fatalf("operator stop left quota wait rows = %+v, want 0", rows)
			}

			// (3b) Operator stops a waiting session while daemon shutdown is already underway -> row removed.
			sOpDuringShutdown, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chOpSD, err := m1.Prompt(ctx, sOpDuringShutdown.ID, "shutdown-operator-during-shutdown")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chOpSD)

			// (3c) Waiting session stopped by non-restart shutdown, then stopped by operator while stopped on d2.
			sOpWhileStopped, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chOpWS, err := m1.Prompt(ctx, sOpWhileStopped.ID, "shutdown-operator-while-stopped")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chOpWS)

			// auto_continue=false sessions across non-restart shutdown.
			qStore1 := d1.registry.(store.SessionInputQuotaWaitStore)
			routeID := d1.providerUsage.proxy.ActiveRouteID("claude")
			sAutoCont, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			sAutoRep, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := qStore1.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-nr-cont", SessionID: sAutoCont.ID, TurnID: "turn-nr-cont-res",
				MessageID: store.QuotaWaitMessageID("turn-nr-cont"), Text: "continue work",
				Mode: store.SessionInputQueueModeQueue, OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID:    "run-nr-cont",
					Metadata: json.RawMessage(`{"kind":"provider_quota_resume","reason":"provider_quota_reopened"}`),
				},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-nr-cont",
					Provider: "claude", RouteID: routeID, WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := qStore1.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-nr-rep", SessionID: sAutoRep.ID, MessageID: store.QuotaWaitMessageID("turn-nr-rep"),
				Text: "shutdown-auto-replay", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-nr-rep",
					Provider: "claude", RouteID: routeID, WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}

			hitsAfterD1 := upstream.Hits("/v1/messages")
			// Start daemon shutdown, then let an operator stop arrive during shutdown for sOpDuringShutdown.
			m1.BeginDaemonShutdown(false)
			if err := m1.Stop(ctx, sOpDuringShutdown.ID); err != nil {
				t.Fatalf("m1.Stop(sOpDuringShutdown during shutdown) error = %v", err)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d1, sOpDuringShutdown.ID); len(rows) != 0 {
				t.Fatalf("operator stop during shutdown left wait rows = %+v, want 0", rows)
			}

			// Non-restart daemon shutdown: restartRequested stays false.
			if err := d1.Shutdown(ctx); err != nil {
				t.Fatalf("d1.Shutdown(non-restart) error = %v", err)
			}

			// Restore sCrash to an ungracefully crashed pre-shutdown state (active + dead PID + no stop reason).
			pidStarted, err := procutil.StartedAt(os.Getpid())
			if err != nil {
				t.Fatalf("procutil.StartedAt() error = %v", err)
			}
			exitedAt := pidStarted.Add(-time.Hour)
			crashMeta.State = string(session.StateActive)
			crashMeta.RuntimeStatus = store.SessionRuntimeReady
			crashMeta.StopReason = nil
			crashMeta.StopActor = ""
			crashMeta.StopDetail = ""
			crashMeta.Failure = nil
			crashMeta.Liveness = &store.SessionLivenessMeta{
				SubprocessPID: os.Getpid(), SubprocessStartedAt: &exitedAt,
			}
			if err := store.WriteSessionMeta(crashMetaPath, &crashMeta); err != nil {
				t.Fatalf("WriteSessionMeta(sCrash) error = %v", err)
			}
			crashDB, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
			if err != nil {
				t.Fatalf("OpenGlobalDB(crash seed) error = %v", err)
			}
			if err := crashDB.UpdateSessionState(ctx, store.SessionStateUpdate{
				ID:            sCrash.ID,
				State:         string(session.StateActive),
				RuntimeStatus: store.SessionRuntimeReady,
				StopFactsSet:  true,
				StopReasonSet: true,
				FailureSet:    true,
				Liveness:      crashMeta.Liveness,
				UpdatedAt:     clock.Now(),
			}); err != nil {
				_ = crashDB.Close(ctx)
				t.Fatalf("UpdateSessionState(sCrash) error = %v", err)
			}
			if err := crashDB.Close(ctx); err != nil {
				t.Fatalf("crashDB.Close() error = %v", err)
			}

			// Daemon 2 boots with auto_continue=false written to home config: reconciles crashed sCrash,
			// drops continue, keeps replay.
			setHomeRestartAutoContinue(t, home, false)
			d2 := reloadAndBootQuotaWaitDaemon(t, ctx, home, clock, nil)
			registerDaemonCleanup(t, d2)
			m2 := d2.sessions.(*session.Manager)
			waitInfo, err := m2.StoredStatus(ctx, sWait.ID)
			if err != nil {
				t.Fatalf("StoredStatus(sWait) error = %v", err)
			}
			if waitInfo.StopReason != store.StopUserCanceled ||
				waitInfo.StopActor != "daemon" ||
				waitInfo.StopDetail != "daemon stopped by user" {
				t.Fatalf("sWait stop attribution = (%q, %q, %q), want (user_canceled, daemon, daemon stopped by user)",
					waitInfo.StopReason, waitInfo.StopActor, waitInfo.StopDetail)
			}
			crashInfo, err := m2.StoredStatus(ctx, sCrash.ID)
			if err != nil {
				t.Fatalf("StoredStatus(sCrash) error = %v", err)
			}
			if crashInfo.State != session.StateStopped {
				t.Fatalf("sCrash state after crash boot = %q, want stopped", crashInfo.State)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d2, sCrash.ID); len(rows) != 1 {
				t.Fatalf("sCrash wait rows after crash boot = %+v, want 1", rows)
			}
			// Operator stops an already-stopped waiting session before the pool opens.
			if err := m2.CancelStoppedSessionQuotaWaits(ctx, sOpWhileStopped.ID); err != nil {
				t.Fatalf("CancelStoppedSessionQuotaWaits(sOpWhileStopped) error = %v", err)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d2, sOpWhileStopped.ID); len(rows) != 0 {
				t.Fatalf("sOpWhileStopped wait rows after stopped-stop = %+v, want 0", rows)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d2, sAutoCont.ID); len(rows) != 0 {
				t.Fatalf("continue row survived auto_continue=false non-restart shutdown: %+v", rows)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d2, sAutoRep.ID); len(rows) != 1 {
				t.Fatalf("replay row lost on auto_continue=false non-restart shutdown: %+v", rows)
			}
			if _, err := m2.CancelQuotaWait(ctx, sAutoRep.ID); err != nil {
				t.Fatal(err)
			}
			if err := d2.Shutdown(ctx); err != nil {
				t.Fatalf("d2.Shutdown(non-restart) error = %v", err)
			}

			// Daemon 3 boots with auto_continue=true while pool is waiting -> no eager launch, then pool opens ->
			// sWait and sCrash resume.
			setHomeRestartAutoContinue(t, home, true)
			d3 := reloadAndBootQuotaWaitDaemon(t, ctx, home, clock, nil)
			registerDaemonCleanup(t, d3)
			if _, err := d3.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("d3 Poll(waiting) error = %v", err)
			}
			if got := upstream.Hits("/v1/messages"); got != hitsAfterD1 {
				t.Fatalf("d3 launched provider while waiting: hits=%d want=%d", got, hitsAfterD1)
			}
			m3 := d3.sessions.(*session.Manager)
			if _, live := m3.Get(sWait.ID); live {
				t.Fatal("sWait eagerly reopened while pool was waiting")
			}
			if _, live := m3.Get(sCrash.ID); live {
				t.Fatal("sCrash eagerly reopened while pool was waiting")
			}

			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			clock.Advance(time.Hour)
			if _, err := d3.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("d3 Poll(open) error = %v", err)
			}
			waitForQuotaRestartCompletion(
				t,
				ctx,
				d3,
				m3,
				"sWait and sCrash resume after non-restart daemon shutdown and crash",
				15*time.Second,
				quotaRestartTarget{label: "sWait", sessionID: sWait.ID, wantText: "completed after daemon stop"},
				quotaRestartTarget{label: "sCrash", sessionID: sCrash.ID, wantText: "completed after daemon stop"},
			)
			if got := upstream.Hits("/v1/messages"); got != hitsAfterD1+2 {
				t.Fatalf("hits after reopen = %d, want %d (only sWait and sCrash)", got, hitsAfterD1+2)
			}
			for _, pair := range []struct {
				label string
				id    string
			}{
				{"sOpStopped", sOpStopped.ID},
				{"sOpDuringShutdown", sOpDuringShutdown.ID},
				{"sOpWhileStopped", sOpWhileStopped.ID},
			} {
				if _, live := m3.Get(pair.id); live {
					t.Fatalf("operator-stopped session %s resumed after pool opened", pair.label)
				}
			}
		},
	)
}

// Invariant: a delegated subagent waiting on quota stays open with waiting_for_quota/until, does not
// fail or wake the parent early, delivers one result on reopen, and cancels cleanly on parent stop.
// Owner: daemon subagent service and session quota wait (IT-007).
func TestProviderProxyQuotaWaitSubagentRealDaemon(t *testing.T) {
	t.Run(
		"Should keep delegated subagent waiting without early parent wake, deliver one result on reopen, and cancel on parent stop [IT-007]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it007",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Subagent quota wait test agent.",
				SteerOutcome:        "accepted",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "parent-hold",
						Match: acpmock.TurnMatch{UserTextContains: "parent-hold"},
						Steps: []acpmock.Step{
							{
								Kind:          acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlWaitForSteer},
							},
							{Kind: acpmock.StepKindAssistant, Text: "parent delegated"},
						},
					},
					{
						Name:  "child-work",
						Match: acpmock.TurnMatch{UserTextContains: "subagent-task"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "subagent finished after quota"}},
					},
					{
						Name:  "parent-wake",
						Match: acpmock.TurnMatch{TurnSource: acp.PromptTurnSourceSynthetic},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "parent received subagent result"},
						},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			reopens := start.Add(45 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(reopens),
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)
			parent, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}

			// Start an active parent turn (200), then flip proxy to 429 before delegating so the child hits quota refusal.
			hitsBeforeParent1 := upstream.Hits("/v1/messages")
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			parentCh, err := manager.Prompt(ctx, parent.ID, "parent-hold one")
			if err != nil {
				t.Fatal(err)
			}
			// Wait for the parent turn's proxy verification request to hit upstream with 200 before flipping
			// /v1/messages to 429; Prompt returns before acpmock-driver executes verifyProviderRoute.
			waitForConditionWithin(t, "parent turn active for delegation 1", 5*time.Second, func() bool {
				return parent.IsPrompting() && parent.CurrentTurnID() != "" &&
					upstream.Hits("/v1/messages") > hitsBeforeParent1
			})
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			caller := session.SubagentCaller{
				WorkspaceID: workspace.ID,
				SessionID:   parent.ID,
				TurnID:      parent.CurrentTurnID(),
				ToolCallID:  "tc-sub-1",
			}
			sub, err := d.SubagentService().Delegate(ctx, session.SubagentRequest{
				Caller: caller,
				Task:   "subagent-task one",
				Title:  "Quota Subagent",
				Target: session.SubagentTarget{Agent: reg.AgentName},
				Mode:   "async",
			})
			if err != nil {
				t.Fatalf("Delegate() error = %v", err)
			}
			waitForConditionWithin(t, "subagent enters waiting_for_quota", 10*time.Second, func() bool {
				st, stErr := d.SubagentService().Status(ctx, caller, sub.ID)
				return stErr == nil && st.WaitingForQuota && !store.IsSubagentStatusTerminal(st.Status)
			})
			stWaiting, err := d.SubagentService().Status(ctx, caller, sub.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stWaiting.QuotaWaitUntil == nil || !stWaiting.QuotaWaitUntil.Equal(reopens) {
				t.Fatalf("subagent QuotaWaitUntil = %v, want %v", stWaiting.QuotaWaitUntil, reopens)
			}
			if _, err := manager.SendPrompt(ctx, parent.ID, session.SendPromptOpts{
				Message: "finish parent turn",
				Mode:    session.BusyInputModeSteer,
				Caller:  session.PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			}); err != nil {
				t.Fatalf("SendPrompt(steer parent 1) error = %v", err)
			}
			drainPromptEvents(parentCh)

			stAfterParentTurn, err := d.SubagentService().Get(ctx, workspace.ID, sub.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !stAfterParentTurn.WaitingForQuota || store.IsSubagentStatusTerminal(stAfterParentTurn.Status) {
				t.Fatalf("subagent after parent turn = %+v, want open waiting_for_quota", stAfterParentTurn)
			}
			// Parent must not have received an early failure/wake.
			if quotaHasAgentText(quotaStoredEvents(t, ctx, manager, parent.ID), "parent received subagent result") {
				t.Fatal("parent received wake while subagent was waiting for quota")
			}

			// Reopen pool -> subagent resumes and delivers single completed result.
			clock.Advance(45 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if !t.Failed() {
					return
				}
				last, getErr := d.SubagentService().Get(testutil.Context(t), workspace.ID, sub.ID)
				var failure string
				if last.Error != nil {
					failure = *last.Error
				}
				t.Logf("subagent status=%q waiting=%t failure=%q read=%v provider requests=%d",
					last.Status, last.WaitingForQuota, failure, getErr, upstream.Hits("/v1/messages"))
			})
			waitForConditionWithin(t, "subagent completes after reopen", 10*time.Second, func() bool {
				st, stErr := d.SubagentService().Get(ctx, workspace.ID, sub.ID)
				return stErr == nil && st.Status == store.SubagentStatusCompleted && !st.WaitingForQuota
			})
			settled, err := d.SubagentService().Get(ctx, workspace.ID, sub.ID)
			if err != nil {
				t.Fatal(err)
			}
			if settled.Error != nil || settled.Result == nil || *settled.Result != "subagent finished after quota" {
				t.Fatalf("settled subagent = %+v, want the result of the replayed turn", settled)
			}
			waitForConditionWithin(t, "parent wake settles after subagent completion", 10*time.Second, func() bool {
				return !parent.IsPrompting() &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, manager, parent.ID), "parent received subagent result")
			})

			// Stopping the parent ends a quota-waiting subagent cleanly.
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(clock.Now().Add(time.Hour)),
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			hitsBeforeParent2 := upstream.Hits("/v1/messages")
			parentCh2, err := manager.Prompt(ctx, parent.ID, "parent-hold two")
			if err != nil {
				t.Fatal(err)
			}
			waitForConditionWithin(t, "parent turn active for delegation 2", 5*time.Second, func() bool {
				return parent.IsPrompting() && parent.CurrentTurnID() != "" &&
					upstream.Hits("/v1/messages") > hitsBeforeParent2
			})
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			caller2 := session.SubagentCaller{
				WorkspaceID: workspace.ID,
				SessionID:   parent.ID,
				TurnID:      parent.CurrentTurnID(),
				ToolCallID:  "tc-sub-2",
			}
			sub2, err := d.SubagentService().Delegate(ctx, session.SubagentRequest{
				Caller: caller2,
				Task:   "subagent-task two",
				Title:  "Quota Subagent Parent Stop",
				Target: session.SubagentTarget{Agent: reg.AgentName},
				Mode:   "async",
			})
			if err != nil {
				t.Fatal(err)
			}
			waitForConditionWithin(t, "second subagent enters waiting_for_quota", 10*time.Second, func() bool {
				st, stErr := d.SubagentService().Status(ctx, caller2, sub2.ID)
				return stErr == nil && st.WaitingForQuota
			})
			if _, err := manager.SendPrompt(ctx, parent.ID, session.SendPromptOpts{
				Message: "finish parent turn 2",
				Mode:    session.BusyInputModeSteer,
				Caller:  session.PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			}); err != nil {
				t.Fatalf("SendPrompt(steer parent 2) error = %v", err)
			}
			drainPromptEvents(parentCh2)
			if err := manager.Stop(ctx, parent.ID); err != nil {
				t.Fatalf("Stop(parent) error = %v", err)
			}
			waitForConditionWithin(t, "subagent canceled on parent stop", 10*time.Second, func() bool {
				row, getErr := d.SubagentService().Get(ctx, workspace.ID, sub2.ID)
				return getErr == nil && row.Status == store.SubagentStatusCanceled
			})
		},
	)
}

// Invariant: turning the proxy off mid-turn lets the active turn finish on the old route,
// and turning it off mid-wait releases waiting sessions onto the direct route with full thread continuity.
// Owner: daemon provider proxy toggle and session route replacement (IT-009).
func TestProviderProxyQuotaWaitProxyOffTransitions(t *testing.T) {
	t.Run(
		"Should finish active turn on old proxy route and release waiting session onto direct route when proxy turns off [IT-009]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			gateFile := filepath.Join(t.TempDir(), "allow-direct")
			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it009",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Proxy-off transition test agent.",
				ProvidersCapability: true,
				Turns: []acpmock.TurnFixture{
					{
						Name:  "mid-turn-work",
						Match: acpmock.TurnMatch{UserTextContains: "mid-turn-work"},
						Steps: []acpmock.Step{
							{Kind: acpmock.StepKindAssistant, Text: "started on proxy"},
							{
								Kind: acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{
									Action:  acpmock.DriverControlDelay,
									DelayMS: 200,
								},
							},
							{Kind: acpmock.StepKindAssistant, Text: "finished on proxy"},
						},
					},
					{
						Name:  "wait-then-direct",
						Match: acpmock.TurnMatch{UserTextContains: "wait-then-direct"},
						Steps: []acpmock.Step{
							{
								Kind: acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{
									Action:          acpmock.DriverControlFailPrompt,
									ErrorCode:       -32003,
									ErrorMessage:    "HTTP 429 rate limit exceeded",
									WhenPathMissing: gateFile,
								},
							},
							{Kind: acpmock.StepKindAssistant, Text: "completed direct after proxy off"},
						},
					},
				},
			})

			// IT-009 verifies returning to the direct route (US-006 EC-1), so direct native auth must be valid.
			cfg := seedQuotaWaitConfig(t, home, reg, func(c *compozyconfig.Config) {
				claude := c.Providers["claude"]
				claude.AuthStatusCmd = "true"
				c.Providers["claude"] = claude
			})
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)

			// Part A: proxy turned off mid-turn -> active turn completes on old proxy route.
			sActive, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := sActive.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("sActive initial ProviderRoute = %q, want proxy", got)
			}
			chActive, err := manager.Prompt(ctx, sActive.ID, "mid-turn-work")
			if err != nil {
				t.Fatal(err)
			}
			waitForConditionWithin(t, "mid-turn work started", 5*time.Second, func() bool {
				return sActive.IsPrompting()
			})
			disabled := false
			if _, err := d.providerUsage.proxy.Update(ctx, providerproxy.Patch{Enabled: &disabled}); err != nil {
				t.Fatalf("proxy.Update(enabled=false) error = %v", err)
			}
			activeEvs := drainPromptEvents(chActive)
			for _, ev := range activeEvs {
				if ev.Type == acp.EventTypeError {
					t.Fatalf("mid-turn proxy off aborted active turn: %v", ev.Error)
				}
			}
			if !quotaHasAgentText(quotaStoredEvents(t, ctx, manager, sActive.ID), "finished on proxy") {
				t.Fatal("active turn did not finish after proxy turned off mid-turn")
			}

			// Part B: proxy turned off mid-wait -> waiting session releases onto direct route cleanly.
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(start.Add(time.Hour)),
			})
			connectQuotaProxy(t, ctx, d, upstream)

			sWait, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chWait, err := manager.Prompt(ctx, sWait.ID, "wait-then-direct")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chWait)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sWait.ID); len(rows) != 1 {
				t.Fatalf("sWait pending rows = %+v, want 1", rows)
			}

			recordsBeforeDirect, err := acpmock.ReadDiagnostics(reg.DiagnosticsPath)
			if err != nil {
				t.Fatalf("ReadDiagnostics(before direct) error = %v", err)
			}
			providersSetBeforeDirect := 0
			for _, rec := range recordsBeforeDirect {
				if rec.ProtocolMethod == "providers/set" {
					providersSetBeforeDirect++
				}
			}
			if providersSetBeforeDirect == 0 {
				t.Fatal("expected providers/set diagnostic for routed sessions before proxy turned off")
			}

			if err := os.WriteFile(gateFile, []byte("ok"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := d.providerUsage.proxy.Update(ctx, providerproxy.Patch{Enabled: &disabled}); err != nil {
				t.Fatalf("proxy.Update(enabled=false mid-wait) error = %v", err)
			}
			waitForConditionWithin(t, "sWait completes on direct route", 10*time.Second, func() bool {
				return !sWait.IsPrompting() &&
					len(pendingQuotaWaitsForDaemon(t, ctx, d, sWait.ID)) == 0 &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, manager, sWait.ID), "completed direct after proxy off")
			})
			if got := sWait.Info().ProviderRoute; got != session.ProviderRouteDirect {
				t.Fatalf("sWait ProviderRoute after proxy off = %q, want %q", got, session.ProviderRouteDirect)
			}
			// Verify direct reload completed without sending providers/set (no stale bridge address or token).
			records, err := acpmock.ReadDiagnostics(reg.DiagnosticsPath)
			if err != nil {
				t.Fatalf("ReadDiagnostics() error = %v", err)
			}
			providersSetAfterDirect := 0
			for _, rec := range records {
				if rec.ProtocolMethod == "providers/set" {
					providersSetAfterDirect++
				}
			}
			if providersSetAfterDirect != providersSetBeforeDirect {
				t.Fatalf(
					"providers/set diagnostics after direct reload = %d, want %d",
					providersSetAfterDirect,
					providersSetBeforeDirect,
				)
			}
		},
	)
}

// Invariant: loop runs, automation act turns, and internal role sessions never create quota wait rows,
// while an agent with fallback disabled waits on the pool after acceptance.
// Owner: session quota refusal decision table and daemon config wiring (IT-011).
func TestProviderProxyQuotaWaitExclusionsAndFallbackChain(t *testing.T) {
	t.Run(
		"Should retain proxy waits with limit fallback off and exclude managed turns [IT-011, IT-016]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it011",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Exclusion and fallback chain test agent.",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "any-work",
						Match: acpmock.TurnMatch{UserTextContains: "work"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "fallback user turn done"}},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, func(c *compozyconfig.Config) {
				c.Session.ProviderFallback.OnLimit = false
				c.Agents.Overrides = map[string]compozyconfig.AgentOverride{
					reg.AgentName: {
						FallbackChain: []compozyconfig.RoleFallback{{Provider: "codex", Model: "gpt-5"}},
					},
				}
			})
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			reopens := start.Add(30 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(reopens),
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)

			// (a) Internal role session creates NO quota wait row.
			sInternal, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
				Lineage: &store.SessionLineage{SpawnRole: session.SpawnRoleAutoTitle},
			})
			if err != nil {
				t.Fatal(err)
			}
			chInt, err := manager.Prompt(ctx, sInternal.ID, "internal work")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chInt)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sInternal.ID); len(rows) != 0 {
				t.Fatalf("internal role session created quota wait rows: %+v", rows)
			}

			// (b) Loop run creates NO quota wait row and receives pool ReopensAt on RetryAt.
			sLoop, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chLoop, err := manager.Prompt(session.WithManagedRun(ctx, "loop-run-it011"), sLoop.ID, "loop work")
			if err != nil {
				t.Fatal(err)
			}
			loopEvs := drainPromptEvents(chLoop)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sLoop.ID); len(rows) != 0 {
				t.Fatalf("loop run created quota wait rows: %+v", rows)
			}
			sawRetryAt := false
			for _, ev := range loopEvs {
				if ev.Type == acp.EventTypeError && ev.ProviderError != nil &&
					ev.ProviderError.RetryAt != nil && ev.ProviderError.RetryAt.Equal(reopens) {
					sawRetryAt = true
				}
			}
			if !sawRetryAt {
				t.Fatalf("loop run rate limit event did not carry pool ReopensAt %v", reopens)
			}

			// (c) Automation act turn creates NO quota wait row.
			sAct, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			runStore, ok := d.registry.(automationpkg.RunStore)
			if !ok {
				t.Fatal("daemon registry does not implement automation.RunStore")
			}
			if _, err := runStore.CreateRun(ctx, automationpkg.Run{
				ID:        "act-run-it011",
				JobID:     "job-it011",
				ProfileID: store.DefaultProfileID,
				SessionID: sAct.ID,
				Status:    automationpkg.RunRunning,
				Attempt:   1,
				StartedAt: new(start),
			}); err != nil {
				t.Fatalf("CreateRun() error = %v", err)
			}
			manager.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
			hitsBeforeAct := upstream.Hits("/v1/messages")
			actEntry, err := manager.EnqueueAutomationAct(ctx, sAct.ID, "act-run-it011", "act work")
			if err != nil {
				t.Fatalf("EnqueueAutomationAct() error = %v", err)
			}
			actDeadline := time.NewTimer(testutil.Scaled(t, 10*time.Second))
			actTicker := time.NewTicker(10 * time.Millisecond)
			for {
				if upstream.Hits("/v1/messages") > hitsBeforeAct && !sAct.IsPrompting() {
					break
				}
				select {
				case <-actDeadline.C:
					actDeadline.Stop()
					actTicker.Stop()
					var (
						entryStatus, entryErrSummary string
						entryLookupErr               error
					)
					if qStore, qOK := d.registry.(store.SessionInputQueueStore); qOK {
						gotEntry, getErr := qStore.GetSessionInputQueueEntry(ctx, sAct.ID, actEntry.ID)
						entryStatus = gotEntry.Status
						entryErrSummary = gotEntry.FailureSummary
						entryLookupErr = getErr
					}
					var (
						runStatus automationpkg.RunStatus
						runErrMsg string
						runGetErr error
					)
					if getter, gOK := d.registry.(interface {
						GetRun(context.Context, string) (automationpkg.Run, error)
					}); gOK {
						gotRun, getErr := getter.GetRun(ctx, "act-run-it011")
						runStatus = gotRun.Status
						runErrMsg = gotRun.Error
						runGetErr = getErr
					}
					t.Fatalf(
						"timed out waiting for automation act turn ran and settled without quota wait: "+
							"hits=%d (before=%d) prompting=%t entry_id=%q entry_status=%q entry_err=%q "+
							"(lookup_err=%v) run_status=%q run_err=%q (run_get_err=%v) pending_waits=%d",
						upstream.Hits("/v1/messages"), hitsBeforeAct, sAct.IsPrompting(),
						actEntry.ID, entryStatus, entryErrSummary, entryLookupErr,
						runStatus, runErrMsg, runGetErr,
						len(pendingQuotaWaitsForDaemon(t, ctx, d, sAct.ID)),
					)
				case <-actTicker.C:
				}
			}
			actDeadline.Stop()
			actTicker.Stop()
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sAct.ID); len(rows) != 0 {
				t.Fatalf("automation act created quota wait rows: %+v", rows)
			}

			// (d) Running user session whose agent has fallback_chain DOES wait on pool after acceptance and finishes on reopen.
			sUser, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			chUser, err := manager.Prompt(ctx, sUser.ID, "fallback user work")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chUser)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sUser.ID); len(rows) != 1 {
				t.Fatalf("fallback_chain user session pending rows = %+v, want 1", rows)
			}

			clock.Advance(30 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			waitForConditionWithin(t, "fallback_chain user session completes on reopen", 10*time.Second, func() bool {
				return !sUser.IsPrompting() &&
					len(pendingQuotaWaitsForDaemon(t, ctx, d, sUser.ID)) == 0 &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, manager, sUser.ID), "fallback user turn done")
			})
		},
	)
}

// Invariant: a quota-waiting subagent survives a real daemon restart and delivers one result on reopen,
// and a spawned worker's TTL is paused by spawn reaper during quota wait and shifted forward on resume.
// Owner: daemon restart recovery, subagent service, and spawn reaper (IT-013).
func TestProviderProxyQuotaWaitSubagentRestartAndWorkerTTL(t *testing.T) {
	t.Run(
		"Should keep subagent open across real daemon restart and pause/shift spawned worker TTL during wait [IT-013]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it013",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Subagent restart and worker TTL test agent.",
				SteerOutcome:        "accepted",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "parent-hold",
						Match: acpmock.TurnMatch{UserTextContains: "parent-hold"},
						Steps: []acpmock.Step{
							{
								Kind:          acpmock.StepKindDriverControl,
								DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlWaitForSteer},
							},
							{Kind: acpmock.StepKindAssistant, Text: "parent delegated"},
						},
					},
					{
						Name:  "subagent-restart-work",
						Match: acpmock.TurnMatch{UserTextContains: "sub-restart"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "subagent survived restart"}},
					},
					{
						Name:  "worker-ttl-work",
						Match: acpmock.TurnMatch{UserTextContains: "worker-ttl"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "worker survived ttl"}},
					},
					{
						Name:  "parent-wake",
						Match: acpmock.TurnMatch{TurnSource: acp.PromptTurnSourceSynthetic},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "parent ack"}},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			upstream := proxytest.New(t)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(start.Add(time.Hour)),
			})

			// Daemon 1: delegate subagent that enters quota wait, then restart daemon.
			d1 := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			d1Stopped := false
			t.Cleanup(func() {
				if !d1Stopped {
					if err := d1.Shutdown(testutil.Context(t)); err != nil {
						t.Error(err)
					}
				}
			})
			connectQuotaProxy(t, ctx, d1, upstream)
			workspace := resolveDaemonWorkspace(t, d1.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			m1 := d1.sessions.(*session.Manager)

			parent, err := m1.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			hitsBeforeParent := upstream.Hits("/v1/messages")
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			parentCh, err := m1.Prompt(ctx, parent.ID, "parent-hold restart")
			if err != nil {
				t.Fatal(err)
			}
			// Wait for the parent turn's proxy verification request to hit upstream with 200 before flipping
			// /v1/messages to 429; Prompt returns before acpmock-driver executes verifyProviderRoute, so
			// flipping earlier turns the parent turn itself into a 429 refusal.
			waitForConditionWithin(t, "parent turn active for restart delegation", 5*time.Second, func() bool {
				return parent.IsPrompting() && parent.CurrentTurnID() != "" &&
					upstream.Hits("/v1/messages") > hitsBeforeParent
			})
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			caller := session.SubagentCaller{
				WorkspaceID: workspace.ID, SessionID: parent.ID, TurnID: parent.CurrentTurnID(), ToolCallID: "tc-1",
			}
			sub, err := d1.SubagentService().Delegate(ctx, session.SubagentRequest{
				Caller: caller,
				Task:   "sub-restart work",
				Title:  "Restart Subagent",
				Target: session.SubagentTarget{Agent: reg.AgentName},
				Mode:   "async",
			})
			if err != nil {
				t.Fatal(err)
			}
			if store.IsSubagentStatusTerminal(sub.Status) {
				t.Fatalf("Delegate() returned terminal subagent before quota wait: %+v", sub)
			}
			var (
				lastSubStatus session.Subagent
				lastSubErr    error
			)
			waitDeadline := time.NewTimer(testutil.Scaled(t, 10*time.Second))
			waitTicker := time.NewTicker(10 * time.Millisecond)
			for {
				lastSubStatus, lastSubErr = d1.SubagentService().Status(ctx, caller, sub.ID)
				if lastSubErr == nil && lastSubStatus.WaitingForQuota {
					break
				}
				select {
				case <-waitDeadline.C:
					waitDeadline.Stop()
					waitTicker.Stop()
					gotRow, gotErr := d1.SubagentService().Get(ctx, workspace.ID, sub.ID)
					childWaits := 0
					if gotRow.ChildSessionID != nil {
						childWaits = len(pendingQuotaWaitsForDaemon(t, ctx, d1, *gotRow.ChildSessionID))
					} else if sub.ChildSessionID != nil {
						childWaits = len(pendingQuotaWaitsForDaemon(t, ctx, d1, *sub.ChildSessionID))
					}
					t.Fatalf(
						"timed out waiting for subagent enters waiting_for_quota before restart: "+
							"last_status=%+v last_err=%v get=(%+v, %v) parent_prompting=%t parent_turn=%q hits=%d child_waits=%d",
						lastSubStatus, lastSubErr, gotRow, gotErr,
						parent.IsPrompting(), parent.CurrentTurnID(),
						upstream.Hits("/v1/messages"), childWaits,
					)
				case <-waitTicker.C:
				}
			}
			waitDeadline.Stop()
			waitTicker.Stop()
			if _, err := m1.SendPrompt(ctx, parent.ID, session.SendPromptOpts{
				Message: "finish parent turn",
				Mode:    session.BusyInputModeSteer,
				Caller:  session.PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			}); err != nil {
				t.Fatalf("SendPrompt(steer parent) error = %v", err)
			}
			drainPromptEvents(parentCh)

			d1Stopped = true
			shutdownQuotaWaitDaemonForRestart(t, ctx, d1, "d1")

			// Daemon 2: subagent stays open while pool is still waiting, then completes once on reopen.
			d2 := reloadAndBootQuotaWaitDaemon(t, ctx, home, clock, nil)
			t.Cleanup(func() {
				if err := d2.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			subAfterBoot, err := d2.SubagentService().Get(ctx, workspace.ID, sub.ID)
			if err != nil {
				t.Fatal(err)
			}
			if store.IsSubagentStatusTerminal(subAfterBoot.Status) {
				t.Fatalf("subagent was prematurely finalized across restart: %+v", subAfterBoot)
			}

			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			clock.Advance(time.Hour)
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			waitForConditionWithin(
				t,
				"subagent completes after daemon restart and reopen",
				15*time.Second,
				func() bool {
					row, getErr := d2.SubagentService().Get(ctx, workspace.ID, sub.ID)
					return getErr == nil && row.Status == store.SubagentStatusCompleted
				},
			)

			// Part B: spawned worker TTL is skipped by spawnReaper during quota wait and shifted forward on resume.
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(clock.Now().Add(time.Hour)),
			})
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			m2 := d2.sessions.(*session.Manager)
			liveParent, err := m2.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatal(err)
			}
			worker, err := m2.Spawn(ctx, &session.SpawnOpts{
				ParentSessionID: liveParent.ID,
				AgentName:       reg.AgentName,
				Workspace:       workspace.ID,
				TTL:             10 * time.Minute,
			})
			if err != nil {
				t.Fatalf("Spawn() error = %v", err)
			}
			origTTL := *worker.Meta().Lineage.TTLExpiresAt
			chW, err := m2.Prompt(ctx, worker.ID, "worker-ttl job")
			if err != nil {
				t.Fatal(err)
			}
			_ = drainPromptEvents(chW)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d2, worker.ID); len(rows) != 1 {
				t.Fatalf("worker pending waits = %+v, want 1", rows)
			}

			// Advance 30m past original 10m TTL and run spawnReaper.Sweep -> must NOT reap waiting worker.
			clock.Advance(30 * time.Minute)
			report, err := d2.spawnReaper.Sweep(ctx)
			if err != nil {
				t.Fatalf("spawnReaper.Sweep() error = %v", err)
			}
			if report.Reaped != 0 {
				t.Fatalf("spawnReaper reaped quota-waiting worker: %+v", report)
			}
			if _, stillLive := m2.Get(worker.ID); !stillLive {
				t.Fatal("worker was stopped despite waiting for quota")
			}

			// Reopen pool -> worker resumes with shifted TTL and finishes cleanly.
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d2.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			waitForConditionWithin(t, "worker resumes with shifted TTL and completes", 10*time.Second, func() bool {
				return !worker.IsPrompting() &&
					len(pendingQuotaWaitsForDaemon(t, ctx, d2, worker.ID)) == 0 &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, m2, worker.ID), "worker survived ttl")
			})
			shiftedTTL := worker.Meta().Lineage.TTLExpiresAt
			if shiftedTTL == nil || !shiftedTTL.After(origTTL) {
				t.Fatalf("worker TTL was not shifted forward: got %v, orig %v", shiftedTTL, origTTL)
			}
		},
	)
}

// Invariant: when ten sessions wait on a pool and the pool briefly opens for one account that immediately
// closes on the first request, only the permitted probe sends a request to the proxy; the other nine stay waiting.
// Owner: daemon provider proxy poller, session quota release gate, and permit fencing (IT-014).
func TestProviderProxyQuotaWaitTenSessionPermitFence(t *testing.T) {
	t.Run(
		"Should allow only the permitted probe to hit proxy when ten sessions wait and account closes on first request [IT-014]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it014",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Ten session permit fence agent.",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "task",
						Match: acpmock.TurnMatch{UserTextContains: "ten-task"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "ok"}},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(start.Add(time.Hour)),
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)

			const sessionCount = 10
			sessions := make([]*session.Session, sessionCount)
			for i := range sessionCount {
				s, err := manager.Create(ctx, &session.CreateOpts{
					AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
				})
				if err != nil {
					t.Fatalf("Create(%d) error = %v", i, err)
				}
				sessions[i] = s
				ch, err := manager.Prompt(ctx, s.ID, fmt.Sprintf("ten-task-%d", i))
				if err != nil {
					t.Fatalf("Prompt(%d) error = %v", i, err)
				}
				_ = drainPromptEvents(ch)
				clock.Advance(time.Second)
			}

			if got := upstream.Hits("/v1/messages"); got != sessionCount {
				t.Fatalf("initial /v1/messages hits = %d, want %d", got, sessionCount)
			}
			for i, s := range sessions {
				if rows := pendingQuotaWaitsForDaemon(t, ctx, d, s.ID); len(rows) != 1 {
					t.Fatalf("session %d pending waits = %+v, want 1", i, rows)
				}
			}

			// Open pool while /v1/messages returns 429 (one account closes immediately on the first request).
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   openClaudeCredentialsJSON,
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(open) error = %v", err)
			}

			// Wait for the probe (sessions[0]) to hit /v1/messages once and settle.
			waitForConditionWithin(t, "probe hits proxy once and settles", 10*time.Second, func() bool {
				return upstream.Hits("/v1/messages") >= sessionCount+1 && !sessions[0].IsPrompting()
			})

			// Pool closes again on proxy; verify ONLY the 1 permitted probe hit /v1/messages and sessions[1..9] stayed waiting.
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(clock.Now().Add(time.Hour)),
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatal(err)
			}

			if got := upstream.Hits("/v1/messages"); got != sessionCount+1 {
				t.Fatalf("proxy /v1/messages hits = %d, want %d (only 1 permitted probe)", got, sessionCount+1)
			}
			for i := 1; i < sessionCount; i++ {
				if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sessions[i].ID); len(rows) != 1 {
					t.Fatalf("session %d did not remain waiting: %+v", i, rows)
				}
			}
		},
	)
}

// Invariant: automatic account recheck verifies a quota-blocked account only after the usage decoder
// observes open provider quota, immediately polls the pool, and resumes waiting sessions through S6;
// disabling recheck_accounts stops automatic checks while keeping operator-only manual recheck working.
// Owner: daemon provider proxy wiring, usage decoder, recheck API, and S6 quota wait resume (IT-008).
func TestProviderProxyAccountRecheckResumesWaitingSession(t *testing.T) {
	t.Run(
		"Should verify recovered quota via decoder, poll immediately, and resume waiting sessions on auto and manual recheck [IT-008]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newDaemonQuotaClock(start)

			reg := registerQuotaMockAgent(t, home, acpmock.AgentFixture{
				Name:                "claude-it008",
				Provider:            "claude",
				Permissions:         "approve-all",
				Prompt:              "Account recheck resume agent.",
				ProvidersCapability: true,
				ProxyVerifyPath:     "/v1/messages",
				Turns: []acpmock.TurnFixture{
					{
						Name:  "auto-task",
						Match: acpmock.TurnMatch{UserTextContains: "wait-auto-recheck"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "resumed by auto recheck"}},
					},
					{
						Name:  "manual-task",
						Match: acpmock.TurnMatch{UserTextContains: "wait-manual-recheck"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "resumed by manual recheck"}},
					},
				},
			})

			cfg := seedQuotaWaitConfig(t, home, reg, nil)
			d := bootQuotaWaitDaemon(t, ctx, home, &cfg, clock)
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			returnAt := start.Add(20 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(returnAt),
			})
			upstream.Set("/v8/management/requests/api-call", proxytest.Response{
				Status: 200,
				Body:   `{"status_code":200,"body":"{\"five_hour\":{\"utilization\":100}}"}`,
			})
			upstream.SetHandler("/v8/management/credentials/verify", func(_ *http.Request) proxytest.Response {
				upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
				upstream.Set("/v8/management/credentials", proxytest.Response{
					Status: 200,
					Body:   openClaudeCredentialsJSON,
				})
				return proxytest.Response{Status: 200, Body: `{"success":true}`}
			})
			connectQuotaProxy(t, ctx, d, upstream)

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)

			// 1. Session enters S6 quota wait on the blocked Claude account.
			sAuto, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatalf("Create(auto) error = %v", err)
			}
			chAuto, err := manager.Prompt(ctx, sAuto.ID, "wait-auto-recheck")
			if err != nil {
				t.Fatalf("Prompt(auto) error = %v", err)
			}
			_ = drainPromptEvents(chAuto)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sAuto.ID); len(rows) != 1 {
				t.Fatalf("pending waits = %+v, want 1", rows)
			}

			// 2. At +15m, provider still reports 100% -> decoder denies verify; session stays waiting.
			clock.Advance(15 * time.Minute)
			d.providerUsage.proxy.Wake()
			waitForConditionWithin(t, "periodic usage check observes 100%", 5*time.Second, func() bool {
				m, ok := d.providerUsage.UsageMetrics()["provider_proxy_recheck_total"].(map[string]uint64)
				return ok && upstream.Hits("/v8/management/requests/api-call") >= 1 && m["not_ready"] >= 1
			})
			if got := upstream.Hits("/v8/management/credentials/verify"); got != 0 {
				t.Fatalf("verify hits while exhausted = %d, want 0", got)
			}
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sAuto.ID); len(rows) != 1 {
				t.Fatalf("session resumed while exhausted: %+v", rows)
			}

			// 3. At +20m (expected return time), provider reports 20% -> auto recheck verifies once,
			// polls immediately, and S6 resumes the waiting session.
			upstream.Set("/v8/management/requests/api-call", proxytest.Response{
				Status: 200,
				Body:   `{"status_code":200,"body":"{\"five_hour\":{\"utilization\":20}}"}`,
			})
			clock.Advance(5 * time.Minute)
			d.providerUsage.proxy.Wake()

			waitForConditionWithin(t, "waiting session resumes after auto recheck", 10*time.Second, func() bool {
				return !sAuto.IsPrompting() &&
					len(pendingQuotaWaitsForDaemon(t, ctx, d, sAuto.ID)) == 0 &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, manager, sAuto.ID), "resumed by auto recheck")
			})
			if got := upstream.Hits("/v8/management/credentials/verify"); got != 1 {
				t.Fatalf("verify hits after auto recovery = %d, want 1", got)
			}
			if got := upstream.Hits("/v8/management/routing/cooldown/reset"); got != 0 {
				t.Fatalf("cooldown reset hits = %d, want 0", got)
			}
			metrics, ok := d.providerUsage.UsageMetrics()["provider_proxy_recheck_total"].(map[string]uint64)
			if !ok || metrics["success"] != 1 || metrics["not_ready"] != 1 {
				t.Fatalf("provider_proxy_recheck_total = %#v, want success=1 not_ready=1", metrics)
			}

			// 4. Turn off automatic rechecks; verify manual operator API recheck still resumes a waiting session
			// while agent callers are rejected with 403 provider_proxy_operator_only.
			disabled := false
			if _, err := d.providerUsage.proxy.Update(
				ctx,
				providerproxy.Patch{RecheckAccounts: &disabled},
			); err != nil {
				t.Fatalf("Update(recheck_accounts=false) error = %v", err)
			}
			nextReturn := clock.Now().Add(10 * time.Minute)
			upstream.Set("/v1/messages", proxytest.Response{Status: 429, Body: `{"error":"rate_limit"}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   waitingClaudeCredentialsJSON(nextReturn),
			})
			if _, err := d.providerUsage.proxy.Poll(ctx); err != nil {
				t.Fatalf("Poll(waiting) error = %v", err)
			}

			sManual, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: reg.AgentName, Workspace: workspace.ID, Type: session.SessionTypeUser,
			})
			if err != nil {
				t.Fatalf("Create(manual) error = %v", err)
			}
			chManual, err := manager.Prompt(ctx, sManual.ID, "wait-manual-recheck")
			if err != nil {
				t.Fatalf("Prompt(manual) error = %v", err)
			}
			_ = drainPromptEvents(chManual)
			if rows := pendingQuotaWaitsForDaemon(t, ctx, d, sManual.ID); len(rows) != 1 {
				t.Fatalf("manual test pending waits = %+v, want 1", rows)
			}

			// Advance past returnAt + 15m -> wait for a poll cycle and verify automatic recheck stays off.
			beforeAutoHits := upstream.Hits("/v8/management/requests/api-call")
			beforeCredHits := upstream.Hits("/v8/management/credentials")
			clock.Advance(20 * time.Minute)
			d.providerUsage.proxy.Wake()
			waitForConditionWithin(t, "poll runs while automatic recheck stays off", 5*time.Second, func() bool {
				return upstream.Hits("/v8/management/credentials") > beforeCredHits
			})
			if upstream.Hits("/v8/management/credentials/verify") != 1 ||
				upstream.Hits("/v8/management/requests/api-call") != beforeAutoHits {
				t.Fatalf("automatic recheck ran while disabled")
			}

			accountID := d.providerUsage.proxy.Accounts(providerproxy.ProviderClaude)[0].ID
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{ProviderProxy: d.providerUsage.proxy})
			router := gin.New()
			router.POST("/api/provider-proxy/accounts/:account_id/recheck", handlers.RecheckProviderProxyAccount)

			// Agent caller is denied.
			recAgent := httptest.NewRecorder()
			reqAgent := httptest.NewRequestWithContext(
				ctx,
				http.MethodPost,
				"/api/provider-proxy/accounts/"+accountID+"/recheck",
				http.NoBody,
			)
			reqAgent.Header.Set(agentidentity.HeaderSessionID, sManual.ID)
			router.ServeHTTP(recAgent, reqAgent)
			if recAgent.Code != http.StatusForbidden {
				t.Fatalf("agent recheck status = %d body = %s, want 403", recAgent.Code, recAgent.Body.String())
			}
			var denied contract.ErrorPayload
			if err := json.Unmarshal(recAgent.Body.Bytes(), &denied); err != nil {
				t.Fatal(err)
			}
			if denied.Code != contract.CodeProviderProxyOperatorOnly {
				t.Fatalf("agent error code = %q, want %q", denied.Code, contract.CodeProviderProxyOperatorOnly)
			}

			// Local operator manual recheck succeeds, polls immediately, and S6 resumes sManual.
			recOp := httptest.NewRecorder()
			reqOp := httptest.NewRequestWithContext(
				ctx,
				http.MethodPost,
				"/api/provider-proxy/accounts/"+accountID+"/recheck",
				http.NoBody,
			)
			router.ServeHTTP(recOp, reqOp)
			if recOp.Code != http.StatusOK {
				t.Fatalf("operator recheck status = %d body = %s, want 200", recOp.Code, recOp.Body.String())
			}
			waitForConditionWithin(t, "waiting session resumes after manual recheck", 10*time.Second, func() bool {
				return !sManual.IsPrompting() &&
					len(pendingQuotaWaitsForDaemon(t, ctx, d, sManual.ID)) == 0 &&
					quotaHasAgentText(quotaStoredEvents(t, ctx, manager, sManual.ID), "resumed by manual recheck")
			})
			if got := upstream.Hits("/v8/management/credentials/verify"); got != 2 {
				t.Fatalf("verify hits after manual recheck = %d, want 2", got)
			}
		},
	)
}

// IT-016. Rotation and Swarm members inherit the original runtime while the instance shows the reserve.
func TestQuotaWaitRuntimeInheritance(t *testing.T) {
	t.Parallel()
	original := &store.SessionRuntimeSelection{Provider: "claude", Model: "primary"}
	reserve := &store.SessionRuntimeSelection{Provider: "codex", Model: "reserve"}
	info := &session.Info{
		Provider:      reserve.Provider,
		Model:         reserve.Model,
		RuntimeStatus: session.RuntimeStatusReady,
		LimitFallback: &store.SessionLimitFallback{
			Original:    original,
			Selected:    reserve,
			Reason:      "provider_limit",
			ReturnState: "unknown",
		},
	}
	var instance contract.AgentInstancePayload
	projectInstanceMain(&instance, info)
	payload := core.SessionPayloadFromInfo(info, 1)
	if info.RequestedRuntime().Model != original.Model || payload.Runtime.Requested == nil ||
		payload.Runtime.Requested.Model != original.Model || payload.Runtime.Effective == nil ||
		payload.Runtime.Effective.Model != reserve.Model || payload.Runtime.Selected != nil {
		t.Fatalf("runtime = %+v", payload.Runtime)
	}
	if instance.LimitFallback == nil || payload.LimitFallback == nil ||
		instance.LimitFallback.From.Model != original.Model ||
		instance.LimitFallback.To.Model != reserve.Model ||
		instance.LimitFallback.Until != nil ||
		*instance.LimitFallback != *payload.LimitFallback {
		t.Fatalf("instance = %+v, session = %+v", instance.LimitFallback, payload.LimitFallback)
	}
}
