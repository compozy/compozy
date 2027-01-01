package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
)

// promptHandoffError marks a failed provider call. The agent can have the message, so the daemon must not
// report it as unsent.
type promptHandoffError struct{ cause error }

var _ error = (*promptHandoffError)(nil)

func (e *promptHandoffError) Error() string { return e.cause.Error() }
func (e *promptHandoffError) Unwrap() error { return e.cause }

func (m *Manager) startHostedPromptRun(
	ctx context.Context,
	session *Session,
	process *AgentProcess,
	state *promptTurnDispatchState,
	request acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	if session == nil || state == nil || strings.TrimSpace(state.runID) == "" || request.Generation <= 0 {
		return nil, errors.New("session: prompt run identity is incomplete")
	}
	state.generation = request.Generation
	if m.hostedMCP != nil {
		if err := m.hostedMCP.BindRun(ctx, session.ID, state.runID, request.Generation); err != nil {
			// A session with no hosted launch (hosted MCP inactive or the provider
			// disabled session MCP) has no run identity to bind; the ordinary
			// prompt still runs. The async clarify-resume path stays strict and
			// treats this same sentinel as a failed bind (#2220 review).
			if !errors.Is(err, ErrHostedRunLaunchMissing) {
				return nil, err
			}
		}
	}
	if state.recovery == nil {
		state.recovery = &promptRecoveryState{}
	}
	if state.recovery.authReady == nil {
		state.recovery.authReady = make(chan struct{}, 1)
	}
	session.mu.Lock()
	session.currentPromptRecovery = state.recovery
	session.mu.Unlock()
	state.recovery.executionCtx = ctx
	state.recovery.request = clonePromptRecoveryRequest(request)

	if err := m.publishOrReplaceActivePromptRun(session, state); err != nil {
		m.releaseHostedPromptRun(session, state)
		return nil, err
	}
	if err := m.injectRestartNotes(ctx, session.ID, state, &request); err != nil {
		m.clearActivePromptRunForState(session, state)
		m.releaseHostedPromptRun(session, state)
		return nil, err
	}
	if err := m.injectPromptReports(ctx, session, state, &request); err != nil {
		m.clearActivePromptRunForState(session, state)
		m.releaseHostedPromptRun(session, state)
		return nil, err
	}
	state.recovery.request = clonePromptRecoveryRequest(request)
	state.releaseProviderProxyActive = m.trackActiveProviderProxyTurn(process)
	source, err := m.driver.Prompt(ctx, process, request)
	if err != nil {
		err = errors.Join(&promptHandoffError{cause: err}, m.failDispatchedReports(ctx, session, state))
		m.clearActivePromptRunForState(session, state)
		m.releaseHostedPromptRun(session, state)
		return nil, err
	}
	// Bind the ingest-forwarder release to this turn's concrete ACP sink so the
	// pump finalizer can free a blocked forwarder if the consumer stops early.
	// The closure captures the active state and survives endPrompt detaching it.
	if process != nil {
		if native, ok := process.native.(*acp.AgentProcess); ok {
			state.abandonEventSink = native.AbandonForwarderFunc()
		}
	}
	return source, nil
}

func (m *Manager) releaseHostedPromptRun(session *Session, state *promptTurnDispatchState) {
	if state != nil && state.releaseProviderProxyActive != nil {
		release := state.releaseProviderProxyActive
		state.releaseProviderProxyActive = nil
		release()
	}
	if m == nil || m.hostedMCP == nil || session == nil || state == nil || state.recovery == nil {
		return
	}
	m.hostedMCP.ReleaseRun(session.ID, state.runID, state.recovery.request.Generation)
}
