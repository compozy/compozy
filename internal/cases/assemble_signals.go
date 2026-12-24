package cases

import (
	"cmp"
	"slices"
)

func currentOutcomes(records []OutcomeRecord) []OutcomeRecord {
	result := []OutcomeRecord{}
	latest := map[string]OutcomeRecord{}
	for _, o := range records {
		if o.Retired {
			continue
		}
		if o.Kind != kindPullRequest || o.Artifact == nil {
			result = append(result, o)
			continue
		}
		key := o.URL + "\x00" + o.AttemptID
		previous, ok := latest[key]
		if !ok || o.At > previous.At || o.At == previous.At && o.ID < previous.ID {
			latest[key] = o
		}
	}
	for _, o := range latest {
		result = append(result, o)
	}
	slices.SortFunc(
		result,
		func(a, b OutcomeRecord) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID)) },
	)
	return result
}

func assembleSignals(
	snapshot *Snapshot,
	attempts []AttemptRecord,
	attemptPeriods map[string]int,
	period Period,
) ([]Signal, []OutcomeRecord) {
	signals := slices.Clone(snapshot.Summary.Origin.Signals)
	slices.SortFunc(signals, func(a, b Signal) int {
		return cmp.Or(cmp.Compare(a.FirstSeenAt, b.FirstSeenAt), cmp.Compare(a.Key, b.Key))
	})
	outcomes := currentOutcomes(snapshot.Outcomes)
	caseOutcomes := slices.DeleteFunc(
		slices.Clone(outcomes),
		func(o OutcomeRecord) bool { return o.StatedBy == actorOrigin && o.SignalID != "" },
	)
	var confirmed *OutcomeRecord
	allConfirmed := len(signals) > 0
	for i := range signals {
		view := signalView{
			snapshot: snapshot, all: attempts, attemptPeriods: attemptPeriods, period: period, signal: &signals[i],
		}
		resolution := view.assemble(outcomes)
		if resolution == nil {
			allConfirmed = false
		} else if confirmed == nil || resolution.At > confirmed.At {
			confirmed = resolution
		}
	}
	caseOutcomes = coveringStatements(caseOutcomes, signals)
	if allConfirmed && confirmed != nil {
		aggregate := *confirmed
		aggregate.SignalID, aggregate.SignalKey = "", ""
		caseOutcomes = append(caseOutcomes, aggregate)
	}
	return signals, caseOutcomes
}

// coveringStatements keeps a statement about one signal as a case result only when every signal has a result
// at least as strong. One statement that names several signals is listed once.
func coveringStatements(outcomes []OutcomeRecord, signals []Signal) []OutcomeRecord {
	listed := map[string]bool{}
	return slices.DeleteFunc(outcomes, func(o OutcomeRecord) bool {
		if o.StatedBy != actorAgent || o.SignalID == "" {
			return false
		}
		strength := outcomeStrength(o.Outcome)
		if slices.ContainsFunc(signals, func(s Signal) bool {
			return s.Outcome == nil || s.Outcome.Strength < strength
		}) {
			return true
		}
		key := o.AttemptID + "\x00" + o.Kind + "\x00" + o.Note
		if listed[key] {
			return true
		}
		listed[key] = true
		return false
	})
}

type signalView struct {
	snapshot       *Snapshot
	all            []AttemptRecord
	attemptPeriods map[string]int
	period         Period
	signal         *Signal
}

// assemble fills the signal and returns the latest resolution that its source stated, if any.
func (v signalView) assemble(outcomes []OutcomeRecord) *OutcomeRecord {
	boundSignal(v.signal)
	attempts, byID := v.attempts(false)
	lastOccurrence := ""
	for _, sighting := range v.snapshot.Sightings {
		if sighting.SignalKey == v.signal.Key && sighting.At > lastOccurrence {
			lastOccurrence = sighting.At
		}
	}
	selected, resolution := v.outcomes(outcomes, byID, lastOccurrence)
	v.signal.Outcome = nil
	if len(selected) > 0 {
		value := selected[0].Outcome
		v.signal.Outcome = &value
	}
	v.setState(attempts, byID, selected, lastOccurrence)
	return resolution
}

func boundSignal(signal *Signal) {
	signal.Untrusted = true
	var clipped bool
	signal.Title, clipped = BoundText(signal.Title, 2000)
	signal.Truncated = signal.Truncated || clipped
	signal.Summary, clipped = BoundText(signal.Summary, 2000)
	signal.Truncated = signal.Truncated || clipped
}

// attempts lists the work on this signal in the period, either its own or the work shared by the batch.
func (v signalView) attempts(shared bool) ([]AttemptRecord, map[string]int) {
	attempts := []AttemptRecord{}
	byID := map[string]int{}
	for index := range v.all {
		a := &v.all[index]
		if v.attemptPeriods[a.ID] == v.period.Index && a.Shared == shared &&
			slices.Contains(a.SignalKeys, v.signal.Key) {
			byID[a.ID] = len(attempts)
			attempts = append(attempts, *a)
		}
	}
	return attempts, byID
}

func (v signalView) outcomes(
	outcomes []OutcomeRecord,
	byID map[string]int,
	lastOccurrence string,
) ([]OutcomeRecord, *OutcomeRecord) {
	selected := []OutcomeRecord{}
	var resolution *OutcomeRecord
	for _, o := range outcomes {
		fromOrigin := o.StatedBy == actorOrigin
		if !fromOrigin && o.At < v.period.StartedAt || fromOrigin && o.At < lastOccurrence {
			continue
		}
		_, hasAttempt := byID[o.AttemptID]
		if o.SignalKey != v.signal.Key && (o.AttemptID == "" || !hasAttempt) &&
			(o.AttemptID != "" || o.SignalID != "") {
			continue
		}
		if o.StatedBy == actorAgent && o.SignalKey != "" && o.SignalKey != v.signal.Key {
			continue
		}
		o.Strength = outcomeStrength(o.Outcome)
		selected = append(selected, o)
		if fromOrigin && o.Strength == 3 && (resolution == nil || o.At > resolution.At) {
			stated := o
			resolution = &stated
		}
	}
	slices.SortFunc(selected, compareOutcomes)
	return selected, resolution
}

func (v signalView) setState(
	attempts []AttemptRecord,
	byID map[string]int,
	selected []OutcomeRecord,
	lastOccurrence string,
) {
	signal := v.signal
	end, _ := pathEnd(attempts, selected)
	signal.State = caseState(attempts, signal.Outcome, stallCover(selected), end, byID)
	signal.StateEvidence = evidenceRecorded
	for index := range attempts {
		a := &attempts[index]
		if a.SignalEvidence != evidenceRecorded {
			signal.StateEvidence = evidenceDerived
		}
	}
	if len(attempts) == 0 && len(selected) == 0 {
		signal.State = statusUnknown
		signal.StateEvidence = statusUnknown
		if shared, _ := v.attempts(true); len(shared) > 0 {
			signal.State = ""
		}
	}
	active := signal.State == stateNeedsOperator || signal.State == stateInProgress || signal.State == statusStalled
	if v.period.Index > 1 && lastOccurrence >= v.period.StartedAt && signal.Outcome == nil && !active {
		signal.State, signal.StateEvidence = stateRegressed, evidenceRecorded
	}
}
