//go:build integration && !windows

package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/components"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestStartupComponentCatalog(t *testing.T) {
	t.Run(
		"Should teach interactive and managed sessions without injecting into background roles [IT-008]",
		func(t *testing.T) {
			home := integrationHomePaths(t)
			cfg := testConfig(t, home)
			extension := startPromptComponentFixture(t, home)
			service := components.NewService(
				t.Context(), "dl_prompt_fixture", nil, func() components.Renderer { return extension }, discardLogger(),
			)
			t.Cleanup(func() {
				if err := service.Shutdown(context.WithoutCancel(t.Context())); err != nil {
					t.Error(err)
				}
			})
			state := &bootState{agentProbeConfig: newAgentProbeConfigState(&cfg), transcriptComponents: service}
			deps := SessionManagerDeps{
				PromptAssembler: NewComposedAssembler(
					WithPromptSectionDescriptors(startupComponentCatalogDescriptor(state)),
				),
			}
			for _, enabled := range []bool{true, false} {
				cfg.Session.ComponentCatalog = enabled
				workspace := newHarnessIntegrationWorkspace(t, home, cfg, t.TempDir())
				driver := newHarnessIntegrationDriver()
				manager := newHarnessIntegrationManager(t, home, deps, workspace, driver)
				agent := workspace.Agents[0].Name
				parent, err := manager.Create(
					t.Context(),
					&session.CreateOpts{AgentName: agent, Workspace: workspace.ID},
				)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := manager.Stop(context.WithoutCancel(t.Context()), parent.ID); err != nil {
						t.Error(err)
					}
				})
				assertComponentStartup(t, driver, enabled)
				if !enabled {
					continue
				}
				for _, role := range []string{session.DefaultSpawnRole, session.SpawnRoleAutoTitle} {
					child, err := manager.Spawn(t.Context(), &session.SpawnOpts{
						ParentSessionID: parent.ID, AgentName: agent, SpawnRole: role, TTL: time.Minute,
					})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						if err := manager.Stop(context.WithoutCancel(t.Context()), child.ID); err != nil {
							t.Error(err)
						}
					})
					assertComponentStartup(t, driver, role != session.SpawnRoleAutoTitle)
				}
			}
		},
	)
}

func assertComponentStartup(t *testing.T, driver *harnessIntegrationDriver, want bool) {
	t.Helper()
	driver.mu.Lock()
	defer driver.mu.Unlock()
	if len(driver.startCalls) == 0 {
		t.Fatal("no ACP session was started")
	}
	prompt := driver.startCalls[len(driver.startCalls)-1].SystemPrompt
	for _, fragment := range []string{
		"<compozy-component-catalog>",
		"Ext_Fixture_IssueCard(id, title, status, assignee)",
		"Use an openui fenced block",
		"Use a mermaid fenced block for a diagram",
		`Table(["Stage", "Done"], [["Review", true]])`,
	} {
		if strings.Contains(prompt, fragment) != want {
			t.Fatalf("startup presence of %q differs from %t", fragment, want)
		}
	}
}

func startPromptComponentFixture(t *testing.T, home compozyconfig.HomePaths) *extensionpkg.Manager {
	t.Helper()
	source, err := os.ReadFile("../components/testdata/render-fixture.ts")
	if err != nil {
		t.Fatal(err)
	}
	sdk, err := filepath.Abs("../../sdk/typescript/src")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sourceText := strings.NewReplacer(
		"__SDK_ROOT__", filepath.ToSlash(sdk), "__FIXTURE_VERSION__", "0.1.0",
		"__COUNTER_PATH__", filepath.ToSlash(filepath.Join(dir, "render.log")), "__LIVE_ENABLED__", "false",
	).Replace(string(source))
	writeDaemonFile(t, filepath.Join(dir, "index.ts"), sourceText)
	writeDaemonFile(t, filepath.Join(dir, "package.json"), `{"scripts":{
		"build":"bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
		"start":"node dist/index.cjs"
	}}`)
	bundle, err := extensionpkg.BuildBundle(t.Context(), extensionpkg.BuildRequest{SourceDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "extensions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	registry := extensionpkg.NewRegistry(db.DB(), extensionpkg.WithRegistryReadDB(db.ReadDB()))
	if err := registry.Install(bundle.Manifest, bundle.GenerationDir, bundle.GenerationHash); err != nil {
		t.Fatal(err)
	}
	manager := extensionpkg.NewManager(
		registry,
		extensionpkg.WithHomePaths(home),
		extensionpkg.WithLogger(discardLogger()),
	)
	if err := manager.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return manager
}
