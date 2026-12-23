package cases

import (
	"cmp"
	"slices"
)

func currentOutcomes(records []OutcomeRecord) []OutcomeRecord {
	result := []OutcomeRecord{}
	latest := map[string]OutcomeRecord{}
	for _, o := range records {
		if o.Kind != "pull_request" || o.Artifact == nil {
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

func assembleSignals(snapshot Snapshot, attemptPeriods map[string]int, period Period) ([]Signal, []OutcomeRecord) {
	signals := slices.Clone(snapshot.Summary.Origin.Signals)
	slices.SortFunc(signals, func(a, b Signal) int {
		return cmp.Or(cmp.Compare(a.FirstSeenAt, b.FirstSeenAt), cmp.Compare(a.Key, b.Key))
	})
	outcomes := currentOutcomes(snapshot.Outcomes)
	caseOutcomes := slices.DeleteFunc(
		slices.Clone(outcomes),
		func(o OutcomeRecord) bool { return o.StatedBy == "origin" && o.SignalID != "" },
	)
	var confirmed *OutcomeRecord
	allConfirmed := len(signals) > 0
	for i := range signals {
		signal := &signals[i]
		signal.Untrusted = true
		var clipped bool
		signal.Title, clipped = BoundText(signal.Title, 2000)
		signal.Truncated = signal.Truncated || clipped
		signal.Summary, clipped = BoundText(signal.Summary, 2000)
		signal.Truncated = signal.Truncated || clipped
		attempts := []AttemptRecord{}
		byID := map[string]int{}
		for _, a := range snapshot.Attempts {
			if attemptPeriods[a.ID] == period.Index && !a.Shared && slices.Contains(a.SignalKeys, signal.Key) {
				byID[a.ID] = len(attempts)
				attempts = append(attempts, a)
			}
		}
		selected := []OutcomeRecord{}
		var resolution *OutcomeRecord
		lastOccurrence := ""
		for _, sighting := range snapshot.Sightings {
			if sighting.SignalKey == signal.Key && sighting.At > lastOccurrence {
				lastOccurrence = sighting.At
			}
		}
		for _, o := range outcomes {
			if o.StatedBy != "origin" && o.At < period.StartedAt {
				continue
			}
			if o.StatedBy == "origin" && o.At < lastOccurrence {
				continue
			}
			_, hasAttempt := byID[o.AttemptID]
			if o.SignalKey == signal.Key || o.AttemptID != "" && hasAttempt || o.AttemptID == "" && o.SignalID == "" {
				o.Strength = outcomeStrength(o.Outcome)
				selected = append(selected, o)
				if o.StatedBy == "origin" && o.Strength == 3 && (resolution == nil || o.At > resolution.At) {
					copy := o
					resolution = &copy
				}
			}
		}
		if resolution == nil {
			allConfirmed = false
		} else if confirmed == nil || resolution.At > confirmed.At {
			confirmed = resolution
		}
		slices.SortFunc(selected, func(a, b OutcomeRecord) int {
			return cmp.Or(cmp.Compare(b.Strength, a.Strength), cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID))
		})
		signal.Outcome = nil
		if len(selected) > 0 {
			value := selected[0].Outcome
			signal.Outcome = &value
		}
		end, _ := pathEnd(attempts, selected)
		signal.State = caseState(attempts, signal.Outcome, end, byID)
		signal.StateEvidence = "recorded"
		for _, a := range attempts {
			if a.SignalEvidence != "recorded" {
				signal.StateEvidence = "derived"
			}
		}
		if len(attempts) == 0 && len(selected) == 0 {
			signal.State = "unknown"
			signal.StateEvidence = "unknown"
			if slices.ContainsFunc(snapshot.Attempts, func(a AttemptRecord) bool {
				return attemptPeriods[a.ID] == period.Index && a.Shared && slices.Contains(a.SignalKeys, signal.Key)
			}) {
				signal.State = ""
			}
		}
		if period.Index > 1 && lastOccurrence >= period.StartedAt && signal.Outcome == nil &&
			signal.State != "needs_operator" && signal.State != "in_progress" && signal.State != "stalled" {
			signal.State, signal.StateEvidence = "regressed", "recorded"
		}
	}
	if allConfirmed && confirmed != nil {
		aggregate := *confirmed
		aggregate.SignalID, aggregate.SignalKey = "", ""
		caseOutcomes = append(caseOutcomes, aggregate)
	}
	return signals, caseOutcomes
}
