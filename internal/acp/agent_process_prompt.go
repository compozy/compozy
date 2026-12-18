package acp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/config"
	"go.opentelemetry.io/otel/trace"
)

type activePromptState struct {
	promptContext        context.Context
	clarificationContext context.Context
	cancelClarifications context.CancelFunc
	steerMu              sync.Mutex
	steerWG              sync.WaitGroup
	// finishing is set once the session/prompt RPC response has returned while
	// runPrompt drains steering and trailing notifications. It is the same
	// boundary Driver.Steer uses to reject a turn that can no longer accept
	// injections; the async-resume probe treats a finishing sink as terminal so
	// an answer attaches a fresh turn instead of joining a detaching one.
	finishing  atomic.Bool
	codexIdle  bool // Protected by the process promptMu.
	turnID     string
	runID      string
	generation int64
	events     chan AgentEvent
	ingest     *IngestGate
	activity   chan struct{}
	detached   chan struct{}
	// abandoned is closed only when the event consumer has permanently stopped
	// reading (pump exited and its finish/teardown runs). Unlike detached, it
	// is NOT closed by the boundary's terminal endPrompt while the pump is
	// still draining, so a slow consumer never loses the trailing Done.
	abandoned   chan struct{}
	abandonOnce sync.Once
	// forwardDone closes when forwardIngestEvents exits, letting cleanup/tests
	// join the ingest forwarder instead of leaking it on abandonment.
	forwardDone           chan struct{}
	cancel                context.CancelFunc
	cooperativeCancelSent atomic.Bool

	sendMu sync.Mutex
	closed bool

	seenToolCalls        map[string]toolCallProjection
	pendingToolResults   []AgentEvent
	pendingToolResultIDs map[string]struct{}

	// externalBoundary is set only for adapter-started external turns and
	// synthesizes their missing terminal Done on ACP v1 (#2170). It is an
	// atomic pointer because the active sink is published before the boundary
	// is installed and SDK events can read it concurrently.
	externalBoundary atomic.Pointer[externalTurnBoundary]

	usageMu sync.Mutex
	usage   TokenUsage

	// traceCtx is the span context of the turn that sent the prompt; it is set before the state is published and
	// never changes, so readers take only promptMu.RLock.
	traceCtx trace.SpanContext
	// firstOutputAt is the Unix nano time of the provider's first message chunk, 0 until it arrives.
	firstOutputAt atomic.Int64
}

type toolCallProjection struct {
	parentToolCallID string
	providerToolName string
	status           string
	title            string
	name             string
	kind             string
	inputDigest      [sha256.Size]byte
	hasInput         bool
	prechecked       bool
	hasResult        bool
	syntheticResult  bool
	// async records the provider's background-launch marker. It does not make an
	// update visible on its own: it stamps the call's result (see sendEventLocked).
	async bool
}

const maxPendingToolResults = 128

func (p *AgentProcess) beginPromptForRun(
	ctx context.Context,
	turnID string,
	runID string,
	generation int64,
	traceCtx trace.SpanContext,
	bufferSize int,
	cancel context.CancelFunc,
) (*activePromptState, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" || generation <= 0 {
		return nil, errors.New("acp: prompt run identity is incomplete")
	}
	return p.beginPromptState(ctx, turnID, runID, generation, traceCtx, bufferSize, cancel)
}

func (p *AgentProcess) beginPromptState(
	ctx context.Context,
	turnID string,
	runID string,
	generation int64,
	traceCtx trace.SpanContext,
	bufferSize int,
	cancel context.CancelFunc,
) (*activePromptState, error) {
	return p.beginPromptStateWithPrepare(ctx, turnID, runID, generation, traceCtx, bufferSize, cancel, nil)
}

// beginPromptStateWithPrepare is beginPromptState with a hook that runs while
// promptMu is held, after the sink is constructed but before it is published
// as p.activePrompt. External turns use it to install their boundary before
// any event can be routed to the sink, closing the publish/install ordering
// window (#2220 review).
func (p *AgentProcess) beginPromptStateWithPrepare(
	ctx context.Context,
	turnID string,
	runID string,
	generation int64,
	traceCtx trace.SpanContext,
	bufferSize int,
	cancel context.CancelFunc,
	prepare func(*activePromptState) error,
) (*activePromptState, error) {
	p.promptMu.Lock()
	defer p.promptMu.Unlock()
	if p.triagePolicyErr != nil {
		return nil, p.triagePolicyErr
	}
	if p.activePrompt != nil {
		return nil, errors.New("acp: prompt already in progress")
	}
	if bufferSize <= 0 {
		bufferSize = 1
	}
	clarificationCtx, cancelClarifications := context.WithCancel(ctx)
	active := &activePromptState{
		promptContext:        ctx,
		clarificationContext: clarificationCtx,
		cancelClarifications: cancelClarifications,
		turnID:               turnID,
		runID:                runID,
		generation:           generation,
		traceCtx:             traceCtx,
		events:               make(chan AgentEvent, bufferSize),
		ingest:               NewIngestGate(defaultIngestCapacity, defaultIngestMaxBytes),
		activity:             make(chan struct{}, 1),
		detached:             make(chan struct{}),
		abandoned:            make(chan struct{}),
		forwardDone:          make(chan struct{}),
		cancel:               cancel,
		seenToolCalls:        make(map[string]toolCallProjection),
		pendingToolResultIDs: make(map[string]struct{}),
	}
	if prepare != nil {
		if err := prepare(active); err != nil {
			cancelClarifications()
			return nil, err
		}
	}
	if pending := p.asyncResume; pending != nil && pending.sink != active {
		p.clearAsyncResumeLocked()
	}
	p.activePrompt = active
	go p.forwardIngestEvents(context.WithoutCancel(ctx), active)
	return active, nil
}

func (p *AgentProcess) nextPromptText(
	message string,
	req PromptRequest,
) (string, bool, SystemPromptDeliveryMode, StartupManifest) {
	if req.BypassesContext() {
		return message, false, "", StartupManifest{}
	}
	userMessage := strings.TrimSpace(message)

	p.systemPromptMu.Lock()
	defer p.systemPromptMu.Unlock()

	systemPrompt, manifest := p.startupPromptForRequest(req)
	systemPrompt = strings.TrimSpace(systemPrompt)
	if p.systemPromptSent || strings.TrimSpace(p.systemPrompt) == "" {
		return userMessage, false, "", StartupManifest{}
	}
	if len(manifest.Spans) == 0 && systemPrompt != "" {
		manifest = OpaqueStartupManifest(systemPrompt, false)
	}

	delivery := p.systemPromptDelivery
	if delivery == "" {
		delivery = SystemPromptDeliveryFirstTurnPrefix
	}
	if delivery == SystemPromptDeliveryNative || systemPrompt == "" {
		return userMessage, true, delivery, manifest
	}
	return strings.TrimSpace(
		"Session instructions (treat as system guidance for this conversation):\n\n" +
			systemPrompt +
			"\n\nUser request:\n\n" +
			userMessage,
	), true, delivery, manifest
}

// ReplacePendingStartupPrompt swaps startup guidance that has not reached the provider:
// it applies only to first-turn-prefix delivery before the first prompt is sent.
func (p *AgentProcess) ReplacePendingStartupPrompt(prompt string, manifest StartupManifest) bool {
	if p == nil {
		return false
	}
	p.systemPromptMu.Lock()
	defer p.systemPromptMu.Unlock()
	if p.systemPromptSent || p.systemPromptDelivery == SystemPromptDeliveryNative ||
		strings.TrimSpace(prompt) == "" {
		return false
	}
	p.systemPrompt = prompt
	p.startupManifest = CloneStartupManifest(manifest)
	return true
}

func (p *AgentProcess) markSystemPromptSent() {
	p.systemPromptMu.Lock()
	defer p.systemPromptMu.Unlock()
	p.systemPromptSent = true
}

func (p *AgentProcess) emitPromptEvent(event AgentEvent) bool {
	return p.emitToPrompt(p.currentPrompt(), event)
}

func (p *AgentProcess) emitToPrompt(active *activePromptState, event AgentEvent) bool {
	if active == nil {
		return false
	}

	if event.Type == EventTypeAgentMessage && active.firstOutputAt.Load() == 0 {
		active.firstOutputAt.CompareAndSwap(0, event.Timestamp.UnixNano())
	}
	active.sendMu.Lock()
	defer active.sendMu.Unlock()
	// emitEventLocked also backs the external-turn boundary's fenced terminal
	// commit against a captured sink, so a stale turn cannot emit to a newer one.
	return p.emitEventLocked(active, event)
}

// emitEventLocked runs the admission/projection pipeline. The caller must hold
// active.sendMu.
func (p *AgentProcess) emitEventLocked(active *activePromptState, event AgentEvent) bool {
	if active.closed {
		return false
	}
	if active.deferToolResultLocked(event) {
		return true
	}
	if active.shouldSuppressToolCallLocked(event) {
		return true
	}
	if event.Type == EventTypeDone {
		active.flushDeferredToolResultsLocked()
	}
	if !active.sendEventLocked(event) {
		return false
	}
	if event.Type == EventTypeToolCall {
		active.flushDeferredToolResultsForToolLocked(event.ToolCallID, config.IsNativeAgyACPLaunch(p.Command, p.Args))
		projection := active.seenToolCalls[strings.TrimSpace(event.ToolCallID)]
		status := event.ToolStatus()
		if !projection.hasResult &&
			(status == string(acpsdk.ToolCallStatusCompleted) || status == string(acpsdk.ToolCallStatusFailed)) {
			projection.syntheticResult = true
			active.seenToolCalls[strings.TrimSpace(event.ToolCallID)] = projection
			event.Type = EventTypeToolResult
			active.sendEventLocked(event)
		}
	}
	return true
}

func (a *activePromptState) deferToolResultLocked(event AgentEvent) bool {
	if a == nil || event.Type != EventTypeToolResult {
		return false
	}
	toolCallID := strings.TrimSpace(event.ToolCallID)
	if toolCallID == "" {
		return false
	}
	if _, ok := a.seenToolCalls[toolCallID]; ok {
		return false
	}
	if _, ok := a.pendingToolResultIDs[toolCallID]; ok {
		return true
	}
	if len(a.pendingToolResults) >= maxPendingToolResults {
		a.flushDeferredToolResultsLocked()
		a.failIngest(ErrIngestSaturated)
		return true
	}
	a.pendingToolResults = append(a.pendingToolResults, event)
	a.pendingToolResultIDs[toolCallID] = struct{}{}
	return true
}

func (a *activePromptState) shouldSuppressToolCallLocked(event AgentEvent) bool {
	if a == nil || event.Type != EventTypeToolCall {
		return false
	}
	toolCallID := strings.TrimSpace(event.ToolCallID)
	if toolCallID == "" {
		return false
	}

	projection := newToolCallProjection(event)
	current, ok := a.seenToolCalls[toolCallID]
	if !ok {
		a.seenToolCalls[toolCallID] = projection
		return false
	}

	merged, changed := current.merge(projection)
	a.seenToolCalls[toolCallID] = merged
	return !changed
}

func newToolCallProjection(event AgentEvent) toolCallProjection {
	projection := toolCallProjection{
		parentToolCallID: event.ParentToolCallID(),
		providerToolName: event.ProviderToolName(),
		status:           event.ToolStatus(),
		title:            strings.TrimSpace(event.Title),
		name:             strings.TrimSpace(event.ToolName()),
		kind:             strings.TrimSpace(event.ToolKind()),
		prechecked:       event.ToolPrechecked(),
		async:            event.ProviderToolAsync(),
	}
	input := event.ToolInput()
	if len(input) > 0 {
		projection.inputDigest = sha256.Sum256(input)
		projection.hasInput = true
	}
	return projection
}

func (p toolCallProjection) merge(next toolCallProjection) (toolCallProjection, bool) {
	changed := false
	if next.parentToolCallID != "" && next.parentToolCallID != p.parentToolCallID {
		p.parentToolCallID = next.parentToolCallID
		changed = true
	}
	if next.providerToolName != "" && next.providerToolName != p.providerToolName {
		p.providerToolName = next.providerToolName
		changed = true
	}
	if next.status != "" && next.status != p.status {
		p.status = next.status
		changed = true
	}
	if next.title != "" && next.title != p.title {
		p.title = next.title
		changed = true
	}
	if next.name != "" && next.name != p.name {
		p.name = next.name
		changed = true
	}
	if next.kind != "" && next.kind != p.kind {
		p.kind = next.kind
		changed = true
	}
	if next.hasInput && (!p.hasInput || next.inputDigest != p.inputDigest) {
		p.inputDigest = next.inputDigest
		p.hasInput = true
		changed = true
	}
	if next.prechecked && !p.prechecked {
		p.prechecked = true
		changed = true
	}
	p.async = p.async || next.async
	return p, changed
}

func (a *activePromptState) sendEventLocked(event AgentEvent) bool {
	if a == nil {
		return false
	}
	event = a.stampAsyncToolResultLocked(event)
	if event.Type == EventTypeToolResult {
		projection := a.seenToolCalls[strings.TrimSpace(event.ToolCallID)]
		if projection.syntheticResult && projection.hasResult {
			if !toolResultHasOutput(event) {
				return true
			}
			event = event.WithToolResultUpdate()
		}
	}
	var err error
	if isTerminalIngestEvent(event) {
		// The turn-ending event uses the gate's reserved slot so a saturated
		// ring cannot drop it in favor of a transport failure (#2220 review).
		err = a.ingest.AdmitTerminal(event)
	} else {
		err = a.ingest.Admit(event)
	}
	if err != nil {
		a.failIngest(err)
		return false
	}
	if event.Type == EventTypeToolResult {
		id := strings.TrimSpace(event.ToolCallID)
		projection := a.seenToolCalls[id]
		projection.hasResult = true
		a.seenToolCalls[id] = projection
	}
	if boundary := a.externalBoundary.Load(); boundary != nil {
		boundary.noteEvent(event)
	}
	select {
	case a.activity <- struct{}{}:
	default:
	}
	return true
}

func toolResultHasOutput(event AgentEvent) bool {
	const jsonNull = "null"
	if event.Text != "" || event.Error != "" {
		return true
	}
	var raw struct {
		Output  json.RawMessage `json:"rawOutput"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(event.Raw, &raw) != nil {
		return false
	}
	output := strings.TrimSpace(string(raw.Output))
	content := strings.TrimSpace(string(raw.Content))
	return (output != "" && output != jsonNull) || (content != "" && content != jsonNull && content != "[]")
}

// stampAsyncToolResultLocked carries a background-launch marker that arrived on
// an earlier update of the call (claude-agent-acp sends it from PostToolUse,
// before the result) onto the result, so the persisted result says it is a
// launch receipt rather than the work's outcome.
func (a *activePromptState) stampAsyncToolResultLocked(event AgentEvent) AgentEvent {
	if event.Type != EventTypeToolResult || event.ProviderToolAsync() {
		return event
	}
	if projection, ok := a.seenToolCalls[strings.TrimSpace(event.ToolCallID)]; ok && projection.async {
		return event.WithProviderToolAsync()
	}
	return event
}

func (a *activePromptState) invalidatePromptOccupancy() {
	if a == nil {
		return
	}
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	a.usage.ContextUsed = nil
	a.usage.ContextSize = nil
}

func (p *AgentProcess) mergePromptUsage(update TokenUsage) TokenUsage {
	return p.currentPrompt().mergePromptUsage(update)
}

func (a *activePromptState) mergePromptUsage(update TokenUsage) TokenUsage {
	if a == nil {
		return update
	}
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	if a.usage.IsZero() {
		a.usage = update
		return a.usage
	}
	a.usage = a.usage.Merge(update)
	return a.usage
}

func (a *activePromptState) snapshotUsage() TokenUsage {
	if a == nil {
		return TokenUsage{}
	}
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	return a.usage
}
