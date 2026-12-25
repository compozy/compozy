package cases

import (
	"cmp"
	"slices"
	"strconv"
)

type periodEvent struct {
	at, id, kind string
	strength     int
	signal       string
	attemptID    string
}

const periodEventSighting = "sighting"

func casePeriods(snapshot *Snapshot, attempts []AttemptRecord) ([]Period, map[string]int, *SeenAgain) {
	tracker := periodTracker{
		periods:  []Period{{Index: 1, StartedAt: snapshot.Summary.OpenedAt}},
		resolved: map[string]bool{},
		signals:  snapshot.Summary.Origin.Signals,
	}
	for _, e := range periodEvents(snapshot) {
		if e.kind == periodEventSighting {
			tracker.sighting(e)
		} else {
			tracker.outcome(e)
		}
	}
	return tracker.periods, assignPeriods(tracker.periods, attempts), tracker.again
}

// CurrentPeriodStart is the time from which a statement is about the current period of the case.
func CurrentPeriodStart(snapshot *Snapshot) string {
	current := *snapshot
	current.Outcomes = currentOutcomes(snapshot.Outcomes)
	periods, _, _ := casePeriods(&current, nil)
	return periods[len(periods)-1].StartedAt
}

func periodEvents(snapshot *Snapshot) []periodEvent {
	events := make([]periodEvent, 0, len(snapshot.Outcomes)+len(snapshot.Sightings))
	for _, o := range snapshot.Outcomes {
		signal := ""
		if o.StatedBy == actorOrigin {
			signal = o.SignalKey
		}
		events = append(events, periodEvent{o.At, o.ID, o.Kind, outcomeStrength(o.Outcome), signal, o.AttemptID})
	}
	for _, s := range snapshot.Sightings {
		events = append(events, periodEvent{s.At, s.SignalKey, periodEventSighting, 0, s.SignalKey, ""})
	}
	slices.SortFunc(events, func(a, b periodEvent) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.kind, b.kind), cmp.Compare(a.id, b.id))
	})
	return events
}

type periodTracker struct {
	periods  []Period
	signals  []Signal
	resolved map[string]bool
	strength int
	resultAt string
	again    *SeenAgain
}

func (t *periodTracker) outcome(e periodEvent) {
	if e.signal != "" && e.strength == 3 {
		t.resolved[e.signal] = true
		// The source resolves a case only when every signal seen by then is resolved.
		for _, signal := range t.signals {
			if signal.FirstSeenAt <= e.at && !t.resolved[signal.Key] {
				return
			}
		}
	}
	if e.strength >= t.strength && e.strength > 0 {
		t.strength = e.strength
		t.resultAt = e.at
		period := &t.periods[len(t.periods)-1]
		period.OutcomeKind = e.kind
		// A later confirmation does not move the time at which the period closed.
		if e.strength == 3 && period.ResolvedAt == "" {
			period.ResolvedAt, period.ResolvedAttemptID = e.at, e.attemptID
		}
	}
}

func (t *periodTracker) sighting(e periodEvent) {
	if e.at <= t.resultAt {
		return
	}
	delete(t.resolved, e.signal)
	switch {
	case t.strength == 3:
		t.periods[len(t.periods)-1].EndedAt = e.at
		t.periods = append(t.periods, Period{Index: len(t.periods) + 1, StartedAt: e.at})
		t.strength = 0
	case t.strength > 0:
		if t.again == nil {
			t.again = &SeenAgain{}
		}
		t.again.Count++
		t.again.LastAt = e.at
	}
}

// assignPeriods gives each attempt the period of its caller, or else the period in which it started.
func assignPeriods(periods []Period, attempts []AttemptRecord) map[string]int {
	byID := make(map[string]*AttemptRecord, len(attempts))
	assigned := make(map[string]int, len(attempts))
	for index := range attempts {
		a := &attempts[index]
		byID[a.ID] = a
	}
	var assign func(string, map[string]bool) int
	assign = func(id string, visiting map[string]bool) int {
		if index := assigned[id]; index != 0 {
			return index
		}
		a, ok := byID[id]
		if !ok || visiting[id] {
			return 0
		}
		visiting[id] = true
		index := assign(a.CallerAttemptID, visiting)
		if index == 0 {
			index = 1
			for _, p := range periods {
				if a.StartedAt >= p.StartedAt {
					index = p.Index
				}
			}
		}
		assigned[id] = index
		return index
	}
	for index := range attempts {
		a := &attempts[index]
		assign(a.ID, map[string]bool{})
	}
	return assigned
}

func periodKey(index int) string { return strconv.Itoa(index) }

func addBoundarySteps(c *Case) {
	originID := stableID(actorOrigin, c.ID)
	c.Steps = append(
		[]Step{
			{
				ID:           originID,
				Kind:         actorOrigin,
				Label:        c.Origin.Label,
				OnMainPath:   true,
				Attempts:     []Attempt{},
				StatusTotals: map[string]int{},
				WorstStatus:  statusCompleted,
			},
		},
		c.Steps...)
	c.MainPath = append([]string{originID}, c.MainPath...)
	if c.Outcome != nil {
		id := stableID(kindOutcome, c.ID+"\x00"+c.Outcome.Kind+"\x00"+c.Outcome.At)
		c.Steps = append(
			c.Steps,
			Step{
				ID:           id,
				Kind:         kindOutcome,
				Label:        c.Outcome.Label,
				OnMainPath:   true,
				Attempts:     []Attempt{},
				StatusTotals: map[string]int{},
				WorstStatus:  statusCompleted,
			},
		)
		c.MainPath = append(c.MainPath, id)
	}
}
