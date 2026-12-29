//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const hostedCatalogMarker = "tok-123-hosted-profile-69a"

type hostedProfilePolicy struct{}

func (hostedProfilePolicy) Resolve(_ context.Context, scope tools.Scope) (tools.PolicyInputs, error) {
	policy := tools.DefaultPolicyInputs()
	policy.ExternalDefault = tools.ExternalDefaultEnabled
	policy.SystemPermissionMode = tools.PermissionModeApproveAll
	if scope.ProfileID == "narrow" {
		// Session policy checks the server before it applies the tool allowlist.
		policy.Session = tools.SessionToolPolicy{
			Enforced:   true,
			MCPServers: []string{"docs"},
			Tools:      []tools.ToolID{"mcp__docs__read"},
		}
	}
	return policy, nil
}

func TestHostedMCPSharedCatalog(t *testing.T) {
	t.Parallel()

	t.Run("Should share schemas and isolate policy and accounts for both profiles", func(t *testing.T) {
		t.Parallel()
		executor, calls := hostedProfileExecutor(t)
		sources := []tools.SourceRef{
			{Kind: tools.SourceMCP, Owner: "docs", RawServerName: "docs", ProfileID: "wide", Scope: "profile"},
			{Kind: tools.SourceMCP, Owner: "docs", RawServerName: "docs", ProfileID: "narrow", Scope: "profile"},
		}
		first, a, err := executor.ListCatalogTools(t.Context(), sources[0])
		if err != nil || a == nil {
			t.Fatalf("first catalog: %v", err)
		}
		second, b, err := executor.ListCatalogTools(t.Context(), sources[1])
		if err != nil || a != b {
			t.Fatalf("cannot share equal catalogs: %v", err)
		}
		if len(first) != 2 || len(second) != 2 || first[0].Source.ProfileID != "wide" ||
			second[0].Source.ProfileID != "narrow" {
			t.Fatal("catalog sharing changed the profile of a descriptor")
		}
		provider, err := tools.NewMCPProvider(
			tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
				return sources, nil
			}),
			executor,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		registry, err := tools.NewRegistry(
			tools.WithProviders(provider),
			tools.WithPolicyInputResolver(hostedProfilePolicy{}, tools.ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		proxy := hostedCatalogProxy(t, registry)
		wide := connectHostedProfile(t, proxy, "wide")
		narrow := connectHostedProfile(t, proxy, "narrow")
		checkList := func(session *sdkmcp.ClientSession, masked bool, names ...string) {
			t.Helper()
			list, err := session.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, tool := range list.Tools {
				got = append(got, tool.Name)
				if strings.Contains(tool.Description, hostedCatalogMarker) == masked ||
					masked && !strings.Contains(tool.Description, redact.Marker) {
					t.Fatal("list did not follow the current redaction revision")
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, names) {
				t.Fatalf("list = %v, want %v", got, names)
			}
		}
		checkList(wide, false, "mcp__docs__read", "mcp__docs__write")
		checkList(narrow, false, "mcp__docs__read")
		t.Cleanup(redact.RegisterRequiredSecret(hostedCatalogMarker))
		checkList(narrow, true, "mcp__docs__read")
		checkList(wide, true, "mcp__docs__read", "mcp__docs__write")
		for _, tc := range []struct {
			session *sdkmcp.ClientSession
			profile string
		}{{narrow, "narrow"}, {wide, "wide"}} {
			result, err := tc.session.CallTool(
				t.Context(),
				&sdkmcp.CallToolParams{Name: "mcp__docs__read", Arguments: map[string]any{}},
			)
			if err != nil || result.IsError {
				t.Fatalf("read: %+v, %v", result, err)
			}
			select {
			case account := <-calls:
				if account != "account-"+tc.profile {
					t.Fatalf("wrong account for %s", tc.profile)
				}
			default:
				t.Fatal("call did not reach the server")
			}
		}
		if err := a.Verify(); err != nil {
			t.Fatal(err)
		}
	})
}

func hostedProfileExecutor(t *testing.T) (*mcp.CallExecutor, <-chan string) {
	t.Helper()
	calls := make(chan string, 4)
	upstream := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "docs", Version: "test"}, nil)
	for _, name := range []string{"read", "write"} {
		upstream.AddTool(
			&sdkmcp.Tool{
				Name:        name,
				Description: "Use " + hostedCatalogMarker,
				InputSchema: json.RawMessage(`{"type":"object"}`),
				Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: name == "read"},
			},
			func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
				calls <- req.GetExtra().Header.Get("X-Account")
				return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "ok"}}}, nil
			},
		)
	}
	server := httptest.NewServer(sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return upstream },
		&sdkmcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(server.Close)
	executor, err := mcp.NewMCPCallExecutor(
		mcp.ServerResolverFunc(func(_ context.Context, source tools.SourceRef, _ string) (mcp.ResolvedServer, error) {
			return mcp.ResolvedServer{
				Target: mcpauth.Target{Scope: mcpauth.ScopeProfile, WorkspaceID: source.ProfileID, ServerName: "docs"},
				Server: config.MCPServer{
					Name:      "docs",
					URL:       server.URL,
					Transport: config.MCPServerTransportHTTP,
					Headers:   map[string]string{"X-Account": "account-" + source.ProfileID},
				},
			}, nil
		}),
		mcp.WithDefinitionDigestKey([]byte("profile catalog test")),
	)
	if err != nil {
		t.Fatal(err)
	}
	return executor, calls
}

func hostedCatalogProxy(t *testing.T, registry tools.Registry) *hostedSkillTestClient {
	t.Helper()
	return hostedCatalogProxyWithHolds(t, registry, nil)
}

func hostedCatalogProxyWithHolds(
	t *testing.T,
	registry tools.Registry,
	eligible func(context.Context, string) bool,
) *hostedSkillTestClient {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	service, err := mcp.NewHostedService(&mcp.HostedConfig{
		HeldActions:    eligible,
		Enabled:        true,
		ExpectedBinary: executable,
		Registry:       func() tools.Registry { return registry },
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	udsapi.RegisterRoutes(
		router,
		&udsapi.Handlers{BaseHandlers: core.NewBaseHandlers(&core.BaseHandlerConfig{}), HostedMCP: service},
	)
	return &hostedSkillTestClient{service: service, router: router, peer: mcp.PeerInfo{
		PID:            os.Getpid(),
		UID:            os.Getuid(),
		GID:            os.Getgid(),
		UserSID:        current.Uid,
		ExecutablePath: executable,
		Supported:      true,
	}}
}

func connectHostedProfile(t *testing.T, proxy *hostedSkillTestClient, profile string) *sdkmcp.ClientSession {
	t.Helper()
	id := "catalog-" + profile
	launch, err := proxy.service.Launch(
		t.Context(),
		mcp.HostedLaunchRequest{
			SessionID:   id,
			ProfileID:   profile,
			WorkspaceID: "project",
			AgentName:   "test",
			EagerTools:  true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := proxy.service.ArmLaunch(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	index := slices.Index(launch.Args, "--bind-nonce")
	if index < 0 || index+1 >= len(launch.Args) {
		t.Fatal("no bind nonce")
	}
	client := connectHostedSkillTestProxy(
		t,
		proxy,
		id,
		launch.Args[index+1],
		func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
			// Exercise every list on the wire while the projection stream stays paused.
			return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
				result, err := next(ctx, method, req)
				if list, ok := result.(*sdkmcp.ListToolsResult); ok && list != nil {
					list.TTLMs = 0
				}
				return result, err
			}
		},
	)
	if err := proxy.service.BindRun(t.Context(), id, "run-"+id, 1); err != nil {
		t.Fatal(err)
	}
	return client
}
