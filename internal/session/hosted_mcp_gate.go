package session

import (
	"context"
	"errors"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const hostedToolsUnavailableSummary = "CompozyOS tools did not load. " +
	"The agent works without them until your next message."

var errHostedToolsProcessPending = errors.New("session: hosted tools process installation is pending")
var errHostedToolsProcessStopped = errors.New("session: hosted tools process is no longer active")

// hostedMCPBindState tracks agents that can connect after startup.
type hostedMCPBindState interface {
	DeferHostedToolsStartup(sessionID string) bool
}

// The daemon forgets failed commands on restart. Store fingerprints because commands can include secrets.
type hostedHTTPRefusals struct {
	mu       sync.Mutex
	commands map[string]struct{}
}

func (r *hostedHTTPRefusals) contains(command string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, exists := r.commands[providerCommandFingerprint(command)]
	return exists
}

func (r *hostedHTTPRefusals) add(command string) bool {
	key := providerCommandFingerprint(command)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.commands[key]; exists {
		return false
	}
	if r.commands == nil {
		r.commands = make(map[string]struct{})
	}
	r.commands[key] = struct{}{}
	return true
}

// hostedMCPGate describes a start that holds the first prompt until the agent has its CompozyOS tools.
type hostedMCPGate struct {
	// required refuses the start when the tools do not load.
	required bool
	// reloadTools keeps the tool digest, because the agent reads its tools only once.
	reloadTools bool
	direct      bool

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
		if !ok || state.DeferHostedToolsStartup(session.ID) {
			session.setHostedToolsReported(false)
			return nil
		}
	}
	started := time.Now()
	var err error
	if gate.reloadTools || gate.direct {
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
	_, unavailable := errors.AsType[*HostedMCPReadinessError](err)
	if gate.direct && unavailable && ctx.Err() == nil && !errors.Is(err, context.Canceled) &&
		m.hostedHTTPRefusals.add(gate.command) {
		logger.Warn("hosted_mcp.transport_fallback", "reason", "readiness_failed")
	}
	if gate.required || !unavailable {
		m.hostedMCP.CancelLaunch(ctx, session.ID)
		return err
	}
	logger.Warn("session: agent starts without CompozyOS tools", "error", err)
	m.reportStartupHostedToolsUnavailable(ctx, session)
	return nil
}

func (m *Manager) reportStartupHostedToolsUnavailable(ctx context.Context, session *Session) {
	if err := m.recordHostedToolsUnavailable(ctx, session); err != nil {
		session.setHostedToolsReported(false)
		m.sessionLogger(session).Warn("session: report unavailable tools", "error", err)
	}
}

// ReportHostedToolsUnavailable tells the reader of a session that the tools of its running agent did not load.
// It writes nothing for a start that reports its own failure.
func (m *Manager) ReportHostedToolsUnavailable(ctx context.Context, sessionID string) {
	session, err := m.lookup(sessionID)
	if err != nil || m.daemonShutdown.Load() != nil || !session.canReportHostedLoss() {
		return
	}
	if err := m.recordHostedToolsUnavailable(ctx, session); err != nil {
		m.sessionLogger(session).Warn("session: report unavailable tools", "error", err)
	}
}

// PrepareHostedToolsLost prepares one marker for serial delivery attempts while the provider runs.
func (m *Manager) PrepareHostedToolsLost(ctx context.Context, sessionID string) (func(context.Context) error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, err := m.lookup(sessionID)
	if err != nil || m.daemonShutdown.Load() != nil || !session.canReportHostedLoss() {
		return nil, nil
	}
	run := m.sessionStartRun(sessionID)
	process := session.processHandle()
	if process == nil {
		if run != nil && run.ctx.Err() == nil {
			return nil, errHostedToolsProcessPending
		}
		return nil, nil
	}
	if !session.hostedToolsProcessActive(process) {
		return nil, nil
	}
	return m.prepareHostedToolsLossDelivery(session, process)
}

func (m *Manager) prepareHostedToolsLossDelivery(
	session *Session,
	process *AgentProcess,
) (func(context.Context) error, error) {
	turnID := session.CurrentTurnID()
	if turnID == "" {
		var err error
		turnID, err = m.newPromptTurnID()
		if err != nil {
			return nil, err
		}
	}
	eventID, err := store.NewID("ev")
	if err != nil {
		return nil, err
	}
	event, err := m.prepareTranscriptMarkerEvent(session, turnID, transcriptMarkerInput{
		EventID: eventID, Kind: transcript.MarkerToolsUnavailable, Summary: hostedToolsUnavailableSummary,
	})
	if err != nil {
		return nil, err
	}
	// Keep the first encoded event. Run context and agent metadata can change between delivery attempts.
	var frozen, recovered store.SessionEvent
	var published bool
	checkProcess := func(context.Context) error {
		if !session.hostedToolsProcessActive(process) {
			return errHostedToolsProcessStopped
		}
		return nil
	}
	write := func(ctx context.Context, recorder EventRecorder, candidate store.SessionEvent) (store.SessionEvent, error) {
		if err := checkProcess(ctx); err != nil {
			return store.SessionEvent{}, err
		}
		if frozen.ID == "" {
			frozen = candidate
		}
		ctx = store.ContextWithMutationCommitGuardCheck(ctx, checkProcess)
		persisted, err := recordIdentifiedSessionEventIfAbsent(ctx, recorder, frozen)
		if errors.Is(err, errIdentifiedEventRecorded) {
			recovered = persisted
		}
		return persisted, err
	}
	return func(ctx context.Context) error {
		if published || !session.hostedToolsProcessActive(process) {
			return nil
		}
		err := m.recordEventWithWriter(ctx, session, event, "", write)
		if errors.Is(err, errHostedToolsProcessStopped) {
			return nil
		}
		if err != nil {
			return err
		}
		if recovered.ID != "" {
			m.publishSessionEvent(ctx, session, recovered)
			m.publishSessionCatalogWakeForEvent(session, event)
		}
		published = true
		m.notifyAgentEvent(ctx, session, event)
		return nil
	}, nil
}

func (s *Session) hostedToolsProcessActive(process *AgentProcess) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.process != process || s.State != StateActive || s.RuntimeStatus == RuntimeStatusUnbound {
		return false
	}
	select {
	case <-process.Done():
		return false
	default:
		return true
	}
}

func (m *Manager) recordHostedToolsUnavailable(ctx context.Context, session *Session) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	turnID := session.CurrentTurnID()
	if turnID == "" {
		var err error
		if turnID, err = m.newPromptTurnID(); err != nil {
			return err
		}
	}
	return m.recordTranscriptMarker(ctx, session, turnID, transcriptMarkerInput{
		Kind: transcript.MarkerToolsUnavailable, Summary: hostedToolsUnavailableSummary,
	})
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
