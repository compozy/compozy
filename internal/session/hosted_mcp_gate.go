package session

import (
	"context"
	"errors"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/transcript"
)

const hostedToolsUnavailableSummary = "CompozyOS tools did not load. " +
	"The agent works without them until your next message."

// hostedMCPBindState reports whether an agent already connects its tools.
type hostedMCPBindState interface {
	BindStarted(sessionID string) bool
}

// hostedMCPGate describes a start that holds the first prompt until the agent has its CompozyOS tools.
type hostedMCPGate struct {
	// required refuses the start when the tools do not load.
	required bool
	// reloadTools keeps the tool digest, because the agent reads its tools only once.
	reloadTools bool

	agentName string
	provider  string
	command   string
}

// connectsToolsAtStart names the agents that connect their tools before the first prompt, also with a custom
// command.
func connectsToolsAtStart(provider string) bool {
	name := compozyconfig.CanonicalProviderName(provider)
	return name == runtimeProviderClaude || name == runtimeProviderCodex
}

// awaitHostedMCPBind waits for the bind of this start. An agent with a custom command can connect its tools
// later or never. Its start waits only for a connection that began, and continues without the tools when that
// connection fails.
func (m *Manager) awaitHostedMCPBind(ctx context.Context, session *Session, gate hostedMCPGate) error {
	if !gate.required {
		state, ok := m.hostedMCP.(hostedMCPBindState)
		if !ok || !state.BindStarted(session.ID) {
			session.setHostedToolsReported(false)
			return nil
		}
	}
	started := time.Now()
	var err error
	if gate.reloadTools {
		err = m.captureHostedMCPDigest(ctx, session)
	} else {
		err = m.hostedMCP.WaitForBind(ctx, session.ID)
	}
	outcome := "succeeded"
	if err != nil {
		outcome = string(BadgeFailed)
	}
	// The session still names its previous provider while a start replaces the runtime.
	logger := m.sessionLogger(nil).With("session_id", session.ID, "agent", gate.agentName,
		"provider", gate.provider, "provider_command_fingerprint", providerCommandFingerprint(gate.command))
	logger.Debug("acp.start.stage", "stage", "mcp_bind", "outcome", outcome,
		"duration_ms", time.Since(started).Milliseconds())
	if err == nil {
		session.setHostedToolsReported(false)
		return nil
	}
	if _, unavailable := errors.AsType[*HostedMCPReadinessError](err); gate.required || !unavailable {
		m.hostedMCP.CancelLaunch(session.ID)
		return err
	}
	logger.Warn("session: agent starts without CompozyOS tools", "error", err)
	m.recordHostedToolsUnavailable(ctx, session)
	return nil
}

// ReportHostedToolsUnavailable tells the reader of a session that the tools of its running agent did not load.
// It writes nothing for a start that reports its own failure.
func (m *Manager) ReportHostedToolsUnavailable(ctx context.Context, sessionID string) {
	session, err := m.lookup(sessionID)
	if err != nil || m.daemonShutdown.Load() != nil || !session.canReportHostedLoss() {
		return
	}
	m.recordHostedToolsUnavailable(ctx, session)
}

func (m *Manager) recordHostedToolsUnavailable(ctx context.Context, session *Session) {
	turnID := session.CurrentTurnID()
	if turnID == "" {
		var err error
		if turnID, err = m.newPromptTurnID(); err != nil {
			m.sessionLogger(session).Warn("session: report unavailable tools", "error", err)
			return
		}
	}
	// The hosted launch cancels an outstanding loss report if its tools return.
	if ctx.Err() != nil {
		return
	}
	m.emitTranscriptMarker(
		ctx, session, turnID, transcript.MarkerToolsUnavailable, hostedToolsUnavailableSummary, nil,
	)
}

func (s *Session) setHostedToolsReported(reported bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startReportsHostedTools = reported
}

func (s *Session) canReportHostedLoss() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// An ungated provider can fail its first projection before the driver returns.
	return !s.startReportsHostedTools && (s.State == StateStarting || s.State == StateActive) &&
		s.RuntimeStatus != RuntimeStatusUnbound
}
