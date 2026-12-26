//go:build integration && !windows

package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	speccycle "github.com/compozy/compozy/extensions/spec-cycle"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestDaemonE2EAgentDefinitionLifecycleParity(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should preserve lifecycle parity across CLI HTTP and restart", func(t *testing.T) {
		// not parallel: lifecycle steps share one ordered runtime state.
		runDaemonE2EAgentDefinitionLifecycleParity(t)
	})

	t.Run("Should categorize and update a bundled extension agent through the effective catalog", func(t *testing.T) {
		// not parallel: lifecycle steps share one ordered runtime state.
		configSeed := agentDefinitionE2EConfigSeed(t)
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			ConfigSeed: configSeed,
		})
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		requireSpecCycleExtensionEnabled(t, ctx, harness)
		assertSpecCycleE2ECatalogPresence(t, ctx, harness, true)

		const agentName = "code_implementer"
		var before compozycontract.AgentResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodGet,
			"/api/agents/"+url.PathEscape(agentName),
			nil,
			&before,
		); err != nil {
			t.Fatalf("HTTP get extension agent error = %v", err)
		}
		if !reflect.DeepEqual(before.Agent.CategoryPath, []string{"CompozyOS"}) {
			t.Fatalf("extension agent category = %#v, want CompozyOS", before.Agent.CategoryPath)
		}
		if before.Agent.EffectiveRuntime == nil || before.Agent.EffectiveRuntime.Provider == "" {
			t.Fatalf("extension agent effective runtime = %#v, want resolved provider", before.Agent.EffectiveRuntime)
		}
		selectedProvider := before.Agent.EffectiveRuntime.Provider
		selectedModel := before.Agent.EffectiveRuntime.Model

		update := compozycontract.UpdateAgentRequest{
			Agent: compozycontract.CreateAgentPayload{
				Name:            before.Agent.Name,
				Provider:        selectedProvider,
				Command:         before.Agent.Command,
				Model:           selectedModel,
				ReasoningEffort: before.Agent.ReasoningEffort,
				Tools:           append([]string(nil), before.Agent.Tools...),
				Toolsets:        append([]string(nil), before.Agent.Toolsets...),
				DenyTools:       append([]string(nil), before.Agent.DenyTools...),
				Permissions:     compozycontract.SettingsPermissionMode(before.Agent.Permissions),
				CategoryPath:    append([]string(nil), before.Agent.CategoryPath...),
				Skills:          before.Agent.Skills,
				Prompt:          before.Agent.Prompt,
			},
			ExpectedDigest: before.Agent.DefinitionDigest,
		}
		var updated compozycontract.AgentResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPut,
			"/api/agents/"+url.PathEscape(agentName),
			update,
			&updated,
		); err != nil {
			t.Fatalf("HTTP update extension agent error = %v", err)
		}
		if updated.Agent.Provider != selectedProvider || updated.Agent.Model != selectedModel ||
			!reflect.DeepEqual(updated.Agent.CategoryPath, []string{"CompozyOS"}) {
			t.Fatalf("updated extension agent = %#v, want selected runtime in CompozyOS", updated.Agent)
		}
		if updated.Agent.DefinitionDigest == before.Agent.DefinitionDigest {
			t.Fatalf(
				"updated extension agent digest = %q, want a persisted runtime change",
				updated.Agent.DefinitionDigest,
			)
		}

		var fresh compozycontract.AgentResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodGet,
			"/api/agents/"+url.PathEscape(agentName),
			nil,
			&fresh,
		); err != nil {
			t.Fatalf("HTTP fresh-read extension agent error = %v", err)
		}
		if fresh.Agent.DefinitionDigest != updated.Agent.DefinitionDigest ||
			fresh.Agent.Provider != selectedProvider || fresh.Agent.Model != selectedModel {
			t.Fatalf("fresh extension agent = %#v, want persisted update %#v", fresh.Agent, updated.Agent)
		}

		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := harness.Stop(stopCtx); err != nil {
			stopCancel()
			t.Fatalf("stop runtime before extension agent restart check error = %v", err)
		}
		stopCancel()

		restarted := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			BinaryPath: harness.BinaryPath,
			HomePaths:  harness.HomePaths,
			ConfigSeed: configSeed,
			Workspace:  e2etest.WorkspaceSeedOptions{Root: harness.WorkspaceRoot},
		})
		var afterRestart compozycontract.AgentResponse
		if err := restarted.HTTPJSON(
			ctx,
			http.MethodGet,
			"/api/agents/"+url.PathEscape(agentName),
			nil,
			&afterRestart,
		); err != nil {
			t.Fatalf("HTTP post-restart extension agent read error = %v", err)
		}
		if afterRestart.Agent.DefinitionDigest != updated.Agent.DefinitionDigest ||
			afterRestart.Agent.Provider != selectedProvider || afterRestart.Agent.Model != selectedModel ||
			!reflect.DeepEqual(afterRestart.Agent.CategoryPath, []string{"CompozyOS"}) {
			t.Fatalf("post-restart extension agent = %#v, want persisted update %#v", afterRestart.Agent, updated.Agent)
		}
		disabled, err := restarted.SetExtensionEnablement(ctx, speccycle.Name, "default", false)
		if err != nil {
			t.Fatalf("SetExtensionEnablement(%s) error = %v", speccycle.Name, err)
		}
		if disabled.Enabled {
			t.Fatalf("SetExtensionEnablement(%s) = %#v, want disabled", speccycle.Name, disabled)
		}
		assertSpecCycleE2ECatalogPresence(t, ctx, restarted, false)
	})
}

func assertSpecCycleE2ECatalogPresence(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	wantPresent bool,
) {
	t.Helper()
	workspaceID := url.QueryEscape(harness.WorkspaceID)
	var skills compozycontract.SkillsResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodGet,
		"/api/skills?workspace="+workspaceID,
		nil,
		&skills,
	); err != nil {
		t.Fatalf("list spec-cycle skills error = %v", err)
	}
	skillPresent := false
	for _, skill := range skills.Skills {
		if skill.Name == "cy-create-spec" {
			skillPresent = true
		}
	}

	var loops compozycontract.LoopsResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodGet,
		"/api/workspaces/"+workspaceID+"/loops",
		nil,
		&loops,
	); err != nil {
		t.Fatalf("list spec-cycle loops error = %v", err)
	}
	loopPresent := false
	for _, loop := range loops.Loops {
		if loop.Name == "implement-tasks" {
			loopPresent = true
		}
	}

	var agents compozycontract.AgentsResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodGet,
		"/api/agents?workspace="+workspaceID,
		nil,
		&agents,
	); err != nil {
		t.Fatalf("list spec-cycle agents error = %v", err)
	}
	agentPresent := false
	for _, agent := range agents.Agents {
		if agent.Name == "code_implementer" {
			agentPresent = true
		}
	}

	toolID, err := toolspkg.CanonicalToolID("ext", speccycle.Name, "import_tasks")
	if err != nil {
		t.Fatalf("CanonicalToolID(spec-cycle import_tasks) error = %v", err)
	}
	var tools compozycontract.ToolsResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodGet,
		"/api/tools?workspace_id="+workspaceID,
		nil,
		&tools,
	); err != nil {
		t.Fatalf("list spec-cycle tools error = %v", err)
	}
	toolPresent := false
	for _, tool := range tools.Tools {
		if tool.Descriptor.ToolID == toolID {
			toolPresent = true
		}
	}

	if skillPresent != wantPresent || loopPresent ||
		agentPresent != wantPresent || toolPresent {
		t.Fatalf(
			"spec-cycle catalogs skill=%t loop=%t agent=%t tool=%t, want all=%t",
			skillPresent,
			loopPresent,
			agentPresent,
			toolPresent,
			wantPresent,
		)
	}
}

func TestDaemonE2EReservedAgentNameSweep(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should reject every reserved authoring entry without changing the agent catalog", func(t *testing.T) {
		t.Parallel()
		runDaemonE2EReservedAgentNameSweep(t)
	})
}

func runDaemonE2EReservedAgentNameSweep(t *testing.T) {
	t.Helper()

	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{
			AgentDefs: []e2etest.AgentSeed{{
				Name: "reserved-sweep-source", Provider: acpmock.ProviderName,
				Prompt: "Source for duplicate rejection.",
			}},
		},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "multi_agent_fixture.json"),
			FixtureAgent: "alpha",
			AgentName:    "reserved-sweep-provider",
		}},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	var before []compozycontract.AgentPayload
	if err := harness.CLI.RunJSONInDir(
		ctx,
		harness.WorkspaceRoot,
		&before,
		"agent",
		"list",
		"--workspace",
		harness.WorkspaceRoot,
		"-o",
		"json",
	); err != nil {
		t.Fatalf("CLI agent list before reserved sweep error = %v", err)
	}

	_, cliStderr, cliErr := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"agent",
		"create",
		"coordinator",
		"--provider",
		acpmock.ProviderName,
		"--prompt",
		"Reserved CLI create.",
		"-o",
		"json",
	)
	assertReservedAgentCLIError(t, cliErr, cliStderr)

	httpCreate := agentDefinitionE2ERequestError(
		t,
		ctx,
		harness.HTTPClient,
		harness.HTTPURL("/api/agents"),
		http.MethodPost,
		compozycontract.CreateAgentRequest{
			Scope: compozycontract.AgentCreateScopeGlobal,
			Agent: compozycontract.CreateAgentPayload{
				Name: "coordinator", Provider: acpmock.ProviderName, Prompt: "Reserved HTTP create.",
			},
		},
	)
	assertReservedAgentHTTPError(t, httpCreate)

	duplicate := agentDefinitionE2ERequestError(
		t,
		ctx,
		harness.UDSClient,
		harness.UDSURL("/api/agents/reserved-sweep-source/duplicate"),
		http.MethodPost,
		compozycontract.DuplicateAgentRequest{Name: "coordinator"},
	)
	assertReservedAgentHTTPError(t, duplicate)
	input, err := json.Marshal(map[string]string{
		"scope":     "workspace",
		"workspace": harness.WorkspaceRoot,
		"name":      "coordinator",
		"prompt":    "Reserved native create.",
	})
	if err != nil {
		t.Fatalf("json.Marshal(native reserved create) error = %v", err)
	}
	native := agentDefinitionE2EToolRequestError(
		t,
		ctx,
		harness.HTTPClient,
		harness.HTTPURL("/api/tools/compozy__agent_create/invoke"),
		compozycontract.ToolInvokeRequest{
			WorkspaceID: harness.WorkspaceID,
			Input:       input,
		},
	)
	if native.Status != http.StatusUnprocessableEntity ||
		native.Payload.Error.Code != toolspkg.ErrorCodeAgentNameReserved {
		t.Fatalf("native reserved create = %#v, want 422 agent_name_reserved", native)
	}

	for _, name := range compozyconfig.BuiltinAgentNames() {
		path := filepath.Join(harness.HomePaths.AgentsDir, name)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) error = %v, want os.ErrNotExist", path, err)
		}
	}
	workspaceReservedPath := filepath.Join(
		harness.WorkspaceRoot,
		compozyconfig.DirName,
		compozyconfig.AgentsDirName,
		"coordinator",
	)
	if _, err := os.Stat(workspaceReservedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("os.Stat(%q) error = %v, want os.ErrNotExist", workspaceReservedPath, err)
	}
	var after []compozycontract.AgentPayload
	if err := harness.CLI.RunJSONInDir(
		ctx,
		harness.WorkspaceRoot,
		&after,
		"agent",
		"list",
		"--workspace",
		harness.WorkspaceRoot,
		"-o",
		"json",
	); err != nil {
		t.Fatalf("CLI agent list after reserved sweep error = %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("agent catalog after reserved sweep = %#v, want unchanged %#v", after, before)
	}
}

func runDaemonE2EAgentDefinitionLifecycleParity(t *testing.T) {
	t.Helper()

	configSeed := agentDefinitionE2EConfigSeed(t)
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: configSeed,
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "multi_agent_fixture.json"),
			FixtureAgent: "alpha",
			AgentName:    "parity-provider-fixture",
		}},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	const sourceName = "parity-coder"
	var cliCreated compozycontract.AgentPayload
	if err := harness.CLI.RunJSONInDir(
		ctx,
		harness.WorkspaceRoot,
		&cliCreated,
		"agent",
		"create",
		sourceName,
		"--workspace",
		harness.WorkspaceRoot,
		"--provider",
		acpmock.ProviderName,
		"--model",
		"model-v1",
		"--tool",
		"builtin__shell",
		"--prompt",
		"Write code.",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("CLI agent create error = %v", err)
	}

	t.Run("Should expose a CLI create through HTTP", func(t *testing.T) {
		// not parallel: lifecycle steps share one ordered runtime state.
		var response compozycontract.AgentResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodGet,
			agentDefinitionE2EPath(sourceName, harness.WorkspaceRoot),
			nil,
			&response,
		); err != nil {
			t.Fatalf("HTTP get CLI-created agent error = %v", err)
		}
		if !reflect.DeepEqual(agentDefinitionE2EProjection(response.Agent), agentDefinitionE2EProjection(cliCreated)) {
			t.Fatalf("HTTP agent = %#v, want CLI parity %#v", response.Agent, cliCreated)
		}
	})

	updateRequest := compozycontract.UpdateAgentRequest{
		Workspace: harness.WorkspaceRoot,
		Agent: compozycontract.CreateAgentPayload{
			Name: sourceName, Provider: acpmock.ProviderName, Model: "model-v2",
			Tools: []string{"builtin__shell"}, Prompt: "Review code.",
		},
		ExpectedDigest: cliCreated.DefinitionDigest,
	}
	var httpUpdated compozycontract.AgentResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodPut,
		"/api/agents/"+url.PathEscape(sourceName),
		updateRequest,
		&httpUpdated,
	); err != nil {
		t.Fatalf("HTTP agent update error = %v", err)
	}

	t.Run("Should expose an HTTP update through CLI info", func(t *testing.T) {
		// not parallel: lifecycle steps share one ordered runtime state.
		var cliInfo compozycontract.AgentPayload
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&cliInfo,
			"agent",
			"info",
			sourceName,
			"--workspace",
			harness.WorkspaceRoot,
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI agent info error = %v", err)
		}
		if !reflect.DeepEqual(agentDefinitionE2EProjection(cliInfo), agentDefinitionE2EProjection(httpUpdated.Agent)) {
			t.Fatalf("CLI info = %#v, want HTTP parity %#v", cliInfo, httpUpdated.Agent)
		}
	})

	const duplicateName = "parity-reviewer"
	duplicateRequest := compozycontract.DuplicateAgentRequest{
		Name:      duplicateName,
		Workspace: harness.WorkspaceRoot,
		Overrides: &compozycontract.DuplicateAgentOverrides{Model: "model-review"},
	}
	var udsDuplicated compozycontract.AgentResponse
	if err := harness.UDSJSON(
		ctx,
		http.MethodPost,
		"/api/agents/"+url.PathEscape(sourceName)+"/duplicate",
		duplicateRequest,
		&udsDuplicated,
	); err != nil {
		t.Fatalf("UDS agent duplicate error = %v", err)
	}

	t.Run("Should expose an identical UDS duplicate through every read surface", func(t *testing.T) {
		// not parallel: lifecycle steps share one ordered runtime state.
		var httpInfo compozycontract.AgentResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodGet,
			agentDefinitionE2EPath(duplicateName, harness.WorkspaceRoot),
			nil,
			&httpInfo,
		); err != nil {
			t.Fatalf("HTTP duplicated agent info error = %v", err)
		}
		var udsInfo compozycontract.AgentResponse
		if err := harness.UDSJSON(
			ctx,
			http.MethodGet,
			agentDefinitionE2EPath(duplicateName, harness.WorkspaceRoot),
			nil,
			&udsInfo,
		); err != nil {
			t.Fatalf("UDS duplicated agent info error = %v", err)
		}
		var cliInfo compozycontract.AgentPayload
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&cliInfo,
			"agent",
			"info",
			duplicateName,
			"--workspace",
			harness.WorkspaceRoot,
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI duplicated agent info error = %v", err)
		}
		want := agentDefinitionE2EProjection(udsDuplicated.Agent)
		for surface, got := range map[string]agentDefinitionE2EView{
			"HTTP": agentDefinitionE2EProjection(httpInfo.Agent),
			"UDS":  agentDefinitionE2EProjection(udsInfo.Agent),
			"CLI":  agentDefinitionE2EProjection(cliInfo),
		} {
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s duplicate = %#v, want %#v", surface, got, want)
			}
		}
	})

	conflictPath := "/api/agents/" + url.PathEscape(sourceName) + "/duplicate"
	httpConflict := agentDefinitionE2ERequestError(
		t,
		ctx,
		harness.HTTPClient,
		harness.HTTPURL(conflictPath),
		http.MethodPost,
		duplicateRequest,
	)
	udsConflict := agentDefinitionE2ERequestError(
		t,
		ctx,
		harness.UDSClient,
		harness.UDSURL(conflictPath),
		http.MethodPost,
		duplicateRequest,
	)
	if httpConflict.Status != http.StatusConflict || udsConflict.Status != http.StatusConflict ||
		httpConflict.Payload.Error != udsConflict.Payload.Error {
		t.Fatalf("duplicate conflicts = HTTP %#v / UDS %#v, want identical 409", httpConflict, udsConflict)
	}
	_, cliConflictStderr, cliConflictErr := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"agent",
		"duplicate",
		sourceName,
		duplicateName,
		"--workspace",
		harness.WorkspaceRoot,
		"-o",
		"json",
	)
	assertAgentDefinitionE2ECLIError(
		t,
		cliConflictErr,
		cliConflictStderr,
		agentidentity.ExitIdentityInvalid,
		httpConflict.Payload.Error,
	)

	var deleted compozycontract.DeleteAgentResponse
	if err := harness.CLI.RunJSONInDir(
		ctx,
		harness.WorkspaceRoot,
		&deleted,
		"agent",
		"delete",
		duplicateName,
		"--workspace",
		harness.WorkspaceRoot,
		"--yes",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("CLI agent delete error = %v", err)
	}
	if deleted.Name != duplicateName || deleted.Origin != compozycontract.AgentOriginWorkspace {
		t.Fatalf("CLI delete = %#v, want workspace duplicate", deleted)
	}

	stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
	if err := harness.Stop(stopCtx); err != nil {
		stopCancel()
		t.Fatalf("stop runtime before restart error = %v", err)
	}
	stopCancel()

	restarted := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		BinaryPath: harness.BinaryPath,
		HomePaths:  harness.HomePaths,
		ConfigSeed: configSeed,
		Workspace:  e2etest.WorkspaceSeedOptions{Root: harness.WorkspaceRoot},
	})

	notFoundPath := agentDefinitionE2EPath(duplicateName, restarted.WorkspaceRoot)
	httpNotFound := agentDefinitionE2ERequestError(
		t,
		ctx,
		restarted.HTTPClient,
		restarted.HTTPURL(notFoundPath),
		http.MethodGet,
		nil,
	)
	udsNotFound := agentDefinitionE2ERequestError(
		t,
		ctx,
		restarted.UDSClient,
		restarted.UDSURL(notFoundPath),
		http.MethodGet,
		nil,
	)
	if httpNotFound.Status != http.StatusNotFound || udsNotFound.Status != http.StatusNotFound ||
		httpNotFound.Payload.Error != udsNotFound.Payload.Error {
		t.Fatalf("post-restart not found = HTTP %#v / UDS %#v, want identical 404", httpNotFound, udsNotFound)
	}
	_, cliNotFoundStderr, cliNotFoundErr := restarted.CLI.RunInDir(
		ctx,
		restarted.WorkspaceRoot,
		"agent",
		"info",
		duplicateName,
		"--workspace",
		restarted.WorkspaceRoot,
		"-o",
		"json",
	)
	assertAgentDefinitionE2ECLIError(
		t,
		cliNotFoundErr,
		cliNotFoundStderr,
		agentidentity.ExitUnavailable,
		httpNotFound.Payload.Error,
	)
}

func agentDefinitionE2EConfigSeed(t *testing.T) e2etest.ConfigSeedOptions {
	t.Helper()

	driverPath, err := acpmock.DefaultDriverPath()
	if err != nil {
		t.Fatalf("resolve ACP mock driver path: %v", err)
	}

	return e2etest.ConfigSeedOptions{
		DefaultProvider: acpmock.ProviderName,
		Providers: map[string]compozyconfig.ProviderConfig{
			acpmock.ProviderName: acpmock.ProviderConfig(driverPath),
		},
	}
}

func approveAgentDefinitionFixture(t *testing.T, harness *e2etest.RuntimeHarness, name string) string {
	t.Helper()
	dir := filepath.Join(
		compozyconfig.DirName,
		compozyconfig.ProfilesDirName,
		compozyconfig.DefaultProfileDirName,
		compozyconfig.AgentsDirName,
		name,
	)
	file := filepath.Join(dir, compozyconfig.AgentDefinitionFileName)
	e2etest.ApproveProjectFiles(t, harness.HomePaths, harness.WorkspaceRoot, file)
	harness.Restart(t)
	return filepath.Join(harness.WorkspaceRoot, dir)
}

func agentDefinitionE2EInfo(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	name string,
) compozycontract.AgentPayload {
	t.Helper()
	var shown compozycontract.AgentPayload
	if err := harness.CLI.RunJSONInDir(
		ctx, harness.WorkspaceRoot, &shown,
		"agent", "info", name, "--workspace", harness.WorkspaceRoot, "-o", "json",
	); err != nil {
		t.Fatalf("CLI agent info %s error = %v", name, err)
	}
	return shown
}

type agentDefinitionE2EView struct {
	Name             string
	Provider         string
	Model            string
	Prompt           string
	Origin           compozycontract.AgentOrigin
	WorkspaceID      string
	DefinitionDigest string
	Tools            []string
}

func agentDefinitionE2EProjection(agent compozycontract.AgentPayload) agentDefinitionE2EView {
	return agentDefinitionE2EView{
		Name:             agent.Name,
		Provider:         agent.Provider,
		Model:            agent.Model,
		Prompt:           agent.Prompt,
		Origin:           agent.Origin,
		WorkspaceID:      agent.WorkspaceID,
		DefinitionDigest: agent.DefinitionDigest,
		Tools:            append([]string(nil), agent.Tools...),
	}
}
func agentDefinitionE2EPath(name string, workspace string) string {
	return "/api/agents/" + url.PathEscape(name) + "?workspace=" + url.QueryEscape(workspace)
}

type agentDefinitionE2EError struct {
	Status  int
	Payload compozycontract.ErrorPayload
}

type agentDefinitionE2EToolError struct {
	Status  int
	Payload compozycontract.ToolErrorResponse
}

func agentDefinitionE2ERequestError(
	t *testing.T,
	ctx context.Context,
	client *http.Client,
	target string,
	method string,
	body any,
) agentDefinitionE2EError {
	t.Helper()

	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("json.Marshal(%s %s body) error = %v", method, target, err)
		}
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		t.Fatalf("http.NewRequestWithContext(%s %s) error = %v", method, target, err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("HTTP client %s %s error = %v", method, target, err)
	}
	payload, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatalf("read/close %s %s response error = %v", method, target, err)
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		t.Fatalf("%s %s status = %d, want error; body=%s", method, target, response.StatusCode, payload)
	}
	var errorPayload compozycontract.ErrorPayload
	if err := json.Unmarshal(payload, &errorPayload); err != nil {
		t.Fatalf("json.Unmarshal(%s %s error) = %v; body=%s", method, target, err, payload)
	}
	return agentDefinitionE2EError{Status: response.StatusCode, Payload: errorPayload}
}

func agentDefinitionE2EToolRequestError(
	t *testing.T,
	ctx context.Context,
	client *http.Client,
	target string,
	body compozycontract.ToolInvokeRequest,
) agentDefinitionE2EToolError {
	t.Helper()

	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("json.Marshal(native tool request) error = %v", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("http.NewRequestWithContext(native tool request) error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("HTTP native tool request error = %v", err)
	}
	responsePayload, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatalf("read/close native tool response error = %v", err)
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		t.Fatalf("native tool status = %d, want error; body=%s", response.StatusCode, responsePayload)
	}
	var errorPayload compozycontract.ToolErrorResponse
	if err := json.Unmarshal(responsePayload, &errorPayload); err != nil {
		t.Fatalf("json.Unmarshal(native tool error) = %v; body=%s", err, responsePayload)
	}
	return agentDefinitionE2EToolError{Status: response.StatusCode, Payload: errorPayload}
}

func assertReservedAgentHTTPError(t *testing.T, got agentDefinitionE2EError) {
	t.Helper()

	if got.Status != http.StatusUnprocessableEntity || got.Payload.Diagnostic == nil ||
		got.Payload.Diagnostic.Code != compozycontract.CodeAgentNameReserved {
		t.Fatalf("reserved agent mutation = %#v, want 422 agent_name_reserved", got)
	}
}

func assertReservedAgentCLIError(t *testing.T, err error, stderr string) {
	t.Helper()

	_, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		t.Fatalf("reserved CLI error = %T %[1]v, want *exec.ExitError", err)
	}
	var payload compozycontract.ErrorPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &payload); err != nil {
		t.Fatalf("json.Unmarshal(reserved CLI stderr) = %v; stderr=%s", err, stderr)
	}
	if payload.Diagnostic == nil || payload.Diagnostic.Code != compozycontract.CodeAgentNameReserved {
		t.Fatalf("reserved CLI payload = %#v, want agent_name_reserved", payload)
	}
}

func assertAgentDefinitionE2ECLIError(
	t *testing.T,
	err error,
	stderr string,
	wantExit int,
	wantMessage string,
) {
	t.Helper()

	exitErr, exitErrMatched := errors.AsType[*exec.ExitError](err)
	if !exitErrMatched {
		t.Fatalf("CLI error = %T %[1]v, want *exec.ExitError", err)
	}
	if exitErr.ExitCode() != wantExit {
		t.Fatalf("CLI exit code = %d, want %d; stderr=%s", exitErr.ExitCode(), wantExit, stderr)
	}
	var payload compozycontract.ErrorPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &payload); err != nil {
		t.Fatalf("json.Unmarshal(CLI stderr) = %v; stderr=%s", err, stderr)
	}
	if payload.Error != wantMessage {
		t.Fatalf("CLI error = %q, want %q", payload.Error, wantMessage)
	}
}

// TestDaemonE2EAgentFallbackChain walks E2E-002: an agent chain authored through the CLI
// moves a work session to its second seat when seat one refuses before ACP acceptance.
func TestDaemonE2EAgentFallbackChain(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should bind the work session on the next seat and record the attempt", func(t *testing.T) {
		t.Parallel()
		runDaemonE2EAgentFallbackChain(t)
	})

	t.Run(
		"Should expose each attempt's ledger row through compozy logs before that attempt starts",
		func(t *testing.T) { // IT-008
			t.Parallel()
			runDaemonE2EAgentFallbackLedgerOrder(t)
		},
	)
}

// runDaemonE2EAgentFallbackLedgerOrder reads the ledger through the public logs surface
// from inside each provider launch: every seat is a script that first runs
// `compozy logs --type session.fallback.used -o json` against the live daemon; seats zero
// and one then exit before ACP (refused), and seat two execs the mock agent (accepted).
func runDaemonE2EAgentFallbackLedgerOrder(t *testing.T) {
	t.Helper()

	const seatProvider = "acpmock-ledger-seat"
	seatsDir := t.TempDir()
	seatPath := func(seat int) string { return filepath.Join(seatsDir, fmt.Sprintf("seat-%d.sh", seat)) }
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Roles.AutoTitle.Enabled = false
			cfg.Providers[seatProvider] = acpmock.ProviderConfig(seatPath(0))
		}},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "auto_title_fixture.json"),
			FixtureAgent: "auto-title-agent",
			AgentName:    "auto-title-agent",
		}},
	})
	registration, ok := harness.MockAgentRegistration("auto-title-agent")
	if !ok {
		t.Fatal("MockAgentRegistration(auto-title-agent) = missing, want present")
	}
	for seat := range 3 {
		tail := "exit 1"
		if seat == 2 {
			tail = "exec " + registration.Command + ` "$@"`
		}
		script := fmt.Sprintf("#!/bin/sh\nCOMPOZY_HOME=%s %s logs --type session.fallback.used -o json > %s 2>&1\n%s\n",
			shellQuote(harness.HomePaths.HomeDir), shellQuote(harness.BinaryPath),
			shellQuote(seatPath(seat)+".logs.json"), tail)
		if err := os.WriteFile(seatPath(seat), []byte(script), 0o755); err != nil {
			t.Fatalf("WriteFile(seat %d) error = %v", seat, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	var created compozycontract.AgentPayload
	if err := harness.CLI.RunJSONInDir(
		ctx, harness.WorkspaceRoot, &created,
		"agent", "create", "ledger-reviewer",
		"--workspace", harness.WorkspaceRoot,
		"--provider", seatProvider,
		"--model", "fallback-title-model",
		"--prompt", "Review code.",
		"--fallback-route", "provider="+seatProvider+",model=fallback-title-model,command="+seatPath(1),
		"--fallback-route", "provider="+seatProvider+",model=fallback-title-model,command="+seatPath(2),
		"-o", "json",
	); err != nil {
		t.Fatalf("CLI agent create --fallback-route error = %v", err)
	}
	approveAgentDefinitionFixture(t, harness, "ledger-reviewer")
	session := createFixtureBackedSession(t, ctx, harness, "ledger-reviewer", "ledger order")
	if _, err := harness.PromptSession(ctx, session.ID, "Implement checkout retry fencing"); err != nil {
		t.Fatalf("PromptSession(ledger order) error = %v", err)
	}

	for seat := range 3 {
		raw, err := os.ReadFile(seatPath(seat) + ".logs.json")
		if err != nil {
			t.Fatalf("ReadFile(seat %d logs) error = %v", seat, err)
		}
		var observed []compozycontract.LogEventPayload
		if err := json.Unmarshal(raw, &observed); err != nil {
			t.Fatalf("json.Unmarshal(seat %d logs) error = %v\n%s", seat, err, raw)
		}
		attempts := make([]float64, 0, len(observed))
		for _, event := range observed {
			var content map[string]any
			if err := json.Unmarshal(event.Content, &content); err != nil {
				t.Fatalf("json.Unmarshal(seat %d event) error = %v", seat, err)
			}
			if event.SessionID != session.ID {
				t.Fatalf("seat %d observed event for session %q, want %q", seat, event.SessionID, session.ID)
			}
			attempt, _ := content["attempt"].(float64)
			attempts = append(attempts, attempt)
		}
		if len(attempts) != seat || (seat > 0 && !slices.Contains(attempts, float64(seat))) {
			t.Fatalf("seat %d observed attempts %v, want rows 1..%d already committed", seat, attempts, seat)
		}
	}

	var logs compozycontract.LogsListResponse
	logsPath := "/api/logs?session_id=" + url.QueryEscape(session.ID) + "&type=session.fallback.used&limit=10"
	if err := harness.UDSJSON(ctx, http.MethodGet, logsPath, nil, &logs); err != nil {
		t.Fatalf("GET /api/logs session.fallback.used error = %v", err)
	}
	fingerprints := map[float64]any{}
	for _, event := range logs.Events {
		var content map[string]any
		if err := json.Unmarshal(event.Content, &content); err != nil {
			t.Fatalf("json.Unmarshal(logs event) error = %v", err)
		}
		fingerprints[content["attempt"].(float64)] = content["provider_command_fingerprint"]
	}
	if len(logs.Events) != 2 || fingerprints[1] != compozyconfig.CommandFingerprint(seatPath(1)) ||
		fingerprints[2] != compozyconfig.CommandFingerprint(seatPath(2)) {
		t.Fatalf(
			"GET /api/logs session.fallback.used = %#v, want attempts 1 and 2 with their seat fingerprints",
			logs.Events,
		)
	}
	current, err := harness.GetSession(ctx, session.ID)
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	if effective := current.Runtime.Effective; effective == nil || effective.Provider != seatProvider {
		t.Fatalf("runtime.effective = %#v, want the accepted %s route", effective, seatProvider)
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func runDaemonE2EAgentFallbackChain(t *testing.T) {
	t.Helper()

	const seatProvider = "acpmock-seat"
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Roles.AutoTitle.Enabled = false
			cfg.Providers[seatProvider] = acpmock.ProviderConfig("/missing/compozy-seat-one")
		}},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "auto_title_fixture.json"),
			FixtureAgent: "auto-title-agent",
			AgentName:    "auto-title-agent",
		}},
	})
	registration, ok := harness.MockAgentRegistration("auto-title-agent")
	if !ok {
		t.Fatal("MockAgentRegistration(auto-title-agent) = missing, want present")
	}
	seatTwo := registration.Command
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	var created compozycontract.AgentPayload
	if err := harness.CLI.RunJSONInDir(
		ctx, harness.WorkspaceRoot, &created,
		"agent", "create", "seat-reviewer",
		"--workspace", harness.WorkspaceRoot,
		"--provider", seatProvider,
		"--model", "fallback-title-model",
		"--prompt", "Review code.",
		"--fallback-route", "provider="+seatProvider+",model=fallback-title-model,command="+seatTwo,
		"-o", "json",
	); err != nil {
		t.Fatalf("CLI agent create --fallback-route error = %v", err)
	}
	pending := agentDefinitionE2EInfo(t, ctx, harness, "seat-reviewer")
	if len(pending.FallbackChain) != 1 || pending.FallbackChain[0].Provider != seatProvider ||
		pending.FallbackChain[0].Model != "fallback-title-model" || pending.FallbackChain[0].Command != "" ||
		pending.FallbackChain[0].CommandFingerprint != "" {
		t.Fatalf("unapproved fallback_chain = %#v, want provider and model without a command", pending.FallbackChain)
	}
	approveAgentDefinitionFixture(t, harness, "seat-reviewer")
	shown := agentDefinitionE2EInfo(t, ctx, harness, "seat-reviewer")
	if len(shown.FallbackChain) != 1 || shown.FallbackChain[0].CommandFingerprint !=
		compozyconfig.CommandFingerprint(seatTwo) {
		t.Fatalf("agent fallback_chain = %#v, want the seat-two route", shown.FallbackChain)
	}

	session := createFixtureBackedSession(t, ctx, harness, "seat-reviewer", "quota test")
	if _, err := harness.PromptSession(ctx, session.ID, "Implement checkout retry fencing"); err != nil {
		t.Fatalf("PromptSession(seat one refused) error = %v", err)
	}

	var logs compozycontract.LogsListResponse
	logsPath := "/api/logs?session_id=" + url.QueryEscape(session.ID) + "&type=session.fallback.used&limit=10"
	if err := harness.UDSJSON(ctx, http.MethodGet, logsPath, nil, &logs); err != nil {
		t.Fatalf("UDS session.fallback.used logs error = %v", err)
	}
	if len(logs.Events) != 1 {
		t.Fatalf("session.fallback.used events = %#v, want one", logs.Events)
	}
	var content map[string]any
	if err := json.Unmarshal(logs.Events[0].Content, &content); err != nil {
		t.Fatalf("json.Unmarshal(session.fallback.used) error = %v", err)
	}
	if content["agent"] != "seat-reviewer" || content["attempt"] != float64(1) ||
		content["provider_command_fingerprint"] != compozyconfig.CommandFingerprint(seatTwo) {
		t.Fatalf("session.fallback.used content = %#v, want attempt 1 on seat two", content)
	}
	if strings.Contains(string(logs.Events[0].Content), registration.FixturePath) {
		t.Fatalf("session.fallback.used leaked the raw command: %s", logs.Events[0].Content)
	}
	current, err := harness.GetSession(ctx, session.ID)
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	if effective := current.Runtime.Effective; effective == nil || effective.Provider != seatProvider {
		t.Fatalf("runtime.effective = %#v, want the accepted %s route", effective, seatProvider)
	}
}

func TestDaemonE2EHeartbeatSourceCatalog(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should list a script and show successful source status after a check [E2E-002]", func(t *testing.T) {
		t.Parallel()
		seed := agentDefinitionE2EConfigSeed(t)
		harness := e2etest.StartRuntimeHarness(
			t,
			&e2etest.RuntimeHarnessOptions{
				ConfigSeed: seed,
				MockAgents: []e2etest.MockAgentSpec{
					{
						FixturePath:  mockFixturePath(t, "multi_agent_fixture.json"),
						FixtureAgent: "alpha",
						AgentName:    "source-provider-fixture",
					},
				},
			},
		)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		const name = "source-catalog-agent"
		run := func(result any, args ...string) {
			t.Helper()
			if err := harness.CLI.RunJSONInDir(ctx, harness.WorkspaceRoot, result, args...); err != nil {
				t.Fatal(err)
			}
		}
		var created compozycontract.AgentPayload
		run(
			&created,
			"agent",
			"create",
			name,
			"--workspace",
			harness.WorkspaceRoot,
			"--kind",
			"always_on",
			"--provider",
			acpmock.ProviderName,
			"--model",
			"model-v1",
			"--prompt",
			"Review incoming items.",
			"-o",
			"json",
		)
		dir := filepath.Join(harness.WorkspaceRoot, compozyconfig.DirName, compozyconfig.ProfilesDirName,
			"default", compozyconfig.AgentsDirName, name)
		if err := os.MkdirAll(filepath.Join(dir, "sources"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "sources", "updates"),
			[]byte("#!/bin/sh\nprintf '{\"items\":[]}'\n"),
			0700,
		); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "HEARTBEAT.md"),
			[]byte(
				"---\nversion: 1\nenabled: true\ncontext:\n  include: []\n  sources:\n    - id: updates\n      script: updates\n---\n",
			),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		var catalog compozycontract.HeartbeatSourceCatalogPayload
		run(&catalog, "agent", "heartbeat", "sources", name, "--workspace", harness.WorkspaceRoot, "-o", "json")
		if len(catalog.Scripts) != 1 || catalog.Limits.MaxItems == 0 {
			t.Fatalf("catalog=%+v", catalog)
		}
		var approval map[string]any
		run(
			&approval,
			"agent",
			"heartbeat",
			"sources",
			"approve",
			name,
			"updates",
			"--workspace",
			harness.WorkspaceRoot,
			"--yes",
			"-o",
			"json",
		)
		var instance compozycontract.AgentInstanceResponse
		run(&instance, "agent", "instance", "create", name, "--workspace", harness.WorkspaceRoot, "-o", "json")
		run(&instance, "agent", "instance", "checks", "on", name, "--workspace", harness.WorkspaceRoot, "-o", "json")
		var check map[string]any
		run(&check, "agent", "instance", "check", name, "--workspace", harness.WorkspaceRoot, "-o", "json")
		run(&instance, "agent", "instance", "show", name, "--workspace", harness.WorkspaceRoot, "-o", "json")
		if len(instance.Instance.Sources) != 1 || instance.Instance.Sources[0].Status != "ok" {
			t.Fatalf("instance sources=%+v check=%v", instance.Instance.Sources, check)
		}
	})
}

func TestDaemonE2ECheckInProposalPickCLI(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Run("Should complete the operator pick golden path [E2E-001]", func(t *testing.T) {
		data, err := os.ReadFile(mockFixturePath(t, "multi_agent_fixture.json"))
		if err != nil {
			t.Fatal(err)
		}
		var fixture acpmock.Fixture
		if err := json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
		fixture.Agents = fixture.Agents[:1]
		fixture.Agents[0].ConfigOptions = []acpmock.SessionConfigOptionFixture{
			{
				ID:       "mode",
				Name:     "Mode",
				Category: "mode",
				Current:  "read-only",
				Values:   []acpmock.SessionConfigOptionValueFixture{{Value: "read-only"}},
			},
			{
				ID:       "model",
				Name:     "Model",
				Category: "model",
				Current:  "model-v1",
				Values:   []acpmock.SessionConfigOptionValueFixture{{Value: "model-v1"}},
			},
		}
		fixture.Agents[0].Turns = []acpmock.TurnFixture{
			{
				Name:  "proposal",
				Match: acpmock.TurnMatch{TurnSource: acp.PromptTurnSourceUser},
				Steps: []acpmock.Step{
					{
						Kind: acpmock.StepKindAssistant,
						Text: `{"proposals":[{"title":"Write report","body":"Review evidence","item_keys":["source:incoming:1"],"action":"report"},{"title":"Review manually","body":"Review this separately","item_keys":["source:incoming:2"]}]}`,
					},
				},
			},
		}
		path := filepath.Join(t.TempDir(), "pick-fixture.json")
		data, err = json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		harness := e2etest.StartRuntimeHarness(
			t,
			&e2etest.RuntimeHarnessOptions{
				ConfigSeed: agentDefinitionE2EConfigSeed(t),
				MockAgents: []e2etest.MockAgentSpec{
					{FixturePath: path, FixtureAgent: fixture.Agents[0].Name, AgentName: "pick-provider"},
				},
			},
		)
		registration, ok := harness.MockAgentRegistration("pick-provider")
		if !ok {
			t.Fatal("MockAgentRegistration(pick-provider) = missing, want present")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		run := func(result any, args ...string) {
			t.Helper()
			if err := harness.CLI.RunJSONInDir(ctx, harness.WorkspaceRoot, result, args...); err != nil {
				t.Fatal(err)
			}
		}
		var agent compozycontract.AgentPayload
		run(
			&agent,
			"agent",
			"create",
			"pick-agent",
			"--workspace",
			harness.WorkspaceRoot,
			"--kind",
			"always_on",
			"--provider",
			acpmock.ProviderName,
			"--command",
			registration.Command,
			"--model",
			"model-v1",
			"--prompt",
			"Review incoming evidence.",
			"-o",
			"json",
		)
		dir := approveAgentDefinitionFixture(t, harness, "pick-agent")
		if err := os.MkdirAll(filepath.Join(dir, "sources"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "sources", "incoming"),
			[]byte(
				"#!/bin/sh\nprintf '{\"items\":[{\"key\":\"1\",\"title\":\"Incoming evidence\"},{\"key\":\"2\",\"title\":\"Separate evidence\"}]}'\n",
			),
			0700,
		); err != nil {
			t.Fatal(err)
		}
		policy := []byte(
			"---\nversion: 1\ncontext:\n  include: []\n  sources:\n    - id: incoming\n      script: incoming\nactions:\n  - id: report\n    title: Report\n    instructions: Write a report from the evidence.\n    auto_accept: true\n---\nReport a useful finding.\n",
		)
		policyPath := filepath.Join(t.TempDir(), "HEARTBEAT.md")
		if err := os.WriteFile(policyPath, policy, 0600); err != nil {
			t.Fatal(err)
		}
		var written map[string]any
		run(
			&written,
			"agent",
			"heartbeat",
			"write",
			"pick-agent",
			"--file",
			policyPath,
			"--approve-authority",
			"--yes",
			"--workspace",
			harness.WorkspaceRoot,
			"-o",
			"json",
		)
		var approval map[string]any
		run(
			&approval,
			"agent",
			"heartbeat",
			"sources",
			"approve",
			"pick-agent",
			"incoming",
			"--workspace",
			harness.WorkspaceRoot,
			"--yes",
			"-o",
			"json",
		)
		var validation map[string]any
		run(
			&validation,
			"agent",
			"heartbeat",
			"validate",
			"pick-agent",
			"--file",
			policyPath,
			"--workspace",
			harness.WorkspaceRoot,
			"-o",
			"json",
		)
		var instance compozycontract.AgentInstanceResponse
		run(&instance, "agent", "instance", "create", "pick-agent", "--workspace", harness.WorkspaceRoot, "-o", "json")
		var check map[string]any
		run(&check, "agent", "instance", "check", instance.Instance.ID, "-o", "json")
		var checks compozycontract.AgentInstanceCheckInsResponse
		run(&checks, "agent", "instance", "check-ins", instance.Instance.ID, "-o", "json")
		if len(checks.CheckIns) == 0 {
			t.Fatalf("check-ins=%+v", checks)
		}
		run(
			&checks,
			"agent",
			"instance",
			"check-ins",
			instance.Instance.ID,
			"--occurrence",
			checks.CheckIns[0].OccurrenceID,
			"-o",
			"json",
		)
		var reports compozycontract.AgentInstanceReportsResponse
		run(&reports, "agent", "instance", "reports", instance.Instance.ID, "-o", "json")
		if len(reports.Reports) == 0 || len(reports.Reports[0].Proposals) != 2 || len(reports.Reports[0].Picks) != 1 {
			t.Fatalf("reports=%+v", reports)
		}
		for i, itemKey := range []string{"source:incoming:1", "source:incoming:2"} {
			if got := reports.Reports[0].Proposals[i].ItemKeys; !slices.Equal(got, []string{itemKey}) {
				t.Fatalf("proposal %d item keys = %v, want [%s]", i+1, got, itemKey)
			}
		}
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatal(err)
		}
		prompts := acpmock.PromptDiagnostics(records)
		if len(prompts) == 0 {
			t.Fatal("mock agent received no prompts")
		}
		for _, fragment := range []string{
			"Report a useful finding.",
			"Write a report from the evidence.",
			"source:incoming:1",
			"Incoming evidence",
			"source:incoming:2",
			"Separate evidence",
		} {
			if !strings.Contains(prompts[0].Prompt, fragment) {
				t.Fatalf("triage prompt missing %q", fragment)
			}
		}
		const jsonFence = "\n```json\n"
		start := strings.LastIndex(prompts[0].Prompt, jsonFence)
		if start < 0 {
			t.Fatal("triage prompt missing source JSON")
		}
		var digest struct {
			Items []struct {
				Key     string `json:"key"`
				Summary string `json:"summary"`
			} `json:"items"`
		}
		if err := json.NewDecoder(strings.NewReader(prompts[0].Prompt[start+len(jsonFence):])).
			Decode(&digest); err != nil {
			t.Fatalf("decode triage source JSON: %v", err)
		}
		summaries := make(map[string]string, len(digest.Items))
		for _, item := range digest.Items {
			if _, duplicate := summaries[item.Key]; duplicate {
				t.Fatalf("triage prompt repeats source item %q", item.Key)
			}
			summaries[item.Key] = item.Summary
		}
		for key, title := range map[string]string{
			"source:incoming:1": "Incoming evidence",
			"source:incoming:2": "Separate evidence",
		} {
			if !strings.Contains(summaries[key], title) {
				t.Fatalf("triage item %q summary = %q, want title %q", key, summaries[key], title)
			}
		}
		var picked compozycontract.AgentInstancePickResponse
		run(&picked, "agent", "instance", "pick", instance.Instance.ID, reports.Reports[0].ID, "2", "-o", "json")
		if picked.Pick.Actor != "operator" || picked.Pick.ProposalIndex != 1 {
			t.Fatalf("pick=%+v", picked)
		}
		_, stderr, err := harness.CLI.Run(
			ctx,
			"agent",
			"instance",
			"pick",
			instance.Instance.ID,
			reports.Reports[0].ID,
			"2",
			"-o",
			"json",
		)
		if err == nil || !strings.Contains(stderr, "proposal_already_picked") {
			t.Fatalf("repeat=%v stderr=%s", err, stderr)
		}
		var authority compozycontract.HeartbeatAuthorityPayload
		run(
			&authority,
			"agent",
			"heartbeat",
			"authority",
			"show",
			"pick-agent",
			"--workspace",
			harness.WorkspaceRoot,
			"-o",
			"json",
		)
		if authority.Status != "approved" {
			t.Fatalf("authority=%+v", authority)
		}
	})
}
