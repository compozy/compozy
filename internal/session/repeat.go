package session

import (
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/tools"
)

const (
	repeatBlockedState  = "blocked"
	repeatStoppedSource = "repeat_stopped"
	repeatDetail        = "The tool returned the same result repeatedly."
	repeatReason        = string(tools.ReasonRepeatedWithoutProgress)
)

type repeatPolicy struct {
	limit   func() int
	reports agentinstance.ReportStore
}

// SetRepeatPolicy binds the live limit and the durable report store.
func (m *Manager) SetRepeatPolicy(limit func() int, reports agentinstance.ReportStore) {
	m.repeatPolicy.Store(&repeatPolicy{limit: limit, reports: reports})
}

// Session.mu protects all fields. Keep the verdict available after the prompt slot is released.
type repeatGuard struct {
	instance          string
	resolved          bool
	turn, blockedTurn string
	generation        uint64
	previous          repeatInput
	output            repeatOutput
	count             int
	refused           bool
	provider          map[string]providerAttempt
}

type repeatInput struct {
	tool, computer string
	digest         [sha256.Size]byte
	provider       bool
}
type repeatOutput struct {
	digest [sha256.Size]byte
	failed bool
}
type providerAttempt struct {
	input                      repeatInput
	checked, denied, completed bool
}

func repeatDigest(raw []byte) [sha256.Size]byte {
	if ordered, err := jsontext.AppendFormat(nil, raw, jsontext.ReorderRawObjects(true)); err == nil {
		raw = ordered
	}
	return sha256.Sum256(raw)
}

func (g *repeatGuard) reset(turn string) {
	*g = repeatGuard{turn: turn, blockedTurn: g.blockedTurn, generation: g.generation + 1}
}

func (s *Session) resetRepeatHistory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repeat.reset(s.currentTurnID)
}

// RepeatBlocked reports the last blocked turn, including during turn settlement.
func (m *Manager) RepeatBlocked(sessionID, turnID string) bool {
	s, ok := m.Get(sessionID)
	if !ok || turnID == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.repeat.blockedTurn == turnID
}

func (g *repeatGuard) check(input repeatInput, limit int, started bool) (deny, stop bool) {
	if g.blockedTurn == g.turn {
		return true, false
	}
	if limit < 2 || input != g.previous || g.count < limit-1 {
		return false, false
	}
	if started || g.refused {
		g.blockedTurn = g.turn
		return true, true
	}
	g.refused = true
	return true, false
}

func (g *repeatGuard) complete(input repeatInput, output repeatOutput) {
	if g.previous != input || g.output != output {
		g.previous, g.output, g.count, g.refused = input, output, 0, false
	}
	g.count++
}

// A resumed session can have an instance binding only in the catalog.
// Resolve that binding once per turn, outside the session lock.
func (m *Manager) repeatSnapshot(s *Session, turn string, limit int) (uint64, string) {
	s.mu.Lock()
	if turn == "" || s.currentTurnID != turn || s.Type == SessionTypeTriage {
		s.mu.Unlock()
		return 0, ""
	}
	if s.repeat.turn != turn || limit == 0 {
		s.repeat.reset(turn)
	}
	spawned := s.Type == SessionTypeSpawned
	generation, instance, resolved := s.repeat.generation, s.InstanceID, s.repeat.resolved
	if resolved {
		instance = s.repeat.instance
	}
	s.mu.Unlock()
	if limit < 2 {
		return 0, ""
	}
	if resolved || instance != "" {
		return generation, instance
	}
	info := Info{ID: s.ID}
	ctx := m.fallbackLifecycleContext()
	err := m.populateInstanceMetadata(ctx, &info)
	// Restricted Act children have no direct binding. Require the durable Act
	// receipt before attributing a child to its parent's instance.
	if repo, ok := m.inputQueueStore.(deliveryStore); ok && spawned && err == nil && info.InstanceID == "" {
		owner, lookupErr := repo.DeliveryMain(ctx, s.ID)
		info.InstanceID, err = owner.InstanceID, lookupErr
	}
	if err != nil {
		m.sessionLogger(s).WarnContext(ctx, "Cannot read the instance for the repeat check.", "turn_id", turn)
		return 0, ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.repeat.generation || s.currentTurnID != turn {
		return 0, ""
	}
	s.repeat.instance, s.repeat.resolved = info.InstanceID, true
	return generation, info.InstanceID
}

// BeginHostedRepeat checks the final hosted request and returns the result observer.
func (m *Manager) BeginHostedRepeat(scope tools.Scope, req tools.CallRequest) (func(tools.ToolResult, error), error) {
	policy := m.repeatPolicy.Load()
	if policy == nil || req.ToolID == tools.ToolIDSessionWait || req.ToolID == tools.ToolIDTerminalWait ||
		strings.HasPrefix(string(req.ToolID), "compozy__monitor_") {
		return nil, nil
	}
	s, ok := m.Get(scope.SessionID)
	if !ok {
		return nil, nil
	}
	identity, ok := m.activePromptRunSnapshot(scope.SessionID)
	if !ok || scope.RunID != "" && scope.RunID != identity.RunID || req.TurnID != "" && req.TurnID != identity.TurnID {
		return nil, nil
	}
	limit := policy.limit()
	generation, instance := m.repeatSnapshot(s, identity.TurnID, limit)
	if instance == "" {
		return nil, nil
	}
	input := repeatInput{tool: string(req.ToolID), computer: req.ForwardComputer, digest: repeatDigest(req.Input)}
	s.mu.Lock()
	if generation != s.repeat.generation || s.currentTurnID != identity.TurnID {
		s.mu.Unlock()
		return nil, nil
	}
	deny, stop := s.repeat.check(input, limit, false)
	s.mu.Unlock()
	if stop {
		m.stopRepeat(s, instance, identity.TurnID, policy)
	}
	if deny {
		return nil, tools.NewToolError(tools.ErrorCodeDenied, req.ToolID,
			"The tool returned the same result repeatedly. Change the approach or report the block.",
			tools.ErrToolDenied, tools.ReasonRepeatedWithoutProgress)
	}
	return func(result tools.ToolResult, err error) {
		result.DurationMS = 0
		raw, marshalErr := json.Marshal(result)
		if err != nil {
			raw = []byte(err.Error())
		} else if marshalErr != nil {
			return
		}
		output := repeatOutput{digest: repeatDigest(raw), failed: err != nil}
		s.mu.Lock()
		defer s.mu.Unlock()
		if generation == s.repeat.generation && s.currentTurnID == identity.TurnID {
			s.repeat.complete(input, output)
		}
	}, nil
}

func (m *Manager) providerRepeat(s *Session, call acp.ProviderRepeatCall) bool {
	policy := m.repeatPolicy.Load()
	if policy == nil || call.CallID == "" {
		return false
	}
	limit := policy.limit()
	generation, instance := m.repeatSnapshot(s, call.TurnID, limit)
	if instance == "" {
		return false
	}
	input := repeatInput{tool: call.ToolID, digest: repeatDigest(call.Input), provider: true}
	var output repeatOutput
	if call.Completed {
		output = repeatOutput{digest: repeatDigest(call.Result), failed: call.Failed}
	}
	s.mu.Lock()
	if generation != s.repeat.generation || s.currentTurnID != call.TurnID {
		s.mu.Unlock()
		return false
	}
	deny, stop := s.repeat.observe(call, input, output, limit)
	s.mu.Unlock()
	if stop {
		m.stopRepeat(s, instance, call.TurnID, policy)
	}
	return deny
}

func (g *repeatGuard) observe(
	call acp.ProviderRepeatCall,
	input repeatInput,
	output repeatOutput,
	limit int,
) (deny, stop bool) {
	if g.provider == nil {
		g.provider = make(map[string]providerAttempt)
	}
	attempt := g.provider[call.CallID]
	if attempt.completed || attempt.denied {
		return attempt.denied, false
	}
	// Later updates may carry only a call ID, or a generic read type.
	if call.Wait {
		g.provider[call.CallID] = providerAttempt{completed: true}
		return false, false
	}
	if input.tool != "" && (attempt.input.tool == "" || !attempt.checked && len(call.Input) > 0) {
		attempt.input = input
	}
	if attempt.input.tool == "" {
		return false, false
	}
	if !attempt.checked && !call.Pending {
		attempt.checked = true
		attempt.denied, stop = g.check(attempt.input, limit, !call.Permission)
	}
	if call.Completed && !attempt.denied {
		attempt.completed = true
		g.complete(attempt.input, output)
	}
	g.provider[call.CallID] = attempt
	return attempt.denied, stop
}

func (m *Manager) stopRepeat(s *Session, instance, turn string, policy *repeatPolicy) {
	ctx := m.fallbackLifecycleContext()
	if _, err := m.requestTurnStop(ctx, s.ID, turn, CauseFailed); err != nil {
		m.sessionLogger(s).WarnContext(ctx, "Cannot stop the repeated tool call.", "turn_id", turn)
	}
	payload, err := json.Marshal(map[string]string{
		"session_id":          s.ID,
		"turn_id":             turn,
		jsonReasonFieldReason: repeatReason,
		"detail":              repeatDetail,
		"state":               repeatBlockedState,
	})
	if err == nil && policy.reports != nil {
		_, err = policy.reports.AppendReport(ctx, instance, agentinstance.ReportInput{
			Kind: repeatStoppedSource, SourceKey: "turn:repeat:" + s.ID + ":" + turn, Payload: payload,
		})
	}
	if err != nil {
		m.sessionLogger(s).WarnContext(ctx, "Cannot record the repeated tool call.", "turn_id", turn)
	}
}
