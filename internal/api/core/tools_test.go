package core_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/apptoken"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestToolDescriptorResultViews(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		views bool
	}{
		{name: "Should preserve both result contracts in descriptor payloads", views: true},
		{name: "Should omit result views for single result descriptors"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			descriptor := testToolDescriptor(toolspkg.ToolIDSessionStatus,
				toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: "compozy"}, toolspkg.VisibilityModel)
			descriptor.OutputSchema = json.RawMessage(`{"type":"object","additionalProperties":false}`)
			if tc.views {
				descriptor.InputSchema = json.RawMessage(
					`{"type":"object","properties":{"result_view":{"type":"string","enum":["compact","full"]}}}`,
				)
				descriptor.SetResultViews(&toolspkg.ResultViews{
					Compact: toolspkg.ResultViewContract{Schema: descriptor.OutputSchema},
					Full:    toolspkg.ResultViewContract{Schema: json.RawMessage(`{"type":"object"}`)},
				})
			}
			descriptor, err := toolspkg.DescriptorWithSchemaDigests(descriptor)
			if err != nil {
				t.Fatal(err)
			}
			payload := core.ToolPayloadFromView(&toolspkg.ToolView{Descriptor: descriptor}).Descriptor
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			decodeToolJSON(t, raw, &fields)
			if !tc.views {
				if _, exists := fields["output_views"]; exists || payload.OutputViews != nil {
					t.Fatalf("single result descriptor exposes output_views: %s", raw)
				}
				return
			}
			var views toolspkg.ResultViews
			decodeToolJSON(t, fields["output_views"], &views)
			want := descriptor.ResultViews()
			if !bytes.Equal(views.Compact.Schema, want.Compact.Schema) ||
				!bytes.Equal(views.Full.Schema, want.Full.Schema) ||
				views.Compact.Digest != want.Compact.Digest || views.Full.Digest != want.Full.Digest {
				t.Fatalf("result contracts = %#v, want %#v", views, want)
			}
			if !bytes.Equal(payload.OutputSchema, views.Compact.Schema) ||
				payload.OutputSchemaDigest != views.Compact.Digest {
				t.Fatal("default output contract differs from compact")
			}
			payload.OutputViews.Compact.Schema[0] = 'x'
			payload.OutputViews.Full.Schema[0] = 'x'
			if !bytes.Equal(descriptor.ResultViews().Compact.Schema, want.Compact.Schema) ||
				!bytes.Equal(descriptor.ResultViews().Full.Schema, want.Full.Schema) {
				t.Fatal("payload mutation changed registry-owned contracts")
			}
		})
	}
}

func TestToolHandlersExposeOperatorSessionInvokeAndToolsets(t *testing.T) {
	t.Parallel()

	t.Run("Should expose operator session invoke and toolset handlers", func(t *testing.T) {
		t.Parallel()

		registry := newAPITestToolRegistry(t, false)
		homePaths, cfg := testutil.NewHomeConfig(t)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			Sessions:           testSessionManager("ws-workspace", "sess-1"),
			Observer:           testutil.StubObserver{},
			Workspaces:         defaultCoreWorkspaceService(testutil.StubWorkspaceService{}),
			Tools:              registry,
			Toolsets:           registry,
			ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
			HomePaths:          homePaths,
			Config:             cfg,
			Logger:             testutil.DiscardLogger(),
			StartedAt:          time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
			Now:                func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
			PollInterval:       time.Millisecond,
			StreamDone:         make(chan struct{}),
			MaskInternalErrors: false,
		})
		engine := newToolCoreEngine(t, handlers)

		listResp := performRequest(t, engine, http.MethodGet, "/tools", nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf(
				"operator list status = %d, want %d; body=%s",
				listResp.Code,
				http.StatusOK,
				listResp.Body.String(),
			)
		}
		var list contract.ToolsResponse
		decodeToolJSON(t, listResp.Body.Bytes(), &list)
		if got, want := len(list.Tools), 2; got != want {
			t.Fatalf("operator tool count = %d, want %d", got, want)
		}

		sessionResp := performRequest(t, engine, http.MethodGet, "/workspaces/ws-workspace/sessions/sess-1/tools", nil)
		if sessionResp.Code != http.StatusOK {
			t.Fatalf("session list status = %d, want %d", sessionResp.Code, http.StatusOK)
		}
		var sessionTools contract.ToolsResponse
		decodeToolJSON(t, sessionResp.Body.Bytes(), &sessionTools)
		if got, want := len(sessionTools.Tools), 1; got != want {
			t.Fatalf("session tool count = %d, want %d", got, want)
		}
		if sessionTools.Tools[0].Descriptor.ToolID != toolspkg.ToolIDSkillView {
			t.Fatalf("session tool = %q, want %q", sessionTools.Tools[0].Descriptor.ToolID, toolspkg.ToolIDSkillView)
		}

		searchResp := performRequest(t, engine, http.MethodPost, "/tools/search", []byte(`{"query":"skill","limit":1}`))
		if searchResp.Code != http.StatusOK {
			t.Fatalf("search status = %d, want %d", searchResp.Code, http.StatusOK)
		}
		var search contract.ToolsResponse
		decodeToolJSON(t, searchResp.Body.Bytes(), &search)
		if got, want := len(search.Tools), 1; got != want || search.Count != 1 || search.Total != 2 ||
			!search.HasMore || search.NextOffset != 1 {
			t.Fatalf("search tool count = %d, want %d", got, want)
		}

		sessionSearchResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-1/tools/search",
			[]byte(`{"query":"skill","limit":1,"workspace_id":"ws-workspace","session_id":"sess-1"}`),
		)
		if sessionSearchResp.Code != http.StatusOK {
			t.Fatalf("session search status = %d, want %d", sessionSearchResp.Code, http.StatusOK)
		}
		var sessionSearch contract.ToolsResponse
		decodeToolJSON(t, sessionSearchResp.Body.Bytes(), &sessionSearch)
		if got, want := len(sessionSearch.Tools), 1; got != want {
			t.Fatalf("session search tool count = %d, want %d", got, want)
		}
		searchScope, searchQuery := registry.lastSearch()
		if searchScope.SessionID != "sess-1" || searchScope.WorkspaceID != "ws-workspace" || searchScope.Operator {
			t.Fatalf("session search scope = %#v, want session workspace scope", searchScope)
		}
		if searchQuery.Query != "skill" || sessionSearch.Count != 1 || sessionSearch.Total != 1 ||
			sessionSearch.HasMore || sessionSearch.NextOffset != 0 {
			t.Fatalf("session search query = %#v, want skill limit", searchQuery)
		}

		t.Run("Should page operator search before returning diagnostic matches", func(t *testing.T) {
			response := performRequest(
				t,
				engine,
				http.MethodPost,
				"/tools/search",
				[]byte(`{"query":"skill","limit":1,"offset":1}`),
			)
			var page contract.ToolsResponse
			decodeToolJSON(t, response.Body.Bytes(), &page)
			if response.Code != http.StatusOK || page.Count != 1 || page.Total != 2 || page.HasMore ||
				page.NextOffset != 0 ||
				page.Offset != 1 ||
				len(page.Tools) != 1 ||
				page.Tools[0].Descriptor.ToolID == search.Tools[0].Descriptor.ToolID {
				t.Fatalf("search continuation = %d %#v", response.Code, page)
			}
		})
		for _, route := range []string{"/tools/search", "/workspaces/ws-workspace/sessions/sess-1/tools/search"} {
			t.Run("Should reject an invalid search limit at "+route, func(t *testing.T) {
				response := performRequest(t, engine, http.MethodPost, route, []byte(`{"query":"skill","limit":101}`))
				if response.Code != http.StatusBadRequest {
					t.Fatalf("invalid search limit = %d %s", response.Code, response.Body)
				}
				var payload contract.ToolErrorResponse
				decodeToolJSON(t, response.Body.Bytes(), &payload)
				if payload.Error.Code != toolspkg.ErrorCodeInvalidInput {
					t.Fatalf("invalid search error = %#v", payload)
				}
			})
		}

		getResp := performRequest(t, engine, http.MethodGet, "/tools/compozy__skill_view", nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get status = %d, want %d", getResp.Code, http.StatusOK)
		}
		var gotTool contract.ToolResponse
		decodeToolJSON(t, getResp.Body.Bytes(), &gotTool)
		if gotTool.Tool.Descriptor.Backend.Kind != toolspkg.BackendNativeGo {
			t.Fatalf("backend kind = %q, want %q", gotTool.Tool.Descriptor.Backend.Kind, toolspkg.BackendNativeGo)
		}

		invokeResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/compozy__skill_view/invoke",
			[]byte(
				`{"session_id":"sess-1","workspace_id":"ws-1","view":"full","pinned_view":"full","View":"full","PinnedView":"full","input":{"message":"hello"}}`,
			),
		)
		if invokeResp.Code != http.StatusOK {
			t.Fatalf("invoke status = %d, want %d; body=%s", invokeResp.Code, http.StatusOK, invokeResp.Body.String())
		}
		var invoke contract.ToolInvokeResponse
		decodeToolJSON(t, invokeResp.Body.Bytes(), &invoke)
		if invoke.ToolID != toolspkg.ToolIDSkillView || invoke.Status != "completed" {
			t.Fatalf("invoke response = %#v, want completed skill_view", invoke)
		}
		if registry.callCount(toolspkg.ToolIDSkillView) != 1 {
			t.Fatalf("registry call count = %d, want 1", registry.callCount(toolspkg.ToolIDSkillView))
		}

		_, call := registry.lastCall()
		if call.View != "" || call.PinnedView != "" || string(call.Input) != `{"message":"hello"}` {
			t.Fatalf("transport request = %#v, want no wire view metadata", call)
		}

		toolsetsResp := performRequest(t, engine, http.MethodGet, "/toolsets", nil)
		if toolsetsResp.Code != http.StatusOK {
			t.Fatalf("toolsets status = %d, want %d", toolsetsResp.Code, http.StatusOK)
		}
		var toolsets contract.ToolsetsResponse
		decodeToolJSON(t, toolsetsResp.Body.Bytes(), &toolsets)
		if got, want := len(toolsets.Toolsets), 1; got != want {
			t.Fatalf("toolset count = %d, want %d", got, want)
		}
		if toolsets.Toolsets[0].Status != "expanded" ||
			len(toolsets.Toolsets[0].ExpandedTools) != 1 ||
			toolsets.Toolsets[0].ExpandedTools[0] != toolspkg.ToolIDSkillView {
			t.Fatalf("toolset payload = %#v, want expanded skill_view", toolsets.Toolsets[0])
		}

		toolsetResp := performRequest(t, engine, http.MethodGet, "/toolsets/compozy__catalog", nil)
		if toolsetResp.Code != http.StatusOK {
			t.Fatalf("toolset get status = %d, want %d", toolsetResp.Code, http.StatusOK)
		}
		var toolset contract.ToolsetResponse
		decodeToolJSON(t, toolsetResp.Body.Bytes(), &toolset)
		if toolset.Toolset.ID != toolspkg.ToolsetIDCatalog || registry.lastToolsetID() != toolspkg.ToolsetIDCatalog {
			t.Fatalf("toolset get = %#v id=%q, want catalog", toolset.Toolset, registry.lastToolsetID())
		}
	})
}

func TestToolHandlersProjectSelectedProfileCatalog(t *testing.T) {
	t.Parallel()

	t.Run("Should expose tools only in the owning profile and workspace", func(t *testing.T) {
		t.Parallel()
		registry, engine := newProfileScopedToolCoreEngine(t)

		response := performRequest(
			t,
			engine,
			http.MethodGet,
			"/tools?profile=marketing&workspace_id=ws-owner",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("owning scope status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body)
		}
		var payload contract.ToolsResponse
		decodeToolJSON(t, response.Body.Bytes(), &payload)
		if got, want := len(payload.Tools), 2; got != want {
			t.Fatalf("owning scope tool count = %d, want %d", got, want)
		}
		scope := registry.lastList()
		if scope.ProfileID != "profile-marketing" || scope.WorkspaceID != "ws-owner" || !scope.Operator {
			t.Fatalf("owning scope = %#v, want selected profile and workspace operator scope", scope)
		}
	})

	t.Run("Should revalidate only the same visible projection and omit schemas from summaries", func(t *testing.T) {
		t.Parallel()
		_, engine := newProfileScopedToolCoreEngine(t)
		path := "/tools?profile=marketing&workspace_id=ws-owner"
		summary := performRequest(t, engine, http.MethodGet, path+"&view=summary", nil)
		tag := summary.Header().Get("ETag")
		if summary.Code != http.StatusOK || tag == "" {
			t.Fatalf("summary = %d %s", summary.Code, summary.Body)
		}
		var body contract.ToolSummariesResponse
		decodeToolJSON(t, summary.Body.Bytes(), &body)
		if len(body.Tools) != 2 || body.Count != 2 || body.Total != 2 || body.Tools[0].Descriptor.ToolID == "" {
			t.Fatalf("summary = %+v", body)
		}
		for _, key := range []string{"input_schema", "output_schema", "output_views", "schema_digest"} {
			if strings.Contains(summary.Body.String(), key) {
				t.Fatalf("summary contains %q", key)
			}
		}
		for url, status := range map[string]int{
			path + "&view=summary": http.StatusNotModified, path: http.StatusOK,
			"/tools?workspace_id=ws-owner&view=summary": http.StatusOK,
			path + "&view=other":                        http.StatusBadRequest,
		} {
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
			request.Header.Set("If-None-Match", "W/"+tag)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if response.Code != status || status == http.StatusNotModified && response.Body.Len() != 0 {
				t.Fatalf("%s with validator returned %d %s, want %d", url, response.Code, response.Body, status)
			}
		}
	})

	t.Run("Should isolate the default profile", func(t *testing.T) {
		t.Parallel()
		registry, engine := newProfileScopedToolCoreEngine(t)

		response := performRequest(t, engine, http.MethodGet, "/tools?workspace_id=ws-owner", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("default scope status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body)
		}
		var payload contract.ToolsResponse
		decodeToolJSON(t, response.Body.Bytes(), &payload)
		if got := len(payload.Tools); got != 0 {
			t.Fatalf("default scope tool count = %d, want 0", got)
		}
		if scope := registry.lastList(); scope.ProfileID != store.DefaultProfileID {
			t.Fatalf("default scope profile = %q, want %q", scope.ProfileID, store.DefaultProfileID)
		}
	})

	t.Run("Should isolate a peer workspace", func(t *testing.T) {
		t.Parallel()
		registry, engine := newProfileScopedToolCoreEngine(t)

		response := performRequest(
			t,
			engine,
			http.MethodGet,
			"/tools?profile=marketing&workspace_id=ws-peer",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("peer scope status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body)
		}
		var payload contract.ToolsResponse
		decodeToolJSON(t, response.Body.Bytes(), &payload)
		if got := len(payload.Tools); got != 0 {
			t.Fatalf("peer scope tool count = %d, want 0", got)
		}
		if scope := registry.lastList(); scope.ProfileID != "profile-marketing" || scope.WorkspaceID != "ws-peer" {
			t.Fatalf("peer scope = %#v, want selected profile and peer workspace", scope)
		}
	})

	t.Run("Should reject an all-profile tool projection", func(t *testing.T) {
		t.Parallel()
		_, engine := newProfileScopedToolCoreEngine(t)

		response := performRequest(t, engine, http.MethodGet, "/tools?all_profiles=true", nil)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("all-profile status = %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body)
		}
		if !strings.Contains(response.Body.String(), "tools require exactly one profile") {
			t.Fatalf("all-profile body = %s, want profile selection error", response.Body)
		}
	})

	t.Run("Should preserve the selected profile across operator tool paths", func(t *testing.T) {
		t.Parallel()
		registry, engine := newProfileScopedToolCoreEngine(t)

		search := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/search?profile=marketing",
			[]byte(`{"query":"skill","workspace_id":"ws-owner"}`),
		)
		if search.Code != http.StatusOK {
			t.Fatalf("search status = %d, want %d; body=%s", search.Code, http.StatusOK, search.Body)
		}
		searchScope, _ := registry.lastSearch()
		if searchScope.ProfileID != "profile-marketing" || searchScope.WorkspaceID != "ws-owner" {
			t.Fatalf("search scope = %#v, want selected profile and workspace", searchScope)
		}

		get := performRequest(
			t,
			engine,
			http.MethodGet,
			"/tools/compozy__skill_view?profile=marketing&workspace_id=ws-owner",
			nil,
		)
		if get.Code != http.StatusOK {
			t.Fatalf("get status = %d, want %d; body=%s", get.Code, http.StatusOK, get.Body)
		}
		if scope := registry.lastGet(); scope.ProfileID != "profile-marketing" || scope.WorkspaceID != "ws-owner" {
			t.Fatalf("get scope = %#v, want selected profile and workspace", scope)
		}

		approval := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/compozy__skill_view/approvals?profile=marketing",
			[]byte(`{"session_id":"sess-1","workspace_id":"ws-owner","input":{"message":"hello"}}`),
		)
		if approval.Code != http.StatusCreated {
			t.Fatalf("approval status = %d, want %d; body=%s", approval.Code, http.StatusCreated, approval.Body)
		}
		if scope := registry.lastGet(); scope.ProfileID != "profile-marketing" || scope.WorkspaceID != "ws-owner" {
			t.Fatalf("approval scope = %#v, want selected profile and workspace", scope)
		}

		registry.setCallError(toolspkg.ToolIDSkillView, toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied,
			toolspkg.ToolIDSkillView,
			"peer workspace denied",
			toolspkg.ErrToolDenied,
			toolspkg.ReasonWorkspaceAccessDenied,
		))
		invoke := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/compozy__skill_view/invoke?profile=marketing",
			[]byte(`{"session_id":"sess-1","workspace_id":"ws-peer","input":{"message":"hello"}}`),
		)
		if invoke.Code != http.StatusForbidden {
			t.Fatalf("invoke status = %d, want %d; body=%s", invoke.Code, http.StatusForbidden, invoke.Body)
		}
		callScope, _ := registry.lastCall()
		if callScope.ProfileID != "profile-marketing" || callScope.WorkspaceID != "ws-peer" {
			t.Fatalf("invoke scope = %#v, want selected profile and peer workspace", callScope)
		}

		listToolsets := performRequest(
			t,
			engine,
			http.MethodGet,
			"/toolsets?profile=marketing&workspace_id=ws-owner",
			nil,
		)
		if listToolsets.Code != http.StatusOK {
			t.Fatalf("list toolsets status = %d, want %d; body=%s", listToolsets.Code, http.StatusOK, listToolsets.Body)
		}
		if scope := registry.lastToolsetList(); scope.ProfileID != "profile-marketing" ||
			scope.WorkspaceID != "ws-owner" {
			t.Fatalf("list toolsets scope = %#v, want selected profile and workspace", scope)
		}

		getToolset := performRequest(
			t,
			engine,
			http.MethodGet,
			"/toolsets/compozy__catalog?profile=marketing&workspace_id=ws-owner",
			nil,
		)
		if getToolset.Code != http.StatusOK {
			t.Fatalf("get toolset status = %d, want %d; body=%s", getToolset.Code, http.StatusOK, getToolset.Body)
		}
		if scope := registry.lastToolsetGet(); scope.ProfileID != "profile-marketing" ||
			scope.WorkspaceID != "ws-owner" {
			t.Fatalf("get toolset scope = %#v, want selected profile and workspace", scope)
		}
	})
}

func newProfileScopedToolCoreEngine(t *testing.T) (*apiTestToolRegistry, *gin.Engine) {
	t.Helper()

	registry := newAPITestToolRegistry(t, false)
	registry.restrictListTo("profile-marketing", "ws-owner")
	homePaths, cfg := testutil.NewHomeConfig(t)
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName:      "api-core-test",
		Profiles:           sessionProfileServiceStub{},
		Tools:              registry,
		Toolsets:           registry,
		ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
		HomePaths:          homePaths,
		Config:             cfg,
		Logger:             testutil.DiscardLogger(),
		StartedAt:          time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC),
		Now:                func() time.Time { return time.Date(2026, 9, 4, 12, 0, 1, 0, time.UTC) },
		PollInterval:       time.Millisecond,
		StreamDone:         make(chan struct{}),
		MaskInternalErrors: false,
	})
	return registry, newToolCoreEngine(t, handlers)
}

func TestToolArtifactHandlersPreserveWorkspaceScopeAndExactPages(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, workspaceID, selector, profileID, query string }{
		{"Should page exact bytes through the durable workspace identity", "workspace-durable", "workspace-alias", "", ""},
		{"Should page User artifacts in the selected profile", "", "@user", "profile-marketing", "&profile=marketing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			store, err := toolspkg.OpenFilesystemToolArtifactStore(
				t.Context(),
				t.TempDir(),
				toolspkg.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour},
			)
			if err != nil {
				t.Fatalf("OpenFilesystemToolArtifactStore() error = %v", err)
			}
			content := []byte(`{"version":"compozy.tool-result/v1","tail":"D6-TAIL"}`)
			ref, err := store.Put(t.Context(), workspaceaccess.ScopeTarget(tc.workspaceID, tc.profileID), content)
			if err != nil {
				t.Fatalf("Put() error = %v", err)
			}
			artifactID, err := toolspkg.ParseToolArtifactURI(ref.URI)
			if err != nil {
				t.Fatalf("ParseToolArtifactURI() error = %v", err)
			}

			workspaces := defaultCoreWorkspaceService(testutil.StubWorkspaceService{
				ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					if ref == "workspace-alias" {
						return workspacepkg.ResolvedWorkspace{
							ID:          "registry-workspace",
							WorkspaceID: "workspace-durable",
						}, nil
					}
					return workspacepkg.ResolvedWorkspace{
						ID:          "registry-other",
						WorkspaceID: "workspace-other",
					}, nil
				},
			})
			homePaths, cfg := testutil.NewHomeConfig(t)
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName:      "api-core-test",
				Profiles:           sessionProfileServiceStub{},
				Workspaces:         workspaces,
				ToolArtifacts:      store,
				HomePaths:          homePaths,
				Config:             cfg,
				Logger:             testutil.DiscardLogger(),
				MaskInternalErrors: false,
			})
			engine := newToolCoreEngine(t, handlers)

			response := performRequest(
				t,
				engine,
				http.MethodGet,
				"/workspaces/"+tc.selector+"/tool-artifacts/"+artifactID+"?offset=2&limit=7"+tc.query,
				nil,
			)
			if response.Code != http.StatusOK {
				t.Fatalf("artifact read status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body)
			}
			var page contract.ToolArtifactPageResponse
			decodeToolJSON(t, response.Body.Bytes(), &page)
			decoded, err := base64.StdEncoding.DecodeString(page.DataBase64)
			if err != nil {
				t.Fatalf("DecodeString() error = %v", err)
			}
			if got, want := string(decoded), string(content[2:9]); got != want {
				t.Fatalf("artifact page = %q, want %q", got, want)
			}
			if page.Artifact != ref || page.Offset != 2 || page.Bytes != 7 || page.NextOffset != 9 || page.EOF {
				t.Fatalf("artifact page metadata = %#v, want exact non-terminal page", page)
			}

			foreign := performRequest(
				t,
				engine,
				http.MethodGet,
				"/workspaces/workspace-other/tool-artifacts/"+artifactID,
				nil,
			)
			if foreign.Code != http.StatusNotFound {
				t.Fatalf(
					"foreign artifact status = %d, want %d; body=%s",
					foreign.Code,
					http.StatusNotFound,
					foreign.Body,
				)
			}

			if tc.profileID != "" {
				response := performRequest(
					t,
					engine,
					http.MethodGet,
					"/workspaces/@user/tool-artifacts/"+artifactID,
					nil,
				)
				var payload contract.ToolErrorResponse
				decodeToolJSON(t, response.Body.Bytes(), &payload)
				if response.Code != http.StatusNotFound || payload.Error.Code != toolspkg.ErrorCodeNotFound {
					t.Fatalf("foreign profile = %d/%s, want not found", response.Code, response.Body)
				}
			}

			invalid := performRequest(
				t,
				engine,
				http.MethodGet,
				"/workspaces/"+tc.selector+"/tool-artifacts/"+artifactID+"?limit=65537"+tc.query,
				nil,
			)
			if invalid.Code != http.StatusBadRequest {
				t.Fatalf(
					"invalid artifact status = %d, want %d; body=%s",
					invalid.Code,
					http.StatusBadRequest,
					invalid.Body,
				)
			}
			var invalidPayload contract.ToolErrorResponse
			decodeToolJSON(t, invalid.Body.Bytes(), &invalidPayload)
			if invalidPayload.Error.Code != toolspkg.ErrorCodeInvalidInput {
				t.Fatalf("invalid artifact error = %#v, want invalid_input", invalidPayload.Error)
			}

			beyondEnd := performRequest(
				t,
				engine,
				http.MethodGet,
				"/workspaces/"+tc.selector+"/tool-artifacts/"+artifactID+"?offset=999"+tc.query,
				nil,
			)
			if beyondEnd.Code != http.StatusBadRequest {
				t.Fatalf(
					"beyond-end artifact status = %d, want %d; body=%s",
					beyondEnd.Code,
					http.StatusBadRequest,
					beyondEnd.Body,
				)
			}
			var beyondEndPayload contract.ToolErrorResponse
			decodeToolJSON(t, beyondEnd.Body.Bytes(), &beyondEndPayload)
			if beyondEndPayload.Error.Code != toolspkg.ErrorCodeInvalidInput {
				t.Fatalf("beyond-end artifact error = %#v, want invalid_input", beyondEndPayload.Error)
			}
		})
	}
}

func TestToolErrorResponses(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
	}{
		{"Should redact a quoted Unix path with spaces", `"/private/operator/private project"`},
		{"Should redact an unquoted Unix path with spaces", `/private/operator/private project`},
		{"Should redact an unquoted Windows path with spaces", `C:\Users\operator\private project`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cause := errors.New(
				"workspace: prune missing workspace " + tc.path + ": permission denied token=secret-value",
			)
			mapped := core.NativeToolError(toolspkg.ToolIDWorktreeCreate, cause)
			status := core.StatusForToolError(mapped)
			payload := core.ToolErrorResponseForError(mapped, status, false).Error
			if status != http.StatusBadGateway || payload.Code != toolspkg.ErrorCodeBackendFailed ||
				!strings.Contains(payload.Message, "prune missing workspace") ||
				!strings.Contains(payload.Message, "permission denied") ||
				strings.Contains(payload.Message, "private") || strings.Contains(payload.Message, "project") ||
				strings.Contains(payload.Message, "operator") || strings.Contains(payload.Message, "secret-value") {
				t.Fatalf("unsafe or uninformative error: %#v status=%d", payload, status)
			}
			if !errors.Is(mapped, cause) || !errors.Is(mapped, toolspkg.ErrToolBackendFailed) {
				t.Fatal("backend error identity lost")
			}
		})
	}
	// Invariant: native checkout refusals retain actionable public messages without
	// exposing backend details. Owner: API tool error envelope; canonical suite.
	for _, tc := range []struct {
		code    toolspkg.ErrorCode
		message string
	}{
		{toolspkg.ErrorCodeWorktreeNotFound, "worktree not found"},
		{toolspkg.ErrorCodeWorktreeNotReady, "worktree is not ready"},
		{toolspkg.ErrorCodeWorktreeMissing, "worktree checkout is missing"},
		{toolspkg.ErrorCodeWorktreeOperationInProgress, "worktree operation is in progress"},
		{toolspkg.ErrorCodeWorktreeSessionActive, "worktree has an active session"},
	} {
		t.Run("Should explain "+string(tc.code)+" without backend details", func(t *testing.T) {
			t.Parallel()
			err := toolspkg.NewToolError(tc.code, toolspkg.ToolIDSessionWorktreeBind,
				"private checkout details", errors.New("private checkout details"))
			payload := core.ToolErrorResponseForError(err, core.StatusForToolError(err), true)
			if payload.Error.Code != tc.code || payload.Error.Message != tc.message {
				t.Fatalf("public error=%#v want %s: %s", payload.Error, tc.code, tc.message)
			}
		})
	}
	t.Run("Should preserve native request field errors without masking them", func(t *testing.T) {
		t.Parallel()
		err := toolspkg.NewToolError(toolspkg.ErrorCodeInvalidRequest, toolspkg.ToolIDSubagentStatus,
			"subagent_id is required.", toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)
		if status != http.StatusBadRequest || payload.Error.Code != toolspkg.ErrorCodeInvalidRequest ||
			payload.Error.Message != "subagent_id is required." {
			t.Fatalf("status=%d payload=%#v", status, payload)
		}
	})
	t.Run("Should classify a missing caller session as a session scope denial", func(t *testing.T) {
		t.Parallel()
		err := toolspkg.NewOperatorToolError(
			toolspkg.ErrorCodeDenied,
			toolspkg.ToolIDMonitorList,
			`tool "compozy__monitor_list" requires a session`,
			toolspkg.ErrToolDenied,
			toolspkg.SessionRequiredCause,
			toolspkg.SessionRequiredRecovery,
			toolspkg.ReasonSessionRequired,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true).Error
		if status != http.StatusForbidden || payload.Code != toolspkg.ErrorCodeDenied ||
			payload.Message != "tool requires a session" || payload.Layer != "session_scope" ||
			!slices.Equal(payload.ReasonCodes, []toolspkg.ReasonCode{toolspkg.ReasonSessionRequired}) {
			t.Fatalf("status=%d payload=%#v", status, payload)
		}
		var cause, recovery string
		if unmarshalErr := json.Unmarshal(
			payload.Details[contract.ToolOperatorCauseDetailKey], &cause,
		); unmarshalErr != nil || cause != toolspkg.SessionRequiredCause {
			t.Fatalf("operator cause = %q error=%v", cause, unmarshalErr)
		}
		if unmarshalErr := json.Unmarshal(
			payload.Details[contract.ToolOperatorRecoveryDetailKey], &recovery,
		); unmarshalErr != nil || recovery != toolspkg.SessionRequiredRecovery {
			t.Fatalf("operator recovery = %q error=%v", recovery, unmarshalErr)
		}
	})
	t.Parallel()

	t.Run("Should keep the daemon's message rate limit text with its budget and retry time", func(t *testing.T) {
		t.Parallel()
		message := "Message rate limit reached: 30 messages to session sess-target within 10m0s. " +
			"Retry after 4m0s, and send fewer, milestone-level messages."
		err := toolspkg.NewToolError(toolspkg.ErrorCodeSessionMessageRateLimited, toolspkg.ToolIDSessionPrompt,
			message, errors.New("session message rate limit reached"))
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)
		if status != http.StatusTooManyRequests ||
			payload.Error.Code != toolspkg.ErrorCodeSessionMessageRateLimited || payload.Error.Message != message {
			t.Fatalf("status=%d payload=%#v, want 429 with the budget and retry time", status, payload)
		}
	})

	t.Run(
		"Should map a missing or starting message target instance to 404 and 409 with its message",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				code    toolspkg.ErrorCode
				status  int
				message string
			}{
				{toolspkg.ErrorCodeAgentInstanceNotFound, http.StatusNotFound, "No instance exists for this agent in this scope."},
				{toolspkg.ErrorCodeAgentInstanceStarting, http.StatusConflict, "The instance has no main session yet."},
			} {
				err := toolspkg.NewToolError(
					tc.code,
					toolspkg.ToolIDSessionPrompt,
					tc.message,
					errors.New(string(tc.code)),
				)
				status := core.StatusForToolError(err)
				payload := core.ToolErrorResponseForError(err, status, true)
				if status != tc.status || payload.Error.Code != tc.code || payload.Error.Message != tc.message {
					t.Fatalf("%s: status=%d payload=%#v", tc.code, status, payload)
				}
			}
		},
	)

	t.Run("Should preserve typed terminal details without parsing the message", func(t *testing.T) {
		t.Parallel()

		domainErr := &terminalpkg.Error{
			Code: terminalpkg.ErrorCodeLimitReached, Message: "opaque terminal refusal",
			Current: 8, Max: 10, Path: "/workspace",
			Mode: terminalpkg.ModePTY, Platform: "windows", Err: terminalpkg.ErrLimitReached,
		}
		err := toolspkg.NewToolError(
			toolspkg.ErrorCode(terminalpkg.ErrorCodeLimitReached),
			toolspkg.ToolIDTerminalOpen,
			domainErr.Error(),
			domainErr,
			toolspkg.ReasonCode(terminalpkg.ErrorCodeLimitReached),
		)
		payload := core.ToolErrorResponseForError(err, http.StatusConflict, true)
		want := map[string]string{
			"current": "8", "max": "10",
			"path": `"/workspace"`, "mode": `"pty"`, "platform": `"windows"`,
		}
		for key, value := range want {
			if got := string(payload.Error.Details[key]); got != value {
				t.Fatalf("terminal tool detail %q = %q, want %q", key, got, value)
			}
		}
	})

	t.Run("Should report an unknown agent of a tool scope as missing", func(t *testing.T) {
		t.Parallel()

		for _, cause := range []error{workspacepkg.ErrAgentNotAvailable, compozyconfig.ErrAgentDefinitionNotFound} {
			err := fmt.Errorf("resolve tool policy: %w: ghost", cause)
			status := core.StatusForToolError(err)
			payload := core.ToolErrorResponseForError(err, status, true)

			if status != http.StatusNotFound || payload.Error.Code != toolspkg.ErrorCodeAgentNotFound ||
				!strings.Contains(payload.Error.Message, "compozy agent list") {
				t.Fatalf("unknown agent payload = %#v status=%d, want an actionable 404", payload.Error, status)
			}
		}
	})

	t.Run("Should describe a missing config path without reporting the tool missing", func(t *testing.T) {
		t.Parallel()

		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeNotFound,
			toolspkg.ToolIDConfigGet,
			`config path "loops.inputs.extension-probe.preference" not found`,
			toolspkg.ErrToolNotFound,
			toolspkg.ReasonConfigPathNotFound,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)

		if status != http.StatusNotFound ||
			payload.Error.Code != toolspkg.ErrorCodeNotFound ||
			payload.Error.ToolID != toolspkg.ToolIDConfigGet ||
			payload.Error.Message != "config path not found" ||
			!slices.Equal(payload.Error.ReasonCodes, []toolspkg.ReasonCode{toolspkg.ReasonConfigPathNotFound}) {
			t.Fatalf("missing config payload = %#v status=%d, want reason-aware 404", payload.Error, status)
		}
		if strings.Contains(payload.Error.Message, "tool not found") {
			t.Fatalf("missing config message = %q, must not identify the tool as missing", payload.Error.Message)
		}
	})

	t.Run("Should describe a missing skill resource without reporting the tool missing", func(t *testing.T) {
		t.Parallel()

		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeNotFound,
			toolspkg.ToolIDSkillView,
			`skill resource "references/terminal.md" not found`,
			toolspkg.ErrToolNotFound,
			toolspkg.ReasonSkillResourceNotFound,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)

		if status != http.StatusNotFound ||
			payload.Error.Code != toolspkg.ErrorCodeNotFound ||
			payload.Error.ToolID != toolspkg.ToolIDSkillView ||
			payload.Error.Message != "skill resource not found" ||
			!slices.Equal(
				payload.Error.ReasonCodes,
				[]toolspkg.ReasonCode{toolspkg.ReasonSkillResourceNotFound},
			) {
			t.Fatalf("missing skill resource payload = %#v status=%d, want reason-aware 404", payload.Error, status)
		}
		if strings.Contains(payload.Error.Message, "tool not found") {
			t.Fatalf(
				"missing skill resource message = %q, must not identify the tool as missing",
				payload.Error.Message,
			)
		}
	})

	t.Run("Should describe malformed skill frontmatter as an invalid definition", func(t *testing.T) {
		t.Parallel()

		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			toolspkg.ToolIDSkillView,
			"internal parser detail",
			toolspkg.ErrToolInvalidInput,
			toolspkg.ReasonSkillDefinitionInvalid,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)

		if status != http.StatusBadRequest ||
			payload.Error.Message != "skill definition is invalid" ||
			!slices.Equal(
				payload.Error.ReasonCodes,
				[]toolspkg.ReasonCode{toolspkg.ReasonSkillDefinitionInvalid},
			) {
			t.Fatalf("invalid skill definition payload = %#v status=%d, want reason-aware 400", payload.Error, status)
		}
	})

	t.Run("Should let the error code control the message before a mismatched reason", func(t *testing.T) {
		t.Parallel()

		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeBackendFailed,
			toolspkg.ToolIDConfigGet,
			"backend failed",
			toolspkg.ErrToolBackendFailed,
			toolspkg.ReasonConfigPathNotFound,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, false)

		if status != http.StatusBadGateway || payload.Error.Message != "tool backend failed" {
			t.Fatalf(
				"mismatched reason payload = %#v status=%d, want code-specific backend failure",
				payload.Error,
				status,
			)
		}
	})

	t.Run("Should sanitize cross workspace denial details", func(t *testing.T) {
		t.Parallel()

		const secret = "provider-token=workspace-secret"
		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied,
			toolspkg.ToolIDWorkspaceInfo,
			"workspace info denied: "+secret,
			toolspkg.ErrToolDenied,
			toolspkg.ReasonWorkspaceAccessDenied,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)
		if status != http.StatusForbidden ||
			payload.Error.Message != "tool invocation denied" ||
			!slices.Contains(payload.Error.ReasonCodes, toolspkg.ReasonWorkspaceAccessDenied) {
			t.Fatalf("workspace denial payload = %#v, want canonical message and reason", payload.Error)
		}
		encoded, encodeErr := json.Marshal(payload)
		if encodeErr != nil {
			t.Fatalf("json.Marshal() error = %v", encodeErr)
		}
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("workspace denial leaked internal detail: %s", encoded)
		}
	})

	t.Run("Should return HTTP 422 for reserved agent names", func(t *testing.T) {
		t.Parallel()

		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeAgentNameReserved,
			toolspkg.ToolIDAgentCreate,
			"agent name is reserved",
			toolspkg.ErrToolInvalidInput,
			toolspkg.ReasonSchemaInvalid,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)

		if status != http.StatusUnprocessableEntity {
			t.Fatalf("tool error status = %d, want %d", status, http.StatusUnprocessableEntity)
		}
		if payload.Error.Code != toolspkg.ErrorCodeAgentNameReserved {
			t.Fatalf("tool error code = %q, want %q", payload.Error.Code, toolspkg.ErrorCodeAgentNameReserved)
		}
	})

	t.Run("Should return HTTP 507 with the safe partial result", func(t *testing.T) {
		t.Parallel()

		partial := toolspkg.ToolResult{
			Content: []toolspkg.ToolContent{{Type: "text", Text: "bounded preview"}},
		}
		err := toolspkg.NewToolError(
			toolspkg.ErrorCodeResultPersistenceFailed,
			toolspkg.ToolIDSkillView,
			"internal persistence detail compozy_claim_secret",
			toolspkg.ErrToolResultPersistence,
		).WithPartialResult(partial)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)

		if status != http.StatusInsufficientStorage {
			t.Fatalf("tool error status = %d, want %d", status, http.StatusInsufficientStorage)
		}
		if payload.Error.Code != toolspkg.ErrorCodeResultPersistenceFailed ||
			payload.Error.Message != "tool result could not be retained" ||
			payload.Error.PartialResult == nil ||
			len(payload.Error.PartialResult.Content) != 1 ||
			payload.Error.PartialResult.Content[0].Type != "text" ||
			payload.Error.PartialResult.Content[0].Text != "bounded preview" {
			t.Fatalf("tool partial error payload = %#v, want safe 507 partial result", payload.Error)
		}
		encoded, encodeErr := json.Marshal(payload)
		if encodeErr != nil {
			t.Fatalf("json.Marshal() error = %v", encodeErr)
		}
		if strings.Contains(string(encoded), "compozy_claim_secret") {
			t.Fatalf("tool partial error leaked internal detail: %s", encoded)
		}
	})

	t.Run("Should expose only explicitly authored operator remediation", func(t *testing.T) {
		t.Parallel()

		err := toolspkg.NewOperatorToolError(
			toolspkg.ErrorCodeUnavailable,
			toolspkg.ToolIDExtensionsInstall,
			"internal dependency detail token=super-secret",
			toolspkg.ErrToolUnavailable,
			"Git is too old",
			"Install Git 2.37 or newer. Run `git --version`.",
			toolspkg.ReasonExtensionGitVersionUnsupported,
		)
		status := core.StatusForToolError(err)
		payload := core.ToolErrorResponseForError(err, status, true)

		if status != http.StatusUnprocessableEntity || payload.Error.Message != "tool unavailable" {
			t.Fatalf("operator failure status/payload = %d/%#v", status, payload.Error)
		}
		cause := string(payload.Error.Details[contract.ToolOperatorCauseDetailKey])
		recovery := string(payload.Error.Details[contract.ToolOperatorRecoveryDetailKey])
		if cause != `"Git is too old"` ||
			!strings.Contains(recovery, "Git 2.37 or newer") ||
			!strings.Contains(recovery, "git --version") {
			t.Fatalf("operator failure details = %#v, want authored remediation", payload.Error.Details)
		}
		encoded, encodeErr := json.Marshal(payload)
		if encodeErr != nil {
			t.Fatalf("json.Marshal() error = %v", encodeErr)
		}
		if strings.Contains(string(encoded), "super-secret") {
			t.Fatalf("operator failure leaked internal detail: %s", encoded)
		}
	})
}

func TestToolApprovalHandlersMintAndConsumeSingleUseTokens(t *testing.T) {
	t.Parallel()

	t.Run("Should mint and consume single-use tokens", func(t *testing.T) {
		t.Parallel()

		approvals := toolspkg.NewApprovalTokenStore(
			time.Minute,
			toolspkg.WithApprovalTokenClock(func() time.Time {
				return time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
			}),
		)
		registry := newAPITestToolRegistry(t, true, approvals)
		homePaths, cfg := testutil.NewHomeConfig(t)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "api-core-test",
			Profiles:      sessionProfileServiceStub{},
			Sessions:      &testutil.StubSessionManager{},
			Observer:      testutil.StubObserver{},
			Workspaces:    testutil.StubWorkspaceService{},
			Tools:         registry,
			Toolsets:      registry,
			ToolApprovals: approvals,
			HomePaths:     homePaths,
			Config:        cfg,
			Logger:        testutil.DiscardLogger(),
			StartedAt:     time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
			Now:           func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
			PollInterval:  time.Millisecond,
			StreamDone:    make(chan struct{}),
		})
		engine := newToolCoreEngine(t, handlers)

		missingTokenResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/invoke?profile=marketing",
			[]byte(`{"session_id":"sess-1","workspace_id":"ws-1","input":{"message":"hello"}}`),
		)
		if missingTokenResp.Code != http.StatusAccepted {
			t.Fatalf(
				"missing token status = %d, want %d; body=%s",
				missingTokenResp.Code,
				http.StatusAccepted,
				missingTokenResp.Body.String(),
			)
		}
		var missingToken contract.ToolErrorResponse
		decodeToolJSON(t, missingTokenResp.Body.Bytes(), &missingToken)
		if missingToken.Error.Code != toolspkg.ErrorCodeApprovalRequired ||
			!containsReason(missingToken.Error.ReasonCodes, toolspkg.ReasonApprovalTokenMissing) {
			t.Fatalf("missing token error = %#v, want approval token missing", missingToken.Error)
		}
		if registry.callCount("ext__ask_tool") != 0 {
			t.Fatal("approval-required tool executed without token")
		}

		conflictResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/approvals?profile=marketing&session_id=sess-query",
			[]byte(`{"session_id":"sess-body","workspace_id":"ws-1","input":{"message":"hello"}}`),
		)
		if conflictResp.Code != http.StatusBadRequest {
			t.Fatalf(
				"approval scope conflict status = %d, want %d; body=%s",
				conflictResp.Code,
				http.StatusBadRequest,
				conflictResp.Body.String(),
			)
		}
		var conflict contract.ToolErrorResponse
		decodeToolJSON(t, conflictResp.Body.Bytes(), &conflict)
		if !containsReason(conflict.Error.ReasonCodes, toolspkg.ReasonApprovalTokenMismatch) {
			t.Fatalf("approval scope conflict error = %#v, want token mismatch reason", conflict.Error)
		}

		approvalResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/approvals?profile=marketing",
			[]byte(`{"session_id":"sess-1","workspace_id":"ws-1","input":{"message":"hello"}}`),
		)
		if approvalResp.Code != http.StatusCreated {
			t.Fatalf(
				"approval status = %d, want %d; body=%s",
				approvalResp.Code,
				http.StatusCreated,
				approvalResp.Body.String(),
			)
		}
		var approval contract.ToolApprovalResponse
		decodeToolJSON(t, approvalResp.Body.Bytes(), &approval)
		if approval.Approval.ApprovalToken == "" || approval.Approval.InputDigest == "" {
			t.Fatalf("approval response = %#v, want token and digest", approval)
		}

		body := []byte(`{"session_id":"sess-1","workspace_id":"ws-1","approval_token":"` +
			approval.Approval.ApprovalToken + `","input":{"message":"hello"}}`)
		workspaceMismatchBody := []byte(`{"session_id":"sess-1","workspace_id":"ws-2","approval_token":"` +
			approval.Approval.ApprovalToken + `","input":{"message":"hello"}}`)
		workspaceMismatchResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/invoke?profile=marketing",
			workspaceMismatchBody,
		)
		assertToolApprovalRejection(t, workspaceMismatchResp, toolspkg.ReasonApprovalTokenMismatch)

		crossProfileResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/invoke?profile=default",
			body,
		)
		assertToolApprovalRejection(t, crossProfileResp, toolspkg.ReasonApprovalTokenMismatch)
		if registry.callCount("ext__ask_tool") != 0 {
			t.Fatal("mismatched Workspace or Profile executed the approval-required tool")
		}

		invokeResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/invoke?profile=marketing",
			body,
		)
		if invokeResp.Code != http.StatusOK {
			t.Fatalf("invoke status = %d, want %d; body=%s", invokeResp.Code, http.StatusOK, invokeResp.Body.String())
		}
		var invokePayload contract.ToolInvokeResponse
		decodeToolJSON(t, invokeResp.Body.Bytes(), &invokePayload)
		if invokePayload.ToolID != "ext__ask_tool" || invokePayload.Status != "completed" {
			t.Fatalf("invoke payload = %#v, want completed ext__ask_tool", invokePayload)
		}
		if registry.callCount("ext__ask_tool") != 1 {
			t.Fatalf("registry call count = %d, want 1", registry.callCount("ext__ask_tool"))
		}

		replayResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/invoke?profile=default",
			body,
		)
		assertToolApprovalRejection(t, replayResp, toolspkg.ReasonApprovalTokenReplayed)
		if registry.callCount("ext__ask_tool") != 1 {
			t.Fatalf("registry call count after replay = %d, want 1", registry.callCount("ext__ask_tool"))
		}
	})
}

func assertToolApprovalRejection(t *testing.T, response *httptest.ResponseRecorder, reason toolspkg.ReasonCode) {
	t.Helper()
	if response.Code != http.StatusForbidden {
		t.Fatalf("approval rejection status = %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body)
	}
	var payload contract.ToolErrorResponse
	decodeToolJSON(t, response.Body.Bytes(), &payload)
	if !containsReason(payload.Error.ReasonCodes, reason) {
		t.Fatalf("approval rejection = %#v, want reason %q", payload.Error, reason)
	}
}

func TestToolHandlersPropagateScopeDefaultsAndSanitizeErrors(t *testing.T) {
	t.Parallel()

	t.Run("Should propagate query scope defaults into invoke requests", func(t *testing.T) {
		t.Parallel()

		registry := newAPITestToolRegistry(t, false)
		homePaths, cfg := testutil.NewHomeConfig(t)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			Sessions:           &testutil.StubSessionManager{},
			Observer:           testutil.StubObserver{},
			Workspaces:         testutil.StubWorkspaceService{},
			Tools:              registry,
			Toolsets:           registry,
			ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
			HomePaths:          homePaths,
			Config:             cfg,
			Logger:             testutil.DiscardLogger(),
			StartedAt:          time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
			Now:                func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
			PollInterval:       time.Millisecond,
			StreamDone:         make(chan struct{}),
			MaskInternalErrors: false,
		})
		engine := newToolCoreEngine(t, handlers)

		resp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/compozy__skill_view/invoke?session_id=sess-query&workspace_id=ws-query&agent_name=coder",
			[]byte(`{"input":{"message":"hello"}}`),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("invoke status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var invokePayload contract.ToolInvokeResponse
		decodeToolJSON(t, resp.Body.Bytes(), &invokePayload)
		if invokePayload.ToolID != toolspkg.ToolIDSkillView || invokePayload.Status != "completed" {
			t.Fatalf("invoke payload = %#v, want completed skill_view", invokePayload)
		}
		scope, call := registry.lastCall()
		if scope.SessionID != "sess-query" || scope.WorkspaceID != "ws-query" || scope.AgentName != "coder" {
			t.Fatalf("call scope = %#v, want query defaults", scope)
		}
		if call.SessionID != "sess-query" || call.WorkspaceID != "ws-query" || call.AgentName != "coder" {
			t.Fatalf("call request = %#v, want normalized scope values", call)
		}

		resp = performRequest(
			t, engine, http.MethodPost,
			"/tools/compozy__tool_call/invoke?session_id=sess-query&workspace_id=ws-query&agent_name=coder",
			[]byte(`{"input":{"tool_id":"compozy__skill_view","arguments":{"message":"hello"}}}`),
		)
		routedScope, routed := registry.lastCall()
		if resp.Code != http.StatusOK || routed.ToolID != call.ToolID || routed.RoutedBy != toolspkg.ToolIDToolCall ||
			!bytes.Equal(routed.Input, call.Input) || routedScope.SessionID != scope.SessionID ||
			routedScope.WorkspaceID != scope.WorkspaceID || routedScope.AgentName != scope.AgentName {
			t.Fatalf("routed status = %d, target = %q, scope = %#v", resp.Code, routed.ToolID, routedScope)
		}
	})

	t.Run("Should return safe tool error messages", func(t *testing.T) {
		t.Parallel()

		registry := newAPITestToolRegistry(t, true)
		homePaths, cfg := testutil.NewHomeConfig(t)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			Sessions:           &testutil.StubSessionManager{},
			Observer:           testutil.StubObserver{},
			Workspaces:         testutil.StubWorkspaceService{},
			Tools:              registry,
			Toolsets:           registry,
			ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
			HomePaths:          homePaths,
			Config:             cfg,
			Logger:             testutil.DiscardLogger(),
			StartedAt:          time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
			Now:                func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
			PollInterval:       time.Millisecond,
			StreamDone:         make(chan struct{}),
			MaskInternalErrors: false,
		})
		engine := newToolCoreEngine(t, handlers)

		resp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/tools/ext__ask_tool/invoke",
			[]byte(`{"session_id":"sess-1","workspace_id":"ws-1","input":{"token":"compozy_claim_secret"}}`),
		)
		if resp.Code != http.StatusAccepted {
			t.Fatalf("invoke status = %d, want %d; body=%s", resp.Code, http.StatusAccepted, resp.Body.String())
		}
		var payload contract.ToolErrorResponse
		decodeToolJSON(t, resp.Body.Bytes(), &payload)
		if payload.Error.Message != "tool approval required" {
			t.Fatalf("tool error message = %q, want safe approval message", payload.Error.Message)
		}
		if strings.Contains(resp.Body.String(), "compozy_claim_secret") ||
			strings.Contains(resp.Body.String(), "tool approval token is required") {
			t.Fatalf("tool error leaked raw backend detail: %s", resp.Body.String())
		}
	})

	t.Run("Should expose provider model input errors as safe 422 payloads", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			code    toolspkg.ErrorCode
			message string
		}{
			{
				name:    "Should expose model_not_found",
				code:    toolspkg.ErrorCodeModelNotFound,
				message: "provider model not found",
			},
			{
				name:    "Should expose reasoning_effort_unsupported",
				code:    toolspkg.ErrorCodeReasoningEffortUnsupported,
				message: "reasoning effort unsupported",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				registry := newAPITestToolRegistry(t, false)
				registry.setCallError(
					toolspkg.ToolIDSkillView,
					toolspkg.NewToolError(
						tc.code,
						toolspkg.ToolIDSkillView,
						"internal provider model detail compozy_claim_secret",
						toolspkg.ErrToolInvalidInput,
					),
				)
				homePaths, cfg := testutil.NewHomeConfig(t)
				handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
					TransportName:      "api-core-test",
					Sessions:           &testutil.StubSessionManager{},
					Observer:           testutil.StubObserver{},
					Workspaces:         testutil.StubWorkspaceService{},
					Tools:              registry,
					Toolsets:           registry,
					ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
					HomePaths:          homePaths,
					Config:             cfg,
					Logger:             testutil.DiscardLogger(),
					StartedAt:          time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
					Now:                func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
					PollInterval:       time.Millisecond,
					StreamDone:         make(chan struct{}),
					MaskInternalErrors: false,
				})
				resp := performRequest(
					t,
					newToolCoreEngine(t, handlers),
					http.MethodPost,
					"/tools/compozy__skill_view/invoke",
					[]byte(`{"input":{"name":"test"}}`),
				)
				if got, want := resp.Code, http.StatusUnprocessableEntity; got != want {
					t.Fatalf("invoke status = %d, want %d; body=%s", got, want, resp.Body.String())
				}
				var payload contract.ToolErrorResponse
				decodeToolJSON(t, resp.Body.Bytes(), &payload)
				if payload.Error.Code != tc.code || payload.Error.Message != tc.message {
					t.Fatalf("tool error payload = %#v, want %s/%q", payload, tc.code, tc.message)
				}
				if strings.Contains(resp.Body.String(), "compozy_claim_secret") {
					t.Fatalf("tool error leaked raw provider model detail: %s", resp.Body.String())
				}
			})
		}
	})
}

// Invariant: the invoke route opens a tool with operator visibility to a person and never to an agent.
// Owner: tool invoke route. Suite: this file.
func TestInvokeToolWithOperatorVisibility(t *testing.T) {
	t.Parallel()
	const operatorTool = toolspkg.ToolID("compozy__operator_diag")
	for _, tc := range []struct {
		name    string
		tool    toolspkg.ToolID
		headers map[string]string
		app     bool
		status  int
	}{
		{name: "Should call the tool for a person", status: http.StatusOK},
		{
			name:   "Should deny the tool to agent credentials",
			status: http.StatusForbidden,
			headers: map[string]string{
				agentidentity.HeaderSessionID: "sess-1",
				agentidentity.HeaderAgent:     "coder",
			},
		},
		{name: "Should deny the tool to an app token", app: true, status: http.StatusForbidden},
		{
			name:    "Should deny the tool to the shell of an agent",
			status:  http.StatusForbidden,
			headers: map[string]string{agentidentity.HeaderShellSession: "sess-1"},
		},
		{
			// The ended session proves that the header binds no identity: agent credentials fail here.
			name:    "Should keep another tool open to the shell of an ended session",
			tool:    toolspkg.ToolIDSkillView,
			status:  http.StatusOK,
			headers: map[string]string{agentidentity.HeaderShellSession: "sess-ended"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			toolID := cmp.Or(tc.tool, operatorTool)
			registry := newAPITestToolRegistry(t, false)
			homePaths, cfg := testutil.NewHomeConfig(t)
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName: "api-core-test",
				Sessions: &testutil.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						if id != "sess-1" {
							return nil, session.ErrSessionNotFound
						}
						return &session.Info{
							ID: "sess-1", AgentName: "coder", ProfileID: store.DefaultProfileID,
							WorkspaceID: "ws-workspace", State: session.StateActive,
						}, nil
					},
				},
				Observer:      testutil.StubObserver{},
				Workspaces:    defaultCoreWorkspaceService(testutil.StubWorkspaceService{}),
				Tools:         registry,
				Toolsets:      registry,
				ToolApprovals: toolspkg.NewApprovalTokenStore(time.Minute),
				HomePaths:     homePaths,
				Config:        cfg,
				Logger:        testutil.DiscardLogger(),
				PollInterval:  time.Millisecond,
				StreamDone:    make(chan struct{}),
			})
			var engine http.Handler = newToolCoreEngine(t, handlers)
			if tc.app {
				next := engine
				engine = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					next.ServeHTTP(w, r.WithContext(core.ContextWithAppToken(r.Context(), apptoken.Token{ID: "app-1"})))
				})
			}
			response := testutil.PerformRequestWithHeaders(
				t,
				engine,
				http.MethodPost,
				"/tools/"+toolID.String()+"/invoke",
				[]byte(`{"input":{}}`),
				tc.headers,
			)
			if response.Code != tc.status {
				t.Fatalf("invoke status = %d, want %d; body=%s", response.Code, tc.status, response.Body)
			}
			if tc.status == http.StatusOK {
				if registry.callCount(toolID) != 1 {
					t.Fatal("the call did not reach the tool")
				}
				// The daemon lowers the permission level of the call to the level of this session.
				want := tc.headers[agentidentity.HeaderShellSession]
				if got := registry.lastCallScope.ShellSessionID; got != want {
					t.Fatalf("shell session of the call = %q, want %q", got, want)
				}
				return
			}
			var payload contract.ToolErrorResponse
			decodeToolJSON(t, response.Body.Bytes(), &payload)
			if payload.Error.Code != toolspkg.ErrorCodeDenied ||
				!containsReason(payload.Error.ReasonCodes, toolspkg.ReasonVisibilityDenied) ||
				registry.callCount(toolID) != 0 {
				t.Fatalf("invoke denial = %#v", payload)
			}
		})
	}
}

// Invariant: only the operator mints a single-use approval; an agent session cannot approve its own call.
// Owner: tool approval route. Suite: this file.
func TestCreateToolApprovalBelongsToTheOperator(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		headers map[string]string
		status  int
		reason  toolspkg.ReasonCode
		message string
	}{
		{name: "Should mint a token for a person", status: http.StatusCreated},
		{
			name:    "Should refuse the shell of an agent session",
			headers: map[string]string{agentidentity.HeaderShellSession: "sess-1"},
			status:  http.StatusForbidden, reason: toolspkg.ReasonApprovalSelfDenied,
		},
		{
			name: "Should refuse agent credentials",
			headers: map[string]string{
				agentidentity.HeaderSessionID: "sess-1", agentidentity.HeaderAgent: "coder",
			},
			status: http.StatusForbidden, reason: toolspkg.ReasonApprovalSelfDenied,
		},
		{
			name:    "Should explain an ended session to a person",
			headers: map[string]string{agentidentity.HeaderShellSession: "sess-ended"},
			status:  http.StatusUnauthorized, message: "clear COMPOZY_SESSION_ID and COMPOZY_AGENT",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := newAPITestToolRegistry(t, false)
			homePaths, cfg := testutil.NewHomeConfig(t)
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName: "api-core-test",
				Sessions: &testutil.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						if id != "sess-1" {
							return nil, session.ErrSessionNotFound
						}
						return &session.Info{
							ID: "sess-1", AgentName: "coder", ProfileID: store.DefaultProfileID,
							WorkspaceID: "ws-workspace", State: session.StateActive,
							EffectivePermissions: string(toolspkg.PermissionModeApproveAll),
						}, nil
					},
				},
				Observer:      testutil.StubObserver{},
				Workspaces:    defaultCoreWorkspaceService(testutil.StubWorkspaceService{}),
				Tools:         registry,
				Toolsets:      registry,
				ToolApprovals: toolspkg.NewApprovalTokenStore(time.Minute),
				HomePaths:     homePaths,
				Config:        cfg,
				Logger:        testutil.DiscardLogger(),
				PollInterval:  time.Millisecond,
				StreamDone:    make(chan struct{}),
			})
			response := testutil.PerformRequestWithHeaders(
				t,
				newToolCoreEngine(t, handlers),
				http.MethodPost,
				"/tools/"+toolspkg.ToolIDSkillView.String()+"/approvals",
				[]byte(`{"session_id":"sess-1","workspace_id":"ws-1","input":{"name":"review"}}`),
				tc.headers,
			)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.message) {
				t.Fatalf("approval = %d %s, want %d", response.Code, response.Body, tc.status)
			}
			if minted := strings.Contains(response.Body.String(), "approval_token"); minted != (tc.reason == "" &&
				tc.message == "") {
				t.Fatalf("approval body = %s", response.Body)
			}
			if tc.reason == "" {
				return
			}
			var payload contract.ToolErrorResponse
			decodeToolJSON(t, response.Body.Bytes(), &payload)
			if payload.Error.Code != toolspkg.ErrorCodeDenied || !containsReason(payload.Error.ReasonCodes, tc.reason) {
				t.Fatalf("approval denial = %#v", payload)
			}
		})
	}
}

func TestSessionToolHandlersUseResolvedRouteScope(t *testing.T) {
	t.Parallel()

	t.Run("Should use resolved workspace identity for session-scoped tool projections", func(t *testing.T) {
		t.Parallel()

		registry := newAPITestToolRegistry(t, false)
		homePaths, cfg := testutil.NewHomeConfig(t)
		workspaces := defaultCoreWorkspaceService(testutil.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				switch ref {
				case "ws-alias", "ws-stable":
					return workspacepkg.ResolvedWorkspace{
						ID:          "ws-registry",
						RootDir:     "/workspace",
						Name:        "alias",
						WorkspaceID: "ws-stable",
					}, nil
				default:
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
			},
		})
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			Sessions:           testSessionManager("ws-registry", "sess-1"),
			Observer:           testutil.StubObserver{},
			Workspaces:         workspaces,
			Tools:              registry,
			Toolsets:           registry,
			ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
			HomePaths:          homePaths,
			Config:             cfg,
			Logger:             testutil.DiscardLogger(),
			StartedAt:          time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
			Now:                func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
			PollInterval:       time.Millisecond,
			StreamDone:         make(chan struct{}),
			MaskInternalErrors: false,
		})
		engine := newToolCoreEngine(t, handlers)

		listResp := performRequest(t, engine, http.MethodGet, "/workspaces/ws-alias/sessions/sess-1/tools", nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf("session list status = %d, want %d; body=%s", listResp.Code, http.StatusOK, listResp.Body.String())
		}
		listScope := registry.lastList()
		if listScope.WorkspaceID != "ws-stable" || listScope.SessionID != "sess-1" {
			t.Fatalf("list scope = %#v, want resolved stable workspace and route session", listScope)
		}

		searchResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/workspaces/ws-alias/sessions/sess-1/tools/search",
			[]byte(`{"query":"skill","limit":1,"workspace_id":"ws-stable","session_id":"sess-1"}`),
		)
		if searchResp.Code != http.StatusOK {
			t.Fatalf(
				"session search status = %d, want %d; body=%s",
				searchResp.Code,
				http.StatusOK,
				searchResp.Body.String(),
			)
		}
		searchScope, _ := registry.lastSearch()
		if searchScope.WorkspaceID != "ws-stable" || searchScope.SessionID != "sess-1" {
			t.Fatalf("search scope = %#v, want resolved stable workspace and route session", searchScope)
		}

		mismatchResp := performRequest(
			t,
			engine,
			http.MethodPost,
			"/workspaces/ws-alias/sessions/sess-1/tools/search",
			[]byte(`{"query":"skill","workspace_id":"ws-alias","session_id":"sess-1"}`),
		)
		if mismatchResp.Code != http.StatusBadRequest {
			t.Fatalf(
				"mismatch status = %d, want %d; body=%s",
				mismatchResp.Code,
				http.StatusBadRequest,
				mismatchResp.Body.String(),
			)
		}
		if !strings.Contains(mismatchResp.Body.String(), "workspace_id does not match path") {
			t.Fatalf("mismatch body = %s, want workspace mismatch error", mismatchResp.Body.String())
		}
	})

	t.Run("Should reject empty session route identifiers deterministically", func(t *testing.T) {
		t.Parallel()

		registry := newAPITestToolRegistry(t, false)
		homePaths, cfg := testutil.NewHomeConfig(t)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			Sessions:           testSessionManager("ws-workspace", "sess-1"),
			Observer:           testutil.StubObserver{},
			Workspaces:         defaultCoreWorkspaceService(testutil.StubWorkspaceService{}),
			Tools:              registry,
			Toolsets:           registry,
			ToolApprovals:      toolspkg.NewApprovalTokenStore(time.Minute),
			HomePaths:          homePaths,
			Config:             cfg,
			Logger:             testutil.DiscardLogger(),
			StartedAt:          time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC),
			Now:                func() time.Time { return time.Date(2026, 4, 29, 12, 0, 1, 0, time.UTC) },
			PollInterval:       time.Millisecond,
			StreamDone:         make(chan struct{}),
			MaskInternalErrors: false,
		})
		engine := newToolCoreEngine(t, handlers)

		resp := performRequest(t, engine, http.MethodGet, "/workspaces/ws-workspace/sessions/%20/tools", nil)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf(
				"empty session status = %d, want %d; body=%s",
				resp.Code,
				http.StatusBadRequest,
				resp.Body.String(),
			)
		}
		if !strings.Contains(resp.Body.String(), "session_id path is required") {
			t.Fatalf("empty session body = %s, want session_id path error", resp.Body.String())
		}
	})
}

func newToolCoreEngine(t *testing.T, handlers *core.BaseHandlers) *gin.Engine {
	t.Helper()
	engine := gin.New()
	engine.GET("/tools", handlers.ListTools)
	engine.POST("/tools/search", handlers.SearchTools)
	engine.GET("/tools/:id", handlers.GetTool)
	engine.POST("/tools/:id/approvals", handlers.CreateToolApproval)
	engine.POST("/tools/:id/invoke", handlers.InvokeTool)
	engine.GET("/workspaces/:workspace_id/sessions/:session_id/tools", handlers.ListSessionTools)
	engine.POST("/workspaces/:workspace_id/sessions/:session_id/tools/search", handlers.SearchSessionTools)
	engine.GET("/workspaces/:workspace_id/tool-artifacts/:artifact_id", handlers.ReadToolArtifact)
	engine.GET("/toolsets", handlers.ListToolsets)
	engine.GET("/toolsets/:id", handlers.GetToolset)
	return engine
}

type apiTestToolRegistry struct {
	registry             *toolspkg.RuntimeRegistry
	mu                   sync.Mutex
	calls                map[toolspkg.ToolID]int
	callErrors           map[toolspkg.ToolID]error
	lastListScope        toolspkg.Scope
	lastCallScope        toolspkg.Scope
	lastCallRequest      toolspkg.CallRequest
	lastSearchScope      toolspkg.Scope
	lastSearchQuery      toolspkg.SearchQuery
	lastToolset          toolspkg.ToolsetID
	lastGetScope         toolspkg.Scope
	lastToolsetListScope toolspkg.Scope
	lastToolsetGetScope  toolspkg.Scope
	listProfileID        string
	listWorkspaceID      string
}

func newAPITestToolRegistry(
	t *testing.T,
	approvalRequired bool,
	approvalConsumers ...toolspkg.ApprovalTokenConsumer,
) *apiTestToolRegistry {
	t.Helper()
	ids := []toolspkg.ToolID{toolspkg.ToolIDSkillView}
	source := toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: "compozy"}
	descriptors := []toolspkg.Descriptor{
		testToolDescriptor(toolspkg.ToolIDSkillView, source, toolspkg.VisibilityModel),
		testToolDescriptor("compozy__operator_diag", source, toolspkg.VisibilityOperator),
	}
	inputs := toolspkg.DefaultPolicyInputs()
	if approvalRequired {
		source = toolspkg.SourceRef{Kind: toolspkg.SourceExtension, Owner: "ext"}
		descriptors = []toolspkg.Descriptor{
			testToolDescriptor("ext__ask_tool", source, toolspkg.VisibilityModel),
		}
		ids = []toolspkg.ToolID{"ext__ask_tool"}
		inputs.ExternalDefault = toolspkg.ExternalDefaultAsk
		inputs.ApprovalAvailable = true
	}
	catalog, err := toolspkg.NewToolsetCatalog(toolspkg.Toolset{
		ID:    "compozy__catalog",
		Tools: []string{string(ids[0])},
	})
	if err != nil {
		t.Fatalf("NewToolsetCatalog() error = %v", err)
	}
	wrapper := &apiTestToolRegistry{
		calls:      make(map[toolspkg.ToolID]int),
		callErrors: make(map[toolspkg.ToolID]error),
	}
	provider := &apiTestToolProvider{
		source:  source,
		handles: make(map[toolspkg.ToolID]*apiTestToolHandle),
	}
	for i := range descriptors {
		descriptor := &descriptors[i]
		provider.handles[descriptor.ID] = &apiTestToolHandle{
			descriptor: *descriptor,
			call: func(_ context.Context, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
				wrapper.mu.Lock()
				wrapper.calls[req.ToolID]++
				callErr := wrapper.callErrors[req.ToolID]
				wrapper.mu.Unlock()
				if callErr != nil {
					return toolspkg.ToolResult{}, callErr
				}
				return toolspkg.ToolResult{
					Content:    []toolspkg.ToolContent{{Type: "text", Text: "ok"}},
					Structured: json.RawMessage(`{"ok":true}`),
					DurationMS: 12,
				}, nil
			},
		}
	}
	options := []toolspkg.RegistryOption{
		toolspkg.WithProviders(provider),
		toolspkg.WithPolicyInputs(inputs, catalog),
	}
	if approvalRequired {
		var consumer toolspkg.ApprovalTokenConsumer
		if len(approvalConsumers) > 0 {
			consumer = approvalConsumers[0]
		}
		options = append(options, toolspkg.WithApprovalBridge(apiTestApprovalBridge{approvals: consumer}))
	}
	registry, err := toolspkg.NewRegistry(options...)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	wrapper.registry = registry
	return wrapper
}

func (r *apiTestToolRegistry) List(ctx context.Context, scope toolspkg.Scope) ([]toolspkg.ToolView, error) {
	r.mu.Lock()
	r.lastListScope = scope
	requiredProfileID := r.listProfileID
	requiredWorkspaceID := r.listWorkspaceID
	r.mu.Unlock()
	if requiredProfileID != "" && (scope.ProfileID != requiredProfileID || scope.WorkspaceID != requiredWorkspaceID) {
		return []toolspkg.ToolView{}, nil
	}
	return r.registry.List(ctx, scope)
}

func (r *apiTestToolRegistry) restrictListTo(profileID string, workspaceID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listProfileID = profileID
	r.listWorkspaceID = workspaceID
}

func (r *apiTestToolRegistry) Search(
	ctx context.Context,
	scope toolspkg.Scope,
	q toolspkg.SearchQuery,
) ([]toolspkg.ToolView, error) {
	r.mu.Lock()
	r.lastSearchScope = scope
	r.lastSearchQuery = q
	r.mu.Unlock()
	return r.registry.Search(ctx, scope, q)
}

func (r *apiTestToolRegistry) Get(
	ctx context.Context,
	scope toolspkg.Scope,
	id toolspkg.ToolID,
) (toolspkg.ToolView, error) {
	r.mu.Lock()
	r.lastGetScope = scope
	r.mu.Unlock()
	return r.registry.Get(ctx, scope, id)
}

func (r *apiTestToolRegistry) Call(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	r.mu.Lock()
	r.lastCallScope = scope
	r.lastCallRequest = req
	r.mu.Unlock()
	return r.registry.Call(ctx, scope, req)
}

func (r *apiTestToolRegistry) ListToolsets(
	ctx context.Context,
	scope toolspkg.Scope,
) ([]toolspkg.ToolsetView, error) {
	r.mu.Lock()
	r.lastToolsetListScope = scope
	r.mu.Unlock()
	return r.registry.ListToolsets(ctx, scope)
}

func (r *apiTestToolRegistry) GetToolset(
	ctx context.Context,
	scope toolspkg.Scope,
	id toolspkg.ToolsetID,
) (toolspkg.ToolsetView, error) {
	r.mu.Lock()
	r.lastToolset = id
	r.lastToolsetGetScope = scope
	r.mu.Unlock()
	return r.registry.GetToolset(ctx, scope, id)
}

func (r *apiTestToolRegistry) callCount(id toolspkg.ToolID) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[id]
}

func (r *apiTestToolRegistry) setCallError(id toolspkg.ToolID, err error) {
	r.mu.Lock()
	r.callErrors[id] = err
	r.mu.Unlock()
}

func (r *apiTestToolRegistry) lastCall() (toolspkg.Scope, toolspkg.CallRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastCallScope, r.lastCallRequest
}

func (r *apiTestToolRegistry) lastList() toolspkg.Scope {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastListScope
}

func (r *apiTestToolRegistry) lastSearch() (toolspkg.Scope, toolspkg.SearchQuery) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastSearchScope, r.lastSearchQuery
}

func (r *apiTestToolRegistry) lastGet() toolspkg.Scope {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastGetScope
}

func (r *apiTestToolRegistry) lastToolsetList() toolspkg.Scope {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastToolsetListScope
}

func (r *apiTestToolRegistry) lastToolsetGet() toolspkg.Scope {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastToolsetGetScope
}

func (r *apiTestToolRegistry) lastToolsetID() toolspkg.ToolsetID {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastToolset
}

type apiTestToolProvider struct {
	source  toolspkg.SourceRef
	handles map[toolspkg.ToolID]*apiTestToolHandle
}

func (p *apiTestToolProvider) ID() toolspkg.SourceRef {
	return p.source
}

func (p *apiTestToolProvider) List(context.Context, toolspkg.Scope) ([]toolspkg.Descriptor, error) {
	descriptors := make([]toolspkg.Descriptor, 0, len(p.handles))
	for _, handle := range p.handles {
		descriptors = append(descriptors, handle.Descriptor())
	}
	return descriptors, nil
}

func (p *apiTestToolProvider) Resolve(
	_ context.Context,
	_ toolspkg.Scope,
	id toolspkg.ToolID,
) (toolspkg.Handle, bool, error) {
	handle, ok := p.handles[id]
	return handle, ok, nil
}

type apiTestToolHandle struct {
	descriptor toolspkg.Descriptor
	call       func(context.Context, toolspkg.CallRequest) (toolspkg.ToolResult, error)
}

func (h *apiTestToolHandle) Descriptor() toolspkg.Descriptor {
	return h.descriptor
}

func (h *apiTestToolHandle) Availability(context.Context, toolspkg.Scope) toolspkg.Availability {
	return toolspkg.Availability{
		Registered: true,
		Enabled:    true,
		Available:  true,
		Authorized: true,
		Executable: true,
	}
}

func (h *apiTestToolHandle) Call(ctx context.Context, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
	if h.call == nil {
		return toolspkg.ToolResult{}, errors.New("test handle call not configured")
	}
	return h.call(ctx, req)
}

type apiTestApprovalBridge struct {
	approvals toolspkg.ApprovalTokenConsumer
}

func (b apiTestApprovalBridge) RequestToolApproval(
	ctx context.Context,
	scope toolspkg.Scope,
	call *toolspkg.CallRequest,
	_ *toolspkg.ToolView,
) error {
	if call == nil {
		return toolspkg.ErrToolApprovalRequired
	}
	if b.approvals == nil {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeApprovalRequired,
			call.ToolID,
			"tool approval token is required",
			toolspkg.ErrToolApprovalRequired,
			toolspkg.ReasonApprovalRequired,
			toolspkg.ReasonApprovalTokenMissing,
		)
	}
	return b.approvals.ConsumeToolApproval(ctx, scope, *call)
}

func testToolDescriptor(
	id toolspkg.ToolID,
	source toolspkg.SourceRef,
	visibility toolspkg.Visibility,
) toolspkg.Descriptor {
	return toolspkg.Descriptor{
		ID:               id,
		Backend:          toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: id.String()},
		ToolPresentation: toolspkg.NewToolPresentation(id.String(), "", ""),
		Description:      "Test tool " + id.String(),
		InputSchema:      json.RawMessage(`{"type":"object"}`),
		Source:           source,
		Visibility:       visibility,
		Risk:             toolspkg.RiskRead,
		ReadOnly:         true,
		Toolsets:         []toolspkg.ToolsetID{"compozy__catalog"},
		Tags:             []string{"skill", "test"},
	}
}

func decodeToolJSON(t *testing.T, data []byte, dest any) {
	t.Helper()
	if err := json.Unmarshal(data, dest); err != nil {
		t.Fatalf("json.Unmarshal(%s) error = %v", data, err)
	}
}

func containsReason(reasons []toolspkg.ReasonCode, want toolspkg.ReasonCode) bool {
	return slices.Contains(reasons, want)
}
