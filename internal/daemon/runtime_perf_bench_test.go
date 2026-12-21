package daemon

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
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
