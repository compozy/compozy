package session

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/store"
)

const (
	agentLimitConfigKey = "limits.max_concurrent_agents"
	// agentLimitReason is the typed reason of every wait, warning and refusal of the agent limit.
	agentLimitReason       = "agent_limit_reached"
	agentLimitPollInterval = time.Second
	// spawnAgentLimitWait keeps a spawn below the default 30-second request timeout of a client.
	spawnAgentLimitWait = 20 * time.Second
	// newAgentSlotGrace keeps the slot of a new session until its first turn starts.
	newAgentSlotGrace = time.Minute
)

// agentLimit applies limits.max_concurrent_agents. An agent holds a slot from its admitted start to
// the end of its turn. An idle session holds no slot.
type agentLimit struct {
	max int
	// queue admits one waiter at a time to the slot check, in arrival order.
	queue chan struct{}

	mu       sync.Mutex
	starting int
	started  map[string]time.Time
}

// AgentLimitError reports a spawn that found no agent slot in its bounded wait. It matches
// ErrSpawnLimitExceeded.
type AgentLimitError struct {
	Max     int
	Working int
}

// Error names the reason, the limit and the number of agents that work.
func (e *AgentLimitError) Error() string {
	if e == nil {
		return ErrSpawnLimitExceeded.Error()
	}
	return fmt.Sprintf(
		"%s: %s: %d agents work and %s is %d",
		ErrSpawnLimitExceeded, agentLimitReason, e.Working, agentLimitConfigKey, e.Max,
	)
}

// Is lets callers branch on ErrSpawnLimitExceeded.
func (e *AgentLimitError) Is(target error) bool {
	return target == ErrSpawnLimitExceeded
}

// Recovery names the next step and the config key.
func (e *AgentLimitError) Recovery() string {
	if e == nil {
		return ""
	}
	return "Wait until an agent ends its turn, then retry. The agent that asks for the spawn also counts. " +
		"The limit is set by " + agentLimitConfigKey + "; a changed value applies after a daemon restart."
}

// agentSlotKey marks the context of a start that holds a slot or needs none.
type agentSlotKey struct{}

// WithAgentLimit makes background agent starts wait while maxAgents agents work. A value that is
// not positive sets no limit.
func WithAgentLimit(maxAgents int) Option {
	return func(manager *Manager) {
		if maxAgents <= 0 {
			manager.agentLimit = nil
			return
		}
		manager.agentLimit = newAgentLimit(maxAgents)
	}
}

func newAgentLimit(maxAgents int) *agentLimit {
	return &agentLimit{max: maxAgents, queue: make(chan struct{}, 1), started: make(map[string]time.Time)}
}

// AgentSlotAvailable reports whether the agent limit permits one more background start now.
func (m *Manager) AgentSlotAvailable() bool {
	return m == nil || m.agentLimit == nil || m.workingAgents("") < m.agentLimit.max
}

// workingAgents counts the agents that hold a slot, without the session named by exclude.
func (m *Manager) workingAgents(exclude string) int {
	return m.countWorkingAgents(m.agentLimit, exclude)
}

func (m *Manager) countWorkingAgents(limit *agentLimit, exclude string) int {
	// The lock comes before the session snapshot, so a start that ends now is counted once at least.
	limit.mu.Lock()
	defer limit.mu.Unlock()
	now := m.now()
	count := limit.starting
	for _, session := range m.activeSessions() {
		working, hadTurn := session.agentTurnState()
		startedAt, newSession := limit.started[session.ID]
		if newSession && (hadTurn || now.Sub(startedAt) >= newAgentSlotGrace) {
			delete(limit.started, session.ID)
			newSession = false
		}
		if (working || newSession) && session.ID != exclude {
			count++
		}
	}
	maps.DeleteFunc(limit.started, func(id string, _ time.Time) bool {
		_, live := m.Get(id)
		return !live
	})
	return count
}

// agentTurnState reports a turn in flight, and whether the session had a turn before or has one now.
func (s *Session) agentTurnState() (working, hadTurn bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	working = s.isPromptingLocked()
	return working, working || s.lastReleasedTurnID != ""
}

// holdBackgroundAgentSlot makes a start with background context wait for a slot. The wait ends with
// the context, or when the daemon closes its admission gate.
func (m *Manager) holdBackgroundAgentSlot(ctx context.Context) (context.Context, func(*Session), error) {
	if !admission.IsBackgroundWork(ctx) {
		return ctx, func(*Session) {}, nil
	}
	return m.holdAgentSlot(ctx, 0, func() error { return admission.CheckRuntime(ctx, m.workAdmission) })
}

// holdSpawnAgentSlot makes a child spawn wait for a slot for a bounded time. A title generator and
// the retry of a subagent that already runs do not wait.
func (m *Manager) holdSpawnAgentSlot(
	ctx context.Context,
	opts *SpawnOpts,
) (context.Context, func(*Session), error) {
	if opts == nil {
		return ctx, func(*Session) {}, nil
	}
	exempt := opts.SpawnRole == SpawnRoleAutoTitle ||
		(opts.SpawnRole == store.SubagentSpawnRole && opts.subagentSlotReserved)
	if key := strings.TrimSpace(
		opts.IdempotencyKey,
	); !exempt && key != "" &&
		opts.SpawnRole == store.SubagentSpawnRole {
		_, exempt = m.Get(subagentChildSessionID(strings.TrimSpace(opts.ParentSessionID), key))
	}
	if exempt {
		// The mark keeps Create from a wait below the spawn locks.
		return context.WithValue(ctx, agentSlotKey{}, struct{}{}), func(*Session) {}, nil
	}
	return m.holdAgentSlot(
		ctx, spawnAgentLimitWait, func() error { return admission.CheckRuntime(ctx, m.workAdmission) },
	)
}

// holdAgentSlot waits for a slot and holds it for one start. The caller ends the hold with the
// started session, or with nil when no session started. A positive maxWait bounds the wait and ends
// it with an AgentLimitError. The recheck function, when it is set, runs before each slot check and
// can end the wait, so a start that waited does not go through while the daemon drains.
func (m *Manager) holdAgentSlot(
	ctx context.Context,
	maxWait time.Duration,
	recheck func() error,
) (context.Context, func(*Session), error) {
	limit := m.agentLimit
	if limit == nil || ctx.Value(agentSlotKey{}) != nil {
		return ctx, func(*Session) {}, nil
	}
	if err := m.waitForAgentSlot(ctx, maxWait, recheck); err != nil {
		return nil, nil, err
	}
	return context.WithValue(ctx, agentSlotKey{}, struct{}{}), m.agentSlotRelease(limit), nil
}

func (m *Manager) agentSlotRelease(limit *agentLimit) func(*Session) {
	var once sync.Once
	return func(started *Session) {
		once.Do(func() {
			now := m.now()
			limit.mu.Lock()
			defer limit.mu.Unlock()
			limit.starting--
			if started != nil {
				limit.started[started.ID] = now
			}
		})
	}
}

func (m *Manager) waitForAgentSlot(ctx context.Context, maxWait time.Duration, recheck func() error) error {
	limit := m.agentLimit
	var expired <-chan time.Time
	if maxWait > 0 {
		timer := time.NewTimer(maxWait)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case limit.queue <- struct{}{}:
		defer func() { <-limit.queue }()
	case <-ctx.Done():
		return fmt.Errorf("session: wait for an agent slot: %w", ctx.Err())
	case <-expired:
		return &AgentLimitError{Max: limit.max, Working: m.workingAgents("")}
	}
	started := m.now()
	var ticker *time.Ticker
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	for {
		if recheck != nil {
			if err := recheck(); err != nil {
				return err
			}
		}
		working := m.workingAgents("")
		if working < limit.max {
			limit.mu.Lock()
			limit.starting++
			limit.mu.Unlock()
			if ticker != nil {
				m.logger.Info("session.start.agent_slot_acquired", "waited", m.now().Sub(started).String())
			}
			return nil
		}
		if ticker == nil {
			ticker = time.NewTicker(agentLimitPollInterval)
			m.logger.Info(
				"session.start.agent_slot_wait",
				"reason", agentLimitReason, "limit", limit.max, "working", working,
			)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return fmt.Errorf("session: wait for an agent slot: %w", ctx.Err())
		case <-expired:
			return &AgentLimitError{Max: limit.max, Working: working}
		}
	}
}

// warnStartOverAgentLimit reports a start that did not wait for a slot and goes over the limit.
func (m *Manager) warnStartOverAgentLimit(ctx context.Context, logger *slog.Logger, sessionID string) {
	limit := m.agentLimit
	if limit == nil || ctx.Value(agentSlotKey{}) != nil {
		return
	}
	if working := m.workingAgents(sessionID); working >= limit.max {
		logger.Warn(
			"session.start.over_agent_limit",
			"reason", agentLimitReason, "config_key", agentLimitConfigKey, "limit", limit.max, "working", working,
		)
	}
}
