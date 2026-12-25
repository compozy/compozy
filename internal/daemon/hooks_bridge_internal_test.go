package daemon

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/toolmeta"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type stubHookWorkspaceRegistry struct {
	workspaces []workspacepkg.Workspace
}

func (s stubHookWorkspaceRegistry) ListWorkspaces(context.Context) ([]workspacepkg.Workspace, error) {
	return append([]workspacepkg.Workspace(nil), s.workspaces...), nil
}

type stubHookWorkspaceResolver struct {
	mu          sync.Mutex
	calls       []string
	resolveFunc func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
	warnOnce    map[string]bool
}

func (s *stubHookWorkspaceResolver) Resolve(ctx context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
	s.mu.Lock()
	s.calls = append(s.calls, id)
	s.mu.Unlock()
	return s.resolveFunc(ctx, id)
}

func (s *stubHookWorkspaceResolver) ResolveOrRegister(
	ctx context.Context,
	path string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.Resolve(ctx, path)
}

func (s *stubHookWorkspaceResolver) ConsumeMissingRootSkipWarning(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.warnOnce == nil {
		s.warnOnce = make(map[string]bool)
	}
	if s.warnOnce[id] {
		return false
	}
	s.warnOnce[id] = true
	return true
}

type hookTestLogHandler struct {
	mu      sync.Mutex
	entries []struct {
		level slog.Level
		msg   string
	}
}

func (h *hookTestLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *hookTestLogHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.entries = append(h.entries, struct {
		level slog.Level
		msg   string
	}{level: r.Level, msg: r.Message})
	h.mu.Unlock()
	return nil
}
func (h *hookTestLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *hookTestLogHandler) WithGroup(string) slog.Handler      { return h }

func (h *hookTestLogHandler) count(level slog.Level, msg string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, entry := range h.entries {
		if entry.level == level && entry.msg == msg {
			n++
		}
	}
	return n
}

func TestRegisteredWorkspacesSkipsArchivedAndDeduplicatesMissingRootWarnings(t *testing.T) {
	t.Parallel()

	archivedAt := time.Unix(1_700_000_000, 0).UTC()
	activeRoot := t.TempDir()
	missingRoot := filepath.Join(t.TempDir(), "missing")
	archivedRoot := filepath.Join(t.TempDir(), "archived-missing")

	registry := &stubHookWorkspaceRegistry{
		workspaces: []workspacepkg.Workspace{
			{ID: "ws_active", RootDir: activeRoot, Name: "active"},
			{ID: "ws_missing", RootDir: missingRoot, Name: "missing"},
			{ID: "ws_archived", RootDir: archivedRoot, Name: "archived", ArchivedAt: &archivedAt},
		},
	}

	var resolveActiveCalls atomic.Int32
	resolver := &stubHookWorkspaceResolver{
		resolveFunc: func(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
			switch id {
			case "ws_active":
				resolveActiveCalls.Add(1)
				return workspacepkg.ResolvedWorkspace{
					ID:      "ws_active",
					RootDir: activeRoot,
				}, nil
			case "ws_missing":
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
			case "ws_archived":
				return workspacepkg.ResolvedWorkspace{
					ID:      "ws_archived",
					RootDir: archivedRoot,
				}, nil
			default:
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
			}
		},
	}
	logs := &hookTestLogHandler{}
	logger := slog.New(logs)

	// First rebuild: skips ws_archived before Resolve, warns once for ws_missing, resolves ws_active.
	got, held, err := registeredWorkspaces(t.Context(), registry, resolver, logger)
	if err != nil {
		t.Fatalf("registeredWorkspaces(1) error = %v", err)
	}
	if len(got) != 1 || got[0].ID != "ws_active" {
		t.Fatalf("registeredWorkspaces(1) = %+v, want [ws_active]", got)
	}
	for _, calledID := range resolver.calls {
		if calledID == "ws_archived" {
			t.Fatalf("archived workspace ws_archived was passed to Resolve: calls=%v", resolver.calls)
		}
	}
	if len(held) != 0 {
		t.Fatalf("registeredWorkspaces(1) held = %+v, want no held project for a missing folder", held)
	}
	if warnCount := logs.count(slog.LevelWarn, "daemon: skipped workspace while rebuilding hooks"); warnCount != 1 {
		t.Fatalf("WARN count after first rebuild = %d, want 1", warnCount)
	}

	// Second rebuild while ws_missing stays missing: no repeat WARN, logged at DEBUG instead.
	got, _, err = registeredWorkspaces(t.Context(), registry, resolver, logger)
	if err != nil {
		t.Fatalf("registeredWorkspaces(2) error = %v", err)
	}
	if len(got) != 1 || got[0].ID != "ws_active" {
		t.Fatalf("registeredWorkspaces(2) = %+v, want [ws_active]", got)
	}
	if warnCount := logs.count(slog.LevelWarn, "daemon: skipped workspace while rebuilding hooks"); warnCount != 1 {
		t.Fatalf("WARN count after second rebuild = %d, want 1", warnCount)
	}
	if debugCount := logs.count(slog.LevelDebug, "daemon: skipped workspace while rebuilding hooks"); debugCount != 1 {
		t.Fatalf("DEBUG count after second rebuild = %d, want 1", debugCount)
	}

	// Unarchiving ws_archived includes it on the next rebuild.
	registry.workspaces[2].ArchivedAt = nil
	got, _, err = registeredWorkspaces(t.Context(), registry, resolver, logger)
	if err != nil {
		t.Fatalf("registeredWorkspaces(unarchived) error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(registeredWorkspaces(unarchived)) = %d, want 2", len(got))
	}
}

type stubHookLensResolver struct {
	*stubHookWorkspaceResolver
	forProfile func(profileName string) (workspacepkg.ResolvedWorkspace, error)
	forUser    func(profileID string) (workspacepkg.ResolvedWorkspace, error)
}

func (s stubHookLensResolver) ResolveForProfile(
	_ context.Context,
	_ string,
	profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.forProfile(profileName)
}

func (s stubHookLensResolver) ResolveUser(
	_ context.Context,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.forUser(profileID)
}

func TestWorkspaceDeclarationProviderIsolatesProfilesWhenOneDoesNotLoad(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the project hooks of a broken profile and give it no private hook", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		project := func(names ...string) workspacepkg.ResolvedWorkspace {
			resolved := workspaceResolvedForTest("ws-1", root)
			for _, name := range names {
				resolved.Config.Hooks.Declarations = append(resolved.Config.Hooks.Declarations, hookspkg.HookDecl{
					Name:    name,
					Event:   hookspkg.HookToolPreCall,
					Source:  hookspkg.HookSourceConfig,
					Mode:    hookspkg.HookModeSync,
					Command: "./" + name + ".sh",
				})
			}
			return resolved
		}
		broken := errors.New("profile configuration does not load")
		resolver := stubHookLensResolver{
			stubHookWorkspaceResolver: &stubHookWorkspaceResolver{
				resolveFunc: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return project("guard"), nil
				},
			},
			forProfile: func(profileName string) (workspacepkg.ResolvedWorkspace, error) {
				if profileName == "broken" {
					return workspacepkg.ResolvedWorkspace{}, broken
				}
				return project("guard", "private"), nil
			},
			forUser: func(string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{}, broken
			},
		}
		provider := workspaceDeclarationProvider(
			nil,
			stubHookWorkspaceRegistry{workspaces: []workspacepkg.Workspace{{ID: "ws-1", RootDir: root}}},
			resolver,
			extensionHookProfileCatalogStub{profiles: []profilepkg.WithCounts{
				{Profile: profilepkg.Profile{ID: "profile-broken", Name: "broken", State: profilepkg.StateActive}},
				{Profile: profilepkg.Profile{ID: "profile-healthy", Name: "healthy", State: profilepkg.StateActive}},
			}},
			nil,
			discardLogger(),
		)
		declared, err := provider(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		published := make(map[string]string, len(declared.decls))
		for _, decl := range declared.decls {
			published[decl.Name] += "[" + decl.PlacementProfileID() + "]"
		}
		if want := map[string]string{"guard": "[]", "private": "[profile-healthy]"}; !maps.Equal(published, want) {
			t.Fatalf("published hooks = %v, want %v", published, want)
		}
	})
}

func TestActiveSkillsForHookDeclarations(t *testing.T) {
	t.Parallel()

	t.Run("Should skip invalid agent local skill layers during hook rebuild", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		agentDir := filepath.Join(root, ".compozy", "agents", "broken-agent")
		if err := os.MkdirAll(filepath.Join(agentDir, "skills", "broken"), 0o755); err != nil {
			t.Fatalf("MkdirAll(agent skills) error = %v", err)
		}
		agentPath := filepath.Join(agentDir, "AGENT.md")
		if err := os.WriteFile(agentPath, []byte("name: broken-agent\n"), 0o644); err != nil {
			t.Fatalf("WriteFile(AGENT.md) error = %v", err)
		}
		if err := os.WriteFile(
			filepath.Join(agentDir, "skills", "broken", "SKILL.md"),
			[]byte("not-frontmatter"),
			0o644,
		); err != nil {
			t.Fatalf("WriteFile(SKILL.md) error = %v", err)
		}

		registry := skills.NewRegistry(skills.RegistryConfig{})
		resolved := &workspacepkg.ResolvedWorkspace{
			ID: "ws-hooks", RootDir: root,
			Agents: []compozyconfig.AgentDef{{
				Name:       "broken-agent",
				SourcePath: agentPath,
			}},
		}

		activeSkills, err := activeSkillsForHookDeclarations(
			t.Context(),
			registry,
			resolved,
			"broken-agent",
			discardLogger(),
		)
		if err != nil {
			t.Fatalf("activeSkillsForHookDeclarations() error = %v", err)
		}
		if len(activeSkills) != 0 {
			t.Fatalf("len(activeSkills) = %d, want 0 for invalid agent-local layer", len(activeSkills))
		}
	})
}

func TestToolPresentationKeepsHookDispatch(t *testing.T) {
	t.Parallel()
	const title = "MCP Tool compozy__tool_search"
	id, ok := toolmeta.ParsePresentationTitle(title)
	if !ok || id.CanonicalToolID != "compozy__tool_search" || hookAgentToolIsNative(title) {
		t.Fatal(id)
	}
	var calls, permissions int
	runtime := &fakeHookRuntime{
		onToolPreCall: func(_ context.Context, p hookspkg.ToolPreCallPayload) error {
			calls++
			if p.ToolID != title {
				t.Errorf("hook tool = %q", p.ToolID)
			}
			return nil
		},
		onPermRequest: func(_ context.Context, p hookspkg.PermissionRequestPayload) error {
			permissions++
			if p.Resource != title {
				t.Errorf("hook resource = %q", p.Resource)
			}
			return nil
		},
	}
	event := acp.AgentEvent{
		Type:     acp.EventTypeToolCall,
		Title:    title,
		Resource: title,
		Raw:      []byte(`{"sessionUpdate":"tool_call","title":"MCP Tool compozy__tool_search"}`),
	}.WithTool(
		title,
		nil,
		false,
	)
	for _, call := range []acp.AgentEvent{event, event.WithToolIdentity(id, nil), event.WithTool(id.CanonicalToolID, nil, false)} {
		dispatchToolHookEvent(t.Context(), slog.Default(), runtime, hookspkg.SessionContext{}, call, time.Now())
	}
	event.Type = acp.EventTypePermission
	event.Raw = []byte(`{"request_id":"p"}`)
	dispatchPermissionHookEvent(t.Context(), slog.Default(), runtime, hookspkg.SessionContext{}, event, time.Now())
	if calls != 2 || permissions != 1 || event.Resource != title {
		t.Fatalf("calls=%d permissions=%d resource=%q", calls, permissions, event.Resource)
	}
}
