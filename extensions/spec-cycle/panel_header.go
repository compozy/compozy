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
	if count := len(m.needs); count > 0 {
		needs := "1 needs you"
		if count > 1 {
			needs = fmt.Sprintf("%d need you", count)
		}
		fact = joinFacts(fact, needs)
	}
	return contracts.PanelBlock{
		Title:    cmp.Or(m.source.Title, panelTitle),
		Subtitle: fact,
		State:    &contracts.PanelState{Word: word, Tone: tone},
	}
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
		return "Starting", neutralTone
	case m.state == failed:
		return "Stopped", "destructive"
	case m.delivery.state == deliveryMerged:
		return "Shipped", successTone
	case m.delivery.state == deliveryCIRed:
		return "A check failed", "idle"
	case m.delivery.ready:
		return "Ready to merge", attention
	case len(m.needs) > 0:
		return "Waiting on you", attention
	}
	switch m.phase {
	case 0, 1:
		return "Planning", neutralTone
	case 3:
		return "Combining", neutralTone
	case 4:
		return "Reviewing", neutralTone
	case 5:
		return "Shipping", neutralTone
	}
	return buildingLabel, neutralTone
}

func (m *panelModel) progressFact() string {
	total := len(m.parts)
	switch {
	case !m.source.Attached:
		return ""
	case total == 0:
		return "Drafting the plan"
	case m.source.Run.Plan == planProposed:
		return fmt.Sprintf("%d parts ready to review", total)
	case m.delivery.state == deliveryMerged:
		return fmt.Sprintf("All %d parts shipped", total)
	case m.phase == 5 && len(m.delivery.checks) > 0:
		passed := 0
		for _, check := range m.delivery.checks {
			if check.Status == checkPassed || check.Status == checkSkipped {
				passed++
			}
		}
		return fmt.Sprintf("%d of %d checks passing", passed, len(m.delivery.checks))
	case m.phase == 4 && len(m.openBlockers()) > 0:
		count := len(m.openBlockers())
		if count == 1 {
			return "1 issue to fix"
		}
		return fmt.Sprintf("%d issues to fix", count)
	case m.phase >= 4 && m.landed == total:
		return fmt.Sprintf("All %d parts combined", total)
	}
	return fmt.Sprintf("%d of %d parts done", m.landed, total)
}

// planNeeds asks the operator to accept the proposed build plan and previews its parts.
func (m *panelModel) planNeeds() contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(m.parts))
	for _, part := range m.parts {
		rows = append(rows, contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: layerLabel(part.Layer)})
	}
	reason := fmt.Sprintf("The conductor split the spec into %d parts. Accept the plan or ask for changes.",
		len(m.parts))
	return needsInput("Build plan", "Review the build plan", reason,
		panel.List(contracts.PanelBlock{Title: "Proposed parts", Groups: []contracts.PanelRowGroup{
			{Count: len(rows), Rows: rows},
		}}))
}

// mergeNeeds asks the operator to merge verified work. The conductor never merges on its own.
func (m *panelModel) mergeNeeds(extras ...contracts.PanelBlock) contracts.PanelBlock {
	title := "Local branch is ready for you to merge"
	reason := "No remote repository is configured here. Merge the branch locally when ready, " +
		"or ask for changes in the chat."
	if m.source.Run.PR > 0 {
		title = fmt.Sprintf("Pull request #%d is ready for you to merge", m.source.Run.PR)
		reason = "The conductor never merges on its own. Review the pull request and merge when ready, " +
			"or ask for changes in the chat."
	}
	return needsInput("Merge authorization", title, reason, extras...)
}

// blockerFacts lists the blocked part and the parts that wait on it.
func blockerFacts(id string, plan []partPlan) []contracts.PanelBlock {
	blocks := []contracts.PanelBlock{fact("Part", id)}
	var waiting []string
	for _, other := range plan {
		if slices.Contains(other.Dependencies, id) {
			waiting = append(waiting, other.ID)
		}
	}
	if len(waiting) > 0 {
		blocks = append(blocks, fact("Waiting parts", strings.Join(waiting, ", ")))
	}
	return blocks
}
