package cases

import (
	"cmp"
	"slices"
	"time"
)

// idleThreshold is the shortest stretch with no open attempt that a view may fold. A stretch must be longer.
const idleThreshold = 15 * time.Minute

const (
	gapSessionDeleted = "session_deleted"
	gapJournalCleared = "journal_cleared"
)

// IdleStretch is a time in which the records show no open attempt. It is computed over all attempts, so a
// reader of one page does not have to guess it.
type IdleStretch struct {
	From string `json:"from"`
	// To is absent while the stretch still goes on.
	To string `json:"to,omitempty"`
	// Complete is false when records before the stretch are missing, so it must not be called idle.
	Complete bool `json:"complete"`
}

type recordedTime struct {
	at   time.Time
	text string
}

type workSpan struct {
	from, to recordedTime
	// open covers everything after its start; unknownEnd covers only its start.
	open, unknownEnd bool
}

func parseRecordedTime(text string) recordedTime {
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return recordedTime{}
	}
	return recordedTime{at: at, text: text}
}

func workSpanOf(a *AttemptRecord) workSpan {
	from, to := parseRecordedTime(a.StartedAt), parseRecordedTime(a.EndedAt)
	span := workSpan{from: from, to: to}
	span.open = live(a.Status) && !a.Superseded && !a.Deleted
	span.unknownEnd = !span.open && to.at.IsZero()
	if span.from.at.IsZero() {
		span.from = to
	}
	if span.to.at.Before(span.from.at) {
		span.to = span.from
	}
	return span
}

// lostSessionRecords says whether a session of the case was deleted or cleared.
func lostSessionRecords(gap Gap) bool {
	return gap.Kind == gapSessionDeleted || gap.Kind == gapJournalCleared
}

// idleStretches returns the stretches longer than the threshold, from the opening of the case to the read.
// A zero readAt gives no stretch that still goes on.
func idleStretches(openedAt string, readAt time.Time, attempts []AttemptRecord, gaps []Gap) []IdleStretch {
	complete := !slices.ContainsFunc(gaps, lostSessionRecords)
	spans := make([]workSpan, 0, len(attempts))
	for i := range attempts {
		span := workSpanOf(&attempts[i])
		if span.from.at.IsZero() {
			// An attempt with no time at all can sit in any stretch.
			complete = false
			continue
		}
		spans = append(spans, span)
	}
	slices.SortFunc(spans, func(a, b workSpan) int {
		return cmp.Or(a.from.at.Compare(b.from.at), a.to.at.Compare(b.to.at))
	})
	var stretches []IdleStretch
	covered := parseRecordedTime(openedAt)
	for _, span := range spans {
		if !covered.at.IsZero() && span.from.at.Sub(covered.at) > idleThreshold {
			stretches = append(stretches, IdleStretch{From: covered.text, To: span.from.text, Complete: complete})
		}
		if span.open {
			return stretches
		}
		complete = complete && !span.unknownEnd
		if span.to.at.After(covered.at) {
			covered = span.to
		}
	}
	if !covered.at.IsZero() && !readAt.IsZero() && readAt.Sub(covered.at) > idleThreshold {
		stretches = append(stretches, IdleStretch{From: covered.text, Complete: complete})
	}
	return stretches
}
