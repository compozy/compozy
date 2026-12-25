package cases

import "strings"

const roleGeneral = "general"

type stepBuilder struct {
	c        *Case
	attempts []AttemptRecord
	byID     map[string]int
	periods  map[string]int
	indexes  map[string]int
	sessions map[string]bool
	// entries names the attempt whose step a later attempt of the same session belongs to.
	entries map[string]int
}

func newStepBuilder(
	c *Case,
	attempts []AttemptRecord,
	byID, periods map[string]int,
	entries map[string]int,
) *stepBuilder {
	return &stepBuilder{
		c: c, attempts: attempts, byID: byID, periods: periods, entries: entries,
		indexes: map[string]int{}, sessions: map[string]bool{},
	}
}

func (b *stepBuilder) addAttempts() {
	for i := range b.attempts {
		a := &b.attempts[i]
		a.Attempt = boundAttempt(a.Attempt)
		step := b.stepFor(a)
		if a.Role == roleGeneral {
			a.Role = ""
		}
		a.StepID = step.ID
		assignRelation(a, step.Attempts, b.attempts, b.byID)
		b.addEvidence(a)
		addToStep(&b.c.Counts, step, a)
	}
}

func (b *stepBuilder) stepFor(attempt *AttemptRecord) *Step {
	a := attempt
	if entry, ok := b.entries[attempt.ID]; ok {
		a = &b.attempts[entry]
	}
	role := a.Role
	if role == roleGeneral {
		role = ""
	}
	caller := a.CallerSessionID
	if a.Kind == kindCheck || a.Kind == kindPick {
		caller = ""
	}
	key := strings.Join(
		[]string{b.c.ID, caller, a.AgentName, role, periodKey(b.periods[a.ID])},
		"\x00",
	)
	if a.Denied {
		key = b.c.ID + "\x00denied"
	}
	stepID := stableID("step", key)
	if index, exists := b.indexes[stepID]; exists {
		return &b.c.Steps[index]
	}
	step := Step{
		ID:             stepID,
		Kind:           "agent",
		Label:          a.AgentName,
		AgentName:      a.AgentName,
		Role:           role,
		Attempts:       []Attempt{},
		StatusTotals:   map[string]int{},
		RelationCounts: map[string]int{},
		WorstStatus:    statusCompleted,
	}
	if a.Denied {
		denied := false
		step.Accessible = &denied
		step.Label, step.AgentName, step.Role = "", "", ""
	}
	if len(b.c.Periods) > 1 {
		step.Period = b.periods[a.ID]
	}
	b.indexes[stepID] = len(b.c.Steps)
	b.c.Steps = append(b.c.Steps, step)
	return &b.c.Steps[len(b.c.Steps)-1]
}

// addEvidence records what an attempt proves about the case, and redacts a denied one.
func (b *stepBuilder) addEvidence(a *AttemptRecord) {
	c := b.c
	if a.Kind != kindCheck {
		c.Worked = true
	}
	if a.SessionID != "" {
		b.sessions[a.SessionID] = true
	}
	if a.WorkspaceID != "" && !a.Denied {
		c.WorkspaceIDs = append(c.WorkspaceIDs, a.WorkspaceID)
	}
	place := []string{a.CallerAttemptID, a.ID}
	if a.Deleted {
		a.Session = nil
		c.Gaps = append(
			c.Gaps,
			Gap{ID: stableID("gap", a.ID), Kind: gapSessionDeleted, At: a.DeletedAt, Between: place},
		)
	}
	if _, ok := b.byID[a.CallerAttemptID]; !ok && a.Kind == kindDelegated && !a.Denied {
		c.Gaps = append(
			c.Gaps,
			Gap{ID: stableID("entry_gap", a.ID), Kind: "link_missing", At: a.StartedAt, Between: place},
		)
	}
	if a.Denied {
		redactAttempt(&a.Attempt)
		c.Gaps = append(c.Gaps, Gap{ID: stableID("gap", a.ID), Kind: "access_denied", Between: place})
	}
}

func addToStep(counts *Counts, step *Step, a *AttemptRecord) {
	step.Attempts = append(step.Attempts, a.Attempt)
	step.AttemptsTotal++
	status := effectiveStatus(a.Attempt)
	step.StatusTotals[status]++
	if statusRank(status) < statusRank(step.WorstStatus) {
		step.WorstStatus = status
	}
	if a.WaitingOn == actorOperator {
		step.WaitingOperator++
		counts.WaitingOperator++
	}
	if status == statusFailed {
		counts.Failures++
	}
	if status == statusStalled {
		counts.Stalls++
	}
	countRelation(counts, step, a.Relation)
	if step.FirstStartedAt == "" || a.StartedAt != "" && a.StartedAt < step.FirstStartedAt {
		step.FirstStartedAt = a.StartedAt
	}
	if a.EndedAt > step.LastEndedAt {
		step.LastEndedAt = a.EndedAt
	}
}

func countRelation(counts *Counts, step *Step, relation *Relation) {
	if relation == nil {
		return
	}
	step.RelationCounts[relation.Kind]++
	switch relation.Kind {
	case kindRetry:
		counts.Retries++
	case relationAgain:
		counts.Again++
	}
}

func (b *stepBuilder) markMainPath(path []string) {
	for _, id := range path {
		a := b.attempts[b.byID[id]]
		step := &b.c.Steps[b.indexes[a.StepID]]
		if !step.OnMainPath {
			b.c.MainPath = append(b.c.MainPath, step.ID)
		}
		step.OnMainPath = true
		step.ChosenAttemptID = a.ID
	}
}

func clearOpenStepEnds(c *Case) {
	for i := range c.Steps {
		for _, a := range c.Steps[i].Attempts {
			if live(a.Status) || a.EndedAt == "" {
				c.Steps[i].LastEndedAt = ""
				break
			}
		}
	}
}
