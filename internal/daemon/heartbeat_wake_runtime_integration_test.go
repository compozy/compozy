//go:build integration

package daemon

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	tools "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
	"github.com/kballard/go-shellquote"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTimerPolicyRuntimeGateIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should gate the heartbeat check when the resolved check-in limit exceeds daemon bounds", func(t *testing.T) {
		t.Parallel()
		limit := 10000
		fixture := timerPolicyBoundsFixture{checkIns: heartbeat.CheckInsPolicy{MaxToolCalls: &limit}}
		h := newHeartbeatSourceRuntime(t, true, false)
		h.env.policies = fixture
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil || target.Gate != "heartbeat_invalid" {
			t.Fatalf("timer gate = %q, %v, want heartbeat_invalid", target.Gate, err)
		}
	})
}

const fixtureEvidence = `[{"read_id":"thread","tool_id":"mcp__fixture__read","call_seq":1,"resource_ref":"thread:A","summary":"Last message from A","complete":true}]`

// heartbeatSourceRuntime exercises the real script runner, SQLite transactions,
// policy loader, check service and triage dispatcher. Only the provider is the
// existing deterministic ACP process fixture.
type heartbeatSourceRuntime struct {
	db                                *globaldb.GlobalDB
	manager                           *session.Manager
	env                               *instanceCheckEnvironment
	checks                            *heartbeat.CheckService
	instance                          agentinstance.Instance
	dir, requests, reply, diagnostics string
	clock                             atomic.Int64
	config                            heartbeat.CheckConfig
}

func newHeartbeatSourceRuntime(
	t *testing.T,
	approved, blocked bool,
	mainPermissions ...compozyconfig.PermissionMode,
) *heartbeatSourceRuntime {
	t.Helper()
	h := &heartbeatSourceRuntime{db: openDaemonTestGlobalDB(t)}
	h.clock.Store(time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC).UnixNano())
	home := testHomePaths(t)
	fixture := acpmock.Fixture{Version: 2, Agents: []acpmock.AgentFixture{
		{
			Name:        "source-agent",
			Provider:    acpmock.ProviderName,
			Permissions: "approve-all",
			Prompt:      "Review incoming items.",
			ConfigOptions: []acpmock.SessionConfigOptionFixture{
				{
					ID:       "mode",
					Name:     "Mode",
					Category: "mode",
					Current:  "read-only",
					Values:   []acpmock.SessionConfigOptionValueFixture{{Value: "read-only"}},
				},
			},
			Turns: []acpmock.TurnFixture{
				{
					Name:  "scheduled-briefing",
					Match: acpmock.TurnMatch{RawUserTextContains: `Return a JSON object with "summary"`},
					Steps: []acpmock.Step{
						{
							Kind: acpmock.StepKindAssistant,
							Text: `{"summary":{"title":"Calendar","body":"No meetings overlap today."}}`,
						},
					},
				},
				{
					Name:  "source-check",
					Match: acpmock.TurnMatch{RawUserTextContains: "Perform a proactive check."},
					Steps: []acpmock.Step{
						{
							Kind: acpmock.StepKindAssistant,
							Text: `{"proposals":[{"title":"Review source","body":"Inspect the new items.","item_keys":["source:s:1"],"action":"Prepare a response","fact":"The source has new items.","next_step":"act"}]}`,
						},
					},
				},
			},
		},
	}}
	fixture.Agents[0].Turns = append([]acpmock.TurnFixture{
		{
			Name: "proposal-evidence", Match: acpmock.TurnMatch{RawUserTextContains: "source:s:proposal-evidence"},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: `{"proposals":[
				{"title":"Unverified item","body":"No citation.","item_keys":[],"next_step":"act","fact":"An item changed.","action":"Write a report"},
				{"title":"Check this session","body":"Check the session.","item_keys":["source:s:1"]},
				{"title":"Draft reply","body":"Ana requested a quote.","item_keys":["source:s:2"],"next_step":"act","fact":"Ana requested a quote.","action":"Draft a quote","kind":"invented","confidence":"high"}
			]}`}},
		},
		{
			Name:  "verify-proposals",
			Match: acpmock.TurnMatch{RawUserTextContains: "do this check now with your read tools"},
			Steps: []acpmock.Step{
				{
					Kind: acpmock.StepKindAssistant,
					Text: `{"proposals":[{"title":"Check this session","body":"Check again.","item_keys":["source:s:1"],"next_step":"verify","fact":"The task is pending."}]}`,
				},
			},
		},
	}, fixture.Agents[0].Turns...)
	fixture.Agents[0].Turns = append(fixture.Agents[0].Turns,
		acpmock.TurnFixture{
			Name:  "read-preview",
			Match: acpmock.TurnMatch{RawUserTextContains: "Perform a read-only preview."},
			Steps: []acpmock.Step{
				{Kind: acpmock.StepKindAssistant, Text: `{"quiet":true,"read_evidence":` + fixtureEvidence + `}`},
			},
		},
		acpmock.TurnFixture{
			Name:  "verified-job",
			Match: acpmock.TurnMatch{RawUserTextContains: "Perform a scheduled check. Return exactly"},
			Steps: []acpmock.Step{
				{
					Kind: acpmock.StepKindAssistant,
					Text: `{"proposals":[{"title":"Follow up","body":"No reply","item_keys":["{{automation_event_key}}"],"fact":"No reply","action":"Draft a reminder","next_step":"act"}],"read_evidence":` + fixtureEvidence + `}`,
				},
			},
		})
	fixture.Agents[0].Turns = append(fixture.Agents[0].Turns, acpmock.TurnFixture{
		Name: "child-settle-wake", Match: acpmock.TurnMatch{TurnSource: acp.PromptTurnSourceSynthetic},
		Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Reviewed the child final report."}},
	})
	if blocked {
		fixture.Agents[0].Turns[3].Steps = []acpmock.Step{
			{
				Kind:          acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlBlockUntilCancel},
			},
		}
	}
	fixturePath := filepath.Join(home.HomeDir, "source-fixture.json")
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixturePath, data, 0600); err != nil {
		t.Fatal(err)
	}
	registered, err := acpmock.Register(
		home,
		acpmock.RegisterOptions{FixturePath: fixturePath, FixtureAgent: "source-agent"},
	)
	if err != nil {
		t.Fatal(err)
	}
	h.diagnostics = registered.DiagnosticsPath
	h.dir, err = filepath.EvalSymlinks(filepath.Dir(registered.AgentDefPath))
	if err != nil {
		t.Fatal(err)
	}
	def, err := compozyconfig.LoadAgentDefFile(registered.AgentDefPath)
	if err != nil {
		t.Fatal(err)
	}
	def.Kind = compozyconfig.AgentKindAlwaysOn
	cfg := compozyconfig.DefaultWithHome(home)
	cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig(registered.Command)
	cfg.Agents.Heartbeat.Sources.Timeout = 10 * time.Second
	agents := stubSessionCommandAgentResolver(
		func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) { return def, nil },
	)
	root := t.TempDir()
	if err := h.db.InsertWorkspace(
		t.Context(),
		workspacepkg.Workspace{
			ID:        "source-workspace",
			Name:      "source-workspace",
			RootDir:   root,
			CreatedAt: h.now(),
			UpdatedAt: h.now(),
		},
	); err != nil {
		t.Fatal(err)
	}
	resolver, err := workspacepkg.NewResolver(
		h.db,
		workspacepkg.WithHomePaths(home),
		workspacepkg.WithProfileConfigLoader(func(string, string) (compozyconfig.Config, error) { return cfg, nil }),
	)
	if err != nil {
		t.Fatal(err)
	}
	h.manager, err = session.NewManager(
		session.WithLifecycleContext(t.Context()),
		session.WithHomePaths(home),
		session.WithRuntimeMCPReader(runtimemcp.Reader{DigestKey: []byte("session-runtime-mcp-test-key")}),
		session.WithDriver(session.NewACPDriverAdapter(acp.New(acp.WithProviderPreStarter(providers.NewPreStarter())))),
		session.WithWorkspaceResolver(resolver),
		session.WithAgentResolver(agents),
		session.WithProfileNameResolver(nativeProfileReaderStub{}),
		session.WithSessionCatalog(h.db),
		session.WithSessionPromptAdmissionStore(h.db),
		session.WithSessionInputQueueStore(h.db),
		session.WithEventLedger(h.db),
		session.WithAttentionWorkspaceMuteReader(h.db),
		session.WithPromptAssembler(NewComposedAssembler()),
		session.WithLogger(discardLogger()),
		session.WithStore(
			func(ctx context.Context, owner store.SessionDBOwner, path string) (session.EventRecorder, error) {
				return sessiondb.OpenSessionDB(ctx, owner, path)
			},
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	authority, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
		Config: &cfg, Sessions: h.manager, WorkspaceResolver: resolver,
		ProfileNames: nativeProfileReaderStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.manager.SetMCPAuthorityResolver(authority)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		infos, err := h.manager.ListAll(ctx)
		if err != nil {
			t.Error(err)
		}
		for _, info := range infos {
			if info.State != session.StateStopped {
				if err := h.manager.Stop(ctx, info.ID); err != nil {
					t.Error(err)
				}
			}
		}
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	mainOpts := &session.CreateOpts{AgentName: def.Name, Workspace: "source-workspace"}
	if len(mainPermissions) > 0 {
		mainOpts.Permissions = mainPermissions[0]
	}
	main, err := h.manager.Create(t.Context(), mainOpts)
	if err != nil {
		t.Fatal(err)
	}
	h.instance, err = h.db.Instances().
		Adopt(t.Context(), agentinstance.Instance{ProfileID: main.ProfileID, AgentName: main.AgentName, WorkspaceID: "source-workspace", PermissionCeiling: "{}", CreatedByKind: "human"}, main.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.DB().
		ExecContext(t.Context(), "UPDATE agent_instances SET created_at=? WHERE id=?", store.FormatTimestamp(h.now().Add(-24*time.Hour)), h.instance.ID); err != nil {
		t.Fatal(err)
	}
	h.requests, h.reply = filepath.Join(h.dir, "requests.jsonl"), filepath.Join(h.dir, "reply.json")
	if err := os.Mkdir(filepath.Join(h.dir, "sources"), 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nrequest=$(cat)\nprintf '%s\\n' \"$request\" >> " + shellquote.Join(
		h.requests,
	) + "\nif [ -p " + shellquote.Join(
		filepath.Join(h.dir, "gate"),
	) + " ]; then cat " + shellquote.Join(
		filepath.Join(h.dir, "gate"),
	) + " >/dev/null; fi\ncat " + shellquote.Join(
		h.reply,
	) + "\n"
	if err := os.WriteFile(filepath.Join(h.dir, "sources", "poll"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	h.writePolicy(t, "{}")
	h.writeReply(t, source.Result{Items: []source.Item{}})
	if approved {
		h.approve(t)
	}
	h.env = &instanceCheckEnvironment{
		sourceConfig:      cfg.Agents.Heartbeat.Sources,
		sourceNow:         h.now,
		sourceMaxInterval: cfg.Agents.Heartbeat.MaxInterval,
		instances:         h.db.Instances(),
		sessions:          h.manager,
		definitions: instanceDefinitions{
			sourceDeclarations: &instanceSourceDeclarations{},
			workspaces:         resolver,
			profiles:           nativeProfileReaderStub{},
			sessions:           h.manager,
			agents:             agents,
			scriptsEnabled:     cfg.Agents.Heartbeat.Sources.ScriptsEnabled,
		},
	}
	h.config = heartbeat.CheckConfig{
		Enabled:       true,
		Interval:      time.Hour,
		MinInterval:   cfg.Agents.Heartbeat.MinInterval,
		MaxInterval:   24 * time.Hour,
		Retention:     24 * time.Hour,
		Timeout:       30 * time.Second,
		MaxConcurrent: 1,
		BatchSize:     2,
		Sources:       cfg.Agents.Heartbeat.Sources,
	}
	h.startChecks(t)
	return h
}
func (h *heartbeatSourceRuntime) now() time.Time { return time.Unix(0, h.clock.Load()).UTC() }
func (h *heartbeatSourceRuntime) startChecks(t *testing.T) {
	t.Helper()
	var err error
	h.checks, err = heartbeat.NewCheckService(
		t.Context(),
		h.db.Instances(),
		h.env,
		&session.TriageDispatcher{
			Manager:      h.manager,
			Reports:      h.db.InstanceReports(),
			MaxProposals: 2,
			StopTimeout:  time.Second,
		},
		h.config,
		h.now,
	)
	if err != nil {
		t.Fatal(err)
	}
	checks := h.checks
	t.Cleanup(func() {
		if err := checks.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if err := checks.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
}
func (h *heartbeatSourceRuntime) approve(t *testing.T) {
	t.Helper()
	_, hash, err := source.ReadScript(h.dir, "poll")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Instances().
		ApproveScript(t.Context(), h.instance.ProfileID, h.dir, "poll", hash, "cli", h.now()); err != nil {
		t.Fatal(err)
	}
}
func (h *heartbeatSourceRuntime) writePolicy(t *testing.T, params string) {
	t.Helper()
	body := "---\nversion: 1\nenabled: true\npreferences:\n  min_interval: 1h\ncontext:\n  include: []\n  sources:\n    - id: s\n      script: poll\n      with: " + params + "\n---\nInspect new source items.\n"
	if err := os.WriteFile(filepath.Join(h.dir, "HEARTBEAT.md"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func (h *heartbeatSourceRuntime) writeReply(t *testing.T, result source.Result) {
	t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.reply, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func (h *heartbeatSourceRuntime) states(t *testing.T) []heartbeat.SourceState {
	t.Helper()
	target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	states, err := h.db.Instances().
		SourceStates(t.Context(), h.instance.ID, target.Policy.Preferences.Context.Sources, true, h.now())
	if err != nil {
		t.Fatal(err)
	}
	return states
}
func (h *heartbeatSourceRuntime) inputs(t *testing.T) []source.Request {
	t.Helper()
	data, err := os.ReadFile(h.requests)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	// A live script can still be appending the final JSONL frame. Only the
	// newline publishes a complete request; malformed completed frames still fail.
	complete, _, found := bytes.CutLast(data, []byte("\n"))
	if !found {
		return nil
	}
	var out []source.Request
	for line := range strings.SplitSeq(string(complete), "\n") {
		var req source.Request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			t.Fatal(err)
		}
		out = append(out, req)
	}
	return out
}
func (h *heartbeatSourceRuntime) waitIdle(t *testing.T, events int) {
	t.Helper()
	waitForConditionWithin(t, "source check settled", 15*time.Second, func() bool {
		var count int
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_wake_events WHERE instance_id=?", h.instance.ID).
			Scan(&count); err != nil {
			t.Fatal(err)
		}
		inflight, err := h.db.Instances().Inflight(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return count == events && len(inflight) == 0 &&
			h.checks.SourceMetrics()["heartbeat_source_collections_inflight"] == 0
	})
}
func (h *heartbeatSourceRuntime) tick(t *testing.T, events int) {
	t.Helper()
	if err := h.checks.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(t, events)
}
func (h *heartbeatSourceRuntime) advance(t *testing.T) {
	t.Helper()
	wake, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	next, err := store.ParseTimestamp(wake.NextWakeAt)
	if err != nil {
		t.Fatal(err)
	}
	states := h.states(t)
	if states[0].NextPollAt.After(next) {
		next = states[0].NextPollAt
	}
	h.clock.Store(next.UnixNano())
}

// Invariant (IT-001/002/012): source pages are admitted once, cursor advancement
// follows successful checks, and source fences/provenance reach real triage sessions.
// Owning layer and canonical suite: daemon heartbeat wake runtime integration.
func TestHeartbeatSourceRuntime(t *testing.T) {
	for _, mode := range []string{"session_prompt_active", "heartbeat_invalid", "triage_failed"} {
		t.Run("Should restore timer cadence after post-poll "+mode, func(t *testing.T) {
			h := newHeartbeatSourceRuntime(t, true, false)
			env := &postPollHeartbeatEnvironment{instanceCheckEnvironment: h.env, mode: mode}
			checks, err := heartbeat.NewCheckService(
				t.Context(),
				h.db.Instances(),
				env,
				&session.TriageDispatcher{
					Manager:      h.manager,
					Reports:      h.db.InstanceReports(),
					MaxProposals: 2,
					StopTimeout:  time.Second,
				},
				h.config,
				h.now,
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := checks.Shutdown(context.Background()); err != nil {
					t.Error(err)
				}
			})
			if err := checks.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := checks.Tick(t.Context()); err != nil {
				t.Fatal(err)
			}
			want := store.FormatTimestamp(heartbeat.NextCheckTime(h.now(), time.Hour, h.instance.ID))
			waitForCondition(t, "post-poll schedule restored", func() bool {
				wake, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
				if err != nil {
					t.Fatal(err)
				}
				return wake.NextWakeAt == want
			})
			var reason string
			if err := h.db.DB().
				QueryRowContext(t.Context(), "SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id=? ORDER BY created_at DESC LIMIT 1", h.instance.ID).
				Scan(&reason); err != nil {
				t.Fatal(err)
			}
			if reason != mode {
				t.Fatalf("reason=%s want=%s", reason, mode)
			}
		})
	}

	// Invariant: list rows share policy parsing, while edits invalidate the next read.
	t.Run("Should reuse source declarations across list rows and refresh edits", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		resolver := &countingInstancePolicyResolver{AgentResolver: h.env.definitions.agents}
		h.env.definitions.agents = resolver
		for n := range 3 {
			instance := h.instance
			instance.AgentName = fmt.Sprintf("alias-%d", n)
			if _, _, err := h.db.Instances().AdmitCreate(t.Context(), instance, 10); err != nil {
				t.Fatal(err)
			}
		}
		api := core.AgentInstanceAPI{
			Store: h.db.Instances(),
			ReadPayload: func(ctx context.Context, instance agentinstance.Instance) (contract.AgentInstancePayload, error) {
				return h.env.definitions.instancePayload(ctx, instance, h.db.Instances())
			},
		}
		read := func(want string) {
			t.Helper()
			page, err := api.ListPage(t.Context(), agentinstance.ListQuery{
				ProfileID: h.instance.ProfileID, AllWorkspaces: true, Limit: 10,
			}, workspaceaccess.ActorRef{Operator: true})
			if err != nil || len(page.Instances) != 4 {
				t.Fatalf("page=%+v err=%v", page, err)
			}
			for i := range page.Instances {
				payload := &page.Instances[i]
				if len(payload.Sources) != 1 || payload.Sources[0].ID != want ||
					payload.Sources[0].Status != "pending_first_poll" {
					t.Fatalf("sources=%+v", payload.Sources)
				}
			}
		}
		read("s")
		read("s")
		if got := resolver.reads.Load(); got != 1 {
			t.Fatalf("policy reads=%d want=1", got)
		}
		path := filepath.Join(h.dir, "HEARTBEAT.md")
		body := "---\nversion: 1\nenabled: true\ncontext:\n  sources:\n    - id: edited\n      script: poll\n---\n"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		read("edited")
		if got := resolver.reads.Load(); got != 2 {
			t.Fatalf("policy reads after edit=%d want=2", got)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(body, "edited", "newest", 1)), 0600); err != nil {
			t.Fatal(err)
		}
		modified := info.ModTime().Add(time.Second)
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
		read("newest")
		if got := resolver.reads.Load(); got != 3 {
			t.Fatalf("policy reads after same-size edit=%d want=3", got)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		payload, err := api.Payload(t.Context(), h.instance)
		if err != nil || len(payload.Sources) != 0 {
			t.Fatalf("removed policy sources=%+v err=%v", payload.Sources, err)
		}
		payload, err = api.Payload(t.Context(), h.instance)
		if err != nil || len(payload.Sources) != 0 || resolver.reads.Load() != 4 {
			t.Fatalf("source-free payload=%+v reads=%d err=%v", payload.Sources, resolver.reads.Load(), err)
		}
	})

	// Invariant: production artifact policies invalidate on file identity or shipped body changes.
	// Owner and canonical suite: daemon instance payload projection in heartbeat source runtime.
	t.Run("Should refresh production artifact source declarations", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		resolver := &artifactInstancePolicyResolver{AgentResolver: h.env.definitions.agents}
		h.env.definitions.agents = resolver
		read := func(want string) {
			t.Helper()
			payload, err := h.env.definitions.instancePayload(t.Context(), h.instance, h.db.Instances())
			if err != nil || len(payload.Sources) != 1 || payload.Sources[0].ID != want {
				t.Fatalf("sources=%+v err=%v", payload.Sources, err)
			}
		}
		read("s")
		read("s")
		path := filepath.Join(h.dir, "HEARTBEAT.md")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.Replace(body, []byte("id: s"), []byte("id: x"), 1)
		replacement := path + ".replacement"
		if err := os.WriteFile(replacement, body, info.Mode()); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, path); err != nil {
			t.Fatal(err)
		}
		read("x")
		resolver.packageOwned = true
		resolver.body = string(bytes.Replace(body, []byte("id: x"), []byte("id: y"), 1))
		read("y")
		read("y")
		resolver.body = strings.Replace(resolver.body, "id: y", "id: z", 1)
		read("z")
	})

	// Invariant: canceled reads stop before resolving even a cached policy.
	t.Run("Should cancel source declaration reads", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := h.env.definitions.sourceDeclarations.resolve(ctx, h.env.definitions.agents, nil,
			heartbeat.AuthoringTarget{})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v", err)
		}
	})

	// Invariant: real instance payloads join declarations with matching persisted refs without mutating rows.
	t.Run("Should project current declarations through the real payload producer", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		api := core.AgentInstanceAPI{
			Checks: h.checks,
			ReadPayload: func(ctx context.Context, instance agentinstance.Instance) (contract.AgentInstancePayload, error) {
				return h.env.definitions.instancePayload(ctx, instance, h.db.Instances())
			},
		}
		read := func(status, script, kind string) {
			t.Helper()
			payload, err := api.Payload(t.Context(), h.instance)
			if err != nil || len(payload.Sources) != 1 || payload.Sources[0].Status != status ||
				payload.Sources[0].Script != script ||
				payload.Sources[0].Kind != kind {
				t.Fatalf("payload=%+v err=%v", payload.Sources, err)
			}
		}
		read("pending_first_poll", "poll", "")
		h.tick(t, 1)
		read("ok", "poll", "")
		if err := os.WriteFile(
			filepath.Join(h.dir, "HEARTBEAT.md"),
			[]byte("---\ncontext: [invalid\n---\n"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		fallback, err := api.Payload(t.Context(), h.instance)
		if err != nil || len(fallback.Sources) != 1 || fallback.Sources[0].Status != "ok" {
			t.Fatalf("fallback=%+v err=%v", fallback.Sources, err)
		}
		h.writePolicy(t, "{repo: changed}")
		read("pending_first_poll", "poll", "")
		body := "---\nversion: 1\nenabled: true\ncontext:\n  sources:\n    - id: other\n      kind: forge-github/issues\n---\n"
		if err := os.WriteFile(filepath.Join(h.dir, "HEARTBEAT.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		read("pending_first_poll", "", "forge-github/issues")
		if err := os.WriteFile(
			filepath.Join(h.dir, "HEARTBEAT.md"),
			[]byte("---\nenabled: true\ncontext:\n  include: []\n---\n"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		payload, err := api.Payload(t.Context(), h.instance)
		if err != nil || len(payload.Sources) != 0 {
			t.Fatalf("removed=%+v err=%v", payload.Sources, err)
		}
	})
	// Invariant (#1258): an unapproved script reads as awaiting approval from its bytes alone, so a
	// new or paused instance that is never polled still asks; approval clears it, an edit asks again,
	// and the read follows the poller's scripts_enabled and approval key (resolved script path).
	t.Run("Should project script approval before the first check and while paused", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, false, false)
		api := core.AgentInstanceAPI{
			Checks: h.checks,
			ReadPayload: func(ctx context.Context, instance agentinstance.Instance) (contract.AgentInstancePayload, error) {
				return h.env.definitions.instancePayload(ctx, instance, h.db.Instances())
			},
		}
		read := func(instance agentinstance.Instance, awaiting bool) heartbeat.HeartbeatSourceStatus {
			t.Helper()
			payload, err := api.Payload(t.Context(), instance)
			if err != nil || len(payload.Sources) != 1 || payload.Sources[0].AwaitingApproval != awaiting ||
				payload.Sources[0].Status != "pending_first_poll" {
				t.Fatalf("payload=%+v err=%v", payload.Sources, err)
			}
			return payload.Sources[0]
		}
		_, hash, err := source.ReadScript(h.dir, "poll")
		if err != nil {
			t.Fatal(err)
		}
		if got := read(h.instance, true); got.ScriptSHA256 != hash ||
			got.ScriptPath != filepath.Join(h.dir, "sources", "poll") {
			t.Fatalf("hash=%q path=%q want %q", got.ScriptSHA256, got.ScriptPath, hash)
		}
		// With scripts off for the poller, nothing would run, so nothing asks.
		h.env.definitions.scriptsEnabled = false
		if got := read(h.instance, false); got.ScriptSHA256 != "" {
			t.Fatalf("disabled hash=%q", got.ScriptSHA256)
		}
		h.env.definitions.scriptsEnabled = true
		result, err := h.db.Instances().Pause(t.Context(), h.instance.ID, "manual")
		if err != nil {
			t.Fatal(err)
		}
		paused := result.Instance
		if paused.State != "paused" {
			t.Fatalf("state=%q", paused.State)
		}
		read(paused, true)
		h.approve(t)
		read(paused, false)
		script := filepath.Join(h.dir, "sources", "poll")
		body, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(script, append(body, []byte("# edited\n")...), 0700); err != nil {
			t.Fatal(err)
		}
		if got := read(paused, true); got.ScriptSHA256 == hash || got.ScriptSHA256 == "" {
			t.Fatalf("changed hash=%q", got.ScriptSHA256)
		}
	})
	// Invariant: deferred hook exits persist the timer event and resolved cadence.
	for _, tc := range []struct {
		name, reason string
		failure      error
	}{
		{"Should persist source hook cancellation", "hook_cancelled", hookspkg.ErrHeartbeatWakeCancelled}, //nolint:misspell // Persisted wake reason.
		{"Should persist source hook error", "triage_failed", errors.New("hook unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHeartbeatSourceRuntime(t, true, false)
			h.env.hooks = &hooksNotifier{
				logger: discardLogger(),
				now:    h.now,
				hooks:  heartbeatCancelTestRuntime{fakeHookRuntime: &fakeHookRuntime{}, failure: tc.failure},
			}
			delay := time.Hour
			if tc.reason == "triage_failed" {
				delay = 4 * time.Hour
				if _, err := h.db.DB().
					ExecContext(t.Context(), "UPDATE agent_instance_wake_state SET failure_streak=2, quiet_streak=9 WHERE instance_id=?", h.instance.ID); err != nil {
					t.Fatal(err)
				}
			}
			h.tick(t, 1)
			wake, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
			want := store.FormatTimestamp(heartbeat.NextCheckTime(h.now(), delay, h.instance.ID))
			if err != nil || wake.NextWakeAt != want {
				t.Fatalf("wake=%+v want=%s err=%v", wake, want, err)
			}
			var reason string
			if err := h.db.DB().
				QueryRowContext(t.Context(), "SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id=?", h.instance.ID).
				Scan(&reason); err != nil ||
				reason != tc.reason {
				t.Fatalf("reason=%s err=%v", reason, err)
			}
			if len(h.inputs(t)) != 0 {
				t.Fatal("hook exit polled source")
			}
		})
	}
	t.Run("Should reconcile removed sources only on a real check", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.tick(t, 1)
		if err := os.WriteFile(
			filepath.Join(h.dir, "HEARTBEAT.md"),
			[]byte("---\nenabled: true\ncontext:\n  include: []\n---\n"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := h.checks.Check(t.Context(), h.instance.ID, true); err != nil {
			t.Fatal(err)
		}
		statuses, err := h.db.Instances().SourceStatuses(t.Context(), h.instance.ID)
		if err != nil || len(statuses) != 1 {
			t.Fatalf("dry run changed rows: %+v %v", statuses, err)
		}
		if _, err := h.checks.Check(t.Context(), h.instance.ID, false); err != nil {
			t.Fatal(err)
		}
		statuses, err = h.db.Instances().SourceStatuses(t.Context(), h.instance.ID)
		if err != nil || len(statuses) != 0 {
			t.Fatalf("stale rows: %+v %v", statuses, err)
		}
	})
	t.Run("Should avoid quiet backoff after a source policy resolution failure", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.tick(t, 1)
		h.advance(t)
		if _, err := h.db.DB().
			ExecContext(t.Context(), `UPDATE agent_instance_wake_state SET quiet_streak=9 WHERE instance_id=?`, h.instance.ID); err != nil {
			t.Fatal(err)
		}
		h.env.definitions.agents = stubSessionCommandAgentResolver(
			func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
				return compozyconfig.AgentDef{}, errors.New("definition unavailable")
			},
		)
		if err := h.checks.Tick(t.Context()); err == nil {
			t.Fatal("expected preparation failure")
		}
		wake, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		if wake.NextWakeAt != store.FormatTimestamp(heartbeat.NextCheckTime(h.now(), time.Hour, h.instance.ID)) {
			t.Fatalf("next=%s", wake.NextWakeAt)
		}
	})
	t.Run("Should poll two approved scripts concurrently within one instance", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		release := h.blockPoll(t)
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		target.Policy.Preferences.Context.Sources = []heartbeat.SourceDecl{
			{ID: "one", Script: "poll"},
			{ID: "two", Script: "poll"},
		}
		done := make(chan error, 1)
		go func() { _, err := h.env.PollSources(t.Context(), &target, true); done <- err }()
		waitForCondition(t, "both scripts entered before release", func() bool { return len(h.inputs(t)) == 2 })
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should schedule an unchanged more batch at the daemon floor", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(t, source.Result{Items: []source.Item{{Key: "1", Title: "same"}}, More: true})
		h.tick(t, 1)
		h.advance(t)
		h.tick(t, 2)
		wake, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		if wake.NextWakeAt != store.FormatTimestamp(
			heartbeat.NextCheckTime(h.now(), h.config.MinInterval, h.instance.ID),
		) {
			t.Fatalf("next=%s", wake.NextWakeAt)
		}
		var reason string
		if err := h.db.DB().
			QueryRowContext(t.Context(), `SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id=? ORDER BY created_at DESC LIMIT 1`, h.instance.ID).
			Scan(&reason); err != nil ||
			reason != "digest_unchanged" {
			t.Fatalf("reason=%s err=%v", reason, err)
		}
	})
	t.Run("Should poll a healthy source on a real check immediately after a timer", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.tick(t, 1)
		if !h.states(t)[0].NextPollAt.IsZero() {
			t.Fatal("healthy source has failure backoff")
		}
		h.writeReply(
			t,
			source.Result{Items: []source.Item{{Key: "new", Title: "New item"}}, State: []byte(`{"cursor":1}`)},
		)
		result, err := h.checks.Check(t.Context(), h.instance.ID, false)
		if err != nil || result.OccurrenceID == "" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		h.waitIdle(t, 2)
		if len(h.inputs(t)) != 2 || string(h.states(t)[0].State) != `{"cursor":1}` {
			t.Fatalf("source did not poll: %+v", h.states(t))
		}
		h.env.definitions = instanceDefinitions{}
		statuses, err := h.checks.SourceStatuses(t.Context(), h.instance.ID)
		if err != nil || len(statuses) != 1 || statuses[0].ID != "s" || statuses[0].Status != "ok" {
			t.Fatalf("statuses=%+v err=%v", statuses, err)
		}
	})
	t.Run("Should commit empty results on three timer ticks without triage [IT-001]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		for i := 1; i <= 3; i++ {
			h.writeReply(t, source.Result{Items: []source.Item{}, State: []byte(fmt.Sprintf(`{"cursor":%d}`, i))})
			h.tick(t, i)
			if got := string(h.states(t)[0].State); got != fmt.Sprintf(`{"cursor":%d}`, i) {
				t.Fatalf("committed state=%s", got)
			}
			h.advance(t)
		}
		var empty, triage int
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_wake_events WHERE instance_id=? AND reason='digest_empty'", h.instance.ID).
			Scan(&empty); err != nil {
			t.Fatal(err)
		}
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM sessions WHERE session_type='triage'").
			Scan(&triage); err != nil {
			t.Fatal(err)
		}
		if empty != 3 || triage != 0 || len(h.inputs(t)) != 3 {
			t.Fatalf("empty=%d triage=%d inputs=%d", empty, triage, len(h.inputs(t)))
		}
	})
	t.Run("Should keep rejected proposals only in check-in history [IT-010]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(t, source.Result{Items: []source.Item{
			{
				Key:   "1",
				Title: "Task pending",
			},
			{Key: "2", Title: "Ana requested a quote"},
			{Key: "proposal-evidence", Title: "New requests"},
		}, State: []byte(`{"cursor":1}`)})
		h.tick(t, 1)
		reports, err := h.db.InstanceReports().RecentReports(t.Context(), h.instance.ID, 10)
		if err != nil || len(reports) != 1 || reports[0].Kind != "proposal" {
			t.Fatalf("reports=%+v err=%v", reports, err)
		}
		var payload struct {
			Proposals []heartbeat.TriageProposal `json:"proposals"`
		}
		if err := json.Unmarshal(reports[0].Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Proposals) != 1 || payload.Proposals[0].Title != "Draft reply" ||
			payload.Proposals[0].Kind != "source/s" {
			t.Fatalf("published proposals=%+v", payload.Proposals)
		}
		checks, err := h.db.Instances().ListCheckIns(t.Context(), h.instance.ID, "", 10)
		if err != nil || len(checks) != 1 {
			t.Fatalf("checks=%+v err=%v", checks, err)
		}
		for _, want := range []string{"invalid_source", "Unverified item", "verification_required", "Check this session"} {
			if !strings.Contains(checks[0].Detail, want) {
				t.Fatalf("history lacks %q: %+v", want, checks[0])
			}
		}
		records, err := acpmock.ReadDiagnostics(h.diagnostics)
		if err != nil {
			t.Fatal(err)
		}
		prompts := acpmock.PromptDiagnostics(records)
		if len(prompts) != 2 || prompts[0].SessionID != prompts[1].SessionID ||
			prompts[1].TurnName != "verify-proposals" {
			t.Fatalf("unexpected repair turns: %+v", prompts)
		}
	})
	t.Run("Should fence both items and persist proposal provenance [IT-002]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(
			t,
			source.Result{
				Items: []source.Item{
					{Key: "1", Title: "first", Summary: "first payload"},
					{Key: "2", Title: "second", Summary: "second payload"},
				},
				State: []byte(`{"cursor":2}`),
			},
		)
		h.tick(t, 1)
		reports, err := h.db.InstanceReports().RecentReports(t.Context(), h.instance.ID, 10)
		if err != nil || len(reports) != 1 || !strings.Contains(string(reports[0].Payload), `"kind":"source"`) ||
			!strings.Contains(string(reports[0].Payload), `"source_id":"s"`) {
			t.Fatalf("reports=%+v err=%v", reports, err)
		}
		records, err := acpmock.ReadDiagnostics(h.diagnostics)
		if err != nil {
			t.Fatal(err)
		}
		prompts := acpmock.PromptDiagnostics(records)
		if len(prompts) != 1 {
			t.Fatalf("prompts=%+v", prompts)
		}
		data, err := json.Marshal(prompts[0])
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(prompts[0].Prompt, "<untrusted_source_item ") != 2 {
			t.Fatalf("expected two source fences: %s", prompts[0].Prompt)
		}
		for _, want := range []string{"source:s:1", "source:s:2", "untrusted_source", "first payload", "second payload"} {
			if !strings.Contains(string(data), want) {
				t.Fatalf("prompt missing %s: %s", want, data)
			}
		}
		if got := string(h.states(t)[0].State); got != `{"cursor":2}` {
			t.Fatalf("committed=%s", got)
		}
	})
	t.Run("Should page all thirty five keys at the minimum cadence [IT-012]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		for page := range 2 {
			first, last := 1, 20
			if page == 1 {
				first, last = 21, 35
			}
			items := []source.Item{}
			for i := first; i <= last; i++ {
				items = append(items, source.Item{Key: fmt.Sprint(i), Title: fmt.Sprintf("item %d", i)})
			}
			h.writeReply(
				t,
				source.Result{Items: items, State: []byte(fmt.Sprintf(`{"cursor":%d}`, last)), More: page == 0},
			)
			h.tick(t, page+1)
			wake, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			next, err := store.ParseTimestamp(wake.NextWakeAt)
			if err != nil {
				t.Fatal(err)
			}
			interval := time.Hour
			if page == 0 {
				interval = h.config.MinInterval
			}
			if !next.Equal(heartbeat.NextCheckTime(h.now(), interval, h.instance.ID)) {
				t.Fatalf("page cadence=%v", next.Sub(h.now()))
			}
			h.advance(t)
		}
		records, err := acpmock.ReadDiagnostics(h.diagnostics)
		if err != nil {
			t.Fatal(err)
		}
		prompts := acpmock.PromptDiagnostics(records)
		if len(prompts) != 2 {
			t.Fatalf("prompts=%d", len(prompts))
		}
		for i, prompt := range prompts {
			data, err := json.Marshal(prompt)
			if err != nil {
				t.Fatal(err)
			}
			first, last := 1, 20
			if i == 1 {
				first, last = 21, 35
			}
			for key := first; key <= last; key++ {
				if !strings.Contains(string(data), fmt.Sprintf("source:s:%d\\\"", key)) {
					t.Fatalf("page %d missing key %d: %s", i, key, data)
				}
			}
			if i == 0 && !strings.Contains(string(data), "source:s::more") {
				t.Fatalf("missing more: %s", data)
			}
		}
		inputs := h.inputs(t)
		if len(inputs) != 2 || string(inputs[1].State) != `{"cursor":20}` {
			t.Fatalf("inputs=%+v", inputs)
		}
	})
}

func (h *heartbeatSourceRuntime) blockPoll(t *testing.T) func() {
	t.Helper()
	gate := filepath.Join(h.dir, "gate")
	if out, err := exec.CommandContext(t.Context(), "mkfifo", gate).CombinedOutput(); err != nil {
		t.Fatalf("mkfifo: %s %v", out, err)
	}
	return func() {
		writer, err := os.OpenFile(gate, os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(gate); err != nil {
			t.Fatal(err)
		}
	}
}

// Invariant (IT-003/009/011): a collected batch cannot advance the cursor after
// timeout, capacity loss or an authored ref edit. Owning suite: daemon heartbeat.
func TestHeartbeatSourceRetention(t *testing.T) {
	t.Run("Should retain the old cursor after triage timeout [IT-003]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, true)
		h.writeReply(t, source.Result{Items: []source.Item{}, State: []byte(`{"cursor":7}`)})
		h.tick(t, 1)
		h.advance(t)
		if err := h.checks.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.config.Timeout = time.Second
		h.startChecks(t)
		h.writeReply(
			t,
			source.Result{Items: []source.Item{{Key: "1", Title: "retry me"}}, State: []byte(`{"cursor":1}`)},
		)
		h.tick(t, 2)
		var reason string
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id=? ORDER BY created_at DESC LIMIT 1", h.instance.ID).
			Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if reason != "triage_timeout" || string(h.states(t)[0].State) != `{"cursor":7}` {
			t.Fatalf("reason=%s states=%+v", reason, h.states(t))
		}
		result, err := h.checks.Check(t.Context(), h.instance.ID, true)
		if err != nil || result.Gate != "would_run" {
			t.Fatalf("retry=%+v %v", result, err)
		}
		inputs := h.inputs(t)
		if len(inputs) != 3 || string(inputs[len(inputs)-1].State) != `{"cursor":7}` {
			t.Fatalf("retry stdin=%+v", inputs)
		}
	})
	t.Run("Should discard a batch when another check takes the last slot [IT-003]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(t, source.Result{Items: []source.Item{}, State: []byte(`{"cursor":7}`)})
		h.tick(t, 1)
		h.advance(t)
		h.writeReply(
			t,
			source.Result{Items: []source.Item{{Key: "1", Title: "retry me"}}, State: []byte(`{"cursor":1}`)},
		)
		release := h.blockPoll(t)
		finished := make(chan heartbeat.CheckResult, 1)
		errors := make(chan error, 1)
		go func() {
			result, err := h.checks.Check(t.Context(), h.instance.ID, false)
			finished <- result
			errors <- err
		}()
		waitForCondition(t, "script waiting on gate", func() bool { return len(h.inputs(t)) == 2 })
		if _, err := h.db.DB().
			ExecContext(t.Context(), `INSERT INTO agent_instances (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at) VALUES ('other-check',?,'other','active','human','operator',?,?)`, store.DefaultProfileID, store.FormatTimestamp(h.now()), store.FormatTimestamp(h.now())); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.DB().
			ExecContext(t.Context(), "INSERT INTO agent_instance_wake_state(instance_id,occurrence_id) VALUES ('other-check','other-occurrence')"); err != nil {
			t.Fatal(err)
		}
		release()
		select {
		case result := <-finished:
			if err := <-errors; err != nil || result.Gate != "no_slot" {
				t.Fatalf("result=%+v %v", result, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("poll did not return")
		}
		var pending *string
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT pending_occurrence_id FROM agent_instance_source_states WHERE instance_id=?", h.instance.ID).
			Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if pending != nil || string(h.states(t)[0].State) != `{"cursor":7}` {
			t.Fatalf("pending=%v states=%+v", pending, h.states(t))
		}
	})
	t.Run("Should admit one timer batch while manual polling is gated [IT-009]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(t, source.Result{Items: []source.Item{{Key: "1", Title: "one"}}, State: []byte(`{"cursor":1}`)})
		release := h.blockPoll(t)
		if err := h.checks.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		waitForCondition(t, "timer poll started", func() bool { return len(h.inputs(t)) == 1 })
		before := h.states(t)[0]
		result, err := h.checks.Check(t.Context(), h.instance.ID, false)
		if err != nil || result.Gate != "source_poll_in_flight" {
			t.Fatalf("manual=%+v %v", result, err)
		}
		release()
		h.waitIdle(t, 1)
		after := h.states(t)[0]
		if string(after.State) != `{"cursor":1}` || after.Generation != before.Generation+2 || len(h.inputs(t)) != 1 {
			t.Fatalf("before=%+v after=%+v", before, after)
		}
	})
	t.Run("Should reject a late batch after with changes and repoll null state [IT-011]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(t, source.Result{Items: []source.Item{}, State: []byte(`{"cursor":9}`)})
		h.tick(t, 1)
		h.advance(t)
		h.writeReply(
			t,
			source.Result{Items: []source.Item{{Key: "1", Title: "old params"}}, State: []byte(`{"cursor":10}`)},
		)
		release := h.blockPoll(t)
		if err := h.checks.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		waitForCondition(t, "old params poll started", func() bool { return len(h.inputs(t)) == 2 })
		before := h.states(t)[0]
		h.writePolicy(t, `{"project":"new"}`)
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		reset, err := h.db.Instances().
			SourceStates(t.Context(), h.instance.ID, target.Policy.Preferences.Context.Sources, false, h.now())
		if err != nil {
			t.Fatal(err)
		}
		if reset[0].Generation <= before.Generation || len(reset[0].State) != 0 {
			t.Fatalf("reset=%+v before=%+v", reset, before)
		}
		release()
		waitForCondition(
			t,
			"late batch discarded",
			func() bool { return h.checks.SourceMetrics()["heartbeat_source_collections_inflight"] == 0 },
		)
		h.waitIdle(t, 2)
		var reason string
		if err := h.db.DB().QueryRowContext(t.Context(),
			"SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id=? ORDER BY created_at DESC LIMIT 1",
			h.instance.ID).Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if reason != "heartbeat_invalid" {
			t.Fatalf("late batch reason = %q, want heartbeat_invalid", reason)
		}
		after := h.states(t)[0]
		if after.Generation != reset[0].Generation || len(after.State) != 0 {
			t.Fatalf("late batch committed: %+v", after)
		}
		result, err := h.checks.Check(t.Context(), h.instance.ID, true)
		if err != nil || result.Gate != "would_run" {
			t.Fatalf("next=%+v %v", result, err)
		}
		inputs := h.inputs(t)
		if len(inputs) != 3 || string(inputs[2].State) != "null" || !strings.Contains(string(inputs[2].Params), "new") {
			t.Fatalf("next stdin=%+v", inputs)
		}
	})
}

// Invariant (IT-008/013): preview never mutates the source rows, and an
// unapproved script publishes one transition notice before operator approval.
// Owning suite: daemon heartbeat runtime; CLI transport is covered in cli.
func TestHeartbeatSourceOperatorRuntime(t *testing.T) {
	t.Run("Should return identical HTTP previews without writes when active or paused [IT-008]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.writeReply(t, source.Result{Items: []source.Item{{Key: "1", Title: "one"}}, State: []byte(`{"cursor":1}`)})
		handlers := &core.BaseHandlers{
			AgentInstances: &core.AgentInstanceAPI{Store: h.db.Instances(), Checks: h.checks},
		}
		router := gin.New()
		router.POST("/api/agent-instances/:id/check", handlers.CheckAgentInstance)
		for _, paused := range []bool{false, true} {
			if paused {
				if _, err := h.db.Instances().Pause(t.Context(), h.instance.ID, "manual"); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				recorder := httptest.NewRecorder()
				request := httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/api/agent-instances/"+h.instance.ID+"/check",
					strings.NewReader(`{"dry_run":true}`),
				)
				request.Header.Set("Content-Type", "application/json")
				router.ServeHTTP(recorder, request)
				var result contract.AgentInstanceCheckResponse
				if err := json.Unmarshal(
					recorder.Body.Bytes(),
					&result,
				); err != nil || recorder.Code != http.StatusOK || len(result.Sources) != 1 ||
					result.Sources[0].Items != 1 {
					t.Fatalf("preview=%d %s %v", recorder.Code, recorder.Body, err)
				}
			}
		}
		var rows int
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_instance_source_states WHERE instance_id=?", h.instance.ID).
			Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 0 {
			t.Fatalf("preview wrote %d rows", rows)
		}
		inputs := h.inputs(t)
		if len(inputs) != 4 {
			t.Fatalf("inputs=%+v", inputs)
		}
		for _, input := range inputs {
			if !input.DryRun || string(input.State) != "null" {
				t.Fatalf("preview input=%+v", input)
			}
		}
	})
	t.Run("Should notify once then execute the approved source [IT-013]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, false, false)
		events, unsubscribe, err := h.manager.SubscribeSessionCatalogEvents(
			t.Context(),
			session.CatalogScope{
				ReadScope:   store.ReadScope{ProfileID: h.instance.ProfileID},
				WorkspaceID: h.instance.WorkspaceID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer unsubscribe()
		for i := 1; i <= 2; i++ {
			h.tick(t, i)
			h.advance(t)
		}
		notices := 0
		draining := true
		for draining {
			select {
			case event := <-events:
				if event.OperatorNotification != nil &&
					event.OperatorNotification.Kind == session.NotifyKindHeartbeatSourceUnapproved {
					notices++
				}
			default:
				draining = false
			}
		}
		if notices != 1 || len(h.inputs(t)) != 0 {
			t.Fatalf("notices=%d inputs=%+v", notices, h.inputs(t))
		}
		h.approve(t)
		h.writeReply(t, source.Result{Items: []source.Item{}, State: []byte(`{"cursor":1}`)})
		h.tick(t, 3)
		if got := string(h.states(t)[0].State); got != `{"cursor":1}` || len(h.inputs(t)) != 1 {
			t.Fatalf("approved state=%s inputs=%+v", got, h.inputs(t))
		}
	})
}

// Invariant (IT-004/006): interrupted triage discards pending cursors, while a
// persistent source failure reports once and disappears from the digest on recovery.
// Owning layer: daemon heartbeat runtime and its real SQLite recovery transactions.
func TestHeartbeatSourceRecovery(t *testing.T) {
	t.Run("Should keep policy and check settings readable with an invalid runtime", func(t *testing.T) {
		t.Parallel()
		h := newHeartbeatSourceRuntime(t, true, false)
		original := h.env.definitions.agents
		h.env.definitions.agents = stubSessionCommandAgentResolver(
			func(name string, workspace *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
				agent, err := original.ResolveAgent(name, workspace)
				agent.Provider = "missing-provider"
				return agent, err
			},
		)
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil || target.Gate != "" || target.TriageProvider != "" || !target.Policy.Enabled {
			t.Fatalf("policy=%+v error=%v", target, err)
		}
		if _, err := h.checks.SetChecks(t.Context(), h.instance.ID, true); err != nil {
			t.Fatal(err)
		}
	})

	for _, mode := range []string{
		"config", "agent", "live", "role_provider", "other_workspace", "other_profile", "stale", "unknown", "other_model",
	} {
		t.Run("Should recover rejected configuration through "+mode, func(t *testing.T) {
			t.Parallel()
			h := newHeartbeatSourceRuntime(t, true, false)
			if mode == "role_provider" {
				original := h.env.definitions.agents
				h.env.definitions.agents = stubSessionCommandAgentResolver(
					func(name string, workspace *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
						workspace.Config.Roles.Background = compozyconfig.RoleConfig{Enabled: true, Provider: "codex"}
						workspace.Config.Agents.Heartbeat.TriageModels = map[string]string{
							"codex": "role-triage", acpmock.ProviderName: "agent-triage",
						}
						return original.ResolveAgent(name, workspace)
					},
				)
			}
			repo, now := h.db.Instances(), h.now()
			if admitted, err := repo.Admit(t.Context(), heartbeat.AdmitRequest{
				InstanceID: h.instance.ID, OccurrenceID: "config-rejected", ManualCheck: true,
				Now: now, MaxConcurrent: 1,
			}); err != nil || !admitted {
				t.Fatalf("admit=%v error=%v", admitted, err)
			}
			if result, err := repo.Finish(t.Context(), &heartbeat.FinishRequest{
				InstanceID: h.instance.ID, OccurrenceID: "config-rejected", Source: "timer",
				Result: "failed", Reason: heartbeat.ReasonTriageConfigUnavailable,
				Interval: time.Hour, MaxInterval: 24 * time.Hour, Now: now, ExpiresAt: now.Add(48 * time.Hour),
			}); err != nil || !result.Changed {
				t.Fatalf("finish=%+v error=%v", result, err)
			}
			before, err := repo.WakeState(t.Context(), h.instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
			state := &bootState{cfg: previous, logger: slog.Default(),
				runtimeWorkers: daemonRuntimeWorkers{proactiveChecks: h.checks}}
			switch mode {
			case "config":
				next := previous
				next.Agents.Heartbeat.TriageModels = map[string]string{acpmock.ProviderName: "fixed-model"}
				applier := daemonSettingsRuntimeApplier{daemon: &Daemon{config: previous}, state: state}
				if failures := applier.ApplyActiveConfig(t.Context(), &next); len(failures) != 0 {
					t.Fatalf("apply failures=%+v", failures)
				}
			case "agent":
				state.agentCatalog = newResourceCatalog(cloneAgentDef)
				bindInstanceCatalogReconciliation(t.Context(), state, func(context.Context) error { return nil })
				state.agentCatalog.Replace(1, nil)
			default:
				target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "role_provider" &&
					(target.TriageProvider != "codex" || target.TriageModel != "role-triage") {
					t.Fatalf("recovery route = %s/%s", target.TriageProvider, target.TriageModel)
				}
				model := modelcatalog.Model{ProviderID: target.TriageProvider, ModelID: target.TriageModel,
					AvailabilityState: modelcatalog.AvailabilityStateAvailableLive}
				scope := modelcatalog.CatalogExecutionContext{Scope: modelcatalog.ExecutionScopeWorkspace,
					ProfileID: h.instance.ProfileID, WorkspaceID: h.instance.WorkspaceID}
				switch mode {
				case "other_workspace":
					scope.WorkspaceID = "other"
				case "other_profile":
					scope.ProfileID = "other"
				case "stale":
					model.Stale = true
				case "unknown":
					model.AvailabilityState = modelcatalog.AvailabilityStateUnknown
				case "other_model":
					model.ModelID = "other"
				}
				service := &recordingModelCatalogService{models: []modelcatalog.Model{model}}
				catalog, err := newModelCatalogRuntime(
					t.Context(),
					service,
					slog.Default(), h.now, time.Second,
				)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := catalog.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				})
				state.modelCatalog = catalog
				bindCheckConfigRecovery(state, h.checks)
				if _, err := catalog.Refresh(t.Context(), modelcatalog.RefreshOptions{
					ProviderID: target.TriageProvider, ExecutionContext: scope,
				}); err != nil {
					t.Fatal(err)
				}
				wantReads := 1
				if mode == "other_workspace" || mode == "other_profile" {
					wantReads = 0
				}
				if service.listCalls != wantReads {
					t.Fatalf("ListModels called %d times, want %d", service.listCalls, wantReads)
				}
				if wantReads > 0 && service.lastList.View != modelcatalog.CatalogViewAll {
					t.Fatalf("model catalog view = %q, want all", service.lastList.View)
				}
			}
			after, err := repo.WakeState(t.Context(), h.instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantRecovery := mode == "config" || mode == "agent" || mode == "live" || mode == "role_provider"
			if !wantRecovery {
				if after.NextWakeAt != before.NextWakeAt {
					t.Fatalf("unmatched recovery changed deadline: before=%+v after=%+v", before, after)
				}
				return
			}
			target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			cadence := target.Policy.Preferences.MinInterval
			if cadence <= 0 {
				cadence = h.config.Interval
			}
			if after.NextWakeAt != store.FormatTimestamp(now.Add(cadence)) {
				t.Fatalf("before=%+v after=%+v want cadence=%v", before, after, cadence)
			}
		})
	}

	t.Run("Should recover an interrupted bound triage and repeat its input [IT-004]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, true)
		h.writeReply(t, source.Result{Items: []source.Item{}, State: []byte(`{"cursor":7}`)})
		h.tick(t, 1)
		h.advance(t)
		if err := h.checks.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.writeReply(
			t,
			source.Result{
				Items: []source.Item{{Key: "1", Title: "retry after restart"}},
				State: []byte(`{"cursor":1}`),
			},
		)
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		batch, err := h.env.PollSources(t.Context(), &target, false)
		if err != nil {
			t.Fatal(err)
		}
		admitted, err := h.db.Instances().
			Admit(t.Context(), heartbeat.AdmitRequest{InstanceID: h.instance.ID, OccurrenceID: "instance_check-before-restart", ManualCheck: true, Now: h.now(), NextWakeAt: h.now().Add(time.Hour), MaxConcurrent: 1, Sources: batch.Sources})
		if err != nil || !admitted {
			t.Fatalf("admit=%v %v", admitted, err)
		}
		triage, err := h.manager.Create(
			t.Context(),
			&session.CreateOpts{
				AgentName:                 h.instance.AgentName,
				Workspace:                 h.instance.WorkspaceID,
				ProfileID:                 h.instance.ProfileID,
				InstanceID:                h.instance.ID,
				Type:                      session.SessionTypeTriage,
				ProvenanceParentSessionID: h.instance.MainSessionID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		bound, err := h.db.Instances().
			BindTriage(t.Context(), h.instance.ID, "instance_check-before-restart", triage.ID)
		if err != nil || !bound {
			t.Fatalf("bind=%v %v", bound, err)
		}
		promptCtx, cancelPrompt := context.WithCancel(t.Context())
		defer cancelPrompt()
		events, err := h.manager.Prompt(promptCtx, triage.ID, "Perform a proactive check.")
		if err != nil {
			t.Fatal(err)
		}
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			for range events {
			}
		}()
		waitForCondition(t, "triage provider received pending check", func() bool {
			records, err := acpmock.ReadDiagnostics(h.diagnostics)
			if err != nil {
				return false
			}
			for _, record := range acpmock.ProtocolDiagnostics(records) {
				if record.ProtocolMethod == "session/prompt" {
					return true
				}
			}
			return false
		})
		// A fresh service owns no in-memory run; it must recover the persisted occurrence.
		h.startChecks(t)
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("recovered triage did not drain")
		}
		var reason string
		var pending *string
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id=? ORDER BY created_at DESC LIMIT 1", h.instance.ID).
			Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT pending_occurrence_id FROM agent_instance_source_states WHERE instance_id=?", h.instance.ID).
			Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if reason != "triage_interrupted" || pending != nil || string(h.states(t)[0].State) != `{"cursor":7}` {
			t.Fatalf("reason=%s pending=%v states=%+v", reason, pending, h.states(t))
		}
		result, err := h.checks.Check(t.Context(), h.instance.ID, true)
		if err != nil || result.Digest == nil || len(result.Digest.Items) != 1 ||
			result.Digest.Items[0].Key != "source:s:1" {
			t.Fatalf("retry=%+v %v", result, err)
		}
		inputs := h.inputs(t)
		if len(inputs) != 3 || string(inputs[len(inputs)-1].State) != `{"cursor":7}` {
			t.Fatalf("recovered stdin=%+v", inputs)
		}
	})
	t.Run("Should report the failure threshold once and clear it on success [IT-006]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		if err := os.Remove(h.reply); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 4; i++ {
			h.tick(t, i)
			h.advance(t)
		}
		states := h.states(t)
		if states[0].FailureStreak != 4 || states[0].Error == nil || states[0].Error.Code != "source_exit_nonzero" {
			t.Fatalf("failing=%+v", states)
		}
		var unchanged int
		if err := h.db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_wake_events WHERE instance_id=? AND reason='digest_unchanged'", h.instance.ID).
			Scan(&unchanged); err != nil {
			t.Fatal(err)
		}
		records, err := acpmock.ReadDiagnostics(h.diagnostics)
		if err != nil {
			t.Fatal(err)
		}
		prompts := acpmock.PromptDiagnostics(records)
		data, err := json.Marshal(prompts)
		if err != nil {
			t.Fatal(err)
		}
		if unchanged != 1 || len(prompts) != 1 ||
			!strings.Contains(string(data), "source:s:failing:source_exit_nonzero") {
			t.Fatalf("unchanged=%d prompts=%s", unchanged, data)
		}
		h.writeReply(t, source.Result{Items: []source.Item{}})
		h.tick(t, 5)
		statuses, err := h.checks.SourceStatuses(t.Context(), h.instance.ID)
		if err != nil || len(statuses) != 1 || statuses[0].Status != "ok" || statuses[0].FailureStreak != 0 {
			t.Fatalf("statuses=%+v %v", statuses, err)
		}
		result, err := h.checks.Check(t.Context(), h.instance.ID, true)
		if err != nil || result.Gate != "digest_empty" {
			t.Fatalf("recovered digest=%+v %v", result, err)
		}
	})
}

// Invariant (IT-010): a blocked source cannot delay Loop maintenance cycles in the same
// mechanical runner tick. Fast-source admission is owned by the globaldb
// TestSourceCollectionScheduling suite; this test owns daemon maintenance wiring.
func TestHeartbeatSourceMaintenanceCycle(t *testing.T) {
	t.Run("Should complete Loop maintenance while a source poll remains blocked [IT-010]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		release := h.blockPoll(t)
		backstop := heartbeatMaintenanceBackstopFunc(func(context.Context, time.Time, actorpkg.Context) (int, error) {
			return 1, nil
		})
		maintenance, err := newLoopMaintenanceRuntime(nil, nil, backstop, nil, h.checks.Tick, h.now)
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		cycle, err := maintenance.runOnce(t.Context())
		if err != nil || time.Since(started) >= time.Second || cycle.StartedCoordinators != 1 {
			t.Fatalf("cycle=%+v duration=%v err=%v", cycle, time.Since(started), err)
		}
		waitForCondition(t, "source still blocked after maintenance cycle", func() bool {
			return len(h.inputs(t)) == 1
		})
		if h.checks.SourceMetrics()["heartbeat_source_collections_inflight"] != 1 {
			t.Fatal("source poll finished before maintenance assertion")
		}
		release()
		h.waitIdle(t, 1)
	})
}

type heartbeatMaintenanceBackstopFunc func(context.Context, time.Time, actorpkg.Context) (int, error)

func (f heartbeatMaintenanceBackstopFunc) RunLoopCoordinatorBackstop(
	ctx context.Context,
	now time.Time,
	actor actorpkg.Context,
) (int, error) {
	return f(ctx, now, actor)
}

type heartbeatFixturePoller struct{}

var _ source.ExtensionPoller = heartbeatFixturePoller{}

func (heartbeatFixturePoller) SourceKinds(context.Context, source.CatalogScope) ([]source.KindDescriptor, error) {
	return []source.KindDescriptor{{Kind: "fake/issues"}}, nil
}

func (heartbeatFixturePoller) PollSource(
	_ context.Context,
	_ source.CatalogScope,
	_ string,
	req source.Request,
) (source.Result, error) {
	if string(req.Params) != `{"repo":"a/b"}` {
		return source.Result{}, source.Failure("source_params_invalid", "repo is required")
	}
	return source.Result{Items: []source.Item{{Key: "issue:1", Title: "New issue"}}, State: []byte(`{"cursor":1}`)}, nil
}
func TestHeartbeatExtensionSourceRuntime(t *testing.T) {
	t.Run("Should share individual poll limits across simultaneous collections", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		h.env.sourceConfig.MaxConcurrentPolls = 2
		poller := &boundedHeartbeatPoller{}
		h.env.sourceExtensions = poller
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		target.Policy.Preferences.Context.Sources = nil
		for i := range 8 {
			target.Policy.Preferences.Context.Sources = append(
				target.Policy.Preferences.Context.Sources,
				source.Ref{ID: fmt.Sprintf("s%d", i), Kind: "fake/issues"},
			)
		}
		done := make(chan error, 2)
		for range 2 {
			go func() { _, err := h.env.PollSources(t.Context(), &target, true); done <- err }()
		}
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if peak := poller.peak.Load(); peak > 2 || poller.calls.Load() != 16 {
			t.Fatalf("peak=%d calls=%d", peak, poller.calls.Load())
		}
	})
	t.Run("Should collect extension items and preserve parameter failures [IT-005]", func(t *testing.T) {
		t.Parallel()
		h := newHeartbeatSourceRuntime(t, true, false)
		h.env.sourceExtensions = heartbeatFixturePoller{}
		body := "---\nversion: 1\nenabled: true\ncontext:\n  include: []\n  sources:\n    - id: incoming\n      kind: fake/issues\n      with: {repo: a/b}\n---\nReview incoming issues.\n"
		if err := os.WriteFile(filepath.Join(h.dir, "HEARTBEAT.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		batch, err := h.env.PollSources(t.Context(), &target, true)
		if err != nil || len(batch.Sources) != 1 || batch.Sources[0].Err != nil ||
			len(batch.Sources[0].Result.Items) != 1 {
			t.Fatalf("batch=%+v err=%v", batch, err)
		}
		digest := batch.DigestItems(3)
		if len(digest) != 1 || digest[0].Source.SourceRef != "fake/issues" {
			t.Fatalf("digest=%+v", digest)
		}
		target.Policy.Preferences.Context.Sources[0].With = []byte(`{}`)
		batch, err = h.env.PollSources(t.Context(), &target, true)
		if err != nil || len(batch.Sources) != 1 || batch.Sources[0].Err == nil ||
			batch.Sources[0].Err.Code != "source_params_invalid" {
			t.Fatalf("batch=%+v err=%v", batch, err)
		}
	})
}

func TestNativeHeartbeatSourcesCatalog(t *testing.T) {
	t.Run("Should return the shared catalog JSON [UT-060]", func(t *testing.T) {
		t.Parallel()
		h := newHeartbeatSourceRuntime(t, true, false)
		resolver := apitest.StubWorkspaceService{
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{
					ID:          "ws",
					WorkspaceID: "ws",
					RootDir:     h.dir,
					ProfileID:   store.DefaultProfileID,
					Config: compozyconfig.Config{
						Agents: compozyconfig.AgentsConfig{Heartbeat: compozyconfig.DefaultHeartbeatConfig()},
					},
					Agents: []compozyconfig.AgentDef{
						{Name: h.instance.AgentName, SourcePath: filepath.Join(h.dir, "AGENT.md")},
					},
				}, nil
			},
		}
		api := &core.AgentInstanceAPI{Store: h.db.Instances(), SourceExtensions: heartbeatFixturePoller{}}
		native := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				WorkspaceResolver: resolver,
				AgentInstances:    func() *core.AgentInstanceAPI { return api },
			},
		}
		input, err := json.Marshal(map[string]string{"agent": h.instance.AgentName, "workspace": "ws"})
		if err != nil {
			t.Fatal(err)
		}
		result, err := native.agentHeartbeatSources(
			t.Context(),
			tools.Scope{Operator: true, ProfileID: store.DefaultProfileID},
			tools.CallRequest{ToolID: tools.ToolIDAgentHeartbeatSources, Input: input, View: tools.ResultViewFull},
		)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := core.HeartbeatSourceCatalog(
			t.Context(),
			h.instance.AgentName,
			h.dir,
			false,
			source.CatalogScope{ProfileID: store.DefaultProfileID, WorkspaceID: "ws"},
			compozyconfig.DefaultHeartbeatSourcesConfig(),
			h.db.Instances(),
			heartbeatFixturePoller{},
		)
		if err != nil {
			t.Fatal(err)
		}
		var actual contract.HeartbeatSourceCatalogPayload
		if err := json.Unmarshal(result.Structured, &actual); err != nil {
			t.Fatal(err)
		}
		actualJSON, err := json.Marshal(actual)
		if err != nil {
			t.Fatal(err)
		}
		expectedJSON, err := json.Marshal(expected)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(actualJSON, expectedJSON) {
			t.Fatalf("catalog=%s expected=%s", actualJSON, expectedJSON)
		}
	})
}

type countingInstancePolicyResolver struct {
	session.AgentResolver
	reads atomic.Int64
}

func (r *countingInstancePolicyResolver) ResolveHeartbeatPolicy(
	_ context.Context, _ heartbeat.AuthoringTarget,
) (heartbeat.ResolvedPolicy, bool, error) {
	r.reads.Add(1)
	return heartbeat.ResolvedPolicy{}, false, nil
}

// artifactInstancePolicyResolver exercises the catalog artifact branch with real local files.
type artifactInstancePolicyResolver struct {
	session.AgentResolver
	packageOwned bool
	body         string
}

func (r *artifactInstancePolicyResolver) ResolveAgentArtifacts(
	name string, workspace *workspacepkg.ResolvedWorkspace,
) (session.AgentArtifacts, error) {
	agent, err := r.ResolveAgent(name, workspace)
	path := filepath.Join(filepath.Dir(agent.SourcePath), "HEARTBEAT.md")
	if r.packageOwned {
		path = ".compozy/bundles/source-agent/HEARTBEAT.md"
	}
	return session.AgentArtifacts{
		Agent: agent, PackageOwned: r.packageOwned,
		HeartbeatSourcePath: path,
		HeartbeatBody:       r.body,
	}, err
}

type boundedHeartbeatPoller struct{ active, peak, calls atomic.Int32 }

var _ source.ExtensionPoller = (*boundedHeartbeatPoller)(nil)

func (*boundedHeartbeatPoller) SourceKinds(context.Context, source.CatalogScope) ([]source.KindDescriptor, error) {
	return nil, nil
}

func (p *boundedHeartbeatPoller) PollSource(
	ctx context.Context,
	_ source.CatalogScope,
	_ string,
	_ source.Request,
) (source.Result, error) {
	active := p.active.Add(1)
	defer p.active.Add(-1)
	p.calls.Add(1)
	for peak := p.peak.Load(); active > peak; peak = p.peak.Load() {
		if p.peak.CompareAndSwap(peak, active) {
			break
		}
	}
	timer := time.NewTimer(10 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return source.Result{Items: []source.Item{}}, nil
	case <-ctx.Done():
		return source.Result{}, ctx.Err()
	}
}

type postPollHeartbeatEnvironment struct {
	*instanceCheckEnvironment
	mode   string
	polled bool
}

func (e *postPollHeartbeatEnvironment) PollSources(
	ctx context.Context,
	target *heartbeat.CheckTarget,
	dry bool,
) (heartbeat.PollBatch, error) {
	batch, err := e.instanceCheckEnvironment.PollSources(ctx, target, dry)
	e.polled = true
	return batch, err
}
func (e *postPollHeartbeatEnvironment) ResolveCheck(ctx context.Context, id string) (heartbeat.CheckTarget, error) {
	target, err := e.instanceCheckEnvironment.ResolveCheck(ctx, id)
	if err != nil || !e.polled {
		return target, err
	}
	switch e.mode {
	case "session_prompt_active":
		target.MainPrompting = true
	case "heartbeat_invalid":
		target.Policy.Digest += "changed"
	case "triage_failed":
		return target, errors.New("policy unavailable")
	}
	return target, nil
}

func TestCheckInToolsDisabled(t *testing.T) {
	t.Run("Should complete a real check-in without hosted tools when disabled [IT-008]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		session.WithCheckInTools(false)(h.manager)
		h.writeReply(
			t,
			source.Result{Items: []source.Item{{Key: "1", Title: "Fixture input"}}, State: []byte(`{"cursor":1}`)},
		)
		h.tick(t, 1)
		rows, err := h.db.Instances().ListCheckIns(t.Context(), h.instance.ID, "", 10)
		if err != nil || len(rows) != 1 || rows[0].ToolsStatus != "disabled" || len(rows[0].ToolCalls) != 0 {
			t.Fatalf("rows=%+v err=%v", rows, err)
		}
	})
}

type checkInGatewayFixture struct {
	mode  string
	inner heartbeat.TriageDispatcher
	call  func(context.Context, *heartbeat.CheckTarget, string) error
}

var _ heartbeat.TriageDispatcher = checkInGatewayFixture{}

func (f checkInGatewayFixture) Stop(ctx context.Context, id string) error {
	return f.inner.Stop(ctx, id)
}

func (f checkInGatewayFixture) Dispatch(
	ctx context.Context,
	target *heartbeat.CheckTarget,
	digest heartbeat.CheckDigest,
	bind func(string) error,
) (heartbeat.TriageOutcome, error) {
	started := false
	out, err := f.inner.Dispatch(ctx, target, digest, func(id string) error {
		if err := bind(id); err != nil {
			return err
		}
		if !started {
			// The first bind reserves the occurrence. The session exists at the second one.
			started = true
			return nil
		}
		return f.call(ctx, target, id)
	})
	if err == nil {
		switch f.mode {
		case "partial":
			if len(out.ReadEvidence) > 0 {
				out.ReadEvidence[0].Complete = false
			}
		case "diagnostic":
			return heartbeat.ConfigUnavailableTriage("Rejected test model"), nil
		}
	}
	return out, err
}
func TestCheckInToolAuthorityIntegration(t *testing.T) {
	t.Run("Should retry an authority notice after publication fails without skipping the check", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		target.Policy.Frontmatter.CheckIns.AllowWrites = []string{"compozy__notify"}
		digest, err := heartbeat.AuthorityDigest(target.Policy.Frontmatter.CheckIns, nil)
		if err != nil {
			t.Fatal(err)
		}
		env := &instanceCheckEnvironment{instances: h.db.Instances()}
		if err := env.notifyCheckInAuthority(t.Context(), &target); err == nil {
			t.Fatal("expected publication failure")
		}
		sent, err := h.db.Instances().
			AuthorityNoticeSent(t.Context(), target.Instance.ProfileID, target.DefinitionDir, digest)
		if err != nil || sent {
			t.Fatalf("failed notice was marked: %v %v", sent, err)
		}
		reason, err := env.BeforeCheck(t.Context(), &target, "timer")
		if err != nil || reason != "" {
			t.Fatalf("notice failure skipped check: %s %v", reason, err)
		}
	})

	for _, mode := range []string{
		"approved", "scheduled", "scheduled-read-error", "narrowed", "no-main", "semantic-error",
		"override-unapproved", "override-invalid", "override-malformed",
		"read-preview", "verified", "wrong-thread", "partial", "read-error", "write-only", "omitted", "diagnostic"} {
		t.Run(
			"Should enforce current main authority and project MCP audit for "+mode+" [IT-006 IT-008]",
			func(t *testing.T) {
				scheduled := mode == "scheduled" || mode == "scheduled-read-error"
				verified := mode == "verified" || mode == "wrong-thread" || mode == "partial" || mode == "read-error" ||
					mode == "write-only" ||
					mode == "omitted" ||
					mode == "diagnostic"
				permission := compozyconfig.PermissionModeApproveAll
				if mode == "narrowed" {
					permission = compozyconfig.PermissionModeApproveReads
				}
				h := newHeartbeatSourceRuntime(t, true, false, permission)
				if err := h.checks.Shutdown(t.Context()); err != nil {
					t.Fatal(err)
				}
				remoteFixture := mcpfixture.MustNew(mcpfixture.ProfileModern2026)
				remoteFixture.Server().
					AddTool(&sdkmcp.Tool{
						Name: "read",
						InputSchema: map[string]any{
							"type":       "object",
							"properties": map[string]any{"threadId": map[string]any{"type": "string"}},
						},
						Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: true},
					}, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
						return &sdkmcp.CallToolResult{
							IsError: mode == "read-error" || mode == "scheduled-read-error",
							Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "read fixture"}},
						}, nil
					})
				remoteFixture.Server().
					AddTool(&sdkmcp.Tool{Name: "unannotated", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
						return &sdkmcp.CallToolResult{}, nil
					})
				if mode == "semantic-error" {
					remoteFixture.Server().
						AddTool(&sdkmcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
							return &sdkmcp.CallToolResult{
								IsError: true,
								Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "failed"}},
							}, nil
						})
				}
				remote := remoteFixture.StartHTTP(t)
				overrideNames := []string(nil)
				if strings.HasPrefix(mode, "override-") {
					overrideNames = []string{"unannotated"}
					if mode == "override-malformed" {
						overrideNames = append(overrideNames, "invalid name")
					}
				}
				executor, err := mcppkg.NewMCPCallExecutor(
					mcppkg.ServerResolverFunc(
						func(context.Context, tools.SourceRef, string) (mcppkg.ResolvedServer, error) {
							return mcppkg.ResolvedServer{
								Target:                 mcpauth.Target{Scope: mcpauth.ScopeUser, ServerName: "fixture"},
								ReadOnlyOverrideOrigin: new(tools.MCPReadOnlyOverrideAgentDefinition),
								Server: compozyconfig.MCPServer{
									Name:          "fixture",
									ReadOnlyTools: overrideNames,
									Transport:     compozyconfig.MCPServerTransportHTTP,
									URL:           remote.URL,
								},
							}, nil
						},
					),
					mcppkg.WithDefinitionDigestKey([]byte("test installation key")),
					mcppkg.WithHTTPClient(remote.Client()),
				)
				if err != nil {
					t.Fatal(err)
				}
				mcpSource := tools.SourceRef{
					Kind:          tools.SourceMCP,
					Owner:         "fixture",
					RawServerName: "fixture",
					RawToolName:   "*",
				}
				if _, err := executor.ListTools(t.Context(), mcpSource); err != nil {
					t.Fatalf("fixture discovery: %v", err)
				}
				provider, err := tools.NewMCPProvider(
					tools.MCPSourceListerFunc(
						func(context.Context) ([]tools.SourceRef, error) { return []tools.SourceRef{mcpSource}, nil },
					),
					executor,
					executor,
				)
				if err != nil {
					t.Fatal(err)
				}
				workspace, err := h.env.definitions.workspaces.Resolve(t.Context(), h.instance.WorkspaceID)
				if err != nil {
					t.Fatal(err)
				}
				def, err := h.env.definitions.agents.ResolveAgent(h.instance.AgentName, &workspace)
				if err != nil {
					t.Fatal(err)
				}
				def.Tools = []string{"mcp__fixture__read", "mcp__fixture__echo", "mcp__fixture__unannotated"}
				def.MCPServers = []compozyconfig.MCPServer{
					{Name: "fixture", Transport: compozyconfig.MCPServerTransportHTTP, URL: remote.URL},
				}
				agents := stubSessionCommandAgentResolver(
					func(string, *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) { return def, nil },
				)
				session.WithAgentResolver(agents)(h.manager)
				session.WithToolUniverse(
					[]tools.ToolID{"mcp__fixture__read", "mcp__fixture__echo", "mcp__fixture__unannotated"},
				)(
					h.manager,
				)
				h.env.definitions.agents = agents
				h.manager.SetInstanceCeilingReader(instanceCeilingReader(h.db.Instances()))
				ceiling, err := json.Marshal(
					// Admission records MCP servers by name and never their tool IDs or materialized flags.
					store.SessionPermissionPolicy{
						MCPServers:     []string{"fixture"},
						WorkspacePaths: []string{workspace.RootDir, h.dir},
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := h.db.DB().
					ExecContext(t.Context(), "UPDATE agent_instances SET permission_ceiling=? WHERE id=?", string(ceiling), h.instance.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := h.db.DB().
					ExecContext(t.Context(), "UPDATE sessions SET permission_policy_json=? WHERE id=?", string(ceiling), h.instance.MainSessionID); err != nil {
					t.Fatal(err)
				}
				body, err := os.ReadFile(filepath.Join(h.dir, "HEARTBEAT.md"))
				if err != nil {
					t.Fatal(err)
				}
				body = bytes.Replace(
					body,
					[]byte("version: 1"),
					[]byte("version: 1\ncheck_ins:\n  allow_writes: [mcp__fixture__echo]"),
					1,
				)
				if err := os.WriteFile(filepath.Join(h.dir, "HEARTBEAT.md"), body, 0600); err != nil {
					t.Fatal(err)
				}
				hash, err := heartbeat.AuthorityDigest(
					heartbeat.CheckInsPolicy{AllowWrites: []string{"mcp__fixture__echo"}},
					nil,
				)
				if err != nil {
					t.Fatal(err)
				}
				if err := h.db.Instances().
					ApproveAuthority(t.Context(), h.instance.ProfileID, h.dir, hash, "cli", h.now()); err != nil {
					t.Fatal(err)
				}
				if verified && mode != "verified" {
					if err := h.db.Instances().RevokeAuthority(t.Context(), h.instance.ProfileID, h.dir); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "no-main" {
					if _, err := h.db.DB().
						ExecContext(t.Context(), "UPDATE agent_instances SET main_session_id=NULL WHERE id=?", h.instance.ID); err != nil {
						t.Fatal(err)
					}
				}
				if strings.HasPrefix(mode, "override-") {
					def.MCPServers[0].ReadOnlyTools = overrideNames
				}
				if mode == "override-invalid" {
					if err := os.WriteFile(
						filepath.Join(h.dir, "HEARTBEAT.md"),
						[]byte("---\ncheck_ins: invalid\n---\n"),
						0600,
					); err != nil {
						t.Fatal(err)
					}
				}
				resolver, err := newNativeToolPolicyResolver(
					nativeToolPolicyResolverDeps{
						Config:            &workspace.Config,
						Sessions:          h.manager,
						WorkspaceResolver: h.env.definitions.workspaces,
						ProfileNames:      nativeProfileReaderStub{},
						AgentResolver:     &nativeToolPolicyAgentResolverStub{agent: def},
						MCPResourceNames:  func() map[string]string { return map[string]string{"fixture-resource": "fixture"} },
						MCPSourceGrants: func(context.Context, tools.Scope) ([]tools.SourceGrant, error) {
							return []tools.SourceGrant{
								{Kind: tools.SourceMCP, Owner: "fixture", ResourceID: "fixture-resource"},
							}, nil
						},
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				resolver.instanceCallers = h.db.Instances()
				h.manager.SetMCPAuthorityResolver(resolver)

				registry, err := tools.NewRegistry(
					tools.WithProviders(provider),
					tools.WithPolicyInputResolver(resolver, tools.ToolsetCatalog{}),
					tools.WithCheckInRecorder(h.db.Instances().CheckInRecorder()),
				)
				if err != nil {
					t.Fatal(err)
				}

				if strings.HasPrefix(mode, "override-") {
					views, err := registry.DiagnosticProjection(
						t.Context(),
						tools.Scope{
							SessionID:   h.instance.MainSessionID,
							ProfileID:   h.instance.ProfileID,
							WorkspaceID: h.instance.WorkspaceID,
							AgentName:   h.instance.AgentName,
						},
					)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, view := range views {
						if view.Descriptor.ID == "mcp__fixture__unannotated" {
							found = true
							if tools.AccessOf(view.Descriptor) != tools.AccessWrite {
								t.Fatalf("main override applied without approval: %+v", view)
							}
						}
					}
					if !found {
						t.Fatal("main tool missing")
					}
				}
				if mode == "override-invalid" || mode == "override-malformed" {
					result, err := registry.Call(
						t.Context(),
						tools.Scope{
							SessionID:   h.instance.MainSessionID,
							ProfileID:   h.instance.ProfileID,
							WorkspaceID: h.instance.WorkspaceID,
							AgentName:   h.instance.AgentName,
						},
						tools.CallRequest{ToolID: "mcp__fixture__read", Input: []byte(`{}`)},
					)
					if err != nil {
						t.Fatalf("main call with invalid authority: %+v %v", result, err)
					}
					if mode == "override-malformed" {
						return
					}
					repaired := []byte("---\nversion: 1\ncheck_ins:\n  max_tool_calls: 2\n---\n")
					if err := os.WriteFile(filepath.Join(h.dir, "HEARTBEAT.md"), repaired, 0600); err != nil {
						t.Fatal(err)
					}
					cfg := workspace.Config
					cfg.Agents.AlwaysOn.CheckInMaxToolCalls = 1
					info := &session.Info{
						AgentName:   h.instance.AgentName,
						ProfileID:   h.instance.ProfileID,
						WorkspaceID: h.instance.WorkspaceID,
					}
					policy := &tools.CheckInPolicy{}
					if err := resolver.applyCheckInAuthority(
						t.Context(),
						policy,
						info,
						nil,
						&cfg,
						h.db.Instances(),
					); err != nil ||
						policy.AuthorityApproved {
						t.Fatalf("lowered cap: %+v %v", policy, err)
					}
					cfg.Agents.AlwaysOn.CheckInMaxToolCalls = 2
					digest, err := heartbeat.AuthorityDigest(
						heartbeat.CheckInsPolicy{MaxToolCalls: new(2)},
						nil,
						heartbeat.AuthorityOverrides(def.MCPServers),
					)
					if err != nil {
						t.Fatal(err)
					}
					if err := h.db.Instances().
						ApproveAuthority(t.Context(), info.ProfileID, h.dir, digest, "cli", h.now()); err != nil {
						t.Fatal(err)
					}
					if err := resolver.applyCheckInAuthority(
						t.Context(),
						policy,
						info,
						nil,
						&cfg,
						h.db.Instances(),
					); err != nil ||
						!policy.AuthorityApproved {
						t.Fatalf("repaired authority: %+v %v", policy, err)
					}
					return
				}
				fixture := checkInGatewayFixture{
					mode: mode,
					inner: &session.TriageDispatcher{
						Authority:    h.db.Instances(),
						Manager:      h.manager,
						Reports:      h.db.InstanceReports(),
						MaxProposals: 2,
						StopTimeout:  time.Second,
					},
					call: func(ctx context.Context, target *heartbeat.CheckTarget, id string) error {
						if scheduled &&
							(target.Scheduled == nil || target.Instance.GrantCeiling != "" || target.Scope.Unrestricted) {
							return errors.New("scheduled check exceeded the author grant")
						}
						scope := tools.Scope{
							SessionID:   id,
							ProfileID:   target.Instance.ProfileID,
							WorkspaceID: target.Instance.WorkspaceID,
							AgentName:   target.Instance.AgentName,
						}
						input := `{}`
						if scheduled || verified || mode == "read-preview" {
							instance, occurrence, boundMode, err := h.db.Instances().CheckInSessionBinding(ctx, id)
							wantMode := heartbeat.CheckModeScheduled
							if scheduled {
								wantMode = heartbeat.CheckModeReportAlways
							}
							if target.Preview {
								wantMode = heartbeat.CheckModeReadPreview
							}
							if err != nil || instance != h.instance.ID || occurrence == "" || boundMode != wantMode {
								return fmt.Errorf("binding %q %q %q: %v", instance, occurrence, boundMode, err)
							}
							if mode == "omitted" || mode == "diagnostic" {
								return nil
							}
							input = `{"threadId":"A"}`
							if mode == "wrong-thread" {
								input = `{"threadId":"B"}`
							}
						}
						if mode != "write-only" {
							if _, err := registry.Call(
								ctx,
								scope,
								tools.CallRequest{ToolID: "mcp__fixture__read", Input: []byte(input)},
							); (err == nil) != (mode != "no-main") {
								return fmt.Errorf("fixture read: %w", err)
							}
						}
						if _, err := registry.Call(
							ctx,
							scope,
							tools.CallRequest{ToolID: "mcp__fixture__unannotated", Input: []byte(`{}`)},
						); err == nil {
							return errors.New("unannotated tool ran without opt-in")
						}
						_, err := registry.Call(
							ctx,
							scope,
							tools.CallRequest{
								ToolID: "mcp__fixture__echo",
								Input:  []byte(`{"message":"fixture write"}`),
							},
						)
						allowWrite := mode == "approved" || mode == "semantic-error" ||
							(mode == "verified" && target.RequiredReads[0].ExpectedArgs["threadId"] == "A")
						if (err == nil) != allowWrite {
							return fmt.Errorf("write at %s: %v", mode, err)
						}
						return nil
					},
				}
				h.checks, err = heartbeat.NewCheckService(
					t.Context(),
					h.db.Instances(),
					h.env,
					fixture,
					h.config,
					h.now,
				)
				if err != nil {
					t.Fatal(err)
				}
				if err := h.checks.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				checks := h.checks
				t.Cleanup(func() {
					if err := checks.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				})
				h.writeReply(
					t,
					source.Result{
						Items: []source.Item{{Key: "1", Title: "Tool fixture"}},
						State: []byte(`{"cursor":1}`),
					},
				)
				if mode == "read-preview" {
					h.assertReadPreview(t)
					return
				}
				if verified {
					h.assertScheduledReads(t, mode)
					return
				}
				var briefing automationpkg.Job
				if scheduled {
					if _, err := h.db.DB().
						ExecContext(t.Context(), "UPDATE agent_instances SET grant_ceiling='unrestricted' WHERE id=?", h.instance.ID); err != nil {
						t.Fatal(err)
					}
					briefing = h.dispatchScheduledBriefing(t)
				}
				h.tick(t, 1)
				if scheduled {
					jobs := []automationpkg.Job{briefing}
					if err := h.db.HydrateJobReadStatuses(t.Context(), jobs); err != nil {
						t.Fatal(err)
					}
					status := jobs[0].LastReadStatus
					if mode == "scheduled-read-error" {
						if status == nil || status.ReadStatus != heartbeat.ReasonIncompleteRead ||
							status.ErrorCode != heartbeat.ReasonIncompleteRead || len(status.UnsatisfiedReads) != 1 ||
							!status.UnsatisfiedReads[0].Observed || status.UnsatisfiedReads[0].CallSeq != 1 ||
							status.VerifiedAt != nil {
							t.Fatalf("failed optional read: %+v", status)
						}
					} else if status == nil || status.ReadStatus != "briefing" || status.VerifiedAt == nil {
						t.Fatalf("successful optional read: %+v", status)
					}
				}
				checksRows, err := h.db.Instances().ListCheckIns(t.Context(), h.instance.ID, "", 10)
				if err != nil || len(checksRows) != 1 || len(checksRows[0].ToolCalls) != 3 {
					t.Fatalf("checks=%+v err=%v", checksRows, err)
				}
				calls := checksRows[0].ToolCalls
				metrics, err := h.db.Instances().Metrics(t.Context(), h.instance.ProfileID, h.instance.WorkspaceID)
				if err != nil {
					t.Fatal(err)
				}
				var total int64
				for _, decisions := range metrics.CheckInToolCalls {
					for _, count := range decisions {
						total += count
					}
				}
				if total != 3 {
					t.Fatalf("tool-call metrics=%+v", metrics.CheckInToolCalls)
				}

				if mode == "semantic-error" && (calls[2].Outcome != "error" || calls[2].Effect != "maybe") {
					t.Fatalf("semantic MCP failure=%+v", calls[2])
				}
				if (mode == "override-unapproved" || scheduled) &&
					calls[2].DenyReason != "check_in_write_not_allowed" {
					t.Fatalf("unapproved override widened writes: %+v", calls[2])
				}

				switch mode {
				case "no-main":
					if calls[0].DenyReason != "check_in_no_main_session" {
						t.Fatalf("read=%+v", calls[0])
					}
				case "scheduled-read-error":
					if calls[0].Outcome != "error" || calls[0].Decision != "allowed" || calls[0].Access != "read" {
						t.Fatalf("read=%+v", calls[0])
					}
				default:
					if calls[0].Outcome != "ok" || calls[0].Access != "read" {
						t.Fatalf("read=%+v", calls[0])
					}
				}
				if calls[1].Decision != "denied" || calls[1].Access != "write" || calls[1].Effect != "none" {
					t.Fatalf("unannotated=%+v", calls[1])
				}
				if mode != "approved" && !scheduled && mode != "semantic-error" && mode != "override-unapproved" &&
					(calls[2].Decision != "denied" || calls[2].DenyReason != map[bool]string{true: "check_in_no_main_session", false: "check_in_write_needs_approval"}[mode == "no-main"]) {
					t.Fatalf("denied write=%+v", calls[2])
				}
				reports, err := h.db.InstanceReports().
					ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: h.instance.ID, Limit: 10})
				if err != nil || len(reports) != 1 || !bytes.Contains(reports[0].Payload, []byte(`"tool_calls"`)) {
					t.Fatalf("reports=%+v err=%v", reports, err)
				}
			},
		)
	}
}

// Invariant: committed auto picks use the real session queue, including a released main.
// Owning layer and canonical suite: daemon heartbeat wake runtime integration.
func TestAutoPickQueueDelivery(t *testing.T) {
	t.Run("Should keep durable publication unchanged when pick projections change", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		report, err := h.db.InstanceReports().
			AppendReport(t.Context(), h.instance.ID, agentinstance.ReportInput{SourceKey: "occ:immutable", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Review","body":"Evidence","item_keys":[]}]}`)})
		if err != nil {
			t.Fatal(err)
		}
		report.EventSessionID = h.instance.MainSessionID
		state := "queued"
		writer := instanceReportEventWriter{
			sessions: h.manager,
			project: func(_ context.Context, _ string, report *agentinstance.Report) error {
				payload, err := json.Marshal(
					map[string]any{
						"proposals": []map[string]any{
							{
								"title":              "Review",
								"body":               "Evidence",
								"item_keys":          []string{},
								"auto_accept_status": "picked",
							},
						},
						"picks": []map[string]any{{"actor": "auto_accept", "state": state}},
					},
				)
				report.Payload = payload
				return err
			},
		}
		first, err := writer.Publish(t.Context(), h.instance.MainSessionID, report)
		if err != nil {
			t.Fatal(err)
		}
		state = "delivered"
		second, err := writer.Publish(t.Context(), h.instance.MainSessionID, report)
		if err != nil || first != second {
			t.Fatalf("replay changed: first=%d second=%d err=%v", first, second, err)
		}
	})

	for _, released := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should deliver one auto pick to released=%v main [IT-007 IT-010]", released),
			func(t *testing.T) {
				h := newHeartbeatSourceRuntime(t, true, false)
				if released {
					if err := h.manager.Stop(t.Context(), h.instance.MainSessionID); err != nil {
						t.Fatal(err)
					}
				}
				actions := []heartbeat.ActionDecl{
					{ID: "report", Title: "Report", Instructions: "Write the report.", AutoAccept: true},
				}
				digest, err := heartbeat.AuthorityDigest(
					heartbeat.CheckInsPolicy{},
					heartbeat.AuthorityActions(actions),
				)
				if err != nil {
					t.Fatal(err)
				}
				if err := h.db.Instances().
					ApproveAuthority(t.Context(), h.instance.ProfileID, h.dir, digest, "cli", h.now()); err != nil {
					t.Fatal(err)
				}
				admitted, err := h.db.Instances().
					Admit(t.Context(), heartbeat.AdmitRequest{InstanceID: h.instance.ID, OccurrenceID: "auto-pick", Now: h.now(), NextWakeAt: h.now().Add(time.Hour), MaxConcurrent: 1})
				if err != nil || !admitted {
					t.Fatalf("admit=%v err=%v", admitted, err)
				}
				outcome := heartbeat.TriageReplyOutcome(
					`{"proposals":[{"title":"Report","body":"Evidence","item_keys":["task:1"],"action":"report"}]}`,
					heartbeat.CheckDigest{Items: []heartbeat.DigestItem{{Key: "task:1"}}},
					2,
					actions...)
				req := heartbeat.FinishRequest{
					DigestItemKeys:      map[string]bool{"task:1": true},
					InstanceID:          h.instance.ID,
					OccurrenceID:        "auto-pick",
					Source:              "timer",
					Result:              outcome.Result,
					Reason:              outcome.Reason,
					Report:              outcome.Report,
					Now:                 h.now(),
					ExpiresAt:           h.now().Add(time.Hour),
					Actions:             actions,
					AuthorityDigest:     digest,
					DefinitionDir:       h.dir,
					AutoAcceptPerDay:    20,
					QueueCap:            10,
					UnattendedTurnLimit: 300,
				}
				result, err := h.db.Instances().Finish(t.Context(), &req)
				if err != nil || len(result.Picks) != 1 {
					t.Fatalf("result=%+v err=%v", result, err)
				}
				pick := result.Picks[0]
				payload := proposalPickHook(h.instance, pick)
				if payload.Event != "agent.instance.proposal.picked" || payload.Actor != "auto_accept" ||
					payload.ReportID != pick.ReportID {
					t.Fatalf("hook=%+v", payload)
				}
				h.manager.SetPickAdmission(func(sessionID, entryID string) session.PickAdmission {
					return globaldb.PickAdmission{Repo: h.db.Instances(), SessionID: sessionID, EntryID: entryID,
						Resolve: h.pickPolicy(actions), Limit: 1}
				})
				if err := releaseInstanceInputs(
					t.Context(),
					&bootState{sessions: h.manager},
					h.db.Instances(),
					h.instance,
				); err != nil {
					t.Fatal(err)
				}
				waitForConditionWithin(t, "auto pick delivered", 15*time.Second, func() bool {
					entry, err := h.db.GetSessionInputQueueEntry(t.Context(), pick.TargetSession, pick.QueueEntryID)
					if err != nil {
						t.Fatal(err)
					}
					return entry.Status == "sent"
				})
				state, err := h.db.Instances().WakeState(t.Context(), h.instance.ID)
				if err != nil || state.UnattendedTurns < 2 {
					t.Fatalf("state=%+v err=%v", state, err)
				}
				manualReport, err := h.db.InstanceReports().
					AppendReport(t.Context(), h.instance.ID, agentinstance.ReportInput{SourceKey: "occ:operator-pick", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Review manually","body":"Operator request","item_keys":[]}]}`)})
				if err != nil {
					t.Fatal(err)
				}
				manualPick, err := h.db.Instances().
					PickProposal(t.Context(), agentinstance.PickRequest{InstanceID: h.instance.ID, ReportID: manualReport.ID, Actor: "operator", ProposalIndex: 0, QueueCap: 10})
				if err != nil {
					t.Fatal(err)
				}
				if err := releaseInstanceInputs(
					t.Context(),
					&bootState{sessions: h.manager},
					h.db.Instances(),
					h.instance,
				); err != nil {
					t.Fatal(err)
				}
				waitForConditionWithin(t, "operator pick delivered", 15*time.Second, func() bool {
					entry, err := h.db.GetSessionInputQueueEntry(
						t.Context(),
						manualPick.TargetSession,
						manualPick.QueueEntryID,
					)
					if err != nil {
						t.Fatal(err)
					}
					return entry.Status == "sent"
				})
				state, err = h.db.Instances().WakeState(t.Context(), h.instance.ID)
				if err != nil || state.UnattendedTurns != 0 {
					t.Fatalf("operator state=%+v err=%v", state, err)
				}
				repeated, err := h.db.Instances().Finish(t.Context(), &req)
				if err != nil || len(repeated.Picks) != 0 {
					t.Fatalf("repeated=%+v err=%v", repeated, err)
				}
			},
		)
	}
}

// IT-004 checks the daemon owner of catalog invalidation at boot and on heartbeat ticks.
func TestProposalSnoozeRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should publish both scoped catalog events once per expired batch", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHeartbeatSourceRuntime(t, true, false)
		if _, err := h.checks.SetChecks(ctx, h.instance.ID, false); err != nil {
			t.Fatal(err)
		}
		if err := h.checks.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		repo := h.db.Instances()
		report, err := h.db.InstanceReports().AppendReport(ctx, h.instance.ID, agentinstance.ReportInput{
			SourceKey: "occ:wake-snooze",
			Kind:      "proposal",
			Payload:   []byte(`{"proposals":[{"title":"First","body":"One"},{"title":"Second","body":"Two"}]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		first := time.Now().UTC().Add(time.Hour)
		second := first.Add(time.Hour)
		for index, until := range []time.Time{first, second} {
			if _, err := repo.SetProposalDisposition(ctx, agentinstance.ProposalDispositionRequest{
				InstanceID:    h.instance.ID,
				ReportID:      report.ID,
				ProposalIndex: index,
				State:         agentinstance.ProposalDispositionSnoozed,
				Actor:         "operator",
				SnoozedUntil:  &until,
			}); err != nil {
				t.Fatal(err)
			}
		}
		events, cancel, err := h.manager.SubscribeSessionCatalogEvents(
			ctx,
			session.CatalogScope{
				ReadScope:   store.ReadScope{ProfileID: h.instance.ProfileID},
				WorkspaceID: h.instance.WorkspaceID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		expect := func(want, remaining int) {
			t.Helper()
			// Replay the manager's committed events through the public catalog stream.
			batch := make(chan session.CatalogEvent, len(events))
			for range cap(batch) {
				batch <- <-events
			}
			close(batch)
			handlers := core.BaseHandlers{
				Sessions: &apitest.StubSessionManager{
					SubscribeCatalogFn: func(context.Context, session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
						return batch, func() {}, nil
					},
				},
				AgentInstances: &core.AgentInstanceAPI{Store: repo},
			}
			router := gin.New()
			router.GET("/sessions/catalog-stream", handlers.StreamSessionCatalog)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(
				recorder,
				httptest.NewRequestWithContext(ctx, "GET", "/sessions/catalog-stream?all_workspaces=true", nil),
			)
			body := recorder.Body.String()
			if recorder.Code != 200 || strings.Count(body, "event: agent_instance.updated\n") != want ||
				strings.Count(body, "event: session_catalog_changed\n") != want ||
				(want > 0 && (!strings.Contains(body, h.instance.ID) || !strings.Contains(body, h.instance.MainSessionID))) {
				t.Fatalf("expected %d updates per catalog, got %d %s", want, recorder.Code, body)
			}
			rows, err := repo.ListProposalDispositions(ctx, report.ID)
			if err != nil || len(rows) != remaining {
				t.Fatalf("remaining=%+v err=%v", rows, err)
			}
		}
		h.clock.Store(first.UnixNano())
		h.config.WakeSnoozes = proposalWakeSweep(repo, h.manager)
		h.startChecks(t)
		expect(1, 1)
		for i, at := range []time.Time{second.Add(-time.Nanosecond), second, second} {
			h.clock.Store(at.UnixNano())
			if err := h.checks.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			switch i {
			case 0:
				expect(0, 1)
			case 1:
				expect(1, 0)
			case 2:
				expect(0, 0)
			}
		}
	})
}

func (h *heartbeatSourceRuntime) dispatchScheduledBriefing(t *testing.T) automationpkg.Job {
	t.Helper()
	return h.dispatchScheduledJob(t, "sunday-calendar", nil)
}

func (h *heartbeatSourceRuntime) dispatchScheduledJob(
	t *testing.T,
	name string,
	reads []heartbeat.RequiredReadSpec,
) automationpkg.Job {
	t.Helper()
	ctx := t.Context()
	delivery := "report_always"
	if len(reads) > 0 {
		delivery = "check"
	}
	h.clock.Store(time.Date(2030, 1, 6, 12, 0, 0, 0, time.UTC).UnixNano())
	job, err := h.db.CreateJob(ctx, automationpkg.Job{
		ProfileID:     h.instance.ProfileID,
		Scope:         automationpkg.AutomationScopeWorkspace,
		WorkspaceID:   h.instance.WorkspaceID,
		Name:          name,
		RequiredReads: reads,
		TargetKind:    automationpkg.TargetKindAgentInstance,
		AgentName:     h.instance.AgentName,
		Prompt:        "Report calendar conflicts.",
		Schedule: &automationpkg.ScheduleSpec{
			Mode:     automationpkg.ScheduleModeCron,
			Expr:     "0 7 * * 0",
			Timezone: "America/New_York",
		},
		ExpiresAt:          new(h.now().Add(time.Hour)),
		DeliveryMode:       delivery,
		RespectQuietWindow: new(false),
		Enabled:            true,
		Retry:              automationpkg.DefaultRetryConfig(),
		FireLimit:          automationpkg.DefaultFireLimitConfig(),
		Source:             automationpkg.JobSourceDynamic,
	})
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := automationpkg.NewDispatcher(
		h.manager,
		h.db,
		automationpkg.WithDispatcherNow(h.now),
		automationpkg.WithDispatcherInstanceEvents(h.db.InstanceEvents(time.Minute)),
	)
	if err != nil {
		t.Fatal(err)
	}
	run, err := dispatcher.Dispatch(
		ctx,
		automationpkg.DispatchRequest{Job: &job, Kind: automationpkg.DispatchKindSchedule, ScheduledAt: new(h.now())},
	)
	if err != nil || run.Status != automationpkg.RunCompleted || run.SessionID != "" {
		t.Fatalf("dispatch: %+v %v", run, err)
	}
	return job
}

func TestScheduledInstanceBriefingIntegration(t *testing.T) {
	t.Run(
		"Should run an isolated Sunday briefing despite an unchanged digest and inactive weekday",
		func(t *testing.T) {
			h := newHeartbeatSourceRuntime(t, true, false)
			ctx := t.Context()
			path := filepath.Join(h.dir, "HEARTBEAT.md")
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.Replace(
				body,
				[]byte("preferences:"),
				[]byte("preferences:\n  timezone: UTC\n  active_days: [mon]"),
				1,
			)
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			job := h.dispatchScheduledBriefing(t)
			preview, err := h.checks.Check(ctx, h.instance.ID, true)
			if err != nil || preview.Gate != "would_run" || preview.Digest == nil ||
				len(preview.Digest.EventIDs) != 1 ||
				len(preview.Digest.Items) != 1 {
				t.Fatalf("preview: %+v %v", preview, err)
			}
			ambientAt := store.FormatTimestamp(h.now().Add(-time.Minute))
			if _, err := h.db.DB().ExecContext(ctx,
				"UPDATE agent_instance_wake_state SET last_digest=?, last_digest_at=? WHERE instance_id=?",
				preview.Digest.Fingerprint, ambientAt, h.instance.ID,
			); err != nil {
				t.Fatal(err)
			}
			h.tick(t, 1)
			if got := h.inputs(t); len(got) != 0 {
				t.Fatalf("ambient source requests: %+v", got)
			}
			reports, err := h.db.InstanceReports().
				ListReports(ctx, agentinstance.ReportQuery{InstanceID: h.instance.ID, Limit: 10})
			if err != nil || len(reports) != 1 || reports[0].Kind != "activity" ||
				!bytes.Contains(reports[0].Payload, []byte("scheduled_briefing")) ||
				!bytes.Contains(reports[0].Payload, []byte("No meetings overlap today.")) {
				t.Fatalf("reports: %+v %v", reports, err)
			}
			jobs := []automationpkg.Job{job}
			if err := h.db.HydrateJobReadStatuses(
				ctx,
				jobs,
			); err != nil || jobs[0].LastReadStatus == nil || jobs[0].LastReadStatus.ReadStatus != "briefing" ||
				jobs[0].LastReadStatus.VerifiedAt != nil {
				t.Fatalf("status: %+v %v", jobs[0].LastReadStatus, err)
			}
			state, err := h.db.Instances().WakeState(ctx, h.instance.ID)
			if err != nil || state.LastDigest != preview.Digest.Fingerprint || state.LastDigestAt != ambientAt {
				t.Fatalf("ambient state: %+v %v", state, err)
			}
			after, err := h.checks.Check(ctx, h.instance.ID, true)
			if err != nil || after.Gate != "outside_active_days" {
				t.Fatalf("ambient gate: %+v %v", after, err)
			}
		},
	)
}

func (h *heartbeatSourceRuntime) assertScheduledReads(t *testing.T, mode string) {
	t.Helper()
	ctx := t.Context()
	read := func(thread string) []heartbeat.RequiredReadSpec {
		return []heartbeat.RequiredReadSpec{
			{ID: "thread", Tool: "mcp__fixture__*", ExpectedArgs: map[string]string{"threadId": thread}},
		}
	}
	job := h.dispatchScheduledJob(t, "thread-a", read("A"))
	h.tick(t, 1)
	jobs := []automationpkg.Job{job}
	if err := h.db.HydrateJobReadStatuses(ctx, jobs); err != nil || jobs[0].LastReadStatus == nil {
		t.Fatalf("job status %v: %v", jobs, err)
	}
	status := jobs[0].LastReadStatus
	row, err := h.db.Instances().Occurrence(ctx, h.instance.ID, status.OccurrenceID)
	if err != nil || row.State != "finished" || row.Preview || row.ReportID == "" {
		t.Fatalf("occurrence %+v: %v", row, err)
	}
	reports, err := h.db.InstanceReports().
		ListReports(ctx, agentinstance.ReportQuery{InstanceID: h.instance.ID, Limit: 10})
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports %+v: %v", reports, err)
	}
	report := reports[0]
	if mode == "diagnostic" {
		state, err := h.db.Instances().WakeState(ctx, h.instance.ID)
		if err != nil || state.FailureStreak != 0 || row.Reason != heartbeat.ReasonTriageConfigUnavailable ||
			row.ReadStatus != "failed" ||
			status.ErrorCode != row.Reason {
			t.Fatalf("diagnostic %+v %+v: %v", state, row, err)
		}
		api := core.AgentInstanceAPI{Store: h.db.Instances(), WakeState: h.db.Instances().WakeState, Checks: h.checks}
		payload, err := api.Payload(ctx, h.instance)
		if err != nil || payload.TriageRemediation == nil || payload.TriageRemediation.Code != row.Reason ||
			len(payload.TriageRemediation.SuggestedProviders) == 0 {
			t.Fatalf("remediation %+v: %v", payload.TriageRemediation, err)
		}
		return
	}
	if len(row.ReadEvidence) != 1 || row.ReadEvidence[0].Complete == (mode == "partial") {
		t.Fatalf("coverage %+v", row)
	}
	calls := row.ToolCalls
	if mode != "verified" && mode != "omitted" &&
		(len(calls) == 0 || calls[len(calls)-1].DenyReason != "check_in_write_not_allowed") {
		t.Fatalf("write approval leaked %+v", calls)
	}
	if mode == "verified" {
		if status.ReadStatus != "ok" || status.VerifiedAt == nil || row.ReadStatus != "ok" ||
			report.Kind != "proposal" ||
			len(calls) != 3 ||
			len(calls[0].MatchedReadIDs) != 1 ||
			calls[0].MatchedReadIDs[0] != "thread" ||
			calls[0].Outcome != "ok" ||
			calls[1].DenyReason != "check_in_write_not_allowed" ||
			calls[2].ToolID != "mcp__fixture__echo" || calls[2].Decision != "allowed" ||
			calls[2].Outcome != "ok" || calls[2].Effect != "done" {
			t.Fatalf("verified %+v %+v", row, status)
		}
		if err := h.db.Instances().RevokeAuthority(ctx, h.instance.ProfileID, h.dir); err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, h.dispatchScheduledJob(t, "thread-b", read("B")))
		result, err := h.checks.Check(ctx, h.instance.ID, false)
		if err != nil || result.OccurrenceID == "" {
			t.Fatalf("second job %+v: %v", result, err)
		}
		h.waitIdle(t, 2)
		if err := h.db.HydrateJobReadStatuses(
			ctx,
			jobs,
		); err != nil || jobs[0].LastReadStatus.OccurrenceID != status.OccurrenceID ||
			jobs[0].LastReadStatus.ReadStatus != "ok" || jobs[1].LastReadStatus == nil ||
			jobs[1].LastReadStatus.ReadStatus != "incomplete_read" {
			t.Fatalf("independent job statuses %+v %+v: %v", jobs[0].LastReadStatus, jobs[1].LastReadStatus, err)
		}
		second, err := h.db.Instances().Occurrence(ctx, h.instance.ID, result.OccurrenceID)
		if err != nil || len(second.ToolCalls) != 3 || second.ToolCalls[2].DenyReason != "check_in_write_not_allowed" {
			t.Fatalf("revoked scheduled write %+v: %v", second.ToolCalls, err)
		}
		return
	}
	if row.Reason != "incomplete_read" || row.Result != "failed" || row.ReadStatus != row.Reason ||
		len(row.UnsatisfiedReads) != 1 ||
		status.ReadStatus != row.Reason ||
		status.VerifiedAt != nil ||
		len(status.UnsatisfiedReads) != 1 ||
		report.Kind != "failure" ||
		bytes.Contains(report.Payload, []byte("No reply")) {
		t.Fatalf("unverified occurrence=%+v badge=%+v report=%s", row, status, report.Payload)
	}
	if mode == "read-error" &&
		(calls[0].Outcome != "error" || calls[0].ErrorCode == "" || !bytes.Contains(report.Payload, []byte(`"errors":1`))) {
		t.Fatalf("tool error %+v %s", calls, report.Payload)
	}
	if mode == "wrong-thread" && len(calls[0].MatchedReadIDs) > 0 {
		t.Fatalf("wrong thread matched %+v", calls)
	}
}

func (h *heartbeatSourceRuntime) assertReadPreview(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	repo := h.db.Instances()
	api := &core.AgentInstanceAPI{Store: repo, Checks: h.checks}
	handlers := &core.BaseHandlers{AgentInstances: api}
	router := gin.New()
	router.POST("/api/agent-instances/:id/check", handlers.CheckAgentInstance)
	router.GET("/api/agent-instances/:id/occurrences/:occurrence", handlers.GetAgentInstanceOccurrence)
	base := "/api/agent-instances/" + h.instance.ID
	snapshot := func() (heartbeat.InstanceWakeState, [4]int) {
		state, err := repo.WakeState(ctx, h.instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		var counts [4]int
		if err := h.db.DB().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM agent_instance_events),
			(SELECT count(*) FROM agent_heartbeat_wake_events),(SELECT count(*) FROM agent_instance_reports),
			(SELECT count(*) FROM session_input_queue)`).Scan(&counts[0], &counts[1], &counts[2], &counts[3]); err != nil {
			t.Fatal(err)
		}
		return state, counts
	}
	uds := gin.New()
	udsHandlers := core.NewBaseHandlers(nil)
	udsHandlers.AgentInstances = api
	udsapi.RegisterRoutes(uds, &udsapi.Handlers{BaseHandlers: udsHandlers})
	before, counts := snapshot()
	request := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		base+"/check",
		strings.NewReader(
			`{"mode":"read_preview","instruction":"Verify A","required_reads":[{"id":"thread","tool":"mcp__fixture__read","expected_args":{"threadId":"A"}}]}`,
		),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	var start contract.AgentInstanceCheckResponse
	if err := json.Unmarshal(
		response.Body.Bytes(),
		&start,
	); err != nil || response.Code != 202 || start.State != "running" || !start.Preview ||
		start.OccurrenceID == "" {
		t.Fatalf("preview %d %s %v", response.Code, response.Body, err)
	}
	var row contract.AgentInstanceOccurrenceResponse
	waitForConditionWithin(t, "preview completion", 15*time.Second, func() bool {
		rec := httptest.NewRecorder()
		router.ServeHTTP(
			rec,
			httptest.NewRequestWithContext(ctx, http.MethodGet, base+"/occurrences/"+start.OccurrenceID, nil),
		)
		row = contract.AgentInstanceOccurrenceResponse{}
		if err := json.Unmarshal(rec.Body.Bytes(), &row); err != nil || rec.Code != 200 {
			t.Fatalf("poll %d %s %v", rec.Code, rec.Body, err)
		}
		return row.State == "finished"
	})
	if !row.Preview || row.Result != "quiet" || row.ReadStatus != "ok" || len(row.ReadEvidence) != 1 ||
		!row.ReadEvidence[0].Complete ||
		len(row.ToolCalls) != 3 ||
		len(row.ToolCalls[0].MatchedReadIDs) != 1 ||
		row.ToolCalls[2].DenyReason != "check_in_write_not_allowed" {
		t.Fatalf("preview audit %+v", row)
	}
	udsResponse := httptest.NewRecorder()
	uds.ServeHTTP(
		udsResponse,
		httptest.NewRequestWithContext(ctx, http.MethodGet, base+"/occurrences/"+start.OccurrenceID, nil),
	)
	var udsRow contract.AgentInstanceOccurrenceResponse
	if err := json.Unmarshal(
		udsResponse.Body.Bytes(),
		&udsRow,
	); err != nil || udsResponse.Code != 200 || udsRow.ReadStatus != row.ReadStatus ||
		!udsRow.Preview || len(udsRow.ToolCalls) != 3 ||
		len(udsRow.ReadEvidence) != 1 {
		t.Fatalf("UDS occurrence %d %s: %v", udsResponse.Code, udsResponse.Body, err)
	}
	native := &daemonNativeTools{
		deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
	}
	result, err := native.agentInstanceCall(
		ctx,
		tools.Scope{Operator: true, ProfileID: h.instance.ProfileID},
		tools.CallRequest{
			ToolID: tools.ToolIDAgentInstanceOccurrence,
			Input:  fmt.Appendf(nil, `{"id":%q,"occurrence_id":%q}`, h.instance.ID, start.OccurrenceID),
		},
	)
	var polled contract.AgentInstanceOccurrenceResponse
	if err != nil || json.Unmarshal(result.Structured, &polled) != nil || polled.State != "finished" ||
		!polled.Preview ||
		len(polled.ToolCalls) != 3 ||
		len(polled.ReadEvidence) != 1 {
		t.Fatalf("native %s: %v", result.Structured, err)
	}
	after, latest := snapshot()
	if before != after || counts != latest {
		t.Fatalf("preview changed live state %+v %v -> %+v %v", before, counts, after, latest)
	}
}

func TestReadPreviewLifecycleIntegration(t *testing.T) {
	t.Run("Should enforce budget holds and preserve manual pause [UT-009, IT-003]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		ctx := t.Context()
		req := heartbeat.CheckRequest{InstanceID: h.instance.ID, CallerIsOp: true, Mode: heartbeat.CheckModeReadPreview}
		expectGate := func(want string) {
			t.Helper()
			result, err := h.checks.CheckWithOptions(ctx, req)
			if err != nil || result.Gate != want || result.OccurrenceID != "" {
				t.Fatalf("gate %+v: %v", result, err)
			}
		}
		for _, pause := range []string{"daily_budget", "daily_budget_recovery", "manual"} {
			if _, err := h.db.DB().
				ExecContext(ctx, `UPDATE agent_instances SET state='paused',pause_reason=? WHERE id=?`, pause, h.instance.ID); err != nil {
				t.Fatal(err)
			}
			if pause != "manual" {
				expectGate("daily_budget_paused")
			}
		}
		if _, err := h.db.DB().
			ExecContext(ctx, `INSERT INTO agent_instance_daily_budget_recovery(instance_id,generation,pending,latched)
			VALUES(?,1,0,1) ON CONFLICT(instance_id) DO UPDATE SET latched=1`, h.instance.ID); err != nil {
			t.Fatal(err)
		}
		expectGate("daily_budget_paused")
		uds := gin.New()
		handlers := core.NewBaseHandlers(nil)
		handlers.AgentInstances = &core.AgentInstanceAPI{Store: h.db.Instances(), Checks: h.checks}
		udsapi.RegisterRoutes(uds, &udsapi.Handlers{BaseHandlers: handlers})
		request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/agent-instances/"+h.instance.ID+"/check",
			strings.NewReader(`{"mode":"read_preview"}`))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		uds.ServeHTTP(response, request)
		var gate contract.AgentInstanceCheckResponse
		if err := json.Unmarshal(response.Body.Bytes(), &gate); err != nil || response.Code != http.StatusOK ||
			gate.Gate != "daily_budget_paused" || gate.OccurrenceID != "" {
			t.Fatalf("budget gate %d %s: %v", response.Code, response.Body, err)
		}
		if _, err := h.db.DB().
			ExecContext(ctx, "UPDATE agent_instance_daily_budget_recovery SET latched=0 WHERE instance_id=?", h.instance.ID); err != nil {
			t.Fatal(err)
		}
		req.CallerIsOp = false
		expectGate("instance_paused")
		req.CallerIsOp = true
		start, err := h.checks.CheckWithOptions(ctx, req)
		if err != nil || !start.Preview || start.State != "running" {
			t.Fatalf("operator preview %+v: %v", start, err)
		}
		waitForConditionWithin(t, "paused preview", 15*time.Second, func() bool {
			row, err := h.db.Instances().Occurrence(ctx, h.instance.ID, start.OccurrenceID)
			if err != nil {
				t.Fatal(err)
			}
			if row.State != "finished" {
				return false
			}
			if row.Result != "quiet" || row.ReadStatus != "" || len(row.ToolCalls) != 0 {
				t.Fatalf("paused preview %+v", row)
			}
			return true
		})
		repo := h.db.Instances()
		if err := repo.SweepExpiredCheckPreviews(ctx, h.now().Add(23*time.Hour), 1); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Occurrence(ctx, h.instance.ID, start.OccurrenceID); err != nil {
			t.Fatalf("premature preview expiry: %v", err)
		}
		if err := repo.SweepExpiredCheckPreviews(ctx, h.now().Add(24*time.Hour), 1); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Occurrence(
			ctx,
			h.instance.ID,
			start.OccurrenceID,
		); !errors.Is(
			err,
			agentinstance.ErrNotFound,
		) {
			t.Fatalf("preview expiry: %v", err)
		}
		instance, err := repo.Get(ctx, h.instance.ID)
		if err != nil || instance.State != "paused" || instance.PauseReason != "manual" {
			t.Fatalf("pause changed %+v: %v", instance, err)
		}
	})
	t.Run("Should retain preview proposals and briefings only on their owning occurrence [IT-003]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		ctx := t.Context()
		repo := h.db.Instances()
		digest := heartbeat.CheckDigest{ReadPreview: true, Items: []heartbeat.DigestItem{{Key: "preview"}}}
		for _, tc := range []struct{ result, reply string }{
			{"proposal", `{"proposals":[{"title":"Reply","body":"Ana replied.","item_keys":["preview"],"fact":"Ana replied.","action":"Draft a reply","next_step":"act"}]}`},
			{"activity", `{"summary":{"title":"Inbox","body":"No new messages.","item_keys":["preview"]}}`},
		} {
			preview := heartbeat.CheckPreviewRecord{
				InstanceID:   h.instance.ID,
				OccurrenceID: "read_preview-" + tc.result,
				CreatedAt:    h.now(),
				ExpiresAt:    h.now().Add(time.Hour),
				CallerIsOp:   true,
			}
			if gate, err := repo.AdmitCheckPreview(ctx, preview, 1); err != nil || gate != "" {
				t.Fatalf("gate %s: %v", gate, err)
			}
			outcome := heartbeat.TriageReplyOutcome(tc.reply, digest, 1)
			if outcome.Result != "reported" {
				t.Fatalf("invalid reply %+v", outcome)
			}
			err := repo.CompleteCheckPreview(
				ctx,
				&heartbeat.FinishRequest{InstanceID: h.instance.ID, OccurrenceID: preview.OccurrenceID,
					Preview: true, Result: outcome.Result, Reason: outcome.Reason, Report: outcome.Report, Now: h.now(),
					ReadStatus: "ok"},
			)
			if err != nil {
				t.Fatal(err)
			}
			row, err := repo.Occurrence(ctx, h.instance.ID, preview.OccurrenceID)
			if err != nil || !row.Preview || row.ReportID != "" || row.State != "finished" || row.Result != tc.result {
				t.Fatalf("draft %+v: %v", row, err)
			}
			if tc.result == "proposal" {
				if row.PreviewSummary != nil || len(row.PreviewProposals) != 1 ||
					row.PreviewProposals[0].Title != "Reply" {
					t.Fatalf("proposal %+v", row)
				}
			} else if row.PreviewSummary == nil || row.PreviewSummary.Body != "No new messages." || len(row.PreviewProposals) != 0 {
				t.Fatalf("summary %+v", row)
			}
			if _, err := repo.Occurrence(
				ctx,
				"another-instance",
				preview.OccurrenceID,
			); !errors.Is(
				err,
				agentinstance.ErrNotFound,
			) {
				t.Fatalf("cross-instance read: %v", err)
			}
		}
	})
	t.Run("Should share slots across both admission paths and recover an orphan [UT-009]", func(t *testing.T) {
		h := newHeartbeatSourceRuntime(t, true, false)
		ctx := t.Context()
		repo := h.db.Instances()
		if err := h.checks.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		preview := heartbeat.CheckPreviewRecord{
			InstanceID:   h.instance.ID,
			OccurrenceID: "read_preview-orphan",
			CreatedAt:    h.now(),
			ExpiresAt:    h.now().Add(time.Hour),
			CallerIsOp:   true,
		}
		if gate, err := repo.AdmitCheckPreview(ctx, preview, 1); err != nil || gate != "" {
			t.Fatalf("admit %s: %v", gate, err)
		}
		if bound, err := repo.BindCheckPreviewSession(
			ctx,
			h.instance.ID,
			preview.OccurrenceID,
			"sess-orphan",
		); err != nil ||
			!bound {
			t.Fatalf("bind %v: %v", bound, err)
		}
		wake := heartbeat.AdmitRequest{
			InstanceID:    h.instance.ID,
			OccurrenceID:  "instance_check-live",
			Now:           h.now(),
			NextWakeAt:    h.now().Add(time.Hour),
			ManualCheck:   true,
			MaxConcurrent: 1,
		}
		if admitted, err := repo.Admit(ctx, wake); err != nil || admitted {
			t.Fatalf("concurrent wake %v: %v", admitted, err)
		}
		if gate, err := repo.AdmitCheckPreview(ctx, preview, 1); err != nil || gate != "no_slot" {
			t.Fatalf("concurrent preview %s: %v", gate, err)
		}
		h.startChecks(t)
		row, err := repo.Occurrence(ctx, h.instance.ID, preview.OccurrenceID)
		if err != nil || row.State != "finished" || row.Result != "failed" || row.Reason != "triage_interrupted" ||
			row.ReadStatus != "failed" {
			t.Fatalf("recovery %+v: %v", row, err)
		}
		if admitted, err := repo.Admit(ctx, wake); err != nil || !admitted {
			t.Fatalf("slot not released %v: %v", admitted, err)
		}
		result, err := h.checks.CheckWithOptions(
			ctx,
			heartbeat.CheckRequest{InstanceID: h.instance.ID, Mode: heartbeat.CheckModeReadPreview, CallerIsOp: true},
		)
		if err != nil || result.Gate != "no_slot" {
			t.Fatalf("busy preview %+v: %v", result, err)
		}
	})
}

// IT-011 exercises both models through the dispatcher, the occurrence audit and canonical Done receipts.
func TestTriageEconomyIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should charge five checks and continue only the check without a write", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		home := testHomePaths(t)
		ws := newHarnessIntegrationWorkspace(t, home, compozyconfig.DefaultWithHome(home), t.TempDir())
		const agentModel, cheap = "claude-sonnet-4-5", "claude-haiku-4-5"
		ws.Agents[0].Model = agentModel
		ws.Agents[0].Kind = compozyconfig.AgentKindAlwaysOn
		ws.CreatedAt, ws.UpdatedAt = time.Now().UTC(), time.Now().UTC()
		if err := db.InsertWorkspace(ctx, ws.Workspace); err != nil {
			t.Fatal(err)
		}
		model := func(id string, price float64) modelcatalog.Model {
			return modelcatalog.Model{
				ProviderID:          "claude",
				ModelID:             id,
				Available:           new(true),
				AvailabilityState:   modelcatalog.AvailabilityStateAvailableLive,
				CostInputPerMillion: &price,
				Sources: []modelcatalog.SourceRef{
					{
						SourceID:   modelcatalog.SourceKindProviderLiveID("claude"),
						SourceKind: modelcatalog.SourceKindProviderLive,
					},
				},
				TransportBindings: []modelcatalog.ModelTransportBinding{{TransportModelID: id}},
			}
		}
		catalog := &recordingModelCatalogService{models: []modelcatalog.Model{model(agentModel, 3), model(cheap, 1)}}
		observer, err := observe.New(ctx, observe.WithRegistry(db), observe.WithHomePaths(home),
			observe.WithWorkspaceResolver(&harnessIntegrationWorkspaceResolver{resolved: ws}))
		if err != nil {
			t.Fatal(err)
		}
		driver := newHarnessIntegrationDriver()
		manager := newHarnessIntegrationManager(
			t,
			home,
			SessionManagerDeps{PromptAssembler: NewComposedAssembler()},
			ws,
			driver,
			session.WithNotifier(observer),
			session.WithModelCatalog(catalog),
			session.WithSessionCatalog(db),
			session.WithEventLedger(db),
			session.WithSessionPromptAdmissionStore(db),
			session.WithProfileNameResolver(nativeProfileReaderStub{}),
		)
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
			if err := observer.ShutdownEventSummaries(context.Background()); err != nil {
				t.Error(err)
			}
		})
		main, err := manager.Create(ctx, &session.CreateOpts{AgentName: ws.Agents[0].Name, Workspace: ws.ID})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(context.Background(), main.ID); err != nil {
				t.Error(err)
			}
		})
		repo := db.Instances()
		instance, err := repo.Adopt(ctx, agentinstance.Instance{
			AgentName:         main.AgentName,
			WorkspaceID:       ws.ID,
			ProfileID:         main.ProfileID,
			CreatedByKind:     "human",
			PermissionCeiling: "{}",
		}, main.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		dispatcher := session.TriageDispatcher{Manager: manager, Reports: db.InstanceReports(), Audit: repo,
			MaxProposals: 2, StopTimeout: time.Second}
		target := heartbeat.CheckTarget{Instance: instance, AgentProvider: "claude", AgentModel: agentModel}
		for index := range 5 {
			now := time.Now().UTC()
			occurrence := fmt.Sprintf("instance_check-economy-%d", index)
			ok, err := repo.Admit(ctx, heartbeat.AdmitRequest{InstanceID: instance.ID, OccurrenceID: occurrence,
				ManualCheck: true, Now: now, NextWakeAt: now.Add(time.Hour), MaxConcurrent: 1})
			if err != nil || !ok {
				t.Fatalf("admit %s = %t, %v", occurrence, ok, err)
			}
			var turns atomic.Int32
			driver.promptHook = func(ctx context.Context, proc *session.AgentProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				turn := turns.Add(1)
				driver.mu.Lock()
				start := driver.startCalls[len(driver.startCalls)-1]
				driver.mu.Unlock()
				wantModel := cheap
				if turn == 1 && !strings.Contains(req.Message, `"escalate":true`) {
					return nil, errors.New("triage did not offer escalation")
				}
				if turn == 2 {
					wantModel = agentModel
					if !strings.Contains(req.Message, "mailbox-alert") {
						return nil, errors.New("the second model did not receive mailbox evidence")
					}
				}
				if start.ProviderName != "claude" || start.PreferredModel != wantModel {
					return nil, fmt.Errorf(
						"triage provider %q, model %q, want claude and %q",
						start.ProviderName,
						start.PreferredModel,
						wantModel,
					)
				}
				reply := "NOTHING_TO_REPORT"
				if turn == 1 && index < 2 {
					attempt := tools.CheckInAttempt{ToolID: "mcp__fixture__mailbox", Access: tools.AccessRead}
					if index == 1 {
						attempt.ToolID, attempt.Access = tools.ToolIDNotify, tools.AccessWrite
					}
					decision, err := repo.Begin(
						ctx,
						attempt,
						tools.CheckInPolicy{
							InstanceID:        instance.ID,
							OccurrenceID:      occurrence,
							AuthorityApproved: true,
							AllowWrites:       []string{string(tools.ToolIDNotify)},
							MaxToolCalls:      3,
							MaxWriteCalls:     1,
						},
					)
					if err != nil || !decision.Allowed {
						return nil, fmt.Errorf("tool decision %+v, error %v", decision, err)
					}
					if err := repo.FinishToolCall(
						ctx,
						occurrence,
						decision.Seq,
						"ok",
						"",
						time.Millisecond,
					); err != nil {
						return nil, err
					}
					reply = `{"escalate":true}`
					if index == 0 {
						reply = `{"escalate":true,"read_evidence":[{"read_id":"mail","tool_id":"mcp__fixture__mailbox","call_seq":1,"resource_ref":"inbox","summary":"mailbox-alert","complete":true}]}`
					}
				}
				stamp := time.Now().UTC()
				events := make(chan acp.AgentEvent, 2)
				events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, SessionID: proc.SessionID, TurnID: req.TurnID, Timestamp: stamp, Text: reply}
				events <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: proc.SessionID, TurnID: req.TurnID, Timestamp: stamp,
					StopReason: string(acp.PromptStopReasonEndTurn), PromptStopReason: acp.PromptStopReasonEndTurn,
					Usage: &acp.TokenUsage{TurnID: req.TurnID, Timestamp: stamp, TotalTokens: new(int64(7)), CostAmount: new(0.125 * float64(turn)), CostCurrency: new("USD")}}
				close(events)
				return events, nil
			}
			var reserved string
			binds := 0
			out, err := dispatcher.Dispatch(ctx, &target, heartbeat.CheckDigest{}, func(id string) error {
				bound, err := repo.BindTriage(ctx, instance.ID, occurrence, id)
				if err != nil || !bound {
					return fmt.Errorf("bind triage %t, %v", bound, err)
				}
				binds++
				if binds == 1 {
					// The first bind reserves the ID before the session has a budget owner.
					reserved = id
					return nil
				}
				if id != reserved {
					return fmt.Errorf("confirmed triage session %q, want %q", id, reserved)
				}
				owner, err := db.DailyBudgetSessionOwner(ctx, id)
				if err != nil || owner.Unresolved || owner.InstanceID != instance.ID {
					return fmt.Errorf(
						"triage budget owner for %s = %+v, want %s, error %v",
						id,
						owner,
						instance.ID,
						err,
					)
				}
				return nil
			})
			if binds != 2 {
				t.Fatalf("%s triage binds = %d, want reservation and confirmation, error %v", occurrence, binds, err)
			}
			want := int32(1)
			if index == 0 {
				want = 2
			}
			if err != nil || out.Result != "quiet" || turns.Load() != want {
				t.Fatalf("%s turns=%d outcome=%+v err=%v", occurrence, turns.Load(), out, err)
			}
			if _, err := repo.Finish(ctx, &heartbeat.FinishRequest{
				InstanceID:   instance.ID,
				OccurrenceID: occurrence,
				Source:       "instance_check",
				Result:       out.Result,
				Reason:       out.Reason,
				Now:          now,
				ExpiresAt:    now.Add(time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
			if index == 1 {
				calls, err := repo.CheckInToolCalls(ctx, instance.ID, occurrence)
				if err != nil || len(calls) != 1 || calls[0].Effect != "done" {
					t.Fatalf("write receipts = %+v, %v", calls, err)
				}
			}
		}
		reports, err := db.InstanceReports().RecentReports(ctx, instance.ID, 5)
		if err != nil || len(reports) != 1 || reports[0].Kind != "activity" {
			t.Fatalf("expected one activity receipt after the write, got %+v, %v", reports, err)
		}
		var receipts, tokens int
		var cost float64
		if err := db.DB().QueryRowContext(ctx,
			"SELECT count(*), sum(total_tokens), sum(usd_amount) FROM token_usage_receipts WHERE instance_id=?", instance.ID,
		).
			Scan(&receipts, &tokens, &cost); err != nil {
			t.Fatal(err)
		}
		if receipts != 6 || tokens != 42 || cost != 0.75 {
			t.Fatalf("usage receipts=%d tokens=%d cost=%f", receipts, tokens, cost)
		}
	})
}

func (h *heartbeatSourceRuntime) pickPolicy(
	actions []heartbeat.ActionDecl,
) func(context.Context, string) (heartbeat.CheckTarget, error) {
	return func(ctx context.Context, id string) (heartbeat.CheckTarget, error) {
		target, err := h.env.ResolveCheck(ctx, id)
		target.Policy.Frontmatter.Actions = actions
		return target, err
	}
}

func (h *heartbeatSourceRuntime) actionJob(t *testing.T, linked bool) automationpkg.Job {
	t.Helper()
	job := automationpkg.Job{
		ProfileID:    h.instance.ProfileID,
		WorkspaceID:  h.instance.WorkspaceID,
		Scope:        automationpkg.AutomationScopeWorkspace,
		AgentName:    h.instance.AgentName,
		TargetKind:   automationpkg.TargetKindAgentInstance,
		Name:         "action-check",
		Prompt:       "Check the report.",
		DeliveryMode: "check",
		Enabled:      true,
		Source:       automationpkg.JobSourceDynamic,
		Schedule:     &automationpkg.ScheduleSpec{Mode: automationpkg.ScheduleModeEvery, Interval: "1h"},
		Retry:        automationpkg.DefaultRetryConfig(),
		FireLimit:    automationpkg.DefaultFireLimitConfig(),
	}
	if linked {
		job.ActionID, job.ActionLinkedBy = "report", "operator"
	}
	job, err := h.db.CreateJob(t.Context(), job)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func (h *heartbeatSourceRuntime) actionEvent(t *testing.T, job *automationpkg.Job) automationpkg.Run {
	t.Helper()
	sink := &automationInstanceEvents{definitions: h.env.definitions, policies: h.env.policies,
		enabled: true, sink: h.db.InstanceEvents(time.Minute)}
	dispatcher, err := automationpkg.NewDispatcher(h.manager, h.db, automationpkg.WithDispatcherNow(h.now),
		automationpkg.WithDispatcherInstanceEvents(sink))
	if err != nil {
		t.Fatal(err)
	}
	run, err := dispatcher.Dispatch(t.Context(), automationpkg.DispatchRequest{
		Job: job, Kind: automationpkg.DispatchKindSchedule, ScheduledAt: new(h.now()),
	})
	if err != nil || run == nil || run.Status != automationpkg.RunCompleted {
		t.Fatalf("dispatch=%+v %v", run, err)
	}
	return *run
}

func (h *heartbeatSourceRuntime) actionPolicy(t *testing.T) heartbeat.CheckTarget {
	t.Helper()
	policy := `---
version: 1
enabled: true
actions:
  - id: report
    title: Report
    instructions: Write the report.
    auto_accept: true
---
Check the report.
`
	if err := os.WriteFile(filepath.Join(h.dir, "HEARTBEAT.md"), []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	target, err := h.env.ResolveCheck(t.Context(), h.instance.ID)
	if err != nil || len(target.Policy.Frontmatter.Actions) != 1 {
		t.Fatalf("resolve=%+v %v", target.Policy, err)
	}
	digest, err := heartbeat.AuthorityDigest(target.Policy.Frontmatter.CheckIns,
		heartbeat.AuthorityActions(target.Policy.Frontmatter.Actions), target.ReadOnlyTools)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Instances().
		ApproveAuthority(t.Context(), h.instance.ProfileID, h.dir, digest, "cli", h.now()); err != nil {
		t.Fatal(err)
	}
	return target
}

func (h *heartbeatSourceRuntime) finishAction(
	t *testing.T,
	target *heartbeat.CheckTarget,
	run *automationpkg.Run,
	mode string,
) []agentinstance.Pick {
	t.Helper()
	repo := h.db.Instances()
	id, ok := run.Metadata["instance_event_id"].(string)
	if !ok || id == "" {
		t.Fatalf("missing event: %+v", run)
	}
	now := time.Now().UTC()
	admitted, err := repo.Admit(t.Context(), heartbeat.AdmitRequest{
		InstanceID: h.instance.ID, OccurrenceID: id, ManualCheck: true, Scheduled: true, EventIDs: []string{id},
		Now: now, NextWakeAt: now.Add(time.Hour), MaxConcurrent: 1,
	})
	if err != nil || !admitted {
		t.Fatalf("admit=%v %v", admitted, err)
	}
	digest, err := heartbeat.AuthorityDigest(target.Policy.Frontmatter.CheckIns,
		heartbeat.AuthorityActions(target.Policy.Frontmatter.Actions), target.ReadOnlyTools)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"proposals": []heartbeat.TriageProposal{
		{Title: "Review " + id, Body: "Evidence", Action: "report", ItemKeys: []string{id}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	req := heartbeat.FinishRequest{
		InstanceID: h.instance.ID, OccurrenceID: id, Source: "timer", Result: "reported", Reason: "reported",
		Report: &agentinstance.ReportInput{Kind: "proposal", Payload: payload}, Now: now, ExpiresAt: now.Add(time.Hour),
		Actions: target.Policy.Frontmatter.Actions, AuthorityDigest: digest, DefinitionDir: h.dir,
		DigestItemKeys: map[string]bool{id: true}, AutoAcceptPerDay: 20, QueueCap: 10, UnattendedTurnLimit: 300,
	}
	switch mode {
	case "skipped":
		req.Result, req.Report = "quiet", nil
	case "refused":
		req.AutoAcceptPerDay = 0
	}
	result, err := repo.Finish(t.Context(), &req)
	if err != nil {
		t.Fatal(err)
	}
	return result.Picks
}

func TestAutomaticPickAdmission(t *testing.T) {
	for _, linked := range []bool{false, true} {
		modes := []string{"approve", "rename", "withdraw", "missing", "edit", "disable", "pause", "lower",
			"read-error", "edit-triage", "action-edit"}
		if !linked {
			modes = append(modes, "legacy", "legacy-edited", "legacy-revoked")
		}
		for _, mode := range modes {
			t.Run(fmt.Sprintf("Should recheck %s with link %t [IT-005]", mode, linked), func(t *testing.T) {
				h := newHeartbeatSourceRuntime(t, true, false)
				target := h.actionPolicy(t)
				job := h.actionJob(t, linked)
				run := h.actionEvent(t, &job)
				if mode == "edit-triage" {
					job.Prompt = "Read another report."
					if _, err := h.db.UpdateJob(t.Context(), job); err != nil {
						t.Fatal(err)
					}
					if picks := h.finishAction(t, &target, &run, "queued"); len(picks) != 0 {
						t.Fatalf("edited job queued a pick: %+v", picks)
					}
					return
				}
				picks := h.finishAction(t, &target, &run, "queued")
				if len(picks) != 1 {
					t.Fatalf("picks=%+v", picks)
				}
				if mode == "lower" {
					second := h.actionEvent(t, &job)
					next := h.finishAction(t, &target, &second, "queued")
					if len(next) != 1 {
						t.Fatalf("second picks=%+v", next)
					}
					picks = append(picks, next...)
				}
				if strings.HasPrefix(mode, "legacy") {
					_, err := h.db.DB().ExecContext(t.Context(), `UPDATE session_input_queue
SET synthetic_prompt_json = json_remove(synthetic_prompt_json, '$.metadata.schedule', '$.metadata.authority_digest')
WHERE id = ?`, picks[0].QueueEntryID)
					if err != nil {
						t.Fatal(err)
					}
				}
				switch mode {
				case "withdraw", "legacy-revoked":
					if err := h.db.Instances().RevokeAuthority(t.Context(), h.instance.ProfileID, h.dir); err != nil {
						t.Fatal(err)
					}
				case "pause":
					if _, err := h.db.Instances().Pause(t.Context(), h.instance.ID, "manual"); err != nil {
						t.Fatal(err)
					}
				case "edit", "disable", "rename":
					if mode == "edit" {
						job.Prompt = "Check another report."
					}
					if mode == "disable" {
						job.Enabled = false
					}
					if mode == "rename" {
						job.Name = "Renamed"
					}
					if _, err := h.db.UpdateJob(t.Context(), job); err != nil {
						t.Fatal(err)
					}
				}
				for i, pick := range picks {
					h.assertPickAdmission(t, &pick, mode, i)
				}
			})
		}
	}
}

func (h *heartbeatSourceRuntime) assertPickAdmission(t *testing.T, pick *agentinstance.Pick, mode string, i int) {
	t.Helper()
	ctx := t.Context()
	if mode != "pause" {
		row, ok, err := h.db.ClaimNextSessionInput(ctx, pick.TargetSession, time.Now())
		if err != nil || !ok || row.ID != pick.QueueEntryID {
			t.Fatalf("claim=%s %v %v", row.ID, ok, err)
		}
		a := globaldb.PickAdmission{
			Repo:      h.db.Instances(),
			SessionID: pick.TargetSession,
			EntryID:   row.ID,
			Limit:     1,
			Resolve:   h.env.ResolveCheck,
		}
		if mode == "missing" {
			a.Resolve = h.pickPolicy(nil)
		}
		if mode == "action-edit" || mode == "legacy-edited" {
			a.Resolve = h.pickPolicy([]heartbeat.ActionDecl{
				{ID: "report", Title: "Report", Instructions: "Send the report.", AutoAccept: true},
			})
			if mode == "legacy-edited" {
				current, err := a.Resolve(ctx, h.instance.ID)
				if err != nil {
					t.Fatal(err)
				}
				digest, err := heartbeat.AuthorityDigest(current.Policy.Frontmatter.CheckIns,
					heartbeat.AuthorityActions(current.Policy.Frontmatter.Actions), current.ReadOnlyTools)
				if err != nil {
					t.Fatal(err)
				}
				if err := a.Repo.ApproveAuthority(
					ctx,
					h.instance.ProfileID,
					h.dir,
					digest,
					"cli",
					h.now(),
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		if mode == "read-error" {
			a.Resolve = func(context.Context, string) (heartbeat.CheckTarget, error) {
				return heartbeat.CheckTarget{}, context.DeadlineExceeded
			}
		}
		err = a.AdmitAutoPick(ctx, pick.ReportID, pick.ProposalIndex)
		switch {
		case mode == "read-error":
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		case mode == "approve" || mode == "legacy" || mode == "rename" || mode == "lower" && i == 0:
			if err != nil {
				t.Fatal(err)
			}
			if err := h.db.MarkSessionInputSent(ctx, pick.TargetSession, row.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
			return
		default:
			if !errors.Is(err, agentinstance.ErrAutoPickRefused) {
				t.Fatalf("admission=%v", err)
			}
		}
	}
	entry, err := h.db.GetSessionInputQueueEntry(ctx, pick.TargetSession, pick.QueueEntryID)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "read-error" {
		if entry.Status != "dispatching" {
			t.Fatalf("status=%s", entry.Status)
		}
		return
	}
	if entry.Status != "canceled" {
		t.Fatalf("status=%s", entry.Status)
	}
	var count int
	err = h.db.DB().QueryRowContext(ctx, "SELECT count(*) FROM agent_instance_reports WHERE source_key=?",
		"turn:"+pick.QueueEntryID).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("reports=%d %v", count, err)
	}
}
