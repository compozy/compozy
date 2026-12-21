package acp

import (
	"bytes"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/toolmeta"
)

type ListReceipt struct {
	ServerName        string
	Binding           string
	LaunchGeneration  int64
	TransportSequence uint64
	Digest            string
}

type HostedRecordKind string

const (
	hostedClaudeProvider                    = "claude"
	HostedListRequested    HostedRecordKind = "list_requested"
	HostedDelivered        HostedRecordKind = "delivered"
	HostedReleased         HostedRecordKind = "released"
	HostedStartupReport    HostedRecordKind = "startup_report"
	HostedPromptDispatched HostedRecordKind = "prompt_dispatched"
)

type HostedRecordEvent struct {
	ListReceipt
	Sequence   uint64
	Kind       HostedRecordKind
	ObservedAt time.Time
	Skipped    bool
	Reason     string
}

type hostedSourceRecord struct {
	binding  string
	listed   bool
	failed   bool
	skipped  bool
	delivery uint64
}

var ErrHostedReceiptRefused = errors.New("acp: the hosted binding or launch generation is not active")

// HostedProvenance orders launch evidence independently of transport counters.
type HostedProvenance struct {
	mu         sync.Mutex
	generation int64
	set        toolmeta.HostedServerSet
	sources    map[string]*hostedSourceRecord
	bindings   map[string]string
	prompted   bool
	calls      map[string]hostedCallStamp
	sequence   uint64

	pending []HostedRecordEvent
	events  chan HostedRecordEvent
	wake    chan struct{}
	stop    chan struct{}
	done    chan struct{}
	closed  bool
}

func (p *HostedProvenance) Begin(generation int64, set toolmeta.HostedServerSet) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if generation <= p.generation || p.closed {
		return
	}
	p.generation = generation
	p.set = set
	p.sources = make(map[string]*hostedSourceRecord)
	p.bindings = make(map[string]string)
	p.calls = make(map[string]hostedCallStamp)
	p.prompted = false
}

func (p *HostedProvenance) current(generation int64) bool {
	return !p.closed && generation > 0 && generation == p.generation
}

func (p *HostedProvenance) source(server string) *hostedSourceRecord {
	if p.sources[server] == nil {
		p.sources[server] = &hostedSourceRecord{}
	}
	return p.sources[server]
}

// Bind registers the authenticated endpoint or stdio peer before its first list request.
func (p *HostedProvenance) Bind(generation int64, server, binding string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.current(generation) || !p.set.Has(server) || binding == "" {
		return ErrHostedReceiptRefused
	}
	source := p.source(server)
	if _, used := p.bindings[binding]; used || source.binding != "" {
		return ErrHostedReceiptRefused
	}
	source.binding = binding
	p.bindings[binding] = server
	return nil
}

func (p *HostedProvenance) MarkListRequested(r ListReceipt) (uint64, error) {
	return p.receipt(r, HostedListRequested)
}

func (p *HostedProvenance) MarkDelivered(r ListReceipt) (uint64, error) {
	return p.receipt(r, HostedDelivered)
}

func (p *HostedProvenance) receipt(r ListReceipt, kind HostedRecordKind) (uint64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	source := p.sources[r.ServerName]
	if !p.current(r.LaunchGeneration) || source == nil || r.Binding == "" || source.binding != r.Binding {
		return 0, ErrHostedReceiptRefused
	}
	if kind == HostedListRequested {
		source.listed = true
		source.failed = false
	} else {
		if !source.listed || (source.delivery != 0 && r.TransportSequence <= source.delivery) {
			return 0, ErrHostedReceiptRefused
		}
		source.delivery = r.TransportSequence
	}
	return p.record(HostedRecordEvent{ListReceipt: r, Kind: kind, Skipped: source.skipped}), nil
}

func (p *HostedProvenance) HasListReceipt(generation int64, binding string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	source := p.sources[p.bindings[binding]]
	return p.current(generation) && source != nil && source.binding == binding && source.listed
}

func (p *HostedProvenance) MarkReleased(generation int64, binding string) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	server := p.bindings[binding]
	source := p.sources[server]
	if !p.current(generation) || source == nil || source.binding != binding {
		return 0
	}
	// Keep the old binding ID reserved until the next launch.
	source.binding = ""
	source.listed = false
	source.delivery = 0
	return p.record(HostedRecordEvent{
		Kind: HostedReleased, LaunchGeneration: generation, ServerName: server,
		Binding: binding, Skipped: source.skipped,
	})
}

func (p *HostedProvenance) MarkStartupReport(generation int64, server string, skipped bool, reason string) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.current(generation) || !p.set.Has(server) {
		return 0
	}
	source := p.source(server)
	if source.skipped {
		return 0
	}
	source.skipped = skipped
	source.failed = true
	return p.record(HostedRecordEvent{
		Kind: HostedStartupReport, LaunchGeneration: generation, ServerName: server,
		Binding: source.binding, Skipped: skipped, Reason: hostedStartupReason(reason),
	})
}

func (p *HostedProvenance) MarkPromptDispatched(generation int64) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.current(generation) || p.prompted {
		return 0
	}
	p.prompted = true
	return p.record(HostedRecordEvent{Kind: HostedPromptDispatched, LaunchGeneration: generation})
}

// record assigns the sequence and enqueues the event under the same lock.
func (p *HostedProvenance) record(event HostedRecordEvent) uint64 {
	p.sequence++
	event.Sequence = p.sequence
	event.ObservedAt = timeNowUTC()
	p.pending = append(p.pending, event)
	select {
	case p.wake <- struct{}{}:
	default:
	}
	return event.Sequence
}

// Events exposes one ordered stream. The process owner calls Close when it stops.
func (p *HostedProvenance) Events() <-chan HostedRecordEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.events == nil {
		p.events = make(chan HostedRecordEvent)
		if p.closed {
			close(p.events)
			return p.events
		}
		p.wake = make(chan struct{}, 1)
		p.stop = make(chan struct{})
		p.done = make(chan struct{})
		go p.publish()
	}
	return p.events
}

func (p *HostedProvenance) publish() {
	defer close(p.done)
	defer close(p.events)
	for {
		p.mu.Lock()
		batch := p.pending
		p.pending = nil
		p.mu.Unlock()
		for _, event := range batch {
			select {
			case p.events <- event:
			case <-p.stop:
				return
			}
		}
		select {
		case <-p.wake:
		case <-p.stop:
			return
		}
	}
}

func (p *HostedProvenance) Close() {
	p.mu.Lock()
	if !p.closed && p.stop != nil {
		close(p.stop)
	}
	p.closed = true
	p.pending = nil
	p.calls = nil
	done := p.done
	p.mu.Unlock()
	if done != nil {
		<-done
	}
}

type ProviderToolCall struct {
	LaunchGeneration int64
	Provider         string
	ToolCallID       string
	Name             string
	RawInput         any
}

type PermissionEvidence struct {
	ServerName string
	Source     string
}

type Attribution struct {
	Hosted    bool
	ToolID    string
	Arguments []byte
}

type hostedCallStamp struct {
	Attribution
	provider string
	server   string
	binding  string
}

func (p *HostedProvenance) Attribute(call ProviderToolCall, permission *PermissionEvidence) Attribution {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.current(call.LaunchGeneration) {
		return Attribution{}
	}
	stamp, seen := p.calls[call.ToolCallID]
	if !seen {
		stamp = p.resolveCall(call)
	} else if stamp.provider != call.Provider {
		return Attribution{}
	} else if permission != nil && (call.RawInput != nil || call.Provider != hostedCodexProvider) {
		next := p.resolveCall(call)
		stamp.Hosted = stamp.Hosted && next.Hosted && stamp.server == next.server &&
			stamp.ToolID == next.ToolID && bytes.Equal(stamp.Arguments, next.Arguments)
	}
	if permission != nil {
		stamp.Hosted = stamp.Hosted && p.allowed(stamp, *permission)
	}
	if call.ToolCallID != "" {
		p.calls[call.ToolCallID] = stamp
	}
	result := stamp.Attribution
	result.Arguments = slices.Clone(result.Arguments)
	return result
}

func (p *HostedProvenance) ForgetCall(generation int64, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current(generation) {
		delete(p.calls, id)
	}
}

func (p *HostedProvenance) allowed(stamp hostedCallStamp, permission PermissionEvidence) bool {
	source := p.sources[stamp.server]
	if source == nil || source.binding != stamp.binding || !source.live() {
		return false
	}
	switch stamp.provider {
	case hostedClaudeProvider:
		return permission.Source == claudeDynamicMCPSource && permission.ServerName == stamp.server
	case hostedCodexProvider:
		return permission.ServerName == "" || permission.ServerName == stamp.server
	default:
		return false
	}
}

func (s *hostedSourceRecord) live() bool {
	return s.listed && !s.failed && !s.skipped
}

func (p *HostedProvenance) resolveCall(call ProviderToolCall) hostedCallStamp {
	var server, wire string
	args := call.RawInput
	if call.Provider == hostedCodexProvider {
		input, ok := call.RawInput.(map[string]any)
		if !ok {
			return hostedCallStamp{}
		}
		server, ok = input["server"].(string)
		if !ok {
			return hostedCallStamp{}
		}
		wire, ok = input["tool"].(string)
		if !ok {
			return hostedCallStamp{}
		}
		args = input["arguments"]
	} else {
		var ok bool
		server, wire, ok = toolmeta.SplitHostedToolName(call.Name)
		if !ok || call.Provider == "" {
			return hostedCallStamp{}
		}
		if call.Provider == hostedClaudeProvider && call.Name != "mcp__"+server+"__"+wire {
			return hostedCallStamp{}
		}
	}
	id, ok := p.set.ResolveWire(server, wire)
	if !ok {
		return hostedCallStamp{}
	}
	resolved, ok := resolveHostedArguments(id, args)
	if !ok {
		return hostedCallStamp{}
	}
	stamp := hostedCallStamp{
		server: server, provider: call.Provider, ToolID: resolved.toolID, Arguments: resolved.arguments,
	}
	if source := p.sources[server]; source != nil {
		stamp.binding = source.binding
		stamp.Hosted = source.live()
	}
	return stamp
}

func resolveHostedArguments(id string, args any) (hostedToolCall, bool) {
	const router = "compozy__tool_call"
	if id != router {
		return newHostedToolCall(id, args)
	}
	input, ok := args.(map[string]any)
	if !ok {
		return hostedToolCall{}, false
	}
	inner := stringMapValue(input, "tool_id")
	if inner == "" || inner == router {
		return hostedToolCall{}, false
	}
	if value, present := input["arguments"]; present {
		if _, ok := value.(map[string]any); !ok {
			return hostedToolCall{}, false
		}
	}
	return newHostedToolCall(inner, input["arguments"])
}
