package sessiondb

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/transcript"
)

// traceDelta collects the changes that a scan found after a cursor.
type traceDelta struct {
	after transcript.TraceAfter
	units []traceUnit
	// facts has the state of each turn of a unit.
	facts map[string]*transcript.TraceTurnFacts
	// turns has the turns with changed metadata that are not units.
	turns map[string]*transcript.TraceTurnFacts
}

// changes returns the units that changed after the cursor, in the order (changed, position).
//
// It scans the events up from the cursor. The last event that changed a unit is in exactly one
// scanned range, so each unit is found one time and with its final state.
func (r *traceReader) changes(ctx context.Context, after transcript.TraceAfter) (transcript.TracePage, error) {
	if after.Changed > r.last || (after.Changed == r.last && after.Position >= after.Changed) {
		return transcript.TracePage{Turns: []transcript.TraceTurn{}, NextAfter: after.String()}, nil
	}
	delta := traceDelta{
		after: after, facts: make(map[string]*transcript.TraceTurnFacts),
		turns: make(map[string]*transcript.TraceTurnFacts),
	}
	from := after.Changed
	for chunk := traceMinChunk; ; chunk = min(chunk*2, traceMaxChunk) {
		heads, err := r.heads(ctx, from, r.last+1, chunk, false)
		if err != nil {
			return transcript.TracePage{}, err
		}
		to, exhausted := r.last, len(heads) < chunk
		if !exhausted {
			to = heads[len(heads)-1].sequence
		}
		units, turns, err := r.changedUnits(ctx, heads)
		if err != nil {
			return transcript.TracePage{}, err
		}
		r.collect(&delta, units, turns, from, to)
		if exhausted || len(delta.units) > r.query.Limit {
			if err := r.dropTurnsOutOfRange(ctx, &delta); err != nil {
				return transcript.TracePage{}, err
			}
			return r.deltaPage(&delta), nil
		}
		from = to + 1
	}
}

// collect keeps the units and turns whose last change is in the scanned range [from, to].
func (r *traceReader) collect(
	delta *traceDelta, units []traceUnit, turns map[string]*transcript.TraceTurnFacts, from, to int64,
) {
	maps.Copy(delta.facts, turns)
	withoutCall := make(map[string]bool)
	for _, unit := range units {
		if unit.key.call == "" {
			withoutCall[unit.key.turn] = true
		}
		delivered := unit.changed == delta.after.Changed && unit.position <= delta.after.Position
		if unit.changed >= from && unit.changed <= to && !delivered && r.inRange(unit.start.at) {
			delta.units = append(delta.units, unit)
		}
	}
	for turn, state := range turns {
		// The answer that made the cursor has all metadata up to its changed sequence.
		changed := state.ChangedSequence()
		if !withoutCall[turn] && changed > delta.after.Changed && changed >= from && changed <= to {
			delta.turns[turn] = state
		}
	}
}

// dropTurnsOutOfRange removes the turns that have no call in the time range. A turn that started
// before the range can have a call in it, so its start does not decide.
func (r *traceReader) dropTurnsOutOfRange(ctx context.Context, delta *traceDelta) error {
	if r.query.Since.IsZero() && r.query.Until.IsZero() {
		return nil
	}
	ranged, err := r.turnsInRange(ctx, slices.Sorted(maps.Keys(delta.turns)))
	if err != nil {
		return err
	}
	maps.DeleteFunc(delta.turns, func(turn string, _ *transcript.TraceTurnFacts) bool { return !ranged[turn] })
	return nil
}

func (r *traceReader) deltaPage(delta *traceDelta) transcript.TracePage {
	units := delta.units
	slices.SortFunc(units, func(left, right traceUnit) int {
		return cmp.Or(cmp.Compare(left.changed, right.changed), cmp.Compare(left.position, right.position))
	})
	changed, position := r.last, r.last
	more := len(units) > r.query.Limit
	if more {
		units = units[:r.query.Limit]
		changed, position = units[len(units)-1].changed, units[len(units)-1].position
	}
	extra := make([]*transcript.TraceTurnFacts, 0, len(delta.turns))
	for _, state := range delta.turns {
		if state.ChangedSequence() <= changed {
			extra = append(extra, state)
		}
	}
	return transcript.TracePage{
		Turns: tracePageTurns(units, delta.facts, extra), NextAfter: r.after(changed, position), HasMore: more,
	}
}

// changedUnits returns the final state of each unit that the events can change, and the state of
// each turn that they touch. The end of a turn changes each of its calls without a result.
func (r *traceReader) changedUnits(
	ctx context.Context, heads []traceHead,
) ([]traceUnit, map[string]*transcript.TraceTurnFacts, error) {
	seen := newTraceSeen()
	seen.add(heads)
	ended := make(map[string]struct{})
	for _, head := range heads {
		if traceEndsTurn(head.kind) {
			ended[head.turn] = struct{}{}
		}
	}
	open, err := r.openCalls(ctx, slices.Sorted(maps.Keys(ended)))
	if err != nil {
		return nil, nil, err
	}
	for _, key := range open {
		seen.calls[key] = struct{}{}
	}
	units, err := r.callUnits(ctx, slices.Collect(maps.Keys(seen.calls)))
	if err != nil {
		return nil, nil, err
	}
	turns := slices.Sorted(maps.Keys(seen.turns))
	owners, err := r.turnsWithCalls(ctx, turns)
	if err != nil {
		return nil, nil, err
	}
	starts, err := r.turnStarts(ctx, turns)
	if err != nil {
		return nil, nil, err
	}
	for turn, start := range starts {
		if !owners[turn] {
			units = append(units, traceUnit{key: traceKey{turn: turn}, position: start.sequence, start: start})
		}
	}
	facts, err := r.finish(ctx, units)
	if err != nil {
		return nil, nil, err
	}
	// The turns of changed calls are complete now. Read only the turns that changed without a call.
	maps.DeleteFunc(starts, func(turn string, _ traceStart) bool { return facts[turn] != nil })
	rest, err := r.turnFacts(ctx, starts)
	if err != nil {
		return nil, nil, err
	}
	maps.Copy(facts, rest)
	return units, facts, nil
}

func traceEndsTurn(eventType string) bool {
	switch eventType {
	case acp.EventTypeDone, acp.EventTypeError, events.SessionRestartInterrupted, events.SessionRestartSkipped:
		return true
	default:
		return false
	}
}
