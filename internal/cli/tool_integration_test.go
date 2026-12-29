//go:build integration

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	compozyconfig "github.com/compozy/compozy/internal/config"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/mcpbridge"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/toolmeta"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"

	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCLIToolCommandsMatchUDSContractsIntegration(t *testing.T) {
	t.Parallel()

	homePaths := testutil.NewTestHomePaths(t)
	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.Daemon.Socket = shortSocketPath(t)
	registry := newCLIToolIntegrationRegistry()
	artifactStore, err := toolspkg.OpenFilesystemToolArtifactStore(
		t.Context(),
		homePaths.ToolArtifactsDir,
		toolspkg.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour},
	)
	if err != nil {
		t.Fatalf("OpenFilesystemToolArtifactStore() error = %v", err)
	}
	artifactContent := []byte(`{"version":"compozy.tool-result/v1","tail":"D6-TAIL"}`)
	artifactRef, err := artifactStore.Put(t.Context(), workspaceaccess.ScopeTarget("ws-1", ""), artifactContent)
	if err != nil {
		t.Fatalf("artifactStore.Put() error = %v", err)
	}
	workspaceRoot := t.TempDir()
	server, err := udsapi.New(
		udsapi.WithHomePaths(homePaths),
		udsapi.WithProfileService(newToolIntegrationProfiles(t, homePaths)),
		udsapi.WithConfig(&cfg),
		udsapi.WithSocketPath(cfg.Daemon.Socket),
		udsapi.WithLogger(discardLogger()),
		udsapi.WithSessionManager(&testutil.StubSessionManager{}),
		udsapi.WithObserver(testutil.StubObserver{}),
		udsapi.WithWorkspaceResolver(testutil.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{
					ID:          ref,
					RootDir:     workspaceRoot,
					Name:        ref,
					WorkspaceID: ref,
				}, nil
			},
		}),
		udsapi.WithToolRegistry(registry),
		udsapi.WithToolArtifactStore(artifactStore),
		udsapi.WithToolsetRegistry(registry),
	)
	if err != nil {
		t.Fatalf("udsapi.New() error = %v", err)
	}
	if err := server.Start(t.Context()); err != nil {
		t.Fatalf("server.Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			t.Errorf("server.Shutdown() error = %v", err)
		}
	})

	deps := toolIntegrationDeps(t, homePaths, cfg)

	t.Run("Should match tool list payload", func(t *testing.T) {
		expectedPayload := expectedCLIToolListPayload(t, registry, toolspkg.Scope{WorkspaceID: "ws-1", Operator: true})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"tool",
			"list",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool list error = %v", err)
		}
		var cliPayload ToolsResponseRecord
		decodeJSONOutput(t, stdout, &cliPayload)
		assertContractJSONEqual(t, cliPayload, expectedPayload)
	})

	t.Run("Should match tool search payload", func(t *testing.T) {
		expectedPayload := expectedCLIToolSearchPayload(
			t,
			registry,
			toolspkg.Scope{WorkspaceID: "ws-1", Operator: true},
			toolspkg.SearchQuery{Query: "skill", Limit: 1},
		)
		expectedPayload.Count = 1
		expectedPayload.Total = 2
		expectedPayload.NextOffset = 1
		expectedPayload.HasMore = true

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"tool",
			"search",
			"skill",
			"--limit",
			"1",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool search error = %v", err)
		}
		var cliPayload ToolsResponseRecord
		decodeJSONOutput(t, stdout, &cliPayload)
		assertContractJSONEqual(t, cliPayload, expectedPayload)
		next, _, err := executeRootCommand(
			t,
			deps,
			"tool",
			"search",
			"skill",
			"--limit",
			"1",
			"--offset",
			"1",
			"--workspace",
			"ws-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var nextPage ToolsResponseRecord
		decodeJSONOutput(t, next, &nextPage)
		if nextPage.Offset != 1 || nextPage.Count != 1 || nextPage.Total != 2 || nextPage.HasMore ||
			nextPage.NextOffset != 0 || len(nextPage.Tools) != 1 || nextPage.Tools[0].Descriptor.ToolID == cliPayload.Tools[0].Descriptor.ToolID {
			t.Fatalf("incorrect search continuation: %#v", nextPage)
		}

	})

	t.Run("Should match tool invoke payload", func(t *testing.T) {
		input := json.RawMessage(`{"message":"hello"}`)
		expectedPayload := expectedCLIToolInvokePayload(
			t,
			registry,
			toolspkg.Scope{SessionID: "sess-1", Operator: true},
			toolspkg.CallRequest{
				ToolID:        toolspkg.ToolIDSkillView,
				SessionID:     "sess-1",
				Input:         input,
				ApprovalToken: "approval-ref",
			},
		)
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"tool",
			"invoke",
			toolspkg.ToolIDSkillView.String(),
			"--session",
			"sess-1",
			"--input",
			`{"message":"hello"}`,
			"--approval-token",
			" approval-ref ",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool invoke error = %v", err)
		}
		var cliPayload ToolInvokeResponseRecord
		decodeJSONOutput(t, stdout, &cliPayload)
		assertContractJSONEqual(t, cliPayload, expectedPayload)
	})

	t.Run("Should match artifact paging and decoded human output", func(t *testing.T) {
		expected, err := artifactStore.ReadPage(
			t.Context(),
			workspaceaccess.ScopeTarget("ws-1", ""),
			artifactRef.URI,
			2,
			7,
		)
		if err != nil {
			t.Fatalf("artifactStore.ReadPage() error = %v", err)
		}
		expectedPayload := ToolArtifactPageRecord{
			Artifact:   expected.Artifact,
			Offset:     expected.Offset,
			Bytes:      expected.Bytes,
			TotalBytes: expected.TotalBytes,
			DataBase64: expected.DataBase64,
			NextOffset: expected.NextOffset,
			EOF:        expected.EOF,
		}
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"tool",
			"artifact",
			"read",
			artifactRef.URI,
			"--workspace",
			"ws-1",
			"--offset",
			"2",
			"--limit",
			"7",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("tool artifact JSON read error = %v", err)
		}
		var page ToolArtifactPageRecord
		decodeJSONOutput(t, stdout, &page)
		assertContractJSONEqual(t, page, expectedPayload)

		stdout, _, err = executeRootCommand(
			t,
			deps,
			"tool",
			"artifact",
			"read",
			artifactRef.URI,
			"--workspace",
			"ws-1",
			"--offset",
			"2",
			"--limit",
			"7",
		)
		if err != nil {
			t.Fatalf("tool artifact human read error = %v", err)
		}
		if got, want := stdout, string(artifactContent[2:9]); got != want {
			t.Fatalf("tool artifact human output = %q, want %q", got, want)
		}
	})

	t.Run("Should match toolset info payload", func(t *testing.T) {
		expectedPayload := expectedCLIToolsetPayload(
			t,
			registry,
			toolspkg.Scope{Operator: true},
			toolspkg.ToolsetIDCatalog,
		)
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"toolsets",
			"info",
			toolspkg.ToolsetIDCatalog.String(),
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("toolsets info error = %v", err)
		}
		var cliPayload ToolsetResponseRecord
		decodeJSONOutput(t, stdout, &cliPayload)
		assertContractJSONEqual(t, cliPayload, expectedPayload)
	})
}

// The production proxy and daemon UDS route own hosted wait progress framing and socket cancellation.
func TestCLIHostedMCPCallLifetimeIntegration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should list tools while HTTP progress keeps a call open beyond the listener idle timeout",
		func(t *testing.T) {
			t.Parallel()
			// Real loopback and UDS sockets prevent synctest from advancing the clock.
			const budget = 4 * mcppkg.HostedToolProgressInterval
			ctx, cancel := context.WithTimeout(t.Context(), budget)
			defer cancel()
			release := make(chan struct{})
			registry := &cliHostedWaitRegistry{
				cliToolIntegrationRegistry: newCLIToolIntegrationRegistry(),
				release:                    release, canceled: make(chan struct{}),
			}
			_, service, launch := startCLIHostedDaemon(ctx, t, registry)
			endpoint := startHostedTestHTTP(ctx, t, service, cliHostedWaitSessionID, launch)
			progress := make(chan *sdkmcp.ProgressNotificationParams, 4)
			session := connectCLIHostedHTTPWithOptions(ctx, t, endpoint, budget, &sdkmcp.ClientOptions{
				ProgressNotificationHandler: func(_ context.Context, req *sdkmcp.ProgressNotificationClientRequest) {
					select {
					case progress <- req.Params:
					case <-ctx.Done():
					}
				},
			})
			params := &sdkmcp.CallToolParams{Name: toolspkg.ToolIDSkillView.String(), Arguments: map[string]any{}}
			params.SetProgressToken("held-call")
			type reply struct {
				result *sdkmcp.CallToolResult
				err    error
			}
			finished := make(chan reply, 1)
			started := time.Now()
			go func() {
				result, err := session.CallTool(ctx, params)
				finished <- reply{result, err}
			}()
			for step := 1; step <= 3; step++ {
				select {
				case got := <-progress:
					if got.ProgressToken != "held-call" || got.Progress != float64(step) {
						t.Fatalf("unexpected notification at step %d", step)
					}
				case early := <-finished:
					t.Fatalf("HTTP call ended before progress %d: %v", step, early.err)
				case <-ctx.Done():
					t.Fatalf("missing progress %d: %v", step, ctx.Err())
				}
				if step == 1 {
					list, err := session.ListTools(ctx, nil)
					if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != params.Name {
						t.Fatalf("concurrent tools/list failed: %v", err)
					}
				}
			}
			if elapsed := time.Since(started); elapsed <= time.Minute {
				t.Fatalf("call lasted %s, want more than the 60 s idle timeout", elapsed)
			}
			close(release)
			select {
			case got := <-finished:
				if got.err != nil || got.result == nil || got.result.IsError || len(got.result.Content) != 2 {
					t.Fatalf("missing result after HTTP progress: %v", got.err)
				}
				if text, ok := got.result.Content[0].(*sdkmcp.TextContent); !ok || text.Text != "ok" {
					t.Fatal("unexpected tool preview after HTTP progress")
				}
				if result, ok := got.result.StructuredContent.(map[string]any); !ok || result["ok"] != true ||
					result["approval_token_present"] != false {
					t.Fatal("unexpected structured tool result after HTTP progress")
				}
			case <-ctx.Done():
				t.Fatalf("HTTP call did not return after release: %v", ctx.Err())
			}
		},
	)

	for _, tc := range []struct {
		name         string
		withProgress bool
		direct       bool
	}{
		{"Should return a tool error and close a silent hosted call", false, false},
		{"Should return the result after progress renews the original budget", true, false},
		{"Should return the HTTP result after progress renews the original budget", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			received := make(chan struct{})
			canceled := make(chan struct{})
			registry := &cliHostedWaitRegistry{
				cliToolIntegrationRegistry: newCLIToolIntegrationRegistry(),
				canceled:                   canceled,
			}
			timeout := 2 * time.Second
			if tc.withProgress {
				registry.release = received
				timeout = 4 * time.Second
				registry.phaseDuration = 2500 * time.Millisecond
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			client, service, launch := startCLIHostedDaemon(ctx, t, registry)
			client.hostedMCPCallTimeout = timeout
			transport := client.streamClient.Transport
			progress := sync.OnceFunc(func() { close(received) })
			client.streamClient.Transport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/api/internal/hosted-mcp/tools/call" {
					trace := &httptrace.ClientTrace{Got1xxResponse: func(status int, _ textproto.MIMEHeader) error {
						if status == http.StatusProcessing {
							progress()
						}
						return nil
					}}
					req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
				}
				return transport.RoundTrip(req)
			})

			watchdog := time.AfterFunc(15*time.Second, cancel)
			defer watchdog.Stop()
			var session *sdkmcp.ClientSession
			if tc.direct {
				endpoint := startHostedTestHTTP(ctx, t, service, cliHostedWaitSessionID, launch)
				session = connectCLIHostedHTTP(ctx, t, endpoint)
			} else {
				nonce := launch.Args[slices.Index(launch.Args, "--bind-nonce")+1]
				session = startCLIHostedWaitProxy(ctx, t, client, nonce)
			}
			started := time.Now()
			result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: toolspkg.ToolIDSkillView.String(), Arguments: map[string]any{},
			})
			if err != nil {
				t.Fatalf("CallTool() = %v, want MCP tool result", err)
			}
			if len(result.Content) == 0 {
				t.Fatal("CallTool() returned no content")
			}
			message, ok := result.Content[0].(*sdkmcp.TextContent)
			if tc.withProgress {
				if result.IsError || !ok || message.Text != "ok" {
					t.Fatalf("CallTool() = %#v, want successful result after progress", result)
				}
				if elapsed := time.Since(started); elapsed <= timeout {
					t.Fatalf("call completed in %s, want longer than the original %s budget", elapsed, timeout)
				}
				return
			}
			if !result.IsError || !ok || !strings.Contains(message.Text, context.DeadlineExceeded.Error()) {
				t.Fatalf("CallTool() = %#v, want hosted deadline error", result)
			}
			select {
			case <-canceled:
			case <-ctx.Done():
				t.Fatal("daemon did not observe cancellation of the hosted request")
			}
		})
	}
}

func TestCLIHostedHTTPIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should authorize each session through the daemon socket and revoke its old endpoint", func(t *testing.T) {
		t.Parallel()
		registry := &cliHostedHTTPRegistry{
			cliToolIntegrationRegistry: newCLIToolIntegrationRegistry(),
			calls:                      make(chan toolspkg.CallRequest, 1),
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		_, service, launch := startCLIHostedDaemon(ctx, t, registry)
		launch.Args = append(launch.Args, toolmeta.HostedCatalogFlag)
		// The first UDS dial must retain trace hooks after the startup context ends.
		dialed := make(chan struct{})
		reportDial := sync.OnceFunc(func() { close(dialed) })
		startup, endStartup := context.WithCancel(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GotConn: func(httptrace.GotConnInfo) { reportDial() },
		}))
		endpoint := startHostedTestHTTP(startup, t, service, cliHostedWaitSessionID, launch)
		endStartup()
		const sibling = "sibling-session"
		other, err := service.Launch(ctx, mcppkg.HostedLaunchRequest{
			SessionID: sibling, WorkspaceID: "ws-2", AgentName: "coder", EagerTools: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ArmLaunch(ctx, sibling); err != nil {
			t.Fatal(err)
		}
		siblingEndpoint := startHostedTestHTTP(ctx, t, service, sibling, other)
		for _, denied := range []struct {
			auth, origin, host string
			status             int
		}{
			{status: http.StatusUnauthorized},
			{auth: "Bearer invalid", status: http.StatusUnauthorized},
			{auth: siblingEndpoint.AuthorizationHeader(), status: http.StatusUnauthorized},
			{auth: endpoint.AuthorizationHeader(), origin: "https://example.test", status: http.StatusForbidden},
			{auth: endpoint.AuthorizationHeader(), origin: "null", status: http.StatusForbidden},
			{auth: endpoint.AuthorizationHeader(), host: "evil.test", status: http.StatusForbidden},
		} {
			requireHostedHTTPDenial(ctx, t, endpoint.URL(), denied.auth, denied.origin, denied.host, denied.status)
			if service.BindStarted(cliHostedWaitSessionID) || service.BindStarted(sibling) {
				t.Fatal("a rejected request consumed a launch nonce")
			}
		}
		conn := connectCLIHostedHTTP(ctx, t, endpoint)
		list, err := conn.ListTools(ctx, nil)
		if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != toolspkg.ToolIDSkillView.String() {
			t.Fatalf("hosted list = %#v, %v", list, err)
		}
		select {
		case <-dialed:
		default:
			t.Fatal("the hosted bind lost the startup trace")
		}
		if err := service.WaitForBind(ctx, cliHostedWaitSessionID); err != nil {
			t.Fatal(err)
		}
		if service.ServedCatalogDigest(cliHostedWaitSessionID) == "" || service.BindStarted(sibling) {
			t.Fatal("the tool receipt does not belong exclusively to the active session")
		}
		if err := service.BindRun(ctx, cliHostedWaitSessionID, "run-direct", 7); err != nil {
			t.Fatal(err)
		}
		denied, err := conn.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: "compozy__operator_diag", Arguments: map[string]any{},
			Meta: sdkmcp.Meta{"operator": true, "workspaceId": "ws-2", "approvalToken": "approval-ref"},
		})
		if err != nil {
			t.Fatalf("operator-only call failed before the catalog could reject it: %v", err)
		}
		if denied == nil || !denied.IsError {
			t.Fatal("provider metadata granted an operator-only tool")
		}
		raw, err := json.Marshal(denied.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var failure contract.ToolErrorResponse
		if err := json.Unmarshal(raw, &failure); err != nil {
			t.Fatal(err)
		}
		if failure.Error.Code != toolspkg.ErrorCodeNotFound ||
			!slices.Equal(failure.Error.ReasonCodes, []toolspkg.ReasonCode{toolspkg.ReasonToolUnknown}) {
			t.Fatalf("operator-only denial = %s, want a catalog miss", raw)
		}
		select {
		case <-registry.calls:
			t.Fatal("an operator-only call reached the registry")
		default:
		}
		result, err := conn.CallTool(ctx, &sdkmcp.CallToolParams{
			Name:      toolspkg.ToolIDSkillView.String(),
			Arguments: map[string]any{},
			Meta: sdkmcp.Meta{
				"compozyHostedRequestId": "forged",
				"approvalToken":          "approval-ref",
				"workspaceId":            "ws-2",
			},
		})
		if err != nil || result.IsError || len(result.Content) == 0 {
			t.Fatalf("hosted tool call = %#v, %v", result, err)
		}
		select {
		case call := <-registry.calls:
			if call.CorrelationID == "" || call.CorrelationID == "forged" || call.SessionID != cliHostedWaitSessionID ||
				call.ApprovalToken != "" ||
				call.WorkspaceID != "ws-1" || call.RunID != "run-direct" || call.Generation != 7 {
				t.Fatalf("unexpected hosted call identity: %+v", call)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		second := connectCLIHostedHTTP(ctx, t, endpoint)
		callSkill := func(client *sdkmcp.ClientSession) string {
			t.Helper()
			reply, callErr := client.CallTool(
				ctx,
				&sdkmcp.CallToolParams{Name: toolspkg.ToolIDSkillView.String(), Arguments: map[string]any{}},
			)
			if callErr != nil || reply.IsError {
				t.Fatalf("concurrent client call: %v", callErr)
			}
			select {
			case call := <-registry.calls:
				return call.CorrelationID
			case <-ctx.Done():
				t.Fatal(ctx.Err())
				return ""
			}
		}
		firstID, secondID := callSkill(conn), callSkill(second)
		if firstID == secondID || !strings.Contains(firstID, "/") || !strings.Contains(secondID, "/") {
			t.Fatal("the two clients shared a call identity")
		}
		registry.mu.Lock()
		registry.views = nil
		registry.mu.Unlock()
		for _, live := range []*sdkmcp.ClientSession{conn, second} {
			fresh, listErr := live.ListTools(ctx, nil)
			if listErr != nil || len(fresh.Tools) != 0 {
				t.Fatalf("stale tools after withdrawal: %v", listErr)
			}
		}
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
		registry.mu.Lock()
		registry.views = []toolspkg.ToolView{cliToolIntegrationView(toolspkg.ToolIDSkillView, true)}
		registry.mu.Unlock()
		if fresh, listErr := second.ListTools(ctx, nil); listErr != nil || len(fresh.Tools) != 1 {
			t.Fatalf("remaining client lost its refreshed tools: %v", listErr)
		}
		if thirdID := callSkill(second); thirdID == firstID || thirdID == secondID {
			t.Fatal("the next call reused an earlier ID")
		}
		service.ReleaseSession(t.Context(), cliHostedWaitSessionID)
		requireHostedHTTPDenial(ctx, t, endpoint.URL(), endpoint.AuthorizationHeader(), "", "", http.StatusGone)
	})

	for _, action := range []string{"launch replacement", "session stop", "endpoint shutdown"} {
		t.Run("Should cancel one POST and revoke outstanding calls on "+action, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			registry := &cliHostedBlockRegistry{
				cliToolIntegrationRegistry: newCLIToolIntegrationRegistry(),
				started:                    make(chan string, 2),
				ended:                      make(chan string, 2),
			}
			_, service, launch := startCLIHostedDaemon(ctx, t, registry)
			endpoint := startHostedTestHTTP(ctx, t, service, cliHostedWaitSessionID, launch)
			wait := func(ch <-chan string, want string) {
				t.Helper()
				select {
				case got := <-ch:
					if got != want {
						t.Fatalf("observed call %q, want %q", got, want)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			done := make(chan string, 2)
			post := func(requestCtx context.Context, name string) {
				t.Helper()
				payload := fmt.Sprintf(
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"compozy__skill_view","arguments":{"name":%q}}}`,
					name,
				)
				req, err := http.NewRequestWithContext(
					requestCtx,
					http.MethodPost,
					endpoint.URL(),
					strings.NewReader(payload),
				)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
				req.Header.Set("Authorization", endpoint.AuthorizationHeader())
				go func() {
					defer func() { done <- name }()
					response, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
					if err != nil {
						return
					}
					// The server can close the stream before the last SSE frame arrives.
					_, readErr := io.Copy(io.Discard, response.Body)
					if err := response.Body.Close(); err != nil && readErr == nil && requestCtx.Err() == nil {
						t.Error(err)
					}
				}()
				wait(registry.started, name)
			}
			one, stop := context.WithCancel(ctx)
			defer stop()
			post(one, "first")
			post(ctx, "second")
			stop()
			wait(registry.ended, "first")
			wait(done, "first")
			if action != "launch replacement" {
				stopped := make(chan error, 1)
				go func() {
					if action == "session stop" {
						service.ReleaseSession(t.Context(), cliHostedWaitSessionID)
						stopped <- nil
					} else {
						stopped <- endpoint.Close()
					}
				}()
				wait(registry.ended, "second")
				wait(done, "second")
				select {
				case err := <-stopped:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("hosted endpoint did not stop within the shutdown budget")
				}
				if action == "session stop" {
					requireHostedHTTPDenial(
						ctx,
						t,
						endpoint.URL(),
						endpoint.AuthorizationHeader(),
						"",
						"",
						http.StatusGone,
					)
				} else {
					req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL(), nil)
					if err != nil {
						t.Fatal(err)
					}
					req.Header.Set("Authorization", endpoint.AuthorizationHeader())
					if response, err := http.DefaultClient.Do(req); err == nil {
						if err := response.Body.Close(); err != nil {
							t.Error(err)
						}
						t.Fatal("the closed listener accepted a request")
					}
				}
				return
			}
			replacement, err := service.Launch(
				ctx,
				mcppkg.HostedLaunchRequest{
					SessionID:   cliHostedWaitSessionID,
					WorkspaceID: "ws-1",
					AgentName:   "coder",
					EagerTools:  true,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			wait(registry.ended, "second")
			wait(done, "second")
			if err := service.ArmLaunch(ctx, cliHostedWaitSessionID); err != nil {
				t.Fatal(err)
			}
			if stale, err := service.StartHostedHTTP(ctx, cliHostedWaitSessionID, launch); stale != nil ||
				!errors.Is(err, mcppkg.ErrHostedNonceInvalid) {
				t.Fatal("a late startup consumed the replacement nonce")
			}
			newEndpoint := startHostedTestHTTP(ctx, t, service, cliHostedWaitSessionID, replacement)
			if newEndpoint.AuthorizationHeader() == endpoint.AuthorizationHeader() {
				t.Fatal("the new process reused the revoked bearer")
			}
			requireHostedHTTPDenial(ctx, t, endpoint.URL(), endpoint.AuthorizationHeader(), "", "", http.StatusGone)
			requireHostedHTTPDenial(
				ctx,
				t,
				newEndpoint.URL(),
				endpoint.AuthorizationHeader(),
				"",
				"",
				http.StatusUnauthorized,
			)
			if service.BindStarted(cliHostedWaitSessionID) {
				t.Fatal("a stale request consumed the new nonce")
			}
			live := connectCLIHostedHTTP(ctx, t, newEndpoint)
			if err := endpoint.Close(); err != nil {
				t.Error(err)
			}
			if list, err := live.ListTools(ctx, nil); err != nil || len(list.Tools) != 1 {
				t.Fatalf("late close revoked the new bind: %v", err)
			}
		})
	}

	t.Run("Should close a partial HTTP request before waiting for handlers", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, service, launch := startCLIHostedDaemon(ctx, t, newCLIToolIntegrationRegistry())
		endpoint := startHostedTestHTTP(ctx, t, service, cliHostedWaitSessionID, launch)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL(), nil)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", req.URL.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := conn.Close(); err != nil {
				t.Errorf("close partial HTTP request: %v", err)
			}
		}()
		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		// The interim response proves the handler started reading the missing body.
		_, err = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nAuthorization: %s\r\n"+
			"Expect: 100-continue\r\nContent-Length: 50\r\n\r\n",
			req.URL.Path, req.URL.Host, endpoint.AuthorizationHeader())
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), req)
		if err != nil {
			t.Fatal(err)
		}
		if err := response.Body.Close(); err != nil {
			t.Fatalf("close interim response: %v", err)
		}
		if response.StatusCode != http.StatusContinue {
			t.Fatalf("HTTP response = %d, want 100 Continue", response.StatusCode)
		}
		closed := make(chan error, 1)
		go func() { closed <- endpoint.Close() }()
		select {
		case err := <-closed:
			if err != nil || service.BindStarted(cliHostedWaitSessionID) {
				t.Fatalf("close partial request = %v, expected no bind", err)
			}
		case <-ctx.Done():
			t.Fatal("endpoint did not close while the request body was incomplete")
		}
	})
}

type cliHostedBlockRegistry struct {
	*cliToolIntegrationRegistry
	started, ended chan string
}

func (r *cliHostedBlockRegistry) Call(
	ctx context.Context,
	_ toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(req.Input, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	r.started <- input.Name
	<-ctx.Done()
	r.ended <- input.Name
	return toolspkg.ToolResult{}, ctx.Err()
}

type cliHostedHTTPRegistry struct {
	*cliToolIntegrationRegistry
	calls chan toolspkg.CallRequest
}

func (r *cliHostedHTTPRegistry) Call(
	ctx context.Context, scope toolspkg.Scope, request toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	select {
	case r.calls <- request:
	case <-ctx.Done():
		return toolspkg.ToolResult{}, fmt.Errorf("record hosted HTTP call: %w", ctx.Err())
	}
	return r.cliToolIntegrationRegistry.Call(ctx, scope, request)
}

func startHostedTestHTTP(
	ctx context.Context, t *testing.T, service *mcppkg.HostedService, id string, launch compozyconfig.MCPServer,
) *mcpbridge.Bridge {
	t.Helper()
	endpoint, err := service.StartHostedHTTP(ctx, id, launch)
	if err != nil || endpoint == nil {
		t.Fatalf("StartHostedHTTP() missing endpoint: %v", err)
	}
	t.Cleanup(func() {
		if err := endpoint.Close(); err != nil {
			t.Error(err)
		}
	})
	return endpoint
}

func connectCLIHostedHTTP(ctx context.Context, t *testing.T, endpoint *mcpbridge.Bridge) *sdkmcp.ClientSession {
	t.Helper()
	return connectCLIHostedHTTPWithOptions(ctx, t, endpoint, 15*time.Second, nil)
}

func connectCLIHostedHTTPWithOptions(
	ctx context.Context, t *testing.T, endpoint *mcpbridge.Bridge, timeout time.Duration, opts *sdkmcp.ClientOptions,
) *sdkmcp.ClientSession {
	t.Helper()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "hosted-test", Version: "1"}, opts)
	httpClient := &http.Client{
		Timeout: timeout,
		Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.Header.Set("Authorization", endpoint.AuthorizationHeader())
			return http.DefaultTransport.RoundTrip(clone)
		}),
	}
	conn, err := client.Connect(
		ctx, &sdkmcp.StreamableClientTransport{Endpoint: endpoint.URL(), HTTPClient: httpClient}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return conn
}

func requireHostedHTTPDenial(ctx context.Context, t *testing.T, url, authorization, origin, host string, status int) {
	t.Helper()
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		url,
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(response.Body)
	if err := errors.Join(readErr, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != status || strings.TrimSpace(string(body)) != http.StatusText(status) {
		t.Fatalf("got HTTP %d %q, want %d", response.StatusCode, body, status)
	}
}

type cliHostedWaitRegistry struct {
	*cliToolIntegrationRegistry
	release       <-chan struct{}
	canceled      chan<- struct{}
	phaseDuration time.Duration
}

func (r *cliHostedWaitRegistry) Call(
	ctx context.Context, scope toolspkg.Scope, request toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if r.release != nil {
		if err := waitHostedMCPTestPhase(ctx, r.phaseDuration); err != nil {
			return toolspkg.ToolResult{}, err
		}
		defer toolspkg.BeginHostedWaitProgress(ctx)()
	}
	select {
	case <-r.release:
		if err := waitHostedMCPTestPhase(ctx, r.phaseDuration); err != nil {
			return toolspkg.ToolResult{}, err
		}
		return r.cliToolIntegrationRegistry.Call(ctx, scope, request)
	case <-ctx.Done():
		close(r.canceled)
		return toolspkg.ToolResult{}, ctx.Err()
	}
}

func waitHostedMCPTestPhase(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

const cliHostedWaitSessionID = "hosted-lifetime-session"

func startCLIHostedDaemon(
	ctx context.Context,
	t *testing.T,
	registry toolspkg.Registry,
) (*daemonClient, *mcppkg.HostedService, compozyconfig.MCPServer) {
	t.Helper()
	socket := shortSocketPath(t)
	proxy, err := hostedProxyClient(socket, compozyconfig.DefaultClientRequestTimeout)
	if err != nil {
		t.Fatal(err)
	}
	client, ok := proxy.(*daemonClient)
	if !ok {
		t.Fatalf("daemon client = %T, want *daemonClient", proxy)
	}
	t.Cleanup(client.streamClient.CloseIdleConnections)

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	service, err := mcppkg.NewHostedService(&mcppkg.HostedConfig{
		Enabled: true, ExpectedBinary: executable, BindNonceTTL: time.Minute, ProxyClient: proxy,
		Registry: func() toolspkg.Registry { return registry },
	})
	if err != nil {
		t.Fatal(err)
	}
	launch, err := service.Launch(ctx, mcppkg.HostedLaunchRequest{
		SessionID: cliHostedWaitSessionID, WorkspaceID: "ws-1", AgentName: "coder", EagerTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ArmLaunch(ctx, cliHostedWaitSessionID); err != nil {
		t.Fatal(err)
	}
	index := slices.Index(launch.Args, "--bind-nonce")
	if index < 0 || index+1 >= len(launch.Args) {
		t.Fatal("hosted launch did not include a bind nonce")
	}
	router := gin.New()
	udsapi.RegisterRoutes(router, &udsapi.Handlers{BaseHandlers: core.NewBaseHandlers(nil), HostedMCP: service})
	server := &http.Server{
		Handler: router, ReadHeaderTimeout: 5 * time.Second,
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			peer, err := mcppkg.PeerInfoFromConn(conn)
			return mcppkg.ContextWithPeerInfo(ctx, peer, err)
		},
	}
	listen := net.ListenConfig{}
	listener, err := listen.Listen(ctx, clientUnixNetwork, socket)
	if err != nil {
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
		if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("serve hosted socket: %v", err)
		}
	})
	return client, service, launch
}

func startCLIHostedWaitProxy(
	ctx context.Context, t *testing.T, cliClient *daemonClient, nonce string,
) *sdkmcp.ClientSession {
	t.Helper()

	clientConn, proxyConn := net.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- mcppkg.RunHostedProxy(ctx, cliClient, mcppkg.HostedProxyOptions{
			SessionID: cliHostedWaitSessionID, Nonce: nonce, Stdin: proxyConn, Stdout: proxyConn,
		})
	}()
	t.Cleanup(func() {
		for _, conn := range []net.Conn{clientConn, proxyConn} {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		}
		select {
		case err := <-done:
			if err != nil && ctx.Err() == nil {
				t.Errorf("RunHostedProxy(): %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for hosted proxy shutdown")
		}
	})
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "hosted-wait-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.IOTransport{Reader: clientConn, Writer: clientConn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func assertContractJSONEqual(t *testing.T, got any, want any) {
	t.Helper()

	var gotValue any
	if err := json.Unmarshal(mustJSON(t, got), &gotValue); err != nil {
		t.Fatalf("json.Unmarshal(got) error = %v", err)
	}
	var wantValue any
	if err := json.Unmarshal(mustJSON(t, want), &wantValue); err != nil {
		t.Fatalf("json.Unmarshal(want) error = %v", err)
	}
	if gotJSON, wantJSON := mustJSON(t, gotValue), mustJSON(t, wantValue); string(gotJSON) != string(wantJSON) {
		t.Fatalf("contract JSON = %s, want %s", gotJSON, wantJSON)
	}
}

func expectedCLIToolListPayload(
	t *testing.T,
	registry *cliToolIntegrationRegistry,
	scope toolspkg.Scope,
) ToolsResponseRecord {
	t.Helper()

	views, err := registry.List(t.Context(), scope)
	if err != nil {
		t.Fatalf("registry.List() error = %v", err)
	}
	return ToolsResponseRecord{Tools: core.ToolPayloadsFromViews(views), Count: len(views), Total: len(views)}
}

func expectedCLIToolSearchPayload(
	t *testing.T,
	registry *cliToolIntegrationRegistry,
	scope toolspkg.Scope,
	query toolspkg.SearchQuery,
) ToolsResponseRecord {
	t.Helper()

	views, err := registry.Search(t.Context(), scope, query)
	if err != nil {
		t.Fatalf("registry.Search() error = %v", err)
	}
	return ToolsResponseRecord{Tools: core.ToolPayloadsFromViews(views)}
}

func expectedCLIToolInvokePayload(
	t *testing.T,
	registry *cliToolIntegrationRegistry,
	scope toolspkg.Scope,
	request toolspkg.CallRequest,
) ToolInvokeResponseRecord {
	t.Helper()

	result, err := registry.Call(t.Context(), scope, request)
	if err != nil {
		t.Fatalf("registry.Call() error = %v", err)
	}
	return ToolInvokeResponseRecord{
		ToolID:     request.ToolID,
		Status:     "completed",
		Result:     result,
		Truncated:  result.Truncated,
		DurationMS: result.DurationMS,
		Events:     []contract.ToolCallEventPayload{},
	}
}

func expectedCLIToolsetPayload(
	t *testing.T,
	registry *cliToolIntegrationRegistry,
	scope toolspkg.Scope,
	id toolspkg.ToolsetID,
) ToolsetResponseRecord {
	t.Helper()

	toolset, err := registry.GetToolset(t.Context(), scope, id)
	if err != nil {
		t.Fatalf("registry.GetToolset() error = %v", err)
	}
	return ToolsetResponseRecord{Toolset: core.ToolsetPayloadFromView(toolset)}
}

func toolIntegrationDeps(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	cfg compozyconfig.Config,
) commandDeps {
	t.Helper()

	return commandDeps{
		loadConfig: func() (compozyconfig.Config, error) {
			return cfg, nil
		},
		resolveHome: func() (compozyconfig.HomePaths, error) {
			return homePaths, nil
		},
		ensureHome: func(compozyconfig.HomePaths) error { return nil },
		newClient:  NewClient,
		getwd: func() (string, error) {
			return "/workspace/project", nil
		},
		getenv: func(string) string { return "" },
		now: func() time.Time {
			return time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
		},
	}
}

type cliToolIntegrationRegistry struct {
	mu    sync.Mutex
	views []toolspkg.ToolView
}

var _ core.ToolRegistry = (*cliToolIntegrationRegistry)(nil)
var _ core.ToolsetRegistry = (*cliToolIntegrationRegistry)(nil)

func newCLIToolIntegrationRegistry() *cliToolIntegrationRegistry {
	return &cliToolIntegrationRegistry{views: []toolspkg.ToolView{
		cliToolIntegrationView(toolspkg.ToolIDSkillView, true),
		cliToolIntegrationView("compozy__operator_diag", false),
	}}
}

func (r *cliToolIntegrationRegistry) List(
	_ context.Context,
	scope toolspkg.Scope,
) ([]toolspkg.ToolView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	views := make([]toolspkg.ToolView, 0, len(r.views))
	for i := range r.views {
		view := r.views[i]
		if scope.Operator || (view.Decision.VisibleToSession && view.Decision.Callable) {
			views = append(views, view)
		}
	}
	return views, nil
}

func (r *cliToolIntegrationRegistry) Search(
	ctx context.Context,
	scope toolspkg.Scope,
	query toolspkg.SearchQuery,
) ([]toolspkg.ToolView, error) {
	views, err := r.List(ctx, scope)
	if err != nil {
		return nil, err
	}
	needle := strings.TrimSpace(strings.ToLower(query.Query))
	if needle == "" {
		return limitCLIToolIntegrationViews(views, query.Limit), nil
	}
	filtered := make([]toolspkg.ToolView, 0, len(views))
	for i := range views {
		view := views[i]
		if strings.Contains(strings.ToLower(view.Descriptor.ID.String()+" "+view.Descriptor.Description), needle) {
			filtered = append(filtered, view)
		}
	}
	return limitCLIToolIntegrationViews(filtered, query.Limit), nil
}

func (r *cliToolIntegrationRegistry) Get(
	ctx context.Context,
	scope toolspkg.Scope,
	id toolspkg.ToolID,
) (toolspkg.ToolView, error) {
	if err := id.Validate(); err != nil {
		return toolspkg.ToolView{}, err
	}
	views, err := r.List(ctx, scope)
	if err != nil {
		return toolspkg.ToolView{}, err
	}
	for i := range views {
		if views[i].Descriptor.ID == id {
			return views[i], nil
		}
	}
	return toolspkg.ToolView{}, toolspkg.NewToolError(
		toolspkg.ErrorCodeNotFound,
		id,
		fmt.Sprintf("tool %q not found", id),
		toolspkg.ErrToolNotFound,
		toolspkg.ReasonToolUnknown,
	)
}

func (r *cliToolIntegrationRegistry) Call(
	ctx context.Context,
	scope toolspkg.Scope,
	request toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if _, err := r.Get(ctx, scope, request.ToolID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if request.ApprovalToken != "" && request.ApprovalToken != "approval-ref" {
		return toolspkg.ToolResult{}, toolspkg.NewValidationError(
			"approval_token",
			toolspkg.ReasonApprovalTokenMismatch,
			"approval token did not match integration fixture",
		)
	}
	return toolspkg.ToolResult{
		Content: []toolspkg.ToolContent{{Type: "text", Text: "ok"}},
		Structured: json.RawMessage(fmt.Sprintf(
			`{"approval_token_present":%t,"ok":true}`,
			request.ApprovalToken != "",
		)),
		Preview:    "ok",
		DurationMS: 5,
	}, nil
}

func (r *cliToolIntegrationRegistry) ListToolsets(
	context.Context,
	toolspkg.Scope,
) ([]toolspkg.ToolsetView, error) {
	return []toolspkg.ToolsetView{cliToolIntegrationToolset()}, nil
}

func (r *cliToolIntegrationRegistry) GetToolset(
	_ context.Context,
	_ toolspkg.Scope,
	id toolspkg.ToolsetID,
) (toolspkg.ToolsetView, error) {
	if id == toolspkg.ToolsetIDCatalog {
		return cliToolIntegrationToolset(), nil
	}
	return toolspkg.ToolsetView{}, toolspkg.NewToolError(
		toolspkg.ErrorCodeNotFound,
		toolspkg.ToolID(id),
		fmt.Sprintf("toolset %q not found", id),
		toolspkg.ErrToolNotFound,
		toolspkg.ReasonToolsetUnknown,
	)
}

func cliToolIntegrationView(id toolspkg.ToolID, callable bool) toolspkg.ToolView {
	visibility := toolspkg.VisibilityModel
	if !callable {
		visibility = toolspkg.VisibilityOperator
	}
	return toolspkg.ToolView{
		Descriptor: toolspkg.Descriptor{
			ID:          id,
			Backend:     toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: id.String()},
			Description: "Skill registry integration tool",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Source:      toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: toolspkg.BuiltinSourceOwner},
			Visibility:  visibility,
			Risk:        toolspkg.RiskRead,
			ReadOnly:    true,
			Toolsets:    []toolspkg.ToolsetID{toolspkg.ToolsetIDCatalog},
		},
		Availability: toolspkg.Availability{
			Registered: true,
			Enabled:    true,
			Available:  true,
			Authorized: true,
			Executable: callable,
		},
		Decision: toolspkg.EffectiveToolDecision{
			VisibleToOperator: true,
			VisibleToSession:  callable,
			Callable:          callable,
		},
	}
}

func cliToolIntegrationToolset() toolspkg.ToolsetView {
	return toolspkg.ToolsetView{
		Toolset:       toolspkg.Toolset{ID: toolspkg.ToolsetIDCatalog, Tools: []string{"compozy__skill_view"}},
		ExpandedTools: []toolspkg.ToolID{toolspkg.ToolIDSkillView},
	}
}

func limitCLIToolIntegrationViews(views []toolspkg.ToolView, limit int) []toolspkg.ToolView {
	if limit <= 0 || limit >= len(views) {
		return views
	}
	return views[:limit]
}

func newToolIntegrationProfiles(t *testing.T, home compozyconfig.HomePaths) *profilepkg.Manager {
	t.Helper()
	database, err := globaldb.OpenGlobalDB(t.Context(), home.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB(): %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("Close(): %v", err)
		}
	})
	manager, err := profilepkg.NewManager(profilepkg.WithStore(database), profilepkg.WithHomePaths(home))
	if err != nil {
		t.Fatalf("NewManager(): %v", err)
	}
	return manager
}
