package cases

import "cmp"

type sessionPeriod struct {
	session string
	period  int
}

// sessionEntries maps each later attempt of a session to the index of the entry of that session in the same
// period. The entry is what first brought the session into the case. A later message is a resume and never
// replaces it (BR-02, rules 3 and 4).
func sessionEntries(attempts []AttemptRecord, links []Link, periods map[string]int) map[string]int {
	derived := map[string]bool{}
	for index := range links {
		if links[index].Evidence == evidenceDerived {
			derived[links[index].To] = true
		}
	}
	first := map[sessionPeriod]int{}
	for index := range attempts {
		a := &attempts[index]
		if !joinsSession(a) {
			continue
		}
		key := sessionPeriod{session: a.SessionID, period: periods[a.ID]}
		if current, ok := first[key]; !ok || compareEntries(a, &attempts[current], derived) < 0 {
			first[key] = index
		}
	}
	entries := map[string]int{}
	for index := range attempts {
		a := &attempts[index]
		if !joinsSession(a) {
			continue
		}
		if entry := first[sessionPeriod{session: a.SessionID, period: periods[a.ID]}]; entry != index {
			entries[a.ID] = entry
		}
	}
	return entries
}

// joinsSession reports whether an attempt shares the entry of its session. Denied and shared attempts stay apart.
func joinsSession(a *AttemptRecord) bool {
	return a.SessionID != "" && !a.Shared && !a.Denied
}

// compareEntries orders by time, then recorded before derived, then a request before a message, then ID.
func compareEntries(a, b *AttemptRecord, derived map[string]bool) int {
	rank := func(value *AttemptRecord) int {
		if derived[value.ID] || value.HiddenEvidence == evidenceDerived {
			return 1
		}
		return 0
	}
	return cmp.Or(
		cmp.Compare(a.StartedAt, b.StartedAt),
		cmp.Compare(rank(a), rank(b)),
		cmp.Compare(messageRank(a), messageRank(b)),
		cmp.Compare(a.ID, b.ID),
	)
}

func messageRank(a *AttemptRecord) int {
	if a.Kind == kindPrompted {
		return 1
	}
	return 0
}
