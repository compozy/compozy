package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/core"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	compozysdk "github.com/compozy/compozy/sdk/go"
	"github.com/gin-gonic/gin"
)

func BenchmarkRuntimeAgentCatalogList(b *testing.B) {
	catalog := newResourceCatalog(cloneAgentDef)
	catalog.Replace(1, daemonBenchmarkAgentRecords(256, "ws-bench"))
	dependency := agentCatalogDependency(catalog)
	resolved := &workspace.ResolvedWorkspace{ID: "ws-bench"}
	b.ReportAllocs()
	for b.Loop() {
		rows, err := dependency.ListAgentsForWorkspace(b.Context(), resolved)
		if err != nil || len(rows) != 256 || rows[255].Def.Prompt != "workspace prompt 255" {
			b.Fatalf("workspace rows = %d, error = %v", len(rows), err)
		}
	}
}

func BenchmarkRuntimeCompactSessionPage(b *testing.B) {
	commands := make([]store.SessionAdvertisedCommand, 256)
	for i := range commands {
		commands[i] = store.SessionAdvertisedCommand{
			Name: fmt.Sprintf("command-%03d", i), Input: &store.SessionAdvertisedCommandInput{Hint: "input"},
		}
	}
	infos := make([]*session.Info, 50)
	for i := range infos {
		infos[i] = &session.Info{
			ID: fmt.Sprintf("sess-%02d", i), ProfileID: store.DefaultProfileID, AgentName: "coder", Provider: "claude",
			AdvertisedCommands: commands, ACPCapsKnown: true,
			ACPCaps: acp.Caps{SupportsLoadSession: true, ConfigOptions: []acp.SessionConfigOption{{
				ID: "model", Kind: acp.SessionConfigOptionKindSelect, Values: make([]acp.SessionConfigOptionValue, 80),
			}}},
			Lineage: runtimeBenchLineage(b, store.SessionLineage{
				RootSessionID: "root", ParentSessionID: "root", SpawnDepth: 1, Kind: store.LineageKindSpawn,
			}, store.SessionPermissionPolicy{Tools: []string{"compozy__session_list"}, Skills: []string{"review"}}),
		}
	}
	manager := &apitest.StubSessionManager{
		ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
			return session.ListPage{Sessions: infos, Limit: len(infos), Total: len(infos)}, nil
		},
	}
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Sessions: manager, Logger: discardLogger()})
	engine := gin.New()
	engine.GET("/sessions", handlers.ListSessions)
	request := httptest.NewRequestWithContext(
		b.Context(), http.MethodGet, "/sessions?all_workspaces=true&include_capabilities=false", http.NoBody,
	)
	last := []byte(`"id":"sess-49"`)
	commandsKey := []byte(`"available_commands":[]`)
	b.ReportAllocs()
	for b.Loop() {
		reply := httptest.NewRecorder()
		engine.ServeHTTP(reply, request)
		if reply.Code != http.StatusOK || !bytes.Contains(reply.Body.Bytes(), last) ||
			bytes.Count(reply.Body.Bytes(), commandsKey) != len(infos) {
			b.Fatalf("compact page status=%d bytes=%d", reply.Code, reply.Body.Len())
		}
	}
}

// Count actual SQLite reads at the resolver boundary, including failed root probes.
type runtimeRootRegistry struct {
	*globaldb.GlobalDB
	reads int
}

func (r *runtimeRootRegistry) GetWorkspace(ctx context.Context, id string) (workspace.Workspace, error) {
	r.reads++
	return r.GlobalDB.GetWorkspace(ctx, id)
}

func runtimeRootFixture(
	ctx context.Context, tb testing.TB, healthy int, opts ...workspace.Option,
) (*runtimeRootRegistry, *workspace.Resolver, config.HomePaths, []workspace.Workspace) {
	tb.Helper()
	base := tb.TempDir()
	home, err := config.ResolveHomePathsFrom(filepath.Join(base, "home"))
	if err != nil {
		tb.Fatal(err)
	}
	if err := config.EnsureHomeLayout(home); err != nil {
		tb.Fatal(err)
	}
	db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(base, store.GlobalDatabaseName))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			tb.Error(err)
		}
	})
	registry := &runtimeRootRegistry{GlobalDB: db}
	defaults := []workspace.Option{
		workspace.WithHomePaths(home), workspace.WithLogger(discardLogger()),
		workspace.WithSnapshotTTL(agentConfigMaxStaleness),
	}
	resolver, err := workspace.NewResolver(registry, append(defaults, opts...)...)
	if err != nil {
		tb.Fatal(err)
	}
	rows := make([]workspace.Workspace, 5+healthy)
	for i := range rows {
		name := fmt.Sprintf("project-%02d", i)
		root := filepath.Join(base, name)
		if i >= 5 {
			if err := os.Mkdir(root, 0o700); err != nil {
				tb.Fatal(err)
			}
		}
		rows[i] = workspace.Workspace{ID: fmt.Sprintf("ws_%016x", i+1), Name: name, RootDir: root}
		if err := registry.InsertWorkspace(ctx, rows[i]); err != nil {
			tb.Fatal(err)
		}
	}
	return registry, resolver, home, rows
}

// Streamed text reaches the notifier for each chunk and has no hook family.
func BenchmarkRuntimeStreamedTextNotification(b *testing.B) {
	notifier := newHooksNotifier(discardLogger(), nil)
	notifier.setRuntime(&fakeHookRuntime{}, nil)
	sess := unitIntegrationSession()
	event := acp.AgentEvent{Type: acp.EventTypeAgentMessage, SessionID: "acp-1", TurnID: "turn-1", Text: "chunk"}
	b.ReportAllocs()
	for b.Loop() {
		notifier.OnAgentEventForSession(b.Context(), sess, event)
	}
}

// A bundled extension reads one page of sessions through its SDK transport.
func BenchmarkRuntimeExtensionResponse(b *testing.B) {
	page := []byte("[" + strings.Repeat(`{"id":"sess-0000","state":"stopped","agent":"codex"},`, 1000) + "0]")
	requests, output := io.Pipe()
	input, responses := io.Pipe()
	served := make(chan error, 1)
	go func() {
		decoder := json.NewDecoder(requests)
		for {
			var request struct {
				ID json.RawMessage `json:"id"`
			}
			if err := decoder.Decode(&request); err != nil {
				served <- err
				return
			}
			line := bytes.Join(
				[][]byte{[]byte(`{"jsonrpc":"2.0","id":`), request.ID, []byte(`,"result":`), page, []byte("}\n")},
				nil,
			)
			if _, err := responses.Write(line); err != nil {
				served <- err
				return
			}
		}
	}()
	transport := compozysdk.NewStdioTransport(compozysdk.StdioTransportOptions{Input: input, Output: output})
	b.ReportAllocs()
	for b.Loop() {
		var result json.RawMessage
		if err := transport.Call(b.Context(), "sessions/list", nil, &result); err != nil {
			b.Fatal(err)
		}
		if len(result) != len(page) {
			b.Fatalf("result = %d bytes, want %d", len(result), len(page))
		}
	}
	b.StopTimer()
	if err := errors.Join(output.Close(), responses.Close(), transport.Close()); err != nil {
		b.Fatal(err)
	}
	if err := <-served; !errors.Is(err, io.EOF) {
		b.Fatalf("responder stopped with %v, want EOF", err)
	}
}

// Session lists, facets, and details need the repository of each workspace but none of its resources.
func BenchmarkRuntimeSessionRepositories(b *testing.B) {
	_, resolver, home, rows := runtimeRootFixture(b.Context(), b, 1)
	target := rows[len(rows)-1]
	for i := range 96 {
		dir := filepath.Join(target.RootDir, ".compozy", "skills", fmt.Sprintf("skill-%02d", i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: skill-%02d\ndescription: Benchmark skill\n---\nBody\n", i)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	git, err := worktree.NewRealGitRunner(0)
	if err != nil {
		b.Fatal(err)
	}
	prs := worktree.NewPullRequestService(b.Context(), nil, nil, git, nil)
	b.Cleanup(prs.Close)
	adapter := sessionPullRequestAdapter{service: prs, resolver: &daemonWorktreeWorkspaceResolver{
		resolver: resolver, homePaths: home,
	}}
	scope := store.ReadScope{ProfileID: store.DefaultProfileID}
	b.ReportAllocs()
	for b.Loop() {
		keys, defaults := adapter.CatalogRepositories(b.Context(), scope, []string{target.ID})
		if keys[target.ID] != localRepositoryPrefix+target.ID || len(defaults[target.ID]) == 0 {
			b.Fatalf("keys = %v, defaults = %v", keys, defaults)
		}
	}
}

// One event page of tool calls and results, from the stored rows to the public payloads.
func BenchmarkRuntimeSessionEventPage(b *testing.B) {
	output := strings.Repeat("line of tool output\n", 100)
	rows := make([]store.SessionEvent, 0, 100)
	for i := range 100 {
		kind := acp.EventTypeToolCall
		body := map[string]any{
			"schema": transcript.CanonicalSchema, "type": kind, "tool_call_id": fmt.Sprintf("call-%d", i/2),
			"tool_name": "Bash", "tool_input": map[string]any{"command": "go test ./internal/api/core"},
		}
		if i%2 == 1 {
			kind = acp.EventTypeToolResult
			body["type"], body["tool_result"] = kind, map[string]any{"content": output}
		}
		content, err := json.Marshal(body)
		if err != nil {
			b.Fatal(err)
		}
		rows = append(rows, store.SessionEvent{
			ID: fmt.Sprintf("evt-%d", i), SessionID: "sess-1", TurnID: "turn-1", Type: kind,
			Sequence: int64(i + 1), Content: string(content),
		})
	}
	info := &session.Info{ID: "sess-1", Lineage: &store.SessionLineage{RootSessionID: "sess-1"}}
	b.ReportAllocs()
	for b.Loop() {
		for _, event := range core.EnrichDisplayEventPage(b.Context(), nil, "sess-1", rows) {
			if core.SessionEventPayloadFromEvent(event, info).ID != event.ID {
				b.Fatal("event payload lost its identifier")
			}
		}
	}
}

// The hook bridge reads the session for each agent event.
func BenchmarkRuntimeAgentEventHookContext(b *testing.B) {
	tools := make([]string, 64)
	for i := range tools {
		tools[i] = fmt.Sprintf("compozy__tool_%02d", i)
	}
	target := &session.Session{
		ID:        "sess-1",
		AgentName: "coder",
		Provider:  "claude",
		State:     session.StateActive,
		Lineage:   runtimeBenchLineage(b, store.SessionLineage{}, store.SessionPermissionPolicy{Tools: tools}),
	}
	b.ReportAllocs()
	for b.Loop() {
		if hookSessionContext(target).SessionID != target.ID {
			b.Fatal("hook context lost the session")
		}
	}
}

func BenchmarkRuntimeWorkspaceHookRebuild(b *testing.B) {
	registry, resolver, _, _ := runtimeRootFixture(b.Context(), b, 3)
	state := &bootState{registry: registry, workspaceResolver: resolver, logger: discardLogger(),
		skillsRegistry: skills.NewRegistry(skills.RegistryConfig{})}
	load := chainDeclarationProviders(new(Daemon).hookBindingProviders(state, nil)...)
	b.ReportAllocs()
	for b.Loop() {
		// The skill watcher invalidates snapshots before rebuilding declarations.
		resolver.InvalidateAll()
		if _, err := load(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(registry.reads)/float64(b.N), "workspace-reads/op")
}

func BenchmarkRuntimeWorkspaceSkillRediscovery(b *testing.B) {
	_, resolver, _, rows := runtimeRootFixture(b.Context(), b, 1)
	owner := rows[len(rows)-1]
	for i := range 200 {
		name := fmt.Sprintf("skill-%03d", i)
		dir := filepath.Join(owner.RootDir, ".compozy", "skills", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: Benchmark skill\n---\nBody.\n", name)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := resolver.Resolve(b.Context(), owner.ID); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		// A change in one watched root invalidates every workspace snapshot.
		resolver.InvalidateAll()
		resolved, err := resolver.Resolve(b.Context(), owner.ID)
		if err != nil {
			b.Fatal(err)
		}
		if len(resolved.Skills) < 200 {
			b.Fatalf("resolved %d skills, want at least 200", len(resolved.Skills))
		}
	}
}

func BenchmarkRuntimeMissingWorkspaceWorktrees(b *testing.B) {
	registry, resolver, home, rows := runtimeRootFixture(b.Context(), b, 0)
	allowed := make(map[string]bool)
	now := time.Now().UTC()
	for i := range 40 {
		ws := rows[i%len(rows)]
		allowed[ws.ID] = true
		id := fmt.Sprintf("wt-%02d", i)
		item := worktree.Worktree{ID: id, WorkspaceID: ws.ID, ProfileID: store.DefaultProfileID,
			Name: id, Branch: id, Path: filepath.Join(ws.RootDir, id), State: worktree.StateReady,
			Origin: worktree.OriginManual, SetupState: worktree.SetupNone, CreatedAt: now, UpdatedAt: now}
		if err := registry.Worktrees.Insert(b.Context(), item); err != nil {
			b.Fatal(err)
		}
	}
	git, err := worktree.NewRealGitRunner(0)
	if err != nil {
		b.Fatal(err)
	}
	prs := worktree.NewPullRequestService(b.Context(), registry.Worktrees, nil, git, nil)
	b.Cleanup(prs.Close)
	service := worktree.NewService(registry.Worktrees, git, worktree.WithPullRequests(prs),
		worktree.WithWorkspaceResolver(&daemonWorktreeWorkspaceResolver{resolver: resolver, homePaths: home}))
	scope := store.ReadScope{ProfileID: store.DefaultProfileID}
	b.ReportAllocs()
	for b.Loop() {
		list, err := service.ListAggregate(b.Context(), scope, allowed, false)
		if err != nil {
			b.Fatal(err)
		}
		if len(list.Worktrees) != 40 {
			b.Fatalf("listed %d worktrees, want 40", len(list.Worktrees))
		}
	}
	b.ReportMetric(float64(registry.reads)/float64(b.N), "workspace-reads/op")
}

func runtimeCatalogFixture(
	ctx context.Context,
	tb testing.TB,
) (*runtimeRootRegistry, *session.Manager, session.ListQuery) {
	tb.Helper()
	registry, resolver, home, rows := runtimeRootFixture(ctx, tb, 0)
	git, err := worktree.NewRealGitRunner(0)
	if err != nil {
		tb.Fatal(err)
	}
	prs := worktree.NewPullRequestService(ctx, registry.Worktrees, nil, git, nil)
	tb.Cleanup(prs.Close)
	manager, err := session.NewManager(session.WithHomePaths(home), session.WithSessionCatalog(registry.GlobalDB))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := manager.Shutdown(context.WithoutCancel(ctx)); err != nil {
			tb.Error(err)
		}
	})
	manager.ConfigurePullRequests(sessionPullRequestAdapter{
		service: prs, resolver: &daemonWorktreeWorkspaceResolver{resolver: resolver, homePaths: home},
	}, registry.GlobalDB)
	query := session.ListQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, AllWorkspaces: true}
	for _, row := range rows {
		query.WorkspaceIDs = append(query.WorkspaceIDs, row.ID)
	}
	return registry, manager, query
}

func BenchmarkRuntimeMissingWorkspaceCatalogFacets(b *testing.B) {
	registry, manager, query := runtimeCatalogFixture(b.Context(), b)
	registry.reads = 0
	b.ReportAllocs()
	for b.Loop() {
		if _, err := manager.CatalogFacets(b.Context(), query); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(registry.reads)/float64(b.N), "workspace-reads/op")
}

func BenchmarkRuntimeNativeSkillFilter(b *testing.B) {
	root := b.TempDir()
	profile := sessionSkillInjectionProfile{
		sessionID: "session", provider: "claude", nativeRoots: map[string]struct{}{root: {}},
		logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	// CI copies this workload to the base revision, where filter logs each
	// skill. Bind the signature once so that one iteration is one turn.
	var turn func() (func(*skills.Skill) bool, func())
	switch apply := any(profile.filter).(type) {
	case func(context.Context, *skills.Skill) bool:
		ctx := b.Context()
		keep := func(skill *skills.Skill) bool { return apply(ctx, skill) }
		turn = func() (func(*skills.Skill) bool, func()) { return keep, func() {} }
	case func(context.Context) (func(*skills.Skill) bool, func()):
		ctx := b.Context()
		turn = func() (func(*skills.Skill) bool, func()) { return apply(ctx) }
	default:
		b.Fatalf("unsupported skill filter signature %T", apply)
	}
	rows := make([]skills.Skill, 96)
	for i := range rows {
		name := fmt.Sprintf("skill-%03d", i)
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		path := filepath.Join(dir, "SKILL.md")
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			b.Fatal(err)
		}
		rows[i] = skills.Skill{
			Meta:     skills.SkillMeta{Name: name},
			RootDir:  root,
			FilePath: path,
			Origin:   "claude",
			Enabled:  true,
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		keep, report := turn()
		for i := range rows {
			if keep(&rows[i]) {
				b.Fatal("native winner was injected")
			}
		}
		report()
	}
}

// runtimeMCPStateManager gives every session the same runtime home, as sessions of one user have.
type runtimeMCPStateManager struct {
	*sessionMCPManagerStub
	inventory *runtimeMCPInventory
	home      string
}

func (m *runtimeMCPStateManager) MCPReadSnapshot(
	ctx context.Context, id string, catalog toolspkg.AdvertisedCatalog,
) (session.MCPRuntimeSnapshot, error) {
	inventory, err := m.inventory.List(ctx, runtimemcp.Request{
		Runtime: "claude",
		Context: runtimemcp.ReadContext{Home: m.home, SystemRoot: m.home, CWD: filepath.Join(m.home, id)},
	})
	if err != nil {
		return session.MCPRuntimeSnapshot{}, err
	}
	result, err := m.sessionMCPManagerStub.MCPReadSnapshot(ctx, id, catalog)
	if len(inventory.Runtimes) != 0 {
		result.Inventory = inventory.Runtimes[0]
	}
	return result, err
}

// Claude Code rewrites its state file every few seconds while its servers stay the same.
// One operation is the poll and the summary pass of 22 sessions after such a rewrite.
func BenchmarkRuntimeMCPUnrelatedState(b *testing.B) {
	const toolCount = 403
	executor := &sessionMCPExecutorStub{descriptors: make([]toolspkg.MCPToolDescriptor, toolCount)}
	for i := range executor.descriptors {
		executor.descriptors[i] = toolspkg.MCPToolDescriptor{
			RawName: fmt.Sprintf("tool_%03d", i), ReadOnly: true, InputSchema: json.RawMessage(`{"type":"object"}`),
		}
	}
	model, manager, _, _ := newSessionMCPReadFixtureWithExecutor(b, executor, 2*toolCount)
	now := time.Now()
	inventory := newTestRuntimeMCPInventory(b)
	inventory.now = func() time.Time { return now }
	home := b.TempDir()
	path := filepath.Join(home, ".claude.json")
	history := strings.Repeat(`{"display":"prompt","pastedContents":{}},`, 4000)
	rewrite := func(tick int) {
		state := fmt.Sprintf(
			`{"numStartups":%d,"history":[%s{}],"mcpServers":{"alpha":{"command":"echo"}}}`, tick, history,
		)
		if err := os.WriteFile(path, []byte(state), 0o600); err != nil {
			b.Fatal(err)
		}
		// The watcher normally reads a rewrite after some time, not in the same clock tick.
		settled := time.Now().Add(-time.Minute)
		if err := os.Chtimes(path, settled, settled); err != nil {
			b.Fatal(err)
		}
	}
	rewrite(0)
	for i := range 22 {
		manager.boundIDs = append(manager.boundIDs, fmt.Sprintf("sess-%d", i))
	}
	model.state.sessions = &runtimeMCPStateManager{sessionMCPManagerStub: manager, inventory: inventory, home: home}
	model.state.runtimeMCPInventory = inventory
	for range 2 {
		if err := model.refresh(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for tick := 1; b.Loop(); tick++ {
		b.StopTimer()
		rewrite(tick)
		b.StartTimer()
		now = now.Add(model.summaryIdleTTL())
		inventory.Poll(b.Context())
		if err := model.refresh(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
}

// Each session policy read enumerates the consented MCP servers and the published extension tools.
func BenchmarkRuntimeMCPSourceGrants(b *testing.B) {
	const servers, extensionTools = 24, 300
	scope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
	serverRecords := make([]resources.Record[config.MCPServer], servers)
	for i := range serverRecords {
		serverRecords[i] = resources.Record[config.MCPServer]{
			ID: fmt.Sprintf("server-%02d", i), Version: 1, Scope: scope, Owner: *extensionOwner("notes"),
			Spec: config.MCPServer{
				Name: fmt.Sprintf("notes_%02d", i), Transport: "http", URL: "https://example.com/mcp",
				Headers: map[string]string{"X-Client": "bench"},
			},
		}
	}
	toolRecords := make([]resources.Record[toolspkg.Tool], extensionTools)
	for i := range toolRecords {
		toolRecords[i] = resources.Record[toolspkg.Tool]{
			ID: fmt.Sprintf("tool-%03d", i), Version: 1, Scope: scope, Owner: *extensionOwner("notes"),
		}
	}
	state := &bootState{
		mcpDigestKeys:    vault.NewMCPDigestKeyProvider(b.TempDir()),
		mcpServerCatalog: newResourceCatalog(cloneDaemonMCPServer),
		toolCatalog:      newResourceCatalog(cloneToolSpec),
	}
	state.mcpServerCatalog.Replace(1, serverRecords)
	state.toolCatalog.Replace(1, toolRecords)
	policyScope := toolspkg.Scope{ProfileID: store.DefaultProfileID}
	b.ReportAllocs()
	for b.Loop() {
		grants, err := operatorConsentedSourceGrants(b.Context(), state, policyScope)
		if err != nil || len(grants) != servers+extensionTools {
			b.Fatalf("source grants = %d, %v", len(grants), err)
		}
	}
}

// The declaration watcher reads this snapshot for every bound session of a workspace that has skills.
func BenchmarkRuntimeSessionMCPSnapshot(b *testing.B) {
	const sessions, workspaceSkills = 4, 64
	fixture := newInstanceMCPProjectionFixture(b, sessions, 0, 8, false)
	ws, err := fixture.model.state.workspaceResolver.Get(b.Context(), "ws-instance-perf")
	if err != nil {
		b.Fatal(err)
	}
	for i := range workspaceSkills {
		name := fmt.Sprintf("skill-%03d", i)
		dir := filepath.Join(ws.RootDir, config.DirName, config.SkillsDirName, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: Benchmark skill.\n---\nBody.\n", name)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, id := range fixture.ids {
			snapshot, err := fixture.sessions.Manager.MCPReadSnapshot(b.Context(), id, toolspkg.AdvertisedCatalog{})
			if err != nil || snapshot.Inventory.Runtime != "acpmock" {
				b.Fatalf("session MCP snapshot = %+v, %v", snapshot.Inventory, err)
			}
		}
	}
}

// Each command loads the config several times with a warning sink.
func BenchmarkRuntimeConfigLoadWithWarningSink(b *testing.B) {
	home, err := config.ResolveHomePathsFrom(filepath.Join(b.TempDir(), "home"))
	if err != nil {
		b.Fatal(err)
	}
	if err := config.EnsureHomeLayout(home); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(home.ConfigFile, []byte("[defaults]\nagent = \"bench\"\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	sink := config.WithWindowManagerWarning(func(key string, _ bool) { b.Errorf("unexpected warning for %s", key) })
	b.ReportAllocs()
	for b.Loop() {
		cfg, err := config.LoadForHome(home, sink)
		if err != nil {
			b.Fatal(err)
		}
		if cfg.Defaults.Agent != "bench" {
			b.Fatalf("agent = %q, want bench", cfg.Defaults.Agent)
		}
	}
}

// Each command and each tool bridge pays for package initialization before it does any work.
// The byte and allocation columns report the totals that the Go runtime traces for that phase.
// The helper variable keeps the child from building the shared test fixtures.
func BenchmarkRuntimeProcessInit(b *testing.B) {
	executable, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	var size, allocs, runs float64
	for b.Loop() {
		command := exec.CommandContext(b.Context(), executable, "-test.run=^$")
		command.Env = append(os.Environ(), "GODEBUG=inittrace=1", "COMPOZY_DAEMON_GOLEAK_HELPER=1")
		var trace bytes.Buffer
		command.Stderr = &trace
		if err := command.Run(); err != nil {
			b.Fatalf("start the test process: %v", err)
		}
		// A line reads: init <package> @<start> ms, <clock> ms clock, <size> bytes, <count> allocs
		for line := range strings.Lines(trace.String()) {
			var name string
			var start, clock, lineSize, lineAllocs float64
			if _, err := fmt.Sscanf(
				line, "init %s @%f ms, %f ms clock, %f bytes, %f allocs", &name, &start, &clock, &lineSize, &lineAllocs,
			); err != nil {
				continue
			}
			size += lineSize
			allocs += lineAllocs
		}
		runs++
	}
	if size == 0 {
		b.Fatal("the process reported no package initialization")
	}
	b.ReportMetric(size/runs, "B/op")
	b.ReportMetric(allocs/runs, "allocs/op")
}

// Each browser call checks access after the workspace snapshot can expire.
func BenchmarkRuntimeBrowserAccess(b *testing.B) {
	registry, resolver, home, rows := runtimeRootFixture(b.Context(), b, 1, workspace.WithSnapshotTTL(0))
	profiles, err := profile.NewManager(profile.WithStore(registry.GlobalDB), profile.WithHomePaths(home))
	if err != nil {
		b.Fatal(err)
	}
	target := rows[len(rows)-1]
	for i := range 100 {
		name := fmt.Sprintf("skill-%03d", i)
		dir := filepath.Join(target.RootDir, ".compozy", "skills", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: Benchmark skill.\n---\n", name)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	state := &bootState{workspaceResolver: resolver, profiles: profiles}
	operator := browser.Actor{
		Kind: browser.ActorHuman, ID: "operator", IsOperator: true,
		ProfileID: store.DefaultProfileID, WorkspaceID: target.ID,
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := state.authorizeBrowser(b.Context(), operator); err != nil {
			b.Fatal(err)
		}
	}
}

// Read the same stored policy on both sides of the representation change.
func runtimeBenchLineage(
	b *testing.B,
	lineage store.SessionLineage,
	policy store.SessionPermissionPolicy,
) *store.SessionLineage {
	b.Helper()
	raw, err := store.EncodeSessionPermissionPolicy(policy)
	if err != nil {
		b.Fatal(err)
	}
	value, err := store.DecodeCatalogSessionLineage("", "", lineage, raw)
	if err != nil {
		b.Fatal(err)
	}
	return value
}
