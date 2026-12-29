//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	deadEntityMCPStartPathEnv    = "COMPOZY_TEST_DEAD_ENTITY_MCP_START_PATH"
	deadEntityMCPStatePathEnv    = "COMPOZY_TEST_DEAD_ENTITY_MCP_STATE_PATH"
	deadEntityMCPStateReady      = "ready"
	deadEntityMCPStateTerminated = "terminated"
)

func TestDaemonIntegrationMCPDeadEntityRecoversWithoutRestart(t *testing.T) {
	t.Run(
		"Should retain unavailable tool diagnostics and recover the real sidecar after the due probe",
		func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			now := time.Date(2026, 7, 15, 20, 0, 0, 0, time.UTC)
			workspaceID := "ws-dead-mcp-integration"
			globalDB, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
			if err != nil {
				t.Fatalf("OpenGlobalDB() error = %v", err)
			}
			t.Cleanup(func() {
				if err := globalDB.Close(context.Background()); err != nil {
					t.Errorf("GlobalDB.Close() error = %v", err)
				}
			})
			workspaceRoot := t.TempDir()
			if err := globalDB.InsertWorkspace(ctx, workspacepkg.Workspace{
				ID:        workspaceID,
				Name:      "Dead MCP integration",
				RootDir:   workspaceRoot,
				CreatedAt: now,
				UpdatedAt: now,
			}); err != nil {
				t.Fatalf("InsertWorkspace() error = %v", err)
			}

			statePath := filepath.Join(t.TempDir(), "sidecar-state")
			writeDeadEntityMCPState(t, statePath, deadEntityMCPStateReady)
			server := compozyconfig.MCPServer{
				Name:      "recovery-fixture",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   os.Args[0],
				Args:      []string{"-test.run=^TestDeadEntityMCPStdioHelperProcess$"},
				Env: map[string]string{
					deadEntityMCPHelperEnv:    "1",
					deadEntityMCPStatePathEnv: statePath,
				},
			}
			server.DefinitionSource = filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.MCPJSONName)
			declaration, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
				server.Name: map[string]any{"command": server.Command, "args": server.Args, "env": server.Env},
			}})
			if err != nil {
				t.Fatal(err)
			}
			writeDaemonFile(t, server.DefinitionSource, string(declaration))
			home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			resolver, err := workspacepkg.NewResolver(globalDB, workspacepkg.WithHomePaths(home))
			if err != nil {
				t.Fatal(err)
			}
			catalog := newResourceCatalog(cloneDaemonMCPServer)
			catalog.Replace(1, []resources.Record[compozyconfig.MCPServer]{{
				Kind:    compozyconfig.MCPServerResourceKind,
				ID:      "mcp-server.recovery-fixture",
				Version: 1,
				Scope: resources.ResourceScope{
					Kind: resources.ResourceScopeKindWorkspace,
					ID:   workspaceID,
				},
				Spec: server,
			}})
			state := &bootState{
				mcpDigestKeys:     vault.NewMCPDigestKeyProvider(t.TempDir()),
				cfg:               compozyconfig.Config{},
				registry:          globalDB,
				workspaceResolver: resolver,
				mcpServerCatalog:  catalog,
				deadEntities: deadentity.New(
					globalDB,
					deadentity.WithClock(func() time.Time { return now }),
				),
			}
			digest, err := state.mcpDefinitionDigest(server)
			if err != nil {
				t.Fatal(err)
			}
			if err := globalDB.PutMCPServerApproval(ctx, store.MCPApproval{
				ID:               "recovery-fixture-approval",
				ProfileID:        store.DefaultProfileID,
				WorkspaceID:      workspaceID,
				ServerName:       server.Name,
				SourceID:         filepath.ToSlash(filepath.Join(compozyconfig.DirName, compozyconfig.MCPJSONName)),
				DefinitionDigest: digest,
				ApprovedAt:       now,
			}); err != nil {
				t.Fatal(err)
			}
			daemon := &Daemon{getenv: os.Getenv}
			provider, _, err := daemon.newDaemonMCPToolProvider(state)
			if err != nil {
				t.Fatalf("newDaemonMCPToolProvider() error = %v", err)
			}
			registry, err := toolspkg.NewRegistry(toolspkg.WithProviders(provider))
			if err != nil {
				t.Fatalf("tools.NewRegistry() error = %v", err)
			}
			scope := toolspkg.Scope{
				ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID, Operator: true,
			}
			const toolID toolspkg.ToolID = "mcp__recovery_fixture__lookup"

			ready := requireDeadEntityMCPToolView(t, ctx, registry, scope, toolID)
			if !ready.Availability.Executable {
				t.Fatalf("initial availability = %#v, want executable", ready.Availability)
			}
			if ready.Descriptor.Source.WorkspaceID != workspaceID {
				t.Fatalf(
					"initial descriptor workspace_id = %q, want %q",
					ready.Descriptor.Source.WorkspaceID,
					workspaceID,
				)
			}

			writeDeadEntityMCPState(t, statePath, deadEntityMCPStateTerminated)
			var dead toolspkg.ToolView
			for attempt := 1; attempt <= deadentity.DefaultPermanentFailureThreshold; attempt++ {
				dead = requireDeadEntityMCPToolView(t, ctx, registry, scope, toolID)
				if slices.Contains(dead.Availability.ReasonCodes, toolspkg.ReasonBackendDead) {
					break
				}
			}
			if dead.Availability.Executable ||
				!slices.Contains(dead.Availability.ReasonCodes, toolspkg.ReasonBackendDead) {
				t.Fatalf("dead availability = %#v, want unavailable with backend_dead", dead.Availability)
			}
			listed, err := globalDB.ListDeadEntities(
				ctx,
				store.ReadScope{ProfileID: store.DefaultProfileID},
				workspaceID,
			)
			if err != nil {
				t.Fatalf("ListDeadEntities(marked) error = %v", err)
			}
			if len(listed) != 1 || listed[0].Kind != store.DeadEntityKindMCPSidecar ||
				listed[0].EntityID != server.Name {
				t.Fatalf("dead entities = %#v, want recovery-fixture MCP sidecar", listed)
			}

			writeDeadEntityMCPState(t, statePath, deadEntityMCPStateReady)
			now = now.Add(deadentity.DefaultRecoveryInterval)
			recovered := requireDeadEntityMCPToolView(t, ctx, registry, scope, toolID)
			if !recovered.Availability.Executable || len(recovered.Availability.ReasonCodes) != 0 {
				t.Fatalf("recovered availability = %#v, want executable without reasons", recovered.Availability)
			}
			listed, err = globalDB.ListDeadEntities(
				ctx,
				store.ReadScope{ProfileID: store.DefaultProfileID},
				workspaceID,
			)
			if err != nil {
				t.Fatalf("ListDeadEntities(recovered) error = %v", err)
			}
			if len(listed) != 0 {
				t.Fatalf("dead entities after recovery = %#v, want none", listed)
			}
		},
	)
}

// A clean daemon restart must preserve the catalog without a second sidecar until the first call.
func TestDaemonIntegrationMCPCatalogRestart(t *testing.T) {
	t.Parallel()
	t.Run("Should restore a stdio listing after shutdown and start the server on the first call", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		dir := t.TempDir()
		started := filepath.Join(dir, "started")
		state := filepath.Join(dir, "sidecar-state")
		writeDeadEntityMCPState(t, state, deadEntityMCPStateReady)
		declaration, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
			"restart": map[string]any{
				"command": os.Args[0],
				"args":    []string{"-test.run=^TestDeadEntityMCPStdioHelperProcess$"},
				"env": map[string]string{
					deadEntityMCPHelperEnv:    "1",
					deadEntityMCPStatePathEnv: state,
					deadEntityMCPStartPathEnv: started,
				},
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
		writeMCPDeclarationFile(t, filepath.Join(home.HomeDir, compozyconfig.MCPJSONName), string(declaration))
		boot := func() (*toolspkg.RuntimeRegistry, func()) {
			t.Helper()
			cfg := testConfig(t, home)
			cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultEnabled
			cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
			d, stop := bootSavedCatalogDaemon(t, home, &cfg)
			registry, ok := d.toolRegistry.(*toolspkg.RuntimeRegistry)
			if !ok {
				t.Fatal("missing runtime registry")
			}
			return registry, stop
		}
		scope := toolspkg.Scope{ProfileID: store.DefaultProfileID, Operator: true}
		const id toolspkg.ToolID = "mcp__restart__lookup"
		first, stop := boot()
		requireDeadEntityMCPToolView(t, t.Context(), first, scope, id)
		stop()
		if err := os.Remove(started); err != nil {
			t.Fatalf("the first listing did not start the sidecar: %v", err)
		}
		second, _ := boot()
		requireDeadEntityMCPToolView(t, t.Context(), second, scope, id)
		if _, err := os.Stat(started); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the restored listing started the sidecar: %v", err)
		}
		result, err := second.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: id, Input: json.RawMessage(`{"query":"key"}`),
		})
		if err != nil || len(result.Content) == 0 || result.Content[0].Text != "ready" {
			t.Fatalf("first call after restart = %+v, %v", result, err)
		}
		if _, err := os.Stat(started); err != nil {
			t.Fatalf("the first call did not start the sidecar: %v", err)
		}
	})
}

func TestDeadEntityMCPStdioHelperProcess(t *testing.T) {
	if os.Getenv(deadEntityMCPHelperEnv) != "1" {
		return
	}
	if path := os.Getenv(deadEntityMCPStartPathEnv); path != "" {
		if err := os.WriteFile(path, []byte("started"), 0o600); err != nil {
			os.Exit(4)
		}
	}
	stateBytes, err := os.ReadFile(os.Getenv(deadEntityMCPStatePathEnv))
	if err != nil {
		if _, writeErr := fmt.Fprintln(os.Stderr, err); writeErr != nil {
			os.Exit(3)
		}
		os.Exit(2)
	}
	if strings.TrimSpace(string(stateBytes)) == deadEntityMCPStateTerminated {
		os.Exit(17)
	}
	if err := newDeadEntityMCPFixtureServer().Run(context.Background(), &mcp.IOTransport{Reader: os.Stdin, Writer: os.Stdout}); err != nil {
		if _, writeErr := fmt.Fprintln(os.Stderr, err); writeErr != nil {
			os.Exit(3)
		}
		os.Exit(2)
	}
	os.Exit(0)
}

func newDeadEntityMCPFixtureServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "dead-entity-fixture", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	server.AddTool(&mcp.Tool{
		Name:        "lookup",
		Description: "Look up a recovery fixture value",
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`,
		),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}}}`),
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ready"}}}, nil
	})
	return server
}

func requireDeadEntityMCPToolView(
	t *testing.T,
	ctx context.Context,
	registry *toolspkg.RuntimeRegistry,
	scope toolspkg.Scope,
	toolID toolspkg.ToolID,
) toolspkg.ToolView {
	t.Helper()
	views, err := registry.List(ctx, scope)
	if err != nil {
		t.Fatalf("registry.List() error = %v", err)
	}
	for i := range views {
		if views[i].Descriptor.ID == toolID {
			return views[i]
		}
	}
	t.Fatalf("registry.List() = %#v, want retained tool %q", views, toolID)
	return toolspkg.ToolView{}
}

func writeDeadEntityMCPState(t *testing.T, path string, state string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(state), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", path, err)
	}
}
