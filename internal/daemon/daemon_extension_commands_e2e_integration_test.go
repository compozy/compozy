//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"golang.org/x/sys/execabs"
)

const commandFixtureExtensionName = "cmd-fixture"

const paletteFixtureExtensionName = "notes"

func TestDaemonE2EExtensionContributedCommandsPreserveToolPolicy(t *testing.T) {
	t.Run(
		"Should preserve tool policy for contributed commands",
		testDaemonE2EExtensionContributedCommandsPreserveToolPolicy,
	)
}

// Invariant: the Go SDK fixture survives build, install, enable, catalog projection,
// declarative view invocation, and disable through the public runtime surfaces.
// Owner: daemon extension-to-command-palette integration.
// Canonical suite: extension command end-to-end integration tests.
func TestDaemonE2EExtensionCommandPaletteFixture(t *testing.T) {
	t.Run("Should project and remove the Go fixture atomically [IT-016,IT-019]", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
		defer cancel()
		repoRoot := extensionAuthoringE2ERepoRoot(t)
		binaryPath := buildStampedExtensionAuthoringBinary(t, ctx, repoRoot)
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			BinaryPath: binaryPath,
			ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				cfg.Extensions.Trust.AllowUnverified = true
				cfg.Tools.Policy.TrustedSources = append(
					cfg.Tools.Policy.TrustedSources,
					"extension:"+paletteFixtureExtensionName,
				)
			}},
			StartTimeout: 30 * time.Second,
		})

		sourceDir := filepath.Join(harness.WorkspaceRoot, "palette-fixture-go")
		fixtureDir := filepath.Join(repoRoot, "internal", "extension", "testdata", "palette-fixture-go")
		if err := copyDirectory(fixtureDir, sourceDir); err != nil {
			t.Fatalf("copy palette fixture error = %v", err)
		}
		configureExtensionAuthoringSDKReplaceWithoutShell(t, sourceDir, repoRoot)
		var build extensionpkg.BuildResult
		runExtensionAuthoringCLI(t, ctx, harness, &build, "extension", "build", sourceDir, "-o", "json")
		if len(build.Manifest.Resources.CmdPalette.Commands) != 3 ||
			len(build.Manifest.Resources.CmdPalette.Views) != 1 {
			t.Fatalf(
				"built palette fixture = %#v, want three commands and one view",
				build.Manifest.Resources.CmdPalette,
			)
		}

		var installed compozycontract.ExtensionPayload
		runExtensionAuthoringCLI(
			t, ctx, harness, &installed,
			"extension", "install", build.GenerationDir, "--allow-unverified", "--yes", "-o", "json",
		)
		var enabled compozycontract.ExtensionEnablementPayload
		runExtensionAuthoringCLI(
			t, ctx, harness, &enabled,
			"extension", "enable", paletteFixtureExtensionName, "-o", "json",
		)
		if !enabled.Enabled || enabled.Profile != "default" {
			t.Fatalf("enabled palette fixture = %#v, want active extension", enabled)
		}

		catalog := getPaletteFixtureCatalog(t, ctx, harness)
		ids := make([]string, 0, 3)
		for _, command := range catalog.Commands {
			if command.Source == "ext.notes" {
				ids = append(ids, string(command.ID))
			}
		}
		wantIDs := []string{"ext.notes.capture", "ext.notes.purge", "ext.notes.recent"}
		if !slices.Equal(ids, wantIDs) || !catalogHasPaletteFixtureSource(catalog) {
			t.Fatalf("enabled palette catalog = %#v, want ids %v and ext.notes source", catalog, wantIDs)
		}
		view := getPaletteFixtureView(t, ctx, harness)
		if view.ViewID != "ext.notes.recent" || view.Kind != "list" || len(view.Payload.Sections) != 1 {
			t.Fatalf("palette fixture view = %#v, want validated recent list", view)
		}

		var disabled compozycontract.ExtensionEnablementPayload
		runExtensionAuthoringCLI(
			t, ctx, harness, &disabled,
			"extension", "disable", paletteFixtureExtensionName, "-o", "json",
		)
		if disabled.Enabled || disabled.Profile != "default" {
			t.Fatalf("disabled palette fixture = %#v, want inactive extension", disabled)
		}
		after := getPaletteFixtureCatalog(t, ctx, harness)
		for _, command := range after.Commands {
			if command.Source == "ext.notes" {
				t.Fatalf("disabled palette catalog retained command %#v", command)
			}
		}
		if catalogHasPaletteFixtureSource(after) || after.CatalogRevision == catalog.CatalogRevision {
			t.Fatalf("disabled palette catalog = %#v, want removed source under a new revision", after)
		}
	})
}

func getPaletteFixtureJSON[T any](
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	path string,
) T {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, harness.HTTPURL(path), nil)
	if err != nil {
		t.Fatalf("create palette fixture request error = %v", err)
	}
	response, err := harness.HTTPClient.Do(request)
	if err != nil {
		t.Fatalf("get palette fixture error = %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatalf("read palette fixture response error = %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("palette fixture status = %d, want %d; body=%s", response.StatusCode, http.StatusOK, body)
	}
	var result T
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode palette fixture error = %v; body=%s", err, body)
	}
	return result
}

func getPaletteFixtureCatalog(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) compozycontract.CmdPaletteCommandsResponse {
	t.Helper()
	query := url.Values{"workspace": []string{harness.WorkspaceID}}
	path := "/api/cmd-palette/commands?" + query.Encode()
	return getPaletteFixtureJSON[compozycontract.CmdPaletteCommandsResponse](t, ctx, harness, path)
}

func catalogHasPaletteFixtureSource(catalog compozycontract.CmdPaletteCommandsResponse) bool {
	for _, source := range catalog.Sources {
		if source.Source == "ext.notes" {
			return true
		}
	}
	return false
}

func getPaletteFixtureView(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) compozycontract.CmdPaletteViewEnvelope {
	t.Helper()
	query := url.Values{"workspace": []string{harness.WorkspaceID}}
	path := "/api/cmd-palette/views/" + url.PathEscape("ext.notes.recent") + "?" + query.Encode()
	return getPaletteFixtureJSON[compozycontract.CmdPaletteViewEnvelope](t, ctx, harness, path)
}

func testDaemonE2EExtensionContributedCommandsPreserveToolPolicy(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	acpmock.RequireDriver(t)
	repoRoot := extensionAuthoringE2ERepoRoot(t)
	binaryPath := buildStampedExtensionAuthoringBinary(t, ctx, repoRoot)
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		BinaryPath: binaryPath,
		ConfigSeed: e2etest.ConfigSeedOptions{
			DefaultAgent: "command-operator",
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Extensions.Trust.AllowUnverified = true
				cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultAsk
				cfg.Tools.Policy.TrustedSources = append(
					cfg.Tools.Policy.TrustedSources,
					"extension:"+commandFixtureExtensionName,
				)
			},
		},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "permission_env_fixture.json"),
			FixtureAgent: "approver",
			AgentName:    "command-operator",
		}},
		StartTimeout: 30 * time.Second,
	})

	sourceDir := filepath.Join(harness.WorkspaceRoot, commandFixtureExtensionName)
	fixtureDir := filepath.Join(repoRoot, "internal", "extension", "testdata", "command-fixture-go")
	if err := copyDirectory(fixtureDir, sourceDir); err != nil {
		t.Fatalf("copy command fixture error = %v", err)
	}
	configureExtensionAuthoringSDKReplaceWithoutShell(t, sourceDir, repoRoot)
	var build extensionpkg.BuildResult
	runExtensionAuthoringCLI(t, ctx, harness, &build, "extension", "build", sourceDir, "-o", "json")
	assertCommandFixtureDescribe(t, ctx, build.GenerationDir)
	approvedTool, ok := build.Manifest.Resources.Tools["approved"]
	if !ok || !approvedTool.RequiresInteraction {
		t.Fatalf("built approved command = %#v, want requires_interaction", approvedTool)
	}
	var installed compozycontract.ExtensionPayload
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&installed,
		"extension", "install", build.GenerationDir, "--allow-unverified", "--yes", "-o", "json",
	)
	if installed.Name != commandFixtureExtensionName || !installed.Enabled {
		t.Fatalf("installed command fixture = %#v, want default-on extension", installed)
	}

	assertCommandFixtureDiscovery(t, ctx, harness)
	assertCommandFixtureFlatAndNestedExecution(t, ctx, harness)
	assertCommandFixtureApprovalParity(t, ctx, harness)
}

func assertCommandFixtureDescribe(t *testing.T, ctx context.Context, generationDir string) {
	t.Helper()
	command := execabs.CommandContext(ctx, filepath.Join(generationDir, "bin"), "__describe")
	output, err := command.Output()
	if err != nil {
		t.Fatalf("command fixture describe error = %v", err)
	}
	var payload extensioncontract.DescribePayload
	if err := json.Unmarshal(output, &payload); err != nil {
		t.Fatalf("decode command fixture describe error = %v; output=%s", err, output)
	}
	for _, descriptor := range payload.Tools {
		if descriptor.Handler == "approved" && descriptor.RequiresInteraction {
			return
		}
	}
	t.Fatalf("command fixture describe tools = %#v, want approved requires_interaction", payload.Tools)
}

func assertCommandFixtureDiscovery(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) {
	t.Helper()
	stdout, stderr, err := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"extension", "commands", commandFixtureExtensionName,
		"--workspace", harness.WorkspaceRoot,
	)
	if err != nil {
		t.Fatalf("extension commands human error = %v; stderr=%s", err, stderr)
	}
	for _, fragment := range []string{"review/", "Review fixture rounds", "review/fetch", "approved", "greet"} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("extension commands human output = %q, want %q", stdout, fragment)
		}
	}

	var commands []compozycontract.ExtensionCommandPayload
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&commands,
		"extension", "commands", commandFixtureExtensionName,
		"--workspace", harness.WorkspaceRoot,
		"-o", "json",
	)
	if len(commands) != 3 {
		t.Fatalf("structured command discovery = %#v, want three leaves", commands)
	}
	if commands[0].Verb != "approved" || !commands[0].ApprovalRequired ||
		commands[1].Verb != "greet" || commands[2].Verb != "review/fetch" {
		t.Fatalf("structured command discovery = %#v", commands)
	}
}

func assertCommandFixtureFlatAndNestedExecution(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) {
	t.Helper()
	stdout, stderr, err := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"extension", "exec", commandFixtureExtensionName,
		"--cmd", "greet", "--name", "Ada", "--workspace", harness.WorkspaceRoot,
	)
	if err != nil {
		t.Fatalf("extension exec greet human error = %v; stderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, "hello Ada #1") {
		t.Fatalf("extension exec greet human output = %q", stdout)
	}

	_, groupStderr, groupErr := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"extension", "exec", commandFixtureExtensionName,
		"--cmd", "review", "--workspace", harness.WorkspaceRoot,
	)
	if groupErr == nil || !strings.Contains(groupStderr, "review/fetch") {
		t.Fatalf("group execution error = %v; stderr=%q", groupErr, groupStderr)
	}

	var nested compozycontract.ToolInvokeResponse
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&nested,
		"extension", "exec", commandFixtureExtensionName,
		"--cmd", "review/fetch", "--round", "2", "--workspace", harness.WorkspaceRoot,
		"-o", "json",
	)
	if nested.ToolID != "ext__cmd_fixture__review_fetch" || nested.Result.Preview != "review round 2 #2" {
		t.Fatalf("nested execution response = %#v", nested)
	}
}

func assertCommandFixtureApprovalParity(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) {
	t.Helper()
	sessionID := createFixtureBackedSession(t, ctx, harness, "command-operator", "command-policy-session").ID
	toolID := toolspkg.ToolID("ext__cmd_fixture__approved")
	var toolView compozycontract.ToolResponse
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&toolView,
		"tool", "info", toolID.String(),
		"--workspace", harness.WorkspaceRoot,
		"--session", sessionID,
		"--agent", "command-operator",
		"-o", "json",
	)
	if !toolView.Tool.Descriptor.RequiresInteraction || !toolView.Tool.Decision.ApprovalRequired {
		t.Fatalf("approved command tool view = %#v, want interactive approval", toolView.Tool)
	}

	_, execDeniedStderr, execDeniedErr := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"extension", "exec", commandFixtureExtensionName,
		"--cmd", "approved", "--message", "ship",
		"--workspace", harness.WorkspaceRoot, "--session", sessionID,
		"--agent", "command-operator",
		"--approval-token", "not-approved",
	)
	if execDeniedErr == nil || !strings.Contains(strings.ToLower(execDeniedStderr), "approval") {
		t.Fatalf("unapproved command error = %v; stderr=%q", execDeniedErr, execDeniedStderr)
	}
	_, toolDeniedStderr, toolDeniedErr := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"tool", "invoke", toolID.String(),
		"--input", `{"message":"ship"}`,
		"--workspace", harness.WorkspaceRoot,
		"--session", sessionID,
		"--agent", "command-operator",
		"--approval-token", "not-approved",
	)
	if toolDeniedErr == nil || strings.TrimSpace(toolDeniedStderr) != strings.TrimSpace(execDeniedStderr) {
		t.Fatalf(
			"unapproved parity: exec error=%v stderr=%q; tool error=%v stderr=%q",
			execDeniedErr,
			execDeniedStderr,
			toolDeniedErr,
			toolDeniedStderr,
		)
	}

	var approval compozycontract.ToolApprovalResponse
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&approval,
		"tool", "approve", toolID.String(),
		"--input", `{"message":"ship"}`,
		"--workspace", harness.WorkspaceRoot,
		"--session", sessionID,
		"--agent", "command-operator",
		"-o", "json",
	)
	if strings.TrimSpace(approval.Approval.ApprovalToken) == "" {
		t.Fatalf("tool approval response = %#v, want token", approval)
	}

	var approved compozycontract.ToolInvokeResponse
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&approved,
		"extension", "exec", commandFixtureExtensionName,
		"--cmd", "approved", "--message", "ship",
		"--workspace", harness.WorkspaceRoot,
		"--session", sessionID,
		"--agent", "command-operator",
		"--approval-token", approval.Approval.ApprovalToken,
		"-o", "json",
	)
	if approved.ToolID != toolID || approved.Result.Preview != "approved ship #3" {
		t.Fatalf("approved execution response = %#v", approved)
	}

	var toolApproval compozycontract.ToolApprovalResponse
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&toolApproval,
		"tool", "approve", toolID.String(),
		"--input", `{"message":"ship"}`,
		"--workspace", harness.WorkspaceRoot,
		"--session", sessionID,
		"--agent", "command-operator",
		"-o", "json",
	)
	var toolApproved compozycontract.ToolInvokeResponse
	runExtensionAuthoringCLI(
		t,
		ctx,
		harness,
		&toolApproved,
		"tool", "invoke", toolID.String(),
		"--input", `{"message":"ship"}`,
		"--workspace", harness.WorkspaceRoot,
		"--session", sessionID,
		"--agent", "command-operator",
		"--approval-token", toolApproval.Approval.ApprovalToken,
		"-o", "json",
	)
	if toolApproved.ToolID != toolID || toolApproved.Result.Preview != "approved ship #4" {
		t.Fatalf("approved tool invocation response = %#v", toolApproved)
	}
}

// Invariants [IT-014, UT-066, IT-028]: first-turn extension access follows operator consent,
// and every operator surface observes and revokes the same rows.
// Owner and suite: daemon extension command integration, with a real tool host and SQLite.
func TestDaemonSwarmSessionToolGrants(t *testing.T) {
	t.Run("Should record one restriction notice without a grant in a spawned session", testSwarmGrantRestrictedSpawn)
	t.Run("Should grant on the first restricted lead turn and revoke across surfaces", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)
		const agent = "swarm-tool-grants"
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			ConfigSeed: e2etest.ConfigSeedOptions{PermissionMode: compozyconfig.PermissionModeApproveAll},
			MockAgents: []e2etest.MockAgentSpec{
				{
					FixturePath:  mockFixturePath(t, "swarm_tool_grants_fixture.json"),
					FixtureAgent: agent, AgentName: agent, Tools: []string{toolspkg.ToolIDSessionStatus.String()},
				},
				{
					FixturePath:  mockFixturePath(t, "swarm_tool_grants_fixture.json"),
					FixtureAgent: agent,
					AgentName:    "swarm-skill-reader",
					Tools:        []string{toolspkg.ToolIDSkillView.String()},
				},
			},
		})
		assertAgentSkillLoadLeavesToolGrantsEmpty(t, h)
		ctx := t.Context()
		created, err := h.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName: agent, Name: "grant lead", Workspace: h.WorkspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.WaitForSessionActive(ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		path := "/api/workspaces/" + h.WorkspaceID + "/sessions/" + created.ID
		assertSwarmSessionToolCallable(t, h, path, false)
		if _, err := h.PromptSession(ctx, created.ID, "/swarm Exercise the first restricted lead turn."); err != nil {
			t.Fatal(err)
		}
		assertSwarmProviderCalls(t, h, created.ID)
		assertSwarmSessionToolCallable(t, h, path, true)

		grant := assertSwarmGrantSurfaces(t, h, path, created.ID)
		assertDescribeSwarmToolGrants(t, h, created.ID, 1)
		assertSwarmGrantRevokeSurfaces(t, h, path, created.ID, grant.ID)
		assertSwarmSessionToolCallable(t, h, path, false)
		assertDescribeSwarmToolGrants(t, h, created.ID, 0)
		if _, err := h.PromptSession(ctx, created.ID, "/swarm Repeat the grant."); err != nil {
			t.Fatal(err)
		}
		assertSwarmSessionToolCallable(t, h, path, true)
	})
}

func assertSwarmSessionToolCallable(t *testing.T, h *e2etest.RuntimeHarness, path string, want bool) {
	t.Helper()
	list := getPaletteFixtureJSON[compozycontract.ToolsResponse](t, t.Context(), h, path+"/tools")
	if slices.ContainsFunc(list.Tools, func(tool compozycontract.ToolPayload) bool {
		return tool.Descriptor.Source.Kind == toolspkg.SourceExtension &&
			tool.Descriptor.Source.Owner != "swarm" && tool.Decision.Callable
	}) {
		t.Fatal("a foreign publisher's tool passed the restricted lead's allow-list")
	}
	if found := slices.ContainsFunc(list.Tools, func(tool compozycontract.ToolPayload) bool {
		return tool.Descriptor.ToolID == "ext__swarm__start" && tool.Decision.Callable
	}); found != want {
		t.Fatalf("ext__swarm__start callable = %t, want %t", found, want)
	}
}

func assertSwarmProviderCalls(t *testing.T, h *e2etest.RuntimeHarness, id string) {
	t.Helper()
	testutil.Eventually(t, "first lead call completes and agent revoke is refused", 15*time.Second, func() bool {
		result, err := h.SessionEvents(t.Context(), id)
		if err != nil {
			return false
		}
		var started, denied bool
		for _, stored := range result.Events {
			event, err := transcript.UnmarshalAgentEvent(string(stored.Content))
			if err != nil {
				continue
			}
			switch event.ToolCallID {
			case "first-swarm-tool":
				started = started || event.ToolStatus() == "completed"
			case "agent-grant-revoke":
				denied = denied || event.ToolStatus() == "failed"
			}
		}
		return started && denied
	})
}

func assertSwarmGrantSurfaces(
	t *testing.T, h *e2etest.RuntimeHarness, path, id string,
) store.SessionToolGrant {
	t.Helper()
	ctx := t.Context()
	httpList := getPaletteFixtureJSON[compozycontract.SessionToolGrantListResponse](t, ctx, h, path+"/tool-grants")
	var cli, native compozycontract.SessionToolGrantListResponse
	runExtensionAuthoringCLI(t, ctx, h, &cli, "session", "tool-grant", "list", id, "-o", "json")
	var invocation compozycontract.ToolInvokeResponse
	args := fmt.Sprintf(`{"session_id":%q}`, id)
	runExtensionAuthoringCLI(t, ctx, h, &invocation,
		"tool", "invoke", toolspkg.ToolIDSessionToolGrantList.String(), "--input", args, "-o", "json")
	if err := json.Unmarshal(invocation.Result.Structured, &native); err != nil {
		t.Fatal(err)
	}
	if len(httpList.Grants) != 1 || !reflect.DeepEqual(cli, httpList) || !reflect.DeepEqual(native, httpList) {
		t.Fatalf("grant surface rows: HTTP %+v; CLI %+v; native %+v", httpList, cli, native)
	}
	grant := httpList.Grants[0]
	if grant.Publisher != "swarm" || grant.Pattern != "ext__swarm__*" ||
		grant.Source != "skill:swarm/swarm" || grant.RevokedAt != nil {
		t.Fatalf("active tool grant = %+v", grant)
	}
	return grant
}

func assertDescribeSwarmToolGrants(t *testing.T, h *e2etest.RuntimeHarness, id string, count int) {
	t.Helper()
	var result compozycontract.ToolInvokeResponse
	args := fmt.Sprintf(`{"session_id":%q,"workspace":%q}`, id, h.WorkspaceID)
	runExtensionAuthoringCLI(t, t.Context(), h, &result,
		"tool", "invoke", toolspkg.ToolIDSessionDescribe.String(), "--input", args, "-o", "json")
	var describe struct {
		ToolGrants []store.SessionToolGrant `json:"tool_grants"`
	}
	if err := json.Unmarshal(result.Result.Structured, &describe); err != nil || len(describe.ToolGrants) != count {
		t.Fatalf("active describe grants = %+v, %v; want %d", describe.ToolGrants, err, count)
	}
}

func assertSwarmGrantRevokeSurfaces(t *testing.T, h *e2etest.RuntimeHarness, path, id, grantID string) {
	t.Helper()
	ctx := t.Context()
	deleteURL := h.HTTPURL(path + "/tool-grants/" + grantID)
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, deleteURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := h.HTTPClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var httpResult store.SessionToolGrantRevocation
	decodeErr := json.NewDecoder(response.Body).Decode(&httpResult)
	if err := errors.Join(decodeErr, response.Body.Close()); err != nil || response.StatusCode != http.StatusOK ||
		httpResult.ID != grantID || httpResult.RevokedAt.IsZero() {
		t.Fatalf("HTTP revoke status %d = %+v, %v", response.StatusCode, httpResult, err)
	}
	var invocation compozycontract.ToolInvokeResponse
	args := fmt.Sprintf(`{"session_id":%q,"grant_id":%q}`, id, grantID)
	runExtensionAuthoringCLI(t, ctx, h, &invocation,
		"tool", "invoke", toolspkg.ToolIDSessionToolGrantRevoke.String(), "--input", args, "-o", "json")
	var native, cli store.SessionToolGrantRevocation
	if err := json.Unmarshal(invocation.Result.Structured, &native); err != nil {
		t.Fatal(err)
	}
	runExtensionAuthoringCLI(t, ctx, h, &cli, "session", "tool-grant", "revoke", id, grantID, "-o", "json")
	if cli != httpResult || native != httpResult {
		t.Fatalf("idempotent revoke results: HTTP %+v; CLI %+v; native %+v", httpResult, cli, native)
	}
	_, stderr, err := h.CLI.RunInDir(
		ctx,
		h.WorkspaceRoot,
		"session",
		"tool-grant",
		"revoke",
		id,
		"unknown",
		"-o",
		"json",
	)
	if exit, ok := errors.AsType[*execabs.ExitError](err); !ok || exit.ExitCode() != 1 ||
		!strings.Contains(stderr, compozycontract.SessionToolGrantNotFoundCode) {
		t.Fatalf("unknown grant error = %v; stderr=%s", err, stderr)
	}
}

func testSwarmGrantRestrictedSpawn(t *testing.T) {
	t.Parallel()
	// The swarm skill is offered only while its provider runs as `compozy __internal extension-provider swarm`.
	// The test binary cannot serve that command, so this daemon needs a real compozy executable.
	_, manager, workspace := newSubagentDaemonWithExecutable(t, nil, e2etest.BuildCompozyBinary(t))
	swarmSkills := []string{"swarm"}
	parent, caller := startSubagentIntegrationParent(t, manager, workspace,
		store.SessionPermissionPolicy{Skills: swarmSkills})
	child, err := manager.Spawn(t.Context(), &session.SpawnOpts{
		ParentSessionID: parent.ID, ParentTurnID: caller.TurnID, AgentName: "subagent-test", SpawnRole: "subagent",
		PermissionPolicy: store.SessionPermissionPolicy{ToolsMode: store.PermissionList, Skills: swarmSkills},
		Subagent:         &hookspkg.SubagentSpawnPayload{Title: "Restricted lead", Role: "general", TaskChars: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := session.SendPromptOpts{
		Message: "/swarm Plan a restricted session", AllowCommands: true,
		MessageID: "restricted-swarm", IdempotencyKey: "restricted-swarm",
		Caller: session.PromptCaller{Kind: "human", ID: "operator", Source: "integration"},
	}
	first, err := manager.SendPrompt(t.Context(), child.ID, opts)
	if err != nil || first.ToolGrant == nil || first.ToolGrant.Applied || first.ToolGrant.Reason != "session_policy" {
		t.Fatalf("restricted admission = %+v, %v", first, err)
	}
	for range first.Events {
	}
	replay, err := manager.SendPrompt(t.Context(), child.ID, opts)
	if err != nil || !replay.Replayed || replay.ToolGrant == nil || *replay.ToolGrant != *first.ToolGrant {
		t.Fatalf("restricted admission replay = %+v, %v", replay, err)
	}
	if grants, err := manager.ListSessionToolGrants(t.Context(), child.ID, false); err != nil || len(grants) != 0 {
		t.Fatalf("restricted grants = %+v, %v", grants, err)
	}
	rows, err := manager.Events(t.Context(), child.ID, store.EventQuery{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var notices int
	for _, event := range rows {
		if strings.Contains(event.Content, transcript.MarkerToolGrantRestricted) {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("restriction notices = %d, want one", notices)
	}
}

func assertAgentSkillLoadLeavesToolGrantsEmpty(t *testing.T, h *e2etest.RuntimeHarness) {
	t.Helper()
	ctx := t.Context()
	reader, err := h.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName: "swarm-skill-reader", Name: "Read the swarm skill", Workspace: h.WorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.WaitForSessionActive(ctx, reader.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PromptSession(ctx, reader.ID, "Inspect the swarm skill."); err != nil {
		t.Fatal(err)
	}
	events, err := h.SessionEvents(ctx, reader.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events.Events, func(stored compozycontract.SessionEventPayload) bool {
		event, err := transcript.UnmarshalAgentEvent(string(stored.Content))
		return err == nil && event.ToolCallID == "load-swarm-skill" && event.ToolStatus() == "completed"
	}) {
		t.Fatal("agent skill_view call did not complete")
	}
	path := "/api/workspaces/" + h.WorkspaceID + "/sessions/" + reader.ID
	result := getPaletteFixtureJSON[compozycontract.SessionToolGrantListResponse](t, ctx, h, path+"/tool-grants")
	if len(result.Grants) != 0 {
		t.Fatalf("agent skill load grants = %+v", result.Grants)
	}
}
