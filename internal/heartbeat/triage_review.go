package heartbeat

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/diagnostics"
)

func (d CheckDigest) itemKeys() map[string]bool {
	keys := make(map[string]bool, len(d.Items))
	for _, item := range d.Items {
		if item.Key != "" {
			keys[item.Key] = true
		}
	}
	return keys
}

// ProposalKind uses the authored action or an admitted source. The model cannot select its own hold.
func ProposalKind(p TriageProposal, actions []ActionDecl) string {
	for _, action := range actions {
		if p.Action == action.ID {
			return action.ID
		}
	}
	for _, source := range p.Sources {
		if source.SourceID != "" {
			return "source/" + source.SourceID
		}
	}
	for _, key := range p.ItemKeys {
		kind, rest, _ := strings.Cut(key, ":")
		if kind == "source" {
			kind, _, _ = strings.Cut(rest, ":")
		}
		if kind != "" {
			return "source/" + kind
		}
	}
	return "source/unknown"
}

// ReviewTriageReply admits proposals before the limit or a fold can hide a missing source.
// The repair receives only the item keys that still need verification.
func ReviewTriageReply(reply string, digest CheckDigest, limit int, actions []ActionDecl,
	repair func([]string) (string, error),
) TriageOutcome {
	base, evidence, err := extractReadEvidence(reply)
	if err != nil || limit < 1 {
		return invalidTriageReply(reply, err)
	}
	if digest.DeliveryMode == "report_always" || digest.ReadPreview && base != triageQuietReply {
		if out, handled := briefingReply(base, digest); handled {
			out.ReadEvidence = evidence
			return out
		}
	}
	proposals, err := ParseTriageReply(base, digest, math.MaxInt, actions...)
	if err != nil {
		return invalidTriageReply(reply, err)
	}
	var review proposalReview
	for _, p := range proposals {
		review.consider(p, false)
	}
	if len(review.pending) > 0 && repair != nil {
		evidence = review.repair(digest, actions, evidence, repair)
	}
	for _, p := range review.pending {
		review.drop(p, "verification_required")
	}
	out := TriageOutcome{Result: string(WakeResultQuiet), Reason: string(WakeReasonQuiet)}
	if len(review.valid) > 0 {
		review.limit(digest, limit)
		var codes []string
		if slices.ContainsFunc(proposals, func(p TriageProposal) bool { return p.unknownAction }) {
			codes = []string{"check_in_action_unknown"}
		}
		out = proposalReport(review.valid, digest, codes)
	}
	out.ReadEvidence = evidence
	out.Detail = strings.Join(review.history, "\n")
	return out
}

type proposalReview struct {
	valid, pending []TriageProposal
	history        []string
}

func (r *proposalReview) limit(digest CheckDigest, limit int) {
	if len(r.valid) <= limit {
		return
	}
	hasSources := slices.ContainsFunc(
		digest.Items,
		func(i DigestItem) bool { return i.Source != nil && i.Source.Kind == itemSourceKind },
	)
	admitted := r.valid[:limit]
	groups := make(map[int][]TriageProposal)
	for _, extra := range r.valid[limit:] {
		index := slices.IndexFunc(admitted, func(p TriageProposal) bool { return p.Kind == extra.Kind })
		if !hasSources || index < 0 {
			r.drop(extra, "proposal_limit")
			continue
		}
		groups[index] = append(groups[index], extra)
	}
	for index, extras := range groups {
		group := append([]TriageProposal{admitted[index]}, extras...)
		admitted[index] = foldSourceProposals(group, 1, digest)[0]
	}
	r.valid = admitted
}

func (r *proposalReview) repair(digest CheckDigest, actions []ActionDecl, evidence []ReadEvidence,
	repair func([]string) (string, error),
) []ReadEvidence {
	fixed, err := repair(r.keys())
	if err != nil {
		return evidence
	}
	text, extra, err := extractReadEvidence(fixed)
	if err != nil {
		return evidence
	}
	revised, err := ParseTriageReply(text, digest, math.MaxInt, actions...)
	if err != nil {
		return evidence
	}
	combined := slices.Concat(evidence, extra)
	if !validReadEvidence(combined) {
		return evidence
	}
	for _, p := range revised {
		r.consider(p, true)
	}
	return combined
}

func (r *proposalReview) keys() []string {
	var keys []string
	for _, p := range r.pending {
		keys = append(keys, p.ItemKeys...)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func (r *proposalReview) consider(p TriageProposal, repaired bool) {
	if slices.ContainsFunc(p.ItemKeys, func(key string) bool { return strings.HasPrefix(key, "source:follow_ups:") }) {
		r.drop(p, "follow_up_managed")
		return
	}
	if p.unknownKey || len(p.ItemKeys) == 0 {
		r.drop(p, "invalid_source")
		return
	}
	if p.incomplete {
		if !repaired {
			r.pending = append(r.pending, p)
		}
		return
	}
	if p.Fact == "" || utf8.RuneCountInString(p.Fact) > TriageBodyMaxRunes {
		r.drop(p, "invalid_fact")
		return
	}
	if p.NextStep == nextStepVerify {
		if !repaired {
			r.pending = append(r.pending, p)
		}
		return
	}
	if p.NextStep != nextStepAct || p.Action == "" && p.ActionText == "" {
		r.drop(p, "missing_action")
		return
	}
	if repaired {
		index := slices.IndexFunc(
			r.pending,
			func(initial TriageProposal) bool { return slices.Equal(initial.ItemKeys, p.ItemKeys) },
		)
		if index < 0 {
			r.drop(p, "unrequested_repair")
			return
		}
		r.pending = slices.Delete(r.pending, index, index+1)
	}
	r.valid = append(r.valid, p)
}

func (r *proposalReview) drop(p TriageProposal, reason string) {
	if len(r.history) >= 20 {
		return
	}
	r.history = append(
		r.history,
		reason+" — "+diagnostics.RedactAndBound(
			strings.Join(strings.Fields(p.Title+" "+p.Body), " "),
			TriageTitleMaxRunes+TriageBodyMaxRunes+1,
		),
	)
}
