package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	compozysdk "github.com/compozy/compozy/sdk/go"
)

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
		worktree.WithWorkspaceResolver(daemonWorktreeWorkspaceResolver{resolver: resolver, homePaths: home}))
	scope := store.ReadScope{ProfileID: store.DefaultProfileID}
	b.ReportAllocs()
	for b.Loop() {
		list, err := service.ListAggregate(b.Context(), scope, allowed)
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
		service: prs, resolver: daemonWorktreeWorkspaceResolver{resolver: resolver, homePaths: home},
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
	// CI copies this workload to the base revision, where filter predates
	// caller context. Bind the signature once outside the timed loop.
	var filter func(*skills.Skill) bool
	switch apply := any(profile.filter).(type) {
	case func(*skills.Skill) bool:
		filter = apply
	case func(context.Context, *skills.Skill) bool:
		ctx := b.Context()
		filter = func(skill *skills.Skill) bool { return apply(ctx, skill) }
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
		for i := range rows {
			if filter(&rows[i]) {
				b.Fatal("native winner was injected")
			}
		}
	}
}
