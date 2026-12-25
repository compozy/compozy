package speccycle

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// header shows the state word, one progress fact and the open operator stops.
func (m *panelModel) header() contracts.PanelBlock {
	word, tone := m.headerState()
	fact := m.progressFact()
	if !m.source.ForgeStaleSince.IsZero() {
		fact = joinFacts(fact, m.forgeAge())
	}
	if count := len(m.needs); count > 0 {
		needs := m.locale.text("spec_cycle_needs_one")
		if count > 1 {
			needs = m.locale.format("spec_cycle_needs_many", map[string]any{paramCount: count})
		}
		fact = joinFacts(fact, needs)
	}
	return contracts.PanelBlock{
		Title:    cmp.Or(m.source.Title, m.locale.text("spec_cycle_panel_title")),
		Subtitle: fact,
		State:    &contracts.PanelState{Word: word, Tone: tone},
	}
}

func (m *panelModel) forgeAge() string {
	return m.locale.format(
		"spec_cycle_forge_stale",
		map[string]any{"time": m.source.ForgeStaleSince.UTC().Format("2006-01-02 15:04 UTC")},
	)
}

func joinFacts(first, second string) string {
	if first == "" {
		return second
	}
	return first + " · " + second
}

func (m *panelModel) headerState() (string, string) {
	switch {
	case !m.source.Attached:
		return m.locale.text("spec_cycle_starting"), neutralTone
	case m.state == failed:
		return m.locale.text("spec_cycle_stopped"), "destructive"
	case m.delivery.state == deliveryMerged:
		return m.locale.text("spec_cycle_shipped"), successTone
	case m.delivery.state == deliveryCIRed:
		return m.locale.text("spec_cycle_check_failure"), "idle"
	case m.delivery.ready:
		return m.locale.text("spec_cycle_ready_merge"), attention
	case len(m.needs) > 0:
		return m.locale.text("spec_cycle_waiting_you"), attention
	}
	switch m.phase {
	case 0, 1:
		return m.locale.text("spec_cycle_planning"), neutralTone
	case 3:
		return m.locale.text("spec_cycle_combining"), neutralTone
	case 4:
		return m.locale.text("spec_cycle_reviewing"), neutralTone
	case 5:
		return m.locale.text("spec_cycle_shipping"), neutralTone
	}
	return m.locale.text("spec_cycle_building_label"), neutralTone
}

func (m *panelModel) progressFact() string {
	total := len(m.parts)
	switch {
	case !m.source.Attached:
		return ""
	case total == 0:
		return m.locale.text("spec_cycle_drafting_plan")
	case m.source.Run.Plan == planProposed:
		return m.locale.format(m.locale.plural("spec_cycle_parts_ready", total), map[string]any{paramCount: total})
	case m.delivery.state == deliveryMerged:
		return m.locale.format(m.locale.plural("spec_cycle_parts_shipped", total), map[string]any{paramCount: total})
	case m.phase == 5 && len(m.delivery.checks) > 0:
		passed := 0
		for _, check := range m.delivery.checks {
			if check.Status == checkPassed || check.Status == checkSkipped {
				passed++
			}
		}
		return m.locale.format(
			"spec_cycle_checks_passing",
			map[string]any{"passed": passed, paramTotal: len(m.delivery.checks)},
		)
	case m.phase == 4 && len(m.openBlockers()) > 0:
		count := len(m.openBlockers())
		if count == 1 {
			return m.locale.text("spec_cycle_issue_one")
		}
		return m.locale.format("spec_cycle_issues_many", map[string]any{paramCount: count})
	case m.phase >= 4 && m.landed == total:
		return m.locale.format(m.locale.plural("spec_cycle_parts_combined", total), map[string]any{paramCount: total})
	}
	return m.locale.format(
		m.locale.plural("spec_cycle_parts_done", total),
		map[string]any{"finished": m.landed, paramTotal: total},
	)
}

// planNeeds asks the operator to accept the proposed build plan and previews its parts.
func (m *panelModel) planNeeds() contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(m.parts))
	for _, part := range m.parts {
		rows = append(rows, contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: layerLabel(part.Layer)})
	}
	reason := m.locale.format(
		m.locale.plural("spec_cycle_plan_reason", len(m.parts)),
		map[string]any{paramCount: len(m.parts)},
	)
	return m.locale.needsInput(
		m.locale.text("spec_cycle_build_plan"),
		m.locale.text("spec_cycle_review_plan"),
		reason,
		panel.List(
			contracts.PanelBlock{Title: m.locale.text("spec_cycle_proposed_parts"), Groups: []contracts.PanelRowGroup{
				{Count: len(rows), Rows: rows},
			}},
		),
	)
}

// mergeNeeds asks the operator to merge verified work. The conductor never merges on its own.
func (m *panelModel) mergeNeeds(extras ...contracts.PanelBlock) contracts.PanelBlock {
	title := m.locale.text("spec_cycle_local_merge_title")
	reason := m.locale.text("spec_cycle_local_merge_reason")
	if m.source.Run.PR > 0 {
		title = m.locale.format("spec_cycle_pr_merge_title", map[string]any{paramNumber: fmt.Sprint(m.source.Run.PR)})
		reason = m.locale.text("spec_cycle_pr_merge_reason")
	}
	return m.locale.needsInput(m.locale.text("spec_cycle_merge_authorization"), title, reason, extras...)
}

// blockerFacts lists the blocked part and the parts that wait on it.
func (locale panelLanguage) blockerFacts(id string, plan []partPlan) []contracts.PanelBlock {
	blocks := []contracts.PanelBlock{fact(locale.text("spec_cycle_part"), id)}
	var waiting []string
	for _, other := range plan {
		if slices.Contains(other.Dependencies, id) {
			waiting = append(waiting, other.ID)
		}
	}
	if len(waiting) > 0 {
		blocks = append(blocks, fact(locale.text("spec_cycle_waiting_parts"), strings.Join(waiting, ", ")))
	}
	return blocks
}
