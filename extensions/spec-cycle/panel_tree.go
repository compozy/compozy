package speccycle

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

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

const (
	integrationLabel = "Integration"
	reviewLabel      = "Review"
	deliveryLabel    = "Delivery"
	neutralTone      = "neutral"
	shipStage        = "ship"
)

var tabs = []string{overviewTab, partsTab, activityTab, integrationTab, reviewTab, deliveryTab}
var phases = []string{"Spec", "Plan", "Build", "Combine", reviewLabel, "Ship"}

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
	notices  []notice
	delivery deliveryView
}

func validTab(tab string) bool { return tab == "" || slices.Contains(tabs, tab) }

func buildPanel(source *snapshot, tab string, limit int) (contracts.Panel, int) {
	model := derivePanel(source)
	tree, _ := model.tree(tab, limit, nil)
	return tree, len(model.needs)
}

func (m *panelModel) tree(tab string, limit int, page *activityPage) (contracts.Panel, bool) {
	header := m.header()
	var content []contracts.PanelTab
	var more bool
	for i, id := range tabs {
		if tab != "" && tab != id {
			continue
		}
		label := []string{"Overview", "Parts", "Activity", integrationLabel, reviewLabel, deliveryLabel}[i]
		blocks, hasMore := m.tab(id, limit, page)
		more = more || hasMore
		item := panel.Tab(id, label, blocks...)
		if count := m.tabAttention(id); count > 0 {
			item.Badge = new(count)
		}
		content = append(content, item)
	}
	tree := panel.New(panel.Header(header), panel.Tabs(content...))
	return fitPanel(tree, more, page != nil)
}

// tabAttention counts what is still open on a tab: must-fix findings and failed checks.
func (m *panelModel) tabAttention(id string) int {
	switch id {
	case reviewTab:
		return len(m.openBlockers())
	case deliveryTab:
		count := 0
		for _, check := range m.delivery.checks {
			if check.Status == failed {
				count++
			}
		}
		return count
	}
	return 0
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
		case run.State == partBlocked:
			view.status = attention
		case run.State == failed:
			view.status = failed
		case partWorkOutstanding(run.State):
			view.status = running
		case view.landed != nil || (!source.Git.Available && run.Integrated != ""):
			view.status = done
			model.landed++
		case session.Working:
			view.status = running
		case run.Session != "":
			view.status = waiting
		}
		model.parts = append(model.parts, view)
	}
	if source.Run.Plan != planProposed {
		model.needs = blockedPartStops(source)
	}
	model.delivery = assessDelivery(source, model.landed, len(model.parts))
	model.deriveState()
	return model
}

func blockedPartStops(source *snapshot) []contracts.PanelBlock {
	var stops []contracts.PanelBlock
	for _, id := range slices.Sorted(maps.Keys(source.Run.Parts)) {
		part := source.Run.Parts[id]
		if part.State != partBlocked {
			continue
		}
		title := id
		if i := slices.IndexFunc(source.Plan, func(planned partPlan) bool { return planned.ID == id }); i >= 0 {
			title = source.Plan[i].Title
		}
		stops = append(stops, needsInput("Part blocked", title, part.Reason, sessionLink(source.Sessions[part.Session]),
			details(blockerFacts(id, source.Plan)...)))
	}
	return stops
}

func partWorkOutstanding(state string) bool {
	switch state {
	case running, integrating, partRepairing, "dispatched":
		return true
	default:
		return false
	}
}

func (m *panelModel) deriveState() {
	s := m.source
	m.state = running
	switch {
	case !s.Attached:
		m.state, m.story = waiting, "Waiting for the conductor to attach the spec."
	case s.Run.Plan == planProposed:
		m.phase, m.state, m.story = 1, attention, "The build plan is ready for your review."
		m.needs = append(m.needs, m.planNeeds())
	case m.delivery.state == deliveryMerged:
		m.phase, m.state, m.story = 5, done, m.delivery.story
	case m.delivery.ready:
		m.phase, m.state, m.story = 5, attention, "The work is ready for you to merge."
		m.needs = append(
			m.needs,
			m.mergeNeeds(tabLink(deliveryTab, "View delivery")),
		)
	case len(m.needs) > 0:
		m.phase, m.state, m.story = 2, attention, "A part needs your input before work can continue."
	case slices.ContainsFunc(m.parts, func(part partView) bool { return part.status == failed }):
		m.phase, m.state, m.story = 2, failed, "Work stopped after a part failed."
	case m.delivery.state != deliveryNotStarted:
		m.phase, m.story = 5, m.delivery.story
	case len(s.Run.Reviewers) > 0:
		m.phase, m.story = 4, "Reviewers are checking how the parts work together."
	case m.hasOpenOverlap():
		m.phase, m.story = 3, "The conductor is combining changes that touch the same files."
	case len(m.parts) > 0 && m.landed == len(m.parts) || slices.ContainsFunc(m.parts, func(part partView) bool {
		return part.run.State == integrating
	}):
		m.phase, m.story = 3, "The conductor is combining the finished parts."
	case len(m.parts) == 0:
		if s.Run.Plan == planAccepted {
			m.phase, m.story = 1, "Some build plan details are unavailable."
		}
	default:
		m.phase, m.story = 2, m.buildStory()
	}
	m.deriveNotices()
}

// buildStory counts finished and active parts: "4 of 9 parts are done and 3 are being built".
func (m *panelModel) buildStory() string {
	active := 0
	for _, part := range m.parts {
		if part.status == running {
			active++
		}
	}
	if active == 0 {
		return "The parts are being built and checked."
	}
	building := "1 is being built right now."
	if active > 1 {
		building = fmt.Sprintf("%d are being built right now.", active)
	}
	return fmt.Sprintf("%d of %d parts are done and %s", m.landed, len(m.parts), building)
}

func (m *panelModel) hasOpenOverlap() bool {
	return len(m.source.Git.Conflicts) > 0 || openCheckpointOverlap(&m.source.Run)
}

func openCheckpointOverlap(run *checkpoint) bool {
	return slices.ContainsFunc(run.Overlaps, func(row overlap) bool {
		return row.State == overlapOpen
	})
}

func (m *panelModel) tab(id string, limit int, page *activityPage) ([]contracts.PanelBlock, bool) {
	var story string
	var more bool
	var blocks []contracts.PanelBlock
	switch id {
	case overviewTab:
		story = m.story
		blocks = append(blocks, m.stageTrack())
		blocks = append(blocks, m.needs...)
		for _, n := range m.notices {
			blocks = append(blocks, n.card(true))
		}
		if merged := m.mergedCard(); merged.Type != "" {
			blocks = append(blocks, merged)
		}
		blocks = append(blocks, m.criticalPath(), m.budget())
	case partsTab:
		story, blocks = "See which parts are ready and which depend on earlier work.", []contracts.PanelBlock{m.dag()}
		if m.state == attention && m.phase == 2 {
			blocks = append(blocks, m.needs...)
		}
	case activityTab:
		story, blocks, more = m.activity(limit, page)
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
	return panel.List(
		contracts.PanelBlock{Title: title, Groups: []contracts.PanelRowGroup{{Count: len(rows), Rows: rows}}},
	)
}

func details(blocks ...contracts.PanelBlock) contracts.PanelBlock {
	return panel.Section(contracts.PanelBlock{Title: "Technical details", Collapsed: true, Blocks: blocks})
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
