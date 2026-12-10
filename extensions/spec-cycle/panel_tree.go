package speccycle

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	overviewTab    = "overview"
	partsTab       = "parts"
	activityTab    = "activity"
	integrationTab = "integration"
	reviewTab      = "review"
	deliveryTab    = "delivery"
)

var tabs = []string{overviewTab, partsTab, activityTab, integrationTab, reviewTab, deliveryTab}
var phases = []string{"Spec", "Plan", "Build", "Combine", "Review", "Ship"}

type partView struct {
	partPlan
	run     partRun
	session sessionFacts
	status  string
	landed  *landedPart
	repairs int
}

type panelModel struct {
	source   *snapshot
	parts    []partView
	phase    int
	state    string
	story    string
	landed   int
	needs    []contracts.PanelBlock
	handled  []contracts.PanelBlock
	delivery deliveryView
}

func validTab(tab string) bool { return tab == "" || slices.Contains(tabs, tab) }

func buildPanel(source *snapshot, tab string, limit int) (contracts.Panel, int) {
	model := derivePanel(source)
	tree, _ := model.tree(tab, limit, 0)
	return tree, len(model.needs)
}

func (model *panelModel) tree(tab string, limit int, after int64) (contracts.Panel, bool) {
	count := len(model.needs)
	header := contracts.PanelBlock{
		Title: cmp.Or(model.source.Title, panelTitle),
		State: &contracts.PanelState{Word: phases[model.phase], Tone: "neutral"},
	}
	if len(model.parts) > 0 {
		header.Subtitle = fmt.Sprintf("%d of %d parts done", model.landed, len(model.parts))
	}
	if count > 0 {
		header.Metrics = []contracts.PanelMetric{metric("Needs you", count)}
		header.State.Tone = attention
	}
	if model.state == failed {
		header.State.Tone = "destructive"
	}

	var content []contracts.PanelTab
	var more bool
	for i, id := range tabs {
		if tab != "" && tab != id {
			continue
		}
		label := []string{"Overview", "Parts", "Activity", "Integration", "Review", "Delivery"}[i]
		blocks, hasMore := model.tab(id, limit, after)
		more = more || hasMore
		content = append(content, panel.Tab(id, label, blocks...))
	}
	return panel.New(panel.Header(header), panel.Tabs(content...)), more
}

func derivePanel(source *snapshot) panelModel {
	model := panelModel{source: source, story: "The conductor is writing the spec."}
	landed := make(map[string]*landedPart)
	for i := range source.Git.Landed {
		part := &source.Git.Landed[i]
		landed[part.ID] = part
	}
	for _, part := range source.Plan {
		run := source.Run.Parts[part.ID]
		session := source.Sessions[run.Session]
		view := partView{partPlan: part, run: run, session: session, landed: landed[part.ID], status: queued}
		for _, repair := range source.Run.Repairs {
			if repair.Part == part.ID {
				view.repairs++
			}
		}
		switch {
		case source.Run.Plan == planProposed:
		case view.landed != nil || (!source.Git.Available && run.Integrated != ""):
			view.status = done
			model.landed++
		case run.State == "blocked":
			view.status = attention
			model.needs = append(model.needs, needsInput(part.Title, run.Reason, sessionLink(session), details(textBlock(part.ID))))
		case run.State == failed:
			view.status = failed
		case run.State == "repairing" || run.State == integrating || run.State == running || session.Working:
			view.status = running
		case run.Session != "":
			view.status = waiting
		}
		model.parts = append(model.parts, view)
	}
	model.delivery = assessDelivery(source, model.landed, len(model.parts))
	model.deriveState()
	return model
}

func (m *panelModel) deriveState() {
	s := m.source
	m.state = running
	switch {
	case !s.Attached:
		m.state, m.story = waiting, "Waiting for the conductor to attach the spec."
	case s.Run.Plan == planProposed:
		m.phase, m.state, m.story = 1, attention, "The build plan is ready for your review."
		var titles []string
		for _, part := range m.parts {
			titles = append(titles, part.Title)
		}
		m.needs = append(m.needs, needsInput("Review the build plan", strings.Join(titles, " · ")))
	case m.delivery.state == "merged":
		m.phase, m.state, m.story = 5, done, "The pull request was merged."
	case m.delivery.ready:
		m.phase, m.state, m.story = 5, attention, "The work is ready for you to merge."
		m.needs = append(m.needs, needsInput("Ready for you to merge", m.delivery.story, tabLink(deliveryTab, "View delivery")))
	case len(m.parts) == 0 || !s.PlanComplete:
		if s.Run.Plan == "accepted" || len(m.parts) > 0 {
			m.phase, m.story = 1, "Some build plan details are unavailable."
		}
	case len(m.needs) > 0:
		m.phase, m.state, m.story = 2, attention, "A part needs your input before work can continue."
	case slices.ContainsFunc(m.parts, func(part partView) bool { return part.status == failed }):
		m.phase, m.state, m.story = 2, failed, "Work stopped after a part failed."
	case m.delivery.state != "not-started":
		m.phase, m.story = 5, m.delivery.story
	case len(s.Run.Reviewers) > 0:
		m.phase, m.story = 4, "Reviewers are checking how the parts work together."
	case len(s.Git.Conflicts) > 0 || slices.ContainsFunc(s.Run.Overlaps, func(row overlap) bool { return row.State == "open" }):
		m.phase, m.story = 3, "The conductor is combining changes that touch the same files."
	case m.landed == len(m.parts) || slices.ContainsFunc(m.parts, func(part partView) bool { return part.run.State == integrating }):
		m.phase, m.story = 3, "The conductor is combining the finished parts."
	default:
		m.phase, m.story = 2, "The parts are being built and checked."
	}
	m.deriveNotices()
}

func (m *panelModel) deriveNotices() {
	s := m.source
	if len(s.Git.Conflicts) > 0 || slices.ContainsFunc(s.Run.Overlaps, func(row overlap) bool { return row.State == "open" }) {
		m.handled = append(m.handled, conductorNotice("Combining overlapping changes", "The conductor is resolving changes that touch the same files.", integrationTab, "View integration"))
	}
	if slices.ContainsFunc(s.Findings, func(f locatedFinding) bool {
		return f.value.Severity == "blocker" && (f.value.Disposition == "open" || f.value.Disposition == "sent_back")
	}) {
		m.handled = append(m.handled, conductorNotice("Review found work to fix", "The conductor is handling the findings.", reviewTab, "View findings"))
	}
	if m.delivery.state == "ci-red" {
		m.handled = append(m.handled, conductorNotice("A check failed", "The conductor is handling the failed check.", deliveryTab, "View checks"))
	}
}

func (m *panelModel) tab(id string, limit int, after int64) ([]contracts.PanelBlock, bool) {
	var story string
	var more bool
	var blocks []contracts.PanelBlock
	switch id {
	case overviewTab:
		story = m.story
		blocks = append(blocks, m.stageTrack())
		blocks = append(blocks, m.needs...)
		blocks = append(blocks, m.handled...)
		blocks = append(blocks, m.criticalPath(), m.budget())
	case partsTab:
		story, blocks = "See which parts are ready and which depend on earlier work.", []contracts.PanelBlock{m.dag()}
		if m.source.Run.Plan == planProposed || m.state == attention && m.phase == 2 {
			blocks = append(blocks, m.needs...)
		}
	case activityTab:
		story, blocks, more = m.activity(limit, after)
	case integrationTab:
		story, blocks = m.integration()
	case reviewTab:
		story, blocks = m.review()
	case deliveryTab:
		story, blocks = m.deliveryBlocks()
	}
	blocks = append([]contracts.PanelBlock{textBlock(story)}, blocks...)
	if technical := m.technicalDetails(); technical.Type != "" {
		blocks = append(blocks, technical)
	}
	return blocks, more
}

func textBlock(text string) contracts.PanelBlock {
	return panel.Text(contracts.PanelBlock{Text: text})
}

func metric(label string, value int) contracts.PanelMetric {
	return contracts.PanelMetric{Label: label, Value: strconv.AppendInt(nil, int64(value), 10)}
}

func listBlock(title string, rows []contracts.PanelRow) contracts.PanelBlock {
	if len(rows) == 0 {
		return panel.Empty(contracts.PanelBlock{Title: title})
	}
	return panel.List(contracts.PanelBlock{Title: title, Groups: []contracts.PanelRowGroup{{Count: len(rows), Rows: rows}}})
}

func details(blocks ...contracts.PanelBlock) contracts.PanelBlock {
	return panel.Section(contracts.PanelBlock{Title: "Technical details", Collapsed: true, Blocks: blocks})
}

func (m *panelModel) technicalDetails() contracts.PanelBlock {
	source := m.source
	var blocks []contracts.PanelBlock
	for _, item := range []struct{ label, value string }{
		{"Spec folder", source.Attachment.SpecDir}, {"Integration branch", source.Run.Branch}, {"Head", source.Git.Head},
	} {
		if item.value != "" {
			blocks = append(blocks, textBlock(item.label+" · "+item.value))
		}
	}
	if len(source.Partial) > 0 {
		items := slices.Clone(source.Partial)
		slices.Sort(items)
		blocks = append(blocks, textBlock("Unavailable · "+strings.Join(slices.Compact(items), ", ")))
	}
	if len(blocks) == 0 {
		return contracts.PanelBlock{}
	}
	return details(blocks...)
}

func sessionLink(session sessionFacts) contracts.PanelBlock {
	if !session.Available {
		return contracts.PanelBlock{}
	}
	return panel.Text(contracts.PanelBlock{
		Spans: []contracts.PanelSpan{{Type: "session", ID: session.ID, Text: "Open session"}},
	})
}

func tabLink(tab, label string) contracts.PanelBlock {
	return panel.Text(contracts.PanelBlock{Spans: []contracts.PanelSpan{{Type: "tab", ID: tab, Text: label}}})
}

func needsInput(title, reason string, extras ...contracts.PanelBlock) contracts.PanelBlock {
	var content []contracts.PanelBlock
	if reason != "" {
		content = append(content, textBlock(reason))
	}
	for i := range extras {
		if extras[i].Type != "" {
			content = append(content, extras[i])
		}
	}
	content = append(content, textBlock("Reply in the chat to continue."))
	return panel.Section(contracts.PanelBlock{Title: "Needs your input", Subtitle: title, Tone: attention, Blocks: content})
}

func conductorNotice(title, message, tab, label string) contracts.PanelBlock {
	return panel.Section(contracts.PanelBlock{
		Title: conductorNoticeTitle, Subtitle: title,
		Blocks: []contracts.PanelBlock{textBlock(message), panel.Text(contracts.PanelBlock{
			Spans: []contracts.PanelSpan{{Type: "tab", ID: tab, Text: label}},
		})},
	})
}
