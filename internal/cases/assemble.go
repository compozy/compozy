package cases

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

func Assemble(snapshot Snapshot) Case {
	eventSnapshot := snapshot
	c := Case{
		Summary: snapshot.Summary,
		Steps:   []Step{},
		Links:   slices.Clone(snapshot.Links),
		Gaps:    slices.Clone(snapshot.Gaps),
	}
	c.MainPath, c.Counts, c.LastAgent = []string{}, Counts{}, nil
	c.WorkspaceIDs = []string{}
	if c.Origin.Accessible && snapshot.Origin.WorkspaceID != "" {
		c.WorkspaceIDs = append(c.WorkspaceIDs, snapshot.Origin.WorkspaceID)
	}
	c.Worked, c.NeedsOperator = false, false
	if c.Links == nil {
		c.Links = []Link{}
	}
	if c.Gaps == nil {
		c.Gaps = []Gap{}
	}
	attempts := slices.Clone(snapshot.Attempts)
	slices.SortFunc(attempts, func(a, b AttemptRecord) int {
		return cmp.Or(cmp.Compare(a.StartedAt, b.StartedAt), cmp.Compare(a.ID, b.ID))
	})
	periodSnapshot := snapshot
	periodSnapshot.Outcomes = currentOutcomes(snapshot.Outcomes)
	periods, attemptPeriods, seenAgain := casePeriods(periodSnapshot, attempts)
	c.Periods, c.SeenAgain = periods, seenAgain
	currentPeriod := periods[len(periods)-1]
	signals, outcomes := assembleSignals(snapshot, attemptPeriods, currentPeriod)
	c.Origin.Signals = signals
	for i := range outcomes {
		outcomes[i].Strength = outcomeStrength(outcomes[i].Outcome)
	}
	outcomes = slices.DeleteFunc(outcomes, func(o OutcomeRecord) bool { return o.At < currentPeriod.StartedAt })
	slices.SortFunc(outcomes, func(a, b OutcomeRecord) int {
		return cmp.Or(cmp.Compare(b.Strength, a.Strength), cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID))
	})
	c.Outcome, c.OtherOutcomes = nil, nil
	if len(outcomes) > 0 {
		c.Outcome = &outcomes[0].Outcome
		for _, outcome := range outcomes[1:] {
			c.OtherOutcomes = append(c.OtherOutcomes, outcome.Outcome)
		}
	}
	byID := make(map[string]int, len(attempts))
	for i := range attempts {
		byID[attempts[i].ID] = i
		for j := 0; j < i; j++ {
			if attempts[i].SessionID != "" && attempts[i].SessionID == attempts[j].SessionID {
				attempts[j].Superseded = true
			}
		}
	}
	currentAttempts := slices.DeleteFunc(
		slices.Clone(attempts),
		func(a AttemptRecord) bool { return attemptPeriods[a.ID] != currentPeriod.Index },
	)
	currentByID := make(map[string]int, len(currentAttempts))
	for i := range currentAttempts {
		currentByID[currentAttempts[i].ID] = i
	}
	end, pathKind := pathEnd(currentAttempts, outcomes)
	c.PathKind = pathKind
	path := readingPath(end, attempts, byID)
	stepIndexes := map[string]int{}
	sessions := map[string]bool{}
	for i := range attempts {
		a := &attempts[i]
		a.Attempt = boundAttempt(a.Attempt)
		if a.Role == "general" {
			a.Role = ""
		}
		caller := a.CallerSessionID
		if a.Kind == "check" || a.Kind == "pick" {
			caller = ""
		}
		key := strings.Join(
			[]string{c.ID, caller, a.AgentName, a.Role, periodKey(attemptPeriods[a.ID])},
			"\x00",
		)
		if a.Denied {
			key = c.ID + "\x00denied"
		}
		stepID := stableID("step", key)
		index, exists := stepIndexes[stepID]
		if !exists {
			index = len(c.Steps)
			stepIndexes[stepID] = index
			step := Step{
				ID:             stepID,
				Kind:           "agent",
				Label:          a.AgentName,
				AgentName:      a.AgentName,
				Role:           a.Role,
				Attempts:       []Attempt{},
				StatusTotals:   map[string]int{},
				RelationCounts: map[string]int{},
				WorstStatus:    "completed",
			}
			if a.Denied {
				denied := false
				step.Accessible = &denied
				step.Label = ""
				step.AgentName = ""
				step.Role = ""
			}
			if len(periods) > 1 {
				step.Period = attemptPeriods[a.ID]
			}
			c.Steps = append(c.Steps, step)
		}
		a.StepID = stepID
		step := &c.Steps[index]
		assignRelation(a, step.Attempts, attempts, byID)
		if a.Kind != "check" {
			c.Worked = true
		}
		if a.SessionID != "" {
			sessions[a.SessionID] = true
		}
		if a.WorkspaceID != "" && !a.Denied {
			c.WorkspaceIDs = append(c.WorkspaceIDs, a.WorkspaceID)
		}
		if a.Deleted {
			a.Session = nil
			c.Gaps = append(c.Gaps, Gap{ID: stableID("gap", a.ID), Kind: "session_deleted", At: a.DeletedAt})
		}
		if _, ok := byID[a.CallerAttemptID]; !ok && a.Kind == "delegated" && !a.Denied {
			c.Gaps = append(c.Gaps, Gap{ID: stableID("entry_gap", a.ID), Kind: "link_missing", At: a.StartedAt})
		}
		if a.Denied {
			redactAttempt(&a.Attempt)
			c.Gaps = append(c.Gaps, Gap{ID: stableID("gap", a.ID), Kind: "access_denied"})
		}
		step.Attempts = append(step.Attempts, a.Attempt)
		step.AttemptsTotal++
		status := effectiveStatus(a.Attempt)
		step.StatusTotals[status]++
		if statusRank(status) < statusRank(step.WorstStatus) {
			step.WorstStatus = status
		}
		if a.WaitingOn == "operator" {
			step.WaitingOperator++
			c.Counts.WaitingOperator++
		}
		if status == "failed" {
			c.Counts.Failures++
		}
		if status == "stalled" {
			c.Counts.Stalls++
		}
		if a.Relation != nil {
			step.RelationCounts[a.Relation.Kind]++
			if a.Relation.Kind == "retry" {
				c.Counts.Retries++
			}
			if a.Relation.Kind == "again" {
				c.Counts.Again++
			}
		}
		if step.FirstStartedAt == "" || a.StartedAt != "" && a.StartedAt < step.FirstStartedAt {
			step.FirstStartedAt = a.StartedAt
		}
		if a.EndedAt > step.LastEndedAt {
			step.LastEndedAt = a.EndedAt
		}
	}
	for _, id := range path {
		a := attempts[byID[id]]
		step := &c.Steps[stepIndexes[a.StepID]]
		if !step.OnMainPath {
			c.MainPath = append(c.MainPath, step.ID)
		}
		step.OnMainPath = true
		step.ChosenAttemptID = a.ID
	}
	attachGroups(&c, attempts, byID, stepIndexes)
	for i := range c.Steps {
		for _, a := range c.Steps[i].Attempts {
			if live(a.Status) || a.EndedAt == "" {
				c.Steps[i].LastEndedAt = ""
				break
			}
		}
	}
	c.Counts.Attempts, c.Counts.Sessions, c.Counts.Gaps = len(attempts), len(sessions), len(c.Gaps)
	c.NeedsOperator = liveState(attempts) == "needs_operator"
	c.State = caseState(currentAttempts, c.Outcome, end, currentByID)
	// Live work counts in every period: a returned signal must not hide a session that still waits.
	liveWork := liveState(attempts)
	if liveWork != "" {
		c.State = liveWork
	}
	if c.State == "settled" {
		for _, o := range outcomes {
			if o.Kind == "failed" || o.Kind == "pull_request" && o.Artifact != nil && o.Artifact.State == "closed" {
				c.State = "failed"
				break
			}
		}
	}
	if len(periods) > 1 && c.State != "needs_operator" && c.State != "in_progress" && c.State != "stalled" &&
		c.Outcome == nil {
		c.State = "regressed"
	}
	last := end
	liveSelected := false
	for _, a := range currentAttempts {
		if !a.Superseded && live(a.Status) && (!liveSelected || laterAttempt(a, attempts[byID[last]])) {
			last = a.ID
			liveSelected = true
		}
	}
	// Only an attempt of an earlier period explains the state, so the current agent must match it.
	if liveWork != "" && liveState(currentAttempts) == "" {
		liveSelected = false
		for _, a := range attempts {
			if liveState([]AttemptRecord{a}) == liveWork && (!liveSelected || laterAttempt(a, attempts[byID[last]])) {
				last = a.ID
				liveSelected = true
			}
		}
	}
	if last != "" {
		a := attempts[byID[last]]
		c.CurrentStepID = a.StepID
		if !a.Denied {
			c.LastAgent = &AgentRef{AgentName: a.AgentName, Role: a.Role}
		}
	}
	if c.State == "in_progress" || c.State == "needs_operator" || c.State == "stalled" {
		c.ClosedAt = ""
	} else {
		c.ClosedAt = c.UpdatedAt
	}
	c.WorkspaceIDs = uniqueKeys(c.WorkspaceIDs)
	addBoundarySteps(&c)
	c.Events = assembleEvents(eventSnapshot, attempts)
	for _, a := range attempts {
		caller, ok := byID[a.CallerAttemptID]
		if !ok || a.Denied || attempts[caller].Denied || a.Kind != "delegated" || a.SessionID == "" ||
			a.EndedAt == "" {
			continue
		}
		c.Links = append(
			c.Links,
			Link{
				ID:          "return_" + a.ID,
				From:        a.ID,
				To:          a.CallerAttemptID,
				Kind:        "returned",
				Evidence:    "recorded",
				SourceField: "case_attempts.ended_at",
				At:          a.EndedAt,
			},
		)
	}
	slices.SortFunc(c.Links, func(a, b Link) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID)) })
	slices.SortFunc(c.Gaps, func(a, b Gap) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID)) })
	return c
}

func stableID(prefix, key string) string {
	hash := sha256.Sum256([]byte(key))
	return prefix + "_" + hex.EncodeToString(hash[:12])
}

func effectiveStatus(a Attempt) string {
	if a.Stated != nil && a.Stated.Kind == "rejected" {
		return "failed"
	}
	if statusRank(a.Status) < 0 {
		return "unknown"
	}
	return a.Status
}

func statusRank(status string) int {
	return slices.Index(
		[]string{
			"failed",
			"stalled",
			"interrupted",
			"unknown",
			"canceled",
			"waiting",
			"running",
			"queued",
			"completed",
		},
		status,
	)
}
func live(status string) bool {
	return status == "queued" || status == "running" || status == "waiting" || status == "stalled"
}

func redactAttempt(a *Attempt) {
	a.Session = &SessionRef{Accessible: false}
	a.Title, a.Asked, a.Returned, a.TurnID, a.IdempotencyKey = "", "", "", "", ""
	a.Error, a.Relation, a.Stated = nil, nil, nil
	a.SignalKeys, a.SharedWithCaseIDs = nil, nil
	a.SignalEvidence = ""
	a.NativeSubagents = 0
	a.Truncated = false
	if a.WaitingFor != nil {
		copy := *a.WaitingFor
		copy.Title = ""
		a.WaitingFor = &copy
	}
}
