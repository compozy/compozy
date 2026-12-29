package core

import (
	"context"
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
)

type proposalVisibility struct {
	kinds map[string]agentinstance.ProposalKind
	now   time.Time
}

func (api *AgentInstanceAPI) proposalVisibility(ctx context.Context, id string) (proposalVisibility, error) {
	view := proposalVisibility{now: time.Now()}
	if api.Clock != nil {
		view.now = api.Clock()
	}
	store, ok := api.Store.(agentinstance.ProposalPaceStore)
	if !ok {
		return view, nil
	}
	kinds, err := store.ProposalKinds(ctx, id)
	if err != nil {
		return view, err
	}
	view.kinds = make(map[string]agentinstance.ProposalKind, len(kinds))
	for _, kind := range kinds {
		view.kinds[kind.Kind] = kind
	}
	return view, nil
}

// A release can expose reports that predate the last visit to the panel.
func (v proposalVisibility) after(seen time.Time) time.Time {
	after := seen
	for _, kind := range v.kinds {
		if kind.HeldUntil == nil && kind.LastHoldEnd != nil && kind.LastHoldStart != nil &&
			kind.LastHoldEnd.After(seen) && kind.LastHoldStart.Before(after) {
			after = *kind.LastHoldStart
		}
	}
	return after
}

// Keep original indices for picks and dispositions, including mixed reports.
func (v proposalVisibility) apply(report *contract.AgentInstanceReportPayload, seen *time.Time) bool {
	fresh := seen == nil || report.CreatedAt.After(*seen)
	if report.Kind != agentinstance.ReportKindProposal || report.SkillReviewID != "" || len(report.Proposals) == 0 {
		return fresh
	}
	resolved := v.resolvedProposals(report)
	visible := false
	for index := range report.Proposals {
		p := &report.Proposals[index]
		p.HeldUntil, p.GroupKey = nil, ""
		if p.Kind == "" {
			p.Kind = agentinstance.ProposalSourceKind(p.ItemKeys)
		}
		kind := v.kinds[p.Kind]
		if !resolved[index] && !deadlineProposal(p.ItemKeys) {
			p.HeldUntil = kind.HeldUntil
			if p.HeldUntil == nil && kind.LastHoldStart != nil && kind.LastHoldEnd != nil &&
				!report.CreatedAt.Before(*kind.LastHoldStart) && report.CreatedAt.Before(*kind.LastHoldEnd) &&
				(seen == nil || kind.LastHoldEnd.After(*seen)) {
				p.GroupKey = p.Kind + ":" + kind.LastHoldEnd.UTC().Format(time.RFC3339Nano)
			}
		}
		if p.HeldUntil == nil && (fresh || p.GroupKey != "") {
			visible = true
		}
	}
	return visible
}

func (v proposalVisibility) resolvedProposals(report *contract.AgentInstanceReportPayload) map[int]bool {
	resolved := make(map[int]bool)
	for _, pick := range report.Picks {
		resolved[pick.ProposalIndex] = true
	}
	for _, d := range report.Dispositions {
		if d.State == agentinstance.ProposalDispositionDismissed ||
			(d.State == agentinstance.ProposalDispositionSnoozed && d.SnoozedUntil != nil && d.SnoozedUntil.After(v.now)) {
			resolved[d.ProposalIndex] = true
		}
	}
	return resolved
}

func deadlineProposal(keys []string) bool {
	for _, key := range keys {
		if strings.HasPrefix(key, "source:follow_ups:") {
			return true
		}
	}
	return false
}

// SuppressProposalNotification preserves the durable event when all proposals are on hold.
func (api *AgentInstanceAPI) SuppressProposalNotification(
	ctx context.Context,
	report agentinstance.Report,
) (bool, error) {
	if report.Kind != agentinstance.ReportKindProposal || strings.HasPrefix(report.SourceKey, "skill_review:") {
		return false, nil
	}
	view, err := api.proposalVisibility(ctx, report.InstanceID)
	if err != nil {
		return false, err
	}
	var payload contract.AgentInstanceReportPayload
	if err := json.Unmarshal(report.Payload, &payload); err != nil {
		return false, err
	}
	payload.Kind, payload.CreatedAt = report.Kind, report.CreatedAt
	return !view.apply(&payload, nil), nil
}
