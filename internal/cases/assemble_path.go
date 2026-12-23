package cases

import (
	"cmp"
	"slices"
)

func outcomeStrength(o Outcome) int {
	switch o.Kind {
	case "resolved":
		if o.StatedBy == "operator" || o.StatedBy == "origin" {
			return 3
		}
		return 0
	case "pull_request":
		if o.Artifact != nil && (o.Artifact.State == "open" || o.Artifact.State == "merged") {
			return 2
		}
		return 0
	case "no_action", "spec_recommended":
		return 1
	case "failed":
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
		kind = "main"
		for _, a := range attempts {
			if a.ID == o.AttemptID && !a.Shared {
				return a.ID, kind
			}
		}
	}
	var selected *AttemptRecord
	for i := range attempts {
		a := &attempts[i]
		if kind == "main" || a.Shared || a.Superseded || !live(a.Status) {
			continue
		}
		if selected == nil || laterAttempt(*a, *selected) {
			selected = a
		}
	}
	if selected != nil {
		if kind != "main" {
			kind = "current"
		}
		return selected.ID, kind
	}
	parents := map[string]bool{}
	for _, a := range attempts {
		if !a.Shared {
			parents[a.CallerAttemptID] = true
		}
	}
	for i := range attempts {
		a := &attempts[i]
		if a.Shared || parents[a.ID] || kind == "main" && a.EndedAt == "" {
			continue
		}
		if selected == nil || a.EndedAt > selected.EndedAt || a.EndedAt == selected.EndedAt && a.ID < selected.ID {
			selected = a
		}
	}
	if selected != nil {
		return selected.ID, kind
	}
	return "", kind
}

func laterAttempt(a, b AttemptRecord) bool {
	return a.StartedAt > b.StartedAt || a.StartedAt == b.StartedAt && a.ID < b.ID
}

func readingPath(end string, attempts []AttemptRecord, byID map[string]int) []string {
	path := []string{}
	visited := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		index, ok := byID[id]
		if !ok || visited[id] {
			return
		}
		visited[id] = true
		a := attempts[index]
		if a.Shared {
			return
		}
		visit(a.CallerAttemptID)
		if a.CallerAttemptID != "" {
			siblings := []AttemptRecord{}
			for _, other := range attempts {
				if other.ID != a.ID && other.CallerAttemptID == a.CallerAttemptID && !other.Shared &&
					other.EndedAt != "" && other.EndedAt < a.StartedAt && other.Status == "completed" {
					siblings = append(siblings, other)
				}
			}
			slices.SortFunc(siblings, func(a, b AttemptRecord) int {
				return cmp.Or(cmp.Compare(a.EndedAt, b.EndedAt), cmp.Compare(a.ID, b.ID))
			})
			for _, sibling := range siblings {
				if !visited[sibling.ID] {
					visited[sibling.ID] = true
					path = append(path, sibling.ID)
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

func attachGroups(c *Case, attempts []AttemptRecord, byID, stepIndexes map[string]int) {
	for _, a := range attempts {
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
		return !a.Superseded && a.WaitingOn == "operator"
	}) {
		return "needs_operator"
	}
	if slices.ContainsFunc(attempts, func(a AttemptRecord) bool {
		return !a.Superseded && (a.Status == "queued" || a.Status == "running" || a.Status == "waiting")
	}) {
		return "in_progress"
	}
	return ""
}

func caseState(attempts []AttemptRecord, outcome *Outcome, end string, byID map[string]int) string {
	if state := liveState(attempts); state != "" {
		return state
	}
	for _, a := range attempts {
		if a.Status != "stalled" || a.Superseded {
			continue
		}
		if outcome != nil && (outcome.Strength == 3 || outcome.StatedBy == "operator") && a.StallSince != "" &&
			a.StallSince <= outcome.At {
			continue
		}
		return "stalled"
	}
	if outcome != nil {
		switch outcome.Strength {
		case 3:
			return "resolved"
		case 2:
			return "delivered"
		case 1:
			if outcome.Kind == "no_action" {
				return "no_action"
			}
			return "delivered"
		}
		if outcome.Kind == "failed" ||
			outcome.Kind == "pull_request" && outcome.Artifact != nil && outcome.Artifact.State == "closed" {
			return "failed"
		}
	}
	if index, ok := byID[end]; ok {
		switch effectiveStatus(attempts[index].Attempt) {
		case "failed", "canceled", "interrupted":
			return "failed"
		case "unknown":
			return "unknown"
		}
	}
	return "settled"
}

func assignRelation(a *AttemptRecord, previous []Attempt, all []AttemptRecord, byID map[string]int) {
	a.Relation = nil
	if len(previous) == 0 || a.Kind == "check" || a.Denied {
		return
	}
	prior := previous[len(previous)-1]
	if a.Kind == "pick" {
		found := false
		for i := len(previous) - 1; i >= 0; i-- {
			if all[byID[previous[i].ID]].Kind == "pick" {
				prior = previous[i]
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	for i := len(previous) - 1; i >= 0; i-- {
		candidate := all[byID[previous[i].ID]]
		if a.SessionID != "" && a.SessionID == candidate.SessionID {
			a.Relation = &Relation{Kind: "resumed", To: candidate.ID, Evidence: "recorded", Rule: "same_session"}
			return
		}
	}
	if index, ok := byID[a.PriorAttemptID]; ok && all[index].StepID == a.StepID && !all[index].Denied {
		prior = all[index].Attempt
		a.Relation = &Relation{Kind: retryKind(prior), To: prior.ID, Evidence: "recorded", Rule: "prior_subagent"}
		return
	}
	allDifferent := len(a.SignalKeys) > 0
	for _, p := range previous {
		if len(p.SignalKeys) == 0 ||
			slices.ContainsFunc(a.SignalKeys, func(key string) bool { return slices.Contains(p.SignalKeys, key) }) {
			allDifferent = false
			break
		}
	}
	if allDifferent {
		a.Relation = &Relation{Kind: "separate", To: prior.ID, Evidence: a.SignalEvidence, Rule: "different_signal"}
		return
	}
	for _, p := range previous {
		if p.EndedAt == "" || p.EndedAt > a.StartedAt {
			a.Relation = &Relation{Kind: "separate", To: p.ID, Evidence: "derived", Rule: "overlaps_earlier"}
			return
		}
	}
	kind := retryKind(prior)
	rule := "follows_completed_attempt"
	if kind == "retry" {
		rule = "follows_failed_attempt"
	}
	a.Relation = &Relation{Kind: kind, To: prior.ID, Evidence: "derived", Rule: rule}
}

func retryKind(a Attempt) string {
	switch effectiveStatus(a) {
	case "failed", "canceled", "interrupted":
		return "retry"
	default:
		return "again"
	}
}
