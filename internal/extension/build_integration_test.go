//go:build integration

package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcriptblock"
)

func TestBuildBundleDescribeRoundTrip(t *testing.T) {
	withDaemonVersion(t, "0.6.0")
	fixture := unicodeSeparatorSchemaFixture(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("filepath.Abs(repo root) error = %v", err)
	}

	t.Run("Should build and register a Go SDK bundle and serve its programmable panel [IT-019]", func(t *testing.T) {
		sourceDir := t.TempDir()
		writeGoRoundTripSource(t, sourceDir, repoRoot, fixture.Schema)
		manager := testBuildBundleDescribeRoundTrip(t, sourceDir, "bin", fixture.IdentitySHA256, fixture.IdentitySHA256)
		assertRoundTripPanel(t, manager)
	})
	t.Run("Should run the TypeScript tool scaffold from its published generation", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(testutil.Context(t), time.Minute)
		defer cancel()
		scaffold, err := ScaffoldExtension(ScaffoldRequest{
			Name: "search-tools", Template: ScaffoldTemplateToolProviderTS,
			Directory: filepath.Join(t.TempDir(), "search-tools"),
		})
		if err != nil {
			t.Fatal(err)
		}
		// Resolve the checkout SDK without installing dependencies or changing the scaffold source.
		dependency := filepath.Join(scaffold.Directory, "node_modules", "@compozy", "extension-sdk")
		if err := os.MkdirAll(dependency, 0o755); err != nil {
			t.Fatal(err)
		}
		sdk := filepath.ToSlash(filepath.Join(repoRoot, "sdk", "typescript", "src", "index.ts"))
		writeFile(t, filepath.Join(dependency, "index.ts"), "export * from "+strconv.Quote(sdk)+";\n")
		result, err := BuildBundle(ctx, BuildRequest{
			SourceDir: scaffold.Directory,
			BuildCmd:  []string{"bun", "build", "src/index.ts", "--target=node", "--outfile=dist/index.js"},
		})
		if err != nil {
			t.Fatal(err)
		}
		entry := result.Manifest.Subprocess
		argv := append([]string{entry.Command}, entry.Args...)
		out, err := (osBuildCommandRunner{}).Run(ctx, result.GenerationDir, append(argv, buildDescribeArgument))
		if err != nil {
			t.Fatal(err)
		}
		payload, err := decodeDescribePayload(out.Stdout)
		if err != nil || payload.Name != "search-tools" {
			t.Fatalf("generation describe = %q, %v", payload.Name, err)
		}
	})
	t.Run("Should build and register a TypeScript SDK bundle with separator schemas", func(t *testing.T) {
		sourceDir := t.TempDir()
		writeTypeScriptRoundTripSource(t, sourceDir, repoRoot, fixture.Schema)
		testBuildBundleDescribeRoundTrip(t, sourceDir, "index.cjs", fixture.SHA256, fixture.IdentitySHA256)
	})
}

func writeGoRoundTripSource(t *testing.T, sourceDir, repoRoot string, schema json.RawMessage) {
	t.Helper()

	writeFile(t, filepath.Join(sourceDir, "go.mod"), `module example.com/roundtrip

go 1.26.4

require github.com/compozy/compozy/sdk/go v0.0.0

replace github.com/compozy/compozy/sdk/go => `+filepath.ToSlash(filepath.Join(repoRoot, "sdk", "go"))+"\n")
	writeFile(t, filepath.Join(sourceDir, "main.go"), `package main

import (
  "context"
  "encoding/json"
  "fmt"
  "os"

  compozysdk "github.com/compozy/compozy/sdk/go"
  "github.com/compozy/compozy/sdk/go/contracts"
  "github.com/compozy/compozy/sdk/go/panel"
)

type searchInput struct {
  Query string `+"`json:\"query\"`"+`
}

func main() {
  extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
    Name: "roundtrip",
    Version: "0.1.0",
    Description: "Real build round trip",
    Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
    Resources: compozysdk.DescribeResources{SessionPanels: []contracts.SessionPanelManifest{{
      ID: "activity", Title: "Activity", Icon: "activity", Program: true,
      Activation: &contracts.PanelActivation{Annotation: contracts.PanelAnnotationMatch{
        Namespace: "roundtrip", Kinds: []string{"lead"},
      }},
      Source: contracts.PanelSource{Tool: "ext__roundtrip__panel_read"},
    }}},
  })
  err := compozysdk.Tool[searchInput](extension, "search", compozysdk.ToolOptions{
    Description: "Search fixture data",
    ReadOnly: true,
    InputSchema: json.RawMessage(`+strconv.Quote(string(schema))+`),
  }, func(_ context.Context, req compozysdk.ToolRequest[searchInput]) (compozysdk.ToolResult, error) {
    return compozysdk.TextResult("found " + req.Input.Query), nil
  })
  if err != nil {
    fmt.Fprintln(os.Stderr, err)
    os.Exit(1)
  }
  if err := compozysdk.Tool[compozysdk.PanelReadRequest](extension, "panel_read", compozysdk.ToolOptions{
    Description: "Read the activity panel", ReadOnly: true,
    InputSchema: json.RawMessage("{\"type\":\"object\"}"),
  }, func(_ context.Context, req compozysdk.ToolRequest[compozysdk.PanelReadRequest]) (compozysdk.ToolResult, error) {
    tree := activity(req.Input.SessionID)
    return compozysdk.StructuredResult(contracts.PanelSourceResult{Tree: &tree})
  }); err != nil {
    fmt.Fprintln(os.Stderr, err)
    os.Exit(1)
  }
  if err := extension.SessionPanel("activity", compozysdk.PanelHandlers{
    Open: func(_ context.Context, req compozysdk.PanelOpenRequest) (compozysdk.Panel, error) {
      return activity(req.Session.ID), nil
    },
  }); err != nil {
    fmt.Fprintln(os.Stderr, err)
    os.Exit(1)
  }
  if err := extension.Run(context.Background()); err != nil {
    fmt.Fprintln(os.Stderr, err)
    os.Exit(1)
  }
}
func activity(sessionID string) compozysdk.Panel {
  return panel.New(panel.Header(contracts.PanelBlock{Title: sessionID}))
}

`)
}

func writeTypeScriptRoundTripSource(t *testing.T, sourceDir, repoRoot string, schema json.RawMessage) {
	t.Helper()

	sdk := filepath.ToSlash(filepath.Join(repoRoot, "sdk", "typescript", "src", "index.ts"))
	writeFile(t, filepath.Join(sourceDir, "package.json"), `{
  "scripts": {
    "build": "bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
    "start": "node dist/index.cjs"
  }
}`)
	writeFile(t, filepath.Join(sourceDir, "index.ts"), `
import { Extension } from `+strconv.Quote(sdk)+`;

const extension = new Extension({
  name: "roundtrip",
  version: "0.1.0",
  description: "Real build round trip",
  subprocess: { command: "node", args: ["index.cjs"] },
});
extension.tool<{ query: string }>("search", {
  description: "Search fixture data",
  readOnly: true,
  inputSchema: `+string(schema)+`,
}, async ({ input }) => ({
  content: [{ type: "text", text: "found " + input.query }],
  truncated: false,
  bytes: 0,
  duration_ms: 0,
}));
void extension.start();
`)
}

func testBuildBundleDescribeRoundTrip(
	t *testing.T, sourceDir, binary, runtimeDigest, identityDigest string,
) *Manager {
	t.Helper()

	ctx, cancel := context.WithTimeout(testutil.Context(t), 60*time.Second)
	defer cancel()
	result, err := BuildBundle(ctx, BuildRequest{SourceDir: sourceDir})
	if err != nil {
		t.Fatalf("BuildBundle() error = %v", err)
	}
	if info, err := os.Stat(filepath.Join(result.GenerationDir, binary)); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("built binary stat = (%#v, %v), want regular file", info, err)
	}
	if checksum, err := ComputeDirectoryChecksum(result.GenerationDir); err != nil {
		t.Fatalf("ComputeDirectoryChecksum() error = %v", err)
	} else if checksum != result.GenerationHash {
		t.Fatalf("generation checksum = %q, want %q", checksum, result.GenerationHash)
	}

	env := newRegistryTestEnv(t)
	if err := env.registry.Install(result.Manifest, result.GenerationDir, result.GenerationHash); err != nil {
		t.Fatalf("Registry.Install() error = %v", err)
	}
	installed, err := env.registry.Get("roundtrip")
	if err != nil {
		t.Fatalf("Registry.Get() error = %v", err)
	}
	installedManifest, err := LoadManifest(filepath.Dir(installed.ManifestPath))
	if err != nil {
		t.Fatalf("LoadManifest(installed) error = %v", err)
	}
	tools, err := ResolveManifestToolDescriptors(installedManifest)
	if err != nil {
		t.Fatalf("ResolveManifestToolDescriptors() error = %v", err)
	}
	const searchID = "ext__roundtrip__search"
	toolIndex := slices.IndexFunc(tools, func(tool ManifestToolDescriptor) bool {
		return tool.Tool.ID.String() == searchID
	})
	if toolIndex < 0 {
		t.Fatalf("installed tools = %#v, want %q", tools, searchID)
	}
	search := tools[toolIndex].Tool
	if got := search.InputSchemaDigest; got != identityDigest {
		t.Fatalf("installed tool digest = %q, want published identity %q", got, identityDigest)
	}

	manager := NewManager(
		env.registry,
		WithHealthCheckTimeout(20*time.Millisecond),
		WithSubprocessSignalGrace(15*time.Millisecond),
	)
	if err := manager.Start(testutil.Context(t)); err != nil {
		t.Fatalf("Manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Stop(testutil.Context(t)); err != nil {
			t.Fatalf("Manager.Stop() cleanup error = %v", err)
		}
	})
	waitForManagerCondition(t, time.Second, func() bool {
		extension, getErr := manager.Get("roundtrip")
		return getErr == nil && extension.Status.Active && extension.Status.Healthy
	})
	descriptors, err := manager.ProvideTools(testutil.Context(t), "roundtrip")
	if err != nil {
		t.Fatalf("Manager.ProvideTools() error = %v", err)
	}
	runtimeIndex := slices.IndexFunc(descriptors, func(descriptor toolspkg.ExtensionToolRuntimeDescriptor) bool {
		return string(descriptor.ID) == searchID
	})
	if runtimeIndex < 0 {
		t.Fatalf("runtime descriptors = %#v, want %q", descriptors, searchID)
	}
	if got := descriptors[runtimeIndex].InputSchemaDigest; got != runtimeDigest {
		t.Fatalf("runtime search digest = %q, want %q", got, runtimeDigest)
	}

	toolRegistry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())
	scope := toolspkg.Scope{Operator: true, SessionID: "session-1"}
	view, err := toolRegistry.Get(testutil.Context(t), scope, search.ID)
	if err != nil {
		t.Fatalf("tool registry Get() error = %v", err)
	}
	if !view.Availability.Executable {
		t.Fatalf("tool availability = %#v, want executable", view.Availability)
	}
	if got := view.Descriptor.InputSchemaDigest; got != identityDigest {
		t.Fatalf("tool registry digest = %q, want published identity %q", got, identityDigest)
	}
	callResult, err := toolRegistry.Call(
		testutil.Context(t),
		scope,
		toolspkg.CallRequest{
			ToolID: search.ID,
			Input:  json.RawMessage(`{"query":"alpha"}`),
		},
	)
	if err != nil {
		t.Fatalf("tool registry Call() error = %v", err)
	}
	if len(callResult.Content) != 1 || callResult.Content[0].Text != "found alpha" {
		t.Fatalf("tool result content = %#v, want found alpha", callResult.Content)
	}
	return manager
}

func assertRoundTripPanel(t *testing.T, manager *Manager) {
	t.Helper()
	lens := testExtensionProfileLens()
	panels, err := manager.SessionPanels("", ProfileLens{ID: string(lens.ID), Name: lens.Name})
	if err != nil {
		t.Fatalf("SessionPanels() error = %v", err)
	}
	if len(panels) != 1 || panels[0].Panel.ID != "activity" || !panels[0].Panel.Program {
		t.Fatalf("SessionPanels() = %#v, want programmable activity panel", panels)
	}
	const viewSession = "vs_roundtrip"
	req := cmdpalette.ViewOpenRequest{
		ViewSession: viewSession,
		View:        "ext.roundtrip.activity",
		ProfileLens: lens,
		Session: &extensionprotocol.PanelSessionContext{
			ID:        "sess_roundtrip",
			ProfileID: string(lens.ID),
			Annotation: extensionprotocol.PanelAnnotation{
				Namespace: "roundtrip",
				Kind:      "lead",
				Key:       "one",
				Name:      "lead",
			},
		},
		Host: &extensionprotocol.PanelHostCapabilities{ProtocolVersion: 1, Blocks: []string{"header"}},
	}
	ctx := testutil.Context(t)
	frame, _, err := manager.OpenProgram(ctx, "roundtrip", req)
	if err != nil {
		t.Fatalf("OpenProgram() error = %v", err)
	}
	if frame.ViewSession != viewSession || frame.Generation != 0 || frame.Payload == nil ||
		frame.Payload.Panel == nil || frame.Payload.Panel.Header == nil || frame.Payload.Panel.Header.Title != req.Session.ID {
		t.Fatalf("first frame = %#v, want header rendered from stamped session id", frame)
	}
	if err := manager.CloseProgram(ctx, lens, "", "roundtrip", cmdpalette.ViewCloseRequest{
		ViewSession: viewSession, ProfileLens: lens,
	}); err != nil {
		t.Fatalf("CloseProgram() error = %v", err)
	}
}

// The build and manager boundary owns the real scaffold-to-JSON-RPC round trip.
func TestBuildTranscriptComponentGo(t *testing.T) {
	withDaemonVersion(t, "dev")

	t.Run("Should render a validated v1 block from the Go scaffold [IT-019]", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		scaffold, err := ScaffoldExtension(ScaffoldRequest{
			Name:      "fixture",
			Template:  ScaffoldTemplateTranscriptComponentGo,
			Directory: filepath.Join(t.TempDir(), "fixture"),
		})
		if err != nil {
			t.Fatalf("ScaffoldExtension() error = %v", err)
		}
		result, err := BuildBundle(ctx, BuildRequest{SourceDir: scaffold.Directory})
		if err != nil {
			t.Fatalf("BuildBundle() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		if err := env.registry.Install(result.Manifest, result.GenerationDir, result.GenerationHash); err != nil {
			t.Fatalf("Registry.Install() error = %v", err)
		}
		manager := NewManager(env.registry, WithSubprocessSignalGrace(15*time.Millisecond))
		if err := manager.Start(ctx); err != nil {
			t.Fatalf("Manager.Start() error = %v", err)
		}
		t.Cleanup(func() {
			stopCtx, stop := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
			defer stop()
			if err := manager.Stop(stopCtx); err != nil {
				t.Errorf("Manager.Stop() error = %v", err)
			}
		})
		waitForManagerCondition(t, time.Second, func() bool {
			info, err := manager.Get("fixture")
			return err == nil && info.Status.Active && info.Status.Healthy
		})
		key := GlobalInstanceKey("fixture")
		req := ComponentRenderRequest{
			Component: "issue_card", Props: json.RawMessage(`{"id":"ENG-142"}`),
			Context: ComponentContext{Origin: transcriptblock.OriginPreview},
		}
		block, err := manager.RenderComponent(ctx, key, req)
		if err != nil {
			t.Fatalf("Manager.RenderComponent() error = %v", err)
		}
		if block.Block != transcriptblock.Version || block.Root.Type != transcriptblock.NodeCard ||
			len(block.Root.Children) != 1 || block.Root.Children[0].Type != transcriptblock.NodeBadge {
			t.Fatalf("rendered block = %#v, want a v1 card with a badge", block)
		}
		var props struct{ Title string }
		if err := json.Unmarshal(block.Root.Props, &props); err != nil || props.Title != "ENG-142" {
			t.Fatalf("card title = %q, error = %v; want ENG-142", props.Title, err)
		}
		req.Props = json.RawMessage(`{"id":142}`)
		if _, err := manager.RenderComponent(ctx, key, req); !errors.Is(err, ErrComponentPropsInvalid) {
			t.Fatalf("Manager.RenderComponent(invalid props) error = %v, want %v", err, ErrComponentPropsInvalid)
		}
	})
}
