package session

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

type workInspectionCacheKey struct{}

// WorkInspectionCache stores per-session ephemeral lookups shared across sources within one Inspect call.
type WorkInspectionCache struct {
	values map[any]any
}

// WorkInspectionCacheFromContext returns the active inspection cache, if Inspect attached one.
func WorkInspectionCacheFromContext(ctx context.Context) *WorkInspectionCache {
	cache, ok := ctx.Value(workInspectionCacheKey{}).(*WorkInspectionCache)
	if !ok {
		return nil
	}
	return cache
}

// Get retrieves a cached lookup value for key.
func (c *WorkInspectionCache) Get(key any) (any, bool) {
	if c == nil || c.values == nil {
		return nil, false
	}
	v, ok := c.values[key]
	return v, ok
}

// Set stores a lookup value for key during the active inspection.
func (c *WorkInspectionCache) Set(key any, value any) {
	if c == nil {
		return
	}
	if c.values == nil {
		c.values = make(map[any]any, 4)
	}
	c.values[key] = value
}

// WorkSignalSource binds a known kind to its authoritative inspection adapter.
type WorkSignalSource struct {
	Kind   WorkSignalKind
	Source SignalSource
}

// SignalSourceFunc adapts a subsystem's existing read boundary.
type SignalSourceFunc func(context.Context, string) ([]WorkSignal, error)

const (
	signalSourceUnknown   = "unknown"
	signalSourceAttention = "attention"
	signalSourceStale     = "stale"
)

func (f SignalSourceFunc) Signals(ctx context.Context, id string) ([]WorkSignal, error) {
	return f(ctx, id)
}

// WorkSignalRegistry collects fresh evidence without owning the evidence's lifecycle.
type WorkSignalRegistry struct {
	mu      sync.RWMutex
	sources map[WorkSignalKind]SignalSource
	ordered []WorkSignalSource
}

func NewWorkSignalRegistry(sources ...WorkSignalSource) *WorkSignalRegistry {
	registry := &WorkSignalRegistry{sources: make(map[WorkSignalKind]SignalSource)}
	registry.Register(sources...)
	return registry
}

func (r *WorkSignalRegistry) Register(sources ...WorkSignalSource) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, source := range sources {
		r.sources[source.Kind] = source.Source
	}
	names := WorkSignalKindValues()
	ordered := make([]WorkSignalSource, len(names))
	for i, name := range names {
		kind := WorkSignalKind(name)
		ordered[i] = WorkSignalSource{Kind: kind, Source: r.sources[kind]}
	}
	r.ordered = ordered
}

// hasExternalSources distinguishes daemon-composed supervision from a standalone
// manager that only owns agent progress. Explicitly registered nil adapters still
// enable inspection so unavailable sources retain their fail-closed behavior.
func (r *WorkSignalRegistry) hasExternalSources() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for kind := range r.sources {
		if kind != WorkSignalAgentProgress && kind != WorkSignalHeldPermission {
			return true
		}
	}
	return false
}

// Inspect reports unknown sources explicitly; no failed inspection renews a signal.
func (r *WorkSignalRegistry) Inspect(ctx context.Context, id string, now time.Time) *SupervisionState {
	r.mu.RLock()
	ordered := r.ordered
	r.mu.RUnlock()
	if len(ordered) == 0 {
		names := WorkSignalKindValues()
		ordered = make([]WorkSignalSource, len(names))
		for i, name := range names {
			ordered[i] = WorkSignalSource{Kind: WorkSignalKind(name)}
		}
	}
	if WorkInspectionCacheFromContext(ctx) == nil {
		ctx = context.WithValue(ctx, workInspectionCacheKey{}, &WorkInspectionCache{})
	}
	state := &SupervisionState{
		WorkSignals: []WorkSignal{},
		Sources:     make([]SignalSourceState, 0, len(ordered)),
	}
	for _, entry := range ordered {
		kind := entry.Kind
		source := entry.Source
		if source == nil {
			state.Sources = append(state.Sources, SignalSourceState{
				Kind: kind, State: signalSourceUnknown, Error: "source is not configured",
			})
			continue
		}
		inspectionCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
		signals, err := source.Signals(inspectionCtx, id)
		cancel()
		if err != nil {
			state.Sources = append(state.Sources, SignalSourceState{
				Kind: kind, State: signalSourceUnknown, Error: diagnostics.RedactAndBound(err.Error(), 512),
			})
			continue
		}
		appendInspectedSignals(state, kind, signals, now)
	}
	slices.SortFunc(state.WorkSignals, func(a, b WorkSignal) int {
		if n := cmp.Compare(a.Kind, b.Kind); n != 0 {
			return n
		}
		return cmp.Compare(a.Ref, b.Ref)
	})
	slices.SortFunc(state.Sources, func(a, b SignalSourceState) int {
		if n := cmp.Compare(a.Kind, b.Kind); n != 0 {
			return n
		}
		if n := cmp.Compare(a.Ref, b.Ref); n != 0 {
			return n
		}
		return cmp.Compare(a.State, b.State)
	})
	return state
}

func (r *WorkSignalRegistry) inspectKind(
	ctx context.Context, id string, kind WorkSignalKind, now time.Time,
) ([]WorkSignal, error) {
	r.mu.RLock()
	source := r.sources[kind]
	r.mu.RUnlock()
	if source == nil {
		return nil, nil
	}
	inspectionCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	signals, err := source.Signals(inspectionCtx, id)
	if err != nil {
		return nil, fmt.Errorf("session: inspect %s: %w", kind, err)
	}
	state := CloneSupervisionState(nil)
	appendInspectedSignals(state, kind, signals, now)
	return state.WorkSignals, nil
}

// appendInspectedSignals validates bounded freshness without suppressing explicit attention reasons.
func appendInspectedSignals(state *SupervisionState, kind WorkSignalKind, signals []WorkSignal, now time.Time) {
	status := SignalSourceState{Kind: kind, State: "absent"}
	for _, signal := range signals {
		if signal.AttentionReason != "" {
			state.Sources = append(state.Sources, SignalSourceState{
				Kind: kind, State: signalSourceAttention, Ref: signal.Ref,
				Error: diagnostics.RedactAndBound(signal.AttentionReason, 512),
			})
		}
		if signal.Kind != kind || signal.Since.IsZero() || signal.ValidUntil.IsZero() {
			state.Sources = append(state.Sources, SignalSourceState{
				Kind:  kind,
				State: signalSourceUnknown,
				Ref:   signal.Ref,
				Error: "source returned incomplete freshness evidence",
			})
			continue
		}
		if signal.ValidUntil.Before(now) ||
			(signal.ValidUntil.Equal(now) && (kind == WorkSignalTaskLease || kind == WorkSignalScheduledWait)) {
			if signal.StaleAttention {
				state.Sources = append(state.Sources, SignalSourceState{
					Kind:  kind,
					State: signalSourceStale,
					Ref:   signal.Ref,
					Error: fmt.Sprintf("%s evidence is stale", kind),
				})
			}
			continue
		}
		signal.Ref = strings.TrimSpace(signal.Ref)
		state.WorkSignals = append(state.WorkSignals, signal)
		status.State = "present"
	}
	state.Sources = append(state.Sources, status)
}

// supervisionNeedsAttention preserves unknown, stale, and explicitly blocked work as operator attention.
func supervisionNeedsAttention(state *SupervisionState) bool {
	return state != nil && slices.ContainsFunc(state.Sources, func(source SignalSourceState) bool {
		return source.State == signalSourceUnknown || source.State == signalSourceStale ||
			source.State == signalSourceAttention
	})
}
