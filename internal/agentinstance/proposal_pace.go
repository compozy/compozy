package agentinstance

import (
	"context"
	"slices"
	"strings"
	"time"
)

type ProposalRef struct {
	ReportID      string `json:"report_id"`
	ProposalIndex int    `json:"proposal_index"`
}

type ProposalKind struct {
	Kind          string     `json:"kind"`
	Ignored       int        `json:"ignored"`
	HoldReason    string     `json:"hold_reason,omitempty"`
	Seen          int        `json:"seen"`
	Picked        int        `json:"picked"`
	PickRate      float64    `json:"pick_rate"`
	HeldUntil     *time.Time `json:"held_until,omitempty"`
	LastHoldStart *time.Time `json:"-"`
	LastHoldEnd   *time.Time `json:"-"`
	ReleasedAt    *time.Time `json:"released_at,omitempty"`
}

type ProposalPaceStore interface {
	ProposalKinds(context.Context, string) ([]ProposalKind, error)
	ReleaseProposalKind(context.Context, string, string) error
	SeeProposals(context.Context, string, []ProposalRef) error
}

type ProposalOutcome struct {
	ProposalRef
	Kind, Outcome string
	BeforeUpgrade bool
	At            time.Time
}

// ProposalSourceKind supplies the kind for reports written before action kinds existed.
func ProposalSourceKind(keys []string) string {
	for _, key := range keys {
		if raw, ok := strings.CutPrefix(key, "source:"); ok {
			id, _, _ := strings.Cut(raw, ":")
			if id != "" {
				return "source/" + id
			}
		}
	}
	return ""
}

// ExemptProposal identifies deadlines and access failures from daemon item keys.
func ExemptProposal(keys []string) bool {
	for _, key := range keys {
		raw, ok := strings.CutPrefix(key, "source:")
		if !ok {
			continue
		}
		source, rest, ok := strings.Cut(raw, ":")
		if ok && source != "" && (source == "follow_ups" || strings.HasPrefix(rest, "failing:")) {
			return true
		}
	}
	return false
}

// Holds applies the wait only to proposals created during this hold.
func (p ProposalKind) Holds(created time.Time) bool {
	return p.HeldUntil != nil && (p.LastHoldStart == nil || !created.Before(*p.LastHoldStart))
}

// ProposalPace merges the times when unanswered impressions mature with actual actions.
// A read never records an outcome. A pick or a release also clears pending impressions.
func ProposalPace(kind string, rows []ProposalOutcome, released *time.Time, now time.Time) ProposalKind {
	result := ProposalKind{Kind: kind, ReleasedAt: released}
	seen := make(map[ProposalRef]ProposalOutcome)
	answered := make(map[ProposalRef]time.Time)
	var events []ProposalOutcome
	for _, r := range rows {
		if r.Kind != kind || r.At.Before(now.Add(-14*24*time.Hour)) || r.At.After(now) {
			continue
		}
		if r.Outcome == "seen" {
			if _, ok := seen[r.ProposalRef]; !ok {
				seen[r.ProposalRef] = r
			}
			continue
		}
		_, visible := seen[r.ProposalRef]
		if _, ok := answered[r.ProposalRef]; !ok {
			answered[r.ProposalRef] = r.At
		}
		if r.Outcome == "picked" {
			if visible {
				result.Picked++
			}
		} else if r.Outcome != "dismissed" || !visible {
			continue
		}
		events = append(events, r)
	}
	result.Seen = len(seen)
	if result.Seen > 0 {
		result.PickRate = float64(result.Picked) / float64(result.Seen)
	}
	events = appendIgnored(events, seen, answered, now)
	if released != nil {
		events = append(events, ProposalOutcome{Outcome: "release", At: *released})
	}
	slices.SortStableFunc(events, func(a, b ProposalOutcome) int { return a.At.Compare(b.At) })
	result.applyHolds(events, now)
	return result
}

func appendIgnored(events []ProposalOutcome, seen map[ProposalRef]ProposalOutcome,
	answered map[ProposalRef]time.Time, now time.Time) []ProposalOutcome {
	for ref, r := range seen {
		if r.BeforeUpgrade {
			continue
		}
		r.At = r.At.Add(24 * time.Hour)
		if answer, ok := answered[ref]; ok && !answer.After(r.At) {
			continue
		}
		if !r.At.After(now) {
			events = append(events, r)
		}
	}
	return events
}

func (p *ProposalKind) applyHolds(events []ProposalOutcome, now time.Time) {
	dismissed := 0
	var reset time.Time
	for _, e := range events {
		switch e.Outcome {
		case "seen":
			if !e.At.Add(-24 * time.Hour).After(reset) {
				continue
			}
			p.Ignored++
			hours := min(72, 12<<min(3, p.Ignored-1))
			p.extendHold(e.At, time.Duration(hours)*time.Hour, "ignored")
		case "dismissed":
			dismissed++
			if dismissed >= 2 {
				days := min(7, 1<<min(3, dismissed-2))
				p.extendHold(e.At, time.Duration(days)*24*time.Hour, "dismissed")
			}
		default:
			reset = e.At
			if p.LastHoldEnd != nil && reset.Before(*p.LastHoldEnd) {
				p.LastHoldEnd = new(reset)
			}
			dismissed, p.Ignored = 0, 0
		}
	}
	if p.LastHoldEnd != nil && p.LastHoldEnd.After(now) {
		p.HeldUntil = p.LastHoldEnd
	} else {
		p.HoldReason = ""
	}
}

func (p *ProposalKind) extendHold(at time.Time, wait time.Duration, reason string) {
	until := at.Add(wait)
	if p.LastHoldEnd == nil || !at.Before(*p.LastHoldEnd) {
		p.LastHoldStart = new(at)
	}
	if p.LastHoldEnd == nil || until.After(*p.LastHoldEnd) {
		p.LastHoldEnd = &until
		p.HoldReason = reason
	}
}
