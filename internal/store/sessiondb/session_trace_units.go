package sessiondb

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"

	"github.com/compozy/compozy/internal/transcript"
)

// traceUnit is what a page counts: a call, or a turn without a call.
type traceUnit struct {
	key      traceKey
	position int64
	start    traceStart
	rows     []transcript.TraceToolEvent
	call     *transcript.TraceCall
	changed  int64
}

// traceSeen has the calls and turns that a scan of events found.
type traceSeen struct {
	calls map[traceKey]struct{}
	turns map[string]struct{}
}

func newTraceSeen() traceSeen {
	return traceSeen{calls: make(map[traceKey]struct{}), turns: make(map[string]struct{})}
}

func (s traceSeen) add(heads []traceHead) {
	for _, head := range heads {
		if head.key.call != "" && head.key.turn != "" {
			s.calls[head.key] = struct{}{}
		}
		if head.kind != traceResultType {
			s.turns[head.turn] = struct{}{}
		}
	}
}

// unitsBefore scans down from a sequence until it has one unit more than the page, which proves
// that an older unit exists. The units have the newest first.
func (r *traceReader) unitsBefore(ctx context.Context, from, to int64) ([]traceUnit, bool, error) {
	seen := newTraceSeen()
	limit := r.query.Limit
	for chunk := traceMinChunk; ; chunk = min(chunk*2, traceMaxChunk) {
		heads, err := r.heads(ctx, from, to, chunk, true)
		if err != nil {
			return nil, false, err
		}
		seen.add(heads)
		exhausted := len(heads) < chunk
		if exhausted {
			to = from
		} else {
			to = heads[len(heads)-1].sequence
			if len(seen.calls)+len(seen.turns) <= limit {
				continue
			}
		}
		units, err := r.startedUnits(ctx, seen, to)
		if err != nil {
			return nil, false, err
		}
		if !exhausted && len(units) <= limit {
			continue
		}
		slices.SortFunc(units, func(left, right traceUnit) int { return cmp.Compare(right.position, left.position) })
		if len(units) > limit {
			return units[:limit], true, nil
		}
		return units, false, nil
	}
}

// startedUnits returns the seen units that start at or after a sequence. A late event of an older
// call does not make a unit here, because that call belongs to an older page.
func (r *traceReader) startedUnits(ctx context.Context, seen traceSeen, from int64) ([]traceUnit, error) {
	calls, err := r.callUnits(ctx, slices.Collect(maps.Keys(seen.calls)))
	if err != nil {
		return nil, err
	}
	units := slices.DeleteFunc(calls, func(unit traceUnit) bool {
		return unit.position < from || !r.inRange(unit.start.at)
	})
	turns := slices.Sorted(maps.Keys(seen.turns))
	owners, err := r.turnsWithCalls(ctx, turns)
	if err != nil {
		return nil, err
	}
	starts, err := r.turnStarts(ctx, slices.DeleteFunc(turns, func(turn string) bool { return owners[turn] }))
	if err != nil {
		return nil, err
	}
	for turn, start := range starts {
		if start.sequence >= from && r.inRange(start.at) {
			units = append(units, traceUnit{key: traceKey{turn: turn}, position: start.sequence, start: start})
		}
	}
	return units, nil
}

// callUnits finds the event that announced each call. A result without an announcement is a call
// at the sequence of that result.
func (r *traceReader) callUnits(ctx context.Context, keys []traceKey) ([]traceUnit, error) {
	announced, err := r.toolRows(ctx, keys, 0, traceCallType)
	if err != nil {
		return nil, err
	}
	var orphans []traceKey
	for _, key := range keys {
		if len(announced[key]) == 0 {
			orphans = append(orphans, key)
		}
	}
	results, err := r.toolRows(ctx, orphans, 0, traceResultType)
	if err != nil {
		return nil, err
	}
	maps.Copy(announced, results)
	units := make([]traceUnit, 0, len(announced))
	for key, rows := range announced {
		units = append(units, traceUnit{
			key: key, rows: rows, position: rows[0].Sequence,
			start: traceStart{sequence: rows[0].Sequence, at: rows[0].At},
		})
	}
	return units, nil
}

// finish reads the results and the turns of the units, and sets the state of each unit.
func (r *traceReader) finish(
	ctx context.Context, units []traceUnit,
) (map[string]*transcript.TraceTurnFacts, error) {
	first := int64(math.MaxInt64)
	var announced []traceKey
	turns := make(map[string]struct{})
	for _, unit := range units {
		turns[unit.key.turn] = struct{}{}
		if unit.key.call != "" && !unit.rows[0].Result {
			announced = append(announced, unit.key)
			first = min(first, unit.position)
		}
	}
	results, err := r.toolRows(ctx, announced, first, traceResultType)
	if err != nil {
		return nil, err
	}
	starts, err := r.turnStarts(ctx, slices.Sorted(maps.Keys(turns)))
	if err != nil {
		return nil, err
	}
	for _, unit := range units {
		// A result without an announcement can be the only event of its turn.
		if start, ok := starts[unit.key.turn]; !ok || unit.position < start.sequence {
			starts[unit.key.turn] = unit.start
		}
	}
	facts, err := r.turnFacts(ctx, starts)
	if err != nil {
		return nil, err
	}
	for index := range units {
		unit := &units[index]
		turn := facts[unit.key.turn]
		if unit.key.call == "" {
			unit.changed = turn.ChangedSequence()
			continue
		}
		for _, row := range results[unit.key] {
			if row.Sequence > unit.position {
				unit.rows = append(unit.rows, row)
			}
		}
		slices.SortFunc(unit.rows, func(left, right transcript.TraceToolEvent) int {
			return cmp.Compare(left.Sequence, right.Sequence)
		})
		unit.call = new(transcript.NewTraceCall(unit.rows, turn))
		unit.changed = unit.call.ChangedSequence
	}
	return facts, nil
}

// tracePageTurns puts the calls under their turns in sequence order. The extra turns have only
// changed metadata.
func tracePageTurns(
	units []traceUnit, facts map[string]*transcript.TraceTurnFacts, extra []*transcript.TraceTurnFacts,
) []transcript.TraceTurn {
	pages := make(map[string]*transcript.TraceTurn, len(facts))
	for _, turn := range extra {
		pages[turn.TurnID] = new(turn.Turn())
	}
	for _, unit := range units {
		turn := pages[unit.key.turn]
		if turn == nil {
			turn = new(facts[unit.key.turn].Turn())
			pages[unit.key.turn] = turn
		}
		if unit.call != nil {
			turn.Calls = append(turn.Calls, *unit.call)
		}
	}
	turns := make([]transcript.TraceTurn, 0, len(pages))
	for _, turn := range pages {
		slices.SortFunc(turn.Calls, func(left, right transcript.TraceCall) int {
			return cmp.Compare(left.Sequence, right.Sequence)
		})
		turns = append(turns, *turn)
	}
	slices.SortFunc(turns, func(left, right transcript.TraceTurn) int {
		return cmp.Compare(left.Sequence, right.Sequence)
	})
	return turns
}
