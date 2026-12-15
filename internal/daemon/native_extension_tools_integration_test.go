//go:build integration

package daemon

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	registrypkg "github.com/compozy/compozy/internal/registry"
	registrygithub "github.com/compozy/compozy/internal/registry/github"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func nativeExtensionSkillDownloadResult(
	t *testing.T,
	version string,
) *registrypkg.DownloadResult {
	t.Helper()

	return &registrypkg.DownloadResult{
		Reader:      io.NopCloser(bytes.NewReader(nativeExtensionArchive(t, version, true))),
		Slug:        "acme/tool-ext",
		Version:     version,
		ContentSize: -1,
		ContentType: "application/gzip",
	}
}

func TestNativeExtensionToolsIntegrationLifecycleParity(t *testing.T) {
	t.Run("Should distinguish the actor from the subject for restricted tools [IT-010]", testExtensionOperatorOrigin)
	t.Run(
		"Should retain a committed HTTP batch update when the second artifact returns 404 [IT-007]",
		testExtensionHTTPBatchPartialUpdate,
	)
	t.Run("Should match lifecycle parity through native extension tools", func(t *testing.T) {
		t.Parallel()

		deps, extRegistry, source, _ := newNativeExtensionToolDeps(t)
		bindNativeExtensionIntegrationSession(t, deps, "native-agent-session", "workspace-native-agent")
		inspectionRuntime := extensionpkg.NewManager(extRegistry,
			extensionpkg.WithWorkspaceResolver(deps.WorkspaceResolver),
			extensionpkg.WithProfileNameResolver(deps.ProfileManager),
		)
		if err := inspectionRuntime.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := inspectionRuntime.Stop(context.Background()); err != nil {
				t.Errorf("Stop(extension manager) error = %v", err)
			}
		})

		deps.ExtensionRuntime = func() extensionRuntime { return inspectionRuntime }
		source.downloads["1.0.0"] = nativeExtensionSkillDownloadResult(t, "1.0.0")
		source.downloads["2.0.0"] = nativeExtensionSkillDownloadResult(t, "2.0.0")
		source.latestVersion = "1.0.0"
		automation, ok := deps.Automation.(extensionAutomationPreviewer)
		if !ok {
			t.Fatalf("native extension automation = %T, want extensionAutomationPreviewer", deps.Automation)
		}
		service, ok := newDaemonExtensionService(&daemonExtensionServiceDeps{
			Registry:  extRegistry,
			Runtime:   inspectionRuntime,
			HomePaths: deps.HomePaths,
			Profiles:  deps.ProfileManager,
			Sessions:  deps.Sessions,
		},
			withDaemonExtensionMarketplace(deps.ExtensionConfig, deps.ExtensionSources),
			withDaemonExtensionEventWriter(deps.ExtensionEvents),
			withDaemonExtensionAutomation(automation),
			withDaemonExtensionResources(nil, resources.MutationActor{}, inventoryTestResourceCodecs(t)),
			withDaemonExtensionWorkspaceResolver(deps.WorkspaceResolver),
		).(*daemonExtensionService)
		if !ok {
			t.Fatal("newDaemonExtensionService() did not return daemonExtensionService")
		}
		deps.Extensions = func() core.ExtensionService { return service }
		registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
		agentScope := toolspkg.Scope{
			SessionID:   "native-agent-session",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "workspace-native-agent",
			ActorKind:   string(actorpkg.KindAgentSession),
		}

		if _, err := registry.Call(t.Context(), agentScope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsInstall,
			Input:  json.RawMessage(`{"source":"github","ref":"acme/tool-ext","allow_unverified":true}`),
		}); err != nil {
			t.Fatalf("Registry.Call(extensions_install) error = %v; cause=%v", err, errors.Unwrap(err))
		}
		installed, err := extRegistry.Get("tool-ext")
		if err != nil {
			t.Fatalf("extension registry Get(installed) error = %v", err)
		}
		if !installed.Enabled {
			t.Fatal("extension enabled = false, want enabled install")
		}
		inspected, err := inspectionRuntime.InspectPackageResources(t.Context(), "tool-ext")
		if err != nil {
			t.Fatalf("InspectPackageResources(tool-ext) error = %v", err)
		}
		if len(inspected.Skills) != 1 {
			t.Fatalf(
				"inspected extension skills = %#v from manifest %#v, want one shipped skill",
				inspected.Skills,
				inspected.Manifest.Resources.Skills,
			)
		}
		assertNativeExtensionInventoryParity(t, registry, agentScope, service, "tool-ext")

		source.latestVersion = "2.0.0"
		if _, err := registry.Call(t.Context(), agentScope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsUpdate,
			Input:  json.RawMessage(`{"name":"tool-ext","allow_unverified":true}`),
		}); err != nil {
			t.Fatalf("Registry.Call(extensions_update) error = %v; cause = %v", err, errors.Unwrap(err))
		}
		updated, err := extRegistry.Get("tool-ext")
		if err != nil {
			t.Fatalf("extension registry Get(updated) error = %v", err)
		}
		if updated.Version != "2.0.0" {
			t.Fatalf("updated version = %q, want 2.0.0", updated.Version)
		}

		disabledResult, err := registry.Call(
			t.Context(),
			agentScope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDExtensionsDisable,
				Input:  json.RawMessage(`{"name":"tool-ext"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(extensions_disable) error = %v", err)
		}
		var disabled contract.ExtensionEnablementPayload
		if err := json.Unmarshal(disabledResult.Structured, &disabled); err != nil {
			t.Fatal(err)
		}
		if disabled.Profile != "default" || disabled.Enabled {
			t.Fatalf("profile enablement after disable = %#v", disabled)
		}

		if _, err := registry.Call(
			t.Context(),
			agentScope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDExtensionsEnable,
				Input:  json.RawMessage(`{"name":"tool-ext"}`),
			},
		); err != nil {
			t.Fatalf("Registry.Call(extensions_enable) error = %v", err)
		}
		if _, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "workspace-native-agent"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDExtensionsRemove,
				Input:  json.RawMessage(`{"name":"tool-ext"}`),
			},
		); err != nil {
			t.Fatalf("Registry.Call(extensions_remove) error = %v; cause = %v", err, errors.Unwrap(err))
		}
		if _, err := extRegistry.Get("tool-ext"); !errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			t.Fatalf("extension registry Get(after remove) error = %v, want ErrExtensionNotFound", err)
		}
	})

	t.Run("Should run the workspace-bound authoring and development tools with structured results", func(t *testing.T) {
		deps, extRegistry, _, _ := newNativeExtensionToolDeps(t)
		bindNativeExtensionIntegrationSession(t, deps, "session-a", "workspace-native-extension")
		workspaceRoot := t.TempDir()
		workspaceRegistrationID := "workspace-native-extension"
		workspaceLookupIdentity := "01KYYQSM30GYWR3KY485HKB9QT"
		resolver := &daemonExtensionWorkspaceResolverStub{
			resolved: workspacepkg.ResolvedWorkspace{
				ID:          workspaceRegistrationID,
				Name:        "native-extension-workspace",
				RootDir:     workspaceRoot,
				WorkspaceID: workspaceLookupIdentity,
			},
		}
		installNativeGlobalResourceExtension(t, extRegistry, "global-native")
		manager := extensionpkg.NewManager(extRegistry, extensionpkg.WithWorkspaceResolver(resolver))
		if err := manager.Start(t.Context()); err != nil {
			t.Fatalf("extension manager Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(context.Background()); err != nil {
				t.Errorf("extension manager Stop() error = %v", err)
			}
		})
		const publishCredential = "native-publish-secret-value"
		publishServer, publishCapture := newNativeExtensionPublishServer(t, publishCredential)
		defer publishServer.Close()
		deps.ExtensionRuntime = func() extensionRuntime { return manager }
		deps.WorkspaceResolver = resolver
		deps.ExtensionConfig.Sources.GitHub.BaseURL = publishServer.URL
		deps.ExtensionHTTPClient = publishServer.Client()
		deps.ExtensionSecrets = nativeExtensionSecretResolver{
			values: map[string]string{"env:GITHUB_TOKEN": publishCredential},
		}
		registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{WorkspaceID: workspaceRegistrationID, Operator: true}

		initDir := filepath.Join(workspaceRoot, "scaffolded")
		initResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsInit,
			Input: json.RawMessage(fmt.Sprintf(
				`{"name":"native-scaffold","template":"tool-provider-go","directory":%q}`,
				initDir,
			)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_init) error = %v", err)
		}
		requireNativeStructuredContains(t, initResult, []byte(`"native-scaffold"`))

		sourceDir := filepath.Join(workspaceRoot, "native-dev")
		writeNativeDevBuildFixture(t, sourceDir, "0.1.0", "first")
		firstBuild := callNativeExtensionBuild(t, registry, scope, sourceDir)
		validateResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsValidate,
			Input:  json.RawMessage(fmt.Sprintf(`{"path":%q}`, firstBuild.GenerationDir)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_validate) error = %v", err)
		}
		requireNativeStructuredContains(t, validateResult, []byte(`"issues":[]`))

		devResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsDev,
			WorkspaceID: workspaceRegistrationID,
			Input: json.RawMessage(fmt.Sprintf(
				`{"origin_path":%q,"generation_hash":%q}`,
				sourceDir,
				firstBuild.GenerationHash,
			)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_dev) error = %v", err)
		}
		requireNativeStructuredContains(t, devResult, []byte(`"workspace_id":"`+workspaceRegistrationID+`"`))

		writeNativeDevBuildFixture(t, sourceDir, "0.2.0", "second")
		secondBuild := callNativeExtensionBuild(t, registry, scope, sourceDir)
		reloadResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsReload,
			WorkspaceID: workspaceRegistrationID,
			Input: json.RawMessage(fmt.Sprintf(
				`{"name":"native-dev","generation_hash":%q}`,
				secondBuild.GenerationHash,
			)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_reload) error = %v", err)
		}
		requireNativeStructuredContains(t, reloadResult, []byte(secondBuild.GenerationHash))
		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsReload,
			WorkspaceID: workspaceRegistrationID,
			Input: json.RawMessage(fmt.Sprintf(
				`{"name":"native-dev","generation_hash":%q}`,
				strings.Repeat("0", 64),
			)),
		})
		if err == nil {
			t.Fatal("Registry.Call(extensions_reload missing generation) error = nil, want failure")
		}

		searchResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsSearch,
			Input:  json.RawMessage(`{"query":"tool","sources":["github"],"limit":1}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_search) error = %v", err)
		}
		requireNativeStructuredContains(t, searchResult, []byte(`"source":"github"`))

		provenanceResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsProvenance,
			Input:  json.RawMessage(`{"name":"global-native"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_provenance) error = %v", err)
		}
		requireNativeStructuredContains(t, provenanceResult, []byte(`"installed_from":"local_path"`))

		publishResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsPublish,
			Input: json.RawMessage(fmt.Sprintf(
				`{"generation_dir":%q,"repository":"acme/native-dev","tag_name":"v0.2.0"}`,
				secondBuild.GenerationDir,
			)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_publish) error = %v", err)
		}
		requireNativeStructuredContains(t, publishResult, []byte(`"digest_sha256"`))
		if strings.Contains(string(publishResult.Structured), publishCredential) ||
			strings.Contains(publishResult.Preview, publishCredential) {
			t.Fatal("extensions_publish result contains the bound credential")
		}
		publishCapture.requireComplete(t, publishCredential)
		deps.ExtensionSecrets = nativeExtensionSecretResolver{values: map[string]string{}}
		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsPublish,
			Input: json.RawMessage(fmt.Sprintf(
				`{"generation_dir":%q,"repository":"acme/native-dev","tag_name":"v0.2.1"}`,
				secondBuild.GenerationDir,
			)),
		})
		if err == nil {
			t.Fatal("Registry.Call(extensions_publish without credential) error = nil, want failure")
		}

		logsResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsLogs,
			WorkspaceID: workspaceRegistrationID,
			Input:       json.RawMessage(`{"name":"native-dev","after":0}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_logs) error = %v", err)
		}
		var logsSnapshot contract.ExtensionLogsResponse
		if err := json.Unmarshal(logsResult.Structured, &logsSnapshot); err != nil {
			t.Fatalf("json.Unmarshal(extensions_logs) error = %v", err)
		}
		if strings.TrimSpace(logsSnapshot.StreamEpoch) == "" {
			t.Fatal("extensions_logs stream_epoch is empty")
		}
		if len(logsSnapshot.Logs) != 0 {
			t.Fatalf("extensions_logs entries = %#v, want empty", logsSnapshot.Logs)
		}

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsLogs,
			WorkspaceID: workspaceRegistrationID,
			Input:       json.RawMessage(`{"name":"native-dev","after":1}`),
		})
		requireToolReason(
			t,
			err,
			toolspkg.ErrToolInvalidInput,
			toolspkg.ReasonExtensionValidationFailed,
		)
		globalLogs, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsLogs,
			Input:  json.RawMessage(`{"name":"global-native"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(global extensions_logs as operator) error = %v", err)
		}
		requireNativeStructuredContains(t, globalLogs, []byte(`"stream_epoch":"`))
		scopedOperatorLogs, err := registry.Call(t.Context(), toolspkg.Scope{
			Operator: true, WorkspaceID: workspaceRegistrationID, ProfileID: store.DefaultProfileID,
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDExtensionsLogs, Input: json.RawMessage(`{"name":"global-native"}`)})
		if err != nil {
			t.Fatalf("Registry.Call(global extensions_logs as workspace operator) error = %v", err)
		}
		var globalSnapshot, scopedSnapshot contract.ExtensionLogsResponse
		if err := errors.Join(json.Unmarshal(globalLogs.Structured, &globalSnapshot),
			json.Unmarshal(scopedOperatorLogs.Structured, &scopedSnapshot)); err != nil {
			t.Fatalf("decode global log snapshots: %v", err)
		}
		if scopedSnapshot.StreamEpoch == "" || scopedSnapshot.StreamEpoch != globalSnapshot.StreamEpoch {
			t.Fatalf("scope changed the profile log stream: %#v and %#v", globalSnapshot, scopedSnapshot)
		}

		_, err = registry.Call(t.Context(), toolspkg.Scope{
			SessionID:   "session-a",
			WorkspaceID: "workspace-native-extension",
			ProfileID:   store.DefaultProfileID,
			ActorKind:   string(actorpkg.KindAgentSession),
		}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsLogs,
			Input:  json.RawMessage(`{"name":"global-native"}`),
		})
		if err == nil {
			t.Fatal("Registry.Call(global extensions_logs as agent) error = nil, want denial")
		}
		if !errors.Is(err, extensionpkg.ErrExtensionNotDevLinked) {
			t.Fatalf("workspace-scoped agent logs error = %v, want no development instance", err)
		}
		status := core.StatusForToolError(err)
		wire := core.ToolErrorResponseForError(err, status, true)
		if status != http.StatusConflict || wire.Error.Code != "extension_logs_scope_unavailable" ||
			!strings.Contains(wire.Error.Message, "require operator scope") {
			t.Fatalf("workspace-scoped extension logs response = %+v", wire.Error)
		}

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsLogs,
			WorkspaceID: "workspace-forged",
			Input:       json.RawMessage(`{"name":"native-dev"}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID:      toolspkg.ToolIDExtensionsRemove,
			WorkspaceID: workspaceRegistrationID,
			Input:       json.RawMessage(`{"name":"native-dev"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_remove dev) error = %v", err)
		}

		assertNativeExtensionLifecycleEvents(t, deps.ExtensionEvents, workspaceRegistrationID)
		assertNativeExtensionAuthoringRisk(t)
	})
}

func testExtensionOperatorOrigin(t *testing.T) {
	t.Parallel()
	deps, _, _, _ := newNativeExtensionToolDeps(t)
	bindNativeExtensionIntegrationSession(t, deps, "managed", "workspace-native-agent")
	caller, err := deps.Sessions.Status(t.Context(), "managed")
	if err != nil {
		t.Fatal(err)
	}
	handle := &daemonExtensionHandleStub{operatorOnly: true}
	provider := &daemonExtensionProviderStub{handle: handle}
	registry, err := toolspkg.NewRegistry(toolspkg.WithProviders(provider),
		toolspkg.WithPolicyInputs(toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveAll,
			ExternalDefault:      toolspkg.ExternalDefaultEnabled,
		}, toolspkg.ToolsetCatalog{}))
	if err != nil {
		t.Fatal(err)
	}
	views, err := registry.BootstrapSessionProjection(t.Context(), toolspkg.Scope{SessionID: caller.ID})
	if err != nil || len(views) != 0 {
		t.Fatalf("managed projection = %+v, %v", views, err)
	}
	for _, scope := range []toolspkg.Scope{
		{}, {Operator: true}, {Operator: true, ActorKind: "human"},
		{Operator: true, Automation: true}, {Operator: true, ActorKind: "daemon"},
		{Operator: true, ActorKind: "extension"},
	} {
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: fixtureExtensionToolID, ApprovalToken: "prior-approval", Input: json.RawMessage(`{}`),
		})
		if !errors.Is(err, toolspkg.ErrToolDenied) || handle.called {
			t.Fatalf("call from %+v = %v, called = %t", scope, err, handle.called)
		}
	}
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Sessions: deps.Sessions, Tools: registry})
	engine := gin.New()
	engine.POST("/api/tools/:id/invoke", handlers.InvokeTool)
	for _, tc := range []struct {
		sessionID, agent string
		status           int
	}{
		{caller.ID, caller.AgentName, http.StatusForbidden},
		{caller.ID, "", http.StatusUnauthorized},
		{"", "", http.StatusOK},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/tools/"+fixtureExtensionToolID.String()+"/invoke",
			strings.NewReader(`{"session_id":"subject","input":{}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(agentidentity.HeaderSessionID, tc.sessionID)
		req.Header.Set(agentidentity.HeaderAgent, tc.agent)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		if response.Code != tc.status || handle.called != (tc.status == http.StatusOK) {
			t.Fatalf(
				"actor %q: response = %d %s, called = %t",
				tc.sessionID,
				response.Code,
				response.Body,
				handle.called,
			)
		}
	}
	if !provider.resolveScope.LocalOperator || handle.request.SessionID != "subject" {
		t.Fatalf("scope = %+v, subject = %q", provider.resolveScope, handle.request.SessionID)
	}
}

func TestNativeExtensionToolsPortableContract(t *testing.T) {
	t.Parallel()

	deps, extRegistry, _, runtime := newNativeExtensionToolDeps(t)
	deps.ExtensionRuntime = func() extensionRuntime { return runtime }
	registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
	portablePath := filepath.Join("..", "extension", "testdata", "agent-plugin-conformant")

	t.Run("Should validate without mutating the extension registry", func(t *testing.T) {
		before, err := extRegistry.List()
		if err != nil {
			t.Fatalf("extension registry List(before validate) error = %v", err)
		}
		validateResult, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsValidate,
			Input:  json.RawMessage(fmt.Sprintf(`{"path":%q}`, portablePath)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_validate portable) error = %v", err)
		}
		var validationPayload map[string]json.RawMessage
		if err := json.Unmarshal(validateResult.Structured, &validationPayload); err != nil {
			t.Fatalf("json.Unmarshal(extensions_validate structured content) error = %v", err)
		}
		for _, field := range []string{"status", "format", "would_ingest", "issues"} {
			if _, ok := validationPayload[field]; !ok {
				t.Fatalf(
					"extensions_validate structured content missing root field %q: %s",
					field,
					validateResult.Structured,
				)
			}
		}
		if _, wrapped := validationPayload["validation"]; wrapped {
			t.Fatalf(
				"extensions_validate structured content has obsolete validation wrapper: %s",
				validateResult.Structured,
			)
		}
		after, err := extRegistry.List()
		if err != nil {
			t.Fatalf("extension registry List(after validate) error = %v", err)
		}
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("portable validate mutated registry: before=%#v after=%#v", before, after)
		}
	})

	t.Run("Should install a portable agent plugin", func(t *testing.T) {
		installResult, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsInstall,
			Input: json.RawMessage(fmt.Sprintf(
				`{"source":"local_path","ref":%q,"allow_unverified":true}`,
				portablePath,
			)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extensions_install portable) error = %v", err)
		}
		requireNativeStructuredContains(t, installResult, []byte(`"format":"agent-plugin"`))
		requireNativeStructuredContains(t, installResult, []byte(`"extension_agent_plugin_component_skipped"`))
	})

	t.Run("Should reject an unrelated plugin manifest", func(t *testing.T) {
		unrelated := t.TempDir()
		// A schema-less root plugin.json is a client-root plugin; only a foreign $schema is unrelated.
		if err := os.WriteFile(
			filepath.Join(unrelated, "plugin.json"),
			[]byte(`{"$schema":"https://example.com/other/plugin.schema.json","name":"npm-package"}`),
			0o600,
		); err != nil {
			t.Fatalf("os.WriteFile(unrelated plugin.json) error = %v", err)
		}
		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDExtensionsInstall,
			Input: json.RawMessage(fmt.Sprintf(
				`{"source":"local_path","ref":%q,"allow_unverified":true}`,
				unrelated,
			)),
		})
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || string(toolErr.Code) != "extension_agent_plugin_not_manifest" {
			t.Fatalf("portable install error = %#v, want branchable not-manifest code", err)
		}
	})
}

func assertNativeExtensionInventoryParity(
	t *testing.T,
	registry toolspkg.Registry,
	scope toolspkg.Scope,
	service *daemonExtensionService,
	name string,
) {
	t.Helper()

	inventoryResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDExtensionsInventory,
		Input:  json.RawMessage(fmt.Sprintf(`{"name":%q}`, name)),
	})
	if err != nil {
		t.Fatalf("Registry.Call(extensions_inventory) error = %v; cause=%v", err, errors.Unwrap(err))
	}
	var nativeInventory contract.ExtensionInventoryPayload
	if err := json.Unmarshal(inventoryResult.Structured, &nativeInventory); err != nil {
		t.Fatalf("json.Unmarshal(extensions_inventory) error = %v", err)
	}
	directInventory, err := service.Inventory(t.Context(), name)
	if err != nil {
		t.Fatalf("service.Inventory() error = %v", err)
	}
	if !reflect.DeepEqual(nativeInventory, directInventory) {
		t.Fatalf("native inventory = %#v, want core service payload %#v", nativeInventory, directInventory)
	}
	if len(nativeInventory.Items) != 1 || nativeInventory.Items[0].Live {
		t.Fatalf("native inventory = %#v, want one shipped inactive item", nativeInventory)
	}
}

func callNativeExtensionBuild(
	t *testing.T,
	registry toolspkg.Registry,
	scope toolspkg.Scope,
	sourceDir string,
) extensionpkg.BuildResult {
	t.Helper()
	result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDExtensionsBuild,
		Input:  json.RawMessage(fmt.Sprintf(`{"source_dir":%q}`, sourceDir)),
	})
	if err != nil {
		t.Fatalf("Registry.Call(extensions_build) error = %v", err)
	}
	var envelope struct {
		Build extensionpkg.BuildResult `json:"build"`
	}
	if err := json.Unmarshal(result.Structured, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(extensions_build) error = %v", err)
	}
	if len(envelope.Build.GenerationHash) != 64 || envelope.Build.GenerationDir == "" {
		t.Fatalf("extensions_build result = %#v", envelope.Build)
	}
	return envelope.Build
}

func writeNativeDevBuildFixture(t *testing.T, dir, version, behavior string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", dir, err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "go.mod"),
		[]byte("module example.com/native-dev-extension\n\ngo 1.26.4\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(go.mod) error = %v", err)
	}
	describe := fmt.Sprintf(
		`{"name":"native-dev","version":%q,"description":%q,"provides":[],"permissions":[],"subprocess":{"command":""},"sdk":{"name":"go","version":"0.1.0","protocol_version":"1","min_compozy_version":"0.3.0-beta.1"}}`,
		version,
		behavior,
	)
	source := fmt.Sprintf(`package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "__describe" {
		fmt.Print(%q)
	}
}
`, describe)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0o644); err != nil {
		t.Fatalf("os.WriteFile(main.go) error = %v", err)
	}
}

func installNativeGlobalResourceExtension(t *testing.T, registry *extensionpkg.Registry, name string) {
	t.Helper()
	dir := t.TempDir()
	manifestContent := fmt.Sprintf(`[extension]
name = %q
version = "1.0.0"
min_compozy_version = "0.3.0-beta.1"

[capabilities]
provides = []

[permissions]
requires = []
`, name)
	if err := os.WriteFile(filepath.Join(dir, "extension.toml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatalf("os.WriteFile(global extension manifest) error = %v", err)
	}
	manifest, err := extensionpkg.LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest(global extension) error = %v", err)
	}
	checksum, err := extensionpkg.ComputeDirectoryChecksum(dir)
	if err != nil {
		t.Fatalf("ComputeDirectoryChecksum(global extension) error = %v", err)
	}
	provenance := extensionpkg.LocalPathProvenance(manifest, dir, checksum, time.Now().UTC(), true)
	if err := registry.Install(
		manifest,
		dir,
		checksum,
		extensionpkg.WithInstallProvenance(provenance),
	); err != nil {
		t.Fatalf("Registry.Install(global extension) error = %v", err)
	}
}

func assertNativeExtensionLifecycleEvents(
	t *testing.T,
	storeReader store.EventSummaryStore,
	workspaceID string,
) {
	t.Helper()
	for _, eventType := range []string{
		eventspkg.ExtensionDevLinked,
		eventspkg.ExtensionDevUnlinked,
		eventspkg.ExtensionReloadCompleted,
	} {
		events, err := storeReader.ListEventSummaries(
			t.Context(),
			store.EventSummaryQuery{
				ReadScope: store.ReadScope{AllProfiles: true},
				Type:      eventType,
			},
		)
		if err != nil {
			t.Fatalf("ListEventSummaries(%s) error = %v", eventType, err)
		}
		if len(events) != 1 {
			t.Fatalf("ListEventSummaries(%s) count = %d, want 1", eventType, len(events))
		}
		var fields map[string]any
		if err := json.Unmarshal(events[0].Content, &fields); err != nil {
			t.Fatalf("json.Unmarshal(%s event) error = %v", eventType, err)
		}
		if len(fields) != 3 || fields["workspace_id"] != workspaceID || fields["extension_generation"] == "" {
			t.Fatalf("%s fields = %#v, want exact extension/workspace/generation keys", eventType, fields)
		}
	}
	failedReloads, err := storeReader.ListEventSummaries(
		t.Context(),
		store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.ExtensionReloadFailed},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries(%s) error = %v", eventspkg.ExtensionReloadFailed, err)
	}
	if len(failedReloads) != 0 {
		t.Fatalf(
			"ListEventSummaries(%s) = %#v, want no event for validation refusal",
			eventspkg.ExtensionReloadFailed,
			failedReloads,
		)
	}
	for _, eventType := range []string{eventspkg.ExtensionPublishCompleted, eventspkg.ExtensionPublishFailed} {
		events, err := storeReader.ListEventSummaries(
			t.Context(),
			store.EventSummaryQuery{
				ReadScope: store.ReadScope{AllProfiles: true},
				Type:      eventType,
			},
		)
		if err != nil {
			t.Fatalf("ListEventSummaries(%s) error = %v", eventType, err)
		}
		if len(events) != 1 || string(events[0].Content) != `{"extension_name":"native-dev"}` {
			t.Fatalf("ListEventSummaries(%s) = %#v, want exact native-dev payload", eventType, events)
		}
	}
}

func assertNativeExtensionAuthoringRisk(t *testing.T) {
	t.Helper()
	descriptors := make(map[toolspkg.ToolID]toolspkg.Descriptor)
	for _, descriptor := range builtintools.NativeDescriptors() {
		descriptors[descriptor.ID] = descriptor
	}
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDExtensionsBuild,
		toolspkg.ToolIDExtensionsDev,
		toolspkg.ToolIDExtensionsReload,
	} {
		descriptor := descriptors[id]
		if !descriptor.RequiresInteraction || descriptor.ReadOnly {
			t.Fatalf("descriptor %s = %#v, want interaction-gated mutation", id, descriptor)
		}
	}
	validate := descriptors[toolspkg.ToolIDExtensionsValidate]
	if !validate.ReadOnly || validate.RequiresInteraction || validate.Risk != toolspkg.RiskRead {
		t.Fatalf("validate descriptor = %#v, want read-only non-interactive", validate)
	}
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDExtensionsSearch,
		toolspkg.ToolIDExtensionsProvenance,
	} {
		descriptor := descriptors[id]
		if !descriptor.ReadOnly || descriptor.RequiresInteraction || descriptor.Risk != toolspkg.RiskRead {
			t.Fatalf("descriptor %s = %#v, want read-only non-interactive", id, descriptor)
		}
	}
	publish := descriptors[toolspkg.ToolIDExtensionsPublish]
	if publish.ReadOnly || !publish.RequiresInteraction || publish.Risk != toolspkg.RiskOpenWorld {
		t.Fatalf("publish descriptor = %#v, want interaction-gated open-world mutation", publish)
	}
}

type nativeExtensionSecretResolver struct {
	values map[string]string
}

func (r nativeExtensionSecretResolver) ResolveRef(_ context.Context, ref string) (string, error) {
	value, ok := r.values[ref]
	if !ok {
		return "", errors.New("test secret binding unavailable")
	}
	return value, nil
}

type nativeExtensionPublishCapture struct {
	mu            sync.Mutex
	authorization []string
	assetNames    []string
	payloads      [][]byte
	err           error
}

func newNativeExtensionPublishServer(
	t *testing.T,
	credential string,
) (*httptest.Server, *nativeExtensionPublishCapture) {
	t.Helper()
	capture := &nativeExtensionPublishCapture{}
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		payload, err := io.ReadAll(request.Body)
		if err != nil {
			http.Error(writer, "read request", http.StatusInternalServerError)
			capture.recordError(err)
			return
		}
		capture.recordRequest(request.Header.Get("Authorization"), request.URL.Query().Get("name"), payload)
		if request.Header.Get("Authorization") != "Bearer "+credential {
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		switch {
		case request.Method == http.MethodGet &&
			request.URL.Path == "/repos/acme/native-dev/releases/tags/v0.2.0":
			writer.WriteHeader(http.StatusNotFound)
		case request.Method == http.MethodPost && request.URL.Path == "/repos/acme/native-dev/releases":
			writer.WriteHeader(http.StatusCreated)
			capture.encode(writer, map[string]any{
				"id": 1, "html_url": server.URL + "/release/v0.2.0",
				"upload_url": server.URL + "/uploads/assets{?name,label}", "assets": []any{},
			})
		case request.Method == http.MethodPost && request.URL.Path == "/uploads/assets":
			writer.WriteHeader(http.StatusCreated)
			capture.encode(writer, map[string]any{
				"id": 2, "browser_download_url": server.URL + "/downloads/" + request.URL.Query().Get("name"),
			})
		default:
			http.NotFound(writer, request)
		}
	}))
	return server, capture
}

func (c *nativeExtensionPublishCapture) recordRequest(authorization string, assetName string, payload []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.authorization = append(c.authorization, authorization)
	if strings.TrimSpace(assetName) != "" {
		c.assetNames = append(c.assetNames, assetName)
		c.payloads = append(c.payloads, append([]byte(nil), payload...))
	}
}

func (c *nativeExtensionPublishCapture) recordError(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = errors.Join(c.err, err)
}

func (c *nativeExtensionPublishCapture) encode(writer http.ResponseWriter, value any) {
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		c.recordError(err)
	}
}

func (c *nativeExtensionPublishCapture) requireComplete(t *testing.T, credential string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		t.Fatalf("publish server error = %v", c.err)
	}
	if len(c.assetNames) != 2 || !strings.HasSuffix(c.assetNames[1], ".sha256") {
		t.Fatalf("published assets = %#v, want archive and digest sidecar", c.assetNames)
	}
	for _, authorization := range c.authorization {
		if authorization != "Bearer "+credential {
			t.Fatalf("publish authorization = %q, want bound credential", authorization)
		}
	}
	for index, payload := range c.payloads {
		if len(payload) == 0 {
			t.Fatalf("published payload %d is empty", index)
		}
		if strings.Contains(string(payload), credential) {
			t.Fatalf("published payload %d contains credential", index)
		}
	}
}

func bindNativeExtensionIntegrationSession(t *testing.T, deps *daemonNativeToolsDeps, id, workspaceID string) {
	t.Helper()
	cfg := testConfig(t, deps.HomePaths)
	resolved := newHarnessIntegrationWorkspace(t, deps.HomePaths, cfg, t.TempDir())
	resolved.ID = workspaceID
	workspaceStore, ok := deps.ExtensionEvents.(interface {
		InsertWorkspace(context.Context, workspacepkg.Workspace) error
	})
	if !ok {
		t.Fatalf("extension event store = %T, want workspace registration", deps.ExtensionEvents)
	}
	now := time.Now().UTC()
	if err := workspaceStore.InsertWorkspace(t.Context(), workspacepkg.Workspace{
		ID: resolved.ID, Name: resolved.Name, RootDir: resolved.RootDir,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}
	manager, err := session.NewManager(
		session.WithHomePaths(deps.HomePaths),
		session.WithRuntimeMCPReader(runtimemcp.Reader{DigestKey: []byte("session-runtime-mcp-test-key")}),
		session.WithDriver(newHarnessIntegrationDriver()),
		session.WithWorkspaceResolver(&harnessIntegrationWorkspaceResolver{resolved: resolved}),
		session.WithSessionIDGenerator(func() (string, error) { return id, nil }),
	)
	if err != nil {
		t.Fatal(err)
	}
	// This fixture has no external MCP sources; source admission belongs to daemon composition.
	manager.SetMCPAuthorityResolver(sessionMCPAuthorityStub{})
	created, err := manager.Create(
		t.Context(),
		new(session.CreateOpts{
			AgentName: resolved.Agents[0].Name,
			Workspace: workspaceID,
			ProfileID: store.DefaultProfileID,
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	deps.Sessions = manager
	deps.WorkspaceResolver = &harnessIntegrationWorkspaceResolver{resolved: resolved}
	t.Cleanup(func() {
		if err := manager.Stop(context.Background(), created.ID); err != nil {
			t.Errorf("Stop(native actor) error = %v", err)
		}
		if err := manager.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown(native actor manager) error = %v", err)
		}
	})
}

// testExtensionHTTPBatchPartialUpdate exercises the HTTP handler and daemon lifecycle against
// real registry HTTP I/O, package files, SQLite, and the extension manager.
func testExtensionHTTPBatchPartialUpdate(t *testing.T) {
	t.Parallel()
	deps, registry, _, _ := newNativeExtensionToolDeps(t)
	for _, name := range []string{"tool-ext", "z-bad"} {
		root := t.TempDir()
		if err := os.WriteFile(
			filepath.Join(root, "extension.toml"),
			extensionBatchManifest(name, "1.0.0"),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
		manifest, err := extensionpkg.LoadManifest(root)
		if err != nil {
			t.Fatal(err)
		}
		checksum, err := extensionpkg.ComputeDirectoryChecksum(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := registry.Install(manifest, root, checksum,
			extensionpkg.WithInstallSource(extensionpkg.SourceMarketplace),
			extensionpkg.WithInstallRegistryMetadata("acme/"+name, "github", "1.0.0"),
		); err != nil {
			t.Fatal(err)
		}
	}
	manager := extensionpkg.NewManager(registry, extensionpkg.WithLogger(discardLogger()))
	if err := manager.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Stop(context.Background()); err != nil {
			t.Errorf("Stop(): %v", err)
		}
	})
	artifactServer, downloads := newExtensionBatchArtifactServer(t)
	service := newDaemonExtensionService(&daemonExtensionServiceDeps{
		Registry: registry, Runtime: manager, HomePaths: deps.HomePaths,
		Profiles: deps.ProfileManager, Logger: discardLogger(),
	}, withDaemonExtensionEventWriter(deps.ExtensionEvents),
		withDaemonExtensionMarketplace(deps.ExtensionConfig,
			func(context.Context, compozyconfig.ExtensionsConfig) ([]registrypkg.Source, error) {
				return []registrypkg.Source{registrygithub.NewClient(artifactServer.URL,
					registrygithub.WithHTTPClient(artifactServer.Client()), registrygithub.WithToken(""))}, nil
			}),
	)
	actor, err := actorpkg.DeriveHumanContext("operator", actorpkg.OriginKindHTTP, "batch update")
	if err != nil {
		t.Fatal(err)
	}
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		Extensions: service, Logger: discardLogger(), TransportName: "http",
		ActorContextResolver: func(*gin.Context, string) (actorpkg.Context, error) { return actor, nil },
	})
	engine := gin.New()
	engine.POST("/api/extensions/update", handlers.UpdateExtensions)
	api := httptest.NewServer(engine)
	t.Cleanup(api.Close)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.URL+"/api/extensions/update",
		strings.NewReader(`{"all":true,"allow_unverified":true}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := api.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Errorf("Close(response): %v", err)
		}
	}()
	var payload contract.ExtensionUpdateBatchResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || len(payload.Updates) != 2 {
		t.Fatalf("batch response = %d %#v, want HTTP 200 and two outcomes", response.StatusCode, payload)
	}
	if payload.Updates[0].Name != "tool-ext" || payload.Updates[0].Status != "updated" ||
		payload.Updates[1].Name != "z-bad" || payload.Updates[1].Status != "failed" || payload.Updates[1].Error == nil {
		t.Fatalf("batch outcomes = %#v, want one committed update and one explicit failure", payload.Updates)
	}
	if got := downloads(); !reflect.DeepEqual(got, []string{"tool-ext", "z-bad"}) {
		t.Fatalf("artifact requests = %v, want first success followed by second 404", got)
	}
	for name, version := range map[string]string{"tool-ext": "2.0.0", "z-bad": "1.0.0"} {
		info, err := registry.Get(name)
		if err != nil || info.Version != version {
			t.Fatalf("Get(%s) = %#v, %v, want %s", name, info, err, version)
		}
		manifest, err := extensionpkg.LoadManifest(filepath.Dir(info.ManifestPath))
		if err != nil || manifest.Version != version {
			t.Fatalf("manifest(%s) = %#v, %v, want %s", name, manifest, err, version)
		}
		runtime, err := manager.Get(name)
		if err != nil || runtime.Info.Version != version {
			t.Fatalf("runtime(%s) = %#v, %v, want %s", name, runtime, err, version)
		}
	}
}

func newExtensionBatchArtifactServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	archive := extensionBatchArchive(t)
	var mu sync.Mutex
	var downloads []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /artifacts/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		mu.Lock()
		downloads = append(downloads, name)
		mu.Unlock()
		if name != "tool-ext" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		if _, err := w.Write(archive); err != nil {
			t.Errorf("Write(artifact): %v", err)
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("GET /repos/acme/{name}/releases/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		release := map[string]any{
			"tag_name": "2.0.0",
			"name":     name,
			"assets": []map[string]any{
				{"name": name + ".tar.gz", "browser_download_url": server.URL + "/artifacts/" + name},
			},
		}
		var body any = release
		if r.PathValue("rest") == "" {
			body = []any{release}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Errorf("Encode(release): %v", err)
		}
	})
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(downloads)
	}
}

func extensionBatchManifest(name, version string) []byte {
	return []byte(fmt.Sprintf(`[extension]
name = %q
version = %q
description = "Batch update integration fixture"
min_compozy_version = "0.5.0"
`, name, version))
}

func extensionBatchArchive(t *testing.T) []byte {
	t.Helper()
	manifest := extensionBatchManifest("tool-ext", "2.0.0")
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(
		&tar.Header{Name: "tool-ext/extension.toml", Mode: 0o644, Size: int64(len(manifest))},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Write(manifest); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
