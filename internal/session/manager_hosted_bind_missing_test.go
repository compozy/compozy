package session

import (
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// Regression for the strict BindRun contract: a session that never minted a
// hosted launch (hosted MCP inactive / provider disabled session MCP) must keep
// running ordinary prompts when BindRun reports the missing-launch sentinel.
// Only the async clarify-resume path treats that sentinel as a failed bind.
func TestOrdinaryPromptToleratesMissingHostedLaunch(t *testing.T) {
	t.Parallel()

	t.Run("Should continue the prompt when BindRun reports no launch", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		hosted := &recordingHostedMCPLauncher{
			bindRunErr: ErrHostedRunLaunchMissing,
			server: compozyconfig.MCPServer{
				Name:      "compozy-hosted-tools",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   "/bin/compozy",
			},
		}
		h.manager = newManagerWithHarness(t, h, WithHostedMCPLauncher(hosted))
		session := createSession(t, h)

		source := make(chan acp.AgentEvent, 1)
		promptInvoked := false
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			promptInvoked = true
			return source, nil
		}

		output, err := h.manager.Prompt(t.Context(), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v, want nil when hosted launch is absent", err)
		}
		if !promptInvoked {
			t.Fatal("driver Prompt was not called; missing-launch bind aborted the ordinary prompt")
		}

		source <- acp.AgentEvent{Type: acp.EventTypeDone, StopReason: "end_turn"}
		close(source)
		events := collectEvents(t, output)
		if len(events) == 0 {
			t.Fatal("expected the terminal Done to be pumped")
		}
	})

	t.Run("Should still abort when BindRun returns another error", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		bindErr := errors.New("bind denied")
		hosted := &recordingHostedMCPLauncher{bindRunErr: bindErr}
		h.manager = newManagerWithHarness(t, h, WithHostedMCPLauncher(hosted))
		session := createSession(t, h)

		_, err := h.manager.Prompt(t.Context(), session.ID, "hello")
		if !errors.Is(err, bindErr) {
			t.Fatalf("Prompt() error = %v, want it to wrap %v", err, bindErr)
		}
	})
}
