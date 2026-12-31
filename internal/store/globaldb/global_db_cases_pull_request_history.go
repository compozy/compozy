package globaldb

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"slices"
	"sort"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type casePullRequestHistory struct {
	links      map[string][]sqlcgen.CasePullRequestLink
	members    map[string][]*sqlcgen.CaseAttempt
	started    map[string][]*sqlcgen.CaseAttempt
	details    map[string]casePullRequestDetail
	last       map[casePullRequestAttempt]casePullRequestVersion
	previous   map[casePullRequestSession]casePullRequestCoverage
	individual map[casePullRequestAttempt]string
}

type casePullRequestAttempt struct{ url, attemptID string }
type casePullRequestVersion struct{ title, state string }
type casePullRequestSession struct{ url, sessionID string }
type casePullRequestCoverage struct {
	version casePullRequestVersion
	through int64
	cutoff  string
}

func newCasePullRequestHistory(
	attempts []sqlcgen.CaseAttempt,
	links []sqlcgen.CasePullRequestLink,
) *casePullRequestHistory {
	h := &casePullRequestHistory{
		links:    make(map[string][]sqlcgen.CasePullRequestLink),
		members:  make(map[string][]*sqlcgen.CaseAttempt),
		started:  make(map[string][]*sqlcgen.CaseAttempt),
		details:  make(map[string]casePullRequestDetail),
		last:     make(map[casePullRequestAttempt]casePullRequestVersion),
		previous: make(map[casePullRequestSession]casePullRequestCoverage),
	}
	for _, link := range links {
		h.links[link.FactID] = append(h.links[link.FactID], link)
		if link.OriginOnly != 0 {
			h.started[link.SessionID] = nil
		}
	}
	if len(links) > 0 {
		for i := range attempts {
			a := &attempts[i]
			h.members[a.SessionID] = append(h.members[a.SessionID], a)
		}
		for id, members := range h.members {
			// ListCaseAttempts already returns attempts in start order.
			if _, numbered := h.started[id]; numbered {
				h.started[id] = slices.Clone(members)
			}
			slices.SortStableFunc(members, compareCaseAttemptSequence)
		}
	}
	return h
}

func compareCaseAttemptSequence(a, b *sqlcgen.CaseAttempt) int {
	return cmp.Compare(a.SessionSeq, b.SessionSeq)
}

// Only a late replay can place a grouped observation before an individual event from an older database.
func (h *casePullRequestHistory) indexIndividualOutcomes(facts []sqlcgen.CaseFact) {
	// ListCaseFacts orders by time. Stop at the first group to skip the old history before it.
	remaining := len(h.links)
	for i := len(facts) - 1; i >= 0 && remaining > 0; i-- {
		f := &facts[i]
		if f.OutcomeKind != caseKindPullRequest || f.Kind != globalDBOutcomeKey {
			continue
		}
		if len(h.links[f.ID]) > 0 {
			remaining--
			continue
		}
		if f.AttemptID.Valid {
			if h.individual == nil {
				h.individual = make(map[casePullRequestAttempt]string)
			}
			key := casePullRequestAttempt{f.Url, f.AttemptID.String}
			h.individual[key] = max(h.individual[key], f.At)
		}
	}
}

// A repeated observation can cover new attempts and earlier members that only just started.
func (h *casePullRequestHistory) candidates(
	link *sqlcgen.CasePullRequestLink, version casePullRequestVersion, at string,
) []*sqlcgen.CaseAttempt {
	session := casePullRequestSession{link.Url, link.SessionID}
	prior, ok := h.previous[session]
	next := casePullRequestCoverage{version: version, through: link.ThroughSeq}
	if link.OriginOnly != 0 {
		next.cutoff = at
	}
	h.previous[session] = next
	members := h.members[link.SessionID]
	end := sort.Search(len(members), func(i int) bool { return members[i].SessionSeq > link.ThroughSeq })
	members = members[:end]
	if !ok || prior.version != version || prior.cutoff != "" && next.cutoff == "" {
		return members
	}
	start := sort.Search(len(members), func(i int) bool { return members[i].SessionSeq > prior.through })
	if prior.cutoff == "" || prior.cutoff >= at {
		return members[start:]
	}
	started := h.started[link.SessionID]
	first := sort.Search(len(started), func(i int) bool { return started[i].StartedAt > prior.cutoff })
	var eligible []*sqlcgen.CaseAttempt
	for _, a := range started[first:] {
		if a.StartedAt > at {
			break
		}
		if a.SessionSeq <= prior.through && a.SessionSeq <= link.ThroughSeq {
			eligible = append(eligible, a)
		}
	}
	if len(eligible) == 0 {
		return members[start:]
	}
	slices.SortStableFunc(eligible, compareCaseAttemptSequence)
	return append(eligible, members[start:]...)
}

// Earlier databases repeat the same JSON for each attempt. Decode each distinct payload once.
func caseOutcomeRecord(
	fact *sqlcgen.CaseFact,
	signalKey string,
	details map[string]casePullRequestDetail,
) (cases.OutcomeRecord, error) {
	o := baseCaseOutcome(fact, signalKey)
	if fact.OutcomeKind != caseKindPullRequest {
		return o, nil
	}
	detail, ok := details[fact.Detail]
	if !ok {
		if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
			return o, err
		}
		if details != nil {
			details[fact.Detail] = detail
		}
	}
	o.Artifact = detail.Artifact
	if detail.Evidence != "" {
		o.Evidence = detail.Evidence
	}
	return o, nil
}

// Expand only the attempts that belonged to each session when the fact was recorded.
func (h *casePullRequestHistory) append(snapshot *cases.Snapshot, o cases.OutcomeRecord) {
	if len(h.links) == 0 || o.Kind != caseKindPullRequest || o.Artifact == nil {
		snapshot.Outcomes = append(snapshot.Outcomes, o)
		return
	}
	version := casePullRequestVersion{o.Label, o.Artifact.State}
	links := h.links[o.ID]
	if len(links) == 0 {
		h.last[casePullRequestAttempt{o.URL, o.AttemptID}] = version
		snapshot.Outcomes = append(snapshot.Outcomes, o)
		return
	}
	for _, link := range links {
		for _, a := range h.candidates(&link, version, o.At) {
			if !coversCaseAttempt(&link, a, o.At) {
				continue
			}
			key := casePullRequestAttempt{o.URL, a.ID}
			if h.individual[key] > o.At {
				// The old writer rejected stale evidence for this attempt. Its siblings can still use it.
				delete(h.previous, casePullRequestSession{o.URL, link.SessionID})
				continue
			}
			if last, ok := h.last[key]; ok && last == version {
				continue
			}
			h.last[key] = version
			item := o
			item.Evidence = link.Evidence
			if a.ID != o.AttemptID {
				sum := sha256.Sum256([]byte(o.ID + "\x00" + a.ID))
				item.ID = caseFactIDPrefix + "_" + hex.EncodeToString(sum[:16])
				item.AttemptID = a.ID
			}
			snapshot.Outcomes = append(snapshot.Outcomes, item)
		}
	}
}

func coversCaseAttempt(link *sqlcgen.CasePullRequestLink, a *sqlcgen.CaseAttempt, at string) bool {
	return a.SessionSeq <= link.ThroughSeq && (link.OriginOnly == 0 || a.StartedAt != "" && a.StartedAt <= at)
}
