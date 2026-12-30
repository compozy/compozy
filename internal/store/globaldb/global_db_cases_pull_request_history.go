package globaldb

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type casePullRequestHistory struct {
	links   map[string][]sqlcgen.CasePullRequestLink
	members map[string][]*sqlcgen.CaseAttempt
	details map[string]casePullRequestDetail
	last    map[casePullRequestAttempt]casePullRequestVersion
}

type casePullRequestAttempt struct{ url, attemptID string }
type casePullRequestVersion struct{ title, state string }

func newCasePullRequestHistory(
	attempts []sqlcgen.CaseAttempt,
	links []sqlcgen.CasePullRequestLink,
) *casePullRequestHistory {
	h := &casePullRequestHistory{
		links:   make(map[string][]sqlcgen.CasePullRequestLink),
		members: make(map[string][]*sqlcgen.CaseAttempt),
		details: make(map[string]casePullRequestDetail),
		last:    make(map[casePullRequestAttempt]casePullRequestVersion),
	}
	for _, link := range links {
		h.links[link.FactID] = append(h.links[link.FactID], link)
	}
	if len(links) > 0 {
		for i := range attempts {
			a := &attempts[i]
			h.members[a.SessionID] = append(h.members[a.SessionID], a)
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
	if o.Kind != caseKindPullRequest || o.Artifact == nil {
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
		for _, a := range h.members[link.SessionID] {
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
