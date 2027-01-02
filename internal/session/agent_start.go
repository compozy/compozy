package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/acp"
)

// agentStart tracks the start of an agent for a turn.
type agentStart struct {
	activatedAt time.Time
	// cancel ends the start. It is set while the start runs.
	cancel context.CancelFunc
	// survivor is the process of a failed start that its cleanup could not stop.
	survivor *AgentProcess
}

// runtimeLaunchContext ends the start of an agent when its session stops. The stop waits for the prompt
// setup, and the setup waits for the agent. Call release after the start returns.
func (s *Session) runtimeLaunchContext(ctx context.Context) (launch context.Context, release func()) {
	launch, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.State != StateActive {
		cancel()
		return launch, cancel
	}
	s.agentStart.cancel = cancel
	return launch, func() {
		s.mu.Lock()
		s.agentStart.cancel = nil
		s.mu.Unlock()
		cancel()
	}
}

// startBoundAgentProcess starts an agent for an existing session. The session owns the process that a
// failed start leaves, and no other agent starts until that process exits.
func (m *Manager) startBoundAgentProcess(
	ctx context.Context,
	session *Session,
	spec *sessionStartSpec,
	startOpts acp.StartOpts,
) (*AgentProcess, error) {
	if err := m.stopStartSurvivor(session); err != nil {
		return nil, err
	}
	proc, err := m.startAgentProcess(ctx, spec, startOpts)
	if err == nil {
		return proc, nil
	}
	session.retainStartSurvivor(proc)
	return nil, err
}

// discardStartedAgent stops an agent that started but did not become the binding of the session. The
// session owns the process when it does not stop.
func (m *Manager) discardStartedAgent(session *Session, proc *AgentProcess) error {
	err := m.stopReplacedRuntime(session, proc, false)
	if err != nil {
		session.retainStartSurvivor(proc)
	}
	return err
}

func (s *Session) retainStartSurvivor(proc *AgentProcess) {
	if proc == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agentStart.survivor = proc
}

// stopStartSurvivor stops the process that a failed start left and verifies its exit.
func (m *Manager) stopStartSurvivor(session *Session) error {
	if session == nil {
		return nil
	}
	session.mu.RLock()
	survivor := session.agentStart.survivor
	session.mu.RUnlock()
	if survivor == nil {
		return nil
	}
	if err := m.stopReplacedRuntime(session, survivor, false); err != nil {
		if !errors.Is(err, ErrStopVerificationFailed) {
			err = errors.Join(ErrStopVerificationFailed, err)
		}
		return fmt.Errorf("session: the process of a failed start for %q has not exited: %w", session.ID, err)
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.agentStart.survivor == survivor {
		session.agentStart.survivor = nil
	}
	return nil
}
