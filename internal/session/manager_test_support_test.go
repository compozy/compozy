package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providerexec"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/toolruntime"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func testSessionDBOwner(sessionID string, workspaceID string) store.SessionDBOwner {
	return store.SessionDBOwner{SessionID: sessionID, WorkspaceID: workspaceID}
}

func receivePromptEvent(t *testing.T, events <-chan acp.AgentEvent) acp.AgentEvent {
	t.Helper()

	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("prompt output channel closed before expected event")
		}
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for prompt event")
		return acp.AgentEvent{}
	}
}

type harness struct {
	manager       *Manager
	driver        *fakeDriver
	notifier      *fakeNotifier
	resolver      *fakeWorkspaceResolver
	cfg           compozyconfig.Config
	homePaths     compozyconfig.HomePaths
	workspace     string
	workspaceID   string
	workspaceName string
	// turnIDs survives manager restarts: turn identities are unique for the
	// lifetime of a session, and the stop terminal event keys its idempotent
	// identity on them.
	turnIDs IDGenerator
	// sessionIDs survives manager restarts: a daemon never reuses a session ID, and move
	// recovery keys retired worktrees on the target session ID.
	sessionIDs IDGenerator
}

func reportSessionStop(t *testing.T, h *harness, sessionID string) {
	t.Helper()
	if err := h.manager.Stop(testutil.Context(t), sessionID); err != nil {
		t.Errorf("Stop(%q) cleanup error = %v", sessionID, err)
	}
}

func newHarness(t testing.TB, extraOpts ...Option) *harness {
	t.Helper()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	workspace := filepath.Join(homePaths.HomeDir, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatalf("MkdirAll(workspace) error = %v", err)
	}

	h := &harness{
		driver:        newFakeDriver(),
		notifier:      newFakeNotifier(),
		cfg:           compozyconfig.DefaultWithHome(homePaths),
		homePaths:     homePaths,
		workspace:     workspace,
		workspaceID:   "ws-primary",
		workspaceName: "workspace",
		turnIDs:       sequentialIDGenerator("turn"),
		sessionIDs:    sequentialIDGenerator("sess"),
	}
	h.cfg.Providers = compozyconfig.CloneProviderConfigs(h.cfg.Providers)
	builtinProviders := compozyconfig.BuiltinProviders()
	for name := range builtinProviders {
		provider, err := h.cfg.ResolveProvider(name)
		if err != nil {
			t.Fatalf("ResolveProvider(%q) error = %v", name, err)
		}
		if providerexec.StrategyFor(provider).Kind != providerexec.StrategyNativeCLIBridge {
			continue
		}
		provider.Command = "test-acp-driver"
		h.cfg.Providers[name] = provider
	}
	for name, provider := range h.cfg.Providers {
		if _, builtin := builtinProviders[name]; builtin {
			continue
		}
		if providerexec.StrategyFor(provider).Kind != providerexec.StrategyNativeCLIBridge {
			continue
		}
		provider.Command = "test-acp-driver"
		h.cfg.Providers[name] = provider
	}
	h.resolver = newFakeWorkspaceResolver(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{
			{
				Name:     compozyconfig.DefaultAgentName,
				Provider: "claude",
				Prompt:   "You are a coding assistant.",
			},
			{
				Name:     "coder",
				Provider: "claude",
				Prompt:   "You are a coding assistant.",
			},
		},
	})
	h.manager = newManagerWithHarness(t, h, extraOpts...)
	return h
}

func newHostedMCPHarness(t *testing.T, extraOpts ...Option) *harness {
	t.Helper()

	hosted := &recordingHostedMCPLauncher{
		server: compozyconfig.MCPServer{
			Name:      "compozy-hosted-tools",
			Transport: compozyconfig.MCPServerTransportStdio,
			Command:   "/bin/compozy",
			Args:      []string{"tool", "mcp", "--session", "test"},
		},
	}
	return newHarness(t, append(extraOpts, WithHostedMCPLauncher(hosted))...)
}

func newManagerWithHarness(t testing.TB, h *harness, extraOpts ...Option) *Manager {
	t.Helper()
	claudeProvider, err := h.cfg.ResolveProvider(runtimeProviderClaude)
	if err != nil {
		t.Fatalf("ResolveProvider(%q) error = %v", runtimeProviderClaude, err)
	}

	opts := []Option{
		WithHomePaths(h.homePaths),
		WithRuntimeMCPInventory(runtimeMCPFileInventory{systemRoot: t.TempDir()}),
		WithDriver(h.driver),
		WithNotifier(h.notifier),
		WithPromptAssembler(
			startupPromptAssemblerFunc(
				func(_ context.Context, _ StartupPromptContext, agent compozyconfig.AgentDef, _ *workspacepkg.ResolvedWorkspace) (string, error) {
					return strings.TrimSpace(agent.Prompt), nil
				},
			),
		),
		WithWorkspaceResolver(h.resolver),
		WithStore(func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			return sessiondb.OpenSessionDB(ctx, owner, path)
		}),
		WithQueryStore(func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
			return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
		}),
		func(manager *Manager) {
			manager.queryStoreExplicit = false
		},
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithSessionIDGenerator(h.sessionIDGenerator()),
		WithTurnIDGenerator(h.turnIDs),
		// The fake driver keeps a prompt stream open after its process stops, so a shutdown stop
		// would otherwise spend the whole production grace waiting for a terminal event.
		WithDaemonShutdownTurnGrace(20 * time.Millisecond),
		WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
			ProviderID:        runtimeProviderClaude,
			ModelID:           claudeProvider.Models.Default,
			AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
			TransportBindings: []modelcatalog.ModelTransportBinding{{TransportModelID: "default"}},
			Sources: []modelcatalog.SourceRef{{
				SourceID:   modelcatalog.SourceKindProviderLiveID(runtimeProviderClaude),
				SourceKind: modelcatalog.SourceKindProviderLive,
			}},
		}}}),
	}
	opts = append(opts, extraOpts...)

	manager, err := NewManager(opts...)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	// The production composition root owns live source admission. Session tests replace that
	// I/O boundary with the fixture's configured and explicitly granted server names.
	manager.SetMCPAuthorityResolver(
		lineageAuthorityFunc(func(ctx context.Context, id string) (store.SessionPermissionPolicy, error) {
			info := MCPAuthoritySession(ctx, id)
			if info == nil {
				var err error
				info, err = manager.StoredStatus(ctx, id)
				if err != nil {
					return store.SessionPermissionPolicy{}, err
				}
			}
			lineage := store.NormalizeSessionLineage(id, info.Lineage)
			policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(info.Type))
			names := fixtureMCPAuthorityNames(h, manager, info, policy)
			policy.MCPServers = store.BoundMCPServers(policy, names)
			return policy, nil
		}),
	)
	installAbsentWorkSources(manager)
	return manager
}

// fixtureMCPAuthorityNames reads the fixture's admitted source catalog, not runtime discovery.
// Authority checks must not resolve agents or enumerate skills again during create, resume or reads.
func fixtureMCPAuthorityNames(
	h *harness, manager *Manager, info *Info, policy store.SessionPermissionPolicy,
) []string {
	names := slices.Clone(policy.MCPServers)
	h.resolver.mu.Lock()
	resolved := h.resolver.byRef[info.WorkspaceID]
	profileName := ""
	switch {
	case info.ProfileID == store.DefaultProfileID:
		profileName = sessionDefaultProfileName
	case manager != nil && manager.profileNames != nil:
		if name, err := manager.profileNames.ProfileName(context.Background(), info.ProfileID); err == nil {
			profileName = name
		}
	}
	if profiled, ok := h.resolver.byProfile[profileName]; ok && profiled.ID == info.WorkspaceID {
		resolved = profiled
	}
	h.resolver.mu.Unlock()
	for _, server := range resolved.Config.MCPServers {
		names = append(names, server.Name)
	}
	provider := info.Provider
	for _, agent := range resolved.Agents {
		if agent.Name != info.AgentName {
			continue
		}
		if provider == "" {
			provider = agent.Provider
		}
		for _, server := range agent.MCPServers {
			names = append(names, server.Name)
		}
	}
	if provider == "" {
		provider = resolved.Config.Defaults.Provider
	}
	for _, server := range resolved.Config.Providers[provider].MCPServers {
		names = append(names, server.Name)
	}
	if registry, ok := manager.skillRegistry.(*fakeSkillRegistry); ok {
		registry.mu.Lock()
		defer registry.mu.Unlock()
		for _, skill := range registry.skillsByWorkspace[info.WorkspaceID] {
			if skill == nil || !skill.Enabled {
				continue
			}
			for _, server := range skill.MCPServers {
				names = append(names, server.Name)
			}
		}
	}
	return names
}

func cleanupTestManager(t *testing.T, manager *Manager) {
	t.Helper()
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Errorf("Manager.Shutdown() error = %v", err)
		}
	})
}

func createSession(t *testing.T, h *harness) *Session {
	t.Helper()

	session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Name:      "session",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return session
}

func readMeta(t *testing.T, path string) store.SessionMeta {
	t.Helper()

	meta, err := store.ReadSessionMeta(path)
	if err != nil {
		t.Fatalf("ReadSessionMeta(%q) error = %v", path, err)
	}
	return meta
}

func readStoredEvents(t *testing.T, session *Session) []store.SessionEvent {
	t.Helper()

	reopened, err := sessiondb.OpenSessionDB(
		testutil.Context(t),
		testSessionDBOwner(session.ID, session.WorkspaceID),
		session.DBPath(),
	)
	if err != nil {
		t.Fatalf("OpenSessionDB(reopen) error = %v", err)
	}
	defer func() {
		if err := reopened.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(reopened) error = %v", err)
		}
	}()

	events, err := reopened.Query(testutil.Context(t), store.EventQuery{})
	if err != nil {
		t.Fatalf("Query(reopened) error = %v", err)
	}
	return events
}

func storedEventByType(t *testing.T, events []store.SessionEvent, want string) store.SessionEvent {
	t.Helper()

	for _, event := range events {
		if event.Type == want {
			return event
		}
	}

	t.Fatalf("stored event type %q not found", want)
	return store.SessionEvent{}
}

func decodeStoredEventPayload(t *testing.T, event store.SessionEvent) map[string]any {
	t.Helper()

	var payload map[string]any
	if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
		t.Fatalf("json.Unmarshal(event.Content) error = %v", err)
	}
	return payload
}

func collectEvents(t *testing.T, eventsCh <-chan acp.AgentEvent) []acp.AgentEvent {
	t.Helper()

	events := make([]acp.AgentEvent, 0, 4)
	for event := range eventsCh {
		events = append(events, event)
	}
	return events
}

func containsEventType(events []store.SessionEvent, want string) bool {
	for _, event := range events {
		if event.Type == want {
			return true
		}
	}
	return false
}

func countEventType(events []store.SessionEvent, want string) int {
	count := 0
	for _, event := range events {
		if event.Type == want {
			count++
		}
	}
	return count
}

func (h *harness) sessionIDGenerator() IDGenerator {
	if h.sessionIDs == nil {
		return sequentialIDGenerator("sess")
	}
	return h.sessionIDs
}

func sequentialIDGenerator(prefix string) IDGenerator {
	var counter atomic.Int64
	return func() (string, error) {
		return fmt.Sprintf("%s-%d", prefix, counter.Add(1)), nil
	}
}

type promptAssemblerFunc func(context.Context, compozyconfig.AgentDef, *workspacepkg.ResolvedWorkspace) (string, error)

func (fn promptAssemblerFunc) Assemble(
	ctx context.Context,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	return fn(ctx, agent, workspace)
}

type startupPromptAssemblerFunc func(
	context.Context,
	StartupPromptContext,
	compozyconfig.AgentDef,
	*workspacepkg.ResolvedWorkspace,
) (string, error)

func (fn startupPromptAssemblerFunc) Assemble(
	ctx context.Context,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	return fn(ctx, StartupPromptContext{
		AgentName:   strings.TrimSpace(agent.Name),
		SessionType: SessionTypeUser,
	}, agent, workspace)
}

func (fn startupPromptAssemblerFunc) AssembleStartup(
	ctx context.Context,
	startup StartupPromptContext,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	return fn(ctx, startup, agent, workspace)
}

type startupPromptOverlayFunc func(context.Context, StartupPromptContext, string) (string, error)

func (fn startupPromptOverlayFunc) Apply(
	ctx context.Context,
	startup StartupPromptContext,
	prompt string,
) (string, error) {
	return fn(ctx, startup, prompt)
}

type fakeNotifier struct {
	mu             sync.Mutex
	created        []*Info
	stopped        []*Info
	stoppedSignal  chan string
	eventSignal    chan notifiedAgentEvent
	events         map[string][]acp.AgentEvent
	order          []string
	finalizingHook func(context.Context, *Session)
}

func newFakeNotifier() *fakeNotifier {
	return &fakeNotifier{
		stoppedSignal: make(chan string, 16),
		eventSignal:   make(chan notifiedAgentEvent, 64),
		events:        make(map[string][]acp.AgentEvent),
	}
}

func (n *fakeNotifier) OnSessionCreated(_ context.Context, session *Session) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.created = append(n.created, session.Info())
	n.order = append(n.order, "created:"+session.ID)
}

func (n *fakeNotifier) OnSessionStopped(_ context.Context, session *Session) {
	n.mu.Lock()
	n.stopped = append(n.stopped, session.Info())
	n.order = append(n.order, "stopped:"+session.ID)
	n.mu.Unlock()
	n.stoppedSignal <- session.ID
}

func (n *fakeNotifier) waitForStopped(t *testing.T, sessionID string) {
	t.Helper()
	select {
	case got := <-n.stoppedSignal:
		if got != sessionID {
			t.Fatalf("stopped session = %q, want %q", got, sessionID)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for stopped session %q", sessionID)
	}
}

func (n *fakeNotifier) OnSessionFinalizing(ctx context.Context, session *Session) {
	n.mu.Lock()
	hook := n.finalizingHook
	if hook != nil {
		n.order = append(n.order, "finalizing:"+session.ID)
	}
	n.mu.Unlock()
	if hook != nil {
		hook(ctx, session)
	}
}

func (n *fakeNotifier) OnAgentEvent(_ context.Context, sessionID string, event any) {
	n.mu.Lock()
	agentEvent, ok := event.(acp.AgentEvent)
	if !ok {
		n.mu.Unlock()
		return
	}
	n.events[sessionID] = append(n.events[sessionID], agentEvent)
	n.mu.Unlock()
	// A real notifier never blocks the publisher. Most tests never read this signal, so a full
	// buffer drops the signal and keeps the event in n.events.
	select {
	case n.eventSignal <- notifiedAgentEvent{sessionID: sessionID, eventType: agentEvent.Type}:
	default:
	}
}

type notifiedAgentEvent struct {
	sessionID string
	eventType string
}

func (n *fakeNotifier) waitForAgentEvent(t *testing.T, sessionID string, eventType string) {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case got := <-n.eventSignal:
			if got.sessionID == sessionID && got.eventType == eventType {
				return
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for %s event in session %q", eventType, sessionID)
		}
	}
}

func (n *fakeNotifier) createdCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.created)
}

func (n *fakeNotifier) stoppedCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.stopped)
}

func (n *fakeNotifier) eventCount(sessionID string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.events[sessionID])
}

func (n *fakeNotifier) eventsForSession(sessionID string) []acp.AgentEvent {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]acp.AgentEvent(nil), n.events[sessionID]...)
}

func (n *fakeNotifier) notificationOrder() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.order...)
}

type fakeEventRecorder struct {
	closeCalls int
}

func (r *fakeEventRecorder) ListTokenUsage(context.Context) ([]store.TokenUsage, error) {
	return nil, nil
}

type markerFailingRecorder struct {
	EventRecorder
	failErr    error
	closeCalls int
}

func (r *markerFailingRecorder) Record(ctx context.Context, event store.SessionEvent) error {
	if event.Type == events.TranscriptMarkerCreated {
		return r.failErr
	}
	return r.EventRecorder.Record(ctx, event)
}

func (r *markerFailingRecorder) Close(ctx context.Context) error {
	r.closeCalls++
	return r.EventRecorder.Close(ctx)
}

type failingSinglePromptRecorder struct {
	mu      sync.Mutex
	failErr error
	failed  bool
	events  []store.SessionEvent
}

func (r *failingSinglePromptRecorder) ListTokenUsage(context.Context) ([]store.TokenUsage, error) {
	return nil, nil
}

func (r *failingSinglePromptRecorder) Record(ctx context.Context, event store.SessionEvent) error {
	_, err := r.RecordPersisted(ctx, event)
	return err
}

func (r *failingSinglePromptRecorder) RecordPersisted(
	_ context.Context,
	event store.SessionEvent,
) (store.SessionEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Only the tool call fails to persist; the terminal stop event must still
	// commit so the failure can settle as a verified, durable stop.
	if event.Type == acp.EventTypeToolCall {
		r.failed = true
		return store.SessionEvent{}, r.failErr
	}
	event.Sequence = int64(len(r.events) + 1)
	r.events = append(r.events, event)
	return event, nil
}

func (r *failingSinglePromptRecorder) RecordTokenUsage(context.Context, store.TokenUsage) error {
	return nil
}

func (r *failingSinglePromptRecorder) Query(
	context.Context,
	store.EventQuery,
) ([]store.SessionEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]store.SessionEvent(nil), r.events...), nil
}

func (r *failingSinglePromptRecorder) History(
	context.Context,
	store.EventQuery,
) ([]store.TurnHistory, error) {
	return nil, nil
}

func (r *failingSinglePromptRecorder) Close(context.Context) error {
	return nil
}

func (r *fakeEventRecorder) Record(context.Context, store.SessionEvent) error {
	return nil
}

func (r *fakeEventRecorder) RecordTokenUsage(context.Context, store.TokenUsage) error {
	return nil
}

func (r *fakeEventRecorder) Query(context.Context, store.EventQuery) ([]store.SessionEvent, error) {
	return nil, nil
}

func (r *fakeEventRecorder) History(context.Context, store.EventQuery) ([]store.TurnHistory, error) {
	return nil, nil
}

func (r *fakeEventRecorder) Close(context.Context) error {
	r.closeCalls++
	return nil
}

type fakeDriver struct {
	mu                    sync.Mutex
	startCalls            []acp.StartOpts
	promptCalls           []acp.PromptRequest
	stopCalls             int
	killCalls             int
	cancelCalls           int
	processes             map[*AgentProcess]*fakeProcess
	lastProc              *fakeProcess
	promptHook            func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error)
	cancelHook            func(proc *fakeProcess) error
	cancelWithContextHook func(context.Context, *fakeProcess) error
	approveHook           func(proc *fakeProcess, req acp.ApproveRequest) error
	notifyCalls           []agentExtensionNotifyCall
	notifyHook            func(proc *AgentProcess, method string, params any) error
	stopHook              func(proc *fakeProcess) error
	stopWithContextHook   func(context.Context, *fakeProcess) error
	stopBudget            time.Duration
	verifyExitHook        func(*AgentProcess) (bool, error)
	killHook              func(*fakeProcess) error
	startHook             func(opts acp.StartOpts, sequence int) (*fakeProcess, error)
	startContextHook      func(context.Context, acp.StartOpts, int) (*fakeProcess, error)
	interruptScopes       []toolruntime.InterruptScope
	interruptErr          error
	fallbackOnResume      bool
	// advertiseFork makes default fake processes advertise ACP session/fork.
	advertiseFork bool
	forkCalls     []string
	forkHook      func(proc *AgentProcess, cwd string) (acp.ForkSessionResult, error)
}

type fakeWorkspaceResolver struct {
	mu                     sync.Mutex
	byRef                  map[string]workspacepkg.ResolvedWorkspace
	byPath                 map[string]workspacepkg.ResolvedWorkspace
	byProfile              map[string]workspacepkg.ResolvedWorkspace
	resolveCalls           []string
	profileResolveNames    []string
	resolveOrRegisterCalls []string
	profileRegisterNames   []string
	resolveErr             error
	resolveOrRegisterErr   error
	resolveHook            func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
	resolveOrRegisterHook  func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
	autoRegisterConfig     compozyconfig.Config
	autoRegisterAgents     []compozyconfig.AgentDef
	nextID                 int
}

type fakeSessionWorktreeResolver struct {
	mu      sync.Mutex
	id      string
	root    string
	err     error
	calls   []sessionWorktreeResolveCall
	resolve func(context.Context, string, string) (string, string, error)
}

type sessionWorktreeResolveCall struct {
	workspaceID string
	ref         string
}

func (r *fakeSessionWorktreeResolver) ResolveSessionWorktree(
	ctx context.Context,
	workspaceID string,
	ref string,
) (string, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, sessionWorktreeResolveCall{workspaceID: workspaceID, ref: ref})
	if r.resolve != nil {
		return r.resolve(ctx, workspaceID, ref)
	}
	return r.id, r.root, r.err
}

func (r *fakeSessionWorktreeResolver) setError(err error) {
	r.mu.Lock()
	r.err = err
	r.mu.Unlock()
}

func (r *fakeSessionWorktreeResolver) callsSnapshot() []sessionWorktreeResolveCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sessionWorktreeResolveCall(nil), r.calls...)
}

type fakeSkillRegistry struct {
	mu                sync.Mutex
	skillsByWorkspace map[string][]*skillspkg.Skill
	calls             []workspacepkg.ResolvedWorkspace
	err               error
}

func newFakeWorkspaceResolver(resolved *workspacepkg.ResolvedWorkspace) *fakeWorkspaceResolver {
	r := &fakeWorkspaceResolver{
		byRef:              make(map[string]workspacepkg.ResolvedWorkspace),
		byPath:             make(map[string]workspacepkg.ResolvedWorkspace),
		byProfile:          make(map[string]workspacepkg.ResolvedWorkspace),
		autoRegisterConfig: resolved.Config,
		autoRegisterAgents: append([]compozyconfig.AgentDef(nil), resolved.Agents...),
	}
	r.upsert(resolved)
	return r
}

func newFakeSkillRegistry() *fakeSkillRegistry {
	return &fakeSkillRegistry{
		skillsByWorkspace: make(map[string][]*skillspkg.Skill),
	}
}

func (r *fakeSkillRegistry) ForWorkspace(
	_ context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
) ([]*skillspkg.Skill, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if resolved != nil {
		r.calls = append(r.calls, cloneResolvedWorkspaceForTests(resolved))
	}
	if r.err != nil {
		return nil, r.err
	}
	if resolved == nil {
		return nil, nil
	}

	skills := r.skillsByWorkspace[resolved.ID]
	return append([]*skillspkg.Skill(nil), skills...), nil
}

func (r *fakeSkillRegistry) ForAgentDef(
	ctx context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
	_ compozyconfig.AgentDef,
) ([]*skillspkg.Skill, error) {
	return r.ForWorkspace(ctx, resolved)
}

func (r *fakeSkillRegistry) setSkills(workspaceID string, skills []*skillspkg.Skill) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.skillsByWorkspace[strings.TrimSpace(workspaceID)] = append([]*skillspkg.Skill(nil), skills...)
}

func (r *fakeSkillRegistry) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *fakeSkillRegistry) call(index int) workspacepkg.ResolvedWorkspace {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneResolvedWorkspaceForTests(&r.calls[index])
}

func (r *fakeWorkspaceResolver) Get(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
	if err := ctx.Err(); err != nil {
		return workspacepkg.Workspace{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if resolved, ok := r.byRef[strings.TrimSpace(ref)]; ok {
		return workspacepkg.Workspace{ID: resolved.ID, Name: resolved.Name, RootDir: resolved.RootDir}, nil
	}
	return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (r *fakeWorkspaceResolver) Resolve(ctx context.Context, idOrPath string) (workspacepkg.ResolvedWorkspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	ref := strings.TrimSpace(idOrPath)
	r.resolveCalls = append(r.resolveCalls, ref)
	if r.resolveHook != nil {
		return r.resolveHook(ctx, ref)
	}
	if r.resolveErr != nil {
		return workspacepkg.ResolvedWorkspace{}, r.resolveErr
	}
	if resolved, ok := r.byRef[ref]; ok {
		return cloneResolvedWorkspaceForTests(&resolved), nil
	}
	if resolved, ok := r.byPath[normalizeResolverPath(ref)]; ok {
		return cloneResolvedWorkspaceForTests(&resolved), nil
	}
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (r *fakeWorkspaceResolver) ResolveForProfile(
	ctx context.Context,
	idOrPath string,
	profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	trimmedProfile := strings.TrimSpace(profileName)
	r.mu.Lock()
	r.profileResolveNames = append(r.profileResolveNames, trimmedProfile)
	if resolved, ok := r.byProfile[trimmedProfile]; ok {
		r.mu.Unlock()
		resolved.ProfileName = trimmedProfile
		return cloneResolvedWorkspaceForTests(&resolved), nil
	}
	r.mu.Unlock()

	resolved, err := r.Resolve(ctx, idOrPath)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	resolved.ProfileName = trimmedProfile
	return resolved, nil
}

func (r *fakeWorkspaceResolver) ResolveOrRegister(
	ctx context.Context,
	path string,
) (workspacepkg.ResolvedWorkspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	target := normalizeResolverPath(path)
	r.resolveOrRegisterCalls = append(r.resolveOrRegisterCalls, target)
	if r.resolveOrRegisterHook != nil {
		return r.resolveOrRegisterHook(ctx, target)
	}
	if r.resolveOrRegisterErr != nil {
		return workspacepkg.ResolvedWorkspace{}, r.resolveOrRegisterErr
	}
	if resolved, ok := r.byPath[target]; ok {
		return cloneResolvedWorkspaceForTests(&resolved), nil
	}

	r.nextID++
	resolved := workspacepkg.ResolvedWorkspace{
		ID:      fmt.Sprintf("ws-auto-%d", r.nextID),
		RootDir: target,
		Name:    filepath.Base(target),
		Config:  r.autoRegisterConfig,
		Agents:  append([]compozyconfig.AgentDef(nil), r.autoRegisterAgents...),
	}
	r.upsert(&resolved)
	return cloneResolvedWorkspaceForTests(&resolved), nil
}

func (r *fakeWorkspaceResolver) ResolveOrRegisterForProfile(
	ctx context.Context,
	path string,
	profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	resolved, err := r.ResolveOrRegister(ctx, path)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	trimmedProfile := strings.TrimSpace(profileName)
	r.mu.Lock()
	r.profileRegisterNames = append(r.profileRegisterNames, trimmedProfile)
	r.mu.Unlock()
	resolved.ProfileName = trimmedProfile
	return resolved, nil
}

func (r *fakeWorkspaceResolver) upsert(resolved *workspacepkg.ResolvedWorkspace) {
	cloned := cloneResolvedWorkspaceForTests(resolved)
	if strings.TrimSpace(cloned.WorkspaceID) == "" {
		cloned.WorkspaceID = strings.TrimSpace(cloned.ID)
	}
	r.byRef[cloned.ID] = cloned
	if name := strings.TrimSpace(cloned.Name); name != "" {
		r.byRef[name] = cloned
	}
	if path := normalizeResolverPath(cloned.RootDir); path != "" {
		cloned.RootDir = path
		r.byPath[path] = cloned
	}
}

func normalizeResolverPath(path string) string {
	target := strings.TrimSpace(path)
	if target == "" {
		return ""
	}
	absPath, err := filepath.Abs(target)
	if err != nil {
		return filepath.Clean(target)
	}
	return filepath.Clean(absPath)
}

func cloneResolvedWorkspaceForTests(src *workspacepkg.ResolvedWorkspace) workspacepkg.ResolvedWorkspace {
	if src == nil {
		return workspacepkg.ResolvedWorkspace{}
	}
	dst := *src
	dst.AdditionalDirs = append([]string(nil), src.AdditionalDirs...)
	dst.ProfileDeclarations = append([]workspacepkg.ProfileDeclaration(nil), src.ProfileDeclarations...)
	dst.Agents = append([]compozyconfig.AgentDef(nil), src.Agents...)
	dst.Skills = append([]workspacepkg.SkillPath(nil), src.Skills...)
	return dst
}

type recordingHostedMCPLauncher struct {
	releaseRunHook    func()
	initialToolDigest string
	toolDigest        string
	toolDigestErr     error
	mu                sync.Mutex
	bindErr           error
	bindRunErr        error
	waits             []string
	server            compozyconfig.MCPServer
	serverForLaunch   func(HostedMCPLaunchRequest, int) compozyconfig.MCPServer
	requests          []HostedMCPLaunchRequest
	arms              []string
	cancels           []string
	releases          []string
}

func newRecordingReplayLauncher() *recordingHostedMCPLauncher {
	return &recordingHostedMCPLauncher{
		serverForLaunch: func(request HostedMCPLaunchRequest, sequence int) compozyconfig.MCPServer {
			return compozyconfig.MCPServer{
				Name:      toolmeta.HostedServerName,
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   "/bin/compozy",
				Args: []string{
					"tool",
					"mcp",
					"--session",
					request.SessionID,
					toolmeta.HostedBindNonceFlag,
					fmt.Sprintf("nonce-%d", sequence),
				},
			}
		},
	}
}

func (l *recordingHostedMCPLauncher) ArmLaunch(_ context.Context, sessionID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.arms = append(l.arms, sessionID)
	return nil
}

func (l *recordingHostedMCPLauncher) WaitForBind(_ context.Context, sessionID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waits = append(l.waits, sessionID)
	return l.bindErr
}

func (l *recordingHostedMCPLauncher) BindRun(context.Context, string, string, int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bindRunErr
}

func (l *recordingHostedMCPLauncher) ReleaseRun(string, string, int64) {
	if l.releaseRunHook != nil {
		l.releaseRunHook()
	}
}

var _ HostedMCPLauncher = (*recordingHostedMCPLauncher)(nil)

func (l *recordingHostedMCPLauncher) Launch(
	_ context.Context,
	req HostedMCPLaunchRequest,
) (compozyconfig.MCPServer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.requests = append(l.requests, req)
	l.initialToolDigest = l.toolDigest
	if l.serverForLaunch != nil {
		return l.serverForLaunch(req, len(l.requests)), nil
	}
	return l.server, nil
}

func (l *recordingHostedMCPLauncher) CancelLaunch(_ context.Context, sessionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancels = append(l.cancels, sessionID)
}

func (l *recordingHostedMCPLauncher) ReleaseSession(_ context.Context, sessionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.releases = append(l.releases, sessionID)
}

func (l *recordingHostedMCPLauncher) launchRequests() []HostedMCPLaunchRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]HostedMCPLaunchRequest(nil), l.requests...)
}

func (l *recordingHostedMCPLauncher) armedSessionIDs() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.arms...)
}

func (l *recordingHostedMCPLauncher) releaseSessionIDs() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.releases...)
}

func newFakeDriver() *fakeDriver {
	return &fakeDriver{
		processes: make(map[*AgentProcess]*fakeProcess),
	}
}

func (d *fakeDriver) Start(ctx context.Context, opts acp.StartOpts) (*AgentProcess, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	copied := opts
	copied.AdditionalDirs = append([]string(nil), opts.AdditionalDirs...)
	copied.Env = append([]string(nil), opts.Env...)
	copied.MCPServers = append([]compozyconfig.MCPServer(nil), opts.MCPServers...)
	copied.ACPOptions = acp.CloneSessionConfigOptionSelections(opts.ACPOptions)
	copied.SetProviderRouting(
		opts.ProviderRouteValue(),
		opts.ModelOwnersValue(),
		opts.ModelFilterProviderValue(),
	)
	d.startCalls = append(d.startCalls, copied)
	if activate := copied.MCPStartup.Value().Activate; activate != nil {
		if err := activate(ctx); err != nil {
			return nil, err
		}
	}

	sequence := len(d.startCalls)
	var proc *fakeProcess
	var err error
	switch {
	case d.startContextHook != nil:
		proc, err = d.startContextHook(ctx, copied, sequence)
	case d.startHook != nil:
		proc, err = d.startHook(copied, sequence)
	default:
		sessionID := fmt.Sprintf("acp-%d", sequence)
		if copied.ResumeSessionID != "" {
			if d.fallbackOnResume {
				sessionID = fmt.Sprintf("acp-new-%d", sequence)
			} else {
				sessionID = copied.ResumeSessionID
			}
		}
		proc = newFakeProcess(copied.AgentName, copied.Command, copied.Cwd, sessionID)
		proc.handle.caps.SupportsForkSession = d.advertiseFork
	}
	if err != nil && proc == nil {
		return nil, err
	}
	if err == nil && copied.ProviderRouteValue() != nil && proc.handle.providerRouteID == "" {
		proc.handle.providerRouteID = copied.ProviderRouteValue().Identity()
	}
	// A hook may return a process together with a refusal: the process is registered
	// so the caller can stop it, and the refusal is returned alongside its handle.

	// Successful driver startup confirms the requested effort, including hook-backed processes.
	if err == nil && copied.ReasoningEffort != "" {
		caps := proc.handle.CapsSnapshot()
		if _, advertised := acp.ReasoningConfigOption(caps.ConfigOptions); !advertised {
			caps.ConfigOptions = append(caps.ConfigOptions, acp.SessionConfigOption{
				ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: copied.ReasoningEffort,
				Values: []acp.SessionConfigOptionValue{{Value: copied.ReasoningEffort}},
			})
			proc.handle.setCaps(caps)
		}
	}

	proc.handle.toolHost = copied.ToolHost
	proc.handle.approvePermissionFn = func(ctx context.Context, req acp.ApproveRequest) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		d.mu.Lock()
		hook := d.approveHook
		d.mu.Unlock()

		if hook != nil {
			return hook(proc, req)
		}
		return nil
	}

	d.processes[proc.handle] = proc
	if err != nil {
		return proc.handle, err
	}
	d.lastProc = proc
	return proc.handle, nil
}

// ForkSession records the session/fork call and answers through forkHook, or with a
// deterministic clone id.
func (d *fakeDriver) ForkSession(_ context.Context, proc *AgentProcess, cwd string) (acp.ForkSessionResult, error) {
	d.mu.Lock()
	d.forkCalls = append(d.forkCalls, proc.SessionID)
	hook := d.forkHook
	d.mu.Unlock()
	if hook != nil {
		return hook(proc, cwd)
	}
	return acp.ForkSessionResult{SessionID: acpsdk.SessionId(proc.SessionID + "-fork")}, nil
}

func (d *fakeDriver) forkCallCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.forkCalls)
}

// restartPromptUntilProcessExit holds a turn open until the fake provider exits.
func restartPromptUntilProcessExit(t *testing.T) func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
	t.Helper()
	return func(proc *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		stream := make(chan acp.AgentEvent)
		closeRestartPromptWhenProcessExits(t, proc, func() { close(stream) })
		return stream, nil
	}
}

func closeRestartPromptWhenProcessExits(t *testing.T, proc *fakeProcess, closeStream func()) {
	t.Helper()
	done := make(chan struct{})
	testDone := t.Context().Done()
	go func() {
		defer close(done)
		select {
		case <-proc.done:
		case <-testDone:
		}
		closeStream()
	}()
	t.Cleanup(func() { <-done })
}

func (d *fakeDriver) Prompt(
	_ context.Context,
	proc *AgentProcess,
	req acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	d.mu.Lock()
	fakeProc := d.processes[proc]
	d.promptCalls = append(d.promptCalls, req)
	hook := d.promptHook
	d.mu.Unlock()

	if fakeProc == nil {
		return nil, errors.New("test: unknown fake process")
	}
	if hook != nil {
		return hook(fakeProc, req)
	}

	totalTokens := int64(9)
	events := make(chan acp.AgentEvent, 2)
	go func() {
		defer close(events)
		ts := time.Now().UTC()
		events <- acp.AgentEvent{
			Type:      acp.EventTypeAgentMessage,
			SessionID: fakeProc.handle.SessionID,
			TurnID:    req.TurnID,
			Timestamp: ts,
			Text:      "reply",
		}
		events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			SessionID:        fakeProc.handle.SessionID,
			TurnID:           req.TurnID,
			Timestamp:        ts,
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
			Usage: &acp.TokenUsage{
				TurnID:      req.TurnID,
				TotalTokens: &totalTokens,
				Timestamp:   ts,
			},
		}
	}()
	return events, nil
}

func (d *fakeDriver) Cancel(ctx context.Context, proc *AgentProcess) error {
	d.mu.Lock()
	fakeProc := d.processes[proc]
	d.cancelCalls++
	hook := d.cancelHook
	contextHook := d.cancelWithContextHook
	d.mu.Unlock()

	if fakeProc == nil {
		return errors.New("test: unknown fake process")
	}
	if contextHook != nil {
		return contextHook(ctx, fakeProc)
	}
	if hook != nil {
		return hook(fakeProc)
	}
	return nil
}

func (d *fakeDriver) Interrupt(
	_ context.Context,
	sessionID string,
	turnID string,
) (toolruntime.InterruptReport, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.interruptScopes = append(d.interruptScopes, toolruntime.InterruptScope{
		SessionID: sessionID,
		TurnID:    turnID,
	})
	if d.interruptErr != nil {
		return toolruntime.InterruptReport{}, d.interruptErr
	}
	return toolruntime.InterruptReport{Matched: 1, Signaled: 1}, nil
}

type agentExtensionNotifyCall struct {
	proc   *AgentProcess
	method string
	params any
}

func (d *fakeDriver) NotifyExtension(
	ctx context.Context,
	proc *AgentProcess,
	method string,
	params any,
) error {
	d.mu.Lock()
	d.notifyCalls = append(d.notifyCalls, agentExtensionNotifyCall{proc: proc, method: method, params: params})
	hook := d.notifyHook
	d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if hook != nil {
		return hook(proc, method, params)
	}
	return nil
}

func (d *fakeDriver) Stop(ctx context.Context, proc *AgentProcess) error {
	d.mu.Lock()
	fakeProc := d.processes[proc]
	d.stopCalls++
	hook := d.stopHook
	contextHook := d.stopWithContextHook
	d.mu.Unlock()

	if fakeProc == nil {
		return errors.New("test: unknown fake process")
	}
	if contextHook != nil {
		return contextHook(ctx, fakeProc)
	}
	if hook != nil {
		return hook(fakeProc)
	}
	fakeProc.exit()
	return nil
}

var _ AgentStopBudgeter = (*fakeDriver)(nil)

func (d *fakeDriver) StopBudget() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stopBudget
}

func (d *fakeDriver) VerifyExit(proc *AgentProcess) (bool, error) {
	d.mu.Lock()
	hook := d.verifyExitHook
	d.mu.Unlock()
	if hook != nil {
		return hook(proc)
	}
	return isProcessDone(proc), nil
}

func (d *fakeDriver) lastProcess() *fakeProcess {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastProc
}

type fakeProcess struct {
	mu      sync.Mutex
	done    chan struct{}
	closed  bool
	waitErr error
	stderr  string
	health  subprocess.HealthState
	handle  *AgentProcess
}

type sessionApproveCapture struct {
	SessionID string
	RequestID string
	TurnID    string
	Decision  string
}

func newFakeProcess(agentName string, command string, cwd string, sessionID string) *fakeProcess {
	proc := &fakeProcess{
		done:   make(chan struct{}),
		health: subprocess.HealthState{Healthy: true},
	}
	proc.handle = &AgentProcess{
		PID:       1,
		AgentName: agentName,
		Command:   command,
		Cwd:       cwd,
		SessionID: sessionID,
		caps: acp.Caps{
			SupportsLoadSession: true,
			SupportedModes:      []string{"chat"},
		},
		StartedAt: time.Now().UTC(),
		done:      proc.done,
		waitFn:    proc.wait,
		stderrFn:  proc.stderrOutput,
		healthStateFn: func() subprocess.HealthState {
			proc.mu.Lock()
			defer proc.mu.Unlock()
			return proc.health
		},
	}
	return proc
}

func (p *fakeProcess) wait() error {
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waitErr
}

func (p *fakeProcess) stderrOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stderr
}

func (p *fakeProcess) setHealth(state subprocess.HealthState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.health = state
}

func (p *fakeProcess) exit() {
	p.finish(nil, "")
}

func (p *fakeProcess) crash(err error, stderr string) {
	p.finish(err, stderr)
}

func (p *fakeProcess) finish(err error, stderr string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.waitErr = err
	p.stderr = stderr
	if !p.closed {
		p.closed = true
		close(p.done)
	}
}

func recordResumeReplayFixture(t *testing.T, manager *Manager, session *Session, contextText string) {
	t.Helper()

	turnID := "turn-resume-replay"
	now := time.Now().UTC()
	toolInput, err := json.Marshal(map[string]string{
		"path": strings.Repeat("nested/path/", 80) + "fixture.txt",
	})
	if err != nil {
		t.Fatalf("json.Marshal(tool input) error = %v", err)
	}
	events := []acp.AgentEvent{
		{
			Type:      acp.EventTypeUserMessage,
			TurnID:    turnID,
			Timestamp: now,
			Text:      contextText,
		},
		{
			Type:      acp.EventTypeAgentMessage,
			TurnID:    turnID,
			Timestamp: now.Add(time.Millisecond),
			Text:      "Acknowledged " + contextText,
		},
		acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			TurnID:     turnID,
			ToolCallID: "tool-resume-replay",
			Timestamp:  now.Add(2 * time.Millisecond),
		}.WithTool("read", toolInput, false),
		acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			TurnID:     turnID,
			ToolCallID: "tool-resume-replay",
			Timestamp:  now.Add(3 * time.Millisecond),
			Text:       strings.Repeat("tool-noise-line\n", 80),
		}.WithTool("read", nil, false),
	}
	for _, event := range events {
		if err := manager.recordEvent(testutil.Context(t), session, event); err != nil {
			t.Fatalf("recordEvent(%q) error = %v", event.Type, err)
		}
	}
}

func assertResumeReplayEqualsPrunedEvents(
	t *testing.T,
	systemPrompt string,
	events []store.SessionEvent,
) {
	t.Helper()

	if got := strings.Count(systemPrompt, resumeReplayOpenTag); got != 1 {
		t.Fatalf("resume replay start markers = %d, want 1: %q", got, systemPrompt)
	}
	if got := strings.Count(systemPrompt, resumeReplayCloseTag); got != 1 {
		t.Fatalf("resume replay end markers = %d, want 1: %q", got, systemPrompt)
	}
	want, err := transcript.Assemble(events)
	if err != nil {
		t.Fatalf("transcript.Assemble(events) error = %v", err)
	}
	want = transcript.Prune(want, transcript.PruneOptions{Dedup: true})
	got := resumeReplayMessagesFromPrompt(t, systemPrompt)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resume replay = %#v, want pruned transcript %#v", got, want)
	}
}

func resumeReplayMessagesFromPrompt(t *testing.T, systemPrompt string) []transcript.Message {
	t.Helper()

	_, replayAndSuffix, ok := strings.Cut(systemPrompt, "<compozy_context_replay>\n")
	if !ok {
		t.Fatalf("system prompt is missing replay start marker: %q", systemPrompt)
	}
	replayJSON, _, ok := strings.Cut(replayAndSuffix, "\n</compozy_context_replay>")
	if !ok {
		t.Fatalf("system prompt is missing replay end marker: %q", systemPrompt)
	}
	var messages []transcript.Message
	if err := json.Unmarshal([]byte(replayJSON), &messages); err != nil {
		t.Fatalf("json.Unmarshal(resume replay) error = %v", err)
	}
	return messages
}

func assertContextRebuiltMarkerCount(t *testing.T, events []store.SessionEvent, want int) {
	t.Helper()

	messages, err := transcript.Assemble(events)
	if err != nil {
		t.Fatalf("transcript.Assemble(events) error = %v", err)
	}
	count := 0
	for _, message := range messages {
		if message.Role == transcript.RoleSystem && message.Content == "Context rebuilt from log." {
			count++
		}
	}
	if count != want {
		t.Fatalf("context rebuilt marker count = %d, want %d", count, want)
	}
}

func waitForCondition(t *testing.T, label string, condition func() bool) {
	t.Helper()
	testutil.Eventually(t, label, 10*time.Second, condition)
}

func (d *fakeDriver) Kill(_ context.Context, proc *AgentProcess) error {
	d.mu.Lock()
	fakeProc := d.processes[proc]
	hook := d.killHook
	d.killCalls++
	d.mu.Unlock()
	if fakeProc == nil {
		return errors.New("test: unknown fake process")
	}
	if hook != nil {
		return hook(fakeProc)
	}
	fakeProc.exit()
	return nil
}

func (*fakeEventRecorder) MaxEventSequence(context.Context) (int64, error) {
	return 0, nil
}

func (*fakeEventRecorder) QueryEventMetadata(context.Context, store.EventQuery) ([]store.EventMetadata, error) {
	return nil, nil
}

func (r *failingSinglePromptRecorder) MaxEventSequence(context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return int64(len(r.events)), nil
}

func (r *failingSinglePromptRecorder) QueryEventMetadata(
	ctx context.Context, query store.EventQuery,
) ([]store.EventMetadata, error) {
	rows, err := r.Query(ctx, query)
	return testMetadataFromEvents(rows), err
}

func testMetadataFromEvents(rows []store.SessionEvent) []store.EventMetadata {
	result := make([]store.EventMetadata, len(rows))
	for i, row := range rows {
		result[i] = store.EventMetadata{
			ID: row.ID, SessionID: row.SessionID, Sequence: row.Sequence,
			TurnID: row.TurnID, Type: row.Type, AgentName: row.AgentName, Timestamp: row.Timestamp,
		}
	}
	return result
}

func (l *recordingHostedMCPLauncher) ToolDigest(context.Context, string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.toolDigest, l.toolDigestErr
}

func (l *recordingHostedMCPLauncher) WaitForBindToolDigest(ctx context.Context, sessionID string) (string, error) {
	if err := l.WaitForBind(ctx, sessionID); err != nil {
		return "", err
	}
	return l.ToolDigest(ctx, sessionID)
}

func (l *recordingHostedMCPLauncher) InitialToolDigest(string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.initialToolDigest != "" {
		return l.initialToolDigest, true
	}
	return l.toolDigest, true
}

// userLifecycleResolver resolves the User scope over the harness workspace configuration.
type userLifecycleResolver struct {
	WorkspaceResolver
	resolved workspacepkg.ResolvedWorkspace
}

var _ workspacepkg.UserRuntimeResolver = (*userLifecycleResolver)(nil)

func (r *userLifecycleResolver) ResolveUser(
	_ context.Context,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	resolved := r.resolved
	resolved.ProfileID = profileID
	resolved.ProfileName = "default"
	return resolved, nil
}

// simulateDaemonRestart clears the shutdown marker the way a new daemon process starts without one,
// for tests that drive shutdown and the following boot through one Manager.
func simulateDaemonRestart(manager *Manager) {
	manager.daemonShutdown.Store(nil)
}

// Creates the same input-only child the daemon title generator owns, through the real manager.
func spawnSideTitleHelper(t *testing.T, h *harness, parentID string) *Session {
	t.Helper()
	helper, err := h.manager.Spawn(t.Context(), &SpawnOpts{
		ParentSessionID:  parentID,
		AgentName:        "coder",
		SpawnRole:        SpawnRoleAutoTitle,
		TTL:              time.Minute,
		AutoStopOnParent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	events, err := h.manager.Prompt(t.Context(), helper.ID, "Generate a concise title")
	if err != nil {
		t.Fatal(err)
	}
	collectEvents(t, events)
	if err := h.manager.Stop(t.Context(), helper.ID); err != nil {
		t.Fatal(err)
	}
	return helper
}
