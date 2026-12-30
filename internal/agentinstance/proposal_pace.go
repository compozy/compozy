package agentinstance

import (
	"context"
	"strings"
	"time"
)

type ProposalRef struct {
	ReportID      string `json:"report_id"`
	ProposalIndex int    `json:"proposal_index"`
}

type ProposalKind struct {
	Kind          string     `json:"kind"`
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

// ProposalPace consumes one kind's outcomes in commit order. Only impressions count towards dismissal streaks.
func ProposalPace(kind string, rows []ProposalOutcome, released *time.Time, now time.Time) ProposalKind {
	result := ProposalKind{Kind: kind, ReleasedAt: released}
	seen := make(map[ProposalRef]bool)
	streak := 0
	reset := func(at time.Time) {
		if result.LastHoldEnd != nil && at.Before(*result.LastHoldEnd) {
			result.LastHoldEnd = new(at)
		}
		streak = 0
	}
	release := released
	for _, r := range rows {
		if r.Kind != kind || r.At.Before(now.Add(-14*24*time.Hour)) || r.At.After(now) {
			continue
		}
		if release != nil && r.At.After(*release) {
			reset(*release)
			release = nil
		}
		switch r.Outcome {
		case "seen":
			if !seen[r.ProposalRef] {
				result.Seen++
				seen[r.ProposalRef] = true
			}
		case "picked":
			if seen[r.ProposalRef] {
				result.Picked++
			}
			reset(r.At)
		case "dismissed":
			if !seen[r.ProposalRef] {
				continue
			}
			streak++
			result.extendHold(r.At, streak)
		}
	}
	if release != nil {
		reset(*release)
	}
	if result.LastHoldEnd != nil && result.LastHoldEnd.After(now) {
		result.HeldUntil = result.LastHoldEnd
	}
	if result.Seen > 0 {
		result.PickRate = float64(result.Picked) / float64(result.Seen)
	}
	return result
}

func (p *ProposalKind) extendHold(at time.Time, streak int) {
	if streak < 2 {
		return
	}
	if p.LastHoldEnd == nil || !at.Before(*p.LastHoldEnd) {
		p.LastHoldStart = new(at)
	}
	until := at.Add(time.Duration(min(7, 1<<min(3, streak-2))) * 24 * time.Hour)
	p.LastHoldEnd = &until
}
