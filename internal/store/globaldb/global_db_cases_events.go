package globaldb

import (
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func caseFactEvent(fact sqlcgen.CaseFact, kind string) cases.Event {
	event := cases.Event{
		ID:        fact.ID,
		Kind:      kind,
		At:        fact.At,
		AttemptID: fact.AttemptID.String,
		Evidence:  caseEvidenceRecorded,
		StatedBy:  fact.StatedBy,
	}
	if kind == globalDBOutcomeRejected {
		event.Summary = fact.Note
	}
	if kind == "withdrawn" {
		event.Outcome = &cases.Outcome{
			Kind:      fact.OutcomeKind,
			Strength:  int(fact.Strength),
			Label:     fact.Label,
			URL:       fact.Url,
			At:        fact.At,
			AttemptID: fact.AttemptID.String,
			Note:      fact.Note,
			StatedBy:  fact.StatedBy,
			Evidence:  caseEvidenceRecorded,
		}
	}
	return event
}
