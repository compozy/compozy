package cases

import (
	"cmp"
	"slices"
)

// eventReplyLimit bounds the reply that an event quotes. The attempt keeps the longer text.
const eventReplyLimit = 500

func assembleEvents(snapshot *Snapshot, attempts []AttemptRecord) []Event {
	events := slices.Clone(snapshot.Events)
	steps := map[string]string{}
	anchors := map[string]string{}
	for index := range attempts {
		a := &attempts[index]
		steps[a.ID] = a.StepID
		anchors[a.ID] = a.StartedAt
		if a.Kind != kindCheck {
			events = appendAttemptEvents(events, a)
		}
	}
	events = appendRecordEvents(events, snapshot)
	for i := range events {
		events[i].StepID = steps[events[i].AttemptID]
	}
	slices.SortFunc(events, func(a, b Event) int {
		aTime := cmp.Or(a.At, anchors[a.AttemptID])
		bTime := cmp.Or(b.At, anchors[b.AttemptID])
		return cmp.Or(cmp.Compare(aTime, bTime), cmp.Compare(eventOrder(a), eventOrder(b)), cmp.Compare(a.ID, b.ID))
	})
	if events == nil {
		return []Event{}
	}
	return orderUntimedEvents(events)
}

// appendAttemptEvents adds the start, retry, wait and end of one attempt.
func appendAttemptEvents(events []Event, a *AttemptRecord) []Event {
	kind := a.Kind
	if kind == kindPick {
		kind = kindPicked
	}
	evidence := evidenceRecorded
	summary := cmp.Or(a.Title, a.AgentName)
	if a.Denied {
		evidence = statusUnknown
		summary = ""
	}
	events = append(events, Event{
		ID: "start_" + a.ID, Kind: kind, At: a.StartedAt, AttemptID: a.ID, Summary: summary, Evidence: evidence,
	})
	if a.Relation != nil && a.Relation.Kind == kindRetry {
		events = append(events, Event{
			ID: "retry_" + a.ID, Kind: kindRetried, At: a.StartedAt, AttemptID: a.ID, Summary: summary,
			Evidence: a.Relation.Evidence,
		})
	}
	if a.WaitingOn == actorOperator {
		at := ""
		if a.WaitingFor != nil && !a.Denied {
			at = a.WaitingFor.Since
		}
		events = append(events, Event{
			ID: "waiting_" + a.ID, Kind: "waiting_operator", At: at, AttemptID: a.ID, Evidence: evidence,
		})
	}
	if end, ok := attemptEndEvent(a, summary, evidence); ok {
		events = append(events, end)
	}
	return events
}

func attemptEndEvent(a *AttemptRecord, summary, evidence string) (Event, bool) {
	kind := ""
	switch a.Status {
	case statusFailed, statusInterrupted, statusCanceled:
		kind = a.Status
	case statusCompleted:
		kind = kindReturned
	default:
		return Event{}, false
	}
	if a.EndedAt == "" {
		evidence = statusUnknown
	} else if a.EndEvidence != "" {
		evidence = a.EndEvidence
	}
	switch {
	case a.Denied:
	case a.Error != nil:
		summary += ": " + a.Error.Detail
	case kind == kindReturned && a.Returned != "":
		summary, _ = BoundText(a.Returned, eventReplyLimit)
	}
	return Event{
		ID: "end_" + a.ID, Kind: kind, At: a.EndedAt, AttemptID: a.ID, Summary: summary, Evidence: evidence,
	}, true
}

func appendRecordEvents(events []Event, snapshot *Snapshot) []Event {
	for _, sighting := range snapshot.Sightings {
		events = append(events, Event{
			ID:        stableID("signal", sighting.SignalKey+"\x00"+sighting.At),
			Kind:      kindSignalCollected,
			At:        sighting.At,
			SignalKey: sighting.SignalKey,
			Evidence:  evidenceRecorded,
		})
	}
	for _, outcome := range snapshot.Outcomes {
		o := outcome.Outcome
		events = append(events, Event{
			ID:        outcome.ID,
			Kind:      kindOutcome,
			At:        o.At,
			AttemptID: o.AttemptID,
			Outcome:   &o,
			StatedBy:  o.StatedBy,
			Evidence:  o.Evidence,
		})
	}
	return events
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
	case kindSignalCollected:
		return 0
	case "proposed":
		return 1
	case kindPicked, kindDelegated, kindPrompted:
		return 2
	case kindRetried, kindResumed:
		return 3
	default:
		return 4
	}
}
