package speccycle

import (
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
	neutralTone  = "neutral"
	combineStage = "combine"
	shipStage    = "ship"
)

var tabs = []string{overviewTab, partsTab, activityTab, integrationTab, reviewTab, deliveryTab}
var phases = []struct{ id, label string }{
	{"spec", "spec_cycle_stage_spec"},
	{"plan", "spec_cycle_stage_plan"},
	{"build", "spec_cycle_stage_build"},
	{combineStage, "spec_cycle_stage_combine"},
	{reviewTab, "spec_cycle_review_label"},
	{shipStage, "spec_cycle_stage_ship"},
}

type partView struct {
	partPlan
	run     partRun
	session sessionFacts
	status  string
	landed  *landedPart
	repairs int
}

type panelModel struct {
	locale   panelLanguage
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
		label := []string{
			"spec_cycle_overview", "spec_cycle_parts", "spec_cycle_activity",
			"spec_cycle_integration_label", "spec_cycle_review_label", "spec_cycle_delivery_label",
		}[i]
		blocks, hasMore := m.tab(id, limit, page)
		more = more || hasMore
		item := panel.Tab(id, m.locale.text(label), blocks...)
		if count := m.tabAttention(id); count > 0 {
			item.Badge = new(count)
		}
		content = append(content, item)
	}
	tree := panel.New(panel.Header(header), panel.Tabs(content...))
	return m.locale.fitPanel(tree, more, page != nil)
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
	return panelLanguage("en").derive(source)
}

func (locale panelLanguage) derive(source *snapshot) panelModel {
	model := panelModel{locale: locale, source: source, story: locale.text("spec_cycle_writing_spec")}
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
		model.needs = locale.blockedPartStops(source)
	}
	model.delivery = locale.assessDelivery(source, model.landed, len(model.parts))
	model.deriveState()
	return model
}

func (locale panelLanguage) blockedPartStops(source *snapshot) []contracts.PanelBlock {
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
		stops = append(
			stops,
			locale.needsInput(
				locale.text("spec_cycle_part_blocked"),
				title,
				part.Reason,
				locale.sessionLink(source.Sessions[part.Session]),
				locale.details(locale.blockerFacts(id, source.Plan)...),
			),
		)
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
		m.state, m.story = waiting, m.locale.text("spec_cycle_waiting_spec")
	case s.Run.Plan == planProposed:
		m.phase, m.state, m.story = 1, attention, m.locale.text("spec_cycle_plan_ready")
		m.needs = append(m.needs, m.planNeeds())
	case m.delivery.state == deliveryMerged:
		m.phase, m.state, m.story = 5, done, m.delivery.story
	case m.delivery.ready:
		m.phase, m.state, m.story = 5, attention, m.locale.text("spec_cycle_work_ready")
		m.needs = append(
			m.needs,
			m.mergeNeeds(tabLink(deliveryTab, m.locale.text("spec_cycle_view_delivery"))),
		)
	case len(m.needs) > 0:
		m.phase, m.state, m.story = 2, attention, m.locale.text("spec_cycle_part_needs_input")
	case slices.ContainsFunc(m.parts, func(part partView) bool { return part.status == failed }):
		m.phase, m.state, m.story = 2, failed, m.locale.text("spec_cycle_part_failed")
	case m.delivery.state != deliveryNotStarted:
		m.phase, m.story = 5, m.delivery.story
	case len(s.Run.Reviewers) > 0:
		m.phase, m.story = 4, m.locale.text("spec_cycle_reviewers_checking")
	case m.hasOpenOverlap():
		m.phase, m.story = 3, m.locale.text("spec_cycle_combining_files")
	case len(m.parts) > 0 && m.landed == len(m.parts) || slices.ContainsFunc(m.parts, func(part partView) bool {
		return part.run.State == integrating
	}):
		m.phase, m.story = 3, m.locale.text("spec_cycle_combining_parts")
	case len(m.parts) == 0:
		if s.Run.Plan == planAccepted {
			m.phase, m.story = 1, m.locale.text("spec_cycle_plan_unavailable")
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
		return m.locale.text("spec_cycle_building_parts")
	}
	building := m.locale.text("spec_cycle_building_now_one")
	if active > 1 {
		building = m.locale.format("spec_cycle_building_now_many", map[string]any{paramCount: active})
	}
	return m.locale.format(
		"spec_cycle_build_summary",
		map[string]any{"finished": m.landed, paramTotal: len(m.parts), "building": building},
	)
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
			blocks = append(blocks, n.card(true, m.locale))
		}
		if merged := m.mergedCard(); merged.Type != "" {
			blocks = append(blocks, merged)
		}
		blocks = append(blocks, m.criticalPath(), m.budget())
	case partsTab:
		story, blocks = m.locale.text("spec_cycle_dependencies"), []contracts.PanelBlock{
			m.dag(),
		}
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

func (locale panelLanguage) details(blocks ...contracts.PanelBlock) contracts.PanelBlock {
	return panel.Section(
		contracts.PanelBlock{Title: locale.text("spec_cycle_details"), Collapsed: true, Blocks: blocks},
	)
}

func (locale panelLanguage) sessionLink(session sessionFacts) contracts.PanelBlock {
	if !session.Available {
		return contracts.PanelBlock{}
	}
	return panel.Text(contracts.PanelBlock{
		Spans: []contracts.PanelSpan{{Type: "session", ID: session.ID, Text: locale.text("spec_cycle_open_session")}},
	})
}

func tabLink(tab, label string) contracts.PanelBlock {
	return panel.Text(contracts.PanelBlock{Spans: []contracts.PanelSpan{{Type: "tab", ID: tab, Text: label}}})
}
