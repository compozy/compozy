package cases

import (
	"slices"

	"github.com/compozy/compozy/internal/listcursor"
)

type AttemptCursor struct {
	CaseID, StepID, StartedAt, AttemptID string
	SelectedAttemptID                    string
	Revision                             int64
}

func pageCase(value *Case, revision int64, access AccessFilter, selected string) (Case, error) {
	if selected != "" && !slices.ContainsFunc(value.Steps, func(s Step) bool {
		return (s.Accessible == nil || *s.Accessible) &&
			slices.ContainsFunc(s.Attempts, func(a Attempt) bool { return a.ID == selected })
	}) {
		selected = ""
	}
	fingerprint, err := listcursor.Fingerprint(access)
	if err != nil {
		return Case{}, err
	}
	results := resultAttempts(value)
	for i := range value.Steps {
		step := &value.Steps[i]
		if len(step.Attempts) <= 20 {
			continue
		}
		last := step.Attempts[19]
		step.NextCursor, err = listcursor.Encode(
			1,
			tableCaseAttempts,
			fingerprint,
			AttemptCursor{
				CaseID:            value.ID,
				StepID:            step.ID,
				StartedAt:         last.StartedAt,
				AttemptID:         last.ID,
				Revision:          revision,
				SelectedAttemptID: selected,
			},
		)
		if err != nil {
			return Case{}, err
		}
		page := slices.Clone(step.Attempts[:20])
		for _, a := range step.Attempts[20:] {
			if a.ID == step.ChosenAttemptID || a.ID == selected || a.WaitingOn == actorOperator || results[a.ID] {
				page = append(page, a)
			}
		}
		step.Attempts = page
	}
	return *value, nil
}

// resultAttempts lists the attempts that a result connection of the graph names, so each one can open its attempt.
func resultAttempts(value *Case) map[string]bool {
	ids := map[string]bool{}
	for i := range value.Graph.Nodes {
		if outcome := value.Graph.Nodes[i].Outcome; outcome != nil && outcome.AttemptID != "" {
			ids[outcome.AttemptID] = true
		}
	}
	return ids
}
