package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/providers"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/version"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStartInitializeContract(t *testing.T) {
	t.Parallel()

	t.Run("Should send the ACP protocol version as a JSON number", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "initialize.jsonl")
		proc := startHelperProcess(t, driver, "initialize_contract", "", StartOpts{
			Env: helperEnvWithCapture("initialize_contract", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		params := captureRequestParams(t, captureFile, acpsdk.AgentMethodInitialize)
		protocolVersionJSON, ok := params["protocolVersion"]
		if !ok {
			t.Fatal("initialize protocolVersion missing")
		}

		var protocolVersion int
		if err := json.Unmarshal(protocolVersionJSON, &protocolVersion); err != nil {
			t.Fatalf("initialize protocolVersion = %s, want JSON number: %v", protocolVersionJSON, err)
		}
		if protocolVersion != acpsdk.ProtocolVersionNumber {
			t.Fatalf(
				"initialize protocolVersion = %d, want %d",
				protocolVersion,
				acpsdk.ProtocolVersionNumber,
			)
		}
		var capabilities struct {
			Meta        map[string]any                    `json:"_meta"`
			Terminal    bool                              `json:"terminal"`
			Session     *acpsdk.ClientSessionCapabilities `json:"session"`
			Elicitation *struct {
				Form json.RawMessage `json:"form"`
			} `json:"elicitation"`
		}
		if err := json.Unmarshal(params["clientCapabilities"], &capabilities); err != nil {
			t.Fatalf("decode initialize clientCapabilities: %v", err)
		}
		if !capabilities.Terminal {
			t.Fatal("clientCapabilities.terminal = false, want true")
		}
		if capabilities.Session == nil || capabilities.Session.ConfigOptions == nil ||
			capabilities.Session.ConfigOptions.Boolean == nil {
			t.Fatal("client does not advertise boolean session options")
		}
		if capabilities.Elicitation == nil || len(capabilities.Elicitation.Form) == 0 {
			t.Fatal("clientCapabilities.elicitation.form is absent, want form elicitation advertised")
		}
		if value, ok := capabilities.Meta["terminal_output"]; ok {
			t.Fatalf("clientCapabilities._meta.terminal_output = %#v, want absent", value)
		}
	})

	for _, providerName := range slices.Sorted(maps.Keys(compozyconfig.BuiltinProviders())) {
		t.Run(
			"Should negotiate filesystem and terminal capabilities for "+providerName,
			func(t *testing.T) {
				t.Parallel()

				cfg := compozyconfig.Config{}
				provider, err := cfg.ResolveProvider(providerName)
				if err != nil {
					t.Fatalf("ResolveProvider(%q): %v", providerName, err)
				}
				driver := New()
				captureFile := filepath.Join(t.TempDir(), "initialize.jsonl")
				proc := startHelperProcess(t, driver, "initialize_contract", "", StartOpts{
					Env:            helperEnvWithCapture("initialize_contract", "", captureFile),
					ProviderConfig: &provider,
				})
				defer stopProcess(t, driver, proc)

				params := captureRequestParams(t, captureFile, acpsdk.AgentMethodInitialize)
				var capabilities acpsdk.ClientCapabilities
				if err := json.Unmarshal(params["clientCapabilities"], &capabilities); err != nil {
					t.Fatalf("decode initialize clientCapabilities: %v", err)
				}
				wantFS := providerName != "agy"
				if capabilities.Fs.ReadTextFile != wantFS || capabilities.Fs.WriteTextFile != wantFS {
					t.Fatalf(
						"clientCapabilities.fs = %+v, want readTextFile and writeTextFile both %t",
						capabilities.Fs,
						wantFS,
					)
				}
				if !capabilities.Terminal {
					t.Fatal("clientCapabilities.terminal = false, want true")
				}
			},
		)
	}
}

func TestStartCapturesPromptCapabilities(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		scenario string
		want     Caps
	}{
		{
			name:     "Should preserve the image prompt capability after session negotiation",
			scenario: "prompt_capabilities_image",
			want:     Caps{PromptImage: true},
		},
		{
			name:     "Should preserve the audio prompt capability after session negotiation",
			scenario: "prompt_capabilities_audio",
			want:     Caps{PromptAudio: true},
		},
		{
			name:     "Should preserve the embedded-context prompt capability after session negotiation",
			scenario: "prompt_capabilities_embedded_context",
			want:     Caps{PromptEmbeddedContext: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			driver := New()
			proc := startHelperProcess(t, driver, tt.scenario, "", StartOpts{})
			t.Cleanup(func() {
				stopProcess(t, driver, proc)
			})

			caps := proc.CapsSnapshot()
			if got, want := caps.PromptImage, tt.want.PromptImage; got != want {
				t.Fatalf("Start() PromptImage = %t, want %t", got, want)
			}
			if got, want := caps.PromptAudio, tt.want.PromptAudio; got != want {
				t.Fatalf("Start() PromptAudio = %t, want %t", got, want)
			}
			if got, want := caps.PromptEmbeddedContext, tt.want.PromptEmbeddedContext; got != want {
				t.Fatalf("Start() PromptEmbeddedContext = %t, want %t", got, want)
			}
		})
	}
}

func TestStartCapturesSessionLifecycleCapabilities(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		scenario   string
		wantFork   bool
		wantResume bool
	}{
		{
			name:       "Should capture advertised session fork and resume capabilities",
			scenario:   "fork_session",
			wantFork:   true,
			wantResume: true,
		},
		{
			name:     "Should leave fork and resume false when the agent omits them",
			scenario: "prompt_capabilities_image",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			driver := New()
			proc := startHelperProcess(t, driver, tt.scenario, "", StartOpts{})
			t.Cleanup(func() {
				stopProcess(t, driver, proc)
			})

			caps := proc.CapsSnapshot()
			if got := caps.SupportsForkSession; got != tt.wantFork {
				t.Fatalf("Start() SupportsForkSession = %t, want %t", got, tt.wantFork)
			}
			if got := caps.SupportsResumeSession; got != tt.wantResume {
				t.Fatalf("Start() SupportsResumeSession = %t, want %t", got, tt.wantResume)
			}
			cloned := CloneCaps(caps)
			if cloned.SupportsForkSession != tt.wantFork || cloned.SupportsResumeSession != tt.wantResume {
				t.Fatalf("CloneCaps() = %+v, want fork=%t resume=%t", cloned, tt.wantFork, tt.wantResume)
			}
		})
	}
}

func TestStartActivatesMCPAfterInitializeBeforeSessionNegotiation(t *testing.T) {
	t.Parallel()

	t.Run("Should activate MCP after initialize and before session negotiation", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "mcp-activation-order.jsonl")
		activated := false
		proc := startHelperProcess(t, driver, "stream_updates", "", StartOpts{
			Env: helperEnvWithCapture("stream_updates", "", captureFile),
			MCPServers: []compozyconfig.MCPServer{{
				Name:      "compozy-hosted-tools",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   "/bin/compozy",
			}},
			MCPStartup: &MCPStartupHooks{Activate: func(ctx context.Context) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if !captureMethodExists(t, captureFile, acpsdk.AgentMethodInitialize) {
					t.Fatal("MCP activation ran before ACP initialize completed")
				}
				if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionNew) {
					t.Fatal("MCP activation ran after ACP session/new")
				}
				activated = true
				return nil
			}},
		})
		defer stopProcess(t, driver, proc)

		if !activated {
			t.Fatal("MCP activation did not run")
		}
		if !captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionNew) {
			t.Fatal("ACP session/new was not sent after MCP activation")
		}
	})

	t.Run("Should stop before session negotiation when MCP activation fails", func(t *testing.T) {
		t.Parallel()

		activationErr := errors.New("MCP activation failed")
		driver := New()
		captureFile := filepath.Join(t.TempDir(), "mcp-activation-failure.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:   "helper",
			Command:     helperCommand(t),
			Cwd:         t.TempDir(),
			Env:         helperEnvWithCapture("stream_updates", "", captureFile),
			Permissions: compozyconfig.PermissionModeApproveAll,
			MCPServers: []compozyconfig.MCPServer{{
				Name:      "compozy-hosted-tools",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   "/bin/compozy",
			}},
			MCPStartup: &MCPStartupHooks{Activate: func(context.Context) error {
				return activationErr
			}},
		})
		if proc != nil {
			defer stopProcess(t, driver, proc)
			t.Fatalf("Start() process = %#v, want nil after activation failure", proc)
		}
		if !errors.Is(err, activationErr) {
			t.Fatalf("Start() error = %v, want wrapped activation error", err)
		}
		if !captureMethodExists(t, captureFile, acpsdk.AgentMethodInitialize) {
			t.Fatal("ACP initialize was not sent before MCP activation")
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionNew) {
			t.Fatal("ACP session/new was sent after MCP activation failed")
		}
	})
}

func TestDaemonMatchedEnvPinsCurrentBinary(t *testing.T) {
	t.Parallel()

	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	if resolved, resolveErr := filepath.EvalSymlinks(
		executable,
	); resolveErr == nil &&
		strings.TrimSpace(resolved) != "" {
		executable = resolved
	}
	binDir := filepath.Dir(executable)

	env := DaemonMatchedEnv([]string{
		"PATH=/should-be-ignored",
		"FOO=bar",
		"COMPOZY_BIN=/should-be-replaced",
		"PATH=/usr/local/bin" + string(os.PathListSeparator) + binDir + string(os.PathListSeparator) + "/usr/bin",
		"COMPOZY_BIN=/should-also-be-replaced",
	})

	gotCompozyBin, ok := envValue(env, "COMPOZY_BIN")
	if !ok || gotCompozyBin != executable {
		t.Fatalf("DaemonMatchedEnv() COMPOZY_BIN = %q, %v, want %q", gotCompozyBin, ok, executable)
	}

	gotPath, ok := envValue(env, "PATH")
	if !ok {
		t.Fatal("DaemonMatchedEnv() PATH missing")
	}
	wantPath := binDir + string(os.PathListSeparator) + "/usr/local/bin" + string(os.PathListSeparator) + "/usr/bin"
	if gotPath != wantPath {
		t.Fatalf("DaemonMatchedEnv() PATH = %q, want %q", gotPath, wantPath)
	}

	pathCount := 0
	compozyBinCount := 0
	for _, variable := range env {
		switch {
		case strings.HasPrefix(variable, "PATH="):
			pathCount++
		case strings.HasPrefix(variable, "COMPOZY_BIN="):
			compozyBinCount++
		}
	}
	if pathCount != 1 || compozyBinCount != 1 {
		t.Fatalf(
			"DaemonMatchedEnv() duplicate entries remain: PATH=%d COMPOZY_BIN=%d env=%#v",
			pathCount,
			compozyBinCount,
			env,
		)
	}
}

func TestStartClaudeStaleModelPicker(t *testing.T) {
	t.Parallel()
	// Owner: ACP driver; canonical start negotiation suite with a subprocess protocol boundary.
	// Invariant: authenticated Claude starts negotiate the exact pin despite a stale built-in picker.
	for _, tc := range []struct {
		name      string
		model     string
		response  string
		inputOnly bool
		resume    bool
	}{
		{name: "fresh Opus", model: "claude-opus-5-5"},
		{name: "resumed Opus", model: "claude-opus-5-5", resume: true},
		{name: "fresh Fable", model: "claude-fable-5-2"},
		{name: "resumed Fable", model: "claude-fable-5-2", resume: true},
		{name: "fresh input only", model: "claude-opus-5-5", inputOnly: true},
		{name: "resumed input only", model: "claude-opus-5-5", inputOnly: true, resume: true},
		{name: "fresh provider refusal", model: "claude-opus-5-5", response: "reject"},
		{name: "resumed provider refusal", model: "claude-opus-5-5", response: "reject", resume: true},
		{name: "fresh unconfirmed model", model: "claude-opus-5-5", response: "unconfirmed"},
		{name: "resumed unconfirmed model", model: "claude-opus-5-5", response: "unconfirmed", resume: true},
		{name: "fresh ignored startup option", model: "claude-opus-5-5", response: "ignored"},
		{name: "resumed ignored startup option", model: "claude-opus-5-5", response: "ignored", resume: true},
	} {
		t.Run("Should preserve the authenticated full model with stale picker and "+tc.name, func(t *testing.T) {
			t.Parallel()
			capture := filepath.Join(t.TempDir(), "requests.jsonl")
			provider := compozyconfig.BuiltinProviders()["claude"]
			command := helperCommand(t) + " @agentclientprotocol/claude-agent-acp@latest"
			provider.Command = command
			var probes atomic.Int64
			probe := &providers.ProbeEnv{
				ProviderName: "claude",
				BypassCache:  true,
				LookPath:     func(string) (string, error) { return os.Executable() },
				ResolveCommand: func(context.Context, string, []string, string) (string, error) {
					return os.Executable()
				},
				RunCommand: func(context.Context, providers.ProviderAuthCommandSpec) (providers.ProviderAuthCommandResult, error) {
					probes.Add(1)
					return providers.ProviderAuthCommandResult{Stdout: `{"loggedIn":true}`}, nil
				},
			}
			resumeID, wantSessionID := "", "sess-new"
			if tc.resume {
				resumeID, wantSessionID = "existing-claude", "existing-claude"
			}
			// The ignored-startup-option cases pin a permanent rejection, so a short
			// catalog budget keeps them from waiting the full readiness window.
			driver := newTestDriverWithCatalogBudget(
				t, 400*time.Millisecond, WithProviderPreStarter(providers.NewPreStarter()),
			)
			proc, err := driver.Start(t.Context(), StartOpts{
				AgentName: "helper", ProviderName: "claude", ProviderConfig: &provider,
				ProviderAuthEnv: probe, Command: command, Cwd: t.TempDir(),
				Env:             helperEnvWithCapture("load_claude_stale_models", tc.response, capture),
				ResumeSessionID: resumeID, PreferredModel: tc.model, InputOnly: tc.inputOnly,
			})
			if probes.Load() != 1 {
				t.Fatalf("authenticated probes = %d, want 1", probes.Load())
			}
			if proc != nil {
				t.Cleanup(func() { stopProcess(t, driver, proc) })
			}
			if attempts := len(captureRequestParamsForMethod(t, capture, acpsdk.AgentMethodInitialize)); attempts != 1 {
				t.Fatalf("startup attempts = %d, want 1", attempts)
			}
			wantSetters := 1
			if tc.response == "ignored" {
				wantSetters = 0
			}
			setters := len(captureRequestParamsForMethod(t, capture, acpsdk.AgentMethodSessionSetConfigOption))
			if setters != wantSetters {
				t.Fatalf("model setters = %d, want %d", setters, wantSetters)
			}
			if tc.response != "" {
				diagnostic, ok := ProviderFailureDiagnosticFromError(err)
				failure, _ := FailureFromError(err, store.FailurePrompt)
				if err == nil || proc != nil || !ok || diagnostic.Action != ProviderFailureActionChangeModel ||
					failure == nil || failure.Kind != store.FailureProtocol ||
					!strings.Contains(err.Error(), tc.model) || !strings.Contains(err.Error(), `provider "claude"`) {
					t.Fatalf("model refusal = %v, process = %v, diagnostic = %#v", err, proc, diagnostic)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			option, ok := ModelConfigOption(proc.CapsSnapshot().ConfigOptions)
			if proc.SessionID != wantSessionID || !ok || option.CurrentValueID != tc.model {
				t.Fatalf("started conversation/model = %q / %#v", proc.SessionID, option)
			}
			request := decodeCapturedSetSessionConfigOptionRequest(t,
				captureRequestParams(t, capture, acpsdk.AgentMethodSessionSetConfigOption))
			if request.ConfigID != "model" || request.Value != tc.model {
				t.Fatalf("model acknowledgement = %#v, want exact pin %q", request, tc.model)
			}
		})
	}
}

func TestStartResumeUsesLoadSession(t *testing.T) {
	t.Parallel()
	// Invariant: a resume-only ACP agent retains its native conversation without transcript replay.
	// Owner: ACP driver; canonical start negotiation suite with a subprocess at the protocol boundary.

	t.Run("Should keep an already observed full model absent from the picker without resetting it", func(t *testing.T) {
		t.Parallel()
		const model = "claude-opus-5-5"
		capture := filepath.Join(t.TempDir(), "requests.jsonl")
		driver := New()
		proc := startHelperProcess(t, driver, "load_model_current", model, StartOpts{
			ResumeSessionID: "existing-claude", PreferredModel: model,
			Env: helperEnvWithCapture("load_model_current", model, capture),
		})
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		option, ok := ModelConfigOption(proc.CapsSnapshot().ConfigOptions)
		if !ok || option.CurrentValueID != model ||
			captureMethodExists(t, capture, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatalf("observed full model was not preserved without a setter: %#v", option)
		}
	})

	// Invariant: a native sign-out is classified before the resume adapter's offline model list.
	// Owner: ACP driver; existing subprocess start/resume contract suite.
	t.Run("Should resume the pinned full Claude model after sign in restores its model list", func(t *testing.T) {
		t.Parallel()
		driver := New(WithProviderPreStarter(providers.NewPreStarter()))
		credential := filepath.Join(t.TempDir(), "signed-in")
		provider := compozyconfig.BuiltinProviders()["claude"]
		provider.Command = helperCommand(t)
		probe := &providers.ProbeEnv{
			ProviderName:   "claude",
			BypassCache:    true,
			LookPath:       func(string) (string, error) { return os.Executable() },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) { return os.Executable() },
			RunCommand: func(context.Context, providers.ProviderAuthCommandSpec) (providers.ProviderAuthCommandResult, error) {
				if _, err := os.Stat(credential); err == nil {
					return providers.ProviderAuthCommandResult{Stdout: `{"loggedIn":true}`}, nil
				}
				return providers.ProviderAuthCommandResult{ExitCode: 1, Stdout: `{"loggedIn":false}`}, nil
			},
		}
		opts := StartOpts{AgentName: "helper", ProviderName: "claude", ProviderConfig: &provider,
			ProviderAuthEnv: probe, Command: helperCommand(t), Cwd: t.TempDir(),
			Env: helperEnv("load_claude_models", credential), ResumeSessionID: "existing-claude",
			PreferredModel: "claude-opus-5-5"}
		proc, err := driver.Start(t.Context(), opts)
		if proc != nil {
			stopProcess(t, driver, proc)
			t.Fatal("signed-out provider started")
		}
		diagnostic, ok := ProviderFailureDiagnosticFromError(err)
		if !ok || diagnostic.Action != ProviderFailureActionLogin {
			t.Fatalf("signed-out resume = %v, want native login guidance before model negotiation", err)
		}
		if err := os.WriteFile(credential, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		proc, err = driver.Start(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopProcess(t, driver, proc) })
		if proc.SessionID != opts.ResumeSessionID {
			t.Fatalf("conversation = %q", proc.SessionID)
		}
		option, ok := ModelConfigOption(proc.CapsSnapshot().ConfigOptions)
		if !ok || option.CurrentValueID != opts.PreferredModel {
			t.Fatalf("resumed model = %#v", option)
		}
	})

	t.Run("Should use session resume when load is unsupported", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "resume_session", "", StartOpts{ResumeSessionID: "sess-existing"})
		defer stopProcess(t, driver, proc)
		if proc.SessionID != "sess-existing" ||
			!slices.Equal(proc.CapsSnapshot().SupportedModes, []string{"loaded-mode"}) {
			t.Fatalf("resume did not preserve native binding and modes: %q %#v", proc.SessionID, proc.CapsSnapshot())
		}
	})

	t.Run("Should resume through loadSession when a prior session ID is provided", func(t *testing.T) {
		t.Parallel()

		driver := New()
		proc := startHelperProcess(t, driver, "load_session", "", StartOpts{
			ResumeSessionID: "sess-existing",
		})
		defer stopProcess(t, driver, proc)

		if proc.SessionID != "sess-existing" {
			t.Fatalf("Start() session id = %q, want %q", proc.SessionID, "sess-existing")
		}
		caps := proc.CapsSnapshot()
		if !caps.SupportsLoadSession {
			t.Fatal("Start() SupportsLoadSession = false, want true")
		}
		if !slices.Equal(caps.SupportedModes, []string{"loaded-mode"}) {
			t.Fatalf("Start() supported modes = %#v, want %#v", caps.SupportedModes, []string{"loaded-mode"})
		}
	})
}

func TestStartApproveAllSetsPermissiveSessionModeWhenSupported(t *testing.T) {
	t.Parallel()

	driver := New()
	captureFile := filepath.Join(t.TempDir(), "session-set-mode-new.jsonl")
	proc := startHelperProcess(t, driver, "mode_mapping", "", StartOpts{
		Permissions: compozyconfig.PermissionModeApproveAll,
		Env:         helperEnvWithCapture("mode_mapping", "", captureFile),
	})
	defer stopProcess(t, driver, proc)

	params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode)
	request := decodeCapturedSetSessionModeRequest(t, params)
	if got, want := request.SessionID, "sess-new"; got != want {
		t.Fatalf("set-mode session id = %q, want %q", got, want)
	}
	if got, want := request.ModeID, "bypassPermissions"; got != want {
		t.Fatalf("set-mode mode id = %q, want %q", got, want)
	}
}

func TestStartUnrestrictedModeAdvertisement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, scenario, provider, value, wantError string
		wantSelection                              bool
	}{
		{name: "Should start Claude without a mode option", scenario: "config_options", provider: "claude", value: "bypassPermissions"},
		{name: "Should start Codex without a mode option", scenario: "config_options", provider: "codex", value: "agent-full-access"},
		{name: "Should keep a custom runtime without a mode control", scenario: "config_options", provider: "custom", value: "bypassPermissions"},
		{name: "Should start without selecting an ambiguous mode option", scenario: "full_access_mode_duplicate", value: "bypassPermissions"},
		{name: "Should select a uniquely advertised unrestricted mode", scenario: "full_access_mode_available", value: "bypassPermissions", wantSelection: true},
		{name: "Should reject an unavailable value on a unique mode option", scenario: "full_access_mode_unavailable", value: "bypassPermissions", wantError: "does not allow value"},
		{name: "Should classify a provider refusal of an advertised mode", scenario: "full_access_mode_rejected", value: "bypassPermissions", wantError: "provider refused the mode"},
		{name: "Should classify a provider refusal of an advertised session mode", scenario: "mode_mapping_rejected", value: "bypassPermissions", wantError: "provider refused the session mode"},
		{name: "Should reject a missing narrower mode option", scenario: "config_options", value: "plan", wantError: "not uniquely advertised"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			driver := New(WithProviderPreStarter(providers.NewPreStarter()))
			captureFile := filepath.Join(t.TempDir(), "full-access-mode.jsonl")
			proc, err := driver.Start(t.Context(), StartOpts{
				ProviderConfig: &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNone},
				AgentName:      "helper", ProviderName: tc.provider,
				Command: helperCommand(t), Cwd: t.TempDir(),
				Env:         helperEnvWithCapture(tc.scenario, "", captureFile),
				Permissions: compozyconfig.PermissionModeApproveAll,
				ACPOptions:  []SessionConfigOptionSelection{{ID: "mode", ValueID: tc.value}},
			})
			if proc != nil {
				defer stopProcess(t, driver, proc)
			}
			if tc.wantError != "" {
				if err == nil || !errors.Is(err, ErrSessionConfigOptionRejected) ||
					!strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("Start() error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			if got := captureMethodExists(
				t,
				captureFile,
				acpsdk.AgentMethodSessionSetConfigOption,
			); got != tc.wantSelection {
				t.Fatalf("set_config_option sent = %v, want %v", got, tc.wantSelection)
			}
			if tc.wantSelection {
				assertConfigOption(
					t,
					proc.CapsSnapshot().ConfigOptions,
					"mode",
					tc.value,
					"default",
					"bypassPermissions",
				)
			} else {
				runtime := RuntimeConfig{
					ACPOptions: []SessionConfigOptionSelection{{ID: "mode", ValueID: tc.value}},
				}
				if tc.scenario == "config_options" {
					runtime.Model, runtime.ReasoningEffort = "other-model", "high"
				}
				if err := driver.ConfigureRuntime(t.Context(), proc, runtime); err != nil {
					t.Fatalf("ConfigureRuntime() error = %v", err)
				}
				err := driver.ConfigureRuntime(t.Context(), proc, RuntimeConfig{
					ACPOptions: []SessionConfigOptionSelection{{ID: "mode", ValueID: "full-access"}},
				})
				if err == nil || !errors.Is(err, ErrSessionConfigOptionRejected) ||
					!strings.Contains(err.Error(), "not uniquely advertised") {
					t.Fatalf("new live mode error = %v, want missing mode rejection", err)
				}
				if runtime.Model != "" {
					assertConfigOption(
						t,
						proc.CapsSnapshot().ConfigOptions,
						"model",
						"other-model",
						"new-model",
						"loaded-model",
						"other-model",
					)
					assertConfigOption(
						t,
						proc.CapsSnapshot().ConfigOptions,
						"reasoning_effort",
						"high",
						"minimal",
						"none",
						"low",
						"medium",
						"high",
						"xhigh",
						"max",
						"ultra",
					)
				}
			}
		})
	}
}

// Invariant: an Antigravity ACP command that is not the native CLI keeps its
// advertised-mode negotiation (approve-all selects auto, approve-edits accepts
// edits, read-only policies select plan, and no policy or custom provider
// receives a hardcoded yolo/auto selection). The native `agy acp` command is
// covered by TestStartNativeAgyRefusesUnenforceablePolicies, which refuses every
// policy except approve-all before launch. Owner: ACP startup negotiation with
// the native mode fixture (UT-002).
func TestStartAgyNativeModeNegotiation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name           string
		provider       string
		scenario       string
		permissions    compozyconfig.PermissionMode
		options        []SessionConfigOptionSelection
		wantMode       string
		wantConfigMode string
		wantErr        string
	}{
		{
			name:        "Should negotiate auto for approve-all",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeApproveAll,
			wantMode:    "auto",
		},
		{
			name:        "Should negotiate accept-edits for approve-edits",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeApproveEdits,
			wantMode:    "accept-edits",
		},
		{
			name:        "Should negotiate plan for approve-reads",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeApproveReads,
			wantMode:    "plan",
		},
		{
			name:        "Should negotiate plan for deny-all",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeDenyAll,
			wantMode:    "plan",
		},
		{
			name:        "Should reject an explicit wider auto under approve-reads",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeApproveReads,
			options:     []SessionConfigOptionSelection{{ID: "mode", ValueID: "auto"}},
			wantErr:     "requires approve-all",
		},
		{
			name:        "Should reject an explicit mode agy does not advertise",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeApproveAll,
			options:     []SessionConfigOptionSelection{{ID: "mode", ValueID: "acceptEdits"}},
			wantErr:     `config option "mode" is not uniquely advertised`,
		},
		{
			name:        "Should reject an authored yolo the native CLI does not offer",
			provider:    "agy",
			scenario:    "agy_native_modes",
			permissions: compozyconfig.PermissionModeApproveAll,
			options:     []SessionConfigOptionSelection{{ID: "mode", ValueID: "yolo"}},
			wantErr:     `config option "mode" is not uniquely advertised`,
		},
		{
			name:           "Should apply an explicit narrower mode over the approve-all default",
			provider:       "agy",
			scenario:       "agy_advertised_mode_control",
			permissions:    compozyconfig.PermissionModeApproveAll,
			options:        []SessionConfigOptionSelection{{ID: "mode", ValueID: "accept-edits"}},
			wantConfigMode: "accept-edits",
		},
		{
			name:           "Should apply an explicit yolo when the override advertises it",
			provider:       "agy",
			scenario:       "agy_advertised_mode_control",
			permissions:    compozyconfig.PermissionModeApproveAll,
			options:        []SessionConfigOptionSelection{{ID: "mode", ValueID: "yolo"}},
			wantConfigMode: "yolo",
		},
		{
			name:        "Should not hardcode auto for a provider offering different modes",
			provider:    "custom-modes",
			scenario:    "custom_native_modes",
			permissions: compozyconfig.PermissionModeApproveAll,
			wantMode:    "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			driver := New(WithProviderPreStarter(providers.NewPreStarter()))
			captureFile := filepath.Join(t.TempDir(), "agy-native-modes.jsonl")
			proc, err := driver.Start(t.Context(), StartOpts{
				ProviderConfig: &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNone},
				AgentName:      "helper",
				ProviderName:   tc.provider,
				Command:        helperCommand(t),
				Cwd:            t.TempDir(),
				Env:            helperEnvWithCapture(tc.scenario, "", captureFile),
				Permissions:    tc.permissions,
				ACPOptions:     tc.options,
			})
			if proc != nil {
				defer stopProcess(t, driver, proc)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Start() error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			sent := captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetMode)
			if sent != (tc.wantMode != "") {
				t.Fatalf("session/set_mode sent = %v, want %v", sent, tc.wantMode != "")
			}
			if tc.wantMode != "" {
				request := decodeCapturedSetSessionModeRequest(
					t,
					captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode),
				)
				if request.ModeID != tc.wantMode {
					t.Fatalf("set-mode mode id = %q, want %q", request.ModeID, tc.wantMode)
				}
				if got := proc.CapsSnapshot().SupportedModes; !slices.Equal(
					got,
					[]string{"default", "accept-edits", "auto", "plan"},
				) {
					t.Fatalf("supported modes = %#v, want the native advertised set", got)
				}
			}
			if tc.wantConfigMode != "" {
				requests := captureRequestParamsForMethod(
					t,
					captureFile,
					acpsdk.AgentMethodSessionSetConfigOption,
				)
				if len(requests) == 0 {
					t.Fatal("no set_config_option request for the authored mode")
				}
				last := decodeCapturedSetSessionConfigOptionRequest(t, requests[len(requests)-1])
				if last.ConfigID != "mode" || last.Value != tc.wantConfigMode {
					t.Fatalf("set_config_option = %+v, want mode=%s", last, tc.wantConfigMode)
				}
				option, ok := findSelectConfigOption(proc.CapsSnapshot().ConfigOptions, "mode")
				if !ok || option.CurrentValueID != tc.wantConfigMode {
					t.Fatalf("mode control = %+v, want current %q", option, tc.wantConfigMode)
				}
			}
		})
	}
}

func TestProviderNativePermissionRequestMarksShellExecution(t *testing.T) {
	t.Parallel()
	title := "Run gh pr checks 1 --watch"
	permissionRequest := func(kind acpsdk.ToolKind) acpsdk.RequestPermissionRequest {
		return acpsdk.RequestPermissionRequest{
			ToolCall: acpsdk.ToolCallUpdate{Title: acpsdk.PatchSet(title), Kind: acpsdk.PatchSet(kind)},
		}
	}

	t.Run("Should mark an execute permission whatever its provider title", func(t *testing.T) {
		t.Parallel()
		request, handled, err := decodeProviderNativePermissionRequest(permissionRequest(acpsdk.ToolKindExecute))
		if err != nil || !handled || !request.Execute {
			t.Fatalf("decode = %+v, %v, %v, want a handled execute request", request, handled, err)
		}
		if clone := cloneToolExecutionRequest(request); !clone.Execute {
			t.Fatalf("clone = %+v, want Execute preserved", clone)
		}
	})

	t.Run("Should leave a file permission unmarked", func(t *testing.T) {
		t.Parallel()
		request, _, err := decodeProviderNativePermissionRequest(permissionRequest(acpsdk.ToolKindRead))
		if err != nil || request.Execute {
			t.Fatalf("decode = %+v, %v, want an unmarked read", request, err)
		}
	})
}

func TestStartWithRequiredToolHookKeepsProviderCallbacks(t *testing.T) {
	t.Parallel()
	driver := New()
	captureFile := filepath.Join(t.TempDir(), "session-required-hook.jsonl")
	proc := startHelperProcess(t, driver, "mode_mapping", "", StartOpts{
		Permissions:      compozyconfig.PermissionModeApproveAll,
		PermissionPolicy: &StartPermissionPolicy{RequireToolGateway: true},
		ACPOptions:       []SessionConfigOptionSelection{{ID: "mode", ValueID: "bypassPermissions"}},
		Env:              helperEnvWithCapture("mode_mapping", "", captureFile),
		ToolGateway: toolExecutionGatewayFunc(
			func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) { return req, nil },
		),
	})
	defer stopProcess(t, driver, proc)
	request := decodeCapturedSetSessionModeRequest(
		t,
		captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode),
	)
	if request.ModeID != "default" || captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
		t.Fatalf("expected provider approval callbacks, got mode %q and an unexpected mode selection", request.ModeID)
	}
}

func TestStartWithToolGatewayPreservesPermissiveSessionMode(t *testing.T) {
	t.Parallel()

	t.Run("Should keep approve-all semantics when tool execution is intercepted", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-set-mode-gateway.jsonl")
		proc := startHelperProcess(t, driver, "mode_mapping", "", StartOpts{
			Permissions: compozyconfig.PermissionModeApproveAll,
			Env:         helperEnvWithCapture("mode_mapping", "", captureFile),
			ToolGateway: toolExecutionGatewayFunc(
				func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
					return req, nil
				},
			),
		})
		defer stopProcess(t, driver, proc)

		params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode)
		request := decodeCapturedSetSessionModeRequest(t, params)
		if got, want := request.SessionID, "sess-new"; got != want {
			t.Fatalf("set-mode session id = %q, want %q", got, want)
		}
		if got, want := request.ModeID, "bypassPermissions"; got != want {
			t.Fatalf("set-mode mode id = %q, want %q", got, want)
		}
	})

	t.Run("Should select Cursor agent mode and expose it as current", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-set-mode-cursor.jsonl")
		proc := startHelperProcess(t, driver, "cursor_mode_mapping", "", StartOpts{
			Permissions: compozyconfig.PermissionModeApproveAll,
			Env:         helperEnvWithCapture("cursor_mode_mapping", "", captureFile),
			ToolGateway: toolExecutionGatewayFunc(
				func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
					return req, nil
				},
			),
		})
		defer stopProcess(t, driver, proc)

		request := decodeCapturedSetSessionModeRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode),
		)
		if got, want := request.ModeID, "agent"; got != want {
			t.Fatalf("set-mode mode id = %q, want %q", got, want)
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "mode", "agent", "agent", "plan", "ask")
	})

	t.Run("Should avoid changing Cursor when its native mode is already agent", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-current-agent-cursor.jsonl")
		proc := startHelperProcess(t, driver, "cursor_mode_current_agent", "", StartOpts{
			Permissions: compozyconfig.PermissionModeApproveAll,
			Env:         helperEnvWithCapture("cursor_mode_current_agent", "", captureFile),
			ToolGateway: toolExecutionGatewayFunc(
				func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
					return req, nil
				},
			),
		})
		defer stopProcess(t, driver, proc)

		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetMode) {
			t.Fatal("set_mode was sent when Cursor already reported agent mode")
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "mode", "agent", "agent", "plan", "ask")
	})
}

func TestStartResumeApproveReadsSetsReadOnlyLikeSessionModeWhenSupported(t *testing.T) {
	t.Parallel()

	driver := New()
	captureFile := filepath.Join(t.TempDir(), "session-set-mode-load.jsonl")
	proc := startHelperProcess(t, driver, "load_mode_mapping", "", StartOpts{
		ResumeSessionID: "sess-existing",
		Permissions:     compozyconfig.PermissionModeApproveReads,
		Env:             helperEnvWithCapture("load_mode_mapping", "", captureFile),
	})
	defer stopProcess(t, driver, proc)

	params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode)
	request := decodeCapturedSetSessionModeRequest(t, params)
	if got, want := request.SessionID, "sess-existing"; got != want {
		t.Fatalf("set-mode session id = %q, want %q", got, want)
	}
	if got, want := request.ModeID, "plan"; got != want {
		t.Fatalf("set-mode mode id = %q, want %q", got, want)
	}
}

func TestStartResumeWithToolGatewayPrefersApprovalMediatedMode(t *testing.T) {
	t.Parallel()

	driver := New()
	captureFile := filepath.Join(t.TempDir(), "session-set-mode-load-gateway.jsonl")
	proc := startHelperProcess(t, driver, "load_mode_mapping", "", StartOpts{
		ResumeSessionID: "sess-existing",
		Permissions:     compozyconfig.PermissionModeApproveReads,
		Env:             helperEnvWithCapture("load_mode_mapping", "", captureFile),
		ToolGateway: toolExecutionGatewayFunc(
			func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
				return req, nil
			},
		),
	})
	defer stopProcess(t, driver, proc)

	params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode)
	request := decodeCapturedSetSessionModeRequest(t, params)
	if got, want := request.SessionID, "sess-existing"; got != want {
		t.Fatalf("set-mode session id = %q, want %q", got, want)
	}
	if got, want := request.ModeID, "default"; got != want {
		t.Fatalf("set-mode mode id = %q, want %q", got, want)
	}
}

func TestStartDenyAllWithToolGatewayPrefersApprovalMediatedSessionMode(t *testing.T) {
	t.Parallel()

	driver := New()
	captureFile := filepath.Join(t.TempDir(), "session-set-mode-deny-gateway.jsonl")
	proc := startHelperProcess(t, driver, "mode_mapping", "", StartOpts{
		Permissions: compozyconfig.PermissionModeDenyAll,
		Env:         helperEnvWithCapture("mode_mapping", "", captureFile),
		ToolGateway: toolExecutionGatewayFunc(
			func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
				return req, nil
			},
		),
	})
	defer stopProcess(t, driver, proc)

	params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode)
	request := decodeCapturedSetSessionModeRequest(t, params)
	if got, want := request.SessionID, "sess-new"; got != want {
		t.Fatalf("set-mode session id = %q, want %q", got, want)
	}
	if got, want := request.ModeID, "default"; got != want {
		t.Fatalf("set-mode mode id = %q, want %q", got, want)
	}
}

func TestStartCapturesSessionConfigOptions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		scenario, method, resumeID string
		wantUpdates                []string
	}{
		{"setup_options_new", acpsdk.AgentMethodSessionNew, "", nil},
		{"setup_options_load", acpsdk.AgentMethodSessionLoad, "sess-existing", nil},
		{"setup_options_resume", acpsdk.AgentMethodSessionResume, "sess-existing", nil},
		{"setup_options_ignore", acpsdk.AgentMethodSessionNew, "", []string{"model:other-model"}},
	} {
		t.Run("Should confirm initial values and apply only ignored options for "+tc.scenario, func(t *testing.T) {
			t.Parallel()
			driver := New()
			capture := filepath.Join(t.TempDir(), "requests.jsonl")
			root := t.TempDir()
			proc := startHelperProcess(t, driver, tc.scenario, "", StartOpts{
				ResumeSessionID: tc.resumeID, AdditionalDirs: []string{root},
				PreferredModel: "other-model", ReasoningEffort: "high",
				ProviderConfig: reasoningACPProviderConfig(),
				ACPOptions:     []SessionConfigOptionSelection{{ID: "thinking", BoolValue: new(false)}},
				Env:            helperEnvWithCapture(tc.scenario, "", capture),
			})
			defer stopProcess(t, driver, proc)
			params := captureRequestParams(t, capture, tc.method)
			var roots []string
			if err := json.Unmarshal(params["additionalDirectories"], &roots); err != nil ||
				!slices.Equal(roots, []string{mustCanonicalDir(t, root)}) || params["additional_dirs"] != nil {
				t.Fatalf("additional roots = %v, legacy field = %s, error = %v", roots, params["additional_dirs"], err)
			}
			var sent []map[string]any
			want := []map[string]any{
				{"configId": "model", "value": "other-model"},
				{"configId": "reasoning_effort", "value": "high"},
				{"configId": "thinking", "type": "boolean", "value": false},
			}
			if err := json.Unmarshal(params["configOptions"], &sent); err != nil || !jsonEqual(t, sent, want) {
				t.Fatalf("initial options = %#v, want %#v, error = %v", sent, want, err)
			}
			if got := captureNegotiationSequence(t, capture); !slices.Equal(got, tc.wantUpdates) {
				t.Fatalf("negotiation = %v, want %v", got, tc.wantUpdates)
			}
			options := proc.CapsSnapshot().ConfigOptions
			assertConfigOption(t, options, "model", "other-model", "other-model")
			assertConfigOption(t, options, "reasoning_effort", "high", "high")
			thinking, ok := findConfigOptionByID(options, "thinking")
			if !ok || thinking.CurrentBool == nil || *thinking.CurrentBool {
				t.Fatalf("thinking option = %+v, want false", thinking)
			}
		})
	}

	t.Run("Should keep permission controls and unconfirmed speed out of setup", func(t *testing.T) {
		t.Parallel()
		proc := &AgentProcess{}
		opts := StartOpts{
			RuntimeStrategy: RuntimeApplicationSessionConfig, Speed: speedpkg.SpeedFast,
			ACPOptions: []SessionConfigOptionSelection{
				{ID: sessionConfigModeKey, ValueID: "bypassPermissions"},
				{ID: compozyconfig.CopilotAllowAllOptionID, ValueID: compozyconfig.CopilotAllowAllOn},
			},
		}
		caps := Caps{supportsInitialConfigOptions: true}
		if got := proc.sessionSetupRequest(opts, caps, acpsdk.AgentMethodSessionNew).ConfigOptions; len(got) != 0 {
			t.Fatalf("setup contains permission or speed options: %+v", got)
		}
		opts.PreferredModel = "other-model"
		for _, strategy := range []RuntimeApplicationStrategy{RuntimeApplicationLaunchArg, RuntimeApplicationProviderManaged} {
			opts.RuntimeStrategy = strategy
			if got := proc.sessionSetupRequest(opts, caps, acpsdk.AgentMethodSessionNew).ConfigOptions; len(got) != 0 {
				t.Fatalf("setup for %s contains options: %+v", strategy, got)
			}
		}
		opts.RuntimeStrategy = RuntimeApplicationSessionConfig
		opts.Inspection = true
		if got := proc.sessionSetupRequest(opts, caps, acpsdk.AgentMethodSessionNew).ConfigOptions; len(got) != 0 {
			t.Fatalf("inspection setup contains options: %+v", got)
		}
		opts.Inspection = false
		opts.ACPOptions = []SessionConfigOptionSelection{{ID: "model", ValueID: "new-model"}}
		if got := proc.sessionSetupRequest(opts, caps, acpsdk.AgentMethodSessionNew).ConfigOptions; len(got) != 0 {
			t.Fatalf("setup contains conflicting selections: %+v", got)
		}
	})

	tests := []struct {
		name          string
		scenario      string
		resumeSession string
		wantModel     string
		wantReasoning string
	}{
		{
			name:          "Should capture config options from session new",
			scenario:      "config_options",
			wantModel:     "new-model",
			wantReasoning: "medium",
		},
		{
			name:          "Should capture config options from session load",
			scenario:      "load_config_options",
			resumeSession: "sess-existing",
			wantModel:     "loaded-model",
			wantReasoning: "high",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			driver := New()
			proc := startHelperProcess(t, driver, tc.scenario, "", StartOpts{
				ResumeSessionID: tc.resumeSession,
			})
			defer stopProcess(t, driver, proc)

			caps := proc.CapsSnapshot()
			assertConfigOption(t, caps.ConfigOptions, "model", tc.wantModel, "new-model", "loaded-model", "other-model")
			assertConfigOption(t, caps.ConfigOptions, "reasoning_effort", tc.wantReasoning, "minimal", "high", "xhigh")
		})
	}
}

// TestInspectSessionConfigOptionsDoesNotMutateTheACPNewSession verifies inspection isolation and per-model discovery.
func TestInspectSessionConfigOptionsDoesNotMutateTheACPNewSession(t *testing.T) {
	t.Parallel()

	t.Run("Should inspect options without mutating the new ACP session", func(t *testing.T) {
		t.Parallel()

		captureFile := filepath.Join(t.TempDir(), "session-inspection.jsonl")
		options, err := InspectSessionConfigOptions(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper",
			Command:   helperCommand(t),
			Cwd:       t.TempDir(),
			Env:       helperEnvWithCapture("config_options", "", captureFile),
		})
		if err != nil {
			t.Fatalf("InspectSessionConfigOptions() error = %v", err)
		}
		assertConfigOption(t, options, "model", "new-model", "new-model", "loaded-model", "other-model")
		if !captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionNew) {
			t.Fatal("session/new was not sent during ACP inspection")
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetMode) {
			t.Fatal("session/set_mode was sent during ACP inspection")
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("session/set_config_option was sent during ACP inspection")
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionCancel) {
			t.Fatal("session/cancel was sent during ACP inspection")
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionClose) {
			t.Fatal("session/close was sent without an advertised close capability")
		}
	})

	t.Run("Should keep the inspected options when session/close outlasts its budget", func(t *testing.T) {
		t.Parallel()

		captureFile := filepath.Join(t.TempDir(), "session-inspection-slow-close.jsonl")
		options, err := InspectSessionConfigOptions(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper",
			Command:   helperCommand(t),
			Cwd:       t.TempDir(),
			Env:       helperEnvWithCapture("config_options_slow_close", "", captureFile),
		})
		if err != nil {
			t.Fatalf("InspectSessionConfigOptions(slow close) error = %v", err)
		}
		assertConfigOption(t, options, "model", "new-model", "new-model", "loaded-model", "other-model")
		if !captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionClose) {
			t.Fatal("session/close was not sent for an agent that advertises it")
		}
	})
}

// not parallel: replaces the process-wide default slog logger.
func TestInspectionLogging(t *testing.T) {
	t.Run("Should log the disposable start only at debug", func(t *testing.T) {
		var output lockedBuffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})))
		t.Cleanup(func() { slog.SetDefault(previous) })

		if _, err := InspectSessionConfigOptions(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper",
			Command:   helperCommand(t),
			Cwd:       t.TempDir(),
			Env:       helperEnv("config_options", ""),
		}); err != nil {
			t.Fatalf("InspectSessionConfigOptions() error = %v", err)
		}
		logs := output.String()
		if !strings.Contains(logs, `"level":"DEBUG","msg":"acp.start.stage"`) {
			t.Fatalf("inspection logs = %s, want the start stages at debug", logs)
		}
		if strings.Contains(logs, `"level":"INFO"`) {
			t.Fatalf("inspection logs = %s, want no information lines", logs)
		}
	})
	t.Run("Should retain catalog models and warn when inspection cleanup fails", func(t *testing.T) {
		var output lockedBuffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
		t.Cleanup(func() { slog.SetDefault(previous) })

		inspection, err := InspectSessionModels(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper",
			Command:   helperCommand(t),
			Cwd:       t.TempDir(),
			Env:       helperEnv("config_options_failed_close", ""),
		})
		if err != nil {
			t.Fatalf("InspectSessionModels() error = %v, want a completed catalog", err)
		}
		assertConfigOption(t, inspection.Options, "model", "new-model", "new-model", "loaded-model", "other-model")
		if _, ok := inspection.Models["other-model"]; !ok {
			t.Fatal("inspection lost the selected model options")
		}
		logs := output.String()
		if !strings.Contains(logs, `"level":"WARN","msg":"acp: model inspection cleanup failed"`) ||
			!strings.Contains(logs, "acp: close inspected session") {
			t.Fatalf("inspection logs = %s, want a cleanup warning with its cause", logs)
		}
	})
}

// Invariant: discovery retains each model's acknowledged options without prompting.
// Owning layer and canonical suite: ACP session lifecycle contract.
func TestInspectSessionModels(t *testing.T) {
	t.Parallel()
	t.Run("Should isolate model-specific options and models without effort", func(t *testing.T) {
		t.Parallel()
		captureFile := filepath.Join(t.TempDir(), "model-inspection.jsonl")
		inspection, err := InspectSessionModels(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper", Command: helperCommand(t), Cwd: t.TempDir(),
			Env: helperEnvWithCapture("model_specific_config_options", "", captureFile),
		})
		if err != nil {
			t.Fatalf("InspectSessionModels() error = %v", err)
		}
		if len(inspection.Models) != 3 {
			t.Fatalf("inspected models = %v, want 3", inspection.Models)
		}
		assertConfigOption(t, inspection.Models["new-model"], "effort", "low", "low")
		assertConfigOption(t, inspection.Models["other-model"], "effort", "none", "none", "max")
		_, found := ReasoningConfigOption(inspection.Models["loaded-model"])
		if found {
			t.Fatal("model without effort inherited another model's effort")
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionPrompt) {
			t.Fatal("discovery submitted a prompt")
		}
	})
	t.Run("Should keep advertised models when a model selection is not acknowledged", func(t *testing.T) {
		t.Parallel()
		inspection, err := InspectSessionModels(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper", Command: helperCommand(t), Cwd: t.TempDir(),
			Env: helperEnv("config_options_unconfirmed", ""),
		})
		if err != nil {
			t.Fatalf("InspectSessionModels() error = %v, want advertised options despite one rejected model", err)
		}
		assertConfigOption(t, inspection.Options, "model", "new-model", "new-model", "loaded-model", "other-model")
		for _, rejected := range []string{"loaded-model", "other-model"} {
			if _, published := inspection.Models[rejected]; published {
				t.Fatalf("unacknowledged model %q published options: %v", rejected, inspection.Models[rejected])
			}
			if err := inspection.ModelErrors[rejected]; err == nil ||
				!strings.Contains(err.Error(), "did not confirm") {
				t.Fatalf("ModelErrors[%q] = %v, want unconfirmed configuration failure", rejected, err)
			}
		}
		if _, confirmed := inspection.Models["new-model"]; !confirmed {
			t.Fatalf("acknowledged model options missing: %v", inspection.Models)
		}
	})
	for _, tc := range []struct {
		name     string
		scenario string
		probes   int
	}{
		{"Should return cancellation during the first model probe", "stall_config", 1},
		{"Should return cancellation during the final model probe", "stall_last_config", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			captureFile := filepath.Join(t.TempDir(), "cancel-inspection.jsonl")
			req := SessionInspectionRequest{
				AgentName: "helper", Command: helperCommand(t), Cwd: t.TempDir(),
				Env: helperEnvWithCapture(tc.scenario, "", captureFile),
			}
			done := make(chan struct{})
			var inspection SessionModelInspection
			var err error
			go func() {
				defer close(done)
				inspection, err = InspectSessionModels(ctx, req)
			}()
			t.Cleanup(func() {
				cancel()
				<-done
			})
			waitForCapturedNotifications(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption, tc.probes)
			cancel()
			<-done
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("InspectSessionModels() error = %v, want caller cancellation", err)
			}
			if len(inspection.Options) != 0 || len(inspection.Models) != 0 {
				t.Fatalf("canceled inspection published partial results: %#v", inspection)
			}
		})
	}
	t.Run("Should return advertised models when the probe budget is exhausted", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(testutil.Context(t), 2*time.Second)
		defer cancel()
		inspection, err := InspectSessionModels(ctx, SessionInspectionRequest{
			AgentName: "helper", Command: helperCommand(t), Cwd: t.TempDir(),
			Env: helperEnv("stall_config", ""),
		})
		if err != nil {
			t.Fatalf("InspectSessionModels() error = %v, want advertised options after deadline", err)
		}
		if _, ok := ModelConfigOption(inspection.Options); !ok {
			t.Fatalf("advertised model option missing after deadline: %#v", inspection.Options)
		}
		if len(inspection.Models) != 0 {
			t.Fatalf("stalled probes published model options: %v", inspection.Models)
		}
		model, _ := ModelConfigOption(inspection.Options)
		for _, value := range model.Values {
			if err := inspection.ModelErrors[value.Value]; !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("ModelErrors[%q] = %v, want unobserved options recorded as deadline", value.Value, err)
			}
		}
	})
	t.Run("Should wait for a model announced by a late catalog update", func(t *testing.T) {
		t.Parallel()
		inspection, err := InspectSessionModels(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper", Command: helperCommand(t), Cwd: t.TempDir(),
			Env:                 helperEnv("model_catalog_late", "150ms"),
			WaitForModelCatalog: true,
			ModelCatalogBudget:  2 * time.Second,
		})
		if err != nil {
			t.Fatalf("InspectSessionModels() error = %v", err)
		}
		assertConfigOption(
			t,
			inspection.Options,
			"model",
			"new-model",
			"new-model",
			"other-model",
			"catalog-late-model",
		)
		if _, ok := inspection.Models["catalog-late-model"]; !ok {
			t.Fatalf("late model options missing: %v", inspection.Models)
		}
		if err := inspection.ModelErrors["catalog-late-model"]; err != nil {
			t.Fatalf("ModelErrors[catalog-late-model] = %v, want none", err)
		}
	})
	t.Run("Should fall back to the advertised catalog when no late update arrives", func(t *testing.T) {
		t.Parallel()
		started := time.Now()
		inspection, err := InspectSessionModels(testutil.Context(t), SessionInspectionRequest{
			AgentName: "helper", Command: helperCommand(t), Cwd: t.TempDir(),
			Env:                 helperEnv("model_catalog_late", "never"),
			WaitForModelCatalog: true,
			ModelCatalogBudget:  150 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("InspectSessionModels() error = %v", err)
		}
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			t.Fatalf("InspectSessionModels() waited %s, want the 150ms catalog budget", elapsed)
		}
		assertConfigOption(t, inspection.Options, "model", "new-model", "new-model", "other-model")
		model, ok := ModelConfigOption(inspection.Options)
		if !ok {
			t.Fatalf("advertised model option missing: %#v", inspection.Options)
		}
		for _, value := range model.Values {
			if value.Value == "catalog-late-model" {
				t.Fatal("fallback catalog unexpectedly contains the late model")
			}
		}
		for _, modelID := range []string{"new-model", "other-model"} {
			if _, ok := inspection.Models[modelID]; !ok {
				t.Fatalf("builtin model %q options missing: %v", modelID, inspection.Models)
			}
			if err := inspection.ModelErrors[modelID]; err != nil {
				t.Fatalf("ModelErrors[%q] = %v, want none", modelID, err)
			}
		}
		if _, ok := inspection.Models["catalog-late-model"]; ok {
			t.Fatal("fallback inspection published the late model")
		}
	})
	t.Run("Should retain the advertised catalog when the caller deadline expires", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "model_catalog_late", "never", StartOpts{
			Inspection: true,
		})
		defer stopProcess(t, driver, proc)
		initial, ok := ModelConfigOption(proc.CapsSnapshot().ConfigOptions)
		if !ok {
			t.Fatalf("advertised model option missing: %#v", proc.CapsSnapshot().ConfigOptions)
		}
		ctx, cancel := context.WithTimeout(testutil.Context(t), 100*time.Millisecond)
		defer cancel()
		started := time.Now()
		options, err := awaitModelCatalogUpdate(ctx, proc, initial, 5*time.Second)
		if err != nil {
			t.Fatalf("awaitModelCatalogUpdate() error = %v, want advertised catalog fallback", err)
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Fatalf("awaitModelCatalogUpdate() waited %s, want the 100ms caller deadline", elapsed)
		}
		assertConfigOption(t, options, "model", "new-model", "new-model", "other-model")
	})
}

func TestStopCancelsANonInspectionSession(t *testing.T) {
	t.Parallel()

	t.Run("Should cancel a non-inspection session", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-stop-cancel.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			Env: helperEnvWithCapture("config_options", "", captureFile),
		})
		if err := driver.Stop(testutil.Context(t), proc); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if got := len(captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionCancel)); got != 1 {
			t.Fatalf("session/cancel notifications for a non-inspection session = %d, want 1", got)
		}
	})
}

func TestStartUsesSetConfigOptionForPreferredModelWhenAvailable(t *testing.T) {
	t.Parallel()

	driver := New()
	captureFile := filepath.Join(t.TempDir(), "session-set-config-model.jsonl")
	proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
		PreferredModel: "other-model",
		Env:            helperEnvWithCapture("config_options", "", captureFile),
	})
	defer stopProcess(t, driver, proc)

	request := decodeCapturedSetSessionConfigOptionRequest(
		t,
		captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
	)
	if got := request.SessionID; got != "sess-new" {
		t.Fatalf("set-config session id = %q, want sess-new", got)
	}
	if got := request.ConfigID; got != "model" {
		t.Fatalf("set-config config id = %q, want model", got)
	}
	if got := request.Value; got != "other-model" {
		t.Fatalf("set-config value = %q, want other-model", got)
	}
	if request.Type != "" {
		t.Fatalf("set-config type = %q, want omitted for select value", request.Type)
	}
	assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "model", "other-model", "other-model")
}

func TestRuntimeModelSwitchDoesNotWaitForTheCatalog(t *testing.T) {
	t.Parallel()

	// The catalog wait exists for the fresh startup bind, which awaits a deferred
	// model catalog within the model catalog budget. Runtime switches stay immediate
	// while holding runtimeConfigMu so a provider that never publishes a late catalog
	// does not stall the session. InspectSessionModels keeps immediate snapshots by
	// default and waits only when SessionInspectionRequest opts in with
	// WaitForModelCatalog (OpenCode discovery).
	driver := newTestDriverWithCatalogBudget(t, 30*time.Second)
	proc := startHelperProcess(t, driver, "config_options", "", StartOpts{})
	defer stopProcess(t, driver, proc)

	started := time.Now()
	err := driver.ConfigureRuntime(t.Context(), proc, RuntimeConfig{Model: "not-advertised"})
	negotiationErr, matched := errors.AsType[*NegotiationError](err)
	if !matched || negotiationErr.Code != NegotiationCodeModelUnavailable {
		t.Fatalf("ConfigureRuntime() error = %v, want model_unavailable NegotiationError", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("ConfigureRuntime() waited %s outside the startup bind", elapsed)
	}
}

func TestStartWaitsForModelCatalogPublishedAfterSessionNew(t *testing.T) {
	t.Parallel()

	t.Run("Should apply a model announced by a later config_option_update", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "late-model-catalog.jsonl")
		proc := startHelperProcess(t, driver, "model_catalog_late", "150ms", StartOpts{
			PreferredModel: "catalog-late-model",
			Env:            helperEnvWithCapture("model_catalog_late", "150ms", captureFile),
		})
		defer stopProcess(t, driver, proc)

		request := decodeCapturedSetSessionConfigOptionRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
		)
		if request.ConfigID != "model" || request.Value != "catalog-late-model" {
			t.Fatalf("set-config request = %#v, want the model from the late catalog", request)
		}
		assertConfigOption(
			t,
			proc.CapsSnapshot().ConfigOptions,
			"model",
			"catalog-late-model",
			"catalog-late-model",
		)
	})

	t.Run("Should reject a model the provider never announces", func(t *testing.T) {
		t.Parallel()

		driver := newTestDriverWithCatalogBudget(t, 400*time.Millisecond)
		captureFile := filepath.Join(t.TempDir(), "never-model-catalog.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:      "helper",
			Command:        helperCommand(t),
			Cwd:            t.TempDir(),
			Env:            helperEnvWithCapture("model_catalog_late", "never", captureFile),
			Permissions:    compozyconfig.PermissionModeApproveAll,
			PreferredModel: "catalog-late-model",
		})
		if proc != nil {
			defer stopProcess(t, driver, proc)
		}
		if err == nil {
			t.Fatal("Start() error = nil, want model_unavailable after the readiness budget")
		}
		negotiationErr, matched := errors.AsType[*NegotiationError](err)
		if !matched || negotiationErr.Code != NegotiationCodeModelUnavailable {
			t.Fatalf("Start() error = %v, want model_unavailable NegotiationError", err)
		}
		if !slices.Contains(negotiationErr.ValidChoices, "new-model") {
			t.Fatalf("valid choices = %#v, want the advertised builtin catalog", negotiationErr.ValidChoices)
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent for a model the provider never announced")
		}
	})

	t.Run("Should fail fast when the provider exits while the catalog is pending", func(t *testing.T) {
		t.Parallel()

		driver := newTestDriverWithCatalogBudget(t, 5*time.Second)
		captureFile := filepath.Join(t.TempDir(), "exited-model-catalog.jsonl")
		startedAt := time.Now()
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:      "helper",
			Command:        helperCommand(t),
			Cwd:            t.TempDir(),
			Env:            helperEnvWithCapture("model_catalog_exit", "300ms", captureFile),
			Permissions:    compozyconfig.PermissionModeApproveAll,
			PreferredModel: "catalog-late-model",
		})
		elapsed := time.Since(startedAt)
		if proc != nil {
			defer stopProcess(t, driver, proc)
		}
		if err == nil {
			t.Fatal("Start() error = nil, want a process exit error before the readiness budget")
		}
		if elapsed >= 2*time.Second {
			t.Fatalf("Start() waited %v, want a fast failure under the 5s readiness budget", elapsed)
		}
		if !errors.Is(err, errProcessExited) {
			t.Fatalf("Start() error = %v, want wrapped errProcessExited", err)
		}
		if !strings.Contains(err.Error(), "exited") {
			t.Fatalf("Start() error = %v, want the process exit reported", err)
		}
		if _, matched := errors.AsType[*NegotiationError](err); matched {
			t.Fatalf("Start() error = %v, want a process exit error instead of a model negotiation rejection", err)
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent for a model the exited provider never announced")
		}
	})

	t.Run("Should stop waiting at the readiness budget", func(t *testing.T) {
		t.Parallel()

		const budget = 400 * time.Millisecond
		driver := newTestDriverWithCatalogBudget(t, budget)
		captureFile := filepath.Join(t.TempDir(), "slow-model-catalog.jsonl")
		startedAt := time.Now()
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:      "helper",
			Command:        helperCommand(t),
			Cwd:            t.TempDir(),
			Env:            helperEnvWithCapture("model_catalog_late", "5s", captureFile),
			Permissions:    compozyconfig.PermissionModeApproveAll,
			PreferredModel: "catalog-late-model",
		})
		elapsed := time.Since(startedAt)
		if proc != nil {
			defer stopProcess(t, driver, proc)
		}
		if err == nil {
			t.Fatal("Start() error = nil, want model_unavailable when the catalog misses the budget")
		}
		negotiationErr, matched := errors.AsType[*NegotiationError](err)
		if !matched || negotiationErr.Code != NegotiationCodeModelUnavailable {
			t.Fatalf("Start() error = %v, want model_unavailable NegotiationError", err)
		}
		if elapsed > 4*time.Second {
			t.Fatalf("Start() waited %v, want the readiness budget of %v to bound the wait", elapsed, budget)
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent before the catalog announced the model")
		}
	})
}

func TestStartHandlesCurrentSessionConfigValues(t *testing.T) {
	t.Parallel()

	t.Run("Should explicitly apply a preferred model that is already current", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-current-model.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			PreferredModel: "new-model",
			Env:            helperEnvWithCapture("config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		if params := captureRequestParams(
			t,
			captureFile,
			acpsdk.AgentMethodSessionNew,
		); params["configOptions"] != nil {
			t.Fatalf("sent initial options without support: %s", params["configOptions"])
		}
		request := decodeCapturedSetSessionConfigOptionRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
		)
		if request.ConfigID != "model" || request.Value != "new-model" {
			t.Fatalf("set-config request = %#v, want explicit current model", request)
		}
	})

	t.Run("Should skip an explicit reasoning effort that is already current", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-current-reasoning.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			ReasoningEffort: "medium",
			ProviderConfig:  reasoningACPProviderConfig(),
			Env:             helperEnvWithCapture("config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent when the requested reasoning effort was already current")
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "reasoning_effort", "medium", "medium")
	})
}

func TestStartUsesSetConfigOptionForReasoningEffortWhenAvailable(t *testing.T) {
	t.Parallel()

	t.Run("Should apply reasoning effort through session/set_config_option", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-set-config-reasoning.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			ReasoningEffort: "high",
			ProviderConfig:  reasoningACPProviderConfig(),
			Env:             helperEnvWithCapture("config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		request := decodeCapturedSetSessionConfigOptionRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
		)
		if got := request.ConfigID; got != "reasoning_effort" {
			t.Fatalf("set-config config id = %q, want reasoning_effort", got)
		}
		if got := request.Value; got != "high" {
			t.Fatalf("set-config value = %q, want high", got)
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "reasoning_effort", "high", "high")
	})
}

func TestStartNegotiatesRequestedSpeed(t *testing.T) {
	t.Parallel()

	t.Run("Should apply fast speed through session config", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-set-config-speed.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			Speed: speedpkg.SpeedFast,
			Env:   helperEnvWithCapture("config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		request := decodeCapturedSetSessionConfigOptionRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
		)
		if request.ConfigID != "speed" || request.Value != "fast" {
			t.Fatalf("set-config request = %#v, want speed=fast", request)
		}
		resolution := proc.CapsSnapshot().SpeedResolution
		if resolution == nil ||
			resolution.Requested != speedpkg.SpeedFast ||
			resolution.Status != speedpkg.ResolutionApplied {
			t.Fatalf("speed resolution = %#v, want applied fast", resolution)
		}
	})

	t.Run("Should continue with an unsupported outcome when speed is absent", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-speed-unsupported.jsonl")
		proc := startHelperProcess(t, driver, "config_options_no_model", "", StartOpts{
			Speed: speedpkg.SpeedFast,
			Env:   helperEnvWithCapture("config_options_no_model", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent without an advertised speed option")
		}
		resolution := proc.CapsSnapshot().SpeedResolution
		if resolution == nil ||
			resolution.Status != speedpkg.ResolutionUnsupported ||
			resolution.Reason != speedpkg.ReasonCapabilityAbsent {
			t.Fatalf("speed resolution = %#v, want unsupported capability_absent", resolution)
		}
	})
}

// Invariant: one log line names the session of a start, its result and the stage that failed.
// Owner: ACP start; canonical suite: start contract.
func TestStartLogsOneResult(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		cause error
		level string
		want  []string
	}{
		{
			name: "Should log a successful start", level: "INFO",
			want: []string{"outcome=succeeded", "acp_session_id=sess-new", "stages.session_new_ms="},
		},
		{
			name: "Should log the failed stage and a redacted cause", level: "WARN",
			cause: errors.New("tool list failed: Authorization: Bearer secret-start-token"),
			want:  []string{"outcome=failed", "failed_stage=runtime_tools", "tool list failed", "stages.session_new_ms="},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs lockedBuffer
			driver := New(WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
			proc, err := driver.Start(testutil.Context(t), StartOpts{
				AgentName:        "helper",
				CompozySessionID: "sess-compozy",
				WorkspaceID:      "ws-start",
				Command:          helperCommand(t),
				Cwd:              t.TempDir(),
				Env:              helperEnv("initialize_contract", ""),
				FinalizeStartup: func(context.Context) (string, StartupManifest, error) {
					return "", StartupManifest{}, tc.cause
				},
			})
			if !errors.Is(err, tc.cause) {
				t.Fatalf("Start() error = %v, want %v", err, tc.cause)
			}
			defer stopProcess(t, driver, proc)
			var results []string
			for line := range strings.SplitSeq(logs.String(), "\n") {
				if strings.Contains(line, "msg=acp.start ") {
					results = append(results, line)
				}
			}
			if len(results) != 1 {
				t.Fatalf("start results = %q, want one line", results)
			}
			identity := []string{
				"level=" + tc.level, "session_id=sess-compozy", "workspace_id=ws-start", "agent=helper",
			}
			for _, field := range slices.Concat(identity, tc.want) {
				if !strings.Contains(results[0], field) {
					t.Errorf("start result has no %q: %s", field, results[0])
				}
			}
			if strings.Contains(logs.String(), "secret-start-token") {
				t.Fatal("start log contains a credential")
			}
		})
	}
}

func TestStartReportsAcceptanceInTheStartError(t *testing.T) { // UT-031
	t.Parallel()

	t.Run("Should retain acceptance when startup finalization fails", func(t *testing.T) {
		t.Parallel()
		cause := errors.New("startup assembly failed")
		launcher := &recordingLauncher{delegate: NewLocalLauncher(testDiscardLogger(), time.Second)}
		driver := New(WithLauncher(launcher))
		proc, err := driver.Start(t.Context(), StartOpts{
			AgentName:       "helper",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnv("initialize_contract", ""),
			FinalizeStartup: func(context.Context) (string, StartupManifest, error) { return "", StartupManifest{}, cause },
		})
		if proc != nil {
			t.Fatal("failed startup retained a process")
		}
		launcher.mu.Lock()
		handle := launcher.launched
		launcher.mu.Unlock()
		if handle == nil {
			t.Fatal("helper subprocess was not launched")
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := handle.Stop(ctx); err != nil {
				t.Errorf("helper cleanup: %v", err)
			}
		})
		select {
		case <-handle.Done():
		default:
			t.Fatal("accepted-start failure returned before its helper subprocess exited")
		}

		id, accepted := AcceptedSessionID(err)
		if !accepted || id != "sess-new" || !errors.Is(err, cause) {
			t.Fatalf("finalizer failure lost acceptance or cause: %v (%s)", err, id)
		}
	})

	t.Run("Should carry the accepted session id through failed-start cleanup", func(t *testing.T) {
		t.Parallel()

		driver := New()
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:   "helper",
			Command:     helperCommand(t),
			Cwd:         t.TempDir(),
			Env:         helperEnv("config_options_reject_speed", ""),
			Permissions: compozyconfig.PermissionModeApproveAll,
			Speed:       speedpkg.SpeedFast,
		})
		if proc != nil {
			t.Fatal("Start() process != nil, want failed setup cleanup")
		}
		accepted, ok := errors.AsType[*AcceptedStartError](err)
		if !ok || accepted.SessionID != "sess-new" {
			t.Fatalf("Start() error = %v, want AcceptedStartError for sess-new", err)
		}
		negotiationErr, negotiationMatched := errors.AsType[*NegotiationError](err)
		if !negotiationMatched || negotiationErr.Code != NegotiationCodeSpeedRejected ||
			negotiationErr.Stage != "speed" || negotiationErr.Requested != "fast" {
			t.Fatalf("Start() error = %v, want the speed_rejected negotiation cause preserved", err)
		}
		if !strings.HasPrefix(err.Error(), "acp: start failed after session acceptance: ") {
			t.Fatalf("Start() error text = %q, want the acceptance prefix", err.Error())
		}
	})

	t.Run("Should report no acceptance when session negotiation fails", func(t *testing.T) {
		t.Parallel()

		driver := New()
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "helper",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnv("load_session_error", ""),
			ResumeSessionID: "sess-missing",
		})
		if proc != nil {
			t.Fatal("Start() process != nil, want failed load cleanup")
		}
		if err == nil {
			t.Fatal("Start() error = nil, want session/load failure")
		}
		if id, accepted := AcceptedSessionID(err); accepted || id != "" {
			t.Fatalf("AcceptedSessionID() = (%q, %t), want (\"\", false)", id, accepted)
		}
	})

	t.Run("Should find the acceptance fact through joined and wrapped errors", func(t *testing.T) {
		t.Parallel()

		base := WrapAcceptedStart("acp_1", errors.New("configure failed"))
		for _, wrapped := range []error{
			fmt.Errorf("session: start: %w", base),
			errors.Join(errors.New("cleanup failed"), base),
		} {
			if id, ok := AcceptedSessionID(wrapped); !ok || id != "acp_1" {
				t.Fatalf("AcceptedSessionID(%v) = (%q, %t), want (acp_1, true)", wrapped, id, ok)
			}
		}
		if WrapAcceptedStart("acp_2", base) != base {
			t.Fatal("WrapAcceptedStart() rewrapped an error that already carries acceptance")
		}
	})
}

func TestMatchSpeedConfigRejectsAmbiguity(t *testing.T) {
	t.Parallel()

	t.Run("Should reject multiple speed capabilities", func(t *testing.T) {
		t.Parallel()

		option := sessionConfigOptionFromSDKForTest(t, helperSpeedConfigOption("normal"))
		match, reason := matchSpeedConfig(speedpkg.SpeedFast, []SessionConfigOption{option, option})
		if match != nil || reason != speedpkg.ReasonCapabilityAmbiguous {
			t.Fatalf("matchSpeedConfig() = %#v, %q, want capability ambiguity", match, reason)
		}
	})

	t.Run("Should reject speed values without one normal and one fast choice", func(t *testing.T) {
		t.Parallel()

		option := sessionConfigOptionFromSDKForTest(t, helperSpeedConfigOption("normal"))
		option.Values = option.Values[:1]
		match, reason := matchSpeedConfig(speedpkg.SpeedFast, []SessionConfigOption{option})
		if match != nil || reason != speedpkg.ReasonValueAmbiguous {
			t.Fatalf("matchSpeedConfig() = %#v, %q, want value ambiguity", match, reason)
		}
	})
}

func TestStartRejectsReasoningWithoutAnApplyStrategyBeforeLaunch(t *testing.T) {
	t.Parallel()

	t.Run("Should return a typed error without launching the provider", func(t *testing.T) {
		t.Parallel()

		launcher := &recordingLauncher{err: errors.New("provider must not launch")}
		driver := New(WithLauncher(launcher))
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "helper",
			Command:         "helper",
			Cwd:             t.TempDir(),
			Permissions:     compozyconfig.PermissionModeApproveAll,
			ReasoningEffort: "high",
			ProviderConfig: &compozyconfig.ProviderConfig{Models: compozyconfig.ProviderModelsConfig{
				Reasoning: compozyconfig.ProviderReasoningConfig{Apply: compozyconfig.ReasoningApplyNone},
			}},
		})
		if proc != nil {
			t.Fatal("Start() process != nil, want no launched process")
		}
		negotiationErr, negotiationErrMatched := errors.AsType[*NegotiationError](err)
		if !negotiationErrMatched || negotiationErr.Code != NegotiationCodeReasoningOptionMissing {
			t.Fatalf("Start() error = %v, want reasoning_option_missing NegotiationError", err)
		}
		if _, called := launcher.lastSpec(); called {
			t.Fatal("provider launcher was called before reasoning strategy validation")
		}
	})
}

func TestStartPassesThroughEveryAdvertisedCanonicalReasoningEffort(t *testing.T) {
	t.Parallel()

	for _, effort := range []string{"minimal", "low", "xhigh", "max", "ultra"} {
		t.Run("Should pass through "+effort, func(t *testing.T) {
			t.Parallel()

			driver := New()
			captureFile := filepath.Join(t.TempDir(), "session-reasoning-"+effort+".jsonl")
			proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
				ReasoningEffort: effort,
				ProviderConfig:  reasoningACPProviderConfig(),
				Env:             helperEnvWithCapture("config_options", "", captureFile),
			})
			defer stopProcess(t, driver, proc)

			request := decodeCapturedSetSessionConfigOptionRequest(
				t,
				captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
			)
			if got := request.Value; got != effort {
				t.Fatalf("set-config value = %q, want %q", got, effort)
			}
		})
	}
}

func TestStartDistinguishesProviderDefaultFromExplicitNone(t *testing.T) {
	t.Parallel()

	t.Run("Should skip effort RPC for empty provider default", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-default-reasoning.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			ProviderConfig: reasoningACPProviderConfig(),
			Env:            helperEnvWithCapture("config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent for empty provider-default effort")
		}
	})

	t.Run("Should send explicit none when advertised", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-none-reasoning.jsonl")
		proc := startHelperProcess(t, driver, "config_options", "", StartOpts{
			ReasoningEffort: "none",
			ProviderConfig:  reasoningACPProviderConfig(),
			Env:             helperEnvWithCapture("config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		request := decodeCapturedSetSessionConfigOptionRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
		)
		if got, want := request.Value, "none"; got != want {
			t.Fatalf("set-config value = %q, want %q", got, want)
		}
	})
}

func TestStartAppliesModelBeforeModelSpecificReasoning(t *testing.T) {
	t.Parallel()

	t.Run("Should apply mode then model then refreshed model-specific effort", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-model-specific-reasoning.jsonl")
		proc := startHelperProcess(t, driver, "model_specific_config_options", "", StartOpts{
			Permissions:     compozyconfig.PermissionModeApproveAll,
			PreferredModel:  "other-model",
			ReasoningEffort: "max",
			ProviderConfig:  reasoningACPProviderConfig(),
			Env:             helperEnvWithCapture("model_specific_config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)
		got := captureNegotiationSequence(t, captureFile)
		want := []string{"mode:bypassPermissions", "model:other-model", "effort:max"}
		if !slices.Equal(got, want) {
			t.Fatalf("negotiation sequence = %#v, want %#v", got, want)
		}

		requests := captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption)
		if got, want := len(requests), 2; got != want {
			t.Fatalf("set_config_option request count = %d, want %d", got, want)
		}
		modelRequest := decodeCapturedSetSessionConfigOptionRequest(t, requests[0])
		reasoningRequest := decodeCapturedSetSessionConfigOptionRequest(t, requests[1])
		if modelRequest.ConfigID != "model" || modelRequest.Value != "other-model" {
			t.Fatalf("first set-config request = %#v, want model=other-model", modelRequest)
		}
		if reasoningRequest.ConfigID != "effort" || reasoningRequest.Value != "max" {
			t.Fatalf("second set-config request = %#v, want effort=max", reasoningRequest)
		}
	})

	t.Run("Should wait for reasoning announced after the startup model is confirmed", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "model_specific_config_options", "late-reasoning", StartOpts{
			PreferredModel:  "other-model",
			ReasoningEffort: "max",
			ProviderConfig:  reasoningACPProviderConfig(),
		})
		defer stopProcess(t, driver, proc)
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "reasoning_effort", "max", "none", "max")
	})

	t.Run("Should reject a duplicate selection for a late startup reasoning option", func(t *testing.T) {
		t.Parallel()
		driver := New()
		captureFile := filepath.Join(t.TempDir(), "startup-reasoning-conflict.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "helper",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnvWithCapture("model_specific_config_options", "late-reasoning", captureFile),
			Permissions:     compozyconfig.PermissionModeApproveAll,
			PreferredModel:  "other-model",
			ReasoningEffort: "max",
			ProviderConfig:  reasoningACPProviderConfig(),
			ACPOptions:      []SessionConfigOptionSelection{{ID: "reasoning_effort", ValueID: "none"}},
		})
		if proc != nil {
			defer stopProcess(t, driver, proc)
		}
		const conflict = `config option "reasoning_effort" duplicates the dedicated reasoning effort setting`
		if err == nil || !strings.Contains(err.Error(), conflict) {
			t.Fatalf("Start() error = %v, want %s", err, conflict)
		}
		got := captureNegotiationSequence(t, captureFile)
		want := []string{"mode:bypassPermissions", "model:other-model"}
		if !slices.Equal(got, want) {
			t.Fatalf("negotiation sequence = %v, want %v", got, want)
		}
	})
}

func TestAwaitSessionReasoningOption(t *testing.T) {
	t.Parallel()

	t.Run("Should wait for a late config_option_update that publishes reasoning effort", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			driver := New(WithConfigSettleBudget(time.Second))
			proc := &AgentProcess{}
			proc.setCaps(Caps{
				ConfigOptions: []SessionConfigOption{
					{
						ID:             "model",
						Kind:           SessionConfigOptionKindSelect,
						CurrentValueID: "m1",
						Values:         []SessionConfigOptionValue{{Value: "m1", Label: "m1"}},
					},
				},
			})

			var option SessionConfigOption
			var err error
			done := make(chan struct{})
			go func() {
				defer close(done)
				option, err = driver.awaitSessionReasoningOption(t.Context(), proc, "high", true)
			}()
			synctest.Wait()
			select {
			case <-done:
				t.Fatalf("negotiation returned before the provider update: %v", err)
			default:
			}

			proc.setConfigOptions(sessionConfigOptionsFromSDK(helperConfigOptions("m1", "high")))
			synctest.Wait()
			select {
			case <-done:
			default:
				t.Fatal("provider update did not release the reasoning wait")
			}
			if err != nil {
				t.Fatalf("awaitSessionReasoningOption() error = %v", err)
			}
			if !configOptionAllowsValue(option, "high") {
				t.Fatalf("returned option %#v does not allow high", option)
			}
		})
	})

	const budget = time.Second
	tests := []struct {
		name     string
		options  []acpsdk.SessionConfigOption
		wait     bool
		wantCode string
		wantWait time.Duration
	}{
		{
			name:     "Should return reasoning_option_missing after the catalog budget",
			options:  helperModelConfigOptions("m1"),
			wait:     true,
			wantCode: NegotiationCodeReasoningOptionMissing,
			wantWait: budget,
		},
		{
			name:     "Should return reasoning_effort_unsupported after the catalog budget",
			options:  helperConfigOptions("m1", "medium"),
			wait:     true,
			wantCode: NegotiationCodeReasoningEffortUnsupported,
			wantWait: budget,
		},
		{
			name:     "Should reject an unsupported effort immediately when waiting is disabled",
			options:  helperConfigOptions("m1", "medium"),
			wantCode: NegotiationCodeReasoningEffortUnsupported,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				driver := New(WithConfigSettleBudget(budget))
				proc := &AgentProcess{}
				proc.setConfigOptions(sessionConfigOptionsFromSDK(tc.options))

				started := time.Now()
				_, err := driver.awaitSessionReasoningOption(t.Context(), proc, "turbo", tc.wait)
				negotiationErr, ok := errors.AsType[*NegotiationError](err)
				if !ok || negotiationErr.Code != tc.wantCode {
					t.Fatalf("awaitSessionReasoningOption() error = %v, want %s", err, tc.wantCode)
				}
				if got := time.Since(started); got != tc.wantWait {
					t.Fatalf("reasoning negotiation waited %s, want %s", got, tc.wantWait)
				}
			})
		})
	}
}

// TestConfigureRuntime verifies ordered negotiation, acknowledgement, and preservation after rejection.
func TestConfigureRuntime(t *testing.T) {
	t.Parallel()

	t.Run("Should report a timed out advertised model as a timeout", func(t *testing.T) {
		t.Parallel()
		for _, cause := range []error{context.DeadlineExceeded, &acpsdk.RequestError{Code: -32603, Message: "context deadline exceeded"}} {
			err := newNegotiationError(
				NegotiationCodeModelUnavailable,
				"model",
				"opus",
				"model",
				[]string{"opus"},
				cause,
			)
			failure, ok := FailureFromError(
				WrapFailure(store.FailureProtocol, "model negotiation failed", err),
				store.FailureProtocol,
			)
			if !ok || failure.Kind != store.FailureTimeout || !errors.Is(err, context.DeadlineExceeded) ||
				!strings.Contains(failure.Summary, `timed out setting model "opus"`) ||
				strings.Contains(err.Error(), "unavailable") || IsConfigurationRejection(err) {
				t.Fatalf("unexpected model timeout: %#v, %v", failure, err)
			}
		}
	})

	t.Run("Should wake configuration waiters only when the mode changes", func(t *testing.T) {
		t.Parallel()

		proc := &AgentProcess{}
		proc.setConfigOptions([]SessionConfigOption{{ID: "mode", CurrentValueID: "agent"}})
		_, changed := proc.configRevisionAndChange()
		proc.setConfigOptionCurrent("mode", "agent")
		select {
		case <-changed:
			t.Fatal("unchanged mode woke configuration waiters")
		default:
		}
		proc.setConfigOptionCurrent("mode", "plan")
		select {
		case <-changed:
		default:
			t.Fatal("changed mode did not wake configuration waiters")
		}
	})

	t.Run("Should accept a confirmation published during readback without resending", func(t *testing.T) {
		t.Parallel()

		driver := New(WithConfigSettleBudget(time.Millisecond))
		proc := &AgentProcess{}
		proc.setConfigOptions([]SessionConfigOption{{ID: "reasoning_effort", CurrentValueID: "medium"}})
		requests := 0
		err := driver.applyConfigOption(t.Context(), proc, func(context.Context) error {
			requests++
			return nil
		}, func() bool {
			options, _ := proc.configOptionsSnapshot()
			proc.setConfigOptionCurrent("reasoning_effort", "high")
			return options[0].CurrentValueID == "high"
		})
		if err != nil {
			t.Fatalf("applyConfigOption() error = %v, want the concurrent confirmation accepted", err)
		}
		if requests != 1 {
			t.Fatalf("set requests = %d, want 1", requests)
		}
	})

	// Invariant: unrelated updates cannot exhaust the final confirmation window.
	t.Run("Should keep waiting after unrelated revisions on the final request", func(t *testing.T) {
		t.Parallel()

		driver := New(WithConfigSettleBudget(time.Second))
		proc := &AgentProcess{}
		requests, readbacks := 0, 0
		err := driver.applyConfigOption(t.Context(), proc, func(context.Context) error {
			requests++
			return nil
		}, func() bool {
			readbacks++
			if requests == configSettleAttempts && readbacks >= 7 {
				return true
			}
			proc.setConfigOptions([]SessionConfigOption{{ID: "mode", CurrentValueID: "agent"}})
			return false
		})
		if err != nil {
			t.Fatalf("applyConfigOption() error = %v, want the final confirmation accepted", err)
		}
		if requests != configSettleAttempts {
			t.Fatalf("set requests = %d, want %d", requests, configSettleAttempts)
		}
	})

	// Invariant: requested intent is not effective until provider readback confirms it.
	t.Run("Should preserve prior effort when the provider does not confirm a change", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "config_options_unconfirmed", "", StartOpts{})
		defer stopProcess(t, driver, proc)
		err := driver.ConfigureRuntime(testutil.Context(t), proc, RuntimeConfig{ReasoningEffort: "high"})
		if err == nil || !strings.Contains(err.Error(), "did not confirm") || !IsConfigurationRejection(err) {
			t.Fatalf("error = %v, want unconfirmed configuration rejection", err)
		}
		if strings.Contains(err.Error(), "valid choices") {
			t.Fatalf("error = %v, claims the requested value is absent from the advertised choices", err)
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "reasoning_effort", "medium", "high")
	})

	// Invariant: a confirmation that arrives as a later notification settles the
	// bind without a second set request.
	t.Run("Should accept a late config_option_update without resending", func(t *testing.T) {
		t.Parallel()
		driver := New()
		captureFile := filepath.Join(t.TempDir(), "late-update.jsonl")
		proc := startHelperProcess(t, driver, "config_options_late_update", "", StartOpts{
			Env: helperEnvWithCapture("config_options_late_update", "", captureFile),
		})
		defer stopProcess(t, driver, proc)
		if err := driver.ConfigureRuntime(
			testutil.Context(t),
			proc,
			RuntimeConfig{ReasoningEffort: "high"},
		); err != nil {
			t.Fatalf("ConfigureRuntime() error = %v, want the late confirmation accepted", err)
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "reasoning_effort", "high", "high")
		requests := captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption)
		if len(requests) != 1 {
			t.Fatalf("set_config_option requests = %d, want 1: the late notification must confirm", len(requests))
		}
	})

	// Invariant: a notification sent before the provider's response cannot discard that confirmation.
	t.Run("Should confirm a model when a stale update precedes the response", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "config_options_stale_update", "", StartOpts{})
		defer stopProcess(t, driver, proc)
		if err := driver.ConfigureRuntime(testutil.Context(t), proc, RuntimeConfig{Model: "other-model"}); err != nil {
			t.Fatalf("ConfigureRuntime() error = %v, want provider-confirmed model", err)
		}
		options := proc.CapsSnapshot().ConfigOptions
		assertConfigOption(t, options, "model", "other-model", "new-model", "loaded-model", "other-model")
	})

	t.Run("Should apply model then refreshed reasoning effort then speed", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "configure-runtime.jsonl")
		proc := startHelperProcess(t, driver, "runtime_config_options", "", StartOpts{
			Env: helperEnvWithCapture("runtime_config_options", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		err := driver.ConfigureRuntime(testutil.Context(t), proc, RuntimeConfig{
			Model:           "other-model",
			ReasoningEffort: "max",
			Speed:           speedpkg.SpeedFast,
			ACPOptions: []SessionConfigOptionSelection{
				{ID: "thinking", BoolValue: new(true)},
				{ID: "context", ValueID: "large"},
			},
		})
		if err != nil {
			t.Fatalf("ConfigureRuntime() error = %v", err)
		}

		got := captureNegotiationSequence(t, captureFile)
		want := []string{"model:other-model", "effort:max", "speed:fast", "context:large", "thinking:true"}
		if !slices.Equal(got, want) {
			t.Fatalf("runtime configuration sequence = %#v, want %#v", got, want)
		}

		caps := proc.CapsSnapshot()
		assertConfigOption(t, caps.ConfigOptions, "model", "other-model", "other-model")
		assertConfigOption(t, caps.ConfigOptions, "effort", "max", "none", "max")
		assertConfigOption(t, caps.ConfigOptions, "speed", "fast", "normal", "fast")
		assertConfigOption(t, caps.ConfigOptions, "context", "large", "standard", "large")
		thinking, ok := findConfigOptionByID(caps.ConfigOptions, "thinking")
		if !ok || thinking.CurrentBool == nil || !*thinking.CurrentBool {
			t.Fatalf("thinking option = %#v, want true", thinking)
		}
		requests := captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption)
		contextRequest := decodeCapturedSetSessionConfigOptionRequest(t, requests[len(requests)-2])
		if contextRequest.ConfigID != "context" || contextRequest.Type != "" ||
			contextRequest.Value != "large" {
			t.Fatalf("context request = %#v, want ACP select large without type", contextRequest)
		}
		thinkingRequest := decodeCapturedSetSessionConfigOptionRequest(t, requests[len(requests)-1])
		if thinkingRequest.Type != "boolean" || thinkingRequest.BoolValue == nil || !*thinkingRequest.BoolValue {
			t.Fatalf("thinking request = %#v, want ACP boolean true", thinkingRequest)
		}
		if caps.SpeedResolution == nil ||
			caps.SpeedResolution.Requested != speedpkg.SpeedFast ||
			caps.SpeedResolution.Status != speedpkg.ResolutionApplied {
			t.Fatalf("speed resolution = %#v, want applied fast", caps.SpeedResolution)
		}
	})

	t.Run("Should wait for reasoning announced after a live model switch", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "model_specific_config_options", "late-reasoning", StartOpts{})
		defer stopProcess(t, driver, proc)

		if err := driver.ConfigureRuntime(t.Context(), proc, RuntimeConfig{
			Model: "other-model", ReasoningEffort: "max",
		}); err != nil {
			t.Fatalf("ConfigureRuntime() error = %v", err)
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "reasoning_effort", "max", "none", "max")
	})

	t.Run("Should reject a duplicate selection for a late reasoning option before writing it", func(t *testing.T) {
		t.Parallel()
		driver := New()
		captureFile := filepath.Join(t.TempDir(), "late-reasoning-conflict.jsonl")
		proc := startHelperProcess(t, driver, "model_specific_config_options", "late-reasoning", StartOpts{
			Env: helperEnvWithCapture("model_specific_config_options", "late-reasoning", captureFile),
		})
		defer stopProcess(t, driver, proc)

		err := driver.ConfigureRuntime(t.Context(), proc, RuntimeConfig{
			Model:           "other-model",
			ReasoningEffort: "max",
			ACPOptions:      []SessionConfigOptionSelection{{ID: "reasoning_effort", ValueID: "none"}},
		})
		const conflict = `config option "reasoning_effort" duplicates the dedicated reasoning effort setting`
		if err == nil || !strings.Contains(err.Error(), conflict) {
			t.Fatalf("ConfigureRuntime() error = %v, want %s", err, conflict)
		}
		requests := captureRequestParamsForMethod(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption)
		if len(requests) != 1 {
			t.Fatalf("set_config_option requests = %d, want only the model change", len(requests))
		}
		options := proc.CapsSnapshot().ConfigOptions
		assertConfigOption(t, options, "model", "other-model", "other-model")
		assertConfigOption(t, options, "reasoning_effort", "none", "none", "max")
	})

	t.Run("Should refuse unavailable reasoning without waiting when the model is already active", func(t *testing.T) {
		t.Parallel()
		driver := New(WithConfigSettleBudget(time.Minute))
		proc := startHelperProcess(t, driver, "config_options_no_reasoning", "", StartOpts{})
		defer stopProcess(t, driver, proc)
		ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 5*time.Second))
		defer cancel()
		err := driver.ConfigureRuntime(ctx, proc, RuntimeConfig{Model: "new-model", ReasoningEffort: "high"})
		negotiationErr, ok := errors.AsType[*NegotiationError](err)
		if !ok || negotiationErr.Code != NegotiationCodeReasoningOptionMissing {
			t.Fatalf("ConfigureRuntime() error = %v, want reasoning_option_missing", err)
		}
	})

	t.Run("Should return a typed failure when the provider rejects speed", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "configure-runtime-speed-rejected.jsonl")
		proc := startHelperProcess(t, driver, "config_options_reject_speed", "", StartOpts{
			Env: helperEnvWithCapture("config_options_reject_speed", "", captureFile),
		})
		defer stopProcess(t, driver, proc)

		err := driver.ConfigureRuntime(testutil.Context(t), proc, RuntimeConfig{Speed: speedpkg.SpeedFast})
		negotiationErr, negotiationErrMatched := errors.AsType[*NegotiationError](err)
		if !negotiationErrMatched ||
			negotiationErr.Code != NegotiationCodeSpeedRejected ||
			negotiationErr.Stage != "speed" ||
			negotiationErr.Requested != string(speedpkg.SpeedFast) {
			t.Fatalf("ConfigureRuntime() error = %v, want speed_rejected NegotiationError", err)
		}
		if !captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("ConfigureRuntime() did not send the advertised speed config option")
		}
		resolution := proc.CapsSnapshot().SpeedResolution
		if resolution == nil || resolution.Status != speedpkg.ResolutionRejected ||
			resolution.Reason != speedpkg.ReasonProviderRejected {
			t.Fatalf("speed resolution = %#v, want rejected by provider", resolution)
		}
	})
}

func TestStartRejectsReasoningEffortWhenConfigOptionIsAbsent(t *testing.T) {
	t.Parallel()

	t.Run("Should fail before prompting when the effort option is absent", func(t *testing.T) {
		t.Parallel()

		driver := New(WithConfigSettleBudget(30 * time.Millisecond))
		captureFile := filepath.Join(t.TempDir(), "session-no-reasoning-config.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "helper",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Permissions:     compozyconfig.PermissionModeApproveAll,
			ReasoningEffort: "xhigh",
			ProviderConfig:  reasoningACPProviderConfig(),
			Env:             helperEnvWithCapture("config_options_no_reasoning", "", captureFile),
		})
		if proc != nil {
			defer stopProcess(t, driver, proc)
		}
		if err == nil {
			t.Fatal("Start() error = nil, want reasoning_option_missing")
		}
		negotiationErr, negotiationErrMatched := errors.AsType[*NegotiationError](err)
		if !negotiationErrMatched || negotiationErr.Code != NegotiationCodeReasoningOptionMissing {
			t.Fatalf("Start() error = %v, want reasoning_option_missing NegotiationError", err)
		}

		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent without a reasoning config option")
		}
	})
}

func TestStartRejectsPreferredModelWhenModelConfigOptionIsAbsent(t *testing.T) {
	t.Parallel()

	t.Run("Should reject preferred model without ACP model config option", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-no-model-config.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:      "helper",
			Command:        helperCommand(t),
			Cwd:            t.TempDir(),
			Env:            helperEnvWithCapture("config_options_no_model", "", captureFile),
			Permissions:    compozyconfig.PermissionModeApproveAll,
			PreferredModel: "new-model",
		})
		if proc != nil {
			defer stopProcess(t, driver, proc)
		}
		if err == nil {
			t.Fatal("Start() error = nil, want missing model config option error")
		}
		if !errors.Is(err, errModelConfigOptionRequired) {
			t.Fatalf("Start() error = %v, want model config option required", err)
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent when no model config option was available")
		}
	})
}

func TestStartDoesNotRenegotiateLaunchBoundRuntimeAgainstSessionConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should trust the prevalidated launch binding when ACP reports shared model state", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "launch-bound-session-config.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:       "helper",
			Command:         helperCommand(t),
			Cwd:             t.TempDir(),
			Env:             helperEnvWithCapture("launch_bound_model", "", captureFile),
			Permissions:     compozyconfig.PermissionModeApproveAll,
			PreferredModel:  "requested-logical-model",
			RuntimeStrategy: RuntimeApplicationLaunchArg,
			LaunchModelID:   "private-launch-alias",
		})
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		defer stopProcess(t, driver, proc)
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent for a launch-bound runtime")
		}
	})
}

func TestStartRejectsUnavailableSessionConfigOptionValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		opts            StartOpts
		wantCode        string
		forbiddenMethod string
	}{
		{
			name: "Should reject preferred model absent from model config option values",
			opts: StartOpts{
				PreferredModel: "missing-model",
			},
			wantCode:        NegotiationCodeModelUnavailable,
			forbiddenMethod: acpsdk.AgentMethodSessionSetConfigOption,
		},
		{
			name: "Should reject reasoning effort absent from reasoning config option values",
			opts: StartOpts{
				ReasoningEffort: "turbo",
			},
			wantCode:        NegotiationCodeReasoningEffortUnsupported,
			forbiddenMethod: acpsdk.AgentMethodSessionSetConfigOption,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			driver := newTestDriverWithCatalogBudget(
				t,
				400*time.Millisecond,
				WithConfigSettleBudget(30*time.Millisecond),
			)
			captureFile := filepath.Join(t.TempDir(), "session-unavailable-config-option.jsonl")
			opts := StartOpts{
				AgentName:   "helper",
				Command:     helperCommand(t),
				Cwd:         t.TempDir(),
				Env:         helperEnvWithCapture("config_options", "", captureFile),
				Permissions: compozyconfig.PermissionModeApproveAll,
			}
			opts.PreferredModel = tc.opts.PreferredModel
			opts.ReasoningEffort = tc.opts.ReasoningEffort
			if opts.ReasoningEffort != "" {
				opts.ProviderConfig = reasoningACPProviderConfig()
			}
			proc, err := driver.Start(testutil.Context(t), opts)
			if proc != nil {
				defer stopProcess(t, driver, proc)
				t.Fatalf("Start() process = %#v, want nil after membership rejection", proc)
			}
			if err == nil {
				t.Fatal("Start() error = nil, want unavailable config option error")
			}
			negotiationErr, negotiationErrMatched := errors.AsType[*NegotiationError](err)
			if !negotiationErrMatched || negotiationErr.Code != tc.wantCode {
				t.Fatalf("Start() error = %v, want NegotiationError code %q", err, tc.wantCode)
			}
			if captureMethodExists(t, captureFile, tc.forbiddenMethod) {
				t.Fatalf("forbidden method %q was sent after unavailable config value", tc.forbiddenMethod)
			}
		})
	}
}

func TestSessionConfigOptionUpdateMutatesCaps(t *testing.T) {
	t.Parallel()

	driver := New()
	proc := startHelperProcess(t, driver, "config_option_update", "", StartOpts{Speed: speedpkg.SpeedFast})
	defer stopProcess(t, driver, proc)

	events, err := driver.Prompt(testutil.Context(t), proc, PromptRequest{
		TurnID:  "turn-config-options",
		Message: "update config",
	})
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	collectEvents(t, events)

	caps := proc.CapsSnapshot()
	assertConfigOption(t, caps.ConfigOptions, "model", "other-model", "other-model")
	assertConfigOption(t, caps.ConfigOptions, "reasoning_effort", "xhigh", "xhigh")
	if resolution := caps.SpeedResolution; resolution == nil || resolution.Status != speedpkg.ResolutionRejected ||
		resolution.Requested != speedpkg.SpeedFast || resolution.Reason != speedpkg.ReasonProviderRejected {
		t.Fatalf("speed resolution after provider update = %#v, want Fast rejected", resolution)
	}
	if err := driver.ConfigureRuntime(testutil.Context(t), proc, RuntimeConfig{Speed: speedpkg.SpeedFast}); err != nil {
		t.Fatal(err)
	}
	if resolution := proc.CapsSnapshot().SpeedResolution; resolution.Status != speedpkg.ResolutionApplied {
		t.Fatalf("speed resolution after reapplication = %#v, want applied", resolution)
	}
}

func TestStartWithEmptyAdditionalDirsKeepsBaselinePayload(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opts StartOpts
	}{
		{
			name: "nil additional dirs",
			opts: StartOpts{},
		},
		{
			name: "explicit empty additional dirs",
			opts: StartOpts{AdditionalDirs: []string{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			driver := New()
			captureFile := filepath.Join(t.TempDir(), strings.ReplaceAll(tt.name, " ", "-")+".jsonl")
			opts := tt.opts
			opts.Env = helperEnvWithCapture("stream_updates", "", captureFile)

			proc := startHelperProcess(t, driver, "stream_updates", "", opts)
			defer stopProcess(t, driver, proc)

			params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew)
			if _, exists := params["additional_dirs"]; exists {
				t.Fatalf("session/new params include additional_dirs for %s: %#v", tt.name, params)
			}
		})
	}
}

func TestStartIncludesAdditionalDirsInNewSessionPayload(t *testing.T) {
	t.Parallel()

	driver := New()
	root := t.TempDir()
	additionalOne := t.TempDir()
	additionalTwo := t.TempDir()
	captureFile := filepath.Join(t.TempDir(), "session-new.jsonl")

	proc := startHelperProcess(t, driver, "stream_updates", "", StartOpts{
		Cwd:            root,
		AdditionalDirs: []string{additionalOne, additionalTwo},
		Env:            helperEnvWithCapture("stream_updates", "", captureFile),
	})
	defer stopProcess(t, driver, proc)

	params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew)
	request := decodeCapturedNewSessionRequest(t, params)
	if got, want := request.Cwd, mustCanonicalDir(t, root); got != want {
		t.Fatalf("session/new cwd = %q, want %q", got, want)
	}
	if got, want := request.AdditionalDirs, []string{
		mustCanonicalDir(t, additionalOne),
		mustCanonicalDir(t, additionalTwo),
	}; !slices.Equal(
		got,
		want,
	) {
		t.Fatalf("session/new additional_dirs = %#v, want %#v", got, want)
	}
}

func TestStartIncludesAdditionalDirsInLoadSessionPayload(t *testing.T) {
	t.Parallel()

	driver := New()
	root := t.TempDir()
	additionalOne := t.TempDir()
	additionalTwo := t.TempDir()
	captureFile := filepath.Join(t.TempDir(), "session-load.jsonl")

	proc := startHelperProcess(t, driver, "load_session", "", StartOpts{
		Cwd:             root,
		AdditionalDirs:  []string{additionalOne, additionalTwo},
		ResumeSessionID: "sess-existing",
		Env:             helperEnvWithCapture("load_session", "", captureFile),
	})
	defer stopProcess(t, driver, proc)

	params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionLoad)
	request := decodeCapturedLoadSessionRequest(t, params)
	if got, want := request.Cwd, mustCanonicalDir(t, root); got != want {
		t.Fatalf("session/load cwd = %q, want %q", got, want)
	}
	if request.SessionID != "sess-existing" {
		t.Fatalf("session/load sessionId = %q, want %q", request.SessionID, "sess-existing")
	}
	if proc.ThreadUnused() {
		t.Fatal("a loaded thread was reported as unused")
	}
	if got, want := request.AdditionalDirs, []string{
		mustCanonicalDir(t, additionalOne),
		mustCanonicalDir(t, additionalTwo),
	}; !slices.Equal(
		got,
		want,
	) {
		t.Fatalf("session/load additional_dirs = %#v, want %#v", got, want)
	}
}

func TestStartMCPServersSkipsRemoteTransports(t *testing.T) {
	t.Parallel()

	for _, route := range []struct{ name, scenario, resumeID, method string }{
		{"Should preserve stdio wire shape on new sessions", "stream_updates", "", acpsdk.AgentMethodSessionNew},
		{"Should preserve stdio wire shape on loaded sessions", "load_session", "sess-existing", acpsdk.AgentMethodSessionLoad},
	} {
		t.Run(route.name, func(t *testing.T) {
			t.Parallel()

			var logs lockedBuffer
			driver := New(
				WithLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
			)
			captureFile := filepath.Join(t.TempDir(), "session-new-mcp.jsonl")
			proc := startHelperProcess(t, driver, route.scenario, "", StartOpts{
				ResumeSessionID: route.resumeID,
				Cwd:             t.TempDir(),
				Env:             helperEnvWithCapture(route.scenario, "", captureFile),
				MCPServers: []compozyconfig.MCPServer{
					{
						Name:      "compozy-hosted-tools",
						Transport: compozyconfig.MCPServerTransportStdio,
						Command:   "/bin/compozy",
						Args:      []string{"tool", "mcp", "--session", "sess-1", "--bind-nonce", "nonce"},
						Env:       map[string]string{"COMPOZY_HOME": "/tmp/compozy-home"},
					},
					{
						Name:      "remote-http",
						Transport: compozyconfig.MCPServerTransportHTTP,
						URL:       "https://example.test/mcp",
					},
				},
			})
			defer stopProcess(t, driver, proc)

			var diagnostic string
			for line := range strings.SplitSeq(logs.String(), "\n") {
				if strings.Contains(line, "msg=acp.session.mcp_server method="+route.method) {
					diagnostic = line
					break
				}
			}
			for _, field := range []string{"transport=stdio", "command_fingerprint=" + compozyconfig.CommandFingerprint("/bin/compozy")} {
				if !strings.Contains(diagnostic, field) {
					t.Fatalf("MCP diagnostic for %s missing %q: %s", route.method, field, diagnostic)
				}
			}
			params := captureRequestParams(t, captureFile, route.method)
			var wireServers []map[string]json.RawMessage
			if err := json.Unmarshal(params["mcpServers"], &wireServers); err != nil {
				t.Fatal(err)
			}
			if len(wireServers) != 1 {
				t.Fatalf("wire servers = %d, want one stdio server", len(wireServers))
			}
			if _, present := wireServers[0]["type"]; present {
				t.Fatal("stdio wire entry must omit the transport discriminator")
			}
			request := decodeCapturedNewSessionRequest(t, params)
			if got, want := len(request.MCPServers), 1; got != want {
				t.Fatalf("session/new mcpServers = %#v, want only hosted stdio entry", request.MCPServers)
			}
			stdio := request.MCPServers[0].Stdio
			if stdio == nil {
				t.Fatalf("session/new mcpServers[0] = %#v, want stdio variant", request.MCPServers[0])
			}
			if stdio.Name != "compozy-hosted-tools" || stdio.Command != "/bin/compozy" {
				t.Fatalf("hosted stdio entry = %#v, want hosted command", stdio)
			}
			if !slices.Equal(stdio.Args, []string{"tool", "mcp", "--session", "sess-1", "--bind-nonce", "nonce"}) {
				t.Fatalf("hosted stdio args = %#v, want tool mcp bind args", stdio.Args)
			}
			if got, want := len(stdio.Env), 1; got != want || stdio.Env[0].Name != "COMPOZY_HOME" {
				t.Fatalf("hosted stdio env = %#v, want COMPOZY_HOME only", stdio.Env)
			}
		})
	}
}

func TestStartMCPServersBridgeOverHTTP(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		command       string
		advertised    bool
		explicitStdio bool
		httpOnly      bool
		proxy         string
		budget        bool
		catalog       bool
		remote        bool
		unavailable   bool
		wantDirect    bool
	}{
		{name: "Should offer a local Codex bridge the direct server", command: "codex-acp", advertised: true, wantDirect: true},
		{name: "Should offer a local Claude bridge the direct server", command: "claude-agent-acp", advertised: true, wantDirect: true},
		{
			name: "Should recognize a resolved package runner", command: "/bin/npx -y @agentclientprotocol/codex-acp@latest",
			advertised: true, wantDirect: true,
		},
		{
			name: "Should recognize a direct Node entry", command: "node /opt/@agentclientprotocol/claude-agent-acp/dist/index.js",
			advertised: true, wantDirect: true,
		},
		{
			name:    "Should preserve stdio when a wrapper can change the environment",
			command: "setup --compozy-acp npx -y @agentclientprotocol/codex-acp@latest", advertised: true,
		},
		{
			name:    "Should ignore a package passed to another script",
			command: "node custom.js @agentclientprotocol/codex-acp@latest", advertised: true,
		},
		{name: "Should keep stdio without the HTTP capability", command: "codex-acp"},
		{name: "Should bridge the hosted helper for HTTP-only Copilot", advertised: true, httpOnly: true},
		{name: "Should preserve explicit stdio", command: "codex-acp", advertised: true, explicitStdio: true},
		{name: "Should preserve stdio for an unknown adapter", command: "custom-acp", advertised: true},
		{name: "Should keep the bearer away from an HTTP proxy", command: "codex-acp", advertised: true, proxy: "http_proxy=http://proxy.invalid"},
		{name: "Should respect HTTPS proxy settings", command: "codex-acp", advertised: true, proxy: "HTTPS_PROXY=http://proxy.invalid"},
		{name: "Should respect ALL_PROXY", command: "codex-acp", advertised: true, proxy: "ALL_PROXY=socks5://proxy.invalid"},
		{name: "Should use HTTP with an empty proxy variable", command: "codex-acp", advertised: true, proxy: "HTTP_PROXY=", wantDirect: true},
		{name: "Should keep a budgeted list on stdio", command: "claude-agent-acp", advertised: true, budget: true},
		{name: "Should send a fixed catalog over HTTP", command: "codex-acp", advertised: true, catalog: true, wantDirect: true},
		{name: "Should keep the bearer local", command: "codex-acp", advertised: true, remote: true},
		{name: "Should keep the helper when loopback is unavailable", command: "codex-acp", advertised: true, wantDirect: true, unavailable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := &AgentProcess{}
			proc.setCaps(Caps{SupportsHTTPMCP: tc.advertised})
			opts := StartOpts{
				Command:  tc.command,
				Launcher: NewLocalLauncher(nil, time.Second),
				MCPServers: []compozyconfig.MCPServer{
					{
						Name:    toolmeta.HostedServerName,
						Command: "compozy",
						Args: []string{
							"tool",
							"mcp",
							"--session",
							"session",
							toolmeta.HostedBindNonceFlag,
							"fixture",
						},
					},
				},
				ProviderConfig: &compozyconfig.ProviderConfig{},
			}
			if tc.httpOnly {
				copilot := compozyconfig.BuiltinProviders()["copilot"]
				opts.Command, opts.ProviderConfig = copilot.Command, &copilot
				opts.Cwd = t.TempDir()
				bin, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				hosted := &opts.MCPServers[0]
				hosted.Command = bin
				hosted.Args = append([]string{"-test.run=^TestACPBridgedMCPHelperProcess$", "--"}, hosted.Args...)
				hosted.Env = map[string]string{bridgedMCPHelperEnvKey: "1"}
			}
			if tc.explicitStdio {
				opts.ProviderConfig.SessionMCPTransport = compozyconfig.MCPServerTransportStdio
			}
			if tc.proxy != "" {
				opts.Env = []string{tc.proxy}
			}
			if tc.budget {
				opts.MCPServers[0].Args = append(opts.MCPServers[0].Args, toolmeta.HostedToolListThresholdFlag, "4")
			}
			if tc.catalog {
				opts.MCPServers[0].Args = append(opts.MCPServers[0].Args, toolmeta.HostedCatalogFlag)
			}
			if tc.remote {
				opts.Launcher = &recordingLauncher{}
			}
			called := false
			opts.MCPStartup = &MCPStartupHooks{
				StartHTTP: func(ctx context.Context, server compozyconfig.MCPServer) (*mcpbridge.Bridge, error) {
					called = true
					if tc.unavailable {
						return nil, nil
					}
					return mcpbridge.StartDirect(ctx, server.Name, &testDirectMCPServer{}, nil)
				},
			}
			if err := New().prepareSessionMCPServers(t.Context(), proc, opts); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := proc.closeMCPBridges(); err != nil {
					t.Error(err)
				}
			})
			servers := proc.sessionSetupRequest(opts, proc.CapsSnapshot(), acpsdk.AgentMethodSessionNew).McpServers
			if called != tc.wantDirect || len(servers) != 1 {
				t.Fatalf("direct attempt = %v, want %v and one server", called, tc.wantDirect)
			}
			if tc.httpOnly || tc.wantDirect && !tc.unavailable {
				if servers[0].Http == nil || servers[0].Stdio != nil || len(proc.mcpBridges) != 1 ||
					servers[0].Http.Url != proc.mcpBridges[0].URL() {
					t.Fatal("session/new did not receive the hosted endpoint")
				}
			} else if servers[0].Stdio == nil || len(proc.mcpBridges) != 0 ||
				!slices.Equal(servers[0].Stdio.Args, opts.MCPServers[0].Args) {
				t.Fatal("session/new did not preserve the stdio launch")
			}
		})
	}

	t.Run(
		"Should replace only the hosted entry and keep the live endpoint when the next launch uses stdio",
		func(t *testing.T) {
			t.Parallel()
			opts := StartOpts{
				Command: "codex-acp", Launcher: NewLocalLauncher(nil, time.Second),
				ProviderConfig: &compozyconfig.ProviderConfig{},
				MCPServers: []compozyconfig.MCPServer{
					{
						Name:    "user-stdio",
						Command: "/bin/echo",
						Args:    []string{"data"},
						Env:     map[string]string{"KEY": "one"},
					},
					{
						Name:    toolmeta.HostedServerName,
						Command: "compozy",
						Args: []string{
							"tool",
							"mcp",
							"--session",
							"session",
							toolmeta.HostedBindNonceFlag,
							"fixture",
							toolmeta.HostedCatalogFlag,
						},
					},
					{
						Name:    "user-http",
						URL:     "https://example.test/mcp",
						Headers: map[string]string{"X-Account": "two"},
					},
				},
			}
			opts.MCPStartup = &MCPStartupHooks{
				StartHTTP: func(ctx context.Context, server compozyconfig.MCPServer) (*mcpbridge.Bridge, error) {
					if server.Name != toolmeta.HostedServerName || !slices.Equal(server.Args, opts.MCPServers[1].Args) {
						t.Fatal("unexpected server for the direct endpoint")
					}
					return mcpbridge.StartDirect(ctx, server.Name, &testDirectMCPServer{}, nil)
				},
			}
			launch := func() acpsdk.McpServer {
				t.Helper()
				proc := &AgentProcess{}
				proc.setCaps(Caps{SupportsHTTPMCP: true})
				if err := New().prepareSessionMCPServers(t.Context(), proc, opts); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := proc.closeMCPBridges(); err != nil {
						t.Error(err)
					}
				})
				servers := proc.sessionSetupRequest(opts, proc.CapsSnapshot(), acpsdk.AgentMethodSessionNew).McpServers
				if len(servers) != 3 || servers[0].Stdio == nil || servers[2].Http == nil {
					t.Fatal("a user server changed position or transport")
				}
				local, remote := servers[0].Stdio, servers[2].Http
				if local.Name != "user-stdio" || local.Command != "/bin/echo" ||
					!slices.Equal(local.Args, opts.MCPServers[0].Args) ||
					len(local.Env) != 1 ||
					local.Env[0].Name != "KEY" ||
					local.Env[0].Value != "one" ||
					remote.Name != "user-http" ||
					remote.Url != opts.MCPServers[2].URL ||
					remote.Type != "http" ||
					len(remote.Headers) != 1 ||
					remote.Headers[0].Name != "X-Account" ||
					remote.Headers[0].Value != "two" {
					t.Fatal("user MCP settings changed")
				}
				return servers[1]
			}
			first, retry := launch().Http, launch().Http
			if first == nil || retry == nil || first.Url == retry.Url || len(first.Headers) != 1 ||
				len(retry.Headers) != 1 ||
				first.Headers[0].Value == retry.Headers[0].Value ||
				first.Name != toolmeta.HostedServerName {
				t.Fatal("expected a separate hosted endpoint and token per launch")
			}
			opts.ProviderConfig.SessionMCPTransport = compozyconfig.MCPServerTransportStdio
			if stdio := launch().Stdio; stdio == nil || !slices.Equal(stdio.Args, opts.MCPServers[1].Args) {
				t.Fatal("the explicit stdio setting did not select the helper")
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, first.Url, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", first.Headers[0].Value)
			res, err := (&http.Client{Timeout: time.Second}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if err := res.Body.Close(); err != nil || res.StatusCode != http.StatusNoContent ||
				res.Header.Get("X-Test-Hosted") != "live" {
				t.Fatalf("previous endpoint stopped after configuration changed: %d, %v", res.StatusCode, err)
			}
		},
	)

	t.Run("Should redact a bearer echoed in a session creation error", func(t *testing.T) {
		t.Parallel()
		bin, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		var logs lockedBuffer
		driver := New(WithLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
		captureFile := filepath.Join(t.TempDir(), "rejected-session.jsonl")
		proc, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:      "helper",
			Command:        helperCommand(t),
			Cwd:            t.TempDir(),
			Env:            helperEnvWithCapture("new_session_echo_bearer", "", captureFile),
			ProviderConfig: &compozyconfig.ProviderConfig{SessionMCPTransport: compozyconfig.MCPServerTransportHTTP},
			MCPServers: []compozyconfig.MCPServer{{
				Name: "compozy-hosted-tools", Command: bin,
				Args: []string{"-test.run=^TestACPBridgedMCPHelperProcess$"},
				Env:  map[string]string{bridgedMCPHelperEnvKey: "1"},
			}},
		})
		if proc != nil {
			defer stopProcess(t, driver, proc)
			t.Fatal("the adapter accepted the rejected session")
		}
		request, ok := errors.AsType[*acpsdk.RequestError](err)
		if !ok || request.Code != -32602 || request.Message != "rejected Bearer [REDACTED]" ||
			string(request.Data) != `{"credential":"[REDACTED]"}` {
			t.Fatal("expected the original RPC code and redacted message and data")
		}
		params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew)
		servers := decodeCapturedNewSessionRequest(t, params).MCPServers
		if len(servers) != 1 || servers[0].Http == nil || len(servers[0].Http.Headers) != 1 {
			t.Fatal("expected one HTTP server with a bearer")
		}
		token, bearer := strings.CutPrefix(servers[0].Http.Headers[0].Value, "Bearer ")
		if !bearer || token == "" || strings.Contains(err.Error(), token) || strings.Contains(logs.String(), token) {
			t.Fatal("the returned error and logs must hide the session bearer")
		}
	})

	t.Run("Should deliver the bridged server on session/load too", func(t *testing.T) {
		t.Parallel()

		driver := New()
		captureFile := filepath.Join(t.TempDir(), "session-load-mcp.jsonl")
		bin, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		proc := startHelperProcess(t, driver, "load_session", "", StartOpts{
			ResumeSessionID: "sess-existing",
			Cwd:             t.TempDir(),
			Env:             helperEnvWithCapture("load_session", "", captureFile),
			ProviderConfig:  &compozyconfig.ProviderConfig{SessionMCPTransport: compozyconfig.MCPServerTransportHTTP},
			MCPServers: []compozyconfig.MCPServer{{
				Name:      "compozy-hosted-tools",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   bin,
				Args:      []string{"-test.run=^TestACPBridgedMCPHelperProcess$"},
				Env:       map[string]string{bridgedMCPHelperEnvKey: "1"},
			}},
		})
		defer stopProcess(t, driver, proc)
		params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionLoad)
		request := decodeCapturedNewSessionRequest(t, params)
		if len(request.MCPServers) != 1 || request.MCPServers[0].Http == nil || request.MCPServers[0].Stdio != nil {
			t.Fatalf("session/load mcpServers = %#v, want one bridged HTTP server", request.MCPServers)
		}
		server := request.MCPServers[0].Http
		endpoint, err := url.Parse(server.Url)
		if err != nil || endpoint.Hostname() != "127.0.0.1" || server.Name != "compozy-hosted-tools" {
			t.Fatalf("session/load bridged server = %#v, want named loopback endpoint", server)
		}
		if len(server.Headers) != 1 || server.Headers[0].Name != "Authorization" ||
			!strings.HasPrefix(server.Headers[0].Value, "Bearer ") {
			t.Fatalf("session/load bridged headers = %#v, want one bearer Authorization header", server.Headers)
		}
		client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "agent", Version: "1.0.0"}, nil)
		session, err := client.Connect(testutil.Context(t), &sdkmcp.StreamableClientTransport{
			Endpoint:   server.Url,
			HTTPClient: &http.Client{Transport: bearerRoundTripper{value: server.Headers[0].Value}},
		}, nil)
		if err != nil {
			t.Fatalf("connect to bridged server on session/load: %v", err)
		}
		defer func() { _ = session.Close() }()
		tools, err := session.ListTools(testutil.Context(t), nil)
		if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "bridged_ping" {
			t.Fatalf("session/load bridged tools = %#v, %v; want the stdio server tool", tools, err)
		}
	})

	t.Run(
		"Should deliver a stdio server as an authorized loopback HTTP server and close it with the process",
		func(t *testing.T) {
			t.Parallel()

			var logs lockedBuffer
			driver := New(
				WithLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
			)
			captureFile := filepath.Join(t.TempDir(), "session-new-mcp.jsonl")
			bin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			proc := startHelperProcess(t, driver, "stream_updates", "", StartOpts{
				Cwd: t.TempDir(),
				Env: helperEnvWithCapture("stream_updates", "", captureFile),
				ProviderConfig: &compozyconfig.ProviderConfig{
					SessionMCPTransport: compozyconfig.MCPServerTransportHTTP,
				},
				MCPServers: []compozyconfig.MCPServer{{
					Name:      "compozy-hosted-tools",
					Transport: compozyconfig.MCPServerTransportStdio,
					Command:   bin,
					Args:      []string{"-test.run=^TestACPBridgedMCPHelperProcess$"},
					Env:       map[string]string{bridgedMCPHelperEnvKey: "1"},
				}},
			})
			params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew)
			request := decodeCapturedNewSessionRequest(t, params)
			if len(request.MCPServers) != 1 || request.MCPServers[0].Http == nil {
				t.Fatalf("session/new mcpServers = %#v, want one HTTP server", request.MCPServers)
			}
			server := request.MCPServers[0].Http
			endpoint, err := url.Parse(server.Url)
			if err != nil || endpoint.Hostname() != "127.0.0.1" || server.Name != "compozy-hosted-tools" {
				t.Fatalf("bridged server = %#v, want named loopback endpoint", server)
			}
			if len(server.Headers) != 1 || server.Headers[0].Name != "Authorization" ||
				!strings.HasPrefix(server.Headers[0].Value, "Bearer ") {
				t.Fatalf("bridged headers = %#v, want one bearer Authorization header", server.Headers)
			}
			token := strings.TrimPrefix(server.Headers[0].Value, "Bearer ")
			if strings.Contains(logs.String(), token) {
				t.Fatal("driver logs leak the bridge bearer token")
			}

			client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "agent", Version: "1.0.0"}, nil)
			session, err := client.Connect(testutil.Context(t), &sdkmcp.StreamableClientTransport{
				Endpoint:   server.Url,
				HTTPClient: &http.Client{Transport: bearerRoundTripper{value: server.Headers[0].Value}},
			}, nil)
			if err != nil {
				t.Fatalf("connect to bridged server: %v", err)
			}
			tools, err := session.ListTools(testutil.Context(t), nil)
			if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "bridged_ping" {
				t.Fatalf("bridged tools = %#v, %v; want the stdio server tool", tools, err)
			}
			_ = session.Close()

			stopProcess(t, driver, proc)
			probe, err := http.NewRequestWithContext(testutil.Context(t), http.MethodPost, server.Url, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			if response, err := http.DefaultClient.Do(probe); err == nil {
				_ = response.Body.Close()
				t.Fatalf("bridge still serving after process stop: status %d", response.StatusCode)
			}
		},
	)
}

func TestAgentProcessClosesBridgesRegisteredAfterExit(t *testing.T) {
	t.Parallel()

	t.Run("Should cancel a tool and refuse its bearer when the ACP process crashes", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "crash_on_prompt", "", StartOpts{})
		t.Cleanup(func() {
			select {
			case <-proc.Done():
			default:
				stopProcess(t, driver, proc)
			}
		})
		var calls atomic.Int32
		started, ended := make(chan struct{}), make(chan struct{})
		server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "held", Version: "1"}, nil)
		server.AddTool(&sdkmcp.Tool{Name: "hold", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(ctx context.Context, _ *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
				if calls.Add(1) != 1 {
					return nil, errors.New("unexpected call after process exit")
				}
				close(started)
				<-ctx.Done()
				close(ended)
				return nil, ctx.Err()
			})
		handler := mcpbridge.NewStatelessHandler(server, nil)
		endpoint, err := mcpbridge.StartDirect(
			t.Context(),
			toolmeta.HostedServerName,
			&testDirectMCPServer{handler},
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := proc.setSessionMCPServers(
			[]acpsdk.McpServer{httpMCPServer(endpoint)},
			[]*mcpbridge.Bridge{endpoint},
		); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		client := &http.Client{Transport: bearerRoundTripper{value: endpoint.AuthorizationHeader()}}
		const payload = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"hold","arguments":{}}}`
		call := func() error {
			request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL(), strings.NewReader(payload))
			if err != nil {
				return err
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			request.Header.Set("Mcp-Protocol-Version", "2025-06-18")
			response, err := client.Do(request)
			if err != nil {
				return err
			}
			_, readErr := io.Copy(io.Discard, response.Body)
			return errors.Join(readErr, response.Body.Close())
		}
		done := make(chan error, 1)
		go func() { done <- call() }()
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("tool returned before the process crash: %v", err)
		case <-ctx.Done():
			t.Fatal("the tool did not start")
		}
		events, err := driver.Prompt(ctx, proc, PromptRequest{TurnID: "turn-crash", Message: "trigger crash"})
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, events)
		if err := waitForProcess(t, proc); err == nil {
			t.Fatal("the ACP process did not report a crash")
		}
		select {
		case <-ended:
		case <-ctx.Done():
			t.Fatal("process exit did not cancel the tool")
		}
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("the client still waits for the tool")
		}
		if err := call(); err == nil || calls.Load() != 1 || ctx.Err() != nil {
			t.Fatalf("the original token reached the closed endpoint, calls = %d", calls.Load())
		}
	})

	t.Run("Should close a bridge that finishes starting after its agent exited", func(t *testing.T) {
		t.Parallel()

		bin, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		bridge, err := mcpbridge.Start(testutil.Context(t), mcpbridge.Spec{
			Name:    "compozy-hosted-tools",
			Command: bin,
			Args:    []string{"-test.run=^TestACPBridgedMCPHelperProcess$"},
			Env:     append(os.Environ(), bridgedMCPHelperEnvKey+"=1"),
			Dir:     t.TempDir(),
		}, nil)
		if err != nil {
			t.Fatalf("mcpbridge.Start() error = %v", err)
		}
		t.Cleanup(func() { _ = bridge.Close() })
		process := &AgentProcess{}
		if err := process.closeMCPBridges(); err != nil {
			t.Fatalf("closeMCPBridges() error = %v", err)
		}
		err = process.setSessionMCPServers(nil, []*mcpbridge.Bridge{bridge})
		if !errors.Is(err, errAgentExitedBeforeMCPBridge) {
			t.Fatalf("setSessionMCPServers() error = %v, want late-bridge refusal", err)
		}
		probe, err := http.NewRequestWithContext(testutil.Context(t), http.MethodPost, bridge.URL(), http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if response, err := http.DefaultClient.Do(probe); err == nil {
			_ = response.Body.Close()
			t.Fatalf("late bridge still serving: status %d", response.StatusCode)
		}
	})
}

const bridgedMCPHelperEnvKey = "COMPOZY_ACP_BRIDGED_MCP_HELPER"

// TestACPBridgedMCPHelperProcess is the stdio MCP server bridged above.
func TestACPBridgedMCPHelperProcess(t *testing.T) {
	if os.Getenv(bridgedMCPHelperEnvKey) != "1" {
		t.Skip("helper process only")
	}
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "bridged", Version: "1.0.0"}, nil)
	server.AddTool(&sdkmcp.Tool{Name: "bridged_ping", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return &sdkmcp.CallToolResult{}, nil
		})
	if err := server.Run(context.Background(), &sdkmcp.StdioTransport{}); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

type bearerRoundTripper struct{ value string }

func (b bearerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", b.value)
	return http.DefaultTransport.RoundTrip(clone)
}

func TestStartClassifiesSessionNewAuthRefusal(t *testing.T) {
	t.Parallel()

	t.Run("Should report a provider sign-in failure with login guidance", func(t *testing.T) {
		t.Parallel()

		driver := New()
		_, err := driver.Start(testutil.Context(t), StartOpts{
			AgentName:   "helper",
			Command:     helperCommand(t),
			Cwd:         t.TempDir(),
			Env:         helperEnv("new_session_auth_required", ""),
			Permissions: compozyconfig.PermissionModeApproveAll,
		})
		failure, ok := errors.AsType[*FailureError](err)
		if !ok || failure.Kind != store.FailureProviderAuth {
			t.Fatalf("Start() error = %v, want provider-auth failure", err)
		}
		item, ok := diagnostics.ItemFromError(err)
		if !ok || item.Code != diagcontract.CodeProviderNotAuthenticated ||
			!strings.Contains(item.Message, "compozy provider auth login helper") {
			t.Fatalf("Start() diagnostic = %#v, %t; want not-authenticated login guidance", item, ok)
		}
	})
}

func TestProviderSignInRequiredFailure(t *testing.T) {
	t.Parallel()

	t.Run("Should name the provider rather than the agent in login guidance", func(t *testing.T) {
		t.Parallel()

		cause := &acpsdk.RequestError{Code: -32000, Message: "Authentication required"}
		err := providerSignInRequiredFailure(StartOpts{ProviderName: "copilot", AgentName: "reviewer"}, cause)
		item, ok := diagnostics.ItemFromError(err)
		if !ok || !strings.Contains(item.Message, "compozy provider auth login copilot") {
			t.Fatalf("diagnostic = %#v, %t; want the provider login command", item, ok)
		}
	})
}

func TestStartResumeReturnsSentinelErrors(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		envScenario string
		wantErr     error
	}{
		"load session failure": {
			envScenario: "load_session_error",
			wantErr:     ErrLoadSessionFailed,
		},
		"agent missing load session support": {
			envScenario: "stream_updates",
			wantErr:     ErrAgentDoesNotSupportSession,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			driver := New()
			_, err := driver.Start(testutil.Context(t), StartOpts{
				AgentName:       "helper",
				Command:         helperCommand(t),
				Cwd:             t.TempDir(),
				Env:             helperEnv(tc.envScenario, ""),
				Permissions:     compozyconfig.PermissionModeApproveAll,
				ResumeSessionID: "sess-existing",
			})
			if err == nil {
				t.Fatalf("Start(%s) error = nil, want non-nil", tc.envScenario)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Start(%s) error = %v, want errors.Is(..., %v)", tc.envScenario, err, tc.wantErr)
			}
		})
	}
}

func TestStartIncludesAgentContextInLaunchErrors(t *testing.T) {
	t.Parallel()

	driver := New()
	_, err := driver.Start(testutil.Context(t), StartOpts{
		AgentName:   "missing-helper",
		Command:     "/definitely/missing-binary",
		Cwd:         t.TempDir(),
		Permissions: compozyconfig.PermissionModeApproveAll,
	})
	if err == nil {
		t.Fatal("Start() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), `start agent "missing-helper" subprocess "/definitely/missing-binary"`) {
		t.Fatalf("Start() error = %q, want agent and command context", err)
	}
}

func TestIsLoadSessionResourceMissing(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		err  error
		want bool
	}{
		"ShouldDetectResourceMissingRequestError": {
			err: fmt.Errorf(
				"%w: load session %q for %q: %w",
				ErrLoadSessionFailed,
				"sess-existing",
				"helper",
				&acpsdk.RequestError{
					Code:    requestErrorResourceNotFoundCode,
					Message: "Resource not found: sess-existing",
				},
			),
			want: true,
		},
		"ShouldRejectDifferentRequestError": {
			err: fmt.Errorf(
				"%w: load session %q for %q: %w",
				ErrLoadSessionFailed,
				"sess-existing",
				"helper",
				&acpsdk.RequestError{Code: -32603, Message: "Internal error"},
			),
			want: false,
		},
		"ShouldRejectNonLoadSessionError": {
			err:  errors.New("boom"),
			want: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := IsLoadSessionResourceMissing(tc.err); got != tc.want {
				t.Fatalf("IsLoadSessionResourceMissing() = %v, want %v", got, tc.want)
			}
		})
	}
}

// Invariant: only the provider's account/backend mismatch wording on a failed session/load is a
// permanent failure that may rotate to a fresh provider thread; other load failures stay retryable.
// Owner: ACP failure classification; canonical suite: client_start_contract_test.go.
func TestLoadSessionRequiresFreshThread(t *testing.T) {
	t.Parallel()

	loadFailure := func(reqErr *acpsdk.RequestError) error {
		return WrapFailure(store.FailureLoad, "ACP session/load failed", fmt.Errorf(
			"%w: load session %q for %q: %w", ErrLoadSessionFailed, "sess-existing", "helper", reqErr,
		))
	}
	mismatch := map[string]any{
		"details": "This chat uses openai, but your current provider is cliproxyapi. Switch to openai to continue.",
	}
	tests := []struct {
		name         string
		err          error
		wantMismatch bool
		wantFresh    bool
	}{
		{
			name: "Should classify the provider backend mismatch as permanent",
			err: loadFailure(
				&acpsdk.RequestError{Code: -32603, Message: "Internal error", Data: mustSDKJSON(t, mismatch)},
			),
			wantMismatch: true,
			wantFresh:    true,
		},
		{
			name: "Should keep a missing provider session on the fresh thread path",
			err: loadFailure(&acpsdk.RequestError{
				Code: requestErrorResourceNotFoundCode, Message: "Resource not found: sess-existing",
			}),
			wantFresh: true,
		},
		{
			name: "Should classify native Antigravity -32002 missing session on the fresh thread path",
			err: loadFailure(&acpsdk.RequestError{
				Code:    requestErrorResourceNotFoundCode,
				Message: "Session not found: 00000000-0000-4000-8000-000000000099",
			}),
			wantFresh: true,
		},
		{
			name: "Should keep an unrelated internal error containing session not found transient",
			err: loadFailure(&acpsdk.RequestError{
				Code: -32603, Message: "Internal error: session not found: auth cookie expired",
			}),
			wantFresh: false,
		},
		{
			name: "Should keep a -32002 non-session missing resource error transient",
			err: loadFailure(&acpsdk.RequestError{
				Code: requestErrorResourceNotFoundCode, Message: "Model not found: gemini-3.1-pro",
			}),
			wantFresh: false,
		},
		{
			name:      "Should keep an unsupported session load on the fresh thread path",
			err:       fmt.Errorf("%w: agent %q", ErrAgentDoesNotSupportSession, "helper"),
			wantFresh: true,
		},
		{
			name: "Should keep a generic internal load error transient",
			err:  loadFailure(&acpsdk.RequestError{Code: -32603, Message: "Internal error"}),
		},
		{
			name: "Should keep a load error that only names the current provider transient",
			err: loadFailure(&acpsdk.RequestError{
				Code:    -32603,
				Message: "Internal error",
				Data: mustSDKJSON(
					t,
					map[string]any{"details": "your current provider is cliproxyapi and it is overloaded"},
				),
			}),
		},
		{
			name: "Should classify the mismatch reason of the current Codex adapter as permanent",
			err: loadFailure(&acpsdk.RequestError{
				Code:    -32600,
				Message: "Invalid request: This chat uses model provider `openai` and cannot continue on `proxy`.",
				Data:    mustSDKJSON(t, map[string]any{"reason": "model_provider_mismatch"}),
			}),
			wantMismatch: true,
			wantFresh:    true,
		},
		{
			name: "Should classify a stored model provider that the user removed as permanent",
			err: loadFailure(&acpsdk.RequestError{
				Code:    -32600,
				Message: "Invalid request",
				Data:    mustSDKJSON(t, map[string]any{"reason": "model_provider_not_configured"}),
			}),
			wantMismatch: true,
			wantFresh:    true,
		},
		{
			name: "Should classify the mismatch sentence of the Codex app server as permanent",
			err: loadFailure(&acpsdk.RequestError{
				Code: -32603, Message: "Internal error", Data: mustSDKJSON(t, map[string]any{
					"details": "Cannot change this thread's model provider from `openai` to `proxy` on resume",
				}),
			}),
			wantMismatch: true,
			wantFresh:    true,
		},
		{
			name: "Should replace a Codex thread without a rollout",
			err: loadFailure(&acpsdk.RequestError{
				Code: -32603, Message: "Internal error",
				Data: mustSDKJSON(t, map[string]any{"details": "no rollout found for thread id sess-existing"}),
			}),
			wantFresh: true,
		},
		{
			name: "Should replace a Codex thread that the app server does not know",
			err: loadFailure(&acpsdk.RequestError{
				Code:    -32603,
				Message: "Internal error",
				Data:    mustSDKJSON(t, map[string]any{"details": "thread not loaded: sess-existing"}),
			}),
			wantFresh: true,
		},
		{
			name: "Should replace a Claude conversation that no longer exists",
			err: loadFailure(&acpsdk.RequestError{
				Code: -32603, Message: "Internal error",
				Data: mustSDKJSON(t, map[string]any{"details": "No conversation found with session ID: sess-existing"}),
			}),
			wantFresh: true,
		},
		{
			name: "Should keep a thread that another Codex client uses",
			err: loadFailure(&acpsdk.RequestError{
				Code: -32600, Message: "Invalid request: another client writes to this thread",
				Data: mustSDKJSON(t, map[string]any{"reason": "thread_active_writer"}),
			}),
		},
		{
			name: "Should ignore the mismatch wording outside a session load failure",
			err:  &acpsdk.RequestError{Code: -32603, Message: "Internal error", Data: mustSDKJSON(t, mismatch)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := IsLoadSessionProviderMismatch(tc.err); got != tc.wantMismatch {
				t.Fatalf("IsLoadSessionProviderMismatch() = %v, want %v", got, tc.wantMismatch)
			}
			if got := LoadSessionRequiresFreshThread(tc.err); got != tc.wantFresh {
				t.Fatalf("LoadSessionRequiresFreshThread() = %v, want %v", got, tc.wantFresh)
			}
		})
	}
}

// Invariant: only control deadlines and provider-reported deadline text on session/load or
// session/resume are transient load timeouts; caller cancellation and permanent refusals retain
// their existing classifications.
func TestLoadSessionTimeoutClassification(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		method       string
		requestErr   *acpsdk.RequestError
		cancelCaller bool
		wantTimeout  bool
		wantFresh    bool
	}{
		{
			name:   "Should classify provider context deadline text as transient",
			method: acpsdk.AgentMethodSessionLoad, requestErr: &acpsdk.RequestError{
				Code: -32603, Message: "Internal error", Data: mustSDKJSON(t, map[string]any{"error": "context deadline exceeded"}),
			},
			wantTimeout: true,
		},
		{
			name:   "Should classify provider deadline wording on session resume as transient",
			method: acpsdk.AgentMethodSessionResume, requestErr: &acpsdk.RequestError{
				Code: -32603, Message: "Deadline exceeded while reading session",
			},
			wantTimeout: true,
		},
		{
			name:   "Should keep permanent provider load failures unclassified",
			method: acpsdk.AgentMethodSessionLoad, requestErr: &acpsdk.RequestError{
				Code: -32603, Message: "The stored session cannot be loaded",
			},
		},
		{
			name:   "Should keep a provider mismatch permanent when the diagnostic also reports a deadline",
			method: acpsdk.AgentMethodSessionLoad, requestErr: &acpsdk.RequestError{
				Code: -32603, Message: "This chat uses openai, but your current provider is cliproxyapi.",
				Data: mustSDKJSON(t, map[string]any{"error": "context deadline exceeded"}),
			},
			wantFresh: true,
		},
		{
			name:   "Should keep a missing provider session permanent when the diagnostic also reports a deadline",
			method: acpsdk.AgentMethodSessionLoad, requestErr: &acpsdk.RequestError{
				Code: requestErrorResourceNotFoundCode, Message: "Resource not found: sess-existing",
				Data: mustSDKJSON(t, map[string]any{"error": "context deadline exceeded"}),
			},
			wantFresh: true,
		},
		{
			name:   "Should not reclassify a caller deadline",
			method: acpsdk.AgentMethodSessionLoad, requestErr: &acpsdk.RequestError{
				Code: -32603, Message: "context deadline exceeded",
			},
			cancelCaller: true,
		},
		{
			name:   "Should ignore provider deadline wording outside load or resume",
			method: acpsdk.AgentMethodSessionNew, requestErr: &acpsdk.RequestError{
				Code: -32603, Message: "context deadline exceeded",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			callerCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancelCaller {
				cancel()
			}
			classified := classifyLoadSessionTimeout(
				callerCtx,
				context.Background(),
				tc.method,
				tc.requestErr,
			)
			if got := errors.Is(classified, ErrLoadSessionTimeout); got != tc.wantTimeout {
				t.Fatalf("classified control timeout = %v, want %v; error = %v", got, tc.wantTimeout, classified)
			}
			loadErr := fmt.Errorf("%w: %w", ErrLoadSessionFailed, classified)
			if got := IsLoadSessionTimeout(loadErr); got != tc.wantTimeout {
				t.Fatalf("IsLoadSessionTimeout() = %v, want %v; error = %v", got, tc.wantTimeout, loadErr)
			}
			if got := LoadSessionRequiresFreshThread(loadErr); got != tc.wantFresh {
				t.Fatalf("LoadSessionRequiresFreshThread() = %v, want %v; error = %v", got, tc.wantFresh, loadErr)
			}
		})
	}

	t.Run("Should classify an internal control deadline while the caller remains live", func(t *testing.T) {
		t.Parallel()
		requestCtx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancel()
		classified := classifyLoadSessionTimeout(
			t.Context(), requestCtx, acpsdk.AgentMethodSessionLoad, errors.New("RPC stopped"),
		)
		if !IsLoadSessionTimeout(classified) {
			t.Fatalf("classified control error = %v, want a session load timeout", classified)
		}
	})
}

func TestCleanupFailedStartReturnsJoinedErrorWhenStopFails(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve start and cleanup failures", func(t *testing.T) {
		t.Parallel()

		driver := New()
		proc := &AgentProcess{done: make(chan struct{}), stderr: &lockedBuffer{}}
		stopErr := errors.New("stop failed")
		proc.setWaitError(stopErr)
		close(proc.done)

		startErr := fmt.Errorf(
			"%w: load session %q for %q: %w",
			ErrLoadSessionFailed,
			"sess-existing",
			"helper",
			errors.New("load failed"),
		)
		err := driver.cleanupFailedStart(proc, startErr)
		if !errors.Is(err, ErrStartCleanupFailed) {
			t.Fatalf("cleanupFailedStart() error = %v, want ErrStartCleanupFailed", err)
		}
		if !errors.Is(err, ErrLoadSessionFailed) {
			t.Fatalf("cleanupFailedStart() error = %v, want ErrLoadSessionFailed", err)
		}
		if !errors.Is(err, stopErr) {
			t.Fatalf("cleanupFailedStart() error = %v, want stopErr", err)
		}
	})
}

func TestCleanupFailedStartIncludesRedactedBoundedStderr(t *testing.T) {
	t.Parallel()

	t.Run("Should remove bare MCP credentials from adapter output even after teardown", func(t *testing.T) {
		t.Parallel()
		process := &AgentProcess{stderr: &lockedBuffer{}}
		servers := []acpsdk.McpServer{
			{Http: &acpsdk.McpServerHttpInline{
				Headers: []acpsdk.HttpHeader{{Name: "Authorization", Value: "Bearer session-secret-value"}},
			}},
			{Http: &acpsdk.McpServerHttpInline{
				Name: "user-http", Headers: []acpsdk.HttpHeader{{Name: "X-API-Key", Value: "remote-secret-value"}},
			}},
			{Stdio: &acpsdk.McpServerStdio{
				Name: "compozy-hosted-tools", Args: []string{"--bind-nonce", "launch-secret-value"},
			}},
		}
		if err := process.setSessionMCPServers(servers, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := process.stderr.Write(
			[]byte("failure: session-secret-value launch-secret-value remote-secret-value"),
		); err != nil {
			t.Fatal(err)
		}
		cause := fmt.Errorf("adapter echoed session-secret-value and launch-secret-value: %w", context.Canceled)
		safe := process.redactSessionMCPError(cause)
		if !errors.Is(safe, cause) || !errors.Is(safe, context.Canceled) ||
			safe.Error() != "adapter echoed [REDACTED] and [REDACTED]: context canceled" {
			t.Fatal("the returned error must hide both credentials and preserve its causes")
		}
		if err := process.closeMCPBridges(); err != nil {
			t.Fatal(err)
		}
		if got := process.Stderr(); got != "failure: [REDACTED] [REDACTED] [REDACTED]" {
			t.Fatal("stderr did not preserve the diagnostic and remove all credentials")
		}
	})

	t.Run("Should redact and bound startup stderr", func(t *testing.T) {
		t.Parallel()

		const secret = "hermes-cleanup-secret"
		process := &AgentProcess{done: make(chan struct{}), stderr: &lockedBuffer{}}
		if _, err := process.stderr.Write(
			[]byte("token=" + secret + " " + strings.Repeat("startup context ", 400)),
		); err != nil {
			t.Fatalf("stderr.Write() error = %v", err)
		}
		close(process.done)

		err := New().cleanupFailedStart(process, errors.New("session setup failed"))
		assertACPErrorContains(t, err, "stderr=")
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("cleanupFailedStart() leaked secret: %v", err)
		}
		// The cleanup stop may join its own verification error after the start error;
		// only the attached stderr segment (which carries no newline here) is bounded.
		stderrIndex := strings.Index(err.Error(), "stderr=")
		attached, _, _ := strings.Cut(err.Error()[stderrIndex+len("stderr="):], "\n")
		if got := len(attached); got > maxFailureSummaryBytes {
			t.Fatalf("attached stderr length = %d, want <= %d", got, maxFailureSummaryBytes)
		}
		if !strings.Contains(err.Error(), "startup context") {
			t.Fatalf("cleanupFailedStart() dropped startup stderr: %v", err)
		}
	})
}

func TestStartCapturesHermesModelStateAsTypedConfigOption(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		payload           string
		wantModel         string
		wantValues        []string
		wantOptionIDs     []string
		wantModelReadOnly bool
		wantReasoning     string
		wantBooleanID     string
		wantBooleanValue  bool
	}{
		{
			name:              "Should capture models from session new when config options omit a model",
			payload:           `{"sessionId":"sess-new","models":{"currentModelId":"openrouter:grok-4.6","availableModels":[{"modelId":"openrouter:grok-4.6","name":"Grok 4.6","description":"fast"},{"modelId":"openrouter:opus-5","name":"Opus 5"}]},"configOptions":[{"type":"select","id":"reasoning_effort","name":"Reasoning","currentValue":"high","options":[{"value":"high","name":"High"}]}]}`,
			wantModel:         "openrouter:grok-4.6",
			wantValues:        []string{"openrouter:grok-4.6", "openrouter:opus-5"},
			wantOptionIDs:     []string{"reasoning_effort", "model"},
			wantModelReadOnly: true,
			wantReasoning:     "high",
		},
		{
			name:              "Should capture models from session load when config options omit a model",
			payload:           `{"models":{"currentModelId":"anthropic:claude-opus-5","availableModels":[{"modelId":"anthropic:claude-opus-5","name":"Claude Opus 5"}]},"configOptions":[{"type":"boolean","id":"thinking","name":"Thinking","currentValue":true}]}`,
			wantModel:         "anthropic:claude-opus-5",
			wantValues:        []string{"anthropic:claude-opus-5"},
			wantOptionIDs:     []string{"thinking", "model"},
			wantModelReadOnly: true,
			wantBooleanID:     "thinking",
			wantBooleanValue:  true,
		},
		{
			name:             "Should preserve an advertised model config option over the session models state",
			payload:          `{"models":{"currentModelId":"hermes:extension-model","availableModels":[{"modelId":"hermes:extension-model","name":"Extension model"}]},"configOptions":[{"type":"select","id":"model","name":"Model","currentValue":"provider:configured-model","options":[{"value":"provider:configured-model","name":"Configured model"}]},{"type":"boolean","id":"thinking","name":"Thinking","currentValue":false}]}`,
			wantModel:        "provider:configured-model",
			wantValues:       []string{"provider:configured-model"},
			wantOptionIDs:    []string{"model", "thinking"},
			wantBooleanID:    "thinking",
			wantBooleanValue: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var response wireSessionSetupResponse
			if err := json.Unmarshal([]byte(tc.payload), &response); err != nil {
				t.Fatalf("json.Unmarshal() error = %v", err)
			}
			caps := captureSessionSetupCaps(Caps{}, response)

			if got, want := configOptionIDs(caps.ConfigOptions), tc.wantOptionIDs; !slices.Equal(got, want) {
				t.Fatalf("config option ids = %#v, want %#v", got, want)
			}
			model, ok := ModelConfigOption(caps.ConfigOptions)
			if !ok {
				t.Fatal("ModelConfigOption() ok = false, want true")
			}
			if model.CurrentValueID != tc.wantModel {
				t.Fatalf("model current value = %q, want %q", model.CurrentValueID, tc.wantModel)
			}
			if model.ReadOnly != tc.wantModelReadOnly {
				t.Fatalf("model read-only = %t, want %t", model.ReadOnly, tc.wantModelReadOnly)
			}
			values := make([]string, 0, len(model.Values))
			for _, value := range model.Values {
				values = append(values, value.Value)
			}
			if !slices.Equal(values, tc.wantValues) {
				t.Fatalf("model values = %#v, want %#v", values, tc.wantValues)
			}
			if tc.wantReasoning != "" {
				reasoning, ok := findConfigOptionByID(caps.ConfigOptions, "reasoning_effort")
				if !ok || reasoning.CurrentValueID != tc.wantReasoning {
					t.Fatalf("reasoning option = %#v, %v, want current %q", reasoning, ok, tc.wantReasoning)
				}
			}
			if tc.wantBooleanID != "" {
				boolean, ok := findConfigOptionByID(caps.ConfigOptions, tc.wantBooleanID)
				if !ok || boolean.CurrentBool == nil || *boolean.CurrentBool != tc.wantBooleanValue {
					t.Fatalf("boolean option = %#v, %v, want current %t", boolean, ok, tc.wantBooleanValue)
				}
			}
		})
	}
}

func configOptionIDs(options []SessionConfigOption) []string {
	ids := make([]string, 0, len(options))
	for _, option := range options {
		ids = append(ids, option.ID)
	}
	return ids
}

func TestHermesDiscoveryModelIsReadOnlyForModernACP(t *testing.T) {
	t.Parallel()

	t.Run("Should reject writes to the synthetic discovery model", func(t *testing.T) {
		t.Parallel()

		modelOption, ok := sessionModelConfigOption(&wireSessionModelState{
			CurrentModelID: "openrouter:grok-4.6",
			AvailableModels: []wireSessionModelInfo{
				{ModelID: "openrouter:grok-4.6", Name: "Grok 4.6"},
			},
		})
		if !ok {
			t.Fatal("sessionModelConfigOption() ok = false, want true")
		}
		if !modelOption.ReadOnly {
			t.Fatal("discovered model option read-only = false, want true")
		}

		process := &AgentProcess{
			conn: &acpsdk.Connection{},
			caps: Caps{ConfigOptions: []SessionConfigOption{modelOption}},
		}
		applied, err := New().applySessionModel(
			t.Context(),
			process,
			"openrouter:grok-4.6",
			false,
		)
		if applied {
			t.Fatal("applySessionModel() applied = true, want false for discovery-only model")
		}
		assertACPErrorContains(t, err, "session/set_model")
		if !errors.Is(err, errModelConfigOptionReadOnly) {
			t.Fatalf("applySessionModel() error = %v, want read-only diagnostic", err)
		}
	})
}

func TestAttachStderrRedactsAndBoundsSetupDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("Should redact secrets and bound setup diagnostics", func(t *testing.T) {
		t.Parallel()

		const secret = "super-secret-hermes-token"
		rawStderr := "token=" + secret + " " + strings.Repeat("startup context ", 400)
		err := attachStderr(errors.New("ACP initialize handshake failed"), rawStderr)
		assertACPErrorContains(t, err, "[REDACTED]")
		assertACPErrorContains(t, err, "stderr=")
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("attachStderr() leaked secret: %v", err)
		}
		stderrIndex := strings.Index(err.Error(), "stderr=")
		if got := len(err.Error()[stderrIndex+len("stderr="):]); got > maxFailureSummaryBytes {
			t.Fatalf("attached stderr length = %d, want <= %d", got, maxFailureSummaryBytes)
		}
	})
}

func assertACPErrorContains(t *testing.T, err error, fragment string) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want error containing %q", fragment)
	}
	if !strings.Contains(err.Error(), fragment) {
		t.Fatalf("error = %v, want fragment %q", err, fragment)
	}
}

func TestSteerCapabilityResolution(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		provider  string
		announced []string
		override  compozyconfig.SteerCapability
		want      compozyconfig.SteerCapability
	}{
		{
			name:     "Should fall back for an unproven provider binary",
			provider: "codex",
			want:     compozyconfig.SteerCapabilityNone,
		},
		{name: "Should fall back for an unknown provider", provider: "custom", want: compozyconfig.SteerCapabilityNone},
		{
			name:      "Should prefer the announced extension over an explicit none override",
			provider:  "codex",
			announced: []string{steerExtensionMethod},
			override:  compozyconfig.SteerCapabilityNone,
			want:      compozyconfig.SteerCapabilityExtension,
		},
		{
			name:     "Should use an explicit concurrent prompt override without an announcement",
			provider: "custom",
			override: compozyconfig.SteerCapabilityConcurrentPrompt,
			want:     compozyconfig.SteerCapabilityConcurrentPrompt,
		},
		{
			name:      "Should ignore unrelated extension announcements",
			provider:  "custom",
			announced: []string{"_session/other"},
			want:      compozyconfig.SteerCapabilityNone,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ResolveSteerCapability(tc.provider, tc.announced, tc.override); got != tc.want {
				t.Fatalf("ResolveSteerCapability() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStartCapturesSteerCapability(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		scenario string
		override compozyconfig.SteerCapability
		want     compozyconfig.SteerCapability
	}{
		{
			"Should capture the top-level steering announcement",
			"steering_capability",
			compozyconfig.SteerCapabilityNone,
			compozyconfig.SteerCapabilityExtension,
		},
		{
			"Should preserve an explicit override without an announcement",
			"initialize_contract",
			compozyconfig.SteerCapabilityConcurrentPrompt,
			compozyconfig.SteerCapabilityConcurrentPrompt,
		},
		{
			"Should not infer steering from ordinary prompt support",
			"initialize_contract",
			"",
			compozyconfig.SteerCapabilityNone,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			driver := New(WithProviderPreStarter(providers.NewPreStarter()))
			proc := startHelperProcess(t, driver, tc.scenario, "", StartOpts{
				ProviderName: "claude",
				ProviderConfig: &compozyconfig.ProviderConfig{
					SteerCapability: tc.override,
					AuthMode:        compozyconfig.ProviderAuthModeNone,
				},
			})
			defer stopProcess(t, driver, proc)
			if got := proc.CapsSnapshot().SteerCapability; got != tc.want {
				t.Fatalf("negotiated steering = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStartWithUnconfiguredAttempts(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, -1} {
		name := "Should launch when the driver attempt count is zero"
		if count < 0 {
			name = "Should launch when the driver attempt count is negative"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			launchErr := errors.New("launch rejected")
			launcher := &recordingLauncher{err: launchErr}
			driver := &Driver{startAttempts: count}
			proc, err := driver.Start(t.Context(), StartOpts{
				AgentName: "helper",
				Command:   helperCommand(t),
				Cwd:       t.TempDir(),
				Launcher:  launcher,
			})
			if proc != nil || !errors.Is(err, launchErr) {
				t.Fatalf("Start() = %v, %v, want launch failure", proc, err)
			}
			if _, launched := launcher.lastSpec(); !launched {
				t.Fatal("Start() never attempted process launch")
			}
		})
	}
}

func TestStartDisablesClaudeProviderInternalBackgroundWakes(t *testing.T) {
	t.Parallel()

	// The helper ignores trailing arguments; the adapter token is what classifies the bridge.
	claudeBridge := helperCommand(t) + " @agentclientprotocol/claude-agent-acp@latest"
	assertClaudeOptions := func(t *testing.T, method string, params map[string]json.RawMessage) {
		t.Helper()
		var meta struct {
			ClaudeCode struct {
				EmitRawSDKMessages []map[string]string `json:"emitRawSDKMessages"`
				Options            struct {
					DisallowedTools []string          `json:"disallowedTools"`
					Env             map[string]string `json:"env"`
					Settings        struct {
						Hooks struct {
							PreToolUse []struct {
								Matcher string `json:"matcher"`
								Hooks   []struct {
									Type    string `json:"type"`
									Command string `json:"command"`
								} `json:"hooks"`
							} `json:"PreToolUse"`
						} `json:"hooks"`
					} `json:"settings"`
				} `json:"options"`
			} `json:"claudeCode"`
		}
		if err := json.Unmarshal(params["_meta"], &meta); err != nil {
			t.Fatalf("%s _meta = %s, decode error = %v", method, params["_meta"], err)
		}
		options := meta.ClaudeCode.Options
		for _, tool := range []string{"Monitor", "ScheduleWakeup", "CronCreate"} {
			if !slices.Contains(options.DisallowedTools, tool) {
				t.Fatalf(
					"%s _meta.claudeCode.options.disallowedTools = %#v, want %s",
					method,
					options.DisallowedTools,
					tool,
				)
			}
		}
		// Background Agent subagents keep working: the bridge holds the prompt until they settle.
		if env := options.Env; env["CLAUDE_CODE_DISABLE_MCP_TASK_BACKGROUND"] != "1" ||
			env["CLAUDE_CODE_DISABLE_CRON"] != "1" || env["CLAUDE_CODE_DISABLE_BACKGROUND_TASKS"] != "" {
			t.Fatalf(
				"%s _meta.claudeCode.options.env = %#v, want MCP/cron backgrounding off and subagents on",
				method,
				env,
			)
		}
		hooks := options.Settings.Hooks.PreToolUse
		if len(hooks) != 2 || hooks[0].Matcher != "Bash|PowerShell" || len(hooks[0].Hooks) != 1 ||
			hooks[0].Hooks[0].Type != "command" ||
			!strings.Contains(hooks[0].Hooks[0].Command, "run_in_background") ||
			!strings.Contains(hooks[0].Hooks[0].Command, `"permissionDecision":"deny"`) {
			t.Fatalf("%s PreToolUse hooks = %#v, want shell background and subagent monitor guards", method, hooks)
		}
		if hooks[1].Matcher != "(^|.*__)compozy__monitor_create$" || len(hooks[1].Hooks) != 1 ||
			!strings.Contains(hooks[1].Hooks[0].Command, "__internal shell-wait-hook") {
			t.Fatalf("%s monitor guard = %#v", method, hooks[1])
		}
		// Only the four SDK task lifecycle messages are forwarded, never every raw SDK message.
		wantFilters := []map[string]string{
			{"type": "system", "subtype": "task_started"},
			{"type": "system", "subtype": "task_progress"},
			{"type": "system", "subtype": "task_updated"},
			{"type": "system", "subtype": "task_notification"},
		}
		if !slices.EqualFunc(meta.ClaudeCode.EmitRawSDKMessages, wantFilters, maps.Equal) {
			t.Fatalf("%s emitRawSDKMessages = %#v, want %#v", method, meta.ClaudeCode.EmitRawSDKMessages, wantFilters)
		}
	}

	t.Run("Should send Claude background-wake options on session/new", func(t *testing.T) {
		t.Parallel()
		captureFile := filepath.Join(t.TempDir(), "session-new.jsonl")
		proc := startHelperProcess(t, New(), "stream_updates", "", StartOpts{
			Command: claudeBridge,
			Env:     helperEnvWithCapture("stream_updates", "", captureFile),
		})
		defer stopProcess(t, New(), proc)
		assertClaudeOptions(t, "session/new", captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew))
		if !proc.claudeTasks.enabled.Load() {
			t.Fatal("Claude bridge process does not accept the task messages it requested")
		}
	})

	t.Run("Should send Claude background-wake options on session/load", func(t *testing.T) {
		t.Parallel()
		captureFile := filepath.Join(t.TempDir(), "session-load.jsonl")
		proc := startHelperProcess(t, New(), "load_session", "", StartOpts{
			Command:         claudeBridge,
			ResumeSessionID: "sess-existing",
			Env:             helperEnvWithCapture("load_session", "", captureFile),
		})
		defer stopProcess(t, New(), proc)
		assertClaudeOptions(t, "session/load", captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionLoad))
	})

	t.Run("Should send Claude options and task filters on session/resume", func(t *testing.T) {
		t.Parallel()
		captureFile := filepath.Join(t.TempDir(), "session-resume.jsonl")
		proc := startHelperProcess(t, New(), "resume_session", "", StartOpts{
			Command:         claudeBridge,
			ResumeSessionID: "sess-existing",
			Env:             helperEnvWithCapture("resume_session", "", captureFile),
		})
		defer stopProcess(t, New(), proc)
		assertClaudeOptions(t, "session/resume", captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionResume))
	})

	t.Run("Should launch an input-only child without the operator's Claude Code environment", func(t *testing.T) {
		t.Parallel()
		captureFile := filepath.Join(t.TempDir(), "session-new.jsonl")
		proc := startHelperProcess(t, New(), "stream_updates", "", StartOpts{
			Command:   claudeBridge,
			InputOnly: true,
			Env:       helperEnvWithCapture("stream_updates", "", captureFile),
		})
		defer stopProcess(t, New(), proc)
		params := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew)
		var meta struct {
			SystemPrompt string `json:"systemPrompt"`
			ClaudeCode   struct {
				Options struct {
					Tools           *[]string         `json:"tools"`
					StrictMCPConfig bool              `json:"strictMcpConfig"`
					Plugins         *[]any            `json:"plugins"`
					Skills          *[]string         `json:"skills"`
					Env             map[string]string `json:"env"`
					Settings        struct {
						DisableAllHooks bool `json:"disableAllHooks"`
					} `json:"settings"`
				} `json:"options"`
			} `json:"claudeCode"`
		}
		if err := json.Unmarshal(params["_meta"], &meta); err != nil {
			t.Fatalf("session/new _meta = %s, decode error = %v", params["_meta"], err)
		}
		options := meta.ClaudeCode.Options
		if options.Tools == nil || len(*options.Tools) != 0 || !options.StrictMCPConfig ||
			options.Plugins == nil || len(*options.Plugins) != 0 || options.Skills == nil ||
			len(*options.Skills) != 0 || !options.Settings.DisableAllHooks {
			t.Fatalf("input-only options = %+v, want no tools, strict MCP, no plugins or skills, hooks off", options)
		}
		for _, key := range []string{"CLAUDE_CODE_DISABLE_AUTO_MEMORY", "CLAUDE_CODE_DISABLE_CLAUDE_MDS"} {
			if options.Env[key] != "1" {
				t.Fatalf("input-only env %s = %q, want 1", key, options.Env[key])
			}
		}
		if options.Env["ENABLE_CLAUDEAI_MCP_SERVERS"] != "false" {
			t.Fatalf("input-only env = %#v, want claude.ai MCP connectors off", options.Env)
		}
		if meta.SystemPrompt != claudeInputOnlySystemPrompt {
			t.Fatalf("input-only systemPrompt = %q, want the text-only override %q",
				meta.SystemPrompt, claudeInputOnlySystemPrompt)
		}
		if mcpServers := string(params["mcpServers"]); mcpServers != "[]" {
			t.Fatalf("input-only mcpServers = %s, want []", mcpServers)
		}
	})

	t.Run("Should give Windows a PowerShell hook that does not need Git Bash", func(t *testing.T) {
		t.Parallel()
		hook := claudeBackgroundShellDenyHook("windows")
		command, _ := hook["command"].(string)
		if hook["shell"] != "powershell" || !strings.Contains(command, "[Console]::In.ReadToEnd()") ||
			!strings.Contains(command, `"permissionDecision":"deny"`) {
			t.Fatalf("windows hook = %#v, want a PowerShell deny hook", hook)
		}
		if _, ok := claudeBackgroundShellDenyHook("darwin")["shell"]; ok {
			t.Fatal("POSIX hook must use the default shell")
		}
	})

	t.Run("Should add the shell-wait guard only when the session can redirect", func(t *testing.T) {
		t.Parallel()
		if got := claudePreToolUseHooks(StartOpts{}); len(got) != 1 {
			t.Fatalf("unguarded hooks = %#v, want only the background deny", got)
		}
		hooks := claudePreToolUseHooks(StartOpts{ShellWaitGuard: true})
		if len(hooks) != 2 {
			t.Fatalf("guarded hooks = %#v, want the background deny and the wait guard", hooks)
		}
		guard, ok := hooks[1].(map[string]any)
		if !ok || !strings.Contains(guard["command"].(string), "__internal shell-wait-hook") {
			t.Fatalf("guard hook = %#v, want the hidden compozy verb", hooks[1])
		}
		if meta := claudeCodeSessionMeta(StartOpts{
			Command: claudeBridge, InputOnly: true, ShellWaitGuard: true,
		}); strings.Contains(fmt.Sprint(meta), "shell-wait-hook") {
			t.Fatalf("input-only meta = %#v, want no hooks", meta)
		}
	})

	t.Run("Should give Windows a shell-wait hook that does not need Git Bash", func(t *testing.T) {
		t.Parallel()
		hook := claudeShellWaitDenyHook("windows")
		command, _ := hook["command"].(string)
		if hook["shell"] != "powershell" || !strings.Contains(command, "[Console]::In.ReadToEnd()") ||
			!strings.Contains(command, "$env:COMPOZY_BIN") {
			t.Fatalf("windows hook = %#v, want a PowerShell hook calling the daemon binary", hook)
		}
	})

	t.Run("Should run the POSIX shell-wait hook cheaply and fail open", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("POSIX hook")
		}
		dir := t.TempDir()
		marker := filepath.Join(dir, "called")
		compozy := filepath.Join(dir, "compozy")
		script := "#!/bin/sh\ncat > '" + marker + "'\nprintf 'decision'\n"
		if err := os.WriteFile(compozy, []byte(script), 0o700); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		command, _ := claudeShellWaitDenyHook(runtime.GOOS)["command"].(string)
		run := func(bin string, input string) string {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", command)
			cmd.Env = []string{"COMPOZY_BIN=" + bin, "PATH=/usr/bin:/bin"}
			cmd.Stdin = strings.NewReader(input)
			output, err := cmd.Output()
			if err != nil {
				t.Fatalf("hook error = %v, want exit 0", err)
			}
			return string(output)
		}

		if output := run(compozy, `{"tool_input":{"command":"git status"}}`); output != "" {
			t.Fatalf("output = %q, want silence", output)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("binary ran for a command with no wait words: %v", err)
		}
		input := `{"tool_input":{"command":"echo \"sleep\" 'x' \\n"}}`
		if output := run(compozy, input); output != "decision" {
			t.Fatalf("output = %q, want the binary's decision", output)
		}
		forwarded, err := os.ReadFile(marker)
		if err != nil || string(forwarded) != input {
			t.Fatalf("forwarded = %q, %v, want %q", forwarded, err, input)
		}
		if output := run(filepath.Join(dir, "missing"), `{"tool_input":{"command":"sleep 60"}}`); output != "" {
			t.Fatalf("missing binary output = %q, want silence", output)
		}
	})

	t.Run("Should keep other providers' session/new payload free of Claude options", func(t *testing.T) {
		t.Parallel()
		captureFile := filepath.Join(t.TempDir(), "session-new.jsonl")
		proc := startHelperProcess(t, New(), "stream_updates", "", StartOpts{
			Command: helperCommand(t) + " @agentclientprotocol/codex-acp@latest",
			Env:     helperEnvWithCapture("stream_updates", "", captureFile),
		})
		defer stopProcess(t, New(), proc)
		if meta, exists := captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionNew)["_meta"]; exists {
			t.Fatalf("session/new _meta = %#v, want absent for codex-acp", meta)
		}
		if proc.claudeTasks.enabled.Load() {
			t.Fatal("non-Claude process accepts Claude task messages")
		}
	})
}

func TestStartFinalizesRuntimeGuidance(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver finalized guidance on the first prompt", func(t *testing.T) {
		t.Parallel()
		driver := New()
		proc := startHelperProcess(t, driver, "initialize_contract", "", StartOpts{
			SystemPrompt: "unconfirmed tools",
			FinalizeStartup: func(context.Context) (string, StartupManifest, error) {
				return "confirmed runtime guidance", OpaqueStartupManifest("confirmed runtime guidance", false), nil
			},
		})
		defer stopProcess(t, driver, proc)
		text, included, _, _ := proc.nextPromptText("hello", PromptRequest{Message: "hello"})
		if !included || strings.Contains(text, "unconfirmed tools") ||
			!strings.Contains(text, "confirmed runtime guidance") {
			t.Fatalf("first prompt = %q", text)
		}
		proc.systemPromptMu.Lock()
		manifest := CloneStartupManifest(proc.startupManifest)
		proc.systemPromptMu.Unlock()
		if len(manifest.Spans) != 1 || manifest.Spans[0].Key != "system_prompt" ||
			manifest.Spans[0].Bytes != int64(len("confirmed runtime guidance")) {
			t.Fatalf("finalized manifest = %#v", manifest)
		}
	})
}

func TestTriageStartup(t *testing.T) {
	// Invariant: triage negotiates a verified read-only mode for the effective runtime provider.
	// Owner: ACP startup negotiation; canonical suite: TestTriageStartup.
	for _, tc := range []struct {
		name, provider, runtimeProvider, scenario string
		allowed                                   bool
	}{
		{"Should select the verified Claude planning mode", "claude", "", "mode_mapping", true},
		{"Should select the Claude overlay planning mode", "claude-secondary", "claude", "mode_mapping", true},
		{"Should confirm the Claude overlay config-only planning mode", "claude-secondary", "claude", "triage_config_mode", true},
		{"Should confirm a config-only planning mode", "opencode", "", "triage_config_mode", true},
		{"Should confirm the OpenCode overlay planning mode", "opencode-secondary", "opencode", "triage_config_mode", true},
		{"Should reject an unverified Kimi planning mode", "kimi-cli", "", "triage_config_mode", false},
		{"Should reject an unsupported overlay runtime", "claude-secondary", "kimi-cli", "triage_config_mode", false},
		{"Should reject a Claude name backed by an unsupported runtime", "claude", "kimi-cli", "triage_config_mode", false},
		{"Should reject an overlay without a runtime provider", "claude-secondary", "", "triage_config_mode", false},
		{"Should reject an unconfirmed planning mode", "opencode", "", "triage_config_unconfirmed", false},
		{"Should reject an unconfirmed Claude overlay planning mode", "claude-secondary", "claude", "triage_config_unconfirmed", false},
		{"Should reject an unknown providers planning mode", "unknown", "", "triage_config_mode", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			driver := New(WithProviderPreStarter(providers.NewPreStarter()))
			captureFile := filepath.Join(t.TempDir(), "triage-mode.jsonl")
			process, err := driver.Start(t.Context(), StartOpts{
				ProviderConfig: &compozyconfig.ProviderConfig{
					AuthMode:        compozyconfig.ProviderAuthModeNone,
					RuntimeProvider: tc.runtimeProvider,
				},
				AgentName:    "helper",
				ProviderName: tc.provider,
				Command:      helperCommand(t),
				Cwd:          t.TempDir(),
				Env: helperEnvWithCapture(
					tc.scenario,
					"",
					captureFile,
				),
				PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
				Permissions:      compozyconfig.PermissionModeApproveAll,
			})
			if process != nil {
				defer stopProcess(t, driver, process)
			}
			if (err == nil) != tc.allowed {
				t.Fatalf("triage startup: %v", err)
			}
			if !tc.allowed && tc.scenario != "triage_config_unconfirmed" && !errors.Is(err, ErrTriageUnsupported) {
				t.Fatalf("startup error=%v, want triage_unsupported", err)
			}
			if tc.scenario == "triage_config_unconfirmed" && !errors.Is(err, errConfigOptionUnconfirmed) {
				t.Fatalf("startup error=%v, want unconfirmed mode rejection", err)
			}
			if tc.allowed && process.permissions.mode != compozyconfig.PermissionModeApproveReads {
				t.Fatalf("triage permissions = %s, want approve-reads", process.permissions.mode)
			}
			if tc.allowed && tc.scenario == "mode_mapping" {
				request := decodeCapturedSetSessionModeRequest(
					t, captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode),
				)
				if request.SessionID != "sess-new" || request.ModeID != "plan" {
					t.Fatalf("set_mode = %+v, want sess-new plan", request)
				}
			}
			if tc.allowed && tc.scenario == "triage_config_mode" || tc.scenario == "triage_config_unconfirmed" {
				request := decodeCapturedSetSessionConfigOptionRequest(
					t, captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
				)
				if request.ConfigID != "mode" || request.Value != "plan" {
					t.Fatalf("set_config_option = %+v, want mode=plan", request)
				}
			}
			if tc.allowed && tc.scenario == "triage_config_mode" {
				option, ok := findSelectConfigOption(process.CapsSnapshot().ConfigOptions, "mode")
				if !ok || option.CurrentValueID != "plan" {
					t.Fatalf("confirmed mode = %+v", option)
				}
			}
		})
	}
	t.Run("Should reject a provider without an explicit read only mode", func(t *testing.T) {
		t.Parallel()
		driver := New(WithProviderPreStarter(providers.NewPreStarter()))
		process, err := driver.Start(t.Context(), StartOpts{
			ProviderConfig: &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNone},
			AgentName:      "helper",
			ProviderName:   "helper",
			Command:        helperCommand(t),
			Cwd:            t.TempDir(),
			Env: helperEnv(
				"mode_mapping",
				"",
			),
			PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
			Permissions:      compozyconfig.PermissionModeApproveAll,
		})
		if process != nil {
			stopProcess(t, driver, process)
		}
		if !errors.Is(err, ErrTriageUnsupported) {
			t.Fatalf("startup error=%v, want triage_unsupported", err)
		}
	})
}

func TestSessionModeTransport(t *testing.T) {
	t.Parallel()
	gateway := toolExecutionGatewayFunc(
		func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
			return req, nil
		},
	)
	assertModeConfigOption := func(t *testing.T, captureFile, want string) {
		t.Helper()
		request := decodeCapturedSetSessionConfigOptionRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption),
		)
		if request.ConfigID != "mode" || request.Value != want {
			t.Fatalf("set_config_option = %+v, want mode=%s", request, want)
		}
	}

	t.Run("Should send session/set_mode for a mode advertised as session mode and config option", func(t *testing.T) {
		t.Parallel()
		driver := New()
		captureFile := filepath.Join(t.TempDir(), "mode-dual.jsonl")
		proc := startHelperProcess(t, driver, "cursor_mode_mapping", "", StartOpts{
			Env:         helperEnvWithCapture("cursor_mode_mapping", "", captureFile),
			ToolGateway: gateway,
		})
		defer stopProcess(t, driver, proc)

		request := decodeCapturedSetSessionModeRequest(
			t,
			captureRequestParams(t, captureFile, acpsdk.AgentMethodSessionSetMode),
		)
		if request.SessionID != "sess-new" || request.ModeID != "agent" {
			t.Fatalf("set_mode = %+v, want sess-new agent", request)
		}
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetConfigOption) {
			t.Fatal("set_config_option was sent for an advertised session mode")
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "mode", "agent", "agent", "plan", "ask")
	})

	t.Run("Should send session/set_config_option for a mode only in config options", func(t *testing.T) {
		t.Parallel()
		driver := New()
		captureFile := filepath.Join(t.TempDir(), "mode-config-only.jsonl")
		proc := startHelperProcess(t, driver, "cursor_mode_config_only", "", StartOpts{
			Env:         helperEnvWithCapture("cursor_mode_config_only", "", captureFile),
			ToolGateway: gateway,
		})
		defer stopProcess(t, driver, proc)

		assertModeConfigOption(t, captureFile, "agent")
		if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetMode) {
			t.Fatal("set_mode was sent for a mode the provider does not advertise as a session mode")
		}
		assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "mode", "agent", "agent", "plan", "ask")
	})

	t.Run(
		"Should keep the config option transport for triage even when the mode is a session mode",
		func(t *testing.T) {
			t.Parallel()
			driver := New(WithProviderPreStarter(providers.NewPreStarter()))
			captureFile := filepath.Join(t.TempDir(), "mode-triage-dual.jsonl")
			proc, err := driver.Start(t.Context(), StartOpts{
				ProviderConfig:   &compozyconfig.ProviderConfig{AuthMode: compozyconfig.ProviderAuthModeNone},
				AgentName:        "helper",
				ProviderName:     "opencode",
				Command:          helperCommand(t),
				Cwd:              t.TempDir(),
				Env:              helperEnvWithCapture("triage_dual_mode", "", captureFile),
				PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
				Permissions:      compozyconfig.PermissionModeApproveAll,
			})
			if err != nil {
				t.Fatalf("triage startup: %v", err)
			}
			defer stopProcess(t, driver, proc)

			assertModeConfigOption(t, captureFile, "plan")
			if captureMethodExists(t, captureFile, acpsdk.AgentMethodSessionSetMode) {
				t.Fatal("set_mode was sent for triage")
			}
			assertConfigOption(t, proc.CapsSnapshot().ConfigOptions, "mode", "plan", "default", "plan")
		},
	)
}

func TestPermissionLevelModeSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		provider string
		reviewer string
		level    compozyconfig.PermissionMode
		modes    []string
		want     string
	}{
		{"Should reject mixed case bypass reviewer", "claude", "BYPASSPERMISSIONS", compozyconfig.PermissionModeAuto, []string{"bypassPermissions", "acceptEdits"}, "acceptEdits"},
		{"Should reject mixed case full access advertisement", "custom", "full-access", compozyconfig.PermissionModeAuto, []string{"FULL-ACCESS", "acceptEdits"}, "acceptEdits"},
		{"Should select mixed case Claude auto", "Claude", "AUTO", compozyconfig.PermissionModeAuto, []string{"Auto", "acceptEdits"}, "Auto"},
		{"Should select Claude reviewer", "claude", "auto", compozyconfig.PermissionModeAuto, []string{"auto", "acceptEdits", "default"}, "auto"},
		{"Should select Codex reviewer", "codex", "agent", compozyconfig.PermissionModeAuto, []string{"agent", "workspace-write", "default"}, "agent"},
		{"Should fall back when reviewer is unadvertised", "custom", "smart", compozyconfig.PermissionModeAuto, []string{"auto", "acceptEdits", "default"}, "acceptEdits"},
		{"Should never infer an undeclared reviewer", "custom", "", compozyconfig.PermissionModeAuto, []string{"auto", "workspace-write", "default"}, "workspace-write"},
		{"Should reject an unrestricted reviewer", "custom", "auto", compozyconfig.PermissionModeAuto, []string{"auto", "acceptEdits"}, "acceptEdits"},
		{"Should select Claude edit mode", "claude", "auto", compozyconfig.PermissionModeApproveEdits, []string{"auto", "acceptEdits", "default"}, "acceptEdits"},
		{"Should select Codex sandbox edits", "codex", "agent", compozyconfig.PermissionModeApproveEdits, []string{"agent", "workspace-write", "default"}, "workspace-write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, gateway := range []bool{false, true} {
				got := preferredSessionMode(tc.modes, tc.level, gateway, tc.provider, tc.reviewer)
				if got != tc.want {
					t.Fatalf("gateway=%v mode=%q, want %q", gateway, got, tc.want)
				}
			}
		})
	}
}

// Invariant: the native Antigravity CLI executes its own tools without host
// permission requests, so any policy that must approve or deny a tool is
// unenforceable and the start fails before a process exists. Advertised modes,
// including plan, and the tool gateway cannot change that. Owner: ACP startup
// policy boundary for US-003.
func TestStartNativeAgyRefusesUnenforceablePolicies(t *testing.T) {
	t.Parallel()
	gateway := toolExecutionGatewayFunc(
		func(_ context.Context, req ToolExecutionRequest) (ToolExecutionRequest, error) {
			return req, nil
		},
	)

	for _, tc := range []struct {
		name        string
		provider    string
		command     string
		permissions compozyconfig.PermissionMode
		gateway     bool
		options     []SessionConfigOptionSelection
		rules       []compozyconfig.PermissionRule
	}{
		{name: "Should refuse deny-all", permissions: compozyconfig.PermissionModeDenyAll},
		{
			name: "Should refuse a deny rule under approve-all", permissions: compozyconfig.PermissionModeApproveAll,
			rules: []compozyconfig.PermissionRule{{Kind: "execute", Decision: "deny"}},
		},
		{
			name:        "Should refuse a deny rule beside allow rules under approve-all",
			permissions: compozyconfig.PermissionModeApproveAll,
			rules: []compozyconfig.PermissionRule{
				{Kind: "read", Decision: "allow"},
				{Kind: "edit", Decision: "deny"},
			},
		},
		{name: "Should refuse deny-all with a tool gateway", permissions: compozyconfig.PermissionModeDenyAll, gateway: true},
		{name: "Should refuse approve-reads", permissions: compozyconfig.PermissionModeApproveReads},
		{name: "Should refuse approve-reads with a tool gateway", permissions: compozyconfig.PermissionModeApproveReads, gateway: true},
		{
			name:        "Should refuse approve-reads with an explicit plan option",
			permissions: compozyconfig.PermissionModeApproveReads,
			options:     []SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}},
		},
		{name: "Should refuse approve-edits", permissions: compozyconfig.PermissionModeApproveEdits},
		{name: "Should refuse approve-edits with a tool gateway", permissions: compozyconfig.PermissionModeApproveEdits, gateway: true},
		{name: "Should refuse auto", permissions: compozyconfig.PermissionModeAuto},
		{name: "Should refuse auto with a tool gateway", permissions: compozyconfig.PermissionModeAuto, gateway: true},
		{
			name: "Should refuse the native CLI under a custom provider label", provider: "custom",
			permissions: compozyconfig.PermissionModeApproveReads,
		},
		{
			name: "Should refuse native CLI with leading flags under approve-reads", command: "agy --sandbox acp",
			permissions: compozyconfig.PermissionModeApproveReads,
		},
		{
			name: "Should refuse native CLI with leading flags under deny-all", command: "agy --flag=value acp",
			permissions: compozyconfig.PermissionModeDenyAll,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			driver := New()
			captureFile := filepath.Join(t.TempDir(), "native-policy.jsonl")
			var gatewayOpt ToolExecutionGateway
			if tc.gateway {
				gatewayOpt = gateway
			}
			provider := tc.provider
			if provider == "" {
				provider = "agy"
			}
			command := tc.command
			if command == "" {
				command = "agy acp"
			}
			proc, err := driver.Start(t.Context(), StartOpts{
				AgentName:        "helper",
				ProviderName:     provider,
				Command:          command,
				Cwd:              t.TempDir(),
				Env:              helperEnvWithCapture("agy_native_modes", "", captureFile),
				Permissions:      tc.permissions,
				ACPOptions:       tc.options,
				ToolGateway:      gatewayOpt,
				PermissionPolicy: &StartPermissionPolicy{Rules: tc.rules},
			})
			if proc != nil {
				t.Fatalf("Start() process = %+v, want no process for an unenforceable policy", proc)
			}
			if !errors.Is(err, ErrNativeAgyToolPolicyUnsupported) ||
				!strings.Contains(err.Error(), "cannot be enforced") {
				t.Fatalf("Start() error = %v, want the native Antigravity policy refusal", err)
			}
			if _, statErr := os.Stat(captureFile); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("capture file exists (%v), want no prompt or tool call emitted", statErr)
			}
		})
	}
}

// Invariant: approve-all keeps the native CLI usable, promptless inspection and
// authentication stay allowed, and an authored standalone or custom Antigravity
// ACP command keeps its previous policy behavior. Owner: ACP startup policy
// boundary for US-003.
func TestNativeAgyPolicyGateAllowsSupportedStarts(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		command     string
		permissions compozyconfig.PermissionMode
		inspection  bool
		rules       []compozyconfig.PermissionRule
	}{
		{
			name: "Should allow approve-all for the native CLI", command: "agy acp",
			permissions: compozyconfig.PermissionModeApproveAll,
		},
		{
			name: "Should allow approve-all with allow-only rules for the native CLI", command: "agy acp",
			permissions: compozyconfig.PermissionModeApproveAll,
			rules:       []compozyconfig.PermissionRule{{Kind: "execute", Decision: "allow"}},
		},
		{
			name: "Should allow promptless inspection for the native CLI", command: "agy acp",
			permissions: compozyconfig.PermissionModeApproveReads, inspection: true,
		},
		{
			name: "Should keep a standalone Antigravity ACP server command", command: "agy_acp_server.par",
			permissions: compozyconfig.PermissionModeApproveReads,
		},
		{
			name: "Should keep a custom Antigravity wrapper command", command: "/opt/agy-wrapper acp",
			permissions: compozyconfig.PermissionModeDenyAll,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opts := StartOpts{
				AgentName:        "helper",
				Command:          tc.command,
				Cwd:              t.TempDir(),
				Permissions:      tc.permissions,
				Inspection:       tc.inspection,
				PermissionPolicy: &StartPermissionPolicy{Rules: tc.rules},
			}
			if _, err := normalizeStartOpts(opts); err != nil {
				t.Fatalf("normalizeStartOpts() error = %v, want an allowed start", err)
			}
			if err := opts.Validate(); err != nil {
				t.Fatalf("Validate() error = %v, want an allowed start", err)
			}
		})
	}
}

func TestCheckInHostedStartup(t *testing.T) {
	t.Run("Should retain only the daemon hosted server when enabled [UT-021]", func(t *testing.T) {
		t.Parallel()
		for _, enabled := range []bool{false, true} {
			opts := StartOpts{
				ProviderName:     "codex",
				CheckInTools:     enabled,
				Command:          "npx -y @agentclientprotocol/codex-acp@latest",
				PermissionPolicy: &StartPermissionPolicy{ExecutionPolicy: ExecutionPolicyTriage},
				MCPServers: []compozyconfig.MCPServer{
					{Name: "raw", Command: "raw"},
					{Name: "compozy-hosted-tools", Command: "compozy", Args: []string{"--bind-nonce", "nonce"}},
				},
			}
			normalized, err := constrainTriageStart(opts)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if enabled {
				want = 1
			}
			if len(normalized.MCPServers) != want {
				t.Fatalf("enabled=%v servers=%+v", enabled, normalized.MCPServers)
			}
			process := &AgentProcess{}
			process.setHostedToolIdentity(normalized)
			if process.hostedToolIdentitySnapshot().launched != enabled {
				t.Fatalf("hosted identity enabled=%v", enabled)
			}
			if len(opts.MCPServers) != 2 || opts.MCPServers[0].Name != "raw" {
				t.Fatal("start constraint mutated caller slice")
			}
		}
	})
}

func TestClaudeAutoCompactWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, scenario, method, resume string }{
		{"new", "stream_updates", acpsdk.AgentMethodSessionNew, ""},
		{"load", "load_session", acpsdk.AgentMethodSessionLoad, "sess-existing"},
		{"resume", "resume_session", acpsdk.AgentMethodSessionResume, "sess-existing"},
	} {
		for _, configured := range []bool{false, true} {
			t.Run(
				fmt.Sprintf("Should preserve compact window configuration on %s configured %t", tc.name, configured),
				func(t *testing.T) {
					t.Parallel()
					capture := filepath.Join(t.TempDir(), "request.jsonl")
					opts := StartOpts{
						Command:         helperCommand(t) + " @agentclientprotocol/claude-agent-acp@latest",
						ResumeSessionID: tc.resume,
						Env:             helperEnvWithCapture(tc.scenario, "", capture),
					}
					if configured {
						opts.ProviderConfig = &compozyconfig.ProviderConfig{AutoCompactWindow: new(200000)}
					}
					proc := startHelperProcess(t, New(), tc.scenario, "", opts)
					defer stopProcess(t, New(), proc)
					params := captureRequestParams(t, capture, tc.method)
					var meta struct {
						ClaudeCode struct {
							Options struct {
								Env map[string]string `json:"env"`
							} `json:"options"`
						} `json:"claudeCode"`
					}
					if err := json.Unmarshal(params["_meta"], &meta); err != nil {
						t.Fatal(err)
					}
					got, present := meta.ClaudeCode.Options.Env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]
					if present != configured || configured && got != "200000" {
						t.Fatalf("window = %q, present = %t", got, present)
					}
				},
			)
		}
	}
}

func TestClaudeLeanEnvironment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, scenario, method, resume string }{
		{"new", "stream_updates", acpsdk.AgentMethodSessionNew, ""},
		{"load", "load_session", acpsdk.AgentMethodSessionLoad, "sess-existing"},
		{"resume", "resume_session", acpsdk.AgentMethodSessionResume, "sess-existing"},
	} {
		for _, enabled := range []bool{false, true} {
			t.Run(
				fmt.Sprintf(
					"Should preserve repository instructions and managed tools on %s lean %t",
					tc.name,
					enabled,
				),
				func(t *testing.T) {
					t.Parallel()
					capture := filepath.Join(t.TempDir(), "request.jsonl")
					opts := StartOpts{
						Command:         helperCommand(t) + " @agentclientprotocol/claude-agent-acp@latest",
						ResumeSessionID: tc.resume,
						Env:             helperEnvWithCapture(tc.scenario, "", capture),
						LeanEnvironment: enabled,
					}
					driver := New()
					proc := startHelperProcess(t, driver, tc.scenario, "", opts)
					defer stopProcess(t, driver, proc)
					params := captureRequestParams(t, capture, tc.method)
					var meta struct {
						ClaudeCode struct {
							Options struct {
								StrictMCP bool              `json:"strictMcpConfig"`
								Env       map[string]string `json:"env"`
								Tools     *[]string         `json:"tools"`
								Skills    *[]string         `json:"skills"`
							} `json:"options"`
						} `json:"claudeCode"`
					}
					if err := json.Unmarshal(params["_meta"], &meta); err != nil {
						t.Fatal(err)
					}
					got := meta.ClaudeCode.Options
					if got.StrictMCP != enabled || (got.Env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] == "1") != enabled ||
						(got.Env["ENABLE_CLAUDEAI_MCP_SERVERS"] == "false") != enabled {
						t.Fatalf("options = %+v", got)
					}
					if got.Env["CLAUDE_CODE_DISABLE_CLAUDE_MDS"] != "" || got.Tools != nil || got.Skills != nil {
						t.Fatal("lean environment removed coding instructions or tools")
					}
				},
			)
		}
	}
	t.Run("Should isolate provider MCP without turning off auto-memory", func(t *testing.T) {
		t.Parallel()
		meta, ok := claudeCodeSessionMeta(StartOpts{
			Command: "npx -y @agentclientprotocol/claude-agent-acp@latest", IsolateProviderMCP: true,
		}).(map[string]any)
		if !ok {
			t.Fatal("Claude session meta missing")
		}
		options := meta["claudeCode"].(map[string]any)["options"].(map[string]any)
		env := options["env"].(map[string]string)
		if options["strictMcpConfig"] != true || env["ENABLE_CLAUDEAI_MCP_SERVERS"] != "false" {
			t.Fatalf("provider MCP not isolated: %+v", options)
		}
		if _, disabled := env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"]; disabled {
			t.Fatal("provider MCP isolation turned off auto-memory")
		}
	})
	t.Run("Should leave other provider environments unchanged", func(t *testing.T) {
		t.Parallel()
		if claudeCodeSessionMeta(
			StartOpts{Command: "codex-acp", LeanEnvironment: true, IsolateProviderMCP: true},
		) != nil {
			t.Fatal("Claude options escaped to another provider")
		}
	})
}

// Invariant: Claude receives isolation options unless machine policy refuses strict configuration.
// Owner: ACP metadata; canonical suite: client start contract (UT-070, UT-075).
func TestClaudeRuntimeMCPIsolationMeta(t *testing.T) {
	t.Parallel()
	for _, managed := range []bool{false, true} {
		for _, inputOnly := range []bool{false, true} {
			t.Run(
				fmt.Sprintf("Should respect managed policy %t for input-only %t [UT-070 UT-075]", managed, inputOnly),
				func(t *testing.T) {
					t.Parallel()
					meta := claudeCodeSessionMeta(StartOpts{Command: "claude-agent-acp", IsolateProviderMCP: true, ManagedProviderMCP: managed, InputOnly: inputOnly}).(map[string]any)
					options := meta["claudeCode"].(map[string]any)["options"].(map[string]any)
					strict, present := options["strictMcpConfig"]
					if present == managed || !managed && strict != true {
						t.Fatalf("strict option = %v (present %v)", strict, present)
					}
					env := options["env"].(map[string]string)
					if env["ENABLE_CLAUDEAI_MCP_SERVERS"] != "false" {
						t.Fatalf("connector isolation = %v", env)
					}
				},
			)
		}
	}
}

// Invariant: every Antigravity session setup disables run_workflow, which writes its own skill
// file into the workspace, and other runtimes keep their own `_meta`.
// Owner: ACP metadata; canonical suite: client start contract.
func TestAgySessionSetupMeta(t *testing.T) {
	t.Parallel()

	for _, opts := range []StartOpts{
		{ProviderName: "agy", Command: "agy acp"},
		{ProviderName: "agy", Command: "agy_acp_server.par --uid="},
		{ProviderName: "google", Command: "antigravity acp"},
		{ProviderName: "custom", ProviderConfig: &compozyconfig.ProviderConfig{Command: "agy acp"}},
	} {
		t.Run("Should disable run_workflow for "+opts.ProviderName+" "+opts.Command, func(t *testing.T) {
			t.Parallel()
			meta, ok := sessionSetupMeta(opts).(map[string]any)
			if !ok {
				t.Fatalf("sessionSetupMeta(%+v) = %#v, want Antigravity meta", opts, sessionSetupMeta(opts))
			}
			disabled, _ := meta["antigravity"].(map[string]any)["disabledTools"].([]string)
			if !slices.Equal(disabled, []string{"run_workflow"}) {
				t.Fatalf("disabledTools = %#v, want [run_workflow]", disabled)
			}
		})
	}
	t.Run("Should keep Claude meta and leave other runtimes without Antigravity meta", func(t *testing.T) {
		t.Parallel()
		claude, ok := sessionSetupMeta(StartOpts{ProviderName: "claude", Command: "claude-agent-acp"}).(map[string]any)
		if !ok || claude["claudeCode"] == nil || claude["antigravity"] != nil {
			t.Fatalf("claude meta = %#v, want only claudeCode", claude)
		}
		if meta := sessionSetupMeta(StartOpts{ProviderName: "codex", Command: "codex-acp"}); meta != nil {
			t.Fatalf("codex meta = %#v, want nil", meta)
		}
	})
}

// Invariant: initialize identities survive session setup and capability snapshots. Owner: ACP startup.
func TestStartRuntimeIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should retain runtime identity and send the build identity", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		capture := filepath.Join(dir, "capture")
		req, _ := authTestRequest(t, "auth_raw_login_ready", "", filepath.Join(dir, "record"), capture)
		driver := New()
		proc, err := driver.Start(t.Context(), StartOpts{
			AgentName: req.AgentName, Command: req.Command, Cwd: req.Cwd, Env: req.Env, Inspection: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer stopProcess(t, driver, proc)
		caps := proc.CapsSnapshot()
		if caps.AgentName != "Synthetic ACP" || caps.AgentVersion != "1.5.18" {
			t.Fatalf("runtime identity = %q %q", caps.AgentName, caps.AgentVersion)
		}
		params := captureRequestParams(t, capture, "initialize")
		var client acpsdk.Implementation
		if err := json.Unmarshal(params["clientInfo"], &client); err != nil {
			t.Fatal(err)
		}
		if client.Name != "compozy" || client.Version != version.Current().Version ||
			client.Title == nil || *client.Title != "CompozyOS" {
			t.Fatalf("client identity = %+v", client)
		}
	})
}

type testDirectMCPServer struct{ handler http.Handler }

func (s *testDirectMCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.handler != nil {
		s.handler.ServeHTTP(w, r)
		return
	}
	w.Header().Set("X-Test-Hosted", "live")
	w.WriteHeader(http.StatusNoContent)
}

func (*testDirectMCPServer) Close() error { return nil }
