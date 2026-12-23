package cases

import (
	"cmp"
	"slices"
	"strconv"
)

func casePeriods(snapshot Snapshot, attempts []AttemptRecord) ([]Period, map[string]int, *SeenAgain) {
	periods := []Period{{Index: 1, StartedAt: snapshot.Summary.OpenedAt}}
	type event struct {
		at, id, kind string
		strength     int
	}
	events := make([]event, 0, len(snapshot.Outcomes)+len(snapshot.Sightings))
	for _, o := range snapshot.Outcomes {
		events = append(events, event{o.At, o.ID, o.Kind, outcomeStrength(o.Outcome)})
	}
	for _, s := range snapshot.Sightings {
		events = append(events, event{s.At, s.SignalKey, "sighting", 0})
	}
	slices.SortFunc(events, func(a, b event) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.kind, b.kind), cmp.Compare(a.id, b.id))
	})
	strength := 0
	resultAt := ""
	var again *SeenAgain
	for _, e := range events {
		if e.kind != "sighting" {
			if e.strength >= strength && e.strength > 0 {
				strength = e.strength
				resultAt = e.at
				periods[len(periods)-1].OutcomeKind = e.kind
			}
			continue
		}
		if e.at <= resultAt {
			continue
		}
		if strength == 3 {
			periods[len(periods)-1].EndedAt = e.at
			periods = append(periods, Period{Index: len(periods) + 1, StartedAt: e.at})
			strength = 0
		} else if strength > 0 {
			if again == nil {
				again = &SeenAgain{}
			}
			again.Count++
			again.LastAt = e.at
		}
	}
	byID := make(map[string]AttemptRecord, len(attempts))
	assigned := make(map[string]int, len(attempts))
	for _, a := range attempts {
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
	for _, a := range attempts {
		assign(a.ID, map[string]bool{})
	}
	return periods, assigned, again
}

func periodKey(index int) string { return strconv.Itoa(index) }

func addBoundarySteps(c *Case) {
	originID := stableID("origin", c.ID)
	c.Steps = append(
		[]Step{
			{
				ID:           originID,
				Kind:         "origin",
				Label:        c.Origin.Label,
				OnMainPath:   true,
				Attempts:     []Attempt{},
				StatusTotals: map[string]int{},
				WorstStatus:  "completed",
			},
		},
		c.Steps...)
	c.MainPath = append([]string{originID}, c.MainPath...)
	if c.Outcome != nil {
		id := stableID("outcome", c.ID+"\x00"+c.Outcome.Kind+"\x00"+c.Outcome.At)
		c.Steps = append(
			c.Steps,
			Step{
				ID:           id,
				Kind:         "outcome",
				Label:        c.Outcome.Label,
				OnMainPath:   true,
				Attempts:     []Attempt{},
				StatusTotals: map[string]int{},
				WorstStatus:  "completed",
			},
		)
		c.MainPath = append(c.MainPath, id)
	}
}
