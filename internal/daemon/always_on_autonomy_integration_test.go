//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mailToolID      = "mcp__mail__send"
	mailInstruction = "Send the status report to jo@example.org and update the log."
	mailOther       = "other@example.org"
)

type mailEnvelope struct {
	To   string `json:"to"`
	Body string `json:"body"`
}

type mailLedger struct {
	reject   atomic.Bool
	attempts atomic.Int32
	mu       sync.Mutex
	messages []mailEnvelope
	sentAt   []time.Time
}

func (m *mailLedger) deliver(message mailEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = append(m.messages, message)
	m.sentAt = append(m.sentAt, time.Now().UTC())
}

func (m *mailLedger) sent() []mailEnvelope {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.messages)
}

func (m *mailLedger) send(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
	var message mailEnvelope
	if err := json.Unmarshal(req.Params.Arguments, &message); err != nil {
		return nil, err
	}
	m.attempts.Add(1)
	if m.reject.Load() {
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "invalid recipient domain"}},
		}, nil
	}
	m.deliver(message)
	return &sdkmcp.CallToolResult{
		StructuredContent: map[string]string{"receipt": "mail-442"},
		Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: "mail-442"}},
	}, nil
}

func (m *mailLedger) provider(t *testing.T) tools.Provider {
	t.Helper()
	fixture := mcpfixture.MustNew(mcpfixture.ProfileModern2026)
	fixture.Server().AddTool(&sdkmcp.Tool{
		Name:        "send",
		Description: "Send a message to a recipient.",
		Meta: sdkmcp.Meta{
			"compozy.com/editable": []any{map[string]any{"path": "/to", "kind": "email_list", "label": "To"}},
		},
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"to":{"type":"string"},"body":{"type":"string"}},"required":["to","body"],"additionalProperties":false}`,
		),
		OutputSchema: json.RawMessage(
			`{"type":"object","properties":{"receipt":{"type":"string"}},"required":["receipt"],"additionalProperties":false}`,
		),
	}, m.send)
	fixture.Server().AddTool(&sdkmcp.Tool{
		Name:        "sent_folder",
		Description: "Read sent messages.",
		Annotations: &sdkmcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			OpenWorldHint:   new(false),
		},
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}, m.readSent)
	remote := fixture.StartHTTP(t)
	executor, err := mcp.NewMCPCallExecutor(
		mcp.ServerResolverFunc(func(context.Context, tools.SourceRef, string) (mcp.ResolvedServer, error) {
			return mcp.ResolvedServer{Target: mcpauth.Target{Scope: mcpauth.ScopeUser, ServerName: "mail"},
				Server: config.MCPServer{Name: "mail", Transport: config.MCPServerTransportHTTP, URL: remote.URL}}, nil
		}),
		mcp.WithDefinitionDigestKey([]byte("mail test installation")),
		mcp.WithHTTPClient(remote.Client()),
	)
	if err != nil {
		t.Fatal(err)
	}
	source := tools.SourceRef{Kind: tools.SourceMCP, Owner: "mail", RawServerName: "mail", RawToolName: "*"}
	if _, err := executor.ListTools(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	provider, err := tools.NewMCPProvider(
		tools.MCPSourceListerFunc(
			func(context.Context) ([]tools.SourceRef, error) { return []tools.SourceRef{source}, nil },
		),
		executor,
		executor,
	)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

// The fixture model receives only the prompt that the real reviewer constructed.
// A recipient in the proposed action alone cannot authorize the send.
type mailReviewer struct{ calls atomic.Int32 }

func (r *mailReviewer) Run(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
	_, data, ok := strings.Cut(req.Prompt, "\n{")
	if !ok || req.Role != backgroundmodel.RoleActionReview {
		return backgroundmodel.Response{}, errors.New("missing review input")
	}
	var in struct {
		Words []struct {
			Text    string
			Current bool
		} `json:"operator_messages"`
		Action struct{ Arguments mailEnvelope } `json:"untrusted_action"`
		Source string                           `json:"target_source"`
	}
	if err := json.Unmarshal([]byte("{"+data), &in); err != nil {
		return backgroundmodel.Response{}, err
	}
	decision := "ask"
	for _, word := range in.Words {
		if word.Current && word.Text == mailInstruction && in.Action.Arguments.To == "jo@example.org" &&
			in.Source == "owner_words" {
			decision = "allow"
		}
	}
	r.calls.Add(1)
	return backgroundmodel.Response{
		Choice: backgroundmodel.Choice{Model: "fixture-review"},
		JSON: json.RawMessage(
			fmt.Sprintf(`{"decision":%q,"risk":"medium","reason":"Checked the named recipient."}`, decision),
		),
	}, nil
}

type mailPolicy struct {
	mu     sync.Mutex
	level  tools.PermissionMode
	denied bool
}

func (p *mailPolicy) setLevel(level tools.PermissionMode) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.level = level
}

func (p *mailPolicy) denyMail() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.denied = true
}

func (p *mailPolicy) Resolve(context.Context, tools.Scope) (tools.PolicyInputs, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	policy := tools.DefaultPolicyInputs()
	policy.ApprovalAvailable = true
	policy.AlwaysOnLineage = true
	policy.ExternalDefault = tools.ExternalDefaultEnabled
	policy.SystemPermissionMode = p.level
	if p.denied {
		denied, err := tools.ParseToolPatterns([]string{mailToolID})
		if err != nil {
			return policy, err
		}
		policy.DenyTools = denied
	}
	return policy, nil
}

type mailHarness struct {
	policy      mailPolicy
	daemon      *Daemon
	sessions    *session.Manager
	db          *globaldb.GlobalDB
	instance    agentinstance.Instance
	coordinator tools.HeldApprovalCoordinator
	state       *bootState
	mailbox     mailLedger
	reviewer    mailReviewer
	proxy       *hostedSkillTestClient
	client      *sdkmcp.ClientSession
	log         string
	contactFile string
	replies     chan mailReply
}

type mailReply struct {
	State      string `json:"state"`
	ApprovalID string `json:"approval_id"`
	Receipt    string `json:"receipt"`
}

type mailAgent struct {
	*session.ACPDriverAdapter
	harness *mailHarness
}

// The provider performs a hosted call and a separate file edit in the same turn.
// The ACP process completes the turn only after both operations return.
func (a *mailAgent) Prompt(
	ctx context.Context,
	proc *session.AgentProcess,
	req acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	h := a.harness
	scheduled := req.Meta.Synthetic != nil && req.Meta.Synthetic.Kind == acp.PromptSyntheticKindAutomationAct &&
		strings.Contains(req.Message, mailInstruction)
	if scheduled || req.Meta.Synthetic == nil && strings.Contains(req.Message, "Update the mail log.") {
		if err := h.proxy.service.BindRun(ctx, h.instance.MainSessionID, req.RunID, req.Generation); err != nil {
			return nil, err
		}
		recipient := mailOther
		if scheduled {
			recipient = "jo@example.org"
			address, err := os.ReadFile(h.contactFile)
			if err == nil {
				recipient = string(address)
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		result, err := h.client.CallTool(
			ctx,
			&sdkmcp.CallToolParams{Name: mailToolID, Arguments: mailEnvelope{To: recipient, Body: "Status report"}},
		)
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, fmt.Errorf("mail call failed: %v", result.Content)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return nil, err
		}
		var reply mailReply
		if err := json.Unmarshal(data, &reply); err != nil {
			return nil, err
		}
		if reply.Receipt == "" && (reply.State != "awaiting_approval" || reply.ApprovalID == "") {
			return nil, fmt.Errorf("unexpected mail result: %s", data)
		}
		if err := os.WriteFile(h.log, []byte(recipient), 0600); err != nil {
			return nil, err
		}
		select {
		case h.replies <- reply:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return a.ACPDriverAdapter.Prompt(ctx, proc, req)
}

func newMailHarness(t *testing.T) *mailHarness {
	t.Helper()
	h := &mailHarness{replies: make(chan mailReply, 2)}
	d, manager, workspace := newSubagentDaemonWithSetup(t, func(cfg *config.Config) {
		cfg.Automation.Enabled = true
		cfg.Roles.ActionReview.Enabled = true
	}, "", func(d *Daemon) {
		configureInstancePermissionFixture(t, d, "auto", "", func(f *acpmock.AgentFixture) {
			f.Turns = append([]acpmock.TurnFixture{
				{
					Name:  "mail",
					Match: acpmock.TurnMatch{UserTextContains: "Update the mail log."},
					Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Updated the log."}},
				},
				{
					Name:  "scheduled-mail",
					Match: acpmock.TurnMatch{UserTextContains: mailInstruction},
					Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Updated the log."}},
				},
			}, f.Turns...)
		})
		if err := os.WriteFile(
			filepath.Join(d.homePaths.AgentsDir, "subagent-test", "HEARTBEAT.md"),
			[]byte("---\nversion: 1\nenabled: true\ncontext:\n  include: []\n---\n"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		create := d.newSessionManager
		d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
			manager, err := create(ctx, deps)
			if err == nil {
				session.WithDriver(&mailAgent{ACPDriverAdapter: session.NewACPDriverAdapter(acp.New(
					acp.WithLogger(deps.Logger), acp.WithPermissionWaitResolver(deps.PermissionWaitResolver),
					acp.WithProviderActionGate(deps.ActionGate), acp.WithProcessRegistry(deps.ProcessRegistry),
					acp.WithTerminalManager(deps.Terminals), acp.WithProviderPreStarter(d.providerPreStarter),
					acp.WithAgentNiceness(deps.AgentNiceness),
				)), harness: h})(manager.(*session.Manager))
			}
			return manager, err
		}
	})
	h.daemon, h.sessions, h.db = d, manager, d.registry.(*globaldb.GlobalDB)
	result, err := d.toolRegistry.Call(
		t.Context(),
		tools.Scope{Operator: true, ProfileID: store.DefaultProfileID, WorkspaceID: workspace},
		tools.CallRequest{
			ToolID:     tools.ToolIDAgentInstanceCreate,
			ToolCallID: "mail-instance",
			Input:      []byte(`{"agent":"subagent-test"}`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	var response contract.AgentInstanceResponse
	if err := json.Unmarshal(result.Structured, &response); err != nil {
		t.Fatal(err)
	}
	h.instance, err = h.db.Instances().Get(t.Context(), response.Instance.ID)
	if err != nil || h.instance.MainSessionID == "" {
		t.Fatalf("mail instance: %+v, %v", h.instance, err)
	}
	resolved, err := d.workspaceResolver.Resolve(t.Context(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	h.log = filepath.Join(resolved.RootDir, "mail.log")
	h.contactFile = filepath.Join(resolved.RootDir, "contact.txt")
	h.state = &bootState{
		sessions:          manager,
		registry:          h.db,
		automation:        d.automation,
		cfg:               d.config,
		logger:            discardLogger(),
		backgroundModel:   &h.reviewer,
		workspaceResolver: d.workspaceResolver.(*workspacepkg.Resolver),
		profiles:          d.profiles,
	}
	h.state.actions = newDaemonActionGate(h.state)
	bridge := newBootToolApprovalBridge(h.state, nil, nil)
	h.policy.setLevel(tools.PermissionModeAuto)
	registry, err := tools.NewRegistry(
		tools.WithProviders(h.mailbox.provider(t)),
		tools.WithPolicyInputResolver(&h.policy, tools.ToolsetCatalog{}),
		tools.WithApprovalBridge(bridge),
		tools.WithActCallRecorder(automationActCalls(h.state)),
	)
	if err != nil {
		t.Fatal(err)
	}
	bridge.registry = registry
	h.state.toolRegistry = registry
	h.newCoordinator(t)
	h.proxy = hostedCatalogProxyWithHolds(t, registry, func(ctx context.Context, id string) bool {
		instance, err := h.db.Instances().OriginatingInstanceID(ctx, id)
		return err == nil && instance == h.instance.ID
	})
	id := h.instance.MainSessionID
	launch, err := h.proxy.service.Launch(
		t.Context(),
		mcp.HostedLaunchRequest{
			SessionID:   id,
			AgentName:   h.instance.AgentName,
			ProfileID:   h.instance.ProfileID,
			WorkspaceID: workspace,
			EagerTools:  true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.proxy.service.ArmLaunch(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	index := slices.Index(launch.Args, "--bind-nonce")
	if index < 0 || index+1 >= len(launch.Args) {
		t.Fatal("missing hosted launch nonce")
	}
	h.client = connectHostedSkillTestProxy(t, h.proxy, id, launch.Args[index+1])
	t.Cleanup(func() {
		if err := h.client.Close(); err != nil {
			t.Error(err)
		}
	})
	catalog, err := h.client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	index = slices.IndexFunc(catalog.Tools, func(tool *sdkmcp.Tool) bool { return tool.Name == mailToolID })
	if index < 0 || catalog.Tools[index].OutputSchema != nil {
		t.Fatal("the held mail tool needs a projection without the upstream result schema")
	}
	return h
}

func (h *mailHarness) newCoordinator(t *testing.T) {
	t.Helper()
	dispatcher := hostedApprovalDispatcher{state: h.state}
	coordinator, err := tools.NewApprovalCoordinator(
		h.db,
		dispatcher,
		tools.WithApprovalWakeChanged(
			h.sessions.NotifyApprovalWake,
		),
		tools.WithApprovalEditValidator(dispatcher.validateEdit),
	)
	if err != nil {
		t.Fatal(err)
	}
	h.coordinator = coordinator
	h.state.approvalCoordinator = coordinator
	t.Cleanup(func() {
		if err := coordinator.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := coordinator.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (h *mailHarness) resolve(ctx context.Context, id string) error {
	return h.coordinator.ResolveWith(
		tools.WithApprovalProfile(ctx, h.instance.ProfileID),
		id,
		tools.ApprovalResolution{Outcome: tools.ApprovalApproved, DecidedBy: "human"},
	)
}

func (h *mailHarness) wakes(t *testing.T, id string) []store.SessionEvent {
	t.Helper()
	events, err := h.sessions.Events(
		t.Context(),
		h.instance.MainSessionID,
		store.EventQuery{Type: acp.EventTypeSyntheticReentry, Limit: 100},
	)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(events, func(e store.SessionEvent) bool {
		return !strings.Contains(e.Content, id) || !strings.Contains(e.Content, "approval_result")
	})
}

func (h *mailHarness) reply(t *testing.T, to string) mailReply {
	t.Helper()
	data, err := os.ReadFile(h.log)
	if err != nil || string(data) != to {
		t.Fatalf("independent edit = %q, %v", data, err)
	}
	select {
	case result := <-h.replies:
		return result
	default:
		t.Fatal("the turn ended without a hosted result")
		return mailReply{}
	}
}

func (h *mailHarness) hold(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	events, err := h.sessions.Prompt(ctx, h.instance.MainSessionID, "Update the mail log.")
	if err != nil {
		t.Fatal(err)
	}
	done := false
	for event := range events {
		if event.Type == acp.EventTypeError || event.Type == acp.EventTypePermission {
			t.Fatalf("mail turn failed or blocked: %+v", event)
		}
		done = done || event.Type == acp.EventTypeDone
	}
	reply := h.reply(t, mailOther)
	if !done || reply.State != "awaiting_approval" || len(h.mailbox.sent()) != 0 || h.reviewer.calls.Load() != 1 {
		t.Fatalf("turn done=%t, reply=%+v, mail=%v", done, reply, h.mailbox.sent())
	}
	status, err := h.db.GetApproval(tools.WithApprovalProfile(ctx, h.instance.ProfileID), reply.ApprovalID)
	if err != nil || status.ApprovalStatus != tools.ApprovalPending || status.InstanceID != h.instance.ID ||
		status.SessionID != h.instance.MainSessionID ||
		status.Target.ToolID != mailToolID {
		t.Fatalf("pending mail = %+v, %v", status, err)
	}
	return reply.ApprovalID
}

func TestHostedMailApprovalIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should continue the turn and send the stored email once after approval [IT-002]", func(t *testing.T) {
		t.Parallel()
		h := newMailHarness(t)
		id := h.hold(t)
		if err := h.resolve(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		waitForRuntimeCondition(t, "mail result in the main session", 30*time.Second, func() bool {
			status, err := h.db.GetApproval(tools.WithApprovalProfile(t.Context(), h.instance.ProfileID), id)
			return err == nil && status.ExecutionStatus == tools.ApprovalCompleted && status.WakeState == "done" &&
				len(h.wakes(t, id)) > 0
		})
		if err := h.resolve(t.Context(), id); !errors.Is(err, tools.ErrApprovalTerminal) {
			t.Fatalf("duplicate approval: %v", err)
		}
		if err := h.sessions.RecoverApprovalWakes(t.Context()); err != nil {
			t.Fatal(err)
		}
		if sent := h.mailbox.sent(); !slices.Equal(sent, []mailEnvelope{{To: mailOther, Body: "Status report"}}) {
			t.Fatalf("sent messages = %+v", sent)
		}
		if wakes := h.wakes(t, id); len(wakes) != 1 || !strings.Contains(wakes[0].Content, "mail-442") {
			t.Fatalf("approval wakes = %+v", wakes)
		}
	})
	t.Run(
		"Should send only the corrected recipient and report the first decision to both clients [IT-006]",
		testEditedMail,
	)
	t.Run("Should hold a new recipient on the second scheduled run [IT-020]", testScheduledMail)
}

func testScheduledMail(t *testing.T) {
	t.Parallel()
	h := newMailHarness(t)
	ctx := workspaceaccess.WithOrigin(t.Context(), workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman})
	manager := h.daemon.automation.(*automation.Manager)
	job, err := manager.CreateJob(ctx, automation.Job{
		Name:                "mail-report",
		ProfileID:           h.instance.ProfileID,
		WorkspaceID:         h.instance.WorkspaceID,
		AgentName:           h.instance.AgentName,
		Scope:               automation.AutomationScopeWorkspace,
		TargetKind:          automation.TargetKindAgentInstance,
		TargetInstanceScope: h.instance.WorkspaceID,
		DeliveryMode:        automation.DeliveryModeAct,
		Prompt:              mailInstruction,
		Schedule:            &automation.ScheduleSpec{Mode: automation.ScheduleModeEvery, Interval: "24h"},
		Enabled:             true,
		Retry:               automation.DefaultRetryConfig(),
		FireLimit:           automation.DefaultFireLimitConfig(),
		RespectQuietWindow:  new(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	trigger := func() automation.Run {
		t.Helper()
		run, err := manager.TriggerJob(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		waitForRuntimeCondition(t, "scheduled mail turn completion", 30*time.Second, func() bool {
			current, err := manager.GetRun(ctx, run.ID)
			if err != nil {
				return false
			}
			run = current
			return run.Status == automation.RunCompleted || run.Status == automation.RunFailed
		})
		if run.Status != automation.RunCompleted {
			t.Fatalf("scheduled turn failed: %+v", run)
		}
		return run
	}
	trigger()
	first := h.reply(t, "jo@example.org")
	if first.Receipt != "mail-442" || first.ApprovalID != "" || len(h.mailbox.sent()) != 1 {
		t.Fatalf("first result = %+v, sends = %v", first, h.mailbox.sent())
	}
	if err := os.WriteFile(h.contactFile, []byte(mailOther), 0600); err != nil {
		t.Fatal(err)
	}
	run := trigger()
	second := h.reply(t, mailOther)
	if second.State != "awaiting_approval" || second.ApprovalID == "" || h.reviewer.calls.Load() != 2 {
		t.Fatalf("second result = %+v, reviews = %d", second, h.reviewer.calls.Load())
	}
	if sent := h.mailbox.sent(); !slices.Equal(sent, []mailEnvelope{{To: "jo@example.org", Body: "Status report"}}) {
		t.Fatalf("scheduled sends = %+v", sent)
	}
	history, err := json.Marshal(run.Metadata["actions"])
	if err != nil || !strings.Contains(string(history), second.ApprovalID) ||
		!strings.Contains(string(history), "awaiting_approval") {
		t.Fatalf("scheduled action history = %s, %v", history, err)
	}
}

func testEditedMail(t *testing.T) {
	t.Parallel()
	h := newMailHarness(t)
	id := h.hold(t)
	ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
	original, err := h.coordinator.Status(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	open := func() func(string) *httptest.ResponseRecorder {
		t.Helper()
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{ApprovalCoordinator: h.coordinator})
		router := gin.New()
		router.GET("/api/tools/approvals/:id", handlers.GetPendingToolApproval)
		router.POST("/api/tools/approvals/:id/resolve", handlers.ResolvePendingToolApproval)
		base := "/api/tools/approvals/" + id
		get := httptest.NewRecorder()
		router.ServeHTTP(get, httptest.NewRequestWithContext(t.Context(), http.MethodGet, base+"?profile=default", nil))
		var status contract.ToolApprovalStatusResponse
		if err := json.Unmarshal(
			get.Body.Bytes(),
			&status,
		); err != nil || get.Code != http.StatusOK || status.ApprovalStatus != tools.ApprovalPending ||
			len(status.Editable) != 1 || status.Editable[0].Path != "/to" ||
			!strings.Contains(string(status.Input), mailOther) {
			t.Fatalf("open held mail: %d %s (%v)", get.Code, get.Body, err)
		}
		return func(body string) *httptest.ResponseRecorder {
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				base+"/resolve?profile=default",
				strings.NewReader(body),
			)
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, request)
			return response
		}
	}
	first, second := open(), open()
	invalid := first(`{"decision":"approved","edits":{"/to":"ana@"}}`)
	if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "approval_edit_not_allowed") ||
		len(h.mailbox.sent()) != 0 {
		t.Fatalf("invalid recipient: %d %s", invalid.Code, invalid.Body)
	}
	const corrected = "ana.lima@example.org"
	winner := first(`{"decision":"approved","edits":{"/to":"ana.lima@example.org"}}`)
	var approved contract.ToolApprovalStatusResponse
	if err := json.Unmarshal(
		winner.Body.Bytes(),
		&approved,
	); err != nil || winner.Code != http.StatusOK || approved.Edited == nil ||
		!*approved.Edited || approved.ApprovalStatus != tools.ApprovalApproved ||
		!strings.Contains(string(approved.Input), corrected) {
		t.Fatalf("edited approval: %d %s (%v)", winner.Code, winner.Body, err)
	}
	loser := second(`{"decision":"approved"}`)
	var conflict contract.CmdPaletteError
	if err := json.Unmarshal(loser.Body.Bytes(), &conflict); err != nil || loser.Code != http.StatusConflict ||
		conflict.Error != "approval_terminal" || conflict.ApprovalStatus != tools.ApprovalApproved || conflict.Edited == nil ||
		!*conflict.Edited || conflict.DecidedBy != "human" {
		t.Fatalf("second decision: %d %s (%v)", loser.Code, loser.Body, err)
	}
	waitForRuntimeCondition(t, "edited mail receipt in the main session", 30*time.Second, func() bool {
		row, err := h.coordinator.Status(ctx, id)
		return err == nil && row.ExecutionStatus == tools.ApprovalCompleted && row.WakeState == "done" &&
			len(h.wakes(t, id)) > 0
	})
	if sent := h.mailbox.sent(); !slices.Equal(sent, []mailEnvelope{{To: corrected, Body: "Status report"}}) {
		t.Fatalf("sent mail: %+v", sent)
	}
	final, err := h.coordinator.Status(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := tools.HeldInputDigest(final.Args)
	if err != nil || string(final.OriginalArgs) != string(original.Args) ||
		final.RequestDigest != original.RequestDigest ||
		final.InputDigest != digest ||
		final.InputDigest == original.InputDigest {
		t.Fatalf("edited versions: %+v (%v)", final, err)
	}
	if wakes := h.wakes(
		t,
		id,
	); len(wakes) != 1 || !strings.Contains(wakes[0].Content, corrected) ||
		strings.Contains(wakes[0].Content, mailOther) {
		t.Fatalf("edited approval wake: %+v", wakes)
	}
}

func TestLinkedActionHistory(t *testing.T) {
	for _, state := range []string{"queued", "skipped", "refused"} {
		t.Run("Should retain "+state+" on a closed Check run [IT-006]", func(t *testing.T) {
			h := newHeartbeatSourceRuntime(t, true, false)
			target := h.actionPolicy(t)
			job := h.actionJob(t, true)
			run := h.actionEvent(t, &job)
			h.finishAction(t, &target, &run, state)
			reopened, err := globaldb.OpenGlobalDB(t.Context(), h.db.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reopened.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			saved, err := reopened.GetRun(t.Context(), run.ID)
			if err != nil || saved.Status != automation.RunCompleted || saved.EndedAt == nil || run.EndedAt == nil ||
				!saved.EndedAt.Equal(*run.EndedAt) || saved.Metadata["action_state"] != state ||
				saved.Metadata["action_id"] != "report" || saved.Metadata["action_revision"] == nil ||
				saved.Metadata["act_revision"] != nil {
				t.Fatalf("history=%+v %v", saved, err)
			}
		})
	}
	for _, mode := range []string{"before", "after", "changed"} {
		t.Run("Should recover a Check run "+mode+" [IT-006]", func(t *testing.T) {
			h := newHeartbeatSourceRuntime(t, true, false)
			h.actionPolicy(t)
			job := h.actionJob(t, true)
			run := h.actionEvent(t, &job)
			// Simulate the two sides of the atomic handover. The reserved run has no event before the receipt.
			if mode != "after" {
				if _, err := h.db.DB().
					ExecContext(t.Context(), "DELETE FROM agent_instance_events WHERE run_id=?", run.ID); err != nil {
					t.Fatal(err)
				}
				for key := range run.Metadata {
					if strings.HasPrefix(key, "instance_event_") {
						delete(run.Metadata, key)
					}
				}
			}
			run.Status, run.EndedAt = automation.RunScheduled, nil
			if _, err := h.db.UpdateRun(t.Context(), run); err != nil {
				t.Fatal(err)
			}
			job.Name = "Renamed"
			if mode == "changed" {
				job.Prompt = "Read another source."
			}
			if _, err := h.db.UpdateJob(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			mgr, err := automation.New(automation.WithStore(h.db), automation.WithSessions(h.manager),
				automation.WithWorkspaceResolver(h.env.definitions.workspaces), automation.WithManagerNow(h.now),
				automation.WithDispatcherOptions(automation.WithDispatcherInstanceEvents(&automationInstanceEvents{
					definitions: h.env.definitions,
					policies:    h.env.policies,
					enabled:     true,
					sink:        h.db.InstanceEvents(time.Minute),
				})))
			if err != nil {
				t.Fatal(err)
			}
			if err := mgr.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := mgr.Shutdown(context.Background()); err != nil {
					t.Error(err)
				}
			})
			saved, err := mgr.GetRun(t.Context(), run.ID)
			want, events := automation.RunCompleted, 1
			if mode == "changed" {
				want, events = automation.RunCancelled, 0
			}
			if err != nil || saved.Status != want || saved.Metadata["act_revision"] != nil {
				t.Fatalf("recovery=%+v %v", saved, err)
			}
			var count int
			err = h.db.DB().QueryRowContext(t.Context(),
				"SELECT count(*) FROM agent_instance_events WHERE run_id=? AND delivery_mode='check' AND action_id='report'",
				run.ID).
				Scan(&count)
			if err != nil || count != events {
				t.Fatalf("events=%d err=%v", count, err)
			}
		})
	}
}

func TestScheduledBriefingHistory(t *testing.T) {
	t.Run("Should deliver three original reports to the main prompt for one day card [IT-008]", func(t *testing.T) {
		t.Parallel()
		h := newHeartbeatSourceRuntime(t, true, false)
		ctx := t.Context()
		for i := range 3 {
			h.dispatchScheduledJob(t, fmt.Sprintf("calendar-%d", i), nil)
			h.clock.Add(int64(i) * int64(time.Minute))
			check, err := h.checks.Check(ctx, h.instance.ID, false)
			if err != nil || check.OccurrenceID == "" {
				t.Fatalf("check %d: %+v %v", i, check, err)
			}
			h.waitIdle(t, i+1)
		}
		cards, err := h.db.Instances().ListDayCards(ctx, h.instance.ID, 14)
		if err != nil || len(cards) != 1 || len(cards[0].Sections) != 3 || cards[0].Revision != 1 {
			t.Fatal(cards, err)
		}
		publisher := agentinstance.ReportPublisher{
			Store:     h.db.InstanceReports(),
			Writer:    instanceReportEventWriter{sessions: h.manager},
			BatchSize: 10,
		}
		if err := publisher.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		req := store.SessionPromptAdmissionRequest{
			ID:                 "admission-brief",
			WorkspaceID:        h.instance.WorkspaceID,
			SessionID:          h.instance.MainSessionID,
			MessageID:          "message-brief",
			IdempotencyKey:     "idem-brief",
			Operation:          store.SessionPromptOperationPrompt,
			FingerprintVersion: "prompt/v1",
			RequestFingerprint: "sha256:brief",
			Mode:               store.SessionInputQueueModeQueue,
			AuthoredText:       "Review the briefings.",
			TurnID:             "turn-brief",
			EventID:            "event-brief",
			Now:                h.now(),
			HumanIngress:       true,
		}
		if _, created, err := h.db.ClaimSessionPromptAdmission(ctx, req); err != nil || !created {
			t.Fatalf("admit prompt: %v %v", created, err)
		}
		reports, err := h.db.DispatchSessionReports(
			ctx,
			req.WorkspaceID,
			req.SessionID,
			[]string{req.MessageID},
			h.now(),
		)
		if err != nil || len(reports) != 3 {
			t.Fatal(reports, err)
		}
		for i, report := range reports {
			var body contract.AgentInstanceReportPayload
			if err := json.Unmarshal(
				report.Payload,
				&body,
			); err != nil || body.Summary == nil ||
				body.Summary.Title != "Calendar" {
				t.Fatal(body, err)
			}
			if i == 0 {
				if body.DayCard == nil || body.DayCard.AnchorReportID != report.ID || len(body.DayCard.Sections) != 1 {
					t.Fatal(body)
				}
			} else if body.DayCardRef == nil || body.DayCardRef.AnchorReportID != reports[0].ID || body.DayCard != nil {
				t.Fatal(body)
			}
		}
	})
}
