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
	links    map[string][]sqlcgen.CasePullRequestLink
	members  map[string][]*sqlcgen.CaseAttempt
	details  map[string]casePullRequestDetail
	last     map[casePullRequestAttempt]casePullRequestVersion
	previous map[casePullRequestSession]casePullRequestCoverage
}

type casePullRequestAttempt struct{ url, attemptID string }
type casePullRequestVersion struct{ title, state string }
type casePullRequestSession struct{ url, sessionID string }
type casePullRequestCoverage struct {
	version casePullRequestVersion
	through int64
}

func newCasePullRequestHistory(
	attempts []sqlcgen.CaseAttempt,
	links []sqlcgen.CasePullRequestLink,
) *casePullRequestHistory {
	h := &casePullRequestHistory{
		links:    make(map[string][]sqlcgen.CasePullRequestLink),
		members:  make(map[string][]*sqlcgen.CaseAttempt),
		details:  make(map[string]casePullRequestDetail),
		last:     make(map[casePullRequestAttempt]casePullRequestVersion),
		previous: make(map[casePullRequestSession]casePullRequestCoverage),
	}
	for _, link := range links {
		h.links[link.FactID] = append(h.links[link.FactID], link)
	}
	if len(links) > 0 {
		for i := range attempts {
			a := &attempts[i]
			h.members[a.SessionID] = append(h.members[a.SessionID], a)
		}
		for _, members := range h.members {
			slices.SortStableFunc(members, func(a, b *sqlcgen.CaseAttempt) int {
				return cmp.Compare(a.SessionSeq, b.SessionSeq)
			})
		}
	}
	return h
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
		members := h.members[link.SessionID]
		session := casePullRequestSession{o.URL, link.SessionID}
		// A repeated branch state only adds the attempts since the previous observation.
		// A numbered observation also has a start-time cutoff, so its prefix can be incomplete.
		if prior, ok := h.previous[session]; ok && prior.version == version {
			start := sort.Search(len(members), func(i int) bool { return members[i].SessionSeq > prior.through })
			members = members[start:]
		}
		if link.OriginOnly == 0 {
			h.previous[session] = casePullRequestCoverage{version, link.ThroughSeq}
		} else {
			delete(h.previous, session)
		}
		for _, a := range members {
			if a.SessionSeq > link.ThroughSeq {
				break
			}
			if !coversCaseAttempt(&link, a, o.At) {
				continue
			}
			key := casePullRequestAttempt{o.URL, a.ID}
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
