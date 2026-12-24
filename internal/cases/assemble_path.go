package cases

import (
	"cmp"
	"slices"
)

func outcomeStrength(o Outcome) int {
	switch o.Kind {
	case stateResolved:
		if o.StatedBy == actorOperator || o.StatedBy == actorOrigin {
			return 3
		}
		return 0
	case kindPullRequest:
		if o.Artifact != nil && (o.Artifact.State == "open" || o.Artifact.State == "merged") {
			return 2
		}
		return 0
	case outcomeNoAction, "spec_recommended":
		return 1
	case statusFailed:
		return 0
	default:
		if o.Strength >= 0 && o.Strength <= 3 {
			return o.Strength
		}
		return 0
	}
}

func pathEnd(attempts []AttemptRecord, outcomes []OutcomeRecord) (string, string) {
	kind := "last_tried"
	for _, o := range outcomes {
		if o.Strength == 0 {
			continue
		}
		kind = pathMain
		for index := range attempts {
			a := &attempts[index]
			if a.ID == o.AttemptID && !a.Shared {
				return a.ID, kind
			}
		}
	}
	if kind != pathMain {
		if id := latestLive(attempts); id != "" {
			return id, "current"
		}
	}
	// A result that names no attempt can stand while the only branch still works. The path then ends at that
	// work: without an end, every step would lose its place.
	return cmp.Or(lastLeaf(attempts, kind == pathMain), latestLive(attempts)), kind
}

func latestLive(attempts []AttemptRecord) string {
	var selected *AttemptRecord
	for i := range attempts {
		a := &attempts[i]
		if a.Shared || a.Superseded || !live(a.Status) {
			continue
		}
		if selected == nil || laterAttempt(a, selected) {
			selected = a
		}
	}
	if selected == nil {
		return ""
	}
	return selected.ID
}

// lastLeaf returns the attempt that ended last among those that asked no other attempt.
func lastLeaf(attempts []AttemptRecord, endedOnly bool) string {
	parents := map[string]bool{}
	for index := range attempts {
		a := &attempts[index]
		if !a.Shared {
			parents[a.CallerAttemptID] = true
		}
	}
	var selected *AttemptRecord
	for i := range attempts {
		a := &attempts[i]
		if a.Shared || parents[a.ID] || endedOnly && a.EndedAt == "" {
			continue
		}
		if selected == nil || a.EndedAt > selected.EndedAt || a.EndedAt == selected.EndedAt && a.ID < selected.ID {
			selected = a
		}
	}
	if selected == nil {
		return ""
	}
	return selected.ID
}

func laterAttempt(a, b *AttemptRecord) bool {
	return a.StartedAt > b.StartedAt || a.StartedAt == b.StartedAt && a.ID < b.ID
}

// readingPath walks back from the end to the origin. The caller and the position of a session come from its
// entry, while the attempt that the walk reached stays the one that the path shows.
func readingPath(end string, attempts []AttemptRecord, byID, entries map[string]int) []string {
	entryID := func(id string) string {
		if entry, ok := entries[id]; ok {
			return attempts[entry].ID
		}
		return id
	}
	path := []string{}
	visited := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		index, ok := byID[id]
		if !ok || visited[entryID(id)] {
			return
		}
		visited[entryID(id)] = true
		if attempts[index].Shared {
			return
		}
		from := &attempts[byID[entryID(id)]]
		visit(from.CallerAttemptID)
		if from.CallerAttemptID != "" {
			for _, sibling := range repliedSiblings(from, attempts) {
				if !visited[entryID(sibling)] {
					visited[entryID(sibling)] = true
					path = append(path, sibling)
				}
			}
		}
		path = append(path, id)
	}
	visit(end)
	unique := []string{}
	positions := map[string]int{}
	for _, id := range path {
		key := attempts[byID[id]].SessionID
		if key == "" {
			key = "attempt:" + id
		}
		if index, ok := positions[key]; ok {
			unique[index] = id
		} else {
			positions[key] = len(unique)
			unique = append(unique, id)
		}
	}
	return unique
}

// repliedSiblings lists, in order of reply, what the same caller asked for and got back before this request.
func repliedSiblings(from *AttemptRecord, attempts []AttemptRecord) []string {
	siblings := []*AttemptRecord{}
	for index := range attempts {
		other := &attempts[index]
		if other.ID != from.ID && other.CallerAttemptID == from.CallerAttemptID && !other.Shared &&
			other.EndedAt != "" && other.EndedAt < from.StartedAt && other.Status == statusCompleted {
			siblings = append(siblings, other)
		}
	}
	slices.SortFunc(siblings, func(a, b *AttemptRecord) int {
		return cmp.Or(cmp.Compare(a.EndedAt, b.EndedAt), cmp.Compare(a.ID, b.ID))
	})
	ids := make([]string, 0, len(siblings))
	for _, sibling := range siblings {
		ids = append(ids, sibling.ID)
	}
	return ids
}

func attachGroups(c *Case, attempts []AttemptRecord, byID, stepIndexes map[string]int) {
	for index := range attempts {
		a := &attempts[index]
		step := &c.Steps[stepIndexes[a.StepID]]
		if step.OnMainPath || step.AttachedTo != nil {
			continue
		}
		visited := map[string]bool{a.ID: true}
		for parent := a.CallerAttemptID; parent != ""; {
			index, ok := byID[parent]
			if !ok || visited[parent] {
				break
			}
			visited[parent] = true
			caller := attempts[index]
			if c.Steps[stepIndexes[caller.StepID]].OnMainPath {
				id := caller.StepID
				step.AttachedTo = &id
				break
			}
			parent = caller.CallerAttemptID
		}
	}
}

// liveState returns the state that live work gives to a case, or an empty string without live work.
func liveState(attempts []AttemptRecord) string {
	if slices.ContainsFunc(attempts, func(a AttemptRecord) bool {
		return !a.Superseded && a.WaitingOn == actorOperator
	}) {
		return stateNeedsOperator
	}
	if slices.ContainsFunc(attempts, func(a AttemptRecord) bool {
		return !a.Superseded && (a.Status == statusQueued || a.Status == statusRunning || a.Status == statusWaiting)
	}) {
		return stateInProgress
	}
	return ""
}

func caseState(
	attempts []AttemptRecord,
	outcome *Outcome,
	covered, end string,
	byID map[string]int,
) string {
	if state := liveState(attempts); state != "" {
		return state
	}
	if stalledState(attempts, covered) {
		return statusStalled
	}
	if state := outcomeState(outcome); state != "" {
		return state
	}
	if index, ok := byID[end]; ok {
		switch effectiveStatus(attempts[index].Attempt) {
		case statusFailed, statusCanceled, statusInterrupted:
			return statusFailed
		case statusUnknown:
			return statusUnknown
		}
	}
	return stateSettled
}

// stallCover is the latest moment at which the operator stated a result or a strength 3 result arrived.
// A statement covers stalls even when a stronger result ranks above it.
func stallCover(outcomes []OutcomeRecord) string {
	covered := ""
	for _, o := range outcomes {
		if o.StatedBy == actorOperator || outcomeStrength(o.Outcome) == 3 {
			covered = max(covered, o.At)
		}
	}
	return covered
}

// stalledState reports a stall that began after the covered moment. A stall begins at the last activity
// before the silence.
func stalledState(attempts []AttemptRecord, covered string) bool {
	return slices.ContainsFunc(attempts, func(a AttemptRecord) bool {
		return a.Status == statusStalled && !a.Superseded &&
			(covered == "" || a.StallSince == "" || a.StallSince > covered)
	})
}

func outcomeState(outcome *Outcome) string {
	if outcome == nil {
		return ""
	}
	switch outcome.Strength {
	case 3:
		return stateResolved
	case 2:
		return stateDelivered
	case 1:
		if outcome.Kind == outcomeNoAction {
			return outcomeNoAction
		}
		return stateDelivered
	}
	if failedOutcome(outcome) {
		return statusFailed
	}
	return ""
}

func assignRelation(a *AttemptRecord, previous []Attempt, all []AttemptRecord, byID map[string]int) {
	a.Relation = nil
	if len(previous) == 0 || a.Kind == kindCheck || a.Denied {
		return
	}
	prior, ok := comparedAttempt(a, previous, all, byID)
	if !ok {
		return
	}
	if resumed := sameSessionRelation(a, previous, all, byID); resumed != nil {
		a.Relation = resumed
		return
	}
	if index, found := byID[a.PriorAttemptID]; found && all[index].StepID == a.StepID && !all[index].Denied {
		prior = all[index].Attempt
		a.Relation = &Relation{Kind: retryKind(prior), To: prior.ID, Evidence: evidenceRecorded, Rule: "prior_subagent"}
		return
	}
	a.Relation = derivedRelation(a, prior, previous)
}

// comparedAttempt is the attempt a new one follows. A pick follows only an earlier pick.
func comparedAttempt(a *AttemptRecord, previous []Attempt, all []AttemptRecord, byID map[string]int) (Attempt, bool) {
	if a.Kind != kindPick {
		return previous[len(previous)-1], true
	}
	for _, candidate := range slices.Backward(previous) {
		if all[byID[candidate.ID]].Kind == kindPick {
			return candidate, true
		}
	}
	return Attempt{}, false
}

func sameSessionRelation(a *AttemptRecord, previous []Attempt, all []AttemptRecord, byID map[string]int) *Relation {
	if a.SessionID == "" {
		return nil
	}
	for _, earlier := range slices.Backward(previous) {
		candidate := all[byID[earlier.ID]]
		if a.SessionID == candidate.SessionID {
			return &Relation{Kind: kindResumed, To: candidate.ID, Evidence: evidenceRecorded, Rule: "same_session"}
		}
	}
	return nil
}

func derivedRelation(a *AttemptRecord, prior Attempt, previous []Attempt) *Relation {
	if differentSignals(a, previous) {
		return &Relation{Kind: relationSeparate, To: prior.ID, Evidence: a.SignalEvidence, Rule: "different_signal"}
	}
	for _, p := range previous {
		if p.EndedAt == "" || p.EndedAt > a.StartedAt {
			return &Relation{Kind: relationSeparate, To: p.ID, Evidence: evidenceDerived, Rule: "overlaps_earlier"}
		}
	}
	kind := retryKind(prior)
	rule := "follows_completed_attempt"
	if kind == kindRetry {
		rule = "follows_failed_attempt"
	}
	return &Relation{Kind: kind, To: prior.ID, Evidence: evidenceDerived, Rule: rule}
}

func differentSignals(a *AttemptRecord, previous []Attempt) bool {
	return len(a.SignalKeys) > 0 && !slices.ContainsFunc(previous, func(p Attempt) bool {
		return len(p.SignalKeys) == 0 ||
			slices.ContainsFunc(a.SignalKeys, func(key string) bool { return slices.Contains(p.SignalKeys, key) })
	})
}

func retryKind(a Attempt) string {
	switch effectiveStatus(a) {
	case statusFailed, statusCanceled, statusInterrupted:
		return kindRetry
	default:
		return relationAgain
	}
}
