package speccycle

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

func (m *panelModel) stageTrack() contracts.PanelBlock {
	var stages []contracts.PanelStage
	var segments []contracts.PanelSegment
	for i, phase := range phases {
		label := m.locale.text(phase.label)
		status := queued
		switch {
		case i < m.phase || m.state == done:
			status = done
		case i == m.phase && m.state != waiting:
			status = m.state
		}
		stage := contracts.PanelStage{ID: phase.id, Label: label, Status: status}
		if status == done {
			segments = append(
				segments,
				contracts.PanelSegment{Label: label, Value: 1, Tone: successTone},
			)
		}
		if i == m.phase && len(m.parts) > 0 && (i == 2 || i == 3) {
			stage.Progress = new(float64(m.landed) / float64(len(m.parts)))
		}
		stages = append(stages, stage)
	}
	var loops []contracts.PanelLoop
	for _, from := range []string{combineStage, reviewTab, shipStage} {
		var reasons []string
		for _, item := range m.source.Run.Repairs {
			if item.From == from {
				reasons = append(reasons, item.Reason)
			}
		}
		if len(reasons) > 0 {
			loops = append(loops, contracts.PanelLoop{
				ID: from + "-fixes", From: from, To: "build",
				Count: len(reasons), Label: m.locale.text("spec_cycle_fixes"), Reasons: reasons,
			})
		}
	}
	return panel.StageTrack(
		contracts.PanelBlock{
			Title:    m.locale.text("spec_cycle_progress"),
			Subtitle: m.locale.text("spec_cycle_progress_help"),
			Stages:   stages,
			Loops:    loops,
		},
		panel.Progress(
			contracts.PanelBlock{
				Title:    m.locale.text("spec_cycle_progress"),
				Total:    float64(len(phases)),
				Segments: segments,
			},
		),
	)
}

func (m *panelModel) criticalPath() contracts.PanelBlock {
	if len(m.parts) == 0 {
		return panel.Empty(
			contracts.PanelBlock{Title: m.locale.text("spec_cycle_path_later")},
		)
	}
	layers := make(map[string]string)
	var lanes []contracts.PanelNode
	var spans []contracts.PanelSpan
	var rows []contracts.PanelRow
	for _, part := range m.parts {
		if layers[part.Layer] == "" {
			id := "layer-" + strconv.Itoa(len(lanes)+1)
			layers[part.Layer] = id
			label := layerLabel(part.Layer)
			lanes = append(lanes, contracts.PanelNode{ID: id, Title: label, ShortLabel: shortLabel(label)})
		}
		span := contracts.PanelSpan{
			ID: part.ID, Ref: part.ID, Label: part.Title, Lane: layers[part.Layer], Status: part.status,
			Deps:       part.Dependencies,
			ShortLabel: shortLabel(part.Title), Detail: part.ID, DurationMS: part.elapsed(),
		}
		if part.repairs > 0 {
			span.Rounds = new(part.repairs)
		}
		spans = append(spans, span)
		rows = append(
			rows,
			contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: m.locale.statusLabel(part.status)},
		)
	}
	path := contracts.PanelBlock{
		Title:    m.locale.text("spec_cycle_path_title"),
		Subtitle: m.locale.text("spec_cycle_path_help"),
		Lanes:    lanes,
		Spans:    spans,
	}
	return panel.CriticalPath(path,
		listBlock(m.locale.text("spec_cycle_path_title"), rows))
}

func (part partView) elapsed() *int64 {
	var start, end time.Time
	for _, event := range part.session.Events {
		if event.Type == eventStart && start.IsZero() {
			start = event.Timestamp
		}
		if event.Type == eventDone || event.Type == eventQuiesced {
			end = event.Timestamp
		}
	}
	if part.landed != nil && part.status == done {
		end = part.landed.At
	} else if part.session.Working {
		return nil
	}
	if start.IsZero() || end.Before(start) || len(part.session.Events) >= sessionEventLimit {
		return nil
	}
	return new(end.Sub(start).Milliseconds())
}

func (m *panelModel) dag() contracts.PanelBlock {
	partsGraphLabel := m.locale.text("spec_cycle_parts_graph")
	if len(m.parts) == 0 {
		return panel.Empty(contracts.PanelBlock{Title: m.locale.text("spec_cycle_parts_empty")})
	}
	critical := criticalChain(m.source.Plan)
	var nodes []contracts.PanelNode
	var edges []contracts.PanelEdge
	for _, part := range m.parts {
		node := contracts.PanelNode{
			ID:         part.ID,
			Title:      part.Title,
			Group:      layerLabel(part.Layer),
			Status:     part.status,
			Critical:   critical[part.ID],
			ShortLabel: shortLabel(part.Title),
			Detail:     partDetail(part),
		}
		if part.session.Available {
			node.SessionID = part.session.ID
		}
		if part.repairs > 0 {
			node.Badge = new(part.repairs)
		}
		nodes = append(nodes, node)
		for _, dep := range part.Dependencies {
			edges = append(
				edges,
				contracts.PanelEdge{From: dep, To: part.ID, Weight: 1, Critical: critical[dep] && critical[part.ID]},
			)
		}
	}
	if len(edges) > 200 {
		var rows []contracts.PanelRow
		for _, part := range m.parts {
			rows = append(rows, contracts.PanelRow{
				ID:       part.ID,
				Title:    part.Title,
				Subtitle: m.locale.statusLabel(part.status),
				Detail: []contracts.PanelBlock{
					m.locale.details(textBlock(partDetail(part)), textBlock(strings.Join(part.Dependencies, ", "))),
				},
			})
		}
		return listBlock(partsGraphLabel, rows)
	}
	graph := contracts.PanelBlock{
		Title:         partsGraphLabel,
		Subtitle:      m.locale.text("spec_cycle_parts_help"),
		Nodes:         nodes,
		Edges:         edges,
		TableFallback: true,
	}
	return panel.DAG(graph,
		panel.Graph(contracts.PanelBlock{Title: partsGraphLabel, Nodes: nodes, Edges: edges}))
}

func criticalChain(plan []partPlan) map[string]bool {
	depth := planWaves(plan)
	order := slices.Clone(plan)
	slices.SortStableFunc(order, func(a, b partPlan) int { return cmp.Compare(depth[a.ID], depth[b.ID]) })
	cost := make(map[string]int, len(plan))
	parent := make(map[string]string, len(plan))
	for _, part := range order {
		var previous string
		for _, dep := range part.Dependencies {
			if previous == "" || cost[dep] > cost[previous] {
				previous = dep
			}
		}
		cost[part.ID], parent[part.ID] = cost[previous]+1, previous
	}
	end := slices.MaxFunc(order, func(a, b partPlan) int { return cmp.Compare(cost[a.ID], cost[b.ID]) })
	critical := make(map[string]bool)
	for id := end.ID; id != ""; id = parent[id] {
		critical[id] = true
	}
	return critical
}

func partDetail(part partView) string {
	values := []string{part.ID}
	integrationSHA := part.run.Integrated
	if integrationSHA == "" && part.landed != nil {
		integrationSHA = part.landed.SHA
	}
	for _, value := range []string{
		part.Refs, part.run.Worktree, part.run.Source, integrationSHA, part.run.Reason,
	} {
		if value != "" {
			values = append(values, value)
		}
	}
	return clip(strings.Join(values, " · "))
}

func shortLabel(scope string) string {
	const limit = 18
	words := strings.Fields(scope)
	var count, characters int
	for _, word := range words {
		size := utf8.RuneCountInString(word)
		if count > 0 && characters+count+size > limit {
			break
		}
		characters += size
		count++
	}
	for count > 1 {
		word := strings.TrimRight(words[count-1], ",;:")
		if !slices.Contains([]string{"and", "with", "for", "of", "the"}, strings.ToLower(word)) {
			break
		}
		count--
	}
	label := strings.Join(words[:count], " ")
	return cmp.Or(strings.TrimRight(label, ",;:"), label)
}

func (m *panelModel) budget() contracts.PanelBlock {
	type roleUsage struct {
		role, label, tone string
		tokens            int64
		missing           bool
		known             int
	}
	roles := []roleUsage{
		{role: builderRole, label: m.locale.text("spec_cycle_building_label"), tone: neutralTone},
		{role: reviewerRole, label: m.locale.text("spec_cycle_reviewing"), tone: "info"},
		{role: conductorRole, label: m.locale.text("spec_cycle_coordinating"), tone: "muted"},
	}
	var segments []contracts.PanelSegment
	var missing []string
	var metrics []contracts.PanelMetric
	var total float64
	for i := range roles {
		role := &roles[i]
		for _, session := range m.source.Sessions {
			if session.Role != role.role {
				continue
			}
			if session.Tokens == nil {
				role.missing = true
				continue
			}
			role.known++
			role.tokens += *session.Tokens
		}
		if role.missing {
			missing = append(missing, role.label)
		}
		if role.known > 0 {
			total += float64(role.tokens)
			segments = append(segments, contracts.PanelSegment{
				ID: role.role, Label: role.label, Value: float64(role.tokens), Tone: role.tone,
				Formatted: m.locale.compactCount(float64(role.tokens)),
			})
			metrics = append(metrics, metric(role.label, int(role.tokens)))
		}
	}
	complete := len(missing) == 0 && len(m.source.Sessions) > 0
	label := m.locale.compactCount(total)
	if cost := m.usageCost(); cost != "" {
		label += " · " + cost
	}
	if !complete {
		label += m.locale.text("spec_cycle_partial")
	}
	meter := contracts.PanelBlock{
		Title:          m.locale.text("spec_cycle_usage"),
		Subtitle:       m.locale.text("spec_cycle_usage_help"),
		Unit:           "tokens",
		Total:          total,
		Complete:       &complete,
		MissingSources: missing,
		Segments:       segments,
		FormattedTotal: label,
	}
	children := []contracts.PanelBlock{panel.MetricGrid(contracts.PanelBlock{Title: label, Metrics: metrics})}
	if limit := m.source.Run.Budget; limit > 0 {
		meter.Limit = new(limit)
		meter.FormattedLimit = m.locale.compactCount(limit)
		children = append(children, panel.Progress(contracts.PanelBlock{Total: limit, Segments: segments}))
	}
	return panel.BudgetMeter(
		meter,
		panel.Section(contracts.PanelBlock{Title: m.locale.text("spec_cycle_usage"), Blocks: children}),
	)
}

// Only combine prices when every session reports a price in the same currency.
func (m *panelModel) usageCost() string {
	var total float64
	var currency string
	for _, session := range m.source.Sessions {
		if session.Cost == nil || session.Currency == "" || (currency != "" && currency != session.Currency) {
			return ""
		}
		total += *session.Cost
		currency = session.Currency
	}
	if currency == "" {
		return ""
	}
	if currency == "USD" {
		return "$" + panel.FormatCost(string(m.locale), total)
	}
	return currency + " " + panel.FormatCost(string(m.locale), total)
}

// layerLabel shows a plan layer as a label: `backend` reads as Backend.
func layerLabel(layer string) string {
	if layer == "" {
		return layer
	}
	first, size := utf8.DecodeRuneInString(layer)
	return string(unicode.ToUpper(first)) + layer[size:]
}

// compactCount reads a token count the way the meter shows it: 935k, 1.23M, 2M.
func (locale panelLanguage) compactCount(value float64) string {
	trim := func(number float64, unit string) string {
		text := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(number, 'f', 2, 64), "0"), ".")
		if locale == "pt-BR" {
			text = strings.Replace(text, ".", ",", 1)
			if unit == "k" {
				unit = " mil"
			}
		}
		return text + unit
	}
	switch {
	case value >= 1e6:
		return trim(value/1e6, "M")
	case value >= 1e3:
		return trim(math.Round(value/1e3), "k")
	}
	return strconv.FormatFloat(value, 'f', 0, 64)
}

func (locale panelLanguage) statusLabel(status string) string {
	switch status {
	case queued:
		return locale.text("spec_cycle_queued")
	case waiting:
		return locale.text("spec_cycle_waiting")
	case running:
		return locale.text("spec_cycle_working")
	case attention:
		return locale.text("spec_cycle_needs_you")
	case done:
		return locale.text("spec_cycle_done")
	case failed:
		return locale.text("spec_cycle_failed")
	case checkPending:
		return locale.text("spec_cycle_pending")
	case checkPassed:
		return locale.text("spec_cycle_passed")
	case checkSkipped:
		return locale.text("spec_cycle_skipped")
	default:
		return ""
	}
}
