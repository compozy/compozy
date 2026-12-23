package cases

import (
	"cmp"
	"slices"
)

func assembleEvents(snapshot Snapshot, attempts []AttemptRecord) []Event {
	events := slices.Clone(snapshot.Events)
	steps := map[string]string{}
	anchors := map[string]string{}
	for _, a := range attempts {
		steps[a.ID] = a.StepID
		anchors[a.ID] = a.StartedAt
		kind := a.Kind
		switch kind {
		case "pick":
			kind = "picked"
		case "check":
			continue
		}
		evidence := "recorded"
		summary := a.AgentName
		if a.Title != "" {
			summary = a.Title
		}
		if a.Denied {
			evidence = "unknown"
			summary = ""
		}
		events = append(
			events,
			Event{
				ID:        "start_" + a.ID,
				Kind:      kind,
				At:        a.StartedAt,
				AttemptID: a.ID,
				Summary:   summary,
				Evidence:  evidence,
			},
		)
		if a.Relation != nil && a.Relation.Kind == "retry" {
			events = append(
				events,
				Event{
					ID:        "retry_" + a.ID,
					Kind:      "retried",
					At:        a.StartedAt,
					AttemptID: a.ID,
					Summary:   summary,
					Evidence:  a.Relation.Evidence,
				},
			)
		}
		if a.WaitingOn == "operator" {
			at := ""
			if a.WaitingFor != nil {
				at = a.WaitingFor.Since
			}
			events = append(
				events,
				Event{ID: "waiting_" + a.ID, Kind: "waiting_operator", At: at, AttemptID: a.ID, Evidence: evidence},
			)
		}
		kind = ""
		switch a.Status {
		case "failed", "interrupted", "canceled":
			kind = a.Status
		case "completed":
			kind = "returned"
		}
		if kind != "" {
			if a.EndedAt == "" {
				evidence = "unknown"
			} else if a.EndEvidence != "" {
				evidence = a.EndEvidence
			}
			if !a.Denied && a.Error != nil {
				summary += ": " + a.Error.Detail
			}
			events = append(
				events,
				Event{
					ID:        "end_" + a.ID,
					Kind:      kind,
					At:        a.EndedAt,
					AttemptID: a.ID,
					Summary:   summary,
					Evidence:  evidence,
				},
			)
		}
	}
	for _, sighting := range snapshot.Sightings {
		events = append(
			events,
			Event{
				ID:        stableID("signal", sighting.SignalKey+"\x00"+sighting.At),
				Kind:      "signal_collected",
				At:        sighting.At,
				SignalKey: sighting.SignalKey,
				Evidence:  "recorded",
			},
		)
	}
	for _, outcome := range snapshot.Outcomes {
		o := outcome.Outcome
		events = append(
			events,
			Event{
				ID:        outcome.ID,
				Kind:      "outcome",
				At:        o.At,
				AttemptID: o.AttemptID,
				Outcome:   &o,
				StatedBy:  o.StatedBy,
				Evidence:  o.Evidence,
			},
		)
	}
	for i := range events {
		events[i].StepID = steps[events[i].AttemptID]
	}
	slices.SortFunc(events, func(a, b Event) int {
		aTime, bTime := a.At, b.At
		if aTime == "" {
			aTime = anchors[a.AttemptID]
		}
		if bTime == "" {
			bTime = anchors[b.AttemptID]
		}
		return cmp.Or(cmp.Compare(aTime, bTime), cmp.Compare(eventOrder(a), eventOrder(b)), cmp.Compare(a.ID, b.ID))
	})
	if events == nil {
		return []Event{}
	}
	return orderUntimedEvents(events)
}

func orderUntimedEvents(events []Event) []Event {
	pending := map[string][]Event{}
	last := map[string]string{}
	for _, e := range events {
		if e.At != "" && e.AttemptID != "" {
			last[e.AttemptID] = e.ID
		}
	}
	for _, e := range events {
		if e.At == "" && last[e.AttemptID] != "" {
			pending[e.AttemptID] = append(pending[e.AttemptID], e)
		}
	}
	ordered := make([]Event, 0, len(events))
	for _, e := range events {
		if e.At == "" && last[e.AttemptID] != "" {
			continue
		}
		ordered = append(ordered, e)
		if last[e.AttemptID] == e.ID {
			ordered = append(ordered, pending[e.AttemptID]...)
		}
	}
	return ordered
}

func eventOrder(e Event) int {
	switch e.Kind {
	case "signal_collected":
		return 0
	case "proposed":
		return 1
	case "picked", "delegated", "prompted":
		return 2
	case "retried", "resumed":
		return 3
	default:
		return 4
	}
}
