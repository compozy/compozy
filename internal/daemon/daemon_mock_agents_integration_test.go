//go:build integration && !windows

package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/credential"
	eventspkg "github.com/compozy/compozy/internal/events"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/testutil/extfixture"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDaemonE2EProviderReasoningNegotiatesThroughAdvertisedACPOptions(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	fixturePath := mockFixturePath(t, "reasoning_negotiation_fixture.json")
	driverPath, err := acpmock.DefaultDriverPath()
	if err != nil {
		t.Fatalf("acpmock.DefaultDriverPath() error = %v", err)
	}
	discoveryCommands := map[string]string{
		"claude": acpmock.BuildCommand(
			driverPath,
			fixturePath,
			"reasoning-claude-max",
			"",
			"claude",
		),
		"codex": acpmock.BuildCommand(
			driverPath,
			fixturePath,
			"reasoning-codex-max",
			"",
			"codex",
		),
	}
	agents := []struct {
		name         string
		fixtureAgent string
		provider     string
	}{
		{name: "reasoning-claude-max", provider: "claude"},
		{name: "reasoning-claude-agent-default", fixtureAgent: "reasoning-claude-max", provider: "claude"},
		{name: "reasoning-claude-concurrent", fixtureAgent: "reasoning-claude-max", provider: "claude"},
		{name: "reasoning-codex-max", provider: "codex"},
		{name: "reasoning-codex-unavailable", fixtureAgent: "reasoning-codex-max", provider: "codex"},
		{name: "reasoning-codex-unsupported", fixtureAgent: "reasoning-codex-max", provider: "codex"},
		{name: "reasoning-codex-none", provider: "codex"},
		{name: "reasoning-codex-missing", provider: "codex"},
	}
	specs := make([]e2etest.MockAgentSpec, 0, len(agents))
	for _, agent := range agents {
		fixtureAgent := agent.fixtureAgent
		if fixtureAgent == "" {
			fixtureAgent = agent.name
		}
		specs = append(specs, e2etest.MockAgentSpec{
			FixturePath:  fixturePath,
			FixtureAgent: fixtureAgent,
			AgentName:    agent.name,
			ProviderName: agent.provider,
		})
	}

	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			for _, providerName := range []string{"claude", "codex"} {
				provider := cfg.Providers[providerName]
				provider.AuthMode = compozyconfig.ProviderAuthModeNone
				provider.NoneSecurity = compozyconfig.ProviderNoneSecurityLocalTransport
				provider.Models.Discovery.Command = discoveryCommands[providerName]
				cfg.Providers[providerName] = provider
			}
		}},
		MockAgents: specs,
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	// not parallel: subtests share one runtime harness and per-agent diagnostics files.

	t.Run("Should resolve the AGENT reasoning default before the first prompt", func(t *testing.T) {
		registration, ok := harness.MockAgentRegistration("reasoning-claude-agent-default")
		if !ok {
			t.Fatal("MockAgentRegistration(reasoning-claude-agent-default) = missing")
		}
		sessionPayload, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName:     "reasoning-claude-agent-default",
			WorkspacePath: harness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatalf("CreateSession(agent default) error = %v", err)
		}
		sessionPayload = waitForReasoningSessionActive(t, ctx, harness, sessionPayload)
		if _, err := harness.PromptSession(ctx, sessionPayload.ID, "claude max"); err != nil {
			t.Fatalf("PromptSession(agent default) error = %v", err)
		}
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(agent default) error = %v", err)
		}
		assertReasoningProtocolSequence(
			t,
			acpmock.ProtocolDiagnostics(acpmock.DiagnosticsForCompozySession(records, sessionPayload.ID)),
			"sonnet",
			"effort",
			"max",
		)
	})

	positiveCases := []struct {
		name              string
		agentName         string
		runtime           *compozycontract.PromptRuntimeSelectionPayload
		transportModel    string
		effort            compozycontract.ReasoningEffort
		prompt            string
		reasoningOptionID string
	}{
		{
			name:      "Should apply Claude max after the model and before the first prompt",
			agentName: "reasoning-claude-max",
			runtime: &compozycontract.PromptRuntimeSelectionPayload{
				Provider:        "claude",
				Model:           "claude-sonnet-5",
				ReasoningEffort: "max",
			},
			transportModel:    "sonnet",
			effort:            "max",
			prompt:            "claude max",
			reasoningOptionID: "effort",
		},
		{
			name:      "Should apply Codex max after the model and before the first prompt",
			agentName: "reasoning-codex-max",
			runtime: &compozycontract.PromptRuntimeSelectionPayload{
				Provider:        "codex",
				Model:           "gpt-5.6-sol",
				ReasoningEffort: "max",
			},
			transportModel:    "gpt-5.6-sol",
			effort:            "max",
			prompt:            "codex max",
			reasoningOptionID: "reasoning_effort",
		},
		{
			name:      "Should send explicit Codex none instead of treating it as provider default",
			agentName: "reasoning-codex-none",
			runtime: &compozycontract.PromptRuntimeSelectionPayload{
				Provider:        "codex",
				Model:           "gpt-5.6-sol",
				ReasoningEffort: "none",
			},
			transportModel:    "gpt-5.6-sol",
			effort:            "none",
			prompt:            "codex none",
			reasoningOptionID: "reasoning_effort",
		},
	}
	for _, tt := range positiveCases {
		t.Run(tt.name, func(t *testing.T) {
			registration, ok := harness.MockAgentRegistration(tt.agentName)
			if !ok {
				t.Fatalf("MockAgentRegistration(%q) = missing", tt.agentName)
			}
			sessionPayload, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
				AgentName:     tt.agentName,
				WorkspacePath: harness.WorkspaceRoot,
			})
			if err != nil {
				t.Fatalf("CreateSession(%q) error = %v", tt.agentName, err)
			}
			sessionPayload = waitForReasoningSessionActive(t, ctx, harness, sessionPayload)
			if _, err := harness.PromptSessionWithRuntime(ctx, sessionPayload.ID, tt.prompt, tt.runtime); err != nil {
				t.Fatalf("PromptSession(%q) error = %v", tt.agentName, err)
			}
			records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
			if err != nil {
				t.Fatalf("ReadDiagnostics(%q) error = %v", tt.agentName, err)
			}
			assertReasoningProtocolSequence(
				t,
				acpmock.ProtocolDiagnostics(acpmock.DiagnosticsForCompozySession(records, sessionPayload.ID)),
				tt.transportModel,
				tt.reasoningOptionID,
				string(tt.effort),
			)
		})
	}

	t.Run("Should isolate concurrent sessions when process-local ACP session IDs collide", func(t *testing.T) {
		registration, ok := harness.MockAgentRegistration("reasoning-claude-concurrent")
		if !ok {
			t.Fatal("MockAgentRegistration(reasoning-claude-concurrent) = missing")
		}

		sessions := make([]compozycontract.SessionPayload, 0, 2)
		for index := range 2 {
			sessionPayload, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
				AgentName:     "reasoning-claude-concurrent",
				WorkspacePath: harness.WorkspaceRoot,
			})
			if err != nil {
				t.Fatalf("CreateSession(concurrent %d) error = %v", index, err)
			}
			sessions = append(sessions, sessionPayload)
		}
		for index, sessionPayload := range sessions {
			sessions[index] = waitForReasoningSessionActive(t, ctx, harness, sessionPayload)
		}
		if sessions[0].ID == sessions[1].ID {
			t.Fatalf("concurrent Compozy session IDs = %q, want distinct owners", sessions[0].ID)
		}

		promptResults := make(chan error, len(sessions))
		for _, sessionPayload := range sessions {
			sessionID := sessionPayload.ID
			go func() {
				_, err := harness.PromptSessionWithRuntime(
					ctx,
					sessionID,
					"claude max",
					&compozycontract.PromptRuntimeSelectionPayload{
						Provider: "claude", Model: "claude-sonnet-5", ReasoningEffort: "max",
					},
				)
				if err != nil {
					err = fmt.Errorf("PromptSession(%q): %w", sessionID, err)
				}
				promptResults <- err
			}()
		}
		var promptErr error
		for range sessions {
			promptErr = errors.Join(promptErr, <-promptResults)
		}
		if promptErr != nil {
			t.Fatal(promptErr)
		}

		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(concurrent) error = %v", err)
		}
		for index, record := range records {
			if strings.TrimSpace(record.CompozySessionID) == "" {
				t.Fatalf("diagnostics[%d] = %#v, want a daemon-owned Compozy session ID", index, record)
			}
		}

		owned := make([][]acpmock.DiagnosticsRecord, 0, len(sessions))
		for _, sessionPayload := range sessions {
			sessionRecords := acpmock.DiagnosticsForCompozySession(records, sessionPayload.ID)
			for index, record := range sessionRecords {
				if record.CompozySessionID != sessionPayload.ID {
					t.Fatalf("owned diagnostics[%d] = %#v, want owner %q", index, record, sessionPayload.ID)
				}
			}
			protocol := acpmock.ProtocolDiagnostics(sessionRecords)
			assertReasoningProtocolSequence(t, protocol, "sonnet", "effort", "max")
			owned = append(owned, protocol)
		}
		if got := owned[0][0].SessionID; got == "" || got != owned[1][0].SessionID {
			t.Fatalf(
				"process-local ACP session IDs = (%q, %q), want one non-empty collision",
				got,
				owned[1][0].SessionID,
			)
		}
	})

	t.Run("Should persist reasoning_option_missing before the first prompt", func(t *testing.T) {
		registration, ok := harness.MockAgentRegistration("reasoning-codex-missing")
		if !ok {
			t.Fatal("MockAgentRegistration(reasoning-codex-missing) = missing")
		}
		status, accepted := createSessionHTTPAccepted(t, ctx, harness, compozycontract.CreateSessionRequest{
			AgentName:     "reasoning-codex-missing",
			WorkspacePath: harness.WorkspaceRoot,
		})
		if status != http.StatusCreated || accepted.State != session.StateActive {
			t.Fatalf("HTTP create session = status:%d session:%#v, want 201 active", status, accepted)
		}
		_, promptErr := harness.PromptSessionWithRuntime(
			ctx,
			accepted.ID,
			"codex missing reasoning option",
			&compozycontract.PromptRuntimeSelectionPayload{
				Provider: "codex", Model: "gpt-5.6-sol", ReasoningEffort: "max",
			},
		)
		requirePromptNegotiationRejected(
			t,
			promptErr,
			compozycontract.CodeReasoningOptionMissing,
			`reasoning effort "max" is unavailable`,
		)
		requireIndeterminateRuntimeFailure(
			t,
			ctx,
			harness,
			accepted.ID,
			`reasoning effort "max" is unavailable`,
		)
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(reasoning-codex-missing) error = %v", err)
		}
		protocol := acpmock.ProtocolDiagnostics(records)
		if len(protocol) != 1 ||
			protocol[0].ProtocolMethod != acpsdk.AgentMethodSessionSetConfigOption ||
			protocol[0].ConfigOptionID != "model" ||
			protocol[0].ConfigOptionValue != "gpt-5.6-sol" {
			t.Fatalf("protocol diagnostics = %#v, want only model set_config_option", protocol)
		}
		if promptRecords := acpmock.PromptDiagnostics(records); len(promptRecords) != 0 {
			t.Fatalf("prompt diagnostics = %#v, want no prompt after negotiation failure", promptRecords)
		}
	})

	t.Run("Should persist model_unavailable before the first prompt", func(t *testing.T) {
		registration, ok := harness.MockAgentRegistration("reasoning-codex-unavailable")
		if !ok {
			t.Fatal("MockAgentRegistration(reasoning-codex-unavailable) = missing")
		}
		status, accepted := createSessionHTTPAccepted(t, ctx, harness, compozycontract.CreateSessionRequest{
			AgentName:     "reasoning-codex-unavailable",
			WorkspacePath: harness.WorkspaceRoot,
		})
		if status != http.StatusCreated || accepted.State != session.StateActive {
			t.Fatalf("HTTP create session = status:%d session:%#v, want 201 active", status, accepted)
		}
		_, promptErr := harness.PromptSessionWithRuntime(
			ctx,
			accepted.ID,
			"codex unavailable model",
			&compozycontract.PromptRuntimeSelectionPayload{
				Provider: "codex", Model: "gpt-5.6-terra", ReasoningEffort: "max",
			},
		)
		requirePromptNegotiationRejected(
			t,
			promptErr,
			compozycontract.CodeModelUnavailable,
			`model "gpt-5.6-terra" is unavailable`,
		)
		requireIndeterminateRuntimeFailure(
			t,
			ctx,
			harness,
			accepted.ID,
			`model "gpt-5.6-terra" is unavailable`,
		)
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(reasoning-codex-unavailable) error = %v", err)
		}
		if protocol := acpmock.ProtocolDiagnostics(records); len(protocol) != 0 {
			t.Fatalf("protocol diagnostics = %#v, want no config RPC for unavailable model", protocol)
		}
		if promptRecords := acpmock.PromptDiagnostics(records); len(promptRecords) != 0 {
			t.Fatalf("prompt diagnostics = %#v, want no prompt after unavailable model", promptRecords)
		}
	})

	t.Run("Should persist reasoning_effort_unsupported before the first prompt", func(t *testing.T) {
		registration, ok := harness.MockAgentRegistration("reasoning-codex-unsupported")
		if !ok {
			t.Fatal("MockAgentRegistration(reasoning-codex-unsupported) = missing")
		}
		status, accepted := createSessionHTTPAccepted(t, ctx, harness, compozycontract.CreateSessionRequest{
			AgentName:     "reasoning-codex-unsupported",
			WorkspacePath: harness.WorkspaceRoot,
		})
		if status != http.StatusCreated || accepted.State != session.StateActive {
			t.Fatalf("HTTP create session = status:%d session:%#v, want 201 active", status, accepted)
		}
		_, promptErr := harness.PromptSessionWithRuntime(
			ctx,
			accepted.ID,
			"codex unsupported reasoning effort",
			&compozycontract.PromptRuntimeSelectionPayload{
				Provider: "codex", Model: "gpt-5.6-sol", ReasoningEffort: "minimal",
			},
		)
		requirePromptNegotiationRejected(
			t,
			promptErr,
			compozycontract.CodeReasoningEffortUnsupported,
			`reasoning effort "minimal" is unavailable`,
		)
		requireIndeterminateRuntimeFailure(
			t,
			ctx,
			harness,
			accepted.ID,
			`reasoning effort "minimal" is unavailable`,
		)
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(reasoning-codex-unsupported) error = %v", err)
		}
		protocol := acpmock.ProtocolDiagnostics(records)
		if len(protocol) != 1 ||
			protocol[0].ProtocolMethod != acpsdk.AgentMethodSessionSetConfigOption ||
			protocol[0].ConfigOptionID != "model" ||
			protocol[0].ConfigOptionValue != "gpt-5.6-sol" {
			t.Fatalf("protocol diagnostics = %#v, want only model set_config_option", protocol)
		}
		if promptRecords := acpmock.PromptDiagnostics(records); len(promptRecords) != 0 {
			t.Fatalf("prompt diagnostics = %#v, want no prompt after unsupported effort", promptRecords)
		}
	})
}

func waitForReasoningSessionActive(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	accepted compozycontract.SessionPayload,
) compozycontract.SessionPayload {
	t.Helper()
	current := accepted
	waitForRuntimeCondition(t, "reasoning session startup", 10*time.Second, func() bool {
		resolved, err := harness.GetSession(ctx, accepted.ID)
		if err != nil {
			return false
		}
		current = resolved
		return current.State == session.StateActive || current.State == session.StateStopped
	})
	if current.State != session.StateActive {
		t.Fatalf("reasoning session startup = %#v, want active", current)
	}
	return current
}

func requireIndeterminateRuntimeFailure(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	wantSummary string,
) compozycontract.SessionPayload {
	t.Helper()
	current, err := harness.GetSession(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetSession(%q) error = %v", sessionID, err)
	}
	if current.State != session.StateActive || current.Runtime.Status != session.RuntimeStatusUnbound ||
		!strings.Contains(current.Runtime.Failure, wantSummary) {
		t.Fatalf(
			"reasoning negotiation session = %#v, want active/unbound runtime failure containing %q",
			current,
			wantSummary,
		)
	}
	return current
}

func requirePromptNegotiationRejected(t testing.TB, err error, wantCode string, wantCause string) {
	t.Helper()
	if err == nil {
		t.Fatal("PromptSessionWithRuntime() error = nil, want rejected provider negotiation")
	}
	message := strings.ReplaceAll(err.Error(), `\"`, `"`)
	for _, want := range []string{"prompt session status 422", `"code":"` + wantCode + `"`, wantCause} {
		if !strings.Contains(message, want) {
			t.Fatalf("PromptSessionWithRuntime() error = %q, want %q", message, want)
		}
	}
}

func assertReasoningProtocolSequence(
	t testing.TB,
	records []acpmock.DiagnosticsRecord,
	model string,
	reasoningOptionID string,
	effort string,
) {
	t.Helper()

	if len(records) != 3 {
		t.Fatalf("protocol diagnostics = %#v, want model, reasoning, prompt", records)
	}
	want := []acpmock.DiagnosticsRecord{
		{
			ProtocolMethod:    acpsdk.AgentMethodSessionSetConfigOption,
			ConfigOptionID:    "model",
			ConfigOptionValue: model,
		},
		{
			ProtocolMethod:    acpsdk.AgentMethodSessionSetConfigOption,
			ConfigOptionID:    reasoningOptionID,
			ConfigOptionValue: effort,
		},
		{ProtocolMethod: acpsdk.AgentMethodSessionPrompt},
	}
	for index := range want {
		if records[index].ProtocolMethod != want[index].ProtocolMethod ||
			records[index].ConfigOptionID != want[index].ConfigOptionID ||
			records[index].ConfigOptionValue != want[index].ConfigOptionValue {
			t.Fatalf("protocol diagnostics[%d] = %#v, want %#v", index, records[index], want[index])
		}
	}
}

func TestDaemonE2EMockAgentsRemainIsolated(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	fixturePath := mockFixturePath(t, "multi_agent_fixture.json")
	t.Run("Should launch fixture agents and preserve transcript and diagnostic isolation", func(t *testing.T) {
		t.Parallel()

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{
					FixturePath:  fixturePath,
					FixtureAgent: "alpha",
					AgentName:    "mock-alpha",
				},
				{
					FixturePath:  fixturePath,
					FixtureAgent: "beta",
					AgentName:    "mock-beta",
				},
			},
		})

		alphaReg, ok := harness.MockAgentRegistration("mock-alpha")
		if !ok {
			t.Fatal("MockAgentRegistration(mock-alpha) = missing, want present")
		}
		betaReg, ok := harness.MockAgentRegistration("mock-beta")
		if !ok {
			t.Fatal("MockAgentRegistration(mock-beta) = missing, want present")
		}

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		alphaSession := createFixtureBackedSession(t, ctx, harness, "mock-alpha", "alpha-session")
		stream, err := harness.PromptSession(ctx, alphaSession.ID, "hello alpha")
		if err != nil {
			t.Fatalf("PromptSession(alpha) error = %v", err)
		}
		if len(stream) == 0 {
			t.Fatal("PromptSession(alpha) stream = empty, want mock agent updates")
		}
		betaSession := createFixtureBackedSession(t, ctx, harness, "mock-beta", "beta-session")
		if _, err := harness.PromptSession(ctx, betaSession.ID, "hello beta"); err != nil {
			t.Fatalf("PromptSession(beta) error = %v", err)
		}

		alphaTranscript, err := harness.SessionTranscript(ctx, alphaSession.ID)
		if err != nil {
			t.Fatalf("SessionTranscript(alpha) error = %v", err)
		}
		betaTranscript, err := harness.SessionTranscript(ctx, betaSession.ID)
		if err != nil {
			t.Fatalf("SessionTranscript(beta) error = %v", err)
		}

		alphaContent := joinTranscriptContent(sessionTranscriptMessages(alphaTranscript))
		betaContent := joinTranscriptContent(sessionTranscriptMessages(betaTranscript))
		if !strings.Contains(alphaContent, "alpha says hi") || !strings.Contains(alphaContent, "alpha follow-up") ||
			strings.Contains(alphaContent, "beta only") {
			t.Fatalf("alpha transcript = %q, want only alpha content", alphaContent)
		}
		if !strings.Contains(betaContent, "beta only") || strings.Contains(betaContent, "alpha says hi") {
			t.Fatalf("beta transcript = %q, want only beta content", betaContent)
		}

		alphaDiagnostics, err := acpmock.ReadDiagnostics(alphaReg.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(alpha) error = %v", err)
		}
		betaDiagnostics, err := acpmock.ReadDiagnostics(betaReg.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(beta) error = %v", err)
		}
		alphaPromptDiagnostics := acpmock.PromptDiagnostics(alphaDiagnostics)
		betaPromptDiagnostics := acpmock.PromptDiagnostics(betaDiagnostics)
		if len(alphaPromptDiagnostics) != 1 || alphaPromptDiagnostics[0].AgentName != "alpha" {
			t.Fatalf("alpha diagnostics = %#v, want one alpha record", alphaDiagnostics)
		}
		if len(betaPromptDiagnostics) != 1 || betaPromptDiagnostics[0].AgentName != "beta" {
			t.Fatalf("beta diagnostics = %#v, want one beta record", betaDiagnostics)
		}

		if err := harness.CaptureSessionTranscript(ctx, alphaSession.ID); err != nil {
			t.Fatalf("CaptureSessionTranscript() error = %v", err)
		}
		if err := harness.CaptureSessionEvents(ctx, alphaSession.ID); err != nil {
			t.Fatalf("CaptureSessionEvents() error = %v", err)
		}
		if err := harness.CaptureMockAgentDiagnostics(alphaReg); err != nil {
			t.Fatalf("CaptureMockAgentDiagnostics() error = %v", err)
		}

		providerCallsPath, ok := harness.Artifacts.ArtifactPath(e2etest.ArtifactKindProviderCalls)
		if !ok {
			t.Fatal("ArtifactPath(provider_calls) = missing, want present")
		}
		providerCalls, err := os.ReadFile(providerCallsPath)
		if err != nil {
			t.Fatalf("os.ReadFile(%q) error = %v", providerCallsPath, err)
		}
		if !strings.Contains(string(providerCalls), "alpha-hello") {
			t.Fatalf("provider_calls artifact = %s, want alpha diagnostics", string(providerCalls))
		}
	})
}

func TestDaemonBrowserPromptResults(t *testing.T) {
	acpmock.RequireDriver(t)
	for _, provider := range []string{"codex", "claude"} {
		t.Run("Should stream the replay page and screenshot before the "+provider+" prompt ends", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			const agent = "browser-reader"
			artifact := "bart_Art123"
			if provider == "codex" {
				artifact = "bart_ABCDEFGHIJKLMNOPQRSTUV2345"
			}
			path := filepath.Join(t.TempDir(), "browser.json")
			steps := browserPromptSteps(t, agent, provider, artifact)
			steps = append(steps,
				acpmock.Step{Kind: acpmock.StepKindAssistant, Text: "Pages captured."},
				acpmock.Step{Kind: acpmock.StepKindDriverControl, DriverControl: &acpmock.DriverControlStep{
					Action: acpmock.DriverControlBlockUntilCancel,
				}},
			)
			writeSessionOriginFixture(t, path, acpmock.Fixture{
				Version: acpmock.FixtureVersion,
				Agents: []acpmock.AgentFixture{{
					Name: agent, Provider: provider, Permissions: "approve-reads", Prompt: "Read pages.",
					Turns: []acpmock.TurnFixture{
						{
							Name:  "read",
							Match: acpmock.TurnMatch{TurnSource: "user", UserText: "read pages"},
							Steps: steps,
						},
					},
				}},
			})
			h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				MockAgents: []e2etest.MockAgentSpec{{FixturePath: path, FixtureAgent: agent, AgentName: agent}},
			})
			active := createFixtureBackedSession(t, ctx, h, agent, "browser-steps")
			stream, err := h.PromptSessionHTTPUntil(ctx, active.ID, "read pages", func(event e2etest.SSEEvent) bool {
				return e2etest.RecordsContainTextDelta([]e2etest.SSEEvent{event}, "Pages captured.")
			})
			if err != nil {
				t.Fatal(err)
			}
			live := make(map[string]map[string]any)
			for _, event := range stream {
				if event.Event == "finish" {
					t.Fatal("the turn ended before the live results")
				}
				if event.Event != acp.EventTypeToolResult {
					continue
				}
				var frame struct {
					ToolCallID string `json:"toolCallId"`
					Output     struct {
						Raw map[string]map[string]any `json:"raw"`
					} `json:"output"`
				}
				if err := jsonv2.Unmarshal(event.Data, &frame); err != nil {
					t.Fatal(err)
				}
				if len(frame.Output.Raw) != 1 {
					t.Fatalf("unexpected live result for %q", frame.ToolCallID)
				}
				live[frame.ToolCallID] = frame.Output.Raw["raw_output"]
			}
			want := map[string]map[string]any{
				"open": {
					"tab_id": "brw_page", "title": "Page Bearer [REDACTED]", "url": "https://example.org/view",
					"browser_profile": "incognito", "ephemeral": true,
				},
				"capture": {"tab_id": "brw_page", "artifact_id": artifact},
			}
			if !reflect.DeepEqual(live, want) {
				t.Fatalf("unexpected live Browser fields: %v", live)
			}
			if err := h.StopSession(ctx, active.ID); err != nil {
				t.Fatal(err)
			}
			page, err := h.SessionTranscript(ctx, active.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range page.Entries {
				for _, part := range entry.Message.Parts {
					fields, ok := live[part.ToolCallID]
					if !ok {
						continue
					}
					replay := browserReplayPage(t, part.Output, provider, part.ToolCallID)
					for key, value := range fields {
						if replay[key] != value {
							t.Errorf("live %s.%s differs from replay", part.ToolCallID, key)
						}
					}
					delete(live, part.ToolCallID)
				}
			}
			if len(live) != 0 {
				t.Fatal("missing Browser results in replay")
			}
		})
	}
}

// Match the provider envelopes in internal/transcript/testdata/session-prompt.
func browserPromptSteps(t *testing.T, agent, provider, artifact string) []acpmock.Step {
	t.Helper()
	var steps []acpmock.Step
	for _, call := range []struct {
		id, tool      string
		input, output map[string]any
	}{
		{"open", "compozy__browser_open", map[string]any{"url": "https://example.org"}, map[string]any{
			"tab_id": "brw_page", "title": "Page Bearer examplecredential", "url": "https://example.org/view",
			"browser_profile": "incognito", "ephemeral": true, "owner": "hidden",
		}},
		{"capture", "compozy__browser_save_screenshot", map[string]any{"tab_id": "brw_page"}, map[string]any{
			"tab_id": "brw_page", "artifact_id": artifact, "screenshot_path": "hidden",
		}},
	} {
		start := acpmock.Step{Kind: acpmock.StepKindToolCall, ToolCallID: call.id}
		text := string(mustMarshalJSON(t, call.output))
		blocks := []map[string]string{{"type": "text", "text": "Done."}, {"type": "text", "text": text}}
		update := map[string]any{"sessionUpdate": "tool_call_update", "status": "completed", "toolCallId": call.id}
		if provider == "codex" {
			start.Title = "mcp.compozy-hosted-tools." + call.tool
			start.ToolKind = "execute"
			start.RawInput = mustMarshalJSON(t, map[string]any{
				"server": "compozy-hosted-tools", "tool": call.tool, "arguments": call.input,
			})
			update["rawOutput"] = map[string]any{
				"error": nil, "result": map[string]any{"content": blocks, "structuredContent": call.output},
			}
		} else {
			start.Title = "mcp__compozy-hosted-tools__" + call.tool
			start.RawInput = mustMarshalJSON(t, call.input)
			update["_meta"] = map[string]any{"claudeCode": map[string]string{"toolName": start.Title}}
			update["rawOutput"] = text
			if call.id == "capture" {
				update["rawOutput"] = blocks
			}
		}
		frame := mustMarshalJSON(t, map[string]any{
			"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{"sessionId": agent + "-session-1", "update": update},
		})
		steps = append(steps, start, acpmock.Step{
			Kind: acpmock.StepKindDriverControl, DriverControl: &acpmock.DriverControlStep{
				Action: acpmock.DriverControlWriteRawJSONRPC, RawJSONRPC: string(frame),
			},
		})
	}
	return steps
}

func browserReplayPage(t *testing.T, output []byte, provider, callID string) map[string]any {
	t.Helper()
	var replay struct {
		Raw struct {
			Output json.RawMessage `json:"raw_output"`
		} `json:"raw"`
	}
	if err := jsonv2.Unmarshal(output, &replay); err != nil {
		t.Fatal(err)
	}
	if provider == "codex" {
		var envelope struct {
			Result struct {
				Structured map[string]any `json:"structuredContent"`
			} `json:"result"`
		}
		if err := jsonv2.Unmarshal(replay.Raw.Output, &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Result.Structured
	}
	var text string
	if callID == "capture" {
		var blocks []map[string]string
		if err := jsonv2.Unmarshal(replay.Raw.Output, &blocks); err != nil || len(blocks) != 2 {
			t.Fatalf("expected both Claude text blocks: %v", err)
		}
		text = blocks[1]["text"]
	} else if err := jsonv2.Unmarshal(replay.Raw.Output, &text); err != nil {
		t.Fatal(err)
	}
	var page map[string]any
	if err := jsonv2.Unmarshal([]byte(text), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestDaemonE2EToolPermissionFixtureEventsSurface(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	fixturePath := mockFixturePath(t, "tool_permission_fixture.json")

	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath:  fixturePath,
				FixtureAgent: "golden",
				AgentName:    "mock-golden",
			},
		},
	})

	registration, ok := harness.MockAgentRegistration("mock-golden")
	if !ok {
		t.Fatal("MockAgentRegistration(mock-golden) = missing, want present")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	session := createFixtureBackedSession(t, ctx, harness, "mock-golden", "golden-session")
	httpStream, err := harness.PromptSessionHTTPWithEvents(
		ctx,
		session.ID,
		"exercise golden",
		func(event e2etest.SSEEvent) error {
			requestID, ok := permissionRequestIDFromSSE(event)
			if !ok {
				return nil
			}
			return harness.ApproveSessionPermission(ctx, session.ID, compozycontract.ApproveSessionRequest{
				RequestID: requestID,
				Decision:  "allow-always",
			})
		},
	)
	if err != nil {
		t.Fatalf("PromptSessionHTTPWithEvents() error = %v", err)
	}
	if !streamContainsPermission(httpStream) {
		t.Fatalf("HTTP stream = %#v, want permission SSE event", httpStream)
	}

	eventsResp, err := harness.SessionEvents(ctx, session.ID)
	if err != nil {
		t.Fatalf("SessionEvents() error = %v", err)
	}
	events := decodeAgentEvents(t, eventsResp.Events)
	if !containsAgentEvent(events, compozycontract.AgentEventPayload{
		Type:       "tool_call",
		Title:      "Inspect fixture",
		ToolCallID: "tool-1",
	}) {
		t.Fatalf("events = %#v, want tool_call event", events)
	}
	if !containsAgentEvent(events, compozycontract.AgentEventPayload{
		Type:       "tool_result",
		Title:      "Inspect fixture",
		ToolCallID: "tool-1",
	}) {
		t.Fatalf("events = %#v, want tool_result event", events)
	}
	if !containsAgentEvent(events, compozycontract.AgentEventPayload{
		Type:     "permission",
		Resource: "danger.txt",
	}) {
		t.Fatalf("events = %#v, want permission event", events)
	}
	if !containsAgentEvent(events, compozycontract.AgentEventPayload{
		Type:     "permission",
		Resource: "danger.txt",
		Decision: "allow-always",
	}) {
		t.Fatalf("events = %#v, want approved permission event", events)
	}
	if !containsAgentEvent(events, compozycontract.AgentEventPayload{
		Type: "agent_message",
		Text: "allow-always",
	}) {
		t.Fatalf("events = %#v, want allow-always assistant message", events)
	}

	if err := harness.CaptureMockAgentDiagnostics(registration); err != nil {
		t.Fatalf("CaptureMockAgentDiagnostics() error = %v", err)
	}
}

func TestDaemonHostedMCPLiveAuthRefresh(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should apply runtime MCP off to an open Claude session [IT-010]", testDaemonRuntimeMCPSwitch)
	// Invariant: shutdown preserves a rotated OAuth grant even after the ordinary worker budget
	// expires. Owner: daemon OAuth integration. The real shutdown closes the SQLite token store.
	t.Run("Should preserve an admitted rotating OAuth grant during shutdown", testMCPRenewalDuringShutdown)
	t.Run("Should discover call and withdraw an MCP in the same open session", func(t *testing.T) {
		t.Parallel()
		authority := mcpfixture.StartOAuthHTTP(
			t,
			mcpfixture.MustNew(mcpfixture.ProfileModern2026),
			mcpfixture.OAuthConfig{},
		)
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{
					FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
					FixtureAgent: "hosted-native",
					AgentName:    "mock-live-mcp",
				},
			},
			ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultEnabled
			}},
		})

		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		session := createBoundFixtureBackedSession(t, ctx, harness, "mock-live-mcp", "live-mcp")
		registration, ok := harness.MockAgentRegistration("mock-live-mcp")
		if !ok {
			t.Fatal("missing ACP registration")
		}
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatal(err)
		}
		client := startHostedMCPClient(
			t,
			ctx,
			requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerEarliest),
			&sdkmcp.ClientOptions{
				Capabilities:           &sdkmcp.ClientCapabilities{},
				ToolListChangedHandler: func(context.Context, *sdkmcp.ToolListChangedRequest) {},
			},
		)
		defer func() {
			if err := client.Close(); err != nil {
				t.Error(err)
			}
		}()
		const toolID = "mcp__github__echo"
		assertListedFor := func(client *sdkmcp.ClientSession, want bool) {
			t.Helper()
			waitForRuntimeCondition(t, "live MCP tool listing", 15*time.Second, func() bool {
				found := false
				for tool, err := range client.Tools(ctx, nil) {
					if err != nil {
						t.Logf("list error: %v", err)
						return false
					}
					if tool.Name == toolID {
						found = true
					}
				}
				return found == want
			})
		}
		assertListed := func(want bool) { t.Helper(); assertListedFor(client, want) }
		assertListed(false)
		definition := compozycontract.PutSettingsMCPServerRequest{Server: compozycontract.SettingsMCPServerPayload{
			Name:      "github",
			Transport: "http",
			URL:       authority.Endpoints.MCPURL,
			Auth: &compozycontract.SettingsMCPAuthConfigPayload{
				Registration: "auto",
				IssuerURL:    authority.Endpoints.IssuerURL,
				Scopes:       []string{"tools.read"},
			},
		}}
		var mutation json.RawMessage
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPut,
			"/api/settings/mcp-servers/github?scope=user",
			definition,
			&mutation,
		); err != nil {
			t.Fatal(err)
		}
		assertListed(false)
		authorizeDistributionMCP(t, ctx, harness.HTTPJSON, authority, "")
		assertListed(true)
		fresh := createBoundFixtureBackedSession(t, ctx, harness, "mock-live-mcp", "ready-mcp")
		if fresh.Lineage == nil || !slices.Contains(fresh.Lineage.PermissionPolicy.MCPServers, "github") {
			t.Fatalf("new session omitted current MCP budget: %+v", fresh.Lineage)
		}
		diagnostics, err = acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatal(err)
		}
		freshClient := startHostedMCPClient(
			t,
			ctx,
			requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerLatest),
			&sdkmcp.ClientOptions{
				Capabilities:           &sdkmcp.ClientCapabilities{},
				ToolListChangedHandler: func(context.Context, *sdkmcp.ToolListChangedRequest) {},
			},
		)
		defer func() {
			if err := freshClient.Close(); err != nil {
				t.Error(err)
			}
		}()
		assertListedFor(freshClient, true)
		if fresh.ID == session.ID {
			t.Fatal("expected distinct new session")
		}
		result, err := client.CallTool(
			ctx,
			&sdkmcp.CallToolParams{Name: toolID, Arguments: map[string]any{"message": "same-session"}},
		)
		if err != nil || result.IsError {
			t.Fatalf("CallTool = %+v, %v", result, err)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), "same-session") {
			t.Fatalf("echo result = %s", encoded)
		}
		var status compozycontract.SettingsMCPAuthStatusPayload
		workspaceConfig := filepath.Join(harness.WorkspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		writeMCPDeclarationFile(t, workspaceConfig, "[tools.policy]\nexternal_default = \"disabled\"\n")
		assertListed(true)
		assertListedFor(freshClient, true)
		writeMCPDeclarationFile(t, workspaceConfig, "[tools.policy]\nexternal_default = \"enabled\"\n")
		assertListed(true)
		assertListedFor(freshClient, true)

		if err := harness.HTTPJSON(
			ctx,
			http.MethodPost,
			"/api/settings/mcp-servers/github/auth/logout?scope=user",
			nil,
			&status,
		); err != nil {
			t.Fatal(err)
		}
		assertListed(false)
		authorizeDistributionMCP(t, ctx, harness.HTTPJSON, authority, "")
		assertListed(true)
		if err := harness.HTTPJSON(
			ctx,
			http.MethodDelete,
			"/api/settings/mcp-servers/github?scope=user",
			nil,
			&mutation,
		); err != nil {
			t.Fatal(err)
		}
		assertListed(false)
		assertListedFor(freshClient, false)
		if result, err := client.CallTool(ctx, &sdkmcp.CallToolParams{Name: toolID}); err == nil && !result.IsError {
			t.Fatal("removed tool remained callable")
		}
		current, err := harness.GetSession(ctx, session.ID)
		if err != nil || current.ID != session.ID {
			t.Fatalf("session identity changed: %+v, %v", current, err)
		}
	})
}

func testMCPRenewalDuringShutdown(t *testing.T) {
	t.Helper()
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	const rotatedRefreshToken = "fixture-rotated-token"
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	mux := http.NewServeMux()
	authority := httptest.NewServer(mux)
	defer authority.Close()
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,`+
			`"code_challenge_methods_supported":["S256"]}`,
			authority.URL, authority.URL+"/authorize", authority.URL+"/token"); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, req *http.Request) {
		if req.FormValue("grant_type") != "refresh_token" || req.FormValue("refresh_token") != mcpfixture.RefreshToken {
			http.Error(w, "expected the stored refresh grant", http.StatusBadRequest)
			return
		}
		close(entered)
		select {
		case <-release:
		case <-req.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := fmt.Fprintf(
			w,
			`{"access_token":"fixture-access","refresh_token":%q,"token_type":"Bearer","expires_in":3600}`,
			rotatedRefreshToken,
		); err != nil {
			t.Error(err)
		}
	})
	defer unblock()

	home := testHomePaths(t)
	d, err := New(WithHomePaths(home), WithLogger(discardLogger()))
	if err != nil {
		t.Fatal(err)
	}
	db, err := openDaemonTestGlobalDBAtPath(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	d.registry = db
	target := globalMCPTestTarget("shutdown-oauth")
	server := compozyconfig.MCPServer{
		Name: target.ServerName, Transport: compozyconfig.MCPServerTransportHTTP, URL: authority.URL + "/mcp",
		Auth: compozyconfig.MCPAuthConfig{
			Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
			IssuerURL:    authority.URL, ClientID: "fixture-client",
		},
	}
	state := &bootState{
		cfg: compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{server}}, registry: db,
		mcpDigestKeys:     vault.NewMCPDigestKeyProvider(t.TempDir()),
		mcpAuthGeneration: mcpauth.NewMutationGeneration(), mcpAuthRenewal: newMCPAuthRenewalQueue(),
	}
	surface, err := newSettingsRuntimeSurface(d, state)
	if err != nil {
		t.Fatal(err)
	}
	saveExpiredMCPGrant(t, surface, target, server)
	ready := make(chan struct{})
	surface.startMCPAuthRenewal(ctx, ready, &bootCleanup{})
	d.runtimeWorkers = state.runtimeWorkers
	close(ready)
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("timed out waiting for the refresh grant")
	}

	shutdownDone := make(chan struct{})
	var shutdownErr error
	go func() {
		shutdownErr = d.Shutdown(ctx)
		close(shutdownDone)
	}()
	defer func() {
		unblock()
		<-shutdownDone
	}()
	select {
	case <-shutdownDone:
		t.Fatalf("shutdown returned before the OAuth response: %v", shutdownErr)
	case <-time.After(shutdownWorkersBudget + time.Second):
	}
	unblock()
	<-shutdownDone
	if shutdownErr != nil {
		t.Fatalf("shutdown: %v", shutdownErr)
	}
	reopened, err := openDaemonTestGlobalDBAtPath(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := reopened.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	token, err := reopened.GetMCPAuthToken(ctx, target)
	if err != nil || token.RefreshToken != rotatedRefreshToken {
		t.Fatalf("reopened store did not contain the rotated grant: %v", err)
	}
}

func TestDaemonHostedCatalog(t *testing.T) {
	driver := acpmock.RequireDriver(t)
	t.Parallel()
	seed := e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
		cfg.Providers["codex"] = acpmock.ProviderConfig(driver)
		cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultEnabled
	}}
	fixture, err := acpmock.LoadFixture(mockFixturePath(t, "reasoning_negotiation_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	codex, err := fixture.Agent("reasoning-codex-max")
	if err != nil {
		t.Fatal(err)
	}
	codexAgent := func(name string, turns ...acpmock.TurnFixture) acpmock.AgentFixture {
		return acpmock.AgentFixture{
			Name:          name,
			Provider:      codex.Provider,
			Model:         codex.Model,
			Permissions:   codex.Permissions,
			ConfigOptions: codex.ConfigOptions,
			Turns:         turns,
		}
	}
	addServer := func(ctx context.Context, t *testing.T, h *e2etest.RuntimeHarness, name, endpoint string) {
		t.Helper()
		definition := compozycontract.PutSettingsMCPServerRequest{
			Server: compozycontract.SettingsMCPServerPayload{Name: name, Transport: "http", URL: endpoint},
		}
		if err := h.HTTPJSON(
			ctx,
			http.MethodPut,
			"/api/settings/mcp-servers/"+name+"?scope=user",
			definition,
			nil,
		); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("Should reach a large catalog through a single Codex proxy [IT-001]", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
		defer cancel()
		server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "1"}, nil)
		for i := range 2100 {
			name := fmt.Sprintf("probe%d", i)
			if i == 0 {
				name = "echo"
			}
			server.AddTool(
				&sdkmcp.Tool{
					Name:        name,
					Description: "Return the input.",
					InputSchema: json.RawMessage(`{"type":"object","properties":{"message":{"type":"string"}}}`),
					Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: true},
				},
				func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
					var input map[string]string
					if err := json.Unmarshal(req.Params.Arguments, &input); err != nil {
						return nil, fmt.Errorf("decode fixture tool input: %w", err)
					}
					return &sdkmcp.CallToolResult{
						Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: input["message"]}},
						StructuredContent: input,
					}, nil
				},
			)
		}
		upstream := httptest.NewServer(
			sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return server }, nil),
		)
		t.Cleanup(upstream.Close)
		const agent = "mock-catalog"
		path := filepath.Join(t.TempDir(), "catalog.json")
		writeSessionOriginFixture(t, path, acpmock.Fixture{
			Version: acpmock.FixtureVersion,
			Agents: []acpmock.AgentFixture{codexAgent(agent, acpmock.TurnFixture{
				Name: "bootstrap", Match: acpmock.TurnMatch{UserText: "noop"},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "noop"}},
			})},
		})
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{FixturePath: path, FixtureAgent: agent, AgentName: agent, ProviderName: "codex"},
			},
			ConfigSeed: seed,
		})
		addServer(ctx, t, h, "fixture", upstream.URL)
		active := createBoundFixtureBackedSession(t, ctx, h, agent, "catalog")
		registration, ok := h.MockAgentRegistration(agent)
		if !ok {
			t.Fatal("missing mock agent")
		}
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatal(err)
		}
		records = acpmock.DiagnosticsForCompozySession(records, active.ID)
		launches := 0
		for _, record := range records {
			if record.LifecycleEvent != "session_new" && record.LifecycleEvent != "session_load" {
				continue
			}
			for _, entry := range record.MCPServers {
				if entry.Stdio != nil && entry.Stdio.Name == mcppkg.HostedServerName {
					launches++
				}
			}
		}
		if launches != 1 {
			t.Fatalf("hosted launch count = %d", launches)
		}
		client := startHostedMCPClient(t, ctx, requireHostedMCPStdioServer(t, records, hostedMCPServerLatest))
		t.Cleanup(func() {
			if err := client.Close(); err != nil {
				t.Error(err)
			}
		})
		list, err := client.ListTools(ctx, nil)
		if err != nil || len(list.Tools) != 25 || list.NextCursor != "" ||
			!sdkToolListContains(list.Tools, "compozy__tool_call") {
			t.Fatalf("catalog = %v, %v", list, err)
		}
		waitForRuntimeCondition(
			t,
			"large MCP discovery",
			45*time.Second,
			func() bool { return activationSessionHasTool(ctx, h, active.ID, "mcp__fixture__echo") },
		)
		result := callToolOnActivationClient(
			t,
			ctx,
			client,
			"compozy__tool_call",
			map[string]any{"tool_id": "mcp__fixture__echo", "arguments": map[string]any{"message": "catalog echo"}},
		)
		if !strings.Contains(
			fmt.Sprint(result.StructuredContent)+strings.Join(sdkCallToolTextContent(result), ""),
			"catalog echo",
		) {
			t.Fatal("missing echo result")
		}
		invalid := callHostedTool(
			t,
			ctx,
			client,
			toolspkg.ToolIDToolCall,
			"invalid",
			map[string]any{"tool_id": "mcp__fixture__echo", "arguments": map[string]any{"message": 7}},
		)
		if !invalid.IsError || !strings.Contains(fmt.Sprint(invalid.StructuredContent), "input_schema") ||
			!strings.Contains(strings.Join(sdkCallToolTextContent(invalid), ""), "schema_invalid:") {
			t.Fatalf("invalid result = %+v", invalid)
		}
	})
	t.Run("Should retain skill access in a child and a subagent [IT-009]", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		const agent = "catalog-parent"
		const worker = "catalog-worker"
		path := filepath.Join(t.TempDir(), "catalog.json")
		// The parent must delegate during its active turn. Each runtime lists its own hosted tools.
		call := func(id, tool, input string) acpmock.Step {
			return acpmock.Step{
				Kind: acpmock.StepKindNativeToolCall, ToolCallID: id, ToolID: tool, RawInput: json.RawMessage(input),
			}
		}
		writeSessionOriginFixture(t, path, acpmock.Fixture{
			Version: acpmock.FixtureVersion,
			Agents: []acpmock.AgentFixture{
				codexAgent(agent, acpmock.TurnFixture{
					Name: "parent", Match: acpmock.TurnMatch{UserText: "start both"},
					Steps: []acpmock.Step{
						call("spawn", "compozy__tool_call", `{"tool_id":"compozy__session_spawn","arguments":{
							"agent_name":"catalog-worker","ttl_seconds":600,"auto_stop_on_parent":false,"inherit_permissions":true
						}}`),
						call("targets", "compozy__subagent_capabilities", "{}"),
						call(
							"delegate",
							"compozy__subagent_delegate",
							`{"task":"read skill","target":{"agent":"catalog-worker"}}`,
						),
						{Kind: acpmock.StepKindAssistant, Text: "Started both sessions."},
					},
				}, acpmock.TurnFixture{
					Name: "wake", Match: acpmock.TurnMatch{TurnSource: "synthetic"},
					Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Received the result."}},
				}),
				codexAgent(worker, acpmock.TurnFixture{
					// The delegated prompt includes a sender header. The child gets the task alone.
					Name: "skill", Match: acpmock.TurnMatch{UserTextContains: "read skill"},
					Steps: []acpmock.Step{
						call("worker-skill", "compozy__skill_view", `{"name":"compozy"}`),
						{Kind: acpmock.StepKindAssistant, Text: "Read the skill."},
					},
				}),
			},
		})
		upstream := httptest.NewServer(mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler())
		t.Cleanup(upstream.Close)
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{FixturePath: path, FixtureAgent: agent, AgentName: agent, ProviderName: "codex"},
				{FixturePath: path, FixtureAgent: worker, AgentName: worker, ProviderName: "codex"},
			},
			ConfigSeed: seed,
		})
		var servers []string
		for i := range 13 {
			name := fmt.Sprintf("fixture%02d", i)
			addServer(ctx, t, h, name, upstream.URL)
			servers = append(servers, name)
		}
		creator := createFixtureBackedSession(t, ctx, h, agent, "catalog-creator")
		parent, err := h.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName: agent, WorkspacePath: h.WorkspaceRoot, Name: "catalog-parent", ParentSessionID: creator.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if parent.Lineage == nil || parent.Lineage.Kind != store.LineageKindProvenance {
			t.Fatalf("created parent lineage = %+v", parent.Lineage)
		}
		if _, err := h.WaitForSessionActive(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.PromptSession(ctx, parent.ID, "start both"); err != nil {
			t.Fatal(err)
		}
		page, err := h.SessionTranscript(ctx, parent.ID)
		if err != nil {
			t.Fatal(err)
		}
		var childID, subID string
		for _, entry := range page.Entries {
			for _, part := range entry.Message.Parts {
				if part.ToolCallID != "spawn" && part.ToolCallID != "delegate" {
					continue
				}
				var envelope struct {
					Raw struct {
						Output struct {
							SessionID      string `json:"session_id"`
							ChildSessionID string `json:"child_session_id"`
						} `json:"raw_output"`
					} `json:"raw"`
				}
				if err := jsonv2.Unmarshal(part.Output, &envelope); err != nil || part.State != "output-available" {
					t.Fatalf("%s failed with state %s: %v", part.ToolCallID, part.State, err)
				}
				if part.ToolCallID == "spawn" {
					childID = envelope.Raw.Output.SessionID
				} else {
					subID = envelope.Raw.Output.ChildSessionID
				}
			}
		}
		if childID == "" || subID == "" || subID == childID {
			t.Fatal("expected distinct child and subagent sessions")
		}
		for _, id := range []string{parent.ID, childID, subID} {
			info, err := h.GetSession(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if info.Lineage == nil {
				t.Fatalf("session %s has no lineage", id)
			}
			got := info.Lineage.PermissionPolicy.MCPServers
			slices.Sort(got)
			if !slices.Equal(got, servers) {
				t.Fatalf("session %s MCP servers = %v, want %v", id, got, servers)
			}
		}
		if _, err := h.PromptSession(ctx, childID, "read skill"); err != nil {
			t.Fatal(err)
		}
		requireCatalogSkillResult(t, "child", mustSessionTranscript(t, ctx, h, childID))
		waitForRuntimeCondition(t, "catalog subagent completion", 30*time.Second, func() bool {
			rows := readSubagentsHTTP(t, ctx, h, parent.ID).Subagents
			if len(rows) != 1 || !store.IsSubagentStatusTerminal(rows[0].Status) {
				return false
			}
			if rows[0].Status != store.SubagentStatusCompleted {
				t.Fatalf("catalog subagent ended with status %s", rows[0].Status)
			}
			return true
		})
		requireCatalogSkillResult(t, "subagent", mustSessionTranscript(t, ctx, h, subID))
	})
}

func requireCatalogSkillResult(t *testing.T, role string, page compozycontract.SessionTranscriptResponse) {
	t.Helper()
	for _, entry := range page.Entries {
		for _, part := range entry.Message.Parts {
			if part.ToolCallID != "worker-skill" {
				continue
			}
			if part.Type != "tool-compozy__skill_view" || part.State != "output-available" {
				t.Fatalf("%s skill call has type %q and state %q", role, part.Type, part.State)
			}
			var envelope struct {
				Raw struct {
					Output struct {
						Skill   compozycontract.SkillPayload `json:"skill"`
						Content string                       `json:"content"`
					} `json:"raw_output"`
				} `json:"raw"`
			}
			if err := jsonv2.Unmarshal(part.Output, &envelope); err != nil {
				t.Fatalf("decode %s skill result: %v", role, err)
			}
			if envelope.Raw.Output.Skill.Name != "compozy" || envelope.Raw.Output.Content == "" {
				t.Fatalf("%s did not receive the compozy skill content", role)
			}
			return
		}
	}
	t.Fatalf("%s transcript has no skill call", role)
}

func TestDaemonE2EHostedMCPProjectsAndCallsNonBootstrapNativeTool(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should project and call a non-bootstrap native tool over hosted MCP stdio", func(t *testing.T) {
		t.Parallel()

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{
					FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
					FixtureAgent: "hosted-native",
					AgentName:    "mock-hosted-native",
				},
			},
			Workspace: e2etest.WorkspaceSeedOptions{
				ApprovedFiles: []string{".compozy/config.toml"},
				Files: map[string]string{
					".compozy/config.toml": `[[hooks.declarations]]
name = "native-create-input"
event = "tool.pre_call"
mode = "sync"
required = true
command = "/bin/echo"
args = ['{"tool_input":{"scope":"workspace","name":"hostednative-created",` +
						`"provider":"acpmock","prompt":"Hook approved native agent"}}']
matcher = {tool_id = "compozy__agent_create"}

[[hooks.declarations]]
name = "native-create-output"
event = "tool.post_call"
mode = "sync"
required = true
command = "/bin/echo"
args = ['{}']
matcher = {tool_id = "compozy__agent_create"}

[[hooks.declarations]]
name = "native-read-denial"
event = "tool.pre_call"
mode = "sync"
required = true
command = "/bin/echo"
args = ['{"deny":true,"deny_reason":"Use the workspace catalog"}']
matcher = {tool_id = "compozy__workspace_info"}

[[hooks.declarations]]
name = "native-list-error"
event = "tool.post_error"
mode = "sync"
required = true
command = "/bin/echo"
args = ['{"error":"Choose a supported loop run status"}']
matcher = {tool_id = "compozy__loop_runs"}
`,
				},
			},
		})

		registration, ok := harness.MockAgentRegistration("mock-hosted-native")
		if !ok {
			t.Fatal("MockAgentRegistration(mock-hosted-native) = missing, want present")
		}

		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		session, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName:     "mock-hosted-native",
			Name:          "hosted-native-session",
			WorkspacePath: harness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatalf("CreateSession(hosted-native) error = %v", err)
		}
		waitForRuntimeCondition(t, "hosted-native session visible", 5*time.Second, func() bool {
			current, getErr := harness.GetSession(ctx, session.ID)
			return getErr == nil && current.ID == session.ID
		})
		bindFixtureBackedSession(t, ctx, harness, session, "noop")
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(hosted-native) error = %v", err)
		}
		hostedServer := requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerEarliest)
		client := startHostedMCPClient(t, ctx, hostedServer)
		defer func() {
			if closeErr := client.Close(); closeErr != nil {
				t.Fatalf("Close(hosted MCP client) error = %v", closeErr)
			}
		}()

		list, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("ListTools(hosted MCP) error = %v", err)
		}
		agentToolID := toolspkg.ToolIDAgentCreate.String()
		if !sdkToolListContains(list.Tools, agentToolID) {
			t.Fatalf("hosted MCP tools = %#v, want non-bootstrap tool %s", sdkToolNames(list.Tools), agentToolID)
		}
		createResult, err := client.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: agentToolID,
			Arguments: map[string]any{
				"scope":    "workspace",
				"name":     "hostednative-created",
				"provider": acpmock.ProviderName,
				"prompt":   "Runtime E2E hosted native tool access",
			},
		})
		if err != nil || createResult == nil || createResult.IsError {
			t.Fatalf("CallTool(%s) = %#v, %v, want success", agentToolID, createResult, err)
		}
		agentDoc, err := os.ReadFile(
			filepath.Join(
				harness.WorkspaceRoot,
				compozyconfig.DirName,
				compozyconfig.ProfilesDirName,
				daemonDefaultProfileName,
				compozyconfig.AgentsDirName,
				"hostednative-created",
				compozyconfig.AgentDefinitionFileName,
			),
		)
		if err != nil || !strings.Contains(string(agentDoc), "Hook approved native agent") {
			t.Fatalf("created agent doc = %q, %v; want pre-call patched prompt", string(agentDoc), err)
		}
		for _, call := range []struct {
			tool   toolspkg.ToolID
			input  map[string]any
			reason string
		}{
			{tool: toolspkg.ToolIDWorkspaceInfo, input: map[string]any{}, reason: "hook_denied"},
			{tool: toolspkg.ToolIDLoopRuns, input: map[string]any{"status": "bogus"}, reason: "schema_invalid"},
			{tool: toolspkg.ToolIDMonitorCreate, input: map[string]any{
				"kind": "timer", "description": strings.Repeat("PRIVATE_SENTINEL", 20), "delay_seconds": 10,
			}, reason: "schema_invalid"},
		} {
			t.Run("Should refuse "+call.tool.String(), func(t *testing.T) {
				result, err := client.CallTool(
					ctx,
					&sdkmcp.CallToolParams{Name: call.tool.String(), Arguments: call.input},
				)
				if err != nil || result == nil || !result.IsError {
					t.Fatalf("CallTool(%s) = %#v, %v, want a structured refusal", call.tool, result, err)
				}
				encoded, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(encoded), call.reason) {
					t.Fatalf("CallTool(%s) = %s, want %s", call.tool, encoded, call.reason)
				}
				if call.tool == toolspkg.ToolIDMonitorCreate {
					for _, field := range []string{"operator_cause", "description", "200", "operator_recovery"} {
						if !strings.Contains(string(encoded), field) {
							t.Fatalf("hosted monitor refusal = %s, missing safe correction %q", encoded, field)
						}
					}
					if strings.Contains(string(encoded), "PRIVATE_SENTINEL") {
						t.Fatal("hosted monitor refusal leaked submitted content")
					}
				}
			})
		}
		var hookRuns []compozycontract.HookRunPayload
		if err := harness.CLI.RunJSON(ctx, &hookRuns, "hooks", "runs", "--session", session.ID,
			"--workspace", harness.WorkspaceID, "--last", "20", "-o", "json"); err != nil {
			t.Fatal(err)
		}
		counts := make(map[string]int)
		for _, run := range hookRuns {
			counts[run.HookName]++
		}
		events, err := harness.SessionEvents(ctx, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		dispatched := make(map[string]int)
		for _, event := range events.Events {
			if event.Type == eventspkg.HookDispatchComplete {
				dispatched[event.HookName]++
			}
		}
		for _, name := range []string{"native-create-input", "native-create-output", "native-read-denial", "native-list-error"} {
			if counts[name] != 1 || dispatched[name] != 1 {
				t.Errorf(
					"persisted %s runs/events = %d/%d, want 1/1; runs = %#v",
					name,
					counts[name],
					dispatched[name],
					hookRuns,
				)
			}
		}
		if err := harness.CaptureMockAgentDiagnostics(registration); err != nil {
			t.Fatalf("CaptureMockAgentDiagnostics() error = %v", err)
		}
	})

	t.Run("Should expose the real session projection to the managed provider protocol", func(t *testing.T) {
		t.Parallel()

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
				FixtureAgent: "hosted-native",
				AgentName:    "mock-hosted-provider-legacy",
			}},
		})
		registration, ok := harness.MockAgentRegistration("mock-hosted-provider-legacy")
		if !ok {
			t.Fatal("MockAgentRegistration(mock-hosted-provider-legacy) = missing, want present")
		}

		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		createBoundFixtureBackedSession(t, ctx, harness, "mock-hosted-provider-legacy", "hosted-provider-legacy")
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(hosted-provider-legacy) error = %v", err)
		}
		stdio := requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerEarliest)
		firstToolNames := listLegacyHostedMCPTools(
			t,
			ctx,
			stdio,
		)
		if !slices.Contains(firstToolNames, toolspkg.ToolIDLoopRuns.String()) {
			t.Fatalf(
				"first legacy hosted MCP tools = %#v, want %s",
				firstToolNames,
				toolspkg.ToolIDLoopRuns,
			)
		}
	})

	t.Run("Should round trip provider model curation across CLI HTTP and hosted native tools", func(t *testing.T) {
		t.Parallel()

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				provider := cfg.Providers["codex"]
				provider.Models.Discovery.Enabled = new(false)
				cfg.Providers["codex"] = provider
			}},
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
				FixtureAgent: "hosted-native",
				AgentName:    "mock-provider-models",
			}},
		})

		registration, ok := harness.MockAgentRegistration("mock-provider-models")
		if !ok {
			t.Fatal("MockAgentRegistration(mock-provider-models) = missing, want present")
		}

		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()

		createBoundFixtureBackedSession(t, ctx, harness, "mock-provider-models", "provider-models-session")
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(provider-models) error = %v", err)
		}
		client := startHostedMCPClient(
			t,
			ctx,
			requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerEarliest),
		)
		defer func() {
			if closeErr := client.Close(); closeErr != nil {
				t.Fatalf("Close(hosted provider-models MCP client) error = %v", closeErr)
			}
		}()

		tools, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("ListTools(hosted provider-models MCP) error = %v", err)
		}
		for _, toolID := range []toolspkg.ToolID{
			toolspkg.ToolIDProviderModelsList,
			toolspkg.ToolIDProviderModelsRefresh,
			toolspkg.ToolIDProviderModelsCurate,
		} {
			if !sdkToolListContains(tools.Tools, toolID.String()) {
				t.Fatalf("hosted MCP tools = %#v, want %s", sdkToolNames(tools.Tools), toolID)
			}
		}

		var refresh compozycontract.ProviderModelRefreshResponse
		if err := harness.CLI.RunJSON(
			ctx,
			&refresh,
			"provider",
			"models",
			"refresh",
			"codex",
			"--source",
			"builtin",
			"--force",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI provider models refresh error = %v", err)
		}
		if len(refresh.Sources) != 1 || refresh.Sources[0].SourceID != "builtin" {
			t.Fatalf("CLI provider models refresh = %#v, want builtin status", refresh)
		}

		baselineStatus, baselineModels := providerModelListHTTP(t, ctx, harness, "codex", "all")
		if baselineStatus != http.StatusOK {
			t.Fatalf("HTTP baseline models status = %d", baselineStatus)
		}
		baselineSol := requireProviderModelPayload(t, baselineModels.Models, "gpt-5.6-sol")

		var hidden compozycontract.ProviderModelCurationResponse
		if err := harness.CLI.RunJSON(
			ctx,
			&hidden,
			"provider",
			"models",
			"set",
			"codex",
			"gpt-5.6-sol",
			"--hidden=true",
			"--featured=true",
			"--default-effort=max",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI provider models set error = %v", err)
		}
		if !hidden.Apply.Applied || !hidden.Model.Hidden || hidden.Model.DefaultReasoningEffort == nil ||
			*hidden.Model.DefaultReasoningEffort != compozycontract.ReasoningEffort("max") {
			t.Fatalf("CLI provider models set = %#v, want applied hidden max", hidden)
		}

		status, curatedHTTP := providerModelListHTTP(t, ctx, harness, "codex", "")
		if status != http.StatusOK {
			t.Fatalf("HTTP curated provider models status = %d, want %d", status, http.StatusOK)
		}
		if providerModelPayloadExists(curatedHTTP.Models, "gpt-5.6-sol") {
			t.Fatalf("HTTP curated provider models = %#v, want hidden Sol absent", curatedHTTP.Models)
		}
		status, allHTTP := providerModelListHTTP(t, ctx, harness, "codex", "all")
		if status != http.StatusOK {
			t.Fatalf("HTTP all provider models status = %d, want %d", status, http.StatusOK)
		}
		solHTTP := requireProviderModelPayload(t, allHTTP.Models, "gpt-5.6-sol")
		assertCanonicalHiddenSolPayload(t, solHTTP, baselineSol)

		var nativeAll compozycontract.ProviderModelListResponse
		callHostedMCPToolJSON(
			t,
			ctx,
			client,
			toolspkg.ToolIDProviderModelsList.String(),
			map[string]any{"provider_id": "codex", "view": "all", "result_view": "full"},
			&nativeAll,
		)
		solNative := requireProviderModelPayload(t, nativeAll.Models, "gpt-5.6-sol")
		if !reflect.DeepEqual(solNative, solHTTP) {
			t.Fatalf("native Sol = %#v, want HTTP payload %#v", solNative, solHTTP)
		}

		var unhidden compozycontract.ProviderModelCurationResponse
		callHostedMCPToolJSON(
			t,
			ctx,
			client,
			toolspkg.ToolIDProviderModelsCurate.String(),
			map[string]any{
				"provider_id": "codex",
				"model_id":    "gpt-5.6-sol",
				"hidden":      false,
			},
			&unhidden,
		)
		if !unhidden.Apply.Applied || unhidden.Model.Hidden || !unhidden.Model.Curated {
			t.Fatalf("native provider model curation = %#v, want visible curated Sol", unhidden)
		}

		var nativeCurated compozycontract.ProviderModelListResponse
		callHostedMCPToolJSON(
			t,
			ctx,
			client,
			toolspkg.ToolIDProviderModelsList.String(),
			map[string]any{"provider_id": "codex", "result_view": "full"},
			&nativeCurated,
		)
		solCuratedNative := requireProviderModelPayload(t, nativeCurated.Models, "gpt-5.6-sol")

		var cliCurated compozycontract.ProviderModelListResponse
		if err := harness.CLI.RunJSON(
			ctx,
			&cliCurated,
			"provider",
			"models",
			"list",
			"codex",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI provider models list error = %v", err)
		}
		solCLI := requireProviderModelPayload(t, cliCurated.Models, "gpt-5.6-sol")
		if !reflect.DeepEqual(solCLI, solCuratedNative) {
			t.Fatalf("CLI Sol = %#v, want native payload %#v", solCLI, solCuratedNative)
		}
	})
}

func TestDaemonE2EWorkspaceAccessModeAndConsentMatrix(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	fixturePath := mockFixturePath(t, "workspace_access_fixture.json")
	agentNames := []string{
		"mock-cross-deny",
		"mock-cross-once",
		"mock-cross-session",
		"mock-cross-reject",
		"mock-cross-all",
	}
	mockAgents := make([]e2etest.MockAgentSpec, 0, len(agentNames))
	for _, agentName := range agentNames {
		fixtureAgent := "hosted-reads"
		switch agentName {
		case "mock-cross-deny":
			fixtureAgent = "hosted-deny"
		case "mock-cross-all":
			fixtureAgent = "hosted-all"
		}
		mockAgents = append(mockAgents, e2etest.MockAgentSpec{
			FixturePath:  fixturePath,
			FixtureAgent: fixtureAgent,
			AgentName:    agentName,
		})
	}
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: mockAgents})
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	sourceWorkspaceID := harness.WorkspaceID
	target, err := harness.ResolveWorkspace(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("ResolveWorkspace(target) error = %v", err)
	}
	harness.WorkspaceID = sourceWorkspaceID
	var (
		onceSession       compozycontract.SessionPayload
		sessionConsent    compozycontract.SessionPayload
		approveAllSession compozycontract.SessionPayload
	)

	t.Run("Should hard-deny deny-all without prompting", func(t *testing.T) {
		denySession, denyClient := newWorkspaceAccessHostedSession(
			t,
			ctx,
			harness,
			"mock-cross-deny",
			"cross-deny",
		)
		denied := callWorkspaceAccessTool(t, ctx, denyClient, "cross-deny-1", target.ID)
		assertWorkspaceAccessDeniedResult(t, denied)
		assertSessionPermissionEventCount(t, ctx, harness, denySession.ID, 0)
		waitForRuntimeCondition(t, "deny-all workspace access audit", 5*time.Second, func() bool {
			return workspaceAccessAuditExists(
				t,
				ctx,
				harness,
				denySession.ID,
				target.ID,
				workspaceaccess.SeamTool,
				workspaceaccess.SourceDenied,
				"workspace.access_denied",
			)
		})
	})

	t.Run("Should consume allow-once consent only for one call", func(t *testing.T) {
		var onceClient *sdkmcp.ClientSession
		onceSession, onceClient = newWorkspaceAccessHostedSession(
			t,
			ctx,
			harness,
			"mock-cross-once",
			"cross-once",
		)
		firstOnce := callWorkspaceAccessToolWithDecision(
			t,
			ctx,
			harness,
			onceSession.ID,
			onceClient,
			"cross-once-1",
			target.ID,
			"allow-once",
		)
		assertWorkspaceAccessAllowedResult(t, firstOnce)
		secondOnce := callWorkspaceAccessToolWithDecision(
			t,
			ctx,
			harness,
			onceSession.ID,
			onceClient,
			"cross-once-2",
			target.ID,
			"reject-always",
		)
		assertWorkspaceAccessDeniedResult(t, secondOnce)
		waitForRuntimeCondition(t, "allow-once workspace access audits", 5*time.Second, func() bool {
			return workspaceAccessAuditCount(
				t,
				ctx,
				harness,
				onceSession.ID,
				target.ID,
				workspaceaccess.SeamTool,
				workspaceaccess.SourceDenied,
				"workspace.access_denied",
			) == 2
		})
	})

	t.Run("Should reuse remembered read consent within one live session", func(t *testing.T) {
		var sessionClient *sdkmcp.ClientSession
		sessionConsent, sessionClient = newWorkspaceAccessHostedSession(
			t,
			ctx,
			harness,
			"mock-cross-session",
			"cross-session",
		)
		allowedSession := callWorkspaceAccessToolWithDecision(
			t,
			ctx,
			harness,
			sessionConsent.ID,
			sessionClient,
			"cross-session-1",
			target.ID,
			"allow-always",
		)
		assertWorkspaceAccessAllowedResult(t, allowedSession)
		assertWorkspaceAccessAllowedResult(
			t,
			callWorkspaceAccessTool(t, ctx, sessionClient, "cross-session-2", target.ID),
		)
	})

	t.Run("Should reuse read consent in a new session and keep rejection session-scoped", func(t *testing.T) {
		newSessionConsent, newSessionClient := newWorkspaceAccessHostedSession(
			t,
			ctx,
			harness,
			"mock-cross-session",
			"cross-session-new",
		)
		assertWorkspaceAccessAllowedResult(t,
			callWorkspaceAccessTool(t, ctx, newSessionClient, "cross-session-new-1", target.ID))
		assertSessionPermissionEventCount(t, ctx, harness, newSessionConsent.ID, 0)

		rejectSession, rejectClient := newWorkspaceAccessHostedSession(
			t,
			ctx,
			harness,
			"mock-cross-reject",
			"cross-reject",
		)
		rejectedSession := callWorkspaceAccessToolWithDecision(
			t,
			ctx,
			harness,
			rejectSession.ID,
			rejectClient,
			"cross-reject-1",
			target.ID,
			"reject-always",
		)
		assertWorkspaceAccessDeniedResult(t, rejectedSession)
		assertWorkspaceAccessDeniedResult(
			t,
			callWorkspaceAccessTool(t, ctx, rejectClient, "cross-reject-2", target.ID),
		)
	})

	t.Run("Should allow approve-all without prompting", func(t *testing.T) {
		var approveAllClient *sdkmcp.ClientSession
		approveAllSession, approveAllClient = newWorkspaceAccessHostedSession(
			t,
			ctx,
			harness,
			"mock-cross-all",
			"cross-all",
		)
		assertWorkspaceAccessAllowedResult(
			t,
			callWorkspaceAccessTool(t, ctx, approveAllClient, "cross-all-1", target.ID),
		)
		assertSessionPermissionEventCount(t, ctx, harness, approveAllSession.ID, 0)
	})

	t.Run("Should preserve CLI and spawn workspace policy parity", func(t *testing.T) {
		if onceSession.ID == "" {
			onceSession, _ = newWorkspaceAccessHostedSession(t, ctx, harness, "mock-cross-once", "cross-once")
		}
		if approveAllSession.ID == "" {
			approveAllSession, _ = newWorkspaceAccessHostedSession(t, ctx, harness, "mock-cross-all", "cross-all")
		}
		assertWorkspaceAccessAgentCLIParity(t, ctx, harness, onceSession, approveAllSession, target.ID)
		assertWorkspaceAccessSpawnParity(t, ctx, harness, onceSession, approveAllSession, target.ID)
	})
}

func newWorkspaceAccessHostedSession(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	agentName string,
	name string,
) (compozycontract.SessionPayload, *sdkmcp.ClientSession) {
	t.Helper()

	active := createBoundFixtureBackedSession(t, ctx, harness, agentName, name)
	registration, ok := harness.MockAgentRegistration(agentName)
	if !ok {
		t.Fatalf("MockAgentRegistration(%q) = missing", agentName)
	}
	diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
	if err != nil {
		t.Fatalf("ReadDiagnostics(%q) error = %v", agentName, err)
	}
	sessionDiagnostics := acpmock.DiagnosticsForCompozySession(diagnostics, active.ID)
	client := startHostedMCPClient(
		t,
		ctx,
		requireHostedMCPStdioServer(t, sessionDiagnostics, hostedMCPServerLatest),
	)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close(hosted workspace-access MCP client) error = %v", err)
		}
	})
	return active, client
}

func callWorkspaceAccessTool(
	t testing.TB,
	ctx context.Context,
	client *sdkmcp.ClientSession,
	toolCallID string,
	targetWorkspaceID string,
) *sdkmcp.CallToolResult {
	t.Helper()
	return callHostedTool(
		t,
		ctx,
		client,
		toolspkg.ToolIDWorkspaceInfo,
		toolCallID,
		map[string]any{"workspace": strings.TrimSpace(targetWorkspaceID)},
	)
}

func callHostedTool(
	t testing.TB,
	ctx context.Context,
	client *sdkmcp.ClientSession,
	toolID toolspkg.ToolID,
	toolCallID string,
	arguments map[string]any,
) *sdkmcp.CallToolResult {
	t.Helper()

	call := &sdkmcp.CallToolParams{
		Meta:      sdkmcp.Meta{"toolCallId": toolCallID},
		Name:      toolID.String(),
		Arguments: arguments,
	}
	result, err := client.CallTool(ctx, call)
	if err != nil {
		t.Fatalf("CallTool(%s) error = %v", toolID, err)
	}
	return result
}

func callWorkspaceAccessToolWithDecision(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	client *sdkmcp.ClientSession,
	toolCallID string,
	targetWorkspaceID string,
	decision string,
) *sdkmcp.CallToolResult {
	t.Helper()

	type callOutcome struct {
		result *sdkmcp.CallToolResult
		err    error
	}
	outcomeCh := make(chan callOutcome, 1)
	go func() {
		call := &sdkmcp.CallToolParams{
			Meta:      sdkmcp.Meta{"toolCallId": toolCallID},
			Name:      toolspkg.ToolIDWorkspaceInfo.String(),
			Arguments: map[string]any{"workspace": strings.TrimSpace(targetWorkspaceID)},
		}
		result, err := client.CallTool(ctx, call)
		outcomeCh <- callOutcome{result: result, err: err}
	}()
	approved := false
	var lastApprovalErr error
	promptDeadline := time.NewTimer(5 * time.Second)
	defer promptDeadline.Stop()
	promptPoll := time.NewTicker(25 * time.Millisecond)
	defer promptPoll.Stop()
	for !approved {
		select {
		case outcome := <-outcomeCh:
			raw, marshalErr := json.Marshal(outcome.result)
			if marshalErr != nil {
				raw = []byte("<unavailable>")
			}
			t.Fatalf(
				"workspace access call returned before prompt: result=%s err=%v last_approval_error=%v",
				raw,
				outcome.err,
				lastApprovalErr,
			)
		case <-promptDeadline.C:
			t.Fatal("timed out waiting for workspace access permission event")
		case <-ctx.Done():
			t.Fatalf("workspace access permission context ended: %v", ctx.Err())
		case <-promptPoll.C:
		}
		lastApprovalErr = harness.ApproveSessionPermission(ctx, sessionID, compozycontract.ApproveSessionRequest{
			RequestID: toolCallID,
			Decision:  decision,
		})
		approved = lastApprovalErr == nil
	}
	select {
	case outcome := <-outcomeCh:
		if outcome.err != nil {
			t.Fatalf("CallTool(%s) error = %v", toolspkg.ToolIDWorkspaceInfo, outcome.err)
		}
		return outcome.result
	case <-ctx.Done():
		t.Fatalf("CallTool(%s) did not complete: %v", toolspkg.ToolIDWorkspaceInfo, ctx.Err())
		return nil
	}
}

func assertWorkspaceAccessAllowedResult(t testing.TB, result *sdkmcp.CallToolResult) {
	t.Helper()
	if result == nil || result.IsError {
		t.Fatalf("workspace access result = %#v, want success", result)
	}
}

func assertWorkspaceAccessDeniedResult(t testing.TB, result *sdkmcp.CallToolResult) {
	t.Helper()
	if result == nil || !result.IsError {
		t.Fatalf("workspace access result = %#v, want denied tool result", result)
	}
	if len(result.Content) != 1 {
		t.Fatalf("workspace access result content = %#v, want one error text item", result.Content)
	}
	content, ok := result.Content[0].(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("workspace access result content[0] = %T, want *sdkmcp.TextContent", result.Content[0])
	}
	// Each public refusal identifies the rule or the operator decision.
	if !strings.Contains(content.Text, string(toolspkg.ReasonWorkspaceAccessDenied)) ||
		!strings.Contains(
			content.Text,
			" denied: ",
		) || (!strings.Contains(content.Text, "Deny all") && !strings.Contains(content.Text, "operator refused")) {
		t.Fatalf("workspace access result text = %q, want the canonical axis denial", content.Text)
	}
	if strings.Contains(content.Text, workspaceaccess.DenialHint) {
		t.Fatalf("workspace access result text = %q, want internal denial hint redacted", content.Text)
	}
}

func assertSessionPermissionEventCount(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	want int,
) {
	t.Helper()
	if want > 0 {
		waitForRuntimeCondition(t, "session permission event count", 5*time.Second, func() bool {
			return sessionPermissionEventCount(t, ctx, harness, sessionID) == want
		})
		return
	}
	count := sessionPermissionEventCount(t, ctx, harness, sessionID)
	if count != want {
		t.Fatalf("session %q permission event count = %d, want %d", sessionID, count, want)
	}
}

func sessionPermissionEventCount(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) int {
	t.Helper()

	response, err := harness.SessionEvents(ctx, sessionID)
	if err != nil {
		t.Fatalf("SessionEvents(%q) error = %v", sessionID, err)
	}
	count := 0
	for _, event := range decodeAgentEvents(t, response.Events) {
		if event.Type == "permission" {
			count++
		}
	}
	return count
}

func workspaceAccessAuditExists(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	targetWorkspaceID string,
	seam workspaceaccess.Seam,
	source workspaceaccess.DecisionSource,
	eventType string,
) bool {
	t.Helper()
	return workspaceAccessAuditCount(
		t,
		ctx,
		harness,
		sessionID,
		targetWorkspaceID,
		seam,
		source,
		eventType,
	) > 0
}

func workspaceAccessAuditCount(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	targetWorkspaceID string,
	seam workspaceaccess.Seam,
	source workspaceaccess.DecisionSource,
	eventType string,
) int {
	t.Helper()

	path := "/api/logs?workspace_id=" + url.QueryEscape(harness.WorkspaceID) +
		"&type=" + url.QueryEscape(eventType) + "&limit=100"
	var logs compozycontract.LogsListResponse
	if err := harness.UDSJSON(ctx, http.MethodGet, path, nil, &logs); err != nil {
		t.Fatalf("UDSJSON(workspace access logs) error = %v", err)
	}
	count := 0
	for _, event := range logs.Events {
		if event.SessionID != sessionID || event.Type != eventType {
			continue
		}
		var payload workspaceAccessAuditPayload
		if err := json.Unmarshal(event.Content, &payload); err != nil {
			t.Fatalf("decode matching workspace access audit event %q: %v", event.Content, err)
		}
		if payload.TargetWorkspaceID == targetWorkspaceID && payload.Seam == seam && payload.Source == source {
			count++
		}
	}
	return count
}

func assertWorkspaceAccessAgentCLIParity(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	approveReads compozycontract.SessionPayload,
	approveAll compozycontract.SessionPayload,
	targetWorkspaceID string,
) {
	t.Helper()

	const loopName = "cross-workspace-cli-parity"
	definition := loopEventsDefinition()
	definition.Meta.Name = loopName
	definition.Graph.Nodes[0].Params["agent"] = approveAll.AgentName
	if err := harness.UDSJSON(
		ctx,
		http.MethodPost,
		"/api/workspaces/"+url.PathEscape(targetWorkspaceID)+"/loops",
		compozycontract.CreateLoopRequest{Definition: &definition},
		&compozycontract.LoopResponse{},
	); err != nil {
		t.Fatalf("create cross-workspace CLI parity loop error = %v", err)
	}

	readEnv := map[string]string{
		agentidentity.EnvSessionID: approveReads.ID,
		agentidentity.EnvAgent:     approveReads.AgentName,
	}
	_, deniedStderr, err := harness.CLI.RunInDirWithEnv(
		ctx,
		harness.WorkspaceRoot,
		readEnv,
		"loop",
		"run",
		"--workspace",
		targetWorkspaceID,
		"--name",
		loopName,
		"--dry-run",
		"--no-prompt",
		"-o",
		"json",
	)
	exitErr, exitErrMatched := errors.AsType[*exec.ExitError](err)
	if !exitErrMatched || exitErr.ExitCode() != agentidentity.ExitUnauthorized {
		t.Fatalf(
			"approve-reads CLI error = %v, want exit %d; stderr=%s",
			err,
			agentidentity.ExitUnauthorized,
			deniedStderr,
		)
	}
	if !strings.Contains(deniedStderr, workspaceaccess.DenialHint) {
		t.Fatalf("approve-reads CLI stderr = %q, want denial hint", deniedStderr)
	}

	allEnv := map[string]string{
		agentidentity.EnvSessionID: approveAll.ID,
		agentidentity.EnvAgent:     approveAll.AgentName,
	}
	stdout, stderr, err := harness.CLI.RunInDirWithEnv(
		ctx,
		harness.WorkspaceRoot,
		allEnv,
		"loop",
		"run",
		"--workspace",
		targetWorkspaceID,
		"--name",
		loopName,
		"--dry-run",
		"--no-prompt",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("approve-all CLI error = %v; stderr=%s", err, stderr)
	}
	var payload struct {
		ResolutionSource string `json:"resolution_source"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("json.Unmarshal(approve-all CLI) error = %v; stdout=%s", err, stdout)
	}
	if payload.ResolutionSource != "cross_workspace_attempt" {
		t.Fatalf("approve-all CLI resolution_source = %q, want cross_workspace_attempt", payload.ResolutionSource)
	}
}

func assertWorkspaceAccessSpawnParity(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	approveReads compozycontract.SessionPayload,
	approveAll compozycontract.SessionPayload,
	targetWorkspaceID string,
) {
	t.Helper()

	readEnv := map[string]string{
		agentidentity.EnvSessionID: approveReads.ID,
		agentidentity.EnvAgent:     approveReads.AgentName,
	}
	promptCountBefore := sessionPermissionEventCount(t, ctx, harness, approveReads.ID)
	_, deniedStderr, err := harness.CLI.RunInDirWithEnv(
		ctx,
		harness.WorkspaceRoot,
		readEnv,
		"spawn",
		"--agent",
		approveReads.AgentName,
		"--workspace",
		targetWorkspaceID,
		"--ttl-seconds",
		"60",
		"--idempotency-key",
		"cross-workspace-spawn-denied",
		"-o",
		"json",
	)
	if err == nil {
		t.Fatalf("approve-reads cross-workspace spawn error = nil, want denial")
	}
	exitErr, exitErrMatched := errors.AsType[*exec.ExitError](err)
	if !exitErrMatched || exitErr.ExitCode() != agentidentity.ExitUnauthorized {
		t.Fatalf(
			"approve-reads cross-workspace spawn error = %v, want exit %d; stderr=%s",
			err,
			agentidentity.ExitUnauthorized,
			deniedStderr,
		)
	}
	if !strings.Contains(deniedStderr, workspaceaccess.DenialHint) {
		t.Fatalf("approve-reads cross-workspace spawn stderr = %q, want denial hint", deniedStderr)
	}
	assertSessionPermissionEventCount(t, ctx, harness, approveReads.ID, promptCountBefore)

	allEnv := map[string]string{
		agentidentity.EnvSessionID: approveAll.ID,
		agentidentity.EnvAgent:     approveAll.AgentName,
	}
	stdout, stderr, err := harness.CLI.RunInDirWithEnv(
		ctx,
		harness.WorkspaceRoot,
		allEnv,
		"spawn",
		"--agent",
		approveAll.AgentName,
		"--workspace",
		targetWorkspaceID,
		"--ttl-seconds",
		"60",
		"--idempotency-key",
		"cross-workspace-spawn-allowed",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("approve-all cross-workspace spawn error = %v; stderr=%s", err, stderr)
	}
	var payload struct {
		Session struct {
			ID          string `json:"id"`
			WorkspaceID string `json:"workspace_id"`
		} `json:"session"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("json.Unmarshal(approve-all spawn output) error = %v; stdout=%s", err, stdout)
	}
	if payload.Session.ID == "" || payload.Session.WorkspaceID != targetWorkspaceID {
		t.Fatalf("approve-all spawn output = %#v, want child in workspace %q", payload, targetWorkspaceID)
	}
}

type hostedMCPServerSelection string

const (
	hostedMCPServerEarliest hostedMCPServerSelection = "earliest"
	hostedMCPServerLatest   hostedMCPServerSelection = "latest"
)

func requireHostedMCPStdioServer(
	t testing.TB,
	records []acpmock.DiagnosticsRecord,
	selection hostedMCPServerSelection,
) acpsdk.McpServerStdio {
	t.Helper()

	start, end, step := 0, len(records), 1
	if selection == hostedMCPServerLatest {
		start, end, step = len(records)-1, -1, -1
	} else if selection != hostedMCPServerEarliest {
		t.Fatalf("hosted MCP server selection = %q, want earliest or latest", selection)
	}
	for index := start; index != end; index += step {
		record := records[index]
		if record.LifecycleEvent != "session_new" && record.LifecycleEvent != "session_load" {
			continue
		}
		for _, server := range record.MCPServers {
			if server.Stdio == nil || server.Stdio.Name != mcppkg.HostedServerName {
				continue
			}
			return *server.Stdio
		}
	}
	t.Fatalf(
		"diagnostics = %#v, want %s session_new/session_load %s stdio MCP server",
		records,
		selection,
		mcppkg.HostedServerName,
	)
	return acpsdk.McpServerStdio{}
}

func startHostedMCPClient(
	t testing.TB,
	ctx context.Context,
	stdio acpsdk.McpServerStdio,
	options ...*sdkmcp.ClientOptions,
) *sdkmcp.ClientSession {
	t.Helper()

	if strings.TrimSpace(stdio.Command) == "" {
		t.Fatalf("hosted MCP stdio server = %#v, want command", stdio)
	}
	processCtx, stopProcess := context.WithCancel(context.WithoutCancel(ctx))
	t.Cleanup(stopProcess)
	command := exec.CommandContext(processCtx, stdio.Command, stdio.Args...)
	command.Env = append(os.Environ(), hostedMCPStdioEnv(stdio)...)
	stderr, err := os.CreateTemp(t.ArtifactDir(), "hosted-mcp-proxy-*.log")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stderr.Close(); err != nil {
			t.Error(err)
		}
	})
	command.Stderr = stderr
	opts := &sdkmcp.ClientOptions{Capabilities: &sdkmcp.ClientCapabilities{}}
	if len(options) > 0 {
		opts = options[0]
	}
	client := sdkmcp.NewClient(
		&sdkmcp.Implementation{Name: "compozy-hosted-e2e", Version: "1.0.0"},
		opts,
	)
	if opts.ToolListChangedHandler != nil {
		// go-sdk v1.8.0 caches ListTools results unconditionally after handleSend;
		// drop TTL only when tools/list_changed arrived while tools/list was in flight.
		var changed atomic.Uint64
		client.AddReceivingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
			return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
				if method == "notifications/tools/list_changed" {
					changed.Add(1)
				}
				return next(ctx, method, req)
			}
		})
		client.AddSendingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
			return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
				if method != "tools/list" {
					return next(ctx, method, req)
				}
				before := changed.Load()
				result, err := next(ctx, method, req)
				if err != nil {
					return result, err
				}
				if list, ok := result.(*sdkmcp.ListToolsResult); ok && list != nil && changed.Load() != before {
					uncached := *list
					uncached.TTLMs = 0
					return &uncached, nil
				}
				return result, nil
			}
		})
	}
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatalf("Connect(hosted MCP %q) error = %v", stdio.Command, err)
	}
	return session
}

type lockedHostedMCPBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedHostedMCPBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedHostedMCPBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func listLegacyHostedMCPTools(
	t testing.TB,
	ctx context.Context,
	stdio acpsdk.McpServerStdio,
) []string {
	t.Helper()

	if strings.TrimSpace(stdio.Command) == "" {
		t.Fatalf("hosted MCP stdio server = %#v, want command", stdio)
	}
	command := exec.CommandContext(ctx, stdio.Command, stdio.Args...)
	command.Env = append(os.Environ(), hostedMCPStdioEnv(stdio)...)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe(hosted MCP) error = %v", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe(hosted MCP) error = %v", err)
	}
	var stderr lockedHostedMCPBuffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatalf("Start(hosted MCP %q) error = %v", stdio.Command, err)
	}
	waited := false
	t.Cleanup(func() {
		if waited {
			return
		}
		if err := stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Errorf("Close(hosted MCP stdin) error = %v", err)
		}
		if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("Kill(hosted MCP process) error = %v", err)
		}
		if err := command.Wait(); err != nil && !strings.Contains(stderr.String(), "EOF") {
			t.Errorf("Wait(hosted MCP process) error = %v; stderr = %s", err, stderr.String())
		}
	})

	encoder := json.NewEncoder(stdin)
	decoder := json.NewDecoder(stdout)
	if err := encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      0,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities": map[string]any{
				"elicitation": map[string]any{
					"form": map[string]any{},
					"url":  map[string]any{},
				},
			},
			"clientInfo": map[string]string{
				"name":    "codex-mcp-client",
				"title":   "Codex",
				"version": "0.146.0",
			},
		},
	}); err != nil {
		t.Fatalf("Encode(hosted MCP initialize) error = %v", err)
	}
	var initialized struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if err := decoder.Decode(&initialized); err != nil {
		t.Fatalf("Decode(hosted MCP initialize) error = %v; stderr = %s", err, stderr.String())
	}
	if len(initialized.Error) > 0 && string(initialized.Error) != "null" {
		t.Fatalf("hosted MCP initialize error = %s", initialized.Error)
	}
	if initialized.Result.ProtocolVersion != "2025-06-18" {
		t.Fatalf(
			"hosted MCP protocol version = %q, want 2025-06-18",
			initialized.Result.ProtocolVersion,
		)
	}
	if err := encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	}); err != nil {
		t.Fatalf("Encode(hosted MCP initialized notification) error = %v", err)
	}
	if err := encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
		"params":  map[string]any{},
	}); err != nil {
		t.Fatalf("Encode(hosted MCP tools/list) error = %v", err)
	}
	var listed struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if err := decoder.Decode(&listed); err != nil {
		t.Fatalf("Decode(hosted MCP tools/list) error = %v; stderr = %s", err, stderr.String())
	}
	if len(listed.Error) > 0 && string(listed.Error) != "null" {
		t.Fatalf("hosted MCP tools/list error = %s", listed.Error)
	}

	toolNames := make([]string, 0, len(listed.Result.Tools))
	for _, tool := range listed.Result.Tools {
		toolNames = append(toolNames, tool.Name)
	}
	if err := stdin.Close(); err != nil {
		t.Fatalf("Close(hosted MCP stdin) error = %v", err)
	}
	if err := command.Wait(); err != nil && !strings.Contains(stderr.String(), "EOF") {
		t.Fatalf("Wait(hosted MCP process) error = %v; stderr = %s", err, stderr.String())
	}
	waited = true
	return toolNames
}

func hostedMCPStdioEnv(stdio acpsdk.McpServerStdio) []string {
	env := make([]string, 0, len(stdio.Env))
	for _, entry := range stdio.Env {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			continue
		}
		env = append(env, name+"="+entry.Value)
	}
	return env
}

func sdkToolListContains(tools []*sdkmcp.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func sdkToolNames(tools []*sdkmcp.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

func callHostedMCPToolJSON(
	t testing.TB,
	ctx context.Context,
	client *sdkmcp.ClientSession,
	toolID string,
	arguments map[string]any,
	destination any,
) {
	t.Helper()

	call := &sdkmcp.CallToolParams{Name: toolID, Arguments: arguments}
	result, err := client.CallTool(ctx, call)
	if err != nil {
		t.Fatalf("CallTool(%s) error = %v", toolID, err)
	}
	if result == nil || result.IsError {
		t.Fatalf(
			"CallTool(%s) result = %#v, content = %q, want successful result",
			toolID,
			result,
			sdkCallToolTextContent(result),
		)
	}
	payload, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("Marshal(CallTool(%s) structured content) error = %v", toolID, err)
	}
	if err := json.Unmarshal(payload, destination); err != nil {
		t.Fatalf("Unmarshal(CallTool(%s) structured content) error = %v; payload=%s", toolID, err, payload)
	}
}

func sdkCallToolTextContent(result *sdkmcp.CallToolResult) []string {
	if result == nil {
		return nil
	}
	content := make([]string, 0, len(result.Content))
	for _, item := range result.Content {
		text, ok := item.(*sdkmcp.TextContent)
		if ok {
			content = append(content, text.Text)
		}
	}
	return content
}

func providerModelPayloadExists(models []compozycontract.ProviderModelPayload, modelID string) bool {
	for _, model := range models {
		if model.ModelID == modelID {
			return true
		}
	}
	return false
}

func requireProviderModelPayload(
	t testing.TB,
	models []compozycontract.ProviderModelPayload,
	modelID string,
) compozycontract.ProviderModelPayload {
	t.Helper()
	for _, model := range models {
		if model.ModelID == modelID {
			return model
		}
	}
	t.Fatalf("provider model %q not found in %#v", modelID, models)
	return compozycontract.ProviderModelPayload{}
}

func assertCanonicalHiddenSolPayload(t testing.TB, model, baseline compozycontract.ProviderModelPayload) {
	t.Helper()

	wantEfforts := baseline.ReasoningEfforts

	if model.ProviderID != "codex" || model.ModelID != "gpt-5.6-sol" || model.Curated ||
		!model.Hidden || model.Deprecated != baseline.Deprecated || !model.Featured ||
		model.ReasoningSource != compozycontract.ReasoningSource("catalog") {
		t.Fatalf("Sol identity/curation payload = %#v", model)
	}
	if !validProviderModelReleaseDate(model.ReleaseDate) {
		t.Fatalf("Sol ReleaseDate = %q, want live YYYY-MM or YYYY-MM-DD metadata", model.ReleaseDate)
	}
	if model.ContextWindow == nil || *model.ContextWindow <= 0 ||
		model.MaxOutputTokens == nil || *model.MaxOutputTokens <= 0 ||
		model.SupportsTools == nil || !*model.SupportsTools ||
		model.SupportsReasoning == nil || !*model.SupportsReasoning {
		t.Fatalf("Sol capability payload = %#v", model)
	}
	for _, effort := range wantEfforts {
		if !slices.Contains(model.ReasoningEfforts, effort) {
			t.Fatalf("Sol reasoning efforts = %#v, want %q", model.ReasoningEfforts, effort)
		}
	}
	if model.DefaultReasoningEffort == nil ||
		*model.DefaultReasoningEffort != compozycontract.ReasoningEffort("max") {
		t.Fatalf("Sol reasoning payload = %#v, want default max", model)
	}
	if model.Cost == nil || model.Cost.InputPerMillion == nil || *model.Cost.InputPerMillion <= 0 ||
		model.Cost.OutputPerMillion == nil || *model.Cost.OutputPerMillion <= 0 {
		t.Fatalf("Sol cost payload = %#v, want positive live input/output prices", model.Cost)
	}
}

func validProviderModelReleaseDate(value string) bool {
	for _, layout := range []string{"2006-01-02", "2006-01"} {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}

func diagnosticStepsContainText(steps []acpmock.DiagnosticsStep, text string) bool {
	for _, step := range steps {
		if strings.Contains(step.Text, text) {
			return true
		}
	}
	return false
}

func permissionRequestIDFromSSE(event e2etest.SSEEvent) (string, bool) {
	if event.Event != "permission" || len(event.Data) == 0 {
		return "", false
	}

	var envelope struct {
		Type string `json:"type"`
		Data struct {
			RequestID string `json:"request_id"`
			Decision  string `json:"decision,omitempty"`
		} `json:"data"`
	}
	if err := json.Unmarshal(event.Data, &envelope); err != nil {
		return "", false
	}
	if envelope.Type != "data-compozy-permission" || envelope.Data.Decision != "" || envelope.Data.RequestID == "" {
		return "", false
	}
	return envelope.Data.RequestID, true
}

func streamContainsPermission(events []e2etest.SSEEvent) bool {
	for _, event := range events {
		if event.Event == "permission" {
			return true
		}
	}
	return false
}

func decodeAgentEvents(
	t testing.TB,
	events []compozycontract.SessionEventPayload,
) []compozycontract.AgentEventPayload {
	t.Helper()

	decoded := make([]compozycontract.AgentEventPayload, 0, len(events))
	for _, event := range events {
		var payload compozycontract.AgentEventPayload
		if err := json.Unmarshal(event.Content, &payload); err != nil {
			t.Fatalf("json.Unmarshal(session event %q) error = %v", event.ID, err)
		}
		decoded = append(decoded, payload)
	}
	return decoded
}

func containsAgentEvent(events []compozycontract.AgentEventPayload, want compozycontract.AgentEventPayload) bool {
	for _, event := range events {
		if want.Type != "" && event.Type != want.Type {
			continue
		}
		if want.Text != "" && event.Text != want.Text {
			continue
		}
		if want.Title != "" && event.Title != want.Title {
			continue
		}
		if want.ToolCallID != "" && event.ToolCallID != want.ToolCallID {
			continue
		}
		if want.Resource != "" && event.Resource != want.Resource {
			continue
		}
		if want.Decision != "" && event.Decision != want.Decision {
			continue
		}
		return true
	}
	return false
}

func TestDaemonE2EAgentDelegatesThroughHostedMCP(t *testing.T) {
	t.Run(
		"Should persist the agent delegate call and its subagent result in the parent transcript",
		func(t *testing.T) {
			t.Parallel()
			fixture := mockFixturePath(t, "native_tool_delegate_fixture.json")
			harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				MockAgents: []e2etest.MockAgentSpec{
					{FixturePath: fixture, FixtureAgent: "subagent-delegator", AgentName: "subagent-delegator"},
					{FixturePath: fixture, FixtureAgent: "subagent-worker", AgentName: "subagent-worker"},
				},
			})
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			parent, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
				AgentName: "subagent-delegator", WorkspacePath: harness.WorkspaceRoot,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := harness.PromptSession(ctx, parent.ID, "delegate child work"); err != nil {
				t.Fatal(err)
			}
			page, err := harness.SessionTranscript(ctx, parent.ID)
			if err != nil {
				t.Fatal(err)
			}
			var subagentID string
			for _, entry := range page.Entries {
				for _, part := range entry.Message.Parts {
					if part.ToolCallID != "delegate-child" {
						continue
					}
					if part.Type != "tool-compozy__subagent_delegate" || part.State != "output-available" {
						t.Fatalf("delegate transcript part = %#v", part)
					}
					var input struct {
						Task string `json:"task"`
					}
					if err := jsonv2.Unmarshal(part.Input, &input); err != nil || input.Task != "child work" {
						t.Fatalf("delegate input = %s, error = %v", part.Input, err)
					}
					var envelope struct {
						Raw struct {
							RawOutput json.RawMessage `json:"raw_output"`
						} `json:"raw"`
					}
					if err := jsonv2.Unmarshal(part.Output, &envelope); err != nil {
						t.Fatal(err)
					}
					var result struct {
						SubagentID      string `json:"subagent_id"`
						ParentSessionID string `json:"parent_session_id"`
						ChildSessionID  string `json:"child_session_id"`
					}
					if err := jsonv2.Unmarshal(envelope.Raw.RawOutput, &result); err != nil {
						t.Fatal(err)
					}
					if result.SubagentID == "" || result.ParentSessionID != parent.ID || result.ChildSessionID == "" {
						t.Fatalf("delegate output = %s", part.Output)
					}
					subagentID = result.SubagentID
				}
			}
			if subagentID == "" {
				t.Fatalf("persisted transcript has no delegate result: %#v", page.Entries)
			}
			registration, ok := harness.MockAgentRegistration("subagent-delegator")
			if !ok {
				t.Fatal("missing parent registration")
			}
			records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, record := range records {
				for _, step := range record.Steps {
					if step.Kind == acpmock.StepKindNativeToolCall && step.ToolCallID == "delegate-child" &&
						step.Error == "" {
						return
					}
				}
			}
			t.Fatal("delegate result was not executed by the parent fixture process")
		},
	)
	// D-04 composer path: a turn submitted through the streaming prompt route (the web
	// composer) renders from that stream until the transcript reconciles, so the stream
	// itself must carry the card for the delegate result, not only the persisted ledger.
	t.Run("Should stream the subagent card on the composer prompt stream", func(t *testing.T) {
		t.Parallel()
		fixture := mockFixturePath(t, "native_tool_delegate_fixture.json")
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{FixturePath: fixture, FixtureAgent: "subagent-delegator", AgentName: "subagent-delegator"},
				{FixturePath: fixture, FixtureAgent: "subagent-worker", AgentName: "subagent-worker"},
			},
		})
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		parent, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName: "subagent-delegator", WorkspacePath: harness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatal(err)
		}
		records, err := harness.PromptSessionHTTP(ctx, parent.ID, "delegate child work")
		if err != nil {
			t.Fatal(err)
		}
		var frames []string
		for _, record := range records {
			var frame struct {
				Type string `json:"type"`
				Data struct {
					SubagentID string `json:"subagent_id"`
					ToolCallID string `json:"tool_call_id"`
					Origin     string `json:"origin"`
				} `json:"data"`
			}
			if jsonv2.Unmarshal(record.Data, &frame) != nil {
				continue
			}
			frames = append(frames, frame.Type)
			if frame.Type == "data-compozy-subagent" {
				if frame.Data.SubagentID == "" || frame.Data.ToolCallID != "delegate-child" ||
					frame.Data.Origin != "delegated" {
					t.Fatalf("streamed card = %s", record.Data)
				}
				return
			}
		}
		t.Fatalf("prompt stream carried no subagent card; frames = %v", frames)
	})
}

// E2E-007: the real CLI presents and cancels subagents created by the parent's hosted MCP calls.
func TestDaemonE2ESubagentCLIJourney(t *testing.T) {
	t.Run("Should execute the documented list show and cancel CLI journey", func(t *testing.T) {
		t.Parallel()
		harness := startSubagentCLIHarness(t)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		parent := createFixtureBackedSession(t, ctx, harness, "subagent-cli-parent", "CLI parent")
		if _, err := harness.PromptSession(ctx, parent.ID, "exercise subagent CLI"); err != nil {
			t.Fatal(err)
		}
		var page compozycontract.SubagentListPayload
		if err := harness.CLI.RunJSONInDir(ctx, harness.WorkspaceRoot, &page,
			"session", "subagents", parent.ID, "--json"); err != nil {
			t.Fatal(err)
		}
		if len(page.Subagents) != 2 || page.NextCursor != nil {
			t.Fatalf("list JSON = %#v, want two subagents and null next_cursor", page)
		}
		var running, completed compozycontract.SubagentPayload
		for _, row := range page.Subagents {
			switch row.Status {
			case "running":
				running = row
			case "completed":
				completed = row
			}
		}
		if running.SubagentID == "" || completed.SubagentID == "" || completed.Result == nil ||
			completed.ChildSessionID == nil {
			t.Fatalf("list = %#v, want one running and one completed with a result", page.Subagents)
		}
		if running.Title != "Sol: diff panel default and base diff design" ||
			completed.Title != "Edge cases: main checkout base" {
			t.Fatalf("fixture titles = %q / %q", running.Title, completed.Title)
		}
		table, stderr, err := harness.CLI.RunInDir(ctx, harness.WorkspaceRoot, "session", "subagents", parent.ID)
		if err != nil {
			t.Fatalf("list: %v; stderr=%s", err, stderr)
		}
		lines := strings.Split(strings.TrimSpace(table), "\n")
		if len(lines) != 3 || strings.Join(strings.Fields(lines[0]), " ") != "ID TITLE RUNTIME STATUS ELAPSED" {
			t.Fatalf("list table = %q", table)
		}
		for _, row := range page.Subagents {
			found := false
			for _, line := range lines[1:] {
				if strings.HasPrefix(line, row.SubagentID+" ") {
					prefix := row.SubagentID + " " + row.Title + " " + row.Runtime.Provider + "/" + row.Runtime.Model + " " + row.Status + " "
					if !strings.HasPrefix(strings.Join(strings.Fields(line), " "), prefix) {
						t.Fatalf("list row = %q, want prefix %q", line, prefix)
					}
					found = true
				}
			}
			if !found {
				t.Fatalf("missing %s in table %q", row.SubagentID, table)
			}
		}
		details, stderr, err := harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session",
			"subagents",
			"show",
			completed.SubagentID,
		)
		if err != nil {
			t.Fatalf("show: %v; stderr=%s", err, stderr)
		}
		for _, want := range []string{
			"Subagent      " + completed.SubagentID, "Title         " + completed.Title,
			"Parent        " + parent.ID + " (turn " + completed.ParentTurnID + ")",
			"Child         " + *completed.ChildSessionID,
			"Runtime       " + completed.Runtime.Provider + " · " + completed.Runtime.Model,
			"Status        completed (result available) · ", "Started       ", " · settled ",
			"\nResult\n" + *completed.Result + "\n",
		} {
			if !strings.Contains(details, want) {
				t.Errorf("show missing %q: %s", want, details)
			}
		}
		output, stderr, err := harness.CLI.RunInDir(ctx, harness.WorkspaceRoot,
			"session", "subagents", "cancel", running.SubagentID, "--reason", "Direction abandoned.")
		if err != nil {
			t.Fatalf("cancel: %v; stderr=%s", err, stderr)
		}
		want := fmt.Sprintf("Cancel requested for %s (%s).\n", running.SubagentID, running.Title)
		if output != want {
			t.Fatalf("cancel = %q, want %q", output, want)
		}
		var canceled compozycontract.SubagentPayload
		if err := harness.CLI.RunJSONInDir(ctx, harness.WorkspaceRoot, &canceled,
			"session", "subagents", "show", running.SubagentID, "--json"); err != nil {
			t.Fatal(err)
		}
		if canceled.Status != "canceled" {
			t.Fatalf("canceled row = %#v", canceled)
		}
		_, stderr, err = harness.CLI.RunInDir(ctx, harness.WorkspaceRoot,
			"session", "subagents", "show", "sub-missing")
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 ||
			!strings.Contains(stderr, "subagent_not_found: subagent sub-missing not found") {
			t.Fatalf("unknown subagent: error=%v stderr=%q", err, stderr)
		}
	})
}

func startSubagentCLIHarness(t *testing.T) *e2etest.RuntimeHarness {
	t.Helper()
	fixture := mockFixturePath(t, "subagent_cli_fixture.json")
	return e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: "subagent-cli-parent", AgentName: "subagent-cli-parent"},
			{FixturePath: fixture, FixtureAgent: "subagent-cli-worker", AgentName: "subagent-cli-worker"},
		},
	})
}

// E2E-008: live config reload changes the delegated result cap without truncating the child transcript.
func TestDaemonE2ESubagentResultLimitReload(t *testing.T) {
	t.Run("Should apply the reloaded result limit and preserve the complete child answer", func(t *testing.T) {
		t.Parallel()
		harness := startSubagentCLIHarness(t)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		parent := createFixtureBackedSession(t, ctx, harness, "subagent-cli-parent", "Config parent")
		original, err := os.ReadFile(harness.HomePaths.ConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		original = append(original, []byte("\n[subagents]\nresult_max_chars = 1000\n")...)
		if err := os.WriteFile(harness.HomePaths.ConfigFile, original, 0600); err != nil {
			t.Fatal(err)
		}
		var reload struct {
			Applied          bool  `json:"applied"`
			ActiveGeneration int64 `json:"active_generation"`
			RestartRequired  bool  `json:"restart_required"`
		}
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&reload,
			"config",
			"reload",
			"--json",
		); err != nil {
			t.Fatal(err)
		}
		if !reload.Applied || reload.ActiveGeneration < 1 || reload.RestartRequired {
			t.Fatalf("live config reload = %#v", reload)
		}
		if _, err := harness.PromptSession(ctx, parent.ID, "exercise result limit"); err != nil {
			t.Fatal(err)
		}
		var page compozycontract.SubagentListPayload
		if err := harness.CLI.RunJSONInDir(ctx, harness.WorkspaceRoot, &page,
			"session", "subagents", parent.ID, "--json"); err != nil {
			t.Fatal(err)
		}
		if len(page.Subagents) != 1 {
			t.Fatalf("subagents = %#v", page)
		}
		var row compozycontract.SubagentPayload
		if err := harness.CLI.RunJSONInDir(ctx, harness.WorkspaceRoot, &row,
			"session", "subagents", "show", page.Subagents[0].SubagentID, "--json"); err != nil {
			t.Fatal(err)
		}
		if row.Status != "completed" || !row.ResultTruncated || row.Result == nil || len([]rune(*row.Result)) != 1000 ||
			row.ChildSessionID == nil {
			t.Fatalf("limited result = %#v", row)
		}
		if row.Hint != "Read the full answer with compozy__session_history on child_session_id, type=agent_message, limit=1." {
			t.Errorf("truncated hint = %q", row.Hint)
		}
		fixture, err := acpmock.LoadFixture(mockFixturePath(t, "subagent_cli_fixture.json"))
		if err != nil {
			t.Fatal(err)
		}
		worker, err := fixture.Agent("subagent-cli-worker")
		if err != nil {
			t.Fatal(err)
		}
		turn, err := worker.SelectTurn("long CLI work", acp.PromptMeta{})
		if err != nil {
			t.Fatal(err)
		}
		full := turn.Steps[0].Text
		if len([]rune(full)) <= 1000 || *row.Result != string([]rune(full)[:1000]) {
			t.Fatalf("result does not preserve the first 1000 characters: %q", *row.Result)
		}
		transcript, err := harness.SessionTranscript(ctx, *row.ChildSessionID)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range transcript.Entries {
			for _, part := range entry.Message.Parts {
				if part.Type == "text" && part.Text == full {
					return
				}
			}
		}
		t.Fatal("the full answer is missing from the persisted child transcript")
	})
}

func TestDaemonRuntimeMCPInventory(t *testing.T) {
	// Invariant: the public inventory reads native fixtures without connecting or executing them. Owner: daemon/API; IT-008.
	t.Run("Should list redacted runtime files and refresh edits without side effects IT-008", func(t *testing.T) {
		t.Parallel()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var requests atomic.Int64
		listener := httptest.NewServer(
			http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); w.WriteHeader(http.StatusUnauthorized) },
			),
		)
		t.Cleanup(listener.Close)
		claudeHome, codexHome, opencodeHome := filepath.Join(
			root,
			"claude",
		), filepath.Join(
			root,
			"codex",
		), filepath.Join(
			root,
			"opencode",
		)
		for _, dir := range []string{claudeHome, codexHome, opencodeHome} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		marker := filepath.Join(root, "started")
		script := filepath.Join(root, "server")
		if err := os.WriteFile(script, []byte("#!/bin/sh\n: > '"+marker+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		claudePath := filepath.Join(claudeHome, ".claude.json")
		fixture, err := json.Marshal(
			map[string]any{
				"mcpServers": map[string]any{
					"local": map[string]any{"command": script, "env": map[string]string{"TOKEN": "fixture-secret"}},
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(claudePath, fixture, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(codexHome, "config.toml"),
			[]byte(
				"[mcp_servers.remote]\nurl = \""+listener.URL+"/mcp\"\n[mcp_servers.remote.http_headers]\nAuthorization = \"Bearer fixture-header\"\n",
			),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(opencodeHome, "opencode.json"),
			[]byte(`{"mcp":{"servers":{"other":{"type":"local","command":["echo"]}}}}`),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		harness := e2etest.StartRuntimeHarness(
			t,
			&e2etest.RuntimeHarnessOptions{
				Env: map[string]string{
					"CLAUDE_CONFIG_DIR":   claudeHome,
					"CODEX_HOME":          codexHome,
					"OPENCODE_CONFIG_DIR": opencodeHome,
				},
			},
		)
		var inventory compozycontract.RuntimeMCPServersResponse
		if err := harness.HTTPJSON(
			t.Context(),
			http.MethodGet,
			"/api/settings/runtime-mcp-servers",
			nil,
			&inventory,
		); err != nil {
			t.Fatal(err)
		}
		if len(inventory.Runtimes) != 3 {
			t.Fatalf("runtime groups=%+v", inventory.Runtimes)
		}
		data, err := json.Marshal(inventory)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "fixture-secret") || strings.Contains(string(data), "fixture-header") {
			t.Fatal("inventory leaked secret")
		}
		if requests.Load() != 0 {
			t.Fatalf("inventory connected %d times", requests.Load())
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inventory spawned server: %v", err)
		}
		if err := os.WriteFile(claudePath, []byte(`{"mcpServers":{"changed":{"command":"echo"}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := harness.HTTPJSON(
			t.Context(),
			http.MethodGet,
			"/api/settings/runtime-mcp-servers?runtime=claude",
			nil,
			&inventory,
		); err != nil {
			t.Fatal(err)
		}
		if len(inventory.Runtimes) != 1 || len(inventory.Runtimes[0].Servers) != 1 ||
			inventory.Runtimes[0].Servers[0].Name != "changed" {
			t.Fatalf("stale inventory=%+v", inventory)
		}
		var viaCLI compozycontract.MCPListResponse
		if err := harness.CLI.RunJSON(
			t.Context(),
			&viaCLI,
			"mcp",
			"list",
			"--runtime",
			"claude",
			"--runtime-only",
			"-o",
			"json",
		); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(viaCLI.Runtimes, inventory.Runtimes) {
			t.Fatal("CLI and HTTP runtime rows differ")
		}
		if requests.Load() != 0 {
			t.Fatal("CLI connected to runtime server")
		}
	})
}

// Invariant (IT-007): an externally authored project definition cannot start or
// enter discovery until approved; revocation withdraws it. Owner: daemon execution gate.
func TestDaemonWorkspaceMCPExecutionConsent(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should gate Settings session launch hosted discovery and calls", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		marker := filepath.Join(t.TempDir(), "mcp-starts")
		helperBinary := mcpfixture.RequireStdioBinary(t.Context(), t)
		server := compozyconfig.MCPServer{
			Name:    "sentry",
			Command: helperBinary,
			Args:    []string{"--start-marker", marker},
		}
		data, err := json.Marshal(
			map[string]any{
				"mcpServers": map[string]any{
					"sentry": map[string]any{"command": server.Command, "args": server.Args},
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{
				{
					FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
					FixtureAgent: "hosted-native",
					AgentName:    "mock-consent",
				},
			},
			Workspace: e2etest.WorkspaceSeedOptions{
				Root:  root,
				Files: map[string]string{filepath.Join(compozyconfig.DirName, compozyconfig.MCPJSONName): string(data)},
			},
			ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultDisabled
			}},
		})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		query := "?scope=workspace&workspace_id=" + url.QueryEscape(harness.WorkspaceID)
		var listing struct {
			MCPServers []compozycontract.SettingsMCPServerItemPayload `json:"mcp_servers"`
		}
		if err := harness.HTTPJSON(ctx, http.MethodGet, "/api/settings/mcp-servers"+query, nil, &listing); err != nil {
			t.Fatal(err)
		}
		if len(listing.MCPServers) != 1 || listing.MCPServers[0].Approval.State != "waiting" ||
			listing.MCPServers[0].CallableInSessions {
			t.Fatalf("waiting listing=%+v", listing.MCPServers)
		}
		waitingSession := createBoundFixtureBackedSession(t, ctx, harness, "mock-consent", "waiting")
		registration, ok := harness.MockAgentRegistration("mock-consent")
		if !ok {
			t.Fatal("missing mock registration")
		}
		waitingDiagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatal(err)
		}
		waitingDiagnostics = acpmock.DiagnosticsForCompozySession(waitingDiagnostics, waitingSession.ID)
		waitingClient := startHostedMCPClient(
			t,
			ctx,
			requireHostedMCPStdioServer(t, waitingDiagnostics, hostedMCPServerLatest),
			&sdkmcp.ClientOptions{Capabilities: &sdkmcp.ClientCapabilities{}},
		)
		assertSessionMCPConsentReadParity(t, ctx, harness, waitingClient, waitingSession.ID, "waiting_approval")
		if err := waitingClient.Close(); err != nil {
			t.Fatal(err)
		}
		if starts, err := os.ReadFile(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("waiting record started: %q %v", starts, err)
		}
		var approval compozycontract.SettingsMCPApprovalResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPut,
			"/api/settings/mcp-servers/sentry/approval",
			compozycontract.SettingsMCPApprovalRequest{
				WorkspaceID:      harness.WorkspaceID,
				Profile:          "default",
				DefinitionDigest: listing.MCPServers[0].Approval.DefinitionDigest,
			},
			&approval,
		); err != nil {
			t.Fatal(err)
		}
		if approval.Approval.State != "allowed" {
			t.Fatalf("approval=%+v", approval)
		}
		allowedSession := createBoundFixtureBackedSession(t, ctx, harness, "mock-consent", "allowed")
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatal(err)
		}
		// The earlier session can also publish session_load while the approval changes.
		diagnostics = acpmock.DiagnosticsForCompozySession(diagnostics, allowedSession.ID)
		client := startHostedMCPClient(
			t,
			ctx,
			requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerLatest),
			&sdkmcp.ClientOptions{
				Capabilities: &sdkmcp.ClientCapabilities{},
				// MCP 2026 list caches invalidate through an opted-in change subscription.
				ToolListChangedHandler: func(context.Context, *sdkmcp.ToolListChangedRequest) {},
			},
		)
		defer func() {
			if err := client.Close(); err != nil {
				t.Error(err)
			}
		}()
		assertListed := func(want bool) {
			t.Helper()
			var lastErr string
			started := time.Now()
			reads := 0
			defer func() {
				if !t.Failed() {
					return
				}
				_, statErr := os.Stat(marker)
				t.Logf("consented MCP listing: want tool=%t, completed reads=%d, server started=%t, duration=%s",
					want, reads, statErr == nil, time.Since(started))
			}()
			waitForRuntimeCondition(t, "consented MCP listing", 15*time.Second, func() bool {
				found := false
				for tool, err := range client.Tools(ctx, nil) {
					if err != nil {
						if msg := err.Error(); msg != lastErr {
							lastErr = msg
							t.Logf("consented MCP list error: %v", err)
						}
						return false
					}
					if tool.Name == "mcp__sentry__echo" {
						found = true
					}
				}
				reads++
				return found == want
			})
		}
		assertListed(true)
		assertSessionMCPConsentReadParity(t, ctx, harness, client, allowedSession.ID, "ready")
		result, err := client.CallTool(
			ctx,
			&sdkmcp.CallToolParams{Name: "mcp__sentry__echo", Arguments: map[string]any{"message": "consent"}},
		)
		if err != nil || result.IsError {
			t.Fatalf("allowed call=%+v %v", result, err)
		}
		before, err := os.ReadFile(marker)
		if err != nil || len(before) == 0 {
			t.Fatalf("allowed server did not start: %q %v", before, err)
		}
		if err := harness.HTTPJSON(
			ctx,
			http.MethodDelete,
			"/api/settings/mcp-servers/sentry/approval?workspace_id="+url.QueryEscape(
				harness.WorkspaceID,
			)+"&profile=default",
			nil,
			nil,
		); err != nil {
			t.Fatal(err)
		}
		assertListed(false)
		assertSessionMCPConsentReadParity(t, ctx, harness, client, allowedSession.ID, "waiting_approval")
		result, err = client.CallTool(
			ctx,
			&sdkmcp.CallToolParams{Name: "mcp__sentry__echo", Arguments: map[string]any{"message": "revoked"}},
		)
		if err == nil && !result.IsError {
			t.Fatal("revoked source remained callable")
		}
		after, err := os.ReadFile(marker)
		if err != nil || string(after) != string(before) {
			t.Fatalf("revoked record started again: %q %v", after, err)
		}
		// The same definition authored through Settings records consent after the durable file write.
		var mutation struct {
			Warnings []string `json:"warnings"`
		}
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPut,
			"/api/settings/mcp-servers/sentry"+query,
			compozycontract.PutSettingsMCPServerRequest{
				Server: compozycontract.SettingsMCPServerPayload{
					Name:    "sentry",
					Command: server.Command,
					Args:    server.Args,
					Env:     server.Env,
				},
			},
			&mutation,
		); err != nil {
			t.Fatal(err)
		}
		if len(mutation.Warnings) != 0 {
			t.Fatalf("Settings approval warnings=%v", mutation.Warnings)
		}
		assertListed(true)
		assertSessionMCPConsentReadParity(t, ctx, harness, client, allowedSession.ID, "ready")
	})
}

// Invariant (IT-013): failed approval persistence leaves the authored definition
// waiting across a real daemon restart. Owner: Settings file/SQLite commit boundary.
func TestDaemonWorkspaceMCPApprovalWriteFailure(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the file warning and waiting state after restart", func(t *testing.T) {
		t.Parallel()
		harness := e2etest.StartRuntimeHarness(
			t,
			&e2etest.RuntimeHarnessOptions{
				ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
					cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultDisabled
				}},
			},
		)
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		databaseURL := url.URL{Scheme: "file", Path: harness.HomePaths.DatabaseFile, RawQuery: "mode=rw"}
		db, err := sql.Open("sqlite", databaseURL.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		_, err = db.ExecContext(
			ctx,
			`CREATE TRIGGER fail_mcp_approval BEFORE INSERT ON mcp_server_approvals BEGIN SELECT RAISE(FAIL, 'injected approval failure'); END;`,
		)
		if err != nil {
			t.Fatal(err)
		}
		query := "?scope=workspace&workspace_id=" + url.QueryEscape(harness.WorkspaceID)
		var mutation struct {
			Warnings []string `json:"warnings"`
		}
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPut,
			"/api/settings/mcp-servers/sentry"+query,
			compozycontract.PutSettingsMCPServerRequest{
				Server: compozycontract.SettingsMCPServerPayload{
					Name:    "sentry",
					Command: "must-never-start-without-consent",
				},
			},
			&mutation,
		); err != nil {
			t.Fatal(err)
		}
		if len(mutation.Warnings) == 0 ||
			!strings.Contains(strings.Join(mutation.Warnings, " "), "waiting for approval") {
			t.Fatalf("missing approval warning: %+v", mutation)
		}
		path := filepath.Join(harness.WorkspaceRoot, compozyconfig.DirName, compozyconfig.MCPJSONName)
		before, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(before), "must-never-start-without-consent") {
			t.Fatalf("file not committed: %s %v", before, err)
		}
		assertWaiting := func() {
			t.Helper()
			var listing struct {
				MCPServers []compozycontract.SettingsMCPServerItemPayload `json:"mcp_servers"`
			}
			if err := harness.HTTPJSON(
				ctx,
				http.MethodGet,
				"/api/settings/mcp-servers"+query,
				nil,
				&listing,
			); err != nil {
				t.Fatal(err)
			}
			if len(listing.MCPServers) != 1 || listing.MCPServers[0].Approval.State != "waiting" ||
				listing.MCPServers[0].CallableInSessions {
				t.Fatalf("failure admitted definition: %+v", listing.MCPServers)
			}
		}
		assertWaiting()
		harness.Restart(t)
		assertWaiting()
		after, err := os.ReadFile(path)
		if err != nil || string(before) != string(after) {
			t.Fatalf("restart changed committed file: %s %v", after, err)
		}
	})
}

// Invariant: the public copy path persists Vault references and never writes runtime files. Owner: daemon integration.
func TestDaemonRuntimeMCPCopy(t *testing.T) {
	t.Run("Should import through HTTP with redacted Vault-backed settings IT-009", func(t *testing.T) {
		t.Parallel()
		sourceHome := t.TempDir()
		source := `{"mcpServers":{"advos":{"command":"echo","env":{"TOKEN":"integration-copy-secret"}}}}`
		sourcePath := filepath.Join(sourceHome, ".claude.json")
		if err := os.WriteFile(sourcePath, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		harness := e2etest.StartRuntimeHarness(
			t,
			&e2etest.RuntimeHarnessOptions{Env: map[string]string{"CLAUDE_CONFIG_DIR": sourceHome}},
		)
		copied := importRuntimeMCPHTTP(t, harness, "advos")
		if copied.MCPServer.Name != "advos" || copied.MCPServer.Owner != "manual" || copied.MCPServer.Scope != "user" ||
			copied.Partial {
			t.Fatal("copy response lost its definition identity")
		}
		var metadata compozycontract.VaultSecretResponse
		if err := harness.HTTPJSON(
			t.Context(),
			http.MethodGet,
			"/api/vault/secrets/metadata?ref="+url.QueryEscape("vault:mcp/user/advos/env/TOKEN"),
			nil,
			&metadata,
		); err != nil {
			t.Fatal(err)
		}
		if !metadata.Secret.Present || metadata.Secret.Kind != "mcp_env" {
			t.Fatal("copy did not create a Vault entry")
		}
		var listed compozycontract.SettingsMCPServersResponse
		if err := harness.HTTPJSON(
			t.Context(),
			http.MethodGet,
			"/api/settings/mcp-servers?scope=user",
			nil,
			&listed,
		); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, server := range listed.MCPServers {
			if server.Name == "advos" {
				found = slices.Contains(server.SecretEnvKeys, "TOKEN") && len(server.EnvKeys) == 0
			}
		}
		if !found {
			t.Fatal("copied definition was not listed with a secret binding")
		}
		payload, err := json.Marshal(listed)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(payload), "integration-copy-secret") {
			t.Fatal("settings exposed the source credential")
		}
		after, err := os.ReadFile(sourcePath)
		if err != nil || string(after) != source {
			t.Fatal("runtime file was modified")
		}
	})
	t.Run("Should preserve an Authorization binding across a daemon restart IT-012", func(t *testing.T) {
		t.Parallel()
		var authenticated atomic.Bool
		mcpServer := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "copy-header", Version: "1.0.0"}, nil)
		transport := sdkmcp.NewStreamableHTTPHandler(
			func(*http.Request) *sdkmcp.Server { return mcpServer },
			&sdkmcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true},
		)
		endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer integration-header-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			authenticated.Store(true)
			transport.ServeHTTP(w, r)
		}))
		t.Cleanup(endpoint.Close)
		sourceHome := t.TempDir()
		definition, err := json.Marshal(
			map[string]any{
				"mcpServers": map[string]any{
					"advos": map[string]any{
						"type":    "http",
						"url":     endpoint.URL,
						"headers": map[string]string{"Authorization": "Bearer integration-header-secret"},
					},
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		sourcePath := filepath.Join(sourceHome, ".claude.json")
		if err := os.WriteFile(sourcePath, definition, 0o600); err != nil {
			t.Fatal(err)
		}
		harness := e2etest.StartRuntimeHarness(
			t,
			&e2etest.RuntimeHarnessOptions{Env: map[string]string{"CLAUDE_CONFIG_DIR": sourceHome}},
		)
		copied := importRuntimeMCPHTTP(t, harness, "advos")
		if !copied.MCPServer.HeadersConfigured || copied.Partial {
			t.Fatal("copied headers were not configured")
		}
		config, err := os.ReadFile(harness.HomePaths.ConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(config), "secret_headers") ||
			strings.Contains(string(config), "integration-header-secret") {
			t.Fatal("Automatic did not store a redacted config binding")
		}
		harness.Restart(t)
		authenticated.Store(false)
		var listed compozycontract.SettingsMCPServersResponse
		if err := harness.UDSJSON(
			t.Context(),
			http.MethodGet,
			"/api/settings/mcp-servers?scope=user",
			nil,
			&listed,
		); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, server := range listed.MCPServers {
			if server.Name == "advos" {
				found = server.HeadersConfigured && server.RuntimeStatus != nil && server.RuntimeStatus.Initialized
			}
		}
		if !found || !authenticated.Load() {
			t.Fatal("restarted daemon did not load the copied header from Vault")
		}
		after, err := os.ReadFile(sourcePath)
		if err != nil || !bytes.Equal(after, definition) {
			t.Fatal("runtime file changed")
		}
	})
}

func importRuntimeMCPHTTP(
	t *testing.T,
	harness *e2etest.RuntimeHarness,
	name string,
) compozycontract.RuntimeMCPImportResponse {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		harness.HTTPURL("/api/settings/runtime-mcp-servers/claude/"+url.PathEscape(name)+"/import"),
		strings.NewReader(`{"scope":"user"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := harness.HTTPClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var result compozycontract.RuntimeMCPImportResponse
	decodeErr := json.NewDecoder(response.Body).Decode(&result)
	closeErr := response.Body.Close()
	if decodeErr != nil || closeErr != nil || response.StatusCode != http.StatusCreated {
		t.Fatalf("copy HTTP status=%d decode=%v close=%v", response.StatusCode, decodeErr, closeErr)
	}
	return result
}

// Invariant: live declarations reload cached hosts once, preserve history and refuse failed preparation before acceptance.
// Owner: daemon prompt admission and catalog integration; canonical suite: daemon acpmock (IT-001/IT-002/IT-004/IT-015).
func TestDaemonMCPHotActivation(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run(
		"Should recover the open session catalog after a successful Settings check",
		testDaemonMCPSettingsCheckRecovery,
	)
	for _, change := range []string{"settings", "file", "launch failure"} {
		t.Run("Should activate an MCP after "+change, func(t *testing.T) {
			t.Parallel()
			fixture, err := os.ReadFile(mockFixturePath(t, "hosted_protocol_fixture.json"))
			if err != nil {
				t.Fatal(err)
			}
			fixturePath := filepath.Join(t.TempDir(), "activation.json")
			if err := os.WriteFile(fixturePath, fixture, 0o600); err != nil {
				t.Fatal(err)
			}
			upstream := httptest.NewServer(mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler())
			t.Cleanup(upstream.Close)
			watchInterval := 3 * time.Second
			harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				MockAgents: []e2etest.MockAgentSpec{
					{FixturePath: fixturePath, FixtureAgent: "hosted-native", AgentName: "mock-activation"},
				},
				ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
					cfg.Skills.PollInterval = watchInterval
				}},
			})
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			active := createBoundFixtureBackedSession(t, ctx, harness, "mock-activation", "activation")
			retainActivationCatalog(t, ctx, harness, "mock-activation", active.ID)
			before, err := harness.SessionEvents(ctx, active.ID)
			if err != nil {
				t.Fatal(err)
			}
			definition := compozycontract.PutSettingsMCPServerRequest{
				Server: compozycontract.SettingsMCPServerPayload{Name: "echo", Transport: "http", URL: upstream.URL},
			}
			if change == "file" {
				declaration, err := json.Marshal(
					map[string]any{
						"mcpServers": map[string]any{"echo": map[string]any{"transport": "http", "url": upstream.URL}},
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(
					filepath.Join(harness.HomePaths.HomeDir, compozyconfig.MCPJSONName),
					declaration,
					0o600,
				); err != nil {
					t.Fatal(err)
				}
			} else if err := harness.HTTPJSON(ctx, http.MethodPut, "/api/settings/mcp-servers/echo?scope=user", definition, nil); err != nil {
				t.Fatal(err)
			}
			// The file declaration must become callable within two configured watcher intervals.
			waitForRuntimeCondition(t, "new MCP in existing session projection", 2*watchInterval, func() bool {
				return activationSessionHasTool(ctx, harness, active.ID, "mcp__echo__echo")
			})
			request := compozycontract.SendPromptRequest{
				Message:        "noop",
				MessageID:      "activation-message",
				IdempotencyKey: "activation-send",
			}
			if change == "launch failure" {
				// ACPmock reads its fixture at process launch, so corrupting only this test's copy injects a pre-initialize fault.
				if err := os.WriteFile(fixturePath, []byte("invalid fixture"), 0o600); err != nil {
					t.Fatal(err)
				}
				status, body := activationPromptHTTP(t, ctx, harness, active.ID, request)
				var refusal compozycontract.ErrorPayload
				if err := json.Unmarshal(body, &refusal); err != nil {
					t.Fatal(err)
				}
				if status != http.StatusConflict || refusal.Code != session.MCPReloadFailedCode || !refusal.Retryable ||
					refusal.ClientMessageID != request.MessageID ||
					refusal.ProviderError == "" {
					t.Fatalf("reload refusal %d: %s", status, body)
				}
				failed, err := harness.SessionEvents(ctx, active.ID)
				if err != nil {
					t.Fatal(err)
				}
				if activationEventCount(
					failed.Events,
					acp.EventTypeUserMessage,
				) != activationEventCount(
					before.Events,
					acp.EventTypeUserMessage,
				) {
					t.Fatal("failed message durably accepted")
				}
				if activationEventCount(failed.Events, session.EventTypeMCPReloaded) != 1 {
					t.Fatal("failed attempt not durably recorded once")
				}
				if err := os.WriteFile(fixturePath, fixture, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			status, body := activationPromptHTTP(t, ctx, harness, active.ID, request)
			if status != http.StatusOK {
				t.Fatalf("retry/activation status %d: %s", status, body)
			}
			after, err := harness.SessionEvents(ctx, active.ID)
			if err != nil {
				t.Fatal(err)
			}
			expected := 1
			if change == "launch failure" {
				expected = 2
			}
			if activationEventCount(after.Events, session.EventTypeMCPReloaded) != expected {
				t.Fatalf("reload count = %d", activationEventCount(after.Events, session.EventTypeMCPReloaded))
			}
			if activationEventCount(
				after.Events,
				acp.EventTypeUserMessage,
			) != activationEventCount(
				before.Events,
				acp.EventTypeUserMessage,
			)+1 {
				t.Fatal("reload lost history or duplicated prompt")
			}
			var reload compozycontract.SessionEventPayload
			for _, event := range after.Events {
				if event.Type == session.EventTypeMCPReloaded {
					reload = event
				}
			}
			var content struct {
				Outcome        string
				Added, Removed []string
			}
			if err := json.Unmarshal(reload.Content, &content); err != nil {
				t.Fatal(err)
			}
			if content.Outcome != "applied" || !slices.Equal(content.Added, []string{"echo"}) ||
				len(content.Removed) != 0 {
				t.Fatalf("reload event = %s", reload.Content)
			}
			for _, previous := range before.Events {
				if !slices.ContainsFunc(after.Events, func(event compozycontract.SessionEventPayload) bool {
					return event.ID == previous.ID && bytes.Equal(event.Content, previous.Content)
				}) {
					t.Fatal("reload rewrote history")
				}
			}
			activationCallHostedTool(
				t,
				ctx,
				harness,
				"mock-activation",
				active.ID,
				"mcp__echo__echo",
				map[string]any{"message": "hot"},
			)
		})
	}
}

func testDaemonMCPSettingsCheckRecovery(t *testing.T) {
	t.Helper()
	t.Parallel()
	var recovered atomic.Bool
	handler := mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !recovered.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(upstream.Close)
	const agent = "mock-mcp-check"
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath: mockFixturePath(
					t,
					"hosted_protocol_fixture.json",
				),
				FixtureAgent: "hosted-native",
				AgentName:    agent,
			},
		},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	const settingsPath = "/api/settings/mcp-servers/echo"
	definition := compozycontract.PutSettingsMCPServerRequest{
		Server: compozycontract.SettingsMCPServerPayload{Name: "echo", Transport: "http", URL: upstream.URL},
	}
	if err := harness.HTTPJSON(ctx, http.MethodPut, settingsPath+"?scope=user", definition, nil); err != nil {
		t.Fatal(err)
	}
	active := createBoundFixtureBackedSession(t, ctx, harness, agent, "mcp-check")
	retained := retainActivationCatalog(t, ctx, harness, agent, active.ID, &sdkmcp.ClientOptions{
		Capabilities: &sdkmcp.ClientCapabilities{},
		// MCP 2026 list caches invalidate through an opted-in change subscription.
		ToolListChangedHandler: func(context.Context, *sdkmcp.ToolListChangedRequest) {},
	})
	mcpPath := "/api/workspaces/" + active.WorkspaceID + "/sessions/" + active.ID + "/mcp"
	catalogReportsFailure := func() bool {
		var body compozycontract.SessionMCPResponse
		if err := harness.HTTPJSON(ctx, http.MethodGet, mcpPath, nil, &body); err != nil {
			return false
		}
		return slices.ContainsFunc(body.CompozyServers, func(row session.MCPServerRow) bool {
			return row.Name == "echo" && row.State == "failed" && row.CallableCount == 0 &&
				row.Reason == "Server unavailable during tool discovery"
		})
	}
	waitForRuntimeCondition(t, "failed discovery in the session catalog", 15*time.Second, catalogReportsFailure)

	var failed compozycontract.SettingsMCPServerItemPayload
	if err := harness.HTTPJSON(ctx, http.MethodPost, settingsPath+"/check?scope=user", nil, &failed); err != nil {
		t.Fatal(err)
	}
	if failed.RuntimeStatus == nil || failed.RuntimeStatus.Probe != "failed" || !catalogReportsFailure() {
		t.Fatalf("failed check lost the catalog failure, check status=%+v", failed.RuntimeStatus)
	}

	recovered.Store(true)
	var ready compozycontract.SettingsMCPServerItemPayload
	if err := harness.CLI.RunJSON(ctx, &ready, "mcp", "check", "echo", "--scope", "user", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	if ready.RuntimeStatus == nil || ready.RuntimeStatus.State != "ready" || ready.RuntimeStatus.ToolCount != 2 {
		t.Fatalf("recovery check status=%+v", ready.RuntimeStatus)
	}
	var sessionMCP compozycontract.SessionMCPResponse
	if err := harness.HTTPJSON(ctx, http.MethodGet, mcpPath, nil, &sessionMCP); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(sessionMCP.CompozyServers, func(row session.MCPServerRow) bool {
		return row.Name == "echo" && row.CallableCount == 2 &&
			(row.State == "ready" || row.State == "applies_next_message")
	}) {
		t.Fatalf("session MCP after successful check = %+v", sessionMCP.CompozyServers)
	}
	callToolOnActivationClient(t, ctx, retained, "mcp__echo__echo", map[string]any{"message": "recovered"})
}

func activationSessionHasTool(ctx context.Context, harness *e2etest.RuntimeHarness, sessionID, tool string) bool {
	var response compozycontract.ToolsResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodGet,
		"/api/workspaces/"+harness.WorkspaceID+"/sessions/"+sessionID+"/tools",
		nil,
		&response,
	); err != nil {
		return false
	}
	return slices.ContainsFunc(response.Tools, func(view compozycontract.ToolPayload) bool {
		return view.Descriptor.ToolID.String() == tool && view.Decision.Callable
	})
}

func activationEventCount(events []compozycontract.SessionEventPayload, kind string) int {
	count := 0
	for _, event := range events {
		if event.Type == kind {
			count++
		}
	}
	return count
}

func activationPromptHTTP(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	id string,
	input compozycontract.SendPromptRequest,
) (int, []byte) {
	t.Helper()
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		harness.HTTPURL("/api/workspaces/"+harness.WorkspaceID+"/sessions/"+id+"/prompt"),
		bytes.NewReader(encoded),
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := harness.HTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}

// The protocol test owns the provider-side client and acknowledges the initial catalog
// before changing sources, so the next prompt compares against tools actually served.
func retainActivationCatalog(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	agent, id string,
	options ...*sdkmcp.ClientOptions,
) *sdkmcp.ClientSession {
	t.Helper()
	client := activationHostedClient(t, ctx, harness, agent, id, options...)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := client.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	return client
}

func activationHostedClient(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	agent, id string,
	options ...*sdkmcp.ClientOptions,
) *sdkmcp.ClientSession {
	t.Helper()
	registration, ok := harness.MockAgentRegistration(agent)
	if !ok {
		t.Fatal("missing activation mock registration")
	}
	records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
	if err != nil {
		t.Fatal(err)
	}
	records = acpmock.DiagnosticsForCompozySession(records, id)
	return startHostedMCPClient(
		t,
		ctx,
		requireHostedMCPStdioServer(t, records, hostedMCPServerLatest),
		options...,
	)
}

func activationCallHostedTool(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	agent, id, tool string,
	input map[string]any,
) *sdkmcp.CallToolResult {
	t.Helper()
	client := activationHostedClient(t, ctx, harness, agent, id)
	defer func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	}()
	return callToolOnActivationClient(t, ctx, client, tool, input)
}

func callToolOnActivationClient(
	t *testing.T,
	ctx context.Context,
	client *sdkmcp.ClientSession,
	tool string,
	input map[string]any,
) *sdkmcp.CallToolResult {
	t.Helper()
	var listed *sdkmcp.ListToolsResult
	waitForRuntimeCondition(t, "activated hosted tool", 10*time.Second, func() bool {
		var err error
		listed, err = client.ListTools(ctx, nil)
		return err == nil &&
			slices.ContainsFunc(listed.Tools, func(view *sdkmcp.Tool) bool { return view.Name == tool })
	})
	result, err := client.CallTool(ctx, &sdkmcp.CallToolParams{Name: tool, Arguments: input})
	if err != nil || result.IsError {
		t.Fatalf("activated tool %s = %+v, %v", tool, result, err)
	}
	return result
}

// Invariant: late MCP and extension entitlement reaches inherited branches, legacy continues and always-on mains.
// Owner: daemon lineage/catalog integration; canonical suite: daemon acpmock (IT-003/IT-005/IT-006).
func TestDaemonMCPHotActivationInheritance(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run(
		"Should activate late sources across inherited sessions and keep an explicit child narrow",
		func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
			defer cancel()
			upstream := httptest.NewServer(mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler())
			t.Cleanup(upstream.Close)
			harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				MockAgents: []e2etest.MockAgentSpec{
					{
						FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
						FixtureAgent: "hosted-native",
						AgentName:    "mock-inherit",
					},
				},
				ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
					cfg.Extensions.Trust.AllowUnverified = true
					cfg.Tools.Policy.TrustedSources = []string{"extension:activation"}
				}},
			})
			root := createBoundFixtureBackedSession(t, ctx, harness, "mock-inherit", "inherit-root")
			derive := func(kind string) compozycontract.SessionPayload {
				t.Helper()
				var response compozycontract.SessionDeriveResponse
				body := map[string]any{"idempotency_key": "derive-" + kind, "name": kind}
				if kind == "continue" {
					body["agent_name"] = "mock-inherit"
					body["message"] = "noop"
				}
				if err := harness.HTTPJSON(
					ctx,
					http.MethodPost,
					"/api/workspaces/"+harness.WorkspaceID+"/sessions/"+root.ID+"/"+kind,
					body,
					&response,
				); err != nil {
					t.Fatal(err)
				}
				if response.Session == nil {
					t.Fatal("derive omitted session")
				}
				return *response.Session
			}
			forked := derive("fork")
			continued := derive("continue")
			// Seed the pre-marker continued row only while this isolated test daemon is stopped.
			if err := harness.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			metaPath := filepath.Join(harness.HomePaths.SessionsDir, continued.ID, store.SessionMetaName)
			raw, err := os.ReadFile(metaPath)
			if err != nil {
				t.Fatal(err)
			}
			var meta map[string]any
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatal(err)
			}
			lineage, ok := meta["lineage"].(map[string]any)
			if !ok {
				t.Fatal("continued lineage missing")
			}
			policy, ok := lineage["permission_policy"].(map[string]any)
			if !ok {
				t.Fatal("continued policy missing")
			}
			delete(policy, "mcp_servers_mode")
			delete(policy, "tools_mode")
			policy["mcp_servers"] = []string{}
			policy["materialized_tools"] = true
			raw, err = json.Marshal(meta)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(metaPath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			encodedPolicy, err := json.Marshal(policy)
			if err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", harness.HomePaths.DatabaseFile)
			if err != nil {
				t.Fatal(err)
			}
			_, seedErr := db.ExecContext(
				ctx,
				"UPDATE sessions SET permission_policy_json=? WHERE id=?",
				string(encodedPolicy),
				continued.ID,
			)
			closeErr := db.Close()
			if seedErr != nil || closeErr != nil {
				t.Fatal(errors.Join(seedErr, closeErr))
			}
			harness.Restart(t)
			for _, id := range []string{forked.ID, continued.ID} {
				// Operator prompts resume stopped rows; attach only accepts a live runtime.
				if _, err := harness.PromptSession(ctx, id, "noop"); err != nil {
					t.Fatal(err)
				}
			}
			spawn := func(narrow bool) string {
				t.Helper()
				input := map[string]any{
					"agent_name":          "mock-inherit",
					"ttl_seconds":         600,
					"auto_stop_on_parent": false,
					"inherit_permissions": true,
				}
				if narrow {
					input["tools"] = []string{"compozy__session_list"}
				}
				result := activationCallHostedTool(
					t,
					ctx,
					harness,
					"mock-inherit",
					continued.ID,
					"compozy__session_spawn",
					input,
				)
				payload, err := json.Marshal(result.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				var child struct {
					SessionID string `json:"session_id"`
				}
				if err := json.Unmarshal(payload, &child); err != nil || child.SessionID == "" {
					t.Fatalf("spawn result = %s, %v", payload, err)
				}
				if _, err := harness.PromptSession(ctx, child.SessionID, "noop"); err != nil {
					t.Fatal(err)
				}
				return child.SessionID
			}
			child, narrow := spawn(false), spawn(true)
			registration := harness.RegisterMockAgent(
				t,
				e2etest.MockAgentSpec{
					FixturePath:  mockFixturePath(t, "hosted_protocol_fixture.json"),
					FixtureAgent: "hosted-native",
					AgentName:    "mock-always",
				},
			)
			definition, err := os.ReadFile(registration.AgentDefPath)
			if err != nil {
				t.Fatal(err)
			}
			definition = bytes.Replace(
				definition,
				[]byte("name: mock-always\n"),
				[]byte("name: mock-always\nkind: always_on\n"),
				1,
			)
			if err := os.WriteFile(registration.AgentDefPath, definition, 0o600); err != nil {
				t.Fatal(err)
			}
			var instance compozycontract.AgentInstanceResponse
			waitForRuntimeCondition(t, "always-on definition", 10*time.Second, func() bool {
				return harness.HTTPJSON(
					ctx,
					http.MethodPost,
					"/api/agent-instances",
					compozycontract.AgentInstanceCreateRequest{Agent: "mock-always", Workspace: harness.WorkspaceRoot},
					&instance,
				) == nil
			})
			mainID := instance.Instance.MainSessionID
			if mainID == "" {
				if err := harness.HTTPJSON(
					ctx,
					http.MethodPost,
					"/api/agent-instances/"+instance.Instance.ID+"/ensure-main",
					nil,
					&instance,
				); err != nil {
					t.Fatal(err)
				}
				mainID = instance.Instance.MainSessionID
			}
			if mainID == "" {
				t.Fatal("always-on instance omitted main session")
			}
			if _, err := harness.PromptSession(ctx, mainID, "noop"); err != nil {
				t.Fatal(err)
			}
			targets := []struct{ id, agent string }{
				{forked.ID, "mock-inherit"}, {continued.ID, "mock-inherit"},
				{child, "mock-inherit"}, {mainID, "mock-always"},
			}
			for _, target := range targets {
				retainActivationCatalog(t, ctx, harness, target.agent, target.id)
			}
			// Install and exercise enablement after all cached hosts have bound.
			activationBinary := extfixture.RequireActivationBinary(ctx, t)
			source := filepath.Join(t.TempDir(), "activation")
			if err := os.MkdirAll(source, 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := map[string]any{
				"extension": map[string]any{
					"name":                "activation",
					"version":             "0.1.0",
					"min_compozy_version": "0.0.0",
				},
				"capabilities": map[string]any{"provides": []string{"tool.provider"}},
				"subprocess": map[string]any{
					"command": activationBinary,
				},
				"resources": map[string]any{
					"tools": map[string]any{
						"ping": map[string]any{
							"description":  "Ping activation fixture",
							"read_only":    true,
							"visibility":   "session",
							"risk":         "read",
							"backend":      map[string]any{"kind": "extension_host", "handler": "ping"},
							"input_schema": map[string]any{"type": "object"},
						},
					},
				},
			}
			payload, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, "extension.json"), payload, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := harness.HTTPJSON(
				ctx,
				http.MethodPost,
				"/api/extensions",
				compozycontract.InstallExtensionRequest{
					Source:          compozycontract.InstallExtensionSourceLocalPath,
					Ref:             source,
					Scope:           "global",
					AllowUnverified: true,
				},
				nil,
			); err != nil {
				t.Fatal(err)
			}
			for _, enabled := range []bool{false, true} {
				if err := harness.HTTPJSON(
					ctx,
					http.MethodPut,
					"/api/extensions/activation/enablement",
					compozycontract.SetExtensionEnablementRequest{Profile: "default", Enabled: enabled},
					nil,
				); err != nil {
					t.Fatal(err)
				}
			}
			// Both changes occur before the next prompt and must coalesce into one reload.
			if err := harness.HTTPJSON(
				ctx,
				http.MethodPut,
				"/api/settings/mcp-servers/echo?scope=user",
				compozycontract.PutSettingsMCPServerRequest{
					Server: compozycontract.SettingsMCPServerPayload{
						Name:      "echo",
						Transport: "http",
						URL:       upstream.URL,
					},
				},
				nil,
			); err != nil {
				t.Fatal(err)
			}
			for _, target := range targets {
				waitForRuntimeCondition(t, "inherited late catalog", 10*time.Second, func() bool {
					return activationSessionHasTool(ctx, harness, target.id, "mcp__echo__echo") &&
						activationSessionHasTool(ctx, harness, target.id, "ext__activation__ping")
				})
				before, err := harness.SessionEvents(ctx, target.id)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := harness.PromptSession(ctx, target.id, "noop"); err != nil {
					t.Fatal(err)
				}
				after, err := harness.SessionEvents(ctx, target.id)
				if err != nil {
					t.Fatal(err)
				}
				if activationEventCount(
					after.Events,
					session.EventTypeMCPReloaded,
				) != activationEventCount(
					before.Events,
					session.EventTypeMCPReloaded,
				)+1 {
					t.Fatalf("late tools did not reload %s once", target.id)
				}
				activationCallHostedTool(
					t,
					ctx,
					harness,
					target.agent,
					target.id,
					"mcp__echo__echo",
					map[string]any{"message": "inherited"},
				)
				activationCallHostedTool(
					t,
					ctx,
					harness,
					target.agent,
					target.id,
					"ext__activation__ping",
					map[string]any{},
				)
			}
			if activationSessionHasTool(ctx, harness, narrow, "ext__activation__ping") {
				t.Fatal("explicit child gained an extension tool")
			}
		},
	)
}

// Invariant: a provider switch reaches session/load on the next prompt.
// Owner: daemon and ACP; canonical suite: hosted MCP live refresh (IT-010).
func testDaemonRuntimeMCPSwitch(t *testing.T) {
	t.Helper()
	t.Parallel()
	driver, err := acpmock.DefaultDriverPath()
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "claude-agent-acp")
	if err := os.Symlink(driver, alias); err != nil {
		t.Fatal(err)
	}
	home := e2etest.NewHomePaths(t)
	fixture := mockFixturePath(t, "hosted_native_tools_fixture.json")
	registration, err := acpmock.Register(
		home,
		acpmock.RegisterOptions{
			FixturePath:  fixture,
			FixtureAgent: "hosted-native",
			AgentName:    "runtime-switch",
			ProviderName: "claude",
			DriverPath:   alias,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		HomePaths: home,
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			for id := range compozyconfig.BuiltinProviders() {
				provider := cfg.Providers[id]
				provider.Models.Discovery.Enabled = new(false)
				cfg.Providers[id] = provider
			}
			provider := acpmock.ProviderConfig(alias)
			provider.Models.Discovery.Command = acpmock.BuildCommand(alias, fixture, "hosted-native", "", "claude")
			provider.Models.Discovery.Enabled = new(true)
			cfg.Providers["claude"] = provider
		}},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	active := createBoundFixtureBackedSession(t, ctx, harness, "runtime-switch", "runtime-switch")
	before, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range acpmock.DiagnosticsForCompozySession(before, active.ID) {
		if record.StrictMCPConfig != nil && *record.StrictMCPConfig {
			t.Fatal("runtime started with off before configuration changed")
		}
	}
	request := compozycontract.PutSettingsProviderRequest{Settings: compozycontract.SettingsProviderWritePayload{
		RuntimeMCP: "off", Command: alias, DisplayName: "ACP Mock", Harness: "acp", AuthMode: "none",
	}}
	if err := harness.HTTPJSON(
		ctx,
		http.MethodPut,
		"/api/settings/providers/claude?scope=user",
		request,
		nil,
	); err != nil {
		t.Fatal(err)
	}
	status, body := activationPromptHTTP(
		t,
		ctx,
		harness,
		active.ID,
		compozycontract.SendPromptRequest{
			Message:        "noop",
			MessageID:      "runtime-off-message",
			IdempotencyKey: "runtime-off-send",
		},
	)
	if status != http.StatusOK {
		t.Fatalf("prompt status %d: %s", status, body)
	}
	records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
	if err != nil {
		t.Fatal(err)
	}
	loads := 0
	for _, record := range acpmock.DiagnosticsForCompozySession(records, active.ID) {
		if record.LifecycleEvent == "session_load" {
			loads++
			if record.StrictMCPConfig == nil || !*record.StrictMCPConfig {
				t.Fatalf("reload omitted strict MCP config: %+v", record)
			}
		}
	}
	if loads != 1 {
		t.Fatalf("native session loads = %d, want 1", loads)
	}
	events, err := harness.SessionEvents(ctx, active.ID)
	if err != nil {
		t.Fatal(err)
	}
	if activationEventCount(events.Events, session.EventTypeMCPReloaded) != 1 {
		t.Fatal("switch did not emit exactly one reload")
	}
}

// Invariant: session MCP transports share scoped truth and runtime changes affect only their execution context. Owner: daemon public surfaces and ACP; IT-011, IT-014.
func TestDaemonSessionMCPReadSurfaces(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	// Invariant: custom-provider sessions remain readable without runtime-native inventory.
	// Owner: daemon HTTP session read; canonical suite: session MCP read surfaces.
	t.Run("Should return MCP summary for a provider without native inventory", func(t *testing.T) {
		t.Parallel()
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  mockFixturePath(t, "hosted_native_tools_fixture.json"),
				FixtureAgent: "hosted-native",
				AgentName:    "custom-mcp",
			}},
		})
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		upstream := httptest.NewServer(mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler())
		t.Cleanup(upstream.Close)
		if err := harness.HTTPJSON(ctx, http.MethodPut, "/api/settings/mcp-servers/shared?scope=user",
			compozycontract.PutSettingsMCPServerRequest{Server: compozycontract.SettingsMCPServerPayload{
				Name: "shared", Transport: "http", URL: upstream.URL,
			}}, nil); err != nil {
			t.Fatal(err)
		}
		active, err := harness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName: "custom-mcp", Name: "custom-provider-mcp", WorkspacePath: harness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatal(err)
		}
		route := "/api/workspaces/" + active.WorkspaceID + "/sessions/" + active.ID
		for _, phase := range []string{"created", "bound"} {
			if phase == "bound" {
				if _, err := harness.PromptSession(ctx, active.ID, "noop"); err != nil {
					t.Fatal(err)
				}
			}
			var detail compozycontract.SessionResponse
			if err := harness.HTTPJSON(ctx, http.MethodGet, route, nil, &detail); err != nil {
				t.Fatalf("%s session GET: %v", phase, err)
			}
			if detail.Session.MCPSummary == nil {
				t.Fatalf("%s custom-provider detail lacks MCP summary: %+v", phase, detail.Session)
			}
			var inventory compozycontract.SessionMCPResponse
			if err := harness.HTTPJSON(ctx, http.MethodGet, route+"/mcp", nil, &inventory); err != nil {
				t.Fatal(err)
			}
			if inventory.Runtime != acpmock.ProviderName || inventory.RuntimeDisplayName != acpmock.ProviderName ||
				inventory.RuntimeServers.Servers == nil || len(inventory.RuntimeServers.Servers) != 0 {
				t.Fatalf("custom provider acquired runtime-native inventory: %+v", inventory)
			}
		}
	})
	t.Run("Should share HTTP native and CLI bodies and isolate worktrees IT-011 IT-014", func(t *testing.T) {
		t.Parallel()
		driver, err := acpmock.DefaultDriverPath()
		if err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(t.TempDir(), "claude-agent-acp")
		if err := os.Symlink(driver, alias); err != nil {
			t.Fatal(err)
		}
		home := e2etest.NewHomePaths(t)
		fixture := mockFixturePath(t, "hosted_native_tools_fixture.json")
		_, err = acpmock.Register(
			home,
			acpmock.RegisterOptions{
				FixturePath:  fixture,
				FixtureAgent: "hosted-native",
				AgentName:    "session-mcp",
				ProviderName: "claude",
				DriverPath:   alias,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		root := initWorktreeE2ERepository(t)
		if err := os.MkdirAll(filepath.Join(root, ".compozy"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(root, ".compozy", compozyconfig.MCPJSONName),
			[]byte(`{"mcpServers":{"waiting":{"command":"must-never-start-waiting-mcp"}}}`),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			HomePaths: home, Workspace: e2etest.WorkspaceSeedOptions{Root: root},
			ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				for id := range compozyconfig.BuiltinProviders() {
					provider := cfg.Providers[id]
					provider.Models.Discovery.Enabled = new(false)
					cfg.Providers[id] = provider
				}
				provider := acpmock.ProviderConfig(alias)
				provider.Models.Discovery.Command = acpmock.BuildCommand(alias, fixture, "hosted-native", "", "claude")
				provider.Models.Discovery.Enabled = new(true)
				cfg.Providers["claude"] = provider
			}},
		})
		ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
		defer cancel()
		upstream := httptest.NewServer(mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler())
		t.Cleanup(upstream.Close)
		for _, name := range []string{"linear", "sentry"} {
			definition := compozycontract.PutSettingsMCPServerRequest{
				Server: compozycontract.SettingsMCPServerPayload{Name: name, Transport: "http", URL: upstream.URL},
			}
			if err := harness.HTTPJSON(
				ctx,
				http.MethodPut,
				"/api/settings/mcp-servers/"+name+"?scope=user",
				definition,
				nil,
			); err != nil {
				t.Fatal(err)
			}
		}
		readNativeBody := func(id string) compozycontract.SessionMCPResponse {
			t.Helper()
			page, err := harness.SessionTranscript(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range slices.Backward(page.Entries) {
				for _, part := range entry.Message.Parts {
					if part.ToolCallID != "hosted-mcp-list" || part.State != "output-available" {
						continue
					}
					var envelope struct {
						Raw struct {
							RawOutput compozycontract.SessionMCPResponse `json:"raw_output"`
						} `json:"raw"`
					}
					if err := jsonv2.Unmarshal(part.Output, &envelope); err != nil {
						t.Fatal(err)
					}
					return envelope.Raw.RawOutput
				}
			}
			t.Fatalf("session %s has no successful hosted MCP list result", id)
			return compozycontract.SessionMCPResponse{}
		}
		active := createBoundFixtureBackedSession(t, ctx, harness, "session-mcp", "read-model")
		route := "/api/workspaces/" + active.WorkspaceID + "/sessions/" + active.ID + "/mcp"
		// Background discovery can finish after the first bind; this provider refreshes on the next message.
		waitForRuntimeCondition(t, "both MCP catalogs discovered", 15*time.Second, func() bool {
			var body compozycontract.SessionMCPResponse
			if err := harness.HTTPJSON(ctx, http.MethodGet, route, nil, &body); err != nil {
				return false
			}
			for _, name := range []string{"linear", "sentry"} {
				if !slices.ContainsFunc(body.CompozyServers, func(row session.MCPServerRow) bool {
					return row.Name == name && row.CallableCount > 0
				}) {
					return false
				}
			}
			return true
		})
		if _, err := harness.PromptSession(ctx, active.ID, "noop"); err != nil {
			t.Fatalf("PromptSession(%q after discovery) error = %v", active.ID, err)
		}
		// Invariant: default-profile session detail resolves MCP summary through its workspace scope.
		// Owner: daemon HTTP session read; canonical suite: session MCP read surfaces.
		var detail compozycontract.SessionResponse
		if err := harness.HTTPJSON(ctx, http.MethodGet,
			"/api/workspaces/"+active.WorkspaceID+"/sessions/"+active.ID, nil, &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Session.ProfileID != store.DefaultProfileID || detail.Session.MCPSummary == nil {
			t.Fatalf("default-profile session detail lacks MCP summary: %+v", detail.Session)
		}

		var httpBody, cliBody compozycontract.SessionMCPResponse
		nativeBody := readNativeBody(active.ID)
		if err := harness.HTTPJSON(ctx, http.MethodGet, route, nil, &httpBody); err != nil {
			t.Fatal(err)
		}
		if err := harness.CLI.RunJSON(ctx, &cliBody, "session", "mcp", active.ID, "-o", "json"); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(httpBody, nativeBody) || !reflect.DeepEqual(httpBody, cliBody) {
			t.Fatalf("surface bodies differ: HTTP=%+v native=%+v CLI=%+v", httpBody, nativeBody, cliBody)
		}
		states := map[string]string{}
		for _, row := range httpBody.CompozyServers {
			states[row.Name] = row.State
		}
		if states["linear"] != "ready" || states["sentry"] != "ready" || states["waiting"] != "waiting_approval" {
			t.Fatalf("states=%+v, servers=%+v", states, httpBody.CompozyServers)
		}

		sessions := []compozycontract.SessionPayload{}
		paths := []string{}
		for _, name := range []string{"native-a", "native-b"} {
			wt := createWorktreeE2E(t, ctx, harness, harness.WorkspaceID, name)
			ready := waitForWorktreeE2EState(t, ctx, harness, harness.WorkspaceID, wt.ID, worktree.StateReady)
			if err := os.WriteFile(
				filepath.Join(ready.Worktree.Path, ".mcp.json"),
				[]byte(`{"mcpServers":{"`+name+`":{"command":"must-never-run-native-inventory"}}}`),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			created, err := harness.CreateSession(
				ctx,
				compozycontract.CreateSessionRequest{
					AgentName: "session-mcp",
					Name:      name,
					Workspace: harness.WorkspaceID,
					Worktree:  wt.ID,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			bound := bindFixtureBackedSession(t, ctx, harness, created, "noop")
			sessions = append(sessions, bound)
			paths = append(paths, ready.Worktree.Path)
			if body := readNativeBody(bound.ID); body.SessionID != bound.ID {
				t.Fatalf("hosted MCP session identity = %s, want %s", body.SessionID, bound.ID)
			}
		}
		for i, bound := range sessions {
			var result compozycontract.SessionMCPResponse
			if err := harness.HTTPJSON(
				ctx,
				http.MethodGet,
				"/api/workspaces/"+bound.WorkspaceID+"/sessions/"+bound.ID+"/mcp",
				nil,
				&result,
			); err != nil {
				t.Fatal(err)
			}
			own, foreign := false, false
			for _, row := range result.RuntimeServers.Servers {
				own = own || row.Name == []string{"native-a", "native-b"}[i]
				foreign = foreign || row.Name == []string{"native-b", "native-a"}[i]
			}
			if !own || foreign {
				t.Fatalf("session context leaked: %+v", result.RuntimeServers)
			}
		}
		if err := os.WriteFile(
			filepath.Join(paths[0], ".mcp.json"),
			[]byte(`{"mcpServers":{"native-a-changed":{"command":"must-never-run-native-inventory"}}}`),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		for i, bound := range sessions {
			before, err := harness.SessionEvents(ctx, bound.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := harness.PromptSession(ctx, bound.ID, "noop"); err != nil {
				t.Fatal(err)
			}
			after, err := harness.SessionEvents(ctx, bound.ID)
			if err != nil {
				t.Fatal(err)
			}
			delta := activationEventCount(
				after.Events,
				session.EventTypeMCPReloaded,
			) - activationEventCount(
				before.Events,
				session.EventTypeMCPReloaded,
			)
			want := 0
			if i == 0 {
				want = 1
			}
			if delta != want {
				t.Fatalf("worktree %d reloads=%d want=%d", i, delta, want)
			}
		}
	})
}

// IT-011 reuses the real execution-consent fixture for waiting, allowed and revoked states.
func assertSessionMCPConsentReadParity(
	t *testing.T,
	ctx context.Context,
	h *e2etest.RuntimeHarness,
	client *sdkmcp.ClientSession,
	id, state string,
) {
	t.Helper()
	var httpBody, nativeBody compozycontract.SessionMCPResponse
	if err := h.HTTPJSON(
		ctx,
		http.MethodGet,
		"/api/workspaces/"+h.WorkspaceID+"/sessions/"+id+"/mcp",
		nil,
		&httpBody,
	); err != nil {
		t.Fatal(err)
	}
	callHostedMCPToolJSON(t, ctx, client, toolspkg.ToolIDSessionMCPList.String(), map[string]any{}, &nativeBody)
	wantState := state
	if state == "ready" && httpBody.PendingReload {
		wantState = "applies_next_message"
	}
	if !reflect.DeepEqual(httpBody, nativeBody) || len(httpBody.CompozyServers) != 1 ||
		httpBody.CompozyServers[0].State != wantState {
		t.Fatalf("MCP bodies: HTTP=%+v native=%+v want=%s", httpBody, nativeBody, state)
	}
}

// IT-010 and IT-011 exercise hosted tools, session recovery and the durable queue in the same daemon.
type credentialMockDaemon struct {
	*terminalApprovals
	daemon       *Daemon
	deps         RuntimeDeps
	sessions     *session.Manager
	home         compozyconfig.HomePaths
	registration acpmock.Registration
	binary       string
}

func newCredentialMockDaemon(t *testing.T, binary string, disconnected bool) *credentialMockDaemon {
	t.Helper()
	home := testHomePaths(t)
	fixture, err := acpmock.LoadFixture(mockFixturePath(t, "browser_credential_dock_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	agent := &fixture.Agents[0]
	if disconnected {
		agent.Turns[1].Steps = []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "The connection closed."}}
	}
	agent.Turns = append(agent.Turns, acpmock.TurnFixture{
		Name: "inspect", Match: acpmock.TurnMatch{UserText: "inspect access"},
		Steps: []acpmock.Step{
			{
				Kind:       acpmock.StepKindNativeToolCall,
				ToolID:     string(toolspkg.ToolIDCredentialList),
				ToolCallID: "list",
				RawInput:   json.RawMessage(`{}`),
			},
			{
				Kind:       acpmock.StepKindNativeToolCall,
				ToolID:     string(toolspkg.ToolIDCredentialStatus),
				ToolCallID: "status",
				RawInput:   json.RawMessage(`{}`),
			},
			{Kind: acpmock.StepKindAssistant, Text: "I checked access."},
		},
	})
	path := filepath.Join(t.TempDir(), "credential.json")
	writeSessionOriginFixture(t, path, fixture)
	reg, err := acpmock.Register(
		home,
		acpmock.RegisterOptions{FixturePath: path, FixtureAgent: agent.Name, ProviderName: acpmock.ProviderName},
	)
	if err != nil {
		t.Fatal(err)
	}
	h := &credentialMockDaemon{home: home, registration: reg, binary: binary, terminalApprovals: &terminalApprovals{
		actor: credential.Actor{
			DeviceID:      credential.LocalDeviceID,
			LocalOperator: true,
			Kind:          remoteproto.DeviceKindMobile,
		},
		root: filepath.Join(t.TempDir(), "workspace"),
	}}
	h.boot(t, nil)
	h.clock.Store(time.Now().Unix())
	h.registerPhone(t)
	ws := resolveDaemonWorkspace(t, h.daemon.workspaceResolver, h.root)
	s, err := h.sessions.Create(
		t.Context(),
		&session.CreateOpts{AgentName: reg.AgentName, Workspace: ws.ID, Type: session.SessionTypeUser},
	)
	if err != nil {
		t.Fatal(err)
	}
	h.caller = credential.Caller{SessionID: s.ID, WorkspaceID: ws.ID, ProfileID: s.ProfileID}
	return h
}

func (h *credentialMockDaemon) boot(t *testing.T, beforeWakes func(RuntimeDeps) error) {
	t.Helper()
	cfg := e2etest.SeedConfig(t, h.home, e2etest.ConfigSeedOptions{
		SocketPath: h.home.DaemonSocket,
		Providers: map[string]compozyconfig.ProviderConfig{
			acpmock.ProviderName: acpmock.ProviderConfig(h.registration.DriverPath),
		},
		Mutate: func(c *compozyconfig.Config) {
			c.Automation.Enabled = false
			c.Roles.AutoTitle.Enabled = false
			c.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
			c.ProviderUsage.Enabled = false
			c.Tools.Enabled = true
			c.Tools.HostedMCPEnabled = true
			c.Session.Supervision.IdleReleaseAfter = time.Minute
		},
	})
	d := newTestDaemon(t, h.home, &cfg)
	d.executable = func() (string, error) { return h.binary, nil }
	server := d.udsFactory
	d.udsFactory = func(ctx context.Context, deps RuntimeDeps) (Server, error) {
		h.deps = deps
		// Boot repairs session metadata before it creates the server. Wake delivery starts later.
		if beforeWakes != nil {
			if err := beforeWakes(deps); err != nil {
				return nil, err
			}
		}
		return server(ctx, deps)
	}
	if err := d.boot(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if h.daemon == d {
			if err := d.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		}
	})
	h.daemon = d
	h.db = d.registry.(*globaldb.GlobalDB)
	h.sessions = d.sessions.(*session.Manager)
	h.engine = h.deps.Credentials
	if h.engine == nil || h.deps.CredentialSources == nil {
		t.Fatal("missing integration credential source")
	}
}

// Cross the worker loop once before approval. No earlier delivery pass can race the test boundary.
func (h *credentialMockDaemon) pauseWakes(t *testing.T) {
	t.Helper()
	paused := make(chan struct{})
	signal := sync.OnceFunc(func() { close(paused) })
	h.engine.EnableWakes(func(context.Context) error { signal(); return nil })
	ctx := testutil.Context(t)
	select {
	case <-paused:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func (h *credentialMockDaemon) stopForRestart(t *testing.T) {
	t.Helper()
	// An operator stop ends credential access before the next boot can recover the session.
	h.daemon.restartRequested = true
	if err := h.daemon.Shutdown(testutil.Context(t)); err != nil {
		t.Fatal(err)
	}
	h.daemon = nil
}

func (h *credentialMockDaemon) restart(t *testing.T) {
	t.Helper()
	h.stopForRestart(t)
	h.boot(t, nil)
}

func (h *credentialMockDaemon) prompt(t *testing.T, msg string) {
	t.Helper()
	ctx := testutil.Context(t)
	stream, err := h.sessions.Prompt(ctx, h.caller.SessionID, msg)
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case _, ok := <-stream:
			if !ok {
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func (h *credentialMockDaemon) read(t *testing.T, id string) credential.Request {
	t.Helper()
	r, err := h.engine.Read(t.Context(), id, h.caller)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (h *credentialMockDaemon) filter() credential.Filter {
	return credential.Filter{Session: h.caller.SessionID, Profile: h.caller.ProfileID, Limit: 10}
}

func (h *credentialMockDaemon) ask(t *testing.T) credential.Request {
	t.Helper()
	ctx := t.Context()
	h.prompt(t, "inspect access")
	if _, err := h.deps.CredentialSources.Check(ctx, h.caller.ProfileID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.engine.Sweep(ctx, false, ""); err != nil {
		t.Fatal(err)
	}
	rows, recent, err := h.engine.List(ctx, h.filter())
	if err != nil || len(rows)+len(recent) != 0 {
		t.Fatalf("reads created a request or failed: %v", err)
	}
	h.prompt(t, "log in to the demo")
	rows, _, err = h.engine.List(ctx, h.filter())
	if err != nil || len(rows) != 1 {
		t.Fatalf("pending requests = %d, want one: %v", len(rows), err)
	}
	return rows[0]
}

// Fail the final write after the real queue commits. The next boot must find its receipt.
type interruptedCredentialMark struct{ credentialWakeStore }

func (interruptedCredentialMark) CompleteCredentialWake(context.Context, string, string) error {
	return context.Canceled
}

func (h *credentialMockDaemon) waker() credentialWaker {
	return credentialWaker{
		db:       h.db,
		engine:   h.engine,
		sessions: h.sessions,
		recovery: session.NewCheckpointResumeFilter(),
	}
}

func (h *credentialMockDaemon) awaitWake(t *testing.T, id, reason string) {
	t.Helper()
	testutil.Eventually(t, "one credential turn", 20*time.Second, func() bool {
		records, err := acpmock.ReadDiagnostics(h.registration.DiagnosticsPath)
		if err != nil {
			return false
		}
		var count int
		for _, turn := range acpmock.PromptDiagnostics(records) {
			_, wake, ok := strings.Cut(turn.Prompt, "[COMPOZY CREDENTIAL - NOT USER INPUT]")
			if !ok {
				continue
			}
			count++
			if strings.Contains(wake, probePrompt) || strings.Contains(wake, "DEMO_PASSWORD") {
				t.Fatal("credential wake exposed command or field data")
			}
			if !strings.Contains(wake, id) || !strings.Contains(wake, reason) {
				t.Fatal("wake omitted the request ID or decision")
			}
		}
		if count > 1 {
			t.Fatal("duplicate credential turn")
		}
		_, err = h.sessions.ActivePromptRun(t.Context(), h.caller.SessionID)
		return count == 1 && errors.Is(err, session.ErrPromptNotActive)
	})
}

func TestDaemonCredentialWake(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Setenv("COMPOZY_TEST_CREDENTIAL_SOURCE", "1")
	t.Setenv("COMPOZY_VAULT_KEY", "")
	binary := e2etest.BuildCompozyBinary(t)
	for _, boundary := range []string{"without restart", "before decision", "before queue", "before mark"} {
		t.Run("Should run the approved command once "+boundary, func(t *testing.T) {
			h := newCredentialMockDaemon(t, binary, false)
			ctx := t.Context()
			r := h.ask(t)
			switch boundary {
			case "before decision":
				h.restart(t)
			case "before queue", "before mark":
				h.pauseWakes(t)
			}
			h.clock.Store(time.Now().Unix())
			grant := h.approve(t, r, credential.ScopeOnce)
			if boundary == "before mark" {
				w := h.waker()
				w.db = interruptedCredentialMark{h.db}
				if err := w.deliver(ctx); !errors.Is(err, context.Canceled) {
					t.Fatalf("interrupt after enqueue: %v", err)
				}
				h.awaitWake(t, r.RequestID, "approved for one use")
			}
			if boundary == "before queue" || boundary == "before mark" {
				if h.read(t, r.RequestID).WakeState != credential.WakeDue {
					t.Fatal("lost due wake before restart")
				}
				h.restart(t)
			}
			testutil.Eventually(t, "wake receipt", 20*time.Second, func() bool {
				return h.read(t, r.RequestID).WakeState == credential.WakeSent
			})
			if err := h.waker().deliver(ctx); err != nil {
				t.Fatal(err)
			}
			h.awaitWake(t, r.RequestID, "approved for one use")
			uses, err := h.engine.History(ctx, h.filter())
			if err != nil || len(uses) != 1 || uses[0].GrantID != grant.GrantID ||
				uses[0].Result != string(credential.Delivered) {
				t.Fatalf("expected one delivery for the approved command, got %d uses: %v", len(uses), err)
			}
		})
	}
	t.Run("Should explain a disconnected source without running a command", func(t *testing.T) {
		h := newCredentialMockDaemon(t, binary, true)
		r := h.ask(t)
		changes, err := h.deps.CredentialSources.Disconnect(t.Context(), h.caller.ProfileID)
		if err != nil {
			t.Fatal(err)
		}
		for _, change := range changes {
			h.engine.Publish(t.Context(), change)
		}
		h.awaitWake(t, r.RequestID, "source_disconnected")
		if uses, err := h.engine.History(t.Context(), h.filter()); err != nil || len(uses) != 0 {
			t.Fatalf("unexpected use after disconnect: %v", err)
		}
	})
}

// IT-011. A runtime exit and a session end have different effects on the same three durable records.
func TestDaemonCredentialLifetime(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Setenv("COMPOZY_TEST_CREDENTIAL_SOURCE", "1")
	t.Setenv("COMPOZY_VAULT_KEY", "")
	binary := e2etest.BuildCompozyBinary(t)
	for _, action := range []string{
		"shutdown", "crash", "agent crash", "idle release", "operator stop", "archive", "delete", "profile move",
	} {
		t.Run("Should enforce credential lifetime on "+action, func(t *testing.T) {
			ctx := t.Context()
			h := newCredentialMockDaemon(t, binary, false)
			r := h.ask(t)
			h.pauseWakes(t)
			id := h.caller.SessionID
			if action == "idle release" {
				moves := session.NewMoveService(
					h.sessions,
					h.db,
					nil,
					compozyconfig.SessionMoveConfig{},
					session.MoveEnvironment{},
				)
				_, err := moves.Inspect(ctx, id, "")
				if moveErr, ok := errors.AsType[*session.MoveError](
					err,
				); !ok ||
					moveErr.Code != "move_session_busy_interaction" {
					t.Fatalf("move with pending request: %v", err)
				}
			}
			open := h.request(t, credential.Destination{Command: &credential.Command{Command: "true", Cwd: h.root}},
				[]credential.FieldBinding{{Ref: probePasswordRef, Env: "DEMO_PASSWORD"}})
			h.clock.Store(time.Now().Unix())
			h.approve(t, r, credential.ScopeOnce)
			preserved := func(engine *credential.Engine) error {
				decided, err := engine.Read(ctx, r.RequestID, h.caller)
				if err != nil {
					return err
				}
				pending, err := engine.Read(ctx, open.RequestID, h.caller)
				if err != nil {
					return err
				}
				if pending.Status != credential.RequestPending ||
					decided.WakeState != credential.WakeDue ||
					decided.Grant == nil ||
					decided.Grant.State != credential.GrantActive {
					return errors.New("lost request, due wake or grant")
				}
				return nil
			}
			requirePreserved := func() {
				t.Helper()
				if err := preserved(h.engine); err != nil {
					t.Fatal(err)
				}
			}
			requirePreserved()
			switch action {
			case "idle release":
				// The first idle observation must follow the last progress signal's validity window.
				policy := h.daemon.config.Session.Supervision
				idle := time.Now().Add(2*policy.ActivityHeartbeatInterval + time.Second)
				for _, at := range []time.Time{idle, idle.Add(policy.IdleReleaseAfter)} {
					if err := h.sessions.Supervise(ctx, at); err != nil {
						t.Fatal(err)
					}
				}
				info, err := h.sessions.Status(ctx, id)
				if err != nil || info.RuntimeStatus != session.RuntimeStatusUnbound {
					t.Fatalf("runtime was not released: %v", err)
				}
				requirePreserved()
				return
			case "crash", "agent crash":
				// Restore the active metadata only after the fixture process exits.
				active, ok := h.sessions.Get(id)
				if !ok {
					t.Fatal("missing active session")
				}
				meta := active.Meta()
				h.stopForRestart(t)
				want := store.StopShutdown
				if action == "agent crash" {
					// The daemon recorded the process failure before it could settle the session.
					meta.Failure = &store.SessionFailure{
						Kind: store.FailureProcess, Summary: "agent exited unexpectedly",
					}
					want = store.StopAgentCrashed
				}
				if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
				h.boot(t, func(deps RuntimeDeps) error {
					info, err := deps.Sessions.Status(ctx, id)
					if err != nil {
						return err
					}
					if info.State != session.StateStopped || info.StopReason != want {
						return fmt.Errorf("recovered %s/%s, want stopped/%s", info.State, info.StopReason, want)
					}
					return preserved(deps.Credentials)
				})
				if action == "agent crash" {
					requirePreserved()
				}
				return
			case "operator stop":
				if err := h.sessions.Stop(ctx, id); err != nil {
					t.Fatal(err)
				}
			default:
				if err := h.sessions.StopWithCause(ctx, id, session.CauseShutdown, ""); err != nil {
					t.Fatal(err)
				}
				requirePreserved()
				switch action {
				case "shutdown":
					return
				case "archive":
					if _, err := h.sessions.Archive(ctx, h.caller.WorkspaceID, id); err != nil {
						t.Fatal(err)
					}
				case "delete":
					if err := h.sessions.Delete(ctx, id); err != nil {
						t.Fatal(err)
					}
					for _, requestID := range []string{open.RequestID, r.RequestID} {
						if _, err := h.engine.Read(ctx, requestID, h.caller); !errors.Is(err, credential.ErrNotFound) {
							t.Fatalf("request after deletion: %v", err)
						}
					}
					grants, err := h.engine.Grants(ctx, h.filter())
					if err != nil || len(grants) != 0 {
						t.Fatalf("grant after deletion: %v", err)
					}
					return
				case "profile move":
					target, err := h.deps.Profiles.Create(ctx, profile.CreateInput{Name: "target"})
					if err != nil {
						t.Fatal(err)
					}
					_, err = h.sessions.MoveToProfile(ctx, session.MoveToProfileOpts{WorkspaceID: h.caller.WorkspaceID,
						SessionID: id, ProfileID: h.caller.ProfileID, TargetProfileID: target.ID})
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			// Use the stale decision too. A stop must win even if the worker already selected this row.
			if err := h.waker().deliverOne(ctx, r); err != nil {
				t.Fatal(err)
			}
			decided := h.read(t, r.RequestID)
			if h.read(t, open.RequestID).Status != credential.RequestCanceled ||
				decided.WakeState != credential.WakeDropped ||
				decided.Grant == nil ||
				decided.Grant.State != credential.GrantEnded {
				t.Fatal("session end retained access or wake")
			}
			admitted, err := h.sessions.SyntheticWakeAdmitted(
				ctx,
				id,
				credential.WakePrefix+r.RequestID+":"+credential.RequestApproved,
			)
			if err != nil || admitted {
				t.Fatalf("unexpected wake after session end: %v", err)
			}
		})
	}
}
