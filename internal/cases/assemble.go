package cases

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

// Assemble derives the case from its stored records. It never writes to the snapshot.
func Assemble(snapshot *Snapshot) Case {
	c := newCase(snapshot)
	attempts := slices.Clone(snapshot.Attempts)
	slices.SortFunc(attempts, func(a, b AttemptRecord) int {
		return cmp.Or(
			cmp.Compare(a.StartedAt, b.StartedAt),
			cmp.Compare(messageRank(&a), messageRank(&b)),
			cmp.Compare(a.ID, b.ID),
		)
	})
	periodSnapshot := *snapshot
	periodSnapshot.Outcomes = currentOutcomes(snapshot.Outcomes)
	periods, attemptPeriods, seenAgain := casePeriods(&periodSnapshot, attempts)
	c.Periods, c.SeenAgain = periods, seenAgain
	currentPeriod := periods[len(periods)-1]
	byID := MarkSuperseded(attempts)
	signals, stated := assembleSignals(snapshot, attempts, attemptPeriods, currentPeriod)
	c.Origin.Signals = signals
	outcomes := setCaseOutcomes(&c, stated, currentPeriod)
	current := slices.DeleteFunc(
		slices.Clone(attempts),
		func(a AttemptRecord) bool { return attemptPeriods[a.ID] != currentPeriod.Index },
	)
	end, pathKind := pathEnd(current, outcomes)
	c.PathKind = pathKind
	entries := sessionEntries(attempts, c.Links, attemptPeriods)
	path := readingPath(end, attempts, byID, entries)
	builder := newStepBuilder(&c, attempts, byID, attemptPeriods, entries)
	builder.addAttempts()
	builder.markMainPath(path)
	attachGroups(&c, attempts, byID, builder.indexes)
	clearOpenStepEnds(&c)
	c.Counts.Attempts, c.Counts.Sessions, c.Counts.Gaps = len(attempts), len(builder.sessions), len(c.Gaps)
	setCaseState(&c, attempts, current, outcomes, end)
	setCurrentAgent(&c, attempts, current, byID, end)
	c.WorkspaceIDs = uniqueKeys(c.WorkspaceIDs)
	addBoundarySteps(&c)
	c.Graph = assembleGraph(&c, attempts, byID, c.Links, outcomes)
	c.Events = assembleEvents(snapshot, attempts)
	c.Idle = idleStretches(c.OpenedAt, snapshot.ReadAt, attempts, c.Gaps)
	c.Links = append(c.Links, collectedLinks(&c, attempts)...)
	c.Links = append(c.Links, returnLinks(attempts, byID)...)
	slices.SortFunc(c.Links, func(a, b Link) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID)) })
	slices.SortFunc(c.Gaps, func(a, b Gap) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID)) })
	return c
}

func newCase(snapshot *Snapshot) Case {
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
	return c
}

// setCaseOutcomes ranks the results of the current period and puts the strongest one on the case.
func setCaseOutcomes(c *Case, outcomes []OutcomeRecord, period Period) []OutcomeRecord {
	for i := range outcomes {
		outcomes[i].Strength = outcomeStrength(outcomes[i].Outcome)
	}
	outcomes = slices.DeleteFunc(outcomes, func(o OutcomeRecord) bool { return o.At < period.StartedAt })
	slices.SortFunc(outcomes, compareOutcomes)
	c.Outcome, c.OtherOutcomes = nil, nil
	if len(outcomes) > 0 {
		c.Outcome = &outcomes[0].Outcome
		for _, outcome := range outcomes[1:] {
			c.OtherOutcomes = append(c.OtherOutcomes, outcome.Outcome)
		}
	}
	return outcomes
}

func compareOutcomes(a, b OutcomeRecord) int {
	return cmp.Or(cmp.Compare(b.Strength, a.Strength), cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID))
}

// MarkSuperseded marks the attempts that later work of the same session replaced, and indexes all by ID.
func MarkSuperseded(attempts []AttemptRecord) map[string]int {
	byID := make(map[string]int, len(attempts))
	for i := range attempts {
		byID[attempts[i].ID] = i
		for j := range i {
			earlier, later := &attempts[j], &attempts[i]
			if later.SessionID == "" || later.SessionID != earlier.SessionID || later.NotStarted || earlier.NotStarted {
				continue
			}
			if workStart(later) < workStart(earlier) {
				earlier, later = later, earlier
			}
			earlier.Superseded = true
		}
	}
	return byID
}

func workStart(a *AttemptRecord) string {
	return cmp.Or(a.WorkedAt, a.StartedAt)
}

func setCaseState(c *Case, attempts, current []AttemptRecord, outcomes []OutcomeRecord, end string) {
	currentByID := make(map[string]int, len(current))
	for i := range current {
		currentByID[current[i].ID] = i
	}
	c.NeedsOperator = liveState(attempts) == stateNeedsOperator
	c.State = caseState(current, c.Outcome, stallCover(outcomes), end, currentByID)
	// Live work counts in every period: a returned signal must not hide a session that still waits.
	if liveWork := liveState(attempts); liveWork != "" {
		c.State = liveWork
	}
	if c.State == stateSettled && slices.ContainsFunc(outcomes, func(o OutcomeRecord) bool {
		return failedOutcome(&o.Outcome)
	}) {
		c.State = statusFailed
	}
	active := c.State == stateNeedsOperator || c.State == stateInProgress || c.State == statusStalled
	if len(c.Periods) > 1 && !active && c.Outcome == nil {
		c.State = stateRegressed
	}
	c.ClosedAt = c.UpdatedAt
	if c.State == stateInProgress || c.State == stateNeedsOperator || c.State == statusStalled {
		c.ClosedAt = ""
	}
}

func failedOutcome(o *Outcome) bool {
	return o.Kind == statusFailed || o.Kind == kindPullRequest && o.Artifact != nil && o.Artifact.State == "closed"
}

func setCurrentAgent(c *Case, attempts, current []AttemptRecord, byID map[string]int, end string) {
	last := latestAttempt(
		current,
		attempts,
		byID,
		func(a *AttemptRecord) bool { return !a.Superseded && live(a.Status) },
	)
	// Only an attempt of an earlier period explains the state, so the current agent must match it.
	if liveWork := liveState(attempts); liveWork != "" && liveState(current) == "" {
		match := latestAttempt(attempts, attempts, byID, func(a *AttemptRecord) bool {
			return liveState([]AttemptRecord{*a}) == liveWork
		})
		last = cmp.Or(match, last)
	}
	last = cmp.Or(last, end)
	if last == "" {
		return
	}
	a := attempts[byID[last]]
	c.CurrentStepID = a.StepID
	if !a.Denied {
		c.LastAgent = &AgentRef{AgentName: a.AgentName, Role: a.Role}
	}
}

// latestAttempt returns the ID of the latest matching candidate, or an empty string.
func latestAttempt(
	candidates, all []AttemptRecord,
	byID map[string]int,
	match func(*AttemptRecord) bool,
) string {
	selected := ""
	for index := range candidates {
		a := &candidates[index]
		if match(a) && (selected == "" || laterAttempt(a, &all[byID[selected]])) {
			selected = a.ID
		}
	}
	return selected
}

// collectedLinks connects the origin step to each attempt that no other attempt asked for.
func collectedLinks(c *Case, attempts []AttemptRecord) []Link {
	origin := slices.IndexFunc(c.Steps, func(s Step) bool { return s.Kind == actorOrigin })
	if origin < 0 {
		return nil
	}
	links := []Link{}
	for index := range attempts {
		a := &attempts[index]
		if !fromOrigin(a) || a.Denied || a.CallerAttemptID != "" {
			continue
		}
		evidence := evidenceRecorded
		if a.SignalEvidence == evidenceDerived {
			evidence = evidenceDerived
		}
		links = append(links, Link{
			ID:          "collected_" + a.ID,
			From:        c.Steps[origin].ID,
			To:          a.ID,
			Kind:        "collected",
			Evidence:    evidence,
			SourceField: "case_attempt_signals.signal_id",
			At:          a.StartedAt,
		})
	}
	return links
}

func returnLinks(attempts []AttemptRecord, byID map[string]int) []Link {
	links := []Link{}
	for index := range attempts {
		a := &attempts[index]
		caller, ok := byID[a.CallerAttemptID]
		if !ok || a.Denied || attempts[caller].Denied || a.Kind != kindDelegated || a.SessionID == "" ||
			a.EndedAt == "" {
			continue
		}
		links = append(links, Link{
			ID:          "return_" + a.ID,
			From:        a.ID,
			To:          a.CallerAttemptID,
			Kind:        kindReturned,
			Evidence:    evidenceRecorded,
			SourceField: "case_attempts.ended_at",
			At:          a.EndedAt,
		})
	}
	return links
}

func stableID(prefix, key string) string {
	hash := sha256.Sum256([]byte(key))
	return prefix + "_" + hex.EncodeToString(hash[:12])
}

func effectiveStatus(a Attempt) string {
	if a.Stated != nil && a.Stated.Kind == "rejected" {
		return statusFailed
	}
	if statusRank(a.Status) < 0 {
		return statusUnknown
	}
	return a.Status
}

func statusRank(status string) int {
	return slices.Index(
		[]string{
			statusFailed,
			statusStalled,
			statusInterrupted,
			statusUnknown,
			statusCanceled,
			statusWaiting,
			statusRunning,
			statusQueued,
			statusCompleted,
		},
		status,
	)
}
func live(status string) bool {
	return status == statusQueued || status == statusRunning || status == statusWaiting || status == statusStalled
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
		waiting := *a.WaitingFor
		waiting.Title = ""
		a.WaitingFor = &waiting
	}
}
