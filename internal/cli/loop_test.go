package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

func TestLoopCommandShouldMapCLIVerbsToClient(t *testing.T) {
	t.Parallel()

	t.Run("Should map request response identity flags without positional arguments", func(t *testing.T) {
		t.Parallel()

		var capturedWorkspaceID, capturedRunID, capturedNodeID string
		var capturedRequest contract.RespondLoopRequest
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			respondLoopRequestFn: func(
				_ context.Context,
				workspaceID string,
				runID string,
				nodeID string,
				request contract.RespondLoopRequest,
				_ agentidentity.Credentials,
			) (contract.RespondLoopRequestResponse, error) {
				capturedWorkspaceID = workspaceID
				capturedRunID = runID
				capturedNodeID = nodeID
				capturedRequest = request
				return contract.RespondLoopRequestResponse{
					OK: true, RunID: runID, NodeID: nodeID, State: "answered",
				}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"loop", "respond",
			"--workspace", "alpha",
			"--run-id", "run-request",
			"--generation", "7",
			"--node", "ask",
			"--item", "3",
			"--decision", "respond",
			"--payload", `{"answer":"yes"}`,
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop respond) error = %v", err)
		}
		if capturedWorkspaceID != "ws-alpha" || capturedRunID != "run-request" || capturedNodeID != "ask" ||
			capturedRequest.Generation != 7 || capturedRequest.ItemIndex != 3 ||
			capturedRequest.Decision != "respond" ||
			string(capturedRequest.Payload) != `{"answer":"yes"}` {
			t.Fatalf(
				"RespondLoopRequest target/request = %q/%q/%q/%#v",
				capturedWorkspaceID,
				capturedRunID,
				capturedNodeID,
				capturedRequest,
			)
		}
	})

	t.Run("Should read a required-schema response explicitly from stdin", func(t *testing.T) {
		t.Parallel()

		var capturedRequest contract.RespondLoopRequest
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			respondLoopRequestFn: func(
				_ context.Context,
				_, _, _ string,
				request contract.RespondLoopRequest,
				_ agentidentity.Credentials,
			) (contract.RespondLoopRequestResponse, error) {
				capturedRequest = request
				return contract.RespondLoopRequestResponse{
					OK: true, RunID: "run-request", NodeID: "ask", State: "answered",
				}, nil
			},
		})

		_, _, err := executeRootCommandWithInput(
			t,
			deps,
			`{"environment":"production"}`+"\n",
			"loop", "respond",
			"--workspace", "alpha",
			"--run-id", "run-request",
			"--generation", "7",
			"--node", "ask",
			"--decision", "respond",
			"--payload-stdin",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop respond --payload-stdin) error = %v", err)
		}
		if got, want := string(capturedRequest.Payload), `{"environment":"production"}`; got != want {
			t.Fatalf("RespondLoopRequest payload = %s, want %s", got, want)
		}
	})

	t.Run("Should reject empty payload stdin without submitting a response", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
		})
		_, _, err := executeRootCommandWithInput(
			t,
			deps,
			"",
			"loop", "respond",
			"--workspace", "alpha",
			"--run-id", "run-request",
			"--generation", "7",
			"--node", "ask",
			"--decision", "respond",
			"--payload-stdin",
		)
		if err == nil || !strings.Contains(err.Error(), "--payload must be valid JSON") {
			t.Fatalf("executeRootCommand(empty --payload-stdin) error = %v, want payload validation", err)
		}
	})

	t.Run("Should reject a positional run argument for request responses", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "loop", "respond", "run-request")
		if err == nil || !strings.Contains(err.Error(), `unknown command "run-request"`) {
			t.Fatalf("executeRootCommand(loop respond positional) error = %v, want no-args rejection", err)
		}
	})

	t.Run("Should preserve editor and temporary-file cleanup failures", func(t *testing.T) {
		t.Parallel()

		cleanupErr := errors.New("remove temporary loop definition")
		var temporaryPath string
		deps := commandDeps{
			removeFile: func(path string) error {
				temporaryPath = path
				return cleanupErr
			},
		}
		definition := testLoopDefinition("release", 7)
		client := &stubClient{
			getLoopFn: func(context.Context, string, string) (contract.LoopResponse, error) {
				return testLoopResponse(t, definition), nil
			},
		}
		cmd := &cobra.Command{Use: "loop-edit-test"}
		cmd.SetContext(t.Context())
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)

		_, err := editLoopDefinition(
			cmd,
			deps,
			client,
			"workspace-1",
			"release",
			filepath.Join(t.TempDir(), "missing-editor"),
		)
		if temporaryPath == "" {
			t.Fatal("temporary path = empty, want cleanup attempt")
		}
		t.Cleanup(func() {
			if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				t.Errorf("os.Remove(%q) error = %v", temporaryPath, removeErr)
			}
		})
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("editLoopDefinition() error = %v, want editor error %v", err, os.ErrNotExist)
		}
		if !errors.Is(err, cleanupErr) {
			t.Fatalf("editLoopDefinition() error = %v, want cleanup error %v", err, cleanupErr)
		}
	})

	t.Run("Should render the persisted run URL through every output contract", func(t *testing.T) {
		t.Parallel()

		const webURL = "http://127.0.0.1:43127/loop-runs/run-123"
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopFn:      loopRunDefinitionResponse(t),
			runLoopFn: func(
				context.Context,
				string,
				string,
				contract.RunLoopRequest,
				bool,
				agentidentity.Credentials,
			) (contract.RunLoopResponse, error) {
				return contract.RunLoopResponse{
					Run:    &contract.LoopRunPayload{ID: "run-123"},
					WebURL: webURL,
				}, nil
			},
		})

		human, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run", "--workspace", "alpha", "--name", "release",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run human) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(human), "\n")
		if got := lines[len(lines)-1]; got != webURL {
			t.Fatalf("loop run final human line = %q, want %q; output=%q", got, webURL, human)
		}

		jsonOutput, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run", "--workspace", "alpha", "--name", "release", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run json) error = %v", err)
		}
		var decoded contract.RunLoopResponse
		if err := json.Unmarshal([]byte(jsonOutput), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(loop run response) error = %v", err)
		}
		if decoded.WebURL != webURL {
			t.Fatalf("loop run JSON web_url = %q, want %q", decoded.WebURL, webURL)
		}

		toonOutput, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run", "--workspace", "alpha", "--name", "release", "-o", "toon",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run toon) error = %v", err)
		}
		if !strings.Contains(toonOutput, webURL) || !strings.Contains(toonOutput, "web_url") {
			t.Fatalf("loop run TOON = %q, want web_url %q", toonOutput, webURL)
		}
	})

	t.Run("Should run dry with parsed inputs", func(t *testing.T) {
		t.Parallel()

		var capturedRequest contract.RunLoopRequest
		var capturedDry bool
		var capturedCredentials agentidentity.Credentials
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopFn:      loopRunDefinitionResponse(t),
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{
					ID:          "sess-author",
					ProfileID:   store.DefaultProfileID,
					AgentName:   "coder",
					WorkspaceID: "ws-alpha",
					State:       session.StateActive,
				}, nil
			},
			runLoopFn: func(
				_ context.Context,
				workspaceID string,
				name string,
				request contract.RunLoopRequest,
				dry bool,
				credentials agentidentity.Credentials,
			) (contract.RunLoopResponse, error) {
				if workspaceID != "ws-alpha" || name != "release" {
					t.Fatalf("RunLoop target = %s/%s, want ws-alpha/release", workspaceID, name)
				}
				capturedRequest = request
				capturedDry = dry
				capturedCredentials = credentials
				return contract.RunLoopResponse{
					DryRun: &contract.LoopPlanPayload{
						LoopName:       "release",
						ResolvedInputs: request.Inputs,
						EffectiveConfig: contract.LoopEffectiveConfig{
							IterationCap: 14,
							Sources: map[string]string{
								"/iteration_cap": "per_run",
							},
						},
						InputOrigins: map[string]contract.LoopInputOrigin{
							"target":  contract.LoopInputOriginRun,
							"enabled": contract.LoopInputOriginRun,
							"retries": contract.LoopInputOriginRun,
						},
					},
				}, nil
			},
		})
		deps.getenv = testAgentIdentityEnv("sess-author", "coder")

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run",
			"--workspace", "alpha",
			"--name", "release",
			"--input", "target=prod",
			"--input", "enabled=true",
			"--input", "retries=3",
			"--runtime", "worker=codex/gpt-5.4@high",
			"--runtime", "id=task_06:codex/openai/gpt-5.4@medium",
			"--runtime", "type=feature:-/claude-sonnet-4-5",

			"--dry-run",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run) error = %v", err)
		}

		if !capturedDry {
			t.Fatal("RunLoop dry = false, want true")
		}
		if capturedCredentials.SessionID != "sess-author" || capturedCredentials.AgentName != "coder" {
			t.Fatalf("RunLoop credentials = %#v, want sess-author/coder", capturedCredentials)
		}
		if capturedRequest.Inputs["target"] != "prod" || capturedRequest.Inputs["enabled"] != true {
			t.Fatalf("RunLoop inputs = %#v, want parsed string/bool", capturedRequest.Inputs)
		}
		if got, ok := capturedRequest.Inputs["retries"].(json.Number); !ok || got.String() != "3" {
			t.Fatalf("RunLoop retries = %#v, want json.Number(3)", capturedRequest.Inputs["retries"])
		}
		overrides := capturedRequest.ConfigOverrides
		if overrides == nil || overrides.RuntimeDefaults == nil ||
			overrides.RuntimeDefaults.Worker.Provider != "codex" ||
			overrides.RuntimeDefaults.Worker.Model != "gpt-5.4" ||
			overrides.RuntimeDefaults.Worker.Reasoning != "high" {
			t.Fatalf("RunLoop runtime defaults = %#v, want codex/gpt-5.4@high", overrides)
		}
		if len(overrides.RuntimeRules) != 2 ||
			overrides.RuntimeRules[0].Match.ID != "task_06" ||
			overrides.RuntimeRules[0].Runtime.Provider != "codex" ||
			overrides.RuntimeRules[0].Runtime.Model != "openai/gpt-5.4" ||
			overrides.RuntimeRules[0].Runtime.Reasoning != "medium" ||
			overrides.RuntimeRules[1].Match.Type != "feature" ||
			overrides.RuntimeRules[1].Runtime.Provider != "" ||
			overrides.RuntimeRules[1].Runtime.Model != "claude-sonnet-4-5" {
			t.Fatalf("RunLoop runtime rules = %#v, want ordered ID then type rules", overrides.RuntimeRules)
		}
		var response contract.RunLoopResponse
		if err := json.Unmarshal([]byte(stdout), &response); err != nil {
			t.Fatalf("json.Unmarshal(loop run response) error = %v", err)
		}
		if response.DryRun == nil || response.DryRun.LoopName != "release" {
			t.Fatalf("response.DryRun = %#v, want release preview", response.DryRun)
		}
		if response.WebURL != "" {
			t.Fatalf("dry-run web_url = %q, want omitted", response.WebURL)
		}

		human, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run",
			"--workspace", "alpha",
			"--name", "release",
			"--input", "target=prod",
			"--input", "enabled=true",
			"--input", "retries=3",
			"--dry-run",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run dry human) error = %v", err)
		}
		if !strings.Contains(human, `Input enabled=true (origin: run)`) ||
			!strings.Contains(human, `Input target="prod" (origin: run)`) ||
			!strings.Contains(human, `Effective iteration cap=14 (source: per_run)`) ||
			strings.Contains(human, "/loop-runs/") {
			t.Fatalf("loop run dry human = %q, want effective origins without a link", human)
		}

		toonOutput, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run",
			"--workspace", "alpha",
			"--name", "release",
			"--input", "target=prod",
			"--input", "enabled=true",
			"--input", "retries=3",
			"--dry-run",
			"-o", "toon",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run dry toon) error = %v", err)
		}
		if !strings.Contains(toonOutput, "input_origins") || strings.Contains(toonOutput, "web_url") {
			t.Fatalf("loop run dry TOON = %q, want input origins without web_url", toonOutput)
		}
	})

	t.Run("Should coerce run inputs by the declared type", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["gate_command"] = dsl.Input{Type: dsl.InputTypeString}
		definition.Inputs["quoted"] = dsl.Input{Type: dsl.InputTypeString}
		definition.Inputs["retries"] = dsl.Input{Type: dsl.InputTypeNumber}
		definition.Inputs["enabled"] = dsl.Input{Type: dsl.InputTypeBoolean}
		var captured contract.RunLoopRequest
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopFn: func(context.Context, string, string) (contract.LoopResponse, error) {
				return testLoopResponse(t, definition), nil
			},
			runLoopFn: func(
				_ context.Context,
				_ string,
				_ string,
				request contract.RunLoopRequest,
				_ bool,
				_ agentidentity.Credentials,
			) (contract.RunLoopResponse, error) {
				captured = request
				return contract.RunLoopResponse{Run: &contract.LoopRunPayload{ID: "run-1"}}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"loop", "run",
			"--workspace", "alpha",
			"--name", "release",
			"--input", "target=prod",
			"--input", "gate_command=false",
			"--input", `quoted="false"`,
			"--input", "retries=1",
			"--input", "enabled=true",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop run typed inputs) error = %v", err)
		}
		if got, ok := captured.Inputs["gate_command"].(string); !ok || got != "false" {
			t.Fatalf("RunLoop gate_command = %#v, want the string false", captured.Inputs["gate_command"])
		}
		if got, ok := captured.Inputs["quoted"].(string); !ok || got != "false" {
			t.Fatalf("RunLoop quoted = %#v, want the unquoted string false", captured.Inputs["quoted"])
		}
		if got, ok := captured.Inputs["retries"].(json.Number); !ok || got.String() != "1" {
			t.Fatalf("RunLoop retries = %#v, want json.Number(1)", captured.Inputs["retries"])
		}
		if captured.Inputs["enabled"] != true {
			t.Fatalf("RunLoop enabled = %#v, want the boolean true", captured.Inputs["enabled"])
		}
	})

	t.Run("Should coerce fork overrides by the source executed definition", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["gate_command"] = dsl.Input{Type: dsl.InputTypeString}
		definition.Inputs["retries"] = dsl.Input{Type: dsl.InputTypeNumber}
		document, err := contract.NewLoopDefinitionDocument(definition)
		if err != nil {
			t.Fatalf("NewLoopDefinitionDocument() error = %v", err)
		}
		lookups := 0
		var captured contract.ForkLoopRequest
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopRunFn: func(_ context.Context, workspaceID, runID string) (contract.LoopRunResponse, error) {
				lookups++
				if workspaceID != "ws-alpha" || runID != "looprun-1" {
					t.Fatalf("GetLoopRun target = %s/%s, want ws-alpha/looprun-1", workspaceID, runID)
				}
				return contract.LoopRunResponse{
					Run:                contract.LoopRunPayload{ID: runID, LoopName: "release"},
					ExecutedDefinition: &document,
				}, nil
			},
			forkLoopRunFn: func(
				_ context.Context,
				workspaceID string,
				runID string,
				request contract.ForkLoopRequest,
				_ agentidentity.Credentials,
			) (contract.ForkLoopResponse, error) {
				if workspaceID != "ws-alpha" || runID != "looprun-1" {
					t.Fatalf("ForkLoopRun target = %s/%s, want ws-alpha/looprun-1", workspaceID, runID)
				}
				captured = request
				return contract.ForkLoopResponse{Run: contract.LoopRunPayload{ID: "looprun-2"}}, nil
			},
		})

		if _, _, err := executeRootCommand(
			t,
			deps,
			"loop", "fork",
			"--workspace", "alpha",
			"--run-id", "looprun-1",
			"--generation", "2",
			"--input", "gate_command=false",
			"--input", "retries=3",
			"-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(loop fork typed inputs) error = %v", err)
		}
		if got, ok := captured.Inputs["gate_command"].(string); !ok || got != "false" {
			t.Fatalf("ForkLoop gate_command = %#v, want the string false", captured.Inputs["gate_command"])
		}
		if got, ok := captured.Inputs["retries"].(json.Number); !ok || got.String() != "3" {
			t.Fatalf("ForkLoop retries = %#v, want json.Number(3)", captured.Inputs["retries"])
		}

		if _, _, err := executeRootCommand(
			t,
			deps,
			"loop", "fork",
			"--workspace", "alpha",
			"--run-id", "looprun-1",
			"--generation", "2",
			"-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(loop fork without overrides) error = %v", err)
		}
		if lookups != 1 {
			t.Fatalf("GetLoopRun lookups = %d, want 1 for overrides only", lookups)
		}
		if captured.Inputs != nil {
			t.Fatalf("ForkLoop inputs without overrides = %#v, want nil", captured.Inputs)
		}
	})

	t.Run("Should publish file with expected version", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 7)
		definitionPath := writeTestLoopDefinition(t, definition)
		var capturedRequest contract.PatchLoopRequest
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			patchLoopFn: func(
				_ context.Context,
				workspaceID string,
				name string,
				request contract.PatchLoopRequest,
				_ agentidentity.Credentials,
			) (contract.LoopResponse, error) {
				if workspaceID != "ws-alpha" || name != "release" {
					t.Fatalf("PatchLoop target = %s/%s, want ws-alpha/release", workspaceID, name)
				}
				capturedRequest = request
				return testLoopResponse(t, definition), nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop", "create",
			"--workspace", "alpha",
			"--file", definitionPath,
			"--expected-version", "7",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop create --expected-version) error = %v", err)
		}

		if capturedRequest.ExpectedVersion == nil || *capturedRequest.ExpectedVersion != 7 {
			t.Fatalf("ExpectedVersion = %#v, want 7", capturedRequest.ExpectedVersion)
		}
		if capturedRequest.Definition.Meta.Name != "release" {
			t.Fatalf("Definition.Meta.Name = %q, want release", capturedRequest.Definition.Meta.Name)
		}
		var response contract.LoopResponse
		if err := json.Unmarshal([]byte(stdout), &response); err != nil {
			t.Fatalf("json.Unmarshal(loop create response) error = %v", err)
		}
		if response.Loop.Version != 7 {
			t.Fatalf("response.Loop.Version = %d, want 7", response.Loop.Version)
		}
	})

	t.Run("Should configure set flags", func(t *testing.T) {
		t.Parallel()

		var capturedRequest contract.PutLoopConfigRequest
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			putLoopConfigFn: func(
				_ context.Context,
				workspaceID string,
				name string,
				request contract.PutLoopConfigRequest,
				_ agentidentity.Credentials,
			) (contract.LoopConfigResponse, error) {
				if workspaceID != "ws-alpha" || name != "release" {
					t.Fatalf("PutLoopConfig target = %s/%s, want ws-alpha/release", workspaceID, name)
				}
				capturedRequest = request
				return contract.LoopConfigResponse{Config: &request.Config}, nil
			},
		})

		if _, _, err := executeRootCommand(
			t,
			deps,
			"loop", "configure",
			"--workspace", "alpha",
			"--name", "release",
			"--set", "iteration_cap=9",
			"--set", "human_gate_enabled=true",
			"-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(loop configure) error = %v", err)
		}

		if capturedRequest.Config.IterationCap == nil || *capturedRequest.Config.IterationCap != 9 {
			t.Fatalf("IterationCap = %#v, want 9", capturedRequest.Config.IterationCap)
		}
		if capturedRequest.Config.HumanGateEnabled == nil || !*capturedRequest.Config.HumanGateEnabled {
			t.Fatalf("HumanGateEnabled = %#v, want true", capturedRequest.Config.HumanGateEnabled)
		}
	})

	for _, testCase := range []struct {
		name           string
		fileName       string
		body           string
		wantChecksJSON string
	}{
		{
			name:     "JSON",
			fileName: "loop-config.json",
			body:     `{"iteration_cap":9,"no_progress_window":4,"gate_max_revisions":2}`,
		},
		{
			name:     "YAML",
			fileName: "loop-config.yaml",
			body: "iteration_cap: 9\nno_progress_window: 4\ngate_max_revisions: 2\n" +
				"enabled_checks_json:\n  project_check:\n    enabled: false\n    command: go test ./internal/loop\n",
			wantChecksJSON: `{"project_check":{"command":"go test ./internal/loop","enabled":false}}`,
		},
	} {
		t.Run("Should load snake case loop config from "+testCase.name, func(t *testing.T) {
			t.Parallel()

			configPath := filepath.Join(t.TempDir(), testCase.fileName)
			if err := os.WriteFile(configPath, []byte(testCase.body), 0o600); err != nil {
				t.Fatalf("os.WriteFile(loop config) error = %v", err)
			}

			var capturedRun contract.RunLoopRequest
			var capturedPut contract.PutLoopConfigRequest
			deps := newTestDeps(t, &stubClient{
				getWorkspaceFn: resolveTestLoopWorkspace(t),
				getLoopFn:      loopRunDefinitionResponse(t),
				runLoopFn: func(
					_ context.Context,
					_ string,
					_ string,
					request contract.RunLoopRequest,
					_ bool,
					_ agentidentity.Credentials,
				) (contract.RunLoopResponse, error) {
					capturedRun = request
					return contract.RunLoopResponse{Run: &contract.LoopRunPayload{ID: "run-1"}}, nil
				},
				putLoopConfigFn: func(
					_ context.Context,
					_ string,
					_ string,
					request contract.PutLoopConfigRequest,
					_ agentidentity.Credentials,
				) (contract.LoopConfigResponse, error) {
					capturedPut = request
					return contract.LoopConfigResponse{Config: &request.Config}, nil
				},
			})

			if _, _, err := executeRootCommand(
				t,
				deps,
				"loop", "run",
				"--workspace", "alpha",
				"--name", "release",
				"--config-file", configPath,
				"-o", "json",
			); err != nil {
				t.Fatalf("executeRootCommand(loop run --config-file) error = %v", err)
			}
			if _, _, err := executeRootCommand(
				t,
				deps,
				"loop", "configure",
				"--workspace", "alpha",
				"--name", "release",
				"--file", configPath,
				"-o", "json",
			); err != nil {
				t.Fatalf("executeRootCommand(loop configure --file) error = %v", err)
			}

			assertConfig := func(label string, cfg *contract.LoopConfig) {
				t.Helper()
				if cfg == nil {
					t.Fatalf("%s config = nil", label)
				}
				if cfg.IterationCap == nil || *cfg.IterationCap != 9 {
					t.Fatalf("%s IterationCap = %#v, want 9", label, cfg.IterationCap)
				}
				if cfg.NoProgressWindow == nil || *cfg.NoProgressWindow != 4 {
					t.Fatalf("%s NoProgressWindow = %#v, want 4", label, cfg.NoProgressWindow)
				}
				if cfg.GateMaxRevisions == nil || *cfg.GateMaxRevisions != 2 {
					t.Fatalf("%s GateMaxRevisions = %#v, want 2", label, cfg.GateMaxRevisions)
				}
				if testCase.wantChecksJSON != "" {
					var gotChecks, wantChecks any
					if err := json.Unmarshal(cfg.EnabledChecks, &gotChecks); err != nil {
						t.Fatalf("json.Unmarshal(%s EnabledChecks) error = %v", label, err)
					}
					if err := json.Unmarshal([]byte(testCase.wantChecksJSON), &wantChecks); err != nil {
						t.Fatalf("json.Unmarshal(want EnabledChecks) error = %v", err)
					}
					if !reflect.DeepEqual(gotChecks, wantChecks) {
						t.Fatalf("%s EnabledChecks = %s, want %s", label, cfg.EnabledChecks, testCase.wantChecksJSON)
					}
				}
			}
			assertConfig("run", capturedRun.ConfigOverrides)
			assertConfig("configure", &capturedPut.Config)
		})
	}

	t.Run("Should reject unknown configuration fields before daemon mutation", func(t *testing.T) {
		t.Parallel()

		configPath := filepath.Join(t.TempDir(), "loop-config.yaml")
		if err := os.WriteFile(configPath, []byte("iteration_cap: 9\nunknown_field: true\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(loop config) error = %v", err)
		}
		putCalls := 0
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			putLoopConfigFn: func(
				context.Context,
				string,
				string,
				contract.PutLoopConfigRequest,
				agentidentity.Credentials,
			) (contract.LoopConfigResponse, error) {
				putCalls++
				return contract.LoopConfigResponse{}, nil
			},
		})

		for _, args := range [][]string{
			{"loop", "configure", "--workspace", "alpha", "--name", "release", "--set", "unknown_field=true"},
			{"loop", "configure", "--workspace", "alpha", "--name", "release", "--file", configPath},
		} {
			_, _, err := executeRootCommand(t, deps, args...)
			assertErrorContains(t, err, "unknown_field")
		}
		if putCalls != 0 {
			t.Fatalf("PutLoopConfig calls = %d, want 0", putCalls)
		}
	})

	t.Run("Should approve gate decision", func(t *testing.T) {
		t.Parallel()

		var capturedRequest contract.ApproveLoopRunRequest
		var capturedCredentials agentidentity.Credentials
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{
					ID:          "sess-author",
					ProfileID:   store.DefaultProfileID,
					AgentName:   "coder",
					WorkspaceID: "ws-alpha",
					State:       session.StateActive,
				}, nil
			},
			approveLoopRunFn: func(
				_ context.Context,
				workspaceID string,
				runID string,
				request contract.ApproveLoopRunRequest,
				credentials agentidentity.Credentials,
			) error {
				if workspaceID != "ws-alpha" || runID != "looprun-1" {
					t.Fatalf("ApproveLoopRun target = %s/%s, want ws-alpha/looprun-1", workspaceID, runID)
				}
				capturedRequest = request
				capturedCredentials = credentials
				return nil
			},
		})
		deps.getenv = testAgentIdentityEnv("sess-author", "coder")

		if _, _, err := executeRootCommand(
			t,
			deps,
			"loop", "approve",
			"looprun-1",
			"--workspace", "alpha",
			"--gate", "human-review",
			"-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(loop approve) error = %v", err)
		}

		if capturedRequest.GateID != "human-review" ||
			capturedRequest.Decision != contract.LoopGateDecisionApprove {
			t.Fatalf("ApproveLoopRun request = %#v, want human-review/approve", capturedRequest)
		}
		if capturedCredentials.SessionID != "sess-author" || capturedCredentials.AgentName != "coder" {
			t.Fatalf("ApproveLoopRun credentials = %#v, want sess-author/coder", capturedCredentials)
		}
	})

	t.Run("Should pass origin filters to Loop run discovery", func(t *testing.T) {
		t.Parallel()

		var captured LoopRunListQuery
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listLoopRunsFn: func(
				_ context.Context,
				workspaceID string,
				query LoopRunListQuery,
			) (contract.LoopRunsResponse, error) {
				if workspaceID != "ws-alpha" {
					t.Fatalf("ListLoopRuns workspace = %q, want ws-alpha", workspaceID)
				}
				captured = query
				return contract.LoopRunsResponse{Runs: []contract.LoopRunPayload{}}, nil
			},
		})

		if _, _, err := executeRootCommand(
			t,
			deps,
			"loop", "runs",
			"--workspace", "alpha",
			"--origin", "session",
			"--origin-session", "session-origin",
			"--cursor", "cursor-next",
			"--limit", "7",
			"-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(loop runs origin) error = %v", err)
		}
		if captured.Origin != "session" || captured.OriginSession != "session-origin" ||
			captured.Cursor != "cursor-next" || captured.Limit != 7 {
			t.Fatalf("ListLoopRuns query = %#v", captured)
		}
		values := loopRunValues(captured)
		if values.Get("origin") != "session" || values.Get("origin_session") != "session-origin" ||
			values.Get("cursor") != "cursor-next" {
			t.Fatalf("loopRunValues() = %v", values)
		}
	})

	t.Run("Should send the documented default Loop run page size", func(t *testing.T) {
		t.Parallel()
		var captured LoopRunListQuery
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listLoopRunsFn: func(
				_ context.Context,
				_ string,
				query LoopRunListQuery,
			) (contract.LoopRunsResponse, error) {
				captured = query
				return contract.LoopRunsResponse{}, nil
			},
		})
		if _, _, err := executeRootCommand(t, deps, "loop", "runs", "--workspace", "alpha", "-o", "json"); err != nil {
			t.Fatalf("executeRootCommand(loop runs default limit) error = %v", err)
		}
		if captured.Limit != 50 || loopRunValues(captured).Get("limit") != "50" {
			t.Fatalf("default Loop run query = %#v, want limit 50", captured)
		}
	})

	t.Run("Should render Loop status detail with best and generation history fields", func(t *testing.T) {
		t.Parallel()

		bestGeneration := int64(2)
		bestScore := 0.87
		verdictScore := 0.87
		rank := 0
		response := contract.LoopRunResponse{
			Run: contract.LoopRunPayload{
				ID:             "run-detail",
				WorkspaceID:    "ws-alpha",
				LoopName:       "release",
				Status:         contract.LoopRunStatusRunning,
				Generation:     2,
				BestGeneration: &bestGeneration,
				BestScore:      &bestScore,
			},
			EffectiveConfig: contract.LoopEffectiveConfig{
				IterationCap:      9,
				ReattemptStrategy: contract.LoopReattemptHalt,
				Sources: map[string]string{
					"/iteration_cap": "definition",
				},
			},
			Generations: []contract.LoopGenerationPayload{{
				Generation:       2,
				ParentGeneration: 1,
				Origin:           contract.LoopGenerationOriginGateRevise,
				Verdicts: []contract.LoopGateVerdictPayload{{
					GateID:         "quality",
					Outcome:        contract.LoopGateVerdictRejected,
					Score:          &verdictScore,
					RouteCauseRank: &rank,
				}},
				Outputs: []contract.LoopGenerationOutput{},
			}},
		}
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopRunFn: func(context.Context, string, string) (contract.LoopRunResponse, error) {
				return response, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop", "status", "--workspace", "alpha", "--run-id", "run-detail", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop status json) error = %v", err)
		}
		var decoded contract.LoopRunResponse
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(loop status) error = %v", err)
		}
		if decoded.Run.BestGeneration == nil || *decoded.Run.BestGeneration != bestGeneration ||
			decoded.Run.BestScore == nil || *decoded.Run.BestScore != bestScore {
			t.Fatalf(
				"loop status best = %#v/%#v, want %d/%.2f",
				decoded.Run.BestGeneration,
				decoded.Run.BestScore,
				bestGeneration,
				bestScore,
			)
		}
		if len(decoded.Generations) != 1 || decoded.Generations[0].ParentGeneration != 1 ||
			decoded.Generations[0].Origin != contract.LoopGenerationOriginGateRevise ||
			len(decoded.Generations[0].Verdicts) != 1 {
			t.Fatalf("loop status generations = %#v, want provenance and verdict detail", decoded.Generations)
		}
		if got := decoded.EffectiveConfig.Sources["/iteration_cap"]; got != "definition" {
			t.Fatalf("loop status iteration source = %q, want definition", got)
		}
		human, _, err := executeRootCommand(
			t,
			deps,
			"loop", "status", "--workspace", "alpha", "--run-id", "run-detail",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop status human) error = %v", err)
		}
		if !strings.Contains(human, "Reattempt strategy") ||
			!strings.Contains(human, "/iteration_cap=definition") {
			t.Fatalf("loop status human = %q, want effective config provenance", human)
		}

		response.Run.BestGeneration = nil
		response.Run.BestScore = nil
		stdout, _, err = executeRootCommand(
			t,
			deps,
			"loop", "status", "--workspace", "alpha", "--run-id", "run-unset", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop status unset json) error = %v", err)
		}
		var raw struct {
			Run map[string]any `json:"run"`
		}
		if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
			t.Fatalf("json.Unmarshal(loop status unset) error = %v", err)
		}
		if _, exists := raw.Run["best_generation"]; exists {
			t.Fatalf("loop status unset best_generation = %#v, want omitted", raw.Run)
		}
		if _, exists := raw.Run["best_score"]; exists {
			t.Fatalf("loop status unset best_score = %#v, want omitted", raw.Run)
		}
	})

	t.Run("Should render one summary-only Loop run per JSONL row", func(t *testing.T) {
		t.Parallel()

		bestGeneration := int64(3)
		bestScore := 0.93
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listLoopRunsFn: func(context.Context, string, LoopRunListQuery) (contract.LoopRunsResponse, error) {
				return contract.LoopRunsResponse{Runs: []contract.LoopRunPayload{{
					ID:             "run-summary",
					WorkspaceID:    "ws-alpha",
					LoopName:       "release",
					Status:         contract.LoopRunStatusDone,
					Generation:     3,
					BestGeneration: &bestGeneration,
					BestScore:      &bestScore,
				}}}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop", "runs", "--workspace", "alpha", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop runs jsonl) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 1 {
			t.Fatalf("loop runs JSONL lines = %d, want one summary; output=%q", len(lines), stdout)
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(lines[0]), &row); err != nil {
			t.Fatalf("json.Unmarshal(loop runs JSONL) error = %v", err)
		}
		if row["best_generation"] != float64(bestGeneration) || row["best_score"] != bestScore {
			t.Fatalf("loop runs JSONL best = %#v, want generation %d score %.2f", row, bestGeneration, bestScore)
		}
		for _, forbidden := range []string{"generations", "runs", "aggregates"} {
			if _, exists := row[forbidden]; exists {
				t.Fatalf("loop runs JSONL row contains %q: %#v", forbidden, row)
			}
		}
	})

	t.Run("Should render Goal turn pages as HTTP JSON and one turn per JSONL line", func(t *testing.T) {
		t.Parallel()

		resultStatus := contract.GoalTurnResultCompleted
		endedAt := fixedTestNow.Add(time.Second)
		nextAfterSeq := int64(12)
		turn := contract.GoalTurn{
			Seq: 12, Generation: 2, NodeID: "goal", ItemIndex: 1, Turn: 3,
			PromptAttempt: 0, SessionID: "session-bound", BindingHandle: "goal:handle",
			BindingEpoch: 4, PromptID: "prompt-12", ResultStatus: &resultStatus,
			BlockingIssues: []contract.GoalBlockingIssue{}, ActorKind: "agent_session",
			ActorID: "session-bound", StartedAt: fixedTestNow, EndedAt: &endedAt,
		}
		var captured GoalTurnListQuery
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listGoalTurnsFn: func(
				_ context.Context,
				workspaceID string,
				runID string,
				query GoalTurnListQuery,
			) (contract.GoalTurnPage, error) {
				if workspaceID != "ws-alpha" || runID != "run-goal" {
					t.Fatalf("ListGoalTurns target = %s/%s", workspaceID, runID)
				}
				captured = query
				return contract.GoalTurnPage{Turns: []contract.GoalTurn{turn}, NextAfterSeq: &nextAfterSeq}, nil
			},
		})

		args := []string{
			"loop", "turns", "--workspace", "alpha", "--run", "run-goal",
			"--node", "goal", "--item", "1", "--after-seq", "8", "--limit", "4",
		}
		stdout, _, err := executeRootCommand(t, deps, append(args, "-o", "json")...)
		if err != nil {
			t.Fatalf("executeRootCommand(loop turns json) error = %v", err)
		}
		if captured.NodeID != "goal" || captured.ItemIndex == nil || *captured.ItemIndex != 1 ||
			captured.AfterSeq != 8 || captured.Limit != 4 {
			t.Fatalf("ListGoalTurns query = %#v", captured)
		}
		values := goalTurnValues(captured)
		if values.Get("node") != "goal" || values.Get("item") != "1" ||
			values.Get("after_seq") != "8" || values.Get("limit") != "4" {
			t.Fatalf("goalTurnValues() = %v", values)
		}
		var page contract.GoalTurnPage
		if err := json.Unmarshal([]byte(stdout), &page); err != nil {
			t.Fatalf("json.Unmarshal(loop turns page) error = %v", err)
		}
		if len(page.Turns) != 1 || page.Turns[0].PromptID != "prompt-12" ||
			page.NextAfterSeq == nil || *page.NextAfterSeq != 12 {
			t.Fatalf("loop turns page = %#v", page)
		}

		stdout, _, err = executeRootCommand(t, deps, append(args, "-o", "jsonl")...)
		if err != nil {
			t.Fatalf("executeRootCommand(loop turns jsonl) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 1 {
			t.Fatalf("loop turns jsonl lines = %d, output=%q", len(lines), stdout)
		}
		var decodedTurn contract.GoalTurn
		if err := json.Unmarshal([]byte(lines[0]), &decodedTurn); err != nil {
			t.Fatalf("json.Unmarshal(loop turn jsonl) error = %v", err)
		}
		if decodedTurn.PromptID != "prompt-12" || decodedTurn.Seq != 12 {
			t.Fatalf("loop turn jsonl = %#v", decodedTurn)
		}
	})

	t.Run("Should reject an item filter without a node", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, &stubClient{getWorkspaceFn: resolveTestLoopWorkspace(t)}),
			"loop", "turns", "--workspace", "alpha", "--run", "run-goal", "--item", "1",
		)
		if err == nil || !strings.Contains(err.Error(), "--item requires --node") {
			t.Fatalf("executeRootCommand(loop turns item without node) error = %v", err)
		}
	})

	t.Run("Should expose Loop lifecycle verbs and paginated node inventory as structured output", func(t *testing.T) {
		t.Parallel()

		calls := make(map[string]int)
		mutation := contract.LoopMutationResponse{
			OK: true, RunID: "looprun-1", NodeID: "worker", Status: "running",
		}
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			cancelLoopRunFn: func(
				_ context.Context, workspaceID string, runID string, _ agentidentity.Credentials,
			) (contract.LoopMutationResponse, error) {
				if workspaceID != "ws-alpha" || runID != "looprun-1" {
					t.Fatalf("CancelLoopRun target = %s/%s", workspaceID, runID)
				}
				calls[loopCancelKey]++
				response := mutation
				response.NodeID = ""
				return response, nil
			},
			pauseLoopNodeFn: func(
				_ context.Context, workspaceID string, runID string, nodeID string,
				request contract.LoopNodePauseRequest, _ agentidentity.Credentials,
			) (contract.LoopMutationResponse, error) {
				if workspaceID != "ws-alpha" || runID != "looprun-1" || nodeID != "worker" ||
					request.Mode != "cancel" || request.Reason != "repair" {
					t.Fatalf("PauseLoopNode request = %s/%s/%s %#v", workspaceID, runID, nodeID, request)
				}
				calls[loopPauseKey]++
				return mutation, nil
			},
			resumeLoopNodeFn: func(
				_ context.Context, workspaceID string, runID string, nodeID string,
				request contract.LoopNodeResumeRequest, _ agentidentity.Credentials,
			) (contract.LoopMutationResponse, error) {
				if workspaceID != "ws-alpha" || runID != "looprun-1" || nodeID != "worker" ||
					request.Mode != "immediate" || request.ItemIndex == nil || *request.ItemIndex != 2 ||
					string(request.Payload) != `{"approved":true}` {
					t.Fatalf("ResumeLoopNode request = %s/%s/%s %#v", workspaceID, runID, nodeID, request)
				}
				calls[loopResumeKey]++
				return mutation, nil
			},
			cancelLoopNodeFn:  loopNodeMutationStubForTest(t, calls, loopCancelKey, mutation),
			requeueLoopNodeFn: loopNodeMutationStubForTest(t, calls, loopRequeueKey, mutation),
			listLoopNodesFn: func(
				_ context.Context, workspaceID string, query LoopNodeListQuery,
			) (contract.LoopNodeInventoryResponse, error) {
				if workspaceID != "ws-alpha" || query.State != "waiting" || query.LoopName != "release" ||
					query.RunID != "looprun-1" || query.Cursor != "cursor-1" || query.Limit != 2 {
					t.Fatalf("ListLoopNodes query = %s %#v", workspaceID, query)
				}
				calls[loopNodesKey]++
				return contract.LoopNodeInventoryResponse{
					Items: []contract.LoopNodeInventoryItem{
						{
							State: contract.LoopNodeInventoryWaiting, LoopRunID: "looprun-1",
							LoopName: "release", Generation: 2, NodeID: "a", StateAt: fixedTestNow,
						},
						{
							State: contract.LoopNodeInventoryWaiting, LoopRunID: "looprun-1",
							LoopName: "release", Generation: 2, NodeID: "b", ItemIndex: 1,
							StateAt: fixedTestNow.Add(time.Second),
						},
					},
					NextCursor: "cursor-2",
				}, nil
			},
		})

		for _, args := range [][]string{
			{"loop", "cancel", "--workspace", "alpha", "--run-id", "looprun-1", "-o", "json"},
			{"loop", "node", "pause", "--workspace", "alpha", "--run-id", "looprun-1", "--node", "worker", "--mode", "cancel", "--reason", "repair", "-o", "json"},
			{"loop", "node", "resume", "--workspace", "alpha", "--run-id", "looprun-1", "--node", "worker", "--mode", "immediate", "--item", "2", "--payload", `{"approved":true}`, "-o", "json"},
			{"loop", "node", "cancel", "--workspace", "alpha", "--run-id", "looprun-1", "--node", "worker", "--reason", "repair", "-o", "json"},
			{"loop", "node", "requeue", "--workspace", "alpha", "--run-id", "looprun-1", "--node", "worker", "--reason", "repair", "-o", "json"},
		} {
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("executeRootCommand(%v) error = %v", args, err)
			}
			var decoded contract.LoopMutationResponse
			err = json.Unmarshal([]byte(stdout), &decoded)
			if err != nil || !decoded.OK || decoded.RunID != "looprun-1" {
				t.Fatalf("lifecycle output for %v = %q, decode error = %v", args, stdout, err)
			}
		}

		inventoryArgs := []string{
			"loop", "nodes", "--workspace", "alpha", "--state", "waiting", "--loop", "release",
			"--run-id", "looprun-1", "--cursor", "cursor-1", "--limit", "2",
		}
		stdout, _, err := executeRootCommand(t, deps, append(inventoryArgs, "-o", "json")...)
		if err != nil {
			t.Fatalf("executeRootCommand(loop nodes json) error = %v", err)
		}
		var page contract.LoopNodeInventoryResponse
		err = json.Unmarshal([]byte(stdout), &page)
		if err != nil || len(page.Items) != 2 || page.NextCursor != "cursor-2" {
			t.Fatalf("loop nodes JSON = %q, page=%#v, error=%v", stdout, page, err)
		}
		stdout, _, err = executeRootCommand(t, deps, append(inventoryArgs, "-o", "jsonl")...)
		if err != nil {
			t.Fatalf("executeRootCommand(loop nodes jsonl) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 2 {
			t.Fatalf("loop nodes JSONL lines = %d, output=%q", len(lines), stdout)
		}
		for index, line := range lines {
			var item contract.LoopNodeInventoryItem
			if err := json.Unmarshal([]byte(line), &item); err != nil || item.NodeID != string(rune('a'+index)) {
				t.Fatalf("loop nodes JSONL row %d = %q, item=%#v, error=%v", index, line, item, err)
			}
		}
		if calls[loopCancelKey] != 2 || calls[loopPauseKey] != 1 ||
			calls[loopResumeKey] != 1 || calls[loopRequeueKey] != 1 || calls[loopNodesKey] != 2 {
			t.Fatalf("Loop lifecycle calls = %#v", calls)
		}
	})

	t.Run("Should reject deleted Loop lifecycle commands", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			args []string
			want string
		}{
			{name: "Should reject deleted stop", args: []string{"loop", "stop"}, want: `unknown command "stop"`},
			{name: "Should reject deleted run kill", args: []string{"loop", "kill"}, want: `unknown command "kill"`},
			{
				name: "Should reject deleted node kill",
				args: []string{"loop", "node", "kill"},
				want: `unknown command "kill"`,
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), tc.args...)
				assertErrorContains(t, err, tc.want)
			})
		}
	})

	t.Run("Should reject positional arguments", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, &stubClient{}),
			"loop", "run",
			"--workspace", "alpha",
			"--name", "release",
			"release",
		)
		if err == nil || (!strings.Contains(err.Error(), "accepts 0 arg(s)") &&
			!strings.Contains(err.Error(), "unknown command")) {
			t.Fatalf("loop run positional error = %v, want positional rejection", err)
		}
	})
}

func TestLoopListCommandsProfileReadScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		args      []string
		configure func(*stubClient, func(context.Context, string))
		wantOwner bool
	}{
		{
			name: "catalog", args: []string{"loop", "list", "--workspace", "workspace-a"},
			configure: func(client *stubClient, assertScope func(context.Context, string)) {
				client.listLoopsFn = func(ctx context.Context, workspaceID string, _ LoopListQuery) (contract.LoopsResponse, error) {
					assertScope(ctx, workspaceID)
					return contract.LoopsResponse{}, nil
				}
			},
		},
		{
			name: "nodes", args: []string{"loop", "nodes", "--workspace", "workspace-a", "--state", "waiting"},
			configure: func(client *stubClient, assertScope func(context.Context, string)) {
				client.listLoopNodesFn = func(ctx context.Context, workspaceID string, _ LoopNodeListQuery) (contract.LoopNodeInventoryResponse, error) {
					assertScope(ctx, workspaceID)
					return contract.LoopNodeInventoryResponse{}, nil
				}
			},
		},
		{
			name: "runs", args: []string{"loop", "runs", "--workspace", "workspace-a"}, wantOwner: true,
			configure: func(client *stubClient, assertScope func(context.Context, string)) {
				client.listLoopRunsFn = func(ctx context.Context, workspaceID string, _ LoopRunListQuery) (contract.LoopRunsResponse, error) {
					assertScope(ctx, workspaceID)
					return contract.LoopRunsResponse{Runs: []contract.LoopRunPayload{{
						ID: "run-1", ProfileID: "profile-marketing", ProfileName: "marketing", WorkspaceID: workspaceID,
					}}}, nil
				}
			},
		},
		{
			name: "turns", args: []string{"loop", "turns", "--workspace", "workspace-a", "--run", "run-1"},
			configure: func(client *stubClient, assertScope func(context.Context, string)) {
				client.listGoalTurnsFn = func(ctx context.Context, workspaceID, _ string, _ GoalTurnListQuery) (contract.GoalTurnPage, error) {
					assertScope(ctx, workspaceID)
					return contract.GoalTurnPage{}, nil
				}
			},
		},
	}

	for _, test := range tests {
		t.Run("Should propagate profile lenses through "+test.name+" listings", func(t *testing.T) {
			t.Parallel()
			call := 0
			assertScope := func(ctx context.Context, workspaceID string) {
				t.Helper()
				if workspaceID != "workspace-a" {
					t.Fatalf("workspace = %q, want workspace-a", workspaceID)
				}
				values := profileQueryValues(ctx, nil)
				if call == 0 && (values.Get(profileFlagName) != "marketing" || values.Get("all_profiles") != "") {
					t.Fatalf("selected profile query = %v, want marketing only", values)
				}
				if call == 1 && (values.Get("all_profiles") != "true" || values.Get(profileFlagName) != "") {
					t.Fatalf("aggregate profile query = %v, want all_profiles only", values)
				}
				call++
			}
			stub := &stubClient{}
			test.configure(stub, assertScope)
			client := &profileAwareStubClient{
				stubClient: withWorkspaceResolution(stub),
				profileClientStub: &profileClientStub{profiles: []contract.Profile{
					{Name: "default", State: "active"},
					{Name: "marketing", State: "active"},
				}},
			}
			deps := newTestDeps(t, client)

			selectedArgs := append([]string{"--profile", "marketing"}, test.args...)
			selectedArgs = append(selectedArgs, "-o", "json")
			selected, _, err := executeRootCommand(t, deps, selectedArgs...)
			if err != nil {
				t.Fatalf("selected profile listing error = %v", err)
			}
			if test.wantOwner {
				var response struct {
					Items []contract.LoopRunPayload `json:"items"`
				}
				if err := json.Unmarshal([]byte(selected), &response); err != nil {
					t.Fatalf("decode selected profile output: %v", err)
				}
				if len(response.Items) != 1 || response.Items[0].ProfileName != "marketing" {
					t.Fatalf("selected profile output = %#v, want marketing owner", response)
				}
			}

			aggregateArgs := append(append([]string(nil), test.args...), "--all-profiles", "-o", "jsonl")
			aggregate, _, err := executeRootCommand(t, deps, aggregateArgs...)
			if err != nil {
				t.Fatalf("aggregate profile listing error = %v", err)
			}
			if !strings.Contains(aggregate, `"kind":"workspace_resolution","workspace":"workspace-a","source":"flag"`) {
				t.Fatalf("aggregate profile output = %q, want workspace resolution frame", aggregate)
			}
			if call != 2 {
				t.Fatalf("list callback count = %d, want 2", call)
			}
		})
	}
}

func TestLoopRunInputsShouldNormalizeRuntimeAndRespectPromptMode(t *testing.T) {
	t.Parallel()

	t.Run("Should normalize only declared runtime expressions", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["runtime"] = dsl.Input{Type: dsl.InputTypeRuntime}
		values, err := normalizeLoopRunInputs(definition, map[string]string{
			"target": "openai/gpt-5@high", "runtime": "openai/gpt-5@high",
		})
		if err != nil {
			t.Fatalf("normalizeLoopRunInputs() error = %v", err)
		}
		if values["target"] != "openai/gpt-5@high" {
			t.Fatalf("target = %#v, want unchanged string", values["target"])
		}
		want := map[string]any{"provider": "openai", "model": "gpt-5", "reasoning": "high"}
		if !reflect.DeepEqual(values["runtime"], want) {
			t.Fatalf("runtime = %#v, want %#v", values["runtime"], want)
		}
	})

	t.Run("Should coerce input text by the declared input type", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["gate_command"] = dsl.Input{Type: dsl.InputTypeString}
		definition.Inputs["retries"] = dsl.Input{Type: dsl.InputTypeNumber}
		definition.Inputs["enabled"] = dsl.Input{Type: dsl.InputTypeBoolean}
		values, err := normalizeLoopRunInputs(definition, map[string]string{
			"gate_command": "false",
			"retries":      "1",
			"enabled":      "true",
		})
		if err != nil {
			t.Fatalf("normalizeLoopRunInputs() error = %v", err)
		}
		if got, ok := values["gate_command"].(string); !ok || got != "false" {
			t.Fatalf("gate_command = %#v, want the string false", values["gate_command"])
		}
		if got, ok := values["retries"].(json.Number); !ok || got.String() != "1" {
			t.Fatalf("retries = %#v, want json.Number(1)", values["retries"])
		}
		if values["enabled"] != true {
			t.Fatalf("enabled = %#v, want the boolean true", values["enabled"])
		}
	})

	t.Run("Should keep a JSON-quoted text escape for textual inputs", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["gate_command"] = dsl.Input{Type: dsl.InputTypeString}
		definition.Inputs["ref"] = dsl.Input{Type: dsl.InputTypeRef, Ref: &dsl.InputRef{Kind: dsl.InputRefKindSkill}}
		values, err := normalizeLoopRunInputs(definition, map[string]string{
			"gate_command": `"false"`, "ref": "0",
		})
		if err != nil {
			t.Fatalf("normalizeLoopRunInputs() error = %v", err)
		}
		if got, ok := values["gate_command"].(string); !ok || got != "false" {
			t.Fatalf("gate_command = %#v, want the unquoted string false", values["gate_command"])
		}
		if got, ok := values["ref"].(string); !ok || got != "0" {
			t.Fatalf("ref = %#v, want the string 0", values["ref"])
		}
	})

	t.Run("Should select a required enum in a human terminal", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["target"] = dsl.Input{
			Type: dsl.InputTypeString, Required: true, Enum: []string{"dev", "prod"},
		}
		cmd := &cobra.Command{Use: "loop-input-prompt-test"}
		cmd.PersistentFlags().String(outputFlagName, string(OutputHuman), "output")
		cmd.PersistentFlags().Bool(jsonFlagName, false, "json")
		cmd.SetIn(strings.NewReader("2\n"))
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		values, err := promptForMissingLoopInputs(
			cmd,
			commandDeps{inputIsTerminal: func(io.Reader) bool { return true }},
			&stubClient{},
			"ws-alpha",
			definition,
			map[string]any{},
			false,
		)
		if err != nil {
			t.Fatalf("promptForMissingLoopInputs() error = %v", err)
		}
		if values["target"] != "prod" {
			t.Fatalf("target = %#v, want selected prod", values["target"])
		}
	})

	t.Run("Should leave missing values untouched when prompting is disabled", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		values, err := promptForMissingLoopInputs(
			&cobra.Command{Use: "loop-no-prompt-test"},
			commandDeps{inputIsTerminal: func(io.Reader) bool { return true }},
			&stubClient{},
			"ws-alpha",
			definition,
			map[string]any{},
			true,
		)
		if err != nil {
			t.Fatalf("promptForMissingLoopInputs() error = %v", err)
		}
		if len(values) != 0 {
			t.Fatalf("values = %#v, want missing values untouched", values)
		}
	})

	t.Run("Should treat configured defaults as satisfied without copying them into run inputs", func(t *testing.T) {
		t.Parallel()

		definition := testLoopDefinition("release", 1)
		definition.Inputs["target"] = dsl.Input{Type: dsl.InputTypeString, Required: true}
		calls := 0
		client := &stubClient{getLoopInputDefaultsFn: func(
			_ context.Context,
			workspaceID string,
			name string,
			scope contract.LoopInputDefaultsScope,
		) (contract.LoopInputDefaultsResponse, error) {
			calls++
			if workspaceID != "ws-alpha" || name != "release" {
				t.Fatalf("GetLoopInputDefaults target = %s/%s", workspaceID, name)
			}
			values := map[string]any{}
			if scope == contract.LoopInputDefaultsScopeUser {
				values["target"] = "configured"
			}
			return contract.LoopInputDefaultsResponse{LoopName: name, Scope: scope, Values: values}, nil
		}}
		cmd := &cobra.Command{Use: "loop-input-default-prompt-test"}
		cmd.PersistentFlags().String(outputFlagName, string(OutputHuman), "output")
		cmd.PersistentFlags().Bool(jsonFlagName, false, "json")
		cmd.SetIn(strings.NewReader(""))
		cmd.SetErr(io.Discard)
		values, err := promptForMissingLoopInputs(
			cmd,
			commandDeps{inputIsTerminal: func(io.Reader) bool { return true }},
			client,
			"ws-alpha",
			definition,
			map[string]any{},
			false,
		)
		if err != nil {
			t.Fatalf("promptForMissingLoopInputs() error = %v", err)
		}
		if calls != 2 || len(values) != 0 {
			t.Fatalf("configured default calls/values = %d/%#v, want 2 and daemon-resolved input", calls, values)
		}
	})

	t.Run("Should preserve prompted strings and sanitize authored terminal choices", func(t *testing.T) {
		t.Parallel()

		got, err := parsePromptedLoopInput(dsl.Input{Type: dsl.InputTypeString}, "null")
		if err != nil || got != "null" {
			t.Fatalf("parsePromptedLoopInput(string) = %#v, %v, want literal null", got, err)
		}
		var output bytes.Buffer
		selected, err := promptLoopInputValue(
			t.Context(),
			&output,
			bufio.NewReader(strings.NewReader("1\n")),
			"target\x1b",
			dsl.Input{Type: dsl.InputTypeString},
			[]string{"prod\x1b[31m\n"},
		)
		if err != nil {
			t.Fatalf("promptLoopInputValue() error = %v", err)
		}
		if selected != "prod\x1b[31m\n" {
			t.Fatalf("selected = %q, want exact authored value", selected)
		}
		if strings.ContainsAny(output.String(), "\x1b\r") {
			t.Fatalf("prompt output contains terminal controls: %q", output.String())
		}
	})
}

func loopNodeMutationStubForTest(
	t *testing.T,
	calls map[string]int,
	verb string,
	response contract.LoopMutationResponse,
) func(
	context.Context,
	string,
	string,
	string,
	contract.LoopNodeMutationRequest,
	agentidentity.Credentials,
) (contract.LoopMutationResponse, error) {
	t.Helper()
	return func(
		_ context.Context,
		workspaceID string,
		runID string,
		nodeID string,
		request contract.LoopNodeMutationRequest,
		_ agentidentity.Credentials,
	) (contract.LoopMutationResponse, error) {
		if workspaceID != "ws-alpha" || runID != "looprun-1" || nodeID != "worker" || request.Reason != "repair" {
			t.Fatalf("%s Loop node request = %s/%s/%s %#v", verb, workspaceID, runID, nodeID, request)
		}
		calls[verb]++
		return response, nil
	}
}

func TestLoopListShouldPreserveServerOwnedCatalogPages(t *testing.T) {
	t.Parallel()

	lastRunCreatedAt := time.Date(2026, 7, 10, 11, 0, 0, 0, time.UTC)
	response := contract.LoopsResponse{
		Loops: []contract.LoopCatalogEntryPayload{{
			Name:    "release",
			Source:  contract.LoopSourceWorkspace,
			Catalog: contract.LoopCatalogResourceSpec{Category: "delivery"},
			LastRun: &contract.LoopCatalogLastRunPayload{
				ID:        "run-release-latest",
				Status:    contract.LoopRunStatusRunning,
				CreatedAt: lastRunCreatedAt,
			},
			Aggregate30d:  contract.LoopCatalogAggregatePayload{Runs: 4, Succeeded: 2, Failed: 1},
			SuccessRate30: 0.5,
		}},
		Facets: contract.LoopCatalogFacetsPayload{
			Kinds:      map[string]int{"workspace": 7},
			Categories: map[string]int{"delivery": 5},
			Statuses:   map[string]int{"running": 3},
		},
		Page: contract.CountedCursorPagePayload{
			NextCursor: "cursor-next",
			HasMore:    true,
			Total:      7,
			Limit:      1,
		},
	}

	t.Run("Should forward filters and render the complete JSON envelope", func(t *testing.T) {
		t.Parallel()

		var captured LoopListQuery
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listLoopsFn: func(
				_ context.Context,
				workspaceID string,
				query LoopListQuery,
			) (contract.LoopsResponse, error) {
				if workspaceID != "ws-alpha" {
					t.Fatalf("ListLoops() workspace = %q, want ws-alpha", workspaceID)
				}
				captured = query
				return response, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop", "list", "--workspace", "alpha",
			"--query", "deploy", "--kind", "workspace", "--category", "delivery",
			"--status", "running", "--sort", "name", "--cursor", "cursor-prev", "--limit", "1",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop list) error = %v", err)
		}
		if captured.Search != "deploy" || captured.Kind != "workspace" || captured.Category != "delivery" ||
			captured.Status != "running" || captured.Sort != "name" ||
			captured.Cursor != "cursor-prev" || captured.Limit != 1 {
			t.Fatalf("ListLoops() query = %#v, want every server-owned filter", captured)
		}
		var decoded contract.LoopsResponse
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(loop list) error = %v", err)
		}
		if len(decoded.Loops) != 1 || decoded.Page.Total != 7 || decoded.Page.NextCursor != "cursor-next" ||
			decoded.Facets.Kinds["workspace"] != 7 {
			t.Fatalf("loop list JSON = %#v, want full page envelope", decoded)
		}
		lastRun := decoded.Loops[0].LastRun
		if lastRun == nil || lastRun.ID != "run-release-latest" ||
			lastRun.Status != contract.LoopRunStatusRunning || !lastRun.CreatedAt.Equal(lastRunCreatedAt) {
			t.Fatalf("loop list last_run = %#v, want lean run payload", lastRun)
		}
	})

	t.Run("Should append page and facets after JSONL items", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listLoopsFn: func(context.Context, string, LoopListQuery) (contract.LoopsResponse, error) {
				return response, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop", "list", "--workspace", "alpha", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(loop list jsonl) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 2 {
			t.Fatalf("loop list JSONL lines = %d, want item plus page; output=%q", len(lines), stdout)
		}
		var continuation struct {
			Type   string                            `json:"type"`
			Page   contract.CountedCursorPagePayload `json:"page"`
			Facets contract.LoopCatalogFacetsPayload `json:"facets"`
		}
		if err := json.Unmarshal([]byte(lines[1]), &continuation); err != nil {
			t.Fatalf("json.Unmarshal(loop page continuation) error = %v", err)
		}
		if continuation.Type != "page" || continuation.Page.NextCursor != "cursor-next" ||
			continuation.Facets.Statuses["running"] != 3 {
			t.Fatalf("loop page continuation = %#v", continuation)
		}
	})

	for _, output := range []string{"human", "toon"} {
		t.Run("Should expose continuation metadata in "+output, func(t *testing.T) {
			t.Parallel()

			deps := newTestDeps(t, &stubClient{
				getWorkspaceFn: resolveTestLoopWorkspace(t),
				listLoopsFn: func(context.Context, string, LoopListQuery) (contract.LoopsResponse, error) {
					return response, nil
				},
			})
			args := []string{"loop", "list", "--workspace", "alpha"}
			if output == "toon" {
				args = append(args, "-o", "toon")
			}
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("executeRootCommand(loop list %s) error = %v", output, err)
			}
			if !strings.Contains(stdout, "cursor-next") || !strings.Contains(strings.ToLower(stdout), "total") {
				t.Fatalf("loop list %s output = %q, want continuation metadata", output, stdout)
			}
		})
	}
}

func testAgentIdentityEnv(sessionID string, agentName string) func(string) string {
	return func(key string) string {
		switch key {
		case agentidentity.EnvSessionID:
			return sessionID
		case agentidentity.EnvAgent:
			return agentName
		default:
			return ""
		}
	}
}

func resolveTestLoopWorkspace(t *testing.T) func(context.Context, string) (WorkspaceDetailRecord, error) {
	t.Helper()

	return func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
		if ref != "alpha" {
			t.Fatalf("GetWorkspace ref = %q, want alpha", ref)
		}
		return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
	}
}

func testLoopDefinition(name string, version int) dsl.Definition {
	return dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Meta: dsl.Meta{
			Name:        name,
			Version:     version,
			Description: "Release loop",
			Catalog: dsl.CatalogMeta{
				UseWhen:  "release coordination is needed",
				Keywords: []string{"release", "qa"},
				Category: "delivery",
			},
		},
		Inputs: map[string]dsl.Input{
			"target": {Type: dsl.InputTypeString, Required: true},
		},
		Contract: dsl.Contract{
			Goal:             "Ship a release",
			DefinitionOfDone: "Release is verified",
			IterationCap:     2,
			Budget:           dsl.Budget{OnExceeded: dsl.BudgetExceededHalt},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{{
				ID:       "target",
				Class:    dsl.NodeClassSource,
				Kind:     string(dsl.SourceInput),
				InputRef: "target",
			}},
		},
		DefinitionExtensionState: &dsl.DefinitionExtensionState{
			Start: []dsl.StartBinding{{Kind: dsl.StartCLI}},
		},
	}
}

func loopRunDefinitionResponse(t testing.TB) func(
	context.Context,
	string,
	string,
) (contract.LoopResponse, error) {
	t.Helper()
	return func(_ context.Context, _ string, name string) (contract.LoopResponse, error) {
		return testLoopResponse(t, testLoopDefinition(name, 1)), nil
	}
}

func testLoopResponse(t testing.TB, definition dsl.Definition) contract.LoopResponse {
	t.Helper()

	document, err := contract.NewLoopDefinitionDocument(definition)
	if err != nil {
		t.Fatalf("NewLoopDefinitionDocument() error = %v", err)
	}
	return contract.LoopResponse{
		Loop: contract.LoopDefinitionPayload{
			Name:        definition.Meta.Name,
			Version:     definition.Meta.Version,
			Description: definition.Meta.Description,
			Source:      contract.LoopSourceUser,
			Definition:  document,
		},
	}
}

func writeTestLoopDefinition(t *testing.T, definition dsl.Definition) string {
	t.Helper()

	body := []byte(`apiVersion: compozy.loop/v1
kind: Loop
meta:
  name: ` + definition.Meta.Name + `
  version: ` + strconv.Itoa(definition.Meta.Version) + `
  description: Release loop
  catalog:
    use_when: release coordination is needed
    keywords: [release, qa]
    category: delivery
inputs:
  target:
    type: string
    required: true
contract:
  goal: Ship a release
  definition_of_done: Release is verified
  iteration_cap: 2
  no_progress:
    window: 0
  budget:
    tokens: 0
    wall_clock_sec: 0
    on_exceeded: halt
graph:
  nodes:
    - id: target
      class: source
      kind: input
      input_ref: target
  edges: []
start:
  - kind: cli
`)
	path := filepath.Join(t.TempDir(), definition.Meta.Name+".yaml")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatalf("os.WriteFile(%s) error = %v", path, err)
	}
	return path
}

func TestLoopAllWorkspacesCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should forward aggregate breadth without resolving the current project", func(t *testing.T) {
		t.Parallel()
		calls := 0
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				t.Fatal("unexpected workspace resolution")
				return WorkspaceDetailRecord{}, nil
			},
			listLoopsFn: func(_ context.Context, ws string, q LoopListQuery) (contract.LoopsResponse, error) {
				if ws != "" || !q.AllWorkspaces {
					t.Fatalf("scope %s %+v", ws, q)
				}
				calls++
				return contract.LoopsResponse{
					Aggregate: &contract.LoopCatalogBatchResponse{
						Entries: []contract.LoopCatalogAggregateEntryPayload{},
						Errors:  []contract.LoopCatalogWorkspaceError{},
					},
				}, nil
			},
			listLoopRunsFn: func(_ context.Context, ws string, q LoopRunListQuery) (contract.LoopRunsResponse, error) {
				if ws != "" || !q.AllWorkspaces {
					t.Fatalf("scope %s %+v", ws, q)
				}
				calls++
				return contract.LoopRunsResponse{}, nil
			},
			listLoopRequestsFn: func(_ context.Context, ws string, q LoopRequestListQuery) (contract.LoopRequestsResponse, error) {
				if ws != "" || !q.AllWorkspaces {
					t.Fatalf("scope %s %+v", ws, q)
				}
				calls++
				return contract.LoopRequestsResponse{}, nil
			},
		})
		for _, verb := range []string{"list", "runs", "requests"} {
			if _, _, err := executeRootCommand(t, deps, "loop", verb, "--all-workspaces", "-o", "json"); err != nil {
				t.Fatal(err)
			}
			if _, _, err := executeRootCommand(
				t,
				deps,
				"loop",
				verb,
				"--all-workspaces",
				"--workspace",
				"alpha",
			); err == nil {
				t.Fatal("accepted contradictory flags")
			}
		}
		if calls != 3 {
			t.Fatalf("calls = %d", calls)
		}
	})
}

func TestLoopInputValidationShouldRenderReadableAPIError(t *testing.T) {
	t.Parallel()

	t.Run("Should explain a type mismatch on a textual input", func(t *testing.T) {
		t.Parallel()

		body := []byte(
			`{"valid":false,"input_validation":{"loop":"deliver-phases",` +
				`"field":"gate_command","kind":"string","origin":"run","reason":"type_mismatch"}}`,
		)
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		want := `input "gate_command" (string) at run: type mismatch; ` +
			`quote it as a JSON string, for example --input 'gate_command="false"'`
		if err == nil || err.Error() != want {
			t.Fatalf("readAPIErrorBody() error = %v, want %q", err, want)
		}
		apiErr, ok := errors.AsType[*daemonAPIError](err)
		if !ok || apiErr.statusCode != http.StatusUnprocessableEntity {
			t.Fatalf("readAPIErrorBody() error = %#v, want the 422 daemon error", err)
		}
	})

	t.Run("Should name the rejected value for a non-textual input", func(t *testing.T) {
		t.Parallel()

		body := []byte(
			`{"valid":false,"input_validation":{"loop":"deliver-phases",` +
				`"field":"phase","kind":"number","value":"abc","origin":"run","reason":"type_mismatch"}}`,
		)
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		want := `input "phase" (number) at run: type mismatch for value "abc"`
		if err == nil || err.Error() != want {
			t.Fatalf("readAPIErrorBody() error = %v, want %q", err, want)
		}
	})

	t.Run("Should quote-hint every textual effective kind", func(t *testing.T) {
		t.Parallel()

		for _, kind := range []string{
			"string", "file", "agent", "ref", "skill", "loop", "worktree",
			"session", "workspace", "secret", "enum",
		} {
			body, marshalErr := json.Marshal(contract.LoopValidationResponse{
				InputValidation: &contract.LoopInputValidationErrorPayload{
					Loop: "deliver-phases", Field: " target ", Kind: kind,
					Origin: "run", Reason: "type_mismatch",
				},
			})
			if marshalErr != nil {
				t.Fatalf("json.Marshal() error = %v", marshalErr)
			}
			err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
			if err == nil || !strings.Contains(err.Error(), `--input 'target="false"'`) {
				t.Fatalf("kind %q message = %v, want the quoting hint", kind, err)
			}
		}

		body, marshalErr := json.Marshal(contract.LoopValidationResponse{
			InputValidation: &contract.LoopInputValidationErrorPayload{
				Loop: "deliver-phases", Field: "phase", Kind: "number",
				Origin: "run", Reason: "type_mismatch",
			},
		})
		if marshalErr != nil {
			t.Fatalf("json.Marshal() error = %v", marshalErr)
		}
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		if err == nil || strings.Contains(err.Error(), "quote it as a JSON string") {
			t.Fatalf("number kind message = %v, want no quoting hint", err)
		}
	})

	t.Run("Should redact credential-shaped rejected values", func(t *testing.T) {
		t.Parallel()

		body, marshalErr := json.Marshal(contract.LoopValidationResponse{
			InputValidation: &contract.LoopInputValidationErrorPayload{
				Loop: "deliver-phases", Field: "phase", Kind: "number",
				Value: "ghp_githubsecretvalue", Origin: "run", Reason: "type_mismatch",
			},
		})
		if marshalErr != nil {
			t.Fatalf("json.Marshal() error = %v", marshalErr)
		}
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		if err == nil {
			t.Fatal("readAPIErrorBody() error = nil, want the readable refusal")
		}
		message := err.Error()
		if strings.Contains(message, "ghp_githubsecretvalue") {
			t.Fatalf("message = %q, want the credential redacted", message)
		}
		if !strings.Contains(message, "[REDACTED]") {
			t.Fatalf("message = %q, want the redaction marker", message)
		}

		body, marshalErr = json.Marshal(contract.LoopValidationResponse{
			InputValidation: &contract.LoopInputValidationErrorPayload{
				Loop: "deliver-phases", Field: "gate_command", Kind: "string",
				Value: "false", Origin: "run", Reason: "type_mismatch",
			},
		})
		if marshalErr != nil {
			t.Fatalf("json.Marshal() error = %v", marshalErr)
		}
		err = readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		want := `input "gate_command" (string) at run: type mismatch for value "false"; ` +
			`quote it as a JSON string, for example --input 'gate_command="false"'`
		if err == nil || err.Error() != want {
			t.Fatalf("readAPIErrorBody() error = %v, want %q", err, want)
		}
	})

	t.Run("Should keep a hostile field key inside one shell word", func(t *testing.T) {
		t.Parallel()

		body, marshalErr := json.Marshal(contract.LoopValidationResponse{
			InputValidation: &contract.LoopInputValidationErrorPayload{
				Loop: "deliver-phases", Field: "gate'command\x1b[31m",
				Kind: "string", Origin: "run", Reason: "type_mismatch",
			},
		})
		if marshalErr != nil {
			t.Fatalf("json.Marshal() error = %v", marshalErr)
		}
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		if err == nil {
			t.Fatal("readAPIErrorBody() error = nil, want the readable refusal")
		}
		message := err.Error()
		if strings.Contains(message, "\x1b") {
			t.Fatalf("message = %q, want terminal controls stripped", message)
		}
		want := `--input 'gate'\''command` + "\uFFFD" + `[31m="false"'`
		if !strings.Contains(message, want) {
			t.Fatalf("message = %q, want %q", message, want)
		}
	})
}

func TestLoopNodeBulkQuarantineAndWatchAmendCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should map bulk requeue by quarantine reason", func(t *testing.T) {
		t.Parallel()
		var got contract.LoopBulkNodeReasonRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			bulkRequeueLoopNodesFn: func(
				_ context.Context,
				workspaceID string,
				runID string,
				req contract.LoopBulkNodeReasonRequest,
				_ agentidentity.Credentials,
			) (contract.LoopBulkNodeResponse, error) {
				if workspaceID != "ws-1" || runID != "run-1" {
					t.Fatalf("scope = %q/%q", workspaceID, runID)
				}
				got = req
				return contract.LoopBulkNodeResponse{
					Action:    "requeue",
					Reason:    req.Reason,
					Succeeded: 2,
					Results: []contract.LoopBulkNodeResultItem{
						{NodeID: "gate-a", ItemIndex: 0, Outcome: "succeeded"},
						{NodeID: "gate-b", ItemIndex: 0, Outcome: "succeeded"},
					},
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t, deps, "loop", "node", "requeue",
			"--workspace", "ws-1", "--run-id", "run-1",
			"--reason", "retired_task_gate", "--note", "recheck", "--limit", "5", "-o", "json",
		)
		if err != nil {
			t.Fatalf("bulk requeue error = %v", err)
		}
		if got.Reason != "retired_task_gate" || got.Note != "recheck" || got.Limit != 5 {
			t.Fatalf("bulk requeue request = %#v", got)
		}
		var resp contract.LoopBulkNodeResponse
		if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
			t.Fatalf("decode bulk requeue: %v", err)
		}
		if resp.Succeeded != 2 || len(resp.Results) != 2 {
			t.Fatalf("bulk requeue response = %#v", resp)
		}
	})

	t.Run("Should map bulk cancel and render human summary", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{
			bulkCancelLoopNodesFn: func(
				_ context.Context,
				_, _ string,
				req contract.LoopBulkNodeReasonRequest,
				_ agentidentity.Credentials,
			) (contract.LoopBulkNodeResponse, error) {
				if req.Reason != "retired_task_gate" {
					t.Fatalf("reason = %q", req.Reason)
				}
				return contract.LoopBulkNodeResponse{
					Action:    "cancel",
					Reason:    req.Reason,
					Succeeded: 1,
					Skipped:   1,
					Results: []contract.LoopBulkNodeResultItem{
						{NodeID: "gate-a", ItemIndex: 0, Outcome: "succeeded"},
						{NodeID: "gate-b", ItemIndex: 0, Outcome: "skipped", Code: "already_terminal"},
					},
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t, deps, "loop", "node", "cancel",
			"--workspace", "ws-1", "--run-id", "run-1", "--reason", "retired_task_gate",
		)
		if err != nil {
			t.Fatalf("bulk cancel error = %v", err)
		}
		for _, want := range []string{"gate-a", "already_terminal", "1 succeeded, 1 skipped, 0 failed."} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("bulk cancel human output missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("Should map bulk and single-node watch amendment", func(t *testing.T) {
		t.Parallel()
		var gotBulk contract.LoopBulkNodeAmendRequest
		var gotSingle contract.LoopNodeAmendRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			bulkAmendLoopNodesFn: func(
				_ context.Context,
				_, _ string,
				req contract.LoopBulkNodeAmendRequest,
				_ agentidentity.Credentials,
			) (contract.LoopBulkNodeResponse, error) {
				gotBulk = req
				return contract.LoopBulkNodeResponse{Action: "amend", Reason: req.Reason, Succeeded: 1}, nil
			},
			amendLoopNodeFn: func(
				_ context.Context,
				_, _, nodeID string,
				req contract.LoopNodeAmendRequest,
				_ agentidentity.Credentials,
			) (contract.LoopNodeAmendResponse, error) {
				if nodeID != "wait-1" {
					t.Fatalf("nodeID = %q", nodeID)
				}
				gotSingle = req
				return contract.LoopNodeAmendResponse{}, nil
			},
		})

		if _, _, err := executeRootCommand(
			t, deps, "loop", "node", "amend",
			"--workspace", "ws-1", "--run-id", "run-1",
			"--reason", "retired_watch_event",
			"--event", "loop.execution.completed",
			"--filter", `event.execution_id == "e1"`,
			"--note", "migrate", "-o", "json",
		); err != nil {
			t.Fatalf("bulk amend error = %v", err)
		}
		if gotBulk.Reason != "retired_watch_event" || gotBulk.Note != "migrate" ||
			len(gotBulk.Events) != 1 || gotBulk.Events[0].Kind != "loop.execution.completed" ||
			gotBulk.Events[0].Filter != `event.execution_id == "e1"` {
			t.Fatalf("bulk amend request = %#v", gotBulk)
		}

		if _, _, err := executeRootCommand(
			t, deps, "loop", "node", "amend",
			"--workspace", "ws-1", "--run-id", "run-1", "--node", "wait-1",
			"--wait", "loop.execution.completed", "--filter", `event.kind == "worker"`, "-o", "json",
		); err != nil {
			t.Fatalf("single watch amend error = %v", err)
		}
		if len(gotSingle.Events) != 1 || gotSingle.Events[0].Kind != "loop.execution.completed" ||
			gotSingle.Events[0].Filter != `event.kind == "worker"` {
			t.Fatalf("single watch amend request = %#v", gotSingle)
		}
	})

	t.Run("Should reject invalid bulk and amend flag combinations", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{})
		for _, tc := range []struct {
			args []string
			want string
		}{
			{
				args: []string{"loop", "node", "requeue", "--run-id", "run-1"},
				want: "--node or --reason is required",
			},
			{
				args: []string{"loop", "node", "cancel", "--run-id", "run-1", "--reason", "r", "--item", "0"},
				want: "--item requires --node",
			},
			{
				args: []string{"loop", "node", "amend", "--run-id", "run-1", "--reason", "r"},
				want: "requires --event or --wait",
			},
			{
				args: []string{
					"loop", "node", "amend", "--run-id", "run-1", "--node", "n1",
					"--payload", `{}`, "--event", "loop.execution.completed",
				},
				want: "--payload cannot be combined",
			},
			{
				args: []string{
					"loop", "node", "amend", "--run-id", "run-1", "--node", "n1",
					"--event", "a", "--wait", "b",
				},
				want: "--event and --wait cannot be combined",
			},
			{
				args: []string{
					"loop", "node", "amend", "--run-id", "run-1", "--node", "n1",
					"--filter", "true",
				},
				want: "--filter requires --event or --wait",
			},
		} {
			if _, _, err := executeRootCommand(t, deps, tc.args...); err == nil ||
				!strings.Contains(err.Error(), tc.want) {
				t.Fatalf("args %v error = %v, want %q", tc.args, err, tc.want)
			}
		}
	})
}

func TestLoopCatalogLanguage(t *testing.T) {
	t.Run("Should localize scores, counts and status but keep catalog data and TOON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopListBundle(contract.LoopsResponse{
			Loops: []contract.LoopCatalogEntryPayload{
				{
					Name:    "paused",
					Source:  contract.LoopSourceUser,
					Catalog: contract.LoopCatalogResourceSpec{Category: "active"},
					LastRun: &contract.LoopCatalogLastRunPayload{
						Status:    contract.LoopRunStatusRunning,
						BestScore: new(0.75),
					},
					Aggregate30d:  contract.LoopCatalogAggregatePayload{Runs: 1234},
					SuccessRate30: 0.5,
				},
			},
			Page: contract.CountedCursorPagePayload{Total: 1234, Limit: 1, HasMore: true, NextCursor: "blocked"},
		})
		got, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"paused", "active", "em execução", "0,75", "1.234", "50,0%", "blocked"} {
			if !strings.Contains(got, want) {
				t.Fatalf("catalog = %q, want %q", got, want)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "paused,read_only,active,running,--,0.75,1234,0.5") {
			t.Fatalf("catalog TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should preserve config paths while translating the effective strategy and sources", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		response := testLoopResponse(t, testLoopDefinition("running", 1))
		response.Loop.EffectiveConfig = &contract.LoopEffectiveConfig{
			IterationCap: 1234, ReattemptStrategy: contract.LoopReattemptFailedOnly,
			Sources: map[string]string{"/iteration_cap": "per_run"},
		}
		got, err := loopInspectOutputBundle(&response).human()
		if err != nil || !strings.Contains(got, "running") || !strings.Contains(got, "1.234") ||
			!strings.Contains(got, "apenas os nós com falha") || !strings.Contains(got, "/iteration_cap=por execução") {
			t.Fatalf("inspection = %q, %v", got, err)
		}
	})
}

func TestLoopNodeLanguage(t *testing.T) {
	t.Run("Should preserve node IDs and machine timestamps in the inventory", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopNodesOutputBundle(contract.LoopNodeInventoryResponse{
			Items: []contract.LoopNodeInventoryItem{{
				State: "quarantined", LoopRunID: "run", LoopName: "paused", Generation: 1234,
				NodeID: "running", ItemIndex: 0, StateAt: fixedTestNow,
			}},
		})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "em quarentena") || !strings.Contains(got, "running") ||
			!strings.Contains(got, "1.234") || !strings.Contains(got, "03/04/2026 12:00:00") {
			t.Fatalf("inventory = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "quarantined,run,paused,1234,running,0,2026-04-03T12:00:00Z") {
			t.Fatalf("inventory TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should keep the code and message when translating a bulk result", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopBulkNodeOutputBundle(contract.LoopBulkNodeResponse{
			Skipped: 1,
			Results: []contract.LoopBulkNodeResultItem{{
				NodeID: "gate", Outcome: "skipped", Code: "already_terminal", Message: "running",
			}},
		})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "ignorado") || !strings.Contains(got, "already_terminal") ||
			!strings.Contains(got, "running") || !strings.Contains(got, "Ignorados: 1") {
			t.Fatalf("bulk output = %q, %v", got, err)
		}
	})
}

func TestLoopInputLanguage(t *testing.T) {
	t.Run("Should translate the prompt and keep the field and selected value", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var output bytes.Buffer
		answer, err := promptLoopInputValue(
			t.Context(), &output, bufio.NewReader(strings.NewReader("1\n")), "active",
			dsl.Input{Type: dsl.InputTypeString}, []string{"running"},
		)
		if err != nil || answer != "running" || output.String() != "active (texto)\n  1) running\nValor: " {
			t.Fatalf("prompt = %q, answer = %q, err = %v", output.String(), answer, err)
		}
	})

	t.Run("Should keep the original prompt validation error and identify the Loop", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cause := &loop.InputValidationError{
			Loop: "running", Field: "active", Kind: "number",
			Origin: loop.InputOriginRun, Reason: loop.InputValidationReasonTypeMismatch, Value: "paused",
		}
		err := loopPromptValidationError(cause)
		got, ok := renderHumanExecutionError(err)
		if !ok || !errors.Is(err, cause) || err.Error() != cause.Error() ||
			!strings.Contains(got, `Loop running: entrada "active" (número) em execução`) ||
			!strings.Contains(got, `tipo incompatível para o valor "paused"`) {
			t.Fatalf("human error = %q, cause = %v", got, err)
		}
	})

	t.Run("Should keep the daemon error and the shell example in a localized diagnosis", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		body := []byte(`{"valid":false,"input_validation":{"loop":"deliver-phases",` +
			`"field":"gate_command","kind":"string","origin":"run","reason":"type_mismatch"}}`)
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		apiErr, ok := errors.AsType[*daemonAPIError](err)
		if !ok || apiErr.statusCode != http.StatusUnprocessableEntity ||
			!strings.Contains(err.Error(), "type mismatch") {
			t.Fatalf("daemon error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `entrada "gate_command" (texto) em execução: tipo incompatível`) ||
			!strings.Contains(got, `--input 'gate_command="false"'`) {
			t.Fatalf("human error = %q", got)
		}
	})
}

func TestLoopRequestLanguage(t *testing.T) {
	t.Run("Should pluralize request counts and keep the machine state", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			listLoopRequestsFn: func(
				context.Context, string, LoopRequestListQuery,
			) (contract.LoopRequestsResponse, error) {
				return contract.LoopRequestsResponse{
					Items:      []contract.LoopRequestPayload{{NodeID: "running", State: "pending"}},
					Aggregates: contract.LoopRequestAggregates{Pending: 1234},
				}, nil
			},
		})
		args := []string{"loop", "requests", "--workspace", "alpha"}
		out, _, err := executeRootCommand(t, deps, args...)
		if err != nil || strings.TrimSpace(out) != "1 solicitação · 1.234 pendentes" {
			t.Fatalf("requests = %q, err = %v", out, err)
		}
		out, _, err = executeRootCommand(t, deps, append(args, "-o", "json")...)
		var response contract.LoopRequestsResponse
		if err != nil || json.Unmarshal([]byte(out), &response) != nil || len(response.Items) != 1 ||
			response.Items[0].State != "pending" || response.Items[0].NodeID != "running" {
			t.Fatalf("requests JSON = %q, err = %v", out, err)
		}
	})

	t.Run("Should preserve the response payload and the node and run IDs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const payload = `{"answer":"pending"}`
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			respondLoopRequestFn: func(
				_ context.Context, _, _, _ string, request contract.RespondLoopRequest, _ agentidentity.Credentials,
			) (contract.RespondLoopRequestResponse, error) {
				if string(request.Payload) != payload {
					t.Fatalf("payload = %s", request.Payload)
				}
				return contract.RespondLoopRequestResponse{OK: true, RunID: "running", NodeID: "active"}, nil
			},
		})
		out, prompt, err := executeRootCommandWithInput(t, deps, payload+"\n", "loop", "respond",
			"--workspace", "alpha", "--run-id", "running", "--generation", "7",
			"--node", "active", "--decision", "respond", "--payload-stdin")
		if err != nil || !strings.Contains(prompt, "Resposta em JSON: ") ||
			strings.TrimSpace(out) != "respondida · active · execução running retomada" {
			t.Fatalf("response = %q, prompt = %q, err = %v", out, prompt, err)
		}
	})
}

func TestLoopProjectLanguage(t *testing.T) {
	t.Run("Should translate the source layer and limits but keep project and Loop names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopCatalogBatchBundle(contract.LoopCatalogBatchResponse{
			Entries: []contract.LoopCatalogAggregateEntryPayload{
				{
					WorkspaceID: "ws",
					Name:        "running",
					Source:      contract.LoopCatalogSourcePayload{Layer: "workspace_profile"},
				},
			},
			Truncated: true,
		}, map[string]string{"ws": "User"})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "User") || !strings.Contains(got, "running") ||
			!strings.Contains(got, "perfil do workspace") || !strings.Contains(got, "2.000 no total") {
			t.Fatalf("human catalog = %q, err = %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "workspace_profile") || strings.Contains(toon, "perfil do workspace") {
			t.Fatalf("TOON = %q, err = %v", toon, err)
		}
	})

	t.Run("Should show the user scope and keep the daemon code and workspace ID", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopCatalogBatchBundle(contract.LoopCatalogBatchResponse{
			Errors: []contract.LoopCatalogWorkspaceError{
				{Code: "loop_config_invalid", Message: "running"},
				{WorkspaceID: "active", Code: "loop_config_invalid", Message: "paused"},
			},
		}, nil)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "Usuário: loop_config_invalid: running") ||
			!strings.Contains(got, "active: loop_config_invalid: paused") {
			t.Fatalf("human catalog errors = %q, err = %v", got, err)
		}
	})
}

func TestLoopTimeTravelLanguage(t *testing.T) {
	t.Run("Should distinguish generations and runs without changing the diff payload", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, tc := range []struct {
			kind  string
			nodes int
			want  string
		}{
			{"generation", 1, "Diferenças entre gerações · 1 alteração de nó"},
			{"run", 2, "Diferenças entre execuções · 2 alterações de nós"},
		} {
			bundle := loopDiffOutputBundle(contract.LoopDiffResponse{
				Kind: tc.kind, Nodes: make([]contract.LoopDiffNodeRow, tc.nodes),
			})
			got, err := bundle.human()
			if err != nil || got != tc.want {
				t.Fatalf("diff = %q, err = %v", got, err)
			}
			toon, err := bundle.toon()
			if err != nil || !strings.Contains(toon, tc.kind) || strings.Contains(toon, "Diferenças") {
				t.Fatalf("TOON = %q, err = %v", toon, err)
			}
		}
	})

	t.Run("Should format the generation and keep both run IDs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			forkLoopRunFn: func(
				_ context.Context, _, source string, request contract.ForkLoopRequest, _ agentidentity.Credentials,
			) (contract.ForkLoopResponse, error) {
				if source != "active" || request.Generation != 1234 {
					t.Fatalf("source = %q, generation = %d", source, request.Generation)
				}
				return contract.ForkLoopResponse{Run: contract.LoopRunPayload{ID: "running"}}, nil
			},
		})
		got, _, err := executeRootCommand(t, deps, "loop", "fork", "--workspace", "alpha",
			"--run-id", "active", "--generation", "1234")
		if err != nil || strings.TrimSpace(got) != "bifurcação · running · origem: active, geração 1.234" {
			t.Fatalf("fork = %q, err = %v", got, err)
		}
	})
}

func TestLoopTurnsLanguage(t *testing.T) {
	t.Run("Should count Goal turns without translating the node IDs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopTurnsOutputBundle(contract.GoalTurnPage{Turns: []contract.GoalTurn{{NodeID: "running"}}})
		got, err := bundle.human()
		if err != nil || got != "1 turno da Meta" {
			t.Fatalf("human turn count = %q, err = %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "running") || strings.Contains(toon, "turno da Meta") {
			t.Fatalf("TOON = %q, err = %v", toon, err)
		}
	})

	t.Run("Should explain the required node and keep the flag names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{getWorkspaceFn: resolveTestLoopWorkspace(t)})
		_, _, err := executeRootCommand(t, deps, "loop", "turns", "--workspace", "alpha",
			"--run", "run-goal", "--item", "1")
		assertErrorContains(t, err, "--item requires --node")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "--item exige --node") {
			t.Fatalf("human item error = %q", got)
		}
	})
}

func TestLoopDefinitionLanguage(t *testing.T) {
	t.Run("Should report whether the daemon accepted the definition", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		path := writeTestLoopDefinition(t, testLoopDefinition("release", 1))
		valid := false
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			validateLoopFn: func(
				context.Context, string, string, contract.ValidateLoopRequest,
			) (contract.LoopValidationResponse, error) {
				return contract.LoopValidationResponse{Valid: valid}, nil
			},
		})
		args := []string{"loop", "validate", "--workspace", "alpha", "--file", path}
		got, _, err := executeRootCommand(t, deps, args...)
		if err != nil || strings.TrimSpace(got) != "Falha na validação do Loop" {
			t.Fatalf("invalid definition = %q, err = %v", got, err)
		}
		valid = true
		got, _, err = executeRootCommand(t, deps, args...)
		if err != nil || strings.TrimSpace(got) != "Loop validado com sucesso" {
			t.Fatalf("valid definition = %q, err = %v", got, err)
		}
	})

	t.Run("Should keep the editor name and the original lookup failure", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cause := errors.New("running")
		_, err := loopEditorCommand(commandDeps{
			getenv:   func(string) string { return "active" },
			lookPath: func(string) (string, error) { return "", cause },
		}, "")
		if !errors.Is(err, cause) || err.Error() != `cli: resolve editor "active": running` {
			t.Fatalf("editor error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `falha ao localizar o editor "active": running`) {
			t.Fatalf("human error = %q", got)
		}
	})
}

func TestLoopConfigLanguage(t *testing.T) {
	t.Run("Should keep the Loop name and send the original numeric value", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			putLoopConfigFn: func(
				_ context.Context, _, name string, request contract.PutLoopConfigRequest, _ agentidentity.Credentials,
			) (contract.LoopConfigResponse, error) {
				if name != "active" || request.Config.IterationCap == nil || *request.Config.IterationCap != 9 {
					t.Fatalf("name = %q, request = %#v", name, request)
				}
				return contract.LoopConfigResponse{Config: &request.Config}, nil
			},
		})
		out, _, err := executeRootCommand(t, deps, "loop", "configure", "--workspace", "alpha",
			"--name", "active", "--set", "iteration_cap=9")
		if err != nil || strings.TrimSpace(out) != "Loop active configurado" {
			t.Fatalf("config = %q, err = %v", out, err)
		}
	})

	t.Run("Should explain repeated keys without translating them", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseLoopConfigSetFlags([]string{"running=true", "running=false"})
		assertErrorContains(t, err, `duplicate --set key "running"`)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `chave "running" repetida em --set`) {
			t.Fatalf("human error = %q", got)
		}
	})
}

func TestLoopDryRunLanguage(t *testing.T) {
	t.Run("Should format limits and origins but leave input JSON and the Web URL intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const link = "https://example.com/loop-runs/running"
		response := contract.RunLoopResponse{
			WebURL: link,
			DryRun: &contract.LoopPlanPayload{
				ResolvedInputs: map[string]any{"active": "running"},
				InputOrigins:   map[string]contract.LoopInputOrigin{"active": contract.LoopInputOriginRun},
				EffectiveConfig: contract.LoopEffectiveConfig{
					IterationCap: 1234, Sources: map[string]string{"/iteration_cap": "per_run"},
				},
			},
		}
		bundle := loopRunOutputBundle(response, "Loop")
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, `Entrada active="running" (origem: execução)`) ||
			!strings.Contains(got, "Limite efetivo de iterações=1.234 (origem: por execução)") ||
			!strings.HasSuffix(got, link) {
			t.Fatalf("human plan = %q, err = %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "per_run") || !strings.Contains(toon, "1234") {
			t.Fatalf("TOON = %q, err = %v", toon, err)
		}
	})

	t.Run("Should keep the repeated input name and the original error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseLoopInputFlagText([]string{"pending=1", "pending=2"})
		assertErrorContains(t, err, `duplicate --input key "pending"`)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `chave "pending" repetida em --input`) {
			t.Fatalf("human input error = %q", got)
		}
	})
}

func TestLoopDecisionLanguage(t *testing.T) {
	t.Run("Should name the gate decision in Portuguese and keep the submitted value", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var decision contract.LoopGateDecision
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			approveLoopRunFn: func(
				_ context.Context, _, _ string, request contract.ApproveLoopRunRequest, _ agentidentity.Credentials,
			) error {
				decision = request.Decision
				return nil
			},
		})
		for _, tc := range []struct {
			value contract.LoopGateDecision
			want  string
		}{
			{contract.LoopGateDecisionApprove, "Loop active aprovado"},
			{contract.LoopGateDecisionReject, "Loop active rejeitado"},
			{contract.LoopGateDecisionRequestChanges, "Loop active com alterações solicitadas"},
		} {
			got, _, err := executeRootCommand(t, deps, "loop", "approve", "active", "--workspace", "alpha",
				"--gate", "human-review", "--decision", string(tc.value))
			if err != nil || strings.TrimSpace(got) != tc.want || decision != tc.value {
				t.Fatalf("decision = %q, report = %q, err = %v", decision, got, err)
			}
		}
	})

	t.Run("Should keep the accepted decision tokens in the diagnostic", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseLoopGateDecision("unknown")
		assertErrorContains(t, err, "--decision must be approve, request_changes, or reject")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "use approve, request_changes ou reject em --decision") {
			t.Fatalf("human error = %q", got)
		}
	})
}
