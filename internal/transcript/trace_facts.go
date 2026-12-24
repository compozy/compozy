package transcript

import (
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/toolmeta"
)

const (
	traceTargetRunes = 200
	traceErrorRunes  = 400
	// traceRunKind is the public name of the execute category.
	traceRunKind = "run"
	// traceInterruptedReason is the end reason of a turn that a daemon restart cut.
	traceInterruptedReason = "interrupted"
)

// TraceToolEvent has the projected facts of one tool_call or tool_result event. It never has the
// tool input or output.
type TraceToolEvent struct {
	Sequence int64
	At       time.Time
	// CallID is the tool lifecycle key of the projector.
	CallID string
	Result bool

	CanonicalTool, ProviderTool, ToolName, Title string
	Category, ToolKind                           string
	Target, InputTarget                          string
	IdentityStrength                             int64

	Async, Failed, HasOutput bool
	Error                    string
}

// TraceTurnEvent has the projected facts of one event that ends a turn or counts its tokens.
type TraceTurnEvent struct {
	Sequence   int64
	At         time.Time
	Type       string
	StopReason string
	Tokens     *int64
}

// TraceTurnFacts is the state of one turn at the read snapshot.
type TraceTurnFacts struct {
	TurnID    string
	Sequence  int64
	StartedAt time.Time
	Active    bool

	changed   int64
	tokens    *int64
	ended     bool
	stopped   bool
	endedAt   time.Time
	endedSeq  int64
	endReason string
}

// NewTraceTurnFacts folds the events of one turn, which must be in sequence order. The stored
// token total applies when no event of the turn has a total.
func NewTraceTurnFacts(
	turnID string, sequence int64, startedAt time.Time, active bool, storedTokens *int64, rows []TraceTurnEvent,
) TraceTurnFacts {
	facts := TraceTurnFacts{
		TurnID: turnID, Sequence: sequence, StartedAt: startedAt, Active: active,
		changed: sequence, tokens: storedTokens,
	}
	restarted := false
	for _, row := range rows {
		if row.Tokens != nil {
			facts.tokens = row.Tokens
			facts.changed = max(facts.changed, row.Sequence)
		}
		switch row.Type {
		case events.SessionRestartInterrupted, events.SessionRestartSkipped:
			if !restarted {
				restarted = true
				facts.end(row, traceInterruptedReason, true)
			}
		case acp.EventTypeError:
			if !restarted {
				facts.end(row, acp.EventTypeError, true)
			}
		case acp.EventTypeDone:
			if !restarted {
				facts.end(row, strings.TrimSpace(row.StopReason), !normalTraceEnd(row.StopReason))
			}
		}
	}
	return facts
}

func (f *TraceTurnFacts) end(row TraceTurnEvent, reason string, stopped bool) {
	f.ended, f.stopped = true, stopped
	f.endedAt, f.endedSeq, f.endReason = row.At, row.Sequence, redactStructuralString(reason)
	f.changed = max(f.changed, row.Sequence)
}

func normalTraceEnd(reason string) bool {
	switch acp.PromptStopReason(strings.TrimSpace(reason)) {
	case "", acp.PromptStopReasonEndTurn, acp.PromptStopReasonMaxTokens,
		acp.PromptStopReasonMaxTurnRequests, acp.PromptStopReasonRefusal:
		return true
	default:
		return false
	}
}

// ChangedSequence returns the newest event that changed the turn metadata.
func (f *TraceTurnFacts) ChangedSequence() int64 {
	return f.changed
}

// Turn returns the turn metadata without calls.
func (f *TraceTurnFacts) Turn() TraceTurn {
	turn := TraceTurn{
		TurnID: f.TurnID, Sequence: f.Sequence, ChangedSequence: f.changed,
		StartedAt: f.StartedAt, EndReason: f.endReason, Tokens: f.tokens, Calls: []TraceCall{},
	}
	if f.ended {
		turn.EndedAt = new(f.endedAt)
	}
	return turn
}

// NewTraceCall folds the events of one call, which must not be empty and must be in sequence
// order. The turn is the one that announced the call.
func NewTraceCall(rows []TraceToolEvent, turn *TraceTurnFacts) TraceCall {
	first := rows[0]
	if index := slices.IndexFunc(rows, func(row TraceToolEvent) bool { return !row.Result }); index > 0 {
		first = rows[index]
	}
	call := TraceCall{
		ID: redactStructuralString(first.CallID), Sequence: first.Sequence,
		ChangedSequence: rows[len(rows)-1].Sequence, StartedAt: first.At,
	}
	labels := traceLabels(rows)
	call.Tool, call.Kind, call.Target = labels.tool(), labels.kind(), labels.target()
	if result := effectiveTraceResult(rows); result != nil {
		call.EndedAt = new(result.At)
		switch {
		case result.Async:
			// The provider started the work and gave the turn back, so the end is not known.
			call.Status, call.EndedAt = TraceStatusBackground, nil
		case result.Failed:
			call.Status = TraceStatusFailed
			call.Error = traceLabel(redactDisplayString(result.Error), traceErrorRunes)
		default:
			call.Status = TraceStatusDone
		}
		return call
	}
	switch {
	case turn.ended:
		call.ChangedSequence = max(call.ChangedSequence, turn.endedSeq)
		call.Status = TraceStatusUnknown
		if turn.stopped {
			call.Status, call.EndedAt = TraceStatusStopped, new(turn.endedAt)
		}
	case turn.Active:
		call.Status = TraceStatusRunning
	default:
		call.Status = TraceStatusUnknown
	}
	return call
}

// effectiveTraceResult returns the result that decides the state. A repeated result without
// output does not replace an earlier result, except for one that only started background work.
func effectiveTraceResult(rows []TraceToolEvent) *TraceToolEvent {
	var decided *TraceToolEvent
	for index := range rows {
		row := &rows[index]
		if !row.Result {
			continue
		}
		if decided == nil || decided.Async || row.HasOutput || row.Failed || row.Async {
			decided = row
		}
	}
	return decided
}

// traceLabelSet has the best known value of each label of a call.
type traceLabelSet struct {
	canonical, displayed string
	category, toolKind   string
	preview, input       string
}

// traceLabels prefers the event with the strongest identity. The first tool_call event often has
// a provisional name, and a later event of the same call has the correct one.
func traceLabels(rows []TraceToolEvent) traceLabelSet {
	var set traceLabelSet
	strength := int64(-1)
	for _, row := range rows {
		stronger := row.IdentityStrength >= strength
		if stronger {
			strength = row.IdentityStrength
		}
		pick := func(target *string, value string) {
			if value = strings.TrimSpace(value); value != "" && (stronger || *target == "") {
				*target = value
			}
		}
		pick(&set.canonical, row.CanonicalTool)
		pick(&set.displayed, firstNonEmpty(row.ProviderTool, row.ToolName, row.Title))
		pick(&set.category, row.Category)
		pick(&set.toolKind, row.ToolKind)
		pick(&set.preview, row.Target)
		pick(&set.input, row.InputTarget)
	}
	return set
}

func (s traceLabelSet) tool() string {
	return traceLabel(redactStructuralString(firstNonEmpty(s.canonical, s.displayed)), traceTargetRunes)
}

func (s traceLabelSet) kind() string {
	switch kind := firstNonEmpty(s.category, s.toolKind); kind {
	case "":
		return string(toolmeta.CategoryOther)
	case string(toolmeta.CategoryExecute):
		return traceRunKind
	default:
		return traceLabel(redactStructuralString(kind), traceTargetRunes)
	}
}

func (s traceLabelSet) target() string {
	return traceLabel(redactDisplayString(firstNonEmpty(s.preview, s.input)), traceTargetRunes)
}

// traceLabel puts a value on one line and cuts it to a number of characters.
func traceLabel(value string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(value), " "))
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes)
}
