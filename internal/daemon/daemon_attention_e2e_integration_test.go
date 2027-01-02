//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestDaemonE2EAttentionTruthJourneys verifies public attention and durable decision outcomes.
func TestDaemonE2EAttentionTruthJourneys(t *testing.T) {
	acpmock.RequireDriver(t)

	for _, tc := range []struct {
		name      string
		fullQueue bool
	}{
		{name: "Should resume an idle session with its late clarification answer"},
		{name: "Should retry a late clarification when the next turn's queue is full", fullQueue: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testAttentionClarificationContinuation(t, tc.fullQueue)
		})
	}

	t.Run(
		"Should submit an ordered questionnaire through UDS and cancel a second request from the CLI",
		func(t *testing.T) {
			t.Parallel()
			options := attentionTruthRuntimeOptions(t)
			harness := e2etest.StartRuntimeHarness(t, &options)
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			target := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "questionnaire")
			client := attentionHostedMCPClient(t, ctx, harness, "attention-agent", target.ID)
			defer closeAttentionMCPClient(t, client)
			args := map[string]any{
				"mode": "blocking",
				"questions": []toolspkg.ClarifyItem{
					{
						Question:    "Where?",
						Description: "Select the destination.",
						Choices:     []string{"Staging", "Preview"},
						Recommended: new(0),
					},
					{Question: "Which branch?"},
				},
			}
			call := startAttentionQuestion(ctx, client, args)
			pending := waitForAttentionInteractionWhileCallPending(
				t,
				ctx,
				harness,
				target.ID,
				store.PendingInteractionKindClarify,
				call,
			)
			if pending.Mode != toolspkg.ClarifyModeBlocking || len(pending.Questions) != 2 ||
				pending.Questions[0].Description != "Select the destination." || pending.Questions[0].Recommended == nil {
				t.Fatalf("questionnaire metadata = %#v", pending)
			}
			waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeWaitingForInput)
			assertKeepaliveCallBlocked(t, call)
			path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/sessions/" +
				url.PathEscape(target.ID) + "/clarifications/" + url.PathEscape(pending.ProviderRequestID) + "/answer"
			input := compozycontract.ClarificationAnswerRequest{Answers: []toolspkg.ClarifyItemAnswerRequest{
				{ChoiceIndex: new(1)}, {Text: "main"},
			}}
			var response compozycontract.ClarifyAnswer
			if err := harness.UDSJSON(ctx, http.MethodPost, path, input, &response); err != nil {
				t.Fatal(err)
			}
			var result toolspkg.ClarifyAnswer
			tool := toolspkg.ToolIDClarify.String()
			decodeAttentionStructuredResult(t, tool, awaitAttentionNativeCall(t, ctx, tool, call), &result)
			for _, answers := range [][]toolspkg.ClarifyItemAnswer{response.Answers, result.Answers} {
				if len(answers) != 2 || answers[0].Choice == nil || *answers[0].Choice != 1 ||
					answers[1].Text != "main" {
					t.Fatalf("ordered answers = %#v", answers)
				}
			}
			second := startAttentionQuestion(ctx, client, args)
			next := waitForAttentionInteractionWhileCallPending(
				t,
				ctx,
				harness,
				target.ID,
				store.PendingInteractionKindClarify,
				second,
			)
			canceled := answerKeepaliveClarify(t, ctx, harness, target.ID, next.ProviderRequestID, "--cancel")
			var dismissed toolspkg.ClarifyAnswer
			decodeAttentionStructuredResult(t, tool, awaitAttentionNativeCall(t, ctx, tool, second), &dismissed)
			if !canceled.Canceled || !dismissed.Canceled || dismissed.Fallback || len(dismissed.Answers) != 0 {
				t.Fatalf("CLI cancel = %#v, native result = %#v", canceled, dismissed)
			}
			waitForAttentionStatusOutsideNeedsYou(t, ctx, harness, target.ID)
		},
	)

	t.Run("Should keep working while an optional answer queues behind the active turn", func(t *testing.T) {
		t.Parallel()
		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		target := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "questionnaire-optional")
		client := attentionHostedMCPClient(t, ctx, harness, "attention-agent", target.ID)
		defer closeAttentionMCPClient(t, client)
		prompt := startAttentionHoldingPrompt(t, ctx, harness, target.ID)
		call := startAttentionQuestion(ctx, client, map[string]any{"mode": "nonblocking", "question": "Which branch?"})
		var result toolspkg.ClarifyAnswer
		tool := toolspkg.ToolIDClarify.String()
		decodeAttentionStructuredResult(t, tool, awaitAttentionNativeCall(t, ctx, tool, call), &result)
		if !result.Pending || result.PendingRequestID == "" {
			t.Fatalf("native result = %#v, want pending request", result)
		}
		waitForAttentionStatusOutsideNeedsYou(t, ctx, harness, target.ID)
		items := readKeepalivePending(t, ctx, harness, target.ID).Clarifications
		if len(items) != 1 || items[0].RequestID != result.PendingRequestID ||
			items[0].Mode != toolspkg.ClarifyModeNonblocking {
			t.Fatalf("optional request = %#v", items)
		}
		path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/sessions/" + url.PathEscape(target.ID)
		var response compozycontract.ClarifyAnswer
		input := compozycontract.ClarificationAnswerRequest{Text: "main"}
		endpoint := path + "/clarifications/" + url.PathEscape(result.PendingRequestID) + "/answer"
		if err := harness.HTTPJSON(ctx, http.MethodPost, endpoint, input, &response); err != nil {
			t.Fatal(err)
		}
		var queue compozycontract.SessionInputListResponse
		if err := harness.HTTPJSON(ctx, http.MethodGet, path+"/prompt/queue", nil, &queue); err != nil {
			t.Fatal(err)
		}
		if len(queue.Inputs) != 1 || queue.Inputs[0].Text != "Which branch?\nResponse: main" {
			t.Fatalf("optional answer queue = %#v", queue)
		}
		cancelAttentionPrompt(t, ctx, harness, target.ID)
		awaitAttentionPromptTermination(t, ctx, prompt)
	})

	t.Run("Should expose and clear a clarification through catalog, status, and CLI", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		target := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "clarify-attention")
		leaseID := acquireAttentionPresence(t, ctx, harness, target.ID)
		releaseAttentionPresence(t, ctx, harness, target.ID, leaseID)

		registration, ok := harness.MockAgentRegistration("attention-agent")
		if !ok {
			t.Fatal("MockAgentRegistration(attention-agent) = missing")
		}
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(attention-agent) error = %v", err)
		}
		client := startHostedMCPClient(
			t,
			ctx,
			requireHostedMCPStdioServer(t, diagnostics, hostedMCPServerEarliest),
		)
		defer func() {
			if closeErr := client.Close(); closeErr != nil {
				t.Errorf("Close(hosted MCP client) error = %v", closeErr)
			}
		}()

		catalog := startAttentionCatalogObservation(t, ctx, harness, target.ID, session.BadgeWaitingForInput)
		call := startAttentionClarifyCall(ctx, client)
		interaction := waitForAttentionInteraction(
			t,
			ctx,
			harness,
			target.ID,
			store.PendingInteractionKindClarify,
		)
		waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeWaitingForInput)
		awaitAttentionCatalogObservation(t, ctx, catalog)

		var answer compozycontract.ClarifyAnswer
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&answer,
			"session", "clarify", "answer", target.ID, interaction.ProviderRequestID,
			"--choice", "2",
			"-o", "json",
		); err != nil {
			t.Fatalf("CLI clarify answer error = %v", err)
		}
		if answer.Outcome != store.PendingInteractionOutcomeAnswered ||
			answer.RequestID != interaction.ProviderRequestID || answer.ResolvedAnswer != "Safe" {
			t.Fatalf("CLI clarify answer = %#v", answer)
		}
		awaitAttentionClarifyCall(t, ctx, call)
		waitForAttentionStatusOutsideNeedsYou(t, ctx, harness, target.ID)
		assertAttentionListEmpty(t, ctx, harness)
	})

	t.Run("Should expire a pre-restart permission and reject a late answer", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()

		target := createFixtureBackedSession(t, ctx, harness, "attention-agent", "permission-attention")
		catalog := startAttentionCatalogObservation(t, ctx, harness, target.ID, session.BadgeWaitingForAuth)
		prompt := startAttentionPermissionPrompt(ctx, harness, target.ID)
		interaction := waitForAttentionInteraction(
			t,
			ctx,
			harness,
			target.ID,
			store.PendingInteractionKindPermission,
		)
		waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeWaitingForAuth)
		awaitAttentionCatalogObservation(t, ctx, catalog)

		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := harness.Stop(stopCtx); err != nil {
			stopCancel()
			t.Fatalf("Stop(before attention restart) error = %v", err)
		}
		stopCancel()
		awaitAttentionPromptTermination(t, ctx, prompt)

		// The diagnostics path is part of the provider command that identifies the accepted route.
		registration, ok := harness.MockAgentRegistration("attention-agent")
		if !ok {
			t.Fatal("MockAgentRegistration(attention-agent) = missing")
		}
		restartOptions := options
		restartOptions.MockAgents[0].DiagnosticsPath = registration.DiagnosticsPath
		restartOptions.BinaryPath = harness.BinaryPath
		restartOptions.HomePaths = harness.HomePaths
		restartOptions.Workspace = e2etest.WorkspaceSeedOptions{Root: harness.WorkspaceRoot}
		restarted := e2etest.StartRuntimeHarness(t, &restartOptions)
		// The lost turn's settled permission must refuse late answers and clear attention.
		waitForAttentionInteractionAbsent(t, ctx, restarted, target.ID, interaction.InteractionID)
		testutil.Eventually(t, "the interrupted permission turn to resume", 10*time.Second, func() bool {
			history, err := restarted.SessionEvents(ctx, target.ID)
			if err != nil {
				t.Fatalf("read permission turn events: %v", err)
			}
			return slices.ContainsFunc(history.Events, func(event compozycontract.SessionEventPayload) bool {
				return event.Type == events.SessionRestartResumed && event.TurnID == interaction.TurnID
			})
		})
		waitForAttentionStatusOutsideNeedsYou(t, ctx, restarted, target.ID)
		assertAttentionListEmpty(t, ctx, restarted)
		settled := readAttentionCanceledInteraction(t, ctx, restarted, target.ID, interaction.InteractionID)

		_, stderr, err := restarted.CLI.RunInDir(
			ctx,
			restarted.WorkspaceRoot,
			"session", "approve", target.ID,
			"--request-id", interaction.ProviderRequestID,
			"--decision", "allow-once",
			"-o", "json",
		)
		assertAttentionCLIExitCode(t, err, 65, stderr)
		var refusal struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(stderr), &refusal); err != nil {
			t.Fatalf("decode CLI late permission refusal: %v; stderr=%s", err, stderr)
		}
		if refusal.Error != session.ErrPendingPermissionCanceled.Error() {
			t.Fatalf("CLI late permission refusal = %q, want %q", refusal.Error, session.ErrPendingPermissionCanceled)
		}
		after := readAttentionCanceledInteraction(t, ctx, restarted, target.ID, interaction.InteractionID)
		if after.Resolution != settled.Resolution || after.ResolvedBy != settled.ResolvedBy ||
			!after.ResolvedAt.Equal(*settled.ResolvedAt) {
			t.Fatalf("late approval changed cancellation: before %#v, after %#v", settled, after)
		}
		waitForAttentionInteractionAbsent(t, ctx, restarted, target.ID, interaction.InteractionID)
		assertAttentionListEmpty(t, ctx, restarted)
	})

	t.Run("Should request permission again after restart before the action runs (IT-031)", func(t *testing.T) {
		t.Parallel()
		options := attentionTruthRuntimeOptions(t)
		fixture, err := acpmock.LoadFixture(options.MockAgents[0].FixturePath)
		if err != nil {
			t.Fatal(err)
		}
		turns := fixture.Agents[0].Turns
		index := slices.IndexFunc(turns, func(turn acpmock.TurnFixture) bool { return turn.Name == "permission" })
		if index < 0 {
			t.Fatal("missing permission turn")
		}
		retry := turns[index]
		retry.Name = "permission-after-restart"
		retry.Match = acpmock.TurnMatch{
			TurnSource:          "synthetic",
			RawUserTextContains: "Request it again if you still need it.",
		}
		fixture.Agents[0].Turns = append([]acpmock.TurnFixture{retry}, turns...)
		data, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "request-again.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		options.MockAgents[0].FixturePath = path
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		target := createFixtureBackedSession(t, ctx, harness, "attention-agent", "request-again")
		prompt := startAttentionPermissionPrompt(ctx, harness, target.ID)
		old := waitForAttentionInteraction(t, ctx, harness, target.ID, store.PendingInteractionKindPermission)
		registration, ok := harness.MockAgentRegistration("attention-agent")
		if !ok {
			t.Fatal("missing agent registration")
		}
		if err := harness.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		awaitAttentionPromptTermination(t, ctx, prompt)
		options.MockAgents[0].DiagnosticsPath = registration.DiagnosticsPath
		options.BinaryPath = harness.BinaryPath
		options.HomePaths = harness.HomePaths
		options.Workspace = e2etest.WorkspaceSeedOptions{Root: harness.WorkspaceRoot}
		restarted := e2etest.StartRuntimeHarness(t, &options)
		settled := readAttentionCanceledInteraction(t, ctx, restarted, target.ID, old.InteractionID)
		if settled.Resolution != store.RestartPermissionCanceled {
			t.Fatalf("old permission = %+v", settled)
		}
		fresh := waitForAttentionInteraction(t, ctx, restarted, target.ID, store.PendingInteractionKindPermission)
		if fresh.InteractionID == old.InteractionID || fresh.TurnID == old.TurnID ||
			fresh.Status != store.PendingInteractionStatusPending {
			t.Fatalf("permission before and after restart = %+v, %+v", old, fresh)
		}
		waitForAttentionStatus(t, ctx, restarted, target.ID, session.BadgeWaitingForAuth)
		if err := restarted.ApproveSessionPermission(ctx, target.ID, compozycontract.ApproveSessionRequest{
			RequestID: fresh.ProviderRequestID, Decision: "allow-once",
		}); err != nil {
			t.Fatal(err)
		}
		waitForAttentionInteractionAbsent(t, ctx, restarted, target.ID, fresh.InteractionID)
		readAttentionCanceledInteraction(t, ctx, restarted, target.ID, old.InteractionID)
	})

	t.Run("Should keep done across status reads until presence marks the session seen", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		target := createFixtureBackedSession(t, ctx, harness, "attention-agent", "done-attention")
		catalog := startAttentionCatalogObservation(t, ctx, harness, target.ID, session.BadgeDone)
		if _, err := harness.PromptSession(ctx, target.ID, "complete turn"); err != nil {
			t.Fatalf("PromptSession(complete turn) error = %v", err)
		}
		awaitAttentionCatalogObservation(t, ctx, catalog)
		waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeDone)
		waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeDone)
		assertSessionListedWithBadge(t, ctx, harness, target.ID, session.BadgeDone)

		leaseID := acquireAttentionPresence(t, ctx, harness, target.ID)
		waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeIdle)
		releaseAttentionPresence(t, ctx, harness, target.ID, leaseID)
	})

	t.Run("Should expose every bounded wait CLI outcome [E2E-004]", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()

		target := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "wait-journey")
		client := attentionHostedMCPClient(t, ctx, harness, "attention-agent", target.ID)
		defer closeAttentionMCPClient(t, client)

		clarify := startAttentionClarifyCall(ctx, client)
		interaction := waitForAttentionInteraction(
			t,
			ctx,
			harness,
			target.ID,
			store.PendingInteractionKindClarify,
		)
		stdout, stderr, err := harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "wait", target.ID,
			"--until", "waiting-for-input,waiting-for-auth,stopped,failed",
			"--timeout", "5s",
		)
		if err != nil {
			t.Fatalf("CLI session wait(state reached) error = %v; stderr=%s", err, stderr)
		}
		if !strings.Contains(stdout, "waiting-for-input") {
			t.Fatalf("CLI session wait(state reached) output = %q", stdout)
		}
		var answer compozycontract.ClarifyAnswer
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&answer,
			"session", "clarify", "answer", target.ID, interaction.ProviderRequestID,
			"--choice", "2",
			"-o", "json",
		); err != nil {
			t.Fatalf("CLI clarify answer after wait error = %v", err)
		}
		awaitAttentionClarifyCall(t, ctx, clarify)

		_, stderr, err = harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "wait", target.ID, "--until", "sleeping",
		)
		assertAttentionCLIExitCode(t, err, 65, stderr)

		hold := startAttentionHoldingPrompt(t, ctx, harness, target.ID)
		status := waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeRunning)
		if !status.ActivePrompt {
			t.Fatalf("CLI session status does not report the active turn: %#v", status)
		}
		stdout, stderr, err = harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "wait", target.ID, "--until", "idle", "--timeout", "250ms", "-o", "json",
		)
		assertAttentionCLIExitCode(t, err, 75, stderr+"; stdout="+stdout)
		var timeoutOutcome compozycontract.SessionWaitResponse
		if decodeErr := json.Unmarshal([]byte(stdout), &timeoutOutcome); decodeErr != nil {
			t.Fatalf("decode CLI session wait timeout output error = %v; stdout=%s", decodeErr, stdout)
		}
		if timeoutOutcome.Outcome != string(session.WaitResultTimeout) {
			t.Fatalf("CLI session wait timeout = %#v", timeoutOutcome)
		}
		cancelAttentionPrompt(t, ctx, harness, target.ID)
		awaitAttentionPromptTermination(t, ctx, hold)
		var settled compozycontract.SessionWaitResponse
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&settled,
			"session",
			"wait",
			target.ID,
			"--until",
			"idle",
			"--timeout",
			"5s",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI session wait after cancellation: %v", err)
		}
		if settled.Outcome != string(session.WaitResultStateReached) ||
			(settled.State != string(session.BadgeIdle) && settled.State != string(session.BadgeDone)) {
			t.Fatalf("CLI session wait after cancellation = %#v, want idle or done", settled)
		}
		status = waitForAttentionStatus(t, ctx, harness, target.ID, session.Badge(settled.State))
		if status.ActivePrompt {
			t.Fatalf("CLI session status still reports an active turn: %#v", status)
		}

		deleted := createFixtureBackedSession(t, ctx, harness, "attention-agent", "deleted-wait-target")
		for _, args := range [][]string{
			{"session", "stop", deleted.ID, "--wait"},
			{"session", "remove", deleted.ID},
		} {
			if _, commandStderr, commandErr := harness.CLI.RunInDir(
				ctx,
				harness.WorkspaceRoot,
				args...,
			); commandErr != nil {
				t.Fatalf("CLI %s error = %v; stderr=%s", strings.Join(args, " "), commandErr, commandStderr)
			}
		}
		_, stderr, err = harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "wait", deleted.ID, "--until", "stopped", "--timeout", "1s",
		)
		assertAttentionCLIExitCode(t, err, 69, stderr)
	})

	t.Run("Should cancel one prompt and report nothing in flight on replay [E2E-005]", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		target := createFixtureBackedSession(t, ctx, harness, "attention-agent", "prompt-cancel-journey")
		prompt := startAttentionHoldingPrompt(t, ctx, harness, target.ID)
		status := waitForAttentionStatus(t, ctx, harness, target.ID, session.BadgeRunning)
		select {
		case result := <-prompt:
			t.Fatalf("attention prompt terminated before cancellation: %v", result.err)
		default:
		}
		stdout, stderr, err := harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "prompt-cancel", target.ID,
		)
		if err != nil {
			t.Fatalf("CLI session prompt-cancel error = %v; stderr=%s", err, stderr)
		}
		if !strings.Contains(strings.ToLower(stdout), "canceled") || !strings.Contains(stdout, "turn") {
			select {
			case result := <-prompt:
				t.Fatalf("CLI session prompt-cancel output = %q; prompt error = %v", stdout, result.err)
			default:
			}
			t.Fatalf("CLI session prompt-cancel output = %q; running status = %#v", stdout, status)
		}
		awaitAttentionPromptTermination(t, ctx, prompt)

		stdout, stderr, err = harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "prompt-cancel", target.ID,
		)
		assertAttentionCLIExitCode(t, err, 66, stderr)
		if !strings.Contains(strings.ToLower(stdout), "nothing in flight") {
			t.Fatalf("CLI session prompt-cancel replay output = %q", stdout)
		}
	})

	t.Run("Should complete the zero-polling spawn wake journey [E2E-006]", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		for _, toolID := range []toolspkg.ToolID{
			toolspkg.ToolIDSessionSpawn,
			toolspkg.ToolIDSessionClarifyAnswer,
		} {
			if _, stderr, err := harness.CLI.RunInDir(
				ctx,
				harness.WorkspaceRoot,
				"tool", "approvals", "set", toolID.String(),
				"--decision", "allow", "--scope", "agent", "--agent", "attention-agent",
			); err != nil {
				t.Fatalf("CLI tool approval grant for %s error = %v; stderr=%s", toolID, err, stderr)
			}
		}

		parent := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "orchestration-parent")
		parentClient := attentionHostedMCPClient(t, ctx, harness, "attention-agent", parent.ID)
		defer closeAttentionMCPClient(t, parentClient)

		var spawn struct {
			SessionID string `json:"session_id"`
		}
		callHostedMCPToolJSON(
			t,
			ctx,
			parentClient,
			toolspkg.ToolIDSessionSpawn.String(),
			map[string]any{
				"agent_name": "attention-agent", "spawn_role": "worker",
				"ttl_seconds": 60, "notify_creator": true,
				"tools": []string{toolspkg.ToolIDClarify.String()},
			},
			&spawn,
		)
		if strings.TrimSpace(spawn.SessionID) == "" {
			t.Fatal("session_spawn session_id = empty")
		}
		if _, err := harness.WaitForSessionActive(ctx, spawn.SessionID); err != nil {
			t.Fatalf("WaitForSessionActive(spawned child) error = %v", err)
		}
		if _, err := harness.PromptSession(ctx, spawn.SessionID, "noop"); err != nil {
			t.Fatalf("PromptSession(bind spawned child) error = %v", err)
		}
		childClient := attentionHostedMCPClient(t, ctx, harness, "attention-agent", spawn.SessionID)
		defer closeAttentionMCPClient(t, childClient)

		clarify := startAttentionClarifyCall(ctx, childClient)
		interaction := waitForAttentionInteractionWhileCallPending(
			t,
			ctx,
			harness,
			spawn.SessionID,
			store.PendingInteractionKindClarify,
			clarify,
		)
		wake := waitForSessionSpawnAttentionWakePrompt(
			t,
			harness,
			"attention-agent",
			parent.ID,
			spawn.SessionID,
			5*time.Second,
		)
		meta := wake.PromptMeta.Normalize()
		if meta.Synthetic == nil || meta.Synthetic.Reason != string(session.SpawnWakeReasonNeedsAttention) ||
			strings.TrimSpace(meta.Synthetic.WakeEventID) == "" {
			t.Fatalf("spawn wake metadata = %#v", meta.Synthetic)
		}
		if !diagnosticStepsContainText(wake.Steps, "session wake observed") {
			t.Fatalf("spawn wake steps = %#v", wake.Steps)
		}

		var clarified struct {
			Outcome string `json:"outcome"`
		}
		callHostedMCPToolJSON(
			t,
			ctx,
			parentClient,
			toolspkg.ToolIDSessionClarifyAnswer.String(),
			map[string]any{
				"session_id": spawn.SessionID,
				"request_id": interaction.ProviderRequestID,
				"choice":     2,
			},
			&clarified,
		)
		if clarified.Outcome != store.PendingInteractionOutcomeAnswered {
			t.Fatalf("session_clarify_answer outcome = %q", clarified.Outcome)
		}
		awaitAttentionClarifyCall(t, ctx, clarify)

		if _, stderr, err := harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"session", "stop", spawn.SessionID,
		); err != nil {
			t.Fatalf("CLI session stop(spawned child) error = %v; stderr=%s", err, stderr)
		}
		var wait struct {
			Outcome string `json:"outcome"`
			State   string `json:"state"`
		}
		callHostedMCPToolJSON(
			t,
			ctx,
			parentClient,
			toolspkg.ToolIDSessionWait.String(),
			map[string]any{"session_id": spawn.SessionID, "until": []string{"stopped"}, "timeout_ms": 5000},
			&wait,
		)
		if wait.Outcome != string(session.WaitResultStateReached) || wait.State != string(session.BadgeStopped) {
			t.Fatalf("session_wait after child stop = %#v", wait)
		}
	})

	t.Run("Should keep a native-waiting agent supervision-green [E2E-008]", func(t *testing.T) {
		t.Parallel()

		options := attentionOrchestrationRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()

		caller := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "native-wait-caller")
		target := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "native-wait-target")
		callerClient := attentionHostedMCPClient(t, ctx, harness, "attention-agent", caller.ID)
		defer closeAttentionMCPClient(t, callerClient)
		targetClient := attentionHostedMCPClient(t, ctx, harness, "attention-agent", target.ID)
		defer closeAttentionMCPClient(t, targetClient)

		prompt := startAttentionHoldingPrompt(t, ctx, harness, caller.ID)
		waitForAttentionStatus(t, ctx, harness, caller.ID, session.BadgeRunning)
		waitCall := startAttentionNativeCall(ctx, callerClient, toolspkg.ToolIDSessionWait.String(), map[string]any{
			"session_id": target.ID,
			"until":      []string{"waiting-for-input"},
			"timeout_ms": 10000,
		})
		waitAttentionDuration(t, ctx, 6*time.Second)
		clarify := startAttentionClarifyCall(ctx, targetClient)
		interaction := waitForAttentionInteraction(
			t,
			ctx,
			harness,
			target.ID,
			store.PendingInteractionKindClarify,
		)
		result := awaitAttentionNativeCall(t, ctx, toolspkg.ToolIDSessionWait.String(), waitCall)
		var wait struct {
			Outcome string `json:"outcome"`
			State   string `json:"state"`
		}
		decodeAttentionStructuredResult(t, toolspkg.ToolIDSessionWait.String(), result, &wait)
		if wait.Outcome != string(session.WaitResultStateReached) ||
			wait.State != string(session.BadgeWaitingForInput) {
			t.Fatalf("native session_wait result = %#v", wait)
		}
		status := waitForAttentionStatus(t, ctx, harness, caller.ID, session.BadgeRunning)
		if status.Badge == session.BadgeHung || status.Badge == session.BadgeUnhealthy {
			t.Fatalf("native wait caller supervision badge = %q", status.Badge)
		}
		cancelAttentionPrompt(t, ctx, harness, caller.ID)
		awaitAttentionPromptTermination(t, ctx, prompt)

		var answer compozycontract.ClarifyAnswer
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&answer,
			"session", "clarify", "answer", target.ID, interaction.ProviderRequestID,
			"--choice", "2", "-o", "json",
		); err != nil {
			t.Fatalf("CLI clarify answer after native wait error = %v", err)
		}
		awaitAttentionClarifyCall(t, ctx, clarify)
	})

	t.Run("Should report truthful notify CLI outcomes and rate-limit a burst", func(t *testing.T) {
		t.Parallel()

		options := attentionTruthRuntimeOptions(t)
		harness := e2etest.StartRuntimeHarness(t, &options)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		noClientSender := createFixtureBackedSession(
			t, ctx, harness, "attention-agent", "notify-no-client",
		)
		assertAttentionNotifyCLIOutcome(
			t, ctx, harness, noClientSender, "No client", session.NotifyOutcomeNoClient,
		)

		deliveredSender := createFixtureBackedSession(
			t, ctx, harness, "attention-agent", "notify-delivered",
		)
		catalog, err := harness.StartSessionCatalogHTTPStream(ctx, func(event e2etest.SSEEvent) bool {
			if event.Event != string(session.CatalogEventNameOperatorNotification) {
				return false
			}
			var payload compozycontract.OperatorNotificationEventPayload
			return json.Unmarshal(event.Data, &payload) == nil &&
				payload.SessionID == deliveredSender.ID && payload.Title == "Deps audit done"
		})
		if err != nil {
			t.Fatalf("StartSessionCatalogHTTPStream(operator notification) error = %v", err)
		}
		assertAttentionNotifyCLIOutcome(
			t, ctx, harness, deliveredSender, "Deps audit done", session.NotifyOutcomeDelivered,
		)
		assertAttentionNotifyCLIOutcome(
			t, ctx, harness, deliveredSender, "Burst", session.NotifyOutcomeRateLimited,
		)
		awaitAttentionCatalogObservation(t, ctx, catalog)
	})
}

func testAttentionClarificationContinuation(t *testing.T, fullQueue bool) {
	t.Helper()

	options := attentionTruthRuntimeOptions(t)
	options.ConfigSeed.Mutate = func(cfg *compozyconfig.Config) {
		cfg.Session.BusyInput.QueueCap = 1
	}
	harness := e2etest.StartRuntimeHarness(t, &options)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	target := createBoundFixtureBackedSession(t, ctx, harness, "attention-agent", "clarify-resume")
	client := attentionHostedMCPClient(t, ctx, harness, "attention-agent", target.ID)
	defer closeAttentionMCPClient(t, client)
	prompt := startAttentionPermissionPrompt(ctx, harness, target.ID)
	permission := waitForAttentionInteraction(t, ctx, harness, target.ID, store.PendingInteractionKindPermission)
	sessionPath := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/sessions/" + url.PathEscape(target.ID)
	answerPath := func(requestID string) string {
		return sessionPath + "/clarifications/" + url.PathEscape(requestID) + "/answer"
	}

	answer := func(choice int, requestID string) compozycontract.ClarifyAnswer {
		t.Helper()
		var result compozycontract.ClarifyAnswer
		input := compozycontract.ClarificationAnswerRequest{ChoiceIndex: new(choice)}
		if err := harness.HTTPJSON(ctx, http.MethodPost, answerPath(requestID), input, &result); err != nil {
			t.Fatalf("answer clarification %q: %v", requestID, err)
		}
		return result
	}

	live := startAttentionClarifyCall(ctx, client)
	liveQuestion := waitForAttentionInteractionWhileCallPending(
		t, ctx, harness, target.ID, store.PendingInteractionKindClarify, live,
	)
	liveAnswer := answer(0, liveQuestion.ProviderRequestID)
	if liveAnswer.Outcome != store.PendingInteractionOutcomeAnswered || liveAnswer.ResolvedAnswer != "Fast" {
		t.Fatalf("live clarification answer = %#v", liveAnswer)
	}
	liveResult := awaitKeepaliveClarifyResult(t, ctx, live)
	if liveResult.Choice == nil || *liveResult.Choice != 0 || liveResult.Fallback {
		t.Fatalf("live tool result = %#v, want choice 0", liveResult)
	}
	current, err := harness.GetSession(ctx, target.ID)
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	if current.Queue != nil && current.Queue.Entries != 0 {
		t.Fatalf("queue after live answer = %#v, want no continuation", current.Queue)
	}

	late := startKeepaliveClarifyCall(ctx, client, "Which release channel?", []string{"Stable", "Preview"})
	lateQuestion := waitForAttentionInteractionWhileCallPending(
		t, ctx, harness, target.ID, store.PendingInteractionKindClarify, late,
	)
	if err := harness.ApproveSessionPermission(ctx, target.ID, compozycontract.ApproveSessionRequest{
		RequestID: permission.ProviderRequestID, Decision: "allow-once",
	}); err != nil {
		t.Fatalf("release original prompt: %v", err)
	}
	select {
	case result := <-prompt:
		if result.err != nil {
			t.Fatalf("original prompt failed: %v", result.err)
		}
	case <-ctx.Done():
		t.Fatalf("original prompt did not finish: %v", ctx.Err())
	}

	var newer <-chan attentionPromptResult
	if fullQueue {
		newer = startAttentionHoldingPrompt(t, ctx, harness, target.ID)
		fillAttentionClarificationQueue(t, ctx, harness, sessionPath, answerPath(lateQuestion.ProviderRequestID))
		assertKeepaliveCallBlocked(t, late)
	}
	lateAnswer := answer(1, lateQuestion.ProviderRequestID)
	if lateAnswer.Outcome != store.PendingInteractionOutcomeAnswered || lateAnswer.ResolvedAnswer != "Preview" {
		t.Fatalf("late clarification answer = %#v", lateAnswer)
	}
	duplicate := answer(0, lateQuestion.ProviderRequestID)
	if duplicate.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
		duplicate.ResolvedAnswer != "Preview" {
		t.Fatalf("duplicate clarification answer = %#v, want the original choice", duplicate)
	}
	lateResult := awaitKeepaliveClarifyResult(t, ctx, late)
	if lateResult.Choice == nil || *lateResult.Choice != 1 || lateResult.Fallback {
		t.Fatalf("late tool result = %#v, want choice 1", lateResult)
	}
	if newer != nil {
		var queue compozycontract.SessionInputListResponse
		if err := harness.HTTPJSON(ctx, http.MethodGet, sessionPath+"/prompt/queue", nil, &queue); err != nil {
			t.Fatalf("read queue behind the newer turn: %v", err)
		}
		if len(queue.Inputs) != 1 || queue.Inputs[0].Text != "Which release channel?\nResponse: Preview" {
			t.Fatalf("queue = %#v, want one continuation with the original answer", queue)
		}
		cancelAttentionPrompt(t, ctx, harness, target.ID)
		awaitAttentionPromptTermination(t, ctx, newer)
	}
	if _, err := harness.StreamSessionRawHTTPUntil(ctx, target.ID, func(event e2etest.SSEEvent) bool {
		return event.Event == "agent_message" &&
			strings.Contains(string(event.Data), "clarification continuation observed")
	}); err != nil {
		t.Fatalf("resumed turn did not receive the chosen answer: %v", err)
	}
}

func fillAttentionClarificationQueue(
	t *testing.T,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionPath, answerPath string,
) {
	t.Helper()
	var queued compozycontract.SendPromptResultResponse
	fill := compozycontract.SendPromptRequest{
		Message: "Fill the input queue", Mode: compozycontract.PromptModeQueue,
		MessageID: "clarify-queue-filler", IdempotencyKey: "clarify-queue-filler",
	}
	if err := harness.HTTPJSON(ctx, http.MethodPost, sessionPath+"/prompt", fill, &queued); err != nil {
		t.Fatalf("fill input queue: %v", err)
	}
	if queued.Prompt.Status != "queued" || queued.Prompt.QueueEntryID == "" {
		t.Fatalf("queued prompt = %#v, want the only available entry", queued.Prompt)
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, harness.HTTPURL(answerPath), strings.NewReader(`{"choice_index":1}`),
	)
	if err != nil {
		t.Fatalf("build clarification answer request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := harness.HTTPClient.Do(request)
	if err != nil {
		t.Fatalf("answer with a full queue: %v", err)
	}
	var failure compozycontract.ErrorPayload
	decodeErr := json.NewDecoder(response.Body).Decode(&failure)
	closeErr := response.Body.Close()
	if err := errors.Join(decodeErr, closeErr); err != nil {
		t.Fatalf("read full-queue answer response: %v", err)
	}
	if response.StatusCode != http.StatusServiceUnavailable || failure.Code != "queue_full" {
		t.Fatalf(
			"answer with a full queue = HTTP %d, %#v, want retryable 503 with queue_full",
			response.StatusCode,
			failure,
		)
	}
	queueEntryPath := sessionPath + "/prompt/queue/" + url.PathEscape(queued.Prompt.QueueEntryID)
	if err := harness.HTTPJSON(ctx, http.MethodDelete, queueEntryPath, nil, nil); err != nil {
		t.Fatalf("free capacity for the same clarification answer: %v", err)
	}
}

func attentionTruthRuntimeOptions(t testing.TB) e2etest.RuntimeHarnessOptions {
	t.Helper()
	return e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "attention_truth_fixture.json"),
			FixtureAgent: "attention",
			AgentName:    "attention-agent",
			Tools: []string{
				toolspkg.ToolIDClarify.String(),
				toolspkg.ToolIDSessionClarifyAnswer.String(),
				toolspkg.ToolIDSessionSpawn.String(),
				toolspkg.ToolIDSessionWait.String(),
			},
		}},
	}
}

func attentionOrchestrationRuntimeOptions(t testing.TB) e2etest.RuntimeHarnessOptions {
	t.Helper()
	options := attentionTruthRuntimeOptions(t)
	options.ConfigSeed.Mutate = func(cfg *compozyconfig.Config) {
		cfg.Session.Supervision.ActivityHeartbeatInterval = 50 * time.Millisecond
		cfg.Session.Supervision.ProgressNotifyInterval = 50 * time.Millisecond
		cfg.Session.Supervision.QuietAfter = 2 * time.Second
		cfg.Session.Supervision.StopGrace = 5 * time.Second
	}
	return options
}

func assertAttentionNotifyCLIOutcome(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sender compozycontract.SessionPayload,
	title string,
	want session.NotifyOutcome,
) {
	t.Helper()
	stdout, stderr, err := harness.CLI.RunInDirWithEnv(
		ctx,
		harness.WorkspaceRoot,
		map[string]string{
			agentidentity.EnvSessionID: sender.ID,
			agentidentity.EnvAgent:     sender.AgentName,
		},
		"notify",
		title,
		"--body",
		"3 findings, 1 high severity",
	)
	if err != nil {
		t.Fatalf("compozy notify %q error = %v; stderr=%s", title, err, stderr)
	}
	if got, expected := strings.TrimSpace(stdout), "OUTCOME   "+string(want); got != expected {
		t.Fatalf("compozy notify %q output = %q, want %q", title, got, expected)
	}
}

func attentionHostedMCPClient(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	agentName string,
	sessionID string,
) *sdkmcp.ClientSession {
	t.Helper()
	registration, ok := harness.MockAgentRegistration(agentName)
	if !ok {
		t.Fatalf("MockAgentRegistration(%s) = missing", agentName)
	}
	records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
	if err != nil {
		t.Fatalf("ReadDiagnostics(%s) error = %v", agentName, err)
	}
	sessionRecords := acpmock.DiagnosticsForCompozySession(records, sessionID)
	return startHostedMCPClient(
		t,
		ctx,
		requireHostedMCPStdioServer(t, sessionRecords, hostedMCPServerEarliest),
	)
}

func closeAttentionMCPClient(t testing.TB, client *sdkmcp.ClientSession) {
	t.Helper()
	if client == nil {
		return
	}
	if err := client.Close(); err != nil {
		t.Errorf("Close(hosted MCP client) error = %v", err)
	}
}

func assertAttentionCLIExitCode(t testing.TB, err error, want int, stderr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("CLI error = nil, want exit %d; stderr=%s", want, stderr)
	}
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != want {
		t.Fatalf("CLI error = %v, want exit %d; stderr=%s", err, want, stderr)
	}
}

func cancelAttentionPrompt(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) {
	t.Helper()
	if _, stderr, err := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"session", "prompt-cancel", sessionID,
	); err != nil {
		t.Fatalf("CLI session prompt-cancel error = %v; stderr=%s", err, stderr)
	}
}

func waitForSessionSpawnAttentionWakePrompt(
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	agentName string,
	parentSessionID string,
	childSessionID string,
	timeout time.Duration,
) acpmock.DiagnosticsRecord {
	t.Helper()
	registration, ok := harness.MockAgentRegistration(agentName)
	if !ok {
		t.Fatalf("MockAgentRegistration(%s) = missing", agentName)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			lastErr = err
		} else {
			parentRecords := acpmock.DiagnosticsForCompozySession(records, parentSessionID)
			for _, record := range acpmock.PromptDiagnostics(parentRecords) {
				meta := record.PromptMeta.Normalize()
				// The initial binding prompt can already have emitted a completed wake.
				if meta.Synthetic != nil &&
					meta.Synthetic.ChildSessionID == strings.TrimSpace(childSessionID) &&
					meta.Synthetic.Reason == string(session.SpawnWakeReasonNeedsAttention) &&
					strings.TrimSpace(meta.Synthetic.WakeEventID) != "" {
					return record
				}
			}
		}
		select {
		case <-timer.C:
			t.Fatalf(
				"timed out waiting for child %q wake on parent %q: %v",
				childSessionID,
				parentSessionID,
				lastErr,
			)
		case <-ticker.C:
		}
	}
}

func startAttentionNativeCall(
	ctx context.Context,
	client *sdkmcp.ClientSession,
	toolID string,
	arguments map[string]any,
) <-chan attentionMCPCallResult {
	result := make(chan attentionMCPCallResult, 1)
	go func() {
		call, err := client.CallTool(ctx, &sdkmcp.CallToolParams{Name: toolID, Arguments: arguments})
		result <- attentionMCPCallResult{result: call, err: err}
	}()
	return result
}

func awaitAttentionNativeCall(
	t testing.TB,
	ctx context.Context,
	toolID string,
	result <-chan attentionMCPCallResult,
) *sdkmcp.CallToolResult {
	t.Helper()
	select {
	case outcome := <-result:
		if outcome.err != nil || outcome.result == nil || outcome.result.IsError {
			t.Fatalf("CallTool(%s) = %#v, error = %v", toolID, outcome.result, outcome.err)
		}
		return outcome.result
	case <-ctx.Done():
		t.Fatalf("CallTool(%s) did not complete: %v", toolID, ctx.Err())
		return nil
	}
}

func decodeAttentionStructuredResult(
	t testing.TB,
	toolID string,
	result *sdkmcp.CallToolResult,
	destination any,
) {
	t.Helper()
	payload, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("Marshal(CallTool(%s) structured content) error = %v", toolID, err)
	}
	if err := json.Unmarshal(payload, destination); err != nil {
		t.Fatalf("Unmarshal(CallTool(%s) structured content) error = %v; payload=%s", toolID, err, payload)
	}
}

func waitAttentionDuration(t testing.TB, ctx context.Context, duration time.Duration) {
	t.Helper()
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		t.Fatalf("wait attention duration %s: %v", duration, ctx.Err())
	}
}

type attentionMCPCallResult struct {
	result *sdkmcp.CallToolResult
	err    error
}

func startAttentionClarifyCall(
	ctx context.Context,
	client *sdkmcp.ClientSession,
) <-chan attentionMCPCallResult {
	return startAttentionQuestion(ctx, client, map[string]any{
		"question": "Which path?",
		"choices":  []string{"Fast", "Safe"},
	})
}

func startAttentionQuestion(
	ctx context.Context, client *sdkmcp.ClientSession, arguments map[string]any,
) <-chan attentionMCPCallResult {
	result := make(chan attentionMCPCallResult, 1)
	go func() {
		call, err := client.CallTool(ctx, &sdkmcp.CallToolParams{
			Name:      toolspkg.ToolIDClarify.String(),
			Arguments: arguments,
		})
		result <- attentionMCPCallResult{result: call, err: err}
	}()
	return result
}

func awaitAttentionClarifyCall(
	t testing.TB,
	ctx context.Context,
	result <-chan attentionMCPCallResult,
) {
	t.Helper()
	select {
	case outcome := <-result:
		if outcome.err != nil || outcome.result == nil || outcome.result.IsError {
			t.Fatalf("CallTool(compozy__clarify) = %#v, error = %v", outcome.result, outcome.err)
		}
	case <-ctx.Done():
		t.Fatalf("CallTool(compozy__clarify) did not complete: %v", ctx.Err())
	}
}

type attentionPromptResult struct {
	err error
}

func startAttentionPermissionPrompt(
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) <-chan attentionPromptResult {
	result := make(chan attentionPromptResult, 1)
	go func() {
		_, err := harness.PromptSessionHTTP(ctx, sessionID, "request permission")
		result <- attentionPromptResult{err: err}
	}()
	return result
}

func startAttentionHoldingPrompt(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) <-chan attentionPromptResult {
	t.Helper()
	ready := make(chan struct{})
	signalReady := sync.OnceFunc(func() { close(ready) })
	result := make(chan attentionPromptResult, 1)
	go func() {
		_, err := harness.PromptSessionHTTPWithEvents(ctx, sessionID, "hold turn", func(event e2etest.SSEEvent) error {
			// Observe this request's holding response, not another turn's running badge.
			if event.Event == "agent_message" {
				signalReady()
			}
			return nil
		})
		result <- attentionPromptResult{err: err}
	}()
	select {
	case <-ready:
	case completed := <-result:
		t.Fatalf("holding prompt completed before readiness: %v", completed.err)
	case <-ctx.Done():
		t.Fatalf("holding prompt did not start: %v", ctx.Err())
	}
	return result
}

func awaitAttentionPromptTermination(
	t testing.TB,
	ctx context.Context,
	result <-chan attentionPromptResult,
) {
	t.Helper()
	select {
	case <-result:
	case <-ctx.Done():
		t.Fatalf("permission prompt did not terminate with daemon restart: %v", ctx.Err())
	}
}

func startAttentionCatalogObservation(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	want session.Badge,
) <-chan e2etest.SessionCatalogStreamResult {
	t.Helper()
	result, err := harness.StartSessionCatalogHTTPStream(ctx, func(event e2etest.SSEEvent) bool {
		if event.Event != string(session.CatalogEventNameAttention) {
			return false
		}
		var payload compozycontract.SessionAttentionEventPayload
		return json.Unmarshal(event.Data, &payload) == nil &&
			payload.SessionID == sessionID && payload.To == want
	})
	if err != nil {
		t.Fatalf("StartSessionCatalogHTTPStream() error = %v", err)
	}
	return result
}

func awaitAttentionCatalogObservation(
	t testing.TB,
	ctx context.Context,
	result <-chan e2etest.SessionCatalogStreamResult,
) {
	t.Helper()
	select {
	case observation := <-result:
		if observation.Err != nil || len(observation.Records) == 0 {
			t.Fatalf("catalog observation = %#v", observation)
		}
	case <-ctx.Done():
		t.Fatalf("catalog observation did not complete: %v", ctx.Err())
	}
}

func waitForAttentionStatus(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	want session.Badge,
) compozycontract.SessionStatusResponse {
	t.Helper()
	var (
		last    compozycontract.SessionStatusResponse
		lastErr error
	)
	for {
		lastErr = harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&last,
			"session", "status", sessionID, "-o", "json",
		)
		if lastErr == nil && last.Badge == want {
			return last
		}
		select {
		case <-ctx.Done():
			t.Fatalf("session %q badge = %q, want %q: %v", sessionID, last.Badge, want, errors.Join(lastErr, ctx.Err()))
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func waitForAttentionStatusOutsideNeedsYou(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) compozycontract.SessionStatusResponse {
	t.Helper()
	var (
		last    compozycontract.SessionStatusResponse
		lastErr error
	)
	for {
		lastErr = harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&last,
			"session", "status", sessionID, "-o", "json",
		)
		if lastErr == nil && last.Badge != session.BadgeWaitingForAuth &&
			last.Badge != session.BadgeWaitingForInput {
			return last
		}
		select {
		case <-ctx.Done():
			t.Fatalf(
				"session %q stayed in needs-you badge %q: %v",
				sessionID,
				last.Badge,
				errors.Join(lastErr, ctx.Err()),
			)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// readAttentionCanceledInteraction verifies the public terminal row and its cancellation attribution.
func readAttentionCanceledInteraction(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID, interactionID string,
) compozycontract.PendingInteractionPayload {
	t.Helper()
	var response compozycontract.SessionInteractionsResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/sessions/" +
		url.PathEscape(sessionID) + "/interactions?status=canceled"
	if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
		t.Fatalf("read canceled permission: %v", err)
	}
	index := slices.IndexFunc(response.Interactions, func(row compozycontract.PendingInteractionPayload) bool {
		return row.InteractionID == interactionID
	})
	if index < 0 {
		t.Fatalf("canceled permission %q missing: %#v", interactionID, response)
	}
	row := response.Interactions[index]
	if row.Status != store.PendingInteractionStatusCanceled || row.ResolvedAt == nil {
		t.Fatalf("canceled permission attribution = %#v", row)
	}
	if row.ResolvedBy != "system" || row.Resolution != store.RestartPermissionCanceled {
		t.Fatalf("canceled permission attribution = %#v", row)
	}
	return row
}

func waitForAttentionInteraction(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	kind string,
) compozycontract.PendingInteractionPayload {
	t.Helper()
	for {
		var response compozycontract.SessionInteractionsResponse
		err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&response,
			"session", "interactions", sessionID, "-o", "json",
		)
		if err == nil {
			for _, interaction := range response.Interactions {
				if interaction.Kind == kind {
					return interaction
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("session %q interaction kind %q not found: %v", sessionID, kind, errors.Join(err, ctx.Err()))
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func waitForAttentionInteractionWhileCallPending(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	kind string,
	call <-chan attentionMCPCallResult,
) compozycontract.PendingInteractionPayload {
	t.Helper()
	for {
		select {
		case outcome := <-call:
			t.Fatalf(
				"CallTool(compozy__clarify) ended before interaction: result=%#v content=%q error=%v",
				outcome.result,
				sdkCallToolTextContent(outcome.result),
				outcome.err,
			)
		default:
		}
		var response compozycontract.SessionInteractionsResponse
		err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&response,
			"session", "interactions", sessionID, "-o", "json",
		)
		if err == nil {
			for _, interaction := range response.Interactions {
				if interaction.Kind == kind {
					return interaction
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("session %q interaction kind %q not found: %v", sessionID, kind, errors.Join(err, ctx.Err()))
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func waitForAttentionInteractionStatus(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	interactionID string,
	want string,
) {
	t.Helper()
	for {
		var response compozycontract.SessionInteractionsResponse
		err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&response,
			"session", "interactions", sessionID, "-o", "json",
		)
		if err == nil {
			for _, interaction := range response.Interactions {
				if interaction.InteractionID == interactionID && interaction.Status == want {
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("interaction %q status did not reach %q: %v", interactionID, want, errors.Join(err, ctx.Err()))
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// waitForAttentionInteractionAbsent waits until the open-interaction listing no
// longer carries the decision: expired decisions leave the pending/orphaned set.
func waitForAttentionInteractionAbsent(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	interactionID string,
) {
	t.Helper()
	for {
		var response compozycontract.SessionInteractionsResponse
		err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&response,
			"session", "interactions", sessionID, "-o", "json",
		)
		if err == nil &&
			!slices.ContainsFunc(response.Interactions, func(item compozycontract.PendingInteractionPayload) bool {
				return item.InteractionID == interactionID
			}) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("interaction %q still listed after restart: %v", interactionID, errors.Join(err, ctx.Err()))
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func assertAttentionListEmpty(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) {
	t.Helper()
	var page compozycontract.SessionCatalogResponse
	if err := harness.CLI.RunJSONInDir(
		ctx,
		harness.WorkspaceRoot,
		&page,
		"session", "list", "--attention", "-o", "json",
	); err != nil {
		t.Fatalf("CLI session list --attention error = %v", err)
	}
	if len(page.Sessions) != 0 {
		t.Fatalf("session list --attention = %#v, want empty", page.Sessions)
	}
}

func assertSessionListedWithBadge(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	badge session.Badge,
) {
	t.Helper()
	var page compozycontract.SessionCatalogResponse
	if err := harness.CLI.RunJSONInDir(
		ctx,
		harness.WorkspaceRoot,
		&page,
		"session", "list", "--badge", string(badge), "-o", "json",
	); err != nil {
		t.Fatalf("CLI session list --badge %s error = %v", badge, err)
	}
	for _, item := range page.Sessions {
		if item.ID == sessionID && item.Badge == badge {
			return
		}
	}
	t.Fatalf("session %q with badge %q not found in %#v", sessionID, badge, page.Sessions)
}

func acquireAttentionPresence(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) string {
	t.Helper()
	var response compozycontract.SessionPresenceResponse
	if err := harness.UDSJSON(
		ctx,
		http.MethodPost,
		attentionPresencePath(harness, sessionID),
		compozycontract.SessionPresenceRequest{Visible: true},
		&response,
	); err != nil {
		t.Fatalf("acquire session presence error = %v", err)
	}
	if strings.TrimSpace(response.LeaseID) == "" {
		t.Fatal("acquire session presence lease id = empty")
	}
	return response.LeaseID
}

func releaseAttentionPresence(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	leaseID string,
) {
	t.Helper()
	if err := harness.UDSJSON(
		ctx,
		http.MethodPost,
		attentionPresencePath(harness, sessionID),
		compozycontract.SessionPresenceRequest{Visible: false, LeaseID: leaseID},
		nil,
	); err != nil {
		t.Fatalf("release session presence error = %v", err)
	}
}

func attentionPresencePath(harness *e2etest.RuntimeHarness, sessionID string) string {
	return "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/sessions/" + url.PathEscape(sessionID) + "/presence"
}
